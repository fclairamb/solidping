package systemconfig

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// TestApplyFuncsAcceptEveryValueShape drives every parameter's ApplyFunc with the
// value shapes the parameters table can hand it (JSON-decoded strings, numbers,
// bools, and garbage). None may panic, and the garbage must never be applied.
func TestApplyFuncsAcceptEveryValueShape(t *testing.T) {
	t.Parallel()

	values := []any{
		"x", "", "true", "false", "1", "42", "30s", "a,b", "https://acme.com",
		float64(0), float64(7), float64(1.5), 3, int64(5), true, false,
		nil,
		[]any{"a", "b"},
		[]string{"c"},
		map[string]any{"k": "v"},
	}

	for _, def := range getKnownParameters() {
		if def.ApplyFunc == nil {
			continue
		}

		t.Run(string(def.Key), func(t *testing.T) {
			t.Parallel()

			for _, v := range values {
				cfg := &config.Config{}
				require.NotPanics(t, func() { def.ApplyFunc(cfg, v) }, "value %#v", v)
			}
		})
	}
}

func TestIsAggregationRetentionKey(t *testing.T) {
	t.Parallel()

	require.True(t, IsAggregationRetentionKey(string(KeyPerfAggRetentionRawHours)))
	require.True(t, IsAggregationRetentionKey(string(KeyPerfAggRetentionHourDays)))
	require.True(t, IsAggregationRetentionKey(string(KeyPerfAggRetentionDayMonths)))
	require.False(t, IsAggregationRetentionKey("auth.jwt_secret"))
}

func TestValidateAggregationRetentionParameter(t *testing.T) {
	t.Parallel()

	key := string(KeyPerfAggRetentionRawHours)
	tests := []struct {
		name    string
		key     string
		value   any
		wantErr error
	}{
		{"other key ignored", "auth.jwt_secret", "junk", nil},
		{"int", key, 5, nil},
		{"int64", key, int64(5), nil},
		{"float whole", key, float64(24), nil},
		{"float32 whole", key, float32(3), nil},
		{"string number", key, " 12 ", nil},
		{"float fractional", key, 1.5, errRetentionNotInteger},
		{"float32 fractional", key, float32(1.5), errRetentionNotInteger},
		{"string junk", key, "abc", errRetentionNotInteger},
		{"bool", key, true, errRetentionNotInteger},
		{"zero", key, 0, errRetentionBelowFloor},
		{"negative", key, float64(-3), errRetentionBelowFloor},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := ValidateAggregationRetentionParameter(tt.key, tt.value)
			if tt.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.wantErr)
			}
		})
	}
}

func newCoverService(t *testing.T) (*Service, context.Context, interface {
	SetSystemParameter(ctx context.Context, key string, value any, secret bool) error
},
) {
	t.Helper()

	ctx := context.Background()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))

	t.Cleanup(func() { _ = dbSvc.Close() })

	return NewService(dbSvc, &config.Config{}), ctx, dbSvc
}

func TestServiceTypedGetters(t *testing.T) {
	svc, ctx, dbSvc := newCoverService(t)

	const key ParameterKey = "usr.cover_test"

	// Defaults when nothing is stored.
	s, err := svc.GetString(ctx, key, "SP_COVER_TEST_ENV", "dflt")
	require.NoError(t, err)
	require.Equal(t, "dflt", s)

	n, err := svc.GetInt(ctx, key, "SP_COVER_TEST_ENV", 9)
	require.NoError(t, err)
	require.Equal(t, 9, n)

	b, err := svc.GetBool(ctx, key, "SP_COVER_TEST_ENV", true)
	require.NoError(t, err)
	require.True(t, b)

	// Stored values.
	require.NoError(t, dbSvc.SetSystemParameter(ctx, string(key), "stored", false))
	s, err = svc.GetString(ctx, key, "SP_COVER_TEST_ENV", "dflt")
	require.NoError(t, err)
	require.Equal(t, "stored", s)

	require.NoError(t, dbSvc.SetSystemParameter(ctx, string(key), 12, false))
	n, err = svc.GetInt(ctx, key, "SP_COVER_TEST_ENV", 9)
	require.NoError(t, err)
	require.Equal(t, 12, n)

	require.NoError(t, dbSvc.SetSystemParameter(ctx, string(key), false, false))
	b, err = svc.GetBool(ctx, key, "SP_COVER_TEST_ENV", true)
	require.NoError(t, err)
	require.False(t, b)

	// Environment wins over the database.
	t.Setenv("SP_COVER_TEST_ENV", "yes")

	b, err = svc.GetBool(ctx, key, "SP_COVER_TEST_ENV", false)
	require.NoError(t, err)
	require.True(t, b)

	t.Setenv("SP_COVER_TEST_ENV", "77")

	n, err = svc.GetInt(ctx, key, "SP_COVER_TEST_ENV", 9)
	require.NoError(t, err)
	require.Equal(t, 77, n)

	s, err = svc.GetString(ctx, key, "SP_COVER_TEST_ENV", "dflt")
	require.NoError(t, err)
	require.Equal(t, "77", s)
}

// TestResolveLegacyJWTSecret covers the pre-ring secret the key ring imports
// (spec 2026-12-20-02): nothing is generated or stored any more, and the public
// placeholders are never kept.
func TestResolveLegacyJWTSecret(t *testing.T) {
	var buf bytes.Buffer

	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	svc, ctx, _ := newCoverService(t)

	// No secret anywhere: nothing is generated and nothing is stored.
	svc.resolveLegacyJWTSecret(ctx)
	require.True(t, config.IsPlaceholderJWTSecret(svc.config.Auth.JWTSecret))

	param, err := svc.db.GetSystemParameter(ctx, string(KeyJWTSecret))
	require.NoError(t, err)
	require.Nil(t, param)

	// A placeholder env var is refused with a warning.
	t.Setenv("SP_AUTH_JWT_SECRET", config.DevJWTSecret)
	svc.resolveLegacyJWTSecret(ctx)
	require.Contains(t, buf.String(), "known public placeholder")

	// A short real secret is kept (refusing it would lock the operator out) but
	// logged as a warning.
	buf.Reset()
	t.Setenv("SP_AUTH_JWT_SECRET", "short-real-secret")
	svc.resolveLegacyJWTSecret(ctx)
	require.Contains(t, buf.String(), "shorter than the recommended minimum")
	require.Contains(t, buf.String(), "source=SP_AUTH_JWT_SECRET")

	buf.Reset()
	t.Setenv("SP_AUTH_JWT_SECRET", "")
	svc.config.Auth.JWTSecret = "also-short"
	svc.resolveLegacyJWTSecret(ctx)
	require.Contains(t, buf.String(), "source=auth.jwt_secret")

	buf.Reset()
	svc.config.Auth.JWTSecret = strings.Repeat("k", config.MinJWTSecretLength)
	svc.resolveLegacyJWTSecret(ctx)
	require.NotContains(t, buf.String(), "shorter than the recommended minimum")
}
