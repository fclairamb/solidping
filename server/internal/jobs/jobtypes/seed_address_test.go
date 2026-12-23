package jobtypes

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/uptimereport"
)

// realSender is the production sender, enabled, pointed at a port nobody
// answers on: only the seed address is refused before a connection.
func realSender() *email.SMTPSender {
	return email.NewSender(&config.EmailConfig{
		Enabled: true, Host: "127.0.0.1", Port: 1, From: "a@acme.test", Protocol: "none", AuthType: "noauth",
	}, slog.Default())
}

// A job queued before the upgrade is done, not failed and not retried, and its
// output says that nothing was sent.
func TestEmailJobRun_SeedAddressIsDone(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var buf bytes.Buffer

	run := &EmailJobRun{config: EmailJobConfig{To: []string{defaults.Email}, Subject: "s", Text: "x"}}
	jctx := &jobdef.JobContext{
		Job:      &models.Job{},
		Services: &services.Registry{EmailSender: realSender()},
		Logger:   slog.New(slog.NewTextHandler(&buf, nil)),
	}

	r.NoError(run.Run(t.Context(), jctx))
	r.Equal(false, jctx.Job.Output["sent"])
	r.Equal(email.ErrSeedAddress.Error(), jctx.Job.Output["message"])
	r.NotContains(buf.String(), "Email sent successfully")

	// Control: any other address does reach the server, and is retried.
	run.config.To = []string{"alice@acme.com"}
	r.True(jobdef.IsRetryable(run.Run(t.Context(), jctx)))
}

func TestEnqueueUptimeReportEmail_SkipsTheSeedAddress(t *testing.T) {
	t.Parallel()

	jobs := &capturingJobService{}
	registry := services.NewRegistry()
	registry.Jobs = jobs

	require.NoError(t, EnqueueUptimeReportEmail(
		t.Context(), registry, "org", defaults.Email, recipientHint(), &uptimereport.Data{}, ""))
	require.Empty(t, jobs.created)

	// Positive control: the same call for any other address queues its email.
	require.NoError(t, EnqueueUptimeReportEmail(
		t.Context(), registry, "org", "alice@acme.com", recipientHint(), &uptimereport.Data{}, ""))
	require.Len(t, jobs.created, 1)
	require.Equal(t, []string{"alice@acme.com"}, jobs.recipients(t))
}

func TestEnqueueCapNotice_SkipsTheSeedAddress(t *testing.T) {
	t.Parallel()

	jobs := &capturingJobService{}
	jctx := &jobdef.JobContext{Services: &services.Registry{Jobs: jobs}}

	enqueueCapNotice(t.Context(), jctx, slog.Default(), "org", &models.User{Email: defaults.Email}, nil)
	require.Empty(t, jobs.created)

	enqueueCapNotice(t.Context(), jctx, slog.Default(), "org", &models.User{Email: "alice@acme.com"}, nil)
	require.Len(t, jobs.created, 1)
}

// An escalation to the seed is a page that nobody received: failed, 0 counted.
func TestEscalationEmail_SeedAddressIsAFailedPage(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	world := newRepeatingEscalation(t)

	seed := defaults.Email
	r.NoError(world.env.db.UpdateUser(t.Context(), world.user.UID, &models.UserUpdate{Email: &seed}))

	page := func() int {
		return newRun().pageUser(
			t.Context(), world.env.jctx, slog.Default(), world.env.incident, &world.user.UID, nil)
	}

	r.Equal(1, page(), "positive control: counted when the sender accepts it")

	world.env.jctx.Services.EmailSender = realSender()
	r.Equal(0, page())

	r.NoError(world.run(world.step.UID, 0, true))

	var rows []struct {
		Status string  `bun:"status"`
		Error  *string `bun:"error"`
	}

	r.NoError(world.env.db.DB().NewSelect().TableExpr("incident_notifications").
		Column("status", "error").
		Where("user_uid = ?", world.user.UID).Scan(t.Context(), &rows))
	r.Len(rows, 1)
	r.Equal(models.IncidentNotificationStatusFailed, rows[0].Status)
	r.NotNil(rows[0].Error)
	r.Equal(email.ErrSeedAddress.Error(), *rows[0].Error)
}

// An incident alert whose only recipient is the seed fails its audit row; with
// somebody else on the list, that person is served once.
func TestNotificationJob_SeedAddress(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		recipients []any
		wantStatus string
		wantSends  int
	}{
		{"seed alone", []any{defaults.Email}, models.IncidentNotificationStatusFailed, 0},
		{"seed and alice", []any{defaults.Email, "alice@acme.com"}, models.IncidentNotificationStatusSent, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			env := newNotificationEnv(t)

			formatter, err := email.NewFormatter()
			r.NoError(err)

			sender := &recordingEmail{}
			env.jctx.Services.EmailSender = sender
			env.jctx.Services.EmailFormatter = formatter

			if env.jctx.AppConfig == nil {
				env.jctx.AppConfig = &config.Config{Auth: config.AuthConfig{Keys: signingkeys.Static([]byte("test-secret"))}}
			}

			channel := models.NewIntegration(env.org.UID, models.ConnectionTypeEmail, "mail")
			channel.Settings = models.JSONMap{"to": tc.recipients}
			r.NoError(env.db.CreateChannel(t.Context(), channel))

			err = env.run(t, channel.UID, env.incident.UID)
			status, errMsg, _ := env.audit(t)
			r.Equal(tc.wantStatus, status)
			r.Equal(tc.wantSends, sender.sends())

			if tc.wantSends == 0 {
				r.ErrorIs(err, email.ErrSeedAddress)
				r.False(jobdef.IsRetryable(err))
				r.Contains(errMsg, defaults.Email)

				return
			}

			r.NoError(err)
			r.Equal([]string{"alice@acme.com"}, sender.lastMessage().Recipients.To)
		})
	}
}
