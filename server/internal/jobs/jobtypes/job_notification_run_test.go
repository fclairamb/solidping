package jobtypes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// notificationEnv is the reminder world plus what one notification job needs:
// a webhook receiver, the job row and its pending audit row.
type notificationEnv struct {
	*reminderEnv

	server   *httptest.Server
	status   atomic.Int64
	received atomic.Int64
	// drop makes the receiver cut each connection without answering: a network
	// failure on a port the test still owns.
	drop atomic.Bool
	job  *models.Job
}

func newNotificationEnv(t *testing.T) *notificationEnv {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()
	env := &notificationEnv{reminderEnv: newReminderEnv(t)}
	env.status.Store(http.StatusOK)

	env.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if env.drop.Load() {
			if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
				_ = conn.Close()
			}

			return
		}

		env.received.Add(1)
		w.WriteHeader(int(env.status.Load()))
	}))
	t.Cleanup(env.server.Close)

	settings := models.JSONMap{"url": env.server.URL}
	r.NoError(env.db.UpdateChannel(ctx, env.webhook.UID, &models.IntegrationUpdate{Settings: &settings}))

	job, err := env.jobs.CreateJob(ctx, env.org.UID, string(jobdef.JobTypeNotification), json.RawMessage(`{}`), nil)
	r.NoError(err)

	env.job = job
	env.jctx.Job = job

	r.NoError(env.db.CreateIncidentNotification(ctx, models.NewIncidentNotificationForJob(
		env.org.UID, env.incident.UID, string(models.EventTypeIncidentCreated),
		models.IncidentNotificationSourceCheckConnection,
		env.webhook.UID, job.UID, string(models.ConnectionTypeWebhook), nil, nil,
	)))

	return env
}

func (e *notificationEnv) run(t *testing.T, connectionUID, incidentUID string) error {
	t.Helper()

	cfg, err := json.Marshal(NotificationJobConfig{
		ConnectionUID: connectionUID, IncidentUID: incidentUID,
		EventType: string(models.EventTypeIncidentCreated),
	})
	require.NoError(t, err)

	runner, err := (&NotificationJobDefinition{}).CreateJobRun(cfg)
	require.NoError(t, err)

	return runner.Run(t.Context(), e.jctx)
}

// audit returns the status, error and message id of the job's audit row.
func (e *notificationEnv) audit(t *testing.T) (string, string, string) {
	t.Helper()

	var row struct {
		Status    string  `bun:"status"`
		Error     *string `bun:"error"`
		MessageID *string `bun:"message_id"`
	}

	require.NoError(t, e.db.DB().NewSelect().TableExpr("incident_notifications").
		Column("status", "error", "message_id").
		Where("job_uid = ?", e.job.UID).Scan(t.Context(), &row))

	deref := func(value *string) string {
		if value == nil {
			return ""
		}

		return *value
	}

	return row.Status, deref(row.Error), deref(row.MessageID)
}

func (e *notificationEnv) channel(t *testing.T) *models.Integration {
	t.Helper()

	channel, err := e.db.GetChannel(t.Context(), e.webhook.UID)
	require.NoError(t, err)

	return channel
}

func TestNotificationJob_ConfigIsValidated(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		config string
		want   error
	}{
		{"no incident", `{"connectionUid":"c","eventType":"incident.created"}`, ErrMissingIncidentUID},
		{"no event type", `{"connectionUid":"c","incidentUid":"i"}`, ErrMissingEventType},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			runner, err := (&NotificationJobDefinition{}).CreateJobRun(json.RawMessage(tt.config))
			require.ErrorIs(t, err, tt.want)
			require.Nil(t, runner)
		})
	}
}

// The delivery and the audit row move together: sent with the webhook id on
// success, failed with the reason on a refusal, left pending when the failure
// is a network one that a retry can fix.
func TestNotificationJob_DeliveryOutcomes(t *testing.T) {
	t.Parallel()

	t.Run("delivered", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)

		r.NoError(env.run(t, env.webhook.UID, env.incident.UID))
		r.Equal(int64(1), env.received.Load())

		status, errMsg, messageID := env.audit(t)
		r.Equal(models.IncidentNotificationStatusSent, status)
		r.Empty(errMsg)
		r.NotEmpty(messageID, "the webhook id is kept on the audit row")

		// First delivery of a channel without a signing secret: one is
		// generated and persisted. Without a master key it is stored in clear.
		channel := env.channel(t)
		r.NotEmpty(channel.Settings["signingSecret"])
		r.Nil(channel.SettingsPrivate)
	})

	t.Run("refused by the receiver", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		env.status.Store(http.StatusBadRequest)

		err := env.run(t, env.webhook.UID, env.incident.UID)
		r.ErrorIs(err, notifications.ErrWebhookRequestFailed)
		r.False(jobdef.IsRetryable(err))
		r.True(jobdef.IsPermanent(err), "a 4xx is a permanent failure")
		r.Equal(int64(1), env.received.Load())

		status, errMsg, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusFailed, status)
		r.Contains(errMsg, "status 400")
		// retryable=false: the row is settled as failed, not left pending.
		r.NotEqual(models.IncidentNotificationStatusPending, status)
	})

	t.Run("receiver unavailable is retried", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		env.status.Store(http.StatusServiceUnavailable)

		err := env.run(t, env.webhook.UID, env.incident.UID)
		r.ErrorIs(err, notifications.ErrWebhookRequestFailed)
		r.True(jobdef.IsRetryable(err))
		r.False(jobdef.IsPermanent(err))

		status, _, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusPending, status, "the retry will settle the row")
	})

	t.Run("receiver unreachable", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		// Not env.server.Close(): a closed port can be reused at once by another
		// parallel test's server, which then answers (CI failure of 2026-12-14).
		env.drop.Store(true)

		err := env.run(t, env.webhook.UID, env.incident.UID)
		r.Error(err)
		r.True(jobdef.IsRetryable(err), "a network failure is worth a retry: %v", err)

		status, _, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusPending, status, "the retry will settle the row")
	})
}

// Everything the job needs is loaded before anything is sent: when one piece
// is missing the job fails with the matching error and the receiver hears
// nothing.
func TestNotificationJob_MissingPieces(t *testing.T) {
	t.Parallel()

	const unknown = "00000000-0000-0000-0000-000000000000"

	tests := []struct {
		name string
		// arrange returns the connection and incident UIDs to run with.
		arrange func(t *testing.T, env *notificationEnv) (string, string)
		fail    []string
		want    error
	}{
		{
			name:    "unknown connection",
			arrange: func(_ *testing.T, env *notificationEnv) (string, string) { return unknown, env.incident.UID },
			want:    ErrConnectionNotFound,
		},
		{
			name:    "unknown incident",
			arrange: func(_ *testing.T, env *notificationEnv) (string, string) { return env.webhook.UID, unknown },
			want:    ErrIncidentNotFound,
		},
		{
			name: "check cannot be loaded",
			arrange: func(_ *testing.T, env *notificationEnv) (string, string) {
				return env.webhook.UID, env.incident.UID
			},
			fail: []string{`FROM "checks"`},
			want: ErrCheckNotFound,
		},
		{
			// A data-source integration has no sender.
			name: "connection type cannot notify",
			arrange: func(t *testing.T, env *notificationEnv) (string, string) {
				t.Helper()

				freebox := models.NewIntegration(env.org.UID, models.ConnectionTypeFreebox, "box")
				require.NoError(t, env.db.CreateChannel(t.Context(), freebox))

				return freebox.UID, env.incident.UID
			},
			want: ErrSenderNotFound,
		},
		{
			// Sealed settings and no master key: never send with half a credential.
			name: "sealed settings without a master key",
			arrange: func(t *testing.T, env *notificationEnv) (string, string) {
				t.Helper()

				sealed := "v1:not-a-plaintext-envelope"
				require.NoError(t, env.db.UpdateChannel(t.Context(), env.webhook.UID,
					&models.IntegrationUpdate{SettingsPrivate: &sealed}))

				return env.webhook.UID, env.incident.UID
			},
			want: ErrEncryptionDisabled,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newNotificationEnv(t)
			connectionUID, incidentUID := tt.arrange(t, env)

			var fault *queryFault
			if tt.fail != nil {
				fault = failQueries(env.db.DB(), tt.fail...)
			}

			err := env.run(t, connectionUID, incidentUID)

			if fault != nil {
				fault.requireFired(t)
			}

			r.ErrorIs(err, tt.want)
			r.False(jobdef.IsRetryable(err))
			r.Zero(env.received.Load(), "nothing is sent")

			status, _, _ := env.audit(t)
			r.Equal(models.IncidentNotificationStatusPending, status)
		})
	}
}

// An incident left active on a soft-deleted check (the race of spec
// 2026-12-03-02) names a check no lookup can load any more: no retry can help,
// so the job ends as a permanent failure (logged at WARN, not ERROR), still
// matching ErrCheckNotFound.
func TestNotificationJob_DeletedCheckIsPermanent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)

	_, err := env.db.DB().NewUpdate().
		Model((*models.Check)(nil)).
		Set("deleted_at = ?", env.clock.Now()).
		Where("uid = ?", env.check.UID).
		Exec(t.Context())
	r.NoError(err)

	err = env.run(t, env.webhook.UID, env.incident.UID)

	r.ErrorIs(err, ErrCheckNotFound)
	r.True(jobdef.IsPermanent(err), "a vanished check is a permanent outcome")
	r.False(jobdef.IsRetryable(err))
	r.Zero(env.received.Load(), "nothing is sent")
}

// A connection of a type the operator forbids never sends: permanent error,
// no retry (spec 2026-12-12-06).
func TestNotificationJob_ForbiddenTypeIsPermanent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)

	env.jctx.AppConfig = &config.Config{
		Integrations: config.IntegrationsConfig{Disabled: []string{string(models.ConnectionTypeWebhook)}},
	}

	err := env.run(t, env.webhook.UID, env.incident.UID)

	r.ErrorIs(err, notifications.ErrTypeDisabled)
	r.True(jobdef.IsPermanent(err))
	r.False(jobdef.IsRetryable(err))
	r.Zero(env.received.Load(), "the sender is never called")

	env.jctx.AppConfig = &config.Config{}
	r.NoError(env.run(t, env.webhook.UID, env.incident.UID))
	r.EqualValues(1, env.received.Load())
}

func notificationCredentials(t *testing.T, env *notificationEnv) {
	t.Helper()

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}

	creds, err := credentials.NewService(key, credentials.NewParamStore(env.db))
	require.NoError(t, err)

	env.jctx.Services.Credentials = creds
}

// With a master key the generated signing secret is sealed: it leaves the
// public settings and the next delivery can still open it.
func TestNotificationJob_SigningSecretIsSealedWhenEncryptionIsOn(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)
	notificationCredentials(t, env)

	r.NoError(env.run(t, env.webhook.UID, env.incident.UID))

	channel := env.channel(t)
	r.NotContains(channel.Settings, "signingSecret", "the secret is not stored in clear")
	r.Equal(env.server.URL, channel.Settings["url"], "public settings are kept")
	r.NotNil(channel.SettingsPrivate)
	r.NotEmpty(*channel.SettingsPrivate)
	r.NotNil(channel.SettingsPrivateKeys)
	r.JSONEq(`["signingSecret"]`, *channel.SettingsPrivateKeys)

	// The second delivery opens the sealed secret instead of generating one.
	sealed := *channel.SettingsPrivate
	r.NoError(env.run(t, env.webhook.UID, env.incident.UID))
	r.Equal(int64(2), env.received.Load())
	r.Equal(sealed, *env.channel(t).SettingsPrivate)
}

// A sealed envelope the key cannot open fails the job before anything is sent.
func TestNotificationJob_UnreadableSealedSettings(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)
	notificationCredentials(t, env)

	sealed := "v1:not-an-envelope"
	r.NoError(env.db.UpdateChannel(t.Context(), env.webhook.UID,
		&models.IntegrationUpdate{SettingsPrivate: &sealed}))

	err := env.run(t, env.webhook.UID, env.incident.UID)
	r.ErrorContains(err, "decrypt connection settings")
	r.NotErrorIs(err, ErrEncryptionDisabled)
	r.Zero(env.received.Load())
}

// The org row only feeds links and branding: when it cannot be read the
// notification still goes out.
func TestNotificationJob_OrgLookupFailureStillDelivers(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)
	fault := failQueries(env.db.DB(), `FROM "organizations"`)

	r.NoError(env.run(t, env.webhook.UID, env.incident.UID))
	fault.requireFired(t)
	r.Equal(int64(1), env.received.Load())
}

func TestLookupOrgIdentity(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)
	run := &NotificationJobRun{}

	logo := "https://acme.com/logo.png"
	_, err := env.db.DB().NewUpdate().TableExpr("organizations").
		Set("logo_url = ?", logo).Where("uid = ?", env.org.UID).Exec(t.Context())
	r.NoError(err)

	r.Equal(orgIdentity{Slug: env.org.Slug, Name: env.org.Name, LogoURL: logo},
		run.lookupOrgIdentity(t.Context(), env.jctx, env.jctx.Logger, env.org.UID))
	r.Equal(orgIdentity{},
		run.lookupOrgIdentity(t.Context(), env.jctx, env.jctx.Logger, "00000000-0000-0000-0000-000000000000"))
}

// retryChainJobs answers GetJob from a fixed set of rows.
type retryChainJobs struct {
	jobsvc.Service

	rows map[string]*models.Job
}

func (j *retryChainJobs) GetJob(_ context.Context, uid string) (*models.Job, error) {
	job, ok := j.rows[uid]
	if !ok {
		return nil, errTestBoom
	}

	return job, nil
}

// The first job of a retry chain names the delivery across every attempt.
// When a link cannot be loaded, the oldest UID reached is used.
func TestRootJobUID_StopsAtAnUnreadableLink(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	second, first := "second", "first"
	jobs := &retryChainJobs{rows: map[string]*models.Job{
		"second": {UID: "second", PreviousJobUID: &first},
		"first":  {UID: "first"},
	}}
	jctx := sweepJctx(jobs)

	jctx.Job = &models.Job{UID: "third", PreviousJobUID: &second}
	r.Equal("first", rootJobUID(t.Context(), jctx), "positive control: the chain is walked to its root")

	delete(jobs.rows, "second")
	r.Equal("second", rootJobUID(t.Context(), jctx))
}

// retryAttempt makes the job context run as the retry clone of env.job.
func (e *notificationEnv) retryAttempt(retryCount int, channelType string) {
	rootUID := e.job.UID
	e.jctx.Job = &models.Job{
		UID:            "clone-" + rootUID,
		Type:           string(jobdef.JobTypeNotification),
		RetryCount:     retryCount,
		PreviousJobUID: &rootUID,
		Config:         models.JSONMap{"channelType": channelType},
	}
}

// The audit row is created with the UID of the first job of the chain: a
// delivery made by a retry clone settles that row, and a retry chain that runs
// out of attempts marks it failed instead of leaving it pending.
func TestNotificationJob_AuditRowFollowsTheRetryChain(t *testing.T) {
	t.Parallel()

	t.Run("delivered by a retry", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		env.retryAttempt(1, "webhook")

		r.NoError(env.run(t, env.webhook.UID, env.incident.UID))

		status, _, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusSent, status)
	})

	t.Run("retry budget exhausted", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		env.status.Store(http.StatusServiceUnavailable)
		env.retryAttempt(jobsvc.DefaultMaxRetries, "webhook")

		err := env.run(t, env.webhook.UID, env.incident.UID)
		r.True(jobdef.IsRetryable(err))

		status, errMsg, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusFailed, status)
		r.NotEmpty(errMsg)
	})

	t.Run("an email channel still has retries left at the default cap", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		env.status.Store(http.StatusServiceUnavailable)
		env.retryAttempt(jobsvc.DefaultMaxRetries, "email")

		r.True(jobdef.IsRetryable(env.run(t, env.webhook.UID, env.incident.UID)))

		status, _, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusPending, status)
	})
}

// A retryable failure hands the next attempt what this one delivered, and
// keeps the Retry-After hint.
func TestNotificationJob_RetryCarriesDeliveredRecipients(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)
	run := &NotificationJobRun{config: NotificationJobConfig{
		ConnectionUID: "c", IncidentUID: "i", EventType: "incident.created", ChannelType: "email",
	}}
	payload := &notifications.Payload{
		Integration:         &models.Integration{Type: models.ConnectionTypeEmail},
		DeliveredRecipients: []string{"alice@acme.example"},
		AbandonedRecipients: []string{"alice@acme.example"},
		DeliveryDetails:     &models.DeliveryDetails{ResponseBody: "recipients: alice@acme.example"},
	}

	err := run.retryableWithConfig(&jobdef.RetryableError{Err: errTestBoom, After: time.Minute}, payload)
	r.True(jobdef.IsRetryable(err))
	r.Equal(time.Minute, jobdef.RetryAfterHint(err))

	var next NotificationJobConfig
	r.NoError(json.Unmarshal(jobdef.RetryConfigPatch(err), &next))
	r.Equal([]string{"alice@acme.example"}, next.DeliveredRecipients)
	r.Equal([]string{"alice@acme.example"}, next.AbandonedRecipients)
	r.Equal("recipients: alice@acme.example", next.DeliveryTranscript)
	r.Equal("c", next.ConnectionUID)

	// The next attempt starts from it.
	built := (&NotificationJobRun{config: next}).buildPayload(
		t.Context(), env.jctx, slog.Default(), &models.Integration{}, &models.Incident{}, &models.Check{}, false)
	r.Equal([]string{"alice@acme.example"}, built.DeliveredRecipients)
	r.Equal([]string{"alice@acme.example"}, built.AbandonedRecipients)
	r.Equal("recipients: alice@acme.example", built.PriorTranscript)
}

// The channel type is recorded on the queued job: it is how the retry policy
// knows an alert is an email.
func TestQueueNotificationWithAudit_RecordsChannelType(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)
	env.jctx.Services.Jobs = env.jobs

	cfg := &NotificationJobConfig{
		ConnectionUID: env.webhook.UID, IncidentUID: env.incident.UID,
		EventType: string(models.EventTypeIncidentCreated),
	}
	r.True(queueNotificationWithAudit(t.Context(), env.jctx, env.jctx.Logger, env.incident, cfg, nil,
		models.IncidentNotificationSourceCheckConnection, nil, nil))
	r.Equal("webhook", cfg.ChannelType)

	// A connection that cannot be loaded still gets its job.
	missing := &NotificationJobConfig{
		ConnectionUID: "00000000-0000-0000-0000-000000000000", IncidentUID: env.incident.UID,
		EventType: string(models.EventTypeIncidentCreated),
	}
	r.True(queueNotificationWithAudit(t.Context(), env.jctx, env.jctx.Logger, env.incident, missing, nil,
		models.IncidentNotificationSourceCheckConnection, nil, nil))
	r.Empty(missing.ChannelType)
}

// The alert body names the organization, the check group and the check's
// labels (chat alerts are read far from the dashboard), so the job runner has
// to resolve them — best effort, on the same terms as the org identity.
func TestLookupCheckContext(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newNotificationEnv(t)
	run := &NotificationJobRun{}

	// An ungrouped, unlabelled check yields nothing to render.
	r.Equal(checkDisplayContext{},
		run.lookupCheckContext(t.Context(), env.jctx, env.jctx.Logger, env.check))

	group := models.NewCheckGroup(env.org.UID, "Network", "network")
	r.NoError(env.db.CreateCheckGroup(t.Context(), group))
	// The lookup reads the UID off the check it is handed, so mirror the write
	// on the fixture's struct as well as in the row.
	env.check.CheckGroupUID = &group.UID

	envLabel, err := env.db.GetOrCreateLabel(t.Context(), env.org.UID, "env", "prod")
	r.NoError(err)
	groupLabel, err := env.db.GetOrCreateLabel(t.Context(), env.org.UID, "group", "network")
	r.NoError(err)
	r.NoError(env.db.SetCheckLabels(t.Context(), env.check.UID, []string{envLabel.UID, groupLabel.UID}))

	got := run.lookupCheckContext(t.Context(), env.jctx, env.jctx.Logger, env.check)
	r.Equal("Network", got.GroupName)
	r.Equal("network", got.GroupSlug)
	r.Equal(map[string]string{"env": "prod", "group": "network"}, got.Labels)

	// A missing check is not an error, it is simply "no context".
	r.Equal(checkDisplayContext{},
		run.lookupCheckContext(t.Context(), env.jctx, env.jctx.Logger, nil))

	// buildPayload pays for the lookup only when the sender asks for it.
	conn := &models.Integration{OrganizationUID: env.org.UID}
	skipped := run.buildPayload(t.Context(), env.jctx, env.jctx.Logger, conn, &models.Incident{}, env.check, false)
	r.Empty(skipped.CheckGroupName)
	r.Nil(skipped.CheckLabels)

	resolved := run.buildPayload(t.Context(), env.jctx, env.jctx.Logger, conn, &models.Incident{}, env.check, true)
	r.Equal("Network", resolved.CheckGroupName)
	r.Equal(map[string]string{"env": "prod", "group": "network"}, resolved.CheckLabels)
}

// errorSender is a notifications.Sender that fails with a fixed error.
type errorSender struct{ err error }

func (s errorSender) Send(context.Context, *jobdef.JobContext, *notifications.Payload) error {
	return s.err
}

// A failed delivery is stored on the notification row, which every org member
// reads: the URL of a chat webhook (a credential) is masked out of it, a
// failure that carries no URL is stored as is.
func TestNotificationJob_DeliveryErrorHidesTheWebhookURL(t *testing.T) {
	t.Parallel()

	t.Run("url error", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		env.jctx.Job.RetryCount = 99 // last attempt: the row is settled as failed

		sendErr := fmt.Errorf("sending slack webhook: %w", &url.Error{
			Op: "Post", URL: "https://hooks.slack.com/services/T0/B0/secret", Err: errors.New("connection refused"),
		})

		run := &NotificationJobRun{}
		err := run.sendAndAudit(t.Context(), env.jctx, errorSender{err: sendErr}, &notifications.Payload{})
		r.Error(err)

		status, errMsg, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusFailed, status)
		r.NotContains(errMsg, "secret")
		r.NotContains(errMsg, "/services/")
		r.Contains(errMsg, "hooks.slack.com")
	})

	t.Run("plain error", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)

		sendErr := fmt.Errorf("%w: status 400: invalid_payload", notifications.ErrWebhookRequestFailed)

		run := &NotificationJobRun{}
		r.Error(run.sendAndAudit(t.Context(), env.jctx, errorSender{err: sendErr}, &notifications.Payload{}))

		status, errMsg, _ := env.audit(t)
		r.Equal(models.IncidentNotificationStatusFailed, status)
		r.Equal(sendErr.Error(), errMsg)
	})

	t.Run("unreachable receiver", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newNotificationEnv(t)
		env.drop.Store(true)
		env.jctx.Job.RetryCount = 99 // last attempt: the error is stored

		settings := models.JSONMap{"url": env.server.URL + "/hooks/secret-path?token=secret-token"}
		r.NoError(env.db.UpdateChannel(t.Context(), env.webhook.UID, &models.IntegrationUpdate{Settings: &settings}))

		r.Error(env.run(t, env.webhook.UID, env.incident.UID))

		_, errMsg, _ := env.audit(t)
		r.NotEmpty(errMsg)
		r.NotContains(errMsg, "secret")
		r.Contains(errMsg, "127.0.0.1")
	})
}
