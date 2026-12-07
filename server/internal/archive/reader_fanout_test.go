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

// countingStorage records the file ids read from a storage, and fails the
// reads when fail is set.
type countingStorage struct {
	filestorage.FileStorage

	mutex sync.Mutex
	reads []string
	fail  bool
}

func (s *countingStorage) ReadFile(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
) (io.ReadCloser, *filestorage.FileMetadata, error) {
	s.mutex.Lock()
	s.reads = append(s.reads, fileID)
	s.mutex.Unlock()

	if s.fail {
		return nil, nil, errStorageDown
	}

	return s.FileStorage.ReadFile(ctx, orgUID, group, fileID)
}

func (s *countingStorage) count() int {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	n := len(s.reads)
	s.reads = nil

	return n
}

// compactedDays archives one result at 12:00 of each of the n days from first
// and compacts each day: day files only, as the archive holds them once the
// day step ran. It returns the uids, oldest first.
func compactedDays(t *testing.T, storage filestorage.FileStorage, org uuid.UUID, first time.Time, n int) []string {
	t.Helper()

	archiver := archive.New(storage)
	out := make([]string, 0, n)

	for i := range n {
		day := first.AddDate(0, 0, i)
		res := readerResult(t, readerCheck, day.Add(12*time.Hour))
		archiveHour(t, archiver, org, day.Add(12*time.Hour), res)
		require.NoError(t, archiver.Archive(t.Context(), org.String(), readerCheck, models.PeriodTypeDay, day,
			[]*models.Result{{UID: "hour-rollup"}}))

		out = append(out, res.UID)
	}

	return out
}

func TestReaderRowsReadsOneFilePerCompactedDay(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := &countingStorage{FileStorage: localfs.New(t.TempDir())}
	org := uuid.New()
	first := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	want := compactedDays(t, storage, org, first, 31)

	reader := archive.NewReader(storage)
	storage.count()

	rows, err := reader.Rows(t.Context(), org.String(), readerCheck, first, first.AddDate(0, 0, 31), nil)
	r.NoError(err)
	r.Equal(want, uids(rows))
	r.Equal(31, storage.count(), "one day file per day, no hour file of a compacted day (was 775)")

	// A day not compacted yet (hour files only) is read through its hour files.
	day := first.AddDate(0, 0, 31)
	res := readerResult(t, readerCheck, day.Add(3*time.Hour))
	archiveHour(t, archive.New(storage), org, day.Add(3*time.Hour), res)
	storage.count()

	rows, err = reader.Rows(t.Context(), org.String(), readerCheck, day, day.AddDate(0, 0, 1),
		[]time.Time{day.Add(3 * time.Hour), day.Add(3*time.Hour + 30*time.Minute)})
	r.NoError(err)
	r.Equal([]string{res.UID}, uids(rows))
	r.Equal(2, storage.count(), "the day file and the one hinted hour file, named twice")
}

func TestReaderFileCeilingCheckedBeforeStorage(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := &countingStorage{FileStorage: localfs.New(t.TempDir())}
	reader := archive.NewReader(storage)
	org := uuid.NewString()
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	var tooMany *archive.TooManyFilesError

	_, err := reader.Rows(t.Context(), org, readerCheck, from, from.AddDate(0, 0, 401), nil)
	r.ErrorAs(err, &tooMany)
	r.Equal(401, tooMany.Files)
	r.Equal(400, tooMany.Limit)
	r.Contains(tooMany.Error(), "401 archive files, the limit is 400")

	hours := []time.Time{from.Add(time.Hour)}
	_, err = reader.Newest(t.Context(), org, readerCheck, from, from.AddDate(0, 0, 400), hours, 10,
		func(*archive.Row) bool { return true })
	r.ErrorAs(err, &tooMany)
	r.Equal(401, tooMany.Files, "the hinted hour files count too")
	r.Zero(storage.count(), "refused before any storage call")

	rows, err := reader.Rows(t.Context(), org, readerCheck, from, from.AddDate(0, 0, 400), nil)
	r.NoError(err)
	r.Empty(rows)
	r.Equal(400, storage.count(), "just under the ceiling is read")
}

func TestReaderNewestWalksOnlyTheDaysAPageNeeds(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := &countingStorage{FileStorage: localfs.New(t.TempDir())}
	org := uuid.New()
	first := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	all := compactedDays(t, storage, org, first, 10)
	until := first.AddDate(0, 0, 10)
	reader := archive.NewReader(storage)
	keepAll := func(*archive.Row) bool { return true }

	storage.count()

	// Steps of 1 then 2 days: 3 rows, more than the limit of 1, stop.
	rows, err := reader.Newest(t.Context(), org.String(), readerCheck, first, until, nil, 1, keepAll)
	r.NoError(err)
	r.Equal([]string{all[9], all[8], all[7]}, uids(rows), "newest first")
	r.Equal(3, storage.count(), "three day files, not the whole window")

	// A mid-day end: the first step is the partial day.
	rows, err = reader.Newest(t.Context(), org.String(), readerCheck, first.Add(13*time.Hour),
		first.AddDate(0, 0, 2).Add(6*time.Hour), nil, 5, keepAll)
	r.NoError(err)
	r.Equal([]string{all[1]}, uids(rows), "day 0's row is before from, day 2's after the end")

	// keep filters; with no match, the walk covers the whole window once.
	storage.count()

	rows, err = reader.Newest(t.Context(), org.String(), readerCheck, first, until, nil, 1,
		func(row *archive.Row) bool { return row.UID == all[0] })
	r.NoError(err)
	r.Equal([]string{all[0]}, uids(rows))

	reads := storage.reads
	r.Equal(10, storage.count(), "every day file read exactly once")
	r.Len(slices.Compact(slices.Sorted(slices.Values(reads))), 10)

	_, err = reader.Newest(t.Context(), "not-a-uuid", readerCheck, first, until, nil, 1, keepAll)
	r.ErrorContains(err, "organization uid")

	rows, err = reader.Newest(t.Context(), org.String(), readerCheck, until, until, nil, 1, keepAll)
	r.NoError(err)
	r.Empty(rows, "an empty window reads nothing")

	storage.fail = true
	_, err = reader.Newest(t.Context(), org.String(), readerCheck, first, until, nil, 1, keepAll)
	r.ErrorIs(err, errStorageDown)
}
