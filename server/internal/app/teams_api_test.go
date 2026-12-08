package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/middleware"
)

// adminToken adds an admin member to the env's organization.
func (e *teamEnv) adminToken() string {
	e.t.Helper()
	ctx := context.Background()

	user := models.NewUser("admin@viewerguard.example")
	require.NoError(e.t, e.server.dbService.CreateUser(ctx, user))

	now := time.Now()
	member := models.NewOrganizationMember(e.org.UID, user.UID, models.MemberRoleAdmin)
	member.JoinedAt = &now
	require.NoError(e.t, e.server.dbService.CreateOrganizationMember(ctx, member))

	return mintTestToken(e.t, e.server, user.UID, e.org.Slug, string(models.MemberRoleAdmin), false)
}

func TestTeamsAPI(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := context.Background()

	env := newTeamEnv(t)
	admin := env.adminToken()

	// Admin only: an ordinary member cannot even list them.
	status, out := env.call(http.MethodGet, "/teams", env.userToken, ``)
	r.Equalf(http.StatusForbidden, status, "%v", out)

	// Create, with a generated slug.
	status, out = env.call(http.MethodPost, "/teams", admin, `{"name":"Payments squad","description":"Billing"}`)
	r.Equalf(http.StatusCreated, status, "%v", out)
	r.Equal("payments-squad", out["slug"])
	uid, _ := out["uid"].(string)

	status, out = env.call(http.MethodPost, "/teams", admin, `{"name":"Again","slug":"payments-squad"}`)
	r.Equalf(http.StatusUnprocessableEntity, status, "%v", out)

	status, out = env.call(http.MethodPost, "/teams", admin, `{"name":" "}`)
	r.Equalf(http.StatusUnprocessableEntity, status, "%v", out)

	// Rename.
	status, out = env.call(http.MethodPatch, "/teams/payments-squad", admin, `{"name":"Payments"}`)
	r.Equalf(http.StatusOK, status, "%v", out)
	r.Equal("Payments", out["name"])

	// Members: only members of the org.
	status, out = env.call(http.MethodPut, "/teams/"+uid+"/members/"+env.viewerUser.UID, admin, ``)
	r.Equalf(http.StatusOK, status, "%v", out)
	members, _ := out["members"].([]any)
	r.Len(members, 1)

	status, out = env.call(http.MethodPut, "/teams/"+uid+"/members/00000000-0000-0000-0000-000000000001", admin, ``)
	r.Equalf(http.StatusUnprocessableEntity, status, "%v", out)

	// Links: an existing group, a valid access.
	status, out = env.call(http.MethodPut, "/teams/"+uid+"/links", admin,
		`{"entityType":"check_group","entityUid":"other","access":"edit"}`)
	r.Equalf(http.StatusOK, status, "%v", out)
	links, _ := out["links"].([]any)
	r.Len(links, 1)
	link, _ := links[0].(map[string]any)
	r.Equal(env.other, link["entityUid"])
	r.Equal("Other", link["entityName"])

	status, out = env.call(http.MethodPut, "/teams/"+uid+"/links", admin,
		`{"entityType":"check_group","entityUid":"nope","access":"edit"}`)
	r.Equalf(http.StatusUnprocessableEntity, status, "%v", out)

	status, out = env.call(http.MethodPut, "/teams/"+uid+"/links", admin,
		`{"entityType":"status_page","entityUid":"other","access":"edit"}`)
	r.Equalf(http.StatusUnprocessableEntity, status, "%v", out)

	status, out = env.call(http.MethodPut, "/teams/"+uid+"/links", admin,
		`{"entityType":"check_group","entityUid":"other","access":"admin"}`)
	r.Equalf(http.StatusUnprocessableEntity, status, "%v", out)

	// The viewer now edits "other" through this second team.
	status, out = env.call(http.MethodPatch, "/checks/"+env.checkInOther, env.viewerToken, `{"name":"Other"}`)
	r.Equalf(http.StatusOK, status, "%v", out)

	// Removing the link takes the right away.
	status, _ = env.call(http.MethodDelete, "/teams/"+uid+"/links/check_group/"+env.other, admin, ``)
	r.Equal(http.StatusNoContent, status)

	status, out = env.call(http.MethodPatch, "/checks/"+env.checkInOther, env.viewerToken, `{"name":"x"}`)
	requireTeamRefusal(t, status, out, "after the link is removed")

	status, _ = env.call(http.MethodDelete, "/teams/"+uid+"/members/"+env.viewerUser.UID, admin, ``)
	r.Equal(http.StatusNoContent, status)

	status, _ = env.call(http.MethodDelete, "/teams/"+uid+"/members/"+env.viewerUser.UID, admin, ``)
	r.Equal(http.StatusNotFound, status)

	// Deleting the core team ends the viewer's last right: the write floor is back.
	status, _ = env.call(http.MethodDelete, "/teams/core-team", admin, ``)
	r.Equal(http.StatusNoContent, status)

	status, out = env.call(http.MethodPatch, "/checks/"+env.checkInCoreAPI, env.viewerToken, `{"name":"x"}`)
	r.Equal(http.StatusForbidden, status)
	r.Equal(middleware.ViewerWriteMessage, out["title"])

	status, out = env.call(http.MethodGet, "/teams", admin, ``)
	r.Equal(http.StatusOK, status)
	data, _ := out["data"].([]any)
	r.Len(data, 1)

	// Every change is in the audit trail.
	events, err := env.server.dbService.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID:   env.org.UID,
		EventTypePrefixes: []string{"team"},
		Limit:             50,
	})
	r.NoError(err)

	seen := map[models.EventType]int{}
	for _, event := range events {
		seen[event.EventType]++
	}

	r.Equal(1, seen[models.EventTypeTeamCreated])
	r.Equal(1, seen[models.EventTypeTeamUpdated])
	r.Equal(1, seen[models.EventTypeTeamDeleted])
	r.Equal(2, seen[models.EventTypeTeamMembersChanged])
	r.Equal(2, seen[models.EventTypeTeamLinksChanged])
}
