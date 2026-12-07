package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
)

const (
	// MaxWindow is the longest window a raw list reads from the archive.
	MaxWindow = 31 * 24 * time.Hour
	// MaxResults is the most results a raw list reads from the archive.
	MaxResults = 10000
	// readConcurrency bounds the parallel file reads of one request.
	readConcurrency = 8
	// maxFilesPerRequest is the most archive files one request may read. It is
	// checked on the whole window before any storage call, so a change to the
	// file layout cannot silently bring back a fan-out of hundreds of storage
	// requests per call (security scan 2026-12-07, BH1). A 31-day window reads
	// 32 day files plus the hour files of the days not compacted yet.
	maxFilesPerRequest = 400
	// maxDaysPerStep is the widest step of the backward day walk of Newest.
	maxDaysPerStep = readConcurrency
)

// TooManyFilesError is returned when a window would read more than
// maxFilesPerRequest archive files.
type TooManyFilesError struct {
	Files, Limit int
}

// Error implements error.
func (e *TooManyFilesError) Error() string {
	return fmt.Sprintf("this window needs %d archive files, the limit is %d: narrow the window", e.Files, e.Limit)
}

// Reader reads archived results back from the file storage (spec
// 2026-11-28-02). It is nil, never a disabled instance, when archive.enabled
// is false: every caller treats nil as "no archive".
type Reader struct {
	storage filestorage.FileStorage
}

// NewReader returns a Reader over storage.
func NewReader(storage filestorage.FileStorage) *Reader {
	return &Reader{storage: storage}
}

// ReaderFromConfig returns the Reader of the configuration: nil when
// archive.enabled is false.
func ReaderFromConfig(cfg *config.Config) (*Reader, error) {
	if cfg == nil || !cfg.Archive.Enabled {
		return nil, nil //nolint:nilnil // nil reader means archiving is off
	}

	storage, err := filestorage.NewFileStorage(StorageConfig(&cfg.FileStorage))
	if err != nil {
		return nil, fmt.Errorf("archive storage: %w", err)
	}

	return NewReader(storage), nil
}

// Rows returns the archived rows of check checkUID in [from, until), merged by
// uid and sorted by period_start then uid. It reads the day file of every UTC
// day the window touches, and the hour files of hours (see windowFileIDs). A
// missing file is no rows, not an error.
func (r *Reader) Rows(
	ctx context.Context, orgUID, checkUID string, from, until time.Time, hours []time.Time,
) ([]Row, error) {
	org, err := uuid.Parse(orgUID)
	if err != nil {
		return nil, fmt.Errorf("organization uid: %w", err)
	}

	if !until.After(from) {
		return nil, nil
	}

	fileIDs := windowFileIDs(checkUID, from, until, hours)
	if len(fileIDs) > maxFilesPerRequest {
		return nil, &TooManyFilesError{Files: len(fileIDs), Limit: maxFilesPerRequest}
	}

	return r.windowRows(ctx, org, fileIDs, from, until)
}

// Newest returns, newest first (period_start then uid, descending), the
// archived rows of [from, until) that keep accepts. It walks the window
// backward by steps of whole UTC days (1, 2, 4, then 8 days) and stops as
// soon as it holds more than limit rows, so one page reads only the days it
// needs. The files of the whole window are counted against
// maxFilesPerRequest before any storage call.
func (r *Reader) Newest(
	ctx context.Context, orgUID, checkUID string, from, until time.Time, hours []time.Time,
	limit int, keep func(*Row) bool,
) ([]Row, error) {
	org, err := uuid.Parse(orgUID)
	if err != nil {
		return nil, fmt.Errorf("organization uid: %w", err)
	}

	if files := len(windowFileIDs(checkUID, from, until, hours)); files > maxFilesPerRequest {
		return nil, &TooManyFilesError{Files: files, Limit: maxFilesPerRequest}
	}

	var kept []Row

	span := 1

	for end := until.UTC(); end.After(from) && len(kept) <= limit; span = min(span*2, maxDaysPerStep) {
		start := end.Add(-time.Nanosecond).Truncate(24*time.Hour).AddDate(0, 0, 1-span)
		if start.Before(from) {
			start = from
		}

		rows, err := r.windowRows(ctx, org, windowFileIDs(checkUID, start, end, hours), start, end)
		if err != nil {
			return nil, err
		}

		for i := len(rows) - 1; i >= 0; i-- {
			if keep(&rows[i]) {
				kept = append(kept, rows[i])
			}
		}

		end = start
	}

	return kept, nil
}

// windowRows reads fileIDs and keeps their rows inside [from, until).
func (r *Reader) windowRows(
	ctx context.Context, org uuid.UUID, fileIDs []string, from, until time.Time,
) ([]Row, error) {
	rows, err := r.readFiles(ctx, org, fileIDs)
	if err != nil {
		return nil, err
	}

	inWindow := rows[:0]

	for i := range rows {
		if !rows[i].PeriodStart.Before(from) && rows[i].PeriodStart.Before(until) {
			inWindow = append(inWindow, rows[i])
		}
	}

	return inWindow, nil
}

// Find returns the row of the check with the given uid, or nil, plus every row
// of the files read to find it (the day file and the hour file the uid's
// timestamp points to), sorted like Rows, so the caller can pick neighbors. A
// uid that is not a UUIDv7 is not found.
func (r *Reader) Find(ctx context.Context, orgUID, checkUID, uid string) (*Row, []Row, error) {
	org, err := uuid.Parse(orgUID)
	if err != nil {
		return nil, nil, fmt.Errorf("organization uid: %w", err)
	}

	parsed, parseErr := uuid.Parse(uid)
	if parseErr != nil || parsed.Version() != 7 {
		return nil, nil, nil //nolint:nilerr // not a result uid: not found, not an error
	}

	sec, nsec := parsed.Time().UnixTime()
	at := time.Unix(sec, nsec).UTC()

	rows, err := r.readFiles(ctx, org, []string{
		DayFileID(checkUID, at), HourFileID(checkUID, at.Truncate(time.Hour)),
	})
	if err != nil {
		return nil, nil, err
	}

	for i := range rows {
		if rows[i].UID == uid {
			return &rows[i], rows, nil
		}
	}

	return nil, rows, nil
}

// Row returns the row of the check with the given uid, nil when not archived.
func (r *Reader) Row(ctx context.Context, orgUID, checkUID, uid string) (*Row, error) {
	row, _, err := r.Find(ctx, orgUID, checkUID, uid)

	return row, err
}

// windowFileIDs lists the files a read of [from, until) touches: the day file of
// every UTC day of the window, and the hour files of the hours of hours that
// overlap it. Hour files are read only for the hours the caller names: an
// hour file only lives between the compaction of its hour and the compaction
// of its day, which merges it into the day file and deletes it, and during
// that time the hour has an archived hour rollup. Reading the 24 hour files of
// every day instead was 775 storage requests for 31 compacted days, all but 31
// of them misses.
func windowFileIDs(checkUID string, from, until time.Time, hours []time.Time) []string {
	var ids []string

	for day := from.UTC().Truncate(24 * time.Hour); day.Before(until); day = day.Add(24 * time.Hour) {
		ids = append(ids, DayFileID(checkUID, day))
	}

	seen := make(map[time.Time]bool, len(hours))

	for _, hour := range hours {
		hour = hour.UTC().Truncate(time.Hour)
		if seen[hour] || !hour.Before(until) || !hour.Add(time.Hour).After(from) {
			continue
		}

		seen[hour] = true

		ids = append(ids, HourFileID(checkUID, hour))
	}

	return ids
}

// readFiles reads the files in parallel (bounded) and merges their rows by
// uid. The first error wins.
func (r *Reader) readFiles(ctx context.Context, orgUID uuid.UUID, fileIDs []string) ([]Row, error) {
	var (
		mutex sync.Mutex
		all   []Row
	)

	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(readConcurrency)

	for _, fileID := range fileIDs {
		group.Go(func() error {
			rows, err := readFile(gctx, r.storage, orgUID, fileID)
			if err != nil {
				return fmt.Errorf("%s: %w", fileID, err)
			}

			mutex.Lock()
			all = append(all, rows...)
			mutex.Unlock()

			return nil
		})
	}

	if err := group.Wait(); err != nil {
		return nil, err
	}

	return Merge(nil, all), nil
}

// Result converts an archive row back to a raw models.Result of the
// organization: the inverse of RowFromResult. The rollup counters, the
// scan-only check info and the transient diagnostics are not archived.
func (row *Row) Result(orgUID string) (*models.Result, error) {
	metrics, err := jsonMap(row.Metrics)
	if err != nil {
		return nil, fmt.Errorf("metrics of %s: %w", row.UID, err)
	}

	output, err := jsonMap(row.Output)
	if err != nil {
		return nil, fmt.Errorf("output of %s: %w", row.UID, err)
	}

	res := &models.Result{
		UID:             row.UID,
		OrganizationUID: orgUID,
		CheckUID:        row.CheckUID,
		PeriodType:      row.PeriodType,
		PeriodStart:     row.PeriodStart,
		Region:          ptrOf(row.Region),
		WorkerUID:       ptrOf(row.WorkerUID),
		Duration:        ptrOf(row.Duration),
		Metrics:         metrics,
		Output:          output,
		Maintenance:     row.Maintenance,
		CreatedAt:       row.CreatedAt,
	}

	if row.Status.Valid {
		status := int(row.Status.V)
		res.Status = &status
	}

	return res, nil
}

func jsonMap(value sql.Null[string]) (models.JSONMap, error) {
	if !value.Valid {
		return nil, nil //nolint:nilnil // a null column is a nil map
	}

	var out models.JSONMap
	if err := json.Unmarshal([]byte(value.V), &out); err != nil {
		return nil, err
	}

	return out, nil
}

func ptrOf[T any](value sql.Null[T]) *T {
	if !value.Valid {
		return nil
	}

	return &value.V
}

// DeleteBuckets deletes the archive files of the aggregated buckets a history
// reset deleted (issue #1211): the hour file of an hour, the day file and the
// hour files of a day, and the day and hour files of every day of a month. A
// missing file is not an error.
func (r *Reader) DeleteBuckets(
	ctx context.Context, orgUID, checkUID string, buckets []models.CheckHistoryResetBucket,
) error {
	org, err := uuid.Parse(orgUID)
	if err != nil {
		return fmt.Errorf("organization uid: %w", err)
	}

	for i := range buckets {
		start := buckets[i].Start.UTC()

		switch buckets[i].PeriodType {
		case models.PeriodTypeHour:
			if err := r.storage.DeleteFile(ctx, org, filestorage.GroupTypeArchives,
				HourFileID(checkUID, start)); err != nil {
				return fmt.Errorf("delete hour archive: %w", err)
			}
		case models.PeriodTypeDay:
			if err := r.deleteDay(ctx, org, checkUID, start); err != nil {
				return err
			}
		case models.PeriodTypeMonth:
			end := start.AddDate(0, 1, 0)

			for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
				if err := r.deleteDay(ctx, org, checkUID, day); err != nil {
					return err
				}
			}
		}
	}

	return nil
}

// deleteDay deletes the day file of a day and the hour files left under it.
func (r *Reader) deleteDay(ctx context.Context, org uuid.UUID, checkUID string, day time.Time) error {
	if err := r.storage.DeleteFile(ctx, org, filestorage.GroupTypeArchives, DayFileID(checkUID, day)); err != nil {
		return fmt.Errorf("delete day archive: %w", err)
	}

	if _, err := r.storage.DeletePrefix(ctx, org, filestorage.GroupTypeArchives,
		HourDirPrefix(checkUID, day)); err != nil {
		return fmt.Errorf("delete hour archives: %w", err)
	}

	return nil
}
