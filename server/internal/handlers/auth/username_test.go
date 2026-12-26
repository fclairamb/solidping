package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func TestUsernameForUser(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      string
		want    string
		wantErr error
	}{
		{"plain", "alice", "alice", nil},
		{"trimmed and lowercased", "  Alice.B ", "alice.b", nil},
		{"digits", "42a", "42a", nil},
		{"inner punctuation", "a._-b", "a._-b", nil},
		{"2 characters", "al", "", ErrInvalidUsername},
		{"3 characters", "ali", "ali", nil},
		{"32 characters", strings.Repeat("a", 32), strings.Repeat("a", 32), nil},
		{"33 characters", strings.Repeat("a", 33), "", ErrInvalidUsername},
		{"empty", "", "", ErrInvalidUsername},
		{"address", "alice@acme.com", "", ErrInvalidUsername},
		{"leading punctuation", ".alice", "", ErrInvalidUsername},
		{"trailing punctuation", "alice-", "", ErrInvalidUsername},
		{"inner space", "ali ce", "", ErrInvalidUsername},
		{"second line", "alice\nbob", "", ErrInvalidUsername},
		{"accent", "élodie", "", ErrInvalidUsername},
		{"Cyrillic letter", "\u0430lice", "", ErrInvalidUsername},
		{"Kelvin sign, lowers to k", "\u212Aevin", "", ErrInvalidUsername},
		{"reserved", "admin", "", ErrUsernameReserved},
		{"reserved in upper case", " ROOT ", "", ErrUsernameReserved},
		{"contains a reserved name", "admin2", "admin2", nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			got, err := usernameForUser(&models.User{}, tc.in)
			r.ErrorIs(err, tc.wantErr)
			r.Equal(tc.want, got)
		})
	}

	for _, name := range reservedUsernames {
		_, err := usernameForUser(&models.User{}, name)
		require.ErrorIs(t, err, ErrUsernameReserved, name)

		got, err := usernameForUser(&models.User{SuperAdmin: true}, name)
		require.NoError(t, err, "a super admin may take %s", name)
		require.Equal(t, name, got)
	}
}

// setUsernameRow writes a username directly, without the service's rules.
//
//nolint:revive // ctx-second matches the existing helpers in this package
func setUsernameRow(t *testing.T, ctx context.Context, dbSvc db.Service, userUID, username string) {
	t.Helper()
	require.NoError(t, dbSvc.UpdateUser(ctx, userUID, &models.UserUpdate{Username: &username}))
}

//nolint:revive // ctx-second matches the existing helpers in this package
func listOrgEvents(
	t *testing.T, ctx context.Context, dbSvc db.Service, orgUID string, eventType models.EventType,
) []*models.Event {
	t.Helper()

	events, err := dbSvc.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: orgUID, EventTypes: []models.EventType{eventType}, Limit: 50,
	})
	require.NoError(t, err)

	return events
}

//nolint:revive // ctx-second matches the existing helpers in this package
func postLogin(
	t *testing.T, ctx context.Context, handler *Handler, identifier, password string,
) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(LoginRequest{Org: emailChangeOrg, Email: identifier, Password: password})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/auth/login", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	require.NoError(t, handler.Login(rec, req))

	return rec
}

func TestLoginByUsername(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")

	// Control: without a username, the name signs nobody in.
	r.Equal(http.StatusUnauthorized, postLogin(t, ctx, f.handler, "alice", emailChangePassword).Code)

	setUsernameRow(t, ctx, f.db, f.user.UID, "alice")

	for _, identifier := range []string{"alice", "ALICE", "  Alice ", "alice@acme.com", "Alice@Acme.com"} {
		rec := postLogin(t, ctx, f.handler, identifier, emailChangePassword)
		r.Equal(http.StatusOK, rec.Code, "%q: %s", identifier, rec.Body.String())

		var resp LoginResponse
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
		r.Equal(f.user.UID, resp.User.UID)
		r.Equal("alice", resp.User.Username)
	}

	rec := postLogin(t, ctx, f.handler, "", emailChangePassword)
	r.Equal(http.StatusUnprocessableEntity, rec.Code)
	r.Contains(rec.Body.String(), "Email or username is required")
}

// TestLoginEmailWinsOverUsername: an address without "@" (LDAP can provide
// one) keeps signing in its own account when someone else's username equals it.
func TestLoginEmailWinsOverUsername(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "bob")
	other := models.NewUser("other@acme.com")
	other.PasswordHash = f.user.PasswordHash
	r.NoError(f.db.CreateUser(ctx, other))
	setUsernameRow(t, ctx, f.db, other.UID, "bob")

	resp, err := f.svc.Login(ctx, emailChangeOrg, "bob", emailChangePassword, Context{})
	r.NoError(err)
	r.Equal(f.user.UID, resp.User.UID)
}

// TestLoginRefusalsAreAlike: a wrong password, an unknown username and an
// unknown email answer the same, each with one audit event carrying what was
// typed.
func TestLoginRefusalsAreAlike(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")
	setUsernameRow(t, ctx, f.db, f.user.UID, "alice")

	identifiers := []string{"alice", "alice@acme.com", "nobody", "nobody@acme.com", "not a name!"}

	bodies := map[string]struct{}{}

	for _, identifier := range identifiers {
		rec := postLogin(t, ctx, f.handler, identifier, "wrong-password")
		r.Equal(http.StatusUnauthorized, rec.Code, identifier)
		r.Equal(string(base.ErrorCodeInvalidCredentials), decodeErrorCode(t, rec))
		bodies[rec.Body.String()] = struct{}{}
	}

	r.Len(bodies, 1, "the body must not tell the cases apart: %v", bodies)

	typed := make([]string, 0, len(identifiers))

	for _, event := range listOrgEvents(t, ctx, f.db, f.org.UID, models.EventTypeAuthLoginFailed) {
		email, ok := event.Payload["email"].(string)
		r.True(ok)

		typed = append(typed, email)
	}

	r.ElementsMatch(identifiers, typed)
}

// TestLoginRefusalHashesTwice: a refusal costs two password hashes, derived or
// verified, whoever the identifier names and whether or not a sign-up is
// pending: one for the account, one for the pending sign-up.
func TestLoginRefusalHashesTwice(t *testing.T) {
	t.Parallel()

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")
	setUsernameRow(t, ctx, f.db, f.user.UID, "alice")

	passwordless := models.NewUser("sso@acme.com")
	require.NoError(t, f.db.CreateUser(ctx, passwordless))
	setUsernameRow(t, ctx, f.db, passwordless.UID, "sso-user")

	agent := models.NewUser("agent@acme.com")
	integrationUID := "11111111-1111-4111-8111-111111111111"
	agent.AgentIntegrationUID = &integrationUID

	f.svc.fullCfg.Auth.RegistrationEmailPattern = ".*"
	for _, address := range []string{"pending@acme.com", "sso@acme.com"} {
		_, err := f.svc.Register(ctx, RegisterRequest{Email: address, Password: "pending-password"})
		require.NoError(t, err)
	}

	hashed, verified := 0, 0
	f.svc.hashPassword = func(password string) (string, error) {
		require.Equal(t, "submitted", password)

		hashed++

		return "", errAcmeExploded // discarded: a failure must not change the answer
	}
	f.svc.verifyPassword = func(password, _ string) bool {
		require.Equal(t, "submitted", password)

		verified++

		return false
	}

	for identifier, wantVerified := range map[string]int{
		"nobody": 0, "nobody@acme.com": 0, "sso-user": 0,
		"alice": 1, "alice@acme.com": 1,
		"pending@acme.com": 1, "sso@acme.com": 1,
	} {
		hashed, verified = 0, 0
		_, err := f.svc.Login(ctx, emailChangeOrg, identifier, "submitted", Context{})
		require.ErrorIs(t, err, ErrInvalidCredentials, identifier)
		require.Equal(t, wantVerified, verified, identifier)
		require.Equal(t, 2, hashed+verified, identifier)
	}

	hashed, verified = 0, 0
	_, _, err := f.svc.checkLoginCredentials(ctx, emailChangeOrg, agent.Email, "submitted", agent, false)
	require.ErrorIs(t, err, ErrAgentAccount)
	require.Equal(t, ErrAgentAccount, f.svc.refusePendingRegistration(ctx, agent.Email, "submitted", err))
	require.Equal(t, 2, hashed+verified)
}

func TestLoginByUsernameAsksForTOTP(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")
	setUsernameRow(t, ctx, f.db, f.user.UID, "alice")
	enableTestTOTP(ctx, t, f.db, f.user)

	rec := postLogin(t, ctx, f.handler, "alice", emailChangePassword)
	r.Equal(http.StatusOK, rec.Code)

	var resp LoginResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))
	r.True(resp.Requires2FA)
	r.NotEmpty(resp.TempToken)
	r.Empty(resp.AccessToken)
}

func TestLoginLookupFailures(t *testing.T) {
	t.Parallel()

	w := newEdgeWorld(t)

	for name, fault := range map[string]sqlFault{
		"by email":    failingSQL("lower(email)"),
		"by username": failingSQL("(username = "),
	} {
		var err error

		w.fault.during(t, fault, func() { _, err = w.svc.Login(w.ctx, "", "alice", "whatever", Context{}) })
		require.ErrorIs(t, err, context.Canceled, name)
		require.NotErrorIs(t, err, ErrInvalidCredentials, name)
	}
}

// usernameLDAPLogin prepares a directory with one Alice, uid "alice".
func usernameLDAPLogin(t *testing.T, filter string) (*fakeLDAPDirectory, *Service, db.Service, context.Context) {
	t.Helper()

	dir := startFakeLDAPDirectory(t)
	dir.setServiceAccount()
	dir.setEntries(newFakeLDAPEntry(
		"uid=alice,ou=people,dc=example,dc=org", "directory-password",
		map[string][]string{"uid": {"alice"}, "mail": {"alice@acme.com"}, "cn": {"Alice"}},
	))

	svc, dbSvc, ctx := setupLDAPLoginTestService(t, newFakeLDAPConfig(dir, filter), nil)

	return dir, svc, dbSvc, ctx
}

func TestLoginByUsernameWithLDAP(t *testing.T) {
	t.Parallel()

	for _, filter := range []string{"(mail=%s)", "(uid=%s)"} {
		t.Run("passwordless account "+filter, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			dir, svc, dbSvc, ctx := usernameLDAPLogin(t, filter)
			user := models.NewUser("alice@acme.com")
			r.NoError(dbSvc.CreateUser(ctx, user))
			setUsernameRow(t, ctx, dbSvc, user.UID, "alice")

			// A refused bind is final: one attempt, one bind.
			_, err := svc.Login(ctx, "", "alice", "wrong", Context{})
			r.ErrorIs(err, ErrInvalidCredentials)

			_, binds := dir.contacts()
			r.Equal(1, binds)

			resp, err := svc.Login(ctx, "", "alice", "directory-password", Context{})
			r.NoError(err)
			r.Equal(user.UID, resp.User.UID)
		})
	}

	// The account signed in with her uid before, then takes it as username.
	t.Run("own uid as username", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		_, svc, dbSvc, ctx := usernameLDAPLogin(t, "(uid=%s)")

		first, err := svc.Login(ctx, "", "alice", "directory-password", Context{})
		r.NoError(err)
		setUsernameRow(t, ctx, dbSvc, first.User.UID, "alice")

		second, err := svc.Login(ctx, "", "alice", "directory-password", Context{})
		r.NoError(err)
		r.Equal(first.User.UID, second.User.UID)
	})

	t.Run("someone else holds the uid as username", func(t *testing.T) {
		t.Parallel()

		for name, hasPassword := range map[string]bool{"with a password": true, "without": false} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)

				dir, svc, dbSvc, ctx := usernameLDAPLogin(t, "(uid=%s)")

				squatter := models.NewUser("mallory@acme.com")

				if hasPassword {
					hash, err := edgePasswordHash()
					r.NoError(err)

					squatter.PasswordHash = &hash
				}

				r.NoError(dbSvc.CreateUser(ctx, squatter))
				setUsernameRow(t, ctx, dbSvc, squatter.UID, "alice")

				resp, err := svc.Login(ctx, "", "alice", "directory-password", Context{})
				r.NoError(err)
				r.NotEqual(squatter.UID, resp.User.UID)
				r.Equal("alice@acme.com", resp.User.Email)

				_, err = svc.Login(ctx, "", "alice", "wrong", Context{})
				r.ErrorIs(err, ErrInvalidCredentials)

				_, binds := dir.contacts()
				r.Equal(2, binds, "one bind per attempt")

				if hasPassword {
					own, ownErr := svc.Login(ctx, "", "alice", edgePassword, Context{})
					r.NoError(ownErr)
					r.Equal(squatter.UID, own.User.UID)
				}
			})
		}
	})

	t.Run("an email with a wrong local password stays local", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		dir, svc, dbSvc, ctx := usernameLDAPLogin(t, "(mail=%s)")
		hash, err := edgePasswordHash()
		r.NoError(err)

		user := models.NewUser("alice@acme.com")
		user.PasswordHash = &hash
		r.NoError(dbSvc.CreateUser(ctx, user))
		setUsernameRow(t, ctx, dbSvc, user.UID, "alice")

		_, err = svc.Login(ctx, "", "alice@acme.com", "directory-password", Context{})
		r.ErrorIs(err, ErrInvalidCredentials)

		searches, _ := dir.contacts()
		r.Zero(searches)

		// Control: by username the same mistake does reach the directory.
		_, err = svc.Login(ctx, "", "alice", "directory-password", Context{})
		r.ErrorIs(err, ErrInvalidCredentials, "an account with a password is never searched by its email")

		searches, _ = dir.contacts()
		r.Equal(1, searches)
	})
}

func TestUpdateMeUsername(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")

	second := models.NewOrganization("username-second", "Second")
	r.NoError(f.db.CreateOrganization(ctx, second))
	r.NoError(f.db.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(second.UID, f.user.UID, models.MemberRoleUser)))

	steps := []struct {
		body       string
		want       string
		wantEvents int
	}{
		{`{"username":" Alice "}`, "alice", 1},
		{`{"username":"ALICE"}`, "alice", 1},   // no-op
		{`{"username":null}`, "alice", 1},      // left alone
		{`{"name":"Alice Doe"}`, "alice", 1},   // absent
		{`{"username":"alice2"}`, "alice2", 2}, // changed
		{`{"username":""}`, "", 3},             // cleared
		{`{"username":""}`, "", 3},             // no-op
	}

	for _, step := range steps {
		rec := patchMe(t, ctx, f.handler, f.claimsA, step.body)
		r.Equal(http.StatusOK, rec.Code, "%s: %s", step.body, rec.Body.String())

		var me MeResponse
		r.NoError(json.Unmarshal(rec.Body.Bytes(), &me))
		r.Equal(step.want, me.User.Username, step.body)

		for _, orgUID := range []string{f.org.UID, second.UID} {
			r.Len(listOrgEvents(t, ctx, f.db, orgUID, models.EventTypeAuthUsernameChanged), step.wantEvents, step.body)
		}
	}

	pairs := map[string]string{}

	for _, event := range listOrgEvents(t, ctx, f.db, second.UID, models.EventTypeAuthUsernameChanged) {
		oldName, okOld := event.Payload[auditKeyOldUsername].(string)
		newName, okNew := event.Payload[auditKeyNewUsername].(string)
		r.True(okOld && okNew, "both keys are always present: %v", event.Payload)

		pairs[oldName] = newName
	}

	r.Equal(map[string]string{"": "alice", "alice": "alice2", "alice2": ""}, pairs)

	_, err := f.svc.Refresh(ctx, f.sessionB.RefreshToken)
	r.NoError(err, "a username change signs nobody out")
}

func TestUpdateMeUsernameRefusals(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		username string
		claims   func(claims Claims) *Claims
		setup    func(t *testing.T, ctx context.Context, f *emailChangeFixture)
		wantCode int
		wantErr  base.ErrorCode
		wantText string
	}{
		{
			name: "outside the grammar", username: "a b",
			wantCode: http.StatusBadRequest, wantErr: base.ErrorCodeValidationError, wantText: "3 to 32 characters",
		},
		{
			name: "reserved", username: "admin",
			wantCode: http.StatusBadRequest, wantErr: base.ErrorCodeValidationError,
			wantText: "This username is reserved",
		},
		{
			name: "username of another account", username: "Taken",
			setup: func(t *testing.T, ctx context.Context, f *emailChangeFixture) {
				t.Helper()

				other := models.NewUser("taken@acme.com")
				require.NoError(t, f.db.CreateUser(ctx, other))
				setUsernameRow(t, ctx, f.db, other.UID, "taken")
			},
			wantCode: http.StatusConflict, wantErr: base.ErrorCodeConflict, wantText: "already taken",
		},
		{
			name: "email of another account", username: "taken",
			setup: func(t *testing.T, ctx context.Context, f *emailChangeFixture) {
				t.Helper()
				require.NoError(t, f.db.CreateUser(ctx, models.NewUser("Taken")))
			},
			wantCode: http.StatusConflict, wantErr: base.ErrorCodeConflict, wantText: "already taken",
		},
		{
			name: "personal access token", username: "alice",
			claims:   func(claims Claims) *Claims { claims.pat = true; return &claims },
			wantCode: http.StatusForbidden, wantErr: base.ErrorCodePATForbidden,
		},
		{
			name: "impersonation", username: "alice",
			claims:   func(claims Claims) *Claims { claims.ImpersonatedBy = "some-admin-uid"; return &claims },
			wantCode: http.StatusForbidden, wantErr: base.ErrorCodeImpersonationForbidden,
		},
		{
			name: "demo account", username: "alice",
			setup: func(t *testing.T, ctx context.Context, f *emailChangeFixture) {
				t.Helper()

				demo := true
				require.NoError(t, f.db.UpdateUser(ctx, f.user.UID, &models.UserUpdate{Demo: &demo}))
			},
			wantCode: http.StatusForbidden, wantErr: base.ErrorCodeDemoReadOnly,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			f, ctx := newEmailChangeFixture(t, "old@acme.com")
			if tc.setup != nil {
				tc.setup(t, ctx, f)
			}

			claims := f.claimsA
			if tc.claims != nil {
				claims = tc.claims(*f.claimsA)
			}

			rec := patchMe(t, ctx, f.handler, claims, `{"username":"`+tc.username+`"}`)
			r.Equal(tc.wantCode, rec.Code, rec.Body.String())
			r.Contains(rec.Body.String(), tc.wantText)
			r.Equal(string(tc.wantErr), decodeErrorCode(t, rec))

			// The same refusal with a valid email change leaves the email alone.
			if tc.claims == nil {
				rec = patchMe(t, ctx, f.handler, claims, `{"username":"`+tc.username+
					`","email":"new@acme.com","currentPassword":"`+emailChangePassword+`"}`)
				r.Equal(tc.wantCode, rec.Code, rec.Body.String())
			}

			user, err := f.db.GetUser(ctx, f.user.UID)
			r.NoError(err)
			r.Nil(user.Username)
			r.Equal("old@acme.com", user.Email)
			r.Empty(listOrgEvents(t, ctx, f.db, f.org.UID, models.EventTypeAuthUsernameChanged))
		})
	}

	// An OAuth access token (MCP) never reaches the route, for the username as
	// for the email. The CLI's device flow mints a PAT, refused above.
	require.False(t, IsMCPCredentialRouteAllowed(
		&Claims{ClientID: CLIOAuthClientID, Scopes: []string{scopeMCPFull}}, http.MethodPatch, ImpersonationPathMe))
}

func TestUpdateMeUsernameReservedForSuperAdmin(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")
	superAdmin := true
	r.NoError(f.db.UpdateUser(ctx, f.user.UID, &models.UserUpdate{SuperAdmin: &superAdmin}))

	rec := patchMe(t, ctx, f.handler, f.claimsA, `{"username":"admin"}`)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
}

func TestUpdateMeUsernameRateLimit(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "alice@acme.com")

	// Successes count too; no-ops, clears and invalid names do not.
	for i := range usernameChangeMaxPerUser {
		name := []string{"alice", "alice2"}[i%2]

		r.Equal(http.StatusOK, patchMe(t, ctx, f.handler, f.claimsA, `{"username":"`+name+`"}`).Code)
		r.Equal(http.StatusOK, patchMe(t, ctx, f.handler, f.claimsA, `{"username":"`+name+`"}`).Code)
		r.Equal(http.StatusBadRequest, patchMe(t, ctx, f.handler, f.claimsA, `{"username":"!"}`).Code)
	}

	rec := patchMe(t, ctx, f.handler, f.claimsA, `{"username":"alice3"}`)
	r.Equal(http.StatusTooManyRequests, rec.Code, rec.Body.String())
	r.Equal(string(base.ErrorCodeRateLimited), decodeErrorCode(t, rec))

	r.Equal(http.StatusOK, patchMe(t, ctx, f.handler, f.claimsA, `{"username":""}`).Code, "clearing stays open")
}

func TestUpdateMeUsernameWithEmailAndName(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "old@acme.com")

	// A refused email leaves the username alone.
	rec := patchMe(t, ctx, f.handler, f.claimsA,
		`{"username":"alice","email":"new@acme.com","currentPassword":"wrongwrong"}`)
	r.Equal(http.StatusForbidden, rec.Code)

	user, err := f.db.GetUser(ctx, f.user.UID)
	r.NoError(err)
	r.Nil(user.Username)

	rec = patchMe(t, ctx, f.handler, f.claimsA,
		`{"username":"alice","name":"Alice","email":"new@acme.com","currentPassword":"`+emailChangePassword+`"}`)
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	user, err = f.db.GetUser(ctx, f.user.UID)
	r.NoError(err)
	r.Equal("alice", user.UsernameOrEmpty())
	r.Equal("Alice", user.Name)
	r.Equal("new@acme.com", user.Email)

	r.Len(listOrgEvents(t, ctx, f.db, f.org.UID, models.EventTypeAuthEmailChanged), 1)
	events := listOrgEvents(t, ctx, f.db, f.org.UID, models.EventTypeAuthUsernameChanged)
	r.Len(events, 1)
	r.Equal("alice", events[0].Payload[auditKeyNewUsername])
}

// beforeUserUpdate runs a function once, right before the first UPDATE of the
// users table: after the availability checks, so the unique index decides.
type beforeUserUpdate struct {
	once sync.Once
	run  func()
}

func (h *beforeUserUpdate) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if strings.HasPrefix(event.Query, `UPDATE "users"`) {
		h.once.Do(h.run)
	}

	return ctx
}

func (h *beforeUserUpdate) AfterQuery(context.Context, *bun.QueryEvent) {}

// TestUpdateMeUsernameLostRace: another account takes the name (or the
// address) between the check and the write.
func TestUpdateMeUsernameLostRace(t *testing.T) {
	t.Parallel()

	const both = `{"username":"alice","email":"new@acme.com","currentPassword":"` + emailChangePassword + `"}`

	username := "alice"

	for _, tc := range []struct {
		name, body, want string
		winner           func() *models.User
	}{
		{"username alone", `{"username":"alice"}`, "This username is already taken", func() *models.User {
			user := models.NewUser("winner@acme.com")
			user.Username = &username

			return user
		}},
		{"username, with an email change", both, "This username is already taken", func() *models.User {
			user := models.NewUser("winner@acme.com")
			user.Username = &username

			return user
		}},
		{"email, with a username change", both, "This email address is already used", func() *models.User {
			return models.NewUser("new@acme.com")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			f, ctx := newEmailChangeFixture(t, "old@acme.com")

			var winErr error

			f.db.DB().AddQueryHook(&beforeUserUpdate{run: func() { winErr = f.db.CreateUser(ctx, tc.winner()) }})

			rec := patchMe(t, ctx, f.handler, f.claimsA, tc.body)
			r.NoError(winErr)
			r.Equal(http.StatusConflict, rec.Code, rec.Body.String())
			r.Contains(rec.Body.String(), tc.want)

			user, err := f.db.GetUser(ctx, f.user.UID)
			r.NoError(err)
			r.Nil(user.Username)
			r.Equal("old@acme.com", user.Email)
		})
	}

	// The winner is gone again by the time the violation is explained.
	t.Run("nobody holds either any more", func(t *testing.T) {
		t.Parallel()

		f, ctx := newEmailChangeFixture(t, "old@acme.com")
		require.ErrorIs(t, f.svc.takenIdentifierError(ctx, &emailChange{
			user: f.user, newEmail: "new@acme.com", username: &usernameChange{user: f.user, newUsername: "alice"},
		}), ErrEmailAlreadyTaken)
	})
}

// testConcurrentUsername sends two requests for one name at once.
func testConcurrentUsername(t *testing.T, svc *Service, dbSvc db.Service) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()
	handler := NewHandler(svc, &config.Config{})

	const rounds = 5

	for range rounds {
		name := strings.ToLower(models.NewUser("x").UID[:8])

		var wg sync.WaitGroup

		start := make(chan struct{})
		recorders := make([]*httptest.ResponseRecorder, 2)
		errs := make([]error, len(recorders))

		for i := range recorders {
			user := models.NewUser(name + string(rune('a'+i)) + "@acme.com")
			r.NoError(dbSvc.CreateUser(ctx, user))

			recorders[i] = httptest.NewRecorder()
			reqCtx := context.WithValue(ctx, base.ContextKeyClaims, &Claims{UserUID: user.UID})
			req := httptest.NewRequestWithContext(reqCtx, http.MethodPatch, "/api/v1/auth/me",
				strings.NewReader(`{"username":"`+name+`"}`))

			wg.Go(func() {
				<-start

				errs[i] = handler.UpdateMe(recorders[i], req)
			})
		}

		close(start)
		wg.Wait()

		for _, err := range errs {
			r.NoError(err)
		}

		r.ElementsMatch([]int{http.StatusOK, http.StatusConflict}, []int{recorders[0].Code, recorders[1].Code})
	}
}

func TestConcurrentUsername_SQLite(t *testing.T) {
	t.Parallel()

	svc, dbSvc, _ := setupAuthTestService(t)
	testConcurrentUsername(t, svc, dbSvc)
}

func TestConcurrentUsername_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbSvc, err := postgres.New(ctx, &postgres.Config{
		Embedded: true, Port: testsupport.FreePort(t), RunMode: "test",
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	cfg := &config.Config{Auth: config.AuthConfig{Keys: signingkeys.Static([]byte("test-jwt-secret"))}}
	testConcurrentUsername(t, NewService(dbSvc, cfg.Auth, cfg, nil, nil), dbSvc)
}

func TestUpdateMeUsernameWhenTheStoreFails(t *testing.T) {
	t.Parallel()

	for name, fault := range map[string]sqlFault{
		"counting the attempt":  failingSQL("state_entries"),
		"checking the username": failingSQL("(username = "),
		"checking the emails":   failingSQL("lower(email)"),
		"writing":               failingSQL(`UPDATE "users"`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := newSelfEmailWorld(t)
			username := "alice"

			var err error

			w.fault.during(t, fault, func() {
				_, err = w.svc.UpdateProfile(w.ctx, w.claims, UpdateProfileRequest{Username: &username})
			})
			require.Error(t, err)

			user, getErr := w.dbSvc.GetUser(w.ctx, w.user.UID)
			require.NoError(t, getErr)
			require.Nil(t, user.Username)
		})
	}

	t.Run("the account is gone", func(t *testing.T) {
		t.Parallel()

		w := newEdgeWorld(t)
		username := "alice"
		_, err := w.svc.UpdateProfile(w.ctx, &Claims{UserUID: "nobody"}, UpdateProfileRequest{Username: &username})
		require.ErrorIs(t, err, ErrUserNotFound)
	})

	// The violation cannot be explained: the store's error is what comes back.
	t.Run("explaining a lost race", func(t *testing.T) {
		t.Parallel()

		w := newSelfEmailWorld(t)
		change := &emailChange{
			user: w.user, newEmail: "new@acme.com", username: &usernameChange{user: w.user, newUsername: "alice"},
		}

		var err error

		w.fault.during(t, failingSQL("(username = "), func() { err = w.svc.takenIdentifierError(w.ctx, change) })
		require.ErrorIs(t, err, context.Canceled)
	})
}

// TestUsernameIsNotShownToOthers: the owner sees their username in /auth/me
// and in their export; the admin deciding on their membership request does not.
func TestUsernameIsNotShownToOthers(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f, ctx := newEmailChangeFixture(t, "admin-user@acme.com")

	requester := models.NewUser("requester@acme.com")
	r.NoError(f.db.CreateUser(ctx, requester))
	setUsernameRow(t, ctx, f.db, requester.UID, "hidden-name")

	_, err := f.svc.CreateMembershipRequest(ctx, requester.UID,
		MembershipRequestCreateRequest{OrgSlug: emailChangeOrg})
	r.NoError(err)

	list, err := f.svc.ListOrgMembershipRequests(ctx, emailChangeOrg, "")
	r.NoError(err)

	raw, err := json.Marshal(list)
	r.NoError(err)
	r.Contains(string(raw), "requester@acme.com")
	r.NotContains(string(raw), "hidden-name")

	export, err := f.svc.ExportAccount(ctx, requester.UID)
	r.NoError(err)
	r.Equal("hidden-name", export.Profile.Username)
}
