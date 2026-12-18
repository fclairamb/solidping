package checkhttp

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// An http sub-check of a js check held to its allowedHosts (spec
// 2026-12-17-33) follows no redirect outside the list.
func TestHTTPRedirectHeldToTheHostAllowlist(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var hits atomic.Int32

	var port string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits.Add(1)

		if req.URL.Path == "/redirect" {
			http.Redirect(w, req, "http://localhost:"+port+"/", http.StatusFound)
		}
	}))
	t.Cleanup(server.Close)

	_, port, _ = net.SplitHostPort(server.Listener.Addr().String())

	list := egress.NewHostAllowlist([]string{"127.0.0.1"})
	ctx := egress.WithHostAllowlist(t.Context(), list)

	result, err := (&HTTPChecker{}).Execute(ctx, &HTTPConfig{URL: server.URL + "/redirect", Method: http.MethodGet})
	r.NoError(err)
	r.NotEqual(checkerdef.StatusUp, result.Status, result.Output)
	r.Equal("localhost", list.Refused().Target)
	r.Equal(int32(1), hits.Load(), "the redirect target was never contacted")

	// Positive control: without the list the redirect is followed.
	result, err = (&HTTPChecker{}).Execute(t.Context(), &HTTPConfig{URL: server.URL + "/redirect", Method: http.MethodGet})
	r.NoError(err)
	r.Equal(200, result.Output["status_code"], result.Output)
	r.Greater(hits.Load(), int32(2), "the redirect target was reached")
}
