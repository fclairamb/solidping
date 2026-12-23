package envcheck

import (
	"bytes"
	"log/slog"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCheckEnvironRecognizedNameNoWarning: a recognized name produces no warning.
func TestCheckEnvironRecognizedNameNoWarning(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	warnings := checkEnviron([]string{"SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES=5"})
	r.Empty(warnings)
}

// TestCheckEnvironUnknownNameWarns: an unknown name produces exactly one warning.
func TestCheckEnvironUnknownNameWarns(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	warnings := checkEnviron([]string{"SP_TOTALLY_MADE_UP=1"})
	r.Len(warnings, 1)
	r.Equal("SP_TOTALLY_MADE_UP", warnings[0].Name)
	r.Empty(warnings[0].Suggestion)
}

// TestCheckEnvironNearMissSuggests is the regression test for the near-miss incident:
// the near-miss warns AND suggests the real name (asserting the suggestion, not
// merely that a warning fired).
func TestCheckEnvironNearMissSuggests(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	warnings := checkEnviron([]string{"SP_RATE_LIMITING_TRUSTED_PROXIES=5"})
	r.Len(warnings, 1)
	r.Equal("SP_RATE_LIMITING_TRUSTED_PROXIES", warnings[0].Name)
	r.Equal("SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES", warnings[0].Suggestion)
}

// TestCheckEnvironIgnoresNonSPAndAllowlist: non-SP_ vars and the CLI allowlist
// never warn.
func TestCheckEnvironIgnoresNonSPAndAllowlist(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	warnings := checkEnviron([]string{
		"PATH=/usr/bin",
		"GITHUB_ISSUES_TOKEN=abc",
		"SP_TOKEN=secret",
		"SP_SERVER=https://example.test",
		"SP_ORG=acme",
	})
	r.Empty(warnings)
}

// TestCheckEnvironEncryptionMasterKeySilent inverts what used to be
// TestCheckEnvironEncryptionMasterKeyWarns.
//
// That test was right to demand a warning: under "recognized = actually binds",
// a name that binds nothing must be flagged, and its comment warned that adding
// the name to the registry would paper over the bug. The bug is now fixed at the
// source — applyEncryptionEnv binds all three SP_ENCRYPTION_* names — so the
// registry entry states a fact rather than hiding one, and a warning here would
// now be the false alarm.
//
// The stakes are why this is asserted rather than left to the generic cases:
// while the name did not bind, the credentials service stored secrets in
// plaintext and told the operator to set precisely this variable.
func TestCheckEnvironEncryptionMasterKeySilent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Empty(checkEnviron([]string{"SP_ENCRYPTION_MASTER_KEY=deadbeef"}))
	r.Empty(checkEnviron([]string{"SP_ENCRYPTION_MASTER_KEY_FILE=/run/secrets/kek"}))
	r.Empty(checkEnviron([]string{"SP_ENCRYPTION_AUTO_MIGRATE=false"}))
	r.Empty(checkEnviron([]string{"SP_ENCRYPTION_MASTER_KEY_PREVIOUS=a,b"}))
	r.Empty(checkEnviron([]string{"SP_ENCRYPTION_MASTER_KEY_PREVIOUS_FILE=/run/secrets/old"}))
}

// TestCheckEnvironManualReaderGapsSilent is the regression test for the
// prod incident (v0.32.1): SP_ENTITLEMENTS_BILLING_UPGRADE_TOKEN_SECRET and
// SP_SYSTEM_AGENT_ENROLLMENT_TOKENS are read manually (internal/app/saas.go,
// internal/app/systemagents.go) but were missing from
// otherManualReaderEnvVars(), so envcheck warned about them as unrecognized —
// for the upgrade-token secret, with a didYouMean=SP_TOKEN suggestion an
// operator could act on and break the SaaS upgrade-token flow. Also covers
// the two further gaps the source sweep found: SP_SUPPORT_RETENTION_DAYS
// (internal/jobs/jobtypes/job_support_cleanup.go) and
// SP_TEST_PG_BINARIES_PATH (internal/db/postgres/embeddedpg, read by the
// Postgres test suites).
func TestCheckEnvironManualReaderGapsSilent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Empty(checkEnviron([]string{"SP_ENTITLEMENTS_BILLING_UPGRADE_TOKEN_SECRET=deadbeef"}))
	r.Empty(checkEnviron([]string{"SP_SYSTEM_AGENT_ENROLLMENT_TOKENS=eu-west-1=spe_abc"}))
	r.Empty(checkEnviron([]string{"SP_SUPPORT_RETENTION_DAYS=0"}))
	r.Empty(checkEnviron([]string{"SP_AUDIT_RETENTION_DAYS=0"}))
	r.Empty(checkEnviron([]string{"SP_AUDIT_RETENTION_MAX_DAYS=730"}))
	r.Empty(checkEnviron([]string{"SP_TEST_PG_BINARIES_PATH=/data/pg-bin"}))
}

// TestCheckEnvironDedupes: a name appearing twice yields a single warning.
func TestCheckEnvironDedupes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	warnings := checkEnviron([]string{"SP_MADE_UP=a", "SP_MADE_UP=b"})
	r.Len(warnings, 1)
}

// TestCheckEnvironCleanEnvironmentNoWarnings is the negative control: an
// environment carrying only recognized names (one per source) plus non-SP noise
// produces zero warnings.
func TestCheckEnvironCleanEnvironmentNoWarnings(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	warnings := checkEnviron([]string{
		"PATH=/usr/bin",
		"SP_OTEL_ENDPOINT=http://collector:4317",    // source 1
		"SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES=3", // source 2
		"SP_AUTH_REGISTRATION_EMAIL_PATTERN=@acme",  // source 3
		"SP_PERFORMANCE_JOBS_SOFT_DELETE_HOURS=48",  // source 4
		"SP_BASE_URL=https://a.test",                // systemconfig base url
		"SP_SERVER_BASE_URL=https://a.test",         // startup-job base url
		"SP_TOKEN=cli",                              // allowlist
	})
	r.Empty(warnings)
}

// TestRemovedVariableSaysToRemoveIt: a variable the server stopped reading gets
// one warning that names it and the version, never its value.
func TestRemovedVariableSaysToRemoveIt(t *testing.T) {
	r := require.New(t)

	var logs bytes.Buffer

	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))

	t.Setenv("SP_AUTH_JWT_SECRET", "acme-fake-value")
	WarnUnrecognizedEnv(t.Context())

	r.Contains(logs.String(), "level=WARN")
	r.Contains(logs.String(), "SP_AUTH_JWT_SECRET is ignored since v0.77.0, remove it")
	r.NotContains(logs.String(), "acme-fake-value")
	r.NotContains(logs.String(), "Unrecognized SP_* environment variable is ignored\" name=SP_AUTH_JWT_SECRET")

	r.Equal([]Warning{{Name: "SP_AUTH_JWT_SECRET", RemovedIn: "v0.77.0"}},
		checkEnviron([]string{"SP_AUTH_JWT_SECRET=a", "SP_AUTH_JWT_SECRET=b"}))
}

// TestRecognizedSetCoversAllFourSources is the positive control against the whole
// registry: it must contain a name from EACH of the four sources, so a registry
// that silently loses a source is caught here rather than spraying false
// positives in production.
func TestRecognizedSetCoversAllFourSources(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	set := recognizedEnvVars()

	r.Contains(set, "SP_OTEL_ENDPOINT", "source 1 (koanf-reflected) missing")
	r.Contains(set, "SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES", "source 2 (manual reader) missing")
	r.Contains(set, "SP_AUTH_REGISTRATION_EMAIL_PATTERN", "source 3 (systemconfig) missing")
	r.Contains(set, "SP_PERFORMANCE_JOBS_SOFT_DELETE_HOURS", "source 4 (SP_PERFORMANCE_*) missing")

	// Spec open question 2: both base-URL spellings are live and must be recognized.
	r.Contains(set, "SP_BASE_URL")
	r.Contains(set, "SP_SERVER_BASE_URL")
}

// TestSuggestAgainstFullRegistry exercises the matcher against the real,
// complete registry (not a hand-picked slice) for the two headline cases.
func TestSuggestAgainstFullRegistry(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	set := recognizedEnvVars()
	known := make([]string, 0, len(set))
	for name := range set {
		known = append(known, name)
	}
	// suggest requires a sorted slice for deterministic tie-breaks.
	sort.Strings(known)

	r.Equal("SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES",
		suggest("SP_RATE_LIMITING_TRUSTED_PROXIES", known))
	r.Equal("SP_LOG_LEVEL", suggest("SP_LOG_LEVL", known))
}

// TestCheckEnvironWorkerPoolNamesBind: the worker-pool names bind since
// applyWorkerPoolEnv, so none of them warns.
func TestCheckEnvironWorkerPoolNamesBind(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Empty(checkEnviron([]string{
		"SP_SERVER_CHECK_WORKER_FETCH_MAX_AHEAD=2m",
		"SP_SERVER_CHECK_WORKER_NB=8",
		"SP_SERVER_JOB_WORKER_NB=4",
	}))
}

// TestCheckEnvironCheckEnvAllowlistRecognized: SP_CHECK_ENV_ALLOWLIST (spec
// 2026-10-16-03) is bound by a manual reader and must not warn.
func TestCheckEnvironCheckEnvAllowlistRecognized(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Empty(checkEnviron([]string{"SP_CHECK_ENV_ALLOWLIST=SP_ACME_TOKEN,SP_ACME_PASSWORD"}))
}
