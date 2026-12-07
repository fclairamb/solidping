package archive_test

import (
	"context"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
)

// countingStorage records the file ids read from a storage.
type countingStorage struct {
	filestorage.FileStorage

	mutex sync.Mutex
	reads []string
}

func (s *countingStorage) ReadFile(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
) (io.ReadCloser, *filestorage.FileMetadata, error) {
	s.mutex.Lock()
	s.reads = append(s.reads, fileID)
	s.mutex.Unlock()

	return s.FileStorage.ReadFile(ctx, orgUID, group, fileID)
}

// take returns the files read since the last call, sorted.
func (s *countingStorage) take() []string {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	reads := slices.Sorted(slices.Values(s.reads))
	s.reads = nil

	return reads
}

// TestReaderRowsReadsOnlyDeclaredFiles: a 31-day window of compacted days
// reads one file per declared day, not the 775 day and hour files of the
// window (spec 2026-12-07-03).
func TestReaderRowsReadsOnlyDeclaredFiles(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := &countingStorage{FileStorage: localfs.New(t.TempDir())}
	org := uuid.New()
	first := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	archiver := archive.New(storage)

	want := make([]string, 0, 31)
	days := make([]time.Time, 0, 31)

	for i := range 31 {
		day := first.AddDate(0, 0, i)
		res := readerResult(t, readerCheck, day.Add(12*time.Hour))
		archiveHour(t, archiver, org, day.Add(12*time.Hour), res)
		r.NoError(archiver.Archive(t.Context(), org.String(), readerCheck, models.PeriodTypeDay, day,
			[]*models.Result{{UID: "hour-rollup"}}))

		want = append(want, res.UID)
		days = append(days, day)
	}

	reader := archive.NewReader(storage)
	until := first.AddDate(0, 0, 31)
	storage.take()

	rows, err := reader.Rows(t.Context(), org.String(), readerCheck, first, until, archive.Files{Days: days})
	r.NoError(err)
	r.Equal(want, uids(rows))
	r.Len(storage.take(), 31, "one day file per declared day, no hour file (was 775)")

	// An undeclared day is not read: no storage call at all.
	rows, err = reader.Rows(t.Context(), org.String(), readerCheck, first, until, archive.Files{})
	r.NoError(err)
	r.Empty(rows)
	r.Empty(storage.take())

	// A declared hour of a day not compacted yet is read, once even when named
	// twice; files outside the window are not.
	day := until
	late := readerResult(t, readerCheck, day.Add(3*time.Hour))
	archiveHour(t, archiver, org, day.Add(3*time.Hour), late)
	storage.take()

	rows, err = reader.Rows(t.Context(), org.String(), readerCheck, day, day.AddDate(0, 0, 1), archive.Files{
		Days:  []time.Time{first, day},
		Hours: []time.Time{day.Add(3 * time.Hour), day.Add(3*time.Hour + 30*time.Minute), first.Add(time.Hour)},
	})
	r.NoError(err)
	r.Equal([]string{late.UID}, uids(rows))
	r.Equal([]string{
		archive.DayFileID(readerCheck, day), archive.HourFileID(readerCheck, day.Add(3*time.Hour)),
	}, storage.take())
}
