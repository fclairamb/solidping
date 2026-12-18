package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTemplateSharingEnv binds SP_CHECK_TEMPLATE_SHARING (spec 2026-12-17-32):
// on by default, off with false, an unparseable value keeps the default.
func TestTemplateSharingEnv(t *testing.T) {
	r := require.New(t)

	r.True((*Config)(nil).TemplateSharing())

	cfg, err := Load()
	r.NoError(err)
	r.True(cfg.TemplateSharing())
	r.Contains(RecognizedEnvVars(), EnvCheckTemplateSharing)

	t.Setenv(EnvCheckTemplateSharing, "false")

	cfg, err = Load()
	r.NoError(err)
	r.False(cfg.TemplateSharing())

	t.Setenv(EnvCheckTemplateSharing, "maybe")

	cfg, err = Load()
	r.NoError(err)
	r.True(cfg.TemplateSharing())
}
