package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// TestAccessReviewRoutes walks the role matrix over the registered router
// (spec 2026-12-13-11): admin and owner read and complete, user and viewer are
// refused with 403, another org's admin is refused too.
func TestAccessReviewRoutes(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newMembersRouteEnv(t)
	ctx := context.Background()
	path := "/api/v1/orgs/" + env.orgSlug + "/access-review"

	// A member whose name would be a spreadsheet formula.
	evil := models.NewUser("evil@members-route.example")
	evil.Name = "=HYPERLINK(\"http://evil\")"
	r.NoError(env.server.dbService.CreateUser(ctx, evil))
	r.NoError(env.server.dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(env.orgUID, evil.UID, models.MemberRoleUser)))

	for _, role := range []models.MemberRole{models.MemberRoleUser, models.MemberRoleViewer} {
		for _, call := range []struct{ method, suffix string }{
			{http.MethodGet, ""}, {http.MethodGet, "?format=csv"}, {http.MethodPost, "/complete"},
		} {
			resp := env.do(call.method, path+call.suffix, env.jwts[role], "application/json", strings.NewReader("{}"))
			r.Equal(http.StatusForbidden, resp.StatusCode, "%s %s as %s", call.method, call.suffix, role)
			r.Equal(base.ErrorCodeForbidden, decodeErrorCode(t, resp))
			_ = resp.Body.Close()
		}
	}

	// Another org's admin has no access here.
	otherOrg := models.NewOrganization("access-review-other", "Other")
	r.NoError(env.server.dbService.CreateOrganization(ctx, otherOrg))

	stranger := models.NewUser("stranger@other.example")
	r.NoError(env.server.dbService.CreateUser(ctx, stranger))
	r.NoError(env.server.dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(otherOrg.UID, stranger.UID, models.MemberRoleAdmin)))

	// No login in the other org: reuse a JWT of this org's user with the other
	// org's path instead, which the org access gate must refuse.
	resp := env.do(http.MethodGet, "/api/v1/orgs/"+otherOrg.Slug+"/access-review",
		env.jwts[models.MemberRoleAdmin], "", nil)
	r.Contains([]int{http.StatusForbidden, http.StatusNotFound}, resp.StatusCode)
	_ = resp.Body.Close()

	// Admin reads the JSON report.
	resp = env.do(http.MethodGet, path, env.jwts[models.MemberRoleAdmin], "", nil)
	r.Equal(http.StatusOK, resp.StatusCode)

	var report struct {
		Data       []map[string]any `json:"data"`
		LastReview any              `json:"lastReview"`
	}

	r.NoError(json.NewDecoder(resp.Body).Decode(&report))
	_ = resp.Body.Close()
	r.Len(report.Data, 6)
	r.Nil(report.LastReview)

	// CSV export (owner passes the same gate).
	resp = env.do(http.MethodGet, path+"?format=csv", env.jwts[models.MemberRoleOwner], "", nil)
	r.Equal(http.StatusOK, resp.StatusCode)
	r.Equal("text/csv; charset=utf-8", resp.Header.Get("Content-Type"))
	r.Equal(`attachment; filename="access-review-`+env.orgSlug+`-`+time.Now().UTC().Format(time.DateOnly)+`.csv"`,
		resp.Header.Get("Content-Disposition"))

	records, err := csv.NewReader(resp.Body).ReadAll()
	_ = resp.Body.Close()
	r.NoError(err)
	r.Len(records, 7)
	r.Equal("email", records[0][0])

	var formulaCell string

	for _, record := range records[1:] {
		if record[0] == "evil@members-route.example" {
			formulaCell = record[1]
		}
	}

	r.Equal("'=HYPERLINK(\"http://evil\")", formulaCell)

	// Complete records one event and lastReview follows.
	resp = env.do(http.MethodPost, path+"/complete", env.jwts[models.MemberRoleAdmin], "application/json",
		bytes.NewReader([]byte(`{"note":"quarterly"}`)))
	r.Equal(http.StatusCreated, resp.StatusCode)
	_ = resp.Body.Close()

	events, err := env.server.dbService.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: env.orgUID, EventTypes: []models.EventType{models.EventTypeOrgAccessReviewCompleted},
	})
	r.NoError(err)
	r.Len(events, 1)

	resp = env.do(http.MethodGet, path, env.jwts[models.MemberRoleAdmin], "", nil)
	r.NoError(json.NewDecoder(resp.Body).Decode(&report))
	_ = resp.Body.Close()
	r.NotNil(report.LastReview)

	resp = env.do(http.MethodPost, path+"/complete", env.jwts[models.MemberRoleAdmin], "application/json",
		strings.NewReader(`{"note":"`+strings.Repeat("x", 2001)+`"}`))
	r.Equal(http.StatusBadRequest, resp.StatusCode)
	_ = resp.Body.Close()
}
