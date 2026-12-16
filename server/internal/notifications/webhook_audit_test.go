package notifications

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"testing"
	"time"

	standardwebhooks "github.com/standard-webhooks/standard-webhooks/libraries/go"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

type capturedRequest struct {
	header http.Header
	body   []byte
}

func auditServer(t *testing.T, status int, retryAfter string) (*httptest.Server, *[]capturedRequest) {
	t.Helper()

	var got []capturedRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		got = append(got, capturedRequest{header: req.Header.Clone(), body: body})

		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte("collector says no"))
	}))
	t.Cleanup(srv.Close)

	return srv, &got
}

func auditTarget(settings models.JSONMap) *auditstream.Target {
	return &auditstream.Target{Integration: &models.Integration{
		UID: "chan-1", OrganizationUID: "org-1", Type: models.ConnectionTypeWebhook, Settings: settings,
	}}
}

func auditWireEvent() auditstream.WireEvent {
	return auditstream.WireEvent{
		EventResponse: events.EventResponse{
			UID: "0b0c6f8e-0000-4000-8000-000000000001", EventType: "member.role_changed", ActorType: "user",
			CreatedAt: time.Date(2026, 12, 16, 9, 12, 44, 512000000, time.UTC),
			Payload:   map[string]any{"target_type": "member"},
		},
		Category:     "member",
		Organization: auditstream.WireOrganization{UID: "org-1", Slug: "acme"},
	}
}

func TestWebhookAuditSinkEnvelopeAndSignature(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	srv, got := auditServer(t, http.StatusOK, "")

	active, err := GenerateWebhookSecret()
	must.NoError(err)
	previous, err := GenerateWebhookSecret()
	must.NoError(err)

	target := auditTarget(models.JSONMap{
		"url": srv.URL, settingsKeySigningSecret: active, settingsKeySigningSecretPrevious: previous,
		settingsKeySigningSecretExpiry: time.Now().Add(time.Hour).Format(time.RFC3339),
		"headers":                      map[string]any{"X-Plain": "p", "Webhook-Id": "forged"},
		SettingsKeySecretHeaders: map[string]any{
			"Authorization": "Splunk abc", "Webhook-Signature": "forged",
		},
	})

	sink := WebhookAuditSink{}
	must.Equal(1, sink.MaxBatch())

	follow := auditWireEvent()
	follow.DeliveryID = follow.UID + ".5"

	accepted, err := sink.Deliver(t.Context(), target, []auditstream.WireEvent{auditWireEvent(), follow})
	must.NoError(err)
	must.Equal(2, accepted)
	must.Len(*got, 2)

	first := (*got)[0]

	var env map[string]any
	must.NoError(json.Unmarshal(first.body, &env))
	must.Equal("audit.member.role_changed", env["type"])
	must.Equal("2026-12-16T09:12:44.512Z", env["timestamp"])

	data, ok := env["data"].(map[string]any)
	must.True(ok)
	must.Equal("member", data["category"])
	must.Equal("0b0c6f8e-0000-4000-8000-000000000001", data["uid"])
	must.Equal(map[string]any{"uid": "org-1", "slug": "acme"}, data["organization"])

	must.Equal(auditWireEvent().UID, first.header.Get(headerWebhookID), "webhook-id is the event uid")
	must.Equal(auditWireEvent().UID+".5", (*got)[1].header.Get(headerWebhookID))
	must.Equal("Splunk abc", first.header.Get("Authorization"))
	must.Equal("p", first.header.Get("X-Plain"))
	must.Equal("application/json", first.header.Get("Content-Type"))

	// Both secrets verify during a rotation, with the Standard Webhooks library.
	for _, secret := range []string{active, previous} {
		wh, err := standardwebhooks.NewWebhook(secret)
		must.NoError(err)
		must.NoError(wh.Verify(first.body, first.header), "signature verified with the %s secret", secret[:4])
	}
}

func TestWebhookAuditSinkFailures(t *testing.T) {
	t.Parallel()

	t.Run("status", func(t *testing.T) {
		t.Parallel()

		srv, _ := auditServer(t, http.StatusServiceUnavailable, "120")
		accepted, err := WebhookAuditSink{}.Deliver(t.Context(), auditTarget(models.JSONMap{"url": srv.URL}),
			[]auditstream.WireEvent{auditWireEvent()})
		require.Error(t, err)
		require.Zero(t, accepted)
		require.Contains(t, err.Error(), "status 503: collector says no")

		var statusErr *jobdef.HTTPStatusError
		require.ErrorAs(t, err, &statusErr)
		require.Equal(t, 2*time.Minute, statusErr.RetryAfter)
	})

	t.Run("a 4xx is a failure too", func(t *testing.T) {
		t.Parallel()

		srv, _ := auditServer(t, http.StatusUnauthorized, "")
		_, err := WebhookAuditSink{}.Deliver(t.Context(), auditTarget(models.JSONMap{"url": srv.URL}),
			[]auditstream.WireEvent{auditWireEvent()})
		require.Error(t, err)
	})

	t.Run("transport error names the redacted url", func(t *testing.T) {
		t.Parallel()

		srv, _ := auditServer(t, http.StatusOK, "")
		url := srv.URL + "/hook?token=s3cret"
		srv.Close()

		_, err := WebhookAuditSink{}.Deliver(t.Context(), auditTarget(models.JSONMap{"url": url}),
			[]auditstream.WireEvent{auditWireEvent()})
		require.Error(t, err)
		require.NotContains(t, err.Error(), "s3cret")
		require.Contains(t, err.Error(), "/hook")
	})

	t.Run("egress guard refuses a private address", func(t *testing.T) {
		t.Parallel()

		srv, got := auditServer(t, http.StatusOK, "")
		target := auditTarget(models.JSONMap{"url": srv.URL})
		target.Guard = egress.New(false)

		_, err := WebhookAuditSink{}.Deliver(t.Context(), target, []auditstream.WireEvent{auditWireEvent()})
		require.ErrorIs(t, err, ErrSenderURLInvalid)
		require.Empty(t, *got)
	})

	t.Run("missing url", func(t *testing.T) {
		t.Parallel()

		_, err := WebhookAuditSink{}.Deliver(t.Context(), auditTarget(models.JSONMap{}),
			[]auditstream.WireEvent{auditWireEvent()})
		require.ErrorIs(t, err, ErrWebhookURLNotConfigured)
	})

	t.Run("invalid secret", func(t *testing.T) {
		t.Parallel()

		_, err := WebhookAuditSink{}.Deliver(t.Context(),
			auditTarget(models.JSONMap{"url": "https://siem.acme.com", settingsKeySigningSecret: "%%%"}),
			[]auditstream.WireEvent{auditWireEvent()})
		require.Error(t, err)
	})
}

func TestAuditSinkFor(t *testing.T) {
	t.Parallel()

	sink, ok := AuditSinkFor(models.ConnectionTypeWebhook)
	require.True(t, ok)
	require.IsType(t, WebhookAuditSink{}, sink)

	_, ok = AuditSinkFor(models.ConnectionTypeSlack)
	require.False(t, ok)
}

// TestWebhookIncidentPayloadUnchangedByAuditSettings is the golden of the
// incident path: secretHeaders and the audit stream change the headers a
// webhook integration sends, never the incident body.
func TestWebhookIncidentPayloadUnchangedByAuditSettings(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	srv, got := auditServer(t, http.StatusOK, "")

	secret, err := GenerateWebhookSecret()
	must.NoError(err)

	payload := testPayload(models.JSONMap{
		"url": srv.URL, settingsKeySigningSecret: secret,
		SettingsKeySecretHeaders: map[string]any{"Authorization": "Bearer t"},
	})
	payload.Incident.StartedAt = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

	must.NoError((&WebhookSender{}).Send(context.Background(), newJobCtx(), payload))
	must.Len(*got, 1)
	must.Equal("Bearer t", (*got)[0].header.Get("Authorization"))

	body := regexp.MustCompile(`"timestamp":"[^"]+"`).ReplaceAllString(string((*got)[0].body), `"timestamp":"T"`)
	must.JSONEq(`{"type":"incident.created","timestamp":"T","data":{
		"incident":{"uid":"018e4a2b-incident","startedAt":"2026-12-16T09:00:00Z","resolvedAt":null,
			"durationSeconds":null,"title":"api.example.com -> HTTP 500","failureCount":3,"relapseCount":0,
			"recoveryPeriodSeconds":null},
		"check":{"uid":"018e4a1c-check","name":"API health","type":"http"}}}`, body)

	_, err = strconv.Atoi((*got)[0].header.Get(headerWebhookTimestamp))
	must.NoError(err)
}
