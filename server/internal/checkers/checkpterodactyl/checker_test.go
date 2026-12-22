package checkpterodactyl

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

const testKey = "ptlc_testkey"

// fakeServer is one server of the fake panel.
type fakeServer struct {
	identifier  string
	uuid        string
	name        string
	status      any // nil means ready
	suspended   bool
	installing  bool
	transfer    bool
	maintenance bool
	state       string
	cpu         float64
	memoryMB    int64
	diskMB      int64
	limits      [3]int64 // memory MB, disk MB, cpu %
	resources   int      // HTTP status of /resources when not 200
	egg         string
	image       string
	ip          string
	alias       *string
	port        int
}

func (s *fakeServer) attributes() map[string]any {
	alloc := map[string]any{"ip": s.ip, "ip_alias": s.alias, "port": s.port, "is_default": true}

	return map[string]any{
		"identifier": s.identifier, "uuid": s.uuid, "name": s.name, "node": "node-1",
		"is_node_under_maintenance": s.maintenance, "status": s.status, "is_suspended": s.suspended,
		"is_installing": s.installing, "is_transferring": s.transfer, "docker_image": s.image,
		"sftp_details": map[string]any{"ip": "panel.acme.com", "port": 2022},
		"limits":       map[string]any{"memory": s.limits[0], "disk": s.limits[1], "cpu": s.limits[2]},
		"relationships": map[string]any{
			"allocations": map[string]any{"object": "list", "data": []any{
				map[string]any{"object": "allocation", "attributes": alloc},
			}},
			"egg": map[string]any{"object": "egg", "attributes": map[string]any{"name": s.egg}},
		},
	}
}

// newFakePanel serves the Client API endpoints the checker reads.
func newFakePanel(t *testing.T, servers ...*fakeServer) *httptest.Server {
	t.Helper()

	byID := map[string]*fakeServer{}
	for _, s := range servers {
		byID[s.identifier] = s
	}

	write := func(w http.ResponseWriter, code int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)

		if err := json.NewEncoder(w).Encode(body); err != nil {
			t.Errorf("encode the fake answer: %v", err)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			write(w, http.StatusUnauthorized, map[string]any{"errors": []any{
				map[string]any{"code": "AuthenticationException", "detail": "Unauthenticated."},
			}})

			return
		}

		path := strings.TrimPrefix(r.URL.Path, "/api/client")

		switch path {
		case "/account":
			write(w, http.StatusOK, map[string]any{"object": "user", "attributes": map[string]any{"admin": false}})
		case "", "/":
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
			if page < 1 {
				page = 1
			}

			data := []any{}
			for i := (page - 1) * perPage; i < page*perPage && i < len(servers); i++ {
				data = append(data, map[string]any{"object": "server", "attributes": servers[i].attributes()})
			}

			totalPages := (len(servers) + perPage - 1) / perPage
			write(w, http.StatusOK, map[string]any{"object": "list", "data": data, "meta": map[string]any{
				"pagination": map[string]any{"total": len(servers), "current_page": page, "total_pages": totalPages},
			}})
		default:
			parts := strings.Split(strings.Trim(path, "/"), "/")
			s, ok := byID[parts[len(parts)-1]]
			if len(parts) == 3 && parts[2] == "resources" {
				s, ok = byID[parts[1]]
			}

			if !ok {
				write(w, http.StatusNotFound, map[string]any{"errors": []any{
					map[string]any{"code": "NotFoundHttpException", "detail": "The requested resource does not exist on this server."},
				}})

				return
			}

			if len(parts) == 2 {
				write(w, http.StatusOK, map[string]any{"object": "server", "attributes": s.attributes()})

				return
			}

			if s.resources != 0 {
				write(w, s.resources, map[string]any{"errors": []any{map[string]any{"detail": "busy"}}})

				return
			}

			write(w, http.StatusOK, map[string]any{"object": "stats", "attributes": map[string]any{
				"current_state": s.state, "is_suspended": s.suspended,
				"resources": map[string]any{
					"memory_bytes": s.memoryMB * bytesPerMB, "cpu_absolute": s.cpu,
					"disk_bytes": s.diskMB * bytesPerMB, "uptime": 3_600_000,
				},
			}})
		}
	}))
	t.Cleanup(srv.Close)

	return srv
}

func runCheck(t *testing.T, cfg *PterodactylConfig) *checkerdef.Result {
	t.Helper()

	result, err := (&PterodactylChecker{}).Execute(t.Context(), cfg)
	require.NoError(t, err)

	return result
}

func running() *fakeServer {
	return &fakeServer{
		identifier: "1a2b3c4d", uuid: "1a2b3c4d-0000-0000-0000-000000000001", name: "Survival",
		state: stateRunning, cpu: 50, memoryMB: 1024, diskMB: 2048, limits: [3]int64{4096, 10240, 200},
		egg: "Paper", ip: "203.0.113.10", port: 25565,
	}
}

func TestExecutePanel(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	panel := newFakePanel(t, running(), &fakeServer{identifier: "5e6f7a8b", uuid: "u2", name: "B"})

	result := runCheck(t, &PterodactylConfig{URL: panel.URL + "/", APIKey: testKey})
	r.Equal(checkerdef.StatusUp, result.Status)
	r.Equal(2, result.Output[outputKeyServersTotal])
	r.Equal(panel.URL, result.Output[checkerdef.OutputKeyURL])
}

func TestExecutePanelKeyRefused(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	panel := newFakePanel(t)

	result := runCheck(t, &PterodactylConfig{URL: panel.URL, APIKey: "ptlc_wrong"})
	r.Equal(checkerdef.StatusDown, result.Status)
	r.Contains(result.Output[checkerdef.OutputKeyError], "Unauthenticated")
}

func TestExecuteServer(t *testing.T) {
	t.Parallel()

	failed := "install_failed"
	suspendedStatus := "suspended"
	restoring := "restoring_backup"

	up, warn, down, errored := checkerdef.StatusUp, checkerdef.StatusWarning, checkerdef.StatusDown, checkerdef.StatusError

	cases := []struct {
		name    string
		mutate  func(s *fakeServer)
		cfg     func(c *PterodactylConfig)
		status  checkerdef.Status
		message string
	}{
		{name: "running", status: up, message: "running"},
		{name: "starting", mutate: func(s *fakeServer) { s.state = stateStarting }, status: warn},
		{name: "stopping", mutate: func(s *fakeServer) { s.state = stateStopping }, status: down},
		{name: "offline", mutate: func(s *fakeServer) { s.state = stateOffline }, status: down, message: "offline"},
		{name: "unknown state", mutate: func(s *fakeServer) { s.state = "weird" }, status: down, message: "unknown"},
		{name: "suspended flag", mutate: func(s *fakeServer) { s.suspended = true }, status: down, message: "suspended"},
		{name: "suspended status", mutate: func(s *fakeServer) { s.status = suspendedStatus }, status: down},
		{name: "install failed", mutate: func(s *fakeServer) { s.status = failed }, status: down, message: "installation"},
		{name: "installing", mutate: func(s *fakeServer) { s.installing = true }, status: warn},
		{name: "transferring", mutate: func(s *fakeServer) { s.transfer = true }, status: warn},
		{name: "restoring", mutate: func(s *fakeServer) { s.status = restoring }, status: warn},
		{name: "maintenance", mutate: func(s *fakeServer) { s.maintenance = true }, status: warn},
		{
			name: "resources busy", mutate: func(s *fakeServer) { s.resources = http.StatusConflict },
			status: warn, message: "busy",
		},
		{name: "rate limited", mutate: func(s *fakeServer) { s.resources = http.StatusTooManyRequests }, status: errored},
		{name: "server error", mutate: func(s *fakeServer) { s.resources = http.StatusBadGateway }, status: down},
		{
			name: "cpu over threshold", cfg: func(c *PterodactylConfig) { c.MaxCPUPercent = 20 },
			status: warn, message: "CPU at 25%",
		},
		{
			name: "memory over threshold", cfg: func(c *PterodactylConfig) { c.MaxMemoryPercent = 10 },
			status: warn, message: "memory at 25%",
		},
		{
			name: "disk over threshold", cfg: func(c *PterodactylConfig) { c.MaxDiskPercent = 10 },
			status: warn, message: "disk at 20%",
		},
		{
			name: "under thresholds", cfg: func(c *PterodactylConfig) { setThresholds(c, 90) },
			status: up,
		},
		{
			name: "unlimited resource is never compared", mutate: func(s *fakeServer) { s.limits = [3]int64{} },
			cfg:    func(c *PterodactylConfig) { setThresholds(c, 1) },
			status: up,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			server := running()
			if tc.mutate != nil {
				tc.mutate(server)
			}

			panel := newFakePanel(t, server)
			cfg := &PterodactylConfig{URL: panel.URL, APIKey: testKey, Server: server.identifier}
			if tc.cfg != nil {
				tc.cfg(cfg)
			}

			result := runCheck(t, cfg)
			r.Equal(tc.status, result.Status, "output: %v", result.Output)

			if tc.message != "" {
				msg, _ := result.Output[checkerdef.OutputKeyMessage].(string)
				r.Contains(msg+" "+asString(result.Output[checkerdef.OutputKeyError]), tc.message)
			}
		})
	}
}

func setThresholds(c *PterodactylConfig, percent int) {
	c.MaxCPUPercent, c.MaxMemoryPercent, c.MaxDiskPercent = percent, percent, percent
}

func asString(v any) string {
	s, _ := v.(string)

	return s
}

func TestExecuteServerMetrics(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	server := running()
	panel := newFakePanel(t, server)

	result := runCheck(t, &PterodactylConfig{URL: panel.URL, APIKey: testKey, Server: server.identifier})
	r.Equal(checkerdef.StatusUp, result.Status)
	r.InDelta(50.0, result.Metrics[MetricCPUPercent], 0.001)
	r.InDelta(1024.0, result.Metrics[MetricMemoryMB], 0.001)
	r.InDelta(2048.0, result.Metrics[MetricDiskMB], 0.001)
	r.InDelta(3600.0, result.Metrics[MetricUptimeSeconds], 0.001)
	r.Equal("Survival", result.Output[outputKeyServerName])
	r.Equal("node-1", result.Output[outputKeyNode])
	r.Equal(int64(4096), result.Output[outputKeyMemoryLimitMB])
}

func TestExecuteServerNotFound(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	panel := newFakePanel(t, running())

	result := runCheck(t, &PterodactylConfig{URL: panel.URL, APIKey: testKey, Server: "deadbeef"})
	r.Equal(checkerdef.StatusDown, result.Status)
	r.ErrorContains(errorOf(result), "not found")
}

func errorOf(result *checkerdef.Result) error {
	if msg, ok := result.Output[checkerdef.OutputKeyError].(string); ok {
		return &testError{msg}
	}

	return nil
}

type testError struct{ msg string }

func (e *testError) Error() string { return e.msg }

func TestExecuteNotAPanel(t *testing.T) {
	t.Parallel()

	cases := map[string]http.HandlerFunc{
		"html": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>hello</html>"))
		},
		"wrong object": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"object":"something"}`))
		},
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/login", http.StatusFound)
		},
		"forbidden": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		},
	}

	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(handler)
			t.Cleanup(srv.Close)

			result := runCheck(t, &PterodactylConfig{URL: srv.URL, APIKey: testKey})
			require.Equal(t, checkerdef.StatusDown, result.Status, "output: %v", result.Output)
		})
	}
}

func TestExecuteTimeout(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	result, err := (&PterodactylChecker{}).Execute(ctx, &PterodactylConfig{URL: srv.URL, APIKey: testKey})
	require.NoError(t, err)
	require.Equal(t, checkerdef.StatusTimeout, result.Status)
}

func TestExecuteResponseTooLarge(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"user","pad":"`))
		_, _ = w.Write([]byte(strings.Repeat("a", 5<<20)))
		_, _ = w.Write([]byte(`"}`))
	}))
	t.Cleanup(srv.Close)

	result := runCheck(t, &PterodactylConfig{URL: srv.URL, APIKey: testKey})
	require.Equal(t, checkerdef.StatusDown, result.Status)
}

func TestDiscoverPages(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	servers := make([]*fakeServer, 0, 55)
	for i := range 55 {
		s := running()
		s.identifier = strconv.Itoa(10000000 + i)
		s.uuid = "uuid-" + s.identifier
		s.name = "Server " + strconv.Itoa(i)
		servers = append(servers, s)
	}

	alias := "play.acme.com"
	servers[0].alias = &alias
	servers[1].uuid = ""                       // falls back on the identifier
	servers[2].name = ""                       // label falls back on the identifier
	servers[3].name = strings.Repeat("x", 300) // truncated

	panel := newFakePanel(t, servers...)
	cfg := &PterodactylConfig{URL: panel.URL, APIKey: testKey}
	checker := &PterodactylChecker{}

	first, err := checker.Discover(t.Context(), cfg, "")
	r.NoError(err)
	r.Len(first.Items, 50)
	r.Equal("2", first.Next)

	r.Equal("uuid:uuid-10000000", first.Items[0].Key)
	r.Equal("play.acme.com", first.Items[0].Facts[FactGameIPAlias])
	r.Equal(25565, first.Items[0].Facts[FactGamePort])
	r.Equal("203.0.113.10", first.Items[0].Facts[FactGameIP])
	r.Equal("Paper", first.Items[0].Facts[FactEgg])
	r.Equal("panel.acme.com", first.Items[0].Facts[FactSFTPHost])
	r.Equal("uuid:10000001", first.Items[1].Key)
	r.Equal("10000002", first.Items[2].Label)
	r.Len(first.Items[3].Label, maxFactBytes)

	second, err := checker.Discover(t.Context(), cfg, first.Next)
	r.NoError(err)
	r.Len(second.Items, 5)
	r.Empty(second.Next)

	_, err = checker.Discover(t.Context(), &PterodactylConfig{URL: panel.URL, APIKey: "ptlc_wrong"}, "")
	r.ErrorIs(err, ErrKeyRefused)
}

func TestServerFindingWithoutIdentity(t *testing.T) {
	t.Parallel()

	_, ok := serverFinding(&serverAttributes{Name: "nameless"})
	require.False(t, ok)

	finding, ok := serverFinding(&serverAttributes{Identifier: "1a2b3c4d", UUID: "u"})
	require.True(t, ok)
	require.NotContains(t, finding.Facts, FactGamePort)
}

func TestCheckerBasics(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	checker := &PterodactylChecker{}
	r.Equal(checkerdef.CheckTypePterodactyl, checker.Type())

	spec := &checkerdef.CheckSpec{Config: map[string]any{"url": "https://panel.acme.com", "apiKey": testKey}}
	r.NoError(checker.Validate(spec))
	r.Equal("pterodactyl-panel-acme-com", spec.Slug)

	_, err := checker.Execute(t.Context(), nil)
	r.Error(err)

	_, err = checker.Discover(t.Context(), nil, "")
	r.Error(err)
}
