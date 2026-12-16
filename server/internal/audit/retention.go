package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Retention per organization (spec 2026-12-16-32).
//
// The server keeps the audit trail for a window (SP_AUDIT_RETENTION_DAYS, 365
// days by default). An organization owner may RAISE it for their organization,
// up to a server maximum (SP_AUDIT_RETENTION_MAX_DAYS, 1095 by default), so the
// trail of a SOC 2 Type II window is still there when the auditor asks for it.
// Shortening it below the server window is not offered: an owner could then
// erase the trail of their own actions sooner.
//
// Everything that needs the horizon of an organization goes through
// EffectiveRetention or OrgRetention: the events_cleanup sweep, the org
// settings API, the evidence pack and the audit stream engine.

const (
	// RetentionSourceOrganization is the source when the organization raised
	// its retention.
	RetentionSourceOrganization = "organization"
	// RetentionSourceServer is the source when the server window applies.
	RetentionSourceServer = "server"

	// ParamKeyRetentionDays is both the system parameter of the server window
	// and the org parameter of an organization's own retention (same key, the
	// precedent being auth.session_max_duration). Same string as
	// systemconfig.KeyAuditRetentionDays, which this package cannot import.
	ParamKeyRetentionDays = "audit.retention_days"
	// ParamKeyRetentionMaxDays is the system parameter of the server maximum.
	ParamKeyRetentionMaxDays = "audit.retention_max_days"

	envRetentionDays = "SP_AUDIT_RETENTION_DAYS"

	day = 24 * time.Hour
)

// ErrUnparseableRetention is returned when an organization's stored retention
// is not a number. The sweep then leaves that organization alone for the run.
var ErrUnparseableRetention = errors.New("unparseable audit retention parameter")

// Retention is the audit horizon of one organization.
type Retention struct {
	// Days is how long the organization's events are kept; 0 = for ever.
	Days int
	// Source is RetentionSourceOrganization or RetentionSourceServer.
	Source string
	// DefaultDays is the server window (0 = for ever).
	DefaultDays int
	// MaxDays is the highest value an organization may set. Equal to
	// DefaultDays when nothing can be raised.
	MaxDays int
}

// KeptForever reports whether nothing is ever deleted.
func (r Retention) KeptForever() bool { return r.Days <= 0 }

// CanRaise reports whether an organization may set a longer retention.
func (r Retention) CanRaise() bool { return r.DefaultDays > 0 && r.MaxDays > r.DefaultDays }

// Horizon is the oldest instant still kept at now. ok is false when events are
// kept for ever.
func (r Retention) Horizon(now time.Time) (time.Time, bool) {
	if r.KeptForever() {
		return time.Time{}, false
	}

	return now.Add(-time.Duration(r.Days) * day), true
}

// ValidOrgDays reports whether an organization may store days: above the
// server window and at most the maximum. 0 (removing the value) is always
// valid and is not checked here.
func (r Retention) ValidOrgDays(days int) bool {
	return r.CanRaise() && days > r.DefaultDays && days <= r.MaxDays
}

// WithOrgParameter applies an organization's stored retention to the server
// retention r. A nil parameter keeps r. A value at or below the server window
// is ignored; one above the maximum is clamped to it (the operator lowered the
// maximum since), at read time, never rewritten. An unparseable value is an
// error: the caller decides what that means (the sweep skips the org).
func (r Retention) WithOrgParameter(param *models.Parameter) (Retention, error) {
	if param == nil || !r.CanRaise() {
		return r, nil
	}

	days, ok := ParameterInt(param)
	if !ok {
		return r, ErrUnparseableRetention
	}

	if days <= r.DefaultDays {
		return r, nil
	}

	r.Days = min(days, r.MaxDays)
	r.Source = RetentionSourceOrganization

	return r, nil
}

// ParameterStore is the slice of db.Service the resolution reads.
type ParameterStore interface {
	GetSystemParameter(ctx context.Context, key string) (*models.Parameter, error)
	GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error)
}

// ServerRetention resolves the server window and maximum from the process
// environment. Source is server, Days the window.
func ServerRetention(ctx context.Context, store ParameterStore, cfg *config.Config) Retention {
	return ServerRetentionWithEnv(ctx, store, cfg, os.LookupEnv)
}

// ServerRetentionWithEnv is ServerRetention with an injected environment.
//
// Window precedence: SP_AUDIT_RETENTION_DAYS, then the audit.retention_days
// system parameter, then the config value, then 365. At every tier a value
// <= 0 means "keep for ever", an explicit choice; only an absent or
// unparseable value falls through. The maximum follows the same tiers
// (SP_AUDIT_RETENTION_MAX_DAYS, audit.retention_max_days, config, 1095), and a
// maximum below the window reads as the window.
func ServerRetentionWithEnv(
	ctx context.Context, store ParameterStore, cfg *config.Config, lookupEnv func(string) (string, bool),
) Retention {
	window := keepForeverAsZero(resolveDays(ctx, store, lookupEnv, envRetentionDays, ParamKeyRetentionDays,
		func(c *config.Config) int { return c.Audit.RetentionDays }, cfg, config.DefaultAuditRetentionDays))

	if window == 0 {
		return Retention{Source: RetentionSourceServer}
	}

	maxDays := resolveDays(ctx, store, lookupEnv, config.EnvAuditRetentionMaxDays, ParamKeyRetentionMaxDays,
		func(c *config.Config) int { return c.Audit.RetentionMaxDays }, cfg, config.DefaultAuditRetentionMaxDays)

	return Retention{Days: window, Source: RetentionSourceServer, DefaultDays: window, MaxDays: max(maxDays, window)}
}

// OrgRetention resolves the retention of one organization. A parameter that
// cannot be read or parsed is an error, with the server retention returned
// alongside.
func OrgRetention(
	ctx context.Context, store ParameterStore, cfg *config.Config, orgUID string,
) (Retention, error) {
	server := ServerRetention(ctx, store, cfg)
	if store == nil || !server.CanRaise() {
		return server, nil
	}

	param, err := store.GetOrgParameter(ctx, orgUID, ParamKeyRetentionDays)
	if err != nil {
		return server, fmt.Errorf("read audit retention of org %s: %w", orgUID, err)
	}

	return server.WithOrgParameter(param)
}

// EffectiveRetention is OrgRetention for display and horizons: an unreadable
// organization value is logged and the server retention applies. Never use it
// to delete (the sweep calls OrgRetention and skips the organization instead).
func EffectiveRetention(ctx context.Context, store ParameterStore, cfg *config.Config, orgUID string) Retention {
	retention, err := OrgRetention(ctx, store, cfg, orgUID)
	if err != nil {
		slog.WarnContext(ctx, "Audit retention of the organization could not be read; using the server window",
			"orgUid", orgUID, "error", err)
	}

	return retention
}

func resolveDays(
	ctx context.Context, store ParameterStore, lookupEnv func(string) (string, bool),
	env, key string, fromConfig func(*config.Config) int, cfg *config.Config, fallback int,
) int {
	if raw, ok := lookupEnv(env); ok && strings.TrimSpace(raw) != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			return n
		}

		slog.WarnContext(ctx, "Ignoring unparseable audit retention variable, falling through",
			"variable", env, "value", raw)
	}

	if store != nil {
		param, err := store.GetSystemParameter(ctx, key)
		if err == nil && param != nil {
			if n, ok := ParameterInt(param); ok {
				return n
			}

			slog.WarnContext(ctx, "Ignoring unparseable audit retention parameter, falling through", "key", key)
		}
	}

	if cfg != nil {
		return fromConfig(cfg)
	}

	return fallback
}

// keepForeverAsZero normalizes any non-positive retention to 0 (keep forever).
func keepForeverAsZero(n int) int {
	if n <= 0 {
		return 0
	}

	return n
}

// ParameterInt reads an integer stored as a JSON number or a numeric string.
func ParameterInt(param *models.Parameter) (int, bool) {
	if param == nil {
		return 0, false
	}

	switch n := param.Value[models.ParameterValueKey].(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return parsed, true
		}
	}

	return 0, false
}
