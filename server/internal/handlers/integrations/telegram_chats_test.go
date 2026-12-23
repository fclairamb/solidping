package integrations_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

const chatsTestToken = "123456789:AAfake-token-for-tests-0000000000000"

// fakeTelegram answers each Bot API method with a fixed status and body, and
// records the paths it was called on.
type fakeTelegram struct {
	server  *httptest.Server
	mu      sync.Mutex
	paths   []string
	answers map[string]fakeAnswer
}

type fakeAnswer struct {
	status int
	body   string
}

func newFakeTelegram(t *testing.T, answers map[string]fakeAnswer) *fakeTelegram {
	t.Helper()

	fake := &fakeTelegram{answers: answers}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fake.mu.Lock()
		fake.paths = append(fake.paths, req.URL.Path)
		fake.mu.Unlock()

		_, _ = io.Copy(io.Discard, req.Body)

		method := req.URL.Path[strings.LastIndex(req.URL.Path, "/")+1:]
		answer, ok := fake.answers[method]

		if !ok {
			answer = fakeAnswer{http.StatusNotFound, `{"ok":false,"error_code":404,"description":"Not Found"}`}
		}

		w.WriteHeader(answer.status)
		_, _ = io.WriteString(w, answer.body)
	}))
	t.Cleanup(fake.server.Close)

	return fake
}

func (f *fakeTelegram) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.paths...)
}

// newTelegramService is a service whose Bot API is at baseURL, with one saved
// telegram-bot integration.
func newTelegramService(
	t *testing.T, baseURL string,
) (*integrations.Service, *config.Config, *models.Organization, string) {
	t.Helper()

	_, dbSvc, creds, org := setupEncryptedIntegrationsService(t)

	cfg := &config.Config{}
	cfg.Telegram.BaseURL = baseURL
	cfg.EnableLivePolicy()

	svc := integrations.NewService(dbSvc, creds, nil, cfg)

	created, err := svc.CreateIntegration(t.Context(), org.Slug, integrations.CreateIntegrationRequest{
		Type: "telegram-bot", Name: "tg",
		Settings: map[string]any{"bot_token": chatsTestToken, "chat_id": "-100200300"},
	})
	require.NoError(t, err)

	return svc, cfg, org, created.UID
}

func TestTestIntegration_TelegramCodes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{
			"chat is a bot", http.StatusForbidden,
			`{"ok":false,"error_code":403,"description":"Forbidden: the bot can't send messages to the bot"}`,
			integrations.TestResultCodeTelegramChatIsBot,
		},
		{
			"chat not found", http.StatusBadRequest,
			`{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`,
			integrations.TestResultCodeTelegramChatNotFound,
		},
		{
			"blocked", http.StatusForbidden,
			`{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`,
			integrations.TestResultCodeTelegramBotBlocked,
		},
		{
			"unauthorized", http.StatusUnauthorized,
			`{"ok":false,"error_code":401,"description":"Unauthorized"}`,
			integrations.TestResultCodeTelegramUnauthorized,
		},
		{
			"rate limited", http.StatusTooManyRequests,
			`{"ok":false,"error_code":429,"description":"Too Many Requests"}`,
			integrations.TestResultCodeTelegramRateLimited,
		},
		{
			"unclassified 400", http.StatusBadRequest,
			`{"ok":false,"error_code":400,"description":"Bad Request: something else"}`,
			"",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			fake := newFakeTelegram(t, map[string]fakeAnswer{"sendMessage": {tc.status, tc.body}})
			svc, _, org, uid := newTelegramService(t, fake.server.URL)

			result, err := svc.TestIntegration(t.Context(), org.Slug, uid)
			r.NoError(err)
			r.False(result.Success)
			r.Equal(tc.code, result.Code)
			r.Contains(result.Error, "sending telegram message")
		})
	}
}

func TestTestIntegration_TelegramUnreachable(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()

	svc, _, org, uid := newTelegramService(t, server.URL)

	result, err := svc.TestIntegration(t.Context(), org.Slug, uid)
	r.NoError(err)
	r.False(result.Success)
	r.Equal(integrations.TestResultCodeTelegramUnreachable, result.Code)
	r.NotContains(result.Error, chatsTestToken)
}

const chatsGetMe = `{"ok":true,"result":{"id":1,"is_bot":true,"username":"acme_alerts_bot"}}`

func TestFindTelegramChats(t *testing.T) {
	t.Parallel()

	fake := newFakeTelegram(t, map[string]fakeAnswer{
		"getMe": {http.StatusOK, chatsGetMe},
		"getUpdates": {http.StatusOK, `{"ok":true,"result":[{"update_id":1,
"message":{"message_id":1,"chat":{"id":-100200300,"type":"supergroup","title":"Acme on-call"}}}]}`},
	})
	svc, _, org, uid := newTelegramService(t, fake.server.URL)

	const typedToken = "987654321:BBfake-token-for-tests-1111111111111"

	t.Run("typed token", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		result, err := svc.FindTelegramChats(t.Context(), org.Slug, &integrations.TelegramChatsRequest{
			Settings: map[string]any{"bot_token": " " + typedToken + " "},
		})
		r.NoError(err)
		r.True(result.Success, result.Error)
		r.Equal("acme_alerts_bot", result.BotUsername)
		r.Len(result.Chats, 1)
		r.Equal("-100200300", result.Chats[0].ID)
		r.Equal("Acme on-call", result.Chats[0].Title)
		r.Contains(fake.calls(), "/bot"+typedToken+"/getUpdates")
	})

	t.Run("stored token", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		result, err := svc.FindTelegramChats(t.Context(), org.Slug, &integrations.TelegramChatsRequest{
			Settings: map[string]any{"bot_token": ""}, IntegrationUID: uid,
		})
		r.NoError(err)
		r.True(result.Success, result.Error)
		r.Contains(fake.calls(), "/bot"+chatsTestToken+"/getUpdates")
	})

	t.Run("no token at all", func(t *testing.T) {
		t.Parallel()

		_, err := svc.FindTelegramChats(t.Context(), org.Slug, &integrations.TelegramChatsRequest{})
		require.ErrorIs(t, err, integrations.ErrInvalidSettings)
	})

	t.Run("a token of another shape is never sent", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		result, err := svc.FindTelegramChats(t.Context(), org.Slug, &integrations.TelegramChatsRequest{
			Settings: map[string]any{"bot_token": "../etc"},
		})
		r.NoError(err)
		r.False(result.Success)
		r.Equal(integrations.TestResultCodeTelegramUnauthorized, result.Code)
		r.NotContains(result.Error, "../etc")
	})

	t.Run("unknown organization", func(t *testing.T) {
		t.Parallel()

		_, err := svc.FindTelegramChats(t.Context(), "no-such-org", &integrations.TelegramChatsRequest{
			Settings: map[string]any{"bot_token": typedToken},
		})
		require.ErrorIs(t, err, integrations.ErrOrganizationNotFound)
	})
}

// No chat answers an empty list, not an absent one.
func TestFindTelegramChats_NoChat(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake := newFakeTelegram(t, map[string]fakeAnswer{
		"getMe":      {http.StatusOK, chatsGetMe},
		"getUpdates": {http.StatusOK, `{"ok":true,"result":[]}`},
	})
	svc, _, org, uid := newTelegramService(t, fake.server.URL)

	result, err := svc.FindTelegramChats(t.Context(), org.Slug,
		&integrations.TelegramChatsRequest{IntegrationUID: uid})
	r.NoError(err)

	raw, err := json.Marshal(result)
	r.NoError(err)
	r.JSONEq(`{"success":true,"botUsername":"acme_alerts_bot","chats":[]}`, string(raw))
}

func TestFindTelegramChats_BotAPIFailures(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		answers map[string]fakeAnswer
		code    string
	}{
		{
			"bad token",
			map[string]fakeAnswer{
				"getMe": {http.StatusUnauthorized, `{"ok":false,"error_code":401,"description":"Unauthorized"}`},
			},
			integrations.TestResultCodeTelegramUnauthorized,
		},
		{
			"webhook set",
			map[string]fakeAnswer{
				"getMe": {http.StatusOK, chatsGetMe},
				"getUpdates": {
					http.StatusConflict,
					`{"ok":false,"error_code":409,"description":"Conflict: can't use getUpdates method while webhook is active"}`,
				},
			},
			integrations.TestResultCodeTelegramWebhookActive,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			fake := newFakeTelegram(t, tc.answers)
			svc, _, org, uid := newTelegramService(t, fake.server.URL)

			result, err := svc.FindTelegramChats(t.Context(), org.Slug,
				&integrations.TelegramChatsRequest{IntegrationUID: uid})
			r.NoError(err)
			r.False(result.Success)
			r.Equal(tc.code, result.Code)
			r.NotEmpty(result.Error)
			r.NotContains(result.Error, chatsTestToken)

			for _, path := range fake.calls() {
				r.NotContains(path, "deleteWebhook")
			}
		})
	}
}

func TestFindTelegramChats_Refusals(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	svc, cfg, org, uid := newTelegramService(t, "http://127.0.0.1:1")

	webhook, err := svc.CreateIntegration(t.Context(), org.Slug, integrations.CreateIntegrationRequest{
		Type: "webhook", Name: "hook", Settings: map[string]any{"url": "https://hooks.acme.com/x"},
	})
	r.NoError(err)

	_, err = svc.FindTelegramChats(t.Context(), org.Slug, &integrations.TelegramChatsRequest{
		IntegrationUID: webhook.UID, Settings: map[string]any{"bot_token": chatsTestToken},
	})
	r.ErrorIs(err, integrations.ErrInvalidConnectionType)

	cfg.PublishPolicy(&config.PolicySnapshot{IntegrationsDisabled: []string{"telegram-bot"}})
	_, err = svc.FindTelegramChats(t.Context(), org.Slug,
		&integrations.TelegramChatsRequest{IntegrationUID: uid})
	r.ErrorIs(err, integrations.ErrIntegrationTypeDisabled)
}

// The handler answers 404 for an integration of another organization of the
// same instance, and 422 for a body that is not JSON.
func TestFindTelegramChats_Handler(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newHandlerTestEnv(t)
	handler := integrations.NewHandler(env.svc, &config.Config{})
	env.router.NewGroup("/api/v1/orgs/:org/integrations/telegram-bot").POST("/find-chats", handler.FindTelegramChats)

	other := models.NewOrganization("other-org", "Other Org")
	r.NoError(env.db.CreateOrganization(t.Context(), other))

	foreign := models.NewIntegration(other.UID, models.ConnectionTypeTelegramBot, "theirs")
	r.NoError(env.db.CreateChannel(t.Context(), foreign))

	post := func(body string) (int, string) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
			"/api/v1/orgs/"+env.org.Slug+"/integrations/telegram-bot/find-chats", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		env.router.ServeHTTP(rec, req)

		return rec.Code, rec.Body.String()
	}

	status, body := post(`{"integrationUid":"` + foreign.UID + `"}`)
	r.Equal(http.StatusNotFound, status, body)

	status, body = post(`{`)
	r.Equal(http.StatusUnprocessableEntity, status, body)

	status, body = post(`{"settings":{"bot_token":"nope"}}`)
	r.Equal(http.StatusOK, status, body)
	r.Contains(body, integrations.TestResultCodeTelegramUnauthorized)
}
