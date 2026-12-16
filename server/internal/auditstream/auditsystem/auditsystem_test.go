package auditsystem_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream/auditsystem"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func TestSpecsFollowTheConfiguration(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	specs, err := auditsystem.Specs(&config.Config{})
	r.NoError(err)
	r.Len(specs, 2)
	r.Equal(models.SystemSinkOTLP, specs[0].Sink)
	r.False(specs[0].Enabled)
	r.Equal(models.DefaultAuditStreamCategories(), specs[0].Categories)
	r.Equal(models.SystemSinkSyslog, specs[1].Sink)
	r.False(specs[1].Enabled)

	cfg := &config.Config{}
	cfg.OTel.Enabled = true
	cfg.OTel.Audit.Enabled = true
	cfg.OTel.Audit.Categories = " member , auth,member"
	cfg.Audit.Syslog.Host = "collector.acme.internal"
	cfg.Audit.Syslog.Categories = "check"

	specs, err = auditsystem.Specs(cfg)
	r.NoError(err)
	r.True(specs[0].Enabled)
	r.Equal([]string{"auth", "member"}, specs[0].Categories)
	r.True(specs[1].Enabled)
	r.Equal([]string{"check"}, specs[1].Categories)

	// OTLP audit without the OTel pipeline is off (config.Validate refuses it).
	cfg.OTel.Enabled = false
	specs, err = auditsystem.Specs(cfg)
	r.NoError(err)
	r.False(specs[0].Enabled)
}

func TestValidateNamesTheVariable(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.pem")
	garbage := filepath.Join(dir, "garbage.pem")
	require.NoError(t, os.WriteFile(garbage, []byte("not a certificate"), 0o600))

	ca := testsupport.NewTestCA(t)
	caFile := filepath.Join(dir, "ca.pem")
	require.NoError(t, os.WriteFile(caFile, []byte(ca.PEM()), 0o600))

	cases := []struct {
		name string
		edit func(cfg *config.Config)
		env  string
	}{
		{
			"unknown OTLP category", func(cfg *config.Config) { cfg.OTel.Audit.Categories = "auth,bogus" },
			"SP_OTEL_AUDIT_CATEGORIES",
		},
		{
			"unknown syslog category", func(cfg *config.Config) { cfg.Audit.Syslog.Categories = "nope" },
			"SP_AUDIT_SYSLOG_CATEGORIES",
		},
		{
			"bad transport", func(cfg *config.Config) { cfg.Audit.Syslog.Transport = "udp" },
			"SP_AUDIT_SYSLOG_TRANSPORT",
		},
		{"bad port", func(cfg *config.Config) { cfg.Audit.Syslog.Port = "70000" }, "SP_AUDIT_SYSLOG_PORT"},
		{"bad framing", func(cfg *config.Config) { cfg.Audit.Syslog.Framing = "nul" }, "SP_AUDIT_SYSLOG_FRAMING"},
		{
			"bad facility", func(cfg *config.Config) { cfg.Audit.Syslog.Facility = "kitchen" },
			"SP_AUDIT_SYSLOG_FACILITY",
		},
		{
			"bad app name", func(cfg *config.Config) { cfg.Audit.Syslog.AppName = "has space" },
			"SP_AUDIT_SYSLOG_APP_NAME",
		},
		{"bad hostname", func(cfg *config.Config) { cfg.Audit.Syslog.Hostname = "a b" }, "SP_AUDIT_SYSLOG_HOSTNAME"},
		{
			"unreadable CA file", func(cfg *config.Config) { cfg.Audit.Syslog.CAFile = missing },
			"SP_AUDIT_SYSLOG_CA_FILE",
		},
		{
			"CA file that is not a certificate", func(cfg *config.Config) { cfg.Audit.Syslog.CAFile = garbage },
			"SP_AUDIT_SYSLOG_CA_FILE",
		},
		{
			"client cert without key", func(cfg *config.Config) { cfg.Audit.Syslog.ClientCertFile = caFile },
			"SP_AUDIT_SYSLOG_CLIENT_KEY_FILE",
		},
		{"TLS file with tcp", func(cfg *config.Config) {
			cfg.Audit.Syslog.Transport = "tcp"
			cfg.Audit.Syslog.CAFile = caFile
		}, "SP_AUDIT_SYSLOG_CA_FILE"},
		{"server name with tcp", func(cfg *config.Config) {
			cfg.Audit.Syslog.Transport = "tcp"
			cfg.Audit.Syslog.ServerName = "syslog.acme.internal"
		}, "SP_AUDIT_SYSLOG_SERVER_NAME"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg := &config.Config{}
			cfg.Audit.Syslog.Host = "collector.acme.internal"
			tc.edit(cfg)

			err := auditsystem.Validate(t.Context(), cfg, time.Now())
			require.ErrorIs(t, err, auditsystem.ErrInvalidConfig)
			require.Contains(t, err.Error(), tc.env)
		})
	}

	// A complete, valid configuration passes; nothing configured passes.
	cfg := &config.Config{}
	cfg.Audit.Syslog = config.AuditSyslogConfig{
		Host: "collector.acme.internal", Port: "6514", CAFile: caFile, ServerName: "localhost",
		Framing: "newline", Facility: "local4", AppName: "solidping-prod", Hostname: "ping.acme.com",
		Categories: "auth,member",
	}
	require.NoError(t, auditsystem.Validate(t.Context(), cfg, time.Now()))
	require.NoError(t, auditsystem.Validate(t.Context(), &config.Config{}, time.Now()))
}

func TestResolveOnlyConfiguredSinks(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var nilResolver *auditsystem.Resolver

	_, _, ok := nilResolver.Resolve(models.SystemSinkOTLP)
	r.False(ok)

	resolver := &auditsystem.Resolver{Config: &config.Config{}}

	for _, sink := range []string{models.SystemSinkOTLP, models.SystemSinkSyslog, "webhook"} {
		_, _, ok = resolver.Resolve(sink)
		r.False(ok, sink)
	}

	// OTLP on, but no provider in this process: it waits.
	resolver.Config.OTel.Enabled = true
	resolver.Config.OTel.Audit.Enabled = true
	_, _, ok = resolver.Resolve(models.SystemSinkOTLP)
	r.False(ok)

	// A certificate file removed after the boot: the stream fails with the
	// error instead of waiting silently.
	resolver.Config.Audit.Syslog.Host = "collector.acme.internal"
	resolver.Config.Audit.Syslog.CAFile = filepath.Join(t.TempDir(), "gone.pem")

	sink, target, ok := resolver.Resolve(models.SystemSinkSyslog)
	r.True(ok)
	r.NotNil(target)
	r.Equal(1, sink.MaxBatch())

	accepted, err := sink.Deliver(t.Context(), target, nil)
	r.Zero(accepted)
	r.ErrorContains(err, "SP_AUDIT_SYSLOG_CA_FILE")
}
