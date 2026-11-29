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

// TestDeclareAndPostmortemRoutes drives the three new routes through a real
// router: declare (201, 400 on a missing title), draft (409 while open, 201
// once resolved, 200 the second time) and save (200), and the detail endpoint
// returns the post-mortem.
func TestDeclareAndPostmortemRoutes(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	s := newResolveSetup(t)

	handler := incidents.NewHandler(s.svc, &config.Config{})
	router := httpx.New()
	router.POST("/orgs/:org/incidents", handler.DeclareIncident)
	router.GET("/orgs/:org/incidents/:uid", handler.GetIncident)
	router.POST("/orgs/:org/incidents/:uid/resolve", handler.ResolveIncident)
	router.PUT("/orgs/:org/incidents/:uid/postmortem", handler.UpdatePostmortem)
	router.POST("/orgs/:org/incidents/:uid/postmortem/draft", handler.DraftPostmortem)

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

	code, _ := do(http.MethodPost, base, `{"title":"  "}`)
	r.Equal(http.StatusBadRequest, code)

	code, body := do(http.MethodPost, base, `{"title":"Payments are slow","severity":"minor"}`)
	r.Equal(http.StatusCreated, code)
	r.Equal("declared", body["source"])
	r.Equal("minor", body["severity"])
	r.NotContains(body, "checkUid", "a declared incident without a check has no checkUid")

	uid, _ := body["uid"].(string)

	code, _ = do(http.MethodPost, base+"/"+uid+"/postmortem/draft", "")
	r.Equal(http.StatusConflict, code)

	code, _ = do(http.MethodPost, base+"/"+uid+"/resolve", `{}`)
	r.Equal(http.StatusOK, code)

	code, body = do(http.MethodPost, base+"/"+uid+"/postmortem/draft", "")
	r.Equal(http.StatusCreated, code)
	r.Contains(body["postmortem"], "## Timeline")

	code, _ = do(http.MethodPost, base+"/"+uid+"/postmortem/draft", "")
	r.Equal(http.StatusOK, code)

	code, body = do(http.MethodPut, base+"/"+uid+"/postmortem", `{"postmortem":"# Root cause: DNS"}`)
	r.Equal(http.StatusOK, code)
	r.Equal("# Root cause: DNS", body["postmortem"])

	code, body = do(http.MethodGet, base+"/"+uid, "")
	r.Equal(http.StatusOK, code)
	r.Equal("# Root cause: DNS", body["postmortem"])
	r.NotEmpty(body["postmortemUpdatedAt"])
}
