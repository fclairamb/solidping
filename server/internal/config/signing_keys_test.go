package config

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

func TestSigningKeyRotationIntervalEnv(t *testing.T) {
	r := require.New(t)

	r.Equal(DefaultSigningKeyRotationInterval, 720*time.Hour)

	cfg := &AuthConfig{SigningKeyRotationInterval: DefaultSigningKeyRotationInterval}

	t.Setenv("SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL", "48h")
	applyAuthEnv(cfg)
	r.Equal(48*time.Hour, cfg.SigningKeyRotationInterval)

	t.Setenv("SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL", "0")
	applyAuthEnv(cfg)
	r.Zero(cfg.SigningKeyRotationInterval, "0 turns the rotation off")

	t.Setenv("SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL", "not-a-duration")
	applyAuthEnv(cfg)
	r.Zero(cfg.SigningKeyRotationInterval, "an unparseable value is ignored")

	t.Setenv("SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL", "-1h")
	applyAuthEnv(cfg)
	r.Zero(cfg.SigningKeyRotationInterval, "a negative value is ignored")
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
	auth.Keys = signingkeys.Static([]byte("from-ring"))

	key, err = source.Lookup(ctx, "")
	r.NoError(err)
	r.Equal([]byte("from-ring"), key.Secret)

	key, err = source.Active(ctx)
	r.NoError(err)
	r.Equal([]byte("from-ring"), key.Secret)
}
