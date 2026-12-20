package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// viewerTeamRightRoutes are the write routes a team right opens to a viewer
// (spec 2026-12-08-03). They are registered through orgTeamGroup and check the
// object they change against the request's team scope. Any other org-scoped
// write route keeps refusing a viewer whatever their teams, which
// TestViewerTeamRightOpensOnlyTheseRoutes proves on the real route table.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const maps.
var viewerTeamRightRoutes = map[string]bool{
	"POST /api/v1/orgs/{org}/checks":                               true,
	"PATCH /api/v1/orgs/{org}/checks/{checkUid}":                   true,
	"DELETE /api/v1/orgs/{org}/checks/{checkUid}":                  true,
	"POST /api/v1/orgs/{org}/checks/{checkUid}/clone":              true,
	"POST /api/v1/orgs/{org}/checks/from-template":                 true,
	"POST /api/v1/orgs/{org}/checks/{checkUid}/template":           true,
	"POST /api/v1/orgs/{org}/checks/{checkUid}/template/propagate": true,
	"DELETE /api/v1/orgs/{org}/checks/{checkUid}/template-link":    true,
	// Reads a template for review and creates nothing: the same role as
	// creating a check from it (spec 2026-12-17-32).
	"POST /api/v1/orgs/{org}/check-templates/resolve":      true,
	"POST /api/v1/orgs/{org}/check-groups":                 true,
	"POST /api/v1/orgs/{org}/check-groups/slug-suggestion": true,
	"PATCH /api/v1/orgs/{org}/check-groups/{uid}":          true,
	"DELETE /api/v1/orgs/{org}/check-groups/{uid}":         true,
	// The knowledge of a group and of its checks (spec 2026-12-11-11).
	"POST /api/v1/orgs/{org}/knowledge":              true,
	"PATCH /api/v1/orgs/{org}/knowledge/{uid}":       true,
	"DELETE /api/v1/orgs/{org}/knowledge/{uid}":      true,
	"POST /api/v1/orgs/{org}/knowledge/{uid}/revert": true,
	// Runbook triggers and agent notes (spec 2026-12-11-12): validating needs
	// the edit right on the scope, and the trigger preview only reads.
	"POST /api/v1/orgs/{org}/knowledge/{uid}/validate":  true,
	"POST /api/v1/orgs/{org}/knowledge/trigger-matches": true,
}

// teamEnv is a viewerEnv where the viewer is in a team with the edit right on
// the group "core". The tree is core > core-api, plus a separate group "other".
type teamEnv struct {
	*viewerEnv

	core, coreAPI, other string // group UIDs
	checkInCoreAPI       string
	checkInOther         string
	checkWithoutGroup    string
}

func newTeamEnv(t *testing.T) *teamEnv {
	t.Helper()
	r := require.New(t)
	ctx := context.Background()

	env := &teamEnv{viewerEnv: newViewerEnv(t)}

	env.core = env.mustCreate("/check-groups", env.userToken, `{"name":"Core","slug":"core"}`)
	env.coreAPI = env.mustCreate("/check-groups", env.userToken,
		`{"name":"Core API","slug":"core-api","parentUid":"core"}`)
	env.other = env.mustCreate("/check-groups", env.userToken, `{"name":"Other","slug":"other"}`)

	env.checkInCoreAPI = env.mustCreate("/checks", env.userToken, checkBody("api-health", env.coreAPI))
	env.checkInOther = env.mustCreate("/checks", env.userToken, checkBody("other-health", env.other))
	env.checkWithoutGroup = env.mustCreate("/checks", env.userToken, checkBody("loose-health", ""))

	db := env.server.dbService
	team := models.NewTeam(env.org.UID, "Core team", "core-team")
	r.NoError(db.CreateTeam(ctx, team))

	_, err := db.AddTeamMember(ctx, models.NewTeamMember(env.org.UID, team.UID, env.viewerUser.UID))
	r.NoError(err)
	r.NoError(db.SetTeamLink(ctx, models.NewTeamLink(
		env.org.UID, team.UID, models.TeamEntityCheckGroup, env.core, models.TeamAccessEdit)))

	return env
}

func checkBody(slug, groupUID string) string {
	group := "null"
	if groupUID != "" {
		group = `"` + groupUID + `"`
	}

	return `{"name":"` + slug + `","slug":"` + slug + `","type":"http",` +
		`"config":{"url":"https://acme.com"},"checkGroupUid":` + group + `}`
}

// call issues one request with a JSON body and decodes the JSON answer.
func (e *teamEnv) call(method, suffix, token, body string) (int, map[string]any) {
	e.t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), method,
		e.ts.URL+"/api/v1/orgs/"+e.org.Slug+suffix, strings.NewReader(body))
	require.NoError(e.t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.ts.Client().Do(req)
	require.NoError(e.t, err)

	defer func() { _ = resp.Body.Close() }()

	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)

	return resp.StatusCode, out
}

func (e *teamEnv) mustCreate(suffix, token, body string) string {
	e.t.Helper()

	status, out := e.call(http.MethodPost, suffix, token, body)
	require.Equalf(e.t, http.StatusCreated, status, "POST %s: %v", suffix, out)

	uid, _ := out["uid"].(string)
	require.NotEmpty(e.t, uid)

	return uid
}

// requireTeamRefusal asserts the answer is the team denial, not the write
// floor: the viewer got past the gate and the object was out of their scope.
func requireTeamRefusal(t *testing.T, status int, out map[string]any, what string) {
	t.Helper()

	require.Equalf(t, http.StatusForbidden, status, "%s: %v", what, out)
	require.Equal(t, string(base.ErrorCodeForbidden), out["code"], what)
	require.Containsf(t, out["title"], "Your teams do not give you the edit right", what)
}

func TestViewerTeamRightEditsInsideItsGroups(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newTeamEnv(t)
	viewer := env.viewerToken

	// A check of a sub-group of the linked group: edit, clone, delete.
	status, out := env.call(http.MethodPatch, "/checks/"+env.checkInCoreAPI, viewer, `{"name":"API health"}`)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Equal(true, out["canEdit"])

	status, out = env.call(http.MethodPost, "/checks/"+env.checkInCoreAPI+"/clone", viewer, `{}`)
	r.Equalf(http.StatusCreated, status, "%v", out)
	clone, _ := out["uid"].(string)

	status, out = env.call(http.MethodDelete, "/checks/"+clone, viewer, ``)
	r.Equalf(http.StatusNoContent, status, "%v", out)

	// A new check inside the linked group.
	env.mustCreate("/checks", viewer, checkBody("core-db", env.core))

	// A sub-group of the linked group, then a sub-group under it, then
	// deleting it.
	sub := env.mustCreate("/check-groups", viewer, `{"name":"Core jobs","parentUid":"core"}`)

	status, out = env.call(http.MethodPatch, "/check-groups/"+sub, viewer, `{"name":"Core cron jobs"}`)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Equal(true, out["canEdit"])

	// Moving between two of its groups.
	status, out = env.call(http.MethodPatch, "/check-groups/"+sub, viewer, `{"parentUid":"core-api"}`)
	r.Equalf(http.StatusOK, status, "%v", out)

	status, out = env.call(http.MethodDelete, "/check-groups/"+sub, viewer, ``)
	r.Equalf(http.StatusNoContent, status, "%v", out)
}

func TestViewerTeamRightStopsAtItsGroups(t *testing.T) {
	t.Parallel()

	env := newTeamEnv(t)
	viewer := env.viewerToken

	status, out := env.call(http.MethodPatch, "/checks/"+env.checkInOther, viewer, `{"name":"x"}`)
	requireTeamRefusal(t, status, out, "editing a check of another group")

	status, out = env.call(http.MethodDelete, "/checks/"+env.checkWithoutGroup, viewer, ``)
	requireTeamRefusal(t, status, out, "deleting a check without a group")

	status, out = env.call(http.MethodPost, "/checks", viewer, checkBody("rogue", env.other))
	requireTeamRefusal(t, status, out, "creating a check in another group")

	status, out = env.call(http.MethodPost, "/checks", viewer, checkBody("rogue", ""))
	requireTeamRefusal(t, status, out, "creating a check without a group")

	status, out = env.call(http.MethodPost, "/check-groups", viewer, `{"name":"Rogue"}`)
	requireTeamRefusal(t, status, out, "creating a top-level group")

	status, out = env.call(http.MethodPatch, "/check-groups/"+env.other, viewer, `{"name":"x"}`)
	requireTeamRefusal(t, status, out, "editing another group")

	// The linked group itself sits at the top level: deleting or moving it
	// changes the top level, which needs the user role.
	status, out = env.call(http.MethodDelete, "/check-groups/"+env.core, viewer, ``)
	requireTeamRefusal(t, status, out, "deleting the linked top-level group")

	// Moving out of its groups, for a check and for a group.
	status, out = env.call(http.MethodPatch, "/checks/"+env.checkInCoreAPI, viewer,
		`{"checkGroupUid":"`+env.other+`"}`)
	requireTeamRefusal(t, status, out, "moving a check to another group")

	status, out = env.call(http.MethodPatch, "/check-groups/"+env.coreAPI, viewer, `{"parentUid":"other"}`)
	requireTeamRefusal(t, status, out, "moving a sub-group to another group")

	status, out = env.call(http.MethodPatch, "/check-groups/"+env.coreAPI, viewer, `{"parentUid":""}`)
	requireTeamRefusal(t, status, out, "moving a sub-group to the top level")

	// Moving into its groups from outside needs the right on the source too.
	status, out = env.call(http.MethodPatch, "/checks/"+env.checkInOther, viewer,
		`{"checkGroupUid":"`+env.core+`"}`)
	requireTeamRefusal(t, status, out, "pulling a check in from another group")
}

func TestViewerTeamRightCanEditFlags(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newTeamEnv(t)

	status, out := env.call(http.MethodGet, "/checks/"+env.checkInCoreAPI, env.viewerToken, ``)
	r.Equal(http.StatusOK, status)
	r.Equal(true, out["canEdit"])

	status, out = env.call(http.MethodGet, "/checks/"+env.checkInOther, env.viewerToken, ``)
	r.Equal(http.StatusOK, status)
	r.Equal(false, out["canEdit"])

	status, out = env.call(http.MethodGet, "/check-groups/"+env.other, env.viewerToken, ``)
	r.Equal(http.StatusOK, status)
	r.Equal(false, out["canEdit"])

	// An ordinary member edits everything.
	status, out = env.call(http.MethodGet, "/checks/"+env.checkInOther, env.userToken, ``)
	r.Equal(http.StatusOK, status)
	r.Equal(true, out["canEdit"])

	// The sub-group lists the team it inherits from its parent.
	status, out = env.call(http.MethodGet, "/check-groups/"+env.coreAPI+"/teams", env.viewerToken, ``)
	r.Equal(http.StatusOK, status)

	data, _ := out["data"].([]any)
	r.Len(data, 1)
	entry, _ := data[0].(map[string]any)
	r.Equal("core-team", entry["teamSlug"])
	r.Equal("edit", entry["access"])
	inherited, _ := entry["inheritedFrom"].(map[string]any)
	r.Equal("core", inherited["slug"])
}

// TestViewerTeamRightOpensOnlyTheseRoutes walks the real route table as a
// viewer WITH a team right: every org-scoped write route outside
// viewerTeamRightRoutes must still answer the write floor (or a stricter
// admin/owner denial), and every route listed must get past it.
func TestViewerTeamRightOpensOnlyTheseRoutes(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newTeamEnv(t)
	routes := orgScopedWriteRoutes(t, env.viewerEnv)
	r.Greater(len(routes), 60, "the org-scoped write route table looks implausibly small")

	opened := 0

	for _, rt := range routes {
		if _, ok := viewerSelfScopedRoutes[rt.key()]; ok {
			continue
		}

		if _, ok := viewerPublicOrgRoutes[rt.key()]; ok {
			continue
		}

		path, ok := concreteURLForPattern(rt.pattern, env.org.Slug)
		r.True(ok, rt.pattern)

		if viewerTeamRightRoutes[rt.key()] {
			opened++

			_, _, title := env.do(rt.method, path, env.viewerToken)
			r.NotEqualf(middleware.ViewerWriteMessage, title,
				"%s is opened by a team right but the write floor refused it", rt.key())

			continue
		}

		assertRefusedForViewer(r, env.viewerEnv, rt, path)
	}

	r.Equalf(len(viewerTeamRightRoutes), opened,
		"viewerTeamRightRoutes has %d entries but %d matched a registered route", len(viewerTeamRightRoutes), opened)
}

func TestViewerWithViewRightStillCannotWrite(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := context.Background()

	env := newTeamEnv(t)
	db := env.server.dbService

	teams, err := db.ListTeams(ctx, env.org.UID)
	r.NoError(err)
	r.Len(teams, 1)

	r.NoError(db.SetTeamLink(ctx, models.NewTeamLink(
		env.org.UID, teams[0].UID, models.TeamEntityCheckGroup, env.core, models.TeamAccessView)))

	status, out := env.call(http.MethodPatch, "/checks/"+env.checkInCoreAPI, env.viewerToken, `{"name":"x"}`)
	r.Equal(http.StatusForbidden, status)
	r.Equal(middleware.ViewerWriteMessage, out["title"])
}
