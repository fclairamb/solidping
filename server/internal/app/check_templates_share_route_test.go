package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// TestCheckTemplateShareRoutes runs the sharing routes of spec 2026-12-17-32
// through the registered router: who sets a visibility, the public read with
// no auth (CORS open, cached a minute), the public list, and the resolve that
// sits next to the public read.
func TestCheckTemplateShareRoutes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newMembersRouteEnv(t)
	orgPath := "/api/v1/orgs/" + env.orgSlug

	call := func(method, path, token string, body any) (int, []byte, http.Header) {
		t.Helper()

		var reader io.Reader
		if body != nil {
			encoded, err := json.Marshal(body)
			r.NoError(err)

			reader = bytes.NewReader(encoded)
		}

		resp := env.do(method, path, token, "application/json", reader)
		defer func() { _ = resp.Body.Close() }()

		raw, err := io.ReadAll(resp.Body)
		r.NoError(err)

		return resp.StatusCode, raw, resp.Header
	}

	admin := env.jwts[models.MemberRoleAdmin]

	code, raw, _ := call(http.MethodPost, orgPath+"/checks", admin, map[string]any{
		"name": "Acme home", "slug": "acme-home", "type": "http",
		"config": map[string]any{"url": "https://www.acme.com"},
	})
	r.Equal(http.StatusCreated, code, string(raw))

	var source struct {
		UID string `json:"uid"`
	}
	r.NoError(json.Unmarshal(raw, &source))

	code, raw, _ = call(http.MethodPost, orgPath+"/checks/"+source.UID+"/template", admin,
		map[string]any{"slug": "acme-home-template"})
	r.Equal(http.StatusCreated, code, string(raw))

	visibilityPath := orgPath + "/checks/acme-home-template/template/visibility"
	publicPath := orgPath + "/check-templates/acme-home-template"

	// Private: the public read is a 404.
	code, _, _ = call(http.MethodGet, publicPath, "", nil)
	r.Equal(http.StatusNotFound, code)

	// A user is not an admin.
	code, raw, _ = call(http.MethodPut, visibilityPath, env.jwts[models.MemberRoleUser],
		map[string]any{"visibility": "link"})
	r.Equal(http.StatusForbidden, code, string(raw))

	// An admin shares by link, but cannot list.
	code, raw, _ = call(http.MethodPut, visibilityPath, admin, map[string]any{"visibility": "listed"})
	r.Equal(http.StatusForbidden, code, string(raw))

	code, raw, _ = call(http.MethodPut, visibilityPath, admin, map[string]any{"visibility": "link"})
	r.Equal(http.StatusOK, code, string(raw))
	r.Contains(string(raw), `"visibility":"link"`)

	code, raw, headers := call(http.MethodGet, publicPath, "", nil)
	r.Equal(http.StatusOK, code, string(raw))
	r.Equal("public, max-age=60", headers.Get("Cache-Control"))
	r.Equal("*", headers.Get("Access-Control-Allow-Origin"))
	r.Contains(string(raw), `"ref": "members-route-org/acme-home-template"`)

	// Link is listed nowhere.
	code, raw, headers = call(http.MethodGet, "/api/v1/check-templates", "", nil)
	r.Equal(http.StatusOK, code, string(raw))
	r.Equal("*", headers.Get("Access-Control-Allow-Origin"))
	r.JSONEq(`{"data": []}`, string(raw))

	// A super admin lists it.
	superToken := env.superAdminToken(t)
	code, raw, _ = call(http.MethodPut, visibilityPath, superToken, map[string]any{"visibility": "listed"})
	r.Equal(http.StatusOK, code, string(raw))

	code, raw, _ = call(http.MethodGet, "/api/v1/check-templates?type=http&q=acme", "", nil)
	r.Equal(http.StatusOK, code, string(raw))
	r.Contains(string(raw), `"ref":"members-route-org/acme-home-template"`)

	// The resolve next to the public read: authenticated, a viewer refused.
	code, raw, headers = call(http.MethodPost, orgPath+"/check-templates/resolve", env.jwts[models.MemberRoleUser],
		map[string]any{"source": "members-route-org/acme-home-template"})
	r.Equal(http.StatusOK, code, string(raw))
	r.Empty(headers.Get("Access-Control-Allow-Origin"))

	code, _, _ = call(http.MethodPost, orgPath+"/check-templates/resolve", env.jwts[models.MemberRoleViewer],
		map[string]any{"source": "members-route-org/acme-home-template"})
	r.Equal(http.StatusForbidden, code)

	code, _, _ = call(http.MethodPost, orgPath+"/check-templates/resolve", "",
		map[string]any{"source": "members-route-org/acme-home-template"})
	r.Equal(http.StatusUnauthorized, code)

	// The download, for any member.
	code, raw, headers = call(http.MethodGet, orgPath+"/checks/acme-home-template/template/document",
		env.jwts[models.MemberRoleViewer], nil)
	r.Equal(http.StatusOK, code, string(raw))
	r.Equal(`attachment; filename="acme-home-template.template.json"`, headers.Get("Content-Disposition"))
}

// superAdminToken signs in a super admin who is also an admin of the org.
func (e *membersRouteEnv) superAdminToken(t *testing.T) string {
	t.Helper()

	r := require.New(t)
	ctx := context.Background()

	hash, err := passwords.Hash(membersRouteTestPassword)
	r.NoError(err)

	now := time.Now()
	user := models.NewUser("root@members-route.example")
	user.PasswordHash = &hash
	user.EmailVerifiedAt = &now
	user.SuperAdmin = true
	r.NoError(e.server.dbService.CreateUser(ctx, user))

	member := models.NewOrganizationMember(e.orgUID, user.UID, models.MemberRoleAdmin)
	member.JoinedAt = &now
	r.NoError(e.server.dbService.CreateOrganizationMember(ctx, member))

	return e.login(user.Email)
}
