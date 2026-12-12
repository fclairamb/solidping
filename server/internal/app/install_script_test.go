package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/httpx"
)

func TestServeInstallScriptRedirects(t *testing.T) {
	t.Parallel()

	router := httpx.New()
	main := router.NewGroup("")
	s := &Server{}
	main.GET(installScriptPath, s.serveInstallScript)
	main.GET("/*path", func(w http.ResponseWriter, _ *http.Request) error {
		_, _ = w.Write([]byte("<html>dashboard</html>"))

		return nil
	})

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			req := httptest.NewRequestWithContext(t.Context(), method, "/install.sh", http.NoBody)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			resp := w.Result()
			defer func() { _ = resp.Body.Close() }()

			r.Equal(http.StatusFound, resp.StatusCode)
			r.Equal("https://pkg.solidping.io/install.sh", resp.Header.Get("Location"))
			r.Equal("public, max-age=300", resp.Header.Get("Cache-Control"))
			r.NotContains(w.Body.String(), "dashboard")
		})
	}
}

// TestInstallScriptNotRedirectedOnCustomHost: the positive control is the main
// host above; on a custom status-page domain the path gets the SPA answer of
// any unknown path, never a redirect to pkg.solidping.io.
func TestInstallScriptNotRedirectedOnCustomHost(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server := newCustomHostTestServer(t)
	main := server.router.NewGroup("")
	main.GET(installScriptPath, server.serveInstallScript)

	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := server.handlerWithCustomDomains(next)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/install.sh", http.NoBody)
	req.Host = "status.acme.com"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	r.Empty(w.Result().Header.Get("Location"))
	r.NotEqual(http.StatusFound, w.Result().StatusCode)
}
