package integrations_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

func (e *streamEnv) createOTLP(t *testing.T, body map[string]any) map[string]any {
	t.Helper()

	body["type"] = "otlp-logs"
	if body["name"] == nil {
		body["name"] = "collector"
	}

	rec := e.do(t, "admin", http.MethodPost, "", body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	return decode(t, rec)
}

func TestOTLPLogsCreateStreamsByDefault(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)

	created := env.createOTLP(t, map[string]any{"settings": map[string]any{"url": env.url + "/v1/logs"}})
	uid, _ := created["uid"].(string)

	stream, _ := created["auditStream"].(map[string]any)
	must.NotNil(stream, "an otlp-logs integration streams from its creation")
	must.Equal(true, stream["enabled"])
	must.ElementsMatch(models.DefaultAuditStreamCategories(), toStrings(stream["categories"]))
	must.Equal(false, created["isDefault"])
	must.True(env.stream(t, uid).Enabled)

	// auditStream.enabled false creates it off.
	off := env.createOTLP(t, map[string]any{
		"name": "off", "settings": map[string]any{"url": env.url}, "auditStream": map[string]any{"enabled": false},
	})
	offUID, _ := off["uid"].(string)

	if row := env.stream(t, offUID); row != nil {
		must.False(row.Enabled)
	}

	// Explicit categories are kept.
	picked := env.createOTLP(t, map[string]any{
		"name": "picked", "settings": map[string]any{"url": env.url},
		"auditStream": map[string]any{"enabled": true, "categories": []string{"auth"}},
	})
	pickedStream, _ := picked["auditStream"].(map[string]any)
	must.Equal([]any{"auth"}, pickedStream["categories"])
}

func toStrings(raw any) []string {
	values, _ := raw.([]any)
	out := make([]string, 0, len(values))

	for _, v := range values {
		s, _ := v.(string)
		out = append(out, s)
	}

	return out
}

func TestOTLPLogsCannotBeADefault(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)

	rec := env.do(t, "admin", http.MethodPost, "", map[string]any{
		"type": "otlp-logs", "name": "c", "isDefault": true, "settings": map[string]any{"url": env.url},
	})
	must.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	must.Contains(rec.Body.String(), "cannot notify")

	created := env.createOTLP(t, map[string]any{"isDefault": false, "settings": map[string]any{"url": env.url}})
	uid, _ := created["uid"].(string)

	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"isDefault": true})
	must.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"isDefault": false})
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
}

func TestOTLPLogsSettingsValidation(t *testing.T) {
	t.Parallel()

	env := newStreamEnv(t)

	refused := map[string]map[string]any{
		"no url":               {},
		"blank url":            {"url": "  "},
		"bad scheme":           {"url": "ftp://otel.acme.test/v1/logs"},
		"unknown compression":  {"url": env.url, "compression": "zstd"},
		"compression type":     {"url": env.url, "compression": 1},
		"service name type":    {"url": env.url, "serviceName": true},
		"headers not object":   {"url": env.url, "headers": "x"},
		"header not string":    {"url": env.url, "headers": map[string]any{"A": 1}},
		"header bad name":      {"url": env.url, "headers": map[string]any{"Bad Name": "x"}},
		"header reserved":      {"url": env.url, "headers": map[string]any{"content-type": "application/json"}},
		"header line break":    {"url": env.url, "headers": map[string]any{"A": "x\ny"}},
		"secret reserved":      {"url": env.url, "secretHeaders": map[string]any{"User-Agent": "x"}},
		"secret not an object": {"url": env.url, "secretHeaders": "x"},
		"secret also plain": {
			"url": env.url, "headers": map[string]any{"x-api-key": "a"},
			"secretHeaders": map[string]any{"X-Api-Key": "b"},
		},
	}

	for name, settings := range refused {
		rec := env.do(t, "admin", http.MethodPost, "", map[string]any{
			"type": "otlp-logs", "name": "c", "settings": settings,
		})
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", name, rec.Body.String())
	}

	created := env.createOTLP(t, map[string]any{"settings": map[string]any{
		"url": env.url, "compression": "none", "serviceName": "acme-audit",
		"headers": map[string]any{"X-Scope-OrgID": "acme"},
	}})
	uid, _ := created["uid"].(string)

	for name, settings := range map[string]map[string]any{
		"reserved header":  {"headers": map[string]any{"Content-Encoding": "br"}},
		"removed url":      {"url": ""},
		"reserved secret":  {"secretHeaders": map[string]any{"Content-Length": "1"}},
		"bad compression":  {"compression": "lz4"},
		"secret not a str": {"secretHeaders": map[string]any{"A": 1}},
	} {
		if name != "removed url" {
			settings["url"] = env.url
		}

		rec := env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": settings})
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", name, rec.Body.String())
	}

	rec := env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": map[string]any{
		"url": env.url, "compression": "gzip",
	}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestOTLPLogsSecretHeaders(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)
	ctx := t.Context()

	created := env.createOTLP(t, map[string]any{"settings": map[string]any{
		"url": env.url + "/v1/logs", "secretHeaders": map[string]any{"Authorization": "Api-Token s3cret"},
	}})
	must.NotContains(created, "s3cret")
	must.Equal([]any{"Authorization"}, created["secretHeaderNames"])
	must.Contains(created["settingsPrivateKeys"], "secretHeaders")

	uid, _ := created["uid"].(string)

	stored, err := env.db.GetChannel(ctx, uid)
	must.NoError(err)
	must.NotContains(stored.Settings, "secretHeaders", "sealed, never in the public settings")

	rec := env.do(t, "user", http.MethodGet, "/"+uid, nil)
	must.NotContains(rec.Body.String(), "s3cret")
	must.Equal([]any{"Authorization"}, decode(t, rec)["secretHeaderNames"])

	// An empty value keeps the stored one.
	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": map[string]any{
		"url": env.url + "/v1/logs", "secretHeaders": map[string]any{"Authorization": ""}, "serviceName": "acme-audit",
	}})
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
	must.NotContains(rec.Body.String(), "s3cret")
	must.Equal([]any{"Authorization"}, decode(t, rec)["secretHeaderNames"])

	// The test event goes out as protobuf with the sealed header.
	rec = env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/test", nil)
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
	must.Equal(true, decode(t, rec)["success"])

	last := string((*env.hits)[len(*env.hits)-1])
	must.True(strings.HasSuffix(last, "\nApi-Token s3cret"))
	must.NotContains(last, `"type":"audit.`, "not the webhook envelope")
}

func TestOTLPLogsIsNotANotificationChannel(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)

	created := env.createOTLP(t, map[string]any{"settings": map[string]any{"url": env.url}})
	uid, _ := created["uid"].(string)

	_, err := env.svc.TestIntegration(t.Context(), env.org.Slug, uid)
	must.ErrorIs(err, integrations.ErrIntegrationNotNotifiable)
}

func TestOTLPLogsOperatorPolicy(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("otlp-policy", "OTLP Policy")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	cfg := &config.Config{}
	cfg.EnableLivePolicy()
	cfg.PublishPolicy(&config.PolicySnapshot{IntegrationsDisabled: []string{"otlp-logs"}})

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	svc := integrations.NewService(dbSvc, creds, nil, cfg)

	_, err = svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "otlp-logs", Name: "c", Settings: map[string]any{"url": "https://otel.acme.com/v1/logs"},
	})
	r.ErrorIs(err, integrations.ErrIntegrationTypeDisabled)

	r.Contains(cfg.Policy().DisabledIntegrationTypes([]string{"webhook", "otlp-logs"}), "otlp-logs")
}
