package archive_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/archive"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
	"github.com/fclairamb/solidping/server/internal/handlers/filestorage/localfs"
)

const readerCheck = "check-1"

// v7At returns a UUIDv7 whose embedded timestamp is at.
func v7At(t *testing.T, at time.Time) string {
	t.Helper()

	var id uuid.UUID

	ms := uint64(at.UnixMilli())
	for i := range 6 {
		id[i] = byte(ms >> (8 * (5 - i)))
	}

	id[6] = 0x70
	id[8] = 0x80
	id[7] = byte(ms) ^ 0x5a
	id[9] = byte(ms >> 3)

	return id.String()
}

func readerResult(t *testing.T, checkUID string, at time.Time) *models.Result {
	t.Helper()

	res := rawResult(v7At(t, at), at)
	res.CheckUID = checkUID
	res.Output = models.JSONMap{"error": "boom " + at.Format(time.TimeOnly)}

	return res
}

func archiveHour(t *testing.T, a archive.Archiver, org uuid.UUID, hour time.Time, results ...*models.Result) {
	t.Helper()
	require.NoError(t, a.Archive(t.Context(), org.String(), readerCheck, models.PeriodTypeHour, hour, results))
}

func uids(rows []archive.Row) []string {
	out := make([]string, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].UID)
	}

	return out
}

func TestReaderRowsInsideOneDayFile(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	a, b, c := readerResult(t, readerCheck, day.Add(3*time.Hour+time.Minute)),
		readerResult(t, readerCheck, day.Add(3*time.Hour+2*time.Minute)),
		readerResult(t, readerCheck, day.Add(5*time.Hour))

	archiver := archive.New(storage)
	archiveHour(t, archiver, org, day.Add(3*time.Hour), a, b)
	archiveHour(t, archiver, org, day.Add(5*time.Hour), c)
	r.NoError(archiver.Archive(t.Context(), org.String(), readerCheck, models.PeriodTypeDay, day,
		[]*models.Result{{UID: "hour-rollup"}}))

	reader := archive.NewReader(storage)
	oneDay := archive.Files{Days: []time.Time{day}}

	rows, err := reader.Rows(t.Context(), org.String(), readerCheck, day.Add(3*time.Hour), day.Add(4*time.Hour), oneDay)
	r.NoError(err)
	r.Equal([]string{a.UID, b.UID}, uids(rows), "the window is [from, to), sorted")

	rows, err = reader.Rows(t.Context(), org.String(), readerCheck, day, day.Add(24*time.Hour), oneDay)
	r.NoError(err)
	r.Equal([]string{a.UID, b.UID, c.UID}, uids(rows))
	r.JSONEq(`{"error":"boom 03:01:00"}`, rows[0].Output.V)
}

func TestReaderRowsAcrossTwoDays(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	day1 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)
	late := readerResult(t, readerCheck, day1.Add(23*time.Hour+30*time.Minute))
	early := readerResult(t, readerCheck, day2.Add(30*time.Minute))
	outside := readerResult(t, readerCheck, day2.Add(2*time.Hour))

	archiver := archive.New(storage)
	archiveHour(t, archiver, org, day1.Add(23*time.Hour), late)
	archiveHour(t, archiver, org, day2, early)
	archiveHour(t, archiver, org, day2.Add(2*time.Hour), outside)
	r.NoError(archiver.Archive(t.Context(), org.String(), readerCheck, models.PeriodTypeDay, day1,
		[]*models.Result{{UID: "hour-rollup"}}))

	rows, err := archive.NewReader(storage).Rows(
		t.Context(), org.String(), readerCheck, day1.Add(23*time.Hour), day2.Add(time.Hour),
		archive.Files{Days: []time.Time{day1, day2}, Hours: []time.Time{day2, day2.Add(2 * time.Hour)}})
	r.NoError(err)
	r.Equal([]string{late.UID, early.UID}, uids(rows))
}

func TestReaderRowsMergesDayAndLateHourFile(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	first := readerResult(t, readerCheck, day.Add(time.Hour+time.Minute))
	second := readerResult(t, readerCheck, day.Add(time.Hour+2*time.Minute))
	lateRow := readerResult(t, readerCheck, day.Add(time.Hour+3*time.Minute))

	archiver := archive.New(storage)
	archiveHour(t, archiver, org, day.Add(time.Hour), first, second)
	r.NoError(archiver.Archive(t.Context(), org.String(), readerCheck, models.PeriodTypeDay, day,
		[]*models.Result{{UID: "hour-rollup"}}))
	// A late row re-creates the hour file, which also repeats `second`.
	archiveHour(t, archiver, org, day.Add(time.Hour), second, lateRow)

	rows, err := archive.NewReader(storage).Rows(
		t.Context(), org.String(), readerCheck, day, day.Add(24*time.Hour),
		archive.Files{Days: []time.Time{day}, Hours: []time.Time{day.Add(time.Hour)}})
	r.NoError(err)
	r.Equal([]string{first.UID, second.UID, lateRow.UID}, uids(rows), "merged by uid, no duplicate")
}

func TestReaderHoursOnly(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	hour := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	res := readerResult(t, readerCheck, hour.Add(time.Minute))
	archiveHour(t, archive.New(storage), org, hour, res)

	rows, err := archive.NewReader(storage).Rows(
		t.Context(), org.String(), readerCheck, hour, hour.Add(time.Hour), archive.Files{Hours: []time.Time{hour}})
	r.NoError(err)
	r.Equal([]string{res.UID}, uids(rows))
}

func TestReaderNoFileIsNoRows(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	reader := archive.NewReader(localfs.New(t.TempDir()))
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	rows, err := reader.Rows(t.Context(), uuid.NewString(), readerCheck, day, day.Add(48*time.Hour),
		archive.Files{Days: []time.Time{day, day.Add(24 * time.Hour)}, Hours: []time.Time{day}})
	r.NoError(err)
	r.Empty(rows)

	row, err := reader.Row(t.Context(), uuid.NewString(), readerCheck, v7At(t, day))
	r.NoError(err)
	r.Nil(row)
}

func TestReaderCorruptFileIsAnError(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	hour := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	junk := []byte("this is not a vortex file")

	_, err := storage.WriteFile(t.Context(), org, filestorage.GroupTypeArchives,
		archive.HourFileID(readerCheck, hour), bytes.NewReader(junk),
		filestorage.FileMetadata{Size: int64(len(junk))})
	r.NoError(err)

	_, err = archive.NewReader(storage).Rows(
		t.Context(), org.String(), readerCheck, hour, hour.Add(time.Hour), archive.Files{Hours: []time.Time{hour}})
	r.Error(err)
}

func TestReaderRowByUID(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	hour := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	res := readerResult(t, readerCheck, hour.Add(time.Minute))
	other := readerResult(t, "check-2", hour.Add(2*time.Minute))
	archiver := archive.New(storage)
	archiveHour(t, archiver, org, hour, res)
	r.NoError(archiver.Archive(t.Context(), org.String(), "check-2", models.PeriodTypeHour, hour,
		[]*models.Result{other}))

	reader := archive.NewReader(storage)

	row, err := reader.Row(t.Context(), org.String(), readerCheck, res.UID)
	r.NoError(err)
	r.NotNil(row)

	converted, err := row.Result(org.String())
	r.NoError(err)
	r.Equal(res.UID, converted.UID)
	r.Equal(org.String(), converted.OrganizationUID)
	r.Equal(models.PeriodTypeRaw, converted.PeriodType)
	r.Equal("boom 08:01:00", converted.Output["error"])
	r.Equal(int(models.ResultStatusUp), *converted.Status)

	row, err = reader.Row(t.Context(), org.String(), readerCheck, v7At(t, hour.Add(5*time.Minute)))
	r.NoError(err)
	r.Nil(row, "unknown uid")

	row, err = reader.Row(t.Context(), org.String(), readerCheck, other.UID)
	r.NoError(err)
	r.Nil(row, "a uid of another check is not found")

	row, err = reader.Row(t.Context(), uuid.NewString(), readerCheck, res.UID)
	r.NoError(err)
	r.Nil(row, "a uid of another org is not found")
}

func TestReaderFromConfigDisabledIsNil(t *testing.T) {
	t.Parallel()

	reader, err := archive.ReaderFromConfig(&config.Config{})
	require.NoError(t, err)
	require.Nil(t, reader)
}

func TestReaderFromConfigEnabled(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	localfs.Register()

	cfg := &config.Config{}
	cfg.Archive.Enabled = true
	cfg.FileStorage.Type = "local"
	cfg.FileStorage.LocalRoot = t.TempDir()

	reader, err := archive.ReaderFromConfig(cfg)
	r.NoError(err)
	r.NotNil(reader)

	cfg.FileStorage.Type = "no-such-backend"

	reader, err = archive.ReaderFromConfig(cfg)
	r.Error(err)
	r.Contains(err.Error(), "archive storage")
	r.Nil(reader)

	reader, err = archive.ReaderFromConfig(nil)
	r.NoError(err)
	r.Nil(reader)
}

func TestReaderInvalidInputs(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	reader := archive.NewReader(localfs.New(t.TempDir()))
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	_, err := reader.Rows(t.Context(), "not-a-uuid", readerCheck, day, day.Add(time.Hour), archive.Files{})
	r.ErrorContains(err, "organization uid")

	rows, err := reader.Rows(t.Context(), uuid.NewString(), readerCheck, day, day, archive.Files{})
	r.NoError(err)
	r.Empty(rows, "an empty or inverted window has no rows")

	_, _, err = reader.Find(t.Context(), "not-a-uuid", readerCheck, v7At(t, day))
	r.ErrorContains(err, "organization uid")

	row, rowsRead, err := reader.Find(t.Context(), uuid.NewString(), readerCheck, "not-a-uuid")
	r.NoError(err)
	r.Nil(row)
	r.Nil(rowsRead)

	row, _, err = reader.Find(t.Context(), uuid.NewString(), readerCheck, uuid.NewString())
	r.NoError(err)
	r.Nil(row, "a v4 uid is not a result uid")
}

func TestReaderFindCorruptFileIsAnError(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	hour := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	junk := []byte("this is not a vortex file")

	_, err := storage.WriteFile(t.Context(), org, filestorage.GroupTypeArchives,
		archive.HourFileID(readerCheck, hour), bytes.NewReader(junk),
		filestorage.FileMetadata{Size: int64(len(junk))})
	r.NoError(err)

	_, err = archive.NewReader(storage).Row(t.Context(), org.String(), readerCheck, v7At(t, hour.Add(time.Minute)))
	r.Error(err)
}

func TestRowResultRejectsInvalidJSON(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	good := sql.Null[string]{V: `{"a":1}`, Valid: true}
	bad := sql.Null[string]{V: `{not json`, Valid: true}

	_, err := (&archive.Row{UID: "u1", Metrics: bad, Output: good}).Result("org")
	r.ErrorContains(err, "metrics of u1")

	_, err = (&archive.Row{UID: "u2", Metrics: good, Output: bad}).Result("org")
	r.ErrorContains(err, "output of u2")
}

func TestReaderDeleteBuckets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	storage := localfs.New(t.TempDir())
	org := uuid.New()
	archiver := archive.New(storage)
	reader := archive.NewReader(storage)

	october := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	dayInOctober := october.AddDate(0, 0, 14)
	novemberDay := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	keptDay := novemberDay.AddDate(0, 0, 1)
	lateHour := novemberDay.AddDate(0, 0, 2).Add(4 * time.Hour)
	keptHour := lateHour.Add(time.Hour)

	for _, day := range []time.Time{dayInOctober, novemberDay, keptDay} {
		archiveHour(t, archiver, org, day.Add(time.Hour), readerResult(t, readerCheck, day.Add(time.Hour+time.Minute)))
		r.NoError(archiver.Archive(t.Context(), org.String(), readerCheck, models.PeriodTypeDay, day,
			[]*models.Result{{UID: "hour-rollup"}}))
	}

	archiveHour(t, archiver, org, lateHour, readerResult(t, readerCheck, lateHour.Add(time.Minute)))
	archiveHour(t, archiver, org, keptHour, readerResult(t, readerCheck, keptHour.Add(time.Minute)))

	exists := func(fileID string) bool {
		rc, _, err := storage.ReadFile(t.Context(), org, filestorage.GroupTypeArchives, fileID)
		if err != nil {
			return false
		}

		_ = rc.Close()

		return true
	}

	r.True(exists(archive.DayFileID(readerCheck, dayInOctober)))

	r.NoError(reader.DeleteBuckets(t.Context(), org.String(), readerCheck, []models.CheckHistoryResetBucket{
		{PeriodType: models.PeriodTypeMonth, Start: october},
		{PeriodType: models.PeriodTypeDay, Start: novemberDay},
		{PeriodType: models.PeriodTypeHour, Start: lateHour},
		// A bucket with no file is not an error.
		{PeriodType: models.PeriodTypeHour, Start: lateHour.Add(-time.Hour)},
	}))

	r.False(exists(archive.DayFileID(readerCheck, dayInOctober)), "a day of a deleted month goes")
	r.False(exists(archive.DayFileID(readerCheck, novemberDay)), "a deleted day goes")
	r.False(exists(archive.HourFileID(readerCheck, lateHour)), "a deleted hour goes")
	r.True(exists(archive.DayFileID(readerCheck, keptDay)))
	r.True(exists(archive.HourFileID(readerCheck, keptHour)))

	r.Error(reader.DeleteBuckets(t.Context(), "not-a-uuid", readerCheck, nil))
}

// failingStorage wraps a storage and fails the deletions on demand.
type failingStorage struct {
	filestorage.FileStorage

	failFile   bool
	failPrefix bool
}

var errStorageDown = errors.New("storage down")

func (s *failingStorage) DeleteFile(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
) error {
	if s.failFile {
		return errStorageDown
	}

	return s.FileStorage.DeleteFile(ctx, orgUID, group, fileID)
}

func (s *failingStorage) DeletePrefix(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, prefix string,
) (int, error) {
	if s.failPrefix {
		return 0, errStorageDown
	}

	return s.FileStorage.DeletePrefix(ctx, orgUID, group, prefix)
}

func TestReaderDeleteBuckets_StorageErrors(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		storage *failingStorage
		bucket  models.CheckHistoryResetBucket
		wantErr string
	}{
		{
			"hour file", &failingStorage{failFile: true},
			models.CheckHistoryResetBucket{PeriodType: models.PeriodTypeHour, Start: day},
			"delete hour archive",
		},
		{
			"day file", &failingStorage{failFile: true},
			models.CheckHistoryResetBucket{PeriodType: models.PeriodTypeDay, Start: day},
			"delete day archive",
		},
		{
			"day hours", &failingStorage{failPrefix: true},
			models.CheckHistoryResetBucket{PeriodType: models.PeriodTypeDay, Start: day},
			"delete hour archives",
		},
		{
			"month day", &failingStorage{failFile: true},
			models.CheckHistoryResetBucket{PeriodType: models.PeriodTypeMonth, Start: day},
			"delete day archive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.storage.FileStorage = localfs.New(t.TempDir())
			reader := archive.NewReader(tt.storage)

			err := reader.DeleteBuckets(t.Context(), uuid.NewString(), readerCheck,
				[]models.CheckHistoryResetBucket{tt.bucket})
			require.ErrorIs(t, err, errStorageDown)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}
