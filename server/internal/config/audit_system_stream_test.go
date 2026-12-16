package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAuditSystemStreamEnvBinds proves every SP_AUDIT_SYSLOG_* and
// SP_OTEL_AUDIT_* variable lands on its field (spec 2026-12-16-07): the
// single-word ones through koanf, the multi-word ones by hand.
func TestAuditSystemStreamEnvBinds(t *testing.T) { //nolint:paralleltest // t.Setenv in a loop
	values := map[string]string{
		"SP_OTEL_ENABLED":                  "true",
		"SP_OTEL_AUDIT_ENABLED":            "true",
		"SP_OTEL_AUDIT_CATEGORIES":         "auth,member",
		"SP_AUDIT_SYSLOG_HOST":             "collector.acme.internal",
		"SP_AUDIT_SYSLOG_PORT":             "6515",
		"SP_AUDIT_SYSLOG_TRANSPORT":        "tcp",
		"SP_AUDIT_SYSLOG_CA_FILE":          "/run/secrets/ca.pem",
		"SP_AUDIT_SYSLOG_CLIENT_CERT_FILE": "/run/secrets/client.pem",
		"SP_AUDIT_SYSLOG_CLIENT_KEY_FILE":  "/run/secrets/client.key",
		"SP_AUDIT_SYSLOG_SERVER_NAME":      "syslog.acme.internal",
		"SP_AUDIT_SYSLOG_FRAMING":          "newline",
		"SP_AUDIT_SYSLOG_FACILITY":         "local4",
		"SP_AUDIT_SYSLOG_APP_NAME":         "solidping-prod",
		"SP_AUDIT_SYSLOG_HOSTNAME":         "ping.acme.com",
		"SP_AUDIT_SYSLOG_CATEGORIES":       "auth",
	}
	for name, value := range values {
		t.Setenv(name, value)
	}

	r := require.New(t)
	cfg, err := Load()
	r.NoError(err)
	r.True(cfg.OTel.Audit.Enabled)
	r.Equal("auth,member", cfg.OTel.Audit.Categories)
	r.Equal(AuditSyslogConfig{
		Host: "collector.acme.internal", Port: "6515", Transport: "tcp",
		CAFile: "/run/secrets/ca.pem", ClientCertFile: "/run/secrets/client.pem",
		ClientKeyFile: "/run/secrets/client.key", ServerName: "syslog.acme.internal",
		Framing: "newline", Facility: "local4", AppName: "solidping-prod", Hostname: "ping.acme.com",
		Categories: "auth",
	}, cfg.Audit.Syslog)

	recognized := RecognizedEnvVars()
	for name := range values {
		r.Contains(recognized, name)
	}
}

// TestOTelAuditNeedsOTel: audit export without the OTel pipeline stops the
// boot with a message naming both variables.
func TestOTelAuditNeedsOTel(t *testing.T) {
	t.Setenv("SP_OTEL_AUDIT_ENABLED", "true")

	cfg, err := Load()
	require.NoError(t, err)

	err = cfg.Validate()
	require.ErrorIs(t, err, ErrOTelAuditNeedsOTel)
	require.Contains(t, err.Error(), "SP_OTEL_ENABLED")
}
