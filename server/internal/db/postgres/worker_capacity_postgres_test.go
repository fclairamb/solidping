package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

func intpPG(v int) *int { return &v }

// TestWorkerCapacityAndPhaseOffset_Postgres is the Postgres half of the
// round-trip proof for spec 2026-12-08-01: the worker capacity columns and the
// check phase offset columns, NULL versus reported.
func TestWorkerCapacityAndPhaseOffset_Postgres(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc := newVerPG(t)
	ctx := t.Context()
	region := "eu-west-1"

	legacy, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: "cap-legacy", Name: "legacy", Region: &region,
	})
	r.NoError(err)
	r.Nil(reloadVerPG(ctx, t, svc, legacy.UID).PoolSize)

	slug := "cap-modern"
	first, err := svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug, Region: &region,
		PoolSize: intpPG(25), FastLaneReserved: intpPG(5), MaxPoolHint: intpPG(80),
	})
	r.NoError(err)

	got := reloadVerPG(ctx, t, svc, first.UID)
	r.Equal(25, *got.PoolSize)
	r.Equal(80, *got.MaxPoolHint)

	_, err = svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug, Region: &region, PoolSize: intpPG(40),
	})
	r.NoError(err)
	r.Equal(40, *reloadVerPG(ctx, t, svc, first.UID).PoolSize)

	_, err = svc.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: uuid.New().String(), Slug: slug, Name: slug, Region: &region,
	})
	r.NoError(err)
	r.Equal(40, *reloadVerPG(ctx, t, svc, first.UID).PoolSize)

	org := models.NewOrganization("phaseacme", "Phase Acme")
	r.NoError(svc.CreateOrganization(ctx, org))

	moved := models.NewCheck(org.UID, "moved", "http")
	moved.Period = timeutils.Duration(time.Minute)
	source, at := "auto", time.Now().Truncate(time.Second)
	moved.PhaseOffset, moved.PhaseOffsetSource, moved.PhaseOffsetMovedAt = intpPG(42), &source, &at
	r.NoError(svc.CreateCheck(ctx, moved))

	check, err := svc.GetCheck(ctx, org.UID, moved.UID)
	r.NoError(err)
	r.Equal(42, *check.PhaseOffset)
	r.Equal("auto", *check.PhaseOffsetSource)
	r.WithinDuration(at, *check.PhaseOffsetMovedAt, time.Second)
}
