// Package auditsystem turns the server configuration into the server-wide
// audit streams (spec 2026-12-16-07): which sinks are on, with which
// categories, and how each one sends. The configuration is the environment:
// SP_OTEL_AUDIT_* for OTLP through the server's OpenTelemetry exporter,
// SP_AUDIT_SYSLOG_* for syslog.
package auditsystem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/syslog"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// Environment variables named in the configuration errors.
const (
	EnvOTelAuditCategories   = "SP_OTEL_AUDIT_CATEGORIES"
	EnvSyslogHost            = "SP_AUDIT_SYSLOG_HOST"
	EnvSyslogPort            = "SP_AUDIT_SYSLOG_PORT"
	EnvSyslogTransport       = "SP_AUDIT_SYSLOG_TRANSPORT"
	EnvSyslogFraming         = "SP_AUDIT_SYSLOG_FRAMING"
	EnvSyslogFacility        = "SP_AUDIT_SYSLOG_FACILITY"
	EnvSyslogHostname        = "SP_AUDIT_SYSLOG_HOSTNAME"
	EnvSyslogCategories      = "SP_AUDIT_SYSLOG_CATEGORIES"
	syslogSettingCA          = "caCertificate"
	syslogSettingClientCert  = "clientCertificate"
	syslogSettingClientKey   = "clientKey"
	syslogSettingServerName  = "serverName"
	syslogMaxPort            = 65535
	syslogIntegrationUIDName = "system-syslog"
)

// ErrInvalidConfig wraps every refused server-wide stream setting. The
// message names the environment variable.
var ErrInvalidConfig = errors.New("invalid server-wide audit stream configuration")

func invalid(env, format string, args ...any) error {
	return fmt.Errorf("%w: %s %s", ErrInvalidConfig, env, fmt.Sprintf(format, args...))
}

// Specs returns the configured state of every server-wide sink, in
// models.SystemSinks order. An unknown category is an error naming its
// variable.
func Specs(cfg *config.Config) ([]auditstream.SystemStreamSpec, error) {
	otlpCategories, err := ParseCategories(EnvOTelAuditCategories, cfg.OTel.Audit.Categories)
	if err != nil {
		return nil, err
	}

	syslogCategories, err := ParseCategories(EnvSyslogCategories, cfg.Audit.Syslog.Categories)
	if err != nil {
		return nil, err
	}

	return []auditstream.SystemStreamSpec{
		{
			Sink:       models.SystemSinkOTLP,
			Enabled:    cfg.OTel.Enabled && cfg.OTel.Audit.Enabled,
			Categories: otlpCategories,
		},
		{
			Sink:       models.SystemSinkSyslog,
			Enabled:    strings.TrimSpace(cfg.Audit.Syslog.Host) != "",
			Categories: syslogCategories,
		},
	}, nil
}

// ParseCategories reads a comma-separated category list; empty is the
// default set of an audit stream.
func ParseCategories(env, raw string) ([]string, error) {
	var out []string

	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}

		if !models.IsEventCategory(name) {
			return nil, invalid(env, "names an unknown audit category %q (known: %s)",
				name, strings.Join(models.EventCategories(), ", "))
		}

		out = append(out, name)
	}

	if len(out) == 0 {
		return models.DefaultAuditStreamCategories(), nil
	}

	return auditstream.NormalizeCategories(out), nil
}

// Validate checks the server-wide stream configuration at boot: the
// categories, and every syslog setting with the integration's rules. The
// certificate files must be readable. The error names the variable.
func Validate(ctx context.Context, cfg *config.Config, now time.Time) error {
	if _, err := Specs(cfg); err != nil {
		return err
	}

	if strings.TrimSpace(cfg.Audit.Syslog.Host) == "" {
		return nil
	}

	settings, err := SyslogSettings(&cfg.Audit.Syslog)
	if err != nil {
		return err
	}

	if err := notifications.ValidateSyslogSettings(ctx, nil, settings, now); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalidConfig, syslogErrorEnv(err), err)
	}

	return nil
}

// syslogErrorEnv names the variable behind a certificate error of the shared
// syslog validation: the only errors left once SyslogSettings has checked
// the plain values.
func syslogErrorEnv(err error) string {
	message := err.Error()

	for _, pair := range [][2]string{
		{syslogSettingClientKey, config.EnvAuditSyslogClientKeyFile},
		{syslogSettingClientCert, config.EnvAuditSyslogClientCertFile},
		{syslogSettingCA, config.EnvAuditSyslogCAFile},
		{syslogSettingServerName, config.EnvAuditSyslogServerName},
	} {
		if strings.Contains(message, pair[0]) {
			return pair[1]
		}
	}

	return EnvSyslogHost
}

// SyslogSettings builds the settings of the syslog sink from the
// configuration, reading the certificate files. It checks each plain value
// with the variable named; the certificates are checked by the sink's own
// validation.
func SyslogSettings(cfg *config.AuditSyslogConfig) (models.JSONMap, error) {
	settings := models.JSONMap{"host": strings.TrimSpace(cfg.Host)}

	transport := strings.ToLower(strings.TrimSpace(cfg.Transport))
	switch transport {
	case "", notifications.SyslogTransportTLS:
		transport = notifications.SyslogTransportTLS
	case notifications.SyslogTransportTCP:
	default:
		return nil, invalid(EnvSyslogTransport, "must be tls or tcp")
	}

	settings["transport"] = transport

	if port := strings.TrimSpace(cfg.Port); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > syslogMaxPort {
			return nil, invalid(EnvSyslogPort, "must be a number from 1 to 65535")
		}

		settings["port"] = number
	}

	if err := plainSyslogValues(cfg, settings); err != nil {
		return nil, err
	}

	files := []struct {
		env, path, key string
	}{
		{config.EnvAuditSyslogCAFile, cfg.CAFile, syslogSettingCA},
		{config.EnvAuditSyslogClientCertFile, cfg.ClientCertFile, syslogSettingClientCert},
		{config.EnvAuditSyslogClientKeyFile, cfg.ClientKeyFile, syslogSettingClientKey},
	}

	for _, file := range files {
		path := strings.TrimSpace(file.path)
		if path == "" {
			continue
		}

		if transport == notifications.SyslogTransportTCP {
			return nil, invalid(file.env, "is a TLS setting: it cannot be set with %s=tcp", EnvSyslogTransport)
		}

		content, err := os.ReadFile(path) //nolint:gosec // operator-configured certificate path
		if err != nil {
			return nil, invalid(file.env, "cannot be read: %v", err)
		}

		settings[file.key] = string(content)
	}

	if name := strings.TrimSpace(cfg.ServerName); name != "" {
		if transport == notifications.SyslogTransportTCP {
			return nil, invalid(config.EnvAuditSyslogServerName,
				"is a TLS setting: it cannot be set with %s=tcp", EnvSyslogTransport)
		}

		settings[syslogSettingServerName] = name
	}

	return settings, nil
}

// plainSyslogValues checks and copies the framing and message header values.
func plainSyslogValues(cfg *config.AuditSyslogConfig, settings models.JSONMap) error {
	framing := strings.ToLower(strings.TrimSpace(cfg.Framing))
	if err := syslog.ValidateFraming(framing); err != nil {
		return invalid(EnvSyslogFraming, "%v", err)
	}

	settings["framing"] = framing

	if facility := strings.TrimSpace(cfg.Facility); facility != "" {
		if _, err := syslog.ParseFacility(facility); err != nil {
			return invalid(EnvSyslogFacility, "%v", err)
		}

		settings["facility"] = facility
	}

	appName := strings.TrimSpace(cfg.AppName)
	if err := syslog.ValidateAppName(appName); err != nil {
		return invalid(config.EnvAuditSyslogAppName, "%v", err)
	}

	settings["appName"] = appName

	hostname := strings.TrimSpace(cfg.Hostname)
	if err := syslog.ValidateHostname(hostname); err != nil {
		return invalid(EnvSyslogHostname, "%v", err)
	}

	settings["hostname"] = hostname

	return nil
}
