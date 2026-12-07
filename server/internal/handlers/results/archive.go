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
// if so, returns the raw-retention bound and the raw compaction edge. It is
// when the reader exists, exactly one check is requested, the request is
// raw-only and periodStartAfter is older than the raw band (spec 2026-11-28-02
// §4). The database is read from bound (it can lag behind the compaction), the
// archive below edge (every raw row from edge on is still in the database).
func (s *Service) archiveWindow(
	ctx context.Context, opts *ListResultsOptions, filter *models.ListResultsFilter,
) (time.Time, time.Time, bool) {
	if s.archive == nil || len(opts.Checks) != 1 || len(filter.CheckUIDs) != 1 ||
		filter.PeriodStartAfter == nil ||
		models.PeriodTypesTierSide(filter.PeriodTypes) != models.PeriodTierRaw {
		return time.Time{}, time.Time{}, false
	}

	rawHours, _ := systemconfig.ResolveReadSideRetention(ctx, s.db, s.cfg)
	now := time.Now().UTC()

	bound := uptimebar.RawTierStart(*filter.PeriodStartAfter, now, rawHours)
	if !bound.After(*filter.PeriodStartAfter) {
		return time.Time{}, time.Time{}, false
	}

	return bound, uptimebar.RawCompactionEdge(now, rawHours), true
}

// listFromArchive serves a raw list from the archive merged with the raw rows
// the database still has. It returns false when the request is not an archive
// one. The limits are checked before any storage access.
func (s *Service) listFromArchive(
	ctx context.Context, orgUID string, opts *ListResultsOptions, filter *models.ListResultsFilter,
) (*ListResultsResponse, bool, error) {
	bound, edge, ok := s.archiveWindow(ctx, opts, filter)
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

	// The archive is read below the compaction edge only: the database serves
	// what is newer. A period archived past the edge (the raw retention was
	// raised since it was compacted: an hour, or a day or month whose hour
	// rollups are gone) moves the edge up to cover it.
	archiveUntil := edge
	if rollups.archivedUntil.After(archiveUntil) {
		archiveUntil = rollups.archivedUntil
	}

	page, err := s.windowPage(ctx, orgUID, opts.Size, filter, bound, from, until,
		windowArchive{until: archiveUntil, hours: rollups.hours})
	if err != nil {
		return nil, true, err
	}

	hasMore := len(page) > opts.Size
	if hasMore {
		page = page[:opts.Size]
	}

	return s.archiveListResponse(ctx, orgUID, opts, filter, page, hasMore), true, nil
}

// rollupSummary is what the rollups of a window tell the archive read.
type rollupSummary struct {
	// count sums total_checks over the rollups that start in [from, until).
	count int
	// hours are the starts of the archived hour rollups overlapping the
	// window, newest first: the only hours whose hour file can exist.
	hours []time.Time
	// archivedUntil is the end of the newest rollup of any type (hour, day,
	// month) whose period can have been archived (archived true or unknown).
	archivedUntil time.Time
}

// rollupEnd returns the end of the period of a rollup row.
func rollupEnd(row *models.Result) time.Time {
	start := row.PeriodStart.UTC()

	switch row.PeriodType {
	case models.PeriodTypeDay:
		return start.AddDate(0, 0, 1)
	case models.PeriodTypeMonth:
		return start.AddDate(0, 1, 0)
	default:
		return start.Add(time.Hour)
	}
}

// windowRollups reads the rollup rows of the check over [from, until): one
// database query (paged), no storage call. The query starts at the hour of
// from, so the hour rollup of a partial first hour is seen.
func (s *Service) windowRollups(
	ctx context.Context, orgUID, checkUID string, from, until time.Time,
) (*rollupSummary, error) {
	const pageSize = 2000

	summary := &rollupSummary{}
	firstHour := from.UTC().Truncate(time.Hour)

	var cursorTime *time.Time

	var cursorUID *string

	for {
		resp, err := s.db.ListResults(sloghook.WithCallsite(ctx, "results.archive_count"), &models.ListResultsFilter{
			OrganizationUID:  orgUID,
			CheckUIDs:        []string{checkUID},
			PeriodTypes:      []string{models.PeriodTypeHour, models.PeriodTypeDay, models.PeriodTypeMonth},
			PeriodStartAfter: &firstHour,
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

			// false: archiving was off when the period was compacted, no file.
			if row.Archived != nil && !*row.Archived {
				continue
			}

			if row.PeriodType == models.PeriodTypeHour {
				summary.hours = append(summary.hours, row.PeriodStart.UTC())
			}

			if end := rollupEnd(row); end.After(summary.archivedUntil) {
				summary.archivedUntil = end
			}
		}

		if len(resp.Results) < pageSize {
			return summary, nil
		}

		last := resp.Results[len(resp.Results)-1]
		cursorTime, cursorUID = &last.PeriodStart, &last.UID
	}
}

// windowArchive is the part of a window the archive serves.
type windowArchive struct {
	until time.Time   // the archive is read below it
	hours []time.Time // the hours whose hour file can exist
}

// windowPage returns the first size+1 rows of the list after the cursor,
// newest first: the database raw rows of [bound, until) (the window can
// straddle the retention edge) merged by uid with the archive rows of
// [from, arch.until), filtered by region and status. The archive is walked
// backward from the cursor and only as far as the page needs.
func (s *Service) windowPage(
	ctx context.Context, orgUID string, size int, filter *models.ListResultsFilter,
	bound, from, until time.Time, arch windowArchive,
) ([]*models.Result, error) {
	byUID := make(map[string]*models.Result, size+1)

	var dbRows []*models.Result

	if until.After(bound) {
		dbFilter := *filter
		dbFilter.PeriodStartAfter = &bound
		dbFilter.PeriodEndBefore = &until
		dbFilter.Limit = size + 1

		resp, err := s.db.ListResults(sloghook.WithCallsite(ctx, "results.archive_merge"), &dbFilter)
		if err != nil {
			return nil, err
		}

		dbRows = resp.Results
	}

	archiveUntil := arch.until
	if until.Before(archiveUntil) {
		archiveUntil = until
	}

	if filter.CursorTimestamp != nil {
		// Rows at the cursor instant with a lower uid still follow it.
		if after := filter.CursorTimestamp.Add(time.Nanosecond); after.Before(archiveUntil) {
			archiveUntil = after
		}
	}

	// A full database page whose oldest row is newer than every archive row
	// is the page: no storage call.
	if len(dbRows) <= size || dbRows[len(dbRows)-1].PeriodStart.Before(archiveUntil) {
		rows, err := s.archive.Newest(ctx, orgUID, filter.CheckUIDs[0], from, archiveUntil, arch.hours, size,
			func(row *archive.Row) bool { return rowMatches(row, filter) })
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}

		for i := range rows {
			res, convErr := rows[i].Result(orgUID)
			if convErr != nil {
				return nil, convErr
			}

			byUID[res.UID] = res
		}
	}

	for _, res := range dbRows {
		byUID[res.UID] = res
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

// rowMatches applies the region and status filters and the cursor (list
// order: period_start DESC, uid DESC) to an archive row.
func rowMatches(row *archive.Row, filter *models.ListResultsFilter) bool {
	if len(filter.Regions) > 0 && (!row.Region.Valid || !slices.Contains(filter.Regions, row.Region.V)) {
		return false
	}

	if len(filter.Statuses) > 0 && (!row.Status.Valid || !slices.Contains(filter.Statuses, int(row.Status.V))) {
		return false
	}

	if filter.CursorTimestamp == nil || filter.CursorUID == nil {
		return true
	}

	c := row.PeriodStart.Compare(*filter.CursorTimestamp)

	return c < 0 || (c == 0 && row.UID < *filter.CursorUID)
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
