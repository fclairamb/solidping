// Package exporters turns a SolidPing export document into the configuration
// format of another monitoring tool, so that leaving SolidPing needs neither an
// AI assistant nor API calls (issue 1303).
package exporters

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkhttp"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// ErrNothingToExport reports a document none of whose checks maps to Gatus.
var ErrNothingToExport = errors.New("no check could be mapped to a Gatus endpoint")

const (
	condConnected = "[CONNECTED] == true"
	condRcodeOK   = "[DNS_RCODE] == NOERROR"

	gatusYAMLIndent = 2
	hoursPerDay     = 24
	statusClassSpan = 100

	defaultHTTPSPort    = 443
	defaultDNSResolver  = "8.8.8.8"
	defaultDNSQueryType = "A"
	defaultDomainDays   = 30
	// minDomainInterval is the smallest interval Gatus accepts on an endpoint
	// with a [DOMAIN_EXPIRATION] condition.
	minDomainInterval = 5 * time.Minute

	heartbeatTokenPlaceholder = "CHANGE-ME"

	cfgKeyURL     = "url"
	cfgKeyHost    = "host"
	cfgKeyPort    = "port"
	cfgKeyTimeout = "timeout"
)

// GatusConfig is the subset of a Gatus config.yaml the exporter writes.
//
//nolint:tagliatelle // field names are Gatus's kebab-case, not ours
type GatusConfig struct {
	Endpoints         []GatusEndpoint         `yaml:"endpoints,omitempty"`
	ExternalEndpoints []GatusExternalEndpoint `yaml:"external-endpoints,omitempty"`
}

// GatusEndpoint is one entry of the Gatus `endpoints:` list.
type GatusEndpoint struct {
	Name       string            `yaml:"name"`
	Group      string            `yaml:"group,omitempty"`
	Enabled    *bool             `yaml:"enabled,omitempty"`
	URL        string            `yaml:"url"`
	Method     string            `yaml:"method,omitempty"`
	Body       string            `yaml:"body,omitempty"`
	Headers    map[string]string `yaml:"headers,omitempty"`
	Interval   string            `yaml:"interval,omitempty"`
	DNS        *GatusDNS         `yaml:"dns,omitempty"`
	SSH        *GatusSSH         `yaml:"ssh,omitempty"`
	Client     *GatusClient      `yaml:"client,omitempty"`
	Conditions []string          `yaml:"conditions"`
}

// GatusDNS is the `dns:` block of a Gatus endpoint.
//
//nolint:tagliatelle // Gatus's kebab-case
type GatusDNS struct {
	QueryName string `yaml:"query-name"`
	QueryType string `yaml:"query-type"`
}

// GatusSSH is the `ssh:` block of a Gatus endpoint. Both fields are always
// written: an empty pair makes Gatus test connectivity only.
type GatusSSH struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// GatusClient is the `client:` block of a Gatus endpoint.
//
//nolint:tagliatelle // Gatus's kebab-case
type GatusClient struct {
	Insecure       bool   `yaml:"insecure,omitempty"`
	IgnoreRedirect bool   `yaml:"ignore-redirect,omitempty"`
	Timeout        string `yaml:"timeout,omitempty"`
}

// GatusExternalEndpoint is one entry of the Gatus `external-endpoints:` list
// (a push endpoint, the counterpart of a SolidPing heartbeat check).
type GatusExternalEndpoint struct {
	Name    string `yaml:"name"`
	Group   string `yaml:"group,omitempty"`
	Enabled *bool  `yaml:"enabled,omitempty"`
	Token   string `yaml:"token"`
}

// GatusResult is the outcome of an export: the config, and what did not map.
type GatusResult struct {
	Config   GatusConfig
	Warnings []string
}

// ToGatus converts a SolidPing export document into a Gatus configuration.
// What has no Gatus equivalent is skipped or dropped, and reported in Warnings.
func ToGatus(doc *checks.ExportDocument) (*GatusResult, error) {
	exp := &gatusExporter{names: map[string]int{}}

	for idx := range doc.Checks {
		exp.convert(&doc.Checks[idx])
	}

	if len(exp.result.Config.Endpoints) == 0 && len(exp.result.Config.ExternalEndpoints) == 0 {
		return nil, ErrNothingToExport
	}

	if len(doc.Channels) > 0 {
		exp.warnDocf("%d notification channel(s) were not exported: configure Gatus `alerting:` "+
			"and add `alerts:` to the endpoints", len(doc.Channels))
	}

	if len(doc.StatusPages) > 0 || len(doc.MaintenanceWindows) > 0 {
		exp.warnDocf("status pages and maintenance windows were not exported: Gatus has a single " +
			"built-in status page and a global `maintenance:` block")
	}

	return &exp.result, nil
}

// commentSafe makes s safe to write inside a YAML comment line: YAML ends a
// comment at any line break (CR, LF, NEL, LS, PS), so a break in check data
// would turn the rest of the warning into live YAML. Every line break and
// every other control or format rune becomes a space.
func commentSafe(text string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) ||
			char == '\u0085' || char == '\u2028' || char == '\u2029' {
			return ' '
		}

		return char
	}, text)
}

// RenderGatusYAML renders a result as a commented Gatus config.yaml.
func RenderGatusYAML(res *GatusResult, organization string) ([]byte, error) {
	var buf bytes.Buffer

	buf.WriteString("# Gatus configuration written by `sp checks export --format gatus`")

	if organization != "" {
		buf.WriteString(" from the SolidPing organization " + commentSafe(strconv.Quote(organization)))
	}

	buf.WriteString(".\n# Gatus documentation: https://github.com/TwiN/gatus\n")

	if len(res.Warnings) > 0 {
		buf.WriteString("#\n# Not exported, or exported with changes:\n")

		for _, w := range res.Warnings {
			buf.WriteString("#   - " + commentSafe(w) + "\n")
		}
	}

	buf.WriteString("\n")

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(gatusYAMLIndent)

	if err := enc.Encode(res.Config); err != nil {
		return nil, fmt.Errorf("encode gatus yaml: %w", err)
	}

	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encode gatus yaml: %w", err)
	}

	return buf.Bytes(), nil
}

type gatusExporter struct {
	result GatusResult
	names  map[string]int
}

func (e *gatusExporter) warnDocf(format string, args ...any) {
	e.result.Warnings = append(e.result.Warnings, fmt.Sprintf(format, args...))
}

func (e *gatusExporter) warnf(check *checks.ExportCheck, format string, args ...any) {
	e.result.Warnings = append(e.result.Warnings,
		strconv.Quote(check.Slug)+": "+fmt.Sprintf(format, args...))
}

// uniqueName returns a Gatus endpoint name unique within its group: Gatus
// keys endpoints by group and name, SolidPing by slug.
func (e *gatusExporter) uniqueName(check *checks.ExportCheck) string {
	name := check.Name
	if name == "" {
		name = check.Slug
	}

	key := check.Group + "\x00" + name
	e.names[key]++

	if e.names[key] > 1 {
		return name + " (" + check.Slug + ")"
	}

	return name
}

func (e *gatusExporter) convert(check *checks.ExportCheck) {
	cfg := check.Config
	if cfg == nil {
		cfg = map[string]any{}
	}

	var (
		endpoint *GatusEndpoint
		used     []string
	)

	//exhaustive:ignore
	switch checkerdef.CheckType(check.Type) {
	case checkerdef.CheckTypeHTTP:
		endpoint, used = e.httpEndpoint(check, cfg)
	case checkerdef.CheckTypeTCP:
		endpoint, used = e.tcpEndpoint(check, cfg)
	case checkerdef.CheckTypeUDP:
		endpoint, used = e.hostPortEndpoint(check, cfg, "udp")
	case checkerdef.CheckTypeICMP:
		endpoint, used = e.icmpEndpoint(check, cfg)
	case checkerdef.CheckTypeDNS:
		endpoint, used = e.dnsEndpoint(check, cfg)
	case checkerdef.CheckTypeSSH:
		endpoint, used = e.sshEndpoint(check, cfg)
	case checkerdef.CheckTypeWebSocket:
		endpoint, used = e.websocketEndpoint(check, cfg)
	case checkerdef.CheckTypeSSL:
		endpoint, used = e.sslEndpoint(check, cfg)
	case checkerdef.CheckTypeDomain:
		endpoint, used = e.domainEndpoint(check, cfg)
	case checkerdef.CheckTypeHeartbeat:
		e.heartbeat(check)

		return
	default:
		e.warnf(check, "skipped: %s checks have no Gatus equivalent", check.Type)

		return
	}

	if endpoint == nil {
		return
	}

	e.warnUnmapped(check, cfg, used)
	e.result.Config.Endpoints = append(e.result.Config.Endpoints, *endpoint)
}

// base fills the fields every endpoint shares.
func (e *gatusExporter) base(check *checks.ExportCheck, url string) *GatusEndpoint {
	endpoint := &GatusEndpoint{
		Name:     e.uniqueName(check),
		Group:    check.Group,
		URL:      url,
		Interval: gatusDuration(check.Period),
	}

	if !check.Enabled {
		disabled := false
		endpoint.Enabled = &disabled
	}

	return endpoint
}

// warnUnmapped reports the config keys the exporter did not carry over.
func (e *gatusExporter) warnUnmapped(check *checks.ExportCheck, cfg map[string]any, used []string) {
	known := map[string]bool{}
	for _, key := range used {
		known[key] = true
	}

	var dropped []string

	for key, value := range cfg {
		if known[key] || isZero(value) {
			continue
		}

		dropped = append(dropped, key)
	}

	if len(dropped) == 0 {
		return
	}

	sort.Strings(dropped)

	for idx, key := range dropped {
		dropped[idx] = strconv.Quote(key)
	}

	e.warnf(check, "settings with no Gatus equivalent were dropped: %s", strings.Join(dropped, ", "))
}

//nolint:cyclop // one linear pass over the http settings
func (e *gatusExporter) httpEndpoint(
	check *checks.ExportCheck, cfg map[string]any,
) (*GatusEndpoint, []string) {
	url := str(cfg[cfgKeyURL])
	if url == "" {
		e.warnf(check, "skipped: the http check has no url")

		return nil, nil
	}

	endpoint := e.base(check, url)
	used := []string{
		cfgKeyURL, "method", "body", "headers", cfgKeyTimeout, "verifySsl", "followRedirects",
		"expected_status", "expected_status_codes", "body_expect", "body_reject", "body_pattern",
		"body_pattern_reject", "json_path_assertions",
	}

	if method := strings.ToUpper(str(cfg["method"])); method != "" && method != "GET" {
		endpoint.Method = method
	}

	endpoint.Body = str(cfg["body"])
	endpoint.Headers = strMap(cfg["headers"])

	client := &GatusClient{Timeout: gatusDuration(str(cfg[cfgKeyTimeout]))}

	if v, ok := cfg["verifySsl"].(bool); ok && !v {
		client.Insecure = true
	}

	if v, ok := cfg["followRedirects"].(bool); ok && !v {
		client.IgnoreRedirect = true
	}

	if *client != (GatusClient{}) {
		endpoint.Client = client
	}

	endpoint.Conditions = append(endpoint.Conditions, e.statusConditions(check, cfg)...)

	if v := str(cfg["body_expect"]); v != "" {
		endpoint.Conditions = append(endpoint.Conditions, "[BODY] == pat(*"+v+"*)")
	}

	if v := str(cfg["body_reject"]); v != "" {
		endpoint.Conditions = append(endpoint.Conditions, "[BODY] != pat(*"+v+"*)")
	}

	for key, operator := range map[string]string{"body_pattern": "==", "body_pattern_reject": "!="} {
		pattern := str(cfg[key])
		if pattern == "" {
			continue
		}

		if glob, ok := regexToGlob(pattern); ok {
			endpoint.Conditions = append(endpoint.Conditions, "[BODY] "+operator+" pat("+glob+")")
		} else {
			e.warnf(check, "%q %q dropped: Gatus has no regular expressions, only pat() globs", key, pattern)
		}
	}

	if raw, ok := cfg["json_path_assertions"]; ok && raw != nil {
		endpoint.Conditions = append(endpoint.Conditions, e.assertionConditions(check, raw)...)
	}

	return endpoint, used
}

// statusConditions maps the expected status settings onto [STATUS] conditions.
// SolidPing expects 2XX when nothing is set.
func (e *gatusExporter) statusConditions(check *checks.ExportCheck, cfg map[string]any) []string {
	codes := strList(cfg["expected_status_codes"])

	if len(codes) == 0 {
		if code, ok := toInt(cfg["expected_status"]); ok && code != 0 {
			return []string{"[STATUS] == " + strconv.Itoa(code)}
		}

		codes = []string{"2XX"}
	}

	if len(codes) == 1 {
		if class, ok := statusClass(codes[0]); ok {
			return []string{
				fmt.Sprintf("[STATUS] >= %d", class),
				fmt.Sprintf("[STATUS] < %d", class+statusClassSpan),
			}
		}

		return []string{"[STATUS] == " + codes[0]}
	}

	var expanded []string

	for _, code := range codes {
		if class, ok := statusClass(code); ok {
			for c := class; c < class+statusClassSpan; c++ {
				expanded = append(expanded, strconv.Itoa(c))
			}

			continue
		}

		if _, err := strconv.Atoi(code); err != nil {
			e.warnf(check, "expected status %q dropped: not a status code", code)

			continue
		}

		expanded = append(expanded, code)
	}

	if len(expanded) == 0 {
		return nil
	}

	return []string{"[STATUS] == any(" + strings.Join(expanded, ", ") + ")"}
}

// statusClass parses a wildcard like "2XX" into its first code (200).
func statusClass(code string) (int, bool) {
	upper := strings.ToUpper(code)
	if len(upper) != 3 || upper[1:] != "XX" || upper[0] < '1' || upper[0] > '5' {
		return 0, false
	}

	return int(upper[0]-'0') * statusClassSpan, true
}

// assertionConditions maps a JSONPath assertion tree onto Gatus conditions.
// Gatus ANDs its conditions, so only a single assertion or an AND of
// assertions maps.
func (e *gatusExporter) assertionConditions(check *checks.ExportCheck, raw any) []string {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}

	var root checkhttp.AssertionNode
	if err := json.Unmarshal(encoded, &root); err != nil {
		e.warnf(check, "json_path_assertions dropped: unreadable")

		return nil
	}

	leaves := []checkhttp.AssertionNode{root}
	if root.Type == checkhttp.NodeTypeAnd {
		leaves = root.Children
	}

	var out []string

	for idx := range leaves {
		leaf := &leaves[idx]

		cond, ok := assertionCondition(leaf)
		if !ok {
			e.warnf(check, "JSONPath assertion on %q (%q) dropped: no Gatus equivalent", leaf.Path, leaf.Operator)

			continue
		}

		out = append(out, cond)
	}

	return out
}

// gatusComparison maps a SolidPing assertion operator to a Gatus comparison.
func gatusComparison(operator string) (string, bool) {
	switch operator {
	case "eq":
		return "==", true
	case "neq":
		return "!=", true
	case "gt":
		return ">", true
	case "gte":
		return ">=", true
	case "lt":
		return "<", true
	case "lte":
		return "<=", true
	default:
		return "", false
	}
}

func assertionCondition(node *checkhttp.AssertionNode) (string, bool) {
	if node.Type != checkhttp.NodeTypeAssertion || node.IgnoreCase {
		return "", false
	}

	path, ok := gatusBodyPath(node.Path)
	if !ok {
		return "", false
	}

	switch node.Operator {
	case "exists":
		return "has(" + path + ") == true", true
	case "not_exists":
		return "has(" + path + ") == false", true
	case "contains":
		return path + " == pat(*" + node.Value + "*)", true
	case "not_contains":
		return path + " != pat(*" + node.Value + "*)", true
	case "regex":
		glob, isGlob := regexToGlob(node.Value)
		if !isGlob {
			return "", false
		}

		return path + " == pat(" + glob + ")", true
	}

	operator, known := gatusComparison(node.Operator)
	if !known {
		return "", false
	}

	return path + " " + operator + " " + node.Value, true
}

// gatusBodyPathRe accepts the JSONPath forms Gatus can address: dotted keys
// and array indexes.
var gatusBodyPathRe = regexp.MustCompile(`^\$((\.[A-Za-z0-9_-]+)|(\[[0-9]+\]))*$`)

// gatusBodyPath turns "$.data.name" into "[BODY].data.name".
func gatusBodyPath(path string) (string, bool) {
	if !gatusBodyPathRe.MatchString(path) {
		return "", false
	}

	return "[BODY]" + strings.TrimPrefix(path, "$"), true
}

// regexToGlob reverses the importer's glob-to-regex translation: an anchored
// pattern made of literal parts joined by ".*" becomes a Gatus pat() glob.
// An unanchored side reads as a "*" on that side.
func regexToGlob(pattern string) (string, bool) {
	prefix, suffix := "*", "*"

	if strings.HasPrefix(pattern, "^") {
		pattern = pattern[1:]
		prefix = ""
	}

	if strings.HasSuffix(pattern, "$") && !strings.HasSuffix(pattern, `\$`) {
		pattern = pattern[:len(pattern)-1]
		suffix = ""
	}

	parts := strings.Split(pattern, ".*")
	for i, part := range parts {
		literal := unquoteMeta(part)
		if regexp.QuoteMeta(literal) != part || strings.Contains(literal, "*") {
			return "", false
		}

		parts[i] = literal
	}

	return prefix + strings.Join(parts, "*") + suffix, true
}

// unquoteMeta removes the backslashes regexp.QuoteMeta adds.
func unquoteMeta(quoted string) string {
	var builder strings.Builder

	for i := 0; i < len(quoted); i++ {
		if quoted[i] == '\\' && i+1 < len(quoted) {
			i++
		}

		builder.WriteByte(quoted[i])
	}

	return builder.String()
}

func (e *gatusExporter) tcpEndpoint(check *checks.ExportCheck, cfg map[string]any) (*GatusEndpoint, []string) {
	scheme := "tcp"
	if v, ok := cfg["tls"].(bool); ok && v {
		scheme = "tls"
	}

	endpoint, used := e.hostPortEndpoint(check, cfg, scheme)

	return endpoint, append(used, "tls")
}

func (e *gatusExporter) hostPortEndpoint(
	check *checks.ExportCheck, cfg map[string]any, scheme string,
) (*GatusEndpoint, []string) {
	host := str(cfg[cfgKeyHost])
	port, _ := toInt(cfg[cfgKeyPort])

	if host == "" || port == 0 {
		e.warnf(check, "skipped: the %s check has no host and port", check.Type)

		return nil, nil
	}

	endpoint := e.base(check, scheme+"://"+net.JoinHostPort(host, strconv.Itoa(port)))
	endpoint.Conditions = []string{condConnected}
	endpoint.Client = timeoutClient(cfg)

	return endpoint, []string{cfgKeyHost, cfgKeyPort, cfgKeyTimeout}
}

func (e *gatusExporter) icmpEndpoint(check *checks.ExportCheck, cfg map[string]any) (*GatusEndpoint, []string) {
	host := str(cfg[cfgKeyHost])
	if host == "" {
		e.warnf(check, "skipped: the icmp check has no host")

		return nil, nil
	}

	endpoint := e.base(check, "icmp://"+host)
	endpoint.Conditions = []string{condConnected}
	endpoint.Client = timeoutClient(cfg)

	return endpoint, []string{cfgKeyHost, cfgKeyTimeout, "count", "interval"}
}

func (e *gatusExporter) dnsEndpoint(check *checks.ExportCheck, cfg map[string]any) (*GatusEndpoint, []string) {
	host := str(cfg[cfgKeyHost])
	if host == "" {
		e.warnf(check, "skipped: the dns check has no host")

		return nil, nil
	}

	resolver := str(cfg["nameserver"])
	if resolver == "" {
		resolver = defaultDNSResolver
		e.warnf(check, "the system resolver has no Gatus equivalent: querying %s", defaultDNSResolver)
	}

	queryType := strings.ToUpper(str(cfg["record_type"]))
	if queryType == "" {
		queryType = defaultDNSQueryType
	}

	endpoint := e.base(check, resolver)
	endpoint.DNS = &GatusDNS{QueryName: host, QueryType: queryType}
	endpoint.Conditions = []string{condRcodeOK}
	endpoint.Client = timeoutClient(cfg)

	values := append(strList(cfg["expected_values"]), strList(cfg["expected_ips"])...)

	switch len(values) {
	case 0:
	case 1:
		endpoint.Conditions = append(endpoint.Conditions, "[BODY] == "+values[0])
	default:
		e.warnf(check, "expected values dropped: Gatus compares the answer to a single value")
	}

	return endpoint, []string{
		cfgKeyHost, "nameserver", "record_type", "expected_values", "expected_ips",
		cfgKeyTimeout,
	}
}

func (e *gatusExporter) sshEndpoint(check *checks.ExportCheck, cfg map[string]any) (*GatusEndpoint, []string) {
	host := str(cfg[cfgKeyHost])
	if host == "" {
		e.warnf(check, "skipped: the ssh check has no host")

		return nil, nil
	}

	port, _ := toInt(cfg[cfgKeyPort])
	if port == 0 {
		port = 22
	}

	endpoint := e.base(check, "ssh://"+net.JoinHostPort(host, strconv.Itoa(port)))
	endpoint.SSH = &GatusSSH{Username: str(cfg["username"])}
	endpoint.Conditions = []string{condConnected}
	endpoint.Client = timeoutClient(cfg)

	if endpoint.SSH.Username != "" {
		e.warnf(check, "SSH credentials are never exported: fill in the password")
	}

	return endpoint, []string{cfgKeyHost, cfgKeyPort, "username", cfgKeyTimeout}
}

func (e *gatusExporter) websocketEndpoint(
	check *checks.ExportCheck, cfg map[string]any,
) (*GatusEndpoint, []string) {
	url := str(cfg[cfgKeyURL])
	if url == "" {
		e.warnf(check, "skipped: the websocket check has no url")

		return nil, nil
	}

	endpoint := e.base(check, url)
	endpoint.Body = str(cfg["send"])
	endpoint.Headers = strMap(cfg["headers"])
	endpoint.Conditions = []string{condConnected}
	endpoint.Client = timeoutClient(cfg)

	if expect := str(cfg["expect"]); expect != "" {
		endpoint.Conditions = append(endpoint.Conditions, "[BODY] == pat(*"+expect+"*)")
	}

	return endpoint, []string{cfgKeyURL, "send", "headers", "expect", cfgKeyTimeout}
}

// sslEndpoint maps a certificate check onto a tls:// endpoint with a
// [CERTIFICATE_EXPIRATION] condition at the critical threshold.
func (e *gatusExporter) sslEndpoint(check *checks.ExportCheck, cfg map[string]any) (*GatusEndpoint, []string) {
	host := str(cfg[cfgKeyHost])
	if host == "" {
		e.warnf(check, "skipped: the ssl check has no host")

		return nil, nil
	}

	port, _ := toInt(cfg[cfgKeyPort])
	if port == 0 {
		port = defaultHTTPSPort
	}

	days := firstPositive(cfg, "criticalDays", "thresholdDays", "warningDays")
	if days == 0 {
		days = defaultDomainDays
	}

	endpoint := e.base(check, "tls://"+net.JoinHostPort(host, strconv.Itoa(port)))
	endpoint.Conditions = []string{condConnected, fmt.Sprintf("[CERTIFICATE_EXPIRATION] > %dh", days*hoursPerDay)}
	endpoint.Client = timeoutClient(cfg)

	return endpoint, []string{
		cfgKeyHost, cfgKeyPort, "criticalDays", "thresholdDays", "warningDays",
		cfgKeyTimeout, "serverName",
	}
}

// domainEndpoint maps a domain-expiry check onto an endpoint whose only
// condition is [DOMAIN_EXPIRATION].
func (e *gatusExporter) domainEndpoint(
	check *checks.ExportCheck, cfg map[string]any,
) (*GatusEndpoint, []string) {
	domain := str(cfg["domain"])
	if domain == "" {
		e.warnf(check, "skipped: the domain check has no domain")

		return nil, nil
	}

	days := firstPositive(cfg, "thresholdDays", "criticalDays", "warningDays")
	if days == 0 {
		days = defaultDomainDays
	}

	endpoint := e.base(check, "https://"+domain)
	endpoint.Conditions = []string{fmt.Sprintf("[DOMAIN_EXPIRATION] > %dh", days*hoursPerDay)}

	if interval, err := time.ParseDuration(endpoint.Interval); err != nil || interval < minDomainInterval {
		endpoint.Interval = gatusDuration(minDomainInterval.String())
	}

	return endpoint, []string{"domain", "thresholdDays", "criticalDays", "warningDays", "method"}
}

// heartbeat maps a heartbeat check onto a Gatus external endpoint. Its token
// is a secret Gatus needs and SolidPing never exports.
func (e *gatusExporter) heartbeat(check *checks.ExportCheck) {
	external := GatusExternalEndpoint{
		Name:  e.uniqueName(check),
		Group: check.Group,
		Token: heartbeatTokenPlaceholder,
	}

	if !check.Enabled {
		disabled := false
		external.Enabled = &disabled
	}

	e.result.Config.ExternalEndpoints = append(e.result.Config.ExternalEndpoints, external)
	e.warnf(check, "exported as an external endpoint: replace the %s token and point the sender at "+
		"Gatus's /api/v1/endpoints/{key}/external", heartbeatTokenPlaceholder)
}

func timeoutClient(cfg map[string]any) *GatusClient {
	timeout := gatusDuration(str(cfg[cfgKeyTimeout]))
	if timeout == "" {
		return nil
	}

	return &GatusClient{Timeout: timeout}
}

// gatusDuration normalizes a SolidPing period or timeout ("00:01:00", "PT1M",
// "1m0s") into a short Go duration ("1m"). Empty when unset or unreadable.
func gatusDuration(raw string) string {
	if raw == "" {
		return ""
	}

	var duration timeutils.Duration
	if err := duration.Scan(raw); err != nil || duration <= 0 {
		return ""
	}

	value := time.Duration(duration)

	switch {
	case value%time.Hour == 0:
		return strconv.FormatInt(int64(value/time.Hour), 10) + "h"
	case value%time.Minute == 0:
		return strconv.FormatInt(int64(value/time.Minute), 10) + "m"
	case value%time.Second == 0:
		return strconv.FormatInt(int64(value/time.Second), 10) + "s"
	default:
		return value.String()
	}
}

func firstPositive(cfg map[string]any, keys ...string) int {
	for _, key := range keys {
		if v, ok := toInt(cfg[key]); ok && v > 0 {
			return v
		}
	}

	return 0
}

func str(v any) string {
	s, _ := v.(string)

	return s
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()

		return int(i), err == nil
	case string:
		i, err := strconv.Atoi(n)

		return i, err == nil
	default:
		return 0, false
	}
}

func strList(v any) []string {
	items, ok := v.([]any)
	if !ok {
		if typed, ok := v.([]string); ok {
			return typed
		}

		return nil
	}

	out := make([]string, 0, len(items))

	for _, item := range items {
		switch typed := item.(type) {
		case string:
			out = append(out, typed)
		case float64, int:
			n, _ := toInt(typed)
			out = append(out, strconv.Itoa(n))
		}
	}

	return out
}

func strMap(v any) map[string]string {
	items, ok := v.(map[string]any)
	if !ok || len(items) == 0 {
		return nil
	}

	out := make(map[string]string, len(items))

	for k, item := range items {
		if s, ok := item.(string); ok {
			out[k] = s
		}
	}

	return out
}

// isZero reports a config value that carries no setting (so dropping it
// deserves no warning).
func isZero(v any) bool {
	switch typed := v.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case bool:
		return !typed
	case float64:
		return typed == 0
	case int:
		return typed == 0
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}
