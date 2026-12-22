package auth

// The org-wide two-factor requirement (spec 2026-12-13-10): the predicates, the
// org settings, the audit trail, the notification emails and the login flag.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

const twoFactorTestPassword = "testpass1234"

// twoFactorWorld is an auth service on SQLite with a job queue, one org and
// helpers to seed its members.
type twoFactorWorld struct {
	svc   *Service
	dbSvc db.Service
	ctx   context.Context //nolint:containedctx // test fixture
	org   *models.Organization
}

func newTwoFactorWorld(t *testing.T, serverSwitch bool) *twoFactorWorld {
	t.Helper()

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://solidping.test")
	svc.fullCfg.Auth.RequireTwoFactor = serverSwitch
	svc.jobsSvc = jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil)

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	return &twoFactorWorld{svc: svc, dbSvc: dbSvc, ctx: ctx, org: org}
}

func (w *twoFactorWorld) member(t *testing.T, email string, role models.MemberRole, totp bool) *models.User {
	t.Helper()

	hash, err := passwords.Hash(twoFactorTestPassword)
	require.NoError(t, err)

	user := models.NewUser(email)
	user.PasswordHash = &hash
	user.TOTPEnabled = totp
	require.NoError(t, w.dbSvc.CreateUser(w.ctx, user))
	require.NoError(t, w.dbSvc.CreateOrganizationMember(w.ctx, models.NewOrganizationMember(w.org.UID, user.UID, role)))

	return user
}

// as returns a context carrying user as the authenticated actor, the way
// RequireAuth leaves it for the handlers.
func (w *twoFactorWorld) as(user *models.User) context.Context {
	ctx := context.WithValue(w.ctx, base.ContextKeyUser, user)

	return audit.WithUser(ctx, user.UID, models.ActorTypeUser)
}

func (w *twoFactorWorld) events(t *testing.T, eventType models.EventType) []*models.Event {
	t.Helper()

	events, err := w.dbSvc.ListEvents(w.ctx, &models.ListEventsFilter{
		OrganizationUID: w.org.UID, EventTypes: []models.EventType{eventType},
	})
	require.NoError(t, err)

	return events
}

func emailRecipients(ctx context.Context, t *testing.T, dbSvc db.Service) []string {
	t.Helper()

	jobs, err := dbSvc.ListJobs(ctx, nil, 0)
	require.NoError(t, err)

	var recipients []string

	for _, job := range jobs {
		var cfg emailJobConfig

		raw, marshalErr := json.Marshal(job.Config)
		require.NoError(t, marshalErr)
		require.NoError(t, json.Unmarshal(raw, &cfg))

		if cfg.Template == "two-factor-required.html" {
			recipients = append(recipients, cfg.To...)
		}
	}

	return recipients
}

func TestHasSecondFactor(t *testing.T) {
	t.Parallel()

	w := newTwoFactorWorld(t, false)

	addPasskey := func(user *models.User, credential string) *models.UserPasskey {
		passkey := models.NewUserPasskey(user.UID, "key", []byte(credential), []byte("pub"))
		require.NoError(t, w.dbSvc.CreateUserPasskey(w.ctx, passkey))

		return passkey
	}

	none := w.member(t, "none@acme.com", models.MemberRoleUser, false)
	totpOnly := w.member(t, "totp@acme.com", models.MemberRoleUser, true)
	passkeyOnly := w.member(t, "passkey@acme.com", models.MemberRoleUser, false)
	addPasskey(passkeyOnly, "cred-passkey")
	both := w.member(t, "both@acme.com", models.MemberRoleUser, true)
	addPasskey(both, "cred-both")
	deletedOnly := w.member(t, "deleted@acme.com", models.MemberRoleUser, false)
	deleted := addPasskey(deletedOnly, "cred-deleted")
	require.NoError(t, w.dbSvc.DeleteUserPasskey(w.ctx, deleted.UID))

	require.False(t, w.svc.HasSecondFactor(w.ctx, none))
	require.True(t, w.svc.HasSecondFactor(w.ctx, totpOnly))
	require.True(t, w.svc.HasSecondFactor(w.ctx, passkeyOnly))
	require.True(t, w.svc.HasSecondFactor(w.ctx, both))
	require.False(t, w.svc.HasSecondFactor(w.ctx, deletedOnly), "a deleted passkey is no second factor")
	require.False(t, w.svc.HasSecondFactor(w.ctx, nil))
}

// fakePasskeys is a PasskeyLister answering a fixed list or error.
type fakePasskeys struct {
	passkeys []*models.UserPasskey
	err      error
}

func (f fakePasskeys) ListUserPasskeysByUser(context.Context, string) ([]*models.UserPasskey, error) {
	return f.passkeys, f.err
}

func TestHasSecondFactorFailsClosed(t *testing.T) {
	t.Parallel()

	user := models.NewUser("x@acme.com")
	now := time.Now()

	require.False(t, HasSecondFactor(t.Context(), fakePasskeys{err: context.Canceled}, user),
		"a failed passkey read counts as no second factor")
	require.False(t, HasSecondFactor(t.Context(),
		fakePasskeys{passkeys: []*models.UserPasskey{nil, {DeletedAt: &now}}}, user),
		"a soft-deleted row returned by the store does not count")
}

func TestIsTwoFactorEnrollmentExempt(t *testing.T) {
	t.Parallel()

	exempt := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/auth/me"},
		{http.MethodGet, "/api/v1/auth/me/"},
		{http.MethodPost, "/api/v1/auth/logout"},
		{http.MethodDelete, "/api/v1/auth/tokens/current"},
		{http.MethodPost, "/api/v1/auth/2fa/setup"},
		{http.MethodPost, "/api/v1/auth/2fa/confirm"},
		{http.MethodPost, "/api/v1/auth/passkeys/register/begin"},
		{http.MethodPost, "/api/v1/auth/passkeys/register/finish"},
		{http.MethodGet, "/api/v1/auth/passkeys"},
		{http.MethodPost, "/api/v1/auth/change-password"},
		{http.MethodPost, "/api/v1/auth/switch-org"},
		{http.MethodOptions, "/api/v1/orgs/acme/checks"},
	}
	for _, tc := range exempt {
		require.True(t, IsTwoFactorEnrollmentExempt(tc.method, tc.path), "%s %s", tc.method, tc.path)
	}

	blocked := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/orgs/acme/checks"},
		{http.MethodPatch, "/api/v1/auth/me"},
		{http.MethodDelete, "/api/v1/auth/2fa"},
		{http.MethodGet, "/api/v1/auth/tokens"},
		{http.MethodGet, "/"},
	}
	for _, tc := range blocked {
		require.False(t, IsTwoFactorEnrollmentExempt(tc.method, tc.path), "%s %s", tc.method, tc.path)
	}
}

func TestOrgRequiresTwoFactor(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	w := newTwoFactorWorld(t, false)
	ctx := WithTwoFactorMemo(w.ctx)
	r.Equal(ctx, WithTwoFactorMemo(ctx), "installing the memo twice keeps the first one")

	r.False(w.svc.OrgRequiresTwoFactor(ctx, w.org.UID))
	r.False(w.svc.OrgRequiresTwoFactor(ctx, ""), "an org-less session requires nothing")

	r.NoError(w.dbSvc.SetOrgParameter(w.ctx, w.org.UID, models.ParamKeyAuthRequireTwoFactor, true, false))
	r.False(w.svc.OrgRequiresTwoFactor(ctx, w.org.UID), "the answer is cached for the request")
	r.True(w.svc.OrgRequiresTwoFactor(w.ctx, w.org.UID), "a new request reads the parameter again")

	switched := newTwoFactorWorld(t, true)
	r.True(switched.svc.OrgRequiresTwoFactor(switched.ctx, ""), "the server switch covers every org")
}

func TestOrgSettingsTwoFactorRequirement(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	w := newTwoFactorWorld(t, false)
	admin := w.member(t, "admin@acme.com", models.MemberRoleAdmin, true)
	w.member(t, "nofactor1@acme.com", models.MemberRoleUser, false)
	w.member(t, "nofactor2@acme.com", models.MemberRoleUser, false)
	w.member(t, "secured@acme.com", models.MemberRoleUser, true)
	gone := w.member(t, "gone@acme.com", models.MemberRoleUser, false)
	r.NoError(w.dbSvc.DeleteUser(w.ctx, gone.UID), "a deleted account is neither counted nor emailed")

	got, err := w.svc.GetOrgSettings(w.ctx, w.org.Slug)
	r.NoError(err)
	r.False(got.RequireTwoFactor)
	r.False(got.RequireTwoFactorEnforcedByServer)
	r.Equal(2, got.MembersWithoutTwoFactor)

	on := true
	updated, err := w.svc.UpdateOrgSettings(w.as(admin), w.org.Slug, UpdateOrgSettingsRequest{RequireTwoFactor: &on})
	r.NoError(err)
	r.True(updated.RequireTwoFactor)

	param, err := w.dbSvc.GetOrgParameter(w.ctx, w.org.UID, models.ParamKeyAuthRequireTwoFactor)
	r.NoError(err)
	r.NotNil(param, "the parameter is stored")

	enabled := w.events(t, models.EventTypeOrgTwoFactorRequirementEnabled)
	r.Len(enabled, 1)
	r.Equal(admin.UID, enabled[0].Payload["actorUid"])
	r.EqualValues(2, enabled[0].Payload["membersWithoutTwoFactor"])

	r.ElementsMatch([]string{"nofactor1@acme.com", "nofactor2@acme.com"}, emailRecipients(w.ctx, t, w.dbSvc),
		"one email per member without a second factor, none for the others")

	// Enabling again is no change: no second event, no second round of mail.
	_, err = w.svc.UpdateOrgSettings(w.as(admin), w.org.Slug, UpdateOrgSettingsRequest{RequireTwoFactor: &on})
	r.NoError(err)
	r.Len(w.events(t, models.EventTypeOrgTwoFactorRequirementEnabled), 1)
	r.Len(emailRecipients(w.ctx, t, w.dbSvc), 2)

	off := false
	updated, err = w.svc.UpdateOrgSettings(w.as(admin), w.org.Slug, UpdateOrgSettingsRequest{RequireTwoFactor: &off})
	r.NoError(err)
	r.False(updated.RequireTwoFactor)
	r.Len(w.events(t, models.EventTypeOrgTwoFactorRequirementDisabled), 1)
}

func TestOrgSettingsTwoFactorRefusals(t *testing.T) {
	t.Parallel()

	on, off := true, false

	t.Run("actor without a second factor", func(t *testing.T) {
		t.Parallel()

		w := newTwoFactorWorld(t, false)
		admin := w.member(t, "admin@acme.com", models.MemberRoleAdmin, false)

		_, err := w.svc.UpdateOrgSettings(w.as(admin), w.org.Slug, UpdateOrgSettingsRequest{RequireTwoFactor: &on})
		require.ErrorIs(t, err, ErrTwoFactorRequiredForActor)

		_, err = w.svc.UpdateOrgSettings(w.ctx, w.org.Slug, UpdateOrgSettingsRequest{RequireTwoFactor: &on})
		require.ErrorIs(t, err, ErrTwoFactorRequiredForActor, "no actor on the context proves no second factor")

		param, err := w.dbSvc.GetOrgParameter(w.ctx, w.org.UID, models.ParamKeyAuthRequireTwoFactor)
		require.NoError(t, err)
		require.Nil(t, param, "nothing was written")
	})

	t.Run("server switch", func(t *testing.T) {
		t.Parallel()

		w := newTwoFactorWorld(t, true)
		admin := w.member(t, "admin@acme.com", models.MemberRoleAdmin, true)

		got, err := w.svc.GetOrgSettings(w.ctx, w.org.Slug)
		require.NoError(t, err)
		require.True(t, got.RequireTwoFactor)
		require.True(t, got.RequireTwoFactorEnforcedByServer)

		_, err = w.svc.UpdateOrgSettings(w.as(admin), w.org.Slug, UpdateOrgSettingsRequest{RequireTwoFactor: &off})
		require.ErrorIs(t, err, ErrTwoFactorEnforcedByServer)
	})
}

// TestUpdateOrgSettingsTwoFactorHandler checks the HTTP answers: 200 for an
// admin with TOTP, 409 with the two codes, 403 for the user role.
func TestUpdateOrgSettingsTwoFactorHandler(t *testing.T) {
	t.Parallel()

	w := newTwoFactorWorld(t, false)
	h := NewHandler(w.svc, &config.Config{})
	params := map[string]string{"org": w.org.Slug}

	secured := w.member(t, "secured@acme.com", models.MemberRoleAdmin, true)
	exposed := w.member(t, "exposed@acme.com", models.MemberRoleAdmin, false)
	plain := w.member(t, "plain@acme.com", models.MemberRoleUser, true)

	claimsFor := func(user *models.User, role models.MemberRole) *Claims {
		return &Claims{UserUID: user.UID, OrgSlug: w.org.Slug, Role: string(role)}
	}

	call := func(user *models.User, role models.MemberRole, body string) (int, string) {
		f := &coverFixture{ctx: w.as(user)}
		rec := f.do(t, coverCall{fn: h.UpdateOrgSettings, claims: claimsFor(user, role), params: params, body: body})

		var resp struct {
			Code string `json:"code"`
		}

		_ = json.Unmarshal(rec.Body.Bytes(), &resp)

		return rec.Code, resp.Code
	}

	status, code := call(exposed, models.MemberRoleAdmin, `{"requireTwoFactor":true}`)
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, "TWO_FACTOR_REQUIRED_FOR_ACTOR", code)

	status, _ = call(plain, models.MemberRoleUser, `{"requireTwoFactor":true}`)
	require.Equal(t, http.StatusForbidden, status)

	status, _ = call(secured, models.MemberRoleAdmin, `{"requireTwoFactor":true}`)
	require.Equal(t, http.StatusOK, status)

	w.svc.fullCfg.Auth.RequireTwoFactor = true
	status, code = call(secured, models.MemberRoleAdmin, `{"requireTwoFactor":false}`)
	require.Equal(t, http.StatusConflict, status)
	require.Equal(t, "TWO_FACTOR_ENFORCED_BY_SERVER", code)
}

// TestLoginCarriesTwoFactorEnrollmentRequired: the flag rides on the login and
// /auth/me responses only for a requiring org and a user without 2FA.
func TestLoginCarriesTwoFactorEnrollmentRequired(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	w := newTwoFactorWorld(t, false)
	user := w.member(t, "member@acme.com", models.MemberRoleUser, false)

	relaxed := models.NewOrganization("relaxed", "Relaxed")
	r.NoError(w.dbSvc.CreateOrganization(w.ctx, relaxed))
	r.NoError(w.dbSvc.CreateOrganizationMember(w.ctx,
		models.NewOrganizationMember(relaxed.UID, user.UID, models.MemberRoleUser)))

	resp, err := w.svc.Login(w.ctx, w.org.Slug, user.Email, twoFactorTestPassword, Context{})
	r.NoError(err)
	r.False(resp.User.TwoFactorEnrollmentRequired, "the org does not require 2FA yet")

	r.NoError(w.dbSvc.SetOrgParameter(w.ctx, w.org.UID, models.ParamKeyAuthRequireTwoFactor, true, false))

	resp, err = w.svc.Login(w.ctx, w.org.Slug, user.Email, twoFactorTestPassword, Context{})
	r.NoError(err, "the login still succeeds")
	r.True(resp.User.TwoFactorEnrollmentRequired)

	claims, err := w.svc.ValidateToken(w.ctx, resp.AccessToken)
	r.NoError(err)
	me, err := w.svc.GetUserInfo(w.ctx, claims)
	r.NoError(err)
	r.True(me.User.TwoFactorEnrollmentRequired, "/auth/me carries it too")

	switched, err := w.svc.SwitchOrg(w.ctx, user.UID, relaxed.Slug, Context{})
	r.NoError(err)
	r.False(switched.User.TwoFactorEnrollmentRequired, "only on a requiring org")

	resp, err = w.svc.Login(w.ctx, relaxed.Slug, user.Email, twoFactorTestPassword, Context{})
	r.NoError(err)
	r.False(resp.User.TwoFactorEnrollmentRequired)
}

// TestTwoFactorChecksOnCanceledRequest: when the client goes away in the middle
// of the two-factor checks, they still fail closed, without a warning. A real
// failure also fails closed, and warns.
//
//nolint:paralleltest // Swaps the process-global slog default logger.
func TestTwoFactorChecksOnCanceledRequest(t *testing.T) {
	const (
		passkeyWarning = "Failed to list passkeys for the two-factor check"
		orgWarning     = "Failed to read the org two-factor requirement"
	)

	r := require.New(t)
	w := newTwoFactorWorld(t, false)

	user := w.member(t, "canceled@acme.com", models.MemberRoleUser, false)
	r.NoError(w.dbSvc.CreateUserPasskey(w.ctx,
		models.NewUserPasskey(user.UID, "key", []byte("cred-canceled"), []byte("pub"))))

	// Both answers are the opposite on a live request.
	r.True(w.svc.HasSecondFactor(w.ctx, user))
	r.False(w.svc.OrgRequiresTwoFactor(w.ctx, w.org.UID))

	logs := captureDefaultLogs(t)

	canceled, cancel := context.WithCancel(WithTwoFactorMemo(w.ctx))
	cancel()

	r.False(w.svc.HasSecondFactor(canceled, user), "no second factor")
	r.True(w.svc.OrgRequiresTwoFactor(canceled, w.org.UID), "the org requires one")
	r.Equal(twoFactorGateEnroll, w.svc.twoFactorGate(canceled, user, w.org.UID, true), "the session is refused")
	r.NotContains(logs.String(), passkeyWarning)
	r.NotContains(logs.String(), orgWarning)

	r.NoError(w.dbSvc.Close())

	r.False(w.svc.HasSecondFactor(w.ctx, user))
	r.True(w.svc.OrgRequiresTwoFactor(w.ctx, w.org.UID))
	r.Contains(logs.String(), passkeyWarning)
	r.Contains(logs.String(), orgWarning)
}
