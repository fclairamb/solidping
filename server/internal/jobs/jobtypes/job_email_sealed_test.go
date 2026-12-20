package jobtypes

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// memParams is an in-memory store for both the system DEK
// (credentials.SystemParameterDB) and the per-org DEKs (credentials.DEKStore).
type memParams struct {
	mu   sync.Mutex
	rows map[string]models.JSONMap
	orgs map[string][]byte
}

func newMemParams() *memParams {
	return &memParams{rows: map[string]models.JSONMap{}, orgs: map[string][]byte{}}
}

func (m *memParams) GetSystemParameter(_ context.Context, key string) (*models.Parameter, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	value, ok := m.rows[key]
	if !ok {
		return nil, nil //nolint:nilnil // mirrors the db.Service contract
	}

	return &models.Parameter{Key: key, Value: value}, nil
}

func (m *memParams) GetOrCreateSystemParameter(
	_ context.Context, key string, value any, _ bool,
) (*models.Parameter, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.rows[key]; ok {
		return &models.Parameter{Key: key, Value: existing}, false, nil
	}

	m.rows[key] = models.ParameterValue(value)

	return &models.Parameter{Key: key, Value: m.rows[key]}, true, nil
}

func (m *memParams) LoadDEK(_ context.Context, orgUID string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	value, ok := m.orgs[orgUID]

	return value, ok, nil
}

func (m *memParams) SaveDEK(_ context.Context, orgUID string, wrapped []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.orgs[orgUID] = wrapped

	return nil
}

// newJobSecrets builds a job secrets service over a fresh key and its own
// in-memory key rows.
func newJobSecrets(t *testing.T) *credentials.JobSecrets {
	t.Helper()

	kek := make([]byte, 32)
	_, err := rand.Read(kek)
	require.NoError(t, err)

	params := newMemParams()

	org, err := credentials.NewService(kek, params)
	require.NoError(t, err)

	system, err := credentials.NewSystemSealer(kek, params)
	require.NoError(t, err)

	return credentials.NewJobSecrets(org, system)
}

// sealedEmailRun builds an email job run from the JSON config an enqueuer
// would store, with url sealed for orgUID.
func sealedEmailRun(
	t *testing.T, secrets *credentials.JobSecrets, orgUID, template, key, url string, data map[string]any,
) *EmailJobRun {
	t.Helper()

	sealed, err := secrets.Seal(t.Context(), orgUID, map[string]any{key: url})
	require.NoError(t, err)

	raw, err := json.Marshal(EmailJobConfig{
		To: []string{"someone@acme.com"}, Template: template,
		TemplateData: data, SealedTemplateData: sealed,
	})
	require.NoError(t, err)
	require.NotContains(t, string(raw), url, "the stored config must not hold the link")

	runner, err := (&EmailJobDefinition{}).CreateJobRun(raw)
	require.NoError(t, err)

	run, ok := runner.(*EmailJobRun)
	require.True(t, ok)

	return run
}

func sealedJobContext(
	t *testing.T, secrets *credentials.JobSecrets, orgUID string, sender email.Sender,
) *jobdef.JobContext {
	t.Helper()

	formatter, err := email.NewFormatter()
	require.NoError(t, err)

	jctx := &jobdef.JobContext{
		Job:    &models.Job{UID: "job-uid", Output: models.JSONMap{}},
		Logger: slog.Default(),
		Services: &services.Registry{
			EmailSender: sender, EmailFormatter: formatter, JobSecrets: secrets,
		},
	}

	if orgUID != "" {
		jctx.OrganizationUID = &orgUID
	}

	return jctx
}

// TestEmailJobOpensSealedLinks: the job renders the full link that only
// was only stored sealed, for a system job (system DEK) and an org job (org DEK).
func TestEmailJobOpensSealedLinks(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, orgUID, template, key string
		data                        map[string]any
	}{
		{name: "registration", template: "registration.html", key: "ConfirmURL"},
		{
			name: "password reset", template: "password-reset-sso.html", key: "ResetURL",
			data: map[string]any{"Providers": "Google"},
		},
		{
			name: "invitation", orgUID: "org-acme", template: "invitation.html", key: "InviteURL",
			data: map[string]any{"Role": "admin", "InviterName": "Alice", "ExpiresIn": "7 days"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			secrets := newJobSecrets(t)
			url := "https://acme.example/d/link/0123456789abcdef"
			run := sealedEmailRun(t, secrets, tc.orgUID, tc.template, tc.key, url, tc.data)
			sender := &mockSender{}

			require.NoError(t, run.Run(t.Context(), sealedJobContext(t, secrets, tc.orgUID, sender)))
			require.Len(t, sender.calls, 1)
			require.Contains(t, sender.calls[0].HTML, url)
			require.Contains(t, sender.calls[0].Text, url)

			if provider, ok := tc.data["Providers"].(string); ok {
				require.Contains(t, sender.calls[0].Text, provider, "the readable values still render")
			}
		})
	}
}

// TestEmailJobSealedLinkCannotBeOpened: a sealed value the process cannot
// open (another key, no job secrets service, unusable template data) fails
// the job for good and never sends a mail with a missing link.
func TestEmailJobSealedLinkCannotBeOpened(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		orgUID  string
		opener  func(t *testing.T) *credentials.JobSecrets
		badData bool
	}{
		{name: "system job, wrong key", opener: newJobSecrets},
		{name: "org job, wrong key", orgUID: "org-acme", opener: newJobSecrets},
		{name: "no job secrets service", opener: func(*testing.T) *credentials.JobSecrets { return nil }},
		{name: "template data not an object", opener: nil, badData: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sealer := newJobSecrets(t)
			run := sealedEmailRun(t, sealer, tc.orgUID, "registration.html", "ConfirmURL",
				"https://acme.example/d/confirm-registration/feedface", nil)

			opener := sealer
			if tc.opener != nil {
				opener = tc.opener(t)
			}

			if tc.badData {
				run.config.TemplateData = "not an object"
			}

			sender := &mockSender{}
			err := run.Run(t.Context(), sealedJobContext(t, opener, tc.orgUID, sender))

			require.ErrorIs(t, err, ErrEmailSealedData)
			require.True(t, jobdef.IsPermanent(err), "a retry cannot open it either")
			require.Empty(t, sender.calls, "no mail goes out without its link")
		})
	}
}
