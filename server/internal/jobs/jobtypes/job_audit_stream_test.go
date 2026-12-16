package jobtypes

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

func TestAuditStreamJobDefinitions(t *testing.T) {
	t.Parallel()

	must := require.New(t)

	must.Equal(jobdef.JobTypeAuditStreamSweep, (&AuditStreamSweepJobDefinition{}).Type())
	must.Equal(jobdef.JobTypeAuditStreamDelivery, (&AuditStreamDeliveryJobDefinition{}).Type())
	must.False(jobdef.IsPubliclyCreatable(jobdef.JobTypeAuditStreamSweep))
	must.False(jobdef.IsPubliclyCreatable(jobdef.JobTypeAuditStreamDelivery))

	_, err := (&AuditStreamSweepJobDefinition{}).CreateJobRun(json.RawMessage(`{`))
	must.Error(err)

	_, err = (&AuditStreamDeliveryJobDefinition{}).CreateJobRun(json.RawMessage(`{`))
	must.Error(err)

	_, err = (&AuditStreamDeliveryJobDefinition{}).CreateJobRun(nil)
	must.ErrorIs(err, errAuditStreamUIDMissing)

	run, err := (&AuditStreamDeliveryJobDefinition{}).CreateJobRun(json.RawMessage(`{"streamUid":"s-1"}`))
	must.NoError(err)
	delivery, ok := run.(*AuditStreamDeliveryJobRun)
	must.True(ok)
	must.Equal("s-1", delivery.config.StreamUID)
}

func TestAuditStreamSweepIntervalFor(t *testing.T) {
	t.Parallel()

	must := require.New(t)

	must.Equal(30*time.Second, auditStreamSweepIntervalFor(nil))
	must.Equal(30*time.Second, auditStreamSweepIntervalFor(&config.Config{}))
	must.Equal(2*time.Second, auditStreamSweepIntervalFor(&config.Config{
		Jobs: config.JobsConfig{AuditStreamSweepInterval: 2 * time.Second},
	}))
}

// TestAuditStreamJobsDeliverThroughTheWebhook runs the sweep and the
// delivery job end to end on SQLite: the sweep enqueues the stream, the
// delivery posts the event to the webhook with the audit envelope.
func TestAuditStreamJobsDeliverThroughTheWebhook(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	must.NoError(err)
	must.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	var bodies [][]byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		bodies = append(bodies, body)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)

	org := models.NewOrganization("jobs-stream", "Jobs Stream")
	must.NoError(dbSvc.CreateOrganization(ctx, org))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "siem")
	conn.Settings = models.JSONMap{"url": srv.URL}
	must.NoError(dbSvc.CreateChannel(ctx, conn))

	start := time.Now().Add(-time.Hour)
	stream := models.NewAuditStream(org.UID, conn.UID, []string{"member"}, start)
	stream.NextAttemptAt = start
	must.NoError(dbSvc.CreateAuditStream(ctx, stream))

	evt := models.NewEvent(org.UID, models.EventTypeMemberJoined, models.ActorTypeSystem)
	evt.CreatedAt = start.Add(time.Minute)
	must.NoError(dbSvc.CreateEvent(ctx, evt))

	jobs := &recordingJobs{}
	jctx := sweepJctx(jobs)
	jctx.DBService = dbSvc

	sweep, err := (&AuditStreamSweepJobDefinition{}).CreateJobRun(nil)
	must.NoError(err)
	must.NoError(sweep.Run(ctx, jctx))
	must.Equal([]string{string(jobdef.JobTypeAuditStreamDelivery), string(jobdef.JobTypeAuditStreamSweep)},
		jobs.calls, "one delivery for the stream, then the sweep re-arms")

	delivery, err := (&AuditStreamDeliveryJobDefinition{}).CreateJobRun(
		json.RawMessage(`{"streamUid":"` + stream.UID + `"}`))
	must.NoError(err)
	must.NoError(delivery.Run(ctx, &jobdef.JobContext{
		DBService: dbSvc, Logger: slog.New(slog.DiscardHandler), Services: &services.Registry{},
	}))

	must.Len(bodies, 1)

	var env map[string]any
	must.NoError(json.Unmarshal(bodies[0], &env))
	must.Equal("audit.member.joined", env["type"])

	stored, err := dbSvc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Equal(evt.UID, stored.CursorUID)

	// The signing secret generated on first use was persisted.
	updated, err := dbSvc.GetChannel(ctx, conn.UID)
	must.NoError(err)
	must.True(updated.SettingsPrivate != nil || updated.Settings["signingSecret"] != nil)

	// An unknown stream is not an error for the worker.
	gone, err := (&AuditStreamDeliveryJobDefinition{}).CreateJobRun(json.RawMessage(`{"streamUid":"nope"}`))
	must.NoError(err)
	must.NoError(gone.Run(ctx, &jobdef.JobContext{DBService: dbSvc, Logger: slog.New(slog.DiscardHandler)}))

	// A sweep without its services is a no-op.
	must.NoError(sweep.Run(ctx, sweepJctx(nil)))
}

// TestAuditStreamJobsTellTheAdmins runs the failing notice and the recovery
// notice through the job wiring: the sweep sends the notice once the stream
// has failed for an hour, the delivery job sends the recovery.
func TestAuditStreamJobsTellTheAdmins(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	must.NoError(err)
	must.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	var status atomic.Int32
	status.Store(http.StatusServiceUnavailable)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(status.Load()))
	}))
	t.Cleanup(srv.Close)

	org := models.NewOrganization("jobs-notice", "Jobs Notice")
	must.NoError(dbSvc.CreateOrganization(ctx, org))

	admin := models.NewUser("admin@acme.com")
	must.NoError(dbSvc.CreateUser(ctx, admin))
	must.NoError(dbSvc.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, admin.UID, models.MemberRoleAdmin)))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "siem")
	conn.Settings = models.JSONMap{"url": srv.URL}
	must.NoError(dbSvc.CreateChannel(ctx, conn))

	start := time.Now().Add(-time.Hour)
	stream := models.NewAuditStream(org.UID, conn.UID, []string{"member"}, start)
	must.NoError(dbSvc.CreateAuditStream(ctx, stream))

	evt := models.NewEvent(org.UID, models.EventTypeMemberJoined, models.ActorTypeSystem)
	evt.CreatedAt = start.Add(time.Minute)
	must.NoError(dbSvc.CreateEvent(ctx, evt))

	jobs := &recordingJobs{}
	fake := clock.NewFake(time.Now())
	jctx := &jobdef.JobContext{
		DBService: dbSvc, Logger: slog.New(slog.DiscardHandler),
		Services:  &services.Registry{Jobs: jobs, Clock: fake},
		AppConfig: &config.Config{Server: config.ServerConfig{BaseURL: "https://sp.acme.com"}},
	}

	delivery, err := (&AuditStreamDeliveryJobDefinition{}).CreateJobRun(
		json.RawMessage(`{"streamUid":"` + stream.UID + `"}`))
	must.NoError(err)
	must.NoError(delivery.Run(ctx, jctx))

	failing, err := dbSvc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Equal(1, failing.ConsecutiveFailures)

	sweep, err := (&AuditStreamSweepJobDefinition{}).CreateJobRun(nil)
	must.NoError(err)

	fake.Advance(time.Hour)
	must.NoError(sweep.Run(ctx, jctx))
	must.Contains(jobs.calls, string(jobdef.JobTypeEmail), "the admin is told after an hour")

	notified, err := dbSvc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Equal(1, notified.NoticeCount)

	jobs.calls = nil
	status.Store(http.StatusNoContent)
	must.NoError(delivery.Run(ctx, jctx))
	must.Equal([]string{string(jobdef.JobTypeEmail)}, jobs.calls, "the recovery notice")

	recovered, err := dbSvc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Zero(recovered.NoticeCount)
}
