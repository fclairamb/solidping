package auth

// The org availability.exclude_maintenance switch (spec 2026-12-09-01): GET
// returns true when unset, PATCH stores it and an omitted field leaves it alone.

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestOrgSettingsAvailabilityExcludeMaintenance(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestService(t)

	org := models.NewOrganization("avail-maint-a", "Avail Maint A")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	got, err := svc.GetOrgSettings(ctx, org.Slug)
	r.NoError(err)
	r.True(got.AvailabilityExcludeMaintenance, "absent means on")

	off := false
	updated, err := svc.UpdateOrgSettings(ctx, org.Slug, UpdateOrgSettingsRequest{AvailabilityExcludeMaintenance: &off})
	r.NoError(err)
	r.False(updated.AvailabilityExcludeMaintenance)

	param, err := dbSvc.GetOrgParameter(ctx, org.UID, models.ParamKeyAvailabilityExcludeMaintenance)
	r.NoError(err)
	r.NotNil(param)

	tracing := true
	untouched, err := svc.UpdateOrgSettings(ctx, org.Slug, UpdateOrgSettingsRequest{TracerouteOnFailure: &tracing})
	r.NoError(err)
	r.False(untouched.AvailabilityExcludeMaintenance, "omitting the field leaves it alone")

	on := true
	back, err := svc.UpdateOrgSettings(ctx, org.Slug, UpdateOrgSettingsRequest{AvailabilityExcludeMaintenance: &on})
	r.NoError(err)
	r.True(back.AvailabilityExcludeMaintenance)
}

var errSetParamBoom = errors.New("set parameter down")

type setParamFailingDB struct {
	db.Service
}

func (setParamFailingDB) SetOrgParameter(context.Context, string, string, any, bool) error {
	return errSetParamBoom
}

func TestOrgSettingsAvailabilityExcludeMaintenance_SetFails(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestService(t)

	org := models.NewOrganization("avail-maint-err", "Avail Maint Err")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc.db = setParamFailingDB{Service: dbSvc}

	off := false
	_, err := svc.UpdateOrgSettings(ctx, org.Slug, UpdateOrgSettingsRequest{AvailabilityExcludeMaintenance: &off})
	r.ErrorIs(err, errSetParamBoom)
}
