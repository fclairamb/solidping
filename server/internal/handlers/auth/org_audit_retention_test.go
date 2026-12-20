package auth

// Audit retention per organization (spec 2026-12-16-32): owners raise it
// within the server range, admins cannot touch it, and every change is in the
// audit log with both values.

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

func newRetentionFixture(t *testing.T) *coverFixture {
	t.Helper()

	t.Setenv("SP_AUDIT_RETENTION_DAYS", "")
	t.Setenv(config.EnvAuditRetentionMaxDays, "")

	f := newCoverFixture(t)
	f.svc.fullCfg.Audit = config.AuditConfig{RetentionDays: 365, RetentionMaxDays: 1095}

	return f
}

func (f *coverFixture) retentionEvents(t *testing.T) []*models.Event {
	t.Helper()

	org, err := f.svc.db.GetOrganizationBySlug(f.ctx, f.org)
	require.NoError(t, err)

	events, err := f.svc.db.ListEvents(f.ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID, EventTypes: []models.EventType{models.EventTypeOrgAuditRetentionChanged},
	})
	require.NoError(t, err)

	return events
}

//nolint:paralleltest // t.Setenv: the server window reads the process environment
func TestOrgSettingsAuditRetention(t *testing.T) {
	r := require.New(t)
	f := newRetentionFixture(t)
	owner := f.claimsFor(t, "owner@acme.com", models.MemberRoleOwner)
	orgP := map[string]string{"org": f.org}

	got, err := f.svc.GetOrgSettings(f.ctx, f.org)
	r.NoError(err)
	r.Equal(365, got.AuditRetentionDays)
	r.Equal("server", got.AuditRetentionSource)
	r.Equal(365, got.AuditRetentionDefaultDays)
	r.Equal(1095, got.AuditRetentionMaxDays)

	// An admin who is not an owner: 403, and the other field of the same
	// request is not written either.
	rec := f.do(t, coverCall{
		fn: f.h.UpdateOrgSettings, claims: f.admin, params: orgP,
		body: `{"auditRetentionDays":730,"registrationEmailPattern":".*@acme.com"}`,
	})
	r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())

	got, err = f.svc.GetOrgSettings(f.ctx, f.org)
	r.NoError(err)
	r.Equal(365, got.AuditRetentionDays)
	r.Empty(got.RegistrationEmailPattern, "a refused PATCH writes nothing")

	// The admin may still change everything else.
	rec = f.do(t, coverCall{
		fn: f.h.UpdateOrgSettings, claims: f.admin, params: orgP, body: `{"tracerouteOnFailure":true}`,
	})
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	// Out of range: below the window, the window itself, above the maximum.
	for _, bad := range []string{"100", "365", "5000", "-1"} {
		rec = f.do(t, coverCall{
			fn: f.h.UpdateOrgSettings, claims: owner, params: orgP, body: `{"auditRetentionDays":` + bad + `}`,
		})
		r.Equal(http.StatusBadRequest, rec.Code, bad)
		r.Contains(rec.Body.String(), "VALIDATION_ERROR", bad)
		r.Contains(rec.Body.String(), "between 366 and 1095", bad)
	}

	// The owner sets 730.
	rec = f.do(t, coverCall{
		fn: f.h.UpdateOrgSettings, claims: owner, params: orgP, body: `{"auditRetentionDays":730}`,
	})
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"auditRetentionDays":730`)
	r.Contains(rec.Body.String(), `"auditRetentionSource":"organization"`)

	events := f.retentionEvents(t)
	r.Len(events, 1)
	r.EqualValues(365, events[0].Payload["from_days"])
	r.EqualValues(730, events[0].Payload["to_days"])
	r.Equal("organization", events[0].Payload["source"])

	// Setting the same value again records nothing new.
	rec = f.do(t, coverCall{
		fn: f.h.UpdateOrgSettings, claims: owner, params: orgP, body: `{"auditRetentionDays":730}`,
	})
	r.Equal(http.StatusOK, rec.Code)
	r.Len(f.retentionEvents(t), 1)

	// 0 removes the value: back to the server window.
	rec = f.do(t, coverCall{
		fn: f.h.UpdateOrgSettings, claims: owner, params: orgP, body: `{"auditRetentionDays":0}`,
	})
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Contains(rec.Body.String(), `"auditRetentionSource":"server"`)

	org, err := f.svc.db.GetOrganizationBySlug(f.ctx, f.org)
	r.NoError(err)
	param, err := f.svc.db.GetOrgParameter(f.ctx, org.UID, audit.ParamKeyRetentionDays)
	r.NoError(err)
	r.Nil(param, "0 removes the organization value")

	events = f.retentionEvents(t)
	r.Len(events, 2)

	var back *models.Event

	for _, event := range events {
		if event.Payload["to_days"] == float64(365) || event.Payload["to_days"] == 365 {
			back = event
		}
	}

	r.NotNil(back, "the return to the window is recorded")
	r.EqualValues(730, back.Payload["from_days"])
	r.Equal("server", back.Payload["source"])
}

//nolint:paralleltest // t.Setenv: the server window reads the process environment
func TestOrgSettingsAuditRetentionServerLimits(t *testing.T) {
	r := require.New(t)
	f := newRetentionFixture(t)
	days := 730

	f.svc.fullCfg.Audit = config.AuditConfig{RetentionDays: 0, RetentionMaxDays: 1095}
	_, err := f.svc.UpdateOrgSettings(f.ctx, f.org, UpdateOrgSettingsRequest{AuditRetentionDays: &days})
	r.ErrorIs(err, ErrInvalidAuditRetention)
	r.ErrorContains(err, "kept for ever")

	got, err := f.svc.GetOrgSettings(f.ctx, f.org)
	r.NoError(err)
	r.Zero(got.AuditRetentionDays, "kept for ever")
	r.Equal("server", got.AuditRetentionSource)

	f.svc.fullCfg.Audit = config.AuditConfig{RetentionDays: 365, RetentionMaxDays: 365}
	_, err = f.svc.UpdateOrgSettings(f.ctx, f.org, UpdateOrgSettingsRequest{AuditRetentionDays: &days})
	r.ErrorIs(err, ErrInvalidAuditRetention)
	r.ErrorContains(err, "does not allow a longer retention")

	zero := 0
	_, err = f.svc.UpdateOrgSettings(f.ctx, f.org, UpdateOrgSettingsRequest{AuditRetentionDays: &zero})
	r.NoError(err, "removing the value is always allowed")
}

// claimsFor adds a member of the fixture's organization and returns their
// claims, as newCoverFixture does for the admin and the member.
func (f *coverFixture) claimsFor(t *testing.T, email string, role models.MemberRole) *Claims {
	t.Helper()
	r := require.New(t)

	org, err := f.svc.db.GetOrganizationBySlug(f.ctx, f.org)
	r.NoError(err)

	hash, err := passwords.Hash("testpass1234")
	r.NoError(err)

	user := models.NewUser(email)
	user.PasswordHash = &hash
	r.NoError(f.svc.db.CreateUser(f.ctx, user))
	r.NoError(f.svc.db.CreateOrganizationMember(f.ctx, models.NewOrganizationMember(org.UID, user.UID, role)))

	resp, err := f.svc.Login(f.ctx, f.org, email, "testpass1234", Context{})
	r.NoError(err)

	claims, err := f.svc.ValidateToken(f.ctx, resp.AccessToken)
	r.NoError(err)

	return claims
}
