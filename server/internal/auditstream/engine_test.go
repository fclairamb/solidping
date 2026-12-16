package auditstream_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

var errReceiverDown = errors.New("receiver down")

// fakeSink records what it accepted. fail decides, per call, whether the
// first event of the call is refused.
type fakeSink struct {
	batch int
	calls int
	got   []auditstream.WireEvent
	sizes []int
	fail  func(call int) error
	// onCall runs before each call (to advance a clock).
	onCall func()
}

func (f *fakeSink) MaxBatch() int { return f.batch }

func (f *fakeSink) Deliver(
	_ context.Context, _ *auditstream.Target, evts []auditstream.WireEvent,
) (int, error) {
	f.calls++
	f.sizes = append(f.sizes, len(evts))

	if f.onCall != nil {
		f.onCall()
	}

	if f.fail != nil {
		if err := f.fail(f.calls); err != nil {
			return 0, err
		}
	}

	f.got = append(f.got, evts...)

	return len(evts), nil
}

// clock is a settable test clock.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

type fixture struct {
	db     db.Service
	org    *models.Organization
	conn   *models.Integration
	stream *models.AuditStream
	sink   *fakeSink
	clock  *clock
	engine *auditstream.Engine
	base   time.Time
}

func newFixture(t *testing.T, categories []string) *fixture {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	must.NoError(err)
	must.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("stream-org", "Stream Org")
	must.NoError(dbSvc.CreateOrganization(ctx, org))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "siem")
	conn.Settings = models.JSONMap{"url": "https://siem.acme.com/hook"}
	must.NoError(dbSvc.CreateChannel(ctx, conn))

	base := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	stream := models.NewAuditStream(org.UID, conn.UID, categories, base)
	stream.NextAttemptAt = base
	must.NoError(dbSvc.CreateAuditStream(ctx, stream))

	sink := &fakeSink{batch: 1}
	clk := &clock{now: base.Add(30 * time.Minute)}

	engine := &auditstream.Engine{
		DB:       dbSvc,
		Renderer: events.NewService(dbSvc),
		Sinks: func(models.ConnectionType) (auditstream.Sink, bool) {
			return sink, true
		},
		Config: &config.Config{},
		Now:    clk.Now,
		Jitter: func(d time.Duration) time.Duration { return d },
	}

	return &fixture{
		db: dbSvc, org: org, conn: conn, stream: stream, sink: sink, clock: clk, engine: engine, base: base,
	}
}

// addEvent writes an event of the org at base+offset.
func (f *fixture) addEvent(t *testing.T, eventType models.EventType, offset time.Duration) *models.Event {
	t.Helper()

	evt := models.NewEvent(f.org.UID, eventType, models.ActorTypeSystem)
	evt.CreatedAt = f.base.Add(offset)
	require.NoError(t, f.db.CreateEvent(t.Context(), evt))

	return evt
}

func (f *fixture) reload(t *testing.T) *models.AuditStream {
	t.Helper()

	stream, err := f.db.GetAuditStream(t.Context(), f.stream.UID)
	require.NoError(t, err)

	return stream
}

func gotUIDs(sink *fakeSink) []string {
	out := make([]string, 0, len(sink.got))
	for _, evt := range sink.got {
		out = append(out, evt.UID)
	}

	return out
}

func TestEngineDeliversInOrderAndPersistsTheCursorPerSlice(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	f.sink.batch = 2
	must := require.New(t)

	want := make([]string, 0, 5)
	for i := range 5 {
		want = append(want, f.addEvent(t, models.EventTypeMemberJoined, time.Duration(i)*time.Second).UID)
	}

	// The third call is refused: the first two slices (4 events) stay delivered.
	f.sink.fail = func(call int) error {
		if call == 3 {
			return errReceiverDown
		}

		return nil
	}

	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Equal(want[:4], gotUIDs(f.sink))
	must.Equal([]int{2, 2, 1}, f.sink.sizes)

	stream := f.reload(t)
	must.Equal(want[3], stream.CursorUID, "the cursor stops at the last accepted event")
	must.Equal(1, stream.ConsecutiveFailures)
	must.Equal(want[4], *stream.LastErrorEventUID)
	must.Equal("member.joined", *stream.LastErrorEventType)
	must.Equal("receiver down", *stream.LastError)
	must.WithinDuration(f.clock.now.Add(30*time.Second), stream.NextAttemptAt, time.Millisecond)
	must.Nil(stream.LeaseOwner)
	must.Equal("member", f.sink.got[0].Category)
	must.Equal(f.org.Slug, f.sink.got[0].Organization.Slug)

	// After a failure the next attempt offers one event, then succeeds and
	// resets the failure fields.
	f.sink.fail = nil
	f.sink.sizes = nil
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Equal([]int{1}, f.sink.sizes)

	stream = f.reload(t)
	must.Equal(want[4], stream.CursorUID)
	must.Zero(stream.ConsecutiveFailures)
	must.Nil(stream.LastError)
	must.Nil(stream.FailingSince)
	must.NotNil(stream.LastSuccessAt)
}

func TestEngineBackoffFollowsTheStepsAndRetryAfter(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)

	f.addEvent(t, models.EventTypeMemberJoined, 0)
	f.sink.fail = func(int) error { return errReceiverDown }

	steps := []time.Duration{
		30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute,
		15 * time.Minute, 30 * time.Minute, time.Hour, time.Hour,
	}

	var firstFailure time.Time

	for i, step := range steps {
		must.NoError(f.engine.Run(t.Context(), f.stream.UID))

		stream := f.reload(t)
		must.Equal(i+1, stream.ConsecutiveFailures)
		must.WithinDuration(f.clock.now.Add(step), stream.NextAttemptAt, time.Millisecond, "failure %d", i+1)

		if i == 0 {
			firstFailure = *stream.FailingSince
		}

		must.True(firstFailure.Equal(*stream.FailingSince), "failing_since is the first failure of the run")
		f.clock.now = f.clock.now.Add(step)
	}

	// A Retry-After longer than the step replaces it, and the status is kept.
	f.sink.fail = func(int) error {
		return jobdef.ClassifyHTTPStatus(http.StatusTooManyRequests, 3*time.Hour, errReceiverDown)
	}
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))

	stream := f.reload(t)
	must.WithinDuration(f.clock.now.Add(3*time.Hour), stream.NextAttemptAt, time.Millisecond)
	must.Equal(http.StatusTooManyRequests, *stream.LastErrorStatus)
}

func TestEngineSettleWindowHoldsBackAYoungRow(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)

	old := f.addEvent(t, models.EventTypeMemberJoined, time.Minute)
	young := f.addEvent(t, models.EventTypeMemberJoined, 2*time.Minute)
	f.clock.now = young.CreatedAt.Add(2 * time.Second)

	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Equal([]string{old.UID}, gotUIDs(f.sink))

	f.clock.now = young.CreatedAt.Add(6 * time.Second)
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Equal([]string{old.UID, young.UID}, gotUIDs(f.sink))
}

func TestEngineLeaseLetsOnlyOneJobDeliver(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)

	f.addEvent(t, models.EventTypeMemberJoined, 0)

	won, err := f.db.ClaimAuditStreamLease(t.Context(), f.stream.UID, "other-replica",
		f.clock.now.Add(time.Minute), f.clock.now)
	must.NoError(err)
	must.True(won)

	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Zero(f.sink.calls, "the lease is held elsewhere")

	// Once it expires, this job takes it.
	f.clock.now = f.clock.now.Add(2 * time.Minute)
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Equal(1, f.sink.calls)
}

func TestEngineRunBudgets(t *testing.T) {
	t.Parallel()

	t.Run("events", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"member"})
		f.sink.batch = 50
		f.engine.MaxEvents = 7
		f.engine.PageSize = 3

		for i := range 10 {
			f.addEvent(t, models.EventTypeMemberJoined, time.Duration(i)*time.Millisecond)
		}

		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
		require.Len(t, f.sink.got, 7)
		require.WithinDuration(t, f.clock.now, f.reload(t).NextAttemptAt, time.Millisecond,
			"events remain: the next sweep continues")
	})

	t.Run("defaults", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"member"})
		f.sink.batch = 1000

		for i := range auditstream.MaxEventsPerRun + 20 {
			f.addEvent(t, models.EventTypeMemberJoined, time.Duration(i)*time.Millisecond)
		}

		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
		require.Len(t, f.sink.got, auditstream.MaxEventsPerRun)
	})

	t.Run("duration", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"member"})
		f.engine.PageSize = 2
		f.sink.batch = 2
		f.sink.onCall = func() { f.clock.now = f.clock.now.Add(20 * time.Second) }

		for i := range 10 {
			f.addEvent(t, models.EventTypeMemberJoined, time.Duration(i)*time.Millisecond)
		}

		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
		require.Len(t, f.sink.got, 6, "three pages fit in 45 s at 20 s each")
	})
}

// TestEngineNoGap is the positive control of at-least-once: whatever the
// receiver refuses is retried, and it ends with every uid, in order.
func TestEngineNoGap(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)

	want := make([]string, 0, 1000)
	for i := range 1000 {
		want = append(want, f.addEvent(t, models.EventTypeMemberJoined, time.Duration(i)*time.Millisecond).UID)
	}

	f.sink.fail = func(call int) error {
		if call%3 == 0 {
			return errReceiverDown
		}

		return nil
	}

	for range 2000 {
		if stream := f.reload(t); stream.CursorUID == want[len(want)-1] {
			break
		}

		must.NoError(f.engine.Run(t.Context(), f.stream.UID))
		f.clock.now = f.clock.now.Add(time.Hour)
	}

	must.Equal(want, gotUIDs(f.sink), "every event, once each, in order")
}

func TestEngineCategories(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)

	member := f.addEvent(t, models.EventTypeMemberJoined, 0)
	f.addEvent(t, models.EventTypeCheckCreated, time.Second)
	f.addEvent(t, models.EventTypeOrgActivationSignupCompleted, 2*time.Second)

	own := models.NewEvent(f.org.UID, models.EventTypeIntegrationAuditStreamUpdated, models.ActorTypeSystem)
	own.CreatedAt = f.base.Add(3 * time.Second)
	own.Payload["target_uid"] = f.conn.UID
	must.NoError(f.db.CreateEvent(t.Context(), own))

	other := models.NewEvent(f.org.UID, models.EventTypeIntegrationUpdated, models.ActorTypeSystem)
	other.CreatedAt = f.base.Add(4 * time.Second)
	other.Payload["target_uid"] = "another-integration"
	must.NoError(f.db.CreateEvent(t.Context(), other))

	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Equal([]string{member.UID, own.UID}, gotUIDs(f.sink),
		"the selection, plus the events about the stream itself")

	// Selecting everything still never streams the activation milestones or
	// the AI usage rows.
	g := newFixture(t, models.EventCategories())
	g.addEvent(t, models.EventTypeOrgActivationSignupCompleted, 0)
	g.addEvent(t, models.EventTypeAIUsage, time.Second)
	settings := g.addEvent(t, models.EventTypeOrgSettingsUpdated, 2*time.Second)

	must.NoError(g.engine.Run(t.Context(), g.stream.UID))
	must.Equal([]string{settings.UID}, gotUIDs(g.sink))
}

func TestEngineFoldFollowUps(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"auth"})
	must := require.New(t)
	ctx := t.Context()

	failed := models.NewEvent(f.org.UID, models.EventTypeAuthLoginFailed, models.ActorTypeSystem)
	failed.CreatedAt = f.base
	failed.Payload = models.JSONMap{"email": "bob@acme.com", "count": 1}
	must.NoError(f.db.CreateEvent(ctx, failed))

	f.clock.now = f.base.Add(time.Minute)
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.sink.got, 1)
	must.Equal(1, f.reload(t).FoldState[failed.UID].Count)

	// Nothing grew: no follow-up.
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.sink.got, 1)

	must.NoError(f.db.UpdateEventPayload(ctx, failed.UID, models.JSONMap{"email": "bob@acme.com", "count": 5}))

	later := f.addEvent(t, models.EventTypeAuthLogout, 30*time.Second)

	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.sink.got, 3)
	must.Equal(failed.UID, f.sink.got[1].UID, "the follow-up goes before new events")
	must.Equal(failed.UID+".5", f.sink.got[1].ID())
	must.InDelta(5, f.sink.got[1].Payload["count"], 0)
	must.Equal(later.UID, f.sink.got[2].UID)
	must.Equal(5, f.reload(t).FoldState[failed.UID].Count)

	// Once the window (10 min) + 1 min is past, the entry is dropped and a
	// later fold is not followed up.
	f.clock.now = f.base.Add(12 * time.Minute)
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Empty(f.reload(t).FoldState)

	must.NoError(f.db.UpdateEventPayload(ctx, failed.UID, models.JSONMap{"email": "bob@acme.com", "count": 9}))
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Len(f.sink.got, 3)
}

func TestEngineLastWord(t *testing.T) {
	t.Parallel()

	cases := []struct {
		reason  string
		prepare func(t *testing.T, f *fixture)
		check   func(t *testing.T, f *fixture)
	}{
		{
			reason: models.AuditStreamStopDisabled,
			check: func(t *testing.T, f *fixture) {
				t.Helper()
				stream := f.reload(t)
				require.False(t, stream.Enabled)
				require.Nil(t, stream.StopAfterAt)
			},
		},
		{
			reason: models.AuditStreamStopIntegrationDisabled,
			prepare: func(t *testing.T, f *fixture) {
				t.Helper()
				disabled := false
				require.NoError(t, f.db.UpdateChannel(t.Context(), f.conn.UID, &models.IntegrationUpdate{Enabled: &disabled}))
			},
			check: func(t *testing.T, f *fixture) {
				t.Helper()
				stream := f.reload(t)
				require.True(t, stream.Enabled, "paused, not stopped")
				require.Nil(t, stream.StopAfterAt)
			},
		},
		{
			reason: models.AuditStreamStopIntegrationDeleted,
			prepare: func(t *testing.T, f *fixture) {
				t.Helper()
				require.NoError(t, f.db.DeleteChannel(t.Context(), f.conn.UID))
			},
			check: func(t *testing.T, f *fixture) {
				t.Helper()
				require.Nil(t, f.reload(t), "the stream row is removed")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.reason, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, []string{"member"})
			must := require.New(t)

			before := f.addEvent(t, models.EventTypeMemberJoined, time.Second)
			word := f.addEvent(t, models.EventTypeMemberRemoved, 2*time.Second)
			f.addEvent(t, models.EventTypeMemberJoined, 3*time.Second) // after the last word

			if tc.prepare != nil {
				tc.prepare(t, f)
			}

			must.NoError(f.db.UpdateAuditStreamConfig(t.Context(), f.stream.UID, &models.AuditStreamConfigUpdate{
				SetStop: true, StopAfterAt: word.CreatedAt, StopReason: tc.reason,
			}))

			must.NoError(f.engine.Run(t.Context(), f.stream.UID))
			must.Equal([]string{before.UID, word.UID}, gotUIDs(f.sink), "up to and including the last word")
			tc.check(t, f)
		})
	}
}

func TestEngineLastWordGivesUpAfterAnHour(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)

	word := f.addEvent(t, models.EventTypeMemberRemoved, time.Second)
	must.NoError(f.db.UpdateAuditStreamConfig(t.Context(), f.stream.UID, &models.AuditStreamConfigUpdate{
		SetStop: true, StopAfterAt: word.CreatedAt, StopReason: models.AuditStreamStopDisabled,
	}))

	f.sink.fail = func(int) error { return errReceiverDown }
	f.clock.now = word.CreatedAt.Add(30 * time.Minute)
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.True(f.reload(t).Enabled, "still trying within the hour")

	f.clock.now = word.CreatedAt.Add(61 * time.Minute)
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))

	stream := f.reload(t)
	must.False(stream.Enabled, "the change is applied anyway")
	must.Empty(f.sink.got)
}

func TestEnginePausedWhileTheIntegrationIsDisabled(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)
	ctx := t.Context()

	evt := f.addEvent(t, models.EventTypeMemberJoined, time.Second)

	disabled, enabled := false, true
	must.NoError(f.db.UpdateChannel(ctx, f.conn.UID, &models.IntegrationUpdate{Enabled: &disabled}))
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Empty(f.sink.got)

	n, err := auditstream.Sweep(ctx, f.db, f.engine.Config, f.clock.now, func(context.Context, string) error {
		return nil
	})
	must.NoError(err)
	must.Zero(n, "a paused stream is not enqueued")

	must.NoError(f.db.UpdateChannel(ctx, f.conn.UID, &models.IntegrationUpdate{Enabled: &enabled}))
	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.Equal([]string{evt.UID}, gotUIDs(f.sink), "resumes with the backlog")
}

func TestEngineRetentionSkipsOnce(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)
	ctx := t.Context()

	f.engine.RetentionDays = 1
	f.engine.Now = time.Now
	stale := time.Now().Add(-72 * time.Hour).UTC()
	must.NoError(f.db.UpdateAuditStreamConfig(ctx, f.stream.UID, &models.AuditStreamConfigUpdate{
		Restart: true, CursorAt: stale,
	}))

	must.NoError(f.engine.Run(ctx, f.stream.UID))
	must.NoError(f.engine.Run(ctx, f.stream.UID))

	skipped, err := f.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: f.org.UID,
		EventTypes:      []models.EventType{models.EventTypeIntegrationAuditStreamSkipped},
	})
	must.NoError(err)
	must.Len(skipped, 1)
	must.Equal("retention", skipped[0].Payload["reason"])
	must.True(f.reload(t).CursorAt.After(stale.Add(24 * time.Hour)))
}

// An organization that raised its audit retention (spec 2026-12-16-32) keeps
// the events the server window would have deleted: its stream must not report
// a gap for them. The server-window run is the positive control.
func TestEngineRetentionFollowsTheOrganization(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		orgDays func(context.Context, string) int
		skipped int
	}{
		{name: "server window", orgDays: nil, skipped: 1},
		{name: "organization keeps 730 days", orgDays: func(context.Context, string) int { return 730 }, skipped: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, []string{"member"})
			must := require.New(t)
			ctx := t.Context()

			f.engine.RetentionDays = 365
			f.engine.OrgRetentionDays = tc.orgDays
			f.engine.Now = time.Now
			stale := time.Now().AddDate(0, 0, -400).UTC()
			must.NoError(f.db.UpdateAuditStreamConfig(ctx, f.stream.UID, &models.AuditStreamConfigUpdate{
				Restart: true, CursorAt: stale,
			}))

			must.NoError(f.engine.Run(ctx, f.stream.UID))

			skipped, err := f.db.ListEvents(ctx, &models.ListEventsFilter{
				OrganizationUID: f.org.UID,
				EventTypes:      []models.EventType{models.EventTypeIntegrationAuditStreamSkipped},
			})
			must.NoError(err)
			must.Len(skipped, tc.skipped)
		})
	}
}

func TestSweepEnqueuesOnlyStreamsWithWork(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	must := require.New(t)
	ctx := t.Context()

	var enqueued []string
	enqueue := func(_ context.Context, uid string) error {
		enqueued = append(enqueued, uid)

		return nil
	}

	n, err := auditstream.Sweep(ctx, f.db, f.engine.Config, f.clock.now, enqueue)
	must.NoError(err)
	must.Zero(n, "an idle stream costs no job")

	f.addEvent(t, models.EventTypeMemberJoined, time.Second)

	n, err = auditstream.Sweep(ctx, f.db, f.engine.Config, f.clock.now, enqueue)
	must.NoError(err)
	must.Equal(1, n)
	must.Equal([]string{f.stream.UID}, enqueued)

	_, err = auditstream.Sweep(ctx, f.db, f.engine.Config, f.clock.now, func(context.Context, string) error {
		return errReceiverDown
	})
	must.Error(err)
}

func TestBackoffStep(t *testing.T) {
	t.Parallel()

	require.Equal(t, 30*time.Second, auditstream.BackoffStep(0))
	require.Equal(t, time.Hour, auditstream.BackoffStep(40))
}

func TestCapError(t *testing.T) {
	t.Parallel()

	long := fmt.Sprintf("%01200d", 0)
	require.Len(t, auditstream.CapError(long), auditstream.MaxErrorLength)
	require.Equal(t, "short", auditstream.CapError("short"))
}

func TestEngineEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("sealed settings without a key fail the attempt", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"member"})
		f.addEvent(t, models.EventTypeMemberJoined, 0)

		sealed := `{"v":1,"alg":"aes-256-gcm","ct":"x"}`
		require.NoError(t, f.db.UpdateChannel(t.Context(), f.conn.UID, &models.IntegrationUpdate{SettingsPrivate: &sealed}))
		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))

		stream := f.reload(t)
		require.Equal(t, 1, stream.ConsecutiveFailures)
		require.Nil(t, stream.LastErrorEventUID, "nothing was sent")
		require.Empty(t, f.sink.got)
	})

	t.Run("a type without a sink sends nothing", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"member"})
		f.addEvent(t, models.EventTypeMemberJoined, 0)
		f.engine.Sinks = func(models.ConnectionType) (auditstream.Sink, bool) { return nil, false }

		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
		require.Zero(t, f.reload(t).ConsecutiveFailures)
	})

	t.Run("a disabled or unknown stream is a no-op", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"member"})
		f.addEvent(t, models.EventTypeMemberJoined, 0)

		require.NoError(t, f.engine.Run(t.Context(), "00000000-0000-0000-0000-000000000000"))

		off := false
		require.NoError(t, f.db.UpdateAuditStreamConfig(t.Context(), f.stream.UID,
			&models.AuditStreamConfigUpdate{Enabled: &off}))
		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
		require.Empty(t, f.sink.got)
	})

	t.Run("a deleted integration outside a stop removes the stream", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"member"})
		require.NoError(t, f.db.DeleteChannel(t.Context(), f.conn.UID))
		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
		require.Nil(t, f.reload(t))
	})

	t.Run("a failed sign-in without a count folds from one", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, []string{"auth"})
		evt := f.addEvent(t, models.EventTypeAuthLoginFailed, 0)

		require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
		require.Equal(t, 1, f.reload(t).FoldState[evt.UID].Count)
	})
}
