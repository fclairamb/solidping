package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// openedTemplateData returns an email job's template data the way the job
// renders it: the readable values with the sealed ones merged in. The test
// services run without a master key, so the sealed values sit in a plaintext
// envelope that opens without a key (spec 2026-12-18-14).
//
//nolint:revive // ctx-second is fine in test helpers
func openedTemplateData(t *testing.T, ctx context.Context, cfg models.JSONMap) map[string]any {
	t.Helper()

	sealed, _ := cfg["sealedTemplateData"].(string)

	var secrets *credentials.JobSecrets

	data, err := secrets.OpenTemplateData(ctx, "", sealed, cfg["templateData"])
	require.NoError(t, err)

	opened, ok := data.(map[string]any)
	require.True(t, ok, "template data must decode as a map, got %T", data)

	return opened
}

// sealedWorld is an auth service whose email links are sealed under a real
// master key, as in production (spec 2026-12-18-14).
type sealedWorld struct {
	svc     *Service
	db      db.Service
	ctx     context.Context //nolint:containedctx // test fixture
	secrets *credentials.JobSecrets
}

func newSealedWorld(t *testing.T) *sealedWorld {
	t.Helper()

	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://127.0.0.1:4000"},
		Auth: config.AuthConfig{
			Keys:                     signingkeys.Static([]byte("test-jwt-secret")),
			AccessTokenExpiry:        time.Hour,
			RefreshTokenExpiry:       7 * 24 * time.Hour,
			RegistrationEmailPattern: ".*",
		},
	}
	svc, dbSvc, ctx := setupAuthTestServiceWithJobs(t, cfg)

	kek := make([]byte, 32)
	_, err := rand.Read(kek)
	require.NoError(t, err)

	org, err := credentials.NewService(kek, credentials.NewParamStore(dbSvc))
	require.NoError(t, err)

	system, err := credentials.NewSystemSealer(kek, dbSvc)
	require.NoError(t, err)

	secrets := credentials.NewJobSecrets(org, system)
	svc.SetJobSecrets(secrets)

	return &sealedWorld{svc: svc, db: dbSvc, ctx: ctx, secrets: secrets}
}

// lastEmail returns the raw stored config of the newest email job with
// template, and its template data as the email job opens it.
func (w *sealedWorld) lastEmail(t *testing.T, template string) (string, map[string]any) {
	t.Helper()

	jobs, err := w.db.ListJobs(w.ctx, nil, 0)
	require.NoError(t, err)

	for _, job := range jobs {
		if name, _ := job.Config["template"].(string); name != template {
			continue
		}

		var raw string
		require.NoError(t, w.db.DB().NewRaw("SELECT config FROM jobs WHERE uid = ?", job.UID).Scan(w.ctx, &raw))

		orgUID := ""
		if job.OrganizationUID != nil {
			orgUID = *job.OrganizationUID
		}

		sealed, _ := job.Config["sealedTemplateData"].(string)
		require.NotEmpty(t, sealed, "the link travels sealed")
		require.False(t, credentials.IsPlaintextEnvelope(sealed), "a master key seals for real")

		data, err := w.secrets.OpenTemplateData(w.ctx, orgUID, sealed, job.Config["templateData"])
		require.NoError(t, err)

		opened, ok := data.(map[string]any)
		require.True(t, ok)

		return raw, opened
	}

	require.Failf(t, "no email job", "template %s", template)

	return "", nil
}

// linkToken is the last path segment of a link.
func linkToken(t *testing.T, link any) string {
	t.Helper()

	url, _ := link.(string)
	require.NotEmpty(t, url)

	return url[strings.LastIndex(url, "/")+1:]
}

// TestPasswordResetLinkIsSealedInTheEmailJob: the stored job holds no reset
// token, and the link the job renders resets the password.
func TestPasswordResetLinkIsSealedInTheEmailJob(t *testing.T) {
	t.Parallel()

	w := newSealedWorld(t)

	user := models.NewUser("sealed-reset@acme.com")
	hash := "$plaintext$old-password-123"
	user.PasswordHash = &hash
	require.NoError(t, w.db.CreateUser(w.ctx, user))

	_, err := w.svc.RequestPasswordReset(w.ctx, RequestPasswordResetRequest{Email: user.Email}, "")
	require.NoError(t, err)

	raw, data := w.lastEmail(t, "password-reset.html")
	token := linkToken(t, data["ResetURL"])
	require.NotContains(t, raw, token, "the stored job must not hold the reset token")
	require.NotContains(t, raw, "reset-password/")

	_, err = w.svc.ResetPassword(w.ctx, ResetPasswordRequest{Token: token, Password: "new-password-456"})
	require.NoError(t, err, "the link the job renders works")
}

// TestRegistrationLinkIsSealedInTheEmailJob: the stored job holds no
// confirmation token, and the link the job renders confirms the account.
func TestRegistrationLinkIsSealedInTheEmailJob(t *testing.T) {
	t.Parallel()

	w := newSealedWorld(t)

	_, err := w.svc.Register(w.ctx, RegisterRequest{
		Name: "Sealed", Email: "sealed-signup@acme.com", Password: "supersecret123",
	})
	require.NoError(t, err)

	raw, data := w.lastEmail(t, "registration.html")
	token := linkToken(t, data["ConfirmURL"])
	require.NotContains(t, raw, token, "the stored job must not hold the confirmation token")

	resp, err := w.svc.ConfirmRegistration(w.ctx, token)
	require.NoError(t, err, "the link the job renders works")
	require.NotEmpty(t, resp.AccessToken)
}

// TestInvitationLinkIsSealedInTheEmailJob: the org's job holds no invitation
// token (sealed under the org key), its readable values stay readable, and
// the link the job renders accepts the invitation.
func TestInvitationLinkIsSealedInTheEmailJob(t *testing.T) {
	t.Parallel()

	w := newSealedWorld(t)

	org := models.NewOrganization("sealed-invite", "Acme")
	require.NoError(t, w.db.CreateOrganization(w.ctx, org))

	inviter := models.NewUser("sealed-owner@acme.com")
	require.NoError(t, w.db.CreateUser(w.ctx, inviter))
	require.NoError(t, w.db.CreateOrganizationMember(
		w.ctx, models.NewOrganizationMember(org.UID, inviter.UID, models.MemberRoleOwner)))

	invite, err := w.svc.CreateInvitation(w.ctx, org.Slug, inviter.UID, InviteRequest{
		Email: "sealed-invitee@acme.com", Role: string(models.MemberRoleAdmin), ExpiresIn: "24h", App: "dash0",
	})
	require.NoError(t, err)

	raw, data := w.lastEmail(t, "invitation.html")
	require.NotContains(t, raw, invite.Token, "the stored job must not hold the invitation token")
	require.Contains(t, raw, `"Role":"admin"`, "the readable values stay in the job config")
	require.Equal(t, invite.InviteURL, data["InviteURL"])

	resp, err := w.svc.AcceptInvite(w.ctx, AcceptInviteRequest{
		Token: linkToken(t, data["InviteURL"]), Name: "Invitee", Password: "testpass1234",
	}, "")
	require.NoError(t, err, "the link the job renders works")
	require.Equal(t, org.Slug, resp.Organization.Slug)
}

// TestContactVerificationCodeIsSealedInTheEmailJob: the code, stored hashed
// on the contact, is not in the job config either.
func TestContactVerificationCodeIsSealedInTheEmailJob(t *testing.T) {
	t.Parallel()

	w := newSealedWorld(t)

	user := models.NewUser("sealed-contact@acme.com")
	require.NoError(t, w.db.CreateUser(w.ctx, user))

	const code = "918273"

	require.NoError(t, w.svc.SendContactVerificationCode(w.ctx, user, "", "pager@acme.com", code))

	raw, data := w.lastEmail(t, email.TemplateContactVerifyCode)
	require.NotContains(t, raw, code)
	require.Contains(t, raw, user.Email, "the readable values stay in the job config")
	require.Equal(t, code, data["Code"])
}

// TestSecretEmailNotQueuedWhenSealingFails: a sealing failure queues nothing,
// rather than the link in clear.
func TestSecretEmailNotQueuedWhenSealingFails(t *testing.T) {
	t.Parallel()

	w := newSealedWorld(t)

	kek := make([]byte, 32)
	_, err := rand.Read(kek)
	require.NoError(t, err)

	broken, err := credentials.NewSystemSealer(kek, failingSystemParams{})
	require.NoError(t, err)
	w.svc.SetJobSecrets(credentials.NewJobSecrets(nil, broken))

	queued := w.svc.enqueueSecretEmail(w.ctx, "", "someone@acme.com", "registration.html",
		i18n.New("", ""), nil, map[string]any{"ConfirmURL": "https://acme.example/x"})
	require.False(t, queued)

	jobs, err := w.db.ListJobs(w.ctx, nil, 0)
	require.NoError(t, err)
	require.Empty(t, jobs)
}

var errSystemParamsDown = errors.New("system parameters unavailable")

// failingSystemParams is a system parameter store that always fails.
type failingSystemParams struct{}

func (failingSystemParams) GetSystemParameter(context.Context, string) (*models.Parameter, error) {
	return nil, errSystemParamsDown
}

func (failingSystemParams) GetOrCreateSystemParameter(
	context.Context, string, any, bool,
) (*models.Parameter, bool, error) {
	return nil, false, errSystemParamsDown
}
