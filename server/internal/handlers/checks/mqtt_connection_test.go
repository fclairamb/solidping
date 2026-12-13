package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// Issue #1410: an mqtt check's connectionUid must name an enabled MQTT
// integration of the check's own organization.

func (e *warnEnv) integration(orgUID string, connType models.ConnectionType, enabled bool) *models.Integration {
	e.t.Helper()

	conn := models.NewIntegration(orgUID, connType, "Acme "+string(connType))
	conn.Settings = models.JSONMap{"broker_url": "mqtt://broker.acme.com"}
	conn.Enabled = enabled
	require.NoError(e.t, e.dbSvc.CreateChannel(e.t.Context(), conn))

	return conn
}

func mqttConnRequest(slug, connUID string) checks.CreateCheckRequest {
	return checks.CreateCheckRequest{
		Name: "mqtt " + slug, Slug: slug, Type: "mqtt",
		Config: map[string]any{"connectionUid": connUID, "topic": "acme/health"},
	}
}

func TestCreateMQTTCheckWithConnection(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newWarnEnv(t)
	ctx := t.Context()

	other := models.NewOrganization("globex", "Globex")
	r.NoError(env.dbSvc.CreateOrganization(ctx, other))

	own := env.integration(env.org.UID, models.ConnectionTypeMQTT, true)
	foreign := env.integration(other.UID, models.ConnectionTypeMQTT, true)
	webhook := env.integration(env.org.UID, models.ConnectionTypeWebhook, true)
	disabled := env.integration(env.org.UID, models.ConnectionTypeMQTT, false)

	// Positive control: the org's own enabled MQTT integration.
	resp, err := env.svc.CreateCheck(ctx, env.org.Slug, mqttConnRequest("mqtt-own", own.UID))
	r.NoError(err)
	r.Equal(own.UID, resp.Config["connectionUid"])
	r.NotContains(resp.Config, "host")

	// Another organization's integration answers exactly as an unknown UID.
	_, foreignErr := env.svc.CreateCheck(ctx, env.org.Slug, mqttConnRequest("mqtt-foreign", foreign.UID))
	r.Error(foreignErr)

	_, unknownErr := env.svc.CreateCheck(ctx, env.org.Slug,
		mqttConnRequest("mqtt-unknown", "0190c0de-0000-7000-8000-000000000000"))
	r.Error(unknownErr)
	r.Equal(unknownErr.Error(), foreignErr.Error())
	r.Contains(unknownErr.Error(), "MQTT integration not found")
	r.Contains(unknownErr.Error(), "connectionUid")

	// A non-mqtt integration is refused the same way.
	_, webhookErr := env.svc.CreateCheck(ctx, env.org.Slug, mqttConnRequest("mqtt-webhook", webhook.UID))
	r.Error(webhookErr)
	r.Equal(unknownErr.Error(), webhookErr.Error())

	// A disabled integration is refused.
	_, disabledErr := env.svc.CreateCheck(ctx, env.org.Slug, mqttConnRequest("mqtt-disabled", disabled.UID))
	r.ErrorContains(disabledErr, "MQTT integration is disabled")
}

func TestValidateMQTTCheckReportsUnknownConnection(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env := newWarnEnv(t)

	resp, err := env.svc.ValidateCheck(t.Context(), env.org.Slug, &checks.ValidateCheckRequest{
		Type:   "mqtt",
		Slug:   "mqtt-validate",
		Config: map[string]any{"connectionUid": "0190c0de-0000-7000-8000-000000000000"},
	})
	r.NoError(err)
	r.False(resp.Valid)

	var found bool

	for _, field := range resp.Fields {
		if field.Name == "config.connectionUid" || field.Name == "connectionUid" {
			found = true

			r.Contains(field.Message, "MQTT integration not found")
		}
	}

	r.True(found, "fields: %+v", resp.Fields)
}
