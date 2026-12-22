// Package config provides application configuration management using koanf.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/structs"
	"github.com/knadh/koanf/v2"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/domainverify"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// Node role constants.
const (
	NodeRoleAll    = "all"
	NodeRoleAPI    = "api"
	NodeRoleJobs   = "jobs"
	NodeRoleChecks = "checks"
	// NodeRoleAgent runs the standard binary as a deported (org-scoped) check
	// agent (spec 2026-07-16-02): no database, no migrations, no HTTP server —
	// just the check worker loop over an outbound WebSocket to the master.
	NodeRoleAgent = "agent"
)

// Database connection-pool defaults. api/all nodes serve HTTP traffic and need
// the larger pool; checks/jobs nodes only run batched polling loops (ClaimJobs,
// result writes) and are typically deployed as several replicas sharing one
// Postgres role, so an API-sized pool per replica quickly saturates the role's
// rolconnlimit even at idle. See spec 2026-07-05-09.
const (
	dbPoolMaxOpenConnsDefault       = 25
	dbReadTimeoutDefault            = 10 * time.Second
	dbPoolMaxIdleConnsDefault       = 10
	dbPoolMaxOpenConnsChecksDefault = 8
	dbPoolMaxIdleConnsChecksDefault = 2
)

// Database type constants.
const (
	DatabaseTypePostgres     = "postgres"
	DatabaseTypeSQLite       = "sqlite"
	DatabaseTypeSQLiteMemory = "sqlite-memory"
)

// Migration guard mode constants (db.migration_guard_mode /
// SP_DB_MIGRATION_GUARD_MODE). Strict is the default and the only mode
// production should run: a checksum mismatch fails the boot. Warn logs the
// mismatch and lets the boot continue — intended for local development only,
// where editing an already-applied migration's comment is common. See
// internal/db/migrationguard.
const (
	MigrationGuardModeStrict = "strict"
	MigrationGuardModeWarn   = "warn"
)

// ContactServiceURL is the SolidPing contact service. The dashboard posts the
// answers to the acquisition prompt (app.acquisitionprompt) to
// ContactServiceURL + "/api/submit", so it is in the dashboard's connect-src.
const ContactServiceURL = "https://contact.solidping.io"

// Deployment mode constants. Drives the per-org entitlement defaults:
// self-hosted caps SSO membership, SaaS caps aggregate check rate.
const (
	DeploymentModeSelfHosted = "self-hosted"
	DeploymentModeSaaS       = "saas"
)

// ValidDeploymentModes returns the supported SP_DEPLOYMENT_MODE values.
func ValidDeploymentModes() []string {
	return []string{DeploymentModeSelfHosted, DeploymentModeSaaS}
}

// envTrue is the canonical string value that enables a boolean env var.
const envTrue = "true"

var (
	// ErrInvalidDatabaseType is returned when the database type is invalid.
	ErrInvalidDatabaseType = errors.New(
		"database type must be 'postgres', 'sqlite', or 'sqlite-memory'",
	)
	// ErrDatabaseURLRequired is returned when postgres is selected but URL is missing.
	ErrDatabaseURLRequired = errors.New("database URL is required for postgres")
	// ErrDatabaseDirRequired is returned when sqlite is selected but directory is missing.
	ErrDatabaseDirRequired = errors.New("database directory is required for sqlite")
	// ErrInvalidMigrationGuardMode is returned when the migration guard mode
	// is neither "strict" nor "warn".
	ErrInvalidMigrationGuardMode = errors.New(
		"database migration guard mode must be 'strict' or 'warn'",
	)
	// ErrInvalidNodeRole is returned when the node role is invalid.
	ErrInvalidNodeRole = errors.New(
		"node role must be 'all', 'api', 'jobs', 'checks' or 'agent', " +
			"or a comma-separated combination of 'api', 'jobs' and 'checks'",
	)
	// ErrExclusiveNodeRole is returned when a whole-node role ('all' or
	// 'agent') is combined with another role in a comma-separated list.
	ErrExclusiveNodeRole = errors.New("node role cannot be combined with other roles")
	// ErrAgentServerURLRequired is returned when role is "agent" but no server URL is set.
	ErrAgentServerURLRequired = errors.New("SP_AGENT_SERVER_URL is required when SP_NODE_ROLE is set to 'agent'")
	// ErrAgentServerURLInsecure is returned when an agent's server URL is
	// cleartext (http/ws) to a non-loopback host without the explicit override.
	ErrAgentServerURLInsecure = errors.New(
		"SP_AGENT_SERVER_URL must use https: the server is only authenticated by TLS " +
			"(set SP_AGENT_ALLOW_INSECURE_SERVER=true to accept cleartext on a trusted network)",
	)
	// ErrInvalidDiscoveryCIDRs is returned when SP_AGENT_DISCOVERY_ENABLED is
	// set without a valid SP_AGENT_DISCOVERY_CIDRS allow-list.
	ErrInvalidDiscoveryCIDRs = errors.New("invalid SP_AGENT_DISCOVERY_CIDRS")
	// ErrRegionRequiredForChecks is returned when role is "checks" but region is not set.
	ErrRegionRequiredForChecks = errors.New("SP_NODE_REGION is required when SP_NODE_ROLE is set to 'checks'")
	// ErrInvalidAggregationRetention is returned when an aggregation retention value is < 1.
	ErrInvalidAggregationRetention = errors.New("aggregation retention values must be >= 1")
	// ErrInvalidDeploymentMode is returned when SP_DEPLOYMENT_MODE is set to something other than "saas" / "self-hosted".
	ErrInvalidDeploymentMode = errors.New("deployment mode must be 'saas' or 'self-hosted'")
	// ErrOTelAuditNeedsOTel is returned when SP_OTEL_AUDIT_ENABLED is set
	// without SP_OTEL_ENABLED: the audit records would have no collector.
	ErrOTelAuditNeedsOTel = errors.New("SP_OTEL_AUDIT_ENABLED=true needs SP_OTEL_ENABLED=true")
	// ErrInvalidPasswordAlgorithm is returned when auth.password.algorithm is not a supported algorithm.
	ErrInvalidPasswordAlgorithm = errors.New("password hashing algorithm must be 'argon2id' or 'bcrypt'")
	// ErrInvalidArgon2Params is returned when an argon2id cost parameter is below its hard floor.
	ErrInvalidArgon2Params = errors.New("invalid argon2id parameters")
	// ErrInvalidBcryptCost is returned when bcrypt cost is outside the accepted [10,31] range.
	ErrInvalidBcryptCost = errors.New("bcrypt cost must be between 10 and 31")
	// ErrInvalidPasswordParameter is returned by ValidatePasswordParameter when a
	// single auth.password.* value is out of range or the wrong type.
	ErrInvalidPasswordParameter = errors.New("invalid password hashing parameter")
	// ErrInvalidLaneThresholds is returned when the lane hysteresis band is
	// inverted or degenerate: lane_fast_threshold_ms must be strictly below
	// lane_slow_threshold_ms (and neither may be negative) so the dead-band
	// exists and a check cannot satisfy both edges at once.
	ErrInvalidLaneThresholds = errors.New(
		"scheduling lane thresholds must satisfy 0 <= lane_fast_threshold_ms < lane_slow_threshold_ms",
	)
	// ErrInvalidCNAMEMode is returned when server.custom_domain_cname_mode is
	// not one of "shared" / "token". Failing fast matters: silently falling back
	// to "shared" would drop the token-mode takeover protection.
	ErrInvalidCNAMEMode = errors.New("custom domain CNAME mode must be 'shared' or 'token'")
	// ErrACMEEmailRequired is returned when acme.enabled is true without an
	// account contact address — Let's Encrypt requires one for expiry notices.
	ErrACMEEmailRequired = errors.New("acme.email is required when acme.enabled is true")
	// ErrACMEListenRequired is returned when ACME is enabled but one of its
	// listen addresses was blanked out; both listeners are mandatory (HTTP-01
	// needs :80, TLS-ALPN-01 and serving need :443).
	ErrACMEListenRequired = errors.New("acme.listen_http and acme.listen_https are required when acme.enabled is true")
	// ErrACMEProxyProtocolCIDRsRequired is returned when acme.proxy_protocol is
	// switched on with an empty acme.proxy_protocol_trusted_cidrs list. The
	// PROXY header is an unauthenticated preamble, so trusting every source
	// would let anyone who can open a TCP connection forge a client IP into the
	// rate limiter — fail closed instead of defaulting to trust-everyone.
	ErrACMEProxyProtocolCIDRsRequired = errors.New(
		"acme.proxy_protocol_trusted_cidrs must list at least one CIDR when acme.proxy_protocol is true",
	)
	// ErrACMEProxyProtocolCIDRInvalid is returned when an entry of
	// acme.proxy_protocol_trusted_cidrs is neither a CIDR range ("10.0.0.0/8")
	// nor a bare IP address ("10.0.0.10").
	ErrACMEProxyProtocolCIDRInvalid = errors.New(
		"acme.proxy_protocol_trusted_cidrs entries must be a CIDR range or an IP address",
	)
	// ErrACMEFallbackUpstreamInvalid is returned when a fallback upstream is not
	// a dialable "host:port". A typo'd next hop would otherwise only surface as
	// every unknown-host connection being dropped, long after startup.
	ErrACMEFallbackUpstreamInvalid = errors.New(
		"acme.fallback_upstream_http / acme.fallback_upstream_https must be a 'host:port' address",
	)
	// ErrACMEFallbackUpstreamRequiresACME is returned when a fallback upstream is
	// configured with acme.enabled false: the two ACME listeners are the only
	// ones that forward, so without them the setting is a silent no-op.
	ErrACMEFallbackUpstreamRequiresACME = errors.New(
		"acme.fallback_upstream_http / acme.fallback_upstream_https require acme.enabled to be true",
	)
)

// Supported password-hashing algorithm identifiers.
const (
	PasswordAlgorithmArgon2id = "argon2id"
	PasswordAlgorithmBcrypt   = "bcrypt"
)

// Hard floors / OWASP advisory thresholds for password-hashing validation.
const (
	argon2MemoryFloorKiB = 8192  // hard reject below this (KiB)
	argon2MemoryOWASPKiB = 19456 // warn below this OWASP floor (KiB)
	argon2TimeFloor      = 1
	argon2ThreadsFloor   = 1
	argon2ThreadsMax     = 255 // uint8 ceiling, matches Argon2Params.Threads
	argon2KeyLengthFloor = 16
	argon2SaltLenFloor   = 8
	bcryptCostMin        = 10
	bcryptCostMax        = 31
	bcryptCostAdvisory   = 12 // warn below this
)

// ValidNodeRoles returns every role value SP_NODE_ROLE accepts on its own. A
// comma-separated SP_NODE_ROLE may only combine the MultiValueNodeRoles subset;
// see ParseNodeRoles in node_role.go.
func ValidNodeRoles() []string {
	return []string{NodeRoleAll, NodeRoleAPI, NodeRoleJobs, NodeRoleChecks, NodeRoleAgent}
}

// AgentConfig configures deported-agent mode (SP_NODE_ROLE=agent).
type AgentConfig struct {
	// ServerURL is the master's base URL (http(s)://host[:port]) —
	// SP_AGENT_SERVER_URL. The agent dials
	// <ServerURL>/api/v1/agent/ws (ws(s) scheme derived automatically).
	ServerURL string `koanf:"server_url"`
	// EnrollmentToken is the one-shot spe_ token used on the very first
	// connection — SP_AGENT_ENROLLMENT_TOKEN. Ignored once the agent has
	// enrolled (its persisted identity takes over).
	EnrollmentToken string `koanf:"enrollment_token"`
	// KeysFile is where the agent persists its identity/keys JSON —
	// SP_AGENT_KEYS_FILE (default /data/agent-keys.json; falls back to
	// ./agent-keys.json when /data is not writable).
	KeysFile string `koanf:"keys_file"`
	// Keys is the base64 of the identity/keys JSON for env-only deployments
	// (k8s secrets) — SP_AGENT_KEYS. Takes precedence over KeysFile. The koanf
	// tag deliberately does NOT claim "keys": the env loader maps
	// SP_AGENT_KEYS_FILE to agent.keys.file, which would collide with a string
	// at agent.keys and fail the unmarshal; both variables are read manually in
	// applyAgentEnv instead.
	Keys string `koanf:"keys_b64"`
	// Name is the agent display name sent at enrollment — SP_AGENT_NAME
	// (default: hostname).
	Name string `koanf:"name"`
	// PrintKeys opts into printing the base64 identity (private key material!)
	// to stdout — SP_AGENT_PRINT_KEYS. Off by default: the agent never emits
	// its own private keys unless an operator explicitly asks for them, because
	// stdout is aggregated by fly/Kubernetes/Docker/journald log drains. Use it
	// only to bootstrap an env-only (SP_AGENT_KEYS) deployment that has no
	// writable volume to read the keys file from, then unset it.
	PrintKeys bool `koanf:"print_keys"`
	// RegionKeys are shared region keys (age X25519 identities,
	// "AGE-SECRET-KEY-1…") the agent unseals with next to its own key —
	// SP_AGENT_REGION_KEYS, comma-separated (spec 2026-11-08-01). A list, so a
	// rotation can run with the old and the new key at once.
	RegionKeys []string `koanf:"region_keys"`
	// RegionKeysFile is a file of region identities, one per line, `#`
	// comments allowed (the age key file format) — SP_AGENT_REGION_KEYS_FILE.
	RegionKeysFile string `koanf:"region_keys_file"`
	// DiscoveryEnabled lets this agent run LAN discovery chunks of its private
	// region (spec 2026-10-22-04) — SP_AGENT_DISCOVERY_ENABLED. Off by default:
	// only the agent's operator can authorize discovery, never the server.
	DiscoveryEnabled bool `koanf:"discovery_enabled"`
	// DiscoveryCIDRs is the IPv4 allow-list a discovery chunk must fall inside
	// — SP_AGENT_DISCOVERY_CIDRS, comma-separated. Required when discovery is
	// enabled.
	DiscoveryCIDRs []string `koanf:"discovery_cidrs"`
	// CheckDiscoveryDisabled stops this agent from listing what the targets
	// of its checks hold (spec 2026-12-19-02) — SP_AGENT_CHECK_DISCOVERY_ENABLED
	// =false. The agent then neither runs the listing executor nor reports the
	// "check-discovery" capability, so it never claims a listing. Stored
	// inverted so the zero value keeps the listings on: a listing is one more
	// call to an endpoint the operator already allowed, with the check's own
	// credentials.
	CheckDiscoveryDisabled bool `koanf:"check_discovery_disabled"`
	// RewrapDisabled turns the peer re-wrap of sealed secrets off on this
	// agent (spec 2026-11-10-04) — SP_AGENT_REWRAP_ENABLED=false. The agent
	// then neither runs the executor nor reports the "rewrap" capability, so
	// the server never sends it a blob to re-seal. Only the agent's operator
	// can refuse it: a server-side setting would not survive a compromised
	// server. Stored inverted so the zero value keeps the re-wrap on.
	RewrapDisabled bool `koanf:"rewrap_disabled"`
	// RewrapExplicit records that SP_AGENT_REWRAP_ENABLED=true was set, which
	// keeps the re-wrap on even over a cleartext server URL.
	RewrapExplicit bool `koanf:"-"`
	// AllowInsecureServer accepts a cleartext (http/ws) server URL to a
	// non-loopback host — SP_AGENT_ALLOW_INSECURE_SERVER. It also turns the
	// peer re-wrap off unless SP_AGENT_REWRAP_ENABLED=true is set.
	AllowInsecureServer bool `koanf:"allow_insecure_server"`
	// IgnoreVersionDrift pins this agent to the image it runs (spec
	// 2026-11-22-04) — SP_AGENT_IGNORE_VERSION_DRIFT. The agent announces
	// `autoUpgrade: false` on its enroll and claim frames and ignores any
	// `upgrade` frame; it still reports its version, so the drift stays
	// visible. Unset, it defaults to true outside the SolidPing image
	// (SP_RUNS_IN_IMAGE): restarting a binary runs the same version, so
	// exiting for an upgrade would only stop it (issue #1110). Read by hand
	// in applyAgentSecurityEnv.
	IgnoreVersionDrift bool `koanf:"-"`
	// SelfUpdate is SP_AGENT_SELF_UPDATE (spec 2026-12-01-05): auto (the
	// default), true or false. On an upgrade request a self-updating agent
	// downloads the server's release binary, verifies it and execs it in place
	// instead of only exiting. auto self-updates on Docker and Podman, exits
	// for a restart on Kubernetes (its pull policy fetches the new image) and
	// does nothing for a bare binary (pinned already). Never applies to a
	// pinned agent nor to a dev build. Read by hand in applyAgentSecurityEnv.
	SelfUpdate AgentSelfUpdate `koanf:"-"`
	// UpdateDir is SP_AGENT_UPDATE_DIR, where downloaded binaries are kept.
	// Empty when unset: the agent then uses a solidping-updates directory
	// next to its keys file, or <user cache dir>/solidping/updates
	// (agentupdate.DefaultDir). Never a shared directory such as /tmp: the
	// agent execs what it finds there. Read by hand in applyAgentSecurityEnv.
	UpdateDir string `koanf:"-"`
	// WrapperName and WrapperVersion are SP_AGENT_WRAPPER_NAME and
	// SP_AGENT_WRAPPER_VERSION (spec 2026-12-09-02): the app that launched
	// the binary and owns its lifecycle (e.g. "android" and the app's
	// version), reported with the host info. Unset for a binary run on its
	// own. Read by hand in applyAgentSecurityEnv.
	WrapperName    string `koanf:"-"`
	WrapperVersion string `koanf:"-"`
	// OSName is SP_AGENT_OS_NAME (spec 2026-12-09-02): replaces the OS name
	// the agent reports, for a host where the binary cannot read it (no
	// /etc/os-release, e.g. Android). Read by hand in applyAgentSecurityEnv.
	OSName string `koanf:"-"`
	// MaxIdle is SP_AGENT_MAX_IDLE: the longest silence the agent wants on
	// its connection to the server, a Go duration ("4m") or a number of
	// seconds ("240"). Empty keeps the legacy keepalive cadence (and clears a
	// window an earlier run stored). The agent sets it with a set-parameter
	// frame (agents.ParamMaxIdleSeconds); the server clamps it (25 s to 30
	// min), stores it, and both sides then only talk when there is something
	// to say or the window ran out. Read by hand in applyAgentSecurityEnv;
	// parsed by MaxIdleWindow.
	MaxIdle string `koanf:"-"`
}

// ErrInvalidAgentMaxIdle is returned for an SP_AGENT_MAX_IDLE that is neither
// a positive Go duration nor a positive number of seconds.
var ErrInvalidAgentMaxIdle = errors.New("invalid SP_AGENT_MAX_IDLE: use a duration such as 4m, or seconds")

// MaxIdleWindow parses MaxIdle: 0 when unset.
func (a *AgentConfig) MaxIdleWindow() (time.Duration, error) {
	raw := strings.TrimSpace(a.MaxIdle)
	if raw == "" {
		return 0, nil
	}

	if seconds, err := strconv.Atoi(raw); err == nil {
		if seconds <= 0 {
			return 0, fmt.Errorf("%w: %q", ErrInvalidAgentMaxIdle, raw)
		}

		return time.Duration(seconds) * time.Second, nil
	}

	d, err := time.ParseDuration(raw)
	if err != nil || d < time.Second {
		return 0, fmt.Errorf("%w: %q", ErrInvalidAgentMaxIdle, raw)
	}

	return d, nil
}

// AgentSelfUpdate is the SP_AGENT_SELF_UPDATE mode.
type AgentSelfUpdate string

// The SP_AGENT_SELF_UPDATE modes.
const (
	AgentSelfUpdateAuto  AgentSelfUpdate = "auto"
	AgentSelfUpdateTrue  AgentSelfUpdate = "true"
	AgentSelfUpdateFalse AgentSelfUpdate = "false"
)

// parseAgentSelfUpdate reads an SP_AGENT_SELF_UPDATE value: auto, or any
// boolean strconv accepts. Anything else is auto.
func parseAgentSelfUpdate(value string) AgentSelfUpdate {
	if strings.EqualFold(strings.TrimSpace(value), string(AgentSelfUpdateAuto)) {
		return AgentSelfUpdateAuto
	}

	if b, err := strconv.ParseBool(strings.TrimSpace(value)); err == nil {
		if b {
			return AgentSelfUpdateTrue
		}

		return AgentSelfUpdateFalse
	}

	return AgentSelfUpdateAuto
}

// SampleChecks reports whether a fresh install seeds sample checks in its
// default organization.
func (c *Config) SampleChecks() bool {
	return c == nil || !c.SampleChecksDisabled
}

// applySampleChecksEnv reads SP_SAMPLE_CHECKS. An unparseable value keeps the
// default (on).
func applySampleChecksEnv(cfg *Config) {
	if v := os.Getenv(EnvSampleChecks); v != "" {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			cfg.SampleChecksDisabled = !b
		}
	}
}

// EnvSampleChecks turns the first-boot sample checks off when false.
const EnvSampleChecks = "SP_SAMPLE_CHECKS"

// ChecksConfig holds the instance-wide check settings (`checks.*`).
type ChecksConfig struct {
	// TemplateSharing lets an organization admin make a check template
	// readable by anyone with its address (spec 2026-12-17-32). Nil is the
	// default: on. SP_CHECK_TEMPLATE_SHARING is read by hand (see
	// applyChecksEnv): its name does not follow the koanf path.
	TemplateSharing *bool `koanf:"template_sharing"`
}

// EnvCheckTemplateSharing turns check template sharing off when false.
const EnvCheckTemplateSharing = "SP_CHECK_TEMPLATE_SHARING"

// TemplateSharing reports whether check templates can be shared outside
// their organization (default on).
func (c *Config) TemplateSharing() bool {
	return c == nil || c.Checks.TemplateSharing == nil || *c.Checks.TemplateSharing
}

// applyChecksEnv reads SP_CHECK_TEMPLATE_SHARING. An unparseable value keeps
// the configured value.
func applyChecksEnv(cfg *ChecksConfig) {
	if v := os.Getenv(EnvCheckTemplateSharing); v != "" {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			cfg.TemplateSharing = &b
		}
	}
}

// AgentsConfig is the server side of the deported agents (as opposed to
// AgentConfig, which configures a process running AS an agent).
type AgentsConfig struct {
	// AutoUpgradeDisabled turns the rolling agent upgrade off (spec
	// 2026-11-22-04) — SP_AGENTS_AUTO_UPGRADE=false. Stored inverted so the
	// zero value keeps it on: a drifted agent is asked to restart on the
	// server's version, one agent per region at a time. Read by hand in
	// applyAgentsEnv (koanf would turn the underscores into dots).
	AutoUpgradeDisabled bool `koanf:"-"`
}

// AutoUpgrade reports whether drifted agents are asked to upgrade.
func (a AgentsConfig) AutoUpgrade() bool {
	return !a.AutoUpgradeDisabled
}

// applyAgentsEnv reads SP_AGENTS_AUTO_UPGRADE. An unparseable value keeps the
// default (on).
func applyAgentsEnv(cfg *AgentsConfig) {
	if v := os.Getenv("SP_AGENTS_AUTO_UPGRADE"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.AutoUpgradeDisabled = !b
		}
	}
}

// checkServerTransport refuses a cleartext server URL unless overridden. With
// the override, a cleartext server is not authenticated, so the re-wrap is
// turned off unless the operator asked for it explicitly.
func (a *AgentConfig) checkServerTransport() error {
	if !a.CleartextServer() {
		return nil
	}

	if !a.AllowInsecureServer {
		return ErrAgentServerURLInsecure
	}

	if !a.RewrapExplicit {
		a.RewrapDisabled = true
	}

	return nil
}

// CleartextServer reports whether ServerURL is a cleartext (http/ws) URL to a
// host that is not loopback.
func (a *AgentConfig) CleartextServer() bool {
	parsed, err := url.Parse(a.ServerURL)
	if err != nil {
		return false
	}

	switch strings.ToLower(parsed.Scheme) {
	case "http", "ws":
	default:
		return false
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" {
		return false
	}

	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return false
	}

	return true
}

// OTelConfig contains OpenTelemetry configuration.
type OTelConfig struct {
	Enabled  bool   `koanf:"enabled"`
	Endpoint string `koanf:"endpoint"`
	Protocol string `koanf:"protocol"`
	Insecure bool   `koanf:"insecure"`
	Logs     bool   `koanf:"logs"`
	Traces   bool   `koanf:"traces"`
	Metrics  bool   `koanf:"metrics"`
	// Audit sends every organization's audit events as OTLP log records to
	// the same collector (spec 2026-12-16-07 §2). Independent of Logs.
	Audit OTelAuditConfig `koanf:"audit"`
}

// OTelAuditConfig is the server-wide OTLP audit stream. Both keys are single
// words, so koanf's env loader binds SP_OTEL_AUDIT_ENABLED and
// SP_OTEL_AUDIT_CATEGORIES on its own.
type OTelAuditConfig struct {
	// Enabled sends audit events as OTLP log records. Needs otel.enabled.
	Enabled bool `koanf:"enabled"`
	// Categories is the comma-separated list of streamed event categories;
	// empty means the default set of an audit stream.
	Categories string `koanf:"categories"`
}

// EncryptionConfig configures the credential-encryption KEK. The master
// key MUST come from outside the database (env var or mounted file). When
// neither is set the credentials service operates in disabled mode and
// secrets are stored in plaintext (V1 fallback for self-hosted users).
type EncryptionConfig struct {
	// MasterKey is the base64-encoded 32-byte KEK. SP_ENCRYPTION_MASTER_KEY.
	MasterKey string `koanf:"master_key"`
	// MasterKeyFile is the path to a file containing the base64 KEK.
	// SP_ENCRYPTION_MASTER_KEY_FILE. Wins over MasterKey when both set —
	// matches the Kubernetes secret-mount pattern.
	MasterKeyFile string `koanf:"master_key_file"`
	// MasterKeyPrevious is a comma-separated list of base64 KEKs kept only to
	// open data keys wrapped before a rotation (spec 2026-12-20-01).
	// SP_ENCRYPTION_MASTER_KEY_PREVIOUS.
	MasterKeyPrevious string `koanf:"master_key_previous"`
	// MasterKeyPreviousFile is a file with one base64 previous KEK per line.
	// SP_ENCRYPTION_MASTER_KEY_PREVIOUS_FILE. Wins over MasterKeyPrevious.
	MasterKeyPreviousFile string `koanf:"master_key_previous_file"`
	// AutoMigrate runs the encrypt-credentials sweep at startup when a
	// master key is configured. Defaults to true; set
	// SP_ENCRYPTION_AUTO_MIGRATE=false to opt out and run the CLI command
	// manually instead. Idempotent either way — only rows still in
	// plaintext are touched.
	AutoMigrate bool `koanf:"auto_migrate"`
	// GenerateKey makes the server create MasterKeyFile with a random key when
	// it does not exist yet. SP_ENCRYPTION_GENERATE_KEY. An explicit MasterKey
	// still wins, and the server refuses to generate a key for a database that
	// already holds secrets encrypted under another one.
	GenerateKey bool `koanf:"generate_key"`
}

// PrometheusConfig contains Prometheus metrics endpoint configuration.
type PrometheusConfig struct {
	Enabled bool   `koanf:"enabled"` // Enable the /metrics endpoint
	Path    string `koanf:"path"`    // Path for the metrics endpoint (default: /metrics)
	// ScrapeToken gates /metrics behind `Authorization: Bearer <token>` (spec
	// 2026-09-25-25). Empty means the endpoint answers 404 — same "feature
	// disabled" convention as Enabled=false — never that it is open. It is
	// snake_case and therefore unreachable by koanf's env loader;
	// EnvMetricsScrapeToken is bound by hand in applyMetricsEnv and is also the
	// env override of the metrics.scrape_token system parameter (see
	// systemconfig.KeyMetricsScrapeToken).
	ScrapeToken string `koanf:"scrape_token"`
}

// EnvMetricsScrapeToken is the operator switch for the Prometheus scrape
// bearer token. Named metrics.* rather than prometheus.* because it is the
// operator-facing knob for the /metrics endpoint's access control, not an
// internal Prometheus client wiring detail.
const EnvMetricsScrapeToken = "SP_METRICS_SCRAPE_TOKEN"

// applyMetricsEnv binds SP_METRICS_SCRAPE_TOKEN. scrape_token is snake_case,
// so koanf's env loader can never reach it (SP_METRICS_SCRAPE_TOKEN would
// land on metrics.scrape.token, not prometheus.scrape_token). An absent
// variable leaves whatever config.yml / config.local.yml already set alone.
func applyMetricsEnv(cfg *PrometheusConfig) {
	if token := os.Getenv(EnvMetricsScrapeToken); token != "" {
		cfg.ScrapeToken = strings.TrimSpace(token)
	}
}

// HeadersConfig controls the browser security headers sent on the documents
// SolidPing serves (spec 2026-09-25-28, see internal/securityheaders).
type HeadersConfig struct {
	// CSPExtraSources widens the shipped Content-Security-Policy without
	// editing headers in a reverse proxy: `;`-separated groups, each a
	// directive followed by sources, e.g.
	// "img-src https://cdn.acme.com; frame-ancestors https://intranet.acme.com".
	// A source is added to that directive on every surface whose policy sets
	// it. Snake_case, so koanf's env loader cannot reach it — see
	// EnvHeadersCSPExtraSources / applyHeadersEnv — and also overlaid by the
	// headers.csp_extra_sources system parameter
	// (systemconfig.KeyHeadersCSPExtraSources). Applied at startup.
	CSPExtraSources string `koanf:"csp_extra_sources"`
}

// EnvHeadersCSPExtraSources is the env override for
// HeadersConfig.CSPExtraSources and the headers.csp_extra_sources system
// parameter.
const EnvHeadersCSPExtraSources = "SP_HEADERS_CSP_EXTRA_SOURCES"

// applyHeadersEnv binds SP_HEADERS_CSP_EXTRA_SOURCES. csp_extra_sources is
// snake_case, so koanf's env loader would land it on headers.csp.extra.sources
// and bind nothing. An absent variable leaves config.yml's value alone.
func applyHeadersEnv(cfg *HeadersConfig) {
	if v := os.Getenv(EnvHeadersCSPExtraSources); v != "" {
		cfg.CSPExtraSources = strings.TrimSpace(v)
	}
}

// RealtimeConfig controls the org-scoped live hint WebSocket
// (GET /api/v1/orgs/:org/events/ws). When disabled the endpoint still
// upgrades but immediately closes with 4404 (same "feature disabled"
// convention as SP_PROMETHEUS_ENABLED's 404) and the dashboard silently keeps
// polling.
type RealtimeConfig struct {
	// Enabled gates the WebSocket endpoint and the hint publisher/hub.
	Enabled bool `koanf:"enabled"`
	// FlushInterval is the hint coalescing window per org per instance
	// (SP_REALTIME_FLUSH_INTERVAL, default 1s).
	FlushInterval time.Duration `koanf:"flush_interval"`
	// PingInterval is the transport-level ping keep-alive period
	// (SP_REALTIME_PING_INTERVAL, default 25s).
	PingInterval time.Duration `koanf:"ping_interval"`
	// MaxConnections caps concurrent hint connections per instance
	// (SP_REALTIME_MAX_CONNECTIONS, default 1000; 0 = unlimited).
	MaxConnections int `koanf:"max_connections"`
	// MaxSubscriptionsPerConnection caps how many scopes a single connection
	// may subscribe to (SP_REALTIME_MAX_SUBSCRIPTIONS_PER_CONNECTION, default
	// 512; 0 = unlimited).
	MaxSubscriptionsPerConnection int `koanf:"max_subscriptions_per_connection"`
}

// CheckersConfig controls which check types are enabled at the server level.
type CheckersConfig struct {
	Enabled       []string `koanf:"enabled"`        // Explicit allowlist (empty = all)
	Disabled      []string `koanf:"disabled"`       // Blocklist (applied after labels)
	EnabledLabels []string `koanf:"enabled_labels"` // Enable types matching any of these labels
	// Browser configures the Chrome backend the `browser` check type runs on.
	Browser BrowserCheckerConfig `koanf:"browser"`
	// Traceroute configures the path capture taken when a check goes down on a
	// network-reachability failure (spec 2026-08-21-10).
	Traceroute TracerouteConfig `koanf:"traceroute"`
	// EnvRefAllowlist names the environment variables a check config's
	// `${env:NAME}` reference may read on THIS process (spec 2026-10-16-03).
	// Empty — the default — means `${env:}` resolves nothing. snake_case, so
	// koanf's env loader cannot reach it: SP_CHECK_ENV_ALLOWLIST is bound by
	// hand in applyCheckersEnv. Read through Config.EnvRefAllowed.
	EnvRefAllowlist []string `koanf:"env_ref_allowlist"`
	// Lease sizes the check-job lease a worker takes at claim time (spec
	// 2026-11-11-06).
	Lease LeaseConfig `koanf:"lease"`
	// UnixSocketPaths is the allowlist of Unix sockets a check may dial on
	// THIS process (spec 2026-11-24-01): absolute socket paths, or directory
	// prefixes ending in "/". Empty — the default — turns the feature off:
	// every socket target is refused. A private-location agent reads its own.
	// snake_case, so koanf's env loader cannot reach it:
	// SP_CHECKERS_UNIX_SOCKET_PATHS (comma-separated) is bound by hand in
	// applyCheckersEnv.
	UnixSocketPaths []string `koanf:"unix_socket_paths"`
	// DockerSocketPaths is the allowlist of Unix sockets a docker check's
	// unix:// host may name on THIS process (spec 2026-11-27-03), with the
	// matching rules of UnixSocketPaths. Default: /var/run/docker.sock and
	// /run/docker.sock. Empty refuses every unix:// docker host. A
	// private-location agent reads its own. snake_case:
	// SP_CHECKERS_DOCKER_SOCKET_PATHS (comma-separated) is bound by hand in
	// applyCheckersEnv.
	DockerSocketPaths []string `koanf:"docker_socket_paths"`
}

// EnvCheckersBrowserNoSandbox is the env override of checkers.browser.no_sandbox:
// start the exec fallback's Chrome with --no-sandbox (default false).
const EnvCheckersBrowserNoSandbox = "SP_CHECKERS_BROWSER_NO_SANDBOX"

// EnvCheckersUnixSocketPaths is the comma-separated env override of
// checkers.unix_socket_paths (spec 2026-11-24-01).
const EnvCheckersUnixSocketPaths = "SP_CHECKERS_UNIX_SOCKET_PATHS"

// EnvCheckersDockerSocketPaths is the comma-separated env override of
// checkers.docker_socket_paths (spec 2026-11-27-03).
const EnvCheckersDockerSocketPaths = "SP_CHECKERS_DOCKER_SOCKET_PATHS"

// defaultDockerSocketPaths is the default of checkers.docker_socket_paths.
// It mirrors checkerdef.DefaultDockerSocketPaths (config cannot import it).
func defaultDockerSocketPaths() []string {
	return []string{"/var/run/docker.sock", "/run/docker.sock"}
}

// LeaseConfig sizes the lease a check worker holds on a claimed check job:
// max(scheduled_at, now) + max(period, check timeout) + Margin. Single-word
// koanf keys, so koanf's env loader binds them without a manual reader.
type LeaseConfig struct {
	// Margin is the slack on top of max(period, check timeout)
	// (SP_CHECKERS_LEASE_MARGIN, default 30s). It must cover the claim, the
	// result submission and the release round-trips: give a remote region
	// with a slow database link more, so a peer does not re-claim a job
	// still running there.
	Margin time.Duration `koanf:"margin"`
}

// EnvCheckEnvAllowlist is the comma-separated list of environment variable
// names a check's `${env:NAME}` reference may resolve on this process. Each
// deported agent reads its own.
const EnvCheckEnvAllowlist = "SP_CHECK_ENV_ALLOWLIST"

// EnvRefAllowed reports whether a check config's `${env:name}` reference may
// resolve name on this process. It is the single predicate both the save path
// and the executing path consult (as a secretref.EnvAllowFunc). An empty
// allowlist allows nothing.
func (c *Config) EnvRefAllowed(name string) bool {
	if c == nil || name == "" {
		return false
	}

	return slices.Contains(c.Checkers.EnvRefAllowlist, name)
}

// parseEnvRefAllowlist splits a comma-separated SP_CHECK_ENV_ALLOWLIST value,
// trimming blanks and dropping empty entries.
func parseEnvRefAllowlist(raw string) []string {
	var out []string

	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}

	return out
}

// TracerouteConfig is the deployment-level half of the traceroute-on-failure
// policy. The per-CHECK toggle lives on `checks.traceroute_on_failure` and the
// per-ORG default in the `diagnostics.traceroute.enabled` org parameter; this
// is the operator's kill switch and the knobs neither of those should expose.
//
// EVERY KOANF KEY HERE IS A SINGLE WORD, on purpose. koanf's env loader
// collapses underscores in SP_* names to dots, so a `max_hops` key would be
// unreachable as SP_CHECKERS_TRACEROUTE_MAX_HOPS and would silently do nothing
// — the quirk BrowserCheckerConfig needs a hand-written reader for. Naming
// around it is cheaper than another manual binding.
type TracerouteConfig struct {
	// Enabled is the deployment kill switch (SP_CHECKERS_TRACEROUTE_ENABLED,
	// default true). It only ever turns the feature OFF: a check still has to
	// be opted in (directly or through its org) for a trace to happen.
	Enabled bool `koanf:"enabled"`
	// Rounds is how many times each hop is probed
	// (SP_CHECKERS_TRACEROUTE_ROUNDS, default 3 — the spec's value).
	Rounds int `koanf:"rounds"`
	// Hops caps the TTL walk (SP_CHECKERS_TRACEROUTE_HOPS, default 30).
	Hops int `koanf:"hops"`
	// Budget is the hard wall-clock ceiling for one capture, reverse DNS
	// included (SP_CHECKERS_TRACEROUTE_BUDGET, default 15s). The trace runs
	// AFTER the failing result is reported, so this bounds nothing the
	// monitored service or the incident can observe.
	Budget time.Duration `koanf:"budget"`
	// Limit is the per-ORGANIZATION ceiling on traces started per minute
	// (SP_CHECKERS_TRACEROUTE_LIMIT, default 10).
	//
	// This is the mass-outage guard the spec asks for. When one upstream drops,
	// every check behind it opens an incident within the same minute, and
	// without a ceiling that is one 15-second traceroute per check — hundreds of
	// concurrent sweeps whose results would all say the same thing. 0 disables
	// the limit, which is a foot-gun and not a default.
	Limit int `koanf:"limit"`
}

// BrowserCheckerConfig selects where the `browser` check type finds Chrome.
//
// BOTH KEYS ARE SNAKE_CASE AND THEREFORE UNREACHABLE BY koanf's ENV LOADER —
// SP_CHECKERS_BROWSER_CDP_URL would land on checkers.browser.cdp.url, not
// cdp_url. They are bound by hand in applyCheckersEnv, the same quirk as
// rate_limiting / shutdown_timeout, and listed in manualReaderEnvVars so the
// startup env check does not flag them as typos.
type BrowserCheckerConfig struct {
	// CDPURL is the websocket (or http) address of a long-lived headless Chrome
	// speaking the Chrome DevTools Protocol — e.g. `ws://browser:9222` or
	// `http://127.0.0.1:9222`, typically a `chromedp/headless-shell` sidecar.
	// When set it is the primary path: no local binary is needed and no Chrome
	// process is cold-started per execution.
	CDPURL string `koanf:"cdp_url"`
	// ChromePath is the local Chrome/Chromium binary used by the exec fallback
	// when CDPURL is empty. Empty means "probe the usual names", which is
	// today's zero-config dev-laptop behavior. Nothing is ever downloaded.
	ChromePath string `koanf:"chrome_path"`
	// NoSandbox starts the exec fallback's Chrome with --no-sandbox. Default
	// false: a browser check loads arbitrary pages and the sandbox is what
	// keeps a renderer exploit away from this process's user, its database
	// and its encryption key. The -chrome image does not need it (its
	// wrapper owns the flag). Ignored when CDPURL is set.
	NoSandbox bool `koanf:"no_sandbox"`
}

// SentryConfig contains Sentry error tracking configuration.
type SentryConfig struct {
	DSN              string  `koanf:"dsn"`                // Sentry DSN (empty = disabled)
	Environment      string  `koanf:"environment"`        // development, staging, production
	TracesSampleRate float64 `koanf:"traces_sample_rate"` // 0.0 to 1.0 (default 0.0 — see defaults block)
	Debug            bool    `koanf:"debug"`              // Enable Sentry debug logging
}

// PostHogConfig holds the product-analytics (PostHog) settings.
//
// The integration is *entirely inert* unless an operator configures it: with no
// ProjectAPIKey nothing is instantiated server-side, nothing is advertised to
// the browser through GET /api/v1/config, and the dashboard never loads any
// analytics code. Enabled is a kill switch that does NOT enable anything on its
// own — see Active, which is the single enablement rule shared verbatim by the
// backend, the public config endpoint and the dashboard.
type PostHogConfig struct {
	// Enabled is the kill switch (SP_POSTHOG_ENABLED, default true). It only
	// ever turns the feature *off*: a key is still required to turn it on.
	Enabled bool `koanf:"enabled"`
	// Host is the PostHog ingestion endpoint (SP_POSTHOG_HOST). When empty the
	// dashboard captures through the first-party PostHogProxyPath (so ad
	// blockers do not drop events) while the server-side client and that proxy
	// talk to DefaultPostHogHost. Set it to point at self-hosted PostHog or an
	// external reverse proxy, in which case the dashboard uses it verbatim.
	Host string `koanf:"host"`
	// ProjectAPIKey is the `phc_…` client key (SP_POSTHOG_PROJECT_API_KEY).
	// Public by design — it is shipped to the browser. Empty = feature off.
	ProjectAPIKey string `koanf:"project_api_key"`
	// PersonalAPIKey is an optional server-side key
	// (SP_POSTHOG_PERSONAL_API_KEY). SECRET: it is never returned by any API
	// and never reaches the browser. When empty the backend captures with the
	// project key.
	PersonalAPIKey string `koanf:"personal_api_key"`
	// RequireConsent makes the dashboard ask each visitor before it loads
	// posthog-js (SP_POSTHOG_REQUIRE_CONSENT, default true). Turned off, the
	// consent banner is skipped and analytics load by default: a visitor can
	// still opt out from their profile, and Do Not Track / Global Privacy
	// Control are still honored. Meant for self-hosted or internal
	// deployments; a public service in the EU needs the banner.
	RequireConsent bool `koanf:"require_consent"`
}

// DefaultPostHogHost is the upstream ingestion endpoint used when none is
// configured. The server-side client and the built-in reverse proxy send here.
const DefaultPostHogHost = "https://eu.i.posthog.com"

// DefaultPostHogAssetsHost is where posthog-js fetches its static assets
// (toolbar, surveys, recorder). PostHog Cloud serves these from a separate
// host, so the reverse proxy forwards /static/ requests here.
const DefaultPostHogAssetsHost = "https://eu-assets.i.posthog.com"

// DefaultPostHogUIHost is the PostHog application host. The dashboard passes it
// as posthog-js ui_host so the toolbar and "view in PostHog" links resolve to
// the app even when api_host is the first-party PostHogProxyPath.
const DefaultPostHogUIHost = "https://eu.posthog.com"

// PostHogProxyPath is the first-party path the SolidPing origin reverse-proxies
// to PostHog (see internal/app/server.go). The dashboard uses it as api_host
// when no host is configured, so ad blockers that block third-party analytics
// hosts do not silently drop events.
const PostHogProxyPath = "/ingest"

// DocsSiteURL is the public documentation site, where every documentation
// link the server hands to a human (emails, manifests, error messages) points.
// The docs are not part of the binary: /docs/<page> on an instance only
// redirects there (server.docs_host, see Server.DocsHost).
const DocsSiteURL = "https://docs.solidping.io/"

// DashboardBasePath and StatusBasePath are the URL prefixes the two embedded
// SPAs are mounted at (see internal/app/server.go). Every URL the server hands
// to a human — emails, chat notifications, OAuth handoffs, MCP resources, the
// /demo shortcut — is built from these, never from a literal, so the prefixes
// can move without a repo-wide grep.
//
// They must stay in sync with the SPAs' Vite `base`
// (web/dash0/vite.config.ts, web/status0/vite.config.ts). Both are exactly one
// path segment, which is what lets the SPA org-slug redirect locate the org
// positionally (internal/app/org_slug_redirect.go).
const (
	DashboardBasePath = "/d"
	StatusBasePath    = "/s"

	// LegacyDashboardBasePath and LegacyStatusBasePath are the prefixes the
	// SPAs used to be mounted at. They are kept forever as permanent (301)
	// redirects onto the current prefixes: emails sent last month, bookmarks,
	// chat messages and search-engine indexes all still point at them.
	LegacyDashboardBasePath = "/dash0"
	LegacyStatusBasePath    = "/status0"
)

// Active reports whether PostHog is on. This is THE enablement rule, applied
// identically by the backend analytics client, the public config endpoint and
// the dashboard: `enabled == true && project_api_key != ""`. Anything else is
// off — in particular a key with Enabled=false, and Enabled=true with no key.
func (c PostHogConfig) Active() bool {
	return c.Enabled && strings.TrimSpace(c.ProjectAPIKey) != ""
}

// ResolvedHost returns the upstream ingestion host, falling back to the default
// when the operator left it empty. This is the host the server-side client and
// the reverse proxy talk to — always an absolute URL, never the proxy path.
func (c PostHogConfig) ResolvedHost() string {
	if h := strings.TrimSpace(c.Host); h != "" {
		return h
	}

	return DefaultPostHogHost
}

// BrowserAPIHost returns the api_host the dashboard posts events to. With no
// explicit host it is the first-party PostHogProxyPath, so ingestion travels
// through the SolidPing origin; an operator-configured host is used verbatim.
func (c PostHogConfig) BrowserAPIHost() string {
	if h := strings.TrimSpace(c.Host); h != "" {
		return h
	}

	return PostHogProxyPath
}

// BrowserUIHost returns the ui_host the dashboard passes to posthog-js, or ""
// when no override is needed. It is set only when api_host is the first-party
// proxy path: posthog-js would otherwise derive the UI host from api_host and
// resolve the toolbar and "view in PostHog" links to a local path. With an
// operator-configured host, posthog-js derives the UI host as before.
func (c PostHogConfig) BrowserUIHost() string {
	if strings.TrimSpace(c.Host) != "" {
		return ""
	}

	return DefaultPostHogUIHost
}

// WebPushConfig holds VAPID credentials for Web Push notifications.
// Keys are auto-generated at first startup when not pre-provisioned.
type WebPushConfig struct {
	VAPIDPublicKey  string `koanf:"vapid_public_key"`
	VAPIDPrivateKey string `koanf:"vapid_private_key"`
	Subject         string `koanf:"subject"` // e.g. "mailto:admin@example.com"
	Enabled         bool   `koanf:"enabled"`
}

// APNSConfig holds the Apple push key of the SolidPing iPhone app. Only the
// instance that relays the app's notifications (solidping.io) has one.
type APNSConfig struct {
	// PrivateKey is the .p8 key, as PEM text or as that text base64-encoded.
	PrivateKey string `koanf:"private_key"`
	KeyID      string `koanf:"key_id"`
	TeamID     string `koanf:"team_id"`
}

// Config represents the application configuration structure.
type Config struct {
	Server     ServerConfig         `koanf:"server"`
	Database   DatabaseConfig       `koanf:"db"`
	Auth       AuthConfig           `koanf:"auth"`
	Encryption EncryptionConfig     `koanf:"encryption"`
	Email      EmailConfig          `koanf:"email"`
	Slack      SlackConfig          `koanf:"slack"`
	MSTeams    MSTeamsConfig        `koanf:"msteams"`
	WhatsApp   WhatsAppConfig       `koanf:"whatsapp"`
	Telegram   TelegramConfig       `koanf:"telegram"`
	SMS        SMSConfig            `koanf:"sms"`
	Voice      VoiceConfig          `koanf:"voice"`
	Google     GoogleOAuthConfig    `koanf:"google"`
	GitHub     GitHubOAuthConfig    `koanf:"github"`
	Microsoft  MicrosoftOAuthConfig `koanf:"microsoft"`
	GitLab     GitLabOAuthConfig    `koanf:"gitlab"`
	Discord    DiscordOAuthConfig   `koanf:"discord"`
	OIDC       OIDCOAuthConfig      `koanf:"oidc"`
	// OAuth configures the embedded MCP-facing authorization server, distinct
	// from the login-provider configs above.
	OAuth      OAuthConfig      `koanf:"oauth"`
	SAML       SAMLConfig       `koanf:"saml"`
	LDAP       LDAPConfig       `koanf:"ldap"`
	Node       NodeConfig       `koanf:"node"`
	Agent      AgentConfig      `koanf:"agent"`
	Agents     AgentsConfig     `koanf:"agents"`
	Profiler   ProfilerConfig   `koanf:"profiler"`
	Runtime    RuntimeConfig    `koanf:"runtime"`
	OTel       OTelConfig       `koanf:"otel"`
	Sentry     SentryConfig     `koanf:"sentry"`
	Prometheus PrometheusConfig `koanf:"prometheus"`
	Realtime   RealtimeConfig   `koanf:"realtime"`
	Checkers   CheckersConfig   `koanf:"checkers"`
	// Checks holds the instance-wide check settings (checks.template_sharing).
	Checks ChecksConfig `koanf:"checks"`
	// Integrations restricts which connection types (telegram-bot, slack-webhook…)
	// this instance accepts and sends through (SP_INTEGRATIONS_ENABLED / _DISABLED).
	Integrations IntegrationsConfig `koanf:"integrations"`
	Aggregation  AggregationConfig  `koanf:"aggregation"`
	Jobs         JobsConfig         `koanf:"jobs"`
	FileStorage  FileStorageConfig  `koanf:"filestorage"`
	Archive      ArchiveConfig      `koanf:"archive"`
	App          AppConfig          `koanf:"app"`
	Deployment   DeploymentConfig   `koanf:"deployment"`
	Egress       EgressConfig       `koanf:"egress"`
	Tools        ToolsConfig        `koanf:"tools"`
	Plugins      PluginsConfig      `koanf:"plugins"`
	Kubernetes   KubernetesConfig   `koanf:"kubernetes"`
	WebPush      WebPushConfig      `koanf:"webpush"`
	APNS         APNSConfig         `koanf:"apns"`
	PostHog      PostHogConfig      `koanf:"posthog"`
	Entitlements EntitlementsConfig `koanf:"entitlements"`
	Audit        AuditConfig        `koanf:"audit"`
	ACME         ACMEConfig         `koanf:"acme"`
	Heartbeat    HeartbeatConfig    `koanf:"heartbeat"`
	Demo         DemoConfig         `koanf:"demo"`
	Usage        UsageConfig        `koanf:"usage"`
	Headers      HeadersConfig      `koanf:"headers"`
	AI           AIConfig           `koanf:"ai"`
	RunMode      string             `koanf:"runmode"`   // "test" for test mode, empty for normal mode
	UserAgent    string             `koanf:"useragent"` // Identity string for protocol checks (SP_USERAGENT)
	LogLevel     slog.Level         `koanf:"-"`         // Logging level (SP_LOG_LEVEL, LOG_LEVEL as fallback)
	LogFormat    LogFormat          `koanf:"-"`         // Logging output format (parsed from SP_LOG_FORMAT env var)

	// SampleChecksDisabled skips the sample checks a fresh install seeds in its
	// default organization: SP_SAMPLE_CHECKS=false. Stored inverted so the zero
	// value keeps them on. Read by hand in Load (koanf would turn the underscore
	// into a dot). Normal run mode only: test and demo always seed.
	SampleChecksDisabled bool `koanf:"-"`

	// StatusSubscribers budgets the public status-page subscribe confirm mail.
	StatusSubscribers StatusSubscribersConfig `koanf:"status_subscribers"`

	// sso is the live snapshot of the sign-in provider configs (SSO, spec
	// 2026-11-25-02). Nil until EnableLiveSSO: SSO() then reads the fields above.
	sso *ssoState

	// policy is the live check-type / integration allow/deny snapshot (spec
	// 2026-12-12-06). Nil until EnableLivePolicy: Policy() then reads the fields.
	policy *policyState
}

// IntegrationsConfig restricts the integration (connection) types of an instance.
// A non-empty Enabled is an allowlist; Disabled is removed afterwards.
type IntegrationsConfig struct {
	Enabled  []string `koanf:"enabled"`
	Disabled []string `koanf:"disabled"`
}

// ACMEConfig turns on in-server TLS: certmagic obtains and renews Let's Encrypt
// certificates on demand for the instance's own hosts and for verified custom
// domains, storing them in the database (tls_storage) so a cluster shares them
// and a restart never re-issues. Off by default — with acme.enabled false the
// server behaves exactly as before and TLS stays with an external proxy (the
// GET /api/v1/public/custom-domains/allowed contract is unaffected either way).
//
// Every key except enabled/email contains an underscore, which koanf's env
// loader would turn into a dot (acme.ca.url), so those are read by hand in
// applyACMEEnv. See project_koanf_env_quirk.
type ACMEConfig struct {
	// Enabled is the master switch (SP_ACME_ENABLED). false = zero behavior
	// change: no extra listeners, no CA traffic, no storage writes.
	Enabled bool `koanf:"enabled"`
	// Email is the ACME account contact (SP_ACME_EMAIL). Required when enabled.
	Email string `koanf:"email"`
	// CAURL is the ACME directory URL (SP_ACME_CA_URL). Empty uses certmagic's
	// default (Let's Encrypt production); override for LE staging or a Pebble
	// test CA.
	CAURL string `koanf:"ca_url"`
	// ListenHTTP is the challenge + redirect listener (SP_ACME_LISTEN_HTTP,
	// default ":80"). It serves /.well-known/acme-challenge/ and 308-redirects
	// everything else to https.
	ListenHTTP string `koanf:"listen_http"`
	// ListenHTTPS is the TLS listener (SP_ACME_LISTEN_HTTPS, default ":443").
	// Requests flow into the same handler chain as the plain listener, so
	// custom-host routing applies unchanged.
	ListenHTTPS string `koanf:"listen_https"`
	// ProxyProtocol makes both ACME listeners read a PROXY protocol (v1/v2)
	// preamble before the payload (SP_ACME_PROXY_PROTOCOL, default false).
	// Needed behind a TLS passthrough (a Traefik `HostSNI(`*`)` TCP router, for
	// instance): the proxy never sees HTTP, so there is no X-Forwarded-For and
	// every request would otherwise appear to come from the proxy's own IP —
	// collapsing per-IP rate limiting and abuse logging.
	ProxyProtocol bool `koanf:"proxy_protocol"`
	// ProxyProtocolTrustedCIDRs lists the sources whose PROXY header is honored
	// (SP_ACME_PROXY_PROTOCOL_TRUSTED_CIDRS, comma-separated). Entries are CIDR
	// ranges or bare IPs. A connection from a trusted source may or may not send
	// a header (health probes do not); one from anywhere else keeps its real
	// peer address no matter what preamble it sends. Required — and validated
	// non-empty — when ProxyProtocol is true.
	ProxyProtocolTrustedCIDRs []string `koanf:"proxy_protocol_trusted_cidrs"`
	// FallbackUpstreamHTTPS is the next hop for TLS connections whose SNI this
	// instance does not serve (SP_ACME_FALLBACK_UPSTREAM_HTTPS, "host:port").
	// Empty (the default) = no forwarding: an unknown SNI is refused here
	// exactly as before. Set it to chain a second instance behind the same
	// single-catch-all edge — this instance keeps its own domains and hands
	// everything else on, unterminated, with a PROXY v2 header carrying the
	// original client.
	FallbackUpstreamHTTPS string `koanf:"fallback_upstream_https"`
	// FallbackUpstreamHTTP is the same next hop for the plaintext :80 listener
	// (SP_ACME_FALLBACK_UPSTREAM_HTTP). Without it the downstream instance can
	// never solve an HTTP-01 challenge for its own domains, so it is normally
	// set together with FallbackUpstreamHTTPS.
	FallbackUpstreamHTTP string `koanf:"fallback_upstream_http"`
	// FallbackUpstreamProxyProtocol prefixes every forwarded connection with a
	// PROXY protocol v2 header (SP_ACME_FALLBACK_UPSTREAM_PROXY_PROTOCOL,
	// default true). Without it the downstream sees this instance's address as
	// the client on every forwarded connection. Turn it off only when the next
	// hop cannot parse a PROXY preamble.
	FallbackUpstreamProxyProtocol bool `koanf:"fallback_upstream_proxy_protocol"`
}

// Default listen addresses for in-server ACME. Remap them when the process
// cannot bind privileged ports and something forwards to it instead.
const (
	// DefaultACMEListenHTTP is where the HTTP-01 challenge + redirect listener
	// binds; a CA always starts HTTP-01 validation on port 80.
	DefaultACMEListenHTTP = ":80"
	// DefaultACMEListenHTTPS is where the TLS listener binds; a CA always starts
	// TLS-ALPN-01 validation on port 443.
	DefaultACMEListenHTTPS = ":443"
	// maxTCPPort bounds the port of a fallback upstream address.
	maxTCPPort = 65535
)

// DeploymentConfig picks per-org entitlement defaults. SP_DEPLOYMENT_MODE
// drives Mode; "self-hosted" (default) caps SSO membership at 30,
// "saas" caps aggregate check executions at 6/min. Validation is at
// startup — unknown values fail fast.
type DeploymentConfig struct {
	Mode string `koanf:"mode"`
}

// EnvEgressAllowPrivate is the operator switch letting this process's check
// workers reach non-public addresses (loopback, RFC 1918, link-local, cloud
// metadata, ULA…). Mirrors egress.EnvAllowPrivate; declared here too because
// config must not import the egress package's dial machinery.
const EnvEgressAllowPrivate = "SP_EGRESS_ALLOW_PRIVATE"

// EgressConfig is the outbound-connection policy of the check workers running
// in this process (spec 2026-09-25-19).
//
// AllowPrivateTargets is snake_case and therefore unreachable by koanf's env
// loader; SP_EGRESS_ALLOW_PRIVATE is bound by hand in applyEgressEnv and is
// also the env override of the egress.allow_private_targets system parameter.
type EgressConfig struct {
	// AllowPrivateTargets is TRI-STATE:
	//
	//	nil   → derived: allowed on self-hosted and on deported agents
	//	        (private locations exist to reach private targets), denied on
	//	        SaaS shared workers
	//	true  → allowed, whatever the deployment mode
	//	false → denied, whatever the node role
	//
	// Resolve through Config.EgressAllowsPrivateTargets, never this field.
	AllowPrivateTargets *bool `koanf:"allow_private_targets"`
}

// EnvToolsDeniedHosts is the env override of tools.denied_hosts, read by hand
// in applyToolsEnv: the key is snake_case, which koanf's env loader turns into
// tools.denied.hosts.
const EnvToolsDeniedHosts = "SP_TOOLS_DENIED_HOSTS"

// PluginsConfig configures check plugins (spec 2026-10-17-05).
type PluginsConfig struct {
	// Dir is the operator's plugin directory (SP_PLUGINS_DIR): one folder per
	// plugin, each with a manifest.json. Empty turns plugins off.
	Dir string `koanf:"dir"`
}

// ToolsConfig configures the anonymous "run a check once" endpoint behind the
// public tools on www.solidping.io (POST /api/v1/tools/run).
type ToolsConfig struct {
	// Enabled turns the endpoint on (SP_TOOLS_ENABLED, system parameter
	// tools.enabled). Off by default: a self-hosted instance never exposes an
	// anonymous probe by accident.
	Enabled bool `koanf:"enabled"`

	// DeniedHosts lists extra host names the endpoint refuses to probe, on top
	// of the instance's own base URL host and docs host. A name also denies its
	// subdomains. Comma-separated in SP_TOOLS_DENIED_HOSTS.
	DeniedHosts []string `koanf:"denied_hosts"`
}

// ToolsDeniedHosts returns the lowercase host names the tools endpoint refuses
// to probe: the instance's own public hosts plus Tools.DeniedHosts.
func (c *Config) ToolsDeniedHosts() []string {
	hosts := make([]string, 0, len(c.Tools.DeniedHosts)+2)

	if parsed, err := url.Parse(strings.TrimSpace(c.Server.BaseURL)); err == nil && parsed.Hostname() != "" {
		hosts = append(hosts, strings.ToLower(parsed.Hostname()))
	}

	if docs := strings.TrimSpace(c.Server.DocsHost); docs != "" {
		hosts = append(hosts, strings.ToLower(docs))
	}

	for _, host := range c.Tools.DeniedHosts {
		if host = strings.ToLower(strings.TrimSpace(host)); host != "" {
			hosts = append(hosts, host)
		}
	}

	return hosts
}

func applyToolsEnv(cfg *ToolsConfig) {
	raw := strings.TrimSpace(os.Getenv(EnvToolsDeniedHosts))
	if raw == "" {
		return
	}

	cfg.DeniedHosts = strings.Split(raw, ",")
}

// EgressAllowsPrivateTargets is the effective egress policy of the check
// workers in this process: whether a check may connect to a non-public
// address. It is evaluated where the dial happens — a deported agent answers
// for itself, a SaaS shared worker for itself — so a check's region placement
// is what decides which policy applies to it.
func (c *Config) EgressAllowsPrivateTargets() bool {
	if c.Egress.AllowPrivateTargets != nil {
		return *c.Egress.AllowPrivateTargets
	}

	if roles, err := ParseNodeRoles(c.Node.Role); err == nil && roles.Has(NodeRoleAgent) {
		return true
	}

	return c.Deployment.Mode != DeploymentModeSaaS
}

// EgressPolicySource names where EgressAllowsPrivateTargets got its answer,
// for the startup log line an operator reads when a check is refused.
func (c *Config) EgressPolicySource() string {
	if c.Egress.AllowPrivateTargets != nil {
		return "explicit (" + EnvEgressAllowPrivate + " / egress.allow_private_targets)"
	}

	if roles, err := ParseNodeRoles(c.Node.Role); err == nil && roles.Has(NodeRoleAgent) {
		return "default for a deported agent"
	}

	return "default for deployment mode " + c.Deployment.Mode
}

// EgressPolicyLogLevel is the level of the startup egress-policy lines: INFO
// when an operator chose the policy, DEBUG when it is the derived default, so
// a default install does not restate it on every boot.
func (c *Config) EgressPolicyLogLevel() slog.Level {
	if c.Egress.AllowPrivateTargets != nil {
		return slog.LevelInfo
	}

	return slog.LevelDebug
}

// applyEgressEnv binds SP_EGRESS_ALLOW_PRIVATE. An absent or empty variable
// leaves the configured / derived value alone ("I did not choose" must never
// read as "deny" or "allow"); an unparseable one is ignored with a warning
// rather than silently flipping the policy.
func applyEgressEnv(cfg *EgressConfig) {
	raw := strings.TrimSpace(os.Getenv(EnvEgressAllowPrivate))
	if raw == "" {
		return
	}

	allow, err := strconv.ParseBool(raw)
	if err != nil {
		slog.Warn("Ignoring unparseable "+EnvEgressAllowPrivate, "value", raw, "error", err)

		return
	}

	cfg.AllowPrivateTargets = &allow
}

// EnvK8sAllowInCluster is the operator opt-in letting a Kubernetes cluster
// connection use `inCluster` mode, i.e. authenticate with the service-account
// token mounted into SolidPing's own pod (spec 2026-10-16-05). Off by default:
// a tenant must never reach the server's own cluster credentials.
const EnvK8sAllowInCluster = "SP_K8S_ALLOW_IN_CLUSTER"

// KubernetesConfig is the deployment-level policy for Kubernetes cluster
// connections. AllowInCluster is snake_case and therefore unreachable by
// koanf's env loader; SP_K8S_ALLOW_IN_CLUSTER is bound by hand in
// applyKubernetesEnv.
type KubernetesConfig struct {
	// AllowInCluster permits `settings.inCluster=true` connections, at save
	// time and when a client is built. Default false.
	AllowInCluster bool `koanf:"allow_in_cluster"`
}

// applyKubernetesEnv binds SP_K8S_ALLOW_IN_CLUSTER. An absent or empty
// variable leaves the YAML/default value; an unparseable one is ignored with a
// warning (so the deny default stands).
func applyKubernetesEnv(cfg *KubernetesConfig) {
	raw := strings.TrimSpace(os.Getenv(EnvK8sAllowInCluster))
	if raw == "" {
		return
	}

	allow, err := strconv.ParseBool(raw)
	if err != nil {
		slog.Warn("Ignoring unparseable "+EnvK8sAllowInCluster, "value", raw, "error", err)

		return
	}

	cfg.AllowInCluster = allow
}

// EntitlementsConfig tunes the per-org SMS/voice runaway guard — an in-memory
// hourly token bucket that bounds a broken escalation loop independent of the
// billing-driven monthly quota. Because these keys contain underscores that the
// env TransformFunc turns into dots, they are read manually from
// SP_ENTITLEMENTS_SMS_RUNAWAY_PER_HOUR / SP_ENTITLEMENTS_CALL_RUNAWAY_PER_HOUR.
type EntitlementsConfig struct {
	// SMSRunawayPerHour caps outbound SMS per org per hour (default 30).
	SMSRunawayPerHour int `koanf:"sms_runaway_per_hour"`
	// CallRunawayPerHour caps outbound voice calls per org per hour (default 10).
	CallRunawayPerHour int `koanf:"call_runaway_per_hour"`
	// WhatsAppRunawayPerHour caps outbound WhatsApp template messages per org
	// per hour (default 30). Unlike SMS this is instance-billed even for
	// self-hosters, so the guard matters just as much.
	WhatsAppRunawayPerHour int `koanf:"whatsapp_runaway_per_hour"`
	// TelegramRunawayPerHour caps outbound Telegram messages per org per hour
	// (default 60). Telegram messages are free, so there is deliberately NO
	// monthly entitlement for the channel — this guard exists purely to bound a
	// flapping check or a dispatch loop, hence the higher default.
	TelegramRunawayPerHour int `koanf:"telegram_runaway_per_hour"`
}

// OAuthConfig configures the embedded MCP-facing OAuth 2.1 authorization
// server (internal/oauth) — NOT the login-provider integrations (Google,
// GitHub, GitLab, Microsoft, Discord, OIDC below), which each have their own
// dedicated *OAuthConfig type.
type OAuthConfig struct {
	// EnforceClientSecret gates RFC 6749 §3.2.1 client authentication at the
	// token endpoint for confidential clients (spec
	// 2026-09-25-27-oauth-client-secret-verification.md). Default true: a
	// confidential client with a missing or wrong secret gets a hard 401. An
	// operator can set this false as a temporary escape hatch for a
	// confidential client that was registered before verification existed and
	// never sends a secret — the failure is then only logged (WARN, once per
	// client ID per process) and the token is still issued. Public clients are
	// never affected either way; PKCE is their authentication.
	EnforceClientSecret bool `koanf:"enforce_client_secret"`
}

// NodeConfig contains node role configuration.
type NodeConfig struct {
	// Role is the raw SP_NODE_ROLE value: one of all, api, jobs, checks, agent,
	// or a comma-separated combination of api/jobs/checks (e.g. "api,jobs" for a
	// node that serves the dashboard and processes jobs while dedicated
	// checks-only nodes execute the checks). Parse it with Config.NodeRoles()
	// rather than comparing the string.
	Role   string `koanf:"role"`
	Region string `koanf:"region"` // Node region (required when the role set contains checks)
	// Name overrides the worker slug/name this process registers under
	// (SP_NODE_NAME). Empty means "derive it from os.Hostname()", which is the
	// historic behavior. Set it wherever the hostname is not stable, not
	// unique within the first 15 characters, or not slug-legal — most notably
	// Kubernetes pods running with `hostNetwork: true`, where the host UTS
	// namespace makes os.Hostname() return the (dotted) node name.
	Name string `koanf:"name"`
}

// AI provider defaults (spec 2026-10-03-07).
const (
	// AIProviderOpenAI is the OpenAI Chat Completions driver, which also covers
	// every OpenAI-compatible endpoint (BytePlus ModelArk, Mistral, Groq,
	// OpenRouter, LiteLLM, Ollama, vLLM...).
	AIProviderOpenAI = "openai"
	// AIProviderAnthropic is the native Anthropic Messages API driver.
	AIProviderAnthropic = "anthropic"

	defaultAIMaxTurns = 12
	defaultAITimeout  = 120 * time.Second
)

// ErrInvalidAIConfig is a bad SP_AI_* setting.
var ErrInvalidAIConfig = errors.New("invalid AI configuration")

// AIConfig configures the LLM provider used to author and repair `js` checks
// (spec 2026-10-03-07). An empty Provider turns the whole feature off. The key
// only ever lives on the server: it is never logged and never sent to workers
// or agents.
//
// base_url, api_key and max_turns have snake_case tags koanf's env loader
// cannot reach, so applyAIEnv reads every SP_AI_* name by hand.
type AIConfig struct {
	// Provider is "openai" or "anthropic" (SP_AI_PROVIDER). Empty = off.
	Provider string `koanf:"provider"`
	// BaseURL is the endpoint base URL (SP_AI_BASE_URL), e.g.
	// https://api.openai.com/v1. Empty uses the driver's default.
	BaseURL string `koanf:"base_url"`
	// APIKey is the provider secret (SP_AI_API_KEY).
	APIKey string `koanf:"api_key"`
	// Model is passed verbatim to the provider (SP_AI_MODEL).
	Model string `koanf:"model"`
	// MaxTurns caps the agent loop (SP_AI_MAX_TURNS, default 12).
	MaxTurns int `koanf:"max_turns"`
	// Timeout is the per-call timeout (SP_AI_TIMEOUT, default 120s).
	Timeout time.Duration `koanf:"timeout"`
}

// Enabled reports whether an AI provider is configured.
func (c *AIConfig) Enabled() bool {
	return c.Provider != ""
}

// Validate rejects an unknown provider and a provider without a model.
func (c *AIConfig) Validate() error {
	switch c.Provider {
	case "":
		return nil
	case AIProviderOpenAI, AIProviderAnthropic:
	default:
		return fmt.Errorf("%w: ai.provider must be %q or %q, got %q",
			ErrInvalidAIConfig, AIProviderOpenAI, AIProviderAnthropic, c.Provider)
	}

	if c.Model == "" {
		return fmt.Errorf("%w: ai.model (SP_AI_MODEL) is required when ai.provider is set", ErrInvalidAIConfig)
	}

	return nil
}

// warnIgnoredDiscordRedirectEnv tells an operator that SP_DISCORD_REDIRECT_URL
// does nothing: login and bot install each derive their own redirect URI from
// SP_BASE_URL, so one override could only be right for one of them.
func warnIgnoredDiscordRedirectEnv() {
	if os.Getenv(EnvDiscordRedirectURL) == "" {
		return
	}

	slog.Warn("SP_DISCORD_REDIRECT_URL is ignored and can be removed",
		"effect", "both Discord redirect URIs derive from SP_BASE_URL",
		"loginRedirectUri", DiscordLoginRedirectURI("<SP_BASE_URL>"),
		"installRedirectUri", DiscordInstallRedirectURI("<SP_BASE_URL>"))
}

// applyAIEnv reads every SP_AI_* variable. See AIConfig.
func applyAIEnv(cfg *AIConfig) {
	if v := os.Getenv("SP_AI_PROVIDER"); v != "" {
		cfg.Provider = strings.ToLower(strings.TrimSpace(v))
	}

	if v := os.Getenv("SP_AI_BASE_URL"); v != "" {
		cfg.BaseURL = strings.TrimSpace(v)
	}

	if v := os.Getenv("SP_AI_API_KEY"); v != "" {
		cfg.APIKey = strings.TrimSpace(v)
	}

	if v := os.Getenv("SP_AI_MODEL"); v != "" {
		cfg.Model = strings.TrimSpace(v)
	}

	if v := os.Getenv("SP_AI_MAX_TURNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxTurns = n
		}
	}

	if v := os.Getenv("SP_AI_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.Timeout = d
		}
	}
}

// ProfilerConfig contains pprof profiler server configuration.
type ProfilerConfig struct {
	Enabled bool   `koanf:"enabled"` // Enable the profiler server
	Listen  string `koanf:"listen"`  // Listen address (e.g., "localhost:6060")
	// BlockRate is passed to runtime.SetBlockProfileRate when > 0, enabling
	// /debug/pprof/block. 1 = sample every blocking event (highest fidelity,
	// highest cost); larger N samples 1/N. 0 (default) disables block profiling.
	BlockRate int `koanf:"block_rate"`
	// MutexFraction is passed to runtime.SetMutexProfileFraction when > 0,
	// enabling /debug/pprof/mutex. 1 = report every mutex contention event;
	// larger N reports 1/N. 0 (default) disables mutex profiling.
	MutexFraction int `koanf:"mutex_fraction"`
}

// RuntimeConfig contains Go runtime memory guardrails (GOMEMLIMIT soft cap and
// GOGC). Applied once at startup by internal/memlimit. A native GOMEMLIMIT /
// GOGC env var always overrides these knobs.
type RuntimeConfig struct {
	// MemoryLimit is the explicit GOMEMLIMIT soft cap (SP_RUNTIME_MEMORY_LIMIT).
	// Accepts human sizes ("400MiB", "1GiB") or raw bytes; empty = unset.
	MemoryLimit string `koanf:"memory_limit"`
	// AutoMemoryLimit derives the soft cap from the container's cgroup memory
	// limit when MemoryLimit is unset and no GOMEMLIMIT env var is present
	// (SP_RUNTIME_AUTO_MEMORY_LIMIT). Default true. Without a cgroup limit, a
	// Linux host with at most 2 GiB of RAM gets half of its RAM as the cap.
	AutoMemoryLimit bool `koanf:"auto_memory_limit"`
	// MemoryLimitRatio is the fraction of the detected cgroup limit to use as
	// the soft cap (SP_RUNTIME_MEMORY_LIMIT_RATIO). Default 0.9.
	MemoryLimitRatio float64 `koanf:"memory_limit_ratio"`
	// GCPercent maps to GOGC / debug.SetGCPercent when > 0
	// (SP_RUNTIME_GC_PERCENT). 0 leaves the runtime default untouched.
	GCPercent int `koanf:"gc_percent"`
}

// CustomDomainCNAMETarget resolves the hostname customers point their
// status-page CNAME at. It prefers the explicit Server.CustomDomainCNAMETarget
// and otherwise derives it from the host of Server.BaseURL (port stripped).
// Returns "" when neither is set — the resolver treats that as
// "custom domains disabled".
func (c *Config) CustomDomainCNAMETarget() string {
	if t := strings.TrimSpace(c.Server.CustomDomainCNAMETarget); t != "" {
		return strings.ToLower(strings.TrimSuffix(t, "."))
	}

	if parsed, err := url.Parse(c.Server.BaseURL); err == nil {
		if host := parsed.Hostname(); host != "" {
			return strings.ToLower(host)
		}
	}

	return ""
}

// BaseURLHost returns the lowercased hostname of Server.BaseURL, port stripped,
// or "" when BaseURL is unset or unparseable. It is the instance's own public
// hostname — use it instead of hardcoding a deployment's host, so a
// self-hosted install behaves like the SaaS one.
func (c *Config) BaseURLHost() string {
	parsed, err := url.Parse(strings.TrimSpace(c.Server.BaseURL))
	if err != nil {
		return ""
	}

	return strings.ToLower(parsed.Hostname())
}

// BaseURLOrigin returns the scheme + host[:port] of Server.BaseURL — the
// exact value a browser sends as an Origin header for a same-origin request —
// or "" when BaseURL is unset or unparseable.
func (c *Config) BaseURLOrigin() string {
	parsed, err := url.Parse(strings.TrimSpace(c.Server.BaseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}

	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host)
}

// ResolvedCORSAllowedOrigins returns the configured CORS allowlist
// (Server.CORSAllowedOrigins), or a single-entry list carrying the instance's
// own public origin (BaseURLOrigin) when unset. Never empty unless BaseURL
// itself is unset or unparseable.
func (c *Config) ResolvedCORSAllowedOrigins() []string {
	if len(c.Server.CORSAllowedOrigins) > 0 {
		return c.Server.CORSAllowedOrigins
	}

	if origin := c.BaseURLOrigin(); origin != "" {
		return []string{origin}
	}

	return nil
}

// CustomDomainCNAMEMode resolves the configured CNAME verification mode,
// falling back to domainverify.ModeShared for an empty or unrecognized value
// (Validate rejects unrecognized values at startup, so a bad value never
// reaches here in a live server).
func (c *Config) CustomDomainCNAMEMode() domainverify.Mode {
	mode, _ := domainverify.ParseMode(c.Server.CustomDomainCNAMEMode)

	return mode
}

// DefaultEmailMaxConcurrentSends is the default process-wide SMTP send concurrency.
const DefaultEmailMaxConcurrentSends = 2

// DefaultEmailMaxSendsPerSecond is the default process-wide SMTP send rate,
// below the common 5 connections/s per-IP limit of relays.
const DefaultEmailMaxSendsPerSecond = 3

// EmailConfig contains SMTP email configuration.
type EmailConfig struct {
	Host               string `koanf:"host"`               // SMTP server hostname
	Port               int    `koanf:"port"`               // SMTP port (typically 587 for STARTTLS)
	Username           string `koanf:"username"`           // SMTP username
	Password           string `koanf:"password"`           // SMTP password
	From               string `koanf:"from"`               // Default sender address
	FromName           string `koanf:"fromname"`           // Display name for sender
	Enabled            bool   `koanf:"enabled"`            // Enable/disable email sending
	InsecureSkipVerify bool   `koanf:"insecureskipverify"` // Skip TLS certificate verification
	AuthType           string `koanf:"authtype"`           // SMTP auth type: plain, login, cram-md5 (default: login)
	Protocol           string `koanf:"protocol"`           // SMTP encryption: none, starttls, ssl (default: starttls)
	// ReplyTo is the instance support mailbox (env SP_EMAIL_REPLY_TO, system
	// parameter email.reply_to). Empty by default — unset means no Reply-To
	// header, no "you can reply" notice, and no inbound-message mirror, so
	// nothing changes for an installation that does not want this.
	//
	// It is applied ONLY to messages that explicitly opted in via
	// email.Message.SupportReplyable; security mail (password reset, password
	// changed, registration, invitation, subscriber confirm) never carries it.
	// See email.SupportReplyable and spec 2026-08-22-02.
	ReplyTo string `koanf:"replyto"`
	// MaxConcurrentSends bounds the SMTP connections opened at once, process
	// wide (config email.max_concurrent_sends, env SP_EMAIL_MAX_CONCURRENT_SENDS).
	// Default 2; a weekly report batch otherwise dials dozens of connections at
	// once and the server drops them.
	MaxConcurrentSends int `koanf:"max_concurrent_sends"`
	// MaxSendsPerSecond paces SMTP sends, process wide (config
	// email.max_sends_per_second, env SP_EMAIL_MAX_SENDS_PER_SECOND). Each send
	// opens its own connection and relays often cap new connections per second
	// per IP, which the concurrency bound alone does not: a refused dial returns
	// at once and the next send starts right away. Default 3; 0 = unlimited.
	MaxSendsPerSecond int `koanf:"max_sends_per_second"`
}

// FileStorageConfig controls where File blobs are persisted. The bytes live
// behind one of the registered backends (local FS, S3); the metadata always
// lives in the `files` table. By default S3 credentials come from the standard
// AWS SDK chain (env, IAM role, shared config); set S3AccessKey/S3SecretKey to
// pin static credentials for self-hosted S3-compatible stores. The multi-word
// keys here are settable via env through applyFileStorageEnv (koanf's env
// loader collapses underscores and can't reach the snake_case koanf tags).
type FileStorageConfig struct {
	Type           string `koanf:"type"`              // "local" (default) or "s3"
	LocalRoot      string `koanf:"local_root"`        // local backend root, e.g. "./data/files"
	S3Bucket       string `koanf:"s3_bucket"`         // S3 backend bucket name
	S3Region       string `koanf:"s3_region"`         // S3 backend region
	S3Prefix       string `koanf:"s3_prefix"`         // optional key prefix
	S3Endpoint     string `koanf:"s3_endpoint"`       // custom endpoint, e.g. https://minio.local:9000
	S3UsePathStyle bool   `koanf:"s3_use_path_style"` // true for MinIO/Garage/Ceph
	S3AccessKey    string `koanf:"s3_access_key"`     // optional static cred (else AWS chain)
	S3SecretKey    string `koanf:"s3_secret_key"`     // optional static cred — never logged
}

// ArchiveConfig turns on the Vortex archive of compacted results (spec
// 2026-11-25-01): before the aggregation job deletes the rows it rolls up, it
// writes them as a Vortex file through the configured file storage
// (filestorage.*), under <orgUID>/archives/<checkUID>/<date>[/<hour>].vortex.
// Off by default: with archive.enabled false nothing is written and compaction
// behaves exactly as before. There is no storage setting of its own: the file
// storage backend is reused as it is. Enabled is a single-word leaf, so koanf's
// env loader reaches it as SP_ARCHIVE_ENABLED.
type ArchiveConfig struct {
	Enabled bool `koanf:"enabled"`
}

// AppConfig contains application-level integration settings: in-app bug
// reports, feature flags computed at startup. Persisted state lives here
// (env / parameters), not in normal user-facing tables.
type AppConfig struct {
	// EnableBugReport is computed (App.GitHub.IssuesToken != "" && App.GitHub.Repo != "").
	// Never read directly from config — call ComputeBugReportEnabled.
	EnableBugReport bool            `koanf:"-"`
	GitHub          AppGitHubConfig `koanf:"github"`
	// StarPrompt enables every "star us on GitHub" nudge: the dashboard
	// sidebar link and one-time prompt, the startup log line and the CLI
	// lines. Single-word leaf so it is reachable as SP_APP_STARPROMPT.
	StarPrompt bool `koanf:"starprompt"`
	// AcquisitionPrompt enables the one-time "How did you hear about
	// SolidPing?" dashboard prompt (issue 1233). Answers are posted by the
	// browser to ContactServiceURL. In SaaS mode every user is asked; on a
	// self-hosted instance only organization admins are. Single-word leaf so
	// it is reachable as SP_APP_ACQUISITIONPROMPT.
	AcquisitionPrompt bool `koanf:"acquisitionprompt"`
	// FeedbackMaxStorageBytes caps the total bytes of live feedback-report
	// screenshots (files.Service, filestorage.GroupTypeReports) an org may
	// have stored at once (spec 2026-09-25-26). The anonymous POST
	// /api/mgmt/report endpoint has no auth and no other cost signal, so this
	// is what bounds how much local/S3 storage a single org's inbox can be
	// made to fill. 0 or negative disables the quota. Snake_case, so it's
	// unreachable by koanf's env loader — see EnvAppFeedbackMaxStorageBytes /
	// applyFeedbackEnv — and also overlaid by the
	// app.feedback_max_storage_bytes system parameter
	// (systemconfig.KeyFeedbackMaxStorageBytes), read at request time by
	// feedback.Service so a DB-set value takes effect without a restart.
	FeedbackMaxStorageBytes int64 `koanf:"feedback_max_storage_bytes"`
	// FeedbackAnonScreenshotsPerHour caps how many screenshots ANONYMOUS bug
	// reports may store per hour across the WHOLE instance (spec 2026-10-29-01).
	// The per-org quota above is spent once per org, and the anonymous caller
	// picks the org, so only an instance-wide budget bounds what they write.
	// Counted through db.BumpGlobalCounter, so it holds across processes.
	// Authenticated members are not counted. 0 or negative disables it.
	FeedbackAnonScreenshotsPerHour int `koanf:"feedback_anon_screenshots_per_hour"`
	// FeedbackRetentionDays is how long feedback-report screenshots are kept:
	// the state-cleanup job purges (row and blob) every reports file older
	// than this (spec 2026-10-29-01). 0 or negative keeps them forever.
	FeedbackRetentionDays int `koanf:"feedback_retention_days"`
}

// AppGitHubConfig holds the GitHub credentials used for in-app feature integrations
// (bug reports today). Token comes from env / system parameters; never from a user-facing API.
type AppGitHubConfig struct {
	IssuesToken string `koanf:"issues_token"` // fine-grained PAT, issues:write only
	Repo        string `koanf:"repo"`         // "owner/name"
}

// DefaultFeedbackMaxStorageBytes is the built-in per-org feedback-file quota
// (spec 2026-09-25-26): 100 MB.
const DefaultFeedbackMaxStorageBytes int64 = 100 * 1024 * 1024

// EnvAppFeedbackMaxStorageBytes is the operator/system-parameter override for
// AppConfig.FeedbackMaxStorageBytes.
const EnvAppFeedbackMaxStorageBytes = "SP_APP_FEEDBACK_MAX_STORAGE_BYTES"

// DefaultFeedbackAnonScreenshotsPerHour is the built-in instance-wide budget of
// anonymous bug-report screenshots per hour: the same as the GitHub issue
// dispatch cap, since a screenshot past that cap would never be filed.
const DefaultFeedbackAnonScreenshotsPerHour = 20

// EnvAppFeedbackAnonScreenshotsPerHour overrides
// AppConfig.FeedbackAnonScreenshotsPerHour.
const EnvAppFeedbackAnonScreenshotsPerHour = "SP_APP_FEEDBACK_ANON_SCREENSHOTS_PER_HOUR"

// DefaultFeedbackRetentionDays is the built-in retention of bug-report
// screenshots.
const DefaultFeedbackRetentionDays = 90

// EnvAppFeedbackRetentionDays overrides AppConfig.FeedbackRetentionDays.
const EnvAppFeedbackRetentionDays = "SP_APP_FEEDBACK_RETENTION_DAYS"

// applyFeedbackEnv binds SP_APP_FEEDBACK_MAX_STORAGE_BYTES,
// SP_APP_FEEDBACK_ANON_SCREENSHOTS_PER_HOUR and SP_APP_FEEDBACK_RETENTION_DAYS.
// feedback_max_storage_bytes is snake_case, so koanf's env loader can never
// reach it (SP_APP_FEEDBACK_MAX_STORAGE_BYTES would land on
// app.feedback.max.storage.bytes, not app.feedback_max_storage_bytes). An
// absent or unparseable variable leaves whatever config.yml /
// config.local.yml (or the built-in default) already set alone.
func applyFeedbackEnv(cfg *AppConfig) {
	applyFeedbackIntEnv(EnvAppFeedbackAnonScreenshotsPerHour, &cfg.FeedbackAnonScreenshotsPerHour)
	applyFeedbackIntEnv(EnvAppFeedbackRetentionDays, &cfg.FeedbackRetentionDays)

	v := os.Getenv(EnvAppFeedbackMaxStorageBytes)
	if v == "" {
		return
	}

	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		cfg.FeedbackMaxStorageBytes = n
	}
}

// applyFeedbackIntEnv sets *dst from the integer environment variable name. An
// absent or unparseable variable leaves *dst alone.
func applyFeedbackIntEnv(name string, dst *int) {
	v := os.Getenv(name)
	if v == "" {
		return
	}

	if n, err := strconv.Atoi(v); err == nil {
		*dst = n
	}
}

// AggregationConfig controls how aggressively raw/hour/day result data is compacted.
// Each value is the number of completed periods of that tier to retain before
// rolling up to the next tier. Minimum 1 (the previous behavior).
//
// These koanf fields are the deprecated legacy fallback: the aggregation job and
// its read-side consumers resolve retention live from the
// performance.aggregation_retention_* system parameters (see
// jobtypes.retentionFromConfig), which is what the server "Aggregation" settings
// tab writes. Keep the defaults here in sync with jobtypes' default constants.
type AggregationConfig struct {
	RetentionRaw  int `koanf:"retention_raw"`  // hours of raw to keep (default 24)
	RetentionHour int `koanf:"retention_hour"` // days of hourly to keep (default 7)
	RetentionDay  int `koanf:"retention_day"`  // months of daily to keep (default 2)
}

// deprecatedAggregationRetentionKeys are the legacy koanf aggregation
// retention keys. Only a config file can set them: the env loader turns
// SP_AGGREGATION_RETENTION_RAW into aggregation.retention.raw, which matches
// no field.
//
//nolint:gochecknoglobals // read-only lookup table
var deprecatedAggregationRetentionKeys = []string{
	"aggregation.retention_raw",
	"aggregation.retention_hour",
	"aggregation.retention_day",
}

// loadConfigFiles merges config.yml, then config.local.yml (gitignored, for
// credentials and dev settings), into koanfInstance when they exist. The
// files are loaded into their own instance first, so what the operator wrote
// can be told apart from the built-in defaults. It returns that file-only
// instance so callers can ask what the operator set.
func loadConfigFiles(koanfInstance *koanf.Koanf) (*koanf.Koanf, error) {
	fileKoanf := koanf.New(".")

	for _, name := range []string{"config.yml", "config.local.yml"} {
		if _, err := os.Stat(name); err != nil {
			continue
		}

		if err := fileKoanf.Load(file.Provider(name), yaml.Parser()); err != nil {
			return nil, fmt.Errorf("loading %s: %w", name, err)
		}
	}

	warnDeprecatedFileKeys(slog.Default(), fileKoanf)

	if err := koanfInstance.Merge(fileKoanf); err != nil {
		return nil, fmt.Errorf("merging config files: %w", err)
	}

	return fileKoanf, nil
}

// argon2CostSetInFile reports whether a config file sets an argon2 cost field.
func argon2CostSetInFile(fileKoanf *koanf.Koanf) bool {
	for _, key := range argon2CostFileKeys {
		if fileKoanf.Exists(key) {
			return true
		}
	}

	return false
}

// warnDeprecatedFileKeys logs one WARN per deprecated key the operator set in
// a config file. fileKoanf holds the config files only, never the built-in
// defaults, so a default value (which every install has) never warns.
func warnDeprecatedFileKeys(logger *slog.Logger, fileKoanf *koanf.Koanf) {
	for _, key := range deprecatedAggregationRetentionKeys {
		if !fileKoanf.Exists(key) {
			continue
		}

		logger.Warn("Using deprecated koanf aggregation retention; set the performance.* parameter instead",
			"key", key, "value", fileKoanf.Get(key))
	}
}

// DemoConfig configures the shared public live demo (spec 2026-09-06-02): a
// real organization and a real user on this very server, reached through the
// ordinary login with a PUBLISHED password.
//
// Off by default, and that is the important half. A self-hosted install must
// never wake up one morning with a world-readable account on it because it
// pulled a new image; turning the demo on is an explicit operator decision.
// The one exception is SP_RUN_MODE=test, which forces it on so the E2E suite
// can exercise the whole flow (see Load).
//
// Every key here is multi-word, and koanf's SP_* env loader collapses
// underscores to dots — SP_DEMO_ORG_SLUG would bind demo.org.slug, not
// demo.org_slug — so they are read by applyDemoEnv rather than automatically.
type DemoConfig struct {
	// Enabled turns the demo org, user, catalog and cleanup job on.
	// SP_DEMO_ENABLED.
	Enabled bool `koanf:"enabled"`
	// OrgSlug is the demo organization's slug. SP_DEMO_ORG_SLUG.
	OrgSlug string `koanf:"org_slug"`
	// Email is the demo user's address. SP_DEMO_EMAIL.
	Email string `koanf:"email"`
	// Password is the demo user's password. It is PUBLIC by design — it is
	// served on /api/v1/config and printed on the login page — so it is not a
	// secret and must never be treated as one. SP_DEMO_PASSWORD.
	Password string `koanf:"password"`
	// CheckTTL is how long a visitor-created check survives before the cleanup
	// job removes it. SP_DEMO_CHECK_TTL.
	CheckTTL time.Duration `koanf:"check_ttl"`
	// CleanupInterval is how often the cleanup job runs. SP_DEMO_CLEANUP_INTERVAL.
	CleanupInterval time.Duration `koanf:"cleanup_interval"`
}

// ResolvedOrgSlug returns the configured demo org slug, or the default.
func (c DemoConfig) ResolvedOrgSlug() string {
	if c.OrgSlug != "" {
		return c.OrgSlug
	}

	return DefaultDemoOrgSlug
}

// ResolvedEmail returns the configured demo email, or the default.
func (c DemoConfig) ResolvedEmail() string {
	if c.Email != "" {
		return c.Email
	}

	return DefaultDemoEmail
}

// ResolvedPassword returns the configured demo password, or the default.
func (c DemoConfig) ResolvedPassword() string {
	if c.Password != "" {
		return c.Password
	}

	return DefaultDemoPassword
}

// ResolvedCheckTTL returns the configured check TTL, or the default. A
// non-positive value is treated as unset rather than as "delete immediately":
// a zero TTL would wipe every visitor's check the instant it was created,
// which is a footgun, not a feature.
func (c DemoConfig) ResolvedCheckTTL() time.Duration {
	if c.CheckTTL > 0 {
		return c.CheckTTL
	}

	return DefaultDemoCheckTTL
}

// ResolvedCleanupInterval returns the configured cleanup interval, or the
// default. Same non-positive handling as ResolvedCheckTTL.
func (c DemoConfig) ResolvedCleanupInterval() time.Duration {
	if c.CleanupInterval > 0 {
		return c.CleanupInterval
	}

	return DefaultDemoCleanupInterval
}

// AuditConfig tunes the security/configuration audit trail (spec 2026-08-21-09).
//
// BOTH KEYS ARE SNAKE_CASE AND THEREFORE UNREACHABLE BY koanf's ENV LOADER —
// SP_AUDIT_CAPTURE_IP would land on audit.capture.ip, not capture_ip. They are
// bound by hand in applyAuditEnv, the same quirk as rate_limiting /
// shutdown_timeout, and listed in manualReaderEnvVars so the startup env check
// does not flag them as typos. See project_koanf_env_quirk.
type AuditConfig struct {
	// CaptureIP controls whether events.source_ip is populated. Default true.
	// A GDPR-sensitive self-hoster sets it false and every audit row is
	// written with a NULL source_ip — the rest of the trail is unaffected.
	// SP_AUDIT_CAPTURE_IP.
	CaptureIP bool `koanf:"capture_ip"`
	// RetentionDays is how long audit events are kept before the events_cleanup
	// job removes them. Default 365 — long enough for the annual review an
	// ISO/SOC2 auditor asks for. 0 or negative means "keep forever" and
	// disables the sweep entirely. SP_AUDIT_RETENTION_DAYS.
	//
	// Resolved at job-run time: env → global DB parameter (audit.retention_days)
	// → this koanf value → default. 0 or negative means "keep forever" at every
	// tier; only an absent or unparseable value falls through. Load defaults
	// this field to 365, so a 0 here is always deliberate.
	RetentionDays int `koanf:"retention_days"`
	// RetentionMaxDays is the highest audit retention an organization owner may
	// set for their organization (spec 2026-12-16-32). Default 1095 (3 years).
	// A value below the server window reads as equal to it: nothing can be
	// raised. SP_AUDIT_RETENTION_MAX_DAYS.
	//
	// Resolved at read time like RetentionDays: env → global DB parameter
	// (audit.retention_max_days) → this koanf value → default.
	RetentionMaxDays int `koanf:"retention_max_days"`
	// FailedLoginFoldWindowMinutes is how long repeated failed logins from the
	// same (org, email, IP) fold into a single event. Default 10.
	FailedLoginFoldWindowMinutes int `koanf:"failed_login_fold_window_minutes"`
	// FailedLoginMaxPerOrgPerHour caps newly created auth.login_failed events
	// per org per hour, so a credential-stuffing run cannot flood the trail it
	// is supposed to appear in. Default 60.
	FailedLoginMaxPerOrgPerHour int `koanf:"failed_login_max_per_org_per_hour"`
	// Syslog is the server-wide syslog audit stream (spec 2026-12-16-07 §3).
	Syslog AuditSyslogConfig `koanf:"syslog"`
}

// AuditSyslogConfig is the server-wide syslog audit stream: every
// organization's audit events to one operator collector. Setting Host turns
// it on. The multi-word keys are bound by hand in applyAuditEnv.
type AuditSyslogConfig struct {
	// Host is the receiver. SP_AUDIT_SYSLOG_HOST.
	Host string `koanf:"host"`
	// Port defaults to 6514 with TLS, 514 without. A string so an invalid
	// value is refused with the variable named. SP_AUDIT_SYSLOG_PORT.
	Port string `koanf:"port"`
	// Transport is tls (default) or tcp. SP_AUDIT_SYSLOG_TRANSPORT.
	Transport string `koanf:"transport"`
	// CAFile is a PEM file of the CA certificates; empty uses the system
	// roots. SP_AUDIT_SYSLOG_CA_FILE.
	CAFile string `koanf:"ca_file"`
	// ClientCertFile / ClientKeyFile are PEM files for mutual TLS.
	// SP_AUDIT_SYSLOG_CLIENT_CERT_FILE, SP_AUDIT_SYSLOG_CLIENT_KEY_FILE.
	ClientCertFile string `koanf:"client_cert_file"`
	ClientKeyFile  string `koanf:"client_key_file"`
	// ServerName is the name verified in the receiver's certificate; empty
	// is the host. SP_AUDIT_SYSLOG_SERVER_NAME.
	ServerName string `koanf:"server_name"`
	// Framing is octet-counting (default) or newline. SP_AUDIT_SYSLOG_FRAMING.
	Framing string `koanf:"framing"`
	// Facility defaults to logaudit. SP_AUDIT_SYSLOG_FACILITY.
	Facility string `koanf:"facility"`
	// AppName defaults to solidping. SP_AUDIT_SYSLOG_APP_NAME.
	AppName string `koanf:"app_name"`
	// Hostname defaults to the host of server.base_url.
	// SP_AUDIT_SYSLOG_HOSTNAME.
	Hostname string `koanf:"hostname"`
	// Categories is the comma-separated list of streamed event categories;
	// empty means the default set. SP_AUDIT_SYSLOG_CATEGORIES.
	Categories string `koanf:"categories"`
}

// AuthConfig contains authentication configuration.
type AuthConfig struct {
	// JWTSecret is the deprecated SP_AUTH_JWT_SECRET. Since the key ring (spec
	// 2026-12-20-02) it is only imported once, as a retired key that verifies
	// the sessions and links issued before the ring; nothing signs with it.
	// Code outside the ring never reads it (see KeySource).
	JWTSecret string `koanf:"jwt_secret"`
	// SigningKeyRotationInterval is how often the signing key is replaced; 0 turns the
	// automatic rotation off. SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL.
	SigningKeyRotationInterval time.Duration `koanf:"signing_key_rotation_interval"`
	// Keys is the session signing key ring, installed by the server at
	// startup. Nil in tools and tests: KeySource then falls back to JWTSecret.
	Keys signingkeys.Source `koanf:"-"`
	// LinkKeys is the ring of the keys that sign the links sent in mails and
	// messages, installed by the server at startup. Nil in tools and tests:
	// LinkKeySource then falls back to JWTSecret.
	LinkKeys                 signingkeys.Source `koanf:"-"`
	AccessTokenExpiry        time.Duration      `koanf:"access_token_expiry"`
	RefreshTokenExpiry       time.Duration      `koanf:"refresh_token_expiry"`
	RegistrationEmailPattern string             `koanf:"registration_email_pattern"`
	// RegistrationMaxPendingPerIP caps the sign-ups one client IP may have
	// waiting for email confirmation, counting those submitted in the last 24
	// hours. While it is on, the IP may also sign up at most once a minute.
	// Past either, POST /auth/register answers 429. 0 turns both off. Default
	// DefaultRegistrationMaxPendingPerIP: 10 in SaaS mode, 0 otherwise and in
	// test run mode. Env: SP_AUTH_REGISTRATION_MAX_PENDING_PER_IP
	// (resolveRegistrationLimit), also the
	// systemconfig.KeyRegistrationMaxPendingPerIP system parameter.
	RegistrationMaxPendingPerIP int `koanf:"registration_max_pending_per_ip"`
	// SessionMaxDuration is a hard absolute cap on session lifetime,
	// measured from login — unlike RefreshTokenExpiry (a sliding *idle*
	// window), this bounds total session length even under continuous
	// activity. Zero (the default) means unlimited: today's behavior, only
	// the sliding window applies. Overlaid from the
	// systemconfig.KeySessionMaxDuration system parameter at startup; an
	// org-scoped override of the same parameter key takes precedence over
	// this value (see handlers/auth.Service.resolveSessionMaxDuration).
	SessionMaxDuration time.Duration  `koanf:"session_max_duration"`
	WebAuthn           WebAuthnConfig `koanf:"webauthn"`
	Password           PasswordConfig `koanf:"password"`
	// ImpersonationEnabled is the kill switch for super-admin impersonation
	// (spec 2026-09-29-03). Default true; when false,
	// POST /api/v1/system/users/:uid/impersonate answers 404. snake_case, so
	// SP_AUTH_IMPERSONATION_ENABLED is bound by hand in applyAuthEnv.
	ImpersonationEnabled bool `koanf:"impersonation_enabled"`
	// AppRedirectURIs adds redirect URIs to the first-party app clients of the
	// device flow's redirect mode (spec 2026-12-18-01), as
	// "clientId=https://...", for instance the callback of an unpacked
	// development build of the browser extension. Env:
	// SP_AUTH_APP_REDIRECT_URIS (comma separated), bound in applyAuthEnv.
	AppRedirectURIs []string `koanf:"app_redirect_uris"`
	// LocalLoginEnabled is the switch for local password login (spec
	// 2026-11-21-02): POST /auth/login (password and LDAP), registration and
	// password reset. Default true. False is honored only while an SSO
	// provider is available (Config.SSOProviders), otherwise local login stays
	// on and a warning is logged at boot: fail open, so an instance can never
	// lock everyone out. Resolved per request by
	// systemconfig.ResolveLocalLogin, so a DB toggle needs no restart. Env:
	// SP_LOCAL_LOGIN_ENABLED, the systemconfig.KeyLocalLoginEnabled parameter.
	LocalLoginEnabled bool `koanf:"local_login_enabled"`
	// AdminEmail is the email of the super admin seeded on the first start of
	// an empty database (spec 2026-09-30-08). Empty means defaults.Email
	// (admin@solidping.io). It is read only when no organization exists yet.
	// Env: SP_ADMIN_EMAIL (or SP_AUTH_ADMIN_EMAIL), bound in applyAuthEnv.
	AdminEmail string `koanf:"admin_email"`
	// AdminPassword is the first password of the seeded super admin (spec
	// 2026-11-19-01). Empty means a random password printed once at seed time
	// (defaults.Password in the test and demo run modes). The account still
	// carries must_change_password. While it does, a boot with this set
	// re-hashes that one account's password to it: the recovery path when the
	// first-boot log line was lost. Never read once the password was rotated.
	// Env: SP_ADMIN_PASSWORD (or SP_AUTH_ADMIN_PASSWORD), bound in applyAuthEnv.
	AdminPassword string `koanf:"admin_password"`
	// AutoPersonalOrg creates a personal organization for a user who signs in
	// belonging to none, instead of sending them to /no-org (spec
	// 2026-10-30-04). TRI-STATE: nil means the deployment-mode default (on
	// for saas, off for self-hosted). Resolve through
	// Config.AutoPersonalOrgEnabled, never this field. snake_case, so
	// SP_AUTH_AUTO_PERSONAL_ORG is bound by hand in applyAuthEnv.
	AutoPersonalOrg *bool `koanf:"auto_personal_org"`
	// RequireTwoFactor makes a second factor (TOTP or a passkey) mandatory in
	// every organization of the instance (spec 2026-12-13-10), as if each had
	// its auth.require_two_factor parameter on, and no org setting can turn
	// it off. Default false. snake_case, so SP_AUTH_REQUIRE_TWO_FACTOR is
	// bound by hand in applyAuthEnv.
	RequireTwoFactor bool `koanf:"require_two_factor"`
}

// EnvLocalLoginEnabled is the env override of auth.local_login_enabled.
const EnvLocalLoginEnabled = "SP_LOCAL_LOGIN_ENABLED"

// EnvAuthAutoPersonalOrg is the env override of auth.auto_personal_org.
const EnvAuthAutoPersonalOrg = "SP_AUTH_AUTO_PERSONAL_ORG"

// EnvAuthRequireTwoFactor is the env var of auth.require_two_factor (spec
// 2026-12-13-10): the server-wide switch that makes two-factor
// authentication mandatory in every organization.
const EnvAuthRequireTwoFactor = "SP_AUTH_REQUIRE_TWO_FACTOR"

// AutoPersonalOrgEnabled reports whether a user who signs in with no
// organization gets a personal one created for them: the explicit
// auth.auto_personal_org setting when set, else true on SaaS and false on
// self-hosted.
func (c *Config) AutoPersonalOrgEnabled() bool {
	if c.Auth.AutoPersonalOrg != nil {
		return *c.Auth.AutoPersonalOrg
	}

	return c.Deployment.Mode == DeploymentModeSaaS
}

// PasswordConfig selects the password-hashing algorithm and its cost
// parameters. Defaults reproduce the historical argon2id profile exactly, so
// upgrading the binary changes nothing until an operator reconfigures it. On a
// successful login, a stored hash whose algorithm or cost no longer matches this
// policy is transparently re-hashed (see internal/utils/passwords).
type PasswordConfig struct {
	Algorithm string       `koanf:"algorithm"` // "argon2id" (default) | "bcrypt"
	Argon2    Argon2Params `koanf:"argon2"`
	Bcrypt    BcryptParams `koanf:"bcrypt"`
	// RehashOnLogin gates the lazy login-time rehash. When true (default), a
	// stored hash that no longer matches the active policy is transparently
	// re-minted on the user's next successful password login. When false, only
	// new passwords (new users, password changes/resets) use the new profile;
	// existing hashes are left untouched.
	RehashOnLogin bool `koanf:"rehash_on_login"`
	// Argon2Explicit records that the operator chose at least one argon2 cost
	// field (memory, time or threads) in a config file, an
	// SP_AUTH_PASSWORD_ARGON2_* variable or a DB-stored auth.password.argon2.*
	// parameter. An explicit choice is never replaced by the small-host
	// profile (spec 2026-10-12-07). Never read from koanf: Load and the
	// systemconfig overlay set it.
	Argon2Explicit bool `koanf:"-"`
}

// Argon2Params are the argon2id cost parameters (memory in KiB).
type Argon2Params struct {
	Memory     uint32 `koanf:"memory"`      // KiB, default 65536 (64 MiB)
	Time       uint32 `koanf:"time"`        // default 3
	Threads    uint8  `koanf:"threads"`     // default 4
	KeyLength  uint32 `koanf:"key_length"`  // default 32
	SaltLength uint32 `koanf:"salt_length"` // default 16
	// AutoProfile (default true) lets a single-process deployment on a small
	// host (2 GiB or less) hash with the OWASP minimum profile m=19456 t=2 p=1
	// instead of 64 MiB, unless the cost fields are set explicitly.
	// Env: SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE.
	AutoProfile bool `koanf:"auto_profile"`
}

// argon2CostFileKeys are the config-file keys that make the argon2 cost explicit.
//
//nolint:gochecknoglobals // immutable key list
var argon2CostFileKeys = []string{
	"auth.password.argon2.memory",
	"auth.password.argon2.time",
	"auth.password.argon2.threads",
}

// argon2CostEnvVars are the env variables that make the argon2 cost explicit.
//
//nolint:gochecknoglobals // immutable key list
var argon2CostEnvVars = []string{
	"SP_AUTH_PASSWORD_ARGON2_MEMORY",
	"SP_AUTH_PASSWORD_ARGON2_TIME",
	"SP_AUTH_PASSWORD_ARGON2_THREADS",
}

// BcryptParams are the bcrypt cost parameters.
type BcryptParams struct {
	Cost int `koanf:"cost"` // default 12 (bcrypt range 4–31; validated >= 10)
}

// WebAuthnConfig configures the passkey / WebAuthn relying party. RPID
// must match the host the dashboard runs on (no scheme, no port). Origins
// are full origin strings (https://app.example.com). When RPID is empty
// it is derived from ServerConfig.BaseURL at startup; if the resolved
// scheme is not https (and host is not localhost) passkeys are disabled.
type WebAuthnConfig struct {
	Enabled       bool     `koanf:"enabled"`
	RPID          string   `koanf:"rp_id"`
	RPDisplayName string   `koanf:"rp_display_name"`
	Origins       []string `koanf:"origins"`
}

// SlackConfig contains Slack integration configuration.
type SlackConfig struct {
	Enabled          bool   `koanf:"enabled"`
	AppID            string `koanf:"app_id"`
	ClientID         string `koanf:"client_id"`
	ClientSecret     string `koanf:"client_secret"`
	SigningSecret    string `koanf:"signing_secret"`
	OAuthCallbackURL string `koanf:"oauth_callback_url"` // OAuth callback URL for user authentication
	// SocketModeEnabled toggles Slack Socket Mode (outgoing WebSocket) in
	// place of HTTPS webhook delivery. Mutually exclusive at the Slack App
	// configuration level — Slack delivers to exactly one transport.
	SocketModeEnabled bool   `koanf:"socket_mode_enabled"`
	AppToken          string `koanf:"app_token"` // xapp-... App-Level Token used for Socket Mode connection
}

// MSTeamsConfig contains the Microsoft Teams **bot** (Azure Bot / Bot
// Framework) integration configuration — the two-way `msteams-bot` connection
// type. It has nothing to do with the one-way `msteams` Workflow webhook,
// which needs no instance-level credential at all.
//
// Mirrors SlackConfig. Default Enabled:false — unlike Slack Socket Mode, Bot
// Framework has no outbound-dialing transport, so Microsoft must be able to
// reach this instance's messaging endpoint over public HTTPS. A self-hosted
// instance behind a firewall cannot use the bot, which is why it stays off
// until an operator explicitly turns it on.
//
// SaaS: one multi-tenant Entra app owned by SolidPing; TenantID stays empty so
// any installing tenant is accepted and the per-org connection is keyed by the
// tenant id captured at install. Self-hosted single-tenant: set TenantID to
// pin the allow-list to the operator's own tenant.
type MSTeamsConfig struct {
	Enabled   bool   `koanf:"enabled"`
	AppID     string `koanf:"app_id"`
	AppSecret string `koanf:"app_secret"`
	TenantID  string `koanf:"tenant_id"`
}

// WhatsApp defaults. Exported so the client package and tests share one source
// of truth for the pinned Graph API version and the template names.
const (
	// DefaultWhatsAppAPIVersion pins the Graph API version. Pinned rather than
	// floating so a Meta version rollout can never silently change payload
	// semantics under a running deployment; operators bump it deliberately via
	// SP_WHATSAPP_API_VERSION once they have re-tested.
	DefaultWhatsAppAPIVersion = "v23.0"
	// DefaultWhatsAppAlertTemplate is the Meta-approved *utility* template used
	// for incident alerts. One template covers down/escalate/resolve because the
	// new state is a body variable.
	DefaultWhatsAppAlertTemplate = "solidping_alert"
	// DefaultWhatsAppVerifyTemplate is the Meta-approved *authentication*
	// template used for the contact verification code.
	DefaultWhatsAppVerifyTemplate = "solidping_verify"
	// DefaultWhatsAppTemplateLanguage is the template language/locale code.
	DefaultWhatsAppTemplateLanguage = "en"
)

// WhatsAppConfig contains the instance-level WhatsApp Business Cloud API
// credentials. Mirrors SlackConfig: one deployment-wide identity, no per-org
// bring-your-own WABA in v1. SaaS supplies SP_WHATSAPP_* in its deployment env;
// a self-hoster does exactly the same with their own Meta app and WABA — no
// code path differs between the two.
//
// Default Enabled:false. AccessToken and AppSecret are SECRETS: env/SSM only,
// never logged, never returned by any API, never sent to a browser.
type WhatsAppConfig struct {
	// Enabled is the kill switch (SP_WHATSAPP_ENABLED). It only ever turns the
	// feature off — credentials are still required to turn it on (see Active).
	Enabled bool `koanf:"enabled"`
	// AccessToken is the permanent system-user token carrying the
	// whatsapp_business_messaging permission. SECRET.
	AccessToken string `koanf:"access_token"`
	// PhoneNumberID is the WABA phone-number id messages are sent from (the
	// numeric id, not the phone number itself).
	PhoneNumberID string `koanf:"phone_number_id"`
	// WABAID is the WhatsApp Business Account id. Not needed to send; kept for
	// operator diagnostics and future template-management calls.
	WABAID string `koanf:"waba_id"`
	// AppSecret signs inbound webhooks (X-Hub-Signature-256). SECRET.
	AppSecret string `koanf:"app_secret"`
	// WebhookVerifyToken is the shared string Meta echoes during the GET
	// webhook handshake. SECRET-ish: it is an authenticator, never logged.
	WebhookVerifyToken string `koanf:"webhook_verify_token"`
	// APIVersion is the pinned Graph API version segment (e.g. "v23.0").
	APIVersion string `koanf:"api_version"`
	// AlertTemplate / VerifyTemplate are the approved template names.
	AlertTemplate  string `koanf:"alert_template"`
	VerifyTemplate string `koanf:"verify_template"`
	// TemplateLanguage is the template language code both templates use.
	TemplateLanguage string `koanf:"template_language"`
	// BaseURL overrides the Graph API base (SP_WHATSAPP_BASE_URL). Empty means
	// the real graph.facebook.com. Exists so an operator can front Meta with an
	// egress proxy, and so test mode / E2E can point the whole feature at a
	// fake Graph API without any code path differing.
	BaseURL string `koanf:"base_url"`
}

// Active reports whether WhatsApp can actually send. This is THE enablement
// rule, applied identically by the sender, the escalation dispatcher, the
// verification flow and the public config endpoint: the kill switch must be on
// AND the two credentials a send cannot work without must be present. Anything
// else is off — in particular Enabled=true with no token.
func (c *WhatsAppConfig) Active() bool {
	return c.Enabled &&
		strings.TrimSpace(c.AccessToken) != "" &&
		strings.TrimSpace(c.PhoneNumberID) != ""
}

// ResolvedAPIVersion returns the configured Graph API version or the default.
func (c *WhatsAppConfig) ResolvedAPIVersion() string {
	if v := strings.TrimSpace(c.APIVersion); v != "" {
		return v
	}

	return DefaultWhatsAppAPIVersion
}

// ResolvedAlertTemplate returns the configured alert template name or the default.
func (c *WhatsAppConfig) ResolvedAlertTemplate() string {
	if v := strings.TrimSpace(c.AlertTemplate); v != "" {
		return v
	}

	return DefaultWhatsAppAlertTemplate
}

// ResolvedVerifyTemplate returns the configured verify template name or the default.
func (c *WhatsAppConfig) ResolvedVerifyTemplate() string {
	if v := strings.TrimSpace(c.VerifyTemplate); v != "" {
		return v
	}

	return DefaultWhatsAppVerifyTemplate
}

// ResolvedTemplateLanguage returns the configured template language or the default.
func (c *WhatsAppConfig) ResolvedTemplateLanguage() string {
	if v := strings.TrimSpace(c.TemplateLanguage); v != "" {
		return v
	}

	return DefaultWhatsAppTemplateLanguage
}

// DefaultTelegramBaseURL is the real Bot API base. Exported so the client
// package and its tests share one source of truth.
const DefaultTelegramBaseURL = "https://api.telegram.org"

// TelegramConfig contains the instance-level Telegram Bot API credentials.
// Mirrors WhatsAppConfig: one deployment-wide bot identity, no per-org
// bring-your-own bot in v1. A SaaS deployment supplies SP_TELEGRAM_* in its
// deployment env; a self-hoster does exactly the same with their own @BotFather
// bot — no code path differs between the two.
//
// A Telegram bot can hold only ONE webhook URL, so dev and prod each need their
// own bot and their own token. That is a platform constraint, not a convention.
//
// Default Enabled:false. BotToken and WebhookSecret are SECRETS: env/SSM only,
// never logged, never returned by any API, never sent to a browser.
type TelegramConfig struct {
	// Enabled is the TRI-STATE kill switch (SP_TELEGRAM_ENABLED):
	//
	//	nil   → auto: on iff a bot token is present
	//	false → off, whatever else is configured
	//	true  → explicitly on (still needs a token to do anything)
	//
	// A pointer because a bare bool cannot express "unset", and "unset" is
	// exactly what makes the bot token alone sufficient: supplying a token IS
	// the intent to enable, so demanding a second variable to confirm it was
	// pure ceremony. See IsEnabled.
	Enabled *bool `koanf:"enabled"`
	// BotToken is the @BotFather token (`123456789:AA…`). SECRET.
	BotToken string `koanf:"bot_token"`
	// BotUsername is the bot's @username without the leading '@' (e.g.
	// "solidping_bot"). Public by nature: the browser needs it to build the
	// t.me deep link, so it is part of the enablement rule rather than optional.
	BotUsername string `koanf:"bot_username"`
	// WebhookSecret is the shared string Telegram echoes in the
	// X-Telegram-Bot-Api-Secret-Token header. It is the ONLY authenticity gate
	// on the inbound webhook (Telegram does not sign payloads), so it must be
	// high-entropy (≥32 bytes). SECRET.
	WebhookSecret string `koanf:"webhook_secret"`
	// BaseURL overrides the Bot API base (SP_TELEGRAM_BASE_URL). Empty means the
	// real api.telegram.org. Exists so an operator can front Telegram with an
	// egress proxy, and so tests / test mode can point the whole feature at an
	// httptest fake without any code path differing.
	BaseURL string `koanf:"base_url"`
	// LoginEnabled turns on "Sign in with Telegram" (SP_TELEGRAM_LOGIN_ENABLED).
	// Default false: Telegram's login only answers for the domain the bot was
	// given with @BotFather /setdomain, which the operator sets by hand, so the
	// button must not appear before that is done. See LoginActive.
	LoginEnabled bool `koanf:"login_enabled"`
}

// BoolPtr returns a pointer to b, for the tri-state config switches where a
// nil pointer means "unset / auto" rather than false.
func BoolPtr(b bool) *bool {
	return &b
}

// IsEnabled collapses the tri-state switch to the effective on/off state:
// an explicit value wins, and unset means "on iff a bot token is present".
func (c *TelegramConfig) IsEnabled() bool {
	if c.Enabled != nil {
		return *c.Enabled
	}

	return strings.TrimSpace(c.BotToken) != ""
}

// Configured reports whether the instance holds a usable bot identity — i.e.
// whether it can talk to the Bot API at all. The token IS the identity, so it
// is the only irreducible input.
//
// This is the gate for everything that does not need a connect link: the
// inbound webhook route, escalation dispatch, boot-time bootstrap and the
// client constructor. In particular the WEBHOOK ROUTE MUST NOT depend on the
// username: on a first boot holding only a token the username is not known yet,
// and a route that was never registered cannot be fixed by any later GetMe
// without a restart. Registering it early is harmless — the handler rejects
// everything failing the secret check, so the endpoint is 403-only until the
// rest is resolved.
func (c *TelegramConfig) Configured() bool {
	return c.IsEnabled() && strings.TrimSpace(c.BotToken) != ""
}

// Active reports whether a user can actually CONNECT a chat, which additionally
// requires the bot's @username to build the t.me deep link.
//
// Deliberately narrower than Configured: this gates the connect surface only —
// the public config flag and the connect-link endpoint. Conflating the two is
// what used to make SP_TELEGRAM_BOT_USERNAME mandatory even for sending.
func (c *TelegramConfig) Active() bool {
	return c.Configured() && strings.TrimSpace(c.BotUsername) != ""
}

// LoginActive reports whether "Sign in with Telegram" is offered: the bot is
// configured, the operator opted in with SP_TELEGRAM_LOGIN_ENABLED, and the
// token carries the numeric bot id the Telegram login page needs.
func (c *TelegramConfig) LoginActive() bool {
	return c.LoginEnabled && c.Configured() && c.BotID() != ""
}

// BotID returns the numeric bot id, which is the part of the @BotFather token
// before the colon (`123456789:AA…` → "123456789"). Empty when the token does
// not have that shape. The id is public (Telegram's login URL carries it); the
// rest of the token is the secret.
func (c *TelegramConfig) BotID() string {
	token := strings.TrimSpace(c.BotToken)

	idx := strings.IndexByte(token, ':')
	if idx <= 0 {
		return ""
	}

	id := token[:idx]
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return ""
	}

	return id
}

// ResolvedBaseURL returns the configured Bot API base or the default.
func (c *TelegramConfig) ResolvedBaseURL() string {
	if v := strings.TrimSpace(c.BaseURL); v != "" {
		return strings.TrimRight(v, "/")
	}

	return DefaultTelegramBaseURL
}

// ResolvedBotUsername returns the bot username without a leading '@', which is
// what a t.me/<username> deep link needs. Operators paste it both ways.
func (c *TelegramConfig) ResolvedBotUsername() string {
	return strings.TrimPrefix(strings.TrimSpace(c.BotUsername), "@")
}

// JobWorkerConfig contains job worker configuration.
type JobWorkerConfig struct {
	FetchMaxAhead time.Duration `koanf:"fetch_max_ahead"` // Max time ahead to look for jobs
	Nb            int           `koanf:"nb"`              // Max concurrent goroutines
}

// JobsConfig controls the background-job stuck-job reaper. The reaper recovers
// jobs left in 'running' by a dead/redeployed worker by riding the existing
// retry chain (retried + backoff clone) until maxRetryCount, then 'failed'.
type JobsConfig struct {
	// StuckTimeout is how long a job may stay in 'running' without its
	// updated_at moving before the reaper treats it as orphaned. Must be
	// generously larger than the slowest legitimate job (no lease yet, so the
	// reaper cannot tell a dead worker from a slow one — see spec §3).
	StuckTimeout time.Duration `koanf:"stuck_timeout"`

	// ReaperInterval is how often the stuck-job reaper wakes up.
	ReaperInterval time.Duration `koanf:"reaper_interval"`

	// AuditStreamSweepInterval is how often due audit streams are looked for
	// (SP_JOBS_AUDIT_STREAM_SWEEP_INTERVAL). Zero means the 30 s default; the
	// E2E side-car sets it to a couple of seconds.
	AuditStreamSweepInterval time.Duration `koanf:"audit_stream_sweep_interval"`
}

// CheckWorkerConfig contains check runner configuration.
type CheckWorkerConfig struct {
	FetchMaxAhead time.Duration `koanf:"fetch_max_ahead"` // Max time ahead to look for jobs
	Nb            int           `koanf:"nb"`              // Max concurrent goroutines
	Region        string        `koanf:"region"`          // Worker region (e.g., "us-east-1", "eu-west-1")
}

// RateLimitConfig controls the per-IP HTTP rate and concurrency limiters.
type RateLimitConfig struct {
	// RequestsPerMinute is the token-bucket refill rate per IP per minute.
	// 0 disables the rate limiter entirely.
	RequestsPerMinute int `koanf:"requests_per_minute"`

	// Burst is the maximum instantaneous burst above the sustained rate.
	// Defaults to RequestsPerMinute / 5 (one-fifth of a minute's allowance).
	Burst int `koanf:"burst"`

	// MaxConcurrent is the maximum number of in-flight requests per IP.
	// 0 disables the concurrency limiter entirely.
	MaxConcurrent int `koanf:"max_concurrent"`

	// TrustedProxies is the number of trusted reverse-proxy hops.
	// 0 means use RemoteAddr directly (safe default for direct deployments).
	// Set to 1 if behind a single nginx/ingress that sets X-Forwarded-For.
	TrustedProxies int `koanf:"trusted_proxies"`

	// TokenBucketsPerIP caps how many distinct bearer-token buckets a single
	// client IP may hold live at once. Authenticated requests are keyed by a
	// hash of their (unverified) bearer token so users behind a shared
	// NAT/VPN egress each get their own bucket; the cap keeps "mint a fresh
	// token, get a fresh bucket" bounded to at most this multiple of the
	// per-IP allowance. 0 disables token keying (all requests keyed by IP).
	TokenBucketsPerIP int `koanf:"token_buckets_per_ip"`

	// RateQueue is the per-IP waiting-room size for requests that lost the
	// fast-path token race. Up to this many requests may wait for the next
	// token refill before being rejected with 429. 0 disables the slow lane
	// (legacy behavior: 429 the moment the bucket is empty).
	RateQueue int `koanf:"rate_queue"`

	// ConcurrencyQueue is the per-IP waiting-room size for requests that
	// did not acquire a concurrency slot. Up to this many requests may wait
	// for an active slot to free before being rejected with 429. 0 disables
	// the waiting room.
	ConcurrencyQueue int `koanf:"concurrency_queue"`

	// MaxQueueWait is the hard ceiling on how long a request may sit in
	// either queue before being rejected with 429. 0 disables the ceiling
	// (only client cancellation ends the wait).
	MaxQueueWait time.Duration `koanf:"max_queue_wait"`
}

// DefaultRateLimitConfig returns the built-in per-client HTTP limit defaults.
//
// Sizing is anchored to real dash0 traffic, not abuse math: on an org with
// live checks, the checks page holds one query per check-group panel and
// refetches all of them on every realtime-hint tick (min 3s apart, see
// dash0's LIVE_INVALIDATE_MIN_INTERVAL_MS), so one tab sustains ~20
// requests/min per panel — ~500 req/min for a 25-group org — and a cold
// page load fires every panel query in parallel. The previous defaults
// (300/min, burst 60, 10-deep queues) put a single busy tab at ~65% of the
// whole budget, so a reload or second tab produced a steady trickle of
// 429s. These limits are a guard against runaway clients and cheap floods,
// not a fairness quota; they must sit well above any traffic the dashboard
// itself can generate.
func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		// ~3 busy tabs on a 25-group org (3 × 26 panels × 20/min ≈ 1560).
		RequestsPerMinute: 1800,
		// Several heavy cold loads back-to-back (RequestsPerMinute / 5).
		Burst:             360,
		MaxConcurrent:     20,
		TrustedProxies:    0,
		TokenBucketsPerIP: 50,
		// At the 30/s refill rate a full rate queue drains in 2s, so brief
		// overshoot degrades into a short delay instead of a 429.
		RateQueue: 60,
		// One cold load fires every panel query at once (browsers multiplex
		// ~100 streams over a single HTTP/2 connection), so the waiting room
		// must hold a full page load's overflow beyond MaxConcurrent.
		ConcurrencyQueue: 40,
		MaxQueueWait:     30 * time.Second,
	}
}

// ServerConfig contains HTTP server configuration.
type ServerConfig struct {
	Listen          string            `koanf:"listen"`
	BaseURL         string            `koanf:"base_url"`     // Public URL where SolidPing is accessible
	JobWorker       JobWorkerConfig   `koanf:"job_worker"`   // TODO: Move it to Config
	CheckWorker     CheckWorkerConfig `koanf:"check_worker"` // TODO: Move it to Config
	ShutdownTimeout time.Duration     `koanf:"shutdown_timeout"`
	// MaxRequestDuration is the total per-request budget covering rate-limit
	// queue wait, concurrency-queue wait, and handler execution. 0 disables
	// the timeout. Exceeded requests get a 504 REQUEST_TIMEOUT response.
	MaxRequestDuration time.Duration   `koanf:"max_request_duration"`
	RateLimiting       RateLimitConfig `koanf:"rate_limiting"` // Per-IP HTTP rate and concurrency limits
	// Compression gzips every response the server emits (JSON, HTML, CSS, JS,
	// SVG, XML/Atom/RSS, YAML) above a small minimum size, at the outermost
	// handler — see compressionWrapper in internal/app. Default true: there is
	// no correctness reason to disable it, only an operator preference to
	// spend the CPU at a reverse proxy instead. SP_SERVER_COMPRESSION.
	Compression bool           `koanf:"compression"`
	Redirects   []RedirectRule `koanf:"-"` // Parsed from SP_REDIRECTS env var
	// CORSAllowedOrigins lists the exact origins (scheme://host[:port]) that
	// may make a CREDENTIALED cross-origin request — echoed back as
	// Access-Control-Allow-Origin with Access-Control-Allow-Credentials: true.
	// Empty defaults to the app's own public origin (derived from BaseURL), so
	// a same-origin dashboard keeps working out of the box; a self-hoster adds
	// a separately-hosted front end here. Resolve through
	// Config.ResolvedCORSAllowedOrigins(), never this field directly.
	//
	// Genuinely public, credential-free surfaces (status pages, the embed
	// widget, the PostHog ingest proxy) do NOT consult this list — they always
	// answer "*" with no credentials (spec 2026-08-30-09), since the domains
	// that embed them can never be enumerated here. Multi-word koanf key →
	// read via applyServerEnv (SP_CORS_ALLOWED_ORIGINS /
	// SP_SERVER_CORS_ALLOWED_ORIGINS, comma-separated), not the auto env loader.
	CORSAllowedOrigins []string `koanf:"-"`
	// DocsHost is the host of the documentation site, e.g. "docs.solidping.io".
	// The documentation is a separate static site, not part of the binary:
	// /docs/<page> (and /llms.txt, /llms-full.txt) answer with a permanent
	// redirect to https://<DocsHost>/<page>. Empty disables the redirect, and
	// those paths answer 404. The host is also refused as a status page custom
	// domain. Multi-word koanf key → read via applyServerEnv (SP_DOCS_HOST /
	// SP_SERVER_DOCS_HOST), not the auto env loader.
	DocsHost string `koanf:"docs_host"`
	// CustomDomainCNAMETarget is the hostname customers point their status-page
	// CNAME at (e.g. "cname.solidping.io"). Empty derives it from the host of
	// BaseURL. Multi-word koanf key → read via applyServerEnv
	// (SP_CUSTOM_DOMAIN_CNAME_TARGET / SP_SERVER_CUSTOM_DOMAIN_CNAME_TARGET), not
	// the auto env loader. Resolve through Config.CustomDomainCNAMETarget().
	CustomDomainCNAMETarget string `koanf:"custom_domain_cname_target"`
	// CustomDomainCNAMEMode selects how a customer's single CNAME is verified:
	// "shared" (default) points at CustomDomainCNAMETarget directly, "token"
	// points at the page-specific "<token>.cname.<target>" host and therefore
	// survives a dangling-CNAME takeover attempt. Token mode requires a
	// wildcard A/AAAA (or ALIAS — never a CNAME) record for
	// "*.cname.<target>". Multi-word koanf key → read via applyServerEnv
	// (SP_CUSTOM_DOMAIN_CNAME_MODE / SP_SERVER_CUSTOM_DOMAIN_CNAME_MODE).
	// Resolve through Config.CustomDomainCNAMEMode().
	CustomDomainCNAMEMode string `koanf:"custom_domain_cname_mode"`
	// Scheduling holds the cost-aware, plan-weighted check-scheduling knobs.
	// Multi-word keys → read via applySchedulingEnv. See project_koanf_env_quirk.
	Scheduling SchedulingConfig `koanf:"scheduling"`
	// ExitWithParent makes the server shut down when the process that started
	// it disappears, instead of being reparented to PID 1 and outliving its
	// session (spec 2026-08-12-05). Off by default: a normal deployment is
	// started BY a supervisor whose death is not a reason to stop. Turn it on
	// for anything spawned by a test harness or an ad-hoc wrapper.
	// Multi-word koanf key → read via applyServerEnv (SP_EXIT_WITH_PARENT /
	// SP_SERVER_EXIT_WITH_PARENT), not the auto env loader.
	ExitWithParent bool `koanf:"exit_with_parent"`
}

// SchedulingConfig tunes cost-aware, plan-weighted check execution
// (spec 2026-06-30-09). The knobs only reorder fetch order (by adjusting a
// job's effective scheduled_at) and bound the per-check execution timeout —
// they never shed or defer a claimed job. The cost/delay deprioritization is
// driven by per-job EWMAs (0 until first run, so fresh jobs are pure FIFO); the
// tier credit and cost-aware timeout below are gated by their knobs (0 = off).
type SchedulingConfig struct {
	// SlowThresholdMs is the dead-band on the deprioritization offset: a check's
	// effective_scheduled_at is only pushed past its real scheduled_at once its
	// combined cost+delay EWMA reaches this many ms. Below it the offset is 0
	// (effective == scheduled_at), so small per-run variance never reorders fast
	// checks. Default 2000 (see Load); 0 disables the dead-band (any offset applies).
	SlowThresholdMs float64 `koanf:"slow_threshold_ms"`
	// CheckTimeoutMs is the global per-check execution ceiling in milliseconds.
	// It is the flat timeout when the cost-aware timeout is off, and the upper
	// clamp bound when it is on. The execution context is this + 1s so a checker
	// that honors its own timeout reports a clean StatusTimeout before the hard
	// context cancellation. Default 15000 (see Load); 0 falls back to the 15s
	// built-in default.
	CheckTimeoutMs float64 `koanf:"check_timeout_ms"`
	// TierCreditSeconds is the deadline credit per unit of plan_weight (paid
	// jobs sort earlier under contention). 0 disables the credit.
	TierCreditSeconds float64 `koanf:"tier_credit_seconds"`
	// TierCreditMaxSeconds caps total tier credit regardless of weight. 0 = no
	// separate cap.
	TierCreditMaxSeconds float64 `koanf:"tier_credit_max_seconds"`
	// CostTimeoutFactor multiplies cost_ewma_ms to derive the per-check
	// execution timeout, clamped to [floor, check_timeout_ms]. Default 3 (see
	// Load; on by default per spec 2026-07-01-04 D4). 0 disables (flat
	// check_timeout_ms). A job that never ran (cost 0) always keeps the full
	// ceiling regardless of the floor.
	CostTimeoutFactor float64 `koanf:"cost_timeout_factor"`
	// CostTimeoutFloorMs is the minimum cost-aware timeout in ms, so a fast
	// check is never given an unreasonably short ceiling. Default 5000 (see
	// Load). Only used when CostTimeoutFactor > 0.
	CostTimeoutFloorMs float64 `koanf:"cost_timeout_floor_ms"`

	// LaneSlowThresholdMs is the promote edge of the fast/slow lane hysteresis
	// band (spec 2026-07-01-03): a check whose cost EWMA reaches this many ms
	// is classified into the slow lane on its next post-exec write. Default
	// 2000 (see Load); 0 disables lane classification (jobs hold their stored
	// lane).
	LaneSlowThresholdMs float64 `koanf:"lane_slow_threshold_ms"`
	// LaneFastThresholdMs is the demote edge of the band: a slow-lane check
	// whose cost EWMA drops below this many ms returns to the fast lane.
	// Must be strictly below LaneSlowThresholdMs (validated); the dead-band
	// stops threshold hoverers from flipping lanes every run. Default 1000.
	LaneFastThresholdMs float64 `koanf:"lane_fast_threshold_ms"`
	// FastLaneReserved is the number of runner slots reserved for fast-lane
	// checks on each worker: slow jobs in flight never exceed pool_size −
	// FastLaneReserved, while fast jobs may use any free slot (slow borrows
	// idle fast capacity, never the reverse). Clamped to [0, pool_size−1]
	// with a startup warning when out of range. Default 5; 0 disables the
	// reservation (slow may fill the pool, pre-lane behavior).
	FastLaneReserved int `koanf:"fast_lane_reserved"`
	// BulkLaneMax caps the worker tasks (website crawl slices, spec
	// 2026-10-22-03) a cloud worker runs at once, outside its runner pool.
	// Default 4; <= 0 falls back to 4.
	BulkLaneMax int `koanf:"bulk_lane_max"`
	// BulkSliceBudgetMs is the wall-clock budget of one multi-step slice in
	// ms. Default 10000; <= 0 falls back to it; clamped to 60000.
	BulkSliceBudgetMs float64 `koanf:"bulk_slice_budget_ms"`

	// ReviewApplySpread lets the daily scheduling review (spec 2026-12-08-01)
	// write the phase moves it plans. Default true; false is a dry run: the
	// moves are computed and reported, never written.
	ReviewApplySpread bool `koanf:"review_apply_spread"`
	// ReviewPeakRatio is the load target of the review: a second carrying more
	// than this × the region's mean load is crowded. Default 1.5; <= 1 falls
	// back to it.
	ReviewPeakRatio float64 `koanf:"review_peak_ratio"`
	// ReviewMaxMovesPercent caps the checks one review moves, as a percentage of
	// the movable checks. Default 2; <= 0 falls back to it.
	ReviewMaxMovesPercent float64 `koanf:"review_max_moves_percent"`
}

// CheckTimeout returns CheckTimeoutMs as a duration.
//
// Every consumer of the global per-check execution ceiling must go through
// this method rather than repeating the ms→Duration conversion: the ceiling
// feeds both check execution and the incident confirmation-hold cap
// (incidents.Service.ancestorHoldRemaining), and a call site that quietly
// skips it gets a different hold cap than the rest of the process for the
// same deployment.
//
// A non-positive CheckTimeoutMs is returned as 0 — the documented "falls back
// to the built-in default" behavior belongs to each consumer (see
// incidents.DefaultCheckTimeoutFallback), not to the raw conversion.
func (c *SchedulingConfig) CheckTimeout() time.Duration {
	return time.Duration(c.CheckTimeoutMs * float64(time.Millisecond))
}

// RedirectRule represents a path-based redirect configuration for development proxying.
type RedirectRule struct {
	PathPrefix string // e.g., "/dashboard"
	TargetHost string // e.g., "localhost:5173"
	TargetPath string // e.g., "/dashboard" or "/app"
}

// DatabaseConfig contains database connection configuration.
type DatabaseConfig struct {
	Type   string `koanf:"type"`   // "postgres", "sqlite", or "sqlite-memory"
	URL    string `koanf:"url"`    // PostgreSQL DSN (for "postgres" type)
	Dir    string `koanf:"dir"`    // SQLite data directory (for "sqlite" type)
	LogSQL bool   `koanf:"logsql"` // Enable SQL query logging using slog
	Reset  bool   `koanf:"reset"`  // Reset database on startup (only for test/demo run modes)

	// MigrationGuardMode is "strict" (default, fail boot on checksum mismatch)
	// or "warn" (log and continue). Multi-word koanf key → read via
	// applyMigrationGuardModeEnv (SP_DB_MIGRATION_GUARD_MODE), not the auto env
	// loader. See project_koanf_env_quirk.
	MigrationGuardMode string `koanf:"migration_guard_mode"`

	// PostgreSQL connection-pool bounds. Without these, database/sql leaves the
	// pool unbounded (default MaxOpenConns = 0 = unlimited), so a burst can open
	// arbitrarily many connections — each with its own buffers client- and
	// server-side. SQLite ignores these (it is pinned to a single writer).
	MaxOpenConns    int           `koanf:"max_open_conns"`     // 0 = driver default (unlimited)
	MaxIdleConns    int           `koanf:"max_idle_conns"`     // 0 = driver default (2)
	ConnMaxLifetime time.Duration `koanf:"conn_max_lifetime"`  // 0 = no expiry
	ConnMaxIdleTime time.Duration `koanf:"conn_max_idle_time"` // 0 = no reap; idle conns held forever

	// ReadTimeout bounds how long a PostgreSQL connection waits on the socket
	// for a query result (SP_DB_READ_TIMEOUT). A query running longer is killed
	// at the socket and answered as a retryable 503. 0 = driver default (10s).
	ReadTimeout time.Duration `koanf:"read_timeout"`

	// SlowQueryThreshold logs a successful query at WARN once it takes at
	// least this long (internal/db/sloghook). 0 disables slow-query logging.
	// Multi-word koanf key → read via applyDBSlowQueryEnv
	// (SP_DB_SLOW_QUERY_THRESHOLD), not the auto env loader. See
	// project_koanf_env_quirk.
	SlowQueryThreshold time.Duration `koanf:"slow_query_threshold"`

	// QueryHooks are extra bun query hooks installed when the SQLite
	// connection is opened, before any goroutine can query it. Set by tests
	// only (fault injection): adding a hook to a live *bun.DB races with the
	// queries in flight (issue #1188). Not configurable.
	QueryHooks []bun.QueryHook `koanf:"-"`
}

// Load reads configuration from defaults, config file, and environment variables.
//
//nolint:funlen,cyclop // Configuration loading requires setting many defaults and has multiple branches
func Load() (*Config, error) {
	koanfInstance := koanf.New(".")

	// Set defaults
	defaults := Config{
		Server: ServerConfig{
			Listen:             ":4000",
			BaseURL:            DefaultBaseURL,
			DocsHost:           "docs.solidping.io",
			ShutdownTimeout:    30 * time.Second,
			MaxRequestDuration: 30 * time.Second,
			Compression:        true,
			JobWorker: JobWorkerConfig{
				FetchMaxAhead: 5 * time.Minute,
				Nb:            2,
			},
			CheckWorker: CheckWorkerConfig{
				FetchMaxAhead: 5 * time.Minute,
				// Check execution is almost pure network I/O — a goroutine
				// parked on a slow socket costs ~KB and zero CPU — so a tiny
				// pool artificially manufactures head-of-line blocking (a
				// handful of slow checks = 100% occupancy = total stall). The
				// real bound is now DB-flush throughput, not this goroutine
				// count. Slow checks are deprioritized (not capped), so they
				// fall back in fetch order without being shed. See spec
				// 2026-06-30-09.
				Nb: 25,
			},
			Scheduling: SchedulingConfig{
				// Deprioritize a check only once its combined cost+delay EWMA
				// reaches this many ms; below it, effective_scheduled_at stays at
				// the real scheduled_at (pure FIFO) so small per-run variance never
				// reorders fast checks. Tier weighting stays opt-in (0).
				SlowThresholdMs: 2000,
				// Global per-check execution ceiling (spec 2026-07-10-11):
				// 15s by default. The execution context is this + 1s so a
				// checker's own timeout fires first and reports a clean
				// StatusTimeout. Override via config or
				// SP_SCHEDULING_CHECK_TIMEOUT_MS; 0 falls back to the 15s
				// built-in default.
				CheckTimeoutMs: 15000,
				// Cost-aware timeout is ON by default (spec 2026-07-01-04 D4):
				// timeout = clamp(3 × cost_ewma, 5s, check_timeout_ms). A 200ms check's
				// worst-case slot occupancy drops to the 5s floor while measured
				// slow checks keep the full ceiling. A never-run job (cost 0)
				// gets the full ceiling, not the floor, so first runs measure
				// honestly. Set cost_timeout_factor to 0 to disable.
				CostTimeoutFactor:  3,
				CostTimeoutFloorMs: 5000,
				// Fast/slow lane hysteresis band + reservation (spec
				// 2026-07-01-03): promote to the slow lane at a 2s cost EWMA,
				// demote back below 1s, and keep 5 of the pool's runner slots
				// off-limits to slow jobs. The migration-009 backfill uses the
				// same 2000ms promote threshold.
				LaneSlowThresholdMs: 2000,
				LaneFastThresholdMs: 1000,
				FastLaneReserved:    5,
				BulkLaneMax:         4,
				BulkSliceBudgetMs:   10000,
				// Daily scheduling review (spec 2026-12-08-01): spread on by
				// default, crowded above 1.5 × the mean, at most 2 % moved a day.
				ReviewApplySpread:     true,
				ReviewPeakRatio:       1.5,
				ReviewMaxMovesPercent: 2,
			},
			RateLimiting: DefaultRateLimitConfig(),
			// One CNAME, pointing at the plain instance target. See
			// ServerConfig.CustomDomainCNAMEMode for the token-mode trade-off.
			CustomDomainCNAMEMode: string(domainverify.ModeShared),
		},
		// In-server ACME is opt-in; the listen addresses are pre-filled so
		// enabling it is a one-flag change on a host with :80/:443 free.
		Heartbeat: DefaultHeartbeatConfig(),
		// Confirm-mail budgets of the public subscribe endpoint (spec 2026-10-28-02).
		StatusSubscribers: DefaultStatusSubscribersConfig(),
		ACME: ACMEConfig{
			Enabled:     false,
			ListenHTTP:  DefaultACMEListenHTTP,
			ListenHTTPS: DefaultACMEListenHTTPS,
			// Only meaningful once an upstream is configured, and then it is
			// what an operator wants: a chained hop that hides the client from
			// the downstream would collapse its rate limiting to one bucket.
			FallbackUpstreamProxyProtocol: true,
		},
		Database: DatabaseConfig{
			Type:               DatabaseTypeSQLite,
			Dir:                ".",
			MigrationGuardMode: MigrationGuardModeStrict,
			MaxOpenConns:       dbPoolMaxOpenConnsDefault,
			MaxIdleConns:       dbPoolMaxIdleConnsDefault,
			ConnMaxLifetime:    time.Hour,
			ConnMaxIdleTime:    5 * time.Minute,
			ReadTimeout:        dbReadTimeoutDefault,
			// Comfortably above healthy queries here (the post-fix uptime-bar
			// tiers measure ~10ms and ~97ms) and below anything a user would
			// call slow (spec 2026-08-17-04).
			SlowQueryThreshold: 500 * time.Millisecond,
		},
		Auth: AuthConfig{
			JWTSecret:                  DefaultJWTSecret,
			SigningKeyRotationInterval: DefaultSigningKeyRotationInterval,
			AccessTokenExpiry:          time.Hour,
			RefreshTokenExpiry:         7 * 24 * time.Hour,
			// Super-admin impersonation is on by default (spec 2026-09-29-03);
			// auth.impersonation_enabled=false is the kill switch.
			ImpersonationEnabled: true,
			LocalLoginEnabled:    true,
			WebAuthn: WebAuthnConfig{
				Enabled:       true,
				RPDisplayName: "SolidPing",
			},
			// Defaults reproduce the historical hardcoded argon2id profile
			// (m=64 MiB, t=3, p=4, 32-byte key, 16-byte salt) so upgrading
			// changes nothing until reconfigured.
			Password: PasswordConfig{
				Algorithm: PasswordAlgorithmArgon2id,
				Argon2: Argon2Params{
					Memory:      64 * 1024,
					Time:        3,
					Threads:     4,
					KeyLength:   32,
					SaltLength:  16,
					AutoProfile: true,
				},
				Bcrypt:        BcryptParams{Cost: 12},
				RehashOnLogin: true,
			},
		},
		Email: EmailConfig{
			Port:     587,
			Protocol: "starttls",
			Enabled:  false,

			MaxConcurrentSends: DefaultEmailMaxConcurrentSends,
			MaxSendsPerSecond:  DefaultEmailMaxSendsPerSecond,
		},
		Aggregation: AggregationConfig{
			RetentionRaw:  24,
			RetentionHour: 7,
			RetentionDay:  2,
		},
		Demo: DemoConfig{
			Enabled:         false,
			OrgSlug:         DefaultDemoOrgSlug,
			Email:           DefaultDemoEmail,
			Password:        DefaultDemoPassword,
			CheckTTL:        DefaultDemoCheckTTL,
			CleanupInterval: DefaultDemoCleanupInterval,
		},
		Audit: AuditConfig{
			CaptureIP:                    true,
			RetentionDays:                DefaultAuditRetentionDays,
			RetentionMaxDays:             DefaultAuditRetentionMaxDays,
			FailedLoginFoldWindowMinutes: DefaultAuditFailedLoginFoldWindowMinutes,
			FailedLoginMaxPerOrgPerHour:  DefaultAuditFailedLoginMaxPerOrgPerHour,
		},
		Jobs: JobsConfig{
			StuckTimeout:   15 * time.Minute,
			ReaperInterval: time.Minute,
		},
		FileStorage: FileStorageConfig{
			Type:      "local",
			LocalRoot: "./data/files",
		},
		App: AppConfig{
			// No token and no repo: the in-app bug report is off unless the
			// operator sets both SP_APP_GITHUB_ISSUES_TOKEN and SP_APP_GITHUB_REPO.
			GitHub:                         AppGitHubConfig{},
			StarPrompt:                     true,
			AcquisitionPrompt:              true,
			FeedbackMaxStorageBytes:        DefaultFeedbackMaxStorageBytes,
			FeedbackAnonScreenshotsPerHour: DefaultFeedbackAnonScreenshotsPerHour,
			FeedbackRetentionDays:          DefaultFeedbackRetentionDays,
		},
		Google:    GoogleOAuthConfig{Enabled: false},
		GitHub:    GitHubOAuthConfig{Enabled: false},
		GitLab:    GitLabOAuthConfig{Enabled: false},
		Microsoft: MicrosoftOAuthConfig{Enabled: false},
		Slack:     SlackConfig{Enabled: false},
		MSTeams:   MSTeamsConfig{Enabled: false},
		// Off by default. Credentials are instance-level and must be supplied
		// explicitly; the template/version defaults only matter once they are.
		WhatsApp: WhatsAppConfig{
			Enabled:          false,
			APIVersion:       DefaultWhatsAppAPIVersion,
			AlertTemplate:    DefaultWhatsAppAlertTemplate,
			VerifyTemplate:   DefaultWhatsAppVerifyTemplate,
			TemplateLanguage: DefaultWhatsAppTemplateLanguage,
		},
		// Off by default. The bot token / username are instance-level and must
		// be supplied explicitly.
		// Enabled left nil on purpose: unset means "auto", i.e. on iff a bot
		// token is supplied. Defaulting it to false would resurrect the
		// ceremony of a second variable just to confirm the token.
		Telegram: TelegramConfig{},
		// Enabled defaults to true but is inert on its own: PostHogConfig.Active
		// additionally requires a project API key, which self-hosted installs
		// never have unless the operator sets one. Host is left empty on purpose
		// so the dashboard captures through the first-party PostHogProxyPath; see
		// BrowserAPIHost.
		PostHog: PostHogConfig{Enabled: true, RequireConsent: true},
		Usage:   UsageConfig{URL: DefaultUsageURL},
		// TracesSampleRate defaults to 0.0, explicitly (not a leftover Go zero
		// value). SolidPing already ships OpenTelemetry tracing behind
		// SP_OTEL_ENABLED; paying Sentry's transaction quota for a second,
		// thinner trace stream is duplicate spend for a self-hostable product
		// where the operator may have no Sentry plan at all. Errors and
		// panics — what Sentry is actually good at — are captured at 100%
		// regardless of this setting.
		Sentry:  SentryConfig{TracesSampleRate: 0.0},
		Discord: DiscordOAuthConfig{Enabled: false},
		OIDC:    OIDCOAuthConfig{Enabled: false},
		// Enforcing confidential-client secrets is the safe default; see
		// OAuthConfig.EnforceClientSecret for the escape hatch.
		OAuth: OAuthConfig{EnforceClientSecret: true},
		SAML:  SAMLConfig{Enabled: false},
		LDAP:  LDAPConfig{Enabled: false},
		Node: NodeConfig{
			Role:   NodeRoleAll,
			Region: "",
		},
		Agent: AgentConfig{
			KeysFile: "/data/agent-keys.json",
		},
		AI: AIConfig{
			MaxTurns: defaultAIMaxTurns,
			Timeout:  defaultAITimeout,
		},
		Profiler: ProfilerConfig{
			Enabled: false,
			Listen:  "localhost:6060",
		},
		Runtime: RuntimeConfig{
			AutoMemoryLimit:  true,
			MemoryLimitRatio: 0.9,
		},
		Prometheus: PrometheusConfig{
			Enabled: true,
			Path:    "/metrics",
		},
		Realtime: RealtimeConfig{
			Enabled:                       true,
			FlushInterval:                 time.Second,
			PingInterval:                  25 * time.Second,
			MaxConnections:                1000,
			MaxSubscriptionsPerConnection: 512,
		},
		Encryption: EncryptionConfig{
			AutoMigrate: true,
		},
		Deployment: DeploymentConfig{
			Mode: DeploymentModeSelfHosted,
		},
		Entitlements: EntitlementsConfig{
			SMSRunawayPerHour:  30,
			CallRunawayPerHour: 10,
		},
		Checkers: CheckersConfig{
			Lease:             LeaseConfig{Margin: 30 * time.Second},
			DockerSocketPaths: defaultDockerSocketPaths(),
			Traceroute: TracerouteConfig{
				// ON by deployment default, per the spec's "org-level default
				// (on)". A check still has to be opted in through its org or
				// its own toggle before anything is traced.
				Enabled: true,
				Rounds:  nettraceDefaultRounds,
				Hops:    nettraceDefaultHops,
				Budget:  nettraceDefaultBudget,
				Limit:   10,
			},
		},
	}

	if err := koanfInstance.Load(structs.Provider(defaults, "koanf"), nil); err != nil {
		return nil, fmt.Errorf("loading defaults: %w", err)
	}

	fileKoanf, err := loadConfigFiles(koanfInstance)
	if err != nil {
		return nil, err
	}

	// Load from environment variables with SP_ prefix (SolidPing)
	if err := koanfInstance.Load(env.Provider(".", env.Opt{
		Prefix: "SP_",
		TransformFunc: func(key, value string) (string, any) {
			path := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(key, "SP_"), "_", "."))

			// telegram.enabled is a *bool tri-state where nil (auto) and false
			// (kill switch) mean opposite things, and koanf cannot express nil:
			// an empty value decodes to false and a non-boolean one fails the
			// whole Unmarshal. Drop it here (an empty key is skipped by the
			// provider) so applyTelegramEnabledEnv is its single reader.
			if path == telegramEnabledKoanfPath {
				return "", nil
			}

			return path, value
		},
	}), nil); err != nil {
		return nil, fmt.Errorf("loading environment variables: %w", err)
	}

	var cfg Config
	if err := koanfInstance.Unmarshal("", &cfg); err != nil {
		return nil, fmt.Errorf("unmarshaling config: %w", err)
	}

	cfg.Auth.Password.Argon2Explicit = argon2CostSetInFile(fileKoanf)

	// Adding port from environment variable if it exists
	if envPort := os.Getenv("PORT"); envPort != "" {
		cfg.Server.Listen = ":" + envPort
	}

	// Parse redirects from SP_REDIRECTS environment variable
	cfg.Server.Redirects = parseRedirects(os.Getenv("SP_REDIRECTS"))

	// Manually read SP_RUN_MODE since it contains an underscore that gets converted to a dot
	if runMode := os.Getenv("SP_RUN_MODE"); runMode != "" {
		cfg.RunMode = runMode
	}

	// Manually read SP_SAMPLE_CHECKS: an unparseable value keeps the default (on).
	applySampleChecksEnv(&cfg)

	// Manually read SP_CHECK_TEMPLATE_SHARING (spec 2026-12-17-32).
	applyChecksEnv(&cfg.Checks)

	// Manually read SP_REGION for worker region configuration
	if region := os.Getenv("SP_REGION"); region != "" {
		cfg.Server.CheckWorker.Region = region
	}

	// Manually read the entitlements runaway caps — the underscores in these
	// key segments are converted to dots by the env TransformFunc, so they
	// never reach the koanf `*_per_hour` tags automatically.
	applyEntitlementsEnv(&cfg.Entitlements)

	// Manually read SP_METRICS_SCRAPE_TOKEN — scrape_token is snake_case, so
	// koanf's env loader can never reach it.
	applyMetricsEnv(&cfg.Prometheus)

	// If node region is set, also set the check worker region if not already set
	if cfg.Node.Region != "" && cfg.Server.CheckWorker.Region == "" {
		cfg.Server.CheckWorker.Region = cfg.Node.Region
	}

	// Default SP_REGION to "default" if unset
	if cfg.Server.CheckWorker.Region == "" {
		cfg.Server.CheckWorker.Region = "default"
	}

	// Manually read SP_SHUTDOWN_TIMEOUT for shutdown timeout configuration
	if shutdownTimeout := os.Getenv("SP_SHUTDOWN_TIMEOUT"); shutdownTimeout != "" {
		if d, err := time.ParseDuration(shutdownTimeout); err == nil {
			cfg.Server.ShutdownTimeout = d
		}
	}

	// Manually read SP_SERVER_MAX_REQUEST_DURATION — koanf's env loader
	// collapses every underscore in SP_*-prefixed names to a dot, so it
	// would miss the snake_case koanf tag "max_request_duration".
	if v := os.Getenv("SP_SERVER_MAX_REQUEST_DURATION"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Server.MaxRequestDuration = d
		}
	}

	applyRateLimitingEnv(&cfg.Server.RateLimiting)
	applyCheckersEnv(&cfg.Checkers)
	applyAgentEnv(&cfg.Agent)
	applyAgentDefaults(&cfg, os.Getenv("SP_NODE_ROLE"))
	applyAgentsEnv(&cfg.Agents)
	applyAuthEnv(&cfg.Auth)
	resolveRegistrationLimit(&cfg, fileKoanf.Exists(registrationLimitFileKey))
	applyPasswordHashingEnv(&cfg.Auth.Password)
	applyFileStorageEnv(&cfg.FileStorage)
	applyWebPushEnv(&cfg.WebPush)
	applyAPNSEnv(&cfg.APNS)
	applyPostHogEnv(&cfg.PostHog)
	applyUsageEnv(&cfg.Usage)
	applySentryEnv(&cfg.Sentry)
	applyWhatsAppEnv(&cfg.WhatsApp)
	applyTelegramEnv(&cfg.Telegram)
	applySMSEnv(&cfg.SMS)
	applyVoiceEnv(&cfg.Voice)
	applyJobsEnv(&cfg.Jobs)
	applyEmailEnv(&cfg.Email)
	applyServerEnv(&cfg.Server)
	applySchedulingEnv(&cfg.Server.Scheduling)
	applyWorkerPoolEnv(&cfg)
	applyACMEEnv(&cfg.ACME)
	applyHeartbeatEnv(&cfg.Heartbeat)
	applyStatusSubscribersEnv(&cfg.StatusSubscribers)
	applyEncryptionEnv(&cfg.Encryption)
	applyAuditEnv(&cfg.Audit)
	applyDemoEnv(&cfg.Demo, cfg.RunMode)
	applyProfilerEnv(&cfg.Profiler)
	applyRuntimeEnv(&cfg.Runtime)
	applyRealtimeEnv(&cfg.Realtime)
	applyEgressEnv(&cfg.Egress)
	applyToolsEnv(&cfg.Tools)
	applyKubernetesEnv(&cfg.Kubernetes)
	applyHeadersEnv(&cfg.Headers)
	applyAIEnv(&cfg.AI)
	warnIgnoredDiscordRedirectEnv()

	// When in test mode and no database type is specified, default to sqlite-memory
	if cfg.RunMode == "test" && cfg.Database.Type == "" {
		cfg.Database.Type = DatabaseTypeSQLiteMemory
	}

	applySentryEnvironmentDefault(&cfg)

	// Manually read SP_DB_RESET for database reset on startup
	if dbReset := os.Getenv("SP_DB_RESET"); dbReset == envTrue || dbReset == "1" {
		cfg.Database.Reset = true
	}

	// cfg.Node.Role is only known now (post-unmarshal), so the role-aware pool
	// default must run here — after config.yml/config.local.yml overrides are
	// already folded into cfg.Database, before the SP_DB_* env overrides below.
	applyNodeRolePoolDefaults(&cfg.Database, cfg.Node.Role)

	applyDatabasePoolEnv(&cfg.Database)
	applyDBSlowQueryEnv(&cfg.Database)
	applyMigrationGuardModeEnv(&cfg.Database)

	cfg.LogLevel = LogLevelFromEnv(os.Getenv)
	cfg.LogFormat = ParseLogFormat(os.Getenv("SP_LOG_FORMAT"))

	// App / GitHub: SP_APP_GITHUB_ISSUES_TOKEN takes precedence over the
	// bare GITHUB_ISSUES_TOKEN — keeps SP_*-prefixed conventions while
	// allowing CI to reuse the standard token name when SP_* isn't set.
	if v := os.Getenv("SP_APP_GITHUB_ISSUES_TOKEN"); v != "" {
		cfg.App.GitHub.IssuesToken = v
	} else if v := os.Getenv("GITHUB_ISSUES_TOKEN"); v != "" {
		cfg.App.GitHub.IssuesToken = v
	}

	if v := os.Getenv("SP_APP_GITHUB_REPO"); v != "" {
		cfg.App.GitHub.Repo = v
	}

	applyFeedbackEnv(&cfg.App)

	cfg.App.EnableBugReport = ComputeBugReportEnabled(&cfg.App.GitHub)

	return &cfg, nil
}

// applyRateLimitingEnv reads SP_SERVER_RATE_LIMITING_* into cfg. The koanf env
// loader collapses every underscore in SP_*-prefixed names to a dot, so it
// would map these to server.rate.limiting.* and miss the snake_case koanf tags
// (rate_limiting, requests_per_minute, max_concurrent, trusted_proxies).
func applyRateLimitingEnv(cfg *RateLimitConfig) {
	intEnv := func(name string, dst *int) {
		v := os.Getenv(name)
		if v == "" {
			return
		}
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
		}
	}
	durEnv := func(name string, dst *time.Duration) {
		v := os.Getenv(name)
		if v == "" {
			return
		}
		if d, err := time.ParseDuration(v); err == nil {
			*dst = d
		}
	}
	intEnv("SP_SERVER_RATE_LIMITING_REQUESTS_PER_MINUTE", &cfg.RequestsPerMinute)
	intEnv("SP_SERVER_RATE_LIMITING_BURST", &cfg.Burst)
	intEnv("SP_SERVER_RATE_LIMITING_MAX_CONCURRENT", &cfg.MaxConcurrent)
	intEnv("SP_SERVER_RATE_LIMITING_TRUSTED_PROXIES", &cfg.TrustedProxies)
	intEnv("SP_SERVER_RATE_LIMITING_TOKEN_BUCKETS_PER_IP", &cfg.TokenBucketsPerIP)
	intEnv("SP_SERVER_RATE_LIMITING_RATE_QUEUE", &cfg.RateQueue)
	intEnv("SP_SERVER_RATE_LIMITING_CONCURRENCY_QUEUE", &cfg.ConcurrencyQueue)
	durEnv("SP_SERVER_RATE_LIMITING_MAX_QUEUE_WAIT", &cfg.MaxQueueWait)
}

// applyCheckersEnv reads SP_CHECKERS_BROWSER_* into cfg. koanf's env loader
// collapses every underscore in SP_*-prefixed names to a dot, so it would map
// these onto checkers.browser.cdp.url / checkers.browser.chrome.path and miss
// the snake_case koanf tags (cdp_url, chrome_path) entirely — the variable
// would parse and then silently do nothing. Same quirk as rate_limiting.
//
// checkers.enabled / disabled are single words and stay koanf-reachable;
// enabled_labels is a slice and keeps its existing YAML-only binding.
func applyCheckersEnv(cfg *CheckersConfig) {
	if v := os.Getenv("SP_CHECKERS_BROWSER_CDP_URL"); v != "" {
		cfg.Browser.CDPURL = v
	}

	if v := os.Getenv("SP_CHECKERS_BROWSER_CHROME_PATH"); v != "" {
		cfg.Browser.ChromePath = v
	}

	if b, err := strconv.ParseBool(os.Getenv(EnvCheckersBrowserNoSandbox)); err == nil {
		cfg.Browser.NoSandbox = b
	}

	if raw, present := os.LookupEnv(EnvCheckEnvAllowlist); present {
		cfg.EnvRefAllowlist = parseEnvRefAllowlist(raw)
	}

	if raw, present := os.LookupEnv(EnvCheckersUnixSocketPaths); present {
		cfg.UnixSocketPaths = parseEnvRefAllowlist(raw)
	}

	if raw, present := os.LookupEnv(EnvCheckersDockerSocketPaths); present {
		cfg.DockerSocketPaths = parseEnvRefAllowlist(raw)
		if cfg.DockerSocketPaths == nil {
			// Present but empty: the operator turned docker unix sockets off.
			cfg.DockerSocketPaths = []string{}
		}
	}
}

// TraceroutePolicy is the resolved, defaulted view of TracerouteConfig. Reading
// through it rather than the raw struct is what keeps "0 means the default"
// from having to be re-remembered at every call site.
func (c *CheckersConfig) TraceroutePolicy() TracerouteConfig {
	out := c.Traceroute

	if out.Rounds <= 0 {
		out.Rounds = nettraceDefaultRounds
	}

	if out.Hops <= 0 {
		out.Hops = nettraceDefaultHops
	}

	if out.Budget <= 0 {
		out.Budget = nettraceDefaultBudget
	}

	return out
}

// Fallbacks for TraceroutePolicy. Duplicated from internal/nettrace rather than
// imported because config is a leaf package that nothing else may depend on;
// the nettrace tests assert the two agree.
const (
	nettraceDefaultRounds = 3
	nettraceDefaultHops   = 30
	nettraceDefaultBudget = 15 * time.Second
)

// applyPasswordHashingEnv reads SP_AUTH_PASSWORD_* into cfg. koanf's env loader
// collapses every underscore in SP_*-prefixed names to a dot, so multi-word keys
// like SP_AUTH_PASSWORD_ARGON2_MEMORY / ..._KEY_LENGTH / ..._BCRYPT_COST mis-map
// (e.g. auth.password.argon2.key.length). Reading them here keeps the
// password-hashing policy env-configurable, mirroring applyRateLimitingEnv.
// SP_AUTH_PASSWORD_ALGORITHM (single word) is folded in for consistency.
//
// SP_AUTH_PASSWORD_* is read in TWO places, deliberately — this is not an
// accidental double-apply:
//
//  1. Here (config.Load), this is the EARLY / env-only bootstrap path. The policy
//     installed in NewServer (server.go:165) runs before the DB is reachable, so
//     an env-only deployment with no DB-stored params must still pick up its
//     hashing profile from env. This path owns nothing but env.
//  2. systemconfig (Service.Initialize), the AUTHORITATIVE env>DB>default overlay.
//     It re-reads the same SP_AUTH_PASSWORD_* env vars and the DB-stored
//     auth.password.* parameters and re-resolves the policy afterwards
//     (app.reResolvePasswordPolicy). Because env keeps the highest precedence in
//     BOTH paths, re-applying env here is idempotent: env can only ever set the
//     same value the overlay would. A DB-stored value (no env) is invisible to
//     this early path and only takes effect through the overlay — which is exactly
//     the intended division: env-only deployments work at boot, DB-backed
//     overrides win after the overlay.
func applyPasswordHashingEnv(cfg *PasswordConfig) {
	strEnv := func(name string, dst *string) {
		if v := os.Getenv(name); v != "" {
			*dst = v
		}
	}
	u32Env := func(name string, dst *uint32) {
		v := os.Getenv(name)
		if v == "" {
			return
		}
		if n, err := strconv.ParseUint(v, 10, 32); err == nil {
			*dst = uint32(n)
		}
	}
	u8Env := func(name string, dst *uint8) {
		v := os.Getenv(name)
		if v == "" {
			return
		}
		if n, err := strconv.ParseUint(v, 10, 8); err == nil {
			*dst = uint8(n)
		}
	}
	intEnv := func(name string, dst *int) {
		v := os.Getenv(name)
		if v == "" {
			return
		}
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
		}
	}
	boolEnv := func(name string, dst *bool) {
		v := strings.TrimSpace(strings.ToLower(os.Getenv(name)))
		switch v {
		case "true", "1", "yes":
			*dst = true
		case "false", "0", "no":
			*dst = false
		}
	}

	strEnv("SP_AUTH_PASSWORD_ALGORITHM", &cfg.Algorithm)
	u32Env("SP_AUTH_PASSWORD_ARGON2_MEMORY", &cfg.Argon2.Memory)
	u32Env("SP_AUTH_PASSWORD_ARGON2_TIME", &cfg.Argon2.Time)
	u8Env("SP_AUTH_PASSWORD_ARGON2_THREADS", &cfg.Argon2.Threads)
	u32Env("SP_AUTH_PASSWORD_ARGON2_KEY_LENGTH", &cfg.Argon2.KeyLength)
	u32Env("SP_AUTH_PASSWORD_ARGON2_SALT_LENGTH", &cfg.Argon2.SaltLength)
	intEnv("SP_AUTH_PASSWORD_BCRYPT_COST", &cfg.Bcrypt.Cost)
	boolEnv("SP_AUTH_PASSWORD_REHASH_ON_LOGIN", &cfg.RehashOnLogin)
	boolEnv("SP_AUTH_PASSWORD_ARGON2_AUTO_PROFILE", &cfg.Argon2.AutoProfile)

	for _, name := range argon2CostEnvVars {
		if os.Getenv(name) != "" {
			cfg.Argon2Explicit = true
		}
	}
}

// applyJobsEnv reads SP_JOBS_* into cfg. koanf's env loader collapses every
// underscore in SP_*-prefixed names to a dot, so it would map these to
// jobs.stuck.timeout / jobs.reaper.interval and miss the snake_case koanf tags
// ("stuck_timeout", "reaper_interval"). Reading them here keeps the reaper
// timeout/interval env-configurable per project_koanf_env_quirk.
// applyEmailEnv reads SP_EMAIL_MAX_CONCURRENT_SENDS and
// SP_EMAIL_MAX_SENDS_PER_SECOND (koanf's env loader cannot reach the
// snake_case tags). An invalid value is ignored and the default kept.
func applyEmailEnv(cfg *EmailConfig) {
	if v := os.Getenv("SP_EMAIL_MAX_CONCURRENT_SENDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxConcurrentSends = n
		}
	}

	if v := os.Getenv("SP_EMAIL_MAX_SENDS_PER_SECOND"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.MaxSendsPerSecond = n
		}
	}
}

func applyJobsEnv(cfg *JobsConfig) {
	if v := os.Getenv("SP_JOBS_STUCK_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.StuckTimeout = d
		}
	}
	if v := os.Getenv("SP_JOBS_REAPER_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.ReaperInterval = d
		}
	}
	if v := os.Getenv("SP_JOBS_AUDIT_STREAM_SWEEP_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.AuditStreamSweepInterval = d
		}
	}
}

// applyRealtimeEnv reads the multi-word SP_REALTIME_* knobs koanf's env
// loader cannot bind (it collapses underscores to dots, so
// SP_REALTIME_FLUSH_INTERVAL would map to realtime.flush.interval and miss
// the snake_case koanf tag "flush_interval"). SP_REALTIME_ENABLED is a single
// word and binds through koanf directly. See project_koanf_env_quirk.
func applyRealtimeEnv(cfg *RealtimeConfig) {
	if v := os.Getenv("SP_REALTIME_FLUSH_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.FlushInterval = d
		}
	}
	if v := os.Getenv("SP_REALTIME_PING_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.PingInterval = d
		}
	}
	if v := os.Getenv("SP_REALTIME_MAX_CONNECTIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxConnections = n
		}
	}
	if v := os.Getenv("SP_REALTIME_MAX_SUBSCRIPTIONS_PER_CONNECTION"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxSubscriptionsPerConnection = n
		}
	}
}

// applyAgentEnv reads the SP_AGENT_* knobs manually. koanf's env loader
// collapses underscores to dots, so SP_AGENT_SERVER_URL would map to
// agent.server.url and miss the snake_case koanf tag "server_url" — and
// SP_AGENT_KEYS_FILE maps to agent.keys.file, which would collide with a
// string field bound at agent.keys and fail the whole config unmarshal.
// SP_AGENT_KEYS is therefore read here too (its struct field binds koanf key
// "keys_b64", which no env var reaches). See project_koanf_env_quirk.
// applyAgentSecurityEnv reads the re-wrap and cleartext-server switches.
func applyAgentSecurityEnv(cfg *AgentConfig) {
	if v := os.Getenv("SP_AGENT_REWRAP_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.RewrapDisabled = !b
			cfg.RewrapExplicit = b
		}
	}

	if v := os.Getenv("SP_AGENT_ALLOW_INSECURE_SERVER"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.AllowInsecureServer = b
		}
	}

	// Outside the image, a restart cannot change the version: pinned unless
	// the operator says otherwise (issue #1110).
	inImage, _ := strconv.ParseBool(os.Getenv("SP_RUNS_IN_IMAGE"))
	cfg.IgnoreVersionDrift = !inImage

	if v := os.Getenv("SP_AGENT_IGNORE_VERSION_DRIFT"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.IgnoreVersionDrift = b
		}
	}

	cfg.SelfUpdate = parseAgentSelfUpdate(os.Getenv("SP_AGENT_SELF_UPDATE"))

	cfg.UpdateDir = ""
	if v := strings.TrimSpace(os.Getenv("SP_AGENT_UPDATE_DIR")); v != "" {
		cfg.UpdateDir = v
	}

	cfg.WrapperName = strings.TrimSpace(os.Getenv("SP_AGENT_WRAPPER_NAME"))
	cfg.WrapperVersion = strings.TrimSpace(os.Getenv("SP_AGENT_WRAPPER_VERSION"))
	cfg.OSName = strings.TrimSpace(os.Getenv("SP_AGENT_OS_NAME"))
	cfg.MaxIdle = strings.TrimSpace(os.Getenv("SP_AGENT_MAX_IDLE"))
}

// DefaultAgentServerURL is the server an agent connects to when
// SP_AGENT_SERVER_URL is not set: the hosted SolidPing.
const DefaultAgentServerURL = "https://solidping.io"

// applyAgentDefaults makes SP_NODE_ROLE=agent implicit: a node given an
// enrollment token or an agent identity (SP_AGENT_KEYS) is a deported agent
// unless a role was chosen explicitly (an SP_NODE_ROLE value, or a node.role
// other than the default in config.yml). An agent with no SP_AGENT_SERVER_URL
// connects to DefaultAgentServerURL.
func applyAgentDefaults(cfg *Config, envRole string) {
	hasAgentCredentials := cfg.Agent.EnrollmentToken != "" || cfg.Agent.Keys != ""
	if envRole == "" && cfg.Node.Role == NodeRoleAll && hasAgentCredentials {
		cfg.Node.Role = NodeRoleAgent
	}

	if roles, err := ParseNodeRoles(cfg.Node.Role); err == nil && roles.Has(NodeRoleAgent) && cfg.Agent.ServerURL == "" {
		cfg.Agent.ServerURL = DefaultAgentServerURL
	}
}

func applyAgentEnv(cfg *AgentConfig) {
	if v := os.Getenv("SP_AGENT_SERVER_URL"); v != "" {
		cfg.ServerURL = v
	}

	if v := os.Getenv("SP_AGENT_ENROLLMENT_TOKEN"); v != "" {
		cfg.EnrollmentToken = v
	}

	if v := os.Getenv("SP_AGENT_KEYS_FILE"); v != "" {
		cfg.KeysFile = v
	}

	if v := os.Getenv("SP_AGENT_KEYS"); v != "" {
		cfg.Keys = v
	}

	if v := os.Getenv("SP_AGENT_NAME"); v != "" {
		cfg.Name = v
	}

	applyAgentRegionKeysEnv(cfg)

	if v := os.Getenv("SP_AGENT_PRINT_KEYS"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.PrintKeys = b
		}
	}

	if v := os.Getenv("SP_AGENT_DISCOVERY_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.DiscoveryEnabled = b
		}
	}

	if v := os.Getenv("SP_AGENT_CHECK_DISCOVERY_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.CheckDiscoveryDisabled = !b
		}
	}

	applyAgentSecurityEnv(cfg)

	if v := os.Getenv("SP_AGENT_DISCOVERY_CIDRS"); v != "" {
		cfg.DiscoveryCIDRs = nil

		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				cfg.DiscoveryCIDRs = append(cfg.DiscoveryCIDRs, part)
			}
		}
	}
}

// applyAgentRegionKeysEnv reads SP_AGENT_REGION_KEYS (comma-separated) and
// SP_AGENT_REGION_KEYS_FILE (spec 2026-11-08-01).
func applyAgentRegionKeysEnv(cfg *AgentConfig) {
	if v := os.Getenv("SP_AGENT_REGION_KEYS"); v != "" {
		cfg.RegionKeys = nil

		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				cfg.RegionKeys = append(cfg.RegionKeys, part)
			}
		}
	}

	if v := os.Getenv("SP_AGENT_REGION_KEYS_FILE"); v != "" {
		cfg.RegionKeysFile = v
	}
}

// applyDemoEnv reads the multi-word SP_DEMO_* knobs. koanf's env loader
// collapses every underscore in an SP_*-prefixed name to a dot, so
// SP_DEMO_ORG_SLUG would bind `demo.org.slug` and never reach the
// `org_slug` koanf tag — the same trap documented for SP_RUN_MODE and the
// entitlements caps.
//
// An unparseable duration is IGNORED rather than zeroing the field: a typo in
// SP_DEMO_CHECK_TTL must not silently turn "delete checks after an hour" into
// "delete checks immediately".
func applyDemoEnv(cfg *DemoConfig, runMode string) {
	if v := os.Getenv("SP_DEMO_ENABLED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Enabled = b
		}
	}

	if v := os.Getenv("SP_DEMO_ORG_SLUG"); v != "" {
		cfg.OrgSlug = v
	}

	if v := os.Getenv("SP_DEMO_EMAIL"); v != "" {
		cfg.Email = v
	}

	if v := os.Getenv("SP_DEMO_PASSWORD"); v != "" {
		cfg.Password = v
	}

	if v := os.Getenv("SP_DEMO_CHECK_TTL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.CheckTTL = d
		}
	}

	if v := os.Getenv("SP_DEMO_CLEANUP_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.CleanupInterval = d
		}
	}

	// Test mode runs the demo unconditionally so the E2E suite can exercise
	// the login button, the banner and the read-only refusals without a second
	// server configuration. Deliberately LAST, so it is a floor and not an
	// override: SP_RUN_MODE=test cannot turn the demo OFF, and the
	// slug/email/password an E2E run sets are still honored.
	if runMode == runModeTest {
		cfg.Enabled = true
	}
}

// applyAuthEnv reads the multi-word SP_AUTH_* token-lifetime knobs koanf's
// env loader cannot bind (it collapses underscores to dots, so
// SP_AUTH_ACCESS_TOKEN_EXPIRY would map to auth.access.token.expiry and miss
// the snake_case koanf tag "access_token_expiry"). Used by
// e2e/session-continuity.spec.ts and similar manual test setups that need a
// short-lived access/refresh token without touching the YAML config. See
// project_koanf_env_quirk.
// applyAppRedirectURIsEnv binds SP_AUTH_APP_REDIRECT_URIS (comma separated)
// to auth.app_redirect_uris (spec 2026-12-18-01).
func applyAppRedirectURIsEnv(cfg *AuthConfig) {
	raw := strings.TrimSpace(os.Getenv("SP_AUTH_APP_REDIRECT_URIS"))
	if raw == "" {
		return
	}

	cfg.AppRedirectURIs = nil

	for entry := range strings.SplitSeq(raw, ",") {
		if entry = strings.TrimSpace(entry); entry != "" {
			cfg.AppRedirectURIs = append(cfg.AppRedirectURIs, entry)
		}
	}
}

// applySigningKeyRotationEnv reads SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL; an invalid or
// negative value is ignored.
func applySigningKeyRotationEnv(cfg *AuthConfig) {
	if v := os.Getenv("SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 0 {
			cfg.SigningKeyRotationInterval = d
		}
	}
}

func applyAuthEnv(cfg *AuthConfig) {
	applySigningKeyRotationEnv(cfg)
	if v := os.Getenv("SP_AUTH_ACCESS_TOKEN_EXPIRY"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.AccessTokenExpiry = d
		}
	}
	if v := os.Getenv("SP_AUTH_REFRESH_TOKEN_EXPIRY"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.RefreshTokenExpiry = d
		}
	}
	// auth.impersonation_enabled: koanf would map the env var to
	// auth.impersonation.enabled and bind nothing.
	if v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv("SP_AUTH_IMPERSONATION_ENABLED"))); err == nil {
		cfg.ImpersonationEnabled = v
	}
	// auth.app_redirect_uris: same snake_case reason.
	applyAppRedirectURIsEnv(cfg)
	// auth.require_two_factor: same snake_case reason.
	if v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(EnvAuthRequireTwoFactor))); err == nil {
		cfg.RequireTwoFactor = v
	}
	// auth.auto_personal_org: tri-state, unset keeps the mode default.
	if raw := strings.TrimSpace(os.Getenv(EnvAuthAutoPersonalOrg)); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			cfg.AutoPersonalOrg = &v
		} else {
			slog.Warn("Ignoring unparseable "+EnvAuthAutoPersonalOrg, "value", raw, "error", err)
		}
	}
	// auth.local_login_enabled (spec 2026-11-21-02).
	if v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(EnvLocalLoginEnabled))); err == nil {
		cfg.LocalLoginEnabled = v
	}
	// auth.admin_email: SP_ADMIN_EMAIL is the documented short name.
	if v := strings.TrimSpace(os.Getenv("SP_AUTH_ADMIN_EMAIL")); v != "" {
		cfg.AdminEmail = v
	}
	if v := strings.TrimSpace(os.Getenv("SP_ADMIN_EMAIL")); v != "" {
		cfg.AdminEmail = v
	}
	// auth.admin_password: SP_ADMIN_PASSWORD is the documented short name.
	// Not trimmed: a password is taken byte for byte.
	if v := os.Getenv("SP_AUTH_ADMIN_PASSWORD"); v != "" {
		cfg.AdminPassword = v
	}
	if v := os.Getenv("SP_ADMIN_PASSWORD"); v != "" {
		cfg.AdminPassword = v
	}
}

// applyServerEnv reads multi-word SP_SERVER_* keys that koanf's env loader
// cannot bind (it collapses underscores to dots, so server.docs_host would
// become server.docs.host). docs_host accepts SP_SERVER_DOCS_HOST and the
// shorter documented SP_DOCS_HOST. See project_koanf_env_quirk.
func applyServerEnv(cfg *ServerConfig) {
	if v := os.Getenv("SP_SERVER_DOCS_HOST"); v != "" {
		cfg.DocsHost = v
	} else if v := os.Getenv("SP_DOCS_HOST"); v != "" {
		cfg.DocsHost = v
	}

	if v := os.Getenv("SP_SERVER_CUSTOM_DOMAIN_CNAME_TARGET"); v != "" {
		cfg.CustomDomainCNAMETarget = v
	} else if v := os.Getenv("SP_CUSTOM_DOMAIN_CNAME_TARGET"); v != "" {
		cfg.CustomDomainCNAMETarget = v
	}

	if v := os.Getenv("SP_SERVER_CUSTOM_DOMAIN_CNAME_MODE"); v != "" {
		cfg.CustomDomainCNAMEMode = v
	} else if v := os.Getenv("SP_CUSTOM_DOMAIN_CNAME_MODE"); v != "" {
		cfg.CustomDomainCNAMEMode = v
	}

	// Literal os.Getenv calls, like every other pair above: the registry guard
	// in envvars_test.go scans this file for them, so a name read through a
	// variable would slip past both the guard and the startup env check.
	if v := os.Getenv("SP_SERVER_EXIT_WITH_PARENT"); v != "" {
		cfg.ExitWithParent = v == envTrue || v == "1"
	} else if v := os.Getenv("SP_EXIT_WITH_PARENT"); v != "" {
		cfg.ExitWithParent = v == envTrue || v == "1"
	}

	if v := os.Getenv("SP_SERVER_CORS_ALLOWED_ORIGINS"); v != "" {
		cfg.CORSAllowedOrigins = splitAndTrim(v)
	} else if v := os.Getenv("SP_CORS_ALLOWED_ORIGINS"); v != "" {
		cfg.CORSAllowedOrigins = splitAndTrim(v)
	}
}

// applyACMEEnv reads the multi-word SP_ACME_* keys koanf's env loader cannot
// bind (it collapses underscores to dots, so acme.ca_url would become
// acme.ca.url). acme.enabled and acme.email are single-word and are bound by
// the auto loader. See project_koanf_env_quirk.
func applyACMEEnv(cfg *ACMEConfig) {
	if v := os.Getenv("SP_ACME_CA_URL"); v != "" {
		cfg.CAURL = v
	}

	if v := os.Getenv("SP_ACME_LISTEN_HTTP"); v != "" {
		cfg.ListenHTTP = v
	}

	if v := os.Getenv("SP_ACME_LISTEN_HTTPS"); v != "" {
		cfg.ListenHTTPS = v
	}

	// Literal os.Getenv calls rather than a loop over a slice of names: the
	// registry guard in envvars_test.go scans this file for them, so a name read
	// indirectly would slip past both the guard and the startup env check.
	if v := os.Getenv("SP_ACME_PROXY_PROTOCOL"); v != "" {
		cfg.ProxyProtocol = v == envTrue || v == "1"
	}

	if v := os.Getenv("SP_ACME_PROXY_PROTOCOL_TRUSTED_CIDRS"); v != "" {
		cfg.ProxyProtocolTrustedCIDRs = splitAndTrim(v)
	}

	if v := os.Getenv("SP_ACME_FALLBACK_UPSTREAM_HTTPS"); v != "" {
		cfg.FallbackUpstreamHTTPS = v
	}

	if v := os.Getenv("SP_ACME_FALLBACK_UPSTREAM_HTTP"); v != "" {
		cfg.FallbackUpstreamHTTP = v
	}

	if v := os.Getenv("SP_ACME_FALLBACK_UPSTREAM_PROXY_PROTOCOL"); v != "" {
		cfg.FallbackUpstreamProxyProtocol = v == envTrue || v == "1"
	}
}

// splitAndTrim turns a comma-separated env value into a slice, dropping empty
// entries so a trailing comma or a stray space cannot become a "" CIDR.
func splitAndTrim(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))

	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}

	return out
}

// applyEncryptionEnv reads the multi-word SP_ENCRYPTION_* knobs koanf's env
// loader cannot bind: it collapses every underscore after the SP_ prefix to a
// dot, so SP_ENCRYPTION_MASTER_KEY arrives as "encryption.master.key" and never
// reaches the snake_case koanf tag "master_key".
//
// This one is worth more than the usual quirk. Without it the credentials
// service silently stays in disabled mode and stores secrets in PLAINTEXT,
// while its own remediation message tells the operator to set exactly the
// variable that does not bind — envcheck's package doc named
// SP_ENCRYPTION_MASTER_KEY as the standing example of a documented-but-unbound
// name. Setting it now does what the message always promised.
//
// AutoMigrate defaults to true, so supplying a key also encrypts rows still in
// plaintext at the next start. Rows encrypted under a key that is no longer
// available stay unreadable — a different key cannot recover them, and only the
// original one can.
func applyEncryptionEnv(cfg *EncryptionConfig) {
	// Literal os.Getenv calls rather than a loop over a slice of names: the
	// registry guard in envvars_test.go scans this file for them, so a name read
	// indirectly would slip past both the guard and the startup env check.
	if v := os.Getenv("SP_ENCRYPTION_MASTER_KEY"); v != "" {
		cfg.MasterKey = v
	}

	if v := os.Getenv("SP_ENCRYPTION_MASTER_KEY_FILE"); v != "" {
		cfg.MasterKeyFile = v
	}

	if v := os.Getenv("SP_ENCRYPTION_MASTER_KEY_PREVIOUS"); v != "" {
		cfg.MasterKeyPrevious = v
	}

	if v := os.Getenv("SP_ENCRYPTION_MASTER_KEY_PREVIOUS_FILE"); v != "" {
		cfg.MasterKeyPreviousFile = v
	}

	if v := os.Getenv("SP_ENCRYPTION_AUTO_MIGRATE"); v != "" {
		cfg.AutoMigrate = v == envTrue || v == "1"
	}

	if v := os.Getenv("SP_ENCRYPTION_GENERATE_KEY"); v != "" {
		cfg.GenerateKey = v == envTrue || v == "1"
	}
}

// applyWorkerPoolEnv reads the worker-pool knobs koanf's env loader cannot
// bind: SP_SERVER_CHECK_WORKER_NB would arrive as server.check.worker.nb while
// the field lives at server.check_worker.nb. An unparseable value is logged and
// ignored. 0 keeps its meaning (runners disabled).
func applyWorkerPoolEnv(cfg *Config) {
	if v := os.Getenv("SP_SERVER_CHECK_WORKER_NB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Server.CheckWorker.Nb = n
		} else {
			slog.Warn("Ignoring invalid SP_SERVER_CHECK_WORKER_NB", "value", v)
		}
	}

	if v := os.Getenv("SP_SERVER_JOB_WORKER_NB"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Server.JobWorker.Nb = n
		} else {
			slog.Warn("Ignoring invalid SP_SERVER_JOB_WORKER_NB", "value", v)
		}
	}

	if v := os.Getenv("SP_SERVER_CHECK_WORKER_FETCH_MAX_AHEAD"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Server.CheckWorker.FetchMaxAhead = d
		} else {
			slog.Warn("Ignoring invalid SP_SERVER_CHECK_WORKER_FETCH_MAX_AHEAD", "value", v)
		}
	}
}

// applySchedulingEnv reads the multi-word SP_SCHEDULING_* knobs koanf's env
// loader cannot bind (it collapses underscores to dots and would miss the
// snake_case koanf tags like "slow_cost_threshold_ms"). These override the
// defaults set in Load — cost deprioritization and the slow lane are on by
// default; tier weighting and the cost-aware timeout remain opt-in at 0. See
// project_koanf_env_quirk.
func applySchedulingEnv(cfg *SchedulingConfig) {
	parseFloat := func(env string, dst *float64) {
		if v := os.Getenv(env); v != "" {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				*dst = f
			}
		}
	}

	parseFloat("SP_SCHEDULING_SLOW_THRESHOLD_MS", &cfg.SlowThresholdMs)
	parseFloat("SP_SCHEDULING_CHECK_TIMEOUT_MS", &cfg.CheckTimeoutMs)
	parseFloat("SP_SCHEDULING_TIER_CREDIT_SECONDS", &cfg.TierCreditSeconds)
	parseFloat("SP_SCHEDULING_TIER_CREDIT_MAX_SECONDS", &cfg.TierCreditMaxSeconds)
	parseFloat("SP_SCHEDULING_COST_TIMEOUT_FACTOR", &cfg.CostTimeoutFactor)
	parseFloat("SP_SCHEDULING_COST_TIMEOUT_FLOOR_MS", &cfg.CostTimeoutFloorMs)
	parseFloat("SP_SCHEDULING_LANE_SLOW_THRESHOLD_MS", &cfg.LaneSlowThresholdMs)
	parseFloat("SP_SCHEDULING_LANE_FAST_THRESHOLD_MS", &cfg.LaneFastThresholdMs)
	if v := os.Getenv("SP_SCHEDULING_FAST_LANE_RESERVED"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.FastLaneReserved = n
		}
	}

	parseFloat("SP_SCHEDULING_BULK_SLICE_BUDGET_MS", &cfg.BulkSliceBudgetMs)

	if v := os.Getenv("SP_SCHEDULING_BULK_LANE_MAX"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.BulkLaneMax = n
		}
	}

	if v := os.Getenv("SP_SCHEDULING_REVIEW_APPLY_SPREAD"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.ReviewApplySpread = b
		}
	}

	parseFloat("SP_SCHEDULING_REVIEW_PEAK_RATIO", &cfg.ReviewPeakRatio)
	parseFloat("SP_SCHEDULING_REVIEW_MAX_MOVES_PERCENT", &cfg.ReviewMaxMovesPercent)
}

// Audit-trail defaults (spec 2026-08-21-09). Named constants rather than bare
// literals because the job, the folder and the config validator must all agree
// on them.
const (
	// DefaultAuditRetentionDays is one year of audit history.
	DefaultAuditRetentionDays = 365
	// DefaultAuditRetentionMaxDays is the highest retention an organization may
	// set by default: three years (spec 2026-12-16-32).
	DefaultAuditRetentionMaxDays = 1095
	// DefaultDemoOrgSlug is the slug of the shared public-demo organization.
	DefaultDemoOrgSlug = "demo"
	// DefaultDemoEmail is the shared public-demo account.
	DefaultDemoEmail = "demo@solidping.io"
	// DefaultDemoPassword is the shared public-demo password. It is PUBLIC by
	// design — it is served on /api/v1/config and shown on the login page —
	// so a short, memorable value is correct here, not a weakness.
	DefaultDemoPassword = "demo"
	// DefaultDemoCheckTTL is how long a visitor-created demo check survives.
	DefaultDemoCheckTTL = time.Hour
	// DefaultDemoCleanupInterval is how often the demo cleanup job runs.
	DefaultDemoCleanupInterval = 30 * time.Minute
	// DefaultAuditFailedLoginFoldWindowMinutes is the failed-login fold window.
	DefaultAuditFailedLoginFoldWindowMinutes = 10
	// DefaultAuditFailedLoginMaxPerOrgPerHour is the per-org hourly ceiling on
	// newly created auth.login_failed events.
	DefaultAuditFailedLoginMaxPerOrgPerHour = 60
)

// EnvAuditRetentionMaxDays overrides AuditConfig.RetentionMaxDays.
const EnvAuditRetentionMaxDays = "SP_AUDIT_RETENTION_MAX_DAYS"

// applyAuditEnv reads the multi-word SP_AUDIT_* knobs koanf's env loader cannot
// bind (it would map SP_AUDIT_CAPTURE_IP to audit.capture.ip and miss the
// snake_case koanf tag "capture_ip"). See project_koanf_env_quirk.
//
// capture_ip is the one knob here with a security/privacy meaning, so it is
// parsed strictly: only an explicitly parseable boolean moves it, and an
// unparseable value leaves the default alone rather than silently reading as
// false and turning IP capture off by accident.
func applyAuditEnv(cfg *AuditConfig) {
	if v := os.Getenv("SP_AUDIT_CAPTURE_IP"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.CaptureIP = b
		} else {
			slog.Warn("Ignoring unparseable SP_AUDIT_CAPTURE_IP; keeping current setting",
				"value", v, "captureIp", cfg.CaptureIP)
		}
	}

	// 0 and negatives are meaningful ("keep forever"), so envInt (which returns
	// 0 for unset, "0" and garbage alike) cannot be used here.
	if v := strings.TrimSpace(os.Getenv("SP_AUDIT_RETENTION_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.RetentionDays = n
		} else {
			slog.Warn("Ignoring unparseable SP_AUDIT_RETENTION_DAYS; keeping current setting",
				"value", v, "retentionDays", cfg.RetentionDays)
		}
	}

	if v := strings.TrimSpace(os.Getenv(EnvAuditRetentionMaxDays)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.RetentionMaxDays = n
		} else {
			slog.Warn("Ignoring unparseable "+EnvAuditRetentionMaxDays+"; keeping current setting",
				"value", v, "retentionMaxDays", cfg.RetentionMaxDays)
		}
	}

	if n := envInt("SP_AUDIT_FAILED_LOGIN_FOLD_WINDOW_MINUTES"); n > 0 {
		cfg.FailedLoginFoldWindowMinutes = n
	}

	if n := envInt("SP_AUDIT_FAILED_LOGIN_MAX_PER_ORG_PER_HOUR"); n > 0 {
		cfg.FailedLoginMaxPerOrgPerHour = n
	}

	applyAuditSyslogEnv(&cfg.Syslog)
}

// applyAuditSyslogEnv binds the multi-word SP_AUDIT_SYSLOG_* keys koanf's env
// loader cannot reach (SP_AUDIT_SYSLOG_CA_FILE would land on
// audit.syslog.ca.file). The single-word ones bind through koanf.
func applyAuditSyslogEnv(cfg *AuditSyslogConfig) {
	for name, field := range map[string]*string{
		EnvAuditSyslogCAFile:         &cfg.CAFile,
		EnvAuditSyslogClientCertFile: &cfg.ClientCertFile,
		EnvAuditSyslogClientKeyFile:  &cfg.ClientKeyFile,
		EnvAuditSyslogServerName:     &cfg.ServerName,
		EnvAuditSyslogAppName:        &cfg.AppName,
	} {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			*field = v
		}
	}
}

// The multi-word SP_AUDIT_SYSLOG_* variables bound by applyAuditSyslogEnv.
const (
	EnvAuditSyslogCAFile         = "SP_AUDIT_SYSLOG_CA_FILE"
	EnvAuditSyslogClientCertFile = "SP_AUDIT_SYSLOG_CLIENT_CERT_FILE"
	EnvAuditSyslogClientKeyFile  = "SP_AUDIT_SYSLOG_CLIENT_KEY_FILE"
	EnvAuditSyslogServerName     = "SP_AUDIT_SYSLOG_SERVER_NAME"
	EnvAuditSyslogAppName        = "SP_AUDIT_SYSLOG_APP_NAME"
)

// applyProfilerEnv reads the multi-word SP_PROFILER_* knobs koanf's env loader
// cannot bind (it would map them to profiler.block.rate / profiler.mutex.fraction
// and miss the snake_case koanf tags "block_rate" / "mutex_fraction"). Both are
// opt-in profiling-session levers with runtime cost; default 0 = off. See
// project_koanf_env_quirk.
func applyProfilerEnv(cfg *ProfilerConfig) {
	if v := os.Getenv("SP_PROFILER_BLOCK_RATE"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.BlockRate = n
		}
	}
	if v := os.Getenv("SP_PROFILER_MUTEX_FRACTION"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MutexFraction = n
		}
	}
}

// applyNodeRolePoolDefaults swaps in a smaller pool ceiling for checks/jobs
// nodes, unless config.yml or config.local.yml already set an explicit value
// (detected by the pool fields no longer matching the api/all struct-literal
// defaults). Must run after cfg is unmarshaled (cfg.Node.Role is only known
// then) and before applyDatabasePoolEnv, so SP_DB_MAX_OPEN_CONNS /
// SP_DB_MAX_IDLE_CONNS still win over the role default for any role. See
// spec 2026-07-05-09 (D1): a checks/jobs node only runs batched polling loops
// and is typically deployed as several replicas sharing one Postgres role, so
// an API-sized pool per replica saturates the role's connection limit fast.
//
// The rule is expressed on the parsed role set: shrink only for a node that
// runs checks and/or jobs but does NOT serve the API. That is byte-identical to
// the historic exact-string test for every single-value role ("checks"/"jobs"
// shrink; "all"/"api"/"agent"/anything invalid do not), and gives the
// multi-value forms the obvious answer — "api,jobs" keeps the API-sized pool,
// "checks,jobs" gets the worker-sized one.
func applyNodeRolePoolDefaults(cfg *DatabaseConfig, nodeRole string) {
	roles, err := ParseNodeRoles(nodeRole)
	if err != nil {
		return // invalid values are rejected by Validate(); never guess a pool here
	}

	runsWorkerLoops := roles.Runs(NodeRoleChecks) || roles.Runs(NodeRoleJobs)
	if roles.Runs(NodeRoleAPI) || !runsWorkerLoops {
		return
	}

	if cfg.MaxOpenConns == dbPoolMaxOpenConnsDefault {
		cfg.MaxOpenConns = dbPoolMaxOpenConnsChecksDefault
	}

	if cfg.MaxIdleConns == dbPoolMaxIdleConnsDefault {
		cfg.MaxIdleConns = dbPoolMaxIdleConnsChecksDefault
	}
}

// applyDatabasePoolEnv reads the multi-word SP_DB_*_CONNS / SP_DB_CONN_MAX_LIFETIME /
// SP_DB_CONN_MAX_IDLE_TIME knobs koanf's env loader cannot bind (it would collapse
// the underscores to dots and miss the snake_case koanf tags). See
// project_koanf_env_quirk. Runs after applyNodeRolePoolDefaults so these always
// take precedence over the role-based default, for any node role.
func applyDatabasePoolEnv(cfg *DatabaseConfig) {
	if v := os.Getenv("SP_DB_MAX_OPEN_CONNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxOpenConns = n
		}
	}
	if v := os.Getenv("SP_DB_MAX_IDLE_CONNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.MaxIdleConns = n
		}
	}
	if v := os.Getenv("SP_DB_CONN_MAX_LIFETIME"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.ConnMaxLifetime = d
		}
	}
	if v := os.Getenv("SP_DB_READ_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.ReadTimeout = d
		}
	}
	if v := os.Getenv("SP_DB_CONN_MAX_IDLE_TIME"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.ConnMaxIdleTime = d
		}
	}
}

// applyDBSlowQueryEnv reads the multi-word SP_DB_SLOW_QUERY_THRESHOLD knob
// koanf's env loader cannot bind (it would collapse the underscores to dots
// and miss the snake_case koanf tag "slow_query_threshold"). See
// project_koanf_env_quirk, mirroring applyDatabasePoolEnv.
func applyDBSlowQueryEnv(cfg *DatabaseConfig) {
	if v := os.Getenv("SP_DB_SLOW_QUERY_THRESHOLD"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.SlowQueryThreshold = d
		}
	}
}

// applyMigrationGuardModeEnv reads the multi-word SP_DB_MIGRATION_GUARD_MODE
// knob koanf's env loader cannot bind (it would collapse the underscores to
// dots and miss the snake_case koanf tag "migration_guard_mode"). Validation
// of the value happens in validateDatabaseConfig, not here — an invalid value
// is left in place so Validate reports it rather than being silently dropped.
// See project_koanf_env_quirk.
func applyMigrationGuardModeEnv(cfg *DatabaseConfig) {
	if v := os.Getenv("SP_DB_MIGRATION_GUARD_MODE"); v != "" {
		cfg.MigrationGuardMode = v
	}
}

// applyRuntimeEnv reads the multi-word SP_RUNTIME_* knobs koanf's env loader
// cannot bind (it would collapse the underscores to dots and miss the snake_case
// koanf tags "memory_limit" / "auto_memory_limit" / "memory_limit_ratio" /
// "gc_percent"). See project_koanf_env_quirk.
func applyRuntimeEnv(cfg *RuntimeConfig) {
	if v := os.Getenv("SP_RUNTIME_MEMORY_LIMIT"); v != "" {
		cfg.MemoryLimit = v
	}
	if v := os.Getenv("SP_RUNTIME_AUTO_MEMORY_LIMIT"); v != "" {
		cfg.AutoMemoryLimit = v == envTrue || v == "1"
	}
	if v := os.Getenv("SP_RUNTIME_MEMORY_LIMIT_RATIO"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			cfg.MemoryLimitRatio = f
		}
	}
	if v := os.Getenv("SP_RUNTIME_GC_PERCENT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.GCPercent = n
		}
	}
}

// applyFileStorageEnv reads SP_FILESTORAGE_LOCAL_ROOT and SP_FILESTORAGE_S3_*
// into cfg. koanf's env loader collapses every underscore in SP_*-prefixed
// names to a dot, so it would map these to filestorage.local.root /
// filestorage.s3.bucket etc. and miss the snake_case koanf tags ("local_root",
// "s3_bucket", ...). Reading them here makes both backends env-configurable for
// containerized self-hosters.
//
// SP_FILESTORAGE_TYPE is deliberately absent: it is a single-word key, so
// koanf's collapse maps it straight onto the "type" tag already.
func applyFileStorageEnv(cfg *FileStorageConfig) {
	// The local root matters most in containers: left at its default it points
	// at ./data/files inside the image, so unless that path is a mounted
	// volume every upload dies with the container — silently, since nothing
	// fails until a later read.
	if v := os.Getenv("SP_FILESTORAGE_LOCAL_ROOT"); v != "" {
		cfg.LocalRoot = v
	}
	if v := os.Getenv("SP_FILESTORAGE_S3_BUCKET"); v != "" {
		cfg.S3Bucket = v
	}
	if v := os.Getenv("SP_FILESTORAGE_S3_REGION"); v != "" {
		cfg.S3Region = v
	}
	if v := os.Getenv("SP_FILESTORAGE_S3_PREFIX"); v != "" {
		cfg.S3Prefix = v
	}
	if v := os.Getenv("SP_FILESTORAGE_S3_ENDPOINT"); v != "" {
		cfg.S3Endpoint = v
	}
	if v := os.Getenv("SP_FILESTORAGE_S3_USE_PATH_STYLE"); v == envTrue || v == "1" {
		cfg.S3UsePathStyle = true
	}
	if v := os.Getenv("SP_FILESTORAGE_S3_ACCESS_KEY"); v != "" {
		cfg.S3AccessKey = v
	}
	if v := os.Getenv("SP_FILESTORAGE_S3_SECRET_KEY"); v != "" {
		cfg.S3SecretKey = v
	}
}

// applyWebPushEnv reads SP_WEBPUSH_* into cfg. koanf's env loader collapses
// every underscore in SP_*-prefixed names to a dot, so it maps
// SP_WEBPUSH_VAPID_PUBLIC_KEY to webpush.vapid.public.key instead of
// webpush.vapid_public_key, missing the snake_case koanf tags.
func applyWebPushEnv(cfg *WebPushConfig) {
	if v := os.Getenv("SP_WEBPUSH_VAPID_PUBLIC_KEY"); v != "" {
		cfg.VAPIDPublicKey = v
	}

	if v := os.Getenv("SP_WEBPUSH_VAPID_PRIVATE_KEY"); v != "" {
		cfg.VAPIDPrivateKey = v
	}

	if v := os.Getenv("SP_WEBPUSH_SUBJECT"); v != "" {
		cfg.Subject = v
	}

	// The VAPID "sub" claim is required by some push services (e.g. Firefox's
	// Mozilla push service returns 403 when it is absent). Default to the
	// SolidPing landing page; self-hosted operators can override via
	// SP_WEBPUSH_SUBJECT.
	if cfg.Subject == "" {
		cfg.Subject = "https://solidping.io"
	}

	if v := os.Getenv("SP_WEBPUSH_ENABLED"); v == envTrue || v == "1" {
		cfg.Enabled = true
	}
}

// applyAPNSEnv reads SP_APNS_* into cfg: like SP_WEBPUSH_*, these names have
// snake_case koanf tags that the env loader cannot reach.
func applyAPNSEnv(cfg *APNSConfig) {
	if v := os.Getenv("SP_APNS_PRIVATE_KEY"); v != "" {
		cfg.PrivateKey = v
	}

	if v := os.Getenv("SP_APNS_KEY_ID"); v != "" {
		cfg.KeyID = v
	}

	if v := os.Getenv("SP_APNS_TEAM_ID"); v != "" {
		cfg.TeamID = v
	}
}

// DefaultUsageURL is where the daily anonymous usage ping goes.
const DefaultUsageURL = "https://usage.solidping.io/v1/solidping/pings"

// EnvUsageOptOut is the operator opt-out of the daily usage ping. Environment
// only, deliberately: there is no UI switch and no config key.
const EnvUsageOptOut = "SP_I_USE_BUT_DONT_WANT_TO_HELP"

// UsageConfig configures the daily anonymous usage ping.
type UsageConfig struct {
	// Disabled is set by SP_I_USE_BUT_DONT_WANT_TO_HELP (read by hand).
	Disabled bool `koanf:"-"`
	// URL is the receiver (SP_USAGE_URL).
	URL string `koanf:"url"`
}

// applyUsageEnv reads the opt-out. It never fails open: a non-empty value that
// is not a boolean disables the ping too.
func applyUsageEnv(cfg *UsageConfig) {
	v := strings.TrimSpace(os.Getenv(EnvUsageOptOut))
	if v == "" {
		return
	}

	parsed, err := strconv.ParseBool(v)
	cfg.Disabled = err != nil || parsed
}

// applyPostHogEnv reads SP_POSTHOG_* into cfg. posthog.enabled and posthog.host
// are koanf-reachable (single-word segments) and already bound by the env
// provider, but posthog.project_api_key / posthog.personal_api_key have
// snake_case segments that koanf's underscore→dot collapsing can never reach,
// so they are read by hand here. Keep in sync with manualReaderPlatformEnvVars.
func applyPostHogEnv(cfg *PostHogConfig) {
	if v := os.Getenv("SP_POSTHOG_PROJECT_API_KEY"); v != "" {
		cfg.ProjectAPIKey = strings.TrimSpace(v)
	}

	if v := os.Getenv("SP_POSTHOG_PERSONAL_API_KEY"); v != "" {
		cfg.PersonalAPIKey = strings.TrimSpace(v)
	}

	if v := strings.TrimSpace(os.Getenv("SP_POSTHOG_REQUIRE_CONSENT")); v != "" {
		if parsed, err := strconv.ParseBool(v); err == nil {
			cfg.RequireConsent = parsed
		}
	}
}

// Sentry environment defaults. An operator who sets only SP_SENTRY_DSN used to
// get events with an empty `environment`, which makes the Sentry UI unable to
// separate a developer's laptop from production — the one split that matters
// there. Deriving it from the run mode means no event is ever
// environment-less.
const (
	runModeTest = "test"

	// SentryEnvironmentTest is the default Sentry environment under
	// SP_RUN_MODE=test.
	SentryEnvironmentTest = "test"
	// SentryEnvironmentProduction is the default Sentry environment otherwise.
	SentryEnvironmentProduction = "production"
)

// RunModeProduction names the default run mode, the one an unset SP_RUN_MODE
// selects. RunMode stays empty in that case; this is only its display name.
const RunModeProduction = "production"

// RunModeName returns the effective run mode for logs: the configured mode, or
// RunModeProduction when none is set.
func (c *Config) RunModeName() string {
	if c.RunMode == "" {
		return RunModeProduction
	}

	return c.RunMode
}

// applySentryEnvironmentDefault fills sentry.environment when the operator left
// it unset. Explicit configuration always wins: this runs after config.yml and
// the SP_SENTRY_ENVIRONMENT env binding have both been folded in, and only
// assigns to an empty value.
func applySentryEnvironmentDefault(cfg *Config) {
	if cfg.Sentry.Environment != "" {
		return
	}

	if cfg.RunMode == runModeTest {
		cfg.Sentry.Environment = SentryEnvironmentTest

		return
	}

	cfg.Sentry.Environment = SentryEnvironmentProduction
}

// applySentryEnv reads SP_SENTRY_* into cfg. sentry.dsn / sentry.environment /
// sentry.debug are koanf-reachable (single-word segments) and already bound by
// the env provider, but sentry.traces_sample_rate has a snake_case segment
// that koanf's underscore→dot collapsing can never reach, so it is read by
// hand here. Keep in sync with manualReaderPlatformEnvVars.
//
// Do NOT read SP_SENTRY_DSN / SP_SENTRY_ENVIRONMENT / SP_SENTRY_DEBUG here —
// re-reading them by hand would change their precedence against config.yml.
func applySentryEnv(cfg *SentryConfig) {
	v := os.Getenv("SP_SENTRY_TRACES_SAMPLE_RATE")
	if v == "" {
		return
	}

	rate, err := strconv.ParseFloat(v, 64)
	if err != nil {
		// Malformed input: leave the existing value, matching the fail-open
		// convention of the other manual numeric readers (e.g.
		// applyDatabasePoolEnv, applyJobsEnv).
		return
	}

	if rate < 0.0 || rate > 1.0 {
		// Out of range is an operator error, not something to clamp
		// silently — Sentry itself treats >1 as 1 without complaint, which
		// would hide the mistake. Reject and keep the existing value.
		return
	}

	cfg.TracesSampleRate = rate
}

// SP_WHATSAPP_* environment variable names. Declared once and referenced from
// both the manual reader below and the RecognizedEnvVars list in envvars.go, so
// the two can never drift apart.
const (
	EnvWhatsAppAccessToken        = "SP_WHATSAPP_ACCESS_TOKEN"
	EnvWhatsAppPhoneNumberID      = "SP_WHATSAPP_PHONE_NUMBER_ID"
	EnvWhatsAppWABAID             = "SP_WHATSAPP_WABA_ID"
	EnvWhatsAppAppSecret          = "SP_WHATSAPP_APP_SECRET"
	EnvWhatsAppWebhookVerifyToken = "SP_WHATSAPP_WEBHOOK_VERIFY_TOKEN"
	EnvWhatsAppAPIVersion         = "SP_WHATSAPP_API_VERSION"
	EnvWhatsAppAlertTemplate      = "SP_WHATSAPP_ALERT_TEMPLATE"
	EnvWhatsAppVerifyTemplate     = "SP_WHATSAPP_VERIFY_TEMPLATE"
	EnvWhatsAppTemplateLanguage   = "SP_WHATSAPP_TEMPLATE_LANGUAGE"
	EnvWhatsAppBaseURL            = "SP_WHATSAPP_BASE_URL"
	// EnvEntitlementsWhatsAppRunaway caps outbound WhatsApp messages per org
	// per hour, independently of the billing-driven monthly quota.
	EnvEntitlementsWhatsAppRunaway = "SP_ENTITLEMENTS_WHATSAPP_RUNAWAY_PER_HOUR"
)

// WhatsAppEnvVarNames lists every manually-read SP_WHATSAPP_* name, in the
// order they are bound.
func WhatsAppEnvVarNames() []string {
	return []string{
		EnvWhatsAppAccessToken, EnvWhatsAppPhoneNumberID, EnvWhatsAppWABAID,
		EnvWhatsAppAppSecret, EnvWhatsAppWebhookVerifyToken, EnvWhatsAppAPIVersion,
		EnvWhatsAppAlertTemplate, EnvWhatsAppVerifyTemplate,
		EnvWhatsAppTemplateLanguage, EnvWhatsAppBaseURL,
	}
}

// applyEntitlementsEnv reads the per-org hourly runaway caps. Every key has a
// snake_case segment koanf's env provider cannot reach, so they are read here.
// Keep in sync with manualReaderEnvVars.
func applyEntitlementsEnv(cfg *EntitlementsConfig) {
	if v := envInt("SP_ENTITLEMENTS_SMS_RUNAWAY_PER_HOUR"); v > 0 {
		cfg.SMSRunawayPerHour = v
	}

	if v := envInt("SP_ENTITLEMENTS_CALL_RUNAWAY_PER_HOUR"); v > 0 {
		cfg.CallRunawayPerHour = v
	}

	if v := envInt(EnvEntitlementsWhatsAppRunaway); v > 0 {
		cfg.WhatsAppRunawayPerHour = v
	}

	if v := envInt(EnvEntitlementsTelegramRunaway); v > 0 {
		cfg.TelegramRunawayPerHour = v
	}
}

// applyWhatsAppEnv reads SP_WHATSAPP_* into cfg. Only whatsapp.enabled is
// koanf-reachable (single-word segment); every other key has a snake_case
// segment that koanf's underscore→dot collapsing can never reach
// (SP_WHATSAPP_PHONE_NUMBER_ID would land on whatsapp.phone.number.id), so they
// are read by hand here — the same quirk as rate_limiting and posthog.
// Keep in sync with manualReaderPlatformEnvVars.
func applyWhatsAppEnv(cfg *WhatsAppConfig) {
	targets := []*string{
		&cfg.AccessToken, &cfg.PhoneNumberID, &cfg.WABAID,
		&cfg.AppSecret, &cfg.WebhookVerifyToken, &cfg.APIVersion,
		&cfg.AlertTemplate, &cfg.VerifyTemplate,
		&cfg.TemplateLanguage, &cfg.BaseURL,
	}

	for i, name := range WhatsAppEnvVarNames() {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			*targets[i] = v
		}
	}
}

// SP_TELEGRAM_* environment variable names. Declared once and referenced from
// both the manual reader below and the RecognizedEnvVars list in envvars.go, so
// the two can never drift apart.
const (
	// EnvTelegramEnabled is the tri-state kill switch. Read by hand (see
	// applyTelegramEnabledEnv) even though koanf CAN reach it, because koanf
	// cannot distinguish "unset" from "set to empty" and that distinction is
	// load-bearing here.
	EnvTelegramEnabled = "SP_TELEGRAM_ENABLED"
	// telegramEnabledKoanfPath is the koanf path EnvTelegramEnabled would land
	// on. The env provider deliberately drops it; see the TransformFunc.
	telegramEnabledKoanfPath = "telegram.enabled"

	EnvTelegramBotToken      = "SP_TELEGRAM_BOT_TOKEN"
	EnvTelegramBotUsername   = "SP_TELEGRAM_BOT_USERNAME"
	EnvTelegramWebhookSecret = "SP_TELEGRAM_WEBHOOK_SECRET"
	EnvTelegramBaseURL       = "SP_TELEGRAM_BASE_URL"
	// EnvTelegramLoginEnabled turns on Sign in with Telegram. Read by hand:
	// koanf would collapse it to telegram.login.enabled.
	EnvTelegramLoginEnabled = "SP_TELEGRAM_LOGIN_ENABLED"
	// EnvEntitlementsTelegramRunaway caps outbound Telegram messages per org
	// per hour. There is no monthly quota for Telegram (the channel is free),
	// so this guard is the only bound on a runaway dispatch loop.
	EnvEntitlementsTelegramRunaway = "SP_ENTITLEMENTS_TELEGRAM_RUNAWAY_PER_HOUR"
)

// TelegramEnvVarNames lists every manually-read SP_TELEGRAM_* name, in the
// order they are bound.
func TelegramEnvVarNames() []string {
	return []string{
		EnvTelegramBotToken, EnvTelegramBotUsername,
		EnvTelegramWebhookSecret, EnvTelegramBaseURL,
	}
}

// applyTelegramEnv reads SP_TELEGRAM_* into cfg. Every key here has a
// snake_case segment that koanf's underscore→dot collapsing can never reach
// (SP_TELEGRAM_BOT_TOKEN would land on telegram.bot.token), so they are read by
// hand — the same quirk as rate_limiting, posthog and whatsapp.
//
// telegram.enabled is the exception that koanf COULD reach, but it is dropped
// from the env provider on purpose and read here too; see
// applyTelegramEnabledEnv for why.
// Keep in sync with manualReaderPlatformEnvVars.
func applyTelegramEnv(cfg *TelegramConfig) {
	targets := []*string{
		&cfg.BotToken, &cfg.BotUsername,
		&cfg.WebhookSecret, &cfg.BaseURL,
	}

	for i, name := range TelegramEnvVarNames() {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			*targets[i] = v
		}
	}

	applyTelegramEnabledEnv(cfg)

	if raw := strings.TrimSpace(os.Getenv(EnvTelegramLoginEnabled)); raw != "" {
		if parsed, err := strconv.ParseBool(raw); err == nil {
			cfg.LoginEnabled = parsed
		} else {
			slog.Warn("ignoring unparseable "+EnvTelegramLoginEnabled, "value", raw)
		}
	}
}

// applyTelegramEnabledEnv re-reads SP_TELEGRAM_ENABLED by hand, overriding what
// koanf's env provider already decoded.
//
// telegram.enabled IS koanf-reachable (single-word segment), unlike its
// siblings — but that path cannot tell "unset" from "set to empty": koanf hands
// mapstructure an empty string and the weakly-typed string→bool conversion
// turns it into false, i.e. *Enabled == false. For an ordinary bool that is
// harmless; here nil (auto) versus false (kill switch) is the whole point of
// the tri-state, and false wins over a perfectly valid bot token.
//
// That matters because a bare `SP_TELEGRAM_ENABLED=` line is exactly what a
// dotenv file produces — `set -a; . .env`, `docker run --env-file`, most PaaS
// dotenv importers — so an operator who copied .env.example and filled in only
// the bot token would get Telegram silently and completely off. An empty value
// means "I did not choose", never "off".
//
// An absent variable is left alone so a config-file or default value still
// applies; only an explicitly present one is honored here.
func applyTelegramEnabledEnv(cfg *TelegramConfig) {
	raw, present := os.LookupEnv(EnvTelegramEnabled)
	if !present {
		return
	}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		cfg.Enabled = nil

		return
	}

	parsed, err := strconv.ParseBool(trimmed)
	if err != nil {
		slog.Warn("ignoring unparseable "+EnvTelegramEnabled+
			"; falling back to auto (on iff a bot token is present)",
			"value", trimmed)

		cfg.Enabled = nil

		return
	}

	cfg.Enabled = &parsed
}

// ComputeBugReportEnabled returns true iff a GitHub PAT and repo are configured.
// Used at startup and after a system-parameter reload of app.github.* keys.
func ComputeBugReportEnabled(gh *AppGitHubConfig) bool {
	return gh.IssuesToken != "" && gh.Repo != ""
}

// Validate checks that the configuration is valid and returns an error if not.
func (c *Config) Validate() error {
	if err := validateDatabaseConfig(&c.Database); err != nil {
		return err
	}

	if err := c.validateNodeConfig(); err != nil {
		return err
	}

	// Validate aggregation retention values are positive
	if c.Aggregation.RetentionRaw < 1 ||
		c.Aggregation.RetentionHour < 1 ||
		c.Aggregation.RetentionDay < 1 {
		return fmt.Errorf("%w: raw=%d hour=%d day=%d",
			ErrInvalidAggregationRetention,
			c.Aggregation.RetentionRaw,
			c.Aggregation.RetentionHour,
			c.Aggregation.RetentionDay)
	}

	// Validate deployment mode (empty = self-hosted, set in defaults).
	if c.Deployment.Mode == "" {
		c.Deployment.Mode = DeploymentModeSelfHosted
	}
	if !slices.Contains(ValidDeploymentModes(), c.Deployment.Mode) {
		return fmt.Errorf("%w, got '%s'", ErrInvalidDeploymentMode, c.Deployment.Mode)
	}

	if err := validatePasswordConfig(&c.Auth.Password); err != nil {
		return err
	}

	if err := validateLaneThresholds(&c.Server.Scheduling); err != nil {
		return err
	}

	if err := validateCustomDomainTLSConfig(&c.Server, &c.ACME); err != nil {
		return err
	}

	if c.OTel.Audit.Enabled && !c.OTel.Enabled {
		return ErrOTelAuditNeedsOTel
	}

	return c.AI.Validate()
}

// validateNodeConfig validates the node block: the role itself, the
// role-specific requirements, and the worker identity this process would
// register under.
func (c *Config) validateNodeConfig() error {
	// An unknown role, a malformed list, or a conflicting combination aborts
	// startup here: silently disabling a subsystem is the failure mode this
	// guard exists to prevent.
	roles, err := ParseNodeRoles(c.Node.Role)
	if err != nil {
		return err
	}

	// The checks role needs a region. Membership is deliberately literal (Has,
	// not Runs): "all" has never required SP_NODE_REGION, and must not start.
	if roles.Has(NodeRoleChecks) && c.Node.Region == "" {
		return ErrRegionRequiredForChecks
	}

	// The agent role needs a server URL (the enrollment token is only needed on
	// the very first run — a persisted identity replaces it).
	if roles.Has(NodeRoleAgent) && c.Agent.ServerURL == "" {
		return ErrAgentServerURLRequired
	}

	if roles.Has(NodeRoleAgent) {
		if err := c.Agent.checkServerTransport(); err != nil {
			return err
		}

		if _, err := c.Agent.MaxIdleWindow(); err != nil {
			return err
		}
	}

	if c.Agent.DiscoveryEnabled || len(c.Agent.DiscoveryCIDRs) > 0 {
		if _, err := c.Agent.DiscoveryPrefixes(); err != nil {
			return err
		}
	}

	// Any node that registers a `workers` row (check worker and/or job worker)
	// must carry a slug the database CHECK constraint accepts. Validating here
	// turns an opaque SQLSTATE=23514 at INSERT time into a startup error naming
	// the offending value and SP_NODE_NAME.
	if c.ShouldRunChecks() || c.ShouldRunJobs() {
		if err := c.WorkerIdentity().Validate(); err != nil {
			return err
		}
	}

	return nil
}

// validateCustomDomainTLSConfig validates everything custom-domain serving
// depends on: the CNAME verification mode and, when in-server TLS is enabled,
// the ACME block.
func validateCustomDomainTLSConfig(server *ServerConfig, acme *ACMEConfig) error {
	if _, ok := domainverify.ParseMode(server.CustomDomainCNAMEMode); !ok {
		return fmt.Errorf("%w, got '%s'", ErrInvalidCNAMEMode, server.CustomDomainCNAMEMode)
	}

	return validateACMEConfig(acme)
}

// validateACMEConfig fails fast when in-server TLS is switched on without the
// inputs it cannot invent: Let's Encrypt refuses an account with no contact
// address, and both listeners are mandatory (HTTP-01 needs the :80 listener,
// TLS-ALPN-01 and actually serving need the :443 one).
func validateACMEConfig(cfg *ACMEConfig) error {
	// Checked before the enabled gate: a fallback upstream set on a disabled
	// edge forwards nothing at all, which is exactly the misconfiguration that
	// would look like "the chain silently drops every unknown host".
	if err := validateACMEFallbackUpstreams(cfg); err != nil {
		return err
	}

	if !cfg.Enabled {
		return nil
	}

	if strings.TrimSpace(cfg.Email) == "" {
		return ErrACMEEmailRequired
	}

	if strings.TrimSpace(cfg.ListenHTTP) == "" || strings.TrimSpace(cfg.ListenHTTPS) == "" {
		return ErrACMEListenRequired
	}

	return validateACMEProxyProtocol(cfg)
}

// validateACMEFallbackUpstreams enforces that a configured next hop is both
// dialable and reachable by the code that would use it: a "host:port" address
// with a non-empty host and a numeric port, on an edge that actually listens.
// The alternative is a chain that looks configured and silently drops every
// unknown-host connection.
func validateACMEFallbackUpstreams(cfg *ACMEConfig) error {
	for _, upstream := range []string{cfg.FallbackUpstreamHTTPS, cfg.FallbackUpstreamHTTP} {
		trimmed := strings.TrimSpace(upstream)
		if trimmed == "" {
			continue
		}

		if !cfg.Enabled {
			return fmt.Errorf("%w, got '%s'", ErrACMEFallbackUpstreamRequiresACME, trimmed)
		}

		host, port, err := net.SplitHostPort(trimmed)
		if err != nil || strings.TrimSpace(host) == "" {
			return fmt.Errorf("%w, got '%s'", ErrACMEFallbackUpstreamInvalid, upstream)
		}

		if portNum, convErr := strconv.Atoi(port); convErr != nil || portNum <= 0 || portNum > maxTCPPort {
			return fmt.Errorf("%w, got '%s'", ErrACMEFallbackUpstreamInvalid, upstream)
		}
	}

	return nil
}

// validateACMEProxyProtocol enforces the trust policy's precondition: PROXY
// protocol support may only be switched on together with an explicit list of
// sources whose header is honored. An empty list would mean "trust every peer",
// i.e. let anyone who can open a TCP connection dictate the client IP the rate
// limiter and the abuse logs see.
func validateACMEProxyProtocol(cfg *ACMEConfig) error {
	if !cfg.ProxyProtocol {
		return nil
	}

	trusted := make([]string, 0, len(cfg.ProxyProtocolTrustedCIDRs))

	for _, entry := range cfg.ProxyProtocolTrustedCIDRs {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}

		// Same shape go-proxyproto accepts: a "/" means a CIDR range, anything
		// else must be a bare IP address.
		if strings.Contains(trimmed, "/") {
			if _, _, err := net.ParseCIDR(trimmed); err != nil {
				return fmt.Errorf("%w, got '%s'", ErrACMEProxyProtocolCIDRInvalid, entry)
			}
		} else if net.ParseIP(trimmed) == nil {
			return fmt.Errorf("%w, got '%s'", ErrACMEProxyProtocolCIDRInvalid, entry)
		}

		trusted = append(trusted, trimmed)
	}

	if len(trusted) == 0 {
		return ErrACMEProxyProtocolCIDRsRequired
	}

	return nil
}

// validateLaneThresholds fails fast on an inverted or degenerate lane
// hysteresis band (spec 2026-07-01-03): with the classifier enabled
// (lane_slow_threshold_ms > 0), the demote edge must sit strictly below the
// promote edge — fast >= slow would make every classified check satisfy the
// promote rule and never the demote one (or vice versa), silently pinning the
// fleet into one lane. Negative thresholds are rejected outright. A slow
// threshold of 0 disables classification, in which case the fast threshold is
// ignored. FastLaneReserved is not validated here: its bound depends on the
// worker pool size, so the worker clamps it (with a warning) at startup.
func validateLaneThresholds(cfg *SchedulingConfig) error {
	if cfg.LaneSlowThresholdMs < 0 || cfg.LaneFastThresholdMs < 0 {
		return fmt.Errorf("%w: fast=%v slow=%v",
			ErrInvalidLaneThresholds, cfg.LaneFastThresholdMs, cfg.LaneSlowThresholdMs)
	}
	if cfg.LaneSlowThresholdMs > 0 && cfg.LaneFastThresholdMs >= cfg.LaneSlowThresholdMs {
		return fmt.Errorf("%w: fast=%v slow=%v",
			ErrInvalidLaneThresholds, cfg.LaneFastThresholdMs, cfg.LaneSlowThresholdMs)
	}

	return nil
}

// validateDatabaseConfig checks the database type and its type-specific
// requirements (postgres needs a URL, on-disk sqlite needs a directory).
func validateDatabaseConfig(cfg *DatabaseConfig) error {
	validTypes := []string{
		DatabaseTypePostgres,
		DatabaseTypeSQLite,
		DatabaseTypeSQLiteMemory,
	}

	if !slices.Contains(validTypes, cfg.Type) {
		return fmt.Errorf("%w, got '%s'", ErrInvalidDatabaseType, cfg.Type)
	}

	// Postgres requires a URL.
	if cfg.Type == DatabaseTypePostgres && cfg.URL == "" {
		return ErrDatabaseURLRequired
	}

	// On-disk SQLite requires a directory (memory mode does not).
	if cfg.Type == DatabaseTypeSQLite && cfg.Dir == "" {
		return ErrDatabaseDirRequired
	}

	if cfg.MigrationGuardMode != MigrationGuardModeStrict && cfg.MigrationGuardMode != MigrationGuardModeWarn {
		return fmt.Errorf("%w, got '%s'", ErrInvalidMigrationGuardMode, cfg.MigrationGuardMode)
	}

	return nil
}

// ValidatePasswordConfigBlock validates a fully-resolved password config block
// against the same bounds enforced at config load. It is exported so the startup
// policy re-resolve (after the system-parameter overlay) can reject a malformed
// stored value and keep the prior policy instead of installing a degraded one.
func ValidatePasswordConfigBlock(pwCfg *PasswordConfig) error {
	return validatePasswordConfig(pwCfg)
}

// validatePasswordConfig fails fast at config load for an unsupported algorithm
// or sub-floor cost parameters, so a misconfiguration can never lock everyone
// out at first login. Near-floor (but accepted) values are warn-logged.
func validatePasswordConfig(pwCfg *PasswordConfig) error {
	// An empty algorithm means "unset" and resolves to the argon2id default at
	// policy-resolution time; validating an unset/zero-value block as argon2id
	// would reject the legitimate zero values, so accept it here.
	if pwCfg.Algorithm == "" {
		return nil
	}

	switch pwCfg.Algorithm {
	case PasswordAlgorithmArgon2id:
		if err := validateArgon2Params(&pwCfg.Argon2); err != nil {
			return err
		}
	case PasswordAlgorithmBcrypt:
		if pwCfg.Bcrypt.Cost < bcryptCostMin || pwCfg.Bcrypt.Cost > bcryptCostMax {
			return fmt.Errorf("%w, got %d", ErrInvalidBcryptCost, pwCfg.Bcrypt.Cost)
		}
		if pwCfg.Bcrypt.Cost < bcryptCostAdvisory {
			slog.Warn("bcrypt cost is below the recommended value",
				"cost", pwCfg.Bcrypt.Cost, "recommended", bcryptCostAdvisory)
		}
	default:
		return fmt.Errorf("%w, got '%s'", ErrInvalidPasswordAlgorithm, pwCfg.Algorithm)
	}

	return nil
}

// validateArgon2Params rejects sub-floor argon2id parameters and warn-logs
// memory below the OWASP floor (which is allowed).
func validateArgon2Params(params *Argon2Params) error {
	if params.Memory < argon2MemoryFloorKiB ||
		params.Time < argon2TimeFloor ||
		params.Threads < argon2ThreadsFloor ||
		params.KeyLength < argon2KeyLengthFloor ||
		params.SaltLength < argon2SaltLenFloor {
		return fmt.Errorf("%w: memory=%d(min %d KiB) time=%d threads=%d key_length=%d salt_length=%d",
			ErrInvalidArgon2Params,
			params.Memory, argon2MemoryFloorKiB,
			params.Time, params.Threads, params.KeyLength, params.SaltLength)
	}
	if params.Memory < argon2MemoryOWASPKiB {
		slog.Warn("argon2id memory is below the OWASP floor; offline-crack resistance is reduced",
			"memoryKiB", params.Memory, "owaspFloorKiB", argon2MemoryOWASPKiB)
	}

	return nil
}

// Known auth.password.* parameter keys, exported so the system-parameter write
// handler can validate them against the same bounds used at config load.
const (
	ParamKeyPasswordAlgorithm     = "auth.password.algorithm"
	ParamKeyPasswordArgon2Memory  = "auth.password.argon2.memory"
	ParamKeyPasswordArgon2Time    = "auth.password.argon2.time"
	ParamKeyPasswordArgon2Threads = "auth.password.argon2.threads"
	ParamKeyPasswordArgon2KeyLen  = "auth.password.argon2.key_length"
	ParamKeyPasswordArgon2SaltLen = "auth.password.argon2.salt_length"
	ParamKeyPasswordArgon2Auto    = "auth.password.argon2.auto_profile"
	ParamKeyPasswordBcryptCost    = "auth.password.bcrypt.cost"
	ParamKeyPasswordRehashOnLogin = "auth.password.rehash_on_login"
)

// IsPasswordParameterKey reports whether key is one of the validated
// auth.password.* system parameters.
func IsPasswordParameterKey(key string) bool {
	switch key {
	case ParamKeyPasswordAlgorithm, ParamKeyPasswordArgon2Memory, ParamKeyPasswordArgon2Time,
		ParamKeyPasswordArgon2Threads, ParamKeyPasswordArgon2KeyLen, ParamKeyPasswordArgon2SaltLen,
		ParamKeyPasswordArgon2Auto, ParamKeyPasswordBcryptCost, ParamKeyPasswordRehashOnLogin:
		return true
	default:
		return false
	}
}

// paramToInt coerces a JSON-decoded system-parameter value (float64 from
// encoding/json, or native int) to an int. Returns ok=false on any other type.
func paramToInt(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	default:
		return 0, false
	}
}

// ValidatePasswordParameter validates a single auth.password.* value against the
// exact bounds enforced by Config.Validate, so a value saved through the
// system-parameter API can never produce a config that aborts the next startup.
// It is the single source of truth shared by the write handler and config load.
func ValidatePasswordParameter(key string, value any) error {
	switch key {
	case ParamKeyPasswordAlgorithm:
		algo, ok := value.(string)
		if !ok || (algo != PasswordAlgorithmArgon2id && algo != PasswordAlgorithmBcrypt) {
			return fmt.Errorf("%w: %s must be 'argon2id' or 'bcrypt'", ErrInvalidPasswordParameter, key)
		}
	case ParamKeyPasswordArgon2Memory:
		return validatePasswordIntBound(key, value, argon2MemoryFloorKiB)
	case ParamKeyPasswordArgon2Time:
		return validatePasswordIntBound(key, value, argon2TimeFloor)
	case ParamKeyPasswordArgon2Threads:
		return validatePasswordIntRange(key, value, argon2ThreadsFloor, argon2ThreadsMax)
	case ParamKeyPasswordArgon2KeyLen:
		return validatePasswordIntBound(key, value, argon2KeyLengthFloor)
	case ParamKeyPasswordArgon2SaltLen:
		return validatePasswordIntBound(key, value, argon2SaltLenFloor)
	case ParamKeyPasswordBcryptCost:
		return validatePasswordIntRange(key, value, bcryptCostMin, bcryptCostMax)
	case ParamKeyPasswordRehashOnLogin, ParamKeyPasswordArgon2Auto:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%w: %s must be a boolean", ErrInvalidPasswordParameter, key)
		}
	default:
		return fmt.Errorf("%w: unknown key %s", ErrInvalidPasswordParameter, key)
	}

	return nil
}

// validatePasswordIntBound rejects a value below floor (inclusive lower bound only).
func validatePasswordIntBound(key string, value any, floor int) error {
	n, ok := paramToInt(value)
	if !ok {
		return fmt.Errorf("%w: %s must be a number", ErrInvalidPasswordParameter, key)
	}
	if n < floor {
		return fmt.Errorf("%w: %s must be >= %d, got %d", ErrInvalidPasswordParameter, key, floor, n)
	}

	return nil
}

// validatePasswordIntRange rejects a value outside [low, high].
func validatePasswordIntRange(key string, value any, low, high int) error {
	n, ok := paramToInt(value)
	if !ok {
		return fmt.Errorf("%w: %s must be a number", ErrInvalidPasswordParameter, key)
	}
	if n < low || n > high {
		return fmt.Errorf("%w: %s must be between %d and %d, got %d", ErrInvalidPasswordParameter, key, low, high, n)
	}

	return nil
}

// parseRedirects parses the SP_REDIRECTS environment variable.
// Format: /path:host:port/targetpath,/path2:host2:port2/targetpath2.
// Example: /dashboard:localhost:5173/dashboard,/status:localhost:5174/status.
// envInt reads an integer environment variable, returning 0 when unset or
// unparseable (callers treat 0 as "leave the default").
func envInt(key string) int {
	raw := os.Getenv(key)
	if raw == "" {
		return 0
	}

	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}

	return n
}

func parseRedirects(value string) []RedirectRule {
	if value == "" {
		return nil
	}

	slog.Info("Redirects rules set", "rules", value)

	parts := strings.Split(value, ",")
	rules := make([]RedirectRule, 0, len(parts))

	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		rule, ok := parseRedirectRule(part)
		if !ok {
			slog.Warn("Invalid redirect rule, skipping", "rule", part)
			continue
		}

		rules = append(rules, rule)
	}

	// Sort by path prefix length descending (longest first for correct matching)
	sort.Slice(rules, func(i, j int) bool {
		return len(rules[i].PathPrefix) > len(rules[j].PathPrefix)
	})

	if len(rules) > 0 {
		slog.Info("Loaded redirect rules", "count", len(rules))

		for i := range rules {
			r := &rules[i]
			slog.Debug("Redirect rule", "pathPrefix", r.PathPrefix, "targetHost", r.TargetHost, "targetPath", r.TargetPath)
		}
	}

	return rules
}

// parseRedirectRule parses a single redirect rule
// Format: /path:host:port/targetpath or /path:host:port
// The path prefix is everything before the first colon
// The target is everything after the first colon, parsed as host:port/path.
func parseRedirectRule(rule string) (RedirectRule, bool) {
	// Must start with /
	if !strings.HasPrefix(rule, "/") {
		return RedirectRule{}, false
	}

	// Find the first colon after the path prefix
	// Path prefix ends at the first colon
	colonIdx := strings.Index(rule, ":")
	if colonIdx == -1 {
		return RedirectRule{}, false
	}

	pathPrefix := rule[:colonIdx]
	target := rule[colonIdx+1:]

	if target == "" {
		return RedirectRule{}, false
	}

	// Parse target as host:port/path
	// Find the slash that separates host:port from path (if any)
	var targetHost, targetPath string

	slashIdx := strings.Index(target, "/")
	if slashIdx == -1 {
		// No path in target, e.g., "localhost:5173"
		targetHost = target
		targetPath = pathPrefix // Default to same path
	} else {
		// Has path, e.g., "localhost:5173/app"
		targetHost = target[:slashIdx]
		targetPath = target[slashIdx:]
	}

	if targetHost == "" {
		return RedirectRule{}, false
	}

	return RedirectRule{
		PathPrefix: pathPrefix,
		TargetHost: targetHost,
		TargetPath: targetPath,
	}, true
}

// ParseLogLevel parses a log level string into slog.Level.
// Valid values: debug, info, warn, error (case-insensitive).
// Returns slog.LevelInfo if the value is empty or invalid.
func ParseLogLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo // Default to info level
	}
}

// LogLevelFromEnv reads the log level from the environment: SP_LOG_LEVEL wins,
// LOG_LEVEL is the fallback. main (before the configuration loads) and Load
// both go through it, so LOG_LEVEL set alone is no longer reset to info once
// the configuration is loaded.
func LogLevelFromEnv(getenv func(key string) string) slog.Level {
	if level := strings.TrimSpace(getenv("SP_LOG_LEVEL")); level != "" {
		return ParseLogLevel(level)
	}

	return ParseLogLevel(getenv("LOG_LEVEL"))
}

// LogFormat selects how log records are rendered on stdout.
type LogFormat string

const (
	// LogFormatAuto is the default: the concrete format is picked from the
	// environment when the logger is built (json on Kubernetes, pretty on a
	// terminal or in a container, text otherwise). See internal/logsetup.
	LogFormatAuto LogFormat = "auto"
	// LogFormatText is Go's key=value logfmt-style handler. It stays readable
	// with no tooling.
	LogFormatText LogFormat = "text"
	// LogFormatJSON emits one JSON object per record. Pick this when a log
	// collector parses stdout — attributes become queryable fields instead of
	// being buried in a formatted message.
	LogFormatJSON LogFormat = "json"
	// LogFormatPretty is the colorized, human-first handler. For terminals and
	// `docker logs`; it is not machine-parseable.
	LogFormatPretty LogFormat = "pretty"
)

// ParseLogFormat parses a log format string into a LogFormat.
// Valid values: auto, text, json, pretty (case-insensitive).
// Returns LogFormatAuto if the value is empty or unrecognized — a typo must
// not cost the operator their logs.
func ParseLogFormat(format string) LogFormat {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		return LogFormatJSON
	case "pretty":
		return LogFormatPretty
	case "text", "logfmt":
		return LogFormatText
	default:
		return LogFormatAuto
	}
}
