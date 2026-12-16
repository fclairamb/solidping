package audit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
)

var errDBDown = errors.New("db down")

// paramStore is an in-memory audit.ParameterStore.
type paramStore struct {
	system map[string]any
	org    map[string]any
	err    error
}

func (s *paramStore) GetSystemParameter(_ context.Context, key string) (*models.Parameter, error) {
	value, ok := s.system[key]
	if !ok {
		return nil, nil //nolint:nilnil // the db.Service contract: nil when absent
	}

	return &models.Parameter{Key: key, Value: models.JSONMap{models.ParameterValueKey: value}}, nil
}

func (s *paramStore) GetOrgParameter(_ context.Context, orgUID, key string) (*models.Parameter, error) {
	if s.err != nil {
		return nil, s.err
	}

	value, ok := s.org[key]
	if !ok {
		return nil, nil //nolint:nilnil // the db.Service contract: nil when absent
	}

	return &models.Parameter{
		OrganizationUID: &orgUID, Key: key, Value: models.JSONMap{models.ParameterValueKey: value},
	}, nil
}

func retentionConfig(window, maximum int) *config.Config {
	return &config.Config{Audit: config.AuditConfig{RetentionDays: window, RetentionMaxDays: maximum}}
}

func TestRetentionKeysMatchSystemConfig(t *testing.T) {
	t.Parallel()

	require.Equal(t, audit.ParamKeyRetentionDays, string(systemconfig.KeyAuditRetentionDays))
	require.Equal(t, audit.ParamKeyRetentionMaxDays, string(systemconfig.KeyAuditRetentionMaxDays))
}

//nolint:paralleltest // t.Setenv: the server tiers read the process environment
func TestEffectiveRetention(t *testing.T) {
	t.Setenv("SP_AUDIT_RETENTION_DAYS", "")
	t.Setenv(config.EnvAuditRetentionMaxDays, "")

	org := func(value any) *paramStore {
		return &paramStore{org: map[string]any{audit.ParamKeyRetentionDays: value}}
	}

	tests := []struct {
		name   string
		store  *paramStore
		cfg    *config.Config
		expect audit.Retention
	}{
		{
			name: "no organization value", store: &paramStore{}, cfg: retentionConfig(365, 1095),
			expect: audit.Retention{Days: 365, Source: "server", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "organization value above the window", store: org(float64(730)), cfg: retentionConfig(365, 1095),
			expect: audit.Retention{Days: 730, Source: "organization", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "above the maximum is clamped", store: org(float64(5000)), cfg: retentionConfig(365, 1095),
			expect: audit.Retention{Days: 1095, Source: "organization", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "below the window is ignored", store: org(float64(100)), cfg: retentionConfig(365, 1095),
			expect: audit.Retention{Days: 365, Source: "server", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "server keeps for ever: the organization value has no effect", store: org(float64(730)),
			cfg:    retentionConfig(0, 1095),
			expect: audit.Retention{Source: "server"},
		},
		{
			name: "maximum below the window reads as the window", store: org(float64(400)), cfg: retentionConfig(365, 200),
			expect: audit.Retention{Days: 365, Source: "server", DefaultDays: 365, MaxDays: 365},
		},
		{
			name: "string value", store: org("800"), cfg: retentionConfig(365, 1095),
			expect: audit.Retention{Days: 800, Source: "organization", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "unparseable value: the server window", store: org("soon"), cfg: retentionConfig(365, 1095),
			expect: audit.Retention{Days: 365, Source: "server", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "read error: the server window", store: &paramStore{err: errDBDown},
			cfg:    retentionConfig(365, 1095),
			expect: audit.Retention{Days: 365, Source: "server", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "system parameters", store: &paramStore{system: map[string]any{
				audit.ParamKeyRetentionDays: float64(90), audit.ParamKeyRetentionMaxDays: "180",
			}},
			cfg:    retentionConfig(365, 1095),
			expect: audit.Retention{Days: 90, Source: "server", DefaultDays: 90, MaxDays: 180},
		},
		{
			name: "unparseable system parameter falls through", store: &paramStore{system: map[string]any{
				audit.ParamKeyRetentionMaxDays: "lots",
			}},
			cfg:    retentionConfig(365, 1095),
			expect: audit.Retention{Days: 365, Source: "server", DefaultDays: 365, MaxDays: 1095},
		},
		{
			name: "no configuration: the defaults", store: &paramStore{}, cfg: nil,
			expect: audit.Retention{Days: 365, Source: "server", DefaultDays: 365, MaxDays: 1095},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := audit.EffectiveRetention(t.Context(), tc.store, tc.cfg, "org-1")
			require.Equal(t, tc.expect, got)
		})
	}
}

func TestOrgRetentionReportsUnreadableValues(t *testing.T) {
	t.Parallel()

	cfg := retentionConfig(365, 1095)
	noEnv := func(string) (string, bool) { return "", false }

	server := audit.ServerRetentionWithEnv(t.Context(), &paramStore{}, cfg, noEnv)
	_, err := server.WithOrgParameter(&models.Parameter{Value: models.JSONMap{models.ParameterValueKey: "x"}})
	require.ErrorIs(t, err, audit.ErrUnparseableRetention)

	same, err := server.WithOrgParameter(nil)
	require.NoError(t, err)
	require.Equal(t, server, same)

	unraisable := audit.ServerRetentionWithEnv(t.Context(), nil, retentionConfig(365, 365), noEnv)
	same, err = unraisable.WithOrgParameter(&models.Parameter{Value: models.JSONMap{models.ParameterValueKey: "x"}})
	require.NoError(t, err, "nothing can be raised: the stored value is not even read")
	require.Equal(t, unraisable, same)
}

func TestServerRetentionEnvironment(t *testing.T) {
	t.Parallel()

	env := func(values map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			v, ok := values[key]

			return v, ok
		}
	}

	cfg := retentionConfig(365, 1095)

	got := audit.ServerRetentionWithEnv(t.Context(), nil, cfg, env(map[string]string{
		"SP_AUDIT_RETENTION_DAYS": "30", config.EnvAuditRetentionMaxDays: "60",
	}))
	require.Equal(t, audit.Retention{Days: 30, Source: "server", DefaultDays: 30, MaxDays: 60}, got)

	got = audit.ServerRetentionWithEnv(t.Context(), nil, cfg, env(map[string]string{"SP_AUDIT_RETENTION_DAYS": "abc"}))
	require.Equal(t, 365, got.Days, "garbage falls through")

	got = audit.ServerRetentionWithEnv(t.Context(), nil, cfg, env(map[string]string{"SP_AUDIT_RETENTION_DAYS": "-1"}))
	require.True(t, got.KeptForever())
	require.False(t, got.CanRaise())
}

func TestRetentionHorizonAndValidation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	r := audit.Retention{Days: 730, Source: "organization", DefaultDays: 365, MaxDays: 1095}

	horizon, ok := r.Horizon(now)
	require.True(t, ok)
	require.Equal(t, now.AddDate(0, 0, -730), horizon)

	_, ok = audit.Retention{}.Horizon(now)
	require.False(t, ok, "kept for ever: no horizon")

	require.True(t, r.ValidOrgDays(730))
	require.True(t, r.ValidOrgDays(1095))
	require.False(t, r.ValidOrgDays(365), "the window itself is not a raise")
	require.False(t, r.ValidOrgDays(1096))
}

func TestParameterInt(t *testing.T) {
	t.Parallel()

	value := func(v any) *models.Parameter {
		return &models.Parameter{Value: models.JSONMap{models.ParameterValueKey: v}}
	}

	for _, tc := range []struct {
		param *models.Parameter
		n     int
		ok    bool
	}{
		{nil, 0, false},
		{value(float64(3)), 3, true},
		{value(4), 4, true},
		{value(int64(5)), 5, true},
		{value(" 6 "), 6, true},
		{value("x"), 0, false},
		{value(true), 0, false},
	} {
		n, ok := audit.ParameterInt(tc.param)
		require.Equal(t, tc.n, n)
		require.Equal(t, tc.ok, ok)
	}
}
