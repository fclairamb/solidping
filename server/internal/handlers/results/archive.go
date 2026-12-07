package results

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sloghook"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/uptimebar"
)

// sourceArchive is WindowResponse.Source of a list read from the archive.
const sourceArchive = "archive"

// ErrWindowTooLong is returned when a raw list read from the archive spans more
// than archive.MaxWindow.
var ErrWindowTooLong = errors.New("an archived raw window is limited to 31 days")

// TooManyResultsError is returned when a raw list read from the archive would
// hold more than archive.MaxResults results.
type TooManyResultsError struct {
	Count, Limit int
}

// Error implements error.
func (e *TooManyResultsError) Error() string {
	return fmt.Sprintf("%d results in this window, the limit is %d: narrow the window", e.Count, e.Limit)
}

// SetArchiveReader sets the reader of the result archive (nil: archive off).
func (s *Service) SetArchiveReader(reader *archive.Reader) {
	s.archive = reader
}

// archiveWindow decides whether a list request is served from the archive and,
// if so, returns the raw-retention bound. It is when the reader exists, exactly
// one check is requested, the request is raw-only and periodStartAfter is older
// than the raw band (spec 2026-11-28-02 §4).
func (s *Service) archiveWindow(
	ctx context.Context, opts *ListResultsOptions, filter *models.ListResultsFilter,
) (time.Time, bool) {
	if s.archive == nil || len(opts.Checks) != 1 || len(filter.CheckUIDs) != 1 ||
		filter.PeriodStartAfter == nil ||
		models.PeriodTypesTierSide(filter.PeriodTypes) != models.PeriodTierRaw {
		return time.Time{}, false
	}

	rawHours, _ := systemconfig.ResolveReadSideRetention(ctx, s.db, s.cfg)

	bound := uptimebar.RawTierStart(*filter.PeriodStartAfter, time.Now().UTC(), rawHours)
	if !bound.After(*filter.PeriodStartAfter) {
		return time.Time{}, false
	}

	return bound, true
}

// listFromArchive serves a raw list from the archive merged with the raw rows
// the database still has. It returns false when the request is not an archive
// one. The limits are checked before any storage access.
func (s *Service) listFromArchive(
	ctx context.Context, orgUID string, opts *ListResultsOptions, filter *models.ListResultsFilter,
) (*ListResultsResponse, bool, error) {
	bound, ok := s.archiveWindow(ctx, opts, filter)
	if !ok {
		return nil, false, nil
	}

	from := *filter.PeriodStartAfter
	until := time.Now().UTC()

	if filter.PeriodEndBefore != nil {
		until = *filter.PeriodEndBefore
	}

	if until.Sub(from) > archive.MaxWindow {
		return nil, true, ErrWindowTooLong
	}

	checkUID := filter.CheckUIDs[0]

	rollups, err := s.windowRollups(ctx, orgUID, checkUID, from, until)
	if err != nil {
		return nil, true, err
	}

	if rollups.count > archive.MaxResults {
		return nil, true, &TooManyResultsError{Count: rollups.count, Limit: archive.MaxResults}
	}

	merged, err := s.mergedWindowRows(ctx, orgUID, opts.Size, filter, bound, from, until, rollups.files)
	if err != nil {
		return nil, true, err
	}

	hasMore := len(merged) > opts.Size
	if hasMore {
		merged = merged[:opts.Size]
	}

	return s.archiveListResponse(ctx, orgUID, opts, filter, merged, hasMore), true, nil
}

// windowSummary is what the rollup rows of a window tell the archive read.
type windowSummary struct {
	// count sums total_checks over the rollups that start in [from, until).
	count int
	// files are the archive files the rollups declare (archived true, or
	// unknown for rows that predate the column): the hour file of an hour
	// rollup, the day file of a day rollup, the day files of a month rollup.
	files archive.Files
}

// windowRollups reads the rollup rows of the check over the window: one
// database query (paged), no storage call. It starts at the first day of the
// month of from, so the day and month rollups covering the start of the window
// are seen; only the rollups that start at or after from are counted.
func (s *Service) windowRollups(
	ctx context.Context, orgUID, checkUID string, from, until time.Time,
) (*windowSummary, error) {
	const pageSize = 2000

	summary := &windowSummary{}
	utcFrom := from.UTC()
	monthStart := time.Date(utcFrom.Year(), utcFrom.Month(), 1, 0, 0, 0, 0, time.UTC)

	var cursorTime *time.Time

	var cursorUID *string

	for {
		resp, err := s.db.ListResults(sloghook.WithCallsite(ctx, "results.archive_count"), &models.ListResultsFilter{
			OrganizationUID:  orgUID,
			CheckUIDs:        []string{checkUID},
			PeriodTypes:      []string{models.PeriodTypeHour, models.PeriodTypeDay, models.PeriodTypeMonth},
			PeriodStartAfter: &monthStart,
			PeriodEndBefore:  &until,
			CursorTimestamp:  cursorTime,
			CursorUID:        cursorUID,
			Limit:            pageSize,
			SkipBlobs:        true,
		})
		if err != nil {
			return nil, err
		}

		for _, row := range resp.Results {
			if row.TotalChecks != nil && !row.PeriodStart.Before(from) {
				summary.count += *row.TotalChecks
			}

			summary.declare(row, from, until)
		}

		if len(resp.Results) < pageSize {
			return summary, nil
		}

		last := resp.Results[len(resp.Results)-1]
		cursorTime, cursorUID = &last.PeriodStart, &last.UID
	}
}

// declare adds the archive files a rollup row declares, when its period
// overlaps [from, until). archived false means the period was compacted with
// archiving off: there is no file.
func (w *windowSummary) declare(row *models.Result, from, until time.Time) {
	if row.Archived != nil && !*row.Archived {
		return
	}

	start := row.PeriodStart.UTC()

	switch row.PeriodType {
	case models.PeriodTypeHour:
		if start.Add(time.Hour).After(from) {
			w.files.Hours = append(w.files.Hours, start)
		}
	case models.PeriodTypeDay:
		if start.AddDate(0, 0, 1).After(from) {
			w.files.Days = append(w.files.Days, start)
		}
	case models.PeriodTypeMonth:
		for day := start; day.Before(start.AddDate(0, 1, 0)) && day.Before(until); day = day.AddDate(0, 0, 1) {
			if day.AddDate(0, 0, 1).After(from) {
				w.files.Days = append(w.files.Days, day)
			}
		}
	}
}

// mergedWindowRows returns the first size+1 rows after the cursor, newest
// first: the archive rows of [from, until) merged by uid with the database raw
// rows of the same window (it can straddle the retention edge, and a late row
// can sit in both), filtered by region and status. The archive reads only the
// files the rollups declare; the database reads only size+1 rows after the
// cursor.
func (s *Service) mergedWindowRows(
	ctx context.Context, orgUID string, size int, filter *models.ListResultsFilter,
	bound, from, until time.Time, files archive.Files,
) ([]*models.Result, error) {
	checkUID := filter.CheckUIDs[0]

	rows, err := s.archive.Rows(ctx, orgUID, checkUID, from, until, files)
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}

	byUID := make(map[string]*models.Result, len(rows))

	for i := range rows {
		res, convErr := rows[i].Result(orgUID)
		if convErr != nil {
			return nil, convErr
		}

		if matchesFilter(res, filter) && afterCursor(res, filter) {
			byUID[res.UID] = res
		}
	}

	if until.After(bound) {
		dbFilter := *filter
		dbFilter.PeriodStartAfter = &bound
		dbFilter.PeriodEndBefore = &until
		dbFilter.Limit = size + 1

		dbRows, dbErr := s.db.ListResults(sloghook.WithCallsite(ctx, "results.archive_merge"), &dbFilter)
		if dbErr != nil {
			return nil, dbErr
		}

		for _, res := range dbRows.Results {
			byUID[res.UID] = res
		}
	}

	merged := make([]*models.Result, 0, len(byUID))
	for _, res := range byUID {
		merged = append(merged, res)
	}

	slices.SortFunc(merged, func(a, b *models.Result) int {
		if c := b.PeriodStart.Compare(a.PeriodStart); c != 0 {
			return c
		}

		return strings.Compare(b.UID, a.UID)
	})

	if len(merged) > size+1 {
		merged = merged[:size+1]
	}

	return merged, nil
}

// matchesFilter applies the region and status filters to an archive row.
func matchesFilter(res *models.Result, filter *models.ListResultsFilter) bool {
	if len(filter.Regions) > 0 && (res.Region == nil || !slices.Contains(filter.Regions, *res.Region)) {
		return false
	}

	if len(filter.Statuses) > 0 && (res.Status == nil || !slices.Contains(filter.Statuses, *res.Status)) {
		return false
	}

	return true
}

// afterCursor tells whether a row comes strictly after the cursor of the list
// order (period_start DESC, uid DESC).
func afterCursor(res *models.Result, filter *models.ListResultsFilter) bool {
	if filter.CursorTimestamp == nil || filter.CursorUID == nil {
		return true
	}

	c := res.PeriodStart.Compare(*filter.CursorTimestamp)

	return c < 0 || (c == 0 && res.UID < *filter.CursorUID)
}

// archiveListResponse builds the response of a list served from the archive.
// merged holds at most Size+1 rows when hasMore is true.
func (s *Service) archiveListResponse(
	ctx context.Context, orgUID string, opts *ListResultsOptions, filter *models.ListResultsFilter,
	page []*models.Result, hasMore bool,
) *ListResultsResponse {
	if s.needsCheckInfo(opts.With) {
		if check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, filter.CheckUIDs[0]); err == nil && check != nil {
			for _, res := range page {
				res.CheckSlug, res.CheckName = check.Slug, check.Name
			}
		}
	}

	responses := make([]ResultResponse, len(page))
	for i, res := range page {
		responses[i] = s.convertResultToResponse(res, opts.With)
	}

	var nextCursor string
	if hasMore && len(page) > 0 {
		last := page[len(page)-1]
		nextCursor = s.encodeCursor(last.PeriodStart, last.UID)
	}

	return &ListResultsResponse{
		Data:       responses,
		Pagination: PaginationResponse{Cursor: nextCursor, Size: len(responses)},
		Window: WindowResponse{
			PeriodStartAfter: filter.PeriodStartAfter,
			PeriodEndBefore:  filter.PeriodEndBefore,
			Clamped:          false,
			Source:           sourceArchive,
		},
	}
}

// archivedResult looks the result UID up in the archive. It returns nil on a
// miss or a storage error (logged), so the caller falls through to the rollup
// fallback: the archive is a hint, never a reason to fail the request.
func (s *Service) archivedResult(
	ctx context.Context, orgUID, checkUID, resultUID string, regionScope []string,
) *GetResultResponse {
	row, rows, err := s.archive.Find(ctx, orgUID, checkUID, resultUID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to read the result archive",
			"check_uid", checkUID, "result_uid", resultUID, "error", err)

		return nil
	}

	if row == nil {
		return nil
	}

	res, err := row.Result(orgUID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to decode an archived result",
			"check_uid", checkUID, "result_uid", resultUID, "error", err)

		return nil
	}

	resp := &GetResultResponse{ResultResponse: s.convertResultToResponse(res, allWithFields())}

	// Neighbors: the rows of the files read, in the region scope, around the row.
	for i := range rows {
		if len(regionScope) > 0 && (!rows[i].Region.Valid || !slices.Contains(regionScope, rows[i].Region.V)) {
			continue
		}

		switch cmp := compareRows(&rows[i], row); {
		case cmp < 0:
			resp.PreviousUID = rows[i].UID // rows are sorted: the last smaller one is the previous
		case cmp > 0 && resp.NextUID == "":
			resp.NextUID = rows[i].UID
		}
	}

	return resp
}

func compareRows(a, b *archive.Row) int {
	if c := a.PeriodStart.Compare(b.PeriodStart); c != 0 {
		return c
	}

	return strings.Compare(a.UID, b.UID)
}
