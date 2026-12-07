package notifications

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/integrations/telegram"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// telegramBotFake is a fake Telegram Bot API: it captures every request
// (path + raw JSON body) and answers with a caller-configured status/body.
// One server per test, no shared state, safe under t.Parallel.
type telegramBotFake struct {
	mu       sync.Mutex
	paths    []string
	bodies   [][]byte
	status   int
	response string
}

func newTelegramBotFake(t *testing.T, status int, response string) (*telegramBotFake, string) {
	t.Helper()

	f := &telegramBotFake{status: status, response: response}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		f.mu.Lock()
		f.paths = append(f.paths, r.URL.Path)
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(f.response))
	}))
	t.Cleanup(srv.Close)

	return f, srv.URL
}

func (f *telegramBotFake) lastBody(t *testing.T) map[string]any {
	t.Helper()

	f.mu.Lock()
	defer f.mu.Unlock()

	require.NotEmpty(t, f.bodies)

	var body map[string]any
	require.NoError(t, json.Unmarshal(f.bodies[len(f.bodies)-1], &body))

	return body
}

// telegramBotSenderFor builds a sender whose client seam targets the fake.
func telegramBotSenderFor(baseURL string) *TelegramBotSender {
	return &TelegramBotSender{
		newClient: func(botToken, _ string) (*telegram.Client, error) {
			return telegram.NewClientWithBaseURL(botToken, baseURL)
		},
	}
}

func telegramBotPayload(settings models.JSONMap) *Payload {
	name := "API health"

	return &Payload{
		EventType: eventTypeIncidentCreated,
		Incident: &models.Incident{
			UID:          "018e4a2b-incident",
			Number:       42,
			StartedAt:    time.Now().Add(-5 * time.Minute),
			FailureCount: 3,
			Details:      models.JSONMap{"failure_reason": "unexpected status code 503"},
		},
		Check:      &models.Check{UID: "chk-1", Name: &name, Type: "http"},
		OrgSlug:    "acme",
		OrgName:    "Acme Inc",
		AppBaseURL: "https://solidping.acme.com",
		// Where the check sits: a chat alert spells these out.
		CheckGroupName: "Network",
		CheckGroupSlug: "network",
		CheckLabels:    map[string]string{"group": "network", "env": "prod"},
		Integration: &models.Integration{
			UID: "chan-1", OrganizationUID: "org-1",
			Type:     models.ConnectionTypeTelegramBot,
			Settings: settings,
		},
	}
}

func telegramBotSettingsMap() models.JSONMap {
	return models.JSONMap{
		"bot_token": "123456789:AAfake-token-for-tests-0000000000000",
		"chat_id":   "-100200300",
	}
}

// TestTelegramBotSender_EmojiPrefix locks the translation of the Mattermost
// title's Slack-style shortcode into real emoji: Telegram performs no
// substitution, so a leaked ":red_circle:" would render literally in the alert.
func TestTelegramBotSender_EmojiPrefix(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	sender := telegramBotSenderFor(addr)

	r.NoError(sender.Send(context.Background(), nil, telegramBotPayload(telegramBotSettingsMap())))

	text, ok := fake.lastBody(t)["text"].(string)
	r.True(ok)
	r.Contains(text, "🔴")
	r.NotContains(text, ":red_circle:")
}

// TestTelegramBotSender_ClientURLWiring goes through the REAL client
// constructor (no injected seam) and asserts the request lands on
// `/bot<token>/sendMessage` of the configured base URL. A swapped
// (baseURL, botToken) pair builds a malformed URL and no request is ever made —
// exactly the regression a seam that ignores its arguments cannot catch.
func TestTelegramBotSender_ClientURLWiring(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	settings := telegramBotSettingsMap()

	sender := &TelegramBotSender{} // nil seam: telegram.NewClientWithBaseURL
	jctx := &jobdef.JobContext{AppConfig: &config.Config{
		Telegram: config.TelegramConfig{BaseURL: addr},
	}}

	r.NoError(sender.Send(context.Background(), jctx, telegramBotPayload(settings)))

	fake.mu.Lock()
	defer fake.mu.Unlock()

	r.Len(fake.paths, 1)

	botToken, ok := settings["bot_token"].(string)
	r.True(ok)
	r.Equal("/bot"+botToken+"/sendMessage", fake.paths[0])
}

func TestTelegramBotSender_PayloadShape(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	settings := telegramBotSettingsMap()
	sender := telegramBotSenderFor(addr)

	err := sender.Send(t.Context(), &jobdef.JobContext{}, telegramBotPayload(settings))
	r.NoError(err)

	r.Len(fake.paths, 1)
	r.True(strings.HasPrefix(fake.paths[0], "/bot123456789:"), "the token rides in the path")
	r.True(strings.HasSuffix(fake.paths[0], "/sendMessage"))

	body := fake.lastBody(t)
	r.Equal("-100200300", body["chat_id"])
	r.Contains(body["text"], "API health")
	r.Equal("HTML", body["parse_mode"], "html is the default format")
	r.NotContains(body, "disable_notification", "silent defaults to false")
	r.NotContains(body, "message_thread_id", "thread_id 0/absent must be wire-omitted")
	r.Contains(body["text"],
		`<a href="https://solidping.acme.com/d/orgs/acme/incidents/018e4a2b-incident">View in SolidPing</a>`,
		"a public base URL gets a link to the incident")
	r.Contains(body["text"], "<b>Organization:</b> Acme Inc", "the org is named, not just its slug")
	r.Contains(body["text"], "<b>Group:</b> Network", "the check group is named")
	r.Contains(body["text"], "<b>Labels:</b> env=prod, group=network", "labels render sorted by key")
}

func TestTelegramBotSender_ThreadID(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	settings := telegramBotSettingsMap()
	settings["thread_id"] = float64(5)

	err := telegramBotSenderFor(addr).Send(t.Context(), &jobdef.JobContext{}, telegramBotPayload(settings))
	r.NoError(err)

	body := fake.lastBody(t)
	threadID, ok := body["message_thread_id"]
	if !ok {
		t.Fatal("message_thread_id missing from the payload")
	}

	r.InDelta(5.0, threadID, 0)
}

func TestTelegramBotSender_Silent(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	settings := telegramBotSettingsMap()
	settings["silent"] = true

	err := telegramBotSenderFor(addr).Send(t.Context(), &jobdef.JobContext{}, telegramBotPayload(settings))
	r.NoError(err)

	r.Equal(true, fake.lastBody(t)["disable_notification"])
}

func TestTelegramBotSender_PlainFormatOmitsParseMode(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	settings := telegramBotSettingsMap()
	settings["format"] = "plain"

	err := telegramBotSenderFor(addr).Send(t.Context(), &jobdef.JobContext{}, telegramBotPayload(settings))
	r.NoError(err)

	body := fake.lastBody(t)
	r.NotContains(body, "parse_mode", "plain format must not ask Telegram to parse entities")
	r.NotContains(body["text"], "<b>", "plain format must not carry HTML tags")
	r.Contains(body["text"], "API health")
	r.Contains(body["text"], "View in SolidPing: https://solidping.acme.com/d/orgs/acme/incidents/018e4a2b-incident")
}

func TestTelegramBotSender_HTMLEscaping(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	payload := telegramBotPayload(telegramBotSettingsMap())
	name := "A & B <script>"
	payload.Check.Name = &name
	// Group names and label values are user input too: Telegram rejects the
	// whole message when an entity fails to parse.
	payload.CheckGroupName = "R&D <ops>"
	payload.CheckLabels = map[string]string{"owner": "a&b"}

	err := telegramBotSenderFor(addr).Send(t.Context(), &jobdef.JobContext{}, payload)
	r.NoError(err)

	text, ok := fake.lastBody(t)["text"].(string)
	require.True(t, ok)
	r.Contains(text, "A &amp; B &lt;script&gt;", "untrusted interpolation must be escaped in HTML mode")
	r.Contains(text, "<b>Group:</b> R&amp;D &lt;ops&gt;", "the group name is escaped")
	r.Contains(text, "<b>Labels:</b> owner=a&amp;b", "label values are escaped")
}

func TestTelegramBotSender_TypedErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		resp    string
		wrapped error
	}{
		{
			name:    "unauthorized token",
			status:  http.StatusUnauthorized,
			resp:    `{"ok":false,"error_code":401,"description":"Unauthorized"}`,
			wrapped: telegram.ErrUnauthorized,
		},
		{
			name:    "chat not found",
			status:  http.StatusBadRequest,
			resp:    `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`,
			wrapped: telegram.ErrChatNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			_, addr := newTelegramBotFake(t, tt.status, tt.resp)

			err := telegramBotSenderFor(addr).
				Send(t.Context(), &jobdef.JobContext{}, telegramBotPayload(telegramBotSettingsMap()))
			r.ErrorIs(err, tt.wrapped, "the client's typed error class must surface as the send failure")
		})
	}
}

func TestTelegramBotSender_ConfigErrorsBeforeAnyRequest(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)

	tests := []struct {
		name     string
		settings models.JSONMap
		want     error
	}{
		{
			name:     "missing bot_token",
			settings: models.JSONMap{"chat_id": "-1"},
			want:     ErrTelegramBotTokenNotConfigured,
		},
		{
			name:     "blank bot_token",
			settings: models.JSONMap{"bot_token": "  ", "chat_id": "-1"},
			want:     ErrTelegramBotTokenNotConfigured,
		},
		{
			name:     "missing chat_id",
			settings: models.JSONMap{"bot_token": "123456789:AAfake-token-for-tests-0000000000000"},
			want:     ErrTelegramBotChatIDNotConfigured,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := telegramBotSenderFor(addr).Send(t.Context(), &jobdef.JobContext{}, telegramBotPayload(tt.settings))
			r.ErrorIs(err, tt.want)
		})
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	r.Empty(fake.paths, "config errors must be rejected before any request is made")
}

// The link is only added when it can open from another device: the default
// SP_SERVER_BASE_URL (http://localhost:4000) would send a dead link to a phone.
func TestTelegramBotSender_DashboardLinkNeedsPublicBaseURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		baseURL string
		want    string
	}{
		{"https://solidping.acme.com/", "https://solidping.acme.com"},
		{"http://10.0.0.5:4000", "http://10.0.0.5:4000"},
		{"", ""},
		{"http://localhost:4000", ""},
		{"http://LOCALHOST", ""},
		{"http://app.localhost:4000", ""},
		{"http://127.0.0.1:4000", ""},
		{"http://[::1]:4000", ""},
		{"http://0.0.0.0:4000", ""},
		{"not a url", ""},
	}

	for _, tt := range tests {
		t.Run(tt.baseURL, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, publicDashboardBaseURL(tt.baseURL))
		})
	}

	payload := telegramBotPayload(telegramBotSettingsMap())
	payload.AppBaseURL = "http://localhost:4000"
	require.NotContains(t, (&TelegramBotSender{}).buildBody(payload, true, true), "View in SolidPing")

	// No incident (a check-level event): the link goes to the check.
	payload.AppBaseURL = "https://solidping.acme.com"
	payload.Incident = nil
	require.Equal(t, "https://solidping.acme.com/d/orgs/acme/checks/chk-1", telegramBotLinkURL(payload))
}

// show_context=false drops the Organization / Group / Labels lines, and tells
// the job not to resolve them at all.
func TestTelegramBotSender_ShowContextOptional(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	sender := &TelegramBotSender{}
	settings := telegramBotSettingsMap()
	payload := telegramBotPayload(settings)

	r.True(sender.WantsCheckContext(payload.Integration), "on by default, existing channels included")
	r.Contains(sender.buildBody(payload, true, true), "<b>Group:</b> Network")

	settings["show_context"] = false
	r.False(sender.WantsCheckContext(payload.Integration))

	fake, addr := newTelegramBotFake(t, http.StatusOK, `{"ok":true,"result":{"message_id":7}}`)
	r.NoError(telegramBotSenderFor(addr).Send(t.Context(), &jobdef.JobContext{}, payload))

	text, ok := fake.lastBody(t)["text"].(string)
	r.True(ok)
	r.NotContains(text, "Organization")
	r.NotContains(text, "Group")
	r.NotContains(text, "Labels")
	r.Contains(text, "<b>Check:</b> API health")

	// Other senders never ask, so they never pay for the lookup.
	r.False(WantsCheckContext(&SlackSender{}, payload.Integration))
	r.True(WantsCheckContext(&TelegramBotSender{}, telegramBotPayload(telegramBotSettingsMap()).Integration))
}

// telegramBotSequence answers each request with the next canned response
// (the last one repeats) and records every body.
func telegramBotSequence(t *testing.T, responses ...string) (*[]map[string]any, string) {
	t.Helper()

	var (
		mu     sync.Mutex
		bodies []map[string]any
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)

		var body map[string]any
		_ = json.Unmarshal(raw, &body)

		mu.Lock()
		idx := min(len(bodies), len(responses)-1)
		bodies = append(bodies, body)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(responses[idx], `"ok":false`) {
			w.WriteHeader(http.StatusBadRequest)
		}

		_, _ = w.Write([]byte(responses[idx]))
	}))
	t.Cleanup(srv.Close)

	return &bodies, srv.URL
}

// The first alert of an incident becomes the anchor; the later ones (here the
// resolution) reply to it, and a resolution never becomes an anchor itself.
func TestTelegramBotSender_ThreadsLaterAlertsUnderTheFirst(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	stored := map[string]*models.JSONMap{}
	db := &mockDBService{
		getStateEntryFunc: func(_ context.Context, _ *string, key string) (*models.StateEntry, error) {
			if v, ok := stored[key]; ok {
				return &models.StateEntry{Key: key, Value: v}, nil
			}

			return nil, nil //nolint:nilnil // no entry is not an error
		},
		setStateEntryFunc: func(_ context.Context, _ *string, key string, value *models.JSONMap, _ *time.Duration) error {
			// Simulate the JSON round trip of the real store.
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}

			var decoded models.JSONMap
			if err := json.Unmarshal(raw, &decoded); err != nil {
				return err
			}

			stored[key] = &decoded

			return nil
		},
	}
	jctx := &jobdef.JobContext{DBService: db}

	bodies, addr := telegramBotSequence(t, `{"ok":true,"result":{"message_id":41}}`)
	sender := telegramBotSenderFor(addr)

	created := telegramBotPayload(telegramBotSettingsMap())
	r.NoError(sender.Send(t.Context(), jctx, created))
	r.NotContains((*bodies)[0], "reply_to_message_id", "the first alert is standalone")
	r.Len(db.setStateCalls, 1)
	r.Equal("incidents/018e4a2b-incident/telegram-bot/chan-1/thread", db.setStateCalls[0].key)

	resolved := telegramBotPayload(telegramBotSettingsMap())
	resolved.EventType = eventTypeIncidentResolved
	r.NoError(sender.Send(t.Context(), jctx, resolved))
	r.InDelta(41.0, (*bodies)[1]["reply_to_message_id"], 0, "the resolution replies to the first alert")
	r.Len(db.setStateCalls, 1, "a reply never moves the anchor")
}

// A deleted first message must not block the alert: drop the anchor and post
// standalone.
func TestTelegramBotSender_StaleAnchorFallsBackToStandalone(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	db := &mockDBService{
		getStateEntryFunc: func(_ context.Context, _ *string, key string) (*models.StateEntry, error) {
			return &models.StateEntry{Key: key, Value: &models.JSONMap{"messageId": float64(9)}}, nil
		},
	}
	jctx := &jobdef.JobContext{DBService: db}

	bodies, addr := telegramBotSequence(t,
		`{"ok":false,"error_code":400,"description":"Bad Request: message to be replied not found"}`,
		`{"ok":true,"result":{"message_id":50}}`,
	)

	payload := telegramBotPayload(telegramBotSettingsMap())
	payload.EventType = eventTypeIncidentEscalated
	r.NoError(telegramBotSenderFor(addr).Send(t.Context(), jctx, payload))

	r.Len(*bodies, 2)
	r.InDelta(9.0, (*bodies)[0]["reply_to_message_id"], 0)
	r.NotContains((*bodies)[1], "reply_to_message_id", "the retry is standalone")
	r.Len(db.setStateCalls, 1, "the standalone message becomes the new anchor")
}
