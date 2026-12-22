package auditstream_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
)

var errInjected = errors.New("injected")

// mailJobs records the email jobs a notifier queues.
type mailJobs struct {
	jobsvc.Service

	mu   sync.Mutex
	fail bool
	jobs []mailJob
}

type mailJob struct {
	To           []string       `json:"to"`
	Template     string         `json:"template"`
	TemplateData map[string]any `json:"templateData"`
	Locale       string         `json:"locale"`
}

func (m *mailJobs) CreateJob(
	_ context.Context, _, _ string, config json.RawMessage, _ *jobsvc.JobOptions,
) (*models.Job, error) {
	if m.fail {
		return nil, errInjected
	}

	var job mailJob
	if err := json.Unmarshal(config, &job); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.jobs = append(m.jobs, job)

	return &models.Job{UID: "job"}, nil
}

func (m *mailJobs) byTemplate(template string) []mailJob {
	m.mu.Lock()
	defer m.mu.Unlock()

	var out []mailJob

	for _, job := range m.jobs {
		if job.Template == template {
			out = append(out, job)
		}
	}

	return out
}

// noticeFixture is a stream fixture with an owner, an admin and a plain
// member, and a notifier wired into the engine.
type noticeFixture struct {
	*fixture

	jobs     *mailJobs
	notifier *auditstream.Notifier
}

func newNoticeFixture(t *testing.T) *noticeFixture {
	t.Helper()

	f := newFixture(t, []string{"member"})
	ctx := t.Context()

	for address, role := range map[string]models.MemberRole{
		"owner@acme.com":  models.MemberRoleOwner,
		"admin@acme.com":  models.MemberRoleAdmin,
		defaults.Email:    models.MemberRoleAdmin, // gets no job (issue #1726)
		"member@acme.com": models.MemberRoleUser,
	} {
		user := models.NewUser(address)
		if role == models.MemberRoleAdmin {
			user.Preferences = &models.UserPreferences{Locale: "fr", Timezone: "Europe/Paris"}
		}

		require.NoError(t, f.db.CreateUser(ctx, user))
		require.NoError(t, f.db.CreateOrganizationMember(ctx, models.NewOrganizationMember(f.org.UID, user.UID, role)))
	}

	jobs := &mailJobs{}
	notifier := &auditstream.Notifier{
		DB: f.db, Jobs: jobs, Config: f.engine.Config, BaseURL: "https://sp.acme.com",
		RetentionDays: func(context.Context, string) int { return 90 },
	}
	f.engine.Notifier = notifier

	return &noticeFixture{fixture: f, jobs: jobs, notifier: notifier}
}

// failOnce makes the stream fail once at the fixture's clock: failing_since
// is then that instant.
func (f *noticeFixture) failOnce(t *testing.T) time.Time {
	t.Helper()

	f.sink.fail = func(int) error { return errReceiverDown }
	require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))

	stream := f.reload(t)
	require.NotNil(t, stream.FailingSince)

	return *stream.FailingSince
}

func (f *noticeFixture) recover(t *testing.T) {
	t.Helper()

	f.sink.fail = nil
	require.NoError(t, f.engine.Run(t.Context(), f.stream.UID))
}

func (f *noticeFixture) notices(t *testing.T, at time.Time) int {
	t.Helper()

	sent, err := f.notifier.Notices(t.Context(), at)
	require.NoError(t, err)

	return sent
}

func (f *noticeFixture) events(t *testing.T, eventType models.EventType) []*models.Event {
	t.Helper()

	rows, err := f.db.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: f.org.UID, EventTypes: []models.EventType{eventType}, Ascending: true,
	})
	require.NoError(t, err)

	return rows
}

func TestNoticeScheduleFirstNoticeRemindersAndRecovery(t *testing.T) {
	t.Parallel()

	f := newNoticeFixture(t)
	must := require.New(t)

	f.addEvent(t, models.EventTypeMemberJoined, time.Second)
	since := f.failOnce(t)

	must.Zero(f.notices(t, since.Add(59*time.Minute)), "59 min is not an hour")
	must.Empty(f.events(t, models.EventTypeIntegrationAuditStreamFailing))
	must.Empty(f.jobs.jobs)

	first := since.Add(time.Hour)
	must.Equal(1, f.notices(t, first))

	failing := f.events(t, models.EventTypeIntegrationAuditStreamFailing)
	must.Len(failing, 1)
	must.Equal(models.ActorTypeSystem, failing[0].ActorType)
	must.Equal(f.conn.UID, failing[0].Payload["target_uid"])
	must.InDelta(0, failing[0].Payload["reminder"], 0)
	must.InDelta(1, failing[0].Payload["consecutive_failures"], 0)
	must.InDelta(1, failing[0].Payload["pending_count"], 0)
	must.Equal("webhook", failing[0].Payload["integration_type"])
	must.Equal(errReceiverDown.Error(), failing[0].Payload["last_error"])

	mails := f.jobs.byTemplate(email.TemplateAuditStreamFailing)
	must.Len(mails, 2, "one mail per owner and admin, none for a plain member")

	recipients := map[string]mailJob{}
	for _, job := range mails {
		recipients[job.To[0]] = job
	}

	must.Contains(recipients, "owner@acme.com")
	must.Equal("fr", recipients["admin@acme.com"].Locale)
	must.Equal("https://sp.acme.com/d/orgs/stream-org/integrations/"+f.conn.UID,
		recipients["owner@acme.com"].TemplateData["IntegrationURL"])
	must.Equal("https://siem.acme.com/hook", recipients["owner@acme.com"].TemplateData["ReceiverURL"])
	must.InDelta(90, recipients["owner@acme.com"].TemplateData["RetentionDays"], 0)

	stream := f.reload(t)
	must.Equal(1, stream.NoticeCount)
	must.NotNil(stream.FirstNoticeAt)

	must.Zero(f.notices(t, first.Add(time.Minute)), "nothing more until 24 h")
	must.Zero(f.notices(t, first.Add(23*time.Hour)))
	must.Equal(1, f.notices(t, first.Add(24*time.Hour)), "the reminder at 24 h")
	must.Zero(f.notices(t, first.Add(7*24*time.Hour)))
	must.Equal(1, f.notices(t, first.Add(8*24*time.Hour)), "the reminder at 8 days")
	must.Zero(f.notices(t, first.Add(8*24*time.Hour+time.Hour)))

	failing = f.events(t, models.EventTypeIntegrationAuditStreamFailing)
	must.Len(failing, 3)
	must.InDelta(1, failing[1].Payload["reminder"], 0)
	must.InDelta(2, failing[2].Payload["reminder"], 0)
	must.Len(f.jobs.byTemplate(email.TemplateAuditStreamFailing), 6)

	// Recovery: one notice, the columns cleared.
	recoveredAt := first.Add(9 * 24 * time.Hour)
	f.clock.now = recoveredAt
	f.recover(t)

	recovered := f.events(t, models.EventTypeIntegrationAuditStreamRecovered)
	must.Len(recovered, 1)
	must.InDelta(recoveredAt.Sub(since).Seconds(), recovered[0].Payload["outage_seconds"], 1)
	must.Equal(since.UTC().Format(time.RFC3339Nano), recovered[0].Payload["failing_since"])

	recoveryMails := f.jobs.byTemplate(email.TemplateAuditStreamRecovered)
	must.Len(recoveryMails, 2)
	must.Equal(false, recoveryMails[0].TemplateData["LostToRetention"])

	stream = f.reload(t)
	must.Nil(stream.FirstNoticeAt)
	must.Nil(stream.LastNoticeAt)
	must.Zero(stream.NoticeCount)

	// A later success sends nothing more.
	f.addEvent(t, models.EventTypeMemberJoined, 2*time.Second)
	f.recover(t)
	must.Len(f.events(t, models.EventTypeIntegrationAuditStreamRecovered), 1)
	must.Len(f.jobs.byTemplate(email.TemplateAuditStreamRecovered), 2)

	// The stream delivers its own failing and recovered events, though its
	// only category is member.
	f.clock.now = time.Now().Add(time.Minute)
	f.recover(t)

	delivered := map[string]int{}
	for _, evt := range f.sink.got {
		delivered[evt.EventType]++
	}

	must.Equal(3, delivered[string(models.EventTypeIntegrationAuditStreamFailing)])
	must.Equal(1, delivered[string(models.EventTypeIntegrationAuditStreamRecovered)])
}

func TestNoticeRecoveryBeforeAnHourSendsNothing(t *testing.T) {
	t.Parallel()

	f := newNoticeFixture(t)
	must := require.New(t)

	f.addEvent(t, models.EventTypeMemberJoined, time.Second)
	since := f.failOnce(t)

	f.clock.now = since.Add(30 * time.Minute)
	f.recover(t)
	must.Zero(f.notices(t, since.Add(2*time.Hour)), "a stream that recovered is not failing")
	must.Empty(f.events(t, models.EventTypeIntegrationAuditStreamRecovered))
	must.Empty(f.jobs.jobs)

	// Positive control: the same stream failing for an hour is told.
	f.addEvent(t, models.EventTypeMemberJoined, 2*time.Second)

	f.clock.now = since.Add(3 * time.Hour)
	again := f.failOnce(t)
	must.Equal(1, f.notices(t, again.Add(time.Hour)))
}

func TestNoticeRacingSweepsSendOnce(t *testing.T) {
	t.Parallel()

	f := newNoticeFixture(t)
	must := require.New(t)
	ctx := t.Context()

	f.addEvent(t, models.EventTypeMemberJoined, time.Second)
	since := f.failOnce(t)

	// Two replicas read the same stream: only the first claim wins.
	won, err := f.db.ClaimAuditStreamNotice(ctx, f.stream.UID, 0, since.Add(time.Hour))
	must.NoError(err)
	must.True(won)

	won, err = f.db.ClaimAuditStreamNotice(ctx, f.stream.UID, 0, since.Add(time.Hour))
	must.NoError(err)
	must.False(won)

	// Two sweeps at the reminder time, concurrently.
	at := since.Add(25 * time.Hour)

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		sent int
	)

	for range 2 {
		wg.Go(func() {
			n, sweepErr := f.notifier.Notices(ctx, at)
			if sweepErr != nil {
				return
			}

			mu.Lock()
			sent += n
			mu.Unlock()
		})
	}

	wg.Wait()
	must.Equal(1, sent)
}

func TestNoticePausedStoppingAndDisabledStreams(t *testing.T) {
	t.Parallel()

	t.Run("paused", func(t *testing.T) {
		t.Parallel()

		f := newNoticeFixture(t)
		f.addEvent(t, models.EventTypeMemberJoined, time.Second)
		since := f.failOnce(t)

		disabled := false
		require.NoError(t, f.db.UpdateChannel(t.Context(), f.conn.UID, &models.IntegrationUpdate{Enabled: &disabled}))
		require.Zero(t, f.notices(t, since.Add(2*time.Hour)))
		require.Empty(t, f.jobs.jobs)
	})

	t.Run("stopping", func(t *testing.T) {
		t.Parallel()

		f := newNoticeFixture(t)
		f.addEvent(t, models.EventTypeMemberJoined, time.Second)
		since := f.failOnce(t)

		require.NoError(t, f.db.UpdateAuditStreamConfig(t.Context(), f.stream.UID, &models.AuditStreamConfigUpdate{
			SetStop: true, StopAfterAt: since, StopReason: models.AuditStreamStopDisabled,
		}))
		require.Zero(t, f.notices(t, since.Add(2*time.Hour)))
		require.Empty(t, f.jobs.jobs)
	})

	t.Run("disabled after a notice", func(t *testing.T) {
		t.Parallel()

		f := newNoticeFixture(t)
		must := require.New(t)
		ctx := t.Context()

		f.addEvent(t, models.EventTypeMemberJoined, time.Second)
		since := f.failOnce(t)
		must.Equal(1, f.notices(t, since.Add(time.Hour)))

		disabled, enabled := false, true
		must.NoError(f.db.UpdateAuditStreamConfig(ctx, f.stream.UID, &models.AuditStreamConfigUpdate{Enabled: &disabled}))

		stream := f.reload(t)
		must.Nil(stream.FirstNoticeAt)
		must.Zero(stream.NoticeCount)

		must.NoError(f.db.UpdateAuditStreamConfig(ctx, f.stream.UID, &models.AuditStreamConfigUpdate{Enabled: &enabled}))
		f.recover(t)
		must.Empty(f.events(t, models.EventTypeIntegrationAuditStreamRecovered), "disabling sends no recovery")
		must.Empty(f.jobs.byTemplate(email.TemplateAuditStreamRecovered))
	})
}

func TestNoticeRecoveryReportsRetentionLoss(t *testing.T) {
	t.Parallel()

	f := newNoticeFixture(t)
	must := require.New(t)

	f.addEvent(t, models.EventTypeMemberJoined, time.Second)
	since := f.failOnce(t)
	must.Equal(1, f.notices(t, since.Add(time.Hour)))

	auditstream.RecordSkipped(t.Context(), f.db, f.conn, auditstream.SkipReasonRetention,
		f.base, f.base.Add(time.Minute), -1)

	f.clock.now = since.Add(2 * time.Hour)
	f.recover(t)

	mails := f.jobs.byTemplate(email.TemplateAuditStreamRecovered)
	must.Len(mails, 2)
	must.Equal(true, mails[0].TemplateData["LostToRetention"])
}

// faultyDB injects errors into the calls the notifier makes.
type faultyDB struct {
	db.Service

	failList, failClaim, failClear, failOrg, failMembers, failEvents bool
}

func (d *faultyDB) ListFailingAuditStreams(ctx context.Context, limit int) ([]*models.AuditStream, error) {
	if d.failList {
		return nil, errInjected
	}

	return d.Service.ListFailingAuditStreams(ctx, limit)
}

func (d *faultyDB) ClaimAuditStreamNotice(ctx context.Context, uid string, seen int, now time.Time) (bool, error) {
	if d.failClaim {
		return false, errInjected
	}

	return d.Service.ClaimAuditStreamNotice(ctx, uid, seen, now)
}

func (d *faultyDB) ClearAuditStreamNotice(ctx context.Context, uid string) (bool, error) {
	if d.failClear {
		return false, errInjected
	}

	return d.Service.ClearAuditStreamNotice(ctx, uid)
}

func (d *faultyDB) GetOrganization(ctx context.Context, uid string) (*models.Organization, error) {
	if d.failOrg {
		return nil, errInjected
	}

	return d.Service.GetOrganization(ctx, uid)
}

func (d *faultyDB) ListMembersByOrg(ctx context.Context, orgUID string) ([]*models.OrganizationMember, error) {
	if d.failMembers {
		return nil, errInjected
	}

	return d.Service.ListMembersByOrg(ctx, orgUID)
}

func (d *faultyDB) ListEvents(ctx context.Context, filter *models.ListEventsFilter) ([]*models.Event, error) {
	if d.failEvents {
		return nil, errInjected
	}

	return d.Service.ListEvents(ctx, filter)
}

func TestNoticeFailuresAreSwallowed(t *testing.T) {
	t.Parallel()

	f := newNoticeFixture(t)
	must := require.New(t)
	ctx := t.Context()

	f.addEvent(t, models.EventTypeMemberJoined, time.Second)
	since := f.failOnce(t)
	at := since.Add(time.Hour)

	faulty := &faultyDB{Service: f.db}
	notifier := &auditstream.Notifier{DB: faulty, Jobs: f.jobs, Config: f.engine.Config}

	faulty.failList = true
	_, err := notifier.Notices(ctx, at)
	must.Error(err)

	faulty.failList, faulty.failClaim = false, true
	sent, err := notifier.Notices(ctx, at)
	must.NoError(err)
	must.Zero(sent)

	// The org cannot be read: the event is recorded, no mail.
	faulty.failClaim, faulty.failOrg, faulty.failEvents = false, true, true
	sent, err = notifier.Notices(ctx, at)
	must.NoError(err)
	must.Equal(1, sent)
	must.Len(f.events(t, models.EventTypeIntegrationAuditStreamFailing), 1)
	must.Empty(f.jobs.jobs)

	// The members cannot be listed: no mail either.
	faulty.failOrg, faulty.failMembers = false, true
	must.Equal(1, mustNotices(t, notifier, at.Add(24*time.Hour)))
	must.Empty(f.jobs.jobs)

	// The job service refuses: logged, swallowed.
	faulty.failMembers = false
	f.jobs.fail = true
	must.Equal(1, mustNotices(t, notifier, at.Add(8*24*time.Hour)))
	f.jobs.fail = false

	// Clearing fails: no recovery notice.
	stream := f.reload(t)
	faulty.failClear = true
	notifier.Recovered(ctx, stream, f.conn, at.Add(9*24*time.Hour))
	must.Empty(f.events(t, models.EventTypeIntegrationAuditStreamRecovered))

	// Without failing_since the recovery counts from the first notice, and a
	// notifier without a job service records the event only.
	faulty.failClear = false
	stream.FailingSince = nil
	(&auditstream.Notifier{DB: faulty}).Recovered(ctx, stream, f.conn, at.Add(9*24*time.Hour))

	recovered := f.events(t, models.EventTypeIntegrationAuditStreamRecovered)
	must.Len(recovered, 1)
	must.Equal(stream.FirstNoticeAt.UTC().Format(time.RFC3339Nano), recovered[0].Payload["failing_since"])
	must.Empty(f.jobs.jobs)
}

func mustNotices(t *testing.T, notifier *auditstream.Notifier, at time.Time) int {
	t.Helper()

	sent, err := notifier.Notices(t.Context(), at)
	require.NoError(t, err)

	return sent
}

func TestRedactURL(t *testing.T) {
	t.Parallel()

	must := require.New(t)

	must.Equal("https://siem.acme.com/hook", auditstream.RedactURL("https://user:pw@siem.acme.com/hook?token=s3cret#frag"))
	must.Equal("siem.acme.com/hook", auditstream.RedactURL("user:pw@siem.acme.com/hook?token=s3cret"))
	must.Equal("%zz", auditstream.RedactURL("%zz?token=s3cret"))
}
