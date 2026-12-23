package config

import (
	"os"
	"path/filepath"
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

// TestKeySourcesFailClosedWithoutARing: with no ring installed there is no key,
// whatever SP_AUTH_JWT_SECRET or auth.jwt_secret say (removed in v0.77.0).
func TestKeySourcesFailClosedWithoutARing(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("SP_AUTH_JWT_SECRET", "secret-from-the-environment")
	r.NoError(os.WriteFile(filepath.Join(dir, "config.yml"),
		[]byte("auth:\n  jwt_secret: secret-from-the-file\n"), 0o600))

	cfg, err := Load()
	r.NoError(err, "the removed setting must not break startup")
	r.NotContains(RecognizedEnvVars(), "SP_AUTH_JWT_SECRET")

	sources := map[string]signingkeys.Source{
		"session": cfg.Auth.KeySource(),
		"link":    cfg.Auth.LinkKeySource(),
	}

	for name, source := range sources {
		_, err = source.Active(ctx)
		r.ErrorIs(err, signingkeys.ErrNoKey, name)

		_, err = source.Lookup(ctx, "")
		r.ErrorIs(err, signingkeys.ErrUnknownKey, name)
	}

	// The ring is looked up at each call: installing it later is seen.
	cfg.Auth.Keys = signingkeys.Static([]byte("session-ring"))
	cfg.Auth.LinkKeys = signingkeys.Static([]byte("link-ring"))

	for name, source := range sources {
		key, activeErr := source.Active(ctx)
		r.NoError(activeErr, name)
		r.Equal([]byte(name+"-ring"), key.Secret)
	}
}
