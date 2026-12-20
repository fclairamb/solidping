package accessreview

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

func setup(t *testing.T) (*Service, db.Service, *models.Organization) {
	t.Helper()

	ctx := t.Context()

	dbService, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbService.Initialize(ctx))
	t.Cleanup(func() { _ = dbService.Close() })

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, dbService.CreateOrganization(ctx, org))

	return NewService(dbService), dbService, org
}

func addMember(
	ctx context.Context, t *testing.T, store db.Service, org *models.Organization, email string,
	role models.MemberRole,
) (*models.User, *models.OrganizationMember) {
	t.Helper()

	user := models.NewUser(email)
	require.NoError(t, store.CreateUser(ctx, user))

	member := models.NewOrganizationMember(org.UID, user.UID, role)
	require.NoError(t, store.CreateOrganizationMember(ctx, member))

	return user, member
}

func addPasskey(ctx context.Context, t *testing.T, store db.Service, user *models.User) {
	t.Helper()

	now := time.Now()
	require.NoError(t, store.CreateUserPasskey(ctx, &models.UserPasskey{
		UID: uuid.NewString(), UserUID: user.UID, Name: "key", CredentialID: []byte(uuid.NewString()),
		PublicKey: []byte("pk"), CreatedAt: now, UpdatedAt: now,
	}))
}

func rowFor(t *testing.T, report *Report, email string) *Row {
	t.Helper()

	for _, row := range report.Data {
		if row.Email == email {
			return row
		}
	}

	t.Fatalf("no row for %s", email)

	return nil
}

func TestReportTwoFactorAndSignInMethods(t *testing.T) {
	t.Parallel()

	svc, store, org := setup(t)
	ctx := t.Context()

	hash := "hash"
	totp, _ := addMember(ctx, t, store, org, "totp@acme.test", models.MemberRoleUser)
	enabled := true
	require.NoError(t, store.UpdateUser(ctx, totp.UID, &models.UserUpdate{PasswordHash: &hash, TOTPEnabled: &enabled}))

	passkeyUser, _ := addMember(ctx, t, store, org, "passkey@acme.test", models.MemberRoleUser)
	addPasskey(ctx, t, store, passkeyUser)

	sso, _ := addMember(ctx, t, store, org, "sso@acme.test", models.MemberRoleViewer)
	require.NoError(t, store.CreateUserProvider(ctx, models.NewUserProvider(sso.UID, models.ProviderTypeGoogle, "g1")))
	require.NoError(t, store.CreateUserProvider(ctx, models.NewUserProvider(sso.UID, models.ProviderTypeGoogle, "g2")))
	require.NoError(t, store.CreateUserProvider(ctx, models.NewUserProvider(sso.UID, models.ProviderTypeSlack, "s1")))

	addMember(ctx, t, store, org, "none@acme.test", models.MemberRoleUser)

	report, err := svc.Report(ctx, "acme")
	require.NoError(t, err)
	require.Len(t, report.Data, 4)
	require.Nil(t, report.LastReview)

	// Sorted by email.
	require.Equal(t, "none@acme.test", report.Data[0].Email)

	row := rowFor(t, report, "totp@acme.test")
	require.Equal(t, TwoFactor{Enabled: true, TOTP: true}, row.TwoFactor)
	require.Equal(t, []string{"password"}, row.SignInMethods)

	row = rowFor(t, report, "passkey@acme.test")
	require.Equal(t, TwoFactor{Enabled: true, Passkeys: 1}, row.TwoFactor)
	require.Equal(t, []string{"passkey"}, row.SignInMethods)

	row = rowFor(t, report, "sso@acme.test")
	require.False(t, row.TwoFactor.Enabled)
	require.Equal(t, []string{"google"}, row.SignInMethods)

	row = rowFor(t, report, "none@acme.test")
	require.False(t, row.TwoFactor.Enabled)
	require.Empty(t, row.SignInMethods)
	require.NotNil(t, row.SignInMethods)
}

func TestReportTokens(t *testing.T) {
	t.Parallel()

	svc, store, org := setup(t)
	ctx := t.Context()

	user, _ := addMember(ctx, t, store, org, "owner@acme.test", models.MemberRoleOwner)
	other, _ := addMember(ctx, t, store, org, "other@acme.test", models.MemberRoleUser)

	otherOrg := models.NewOrganization("globex", "Globex")
	require.NoError(t, store.CreateOrganization(ctx, otherOrg))

	now := time.Now()
	older := now.Add(-48 * time.Hour)
	newer := now.Add(-time.Hour)
	past := now.Add(-time.Minute)

	mk := func(userUID string, orgUID *string, typ models.TokenType, mutate func(*models.UserToken)) {
		token := models.NewUserToken(userUID, orgUID, uuid.NewString(), typ)
		if mutate != nil {
			mutate(token)
		}

		require.NoError(t, store.CreateUserToken(ctx, token))
	}

	mk(user.UID, &org.UID, models.TokenTypePAT, func(tk *models.UserToken) { tk.LastActiveAt = &older })
	mk(user.UID, &org.UID, models.TokenTypePAT, func(tk *models.UserToken) { tk.LastActiveAt = &newer })
	mk(user.UID, &org.UID, models.TokenTypePAT, func(tk *models.UserToken) {
		tk.ExpiresAt = &past
		tk.LastActiveAt = &now
	})
	mk(user.UID, &org.UID, models.TokenTypePAT, func(tk *models.UserToken) { tk.DeletedAt = &now })
	mk(user.UID, &otherOrg.UID, models.TokenTypePAT, nil)
	mk(user.UID, &org.UID, models.TokenTypeRefresh, nil)
	mk(user.UID, &org.UID, models.TokenTypeOAuthRefresh, func(tk *models.UserToken) { tk.LastActiveAt = &older })
	mk(other.UID, &org.UID, models.TokenTypePAT, nil)

	report, err := svc.Report(ctx, "acme")
	require.NoError(t, err)

	row := rowFor(t, report, "owner@acme.test")
	require.Equal(t, 2, row.Tokens.Active)
	require.NotNil(t, row.Tokens.LastUsedAt)
	require.WithinDuration(t, newer, *row.Tokens.LastUsedAt, time.Second)
	require.Equal(t, 1, row.OAuthGrants.Active)
	require.NotNil(t, row.OAuthGrants.LastUsedAt)

	row = rowFor(t, report, "other@acme.test")
	require.Equal(t, 1, row.Tokens.Active)
	require.Nil(t, row.Tokens.LastUsedAt)
	require.Zero(t, row.OAuthGrants.Active)
}

func TestReportMembersAndInviter(t *testing.T) {
	t.Parallel()

	svc, store, org := setup(t)
	ctx := t.Context()

	admin, _ := addMember(ctx, t, store, org, "admin@acme.test", models.MemberRoleAdmin)
	outsider := models.NewUser("outsider@acme.test")
	require.NoError(t, store.CreateUser(ctx, outsider))

	deletedInviter := models.NewUser("former@acme.test")
	require.NoError(t, store.CreateUser(ctx, deletedInviter))
	require.NoError(t, store.DeleteUser(ctx, deletedInviter.UID))
	joined := time.Now().Add(-72 * time.Hour).UTC().Truncate(time.Second)
	source := models.MemberRoleSourceOIDCGroup

	for email, inviter := range map[string]*string{
		"invited@acme.test": &admin.UID, "byoutsider@acme.test": &outsider.UID, "byformer@acme.test": &deletedInviter.UID,
	} {
		user := models.NewUser(email)
		require.NoError(t, store.CreateUser(ctx, user))

		member := models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleUser)
		member.InvitedByUID = inviter
		member.JoinedAt = &joined
		member.RoleSource = &source
		require.NoError(t, store.CreateOrganizationMember(ctx, member))
	}

	removedUser, removed := addMember(ctx, t, store, org, "removed@acme.test", models.MemberRoleUser)
	require.NoError(t, store.DeleteOrganizationMember(ctx, removed.UID))

	deletedUser, _ := addMember(ctx, t, store, org, "deleted@acme.test", models.MemberRoleUser)
	require.NoError(t, store.DeleteUser(ctx, deletedUser.UID))

	_ = removedUser

	report, err := svc.Report(ctx, "acme")
	require.NoError(t, err)

	emails := make([]string, 0, len(report.Data))
	for _, row := range report.Data {
		emails = append(emails, row.Email)
	}

	require.Equal(t, []string{
		"admin@acme.test", "byformer@acme.test", "byoutsider@acme.test", "invited@acme.test",
	}, emails)

	require.Equal(t, &UserRef{UID: admin.UID, Email: "admin@acme.test"}, rowFor(t, report, "invited@acme.test").InvitedBy)
	require.Equal(t, &UserRef{UID: outsider.UID, Email: "outsider@acme.test"},
		rowFor(t, report, "byoutsider@acme.test").InvitedBy)
	require.NotNil(t, rowFor(t, report, "byformer@acme.test").InvitedBy)
	require.Nil(t, rowFor(t, report, "admin@acme.test").InvitedBy)

	row := rowFor(t, report, "invited@acme.test")
	require.Equal(t, joined, row.JoinedAt)
	require.Equal(t, &source, row.RoleSource)
}

func TestReportUnknownOrganization(t *testing.T) {
	t.Parallel()

	svc, _, _ := setup(t)

	_, err := svc.Report(t.Context(), "nope")
	require.ErrorIs(t, err, ErrOrganizationNotFound)

	_, err = svc.Complete(t.Context(), "nope", models.NewUser("a@acme.test"), "")
	require.ErrorIs(t, err, ErrOrganizationNotFound)
}

func TestCompleteRecordsEvent(t *testing.T) {
	t.Parallel()

	svc, store, org := setup(t)
	ctx := t.Context()

	admin, _ := addMember(ctx, t, store, org, "admin@acme.test", models.MemberRoleAdmin)
	addMember(ctx, t, store, org, "plain@acme.test", models.MemberRoleUser)

	token := models.NewUserToken(admin.UID, &org.UID, uuid.NewString(), models.TokenTypePAT)
	require.NoError(t, store.CreateUserToken(ctx, token))

	first, err := svc.Complete(ctx, "acme", admin, "q1 review")
	require.NoError(t, err)
	require.Equal(t, &UserRef{UID: admin.UID, Email: "admin@acme.test"}, first.CompletedBy)

	events, err := store.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID, EventTypes: []models.EventType{models.EventTypeOrgAccessReviewCompleted},
	})
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, admin.UID, events[0].Payload["reviewerUid"])
	require.EqualValues(t, 2, events[0].Payload["memberCount"])
	require.EqualValues(t, 2, events[0].Payload["membersWithoutTwoFactor"])
	require.EqualValues(t, 1, events[0].Payload["activeTokens"])
	require.Equal(t, "q1 review", events[0].Payload["note"])

	// A long note is stored whole, not cut by the audit trail's string cap.
	long := strings.Repeat("n", MaxNoteLength)
	_, err = svc.Complete(ctx, "acme", admin, long)
	require.NoError(t, err)

	events, err = store.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID, EventTypes: []models.EventType{models.EventTypeOrgAccessReviewCompleted}, Limit: 1,
	})
	require.NoError(t, err)
	require.Equal(t, long, events[0].Payload["note"])

	// A second call by someone else is what lastReview reflects.
	second, err := svc.Complete(ctx, "acme", &models.User{UID: "gone", Email: "gone@acme.test"}, "")
	require.NoError(t, err)
	require.Equal(t, "gone", second.CompletedBy.UID)
	require.Empty(t, second.CompletedBy.Email)

	report, err := svc.Report(ctx, "acme")
	require.NoError(t, err)
	require.NotNil(t, report.LastReview)
	require.Equal(t, "gone", report.LastReview.CompletedBy.UID)
	require.False(t, report.LastReview.CompletedAt.Before(first.CompletedAt))

	// Reading the report recorded nothing.
	events, err = store.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID, EventTypes: []models.EventType{models.EventTypeOrgAccessReviewCompleted},
	})
	require.NoError(t, err)
	require.Len(t, events, 3)
}

func TestCompleteNoteTooLong(t *testing.T) {
	t.Parallel()

	svc, _, _ := setup(t)

	_, err := svc.Complete(t.Context(), "acme", models.NewUser("a@acme.test"), strings.Repeat("x", MaxNoteLength+1))
	require.ErrorIs(t, err, ErrNoteTooLong)
}

func TestWriteCSV(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	rows := []*Row{
		{
			Email: "a@acme.test", Name: "=cmd|calc", Role: "admin", SignInMethods: []string{"password", "google"},
			TwoFactor: TwoFactor{Enabled: true, TOTP: true, Passkeys: 2}, JoinedAt: now, LastSignInAt: &now,
			Tokens: Credentials{Active: 3, LastUsedAt: &now}, InvitedBy: &UserRef{UID: "u", Email: "b@acme.test"},
		},
		{Email: "c@acme.test", Name: "+1", SignInMethods: []string{}, JoinedAt: now},
	}

	var out strings.Builder

	require.NoError(t, WriteCSV(&out, rows))

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 3)
	require.True(t, strings.HasPrefix(lines[0], "email,name,role,sign_in_methods,two_factor,"))
	require.Equal(t, "a@acme.test,'=cmd|calc,admin,password;google,yes,yes,2,"+
		"2026-12-13T10:00:00Z,2026-12-13T10:00:00Z,,3,2026-12-13T10:00:00Z,0,,b@acme.test", lines[1])
	require.Contains(t, lines[2], "'+1")
	require.Contains(t, lines[2], ",no,no,0,")
}

func TestWriteCSVWithReview(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	rows := []*Row{{Email: "a@acme.test", SignInMethods: []string{}, JoinedAt: now}}

	var out strings.Builder

	last := &LastReview{CompletedAt: now, CompletedBy: &UserRef{UID: "u", Email: "r@acme.test"}}
	require.NoError(t, WriteCSVWithReview(&out, rows, last))

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	require.True(t, strings.HasSuffix(lines[0], ",invited_by,last_review_at,last_review_by"))
	require.True(t, strings.HasSuffix(lines[1], ",,2026-12-13T10:00:00Z,r@acme.test"))

	// No review yet, or one without a known author: the columns stay empty.
	out.Reset()
	require.NoError(t, WriteCSVWithReview(&out, rows, nil))
	require.True(t, strings.HasSuffix(strings.TrimSpace(out.String()), ",,,"))

	out.Reset()
	require.NoError(t, WriteCSVWithReview(&out, rows, &LastReview{CompletedAt: now}))
	require.True(t, strings.HasSuffix(strings.TrimSpace(out.String()), ",2026-12-13T10:00:00Z,"))
}

type failingWriter struct{ after int }

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.after <= 0 {
		return 0, http.ErrAbortHandler
	}

	f.after--

	return len(p), nil
}

func TestWriteCSVWriterError(t *testing.T) {
	t.Parallel()

	require.Error(t, WriteCSV(&failingWriter{}, []*Row{{Email: "a@acme.test"}}))
}

func newHandler(t *testing.T) (*Handler, db.Service, *models.Organization) {
	t.Helper()

	svc, store, org := setup(t)

	return NewHandler(svc, &config.Config{}), store, org
}

func call(
	t *testing.T, fn func(http.ResponseWriter, *http.Request) error, method, target, body string, user *models.User,
) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))

	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("org", "acme")

	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx)
	if user != nil {
		ctx = context.WithValue(ctx, base.ContextKeyUser, user)
	}

	rec := httptest.NewRecorder()
	require.NoError(t, fn(rec, req.WithContext(ctx)))

	return rec
}

func TestHandlerGet(t *testing.T) {
	t.Parallel()

	handler, store, org := newHandler(t)
	ctx := t.Context()

	addMember(ctx, t, store, org, "a@acme.test", models.MemberRoleAdmin)

	rec := call(t, handler.Get, http.MethodGet, "/x", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)

	var report Report
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &report))
	require.Len(t, report.Data, 1)
	require.Contains(t, rec.Body.String(), `"lastReview":null`)

	rec = call(t, handler.Get, http.MethodGet, "/x?format=csv", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "text/csv; charset=utf-8", rec.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="access-review-acme-`+time.Now().UTC().Format(time.DateOnly)+`.csv"`,
		rec.Header().Get("Content-Disposition"))
	require.Len(t, strings.Split(strings.TrimSpace(rec.Body.String()), "\n"), 2)

	rec = call(t, handler.Get, http.MethodGet, "/x?format=xml", "", nil)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestHandlerGetUnknownOrg(t *testing.T) {
	t.Parallel()

	handler, _, _ := newHandler(t)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil)
	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("org", "nope")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))

	rec := httptest.NewRecorder()
	require.NoError(t, handler.Get(rec, req))
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandlerComplete(t *testing.T) {
	t.Parallel()

	handler, store, org := newHandler(t)
	ctx := t.Context()

	admin, _ := addMember(ctx, t, store, org, "a@acme.test", models.MemberRoleAdmin)

	rec := call(t, handler.Complete, http.MethodPost, "/x", `{"note":"ok"}`, admin)
	require.Equal(t, http.StatusCreated, rec.Code)
	require.Contains(t, rec.Body.String(), `"email":"a@acme.test"`)

	// An empty body is a review without a note.
	rec = call(t, handler.Complete, http.MethodPost, "/x", "", admin)
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = call(t, handler.Complete, http.MethodPost, "/x", `{"note":"`+strings.Repeat("x", MaxNoteLength+1)+`"}`, admin)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "VALIDATION_ERROR")

	rec = call(t, handler.Complete, http.MethodPost, "/x", `{bad`, admin)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	rec = call(t, handler.Complete, http.MethodPost, "/x", `{}`, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

// faultyDB makes the named calls fail, on top of a real database.
type faultyDB struct {
	db.Service

	failMembers, failEvents, failCreateEvent, failPasskeys, failProviders, failTokens, failActivity bool
}

var errFault = http.ErrAbortHandler

func (f *faultyDB) ListMembersByOrg(ctx context.Context, uid string) ([]*models.OrganizationMember, error) {
	if f.failMembers {
		return nil, errFault
	}

	return f.Service.ListMembersByOrg(ctx, uid)
}

func (f *faultyDB) ListEvents(ctx context.Context, filter *models.ListEventsFilter) ([]*models.Event, error) {
	if f.failEvents {
		return nil, errFault
	}

	return f.Service.ListEvents(ctx, filter)
}

func (f *faultyDB) CreateEvent(ctx context.Context, event *models.Event) error {
	if f.failCreateEvent {
		return errFault
	}

	return f.Service.CreateEvent(ctx, event)
}

func (f *faultyDB) ListUserPasskeysByUsers(ctx context.Context, uids []string) ([]*models.UserPasskey, error) {
	if f.failPasskeys {
		return nil, errFault
	}

	return f.Service.ListUserPasskeysByUsers(ctx, uids)
}

func (f *faultyDB) ListUserProvidersByUsers(ctx context.Context, uids []string) ([]*models.UserProvider, error) {
	if f.failProviders {
		return nil, errFault
	}

	return f.Service.ListUserProvidersByUsers(ctx, uids)
}

func (f *faultyDB) ListOrgTokensByType(
	ctx context.Context, uid string, types []models.TokenType,
) ([]*models.UserToken, error) {
	if f.failTokens {
		return nil, errFault
	}

	return f.Service.ListOrgTokensByType(ctx, uid, types)
}

func (f *faultyDB) TokenActivityByUsers(ctx context.Context, uids []string) (map[string]db.UserTokenActivity, error) {
	if f.failActivity {
		return nil, errFault
	}

	return f.Service.TokenActivityByUsers(ctx, uids)
}

func TestDatabaseFailures(t *testing.T) {
	t.Parallel()

	for name, fault := range map[string]*faultyDB{
		"members":   {failMembers: true},
		"events":    {failEvents: true},
		"passkeys":  {failPasskeys: true},
		"providers": {failProviders: true},
		"tokens":    {failTokens: true},
		"activity":  {failActivity: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, store, org := setup(t)
			addMember(t.Context(), t, store, org, "a@acme.test", models.MemberRoleAdmin)

			fault.Service = store
			svc := NewService(fault)

			_, err := svc.Report(t.Context(), "acme")
			require.Error(t, err)
		})
	}

	t.Run("create event", func(t *testing.T) {
		t.Parallel()

		_, store, org := setup(t)
		admin, _ := addMember(t.Context(), t, store, org, "a@acme.test", models.MemberRoleAdmin)

		svc := NewService(&faultyDB{Service: store, failCreateEvent: true})

		_, err := svc.Complete(t.Context(), "acme", admin, "")
		require.ErrorIs(t, err, ErrNotRecorded)

		handler := NewHandler(svc, &config.Config{})
		rec := call(t, handler.Complete, http.MethodPost, "/x", `{}`, admin)
		require.Equal(t, http.StatusInternalServerError, rec.Code)
	})
}
