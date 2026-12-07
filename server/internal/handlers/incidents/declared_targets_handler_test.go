package incidents_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// TestIncidentTargetRoutes drives the declare body's lists and the targets
// endpoints over HTTP, with their error codes (spec 2026-12-07-01).
func TestIncidentTargetRoutes(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newRollupSetup(t)

	s.check(t, "api")
	s.check(t, "web")
	s.group(t, "payments")

	handler := incidents.NewHandler(s.svc, &config.Config{})
	router := httpx.New()
	router.POST("/orgs/:org/incidents", handler.DeclareIncident)
	router.POST("/orgs/:org/incidents/:uid/resolve", handler.ResolveIncident)
	router.POST("/orgs/:org/incidents/:uid/targets", handler.AddIncidentTargets)
	router.DELETE("/orgs/:org/incidents/:uid/targets/:targetUid", handler.RemoveIncidentTarget)

	do := func(method, path, body string) (int, map[string]any) {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)

		return rec.Code, out
	}

	base := "/orgs/" + s.org.Slug + "/incidents"

	code, body := do(http.MethodPost, base, `{"title":"slow","checks":["api","web"],"checkGroups":["payments"]}`)
	r.Equal(http.StatusCreated, code)
	r.Len(body["targets"], 3)
	r.NotContains(body, "checkUid")

	uid, _ := body["uid"].(string)

	code, body = do(http.MethodPost, base, `{"title":"slow","checks":["nope"]}`)
	r.Equal(http.StatusNotFound, code, body)

	code, _ = do(http.MethodPost, base+"/"+uid+"/targets", `not json`)
	r.Equal(http.StatusBadRequest, code)

	code, body = do(http.MethodPost, base+"/"+uid+"/targets", `{"checks":["api"]}`)
	r.Equal(http.StatusOK, code, "an existing target is a no-op")
	r.Len(body["targets"], 3)

	targets, _ := body["targets"].([]any)
	first, _ := targets[0].(map[string]any)
	targetUID, _ := first["uid"].(string)

	code, body = do(http.MethodDelete, base+"/"+uid+"/targets/"+targetUID, "")
	r.Equal(http.StatusOK, code)
	r.Len(body["targets"], 2)

	code, _ = do(http.MethodDelete, base+"/"+uid+"/targets/"+targetUID, "")
	r.Equal(http.StatusNotFound, code)

	code, _ = do(http.MethodPost, base+"/"+uid+"/resolve", `{}`)
	r.Equal(http.StatusOK, code)

	code, body = do(http.MethodPost, base+"/"+uid+"/targets", `{"checks":["api"]}`)
	r.Equal(http.StatusConflict, code, body)
	r.Equal("CONFLICT", body["code"])

	code, _ = do(http.MethodDelete, base+"/"+uid+"/targets/"+targetUID, "")
	r.Equal(http.StatusConflict, code)
}
