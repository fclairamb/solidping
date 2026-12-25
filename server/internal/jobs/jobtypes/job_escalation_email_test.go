package jobtypes

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/textproto"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

var (
	errRateLimited    = &textproto.Error{Code: 452, Msg: "4.4.5 Rate limit exceeded, try again later"}
	errTryLater       = &textproto.Error{Code: 451, Msg: "4.3.0 try again later"}
	errUnknownMailbox = &textproto.Error{Code: 550, Msg: "5.1.1 user unknown"}
	errJobTableDown   = errors.New("job table unavailable")
	errNoSuchHost     = errors.New("lookup smtp.acme.invalid: no such host")
)

// scriptedEmail answers each send with the next scripted error (nil = sent),
// repeating the last one once the script is exhausted.
type scriptedEmail struct {
	mu     sync.Mutex
	script []error
	msgs   []*email.Message
}

func (s *scriptedEmail) Send(_ context.Context, msg *email.Message) (*email.SendResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := len(s.msgs)
	s.msgs = append(s.msgs, msg)

	if len(s.script) == 0 {
		return &email.SendResult{Sent: true, MessageID: "mid"}, nil
	}

	if err := s.script[min(idx, len(s.script)-1)]; err != nil {
		return nil, err
	}

	return &email.SendResult{Sent: true, MessageID: "mid"}, nil
}

func (s *scriptedEmail) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.msgs)
}

type escEnv struct {
	*phoneTestEnv
	sender *scriptedEmail
	jobs   jobsvc.Service
}

func newEscEnv(t *testing.T, script ...error) *escEnv {
	t.Helper()

	env := setupPhoneEnv(t, false, "")
	sender := &scriptedEmail{script: script}
	jobs := jobsvc.NewService(env.db.DB(), env.db, notifier.NewLocalEventNotifier(), nil)
	env.jctx.Services.EmailSender = sender
	env.jctx.Services.Jobs = jobs
	env.jctx.Job = models.NewJob(&env.org.UID, string(jobdef.JobTypeEscalationStep))

	return &escEnv{phoneTestEnv: env, sender: sender, jobs: jobs}
}

// runStep seeds a one-step policy with the targets and runs that step.
func (e *escEnv) runStep(t *testing.T, targets ...*models.EscalationPolicyTarget) {
	t.Helper()

	ctx := t.Context()
	policy := models.NewEscalationPolicy(e.org.UID, "policy")
	require.NoError(t, e.db.CreateEscalationPolicy(ctx, policy))

	step := models.NewEscalationPolicyStep(policy.UID, 0, 0)

	for i, target := range targets {
		target.StepUID = step.UID
		target.Position = i
	}

	require.NoError(t, e.db.ReplaceEscalationPolicySteps(ctx, policy.UID,
		[]*models.EscalationPolicyStep{step}, map[int][]*models.EscalationPolicyTarget{0: targets}))

	steps, err := e.db.ListEscalationPolicySteps(ctx, policy.UID)
	require.NoError(t, err)

	run := &EscalationStepJobRun{config: EscalationStepJobConfig{IncidentUID: e.incident.UID, StepUID: steps[0].UID}}
	require.NoError(t, run.Run(ctx, e.jctx))
}

func (e *escEnv) user(t *testing.T, address string) *models.User {
	t.Helper()

	user := models.NewUser(address)
	require.NoError(t, e.db.CreateUser(t.Context(), user))

	return user
}

func (e *escEnv) admin(t *testing.T) *models.User {
	t.Helper()

	user := e.user(t, "admin@acme.com")
	require.NoError(t, e.db.CreateOrganizationMember(t.Context(),
		models.NewOrganizationMember(e.org.UID, user.UID, models.MemberRoleAdmin)))

	return user
}

// emailRouteTo gives user a confirmed, enabled email route.
func (e *escEnv) emailRouteTo(t *testing.T, user *models.User, address string) {
	t.Helper()

	now := time.Now()
	contact := models.NewUserContact(user.UID, e.org.UID, models.UserContactTypeEmail, address, "work")
	contact.VerifiedAt = &now
	require.NoError(t, e.db.UpsertUserContact(t.Context(), contact))

	route := models.NewUserNotificationRoute(user.UID, e.org.UID, contact.UID, 0)
	route.Enabled = true
	_, err := e.db.DB().NewInsert().Model(route).Exec(t.Context())
	require.NoError(t, err)
}

func userTargetOf(user *models.User) *models.EscalationPolicyTarget {
	return models.NewEscalationPolicyTarget("", models.EscalationTargetUser, &user.UID, 0)
}

func adminsTarget() *models.EscalationPolicyTarget {
	return models.NewEscalationPolicyTarget("", models.EscalationTargetAllAdmins, nil, 0)
}

func (e *escEnv) rows(t *testing.T) []*models.IncidentNotification {
	t.Helper()

	var rows []*models.IncidentNotification
	require.NoError(t, e.db.DB().NewSelect().Model(&rows).
		Where("incident_uid = ?", e.incident.UID).Scan(t.Context()))

	return rows
}

func (e *escEnv) retryJobs(t *testing.T) []*models.Job {
	t.Helper()

	var jobs []*models.Job
	require.NoError(t, e.db.DB().NewSelect().Model(&jobs).
		Where("type = ?", string(jobdef.JobTypeEscalationEmail)).
		Where("deleted_at IS NULL").
		OrderExpr("created_at ASC").Scan(t.Context()))

	return jobs
}

// runJob runs one escalation_email job row as the worker would.
func (e *escEnv) runJob(t *testing.T, job *models.Job) error {
	t.Helper()

	raw, err := json.Marshal(job.Config)
	require.NoError(t, err)

	run, err := (&EscalationEmailJobDefinition{}).CreateJobRun(raw)
	require.NoError(t, err)

	jctx := *e.jctx
	jctx.Job = job
	jctx.Logger = slog.Default()

	return run.Run(t.Context(), &jctx)
}

// queueOne pages one user through a temporary failure and returns the job.
func (e *escEnv) queueOne(t *testing.T) *models.Job {
	t.Helper()

	e.runStep(t, userTargetOf(e.user(t, "oncall@acme.com")))

	jobs := e.retryJobs(t)
	require.Len(t, jobs, 1)

	return jobs[0]
}

func TestEscalationEmail_TemporaryRefusalThenSuccess(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errRateLimited, nil)
	before := time.Now()

	job := e.queueOne(t)

	rows := e.rows(t)
	r.Len(rows, 1)
	r.Equal(models.IncidentNotificationStatusPending, rows[0].Status)
	r.Greater(job.ScheduledAt.Sub(before), 40*time.Second, "delayed by the email retry backoff")
	r.Equal(e.incident.UID, job.Config["incidentUid"])
	r.Equal(rows[0].UID, job.Config["notificationUid"])

	r.NoError(e.runJob(t, job))

	rows = e.rows(t)
	r.Len(rows, 1)
	r.Equal(models.IncidentNotificationStatusSent, rows[0].Status)
	r.Equal(2, e.sender.calls(), "one refused, one delivered")
	r.Equal(true, job.Output["sent"])

	// The job row holds neither the ack link nor the rendered body.
	raw, err := json.Marshal(job.Config)
	r.NoError(err)
	r.NotContains(string(raw), "ack?token=")
	r.NotContains(string(raw), "<html")
	r.NotContains(string(raw), "API health")
	r.Contains(e.sender.msgs[1].HTML, "ack?token=", "rebuilt at send time")
	r.Equal("incident."+e.incident.UID, e.sender.msgs[1].ThreadID)

	// A second run finds the row closed and sends nothing.
	r.NoError(e.runJob(t, job))
	r.Equal(2, e.sender.calls())
}

func TestEscalationEmail_SendDeferredIsQueued(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, email.ErrSendDeferred)

	job := e.queueOne(t)
	r.Equal(models.IncidentNotificationStatusPending, e.rows(t)[0].Status)

	// Deferred again inside the job: no retry consumed, row untouched.
	err := e.runJob(t, job)
	_, deferred := jobdef.DeferDelay(err)
	r.True(deferred)
	r.Equal(models.IncidentNotificationStatusPending, e.rows(t)[0].Status)
}

func TestEscalationEmail_UnknownMailboxFailsAndFallsBack(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errUnknownMailbox, nil)

	admin := e.admin(t)
	e.emailRouteTo(t, admin, "gone@acme.com")

	e.runStep(t, adminsTarget())

	r.Empty(e.retryJobs(t))
	r.Equal(2, e.sender.calls(), "the account address is still tried")
	r.Equal([]string{"admin@acme.com"}, e.sender.msgs[1].Recipients.To)

	statuses := map[string]int{}
	for _, row := range e.rows(t) {
		statuses[row.Status]++
	}

	r.Equal(map[string]int{models.IncidentNotificationStatusFailed: 1, models.IncidentNotificationStatusSent: 1}, statuses)
}

func TestEscalationEmail_QueuedRouteEmailHasNoFallback(t *testing.T) {
	t.Parallel()

	for name, target := range map[string]func(*testing.T, *escEnv) *models.EscalationPolicyTarget{
		"admin": func(t *testing.T, e *escEnv) *models.EscalationPolicyTarget {
			t.Helper()
			e.emailRouteTo(t, e.admin(t), "pager@acme.com")

			return adminsTarget()
		},
		"schedule": func(t *testing.T, e *escEnv) *models.EscalationPolicyTarget {
			t.Helper()

			user := e.user(t, "oncall@acme.com")
			e.emailRouteTo(t, user, "pager@acme.com")

			uid := "schedule-email-retry-route"
			registerOnCall(t, uid, user)

			return models.NewEscalationPolicyTarget("", models.EscalationTargetSchedule, &uid, 0)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			e := newEscEnv(t, errRateLimited)

			e.runStep(t, target(t, e))

			r.Equal(1, e.sender.calls(), "no second email to the account address")
			r.Len(e.retryJobs(t), 1)
			r.Len(e.rows(t), 1)
		})
	}
}

func TestEscalationEmail_RateLimitStopsFurtherSends(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errRateLimited)

	e.runStep(t, userTargetOf(e.user(t, "a@acme.com")), userTargetOf(e.user(t, "b@acme.com")))

	r.Equal(1, e.sender.calls(), "the relay is called once")
	r.Len(e.retryJobs(t), 2)

	rows := e.rows(t)
	r.Len(rows, 2)

	for _, row := range rows {
		r.Equal(models.IncidentNotificationStatusPending, row.Status)
	}
}

func TestEscalationEmail_OtherTemporaryErrorKeepsSending(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errTryLater, nil)

	e.runStep(t, userTargetOf(e.user(t, "a@acme.com")), userTargetOf(e.user(t, "b@acme.com")))

	r.Equal(2, e.sender.calls())
	r.Len(e.retryJobs(t), 1)
}

// createJobFails is a job service whose CreateJob always fails.
type createJobFails struct{ jobsvc.Service }

func (createJobFails) CreateJob(
	context.Context, string, string, json.RawMessage, *jobsvc.JobOptions,
) (*models.Job, error) {
	return nil, errJobTableDown
}

func TestEscalationEmail_CannotQueueFails(t *testing.T) {
	t.Parallel()

	for name, jobs := range map[string]func(*escEnv) jobsvc.Service{
		"no job service": func(*escEnv) jobsvc.Service { return nil },
		"create fails":   func(e *escEnv) jobsvc.Service { return createJobFails{e.jobs} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			e := newEscEnv(t, errRateLimited)
			e.jctx.Services.Jobs = jobs(e)

			e.runStep(t, userTargetOf(e.user(t, "a@acme.com")), userTargetOf(e.user(t, "b@acme.com")))

			r.Equal(1, e.sender.calls())
			r.Empty(e.retryJobs(t))

			rows := e.rows(t)
			r.Len(rows, 2)

			for _, row := range rows {
				r.Equal(models.IncidentNotificationStatusFailed, row.Status)
				r.NotNil(row.Error)
			}
		})
	}
}

func TestEscalationEmail_HandledIncidentDropsTheRetry(t *testing.T) {
	t.Parallel()

	handled := map[string]func(*models.IncidentUpdate){
		"acknowledged": func(u *models.IncidentUpdate) { now := time.Now(); u.AcknowledgedAt = &now },
		"resolved":     func(u *models.IncidentUpdate) { now := time.Now(); u.ResolvedAt = &now },
		"snoozed":      func(u *models.IncidentUpdate) { until := time.Now().Add(time.Hour); u.SnoozedUntil = &until },
	}

	for name, mutate := range handled {
		for _, swept := range []bool{true, false} {
			label := name + "/missed by the sweep"
			if swept {
				label = name + "/swept"
			}

			t.Run(label, func(t *testing.T) {
				t.Parallel()

				r := require.New(t)
				e := newEscEnv(t, errRateLimited, nil)
				job := e.queueOne(t)

				update := &models.IncidentUpdate{}
				mutate(update)
				r.NoError(e.db.UpdateIncident(t.Context(), e.incident.UID, update))

				if swept {
					_, err := e.jobs.CancelPendingForIncident(t.Context(), e.incident.UID, nil)
					r.NoError(err)
					r.Empty(e.retryJobs(t), "the pending job is removed")
				}

				r.NoError(e.runJob(t, job))
				r.Equal(1, e.sender.calls(), "nothing sent")
				r.Equal(models.IncidentNotificationStatusCanceled, e.rows(t)[0].Status)
				r.Equal(false, job.Output["sent"])
			})
		}
	}
}

// Paging suppressed on an open incident: the retry closes its own row only. A
// pending row backed by a notification job is still delivered and recorded.
func TestEscalationEmail_SuppressedPagingKeepsOtherPendingRows(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	e := newEscEnv(t, errRateLimited, nil)
	job := e.queueOne(t)
	ownUID := e.rows(t)[0].UID

	jobUID := "33333333-3333-4333-8333-333333333333"
	other := models.NewIncidentNotificationForJob(
		e.org.UID, e.incident.UID, "incident.created",
		models.IncidentNotificationSourceCheckConnection,
		"conn-1", jobUID, "webhook", nil, nil)
	// No integration row in this harness.
	other.ConnectionUID = nil
	r.NoError(e.db.CreateIncidentNotification(ctx, other))

	suppressed := true
	r.NoError(e.db.UpdateIncident(ctx, e.incident.UID, &models.IncidentUpdate{PagingSuppressed: &suppressed}))

	r.NoError(e.runJob(t, job))
	r.Equal(1, e.sender.calls(), "nothing sent")

	status := func(uid string) string {
		row, err := e.db.GetIncidentNotification(ctx, e.org.UID, e.incident.UID, uid)
		r.NoError(err)

		return row.Status
	}

	r.Equal(models.IncidentNotificationStatusCanceled, status(ownUID))
	r.Equal(models.IncidentNotificationStatusPending, status(other.UID))

	r.NoError(e.db.MarkIncidentNotificationSentByJob(ctx, jobUID, time.Now(), "msg-1", nil))
	r.Equal(models.IncidentNotificationStatusSent, status(other.UID))
}

// A snooze that ends before the retry is due: the sweep (bounded by the snooze
// end) leaves the later job, but closed its audit row, so nothing is sent.
func TestEscalationEmail_ShortSnoozeLeavesTheRowCancelled(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errRateLimited, nil)
	job := e.queueOne(t)

	until := time.Now().Add(time.Second)
	_, err := e.jobs.CancelPendingForIncident(t.Context(), e.incident.UID, &until)
	r.NoError(err)
	r.Len(e.retryJobs(t), 1, "the job is due after the snooze, the sweep keeps it")

	r.NoError(e.runJob(t, job))
	r.Equal(1, e.sender.calls())
	r.Equal(models.IncidentNotificationStatusCanceled, e.rows(t)[0].Status)

	// The snooze is over: a later step of the policy still pages.
	ended := time.Now().Add(-time.Second)
	r.NoError(e.db.UpdateIncident(t.Context(), e.incident.UID, &models.IncidentUpdate{SnoozedUntil: &ended}))
	e.runStep(t, userTargetOf(e.user(t, "next@acme.com")))
	r.Equal(2, e.sender.calls())
}

// Every attempt fails (a transient reply, or a misconfigured relay): the row
// stays pending until the last one, then fails with the error, and the retries
// stop.
func TestEscalationEmail_EveryAttemptFails(t *testing.T) {
	t.Parallel()

	for name, failure := range map[string]error{
		"452":          errRateLimited,
		"no such host": &net.OpError{Op: "dial", Err: errNoSuchHost},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx := t.Context()
			e := newEscEnv(t, failure)
			job := e.queueOne(t)

			for attempt := 0; ; attempt++ {
				r.LessOrEqual(attempt, jobsvc.EmailRetryPolicy.MaxRetries, "too many attempts")

				_, err := e.db.DB().NewUpdate().Model(job).
					Set("status = ?", models.JobStatusRunning).Where("uid = ?", job.UID).Exec(ctx)
				r.NoError(err)
				job.Status = models.JobStatusRunning

				runErr := e.runJob(t, job)
				r.True(jobdef.IsRetryable(runErr), "%v", runErr)

				if job.RetryCount >= jobsvc.EmailRetryPolicy.MaxRetries {
					break
				}

				r.Equal(models.IncidentNotificationStatusPending, e.rows(t)[0].Status)

				clone, err := e.jobs.RetryJob(ctx, job, 0)
				r.NoError(err)
				job = clone
			}

			r.Equal(jobsvc.EmailRetryPolicy.MaxRetries, job.RetryCount)

			row := e.rows(t)[0]
			r.Equal(models.IncidentNotificationStatusFailed, row.Status)
			r.NotNil(row.Error)
			r.Contains(*row.Error, failure.Error())
		})
	}
}

func TestEscalationEmail_PermanentFailuresInTheJob(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*testing.T, *escEnv){
		"refused mailbox": func(_ *testing.T, e *escEnv) {
			e.sender.script = []error{errRateLimited, errUnknownMailbox}
		},
		"no sender": func(_ *testing.T, e *escEnv) { e.jctx.Services.EmailSender = nil },
		"deleted incident": func(t *testing.T, e *escEnv) {
			t.Helper()
			_, err := e.db.DB().NewUpdate().Model((*models.Incident)(nil)).
				Set("deleted_at = ?", time.Now()).Where("uid = ?", e.incident.UID).Exec(t.Context())
			require.NoError(t, err)
		},
	}

	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			e := newEscEnv(t, errRateLimited)
			job := e.queueOne(t)
			arrange(t, e)

			err := e.runJob(t, job)
			r.True(jobdef.IsPermanent(err), "%v", err)
			r.Equal(models.IncidentNotificationStatusFailed, e.rows(t)[0].Status)
		})
	}
}

func TestEscalationEmail_MissingAuditRowSendsNothing(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errRateLimited)
	job := e.queueOne(t)
	job.Config["notificationUid"] = "gone"

	r.NoError(e.runJob(t, job))
	r.Equal(1, e.sender.calls())
}

func TestEscalationEmail_DatabaseErrorIsRetried(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errRateLimited)
	job := e.queueOne(t)

	_, err := e.db.DB().ExecContext(t.Context(), "ALTER TABLE incident_notifications RENAME TO gone")
	r.NoError(err)
	r.True(jobdef.IsRetryable(e.runJob(t, job)))

	_, err = e.db.DB().ExecContext(t.Context(), "ALTER TABLE incidents RENAME TO gone_too")
	r.NoError(err)
	r.True(jobdef.IsRetryable(e.runJob(t, job)))
}

func TestEscalationEmailJobConfigValidation(t *testing.T) {
	t.Parallel()

	full := map[string]string{
		"organizationUid": "o", "incidentUid": "i", "notificationUid": "n", "address": "a@acme.com",
	}
	def := &EscalationEmailJobDefinition{}
	require.Equal(t, jobdef.JobTypeEscalationEmail, def.Type())

	_, err := def.CreateJobRun(json.RawMessage("{"))
	require.Error(t, err)

	for missing := range full {
		cfg := map[string]string{}

		for k, v := range full {
			if k != missing {
				cfg[k] = v
			}
		}

		raw, err := json.Marshal(cfg)
		require.NoError(t, err)

		_, err = def.CreateJobRun(raw)
		require.Error(t, err, missing)
	}
}

func TestEscalationEmailJobRegistration(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	def, ok := GetJobDefinition(jobdef.JobTypeEscalationEmail)
	r.True(ok)
	r.Equal(jobdef.JobTypeEscalationEmail, def.Type())
	r.False(jobdef.IsPubliclyCreatable(jobdef.JobTypeEscalationEmail))

	job := models.NewJob(nil, string(jobdef.JobTypeEscalationEmail))
	r.Equal(jobsvc.EmailRetryPolicy, jobsvc.RetryPolicyForJob(job))
}

func escSkipReasons(rows []*models.IncidentNotification) []string {
	var reasons []string

	for _, row := range rows {
		if row.SkipReason != nil {
			reasons = append(reasons, *row.SkipReason)
		}
	}

	return reasons
}

func TestAllAdmins_EverySendRefusedPermanently(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t, errUnknownMailbox)
	e.admin(t)

	e.runStep(t, adminsTarget())

	rows := e.rows(t)
	r.Len(rows, 1)
	r.Equal(models.IncidentNotificationStatusFailed, rows[0].Status)
	r.Empty(escSkipReasons(rows))
}

func TestAllAdmins_NoUsableChannel(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t)
	admin := e.admin(t)
	// The only route is a phone with no provider: nothing is ever attempted,
	// and there is no account address to fall back to.
	disabledPhoneRoute(t, e.phoneTestEnv, admin)
	_, err := e.db.DB().NewUpdate().Model((*models.User)(nil)).
		Set("email = ?", "").Where("uid = ?", admin.UID).Exec(t.Context())
	r.NoError(err)

	e.runStep(t, adminsTarget())

	r.Equal(0, e.sender.calls())
	r.Equal([]string{"admins_unreachable"}, escSkipReasons(e.rows(t)))
}

func TestAllAdmins_NoAdmin(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t)

	e.runStep(t, adminsTarget())

	r.Equal([]string{"no_admins"}, escSkipReasons(e.rows(t)))
}

// auditWritesFail is a database whose audit status writes fail.
type auditWritesFail struct{ db.Service }

func (auditWritesFail) MarkIncidentNotificationSentByUID(context.Context, string, time.Time, string) error {
	return errJobTableDown
}

func (auditWritesFail) MarkIncidentNotificationFailedByUID(context.Context, string, time.Time, string) error {
	return errJobTableDown
}

func (auditWritesFail) CancelIncidentNotificationByUID(context.Context, string, time.Time) error {
	return errJobTableDown
}

func TestEscalationEmail_AuditWriteErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// Sent but not recorded: the job still succeeds, the mail is gone.
	sent := newEscEnv(t, errRateLimited, nil)
	job := sent.queueOne(t)
	sent.jctx.DBService = auditWritesFail{sent.db}
	r.NoError(sent.runJob(t, job))

	refused := newEscEnv(t, errRateLimited, errUnknownMailbox)
	job = refused.queueOne(t)
	refused.jctx.DBService = auditWritesFail{refused.db}
	r.True(jobdef.IsPermanent(refused.runJob(t, job)))

	// A handled incident whose row cannot be closed is retried.
	handled := newEscEnv(t, errRateLimited)
	job = handled.queueOne(t)
	now := time.Now()
	r.NoError(handled.db.UpdateIncident(t.Context(), handled.incident.UID, &models.IncidentUpdate{AcknowledgedAt: &now}))
	handled.jctx.DBService = auditWritesFail{handled.db}
	r.True(jobdef.IsRetryable(handled.runJob(t, job)))
}

// noResultEmail accepts a mail without a send result.
type noResultEmail struct{}

func (noResultEmail) Send(context.Context, *email.Message) (*email.SendResult, error) {
	return nil, nil //nolint:nilnil // the case under test
}

// brokenFormatter cannot render any template.
type brokenFormatter struct{}

func (brokenFormatter) Format(string, i18n.Locale, any) (string, string, string, error) {
	return "", "", "", errJobTableDown
}

func TestEscalationEmail_NoSendResult(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEscEnv(t)
	e.jctx.Services.EmailSender = noResultEmail{}

	e.runStep(t, userTargetOf(e.user(t, "a@acme.com")))

	r.Equal(models.IncidentNotificationStatusSent, e.rows(t)[0].Status)
}

func TestEscalationEmail_TemplateErrorFails(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	e := newEscEnv(t, errRateLimited)
	job := e.queueOne(t)
	e.jctx.Services.EmailFormatter = brokenFormatter{}
	r.True(jobdef.IsPermanent(e.runJob(t, job)))
	r.Equal(models.IncidentNotificationStatusFailed, e.rows(t)[0].Status)

	step := newEscEnv(t)
	step.jctx.Services.EmailFormatter = brokenFormatter{}
	step.runStep(t, userTargetOf(step.user(t, "a@acme.com")))
	r.Equal(models.IncidentNotificationStatusFailed, step.rows(t)[0].Status)
	r.Equal(0, step.sender.calls())
}
