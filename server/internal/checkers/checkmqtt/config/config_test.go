package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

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
