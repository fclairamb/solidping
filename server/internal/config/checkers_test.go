package config

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestBrowserCheckerEnvRoundTrips is the guard the spec asks for by name: both
// keys are snake_case, so koanf's env loader maps SP_CHECKERS_BROWSER_CDP_URL
// onto checkers.browser.cdp.url and never reaches the `cdp_url` tag. Without
// applyCheckersEnv the variable parses and silently does nothing — and a test
// that merely filled CheckersConfig by hand would still pass. This one goes
// through Load(), so it fails the moment the manual reader is dropped.
func TestBrowserCheckerEnvRoundTrips(t *testing.T) {
	t.Setenv("SP_CHECKERS_BROWSER_CDP_URL", "ws://browser.internal:9222")
	t.Setenv("SP_CHECKERS_BROWSER_CHROME_PATH", "/opt/chrome/chrome")

	r := require.New(t)

	cfg, err := Load()
	r.NoError(err)
	r.Equal("ws://browser.internal:9222", cfg.Checkers.Browser.CDPURL)
	r.Equal("/opt/chrome/chrome", cfg.Checkers.Browser.ChromePath)
}

// TestBrowserCheckerEnvUnsetLeavesEmpty pins the zero-config default: no env,
// no CDP URL, no chrome path — which is what keeps the exec fallback (and
// today's dev-laptop behavior) the default.
func TestBrowserCheckerEnvUnsetLeavesEmpty(t *testing.T) {
	t.Setenv("SP_CHECKERS_BROWSER_CDP_URL", "")
	t.Setenv("SP_CHECKERS_BROWSER_CHROME_PATH", "")

	r := require.New(t)

	cfg, err := Load()
	r.NoError(err)
	r.Empty(cfg.Checkers.Browser.CDPURL)
	r.Empty(cfg.Checkers.Browser.ChromePath)
}

// TestBrowserCheckerEnvNeedsManualReader documents WHY the manual reader has to
// exist: the koanf path is unreachable from any SP_* name, so the reflection
// half of RecognizedEnvVars cannot produce these two — they are only recognized
// because manualReaderEnvVars lists them.
func TestBrowserCheckerEnvNeedsManualReader(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	_, reachable := envNameForKoanfPath("checkers.browser.cdp_url")
	r.False(reachable, "cdp_url must be unreachable via koanf's env loader")

	_, reachable = envNameForKoanfPath("checkers.browser.chrome_path")
	r.False(reachable, "chrome_path must be unreachable via koanf's env loader")

	set := make(map[string]struct{})
	for _, name := range RecognizedEnvVars() {
		set[name] = struct{}{}
	}

	r.Contains(set, "SP_CHECKERS_BROWSER_CDP_URL")
	r.Contains(set, "SP_CHECKERS_BROWSER_CHROME_PATH")

	_, reachable = envNameForKoanfPath("checkers.browser.no_sandbox")
	r.False(reachable, "no_sandbox must be unreachable via koanf's env loader")
	r.Contains(set, EnvCheckersBrowserNoSandbox)
}

// TestBrowserNoSandboxEnv: Chrome's sandbox stays on unless the operator sets
// SP_CHECKERS_BROWSER_NO_SANDBOX to a true value; a value that is not a
// boolean leaves the default.
func TestBrowserNoSandboxEnv(t *testing.T) {
	r := require.New(t)

	t.Setenv(EnvCheckersBrowserNoSandbox, "")

	cfg, err := Load()
	r.NoError(err)
	r.False(cfg.Checkers.Browser.NoSandbox, "the sandbox is on by default")

	t.Setenv(EnvCheckersBrowserNoSandbox, "true")

	cfg, err = Load()
	r.NoError(err)
	r.True(cfg.Checkers.Browser.NoSandbox)

	t.Setenv(EnvCheckersBrowserNoSandbox, "maybe")

	cfg, err = Load()
	r.NoError(err)
	r.False(cfg.Checkers.Browser.NoSandbox, "a non-boolean value keeps the sandbox on")
}

// TestLeaseMarginEnv: SP_CHECKERS_LEASE_MARGIN binds through koanf's env
// loader (single-word keys) and defaults to 30s (spec 2026-11-11-06).
func TestLeaseMarginEnv(t *testing.T) {
	r := require.New(t)

	t.Setenv("SP_CHECKERS_LEASE_MARGIN", "1s") // restored after the test
	r.NoError(os.Unsetenv("SP_CHECKERS_LEASE_MARGIN"))

	cfg, err := Load()
	r.NoError(err)
	r.Equal(30*time.Second, cfg.Checkers.Lease.Margin)

	t.Setenv("SP_CHECKERS_LEASE_MARGIN", "2m")

	cfg, err = Load()
	r.NoError(err)
	r.Equal(2*time.Minute, cfg.Checkers.Lease.Margin)

	r.Contains(RecognizedEnvVars(), "SP_CHECKERS_LEASE_MARGIN")
}

// TestUnixSocketPathsEnv binds SP_CHECKERS_UNIX_SOCKET_PATHS through Load()
// (spec 2026-11-24-01): the key is snake_case, so only the manual reader can
// fill it. Unset, the allowlist stays empty: the feature is off by default.
func TestUnixSocketPathsEnv(t *testing.T) {
	r := require.New(t)

	t.Setenv(EnvCheckersUnixSocketPaths, " /run/app/ , /var/run/postgresql/.s.PGSQL.5432,")

	cfg, err := Load()
	r.NoError(err)
	r.Equal([]string{"/run/app/", "/var/run/postgresql/.s.PGSQL.5432"}, cfg.Checkers.UnixSocketPaths)
	r.Contains(RecognizedEnvVars(), EnvCheckersUnixSocketPaths)

	r.NoError(os.Unsetenv(EnvCheckersUnixSocketPaths))

	cfg, err = Load()
	r.NoError(err)
	r.Empty(cfg.Checkers.UnixSocketPaths)
}

// TestDockerSocketPathsEnv binds SP_CHECKERS_DOCKER_SOCKET_PATHS through Load()
// (spec 2026-11-27-03). Unset, the default lists the two usual Docker sockets;
// set but empty, it refuses every unix:// docker host.
func TestDockerSocketPathsEnv(t *testing.T) {
	r := require.New(t)

	r.NoError(os.Unsetenv(EnvCheckersDockerSocketPaths))

	cfg, err := Load()
	r.NoError(err)
	r.Equal([]string{"/var/run/docker.sock", "/run/docker.sock"}, cfg.Checkers.DockerSocketPaths)
	r.Contains(RecognizedEnvVars(), EnvCheckersDockerSocketPaths)

	t.Setenv(EnvCheckersDockerSocketPaths, " /run/user/1000/docker.sock , /run/podman/")

	cfg, err = Load()
	r.NoError(err)
	r.Equal([]string{"/run/user/1000/docker.sock", "/run/podman/"}, cfg.Checkers.DockerSocketPaths)

	t.Setenv(EnvCheckersDockerSocketPaths, "")

	cfg, err = Load()
	r.NoError(err)
	r.NotNil(cfg.Checkers.DockerSocketPaths)
	r.Empty(cfg.Checkers.DockerSocketPaths)
}
