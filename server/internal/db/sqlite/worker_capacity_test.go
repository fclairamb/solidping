package sqlite

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

func intp(v int) *int { return &v }

// TestWorkerCapacityRoundTrip: NULL (a worker that predates the field) and a
// reported capacity stay two different answers, and a later registration that
// reports nothing never erases a known one (spec 2026-12-08-01).
func TestWorkerCapacityRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc := newCapDB(t)
	ctx := t.Context()
	region := "eu"

	legacy, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: "cap-legacy", Name: "legacy", Region: &region,
	})
	r.NoError(err)
	r.Nil(reloadVer(ctx, t, svc, legacy.UID).PoolSize)

	slug := "cap-modern"
	first, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug, Region: &region,
		PoolSize: intp(25), FastLaneReserved: intp(5), MaxPoolHint: intp(80),
	})
	r.NoError(err)

	got := reloadVer(ctx, t, svc, first.UID)
	r.Equal(25, *got.PoolSize)
	r.Equal(5, *got.FastLaneReserved)
	r.Equal(80, *got.MaxPoolHint)

	// Re-register with a new pool: updated. Without capacity: kept.
	_, err = svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug, Region: &region,
		PoolSize: intp(40), FastLaneReserved: intp(5),
	})
	r.NoError(err)
	got = reloadVer(ctx, t, svc, first.UID)
	r.Equal(40, *got.PoolSize)
	r.Nil(got.MaxPoolHint)

	_, err = svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug, Region: &region,
	})
	r.NoError(err)
	r.Equal(40, *reloadVer(ctx, t, svc, first.UID).PoolSize)
}

// TestCheckPhaseOffsetRoundTrip: the stored phase survives a write and a read;
// an untouched check keeps NULL (hash phase).
func TestCheckPhaseOffsetRoundTrip(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc := newCapDB(t)
	ctx := t.Context()

	org := models.NewOrganization("phaseacme", "Phase Acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	plain := models.NewCheck(org.UID, "plain", "http")
	plain.Period = timeutils.Duration(time.Minute)
	r.NoError(svc.CreateCheck(ctx, plain))

	moved := models.NewCheck(org.UID, "moved", "http")
	moved.Period = timeutils.Duration(time.Minute)
	source, at := "auto", time.Now().Truncate(time.Second)
	moved.PhaseOffset, moved.PhaseOffsetSource, moved.PhaseOffsetMovedAt = intp(42), &source, &at
	r.NoError(svc.CreateCheck(ctx, moved))

	got, err := svc.GetCheck(ctx, org.UID, plain.UID)
	r.NoError(err)
	r.Nil(got.PhaseOffset)
	r.Nil(got.PhaseOffsetDuration())

	got, err = svc.GetCheck(ctx, org.UID, moved.UID)
	r.NoError(err)
	r.Equal(42, *got.PhaseOffset)
	r.Equal("auto", *got.PhaseOffsetSource)
	r.WithinDuration(at, *got.PhaseOffsetMovedAt, time.Second)
	r.Equal(42*time.Second, *got.PhaseOffsetDuration())
}
