package orgparams_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/orgparams"
)

// The audit retention of an organization (spec 2026-12-16-32) is an org
// parameter, but an owner-only one: the admin parameters API must neither read
// nor write it, or the owner gate of the settings route is bypassed.
func TestOrgParametersCannotReachTheAuditRetention(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))
	r.NoError(dbSvc.SetOrgParameter(ctx, org.UID, audit.ParamKeyRetentionDays, 730, false))

	svc := orgparams.NewService(dbSvc)

	list, err := svc.List(ctx, org.Slug)
	r.NoError(err)

	for _, param := range list.Data {
		r.NotEqual(audit.ParamKeyRetentionDays, param.Key, "never listed")
	}

	_, err = svc.Get(ctx, org.Slug, audit.ParamKeyRetentionDays)
	r.ErrorIs(err, orgparams.ErrNotFound, "never read")

	_, err = svc.Set(ctx, org.Slug, audit.ParamKeyRetentionDays, &orgparams.SetRequest{Value: "5000"})
	r.NoError(err, "written to the org-managed namespace, not to the retention")

	stored, err := dbSvc.GetOrgParameter(ctx, org.UID, audit.ParamKeyRetentionDays)
	r.NoError(err)
	r.NotNil(stored)

	days, ok := audit.ParameterInt(stored)
	r.True(ok)
	r.Equal(730, days, "the owner's value is untouched")
}
