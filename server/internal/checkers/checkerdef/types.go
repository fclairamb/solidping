package checkerdef

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// MaxPayloadBytes is the shared ceiling on ONE payload a script is handed
// back: an HTTP response body, the text of a page selector, the JSON value of
// an evaluated expression.
//
// One constant on purpose (spec 2026-09-12-06 §4): a megabyte of response body
// and a megabyte of page text are the same memory risk, and two numbers would
// drift into "why is the browser cap different from the HTTP cap?".
const MaxPayloadBytes = 1024 * 1024

// MinPeriodHint is the optional interface a Config implements when the
// CONTENT of the config raises the check type's own minimum period.
//
// Two implementers: JSConfig (a script that opens a browser inherits the
// browser type's floor; one that calls rdp.connect inherits the authenticated
// RDP floor) and RDPConfig (credentials turn the check into a real Windows
// logon). Returning 0 means "no opinion", and a config that does not
// implement this interface is treated the same way.
//
// It is consulted at VALIDATION time, which is the only place that sees both
// the proposed period and the config; Execute never sees a period at all.
type MinPeriodHint interface {
	MinPeriodHint() time.Duration
}

// MaxPeriodHint is the optional interface a Config implements when its
// CONTENT caps the check's period below the type's own maximum: today, an HTTP
// check that reuses its connection (an idle connection does not outlive 90
// seconds, so a longer period has nothing to reuse). Returning 0 means "no
// opinion". Consulted at validation time, like MinPeriodHint.
type MaxPeriodHint interface {
	MaxPeriodHint() time.Duration
}

// MaxPeriodHintReason is the optional companion of MaxPeriodHint: the
// sentence appended to the refusal so it says what the user can do.
type MaxPeriodHintReason interface {
	MaxPeriodHintReason() string
}

// UnitsPerRunHint is the optional interface a Config implements when one run
// of the check costs more than one execution against the org's
// checks-per-minute budget (spec 2026-10-03-03): a website crawl fetching up
// to maxPages pages costs maxPages units. Consulted by the checks-per-minute
// projection so a daily 500-page crawl projects 500/1440 checks/min, not
// 1/1440. Returning <= 0 means one unit.
type UnitsPerRunHint interface {
	UnitsPerRunHint() int
}

// Sources a MinPeriodHint can name, so the refusal message explains the floor
// that actually applied (a script can hit the browser floor, the RDP floor,
// or both — the higher wins).
const (
	MinPeriodSourceBrowser = "browser"
	MinPeriodSourceRDP     = "rdp"
)

// MinPeriodHintSource is the optional companion of MinPeriodHint: which of the
// MinPeriodSource* reasons produced the returned hint. Empty when the hint is 0.
type MinPeriodHintSource interface {
	MinPeriodHintSource() string
}

// Status represents the outcome of a check execution.
type Status int

// Check status constants — values match models.ResultStatus.
const (
	StatusRunning Status = 2 // Check process started but not yet completed
	StatusUp      Status = 3 // Check succeeded
	StatusDown    Status = 4 // Check failed (target unreachable or unhealthy)
	StatusTimeout Status = 5 // Check timed out
	StatusError   Status = 6 // Internal error during check execution
	// StatusDegraded is the aggregated rollup status: a window contained
	// warning(s) but no dominating failure. It is produced ONLY by the
	// aggregation job, never returned by a checker's Execute. It is declared
	// here so Severity() can rank the value the rollup writes.
	StatusDegraded Status = 7
	// StatusWarning indicates the target is up but there is something to
	// report (e.g. a certificate nearing expiry, a flapping container). It
	// counts as up for availability and is neutral for incidents; the
	// aggregation job promotes any window containing a raw Warning to the
	// aggregated Degraded status. Checkers never emit Degraded directly.
	StatusWarning Status = 8
)

// Status string labels.
const (
	statusStrRunning  = "running"
	statusStrUp       = "up"
	statusStrDown     = "down"
	statusStrTimeout  = "timeout"
	statusStrError    = "error"
	statusStrWarning  = "warning"
	statusStrDegraded = "degraded"
	statusStrUnknown  = "unknown"
)

// String returns the string representation of the status.
func (s Status) String() string {
	switch s {
	case StatusRunning:
		return statusStrRunning
	case StatusUp:
		return statusStrUp
	case StatusDown:
		return statusStrDown
	case StatusTimeout:
		return statusStrTimeout
	case StatusError:
		return statusStrError
	case StatusWarning:
		return statusStrWarning
	case StatusDegraded:
		return statusStrDegraded
	default:
		return statusStrUnknown
	}
}

// ParseStatus maps the string a check result may report (up, down, timeout,
// error, warning) to its Status. Lifecycle and rollup statuses (running,
// degraded) are not results a checker may return, so they are refused.
func ParseStatus(value string) (Status, bool) {
	switch value {
	case statusStrUp:
		return StatusUp, true
	case statusStrDown:
		return StatusDown, true
	case statusStrTimeout:
		return StatusTimeout, true
	case statusStrError:
		return StatusError, true
	case statusStrWarning:
		return StatusWarning, true
	default:
		return 0, false
	}
}

// Severity ranks statuses so the aggregation job can resolve a dominant
// status by gravity rather than by raw numeric value (the numbers do not
// encode severity once Degraded=7 / Warning=8 exist). Higher = more severe.
//
// Hard failures (Down/Timeout/Error) outrank everything; the aggregated
// Degraded status (7, produced only by rollups) sits below failures but
// above Up; Warning ranks at Up level for availability (it counts as up),
// while its promotion to Degraded in a rollup is handled separately in the
// aggregation job, not here. Created/Running are lifecycle markers and rank
// lowest.
func (s Status) Severity() int {
	switch s {
	case StatusDown, StatusTimeout, StatusError:
		return 4
	case StatusDegraded:
		return 3
	case StatusUp, StatusWarning:
		return 2
	case StatusRunning:
		return 1
	default:
		return 0
	}
}

// Result represents the outcome of executing a check.
type Result struct {
	Status   Status         // The check status
	Duration time.Duration  // Time taken to execute the check
	Metrics  map[string]any // Numerical metrics that can be aggregated (e.g., ttfb, dns_time)
	Output   map[string]any // Diagnostic output (error messages, status text, etc.)

	// Diagnostics carries opt-in, incident-only evidence (today: the captured
	// failing HTTP response). It is deliberately NOT part of Output: Output is
	// persisted per raw result row as JSONB, and this payload is kilobytes.
	// See the Diagnostics doc comment for the full rationale. Nil on every
	// path that did not opt in — which is all of them by default.
	Diagnostics *Diagnostics

	// ConfigPatch asks the server to store values the run learned (today: the
	// vendor-status page format) in the check's config. It must carry the
	// "url" the run used: the patch only applies while the stored config still
	// has it, and only sets keys that are still absent. Nil on every path that
	// learned nothing. Applied server-side, so it also works for a result
	// submitted by an agent without database access.
	ConfigPatch map[string]any
}

// CheckType represents the type of a check.
type CheckType string

// Supported check types.
const (
	// CheckTypeHTTP performs HTTP/HTTPS endpoint monitoring.
	CheckTypeHTTP CheckType = "http"
	// CheckTypeTCP performs TCP port connectivity checks.
	CheckTypeTCP CheckType = "tcp"
	// CheckTypeICMP performs ICMP ping checks.
	CheckTypeICMP CheckType = "icmp"
	// CheckTypeDNS performs DNS record resolution checks.
	CheckTypeDNS CheckType = "dns"
	// CheckTypeSSL performs SSL/TLS certificate validation checks.
	CheckTypeSSL CheckType = "ssl"
	// CheckTypeHeartbeat monitors via incoming pings (passive check).
	CheckTypeHeartbeat CheckType = "heartbeat"
	// CheckTypeEmail monitors via incoming emails to a unique address (passive check).
	CheckTypeEmail CheckType = "email"
	// CheckTypeDomain monitors domain name expiration.
	CheckTypeDomain CheckType = "domain"
	// CheckTypeSMTP performs SMTP server health checks.
	CheckTypeSMTP CheckType = "smtp"
	// CheckTypeUDP performs UDP port reachability checks.
	CheckTypeUDP CheckType = "udp"
	// CheckTypeSSH performs SSH server health checks.
	CheckTypeSSH CheckType = "ssh"
	// CheckTypePOP3 performs POP3 server health checks.
	CheckTypePOP3 CheckType = "pop3"
	// CheckTypeIMAP performs IMAP server health checks.
	CheckTypeIMAP CheckType = "imap"
	// CheckTypeWebSocket performs WebSocket connectivity checks.
	CheckTypeWebSocket CheckType = "websocket"
	// CheckTypePostgreSQL performs PostgreSQL database health checks.
	CheckTypePostgreSQL CheckType = "postgresql"
	// CheckTypeFTP performs FTP server health checks.
	CheckTypeFTP CheckType = "ftp"
	// CheckTypeSFTP performs SFTP server health checks.
	CheckTypeSFTP CheckType = "sftp"
	// CheckTypeJS runs custom JavaScript monitoring scripts.
	CheckTypeJS CheckType = "js"
	// CheckTypeMySQL performs MySQL/MariaDB database health checks.
	CheckTypeMySQL CheckType = "mysql"
	// CheckTypeRedis performs Redis health checks.
	CheckTypeRedis CheckType = "redis"
	// CheckTypeMongoDB performs MongoDB database health checks.
	CheckTypeMongoDB CheckType = "mongodb"
	// CheckTypeMSSQL performs Microsoft SQL Server health checks.
	CheckTypeMSSQL CheckType = "mssql"
	// CheckTypeOracle performs Oracle Database health checks.
	CheckTypeOracle CheckType = "oracle"
	// CheckTypeClickHouse performs ClickHouse health checks over the native
	// (binary) protocol.
	CheckTypeClickHouse CheckType = "clickhouse"
	// CheckTypeGRPC performs gRPC health checks.
	CheckTypeGRPC CheckType = "grpc"
	// CheckTypeKafka performs Kafka cluster health checks.
	CheckTypeKafka CheckType = "kafka"
	// CheckTypeMQTT performs MQTT broker health checks.
	CheckTypeMQTT CheckType = "mqtt"
	// CheckTypeMQTTListen alerts when an MQTT topic goes silent (passive
	// check). It listens on the kept connection of a broker check, an `mqtt`
	// check with shareConnection (spec 2026-12-13-07).
	CheckTypeMQTTListen CheckType = "mqtt-listen"
	// CheckTypeA2S performs Source engine game server health checks via the A2S query protocol.
	CheckTypeA2S CheckType = "a2s"
	// CheckTypeMinecraft performs Minecraft server health checks (Java + Bedrock editions).
	CheckTypeMinecraft CheckType = "minecraft"
	// CheckTypeRabbitMQ performs RabbitMQ health checks.
	CheckTypeRabbitMQ CheckType = "rabbitmq"
	// CheckTypeSNMP performs SNMP health checks.
	CheckTypeSNMP CheckType = "snmp"
	// CheckTypeDocker performs Docker container health checks.
	CheckTypeDocker CheckType = "docker"
	// CheckTypeSystemd reports the state of a systemd unit of the host that
	// runs the check, through `systemctl show`.
	CheckTypeSystemd CheckType = "systemd"
	// CheckTypeHost reports the disk, memory and CPU usage of the host that
	// runs the check.
	CheckTypeHost CheckType = "host"
	// CheckTypeBrowser performs headless Chrome browser health checks.
	CheckTypeBrowser CheckType = "browser"
	// CheckTypeFreeboxLine monitors xDSL/FTTH line quality via the Freebox OS API.
	CheckTypeFreeboxLine CheckType = "freebox_line"
	// CheckTypeDNSBL checks whether an IP/domain is listed on DNS blocklists.
	CheckTypeDNSBL CheckType = "dnsbl"
	// CheckTypeSIP checks SIP server reachability (OPTIONS) and registration (REGISTER).
	CheckTypeSIP CheckType = "sip"
	// CheckTypeKubernetes monitors a Kubernetes workload's replica health
	// (Deployment / ReplicaSet ready vs desired replicas).
	CheckTypeKubernetes CheckType = "kubernetes"
	// CheckTypeNTP monitors an NTP time server: reachability plus the server's
	// self-reported health (stratum, leap indicator, root distance), with
	// optional clock-offset and max-stratum thresholds.
	CheckTypeNTP CheckType = "ntp"
	// CheckTypeRDP monitors Remote Desktop Protocol servers via the pre-auth
	// X.224 negotiation handshake (MS-RDPBCGR): service liveness, negotiated
	// security protocol (optionally enforcing NLA), and certificate expiry
	// when a TLS-based protocol is selected. No credentials are used.
	CheckTypeRDP CheckType = "rdp"
	// CheckTypeVNC monitors VNC servers (RFB, RFC 6143): the version and
	// security-types handshake (optionally refusing servers that offer no
	// authentication) and, with a password, a VNC-auth login plus an optional
	// screenshot of the desktop.
	CheckTypeVNC CheckType = "vnc"
	// CheckTypeSOCKS5 monitors a SOCKS5 proxy (RFC 1928): connect, greeting,
	// optional username/password auth (RFC 1929) and an optional CONNECT to a
	// test target. A socks5 check is also a tunnel other checks can reach
	// their target through (`tunnelCheckUid`).
	CheckTypeSOCKS5 CheckType = "socks5"
	// CheckTypePrometheus reads one numeric value out of a Prometheus
	// metrics endpoint (scrape mode) or a Prometheus server (promql mode)
	// and grades it against warning/critical thresholds. It is the first
	// check type that inspects a value rather than a service.
	CheckTypePrometheus CheckType = "prometheus"
	// CheckTypePrivateLocation is the liveness monitor of one of the org's
	// private locations (spec 2026-09-25-05): passive, evaluated on the jobs
	// node from the location's agents' last_seen_at. System-created with the
	// location.
	CheckTypePrivateLocation CheckType = "private-location"
	// CheckTypeSleep is a synthetic/testing check that sleeps for a configured
	// duration. It performs no network I/O and exists as a deterministic load
	// generator for the scheduler. It is NOT a customer-facing check type and
	// must not be counted in the customer "N check types" tally.
	CheckTypeSleep CheckType = "sleep"
	// CheckTypeLANScan probes nothing when it runs: it lists the hosts of a
	// network range, one chunk per page (spec 2026-12-19-05). It replaces the
	// LAN discovery scans.
	CheckTypeLANScan CheckType = "lan-scan"
	// CheckTypePterodactyl watches a Pterodactyl (or Pelican) game server
	// panel through its Client API: the panel itself, or one server's state
	// and usage. A panel check can list the servers it sees (discovery).
	CheckTypePterodactyl CheckType = "pterodactyl"
	// CheckTypeCrawl crawls a website for broken links, mixed content and
	// sitemap errors. It is the first multi-step check type (spec
	// 2026-10-03-03): it runs as a series of resumable slices.
	CheckTypeCrawl CheckType = "crawl"
	// CheckTypeHealth reads an application's health endpoint (Spring, ASP.NET,
	// Laravel spatie, IETF, MicroProfile) and reports per component.
	CheckTypeHealth CheckType = "health"
	// CheckTypeVendorStatus watches a vendor's public status page (Atlassian
	// Statuspage v2 summary): the whole page or selected components.
	CheckTypeVendorStatus CheckType = "vendor-status"
)

// IsPassive reports whether the check type is passive — driven by an inbound
// signal (an HTTP heartbeat, an incoming email) rather than by an outbound
// probe the worker makes.
//
// This matters beyond the worker loop: a passive check returns before the
// per-org MaxChecksPerMinute token gate, so it never consumes execution budget
// and must be excluded when computing an org's scheduled demand against that
// cap (spec 2026-08-26-03). Keep this the single definition — a second copy
// would silently drift the gate and the demand figure apart.
//
// private-location (spec 2026-09-25-05) is passive too: it is driven by the
// agents' own connections (last_seen_at), makes no outbound request, and must
// be evaluated on the jobs node, never inside the private region it watches.
//
// mqtt-listen (spec 2026-12-13-07) is passive as well: its signals come from
// the runs of its broker check, and its silence is judged on the jobs node.
func (t CheckType) IsPassive() bool {
	return t == CheckTypeHeartbeat || t == CheckTypeEmail || t == CheckTypePrivateLocation ||
		t == CheckTypeMQTTListen
}

// IsMultiStep reports whether the type runs as a series of resumable slices
// on the bulk lane (spec 2026-10-03-03).
func (t CheckType) IsMultiStep() bool {
	meta := GetCheckTypeMeta(t)

	return meta != nil && meta.MultiStep
}

// IsQuotaExempt reports whether a check of this type is left out of the
// MaxChecks quota. Only the private-location liveness monitor is (spec
// 2026-09-25-05): it is system-created with each private location, costs one
// indexed read, and charging for being told your agent is down would push orgs
// to switch it off. It is still a real check everywhere else.
func (t CheckType) IsQuotaExempt() bool {
	return t == CheckTypePrivateLocation
}

// PassiveCheckTypes returns every passive check type, as the strings stored in
// checks.type / check_jobs.type. It exists for SQL `IN (...)` predicates (the
// claim queries that keep passive jobs away from check workers and agents, and
// the jobs-node claim that is their only reader — spec 2026-09-25-04) and must
// agree with IsPassive; a test pins that.
func PassiveCheckTypes() []string {
	return []string{
		string(CheckTypeHeartbeat), string(CheckTypeEmail), string(CheckTypePrivateLocation),
		string(CheckTypeMQTTListen),
	}
}

// Common output and config map keys used across checker implementations.
const (
	OutputKeyError      = "error"
	OutputKeyHost       = "host"
	OutputKeyPort       = "port"
	OutputKeyMethod     = "method"
	OutputKeyTimeout    = "timeout"
	OutputKeyCount      = "count"
	OutputKeyOID        = "oid"
	OutputKeyURL        = "url"
	OutputKeyStatusCode = "status_code"
	OutputKeyDurationMs = "duration_ms"
	OutputKeyDomain     = "domain"
	OutputKeyRecordType = "record_type"

	// OutputKeyTLSVerifySkipped marks a result whose request ran with TLS
	// certificate verification disabled (checkhttp's verifySsl: false), so
	// operators can see the reduced trust from the result details alone.
	OutputKeyTLSVerifySkipped = "tls_verify_skipped"
)

// Check type labels.
const (
	labelSafe   = "safe"
	labelUnsafe = "unsafe"

	labelStandalone = "standalone"

	labelReqRawSocket       = "requires:raw-socket"
	labelReqMailProtocol    = "requires:mail-protocol"
	labelReqDatabaseDriver  = "requires:database-driver"
	labelReqFileProtocol    = "requires:file-protocol"
	labelReqMessagingClient = "requires:messaging-client"
	labelReqScripting       = "requires:scripting-runtime"
	labelReqDockerSocket    = "requires:docker-socket"
	labelReqSystemd         = "requires:systemd"
	labelReqChrome          = "requires:chrome"
	labelReqK8sCluster      = "requires:kubernetes-cluster"

	labelCatNetwork        = "category:network"
	labelCatSecurity       = "category:security"
	labelCatMail           = "category:mail"
	labelCatRemoteAccess   = "category:remote-access"
	labelCatDatabase       = "category:database"
	labelCatMessaging      = "category:messaging"
	labelCatInfrastructure = "category:infrastructure"
	labelCatOther          = "category:other"
)

// GlobalMinPeriod is the smallest period the API accepts for any check type
// that does not declare its own (stricter) MinPeriod. It matches the smallest
// period in real-world use; sub-10s checks are out of scope for the
// results/aggregation model (spec 2026-07-01-04). The synthetic `sleep` type
// and internal checks are exempt at the validation site, not here.
const GlobalMinPeriod = 10 * time.Second

// CheckTypeMeta holds metadata and labels for a check type.
type CheckTypeMeta struct {
	Type          CheckType     `json:"type"`
	Labels        []string      `json:"labels"`
	Description   string        `json:"description"`
	MinPeriod     time.Duration `json:"-"` // Minimum allowed check period (0 = use global default)
	MaxPeriod     time.Duration `json:"-"` // Maximum allowed check period (0 = no limit)
	DefaultPeriod time.Duration `json:"-"` // Default check period (0 = use global default)

	// SupportsTunnel reports whether the type honors a tunnel dialer
	// (TunnelDialerFrom) and can therefore carry a `tunnelCheckUid` in its
	// config. Declarative metadata rather than a hand-maintained list
	// elsewhere: the API serves it and the dashboard gates its selector on it.
	// Enabled for every TCP-dialing type that routes its probe through the
	// context dialer: http, tcp, the mail protocols (smtp/imap/pop3), ssl, the
	// database drivers (postgres/mysql/mssql/oracle), and the client-library
	// types (redis/mongodb/rabbitmq/kafka/grpc/websocket/ftp/mqtt). UDP/ICMP
	// types cannot — SSH direct-tcpip forwards TCP only. Also enabled for js:
	// its http.* helper and tcp/udp/websocket socket handles honor the dialer,
	// and sub-checks of a type that itself lacks SupportsTunnel are refused
	// rather than run silently from the worker's own network.
	SupportsTunnel bool `json:"supportsTunnel"`

	// SupportsDiscovery reports whether the type lists what its target holds
	// (spec 2026-12-19-02): its checker implements Discoverer and a suggester
	// is registered for it (pinned by a registry test), so a check of the type
	// may carry the `discovery` config key.
	SupportsDiscovery bool `json:"supportsDiscovery"`

	// SupportsAutoCreate reports whether a listing of the type may create its
	// checks by itself (`discovery.autoCreate`, spec 2026-12-22-01).
	SupportsAutoCreate bool `json:"supportsAutoCreate"`

	// DefaultGoneAfter is the default of `discovery.goneAfter` for the type:
	// how many complete listings in a row a thing may be missing from before
	// it counts as gone. 0 on a type without discovery.
	DefaultGoneAfter int `json:"defaultGoneAfter,omitempty"`

	// DiscoverySliceBudget is how long one page of a listing of the type may
	// take (spec 2026-12-19-05). 0: the default of the listings.
	DiscoverySliceBudget time.Duration `json:"-"`

	// SupportsIPVersion reports whether the type honors the shared `ipVersion`
	// config key (auto/ipv4/ipv6). Declarative metadata for the same reason as
	// SupportsTunnel: the API serves it and the dashboard gates its selector on
	// it, instead of a hand-maintained type list that would drift.
	//
	// Enabled for the types that resolve a hostname and pick one address
	// themselves (tcp, udp, icmp, ssl, ssh, smtp, imap, pop3, dnsbl) plus http,
	// which pins the family on its transport instead. Deliberately NOT enabled
	// for `dns`: for a DNS check "ipVersion" could mean either which record
	// types to assert on or which transport to reach the nameserver over —
	// different features, neither implemented here, so the option is rejected
	// rather than silently ignored. Everything else either has no network
	// target (heartbeat, email, sleep) or dials by name through a client
	// library that exposes no address-family seam.
	SupportsIPVersion bool `json:"supportsIpVersion"`

	// SupportsLocalSocket reports whether the type's config can target a
	// local Unix socket instead of a host and port (spec 2026-11-24-01). It
	// must match "the config implements LocalSocketTarget", which a test pins.
	SupportsLocalSocket bool `json:"supportsLocalSocket"`

	// MultiStep marks a type that runs as a series of bounded slices with
	// persisted state on the bulk lane (spec 2026-10-03-03). Its checker must
	// implement StepChecker (pinned by a registry test).
	MultiStep bool `json:"multiStep"`

	// ExcludedFromTally marks a type that is not one a user picks: synthetic
	// (`sleep`) or system-created (`private-location`). It is left out of the
	// advertised check-type count (AdvertisedCheckTypeCount). Not called
	// "Internal": that word already means internal checks elsewhere.
	ExcludedFromTally bool `json:"excludedFromTally"`

	// Plugin is set on a type loaded from the operator's plugin directory
	// (spec 2026-10-17-05): which plugin declared it. Nil on built-in types.
	Plugin *PluginRef `json:"plugin,omitempty"`
}

// PluginRef names the plugin a check type comes from.
type PluginRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// PluginTypePrefix starts every plugin check type, so a plugin can never
// collide with a future built-in type.
const PluginTypePrefix = "x-"

// IsPlugin reports whether a check type name is in the plugin namespace.
func (t CheckType) IsPlugin() bool {
	return strings.HasPrefix(string(t), PluginTypePrefix)
}

// checkTypesRegistry is the authoritative registry of all check types with metadata.
//
//nolint:gochecknoglobals,lll // Registry is intentionally global; it's read-only after init.
var checkTypesRegistry = []CheckTypeMeta{
	{Type: CheckTypeHTTP, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Monitor HTTP/HTTPS endpoints", SupportsTunnel: true, SupportsIPVersion: true, SupportsLocalSocket: true},
	{Type: CheckTypeTCP, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Check TCP port connectivity", SupportsTunnel: true, SupportsIPVersion: true, SupportsLocalSocket: true},
	{Type: CheckTypeICMP, Labels: []string{labelUnsafe, labelReqRawSocket, labelCatNetwork}, Description: "Ping hosts via ICMP", SupportsIPVersion: true},
	{Type: CheckTypeDNS, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Monitor DNS resolution", DefaultPeriod: 5 * time.Minute},
	{Type: CheckTypeSSL, Labels: []string{labelSafe, labelStandalone, labelCatSecurity}, Description: "Check SSL certificate validity", MinPeriod: time.Hour, DefaultPeriod: 6 * time.Hour, SupportsTunnel: true, SupportsIPVersion: true},
	{Type: CheckTypeDomain, Labels: []string{labelSafe, labelStandalone, labelCatSecurity}, Description: "Monitor domain expiration", MinPeriod: 6 * time.Hour, DefaultPeriod: 24 * time.Hour},
	{Type: CheckTypeHeartbeat, Labels: []string{labelSafe, labelStandalone, labelCatOther}, Description: "Passive HTTP check"},
	{Type: CheckTypeEmail, Labels: []string{labelSafe, labelStandalone, labelCatOther}, Description: "Email reception (passive)"},
	{Type: CheckTypeSMTP, Labels: []string{labelSafe, labelReqMailProtocol, labelCatMail}, Description: "Check SMTP server connectivity", SupportsTunnel: true, SupportsLocalSocket: true, SupportsIPVersion: true},
	{Type: CheckTypeUDP, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Check UDP port reachability", SupportsIPVersion: true},
	{Type: CheckTypeSSH, Labels: []string{labelSafe, labelStandalone, labelCatRemoteAccess}, Description: "Check SSH server availability", SupportsTunnel: true, SupportsIPVersion: true},
	{Type: CheckTypePOP3, Labels: []string{labelSafe, labelReqMailProtocol, labelCatMail}, Description: "Check POP3 server availability", SupportsTunnel: true, SupportsIPVersion: true},
	{Type: CheckTypeIMAP, Labels: []string{labelSafe, labelReqMailProtocol, labelCatMail}, Description: "Check IMAP server availability", SupportsTunnel: true, SupportsIPVersion: true},
	{Type: CheckTypeWebSocket, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Check WebSocket connectivity", SupportsTunnel: true},
	{Type: CheckTypePostgreSQL, Labels: []string{labelSafe, labelReqDatabaseDriver, labelCatDatabase}, Description: "Check PostgreSQL database health", SupportsTunnel: true, SupportsLocalSocket: true},
	{Type: CheckTypeMySQL, Labels: []string{labelSafe, labelReqDatabaseDriver, labelCatDatabase}, Description: "Check MySQL/MariaDB database health", SupportsTunnel: true, SupportsLocalSocket: true},
	{Type: CheckTypeRedis, Labels: []string{labelSafe, labelReqDatabaseDriver, labelCatDatabase}, Description: "Check Redis server health", SupportsTunnel: true, SupportsLocalSocket: true},
	{Type: CheckTypeMongoDB, Labels: []string{labelSafe, labelReqDatabaseDriver, labelCatDatabase}, Description: "Check MongoDB database health", SupportsTunnel: true, SupportsLocalSocket: true},
	{Type: CheckTypeFTP, Labels: []string{labelSafe, labelReqFileProtocol, labelCatRemoteAccess}, Description: "Check FTP server availability", SupportsTunnel: true},
	{Type: CheckTypeSFTP, Labels: []string{labelSafe, labelReqFileProtocol, labelCatRemoteAccess}, Description: "Check SFTP server availability"},
	{Type: CheckTypeJS, Labels: []string{labelUnsafe, labelReqScripting, labelCatOther}, Description: "Run custom JavaScript scripts", MinPeriod: 30 * time.Second, DefaultPeriod: time.Minute, SupportsTunnel: true},
	{Type: CheckTypeMSSQL, Labels: []string{labelSafe, labelReqDatabaseDriver, labelCatDatabase}, Description: "Check Microsoft SQL Server health", SupportsTunnel: true},
	{Type: CheckTypeOracle, Labels: []string{labelSafe, labelReqDatabaseDriver, labelCatDatabase}, Description: "Check Oracle Database health", SupportsTunnel: true},
	{Type: CheckTypeClickHouse, Labels: []string{labelSafe, labelReqDatabaseDriver, labelCatDatabase}, Description: "Check ClickHouse database health", SupportsTunnel: true},
	{Type: CheckTypeGRPC, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Check gRPC service health", SupportsTunnel: true},
	{Type: CheckTypeKafka, Labels: []string{labelSafe, labelReqMessagingClient, labelCatMessaging}, Description: "Check Kafka cluster health", SupportsTunnel: true},
	{Type: CheckTypeMQTT, Labels: []string{labelSafe, labelReqMessagingClient, labelCatMessaging}, Description: "Check MQTT broker connectivity", SupportsTunnel: true},
	{Type: CheckTypeMQTTListen, Labels: []string{labelSafe, labelReqMessagingClient, labelCatMessaging}, Description: "Alert when an MQTT topic goes silent (passive)", DefaultPeriod: 15 * time.Minute},
	{Type: CheckTypeA2S, Labels: []string{labelSafe, labelStandalone, labelCatOther}, Description: "Monitor Source engine game servers via the A2S query protocol"},
	{Type: CheckTypeMinecraft, Labels: []string{labelSafe, labelStandalone, labelCatOther}, Description: "Monitor Minecraft servers (Java + Bedrock)"},
	{Type: CheckTypeRabbitMQ, Labels: []string{labelSafe, labelReqMessagingClient, labelCatMessaging}, Description: "Check RabbitMQ server health", SupportsTunnel: true},
	{Type: CheckTypeSNMP, Labels: []string{labelSafe, labelStandalone, labelCatInfrastructure}, Description: "Monitor devices via SNMP"},
	{Type: CheckTypeDocker, Labels: []string{labelUnsafe, labelReqDockerSocket, labelCatInfrastructure}, Description: "Monitor Docker container health", SupportsDiscovery: true, SupportsAutoCreate: true, DefaultGoneAfter: 2},
	{Type: CheckTypeHost, Labels: []string{labelUnsafe, labelCatInfrastructure}, Description: "Check the disk, memory and CPU usage of the host"},
	{Type: CheckTypeSystemd, Labels: []string{labelUnsafe, labelReqSystemd, labelCatInfrastructure}, Description: "Check the state of a systemd unit"},
	{Type: CheckTypeBrowser, Labels: []string{labelUnsafe, labelReqChrome, labelCatOther}, Description: "Monitor pages with headless Chrome", MinPeriod: time.Minute, DefaultPeriod: 5 * time.Minute},
	{Type: CheckTypeFreeboxLine, Labels: []string{labelSafe, labelStandalone, labelCatInfrastructure}, Description: "Monitor Freebox xDSL/FTTH line quality", DefaultPeriod: 5 * time.Minute, SupportsDiscovery: true, DefaultGoneAfter: 4},
	{Type: CheckTypeDNSBL, Labels: []string{labelSafe, labelStandalone, labelCatSecurity}, Description: "Check if an IP/domain is on DNS blocklists", MinPeriod: 15 * time.Minute, DefaultPeriod: time.Hour, SupportsIPVersion: true},
	{Type: CheckTypeSIP, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Check SIP server reachability and registration"},
	{Type: CheckTypeKubernetes, Labels: []string{labelSafe, labelReqK8sCluster, labelCatInfrastructure}, Description: "Monitor Kubernetes workload replica health", SupportsDiscovery: true, DefaultGoneAfter: 2},
	{Type: CheckTypeNTP, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Monitor NTP time servers", DefaultPeriod: 5 * time.Minute},
	{Type: CheckTypeRDP, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Monitor RDP (Remote Desktop) servers", SupportsTunnel: true},
	{Type: CheckTypeVNC, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Monitor VNC (RFB) servers", SupportsTunnel: true},
	{Type: CheckTypeSOCKS5, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Check SOCKS5 proxy availability (and use it as a tunnel)", SupportsTunnel: true},
	{Type: CheckTypePrometheus, Labels: []string{labelSafe, labelStandalone, labelCatInfrastructure}, Description: "Alert on Prometheus metric thresholds", DefaultPeriod: time.Minute, SupportsTunnel: true, SupportsIPVersion: true},
	{Type: CheckTypePrivateLocation, Labels: []string{labelSafe, labelStandalone, labelCatInfrastructure}, Description: "Alert when a private location's agents go offline (system-created)", DefaultPeriod: time.Minute, ExcludedFromTally: true},
	{Type: CheckTypeHealth, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Read an application's health endpoint and report per component", DefaultPeriod: time.Minute, SupportsTunnel: true, SupportsIPVersion: true, SupportsLocalSocket: true},
	{Type: CheckTypeVendorStatus, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Alert when a vendor's status page (GitHub, Cloudflare, OpenAI...) reports an outage", DefaultPeriod: 5 * time.Minute},
	{Type: CheckTypeCrawl, Labels: []string{labelSafe, labelStandalone, labelCatNetwork}, Description: "Crawl a website for broken links, mixed content and sitemap errors", MinPeriod: time.Hour, DefaultPeriod: 24 * time.Hour, MultiStep: true},
	{Type: CheckTypeLANScan, Labels: []string{labelUnsafe, labelCatNetwork}, Description: "List the hosts and open ports of a network range", DefaultPeriod: time.Hour, SupportsDiscovery: true, DefaultGoneAfter: 4, DiscoverySliceBudget: 10 * time.Minute},
	{Type: CheckTypePterodactyl, Labels: []string{labelSafe, labelStandalone, labelCatOther}, Description: "Monitor a Pterodactyl game server panel and the state of its servers", DefaultPeriod: time.Minute, SupportsDiscovery: true, DefaultGoneAfter: 2},
	{Type: CheckTypeSleep, Labels: []string{labelSafe, labelStandalone, labelCatOther}, Description: "Sleep for a fixed duration (synthetic/testing)", DefaultPeriod: 1 * time.Minute, ExcludedFromTally: true, SupportsDiscovery: true, DefaultGoneAfter: 2},
}

// AdvertisedCheckTypes returns the check types counted in the public
// "N check types" tally, in registry order: every type without
// ExcludedFromTally.
func AdvertisedCheckTypes() []CheckType {
	result := make([]CheckType, 0, len(checkTypesRegistry))

	for idx := range checkTypesRegistry {
		if !checkTypesRegistry[idx].ExcludedFromTally {
			result = append(result, checkTypesRegistry[idx].Type)
		}
	}

	return result
}

// AdvertisedCheckTypeCount returns the number advertised as "N check types".
func AdvertisedCheckTypeCount() int {
	return len(AdvertisedCheckTypes())
}

// ErrCheckTypeRegistered is returned when a check type is registered twice.
var ErrCheckTypeRegistered = errors.New("check type already registered")

// registeredMetas holds the metas registered at runtime (plugin types), served
// after the built-in checkTypesRegistry. Written at boot, read everywhere.
//
//nolint:gochecknoglobals // process-wide registry, like checkTypesRegistry
var (
	registeredMu    sync.RWMutex
	registeredMetas []CheckTypeMeta
)

// RegisterCheckTypeMeta adds a runtime (plugin) check type. It is always
// ExcludedFromTally: loading plugins never changes the advertised count.
func RegisterCheckTypeMeta(source *CheckTypeMeta) error {
	registeredMu.Lock()
	defer registeredMu.Unlock()

	if builtinMeta(source.Type) != nil || registeredIndex(source.Type) >= 0 {
		return fmt.Errorf("%w: %s", ErrCheckTypeRegistered, source.Type)
	}

	meta := *source
	meta.ExcludedFromTally = true
	meta.Labels = slices.Clone(meta.Labels)
	registeredMetas = append(registeredMetas, meta)

	return nil
}

// UnregisterCheckTypeMeta removes a runtime check type. Built-ins stay.
func UnregisterCheckTypeMeta(ct CheckType) {
	registeredMu.Lock()
	defer registeredMu.Unlock()

	if idx := registeredIndex(ct); idx >= 0 {
		registeredMetas = slices.Delete(registeredMetas, idx, idx+1)
	}
}

func registeredIndex(ct CheckType) int {
	for i := range registeredMetas {
		if registeredMetas[i].Type == ct {
			return i
		}
	}

	return -1
}

func builtinMeta(ct CheckType) *CheckTypeMeta {
	for i := range checkTypesRegistry {
		if checkTypesRegistry[i].Type == ct {
			return &checkTypesRegistry[i]
		}
	}

	return nil
}

// GetCheckTypeMeta returns the metadata for a given check type, or nil if not found.
func GetCheckTypeMeta(checkType CheckType) *CheckTypeMeta {
	if meta := builtinMeta(checkType); meta != nil {
		return meta
	}

	registeredMu.RLock()
	defer registeredMu.RUnlock()

	if idx := registeredIndex(checkType); idx >= 0 {
		meta := registeredMetas[idx]

		return &meta
	}

	return nil
}

// ListCheckTypeMetas returns every registered check type's metadata: the
// built-ins, then the runtime (plugin) types.
func ListCheckTypeMetas() []CheckTypeMeta {
	registeredMu.RLock()
	defer registeredMu.RUnlock()

	result := make([]CheckTypeMeta, 0, len(checkTypesRegistry)+len(registeredMetas))
	result = append(result, checkTypesRegistry...)
	result = append(result, registeredMetas...)

	return result
}

// MatchesLabels returns true if the check type has any of the given labels.
func (m *CheckTypeMeta) MatchesLabels(labels []string) bool {
	for _, want := range labels {
		if slices.Contains(m.Labels, want) {
			return true
		}
	}

	return false
}

// ListSampleOptionType represents the type of sample configuration to retrieve.
type ListSampleOptionType uint8

// Sample option types.
const (
	// Default represents standard sample configurations for normal operation.
	Default ListSampleOptionType = iota
	// Demo represents sample configurations optimized for demonstration purposes.
	Demo ListSampleOptionType = iota
	// Test represents sample configurations for testing scenarios.
	Test ListSampleOptionType = iota
)

// ListSampleOptions represents options for listing check types.
type ListSampleOptions struct {
	Type    ListSampleOptionType
	BaseURL string // Base URL for self-referencing checks (e.g., fake API)
}

// ListCheckTypes returns a list of supported check types based on the provided options.
func ListCheckTypes(_ *ListSampleOptions) []CheckType {
	return []CheckType{
		CheckTypeHTTP,
		CheckTypeTCP,
		CheckTypeICMP,
		CheckTypeDNS,
		CheckTypeHeartbeat,
		CheckTypeEmail,
		CheckTypeDomain,
		CheckTypeSSL,
		CheckTypeSMTP,
		CheckTypeUDP,
		CheckTypeSSH,
		CheckTypePOP3,
		CheckTypeIMAP,
		CheckTypeWebSocket,
		CheckTypePostgreSQL,
		CheckTypeFTP,
		CheckTypeSFTP,
		CheckTypeJS,
		CheckTypeMySQL,
		CheckTypeRedis,
		CheckTypeMongoDB,
		CheckTypeMSSQL,
		CheckTypeOracle,
		CheckTypeClickHouse,
		CheckTypeGRPC,
		CheckTypeKafka,
		CheckTypeMQTT,
		CheckTypeMQTTListen,
		CheckTypeA2S,
		CheckTypeMinecraft,
		CheckTypeRabbitMQ,
		CheckTypeSNMP,
		CheckTypeDocker,
		CheckTypeSystemd,
		CheckTypeHost,
		CheckTypeBrowser,
		CheckTypeFreeboxLine,
		CheckTypeDNSBL,
		CheckTypeSIP,
		CheckTypeKubernetes,
		CheckTypeNTP,
		CheckTypeRDP,
		CheckTypeVNC,
		CheckTypeSOCKS5,
		CheckTypePrometheus,
		CheckTypePrivateLocation,
		CheckTypeCrawl,
		CheckTypeHealth,
		CheckTypeVendorStatus,
		CheckTypeSleep,
		CheckTypeLANScan,
		CheckTypePterodactyl,
	}
}
