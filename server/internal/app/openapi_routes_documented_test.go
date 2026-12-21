package app

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

// undocumentedRoutesFile lists the API routes the spec does not declare yet. It may only shrink.
const undocumentedRoutesFile = "testdata/openapi_undocumented_routes.txt"

var routeParam = regexp.MustCompile(`:[A-Za-z_]+|\{[^}]+\}`)

// normalizeRoute turns "/orgs/:org/checks/{uid}" into "/orgs/{}/checks/{}".
func normalizeRoute(method, path string) string {
	return strings.ToUpper(method) + " " + routeParam.ReplaceAllString(path, "{}")
}

// TestOpenAPI_EveryAPIRouteIsDocumented fails when the server registers a route under /api/ that
// the OpenAPI spec does not declare.
//
// The spec is the contract of everything built on the API: the Go client (pkg/client), the
// Python, TypeScript and PHP SDKs, the API reference, and the coverage checks of the Terraform
// provider and the Ansible collection, which classify every operation of the spec as managed or
// not. A route missing from the spec is invisible to all of them: the Terraform provider shipped a
// private region resource whose endpoints no coverage check could see.
//
// testdata/openapi_undocumented_routes.txt is the debt that predates this test: documenting one
// of its routes means removing its line (the test fails while a listed route is documented, or no
// longer registered). A new route is documented in the same PR, or, for an internal route
// (a callback, a websocket, an endpoint of the agent protocol), listed there with a comment.
func TestOpenAPI_EveryAPIRouteIsDocumented(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := context.Background()

	cfg := &config.Config{}
	cfg.Database.Type = dbTypeSQLiteMemory
	cfg.Auth.JWTSecret = "openapi-routes-secret"
	cfg.Auth.AccessTokenExpiry = time.Hour
	cfg.Auth.RefreshTokenExpiry = time.Hour

	server, err := NewServer(ctx, cfg)
	r.NoError(err)
	t.Cleanup(func() { _ = server.dbService.Close() })
	r.NoError(server.Initialize(ctx))
	r.NoError(server.InitializeSystemConfig(ctx, cfg))
	server.SetupRoutes(ctx)

	documented := map[string]bool{}

	for path, methods := range loadOpenAPIPaths(t).Paths {
		for method := range methods {
			documented[normalizeRoute(method, path)] = true
		}
	}

	registered := map[string]string{}
	r.NoError(server.router.Walk(func(method, pattern string) error {
		if strings.HasPrefix(pattern, "/api/") {
			registered[normalizeRoute(method, pattern)] = method + " " + pattern
		}

		return nil
	}))

	baseline := loadUndocumentedRoutes(t)

	var problems []string

	for key, route := range registered {
		if !documented[key] && !baseline[key] {
			problems = append(problems, route+" is served but not declared in openapi/openapi.yaml: "+
				"document it (or, for an internal route, list it in "+undocumentedRoutesFile+")")
		}
	}

	for key := range baseline {
		switch {
		case documented[key]:
			problems = append(problems, key+" is now documented: remove it from "+undocumentedRoutesFile)
		case registered[key] == "":
			problems = append(problems, key+" is no longer served: remove it from "+undocumentedRoutesFile)
		}
	}

	sort.Strings(problems)

	for _, p := range problems {
		t.Error(p)
	}
}

func loadUndocumentedRoutes(t *testing.T) map[string]bool {
	t.Helper()

	f, err := os.Open(undocumentedRoutesFile)
	require.NoError(t, err)

	defer func() { _ = f.Close() }()

	routes := map[string]bool{}
	scanner := bufio.NewScanner(f)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}

		if line == "" {
			continue
		}

		method, path, ok := strings.Cut(line, " ")
		require.Truef(t, ok, "%s: %q is not METHOD /path", undocumentedRoutesFile, line)
		routes[normalizeRoute(method, strings.TrimSpace(path))] = true
	}

	require.NoError(t, scanner.Err())

	return routes
}

// TestSystemAgentsRouteRemoved: GET /api/v1/system/agents is gone (replaced by
// GET /api/v1/system/workers, spec 2026-12-21-03) and answers 404.
func TestSystemAgentsRouteRemoved(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := context.Background()

	cfg := &config.Config{}
	cfg.Database.Type = dbTypeSQLiteMemory
	cfg.Auth.JWTSecret = "openapi-routes-secret"
	cfg.Auth.AccessTokenExpiry = time.Hour
	cfg.Auth.RefreshTokenExpiry = time.Hour

	server, err := NewServer(ctx, cfg)
	r.NoError(err)
	t.Cleanup(func() { _ = server.dbService.Close() })
	r.NoError(server.Initialize(ctx))
	r.NoError(server.InitializeSystemConfig(ctx, cfg))
	server.SetupRoutes(ctx)

	registered := map[string]bool{}
	r.NoError(server.router.Walk(func(method, pattern string) error {
		registered[method+" "+pattern] = true

		return nil
	}))
	r.False(registered["GET /api/v1/system/agents"])
	r.True(registered["GET /api/v1/system/workers"])

	rec := httptest.NewRecorder()
	server.router.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/system/agents", http.NoBody))
	r.Equal(http.StatusNotFound, rec.Code)
}
