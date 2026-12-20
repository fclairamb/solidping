package integrations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

// credentialCase is one integration type whose public settings hold a
// credential, with the stored settings and the key that carries the URL.
type credentialCase struct {
	connType models.ConnectionType
	urlKey   string
	url      string
	host     string
	settings models.JSONMap
}

func credentialCases() []credentialCase {
	chat := func(connType models.ConnectionType, raw, host string) credentialCase {
		return credentialCase{
			connType: connType, urlKey: "webhook_url", url: raw, host: host,
			settings: models.JSONMap{"webhook_url": raw},
		}
	}

	webhookURL := "https://receiver.example.com/hooks/secret-path?token=secret-query"

	return []credentialCase{
		chat(models.ConnectionTypeSlackWebhook, "https://hooks.slack.com/services/T0/B0/secret", "hooks.slack.com"),
		chat(models.ConnectionTypeDiscord, "https://discord.com/api/webhooks/1/secret", "discord.com"),
		chat(models.ConnectionTypeGoogleChat,
			"https://chat.googleapis.com/v1/spaces/AAA/messages?key=secret-key&token=secret", "chat.googleapis.com"),
		chat(models.ConnectionTypeMattermost, "https://mm.example.com/hooks/secret", "mm.example.com"),
		chat(models.ConnectionTypeMSTeams,
			"https://acme.webhook.office.com/webhookb2/secret/IncomingWebhook/x/y", "acme.webhook.office.com"),
		{
			connType: models.ConnectionTypeWebhook, urlKey: "url", url: webhookURL, host: "receiver.example.com",
			settings: models.JSONMap{
				"url":           webhookURL,
				"headers":       map[string]any{"Authorization": "Bearer secret-header"},
				"signingSecret": "whsec_c2VjcmV0LXNpZ25pbmc=",
			},
		},
	}
}

// addMember creates a user with a membership of the given role and returns it.
func (e *handlerTestEnv) addMember(
	t *testing.T, email string, role models.MemberRole,
) (*models.User, *models.OrganizationMember) {
	t.Helper()

	r := require.New(t)
	user := models.NewUser(email)
	r.NoError(e.db.CreateUser(t.Context(), user))

	member := models.NewOrganizationMember(e.org.UID, user.UID, role)
	r.NoError(e.db.CreateOrganizationMember(t.Context(), member))

	return user, member
}

// getAs issues GET /integrations/:uid as an authenticated user whose JWT still
// claims claimedRole, which may differ from the live membership.
func (e *handlerTestEnv) getAs(t *testing.T, user *models.User, claimedRole, uid string) map[string]any {
	t.Helper()

	ctx := context.WithValue(t.Context(), base.ContextKeyOrganization, e.org)
	ctx = context.WithValue(ctx, base.ContextKeyUser, user)
	ctx = context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{
		UserUID: user.UID, OrgSlug: e.org.Slug, Role: claimedRole,
	})

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, e.basePath()+"/"+uid, nil)
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))

	return out
}

func (e *handlerTestEnv) createRaw(t *testing.T, tc credentialCase) string {
	t.Helper()

	conn := models.NewIntegration(e.org.UID, tc.connType, string(tc.connType))
	settings := models.JSONMap{}

	for k, v := range tc.settings {
		settings[k] = v
	}

	conn.Settings = settings
	require.NoError(t, e.db.CreateChannel(t.Context(), conn))

	return conn.UID
}

// Every member reads GET /integrations/:uid, but the URL of a chat webhook is
// a credential: below admin it keeps only its scheme and host.
func TestGetIntegrationMasksCredentialsBelowAdmin(t *testing.T) {
	t.Parallel()

	env := newHandlerTestEnv(t)
	viewer, _ := env.addMember(t, "viewer@acme.test", models.MemberRoleViewer)
	user, _ := env.addMember(t, "user@acme.test", models.MemberRoleUser)
	admin, _ := env.addMember(t, "admin@acme.test", models.MemberRoleAdmin)
	owner, _ := env.addMember(t, "owner@acme.test", models.MemberRoleOwner)
	superAdmin := models.NewUser("root@acme.test")
	superAdmin.SuperAdmin = true
	require.NoError(t, env.db.CreateUser(t.Context(), superAdmin))

	for _, tc := range credentialCases() {
		t.Run(string(tc.connType), func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			uid := env.createRaw(t, tc)

			for _, caller := range []*models.User{viewer, user} {
				body := env.getAs(t, caller, "admin", uid) // a lying claim changes nothing
				settings, ok := body["settings"].(map[string]any)
				r.True(ok)
				r.Equal(true, body["masked"], caller.Email)
				r.Equal("https://"+tc.host+"/…", settings[tc.urlKey], caller.Email)

				raw, err := json.Marshal(body)
				r.NoError(err)
				r.NotContains(string(raw), "secret", caller.Email)

				if tc.connType == models.ConnectionTypeWebhook {
					r.Equal(map[string]any{"Authorization": "…"}, settings["headers"])
					r.Equal("…", settings["signingSecret"])
				}
			}

			// Positive control: admins, owners and super admins read the stored values.
			for _, caller := range []*models.User{admin, owner, superAdmin} {
				body := env.getAs(t, caller, "viewer", uid)
				settings, ok := body["settings"].(map[string]any)
				r.True(ok)
				r.Nil(body["masked"], caller.Email)
				r.Equal(tc.url, settings[tc.urlKey], caller.Email)

				if tc.connType == models.ConnectionTypeWebhook {
					r.Equal(map[string]any{"Authorization": "Bearer secret-header"}, settings["headers"])
					r.Equal("whsec_c2VjcmV0LXNpZ25pbmc=", settings["signingSecret"])
				}
			}
		})
	}
}

// A demotion takes effect on the next request, with the same token: the role
// is read from the membership row, not from the JWT claim.
func TestGetIntegrationMasksCredentialsAfterDemotion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newHandlerTestEnv(t)
	cases := credentialCases()
	uid := env.createRaw(t, cases[0])
	user, member := env.addMember(t, "demoted@acme.test", models.MemberRoleAdmin)

	settings, ok := env.getAs(t, user, "admin", uid)["settings"].(map[string]any)
	r.True(ok)
	r.Equal(cases[0].url, settings["webhook_url"])

	demoted := models.MemberRoleUser
	r.NoError(env.db.UpdateOrganizationMember(t.Context(), member.UID, models.OrganizationMemberUpdate{Role: &demoted}))

	body := env.getAs(t, user, "admin", uid)
	settings, ok = body["settings"].(map[string]any)
	r.True(ok)
	r.Equal("https://hooks.slack.com/…", settings["webhook_url"])
	r.Equal(true, body["masked"])
}

// Without a user on the context (a service request) nothing is revealed.
func TestGetIntegrationMasksCredentialsWithoutUser(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newHandlerTestEnv(t)
	uid := env.createRaw(t, credentialCases()[0])

	rec := env.do(t, "admin", http.MethodGet, env.basePath()+"/"+uid, nil)
	r.Equal(http.StatusOK, rec.Code)
	r.NotContains(rec.Body.String(), "secret")
}

func TestMaskCredentials(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	integrations.MaskCredentials(nil)

	noSettings := &integrations.IntegrationResponse{Type: "webhook"}
	integrations.MaskCredentials(noSettings)
	r.False(noSettings.Masked)

	// Nothing to hide: an empty URL, an empty header map, a type with no
	// credential setting.
	empty := &integrations.IntegrationResponse{
		Type:     "webhook",
		Settings: map[string]any{"url": "", "headers": map[string]any{}},
	}
	integrations.MaskCredentials(empty)
	r.False(empty.Masked)

	zulip := &integrations.IntegrationResponse{
		Type:     "zulip",
		Settings: map[string]any{"site_url": "https://acme.zulipchat.com"},
	}
	integrations.MaskCredentials(zulip)
	r.False(zulip.Masked)
	r.Equal("https://acme.zulipchat.com", zulip.Settings["site_url"])

	// A typed header map is masked too.
	typed := &integrations.IntegrationResponse{
		Type:     "webhook",
		Settings: map[string]any{"headers": map[string]string{"X-Key": "v"}},
	}
	integrations.MaskCredentials(typed)
	r.True(typed.Masked)
	r.Equal(map[string]any{"X-Key": "…"}, typed.Settings["headers"])
}

// Neither a missing user nor a user who is not a member reads credentials.
func TestCanReadCredentialsWithoutMembership(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newHandlerTestEnv(t)

	r.False(env.svc.CanReadCredentials(t.Context(), nil, env.org.UID))

	outsider := models.NewUser("outsider@acme.test")
	r.NoError(env.db.CreateUser(t.Context(), outsider))
	r.False(env.svc.CanReadCredentials(t.Context(), outsider, env.org.UID))
}

// registerTestRoutes wires the two org-member test endpoints that surface
// credential URLs in their error text, exactly as app/server.go does.
func (e *handlerTestEnv) registerTestRoutes() {
	handler := integrations.NewHandler(e.svc, &config.Config{})
	e.router.NewGroup("/api/v1/orgs/:org/integrations").POST("/:uid/test", handler.TestIntegration)
	e.router.NewGroup("/api/v1/orgs/:org/integrations/a2a").POST("/resolve-card", handler.ResolveA2ACard)
}

// postAs issues POST <path> with a JSON body as an authenticated user whose
// JWT still claims claimedRole. A nil user is a service request: no user and
// no claims in the context at all.
func (e *handlerTestEnv) postAs(
	t *testing.T, user *models.User, claimedRole, path string, body any,
) map[string]any {
	t.Helper()

	r := require.New(t)

	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		r.NoError(err)
	}

	ctx := context.WithValue(t.Context(), base.ContextKeyOrganization, e.org)
	if user != nil {
		ctx = context.WithValue(ctx, base.ContextKeyUser, user)
		ctx = context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{
			UserUID: user.UID, OrgSlug: e.org.Slug, Role: claimedRole,
		})
	}

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewBuffer(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))

	return out
}

// canaryWebhookURL is a webhook URL no server will answer on: the connection
// is refused locally, so the test never touches the network, and the path and
// query canaries must never reach a below-admin reader.
const canaryWebhookURL = "http://127.0.0.1:1/hooks/SECRET_PATH_CANARY?token=SECRET_QUERY_CANARY"

// POST /integrations/:uid/test reports the URL a failed delivery was attempted
// on. That URL is a credential: the webhook sender already cuts it down to
// scheme and host in its transport errors, and below admin the handler masks
// whatever URL remains.
func TestTestIntegrationMasksWebhookURLBelowAdmin(t *testing.T) {
	t.Parallel()

	env := newHandlerTestEnv(t)
	env.registerTestRoutes()
	viewer, _ := env.addMember(t, "viewer@acme.test", models.MemberRoleViewer)
	user, _ := env.addMember(t, "user@acme.test", models.MemberRoleUser)
	admin, _ := env.addMember(t, "admin@acme.test", models.MemberRoleAdmin)
	owner, _ := env.addMember(t, "owner@acme.test", models.MemberRoleOwner)
	superAdmin := models.NewUser("root@acme.test")
	superAdmin.SuperAdmin = true
	require.NoError(t, env.db.CreateUser(t.Context(), superAdmin))

	uid := env.createRaw(t, credentialCase{
		connType: models.ConnectionTypeWebhook,
		settings: models.JSONMap{"url": canaryWebhookURL},
	})

	// Below admin — including a caller whose JWT still claims admin — the
	// host survives, the path and query do not.
	for _, caller := range []*models.User{viewer, user} {
		out := env.postAs(t, caller, "admin", env.basePath()+"/"+uid+"/test", nil)
		r := require.New(t)
		r.Equal(false, out["success"], caller.Email)

		errText, ok := out["error"].(string)
		r.True(ok, caller.Email)
		r.Contains(errText, "http://127.0.0.1:1/…", caller.Email)
		r.NotContains(errText, "SECRET_PATH_CANARY", caller.Email)
		r.NotContains(errText, "SECRET_QUERY_CANARY", caller.Email)
	}

	// Lying claim: a demoted member whose JWT still says "admin" is masked
	// like any other below-admin caller (live membership decides).
	lied := env.postAs(t, user, "admin", env.basePath()+"/"+uid+"/test", nil)
	r := require.New(t)
	r.Contains(lied["error"], "http://127.0.0.1:1/…")
	r.NotContains(lied["error"], "SECRET_PATH_CANARY")

	// A service request (no user in the context) reads nothing in full.
	none := env.postAs(t, nil, "", env.basePath()+"/"+uid+"/test", nil)
	r.Contains(none["error"], "http://127.0.0.1:1/…")
	r.NotContains(none["error"], "SECRET_PATH_CANARY")

	// Admins, owners and super admins get the sender's own error. Webhook
	// senders redact the URL from their transport errors at the source (the
	// URL is a bearer capability and those errors get logged), so even they
	// read only scheme and host, never the secret path or query.
	for _, caller := range []*models.User{admin, owner, superAdmin} {
		out := env.postAs(t, caller, "viewer", env.basePath()+"/"+uid+"/test", nil)
		errText, ok := out["error"].(string)
		r.True(ok, caller.Email)
		r.Contains(errText, `Post "http://127.0.0.1:1"`, caller.Email)
		r.NotContains(errText, "SECRET_PATH_CANARY", caller.Email)
		r.NotContains(errText, "SECRET_QUERY_CANARY", caller.Email)
	}
}

// POST /integrations/a2a/resolve-card is on the org member group, not the
// admin one, and a failed card resolution quotes the agent card URL: below
// admin it is masked too.
func TestResolveA2ACardMasksCardURLBelowAdmin(t *testing.T) {
	t.Parallel()

	env := newHandlerTestEnv(t)
	env.registerTestRoutes()
	user, _ := env.addMember(t, "user@acme.test", models.MemberRoleUser)
	admin, _ := env.addMember(t, "admin@acme.test", models.MemberRoleAdmin)

	cardURL := "http://127.0.0.1:1/.well-known/SECRET_PATH_CANARY?token=SECRET_QUERY_CANARY"
	body := map[string]any{"settings": map[string]any{"agent_card_url": cardURL}}

	out := env.postAs(t, user, "admin", env.basePath()+"/a2a/resolve-card", body)
	r := require.New(t)
	r.Equal(false, out["success"])

	errText, ok := out["error"].(string)
	r.True(ok, out["error"])
	r.Contains(errText, "http://127.0.0.1:1/…")
	r.NotContains(errText, "SECRET_PATH_CANARY")
	r.NotContains(errText, "SECRET_QUERY_CANARY")

	// A service request masks as well.
	none := env.postAs(t, nil, "", env.basePath()+"/a2a/resolve-card", body)
	r.Contains(none["error"], "http://127.0.0.1:1/…")
	r.NotContains(none["error"], "SECRET_PATH_CANARY")

	// Positive control: an admin reads the full error.
	adminOut := env.postAs(t, admin, "user", env.basePath()+"/a2a/resolve-card", body)
	r.Contains(adminOut["error"], "SECRET_PATH_CANARY")
	r.Contains(adminOut["error"], "SECRET_QUERY_CANARY")
}
