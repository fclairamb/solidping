package integrations_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

func wahaHappySettings() map[string]any {
	return map[string]any{
		"server_url": "https://waha.example.com",
		"api_key":    "waha-secret-key",
		"chat_id":    "+33 6 12 34 56 78",
	}
}

func TestWahaValidationAndNormalization(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, _, _, org := setupEncryptedIntegrationsService(t)
	ctx := t.Context()

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "waha",
		Name:     "WhatsApp",
		Settings: wahaHappySettings(),
	})
	r.NoError(err)

	// Normalized on create: bare number → @c.us, session defaulted, api_key
	// advertised as private and never echoed back.
	r.Equal("33612345678@c.us", created.Settings["chat_id"])
	r.Equal("default", created.Settings["session"])
	r.Equal("https://waha.example.com", created.Settings["server_url"])
	r.NotContains(created.Settings, "api_key")
	r.Contains(created.SettingsPrivateKeys, "api_key")

	invalid := []struct {
		name     string
		settings map[string]any
	}{
		{"missing server_url", map[string]any{"chat_id": "+33612345678"}},
		{"invalid chat_id", map[string]any{"server_url": "https://waha.example.com", "chat_id": "x@y"}},
		{
			"channel rejected",
			map[string]any{"server_url": "https://waha.example.com", "chat_id": "12036316998084335@newsletter"},
		},
		{"non-string chat_id", map[string]any{"server_url": "https://waha.example.com", "chat_id": 33612345678}},
		{
			"invalid session",
			map[string]any{"server_url": "https://waha.example.com", "chat_id": "+33612345678", "session": "bad session!"},
		},
	}

	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			_, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
				Type:     "waha",
				Name:     "Bad WAHA",
				Settings: tt.settings,
			})
			r.ErrorIs(err, integrations.ErrInvalidSettings)
		})
	}
}

func TestWahaAPIKeyEncryptedAtRestAndPreservedOnPatch(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, dbSvc, creds, org := setupEncryptedIntegrationsService(t)
	ctx := t.Context()

	const key = "waha-secret-key"

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "waha",
		Name:     "WhatsApp",
		Settings: wahaHappySettings(),
	})
	r.NoError(err)

	row, err := dbSvc.GetChannel(ctx, created.UID)
	r.NoError(err)
	r.NotContains(row.Settings, "api_key", "the API key must never sit in the public settings column")
	r.NotNil(row.SettingsPrivate)
	r.False(credentials.IsPlaintextEnvelope(*row.SettingsPrivate))
	r.NotContains(*row.SettingsPrivate, key)

	private, err := creds.DecryptForOrg(ctx, org.UID, *row.SettingsPrivate)
	r.NoError(err)
	r.Equal(key, private["api_key"])

	// PATCH a bare number and omit api_key: chat_id normalizes, the stored key
	// survives.
	updated, err := svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{
		Settings: map[string]any{
			"server_url": "https://waha.example.com",
			"chat_id":    "+1 (555) 123-4567",
			"session":    "ops",
		},
	})
	r.NoError(err)
	r.Equal("15551234567@c.us", updated.Settings["chat_id"])
	r.Equal("ops", updated.Settings["session"])
	r.NotContains(updated.Settings, "api_key")

	after, err := dbSvc.GetChannel(ctx, created.UID)
	r.NoError(err)
	r.NotNil(after.SettingsPrivate)
	afterPrivate, err := creds.DecryptForOrg(ctx, org.UID, *after.SettingsPrivate)
	r.NoError(err)
	r.Equal(key, afterPrivate["api_key"])
}

func TestWahaPatchRejectsInvalidMergedSettings(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, _, _, org := setupEncryptedIntegrationsService(t)
	ctx := t.Context()

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "waha",
		Name:     "WhatsApp",
		Settings: wahaHappySettings(),
	})
	r.NoError(err)

	for _, patch := range []map[string]any{
		{"server_url": "https://waha.example.com", "chat_id": ""},
		{"server_url": "https://waha.example.com", "chat_id": "12345"},
		{"server_url": "https://waha.example.com", "chat_id": nil},
		{"server_url": "https://waha.example.com", "chat_id": "+33612345678", "session": "bad session!"},
		{"chat_id": "+33612345678"}, // server_url dropped by PATCH replace semantics
	} {
		_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{
			Settings: patch,
		})
		r.ErrorIs(err, integrations.ErrInvalidSettings)
	}

	still, err := svc.GetIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.Equal("33612345678@c.us", still.Settings["chat_id"])
	r.Equal("default", still.Settings["session"])
}

func TestWahaSenderURLGuardOnCreateAndPatch(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	guard := egress.New(false)
	svc, org, ctx := newGuardedSenderURLSvc(t, guard)

	_, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "waha",
		Name:     "Internal WAHA",
		Settings: map[string]any{"server_url": "http://169.254.169.254", "chat_id": "+33612345678"},
	})
	r.ErrorIs(err, integrations.ErrInvalidSettings)

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "waha",
		Name:     "Public WAHA",
		Settings: map[string]any{"server_url": "https://waha.example.com", "chat_id": "+33612345678"},
	})
	r.NoError(err)

	_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{
		Settings: map[string]any{"server_url": "http://127.0.0.1:3000", "chat_id": "+33612345678"},
	})
	r.ErrorIs(err, integrations.ErrInvalidSettings)
}

func TestWahaTestIntegrationReportsSessionConfigurationError(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	var gotPath string
	var gotKey string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotPath = req.URL.Path
		gotKey = req.Header.Get("X-Api-Key")
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &gotBody)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Session default is not working (status STOPPED)"}`))
	}))
	t.Cleanup(srv.Close)

	svc, _, _, org := setupEncryptedIntegrationsService(t)
	ctx := t.Context()

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "waha",
		Name: "WhatsApp",
		Settings: map[string]any{
			"server_url": srv.URL,
			"api_key":    "waha-test-key",
			"chat_id":    "+33 6 12 34 56 78",
		},
	})
	r.NoError(err)

	result, err := svc.TestIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.NotNil(result)
	r.False(result.Success)
	r.Equal(integrations.TestResultCodeMisconfigured, result.Code)
	r.Equal("WhatsApp session", result.MissingSetting)
	r.Contains(result.Error, "scan the QR code")
	r.Equal("/api/sendText", gotPath)
	r.Equal("waha-test-key", gotKey)
	r.Equal("default", gotBody["session"])
	r.Equal("33612345678@c.us", gotBody["chatId"])
}

func TestWahaTestIntegrationSucceedsAgainstFakeServer(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotPath = req.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"msg-1"}`))
	}))
	t.Cleanup(srv.Close)

	svc, _, _, org := setupEncryptedIntegrationsService(t)
	ctx := t.Context()

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "waha",
		Name: "WhatsApp",
		Settings: map[string]any{
			"server_url": srv.URL,
			"chat_id":    "12036316998084335@g.us",
		},
	})
	r.NoError(err)

	result, err := svc.TestIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.NotNil(result)
	r.True(result.Success, "test notification should succeed: %+v", result)
	r.Equal("/api/sendText", gotPath)
}
