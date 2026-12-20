package knowledge_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/knowledge"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

func (s *setup) call(
	ctx context.Context, t *testing.T, handler httpx.HandlerFunc, method, query, body string, params map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()

	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("org", s.org.Slug)

	for key, value := range params {
		routeCtx.URLParams.Add(key, value)
	}

	req := httptest.NewRequestWithContext(context.WithValue(ctx, chi.RouteCtxKey, routeCtx),
		method, "/knowledge"+query, strings.NewReader(body))
	rec := httptest.NewRecorder()
	require.NoError(t, handler(rec, req))

	return rec
}

func TestHandlerAgentEndpoints(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newSetup(t)
	h := knowledge.NewHandler(s.svc, &config.Config{})
	agent := s.agentCtx(t, "agent@agents.test")

	note, err := s.svc.Create(agent, s.org.Slug, agentNote("check", s.check.UID, "Hint", "body"))
	r.NoError(err)

	rec := s.call(s.ctx, t, h.List, http.MethodGet, "?unvalidated=true", "", nil)
	r.Equal(http.StatusOK, rec.Code)
	r.Contains(rec.Body.String(), note.UID)

	missing := map[string]string{"uid": "00000000-0000-0000-0000-000000000000"}
	rec = s.call(s.ctx, t, h.Validate, http.MethodPost, "", "", missing)
	r.Equal(http.StatusNotFound, rec.Code)

	rec = s.call(s.ctx, t, h.Validate, http.MethodPost, "", "", map[string]string{"uid": note.UID})
	r.Equal(http.StatusOK, rec.Code)

	var validated knowledge.EntryResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &validated))
	r.NotNil(validated.ValidatedAt)

	matchBody := `{"scopeType":"org","trigger":{"checkTypes":["http"]}}`
	rec = s.call(s.ctx, t, h.TriggerMatches, http.MethodPost, "", matchBody, nil)
	r.Equal(http.StatusOK, rec.Code)
	r.Contains(rec.Body.String(), "api-health")

	rec = s.call(s.ctx, t, h.TriggerMatches, http.MethodPost, "", `{`, nil)
	r.GreaterOrEqual(rec.Code, http.StatusBadRequest)

	rec = s.call(s.ctx, t, h.TriggerMatches, http.MethodPost, "", `{"scopeType":"org","trigger":{"on":"x"}}`, nil)
	r.GreaterOrEqual(rec.Code, http.StatusBadRequest)

	// The error mapping of the agent refusals.
	rec = s.call(agent, t, h.Create, http.MethodPost, "", `{"scopeType":"org","kind":"context","body":"x"}`, nil)
	r.Equal(http.StatusForbidden, rec.Code)

	for i := range 21 {
		rec = s.call(agent, t, h.Create, http.MethodPost, "",
			`{"scopeType":"check","scopeUid":"api-health","kind":"note","title":"t","body":"n`+string(rune('a'+i))+`"}`, nil)
	}

	r.Equal(http.StatusTooManyRequests, rec.Code)
}
