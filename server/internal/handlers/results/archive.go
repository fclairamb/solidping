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

	count, err := s.countWindowResults(ctx, orgUID, checkUID, from, until)
	if err != nil {
		return nil, true, err
	}

	if count > archive.MaxResults {
		return nil, true, &TooManyResultsError{Count: count, Limit: archive.MaxResults}
	}

	merged, err := s.mergedWindowRows(ctx, orgUID, filter, bound, from, until)
	if err != nil {
		return nil, true, err
	}

	merged = applyCursor(merged, filter)

	hasMore := len(merged) > opts.Size
	if hasMore {
		merged = merged[:opts.Size]
	}

	return s.archiveListResponse(ctx, orgUID, opts, filter, merged, hasMore), true, nil
}

// countWindowResults sums total_checks over the rollup rows of the check that
// start in [from, until): one database query, no storage call.
func (s *Service) countWindowResults(
	ctx context.Context, orgUID, checkUID string, from, until time.Time,
) (int, error) {
	const pageSize = 2000

	total := 0

	var cursorTime *time.Time

	var cursorUID *string

	for {
		resp, err := s.db.ListResults(sloghook.WithCallsite(ctx, "results.archive_count"), &models.ListResultsFilter{
			OrganizationUID:  orgUID,
			CheckUIDs:        []string{checkUID},
			PeriodTypes:      []string{models.PeriodTypeHour, models.PeriodTypeDay, models.PeriodTypeMonth},
			PeriodStartAfter: &from,
			PeriodEndBefore:  &until,
			CursorTimestamp:  cursorTime,
			CursorUID:        cursorUID,
			Limit:            pageSize,
			SkipBlobs:        true,
		})
		if err != nil {
			return 0, err
		}

		for _, row := range resp.Results {
			if row.TotalChecks != nil {
				total += *row.TotalChecks
			}
		}

		if len(resp.Results) < pageSize {
			return total, nil
		}

		last := resp.Results[len(resp.Results)-1]
		cursorTime, cursorUID = &last.PeriodStart, &last.UID
	}
}

// mergedWindowRows returns the archive rows of [from, until) merged by uid with
// the database raw rows of the same window (it can straddle the retention
// edge, and a late row can sit in both), filtered by region and status, newest
// first.
func (s *Service) mergedWindowRows(
	ctx context.Context, orgUID string, filter *models.ListResultsFilter, bound, from, until time.Time,
) ([]*models.Result, error) {
	checkUID := filter.CheckUIDs[0]

	rows, err := s.archive.Rows(ctx, orgUID, checkUID, from, until)
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}

	byUID := make(map[string]*models.Result, len(rows))

	for i := range rows {
		res, convErr := rows[i].Result(orgUID)
		if convErr != nil {
			return nil, convErr
		}

		if matchesFilter(res, filter) {
			byUID[res.UID] = res
		}
	}

	if until.After(bound) {
		dbFilter := *filter
		dbFilter.CursorTimestamp, dbFilter.CursorUID = nil, nil
		dbFilter.PeriodStartAfter = &bound
		dbFilter.PeriodEndBefore = &until
		dbFilter.Limit = archive.MaxResults + 1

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

// applyCursor keeps the rows strictly after the cursor of the list order
// (period_start DESC, uid DESC). The rows are already newest first.
func applyCursor(rows []*models.Result, filter *models.ListResultsFilter) []*models.Result {
	if filter.CursorTimestamp == nil || filter.CursorUID == nil {
		return rows
	}

	kept := rows[:0]

	for _, row := range rows {
		c := row.PeriodStart.Compare(*filter.CursorTimestamp)
		if c < 0 || (c == 0 && row.UID < *filter.CursorUID) {
			kept = append(kept, row)
		}
	}

	return kept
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
