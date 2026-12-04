package usage_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/version"
)

func newDB(t *testing.T) *sqlite.Service {
	t.Helper()

	svc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, svc.Initialize(t.Context()))
	t.Cleanup(func() { _ = svc.Close() })

	return svc
}

func testConfig() *config.Config {
	return &config.Config{
		Deployment: config.DeploymentConfig{Mode: config.DeploymentModeSelfHosted},
		Database:   config.DatabaseConfig{Type: "sqlite-memory"},
		Usage:      config.UsageConfig{URL: config.DefaultUsageURL},
	}
}

func setVersion(t *testing.T, v string) {
	t.Helper()

	previous := version.Version
	version.Version = v

	t.Cleanup(func() { version.Version = previous })
}

func fixedNow() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }
