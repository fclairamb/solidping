package checks

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

func TestPlaceNewCheck(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	svc := &Service{db: dbSvc}
	newCheck := func(checkType, uid string, period time.Duration, regions ...string) *models.Check {
		c := models.NewCheck("org", "slug", checkType)
		c.UID = uid
		c.Period = timeutils.Duration(period)
		c.Regions = regions

		return c
	}

	// No review has run: the hash phase stays.
	c := newCheck("http", "u1", time.Minute)
	svc.placeNewCheck(ctx, c)
	r.Nil(c.PhaseOffset)

	raw, err := json.Marshal(review.Result{
		RanAt: time.Now(),
		Regions: []review.RegionResult{
			{Region: review.NoRegion, QuietSeconds: []int{125}},
			{Region: "eu", QuietSeconds: []int{7}},
		},
	})
	r.NoError(err)

	var out models.JSONMap
	r.NoError(json.Unmarshal(raw, &out))

	job := models.NewJob(nil, review.JobType)
	job.Status = models.JobStatusSuccess
	job.Output = out
	r.NoError(dbSvc.CreateJob(ctx, job))

	// A region-less check lands on a quiet second folded into its period.
	c = newCheck("http", "u1", time.Minute)
	svc.placeNewCheck(ctx, c)
	r.Equal(5, *c.PhaseOffset)
	r.Equal("auto", *c.PhaseOffsetSource)

	// The first region's profile is the one that counts.
	c = newCheck("http", "u2", time.Minute, "eu")
	svc.placeNewCheck(ctx, c)
	r.Equal(7, *c.PhaseOffset)

	// Excluded: passive, period under 10 s, already placed, no hint region.
	passive := newCheck("heartbeat", "u3", time.Minute)
	svc.placeNewCheck(ctx, passive)
	r.Nil(passive.PhaseOffset)

	fast := newCheck("http", "u4", 5*time.Second)
	svc.placeNewCheck(ctx, fast)
	r.Nil(fast.PhaseOffset)

	placed := newCheck("http", "u5", time.Minute)
	keep := 3
	placed.PhaseOffset = &keep
	svc.placeNewCheck(ctx, placed)
	r.Equal(3, *placed.PhaseOffset)

	other := newCheck("http", "u6", time.Minute, "us")
	svc.placeNewCheck(ctx, other)
	r.Nil(other.PhaseOffset)
}
