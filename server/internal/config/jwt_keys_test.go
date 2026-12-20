package config

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/jwtkeys"
)

func TestJWTRotationIntervalEnv(t *testing.T) {
	r := require.New(t)

	r.Equal(DefaultJWTRotationInterval, 720*time.Hour)

	cfg := &AuthConfig{JWTRotationInterval: DefaultJWTRotationInterval}

	t.Setenv("SP_AUTH_JWT_ROTATION_INTERVAL", "48h")
	applyAuthEnv(cfg)
	r.Equal(48*time.Hour, cfg.JWTRotationInterval)

	t.Setenv("SP_AUTH_JWT_ROTATION_INTERVAL", "0")
	applyAuthEnv(cfg)
	r.Zero(cfg.JWTRotationInterval, "0 turns the rotation off")

	t.Setenv("SP_AUTH_JWT_ROTATION_INTERVAL", "not-a-duration")
	applyAuthEnv(cfg)
	r.Zero(cfg.JWTRotationInterval, "an unparseable value is ignored")

	t.Setenv("SP_AUTH_JWT_ROTATION_INTERVAL", "-1h")
	applyAuthEnv(cfg)
	r.Zero(cfg.JWTRotationInterval, "a negative value is ignored")
}

func TestKeySourceFallsBackToJWTSecretUntilARingIsInstalled(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	auth := &AuthConfig{JWTSecret: "from-config"}
	source := auth.KeySource()

	key, err := source.Active(ctx)
	r.NoError(err)
	r.Equal([]byte("from-config"), key.Secret)

	// The source is resolved at each call: installing the ring later is seen.
	auth.Keys = jwtkeys.Static([]byte("from-ring"))

	key, err = source.Lookup(ctx, "")
	r.NoError(err)
	r.Equal([]byte("from-ring"), key.Secret)

	key, err = source.Active(ctx)
	r.NoError(err)
	r.Equal([]byte("from-ring"), key.Secret)
}
