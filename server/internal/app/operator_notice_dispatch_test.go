package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
)

// newOperatorNoticeServer boots a real server — the production wiring, not a
// hand-assembled one — so the dispatcher under test is the one SetupRoutes
// installs.
func newOperatorNoticeServer(t *testing.T) (*Server, context.Context) {
	t.Helper()

	r := require.New(t)
	ctx := context.Background()

	cfg := &config.Config{}
	cfg.Database.Type = dbTypeSQLiteMemory
	cfg.Auth.JWTSecret = "operator-notice-dispatch-secret"
	cfg.Auth.AccessTokenExpiry = time.Hour
	cfg.Auth.RefreshTokenExpiry = 24 * time.Hour
	cfg.FileStorage.Type = "local"
	cfg.FileStorage.LocalRoot = t.TempDir()

	server, err := NewServer(ctx, cfg)
	r.NoError(err)
	t.Cleanup(func() { _ = server.dbService.Close() })

	r.NoError(server.Initialize(ctx))
	r.NoError(server.InitializeSystemConfig(ctx, cfg))
	// SetupRoutes is what installs the process-wide notice dispatcher.
	server.SetupRoutes(ctx)
	t.Cleanup(func() { opsnotify.SetDispatcher(nil) })

	// Registration is otherwise refused, and this test is about what happens
	// AFTER an account is created.
	server.config.Auth.RegistrationEmailPattern = ".*"

	return server, ctx
}

// operatorNoticeJobs reads the queued notices straight from the table: they are
// enqueued with no organization, so an org-scoped listing would miss them.
func operatorNoticeJobs(t *testing.T, server *Server) []jobtypes.OperatorNoticeJobConfig {
	t.Helper()

	var jobs []*models.Job

	require.NoError(t, server.dbService.DB().NewSelect().
		Model(&jobs).
		Where("type = ?", string(jobdef.JobTypeOperatorNotice)).
		Where("deleted_at IS NULL").
		Scan(t.Context()))

	out := make([]jobtypes.OperatorNoticeJobConfig, 0, len(jobs))

	for _, job := range jobs {
		raw, err := json.Marshal(job.Config)
		require.NoError(t, err)

		cfg := jobtypes.OperatorNoticeJobConfig{}
		require.NoError(t, json.Unmarshal(raw, &cfg))
		out = append(out, cfg)
	}

	return out
}

// registrationConfirmTokenFromQueue finds the "registration.html" email job
// addressed to email and returns the confirmation token embedded in its
// ConfirmURL (the last path segment) — the only way to recover the plaintext
// token Register minted now that the pending state entry stores only its
// SHA-256 hash (spec 2026-09-25-30).
func registrationConfirmTokenFromQueue(ctx context.Context, t *testing.T, server *Server, email string) string {
	t.Helper()

	jobs, err := server.dbService.ListJobs(ctx, nil, 0)
	require.NoError(t, err)

	for _, job := range jobs {
		if job.Type != string(jobdef.JobTypeEmail) {
			continue
		}

		if template, _ := job.Config["template"].(string); template != "registration.html" {
			continue
		}

		to, ok := job.Config["to"].([]any)
		if !ok || len(to) == 0 {
			continue
		}

		if recipient, _ := to[0].(string); recipient != email {
			continue
		}

		// The link is sealed (spec 2026-12-18-14): the test server has no
		// master key, so it sits in a plaintext envelope.
		sealed, _ := job.Config["sealedTemplateData"].(string)

		secrets, err := credentials.OpenPlaintext(sealed)
		if err != nil {
			continue
		}

		confirmURL, _ := secrets["ConfirmURL"].(string)
		if confirmURL == "" {
			continue
		}

		parts := strings.Split(confirmURL, "/")

		return parts[len(parts)-1]
	}

	return ""
}

// signUp drives a real password registration through the server's own auth
// service and returns the created user.
func signUp(ctx context.Context, t *testing.T, server *Server, email string) *models.User {
	t.Helper()

	r := require.New(t)

	_, err := server.authService.Register(ctx, auth.RegisterRequest{
		Name: "Alice", Email: email, Password: "supersecret123",
	})
	r.NoError(err)

	// The pending state entry now stores only sha256hex(token) (spec
	// 2026-09-25-30), so the plaintext token can only be recovered the way a
	// real caller would get it: from the queued confirmation email.
	token := registrationConfirmTokenFromQueue(ctx, t, server, email)
	r.NotEmpty(token, "precondition: the registration token must have been stored")

	// Re-assert THIS server's dispatcher immediately before the account is
	// created, so the notice cannot land in a sibling test's job table.
	server.installOperatorNoticeDispatcher()

	_, err = server.authService.ConfirmRegistration(ctx, token)
	r.NoError(err)

	user, err := server.dbService.GetUserByEmail(ctx, email)
	r.NoError(err)
	r.NotNil(user)

	return user
}

// TestSignupEnqueuesANoticeCarryingTheNewUser closes the seam the audit found
// open: every earlier test sat on one side or the other of the dispatcher, so
// the production wiring could drop AboutUserUID (and with it the landing
// organization every notice is supposed to carry) without a single failure.
//
// This drives a REAL signup through the REAL dispatcher and asserts what
// actually landed in the job table.
//
// It is deliberately NOT parallel: the notice dispatcher is process-wide and
// every other server this package boots installs its own over it, so a parallel
// body would race the wiring under test. Go runs non-parallel top-level tests
// to completion before resuming any paused parallel one, which is exactly the
// isolation this needs.
//
//nolint:paralleltest // asserts on a process-wide hook every other server here replaces
func TestSignupEnqueuesANoticeCarryingTheNewUser(t *testing.T) {
	r := require.New(t)
	server, ctx := newOperatorNoticeServer(t)

	const email = "dispatch-seam@acme.com"

	user := signUp(ctx, t, server, email)

	notices := operatorNoticeJobs(t, server)
	r.Len(notices, 1, "one account created is one queued notice")
	r.Equal(opsnotify.EventUserRegistered, notices[0].Event)
	r.Contains(notices[0].Subject, email)
	r.Equal(user.UID, notices[0].AboutUserUID,
		"without this the delivering job cannot resolve the landing organization")
}

// TestQueuedSignupNoticeResolvesItsOrganization runs the whole chain the way
// production does — signup, dispatcher, queued job, delivery — and asserts the
// operator's email actually names the organization. It is the end-to-end proof
// that the field above is not merely present but load-bearing.
//
//nolint:paralleltest // asserts on a process-wide hook every other server here replaces
func TestQueuedSignupNoticeResolvesItsOrganization(t *testing.T) {
	r := require.New(t)
	server, ctx := newOperatorNoticeServer(t)

	// An organization whose auto-join pattern admits the new account, so the
	// signup genuinely lands somewhere.
	org := models.NewOrganization("acme", "Acme")
	r.NoError(server.dbService.CreateOrganization(ctx, org))
	r.NoError(server.dbService.SetOrgParameter(ctx, org.UID, "registration.email_pattern", ".*@acme\\.com$", false))

	// A super admin subscribed to signups, reachable by email.
	admin := models.NewUser("operator@acme.com")
	admin.SuperAdmin = true
	r.NoError(server.dbService.CreateUser(ctx, admin))
	r.NoError(server.dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, admin.UID, models.MemberRoleAdmin)))
	r.NoError(server.dbService.EnsureDefaultEmailRoute(ctx, admin.UID, org.UID, admin.Email))

	r.NoError(server.dbService.SetSystemParameter(ctx, opsnotify.ParamOperatorNotifications, map[string]any{
		"enabled": true,
		"recipients": []map[string]any{
			{"userUid": admin.UID, "events": []string{opsnotify.EventUserRegistered}},
		},
	}, false))

	signUp(ctx, t, server, "newcomer@acme.com")

	queued := operatorNoticeJobs(t, server)
	r.Len(queued, 1)

	// Run the queued notice through the real job.
	raw, err := json.Marshal(queued[0])
	r.NoError(err)

	runner, err := (&jobtypes.OperatorNoticeJobDefinition{}).CreateJobRun(raw)
	r.NoError(err)
	r.NoError(runner.Run(ctx, &jobdef.JobContext{
		Services:  server.services,
		DB:        server.dbService.DB(),
		DBService: server.dbService,
		AppConfig: server.config,
		Logger:    slog.Default(),
	}))

	var emails []*models.Job

	r.NoError(server.dbService.DB().NewSelect().
		Model(&emails).
		Where("type = ?", string(jobdef.JobTypeEmail)).
		Where("deleted_at IS NULL").
		Scan(ctx))

	bodies := strings.Builder{}

	for _, job := range emails {
		raw, marshalErr := json.Marshal(job.Config)
		r.NoError(marshalErr)

		bodies.Write(raw)
	}

	r.Contains(bodies.String(), "newcomer@acme.com", "precondition: the notice email went out")
	r.Contains(bodies.String(), "Org:", "the operator is told which organization the signup landed in")
	r.Contains(bodies.String(), org.Slug)
}
