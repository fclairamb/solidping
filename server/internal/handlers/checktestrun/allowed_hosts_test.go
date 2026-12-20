package checktestrun

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/aichecks"
	"github.com/fclairamb/solidping/server/internal/checkers/checkjs"
	"github.com/fclairamb/solidping/server/internal/config"
)

// executingRunner runs the script for real, on the request's context.
type executingRunner struct{}

func (executingRunner) Test(
	ctx context.Context, script string, env, _ map[string]string, _ time.Duration,
) (*aichecks.RunResult, error) {
	result, err := (&checkjs.JSChecker{}).Execute(ctx, &checkjs.JSConfig{Script: script, Env: env})
	if err != nil {
		return nil, err
	}

	return &aichecks.RunResult{Status: result.Status.String(), Output: result.Output}, nil
}

// A test run is held to the allowedHosts of the form, like the saved check.
func TestTestRunHoldsTheAllowedHosts(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var hits atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(server.Close)

	body := func(hosts string) string {
		return `{"type":"js","config":{"script":"var r = http.get(env.URL); return { status: r.error ? 'down' : 'up' };",` +
			`"env":{"URL":"` + server.URL + `"},"allowedHosts":` + hosts + `}}`
	}

	rec := postTestRun(t, NewHandler(executingRunner{}, &config.Config{}), body(`["acme.com"]`))
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var got Response

	r.NoError(json.Unmarshal(rec.Body.Bytes(), &got))
	r.Equal("error", got.Status)
	r.Equal("host not in allowedHosts: 127.0.0.1", got.Message)
	r.Zero(hits.Load())

	rec = postTestRun(t, NewHandler(executingRunner{}, &config.Config{}), body(`["env:URL"]`))
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &got))
	r.Equal("up", got.Status, rec.Body.String())
	r.Equal(int32(1), hits.Load())

	rec = postTestRun(t, NewHandler(&neverRunner{}, &config.Config{}), body(`["*"]`))
	r.Equal(http.StatusBadRequest, rec.Code)
	r.Contains(rec.Body.String(), "allowedHosts")
}

func TestSuggestAllowedHostsHandler(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	handler := NewHandler(&neverRunner{}, &config.Config{})

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/orgs/acme/checks/js/allowed-hosts",
			strings.NewReader(body))
		rec := httptest.NewRecorder()
		r.NoError(handler.SuggestAllowedHosts(rec, req))

		return rec
	}

	rec := post(`{"script":"http.get(env.BASE_URL); http.get(\"https://api.acme.com/x\");",` +
		`"env":{"BASE_URL":"https://sso.acme.com"}}`)
	r.Equal(http.StatusOK, rec.Code)
	r.JSONEq(`{"allowedHosts":["api.acme.com","env:BASE_URL"]}`, rec.Body.String())

	rec = post(`{"script":`)
	r.Equal(http.StatusBadRequest, rec.Code)
}
