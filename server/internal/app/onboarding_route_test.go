package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestOnboardingProgressRoute drives GET /orgs/:org/onboarding (spec
// 2026-12-16-10) through the real route table: a read any member may do, a
// 401 without a session, and the same answer as every other org route for a
// caller who is not a member.
func TestOnboardingProgressRoute(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newViewerEnv(t)
	path := "/api/v1/orgs/" + env.org.Slug + "/onboarding"

	status, _, title := env.do(http.MethodGet, path, env.viewerToken)
	r.Equalf(http.StatusOK, status, "a viewer reads the progress: %s", title)

	status, _, _ = env.do(http.MethodGet, path, "")
	r.Equal(http.StatusUnauthorized, status)

	outsider := models.NewUser("outsider@acme.com")
	r.NoError(env.server.dbService.CreateUser(context.Background(), outsider))
	outsiderToken := mintTestToken(t, env.server, outsider.UID, env.org.Slug, string(models.MemberRoleUser), false)

	status, code, _ := env.do(http.MethodGet, path, outsiderToken)
	wantStatus, wantCode, _ := env.do(http.MethodGet,
		"/api/v1/orgs/"+env.org.Slug+"/report-schedules", outsiderToken)
	r.NotEqual(http.StatusOK, status)
	r.Equal(wantStatus, status)
	r.Equal(wantCode, code)
}
