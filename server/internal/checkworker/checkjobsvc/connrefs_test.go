package checkjobsvc_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

const (
	connOrg = "org-acme"
	connUID = "0190c0de-0000-7000-8000-00000000c0de"
)

// fakeConnStore counts its reads, so a test can assert none happened.
type fakeConnStore struct {
	conns map[string]*models.Integration
	reads int
}

func (f *fakeConnStore) GetChannel(_ context.Context, uid string) (*models.Integration, error) {
	f.reads++

	conn, ok := f.conns[uid]
	if !ok {
		return nil, sql.ErrNoRows
	}

	return conn, nil
}

// mqttIntegration builds an enabled mqtt integration of connOrg whose
// password sits in the encrypted private settings.
func mqttIntegration(t *testing.T, src *checkjobsvc.ConnectionSource, settings map[string]any) *models.Integration {
	t.Helper()

	public := models.JSONMap{}
	for key, value := range settings {
		if key != "password" {
			public[key] = value
		}
	}

	conn := &models.Integration{
		UID: connUID, OrganizationUID: connOrg, Type: models.ConnectionTypeMQTT, Enabled: true, Settings: public,
	}

	if password, ok := settings["password"]; ok {
		envelope, err := src.Creds.EncryptForOrg(t.Context(), connOrg, map[string]any{"password": password})
		require.NoError(t, err)

		conn.SettingsPrivate = &envelope
	}

	return conn
}

func newConnSource(t *testing.T) (*checkjobsvc.ConnectionSource, *fakeConnStore) {
	t.Helper()

	store := &fakeConnStore{conns: map[string]*models.Integration{}}

	return &checkjobsvc.ConnectionSource{Store: store, Creds: newEnabledCreds(t)}, store
}

func TestConnectionOverlayMapsBrokerURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url      string
		wantPort int
		wantTLS  bool
	}{
		{url: "mqtt://broker.acme.com", wantPort: 1883},
		{url: "mqtts://broker.acme.com", wantPort: 8883, wantTLS: true},
		{url: "mqtts://broker.acme.com:8884", wantPort: 8884, wantTLS: true},
		{url: "MQTT://broker.acme.com:1884", wantPort: 1884},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()

			src, store := newConnSource(t)
			store.conns[connUID] = mqttIntegration(t, src, map[string]any{"broker_url": tt.url})

			overlay, err := checkjobsvc.ConnectionOverlay(t.Context(), *src, connOrg, "mqtt",
				map[string]any{"connectionUid": connUID})
			require.NoError(t, err)
			require.Equal(t, "broker.acme.com", overlay["host"])
			require.Equal(t, tt.wantPort, overlay["port"])
			require.Contains(t, overlay, "connectionUid")
			require.Empty(t, overlay["connectionUid"])

			if tt.wantTLS {
				require.Equal(t, true, overlay["tls"])
			} else {
				require.NotContains(t, overlay, "tls")
			}

			require.NotContains(t, overlay, "verifySsl")
			require.NotContains(t, overlay, "password")
			require.Empty(t, checkjobsvc.ConnectionSecretValues(overlay))
		})
	}
}

func TestConnectionOverlayCredentialsAndVerify(t *testing.T) {
	t.Parallel()

	src, store := newConnSource(t)
	conn := mqttIntegration(t, src, map[string]any{
		"broker_url":      "mqtts://broker.acme.com",
		"username":        "acme",
		"password":        "s3cret-broker",
		"tls_skip_verify": true,
		"client_id":       "solidping-channel",
		"state_topic":     "acme/state",
	})
	store.conns[connUID] = conn

	// The password is only in the encrypted envelope.
	require.NotContains(t, conn.Settings, "password")
	require.NotContains(t, *conn.SettingsPrivate, "s3cret-broker")

	overlay, err := checkjobsvc.ConnectionOverlay(t.Context(), *src, connOrg, "mqtt",
		map[string]any{"connectionUid": connUID, "topic": "acme/health"})
	require.NoError(t, err)
	require.Equal(t, "acme", overlay["username"])
	require.Equal(t, "s3cret-broker", overlay["password"])
	require.Equal(t, false, overlay["verifySsl"])
	require.NotContains(t, overlay, "client_id")
	require.NotContains(t, overlay, "clientId")
	require.NotContains(t, overlay, "topic")
	require.Equal(t, []string{"s3cret-broker"}, checkjobsvc.ConnectionSecretValues(overlay))
}

func TestConnectionOverlayRefusals(t *testing.T) {
	t.Parallel()

	deleted := time.Now()

	tests := []struct {
		name    string
		mutate  func(conn *models.Integration)
		missing bool
		policy  *config.PolicySnapshot
		wantErr error
	}{
		{name: "unknown", missing: true, wantErr: checkjobsvc.ErrMQTTConnectionNotFound},
		{
			name:    "another organization",
			mutate:  func(conn *models.Integration) { conn.OrganizationUID = "org-other" },
			wantErr: checkjobsvc.ErrMQTTConnectionNotFound,
		},
		{
			name:    "another type",
			mutate:  func(conn *models.Integration) { conn.Type = models.ConnectionTypeWebhook },
			wantErr: checkjobsvc.ErrMQTTConnectionNotFound,
		},
		{
			name:    "deleted",
			mutate:  func(conn *models.Integration) { conn.DeletedAt = &deleted },
			wantErr: checkjobsvc.ErrMQTTConnectionNotFound,
		},
		{
			name:    "disabled",
			mutate:  func(conn *models.Integration) { conn.Enabled = false },
			wantErr: checkjobsvc.ErrMQTTConnectionDisabled,
		},
		{
			name:    "forbidden by policy",
			policy:  &config.PolicySnapshot{IntegrationsDisabled: []string{"mqtt"}},
			wantErr: checkjobsvc.ErrMQTTConnectionForbidden,
		},
		{
			name:    "bad scheme",
			mutate:  func(conn *models.Integration) { conn.Settings["broker_url"] = "ws://broker.acme.com" },
			wantErr: checkjobsvc.ErrMQTTConnectionUnreadable,
		},
		{
			name:    "no host",
			mutate:  func(conn *models.Integration) { conn.Settings["broker_url"] = "mqtt://" },
			wantErr: checkjobsvc.ErrMQTTConnectionUnreadable,
		},
		{
			name:    "bad port",
			mutate:  func(conn *models.Integration) { conn.Settings["broker_url"] = "mqtt://broker.acme.com:70000" },
			wantErr: checkjobsvc.ErrMQTTConnectionUnreadable,
		},
		{
			name: "undecryptable",
			mutate: func(conn *models.Integration) {
				broken := "enc:v1:broken"
				conn.SettingsPrivate = &broken
			},
			wantErr: checkjobsvc.ErrMQTTConnectionUnreadable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			src, store := newConnSource(t)

			if !tt.missing {
				conn := mqttIntegration(t, src, map[string]any{"broker_url": "mqtt://broker.acme.com", "password": "pw"})
				if tt.mutate != nil {
					tt.mutate(conn)
				}

				store.conns[connUID] = conn
			}

			if tt.policy != nil {
				src.Config = &config.Config{}
				src.Config.EnableLivePolicy()
				src.Config.PublishPolicy(tt.policy)
			}

			overlay, err := checkjobsvc.ConnectionOverlay(t.Context(), *src, connOrg, "mqtt",
				map[string]any{"connectionUid": connUID})
			require.ErrorIs(t, err, tt.wantErr)
			require.Nil(t, overlay)
		})
	}
}

func TestConnectionOverlaySkipsWithoutReference(t *testing.T) {
	t.Parallel()

	src, store := newConnSource(t)

	for _, tc := range []struct {
		checkType string
		cfg       map[string]any
	}{
		{checkType: "http", cfg: map[string]any{"connectionUid": connUID}},
		{checkType: "mqtt", cfg: map[string]any{"host": "broker.acme.com"}},
		{checkType: "mqtt", cfg: nil},
	} {
		overlay, err := checkjobsvc.ConnectionOverlay(t.Context(), *src, connOrg, tc.checkType, tc.cfg)
		require.NoError(t, err)
		require.Empty(t, overlay)
		require.NotNil(t, overlay)
	}

	require.Zero(t, store.reads)

	// A source with no store resolves nothing.
	_, err := checkjobsvc.ConnectionOverlay(t.Context(), checkjobsvc.ConnectionSource{}, connOrg, "mqtt",
		map[string]any{"connectionUid": connUID})
	require.ErrorIs(t, err, checkjobsvc.ErrMQTTConnectionNotFound)
}
