package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

func TestDocsHostMatches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		reqHost  string
		docsHost string
		want     bool
	}{
		{name: "exact match", reqHost: "docs.solidping.io", docsHost: "docs.solidping.io", want: true},
		{name: "host with port", reqHost: "docs.solidping.io:443", docsHost: "docs.solidping.io", want: true},
		{name: "case insensitive", reqHost: "Docs.SolidPing.IO", docsHost: "docs.solidping.io", want: true},
		{name: "different host", reqHost: "www.solidping.io", docsHost: "docs.solidping.io", want: false},
		{name: "app host with port", reqHost: "app.solidping.io:4000", docsHost: "docs.solidping.io", want: false},
		{name: "trailing dot", reqHost: "docs.solidping.io.", docsHost: "docs.solidping.io", want: true},
		{name: "trailing dot with port", reqHost: "docs.solidping.io.:443", docsHost: "docs.solidping.io", want: true},
		{name: "empty request host", reqHost: "", docsHost: "docs.solidping.io", want: false},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			r.Equal(testCase.want, docsHostMatches(testCase.reqHost, testCase.docsHost))
		})
	}
}

// TestDocsRedirectsToTheDocsSite pins what is left of /docs in the binary: a
// permanent redirect to the same page on the documentation site, with the
// /docs prefix removed and the query string kept.
func TestDocsRedirectsToTheDocsSite(t *testing.T) {
	t.Parallel()

	srv := &Server{config: &config.Config{Server: config.ServerConfig{DocsHost: "Docs.Acme.com"}}}

	testCases := []struct {
		name string
		path string
		want string
	}{
		{name: "root", path: "/docs", want: "https://docs.acme.com/"},
		{name: "root with slash", path: "/docs/", want: "https://docs.acme.com/"},
		{name: "page", path: "/docs/features/check-types", want: "https://docs.acme.com/features/check-types"},
		{name: "query kept", path: "/docs/intro?utm_source=acme", want: "https://docs.acme.com/intro?utm_source=acme"},
		{name: "asset", path: "/docs/img/logo.png", want: "https://docs.acme.com/img/logo.png"},
		{name: "double slash stays on the docs host", path: "/docs//acme.org/x", want: "https://docs.acme.com/acme.org/x"},
		{name: "dot segments stay on the docs host", path: "/docs/../../etc", want: "https://docs.acme.com/etc"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testCase.path, http.NoBody)
			req.Host = "app.acme.com"
			r.NoError(srv.serveDocsRedirect(rec, req))

			r.Equal(http.StatusMovedPermanently, rec.Code)
			r.Equal(testCase.want, rec.Header().Get("Location"))
		})
	}
}

// TestRootLLMsTxtRedirectsToTheDocsSite covers GitHub issue #183: llms.txt and
// llms-full.txt stay reachable at the conventional root path, as a redirect
// to the files the documentation site generates.
func TestRootLLMsTxtRedirectsToTheDocsSite(t *testing.T) {
	t.Parallel()

	srv := &Server{config: &config.Config{Server: config.ServerConfig{DocsHost: "docs.acme.com"}}}

	for _, name := range []string{"/llms.txt", "/llms-full.txt"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, name, http.NoBody)
		req.Host = "app.acme.com"
		require.NoError(t, srv.serveDocsRootFileRedirect(rec, req))

		require.Equal(t, http.StatusMovedPermanently, rec.Code)
		require.Equal(t, "https://docs.acme.com"+name, rec.Header().Get("Location"))
	}
}

// TestDocsRedirectRefusesToLoop pins the two cases that must answer 404 and
// never redirect: no docs host configured, and a request that already arrived
// on the docs host (its DNS still points at this server, so a redirect would
// come straight back). The positive control is the first assertion.
func TestDocsRedirectRefusesToLoop(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	serve := func(srv *Server, host string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/docs/intro", http.NoBody)
		req.Host = host
		r.NoError(srv.serveDocsRedirect(rec, req))

		return rec
	}

	configured := &Server{config: &config.Config{Server: config.ServerConfig{DocsHost: "docs.acme.com"}}}
	r.Equal(http.StatusMovedPermanently, serve(configured, "app.acme.com").Code)

	onDocsHost := serve(configured, "docs.acme.com:443")
	r.Equal(http.StatusNotFound, onDocsHost.Code)
	r.Empty(onDocsHost.Header().Get("Location"))

	disabled := serve(&Server{config: &config.Config{}}, "app.acme.com")
	r.Equal(http.StatusNotFound, disabled.Code)
	r.Empty(disabled.Header().Get("Location"))
}
