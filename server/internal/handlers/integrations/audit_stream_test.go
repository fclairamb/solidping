package integrations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

type streamEnv struct {
	router *httpx.Router
	svc    *integrations.Service
	db     db.Service
	org    *models.Organization
	user   *models.User
	hits   *[][]byte
	status *int
	url    string
}

func newStreamEnv(t *testing.T) *streamEnv {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	must.NoError(err)
	must.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	must.NoError(err)

	org := models.NewOrganization("stream-api", "Stream API")
	must.NoError(dbSvc.CreateOrganization(ctx, org))

	user := models.NewUser("alice@acme.com")
	user.Name = "alice"
	must.NoError(dbSvc.CreateUser(ctx, user))

	svc := integrations.NewService(dbSvc, creds, nil, &config.Config{})
	handler := integrations.NewHandler(svc, &config.Config{})

	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/integrations")
	group.GET("", handler.ListIntegrations)
	group.POST("", handler.CreateIntegration)
	group.GET("/:uid", handler.GetIntegration)
	group.PATCH("/:uid", handler.UpdateIntegration)
	group.DELETE("/:uid", handler.DeleteIntegration)
	group.POST("/:uid/audit-stream/test", handler.TestAuditStream)
	group.POST("/:uid/audit-stream/retry", handler.RetryAuditStream)
	group.POST("/:uid/audit-stream/skip", handler.SkipAuditStream)

	var hits [][]byte

	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		hits = append(hits, append(body, []byte("\n"+req.Header.Get("Authorization"))...))
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)

	return &streamEnv{
		router: router, svc: svc, db: dbSvc, org: org, user: user, hits: &hits, status: &status, url: srv.URL,
	}
}

func (e *streamEnv) do(t *testing.T, role, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		require.NoError(t, err)
	}

	ctx := context.WithValue(t.Context(), base.ContextKeyOrganization, e.org)
	ctx = context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{
		UserUID: e.user.UID, OrgSlug: e.org.Slug, Role: role,
	})
	ctx = audit.WithUser(ctx, e.user.UID, models.ActorTypeUser)

	req := httptest.NewRequestWithContext(ctx, method, "/api/v1/orgs/"+e.org.Slug+"/integrations"+path,
		bytes.NewBuffer(raw))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)

	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()

	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())

	return out
}

func (e *streamEnv) createWebhook(t *testing.T, stream any) string {
	t.Helper()

	rec := e.do(t, "admin", http.MethodPost, "", map[string]any{
		"type": "webhook", "name": "siem", "settings": map[string]any{"url": e.url}, "auditStream": stream,
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	uid, _ := decode(t, rec)["uid"].(string)

	return uid
}

func (e *streamEnv) events(t *testing.T, eventType models.EventType) []*models.Event {
	t.Helper()

	rows, err := e.db.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: e.org.UID, EventTypes: []models.EventType{eventType},
	})
	require.NoError(t, err)

	return rows
}

func (e *streamEnv) stream(t *testing.T, uid string) *models.AuditStream {
	t.Helper()

	stream, err := e.db.GetAuditStreamByIntegration(t.Context(), uid)
	require.NoError(t, err)

	return stream
}

func TestAuditStreamValidation(t *testing.T) {
	t.Parallel()

	env := newStreamEnv(t)

	cases := map[string]map[string]any{
		"type cannot stream": {
			"type": "discord", "name": "d", "settings": map[string]any{"webhook_url": "https://discord.com/api/webhooks/1/x"},
			"auditStream": map[string]any{"enabled": true},
		},
		"unknown category": {
			"type": "webhook", "name": "w", "settings": map[string]any{"url": env.url},
			"auditStream": map[string]any{"enabled": true, "categories": []string{"nope"}},
		},
		"empty categories": {
			"type": "webhook", "name": "w", "settings": map[string]any{"url": env.url},
			"auditStream": map[string]any{"enabled": true, "categories": []string{}},
		},
	}

	for name, body := range cases {
		rec := env.do(t, "admin", http.MethodPost, "", body)
		require.Equal(t, http.StatusBadRequest, rec.Code, name)
		require.Contains(t, rec.Body.String(), string(base.ErrorCodeValidationError), name)
	}

	uid := env.createWebhook(t, nil)
	rec := env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{
		"auditStream": map[string]any{"categories": []string{"bogus"}},
	})
	require.Equal(t, http.StatusBadRequest, rec.Code)

	// Non-admins cannot touch a stream.
	for _, path := range []string{"/audit-stream/test", "/audit-stream/retry", "/audit-stream/skip"} {
		require.Equal(t, http.StatusForbidden, env.do(t, "user", http.MethodPost, "/"+uid+path, nil).Code, path)
	}

	rec = env.do(t, "user", http.MethodPatch, "/"+uid, map[string]any{"auditStream": map[string]any{"enabled": true}})
	require.Equal(t, http.StatusForbidden, rec.Code)

	// No stream yet: retry and skip are 404.
	require.Equal(t, http.StatusNotFound, env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/retry", nil).Code)
	require.Equal(t, http.StatusNotFound, env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/skip", nil).Code)
}

func TestAuditStreamLifecycle(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)
	ctx := t.Context()

	uid := env.createWebhook(t, map[string]any{"enabled": true})

	stream := env.stream(t, uid)
	must.True(stream.Enabled)
	must.Equal(models.DefaultAuditStreamCategories(), stream.Categories)

	enabled := env.events(t, models.EventTypeIntegrationAuditStreamEnabled)
	must.Len(enabled, 1)
	must.Equal("webhook", enabled[0].Payload["integration_type"])
	must.Equal(uid, enabled[0].Payload["target_uid"])
	must.True(stream.CursorAt.Equal(enabled[0].CreatedAt), "the stream starts at its own enable event")

	// Detail carries the status and the pending count; the list does not count.
	detail := decode(t, env.do(t, "admin", http.MethodGet, "/"+uid, nil))
	block, ok := detail["auditStream"].(map[string]any)
	must.True(ok)
	status, ok := block["status"].(map[string]any)
	must.True(ok)
	must.Equal("active", status["state"])
	must.InDelta(1, status["pendingCount"], 0, "its own enabled event is pending")

	list := decode(t, env.do(t, "user", http.MethodGet, "", nil))
	items, ok := list["data"].([]any)
	must.True(ok)
	must.Len(items, 1)
	listed, ok := items[0].(map[string]any)["auditStream"].(map[string]any)
	must.True(ok)
	must.NotContains(listed["status"], "pendingCount")

	// An edit of the integration makes the stream due now.
	future := time.Now().Add(time.Hour)
	must.NoError(env.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{NextAttemptAt: &future}))
	must.Equal(http.StatusOK, env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"name": "siem-2"}).Code)
	must.True(env.stream(t, uid).NextAttemptAt.Before(time.Now().Add(time.Second)))

	// Categories change.
	rec := env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{
		"auditStream": map[string]any{"categories": []string{"auth", "check"}},
	})
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())

	updated := env.events(t, models.EventTypeIntegrationAuditStreamUpdated)
	must.Len(updated, 1)
	must.Equal([]any{"check"}, updated[0].Payload["categories_added"])
	must.Contains(updated[0].Payload["categories_removed"], "member")
	must.Equal([]string{"auth", "check"}, env.stream(t, uid).Categories)

	// The same categories again record nothing.
	env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{
		"auditStream": map[string]any{"categories": []string{"check", "auth"}},
	})
	must.Len(env.events(t, models.EventTypeIntegrationAuditStreamUpdated), 1)

	// Disabling leaves a last word.
	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"auditStream": map[string]any{"enabled": false}})
	must.Equal(http.StatusOK, rec.Code)

	disabled := env.events(t, models.EventTypeIntegrationAuditStreamDisabled)
	must.Len(disabled, 1)

	stream = env.stream(t, uid)
	must.True(stream.Enabled, "enabled until the last word is delivered")
	must.Equal(models.AuditStreamStopDisabled, *stream.StopReason)
	must.True(stream.StopAfterAt.Equal(disabled[0].CreatedAt))

	statusBlock, ok := decode(t, rec)["auditStream"].(map[string]any)["status"].(map[string]any)
	must.True(ok)
	must.Equal("stopping", statusBlock["state"])

	// Enabling again while it stops: it continues, no restart.
	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"auditStream": map[string]any{"enabled": true}})
	must.Equal(http.StatusOK, rec.Code)
	must.Nil(env.stream(t, uid).StopAfterAt)
	must.Len(env.events(t, models.EventTypeIntegrationAuditStreamEnabled), 2)

	// Once really stopped, enabling starts afresh.
	off := false
	must.NoError(env.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
		Enabled: &off, ClearStop: true,
	}))
	rec = env.do(t, "admin", http.MethodGet, "/"+uid, nil)
	offBlock, ok := decode(t, rec)["auditStream"].(map[string]any)
	must.True(ok)
	must.Nil(offBlock["status"], "no status while disabled")

	// A stream that stays off keeps a new selection, silently.
	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{
		"auditStream": map[string]any{"enabled": false, "categories": []string{"check", "auth", "member"}},
	})
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
	must.Equal([]string{"auth", "check", "member"}, env.stream(t, uid).Categories)
	must.False(env.stream(t, uid).Enabled)
	must.Len(env.events(t, models.EventTypeIntegrationAuditStreamUpdated), 1, "no event while off")
	env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{
		"auditStream": map[string]any{"enabled": false, "categories": []string{"auth", "check"}},
	})

	env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"auditStream": map[string]any{"enabled": true}})
	restarted := env.stream(t, uid)
	must.True(restarted.Enabled)
	must.Equal([]string{"auth", "check"}, restarted.Categories, "the previous selection is kept")
	must.Empty(restarted.CursorUID)
}

func TestAuditStreamFollowsTheIntegration(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)

	uid := env.createWebhook(t, map[string]any{"enabled": true, "categories": []string{"member"}})

	// Integration disabled: last word on integration.updated, then paused.
	must.Equal(http.StatusOK, env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"enabled": false}).Code)

	stream := env.stream(t, uid)
	must.Equal(models.AuditStreamStopIntegrationDisabled, *stream.StopReason)

	updated := env.events(t, models.EventTypeIntegrationUpdated)
	must.NotEmpty(updated)
	must.True(stream.StopAfterAt.Equal(updated[0].CreatedAt))

	// Re-enabled before the stop applied: the pending pause is cleared.
	must.Equal(http.StatusOK, env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"enabled": true}).Code)
	must.Nil(env.stream(t, uid).StopAfterAt)

	// Paused (disabled, stop applied): state paused.
	off := false
	must.NoError(env.db.UpdateChannel(t.Context(), uid, &models.IntegrationUpdate{Enabled: &off}))

	detail := decode(t, env.do(t, "admin", http.MethodGet, "/"+uid, nil))
	status, ok := detail["auditStream"].(map[string]any)["status"].(map[string]any)
	must.True(ok)
	must.Equal("paused", status["state"])
	must.Equal("integration_disabled", status["pausedReason"])

	on := true
	must.NoError(env.db.UpdateChannel(t.Context(), uid, &models.IntegrationUpdate{Enabled: &on}))

	// Deleted: last word on integration.deleted.
	must.Equal(http.StatusNoContent, env.do(t, "admin", http.MethodDelete, "/"+uid, nil).Code)

	stream = env.stream(t, uid)
	must.Equal(models.AuditStreamStopIntegrationDeleted, *stream.StopReason)

	deleted := env.events(t, models.EventTypeIntegrationDeleted)
	must.Len(deleted, 1)
	must.True(stream.StopAfterAt.Equal(deleted[0].CreatedAt))

	// A disabled stream of a deleted integration goes at once.
	other := env.createWebhook(t, map[string]any{"enabled": true})
	must.NoError(env.db.UpdateAuditStreamConfig(t.Context(), env.stream(t, other).UID,
		&models.AuditStreamConfigUpdate{Enabled: &off}))
	must.Equal(http.StatusNoContent, env.do(t, "admin", http.MethodDelete, "/"+other, nil).Code)
	must.Nil(env.stream(t, other))
}

func TestAuditStreamFailureIsTheLastDeliveryError(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)
	ctx := t.Context()

	uid := env.createWebhook(t, map[string]any{"enabled": true})
	stream := env.stream(t, uid)

	now := time.Now()
	won, err := env.db.ClaimAuditStreamLease(ctx, stream.UID, "job", now.Add(time.Minute), now)
	must.NoError(err)
	must.True(won)

	code := 503
	must.NoError(env.db.SaveAuditStreamFailure(ctx, &models.AuditStreamFailure{
		UID: stream.UID, LeaseOwner: "job", ConsecutiveFailures: 3, FailingSince: now, Error: "status 503: down",
		At: now, Status: &code, EventUID: "evt-1", EventType: "member.joined", NextAttemptAt: now.Add(time.Minute),
	}))

	detail := decode(t, env.do(t, "admin", http.MethodGet, "/"+uid, nil))
	lastErr, ok := detail["lastDeliveryError"].(map[string]any)
	must.True(ok)
	must.Equal("audit_stream", lastErr["source"])
	must.InDelta(503, lastErr["httpStatusCode"], 0)
	must.Equal("member.joined", lastErr["eventType"])

	status, ok := detail["auditStream"].(map[string]any)["status"].(map[string]any)
	must.True(ok)
	must.Equal("failing", status["state"])
	lastError, ok := status["lastError"].(map[string]any)
	must.True(ok)
	must.Equal("evt-1", lastError["eventUid"])

	// Retry makes it due now.
	must.Equal(http.StatusNoContent, env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/retry", nil).Code)
	must.True(env.stream(t, uid).NextAttemptAt.Before(time.Now().Add(time.Second)))

	// Skip: the cursor moves to now, the skip is in the trail, the failure clears.
	rec := env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/skip", nil)
	must.Equal(http.StatusNoContent, rec.Code, rec.Body.String())

	skipped := env.events(t, models.EventTypeIntegrationAuditStreamSkipped)
	must.Len(skipped, 1)
	must.Equal("admin", skipped[0].Payload["reason"])
	must.InDelta(1, skipped[0].Payload["skipped_count"], 0, "the enabled event was pending")
	must.NotEmpty(skipped[0].Payload["from"])
	must.NotEmpty(skipped[0].Payload["to"])

	after := env.stream(t, uid)
	must.True(after.CursorAt.Equal(skipped[0].CreatedAt), "the receiver gets the skipped event next")
	must.Zero(after.ConsecutiveFailures)

	detail = decode(t, env.do(t, "admin", http.MethodGet, "/"+uid, nil))
	must.Nil(detail["lastDeliveryError"])
}

func TestAuditStreamTestEndpoint(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)

	uid := env.createWebhook(t, nil) // not enabled: test works anyway

	rec := env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/test", nil)
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())

	result := decode(t, rec)
	must.Equal(true, result["success"])
	must.InDelta(200, result["statusCode"], 0)
	must.Len(*env.hits, 1)
	must.Contains(string((*env.hits)[0]), `"type":"audit.integration.audit_stream.test"`)
	must.Contains(string((*env.hits)[0]), `"actorName":"alice"`)
	must.Empty(env.events(t, "integration.audit_stream.test"), "the test event is never written")

	*env.status = http.StatusServiceUnavailable
	result = decode(t, env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/test", nil))
	must.Equal(false, result["success"])
	must.InDelta(503, result["statusCode"], 0)
	must.NotEmpty(result["error"])

	// A type that cannot stream.
	discord := env.do(t, "admin", http.MethodPost, "", map[string]any{
		"type": "discord", "name": "d", "settings": map[string]any{"webhook_url": "https://discord.com/api/webhooks/1/x"},
	})
	must.Equal(http.StatusCreated, discord.Code, discord.Body.String())

	discordUID, _ := decode(t, discord)["uid"].(string)
	must.Equal(http.StatusBadRequest,
		env.do(t, "admin", http.MethodPost, "/"+discordUID+"/audit-stream/test", nil).Code)
}

func TestWebhookSecretHeaders(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)
	ctx := t.Context()

	rec := env.do(t, "admin", http.MethodPost, "", map[string]any{
		"type": "webhook", "name": "siem", "settings": map[string]any{
			"url": env.url, "headers": map[string]any{"X-Source": "solidping"},
			"secretHeaders": map[string]any{"Authorization": "Splunk s3cret", "X-Tenant": "t1"},
		},
	})
	must.Equal(http.StatusCreated, rec.Code, rec.Body.String())
	must.NotContains(rec.Body.String(), "s3cret")

	created := decode(t, rec)
	uid, _ := created["uid"].(string)
	must.Equal([]any{"Authorization", "X-Tenant"}, created["secretHeaderNames"])
	must.Contains(created["settingsPrivateKeys"], "secretHeaders")

	stored, err := env.db.GetChannel(ctx, uid)
	must.NoError(err)
	must.NotContains(stored.Settings, "secretHeaders", "sealed, never in the public settings")

	rec = env.do(t, "user", http.MethodGet, "/"+uid, nil)
	must.NotContains(rec.Body.String(), "s3cret")
	must.Equal([]any{"Authorization", "X-Tenant"}, decode(t, rec)["secretHeaderNames"])

	// A PATCH with an empty value keeps it; an omitted header is removed.
	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": map[string]any{
		"url": env.url, "secretHeaders": map[string]any{"Authorization": ""},
	}})
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
	must.Equal([]any{"Authorization"}, decode(t, rec)["secretHeaderNames"])

	// The sender applies it.
	must.Equal(http.StatusOK, env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/test", nil).Code)
	must.Contains(string((*env.hits)[len(*env.hits)-1]), "\nSplunk s3cret")

	refused := map[string]map[string]any{
		"also in headers": {
			"headers":       map[string]any{"authorization": "x"},
			"secretHeaders": map[string]any{"Authorization": "y"},
		},
		"signing header": {"secretHeaders": map[string]any{"Webhook-Signature": "y"}},
		"not an object":  {"secretHeaders": "nope"},
		"not a string":   {"secretHeaders": map[string]any{"A": 1}},
		"bad name":       {"secretHeaders": map[string]any{"Bad Name": "y"}},
		"line break":     {"secretHeaders": map[string]any{"A": "x\r\ny"}},
	}

	for name, settings := range refused {
		settings["url"] = env.url
		refusal := env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": settings})
		must.Equal(http.StatusBadRequest, refusal.Code, name)
	}

	// An emptied set removes the secret headers.
	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": map[string]any{
		"url": env.url, "secretHeaders": map[string]any{},
	}})
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
	must.Nil(decode(t, rec)["secretHeaderNames"])
}
