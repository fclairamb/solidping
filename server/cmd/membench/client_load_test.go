package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadServer(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()

	var hits, logins atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			logins.Add(1)
			_, _ = w.Write([]byte(`{"accessToken":"t"}`))
		case "/api/v1/test/checks/bulk":
			if strings.Contains(r.URL.RawQuery, "count=0") {
				w.WriteHeader(http.StatusTeapot)
				_, _ = w.Write([]byte(strings.Repeat("x", 400)))

				return
			}
		default:
			hits.Add(1)
		}
	}))
	t.Cleanup(srv.Close)

	return srv, &hits, &logins
}

func TestBulkCreateChecks(t *testing.T) {
	t.Parallel()

	srv, _, _ := loadServer(t)
	c := newClient(srv.URL)

	require.NoError(t, c.bulkCreateChecks(t.Context(), 5, "10s", "http://target"))

	err := c.bulkCreateChecks(t.Context(), 0, "10s", "http://target")
	require.ErrorContains(t, err, "bulk-create returned 418")
	assert.Contains(t, err.Error(), "…", "long error bodies are truncated")

	require.Error(t, newClient("http://127.0.0.1:1").bulkCreateChecks(t.Context(), 1, "1s", "x"))
}

func TestGet(t *testing.T) {
	t.Parallel()

	srv, hits, _ := loadServer(t)
	require.NoError(t, newClient(srv.URL).get(t.Context(), "/anything"))
	assert.Equal(t, int32(1), hits.Load())
	require.Error(t, newClient("http://127.0.0.1:1").get(t.Context(), "/x"))
}

func TestScenarioLoads(t *testing.T) {
	t.Run("dash0 reload loads the shell 50 times", func(t *testing.T) {
		srv, hits, _ := loadServer(t)
		require.NoError(t, dash0Reload(t.Context(), newClient(srv.URL)))
		assert.Equal(t, int32(50), hits.Load())

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.NoError(t, dash0Reload(ctx, newClient(srv.URL)))
		assert.Equal(t, int32(50), hits.Load())
	})

	t.Run("login burst logs in once per goroutine", func(t *testing.T) {
		srv, _, logins := loadServer(t)
		require.NoError(t, loginBurst(t.Context(), newClient(srv.URL)))
		assert.Equal(t, int32(12), logins.Load())
	})
}
