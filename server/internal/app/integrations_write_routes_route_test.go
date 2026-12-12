package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// integrationRouteCall issues one JSON request and returns status and body.
func integrationRouteCall(
	t *testing.T, env *membersRouteEnv, method, path, token string, body any,
) (int, string) {
	t.Helper()

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)

		reader = bytes.NewReader(raw)
	}

	resp := env.do(method, path, token, "application/json", reader)
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	return resp.StatusCode, string(raw)
}

// TestIntegrationWriteRoutesAreAdminOnly covers GHSA-jccr-gw48-wq9m §1 over
// the real router: a `user` can no longer create, edit, disable, rotate or
// delete a notification channel, on the canonical /integrations prefix and the
// /channels alias. Reading (masked) and the test button stay open to `user`.
func TestIntegrationWriteRoutesAreAdminOnly(t *testing.T) {
	t.Parallel()

	env := newMembersRouteEnv(t)

	for _, prefix := range []string{"integrations", "channels"} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			base0 := "/api/v1/orgs/" + env.orgSlug + "/" + prefix
			admin := env.jwts[models.MemberRoleAdmin]

			create := map[string]any{
				"type": "webhook", "name": "hook-" + prefix,
				"settings": map[string]any{"url": "https://127.0.0.1:1/hook"},
			}

			status, body := integrationRouteCall(t, env, http.MethodPost, base0, admin, create)
			r.Equal(http.StatusCreated, status, body)

			var created struct {
				UID string `json:"uid"`
			}
			r.NoError(json.Unmarshal([]byte(body), &created))

			item := base0 + "/" + created.UID

			for _, role := range []models.MemberRole{models.MemberRoleUser, models.MemberRoleViewer} {
				token := env.jwts[role]

				for _, call := range []struct {
					method, path string
					body         any
				}{
					{http.MethodPost, base0, create},
					{http.MethodPatch, item, map[string]any{"settings": map[string]any{"url": "https://acme.example/x"}}},
					{http.MethodPatch, item, map[string]any{"enabled": false}},
					{http.MethodPost, item + "/rotate-secret", nil},
					{http.MethodDelete, item, nil},
				} {
					got, gotBody := integrationRouteCall(t, env, call.method, call.path, token, call.body)
					r.Equal(http.StatusForbidden, got, "%s %s as %s: %s", call.method, call.path, role, gotBody)
					r.Contains(gotBody, string(base.ErrorCodeForbidden))
				}
			}

			// A `user` still reads the channel and can send a test.
			user := env.jwts[models.MemberRoleUser]
			status, body = integrationRouteCall(t, env, http.MethodGet, base0, user, nil)
			r.Equal(http.StatusOK, status, body)
			status, body = integrationRouteCall(t, env, http.MethodGet, item, user, nil)
			r.Equal(http.StatusOK, status, body)
			r.Contains(body, `"enabled":true`, "the refused writes changed nothing")
			status, body = integrationRouteCall(t, env, http.MethodPost, item+"/test", user, nil)
			r.Equal(http.StatusOK, status, body)

			// Positive control: an admin does all four writes.
			status, body = integrationRouteCall(t, env, http.MethodPatch, item, admin, map[string]any{"enabled": false})
			r.Equal(http.StatusOK, status, body)
			status, body = integrationRouteCall(t, env, http.MethodPost, item+"/rotate-secret", admin, nil)
			r.Equal(http.StatusOK, status, body)
			status, body = integrationRouteCall(t, env, http.MethodDelete, item, admin, nil)
			r.Equal(http.StatusNoContent, status, body)
		})
	}

	// Private settings stay masked for a `user`.
	r := require.New(t)
	channels := "/api/v1/orgs/" + env.orgSlug + "/integrations"
	status, body := integrationRouteCall(t, env, http.MethodPost, channels, env.jwts[models.MemberRoleAdmin],
		map[string]any{
			"type": "pagerduty", "name": "pd",
			"settings": map[string]any{"routing_key": "pd-routing-s3cr3t"},
		})
	r.Equal(http.StatusCreated, status, body)

	var pd struct {
		UID string `json:"uid"`
	}
	r.NoError(json.Unmarshal([]byte(body), &pd))

	status, body = integrationRouteCall(t, env, http.MethodGet, channels+"/"+pd.UID, env.jwts[models.MemberRoleUser], nil)
	r.Equal(http.StatusOK, status, body)
	r.NotContains(body, "pd-routing-s3cr3t")
	r.Contains(body, "routing_key")

	// Freebox pairing creates an integration row: admin-only too.
	pair := "/api/v1/orgs/" + env.orgSlug + "/integrations/freebox/pair"
	status, body = integrationRouteCall(t, env, http.MethodPost, pair, env.jwts[models.MemberRoleUser], map[string]any{})
	r.Equal(http.StatusForbidden, status, body)
}
