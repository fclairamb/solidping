package systemconfig

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

func TestParseStringList(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal([]string{"a", "b"}, ParseStringList(" a, b ,,"))
	r.Equal([]string{"a", "b"}, ParseStringList(`["a", " b ", ""]`))
	r.Equal([]string{"a", "b"}, ParseStringList([]any{"a", 3, "b"}))
	r.Equal([]string{"a"}, ParseStringList([]string{"a", " "}))
	r.Equal([]string{"[oops", "x"}, ParseStringList("[oops,x"), "invalid JSON falls back to CSV")
	r.Empty(ParseStringList(42))
}

func TestIsPolicyParameterKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.True(IsPolicyParameterKey("checkers.enabled"))
	r.True(IsPolicyParameterKey("checkers.disabled"))
	r.True(IsPolicyParameterKey("integrations.enabled"))
	r.True(IsPolicyParameterKey("integrations.disabled"))
	r.False(IsPolicyParameterKey("email.host"))
}

func newPolicyDB(ctx context.Context, t *testing.T) *sqlite.Service {
	t.Helper()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

// env > DB > startup config, and a deleted row falls back to the startup value.
func TestRefreshPolicyPrecedence(t *testing.T) {
	r := require.New(t)
	ctx := context.Background()
	dbSvc := newPolicyDB(ctx, t)

	cfg := &config.Config{}
	cfg.Checkers.Disabled = []string{"dns"}
	cfg.Integrations.Disabled = []string{"webhook"}

	t.Setenv("SP_INTEGRATIONS_ENABLED", "telegram-bot, slack-webhook")

	r.NoError(dbSvc.SetSystemParameter(ctx, string(KeyCheckersDisabled), "tcp,icmp", false))
	r.NoError(dbSvc.SetSystemParameter(ctx, string(KeyIntegrationsEnabled), "email", false))
	r.NoError(RefreshPolicy(ctx, dbSvc, cfg))

	policy := cfg.Policy()
	r.Equal([]string{"tcp", "icmp"}, policy.CheckersDisabled, "the DB wins over the startup config")
	r.Equal([]string{"telegram-bot", "slack-webhook"}, policy.IntegrationsEnabled, "env wins over the DB")
	r.Equal([]string{"webhook"}, policy.IntegrationsDisabled, "no parameter keeps the startup value")
	r.Equal([]string{"dns"}, cfg.Checkers.Disabled, "the running struct is not mutated")

	r.NoError(dbSvc.DeleteSystemParameter(ctx, string(KeyCheckersDisabled)))
	r.NoError(RefreshPolicy(ctx, dbSvc, cfg))
	r.Equal([]string{"dns"}, cfg.Policy().CheckersDisabled)

	r.NoError(RefreshPolicy(ctx, nil, cfg))
	r.NoError(RefreshPolicy(ctx, dbSvc, nil))
}

var errBoom = errors.New("boom")

type failingLister struct{}

func (failingLister) ListSystemParameters(context.Context) ([]*models.Parameter, error) {
	return nil, errBoom
}

func TestRefreshPolicyListError(t *testing.T) {
	t.Parallel()

	require.Error(t, RefreshPolicy(context.Background(), failingLister{}, &config.Config{}))
}

// Initialize overlays the DB onto the struct and installs the live policy.
func TestInitializeInstallsPolicy(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()
	dbSvc := newPolicyDB(ctx, t)

	r.NoError(dbSvc.SetSystemParameter(ctx, string(KeyCheckersEnabled), []any{"http", "dns"}, false))

	cfg := &config.Config{}
	r.NoError(NewService(dbSvc, cfg).Initialize(ctx))
	r.Equal([]string{"http", "dns"}, cfg.Policy().CheckersEnabled)
	r.Equal([]string{"http", "dns"}, cfg.Checkers.Enabled)

	// The TTL reloader picks up a change made by another instance.
	r.NoError(dbSvc.SetSystemParameter(ctx, string(KeyCheckersEnabled), "tcp", false))
	r.Equal([]string{"http", "dns"}, cfg.Policy().CheckersEnabled, "still fresh")
}

func TestInstallPolicyNil(t *testing.T) {
	t.Parallel()

	InstallPolicy(context.Background(), nil, nil)
	InstallPolicy(context.Background(), &config.Config{}, nil)
}
