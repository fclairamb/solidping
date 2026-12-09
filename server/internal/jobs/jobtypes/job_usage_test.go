package jobtypes

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/usage"
	"github.com/fclairamb/solidping/server/internal/version"
)

// usageWorld is a database, a job service and a job context wired like a node,
// with a release version so the ping is eligible. Not parallel: it sets the
// process-wide version.
func usageWorld(t *testing.T, receiverURL string) (*sqlite.Service, *jobdef.JobContext) {
	t.Helper()

	previous := version.Version
	version.Version = "1.2.3"

	t.Cleanup(func() { version.Version = previous })

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	require.NoError(t, dbSvc.Initialize(t.Context()))

	return dbSvc, &jobdef.JobContext{
		DB:        dbSvc.DB(),
		DBService: dbSvc,
		Logger:    slog.New(slog.DiscardHandler),
		Services: &services.Registry{
			Jobs: jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil),
		},
		AppConfig: &config.Config{
			Deployment: config.DeploymentConfig{Mode: config.DeploymentModeSelfHosted},
			Usage:      config.UsageConfig{URL: receiverURL},
		},
	}
}

type receiver struct {
	srv    *httptest.Server
	mu     sync.Mutex
	bodies [][]byte
}

func newReceiver(t *testing.T, status int) *receiver {
	t.Helper()

	rcv := &receiver{}
	rcv.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		rcv.mu.Lock()
		rcv.bodies = append(rcv.bodies, body)
		rcv.mu.Unlock()

		w.WriteHeader(status)
	}))
	t.Cleanup(rcv.srv.Close)

	return rcv
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.bodies)
}

func pendingUsageJobAt(t *testing.T, dbSvc *sqlite.Service) *time.Time {
	t.Helper()

	at, err := dbSvc.NextPendingGlobalJobAt(t.Context(), string(jobdef.JobTypeUsage))
	require.NoError(t, err)

	return at
}

func settingOf(t *testing.T, dbSvc *sqlite.Service, key string) string {
	t.Helper()

	values, err := dbSvc.GetAppSettings(t.Context(), []string{key})
	require.NoError(t, err)

	return values[key]
}

//nolint:paralleltest // sets the process-wide version
func TestUsageJob_Sends(t *testing.T) {
	rcv := newReceiver(t, http.StatusAccepted)
	dbSvc, jctx := usageWorld(t, rcv.srv.URL)

	require.NoError(t, (&UsageJobRun{}).Run(t.Context(), jctx))

	require.Equal(t, 1, rcv.count())

	var sent usage.Report
	require.NoError(t, json.Unmarshal(rcv.bodies[0], &sent))

	want, err := usage.Build(t.Context(), usage.Deps{DB: dbSvc, Config: jctx.AppConfig})
	require.NoError(t, err)
	// The process uptime ticks between the two builds: check it is close, then compare the rest.
	require.InDelta(t, want.Metrics.ProcessUptimeSeconds, sent.Metrics.ProcessUptimeSeconds, 2)
	want.Metrics.ProcessUptimeSeconds, sent.Metrics.ProcessUptimeSeconds = 0, 0
	require.Equal(t, want.Metrics, sent.Metrics)
	want.Context.Host, sent.Context.Host = usage.Host{}, usage.Host{} // host facts vary between builds
	require.Equal(t, want.Version, sent.Version)
	require.Equal(t, want.Context, sent.Context)
	require.Equal(t, want.SchemaVersion, sent.SchemaVersion)

	next := pendingUsageJobAt(t, dbSvc)
	require.NotNil(t, next)
	require.WithinDuration(t, time.Now().Add(24*time.Hour), *next, time.Minute)

	require.Equal(t, "ok", settingOf(t, dbSvc, usage.KeyLastStatus))
	require.NotEmpty(t, settingOf(t, dbSvc, usage.KeyLastSentAt))
}

//nolint:paralleltest // sets the process-wide version
func TestUsageJob_FailuresAreSilent(t *testing.T) {
	rcv := newReceiver(t, http.StatusInternalServerError)

	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()

	for name, tc := range map[string]struct {
		url, wantStatus string
	}{
		"receiver answers 500": {rcv.srv.URL, "error: HTTP 500"},
		"receiver unreachable": {closedURL, "error: network"},
	} {
		t.Run(name, func(t *testing.T) {
			dbSvc, jctx := usageWorld(t, tc.url)

			require.NoError(t, (&UsageJobRun{}).Run(t.Context(), jctx))

			require.NotNil(t, pendingUsageJobAt(t, dbSvc), "the next ping stays scheduled")
			require.Equal(t, tc.wantStatus, settingOf(t, dbSvc, usage.KeyLastStatus))
			require.Contains(t, settingOf(t, dbSvc, usage.KeyLastStatus), "error:")
		})
	}
}

//nolint:paralleltest // sets the process-wide version
func TestUsageJob_DisabledSendsNothingAndStops(t *testing.T) {
	rcv := newReceiver(t, http.StatusAccepted)
	dbSvc, jctx := usageWorld(t, rcv.srv.URL)
	jctx.AppConfig.Usage.Disabled = true

	require.NoError(t, (&UsageJobRun{}).Run(t.Context(), jctx))

	require.Zero(t, rcv.count())
	require.Nil(t, pendingUsageJobAt(t, dbSvc), "a disabled ping does not reschedule")
	require.Empty(t, settingOf(t, dbSvc, usage.KeyLastStatus))
}

func TestUsageJob_NotWiredAndBadConfig(t *testing.T) {
	t.Parallel()

	require.NoError(t, (&UsageJobRun{}).Run(t.Context(), &jobdef.JobContext{}))

	def := &UsageJobDefinition{}
	require.Equal(t, jobdef.JobTypeUsage, def.Type())

	_, err := def.CreateJobRun(json.RawMessage(`{"intervalSeconds":"x"}`))
	require.Error(t, err)

	run, err := def.CreateJobRun(json.RawMessage(`{"intervalSeconds":60}`))
	require.NoError(t, err)
	require.NotNil(t, run)

	_, ok := GetJobDefinition(jobdef.JobTypeUsage)
	require.True(t, ok)
}

//nolint:paralleltest // sets the process-wide version
func TestUsageJob_StatusNotStoredWhenSettingsFail(t *testing.T) {
	rcv := newReceiver(t, http.StatusAccepted)
	dbSvc, jctx := usageWorld(t, rcv.srv.URL)

	// Dropping app_settings makes the identity read fail: the build errors, the
	// ping is not sent, and the run still returns nil with the next one set.
	_, err := dbSvc.DB().ExecContext(t.Context(), "DROP TABLE app_settings")
	require.NoError(t, err)

	require.NoError(t, (&UsageJobRun{}).Run(t.Context(), jctx))
	require.Zero(t, rcv.count())
	require.NotNil(t, pendingUsageJobAt(t, dbSvc))
}
