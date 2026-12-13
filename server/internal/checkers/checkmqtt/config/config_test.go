package config_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
)

func TestSubscribeConfigValidation(t *testing.T) {
	t.Parallel()

	assertion := map[string]any{"type": "assertion", "path": "$.state", "operator": "eq", "value": "ok"}

	tests := []struct {
		name    string
		cfg     map[string]any
		wantErr string
	}{
		{name: "roundtrip default", cfg: map[string]any{}},
		{name: "unknown mode", cfg: map[string]any{"mode": "listen"}, wantErr: "mode"},
		{name: "roundtrip refuses wildcards", cfg: map[string]any{"topic": "a/#"}, wantErr: "wildcards"},
		{
			name:    "roundtrip refuses subscribe keys",
			cfg:     map[string]any{"waitForPath": "$.state"},
			wantErr: "only applies with mode",
		},
		{name: "subscribe needs a topic", cfg: map[string]any{"mode": "subscribe"}, wantErr: "topic"},
		{name: "subscribe allows wildcards", cfg: map[string]any{"mode": "subscribe", "topic": "device/+/report"}},
		{
			name:    "request topic without wildcards",
			cfg:     map[string]any{"mode": "subscribe", "topic": "a", "requestTopic": "b/#"},
			wantErr: "requestTopic",
		},
		{
			name:    "payload needs a request topic",
			cfg:     map[string]any{"mode": "subscribe", "topic": "a", "requestPayload": "{}"},
			wantErr: "requestTopic",
		},
		{
			name:    "invalid waitForPath",
			cfg:     map[string]any{"mode": "subscribe", "topic": "a", "waitForPath": "$[[["},
			wantErr: "waitForPath",
		},
		{
			name: "invalid assertion",
			cfg: map[string]any{"mode": "subscribe", "topic": "a", "jsonPathAssertions": map[string]any{
				"type": "assertion", "path": "$.state", "operator": "nope",
			}},
			wantErr: "jsonPathAssertions",
		},
		{
			name:    "invalid output path",
			cfg:     map[string]any{"mode": "subscribe", "topic": "a", "outputPaths": []any{"$.state", "$[[["}},
			wantErr: "outputPaths",
		},
		{
			name:    "empty output path",
			cfg:     map[string]any{"mode": "subscribe", "topic": "a", "outputPaths": []any{""}},
			wantErr: "outputPaths",
		},
		{
			name:    "output paths must be strings",
			cfg:     map[string]any{"mode": "subscribe", "topic": "a", "outputPaths": "$.state"},
			wantErr: "outputPaths",
		},
		{
			name:    "roundtrip refuses output paths",
			cfg:     map[string]any{"outputPaths": []any{"$.state"}},
			wantErr: "only applies with mode",
		},
		{
			name: "full subscribe config",
			cfg: map[string]any{
				"mode": "subscribe", "topic": "a", "requestTopic": "b", "requestPayload": "{}",
				"waitForPath": "$.state", "jsonPathAssertions": assertion, "verifySsl": false,
				"outputPaths": []any{"$.state", "$.errors[*]"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			raw := map[string]any{"host": "printer.local"}

			for k, v := range tt.cfg {
				raw[k] = v
			}

			cfg := &config.MQTTConfig{}

			err := cfg.FromMap(raw)
			if err == nil {
				err = cfg.Validate()
			}
			if tt.wantErr != "" {
				r.Error(err)
				r.Contains(err.Error(), tt.wantErr)

				return
			}

			r.NoError(err)

			// GetConfig -> FromMap round-trips.
			again := &config.MQTTConfig{}
			r.NoError(again.FromMap(cfg.GetConfig()))
			r.Equal(cfg.GetConfig(), again.GetConfig())
		})
	}
}

func TestRoundtripConfigGainsNoKey(t *testing.T) {
	t.Parallel()

	cfg := &config.MQTTConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{"host": "broker.local", "verifySsl": true}))
	require.Equal(t, map[string]any{"host": "broker.local"}, cfg.GetConfig())
}

func TestConnectionUIDValidation(t *testing.T) {
	t.Parallel()

	const uid = "0190c0de-0000-7000-8000-000000000001"

	t.Run("alone is valid without host", func(t *testing.T) {
		t.Parallel()

		cfg := &config.MQTTConfig{}
		require.NoError(t, cfg.FromMap(map[string]any{"connectionUid": uid, "topic": "acme/health"}))
		require.NoError(t, cfg.Validate())
	})

	t.Run("neither connectionUid nor host", func(t *testing.T) {
		t.Parallel()

		cfg := &config.MQTTConfig{}
		require.NoError(t, cfg.FromMap(map[string]any{}))

		var cerr *checkerdef.ConfigError
		require.ErrorAs(t, cfg.Validate(), &cerr)
		require.Equal(t, "host", cerr.Parameter)
	})

	t.Run("not a string", func(t *testing.T) {
		t.Parallel()

		cfg := &config.MQTTConfig{}

		var cerr *checkerdef.ConfigError
		require.ErrorAs(t, cfg.FromMap(map[string]any{"connectionUid": 12}), &cerr)
		require.Equal(t, "connectionUid", cerr.Parameter)
	})

	exclusive := map[string]any{
		"host":      "broker.acme.com",
		"port":      1884,
		"username":  "acme",
		"password":  "s3cret",
		"tls":       true,
		"verifySsl": false,
	}

	for key, value := range exclusive {
		t.Run("refuses "+key, func(t *testing.T) {
			t.Parallel()

			cfg := &config.MQTTConfig{}
			require.NoError(t, cfg.FromMap(map[string]any{"connectionUid": uid, key: value}))

			err := cfg.Validate()

			var cerr *checkerdef.ConfigError
			require.ErrorAs(t, err, &cerr)
			require.Equal(t, key, cerr.Parameter)
			require.Contains(t, err.Error(), key)
		})
	}
}

func TestConnectionUIDRoundTrip(t *testing.T) {
	t.Parallel()

	const uid = "0190c0de-0000-7000-8000-000000000001"

	cfg := &config.MQTTConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{"connectionUid": uid, "topic": "acme/health"}))

	out := cfg.GetConfig()
	require.Equal(t, uid, out["connectionUid"])
	require.NotContains(t, out, "host")

	again := &config.MQTTConfig{}
	require.NoError(t, again.FromMap(out))
	require.Equal(t, uid, again.ConnectionUID)
	require.NoError(t, again.Validate())

	// Without connectionUid, host is written as before and no connectionUid key appears.
	plain := &config.MQTTConfig{}
	require.NoError(t, plain.FromMap(map[string]any{"host": "broker.acme.com"}))
	require.Equal(t, map[string]any{"host": "broker.acme.com"}, plain.GetConfig())
}

func TestConnectionUIDSpecDefaults(t *testing.T) {
	t.Parallel()

	const uid = "0190c0de-0000-7000-8000-000000000001"

	slugRe := regexp.MustCompile(`^[a-z][a-z0-9-]{2,99}$`)

	tests := []struct {
		name     string
		cfg      map[string]any
		wantName string
		wantSlug string
	}{
		{
			name:     "roundtrip default topic",
			cfg:      map[string]any{"connectionUid": uid},
			wantName: "solidping/healthcheck",
			wantSlug: "mqtt-solidping-healthcheck",
		},
		{
			name:     "subscribe topic",
			cfg:      map[string]any{"connectionUid": uid, "mode": "subscribe", "topic": "home/+/Sensor_1"},
			wantName: "home/+/Sensor_1",
			wantSlug: "mqtt-home-sensor-1",
		},
		{
			name:     "symbols only",
			cfg:      map[string]any{"connectionUid": uid, "mode": "subscribe", "topic": "#"},
			wantName: "#",
			wantSlug: "mqtt-topic",
		},
		{
			name: "long topic",
			cfg: map[string]any{
				"connectionUid": uid, "mode": "subscribe", "topic": strings.Repeat("abcdefghi/", 20),
			},
			wantName: strings.Repeat("abcdefghi/", 20),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := &checkerdef.CheckSpec{Config: tt.cfg}
			require.NoError(t, config.ValidateSpec(spec))
			require.Equal(t, tt.wantName, spec.Name)
			require.Regexp(t, slugRe, spec.Slug)
			require.NotContains(t, spec.Slug, "0190c0de")
			require.NotContains(t, spec.Name, uid)

			if tt.wantSlug != "" {
				require.Equal(t, tt.wantSlug, spec.Slug)
			}
		})
	}

	// Host-based defaults stay as they were.
	spec := &checkerdef.CheckSpec{Config: map[string]any{"host": "broker.acme.com"}}
	require.NoError(t, config.ValidateSpec(spec))
	require.Equal(t, "broker.acme.com:1883", spec.Name)
	require.Equal(t, "mqtt-broker-acme-com", spec.Slug)
}

func TestConnectionUIDSchemaHints(t *testing.T) {
	t.Parallel()

	cfg := &config.MQTTConfig{}
	require.Equal(t, [][]string{{"connectionUid", "host"}}, cfg.SchemaExclusiveGroups())

	for _, baseline := range cfg.SchemaBaselines() {
		spec := &checkerdef.CheckSpec{Config: baseline}
		require.NoError(t, config.ValidateSpec(spec), "a schema baseline must be a valid config")
	}

	require.NotEmpty(t, cfg.SchemaNotes())
	require.Contains(t, cfg.SchemaNotes()[0], "connectionUid")
}
