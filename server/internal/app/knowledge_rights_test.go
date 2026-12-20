package app

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// TestKnowledgeRights walks the rights of spec 2026-12-11-11 on the REST
// surface: a viewer in a team with edit on the parent group edits a
// sub-group's context, a viewer without it is refused, the org's context needs
// an admin, and everyone reads.
func TestKnowledgeRights(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newTeamEnv(t)
	viewer := env.viewerToken

	// The team right on "core" reaches the sub-group "core-api" and its check.
	sub := env.mustCreate("/knowledge", viewer,
		`{"scopeType":"group","scopeUid":"core-api","kind":"context","body":"Runs on web-01",`+
			`"fields":{"owner":"core team","criticality":"high"}}`)
	env.mustCreate("/knowledge", viewer,
		`{"scopeType":"check","scopeUid":"`+env.checkInCoreAPI+`","kind":"note","title":"Disk","body":"fills on Sunday"}`)

	status, out := env.call(http.MethodPatch, "/knowledge/"+sub, viewer, `{"body":"Runs on web-02"}`)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.InEpsilon(2.0, out["version"], 0)

	status, out = env.call(http.MethodPost, "/knowledge/"+sub+"/revert", viewer, `{"version":1}`)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Equal("Runs on web-01", out["body"])

	// Another group is out of the team's reach.
	status, out = env.call(http.MethodPost, "/knowledge", viewer,
		`{"scopeType":"group","scopeUid":"other","kind":"context","body":"x"}`)
	requireTeamRefusal(t, status, out, "writing the context of another group")

	// The org's context needs an admin: neither the viewer nor a plain user.
	status, out = env.call(http.MethodPost, "/knowledge", viewer, `{"scopeType":"org","kind":"context","body":"x"}`)
	r.Equalf(http.StatusForbidden, status, "%v", out)
	status, out = env.call(http.MethodPost, "/knowledge", env.userToken, `{"scopeType":"org","kind":"context","body":"x"}`)
	r.Equalf(http.StatusForbidden, status, "%v", out)
	r.Contains(out["title"], "admin")

	admin := env.adminToken()
	env.mustCreate("/knowledge", admin, `{"scopeType":"org","kind":"context","body":"Acme runs on two datacenters"}`)

	// A viewer without any team right reads everything and changes nothing.
	plain := env.plainViewerToken(t)

	status, out = env.call(http.MethodGet, "/knowledge?scopeType=group&scopeUid=core-api", plain, ``)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Equal(false, out["canEdit"])
	r.NotEmpty(out["readOnlyReason"])
	r.Len(out["data"], 1)

	status, out = env.call(http.MethodPatch, "/knowledge/"+sub, plain, `{"body":"no"}`)
	r.Equalf(http.StatusForbidden, status, "%v", out)
	r.Equal(string(base.ErrorCodeForbidden), out["code"])

	status, out = env.call(http.MethodGet, "/knowledge/"+sub+"/versions", plain, ``)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Len(out["data"], 3)

	status, out = env.call(http.MethodGet, "/knowledge/"+sub, plain, ``)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Equal(false, out["canEdit"])

	// What the agent sees, on the check and on an incident of it.
	status, out = env.call(http.MethodGet, "/checks/"+env.checkInCoreAPI+"/context", plain, ``)
	r.Equalf(http.StatusOK, status, "%v", out)

	markdown, _ := out["markdown"].(string)
	r.True(strings.Contains(markdown, "Acme runs on two datacenters"), markdown)
	r.Contains(markdown, "Runs on web-01")
	r.Contains(markdown, "### Disk")
	r.InEpsilon(32768.0, out["budgetBytes"], 0)

	incident := models.NewIncident(env.org.UID, env.checkInCoreAPI, time.Now(), "down")
	r.NoError(env.server.dbService.CreateIncident(t.Context(), incident))

	status, out = env.call(http.MethodGet, "/incidents/"+incident.UID+"/context", plain, ``)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Contains(out["markdown"], "Runs on web-01")

	// Errors keep their codes.
	status, out = env.call(http.MethodPost, "/knowledge", admin,
		`{"scopeType":"org","kind":"note","title":"Key","body":"-----BEGIN RSA PRIVATE KEY-----"}`)
	r.Equalf(http.StatusUnprocessableEntity, status, "%v", out)
	r.Equal(string(base.ErrorCodeValidationError), out["code"])

	status, out = env.call(http.MethodPost, "/knowledge", admin, `{"scopeType":"org","kind":"context","body":"twice"}`)
	r.Equalf(http.StatusConflict, status, "%v", out)

	status, _ = env.call(http.MethodPost, "/knowledge", admin, `not json`)
	r.Equal(http.StatusUnprocessableEntity, status)
	status, _ = env.call(http.MethodPatch, "/knowledge/"+sub, admin, `not json`)
	r.Equal(http.StatusUnprocessableEntity, status)
	status, _ = env.call(http.MethodPost, "/knowledge/"+sub+"/revert", admin, `not json`)
	r.Equal(http.StatusUnprocessableEntity, status)

	status, _ = env.call(http.MethodGet, "/knowledge/00000000-0000-0000-0000-000000000000", admin, ``)
	r.Equal(http.StatusNotFound, status)
	status, _ = env.call(http.MethodGet, "/checks/nope/context", admin, ``)
	r.Equal(http.StatusNotFound, status)
	status, _ = env.call(http.MethodGet, "/incidents/00000000-0000-0000-0000-000000000000/context", admin, ``)
	r.Equal(http.StatusNotFound, status)
	status, _ = env.call(http.MethodGet, "/knowledge?kind=runbook", admin, ``)
	r.Equal(http.StatusUnprocessableEntity, status)

	status, out = env.call(http.MethodDelete, "/knowledge/"+sub, viewer, ``)
	r.Equalf(http.StatusNoContent, status, "%v", out)
}

func (e *teamEnv) plainViewerToken(t *testing.T) string {
	t.Helper()

	return e.memberToken(t, "plain-viewer@viewerguard.example", models.MemberRoleViewer)
}

func (e *teamEnv) memberToken(t *testing.T, email string, role models.MemberRole) string {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	now := time.Now()

	user := models.NewUser(email)
	r.NoError(e.server.dbService.CreateUser(ctx, user))

	member := models.NewOrganizationMember(e.org.UID, user.UID, role)
	member.JoinedAt = &now
	r.NoError(e.server.dbService.CreateOrganizationMember(ctx, member))

	return mintTestToken(t, e.server, user.UID, e.org.Slug, string(role), false)
}
