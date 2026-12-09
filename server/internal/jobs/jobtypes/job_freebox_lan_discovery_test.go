package jobtypes_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/integrations/freebox"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
)

// listenOnDefaultPort opens a loopback TCP listener on the first free port from
// the scanner's default set, so the active scan finds a genuinely open port.
// The candidate list mirrors discovery.defaultPorts (which is package-private),
// since the Freebox job uses the scanner's default port list.
func listenOnDefaultPort(t *testing.T) int {
	t.Helper()

	defaultScannerPorts := []int{22, 25, 53, 80, 110, 143, 443, 465, 587, 993, 995, 3306, 5432, 6379, 8080, 8443}

	var lc net.ListenConfig

	for _, port := range defaultScannerPorts {
		ln, err := lc.Listen(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			t.Cleanup(func() { _ = ln.Close() })

			return port
		}
	}

	t.Skip("no default scanner port free to listen on")

	return 0
}

// countingListener listens on addr and counts the connections it accepts. It
// returns the bound port, or ok=false when addr cannot be bound.
func countingListener(t *testing.T, addr string) (int, *atomic.Int64, bool) {
	t.Helper()

	var lc net.ListenConfig

	listener, err := lc.Listen(t.Context(), "tcp", addr)
	if err != nil {
		return 0, nil, false
	}

	t.Cleanup(func() { _ = listener.Close() })

	var accepted atomic.Int64

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			accepted.Add(1)

			_ = conn.Close()
		}
	}()

	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return tcpAddr.Port, &accepted, true
}

// fbDiscoveryFixture stands up an in-memory db + disabled credentials + a fake
// Freebox server, plus an org, a granted Freebox channel, and a job row to
// satisfy the discovered_hosts foreign keys.
type fbDiscoveryFixture struct {
	dbSvc      db.Service
	creds      credentials.Service
	org        *models.Organization
	channelUID string
	jobUID     string
}

func startFakeFreeboxLAN(t *testing.T, hosts []freebox.RawLanHost) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v4/login/", func(w http.ResponseWriter, _ *http.Request) {
		body, marshalErr := json.Marshal(freebox.LoginChallenge{Challenge: "ch"})
		assert.NoError(t, marshalErr)
		assert.NoError(t, json.NewEncoder(w).Encode(freebox.APIResponse{Success: true, Result: body}))
	})
	mux.HandleFunc("/api/v4/login/session/", func(w http.ResponseWriter, _ *http.Request) {
		body, marshalErr := json.Marshal(freebox.SessionResult{SessionToken: "tok"})
		assert.NoError(t, marshalErr)
		assert.NoError(t, json.NewEncoder(w).Encode(freebox.APIResponse{Success: true, Result: body}))
	})
	mux.HandleFunc("/api/v4/lan/browser/pub/", func(w http.ResponseWriter, _ *http.Request) {
		body, marshalErr := json.Marshal(hosts)
		assert.NoError(t, marshalErr)
		assert.NoError(t, json.NewEncoder(w).Encode(freebox.APIResponse{Success: true, Result: body}))
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv
}

func newFbDiscoveryFixture(t *testing.T, baseURL, status string) *fbDiscoveryFixture {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	org := models.NewOrganization("fb-disc", "Freebox Discovery Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	settings := &models.FreeboxSettings{BaseURL: baseURL, AppID: freebox.DefaultAppID, Status: status}
	m, err := settings.ToJSONMap()
	r.NoError(err)
	m["appToken"] = "permanent-token"

	conn := models.NewIntegration(org.UID, models.ConnectionTypeFreebox, "Freebox")
	conn.Settings = m
	r.NoError(dbSvc.CreateChannel(ctx, conn))

	job := models.NewJob(&org.UID, string(jobdef.JobTypeFreeboxLanDiscovery))
	r.NoError(dbSvc.CreateJob(ctx, job))

	return &fbDiscoveryFixture{
		dbSvc:      dbSvc,
		creds:      creds,
		org:        org,
		channelUID: conn.UID,
		jobUID:     job.UID,
	}
}

func (f *fbDiscoveryFixture) jctx(t *testing.T) *jobdef.JobContext {
	t.Helper()

	return &jobdef.JobContext{
		OrganizationUID: &f.org.UID,
		Job:             &models.Job{UID: f.jobUID},
		DB:              f.dbSvc.DB(),
		DBService:       f.dbSvc,
		Services:        &services.Registry{Credentials: f.creds},
		Logger:          slog.Default(),
	}
}

func runFreeboxJob(t *testing.T, f *fbDiscoveryFixture) error {
	t.Helper()

	def := &jobtypes.FreeboxLanDiscoveryJobDefinition{}
	cfg, err := json.Marshal(jobtypes.FreeboxLanDiscoveryConfig{ChannelUID: f.channelUID})
	require.NoError(t, err)

	runner, err := def.CreateJobRun(cfg)
	require.NoError(t, err)

	return runner.Run(context.Background(), f.jctx(t))
}

func (f *fbDiscoveryFixture) listChecks(t *testing.T) []*models.DiscoveredCheck {
	t.Helper()

	var checks []*models.DiscoveredCheck
	err := f.dbSvc.DB().NewSelect().
		Model(&checks).
		Where("organization_uid = ?", f.org.UID).
		Where("deleted_at IS NULL").
		Order("group_key ASC", "slug ASC").
		Scan(t.Context())
	require.NoError(t, err)

	return checks
}

// groupKeys returns the distinct group_key values across the given checks,
// preserving first-seen order.
func groupKeys(checks []*models.DiscoveredCheck) []string {
	seen := map[string]struct{}{}

	var out []string

	for _, c := range checks {
		if _, ok := seen[c.GroupKey]; ok {
			continue
		}

		seen[c.GroupKey] = struct{}{}
		out = append(out, c.GroupKey)
	}

	return out
}

func TestFreeboxLanDiscoveryPersistsHosts(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	srv := startFakeFreeboxLAN(t, []freebox.RawLanHost{
		{
			ID:        "router",
			HostType:  freebox.LanHostTypeRouter,
			Active:    true,
			Reachable: true,
			L3Connectivities: []freebox.RawLanL3Conn{
				{Addr: "192.0.2.254", Af: freebox.LanAfIPv4, Active: true, Reachable: true},
			},
		},
		{
			ID:          "nas-id",
			PrimaryName: "nas",
			HostType:    "nas",
			Active:      true,
			Reachable:   true,
			L3Connectivities: []freebox.RawLanL3Conn{
				{Addr: "192.0.2.10", Af: freebox.LanAfIPv4, Active: true, Reachable: true, LastActivity: 100},
			},
		},
		{
			ID:          "phone-id",
			PrimaryName: "phone",
			HostType:    "smartphone",
			Active:      true,
			Reachable:   false,
			L3Connectivities: []freebox.RawLanL3Conn{
				{Addr: "192.0.2.20", Af: freebox.LanAfIPv4, Active: true, Reachable: false, LastActivity: 50},
			},
		},
	})

	f := newFbDiscoveryFixture(t, srv.URL, models.FreeboxStatusGranted)

	r.NoError(runFreeboxJob(t, f))

	checks := f.listChecks(t)

	for _, c := range checks {
		r.Equal(models.DiscoverySourceFreebox, c.Source)
		r.Equal(f.jobUID, c.JobUID)
	}

	// These hosts use TEST-NET-1 addresses (192.0.2.0/24, RFC 5737) which are
	// guaranteed unroutable, so the active scan finds nothing. The reachable NAS
	// (192.0.2.10) falls back to an ICMP suggestion; the unreachable phone
	// (192.0.2.20) yields no suggested check. The router is filtered upstream.
	keys := groupKeys(checks)
	r.Equal([]string{"192.0.2.10"}, keys, "only the reachable NAS yields a fallback ICMP check")

	r.Len(checks, 1)
	r.Equal("192.0.2.10", checks[0].GroupKey)
	r.Equal("nas", checks[0].GroupLabel, "the Freebox device name is the group label")
	// The suggest engine emits the "ping" alias (normalized to "icmp" at promote).
	r.Equal("ping", checks[0].Type, "an unscannable but reachable host gets an ICMP suggestion")
	r.Contains(string(checks[0].Metadata), "icmpReachable")
}

func TestFreeboxLanDiscoveryActivelyScansHosts(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// A real listener on a default scanner port confirms the active scan ran:
	// the corresponding Freebox host must come back with that port open and a
	// non-empty suggested-checks list.
	openPort := listenOnDefaultPort(t)

	srv := startFakeFreeboxLAN(t, []freebox.RawLanHost{
		{
			ID:          "live-id",
			PrimaryName: "live-host",
			HostType:    "nas",
			Active:      true,
			Reachable:   false, // Freebox says unreachable; the active scan should override.
			L3Connectivities: []freebox.RawLanL3Conn{
				{Addr: "127.0.0.1", Af: freebox.LanAfIPv4, Active: true, Reachable: true, LastActivity: 100},
			},
		},
		{
			ID:          "dead-id",
			PrimaryName: "dead-host",
			HostType:    "smartphone",
			Active:      true,
			Reachable:   true, // not scannable; falls back to the Freebox flag.
			L3Connectivities: []freebox.RawLanL3Conn{
				{Addr: "192.0.2.50", Af: freebox.LanAfIPv4, Active: true, Reachable: true, LastActivity: 50},
			},
		},
	})

	f := newFbDiscoveryFixture(t, srv.URL, models.FreeboxStatusGranted)

	r.NoError(runFreeboxJob(t, f))

	checks := f.listChecks(t)

	byGroup := map[string][]*models.DiscoveredCheck{}
	for _, c := range checks {
		byGroup[c.GroupKey] = append(byGroup[c.GroupKey], c)
	}

	// The live host: the active scan found the open port → at least one suggested
	// check, with the open port recorded in the group metadata. The Freebox device
	// name is preserved as the group label.
	live := byGroup["127.0.0.1"]
	r.NotEmpty(live, "active scan must produce suggested checks for the live host")

	for _, c := range live {
		r.Equal(models.DiscoverySourceFreebox, c.Source)
		r.Equal("live-host", c.GroupLabel, "the Freebox device name must be the group label")
	}

	r.Contains(string(live[0].Metadata), strconv.Itoa(openPort), "active scan must record the open port")

	// The unscannable but reachable host falls back to an ICMP suggestion under
	// its Freebox name. It is never dropped.
	dead := byGroup["192.0.2.50"]
	r.Len(dead, 1)
	r.Equal("dead-host", dead[0].GroupLabel)
	r.Equal("ping", dead[0].Type)
}

func TestFreeboxLanDiscoveryUpsertIsIdempotent(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	srv := startFakeFreeboxLAN(t, []freebox.RawLanHost{
		{
			ID:          "nas-id",
			PrimaryName: "nas",
			HostType:    "nas",
			Active:      true,
			Reachable:   true,
			L3Connectivities: []freebox.RawLanL3Conn{
				{Addr: "192.0.2.10", Af: freebox.LanAfIPv4, Active: true, Reachable: true, LastActivity: 100},
			},
		},
	})

	f := newFbDiscoveryFixture(t, srv.URL, models.FreeboxStatusGranted)

	r.NoError(runFreeboxJob(t, f))
	r.NoError(runFreeboxJob(t, f))

	checks := f.listChecks(t)
	r.Len(checks, 1, "re-running must update in place, not duplicate")
}

func TestFreeboxLanDiscoveryNotGranted(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	srv := startFakeFreeboxLAN(t, nil)
	f := newFbDiscoveryFixture(t, srv.URL, models.FreeboxStatusPairing)

	err := runFreeboxJob(t, f)
	r.ErrorIs(err, freebox.ErrFreeboxNotGranted)
}

func TestFreeboxLanDiscoveryRequiresChannelUID(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	def := &jobtypes.FreeboxLanDiscoveryJobDefinition{}
	_, err := def.CreateJobRun(json.RawMessage(`{}`))
	r.Error(err)
}

// Under an enforcing process guard the private hosts the Freebox reports are
// not probed (the listener accepts no connection), yet rows are still built
// from the router's own list: a reachable host falls back to a ping
// suggestion. The permissive guard is the control: the open port is found.
func TestFreeboxLanDiscoveryObeysEgressGuard(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		guard      *egress.Guard
		wantProbed bool
	}{
		{name: "enforcing", guard: egress.New(false), wantProbed: false},
		{name: "permissive", guard: egress.New(true), wantProbed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			// The default port list is shared with the other parallel scans of
			// 127.0.0.1, so this test observes the rows, not connection counts
			// (scanner_egress_test.go pins "no dial" on an isolated port).
			openPort := listenOnDefaultPort(t)

			srv := startFakeFreeboxLAN(t, []freebox.RawLanHost{{
				ID:          "nas-id",
				PrimaryName: "nas",
				HostType:    "nas",
				Active:      true,
				Reachable:   true,
				L3Connectivities: []freebox.RawLanL3Conn{
					{Addr: "127.0.0.1", Af: freebox.LanAfIPv4, Active: true, Reachable: true, LastActivity: 100},
				},
			}})

			f := newFbDiscoveryFixture(t, srv.URL, models.FreeboxStatusGranted)

			jctx := f.jctx(t)
			jctx.Services.EgressGuard = tc.guard

			runner, err := (&jobtypes.FreeboxLanDiscoveryJobDefinition{}).CreateJobRun(
				json.RawMessage(`{"channelUid":"` + f.channelUID + `"}`))
			r.NoError(err)
			r.NoError(runner.Run(t.Context(), jctx))

			checks := f.listChecks(t)
			r.NotEmpty(checks, "rows are built from the router's list either way")

			for _, c := range checks {
				r.Equal("127.0.0.1", c.GroupKey)
				r.Equal("nas", c.GroupLabel)
			}

			if !tc.wantProbed {
				r.Len(checks, 1)
				r.Equal("ping", checks[0].Type,
					"the open port must not be found: an unprobed reachable host falls back to ping")

				return
			}

			r.Contains(string(checks[0].Metadata), strconv.Itoa(openPort), "the active scan found the open port")
		})
	}
}
