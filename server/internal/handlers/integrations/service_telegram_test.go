package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

// The happy-path settings map for a telegram-bot connection. bot_token is the
// secret (settings_private); everything else is public.
func telegramBotHappySettings() map[string]any {
	return map[string]any{
		"bot_token": "123456789:AAfake-token-for-tests-0000000000000",
		"chat_id":   "-100200300",
		"thread_id": float64(5),
		"format":    "html",
		"silent":    false,
	}
}

// TestTelegramBotValidation tests validateTelegramBotSettings through the
// create path: the happy map is accepted, and each malformed variant is
// rejected with ErrInvalidSettings before anything is persisted.
func TestTelegramBotValidation(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, _, _, org := setupEncryptedIntegrationsService(t)
	ctx := t.Context()

	const validToken = "123456789:AAfake-token-for-tests-0000000000000"

	tests := []struct {
		name     string
		settings map[string]any
	}{
		{
			name: "bad token shape",
			settings: map[string]any{
				"bot_token": "not-a-telegram-token",
				"chat_id":   "-100200300",
			},
		},
		{
			name: "token too short",
			settings: map[string]any{
				"bot_token": "123456789:AAshort",
				"chat_id":   "-100200300",
			},
		},
		{
			name: "non-string token",
			settings: map[string]any{
				"bot_token": 123456,
				"chat_id":   "-100200300",
			},
		},
		{
			name: "bad chat_id",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "not a chat id!",
			},
		},
		{
			name: "chat_id letters without @",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "abcdef",
			},
		},
		{
			name: "chat_id negative @name",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "-@acmeops",
			},
		},
		{
			name: "chat_id @name too short",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "@ab",
			},
		},
		{
			name: "chat_id @name starting with a digit",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "@1acmeops",
			},
		},
		{
			name: "non-string chat_id",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   -100,
			},
		},
		{
			name: "negative thread_id",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "-100200300",
				"thread_id": float64(-3),
			},
		},
		{
			name: "non-integer thread_id",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "-100200300",
				"thread_id": 1.5,
			},
		},
		{
			name: "non-numeric thread_id",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "-100200300",
				"thread_id": "5",
			},
		},
		{
			name: "bad format",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "-100200300",
				"format":    "markdown",
			},
		},
		{
			name: "non-bool silent",
			settings: map[string]any{
				"bot_token": validToken,
				"chat_id":   "-100200300",
				"silent":    "yes",
			},
		},
		{
			name: "non-bool show_context",
			settings: map[string]any{
				"bot_token":    validToken,
				"chat_id":      "-100200300",
				"show_context": "no",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
				Type:     "telegram-bot",
				Name:     "Telegram Bot",
				Settings: tt.settings,
			})
			r.ErrorIs(err, integrations.ErrInvalidSettings)
		})
	}

	// The happy map is accepted.
	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "telegram-bot",
		Name:     "Telegram Bot",
		Settings: telegramBotHappySettings(),
	})
	r.NoError(err)

	// Public (non-secret) fields stay visible so the edit form can render them.
	r.Equal("-100200300", created.Settings["chat_id"])
	r.InDelta(5.0, created.Settings["thread_id"], 0)
	r.Equal("html", created.Settings["format"])

	// A public channel by @username, with the context lines turned off.
	channel := telegramBotHappySettings()
	channel["chat_id"] = "@acme_ops"
	channel["show_context"] = false
	created, err = svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "telegram-bot",
		Name:     "Telegram channel",
		Settings: channel,
	})
	r.NoError(err)
	r.Equal("@acme_ops", created.Settings["chat_id"])
	r.Equal(false, created.Settings["show_context"])
}

// TestTelegramBotBotTokenEncryptedAtRestAndMasked mirrors
// matrix_secret_test.go: bot_token must land in settings_private encrypted
// (real AES-256-GCM envelope), never in the public settings column, and must
// never be echoed by any API response.
func TestTelegramBotBotTokenEncryptedAtRestAndMasked(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, dbSvc, creds, org := setupEncryptedIntegrationsService(t)
	ctx := t.Context()

	const token = "123456789:AAfake-token-for-tests-0000000000000"

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type:     "telegram-bot",
		Name:     "Telegram Bot",
		Settings: telegramBotHappySettings(),
	})
	r.NoError(err)

	// Negative: the API response never echoes the token, but advertises it.
	r.NotContains(created.Settings, "bot_token", "the bot token must never be in an API response")
	r.Contains(created.SettingsPrivateKeys, "bot_token")

	// GET must not leak it either.
	got, err := svc.GetIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.NotContains(got.Settings, "bot_token", "GET must not leak the token")
	r.Contains(got.SettingsPrivateKeys, "bot_token")

	// The stored PUBLIC column must not carry the token — it lives encrypted
	// in settings_private as a real AES-256-GCM ciphertext.
	row, err := dbSvc.GetChannel(ctx, created.UID)
	r.NoError(err)
	r.NotContains(row.Settings, "bot_token", "the public settings column must never carry the token")
	r.NotNil(row.SettingsPrivate)
	r.False(credentials.IsPlaintextEnvelope(*row.SettingsPrivate),
		"a configured master key must produce a real encrypted envelope, not the plaintext fallback")
	r.NotContains(*row.SettingsPrivate, token, "the raw token must never appear in the stored ciphertext")

	// Positive control: the token round-trips back to its real value.
	private, err := creds.DecryptForOrg(ctx, org.UID, *row.SettingsPrivate)
	r.NoError(err)
	r.Equal(token, private["bot_token"], "the connection must still hold its real access token")

	// PATCH omitting the token preserves the encrypted value.
	_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{
		Settings: map[string]any{
			"chat_id": "-100200300",
		},
	})
	r.NoError(err)

	after, err := dbSvc.GetChannel(ctx, created.UID)
	r.NoError(err)
	r.NotNil(after.SettingsPrivate, "PATCH without the token must not wipe the stored credential")
	afterPrivate, err := creds.DecryptForOrg(ctx, org.UID, *after.SettingsPrivate)
	r.NoError(err)
	r.Equal(token, afterPrivate["bot_token"], "the round-trip must not lose the token")
}
