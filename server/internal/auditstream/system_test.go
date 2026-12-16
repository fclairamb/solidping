package auditstream_test

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
)

// notices records the operator notices raised.
type notices struct {
	mu  sync.Mutex
	got []*opsnotify.Notice
}

func (n *notices) notify(_ context.Context, notice *opsnotify.Notice) {
	n.mu.Lock()
	defer n.mu.Unlock()

	n.got = append(n.got, notice)
}

func (n *notices) kinds() []string {
	n.mu.Lock()
	defer n.mu.Unlock()

	out := make([]string, 0, len(n.got))
	for _, notice := range n.got {
		if payload, ok := notice.Localized.(*opsnotify.AuditStreamFailing); ok {
			out = append(out, payload.Kind)
		}
	}

	return out
}

// systemFixture is a server-wide stream over three organizations.
type systemFixture struct {
	db      db.Service
	orgs    []*models.Organization
	stream  *models.AuditStream
	sink    *fakeSink
	clock   *clock
	engine  *auditstream.Engine
	notices *notices
	logs    *bytes.Buffer
	base    time.Time
}

func newSQLiteDB(t *testing.T) db.Service {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

func newSystemFixture(t *testing.T, dbSvc db.Service, categories []string) *systemFixture {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)

	orgs := make([]*models.Organization, 0, 3)

	for _, slug := range []string{"default", "acme", "globex"} {
		org := models.NewOrganization(slug, slug)
		must.NoError(dbSvc.CreateOrganization(ctx, org))
		orgs = append(orgs, org)
	}

	base := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	must.NoError(auditstream.ReconcileSystemStreams(ctx, dbSvc, []auditstream.SystemStreamSpec{
		{Sink: models.SystemSinkSyslog, Enabled: true, Categories: categories},
	}, base, nil))

	stream, err := dbSvc.GetAuditStreamBySystemSink(ctx, models.SystemSinkSyslog)
	must.NoError(err)
	must.NotNil(stream)

	sink := &fakeSink{batch: 100}
	clk := &clock{now: base.Add(30 * time.Minute)}
	raised := &notices{}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	engine := &auditstream.Engine{
		DB:       dbSvc,
		Renderer: events.NewService(dbSvc),
		Sinks: func(models.ConnectionType) (auditstream.Sink, bool) {
			return nil, false
		},
		SystemSinks: func(name string) (auditstream.Sink, *auditstream.Target, bool) {
			return sink, &auditstream.Target{}, name == models.SystemSinkSyslog
		},
		SystemNotifier: &auditstream.SystemNotifier{
			DB: dbSvc, BaseURL: "https://ping.acme.com", Notify: raised.notify, Logger: logger,
		},
		Config: &config.Config{},
		Logger: logger,
		Now:    clk.Now,
		Jitter: func(d time.Duration) time.Duration { return d },
	}

	return &systemFixture{
		db: dbSvc, orgs: orgs, stream: stream, sink: sink, clock: clk, engine: engine,
		notices: raised, logs: logs, base: base,
	}
}

func (f *systemFixture) addEvent(
	t *testing.T, org *models.Organization, eventType models.EventType, offset time.Duration,
) *models.Event {
	t.Helper()

	evt := models.NewEvent(org.UID, eventType, models.ActorTypeSystem)
	evt.CreatedAt = f.base.Add(offset)
	require.NoError(t, f.db.CreateEvent(t.Context(), evt))

	return evt
}

func (f *systemFixture) reload(t *testing.T) *models.AuditStream {
	t.Helper()

	stream, err := f.db.GetAuditStream(t.Context(), f.stream.UID)
	require.NoError(t, err)

	return stream
}

// subscribe makes a super admin receive audit_stream.failing.
func (f *systemFixture) subscribe(t *testing.T) {
	t.Helper()

	require.NoError(t, f.db.SetSystemParameter(t.Context(), opsnotify.ParamOperatorNotifications, map[string]any{
		"enabled": true,
		"recipients": []map[string]any{
			{"userUid": "operator-1", "events": []string{opsnotify.EventAuditStreamFailing}},
		},
	}, false))
}

// runSystemStreamOrder: the events of three organizations arrive in global
// (created_at, uid) order, each with its organization; the never-streamed
// types are absent.
func runSystemStreamOrder(t *testing.T, dbSvc db.Service) {
	t.Helper()

	f := newSystemFixture(t, dbSvc, []string{"member", "org"})
	must := require.New(t)
	ctx := t.Context()

	first := f.addEvent(t, f.orgs[2], models.EventTypeMemberJoined, time.Second)
	f.addEvent(t, f.orgs[0], models.EventTypeAIUsage, 2*time.Second)
	second := f.addEvent(t, f.orgs[1], models.EventTypeMemberJoined, 3*time.Second)
	f.addEvent(t, f.orgs[0], models.EventTypeOrgActivationFirstCheckCreated, 4*time.Second)
	third := f.addEvent(t, f.orgs[0], models.EventTypeMemberJoined, 5*time.Second)
	fourth := f.addEvent(t, f.orgs[2], models.EventTypeMemberJoined, 6*time.Second)
	f.addEvent(t, f.orgs[1], models.EventTypeMemberJoined, -time.Second) // before the enable

	must.NoError(f.engine.Run(ctx, f.stream.UID))

	must.Equal([]string{first.UID, second.UID, third.UID, fourth.UID}, gotUIDs(f.sink))
	must.Equal([]string{"globex", "acme", "default", "globex"}, []string{
		f.sink.got[0].Organization.Slug, f.sink.got[1].Organization.Slug,
		f.sink.got[2].Organization.Slug, f.sink.got[3].Organization.Slug,
	})
	must.Equal(f.orgs[2].UID, f.sink.got[0].Organization.UID)

	stream := f.reload(t)
	must.Equal(fourth.UID, stream.CursorUID)
	must.Zero(stream.ConsecutiveFailures)

	// Nothing new: the sweep enqueues nothing.
	enqueued, err := auditstream.Sweep(ctx, f.db, &config.Config{}, f.clock.now,
		func(context.Context, string) error { return nil })
	must.NoError(err)
	must.Zero(enqueued)

	f.addEvent(t, f.orgs[1], models.EventTypeMemberJoined, 7*time.Second)

	enqueued, err = auditstream.Sweep(ctx, f.db, &config.Config{}, f.clock.now,
		func(context.Context, string) error { return nil })
	must.NoError(err)
	must.Equal(1, enqueued)
}

func TestSystemStreamDeliversEveryOrganizationInOrder(t *testing.T) {
	t.Parallel()

	runSystemStreamOrder(t, newSQLiteDB(t))
}

func TestSystemStreamFailedSignInFollowUpAcrossOrganizations(t *testing.T) {
	t.Parallel()

	f := newSystemFixture(t, newSQLiteDB(t), []string{"auth"})
	must := require.New(t)
	ctx := t.Context()

	failed := models.NewEvent(f.orgs[1].UID, models.EventTypeAuthLoginFailed, models.ActorTypeSystem)
	failed.CreatedAt = f.base.Add(time.Second)
	failed.Payload = models.JSONMap{"email": "bob@acme.com", "count": 1}
	must.NoError(f.db.CreateEvent(ctx, failed))

	f.clock.now = f.base.Add(time.Minute)
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.sink.got, 1)

	must.NoError(f.db.UpdateEventPayload(ctx, failed.UID, models.JSONMap{"email": "bob@acme.com", "count": 4}))
	later := f.addEvent(t, f.orgs[2], models.EventTypeAuthLogout, 30*time.Second)

	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.sink.got, 3)
	must.Equal(failed.UID+".4", f.sink.got[1].ID())
	must.Equal("acme", f.sink.got[1].Organization.Slug)
	must.Equal(later.UID, f.sink.got[2].UID)
}

func TestSystemAndOrganizationStreamsAdvanceIndependently(t *testing.T) {
	t.Parallel()

	f := newSystemFixture(t, newSQLiteDB(t), []string{"member"})
	must := require.New(t)
	ctx := t.Context()

	conn := models.NewIntegration(f.orgs[1].UID, models.ConnectionTypeWebhook, "siem")
	must.NoError(f.db.CreateChannel(ctx, conn))

	orgStream := models.NewAuditStream(f.orgs[1].UID, conn.UID, []string{"member"}, f.base)
	must.NoError(f.db.CreateAuditStream(ctx, orgStream))

	orgSink := &fakeSink{batch: 100, fail: func(int) error { return errReceiverDown }}
	f.engine.Sinks = func(models.ConnectionType) (auditstream.Sink, bool) { return orgSink, true }

	acme := f.addEvent(t, f.orgs[1], models.EventTypeMemberJoined, time.Second)
	globex := f.addEvent(t, f.orgs[2], models.EventTypeMemberJoined, 2*time.Second)

	must.NoError(f.engine.Run(ctx, orgStream.UID))
	must.NoError(f.engine.Run(ctx, f.stream.UID))

	// The org's receiver is down: its stream keeps its cursor while the
	// server-wide one delivers both organizations.
	must.Equal([]string{acme.UID, globex.UID}, gotUIDs(f.sink))
	must.Equal(globex.UID, f.reload(t).CursorUID)

	stuck, err := f.db.GetAuditStream(ctx, orgStream.UID)
	must.NoError(err)
	must.Empty(stuck.CursorUID)
	must.Equal(1, stuck.ConsecutiveFailures)

	orgSink.fail = nil
	f.clock.now = f.clock.now.Add(time.Hour)
	must.NoError(f.engine.Run(ctx, orgStream.UID))
	must.Equal([]string{acme.UID}, gotUIDs(orgSink), "the org stream carries only its organization")
}

func TestSystemStreamWaitsWithoutItsSink(t *testing.T) {
	t.Parallel()

	f := newSystemFixture(t, newSQLiteDB(t), []string{"member"})
	f.engine.SystemSinks = nil
	f.addEvent(t, f.orgs[0], models.EventTypeMemberJoined, time.Second)

	require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
	require.Empty(t, f.sink.got)
	require.Empty(t, f.reload(t).CursorUID)
}

func TestSystemStreamNotices(t *testing.T) {
	t.Parallel()

	f := newSystemFixture(t, newSQLiteDB(t), []string{"member"})
	f.subscribe(t)

	must := require.New(t)
	ctx := t.Context()
	notifier := f.engine.SystemNotifier

	f.addEvent(t, f.orgs[0], models.EventTypeMemberJoined, time.Second)

	f.sink.fail = func(int) error { return errReceiverDown }
	must.NoError(f.engine.Run(ctx, f.stream.UID))

	failing := f.reload(t)
	must.Equal(1, failing.ConsecutiveFailures)
	must.NotNil(failing.FailingSince)
	must.Contains(f.logs.String(), "sink=system-syslog")

	// Before the hour: nothing.
	sent, err := notifier.Notices(ctx, failing.FailingSince.Add(59*time.Minute))
	must.NoError(err)
	must.Zero(sent)
	must.Empty(f.notices.got)

	// At the hour: one notice, to the subscribed operator, with the link.
	sent, err = notifier.Notices(ctx, failing.FailingSince.Add(time.Hour))
	must.NoError(err)
	must.Equal(1, sent)
	must.Equal([]string{opsnotify.AuditStreamNoticeFailing}, f.notices.kinds())
	must.Equal(opsnotify.EventAuditStreamFailing, f.notices.got[0].Event)
	must.Equal("https://ping.acme.com/d/orgs/default/server/audit-streams", f.notices.got[0].URL)
	must.Contains(f.notices.got[0].Body, "receiver down")
	must.Contains(f.notices.got[0].Body, "1 event(s)")

	// Not twice for the same step.
	sent, err = notifier.Notices(ctx, failing.FailingSince.Add(2*time.Hour))
	must.NoError(err)
	must.Zero(sent)

	// The receiver is back: one recovery notice, once.
	f.sink.fail = nil
	f.clock.now = failing.FailingSince.Add(3 * time.Hour)
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.sink.got, 1)
	must.Equal([]string{opsnotify.AuditStreamNoticeFailing, opsnotify.AuditStreamNoticeRecovered}, f.notices.kinds())

	f.addEvent(t, f.orgs[0], models.EventTypeMemberJoined, 2*time.Second)
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.notices.got, 2)
}

func TestSystemStreamNoticeWithoutRecipientLogs(t *testing.T) {
	t.Parallel()

	f := newSystemFixture(t, newSQLiteDB(t), []string{"member"})
	must := require.New(t)
	ctx := t.Context()

	f.addEvent(t, f.orgs[0], models.EventTypeMemberJoined, time.Second)
	f.sink.fail = func(int) error { return errReceiverDown }
	must.NoError(f.engine.Run(ctx, f.stream.UID))

	sent, err := f.engine.SystemNotifier.Notices(ctx, f.reload(t).FailingSince.Add(time.Hour))
	must.NoError(err)
	must.Equal(1, sent)
	must.Empty(f.notices.got)
	must.Contains(f.logs.String(), "level=WARN")
	must.Contains(f.logs.String(), "no operator subscribed to audit_stream.failing")
}

func TestSystemStreamRetentionGap(t *testing.T) {
	t.Parallel()

	f := newSystemFixture(t, newSQLiteDB(t), []string{"member"})
	f.subscribe(t)

	must := require.New(t)
	ctx := t.Context()

	f.engine.RetentionDays = 1
	f.clock.now = f.base.Add(5 * 24 * time.Hour)
	must.NoError(f.engine.Run(ctx, f.stream.UID))

	horizon := f.clock.now.Add(-24 * time.Hour)
	must.True(f.reload(t).CursorAt.Equal(horizon))
	must.Equal([]string{opsnotify.AuditStreamNoticeRetentionGap}, f.notices.kinds())
	must.Contains(f.logs.String(), "deleted by the retention before delivery")

	// No org event records the skip: there is no organization to scope it to.
	for _, org := range f.orgs {
		rows, err := f.db.ListEvents(ctx, &models.ListEventsFilter{
			OrganizationUID: org.UID, EventTypes: []models.EventType{models.EventTypeIntegrationAuditStreamSkipped},
		})
		must.NoError(err)
		must.Empty(rows)
	}
}

func TestReconcileSystemStreams(t *testing.T) {
	t.Parallel()

	dbSvc := newSQLiteDB(t)
	must := require.New(t)
	ctx := t.Context()
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	reconcile := func(enabled bool, categories []string, now time.Time) *models.AuditStream {
		must.NoError(auditstream.ReconcileSystemStreams(ctx, dbSvc, []auditstream.SystemStreamSpec{
			{Sink: models.SystemSinkOTLP, Enabled: enabled, Categories: categories},
		}, now, logger))

		stream, err := dbSvc.GetAuditStreamBySystemSink(ctx, models.SystemSinkOTLP)
		must.NoError(err)

		return stream
	}

	t0 := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)

	// Off and never on: no row.
	must.Nil(reconcile(false, nil, t0))

	// First enable: the row starts at now, no backfill.
	first := reconcile(true, []string{"member", "auth"}, t0)
	must.True(first.Enabled)
	must.True(first.CursorAt.Equal(t0))
	must.Equal([]string{"auth", "member"}, first.Categories)
	must.Contains(logs.String(), "Server-wide audit stream turned on")

	// The stream delivered up to an event; a second start keeps the cursor.
	at := t0.Add(time.Minute)
	must.NoError(dbSvc.UpdateAuditStreamConfig(ctx, first.UID, &models.AuditStreamConfigUpdate{
		Restart: true, CursorAt: at,
	}))

	kept := reconcile(true, []string{"auth", "member"}, t0.Add(time.Hour))
	must.True(kept.CursorAt.Equal(at))

	// Changed categories follow the configuration, cursor kept.
	changed := reconcile(true, []string{"auth"}, t0.Add(2*time.Hour))
	must.Equal([]string{"auth"}, changed.Categories)
	must.True(changed.CursorAt.Equal(at))

	// Off: disabled, the row stays.
	off := reconcile(false, nil, t0.Add(3*time.Hour))
	must.False(off.Enabled)
	must.Contains(logs.String(), "Server-wide audit stream turned off")

	// On again: it restarts from that moment.
	again := reconcile(true, []string{"auth"}, t0.Add(4*time.Hour))
	must.True(again.Enabled)
	must.True(again.CursorAt.Equal(t0.Add(4 * time.Hour)))
	must.Equal(first.UID, again.UID)
}
