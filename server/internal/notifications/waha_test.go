package notifications

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

type wahaFake struct {
	mu       sync.Mutex
	methods  []string
	paths    []string
	queries  []string
	headers  []http.Header
	bodies   [][]byte
	status   int
	response string
	respHead map[string]string
}

func newWahaFake(t *testing.T, status int, response string, headers map[string]string) (*wahaFake, string) {
	t.Helper()

	f := &wahaFake{status: status, response: response, respHead: headers}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		f.mu.Lock()
		f.methods = append(f.methods, r.Method)
		f.paths = append(f.paths, r.URL.Path)
		f.queries = append(f.queries, r.URL.RawQuery)
		f.headers = append(f.headers, r.Header.Clone())
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()

		for key, value := range f.respHead {
			w.Header().Set(key, value)
		}
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(f.response))
	}))
	t.Cleanup(srv.Close)

	return f, srv.URL
}

func (f *wahaFake) lastRequest(t *testing.T) (string, string, string, http.Header, wahaSendTextRequest) {
	t.Helper()

	f.mu.Lock()
	defer f.mu.Unlock()

	require.NotEmpty(t, f.bodies)

	idx := len(f.bodies) - 1

	var msg wahaSendTextRequest
	require.NoError(t, json.Unmarshal(f.bodies[idx], &msg))

	return f.methods[idx], f.paths[idx], f.queries[idx], f.headers[idx], msg
}

func wahaTestCheck() *models.Check {
	name := "Payments API"

	return &models.Check{UID: "chk-1", Name: &name, Type: "http"}
}

func wahaTestPayload(eventType string, settings models.JSONMap) *Payload {
	return &Payload{
		EventType: eventType,
		Incident: &models.Incident{
			UID:          "018e4a2b-incident",
			Number:       42,
			StartedAt:    time.Now().Add(-5 * time.Minute),
			FailureCount: 3,
			RelapseCount: 1,
			Details:      models.JSONMap{"failure_reason": "connection refused"},
		},
		Check:      wahaTestCheck(),
		OrgSlug:    "acme",
		AppBaseURL: "https://dash.example.com",
		Integration: &models.Integration{
			UID: "chan-1", OrganizationUID: "org-1",
			Type:     models.ConnectionTypeWaha,
			Settings: settings,
		},
	}
}

func TestWahaSender_RequestShapeAndURLJoin(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, url := newWahaFake(t, http.StatusOK, `{"id":"msg-1"}`, nil)
	payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{
		"server_url": url + "/", // trailing slash must be trimmed
		"api_key":    "waha-secret-key",
		"chat_id":    "+33 6 12 34 56 78",
	})

	err := (&WahaSender{}).Send(context.Background(), &jobdef.JobContext{}, payload)
	r.NoError(err)

	method, path, query, header, msg := fake.lastRequest(t)
	r.Equal(http.MethodPost, method)
	r.Equal("/api/sendText", path)
	r.Empty(query)
	r.Equal("waha-secret-key", header.Get("X-Api-Key"))
	r.Equal("application/json", header.Get("Content-Type"))
	r.Equal(productName, header.Get("User-Agent"))
	r.Equal("default", msg.Session)
	r.Equal("33612345678@c.us", msg.ChatID)
	r.Contains(msg.Text, "🔴 *[DOWN] Payments API*")
	r.Contains(msg.Text, "Check: Payments API")
	r.Contains(msg.Text, "Cause: connection refused")
	r.Contains(msg.Text, "Failure Count: 3")
	r.Contains(msg.Text, "\n\nhttps://dash.example.com/d/orgs/acme/incidents/018e4a2b-incident")
}

func TestWahaSender_APIKeyHeaderAbsentWhenNotConfigured(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	fake, url := newWahaFake(t, http.StatusOK, `{}`, nil)
	payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{
		"server_url": url,
		"chat_id":    "12036316998084335@g.us",
		"session":    "ops",
	})

	err := (&WahaSender{}).Send(context.Background(), &jobdef.JobContext{}, payload)
	r.NoError(err)

	_, _, query, header, msg := fake.lastRequest(t)
	r.Empty(header.Get("X-Api-Key"))
	r.Empty(query)
	r.Equal("ops", msg.Session)
	r.Equal("12036316998084335@g.us", msg.ChatID)
}

func TestWahaSender_ResolvedEvent(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	payload := wahaTestPayload(eventTypeIncidentResolved, models.JSONMap{})
	resolvedAt := time.Now()
	payload.Incident.ResolvedAt = &resolvedAt

	text := (&WahaSender{}).buildText(payload)
	r.Contains(text, "✅ *[RECOVERED] Payments API*")
	r.Contains(text, "Check: Payments API")
	r.Contains(text, "Duration: ")
}

func TestWahaSender_EscapesUserMarkup(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	name := "A *bold* _i_ ~s~ `c` name"
	payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{})
	payload.Check = &models.Check{UID: "chk-1", Name: &name, Type: "http"}

	text := (&WahaSender{}).buildText(payload)

	escaped := "A *\u200bbold*\u200b _\u200bi_\u200b ~\u200bs~\u200b `\u200bc`\u200b name"
	r.Contains(text, "*[DOWN] "+escaped+"*")
	r.Contains(text, "Check: "+escaped)
	r.NotContains(text, "*bold*")
	// The dashboard link is SolidPing's own and is never escaped.
	r.Contains(text, "\n\nhttps://dash.example.com/d/orgs/acme/incidents/018e4a2b-incident")
}

func TestWahaSender_CapsBodyAndKeepsLink(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{})
	payload.Incident.Details = models.JSONMap{"failure_reason": strings.Repeat("x", 10_000)}

	text := (&WahaSender{}).buildText(payload)

	r.LessOrEqual(utf8.RuneCountInString(text), wahaMaxTextRunes)
	r.Contains(text, "…")
	link := "https://dash.example.com/d/orgs/acme/incidents/018e4a2b-incident"
	r.True(strings.HasSuffix(text, "\n\n"+link), "the link must survive truncation intact")
}

func TestWahaSender_ErrorClasses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		status         int
		body           string
		headers        map[string]string
		wantConfig     bool
		wantSetting    string
		wantRetryable  bool
		wantErrIs      error
		wantMsgContain []string
		wantRetryAfter time.Duration
	}{
		{
			name:       "401 bad API key",
			status:     http.StatusUnauthorized,
			body:       `{"message":"Unauthorized"}`,
			wantConfig: true, wantSetting: "API key", wantMsgContain: []string{"API key", "401"},
		},
		{
			name:       "403 bad API key",
			status:     http.StatusForbidden,
			body:       `{"message":"Forbidden"}`,
			wantConfig: true, wantSetting: "API key", wantMsgContain: []string{"API key", "403"},
		},
		{
			name:       "500 session not found",
			status:     http.StatusInternalServerError,
			body:       `{"message":"Session not found!"}`,
			wantConfig: true, wantSetting: "WhatsApp session",
			wantMsgContain: []string{"WAHA session `default` is not connected", "scan the QR code", "500"},
		},
		{
			name:       "422 session not working",
			status:     http.StatusUnprocessableEntity,
			body:       `{"message":"Session default is not working (status STOPPED)"}`,
			wantConfig: true, wantSetting: "WhatsApp session",
			wantMsgContain: []string{"session `default` is not connected", "scan the QR code"},
		},
		{
			name:       "status not WORKING phrase",
			status:     http.StatusConflict,
			body:       `{"message":"Session default status STARTING not WORKING"}`,
			wantConfig: true, wantSetting: "WhatsApp session",
			wantMsgContain: []string{"session `default` is not connected"},
		},
		{
			name:      "404 non-session is permanent",
			status:    http.StatusNotFound,
			body:      `{"message":"route not here"}`,
			wantErrIs: errWahaRequestFailed,
		},
		{
			name:      "400 is permanent",
			status:    http.StatusBadRequest,
			body:      `{"message":"bad chatId"}`,
			wantErrIs: errWahaRequestFailed,
		},
		{
			name:           "429 is retryable",
			status:         http.StatusTooManyRequests,
			body:           `{"message":"slow down"}`,
			headers:        map[string]string{"Retry-After": "12"},
			wantRetryable:  true,
			wantErrIs:      errWahaRequestFailed,
			wantRetryAfter: 12 * time.Second,
		},
		{
			name:          "503 is retryable",
			status:        http.StatusServiceUnavailable,
			body:          `{"message":"unavailable"}`,
			wantRetryable: true,
			wantErrIs:     ErrWahaServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			_, url := newWahaFake(t, tt.status, tt.body, tt.headers)
			payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{
				"server_url": url,
				"chat_id":    "33612345678@c.us",
			})

			err := (&WahaSender{}).Send(context.Background(), &jobdef.JobContext{}, payload)
			r.Error(err)

			if tt.wantConfig {
				r.ErrorIs(err, ErrIntegrationMisconfigured)
				setting, ok := MissingSetting(err)
				r.True(ok)
				r.Equal(tt.wantSetting, setting)
			} else {
				r.NotErrorIs(err, ErrIntegrationMisconfigured)
			}

			r.Equal(tt.wantRetryable, jobdef.IsRetryable(err))
			if tt.wantErrIs != nil {
				r.ErrorIs(err, tt.wantErrIs)
			}
			if tt.wantRetryAfter > 0 {
				r.Equal(tt.wantRetryAfter, jobdef.RetryAfterHint(err))
			}
			for _, s := range tt.wantMsgContain {
				r.Contains(err.Error(), s)
			}
		})
	}
}

func TestWahaSender_SuccessStatuses(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusNoContent} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			_, url := newWahaFake(t, status, `{}`, nil)
			payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{
				"server_url": url,
				"chat_id":    "33612345678@c.us",
			})

			r.NoError((&WahaSender{}).Send(context.Background(), &jobdef.JobContext{}, payload))
		})
	}
}

func TestWahaSender_MissingOrInvalidSettingsAreConfigErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		params  models.JSONMap
		wantIs  error
		setting string
	}{
		{
			name:   "missing server url",
			params: models.JSONMap{"chat_id": "33612345678@c.us"},
			wantIs: ErrWahaServerURLNotConfigured,
		},
		{
			name:   "missing chat id",
			params: models.JSONMap{"server_url": "https://waha.example.com"},
			wantIs: ErrWahaChatIDNotConfigured,
		},
		{
			name:    "invalid chat id",
			params:  models.JSONMap{"server_url": "https://waha.example.com", "chat_id": "x@y"},
			setting: "chat id",
		},
		{
			name: "invalid session",
			params: models.JSONMap{
				"server_url": "https://waha.example.com",
				"chat_id":    "33612345678@c.us",
				"session":    "bad session!",
			},
			setting: "session",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			payload := wahaTestPayload(eventTypeIncidentCreated, tt.params)
			err := (&WahaSender{}).Send(context.Background(), &jobdef.JobContext{}, payload)
			r.Error(err)

			if tt.wantIs != nil {
				r.ErrorIs(err, tt.wantIs)
				return
			}

			r.ErrorIs(err, ErrIntegrationMisconfigured)
			setting, ok := MissingSetting(err)
			r.True(ok)
			r.Equal(tt.setting, setting)
		})
	}
}

func TestWahaSender_EgressGuardRefusesLoopback(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{
		"server_url": srv.URL,
		"chat_id":    "33612345678@c.us",
	})

	err := (&WahaSender{}).Send(context.Background(), loopbackJobCtx(), payload)
	r.Error(err)
	r.ErrorIs(err, ErrSenderURLInvalid)

	var denied *egress.DeniedError
	r.ErrorAs(err, &denied)
	r.Zero(hits.Load(), "the loopback server must never receive a request")
}

func TestWahaSender_TransportErrorIsRetryableByNetworkClassification(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close() // force a connection-refused transport error

	payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{
		"server_url": srv.URL,
		"chat_id":    "33612345678@c.us",
	})

	err := (&WahaSender{}).Send(context.Background(), &jobdef.JobContext{}, payload)
	r.Error(err)
	r.True(IsNetworkError(err), "a refused connection must be classified network-retryable")
}

func TestNormalizeWahaChatID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{"bare international number", "33612345678", "33612345678@c.us"},
		{"formatted international number", "+33 6 12 34 56 78", "33612345678@c.us"},
		{"parens and dashes", "+1 (555) 123-4567", "15551234567@c.us"},
		{"person chat id kept", "33612345678@c.us", "33612345678@c.us"},
		{"uppercase suffix normalized", "33612345678@C.US", "33612345678@c.us"},
		{"group chat id kept", "12036316998084335@g.us", "12036316998084335@g.us"},
		{"group chat id with dash", "12036316-998084335@g.us", "12036316-998084335@g.us"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			got, err := NormalizeWahaChatID(tt.in)
			r.NoError(err)
			r.Equal(tt.want, got)
		})
	}

	for _, bad := range []string{
		"",
		"   ",
		"12345",
		"1234567890123456",
		"abc",
		"121@g.us",
		"12036316998084335@newsletter",
		"12345678@lid",
		"x@y",
	} {
		t.Run("rejects "+bad, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			_, err := NormalizeWahaChatID(bad)
			r.Error(err)
		})
	}
}

func TestNormalizeWahaSettings(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	got, err := NormalizeWahaSettings(models.JSONMap{
		"server_url": "  https://waha.acme.com/  ",
		"api_key":    "secret",
		"chat_id":    "+33 6 12 34 56 78",
	})
	r.NoError(err)
	r.Equal("https://waha.acme.com/", got["server_url"])
	r.Equal("secret", got["api_key"])
	r.Equal("default", got["session"])
	r.Equal("33612345678@c.us", got["chat_id"])

	// The input map is not mutated.
	original := models.JSONMap{"server_url": " https://waha.acme.com ", "chat_id": "+33 6 12 34 56 78"}
	if _, err := NormalizeWahaSettings(original); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r.Equal(" https://waha.acme.com ", original["server_url"])
	r.NotContains(original, "session")

	badCases := []models.JSONMap{
		{"chat_id": "33612345678@c.us"},
		{"server_url": "https://waha.acme.com"},
		{"server_url": 123, "chat_id": "33612345678@c.us"},
		{"server_url": "https://waha.acme.com", "chat_id": 123},
		{"server_url": "https://waha.acme.com", "chat_id": "33612345678@c.us", "session": "bad session!"},
		{"server_url": "https://waha.acme.com", "chat_id": "33612345678@c.us", "api_key": 42},
	}
	for _, settings := range badCases {
		_, err := NormalizeWahaSettings(settings)
		r.Error(err)
	}
}

func TestWahaSender_NonSession500IsStillRetryable(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	_, url := newWahaFake(t, http.StatusInternalServerError, `{"message":"database down"}`, nil)
	payload := wahaTestPayload(eventTypeIncidentCreated, models.JSONMap{
		"server_url": url,
		"chat_id":    "33612345678@c.us",
	})

	err := (&WahaSender{}).Send(context.Background(), &jobdef.JobContext{}, payload)
	r.True(jobdef.IsRetryable(err))
	r.NotErrorIs(err, ErrIntegrationMisconfigured)
	r.ErrorIs(err, ErrWahaServerError)
}
