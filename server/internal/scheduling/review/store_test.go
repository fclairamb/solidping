package review_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

func TestLatest(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	// Nothing yet.
	r.Nil(review.Latest(ctx, dbSvc.DB()))

	insert := func(status models.JobStatus, output models.JSONMap, age time.Duration) {
		job := models.NewJob(nil, review.JobType)
		job.Status = status
		job.Output = output
		job.UpdatedAt = time.Now().Add(-age)
		job.CreatedAt = job.UpdatedAt
		r.NoError(dbSvc.CreateJob(ctx, job))
	}

	// A success without output, a failure, and an output without a date are
	// all ignored.
	insert(models.JobStatusSuccess, nil, 100*time.Hour)
	insert(models.JobStatusFailed, models.JSONMap{"ranAt": time.Now()}, 100*time.Hour)
	insert(models.JobStatusSuccess, models.JSONMap{"applySpread": true}, 100*time.Hour)
	r.Nil(review.Latest(ctx, dbSvc.DB()))

	older := review.Result{RanAt: time.Now().Add(-48 * time.Hour), Regions: []review.RegionResult{{Region: "old"}}}
	newer := review.Result{
		RanAt: time.Now().Add(-time.Hour), ApplySpread: true,
		Regions: []review.RegionResult{{Region: "eu", QuietSeconds: []int{3, 9}}},
	}

	toMap := func(res review.Result) models.JSONMap {
		raw, err := json.Marshal(res)
		r.NoError(err)

		var m models.JSONMap
		r.NoError(json.Unmarshal(raw, &m))

		return m
	}

	insert(models.JobStatusSuccess, toMap(older), 48*time.Hour)
	insert(models.JobStatusSuccess, toMap(newer), time.Hour)

	got := review.Latest(ctx, dbSvc.DB())
	r.NotNil(got)
	r.Equal("eu", got.Regions[0].Region)
	r.Equal([]int{3, 9}, got.QuietFor("eu"))
	r.Nil(got.QuietFor("nowhere"))

	var none *review.Result
	r.Nil(none.QuietFor("eu"))
}

func TestQuietAndReschedule(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	var prof review.Profile
	for i := range prof {
		prof[i] = 1
	}

	prof[7], prof[3], prof[20] = 0, 0.5, 0.2
	r.Equal([]int{7, 20, 3}, review.QuietSeconds(&prof, 3))
	r.Len(review.QuietSeconds(&prof, 99999), review.WindowSeconds)

	sec, ok := review.PickQuiet([]int{125, 7}, 0, time.Minute)
	r.True(ok)
	r.Equal(5, sec) // 125 mod 60

	sec, ok = review.PickQuiet([]int{125, 7}, 1, time.Minute)
	r.True(ok)
	r.Equal(7, sec)

	_, ok = review.PickQuiet(nil, 1, time.Minute)
	r.False(ok)
	_, ok = review.PickQuiet([]int{1}, 1, 5*time.Second)
	r.False(ok, "a period under 10 s keeps its hash phase")

	now := time.Now()
	cur := now.Add(30 * time.Second)
	win := 6 * time.Second

	r.True(review.ShouldReschedule(&cur, cur.Add(4*time.Second), now, win))
	r.True(review.ShouldReschedule(&cur, cur.Add(-4*time.Second), now, win))
	r.False(review.ShouldReschedule(&cur, cur.Add(20*time.Second), now, win), "beyond the window: keep the pending run")
	r.False(review.ShouldReschedule(&cur, now.Add(-time.Second), now, win), "never into the past")
	r.False(review.ShouldReschedule(nil, cur, now, win))
}
