package importers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// DefaultUptimeComBaseURL is the public Uptime.com API root.
const DefaultUptimeComBaseURL = "https://uptime.com"

const (
	// uptimeComTimeout bounds the whole paginated fetch.
	uptimeComTimeout = 90 * time.Second
	// uptimeComMaxBody bounds one API response.
	uptimeComMaxBody = 8 << 20
	// uptimeComPageSize is the page size requested from GET /checks/.
	uptimeComPageSize = 250
	// uptimeComMaxPages stops a runaway pagination (250 × 200 = 50 000 checks).
	uptimeComMaxPages = 200
	// uptimeComEncryptionTLS is the msp_encryption value that turns TLS on.
	uptimeComEncryptionTLS = "SSL_TLS"
	// uptimeComHTTPSPort is the default port of an https address.
	uptimeComHTTPSPort = 443
	// uptimeComHTTPPort is the default port of an http address.
	uptimeComHTTPPort = 80
)

// Uptime.com check types, normalized by uptimeComType (upper case, letters and
// digits only: "SSL_CERT" and "ssl-cert" both become "SSLCERT").
const (
	uptimeComHTTP        = "HTTP"
	uptimeComDNS         = "DNS"
	uptimeComICMP        = "ICMP"
	uptimeComTCP         = "TCP"
	uptimeComUDP         = "UDP"
	uptimeComSSH         = "SSH"
	uptimeComSMTP        = "SMTP"
	uptimeComPOP         = "POP"
	uptimeComPOP3        = "POP3"
	uptimeComIMAP        = "IMAP"
	uptimeComSSLCert     = "SSLCERT"
	uptimeComWhois       = "WHOIS"
	uptimeComRDAP        = "RDAP"
	uptimeComHeartbeat   = "HEARTBEAT"
	uptimeComWebhook     = "WEBHOOK"
	uptimeComNTP         = "NTP"
	uptimeComBlacklist   = "BLACKLIST"
	uptimeComAPI         = "API"
	uptimeComTransaction = "TRANSACTION"
	uptimeComGroup       = "GROUP"
)

// Uptime.com `msp_expect_string_type` values.
const (
	uptimeComExpectRegex        = "REGEX"
	uptimeComExpectInverseRegex = "INVERSE_REGEX"
)

var (
	// ErrUptimeComTokenRequired is returned when the body carries neither a token nor a payload.
	ErrUptimeComTokenRequired = errors.New("an Uptime.com API token or a pasted Uptime.com JSON payload is required")
	// ErrUptimeComUnauthorized is returned when Uptime.com rejects the token.
	ErrUptimeComUnauthorized = errors.New("the Uptime.com API rejected the token")
	// ErrUptimeComRateLimited is returned when Uptime.com answers 429.
	ErrUptimeComRateLimited = errors.New("the Uptime.com API rate limit was reached, retry in a few minutes")
	// ErrUptimeComAPI is returned for any other non-success API response.
	ErrUptimeComAPI = errors.New("the Uptime.com API returned an error")
	// ErrUptimeComUnreachable is returned when the API could not be reached.
	ErrUptimeComUnreachable = errors.New("the Uptime.com API could not be reached")
)

// UptimeComOptions configures the converter. The token is never an option: it
// arrives with the request body and lives for one Convert call.
type UptimeComOptions struct {
	BaseURL string
	Client  *http.Client
	// PageSize is the page size of the check list; 0 means the default.
	// Exposed so tests can exercise pagination with small fixtures.
	PageSize int
}

// UptimeComConverter converts Uptime.com checks, either fetched from the
// Uptime.com REST API v1 with an API token, or pasted as JSON (a GET
// /api/v1/checks/ response). The token is only sent as the Authorization
// header; it is never stored, logged, or echoed in an error.
type UptimeComConverter struct {
	baseURL  string
	client   *http.Client
	pageSize int
}

// NewUptimeComConverter builds a converter with the supplied options.
func NewUptimeComConverter(opts UptimeComOptions) *UptimeComConverter {
	base := strings.TrimRight(opts.BaseURL, "/")
	if base == "" {
		base = DefaultUptimeComBaseURL
	}

	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: uptimeComTimeout}
	}

	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = uptimeComPageSize
	}

	return &UptimeComConverter{baseURL: base, client: client, pageSize: pageSize}
}

// Source implements Converter.
func (c *UptimeComConverter) Source() string { return SourceUptimeCom }

// uptimeComEnvelope is the union of the accepted object shapes: a token
// request, or a GET /checks/ page.
type uptimeComEnvelope struct {
	Token   string            `json:"token"`
	Count   int               `json:"count"`
	Results []json.RawMessage `json:"results"`
}

// uptimeComCheck is the subset of an Uptime.com check we map.
//
//nolint:tagliatelle // field names are Uptime.com's, not ours
type uptimeComCheck struct {
	PK               int64           `json:"pk"`
	Name             string          `json:"name"`
	CheckType        string          `json:"check_type"`
	Tags             []string        `json:"tags"`
	Locations        []string        `json:"locations"`
	ContactGroups    []string        `json:"contact_groups"`
	Escalations      json.RawMessage `json:"escalations"`
	IsPaused         bool            `json:"is_paused"`
	Protocol         string          `json:"msp_protocol"`
	Interval         int             `json:"msp_interval"`
	Address          string          `json:"msp_address"`
	Port             int             `json:"msp_port"`
	Username         string          `json:"msp_username"`
	Password         string          `json:"msp_password"`
	Proxy            string          `json:"msp_proxy"`
	DNSServer        string          `json:"msp_dns_server"`
	DNSRecordType    string          `json:"msp_dns_record_type"`
	StatusCode       string          `json:"msp_status_code"`
	SendString       string          `json:"msp_send_string"`
	ExpectString     string          `json:"msp_expect_string"`
	ExpectStringType string          `json:"msp_expect_string_type"`
	Encryption       string          `json:"msp_encryption"`
	Threshold        int             `json:"msp_threshold"`
	Headers          string          `json:"msp_headers"`
	Script           string          `json:"msp_script"`
	Notes            string          `json:"msp_notes"`
}

// Convert implements Converter using a background context.
func (c *UptimeComConverter) Convert(input []byte) (*ConversionResult, error) {
	return c.ConvertContext(context.Background(), input)
}

// ConvertContext resolves the input (token fetch or pasted payload) into a list
// of raw checks, then converts them.
func (c *UptimeComConverter) ConvertContext(ctx context.Context, input []byte) (*ConversionResult, error) {
	items, err := c.collect(ctx, input)
	if err != nil {
		return nil, err
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("%w: the Uptime.com payload has no checks", ErrEmptyInput)
	}

	warn := &warnings{}
	doc := newDocument(SourceUptimeCom)
	slugs := newSlugSet()
	alertingNoted := false

	for _, raw := range items {
		var source uptimeComCheck
		if err := json.Unmarshal(raw, &source); err != nil {
			warn.addf("check", "", "check skipped: it could not be decoded")

			continue
		}

		if !alertingNoted && uptimeComHasAlerting(&source) {
			warn.addDocf("contact groups, escalations and probe locations are not imported — configure " +
				"SolidPing integrations and regions instead")

			alertingNoted = true
		}

		if check, ok := convertUptimeComCheck(&source, slugs, warn); ok {
			doc.Checks = append(doc.Checks, check)
		}
	}

	if len(doc.Checks) == 0 {
		return nil, fmt.Errorf("%w: no Uptime.com check could be mapped to a SolidPing check", ErrEmptyInput)
	}

	normalizeChecks(doc, warn)

	return &ConversionResult{Document: doc, Warnings: warn.result()}, nil
}

// uptimeComHasAlerting reports whether a check carries settings that only the
// document-level warning covers.
func uptimeComHasAlerting(source *uptimeComCheck) bool {
	return len(source.ContactGroups) > 0 || len(source.Locations) > 0 || !isEmptyJSON(source.Escalations)
}

// collect returns one raw JSON object per check, from a token fetch or from a
// pasted list page, array of pages, bare array of checks or single check.
func (c *UptimeComConverter) collect(ctx context.Context, input []byte) ([]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 {
		return nil, ErrUptimeComTokenRequired
	}

	if trimmed[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil, fmt.Errorf("parse uptime.com payload: %w", err)
		}

		return flattenUptimeComPages(arr), nil
	}

	var env uptimeComEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, fmt.Errorf("parse uptime.com payload: %w", err)
	}

	if token := strings.TrimSpace(env.Token); token != "" {
		return c.fetch(ctx, token)
	}

	if env.Results != nil {
		return env.Results, nil
	}

	var single uptimeComCheck
	if json.Unmarshal(trimmed, &single) == nil && single.CheckType != "" {
		return []json.RawMessage{json.RawMessage(trimmed)}, nil
	}

	return nil, ErrUptimeComTokenRequired
}

// flattenUptimeComPages turns an array of list pages into the checks they
// hold; an array of checks is returned unchanged.
func flattenUptimeComPages(items []json.RawMessage) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(items))

	for _, item := range items {
		var page struct {
			Results []json.RawMessage `json:"results"`
		}

		if json.Unmarshal(item, &page) == nil && page.Results != nil {
			out = append(out, page.Results...)

			continue
		}

		out = append(out, item)
	}

	return out
}

// fetch reads every page of GET /api/v1/checks/. The `next` link of a page is
// deliberately not followed: the page number is incremented on the fixed base
// URL, so the token can never be sent to a host the response names.
func (c *UptimeComConverter) fetch(ctx context.Context, token string) ([]json.RawMessage, error) {
	var all []json.RawMessage

	for page := 1; page <= uptimeComMaxPages; page++ {
		path := "/api/v1/checks/?page_size=" + strconv.Itoa(c.pageSize) + "&page=" + strconv.Itoa(page)

		body, err := c.get(ctx, token, path)
		if err != nil {
			return nil, err
		}

		var resp struct {
			Count   int               `json:"count"`
			Next    *string           `json:"next"`
			Results []json.RawMessage `json:"results"`
		}

		if json.Unmarshal(body, &resp) != nil {
			return nil, fmt.Errorf("%w: unreadable check list", ErrUptimeComAPI)
		}

		all = append(all, resp.Results...)

		if resp.Next == nil || *resp.Next == "" || len(resp.Results) == 0 || len(all) >= resp.Count {
			return all, nil
		}
	}

	return all, nil
}

// get performs one authenticated GET against the fixed API base.
func (c *UptimeComConverter) get(ctx context.Context, token, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, ErrUptimeComUnreachable
	}

	req.Header.Set("Authorization", "Token "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		// Not wrapped: transport errors can embed the request URL.
		return nil, ErrUptimeComUnreachable
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, uptimeComMaxBody))
	if err != nil {
		return nil, fmt.Errorf("%w: could not read the response body", ErrUptimeComUnreachable)
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%w (HTTP %d)", ErrUptimeComUnauthorized, resp.StatusCode)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, ErrUptimeComRateLimited
	case resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices:
		// The body is intentionally not included: it can echo the request.
		return nil, fmt.Errorf("%w (HTTP %d)", ErrUptimeComAPI, resp.StatusCode)
	}

	return body, nil
}

// uptimeComType normalizes a check_type: upper case, letters and digits only.
func uptimeComType(raw string) string {
	var builder strings.Builder

	for _, r := range strings.ToUpper(raw) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)
		}
	}

	return builder.String()
}

// convertUptimeComCheck maps one Uptime.com check.
//
//nolint:funlen,cyclop // one dispatch per Uptime.com check type
func convertUptimeComCheck(
	source *uptimeComCheck, slugs *slugSet, warn *warnings,
) (checks.ExportCheck, bool) {
	name := strings.TrimSpace(source.Name)
	if name == "" {
		name = source.Address
	}

	if name == "" {
		name = "uptime-com-" + strconv.FormatInt(source.PK, 10)
	}

	typeName := uptimeComType(source.CheckType)

	check := checks.ExportCheck{
		Name:        name,
		Description: strings.TrimSpace(source.Notes),
		Enabled:     !source.IsPaused,
		Period:      secondsToPeriod(source.Interval * 60),
		Config:      map[string]any{},
		Labels:      tagLabels(source.Tags),
	}

	host := uptimeComHost(source.Address)

	switch typeName {
	case uptimeComHTTP:
		check.Type = string(checkerdef.CheckTypeHTTP)
		check.Config = uptimeComHTTPConfig(source, name, warn)
	case uptimeComICMP:
		check.Type = string(checkerdef.CheckTypeICMP)
		check.Config = map[string]any{cfgKeyHost: host}
	case uptimeComDNS:
		check.Type = string(checkerdef.CheckTypeDNS)
		check.Config = uptimeComDNSConfig(source, host)
	case uptimeComTCP:
		check.Type = string(checkerdef.CheckTypeTCP)
		check.Config = uptimeComExchangeConfig(source, host)

		if source.Encryption == uptimeComEncryptionTLS {
			check.Config["tls"] = true
		}
	case uptimeComUDP:
		check.Type = string(checkerdef.CheckTypeUDP)
		check.Config = uptimeComExchangeConfig(source, host)
	case uptimeComSSH:
		check.Type = string(checkerdef.CheckTypeSSH)
		check.Config = uptimeComHostPort(host, source.Port)
	case uptimeComSMTP:
		check.Type = string(checkerdef.CheckTypeSMTP)
		check.Config = uptimeComMailConfig(source, host, true, name, warn)
	case uptimeComPOP, uptimeComPOP3:
		check.Type = string(checkerdef.CheckTypePOP3)
		check.Config = uptimeComMailConfig(source, host, false, name, warn)
	case uptimeComIMAP:
		check.Type = string(checkerdef.CheckTypeIMAP)
		check.Config = uptimeComMailConfig(source, host, false, name, warn)
	case uptimeComNTP:
		check.Type = string(checkerdef.CheckTypeNTP)
		check.Config = uptimeComHostPort(host, source.Port)
	case uptimeComBlacklist:
		check.Type = string(checkerdef.CheckTypeDNSBL)
		check.Config = map[string]any{"target": host}
	case uptimeComSSLCert:
		check.Type = string(checkerdef.CheckTypeSSL)
		check.Config = uptimeComHostPort(host, source.Port)

		if source.Threshold > 0 {
			check.Config["criticalDays"] = source.Threshold
			check.Config["warningDays"] = source.Threshold
		}
	case uptimeComWhois, uptimeComRDAP:
		check.Type = string(checkerdef.CheckTypeDomain)
		check.Config = map[string]any{"domain": host}

		if source.Threshold > 0 {
			check.Config["thresholdDays"] = source.Threshold
		}

		if source.ExpectString != "" {
			warn.addf(name, "msp_expect_string",
				"the expected registration details are not imported — SolidPing watches the expiry date only")
		}
	case uptimeComHeartbeat, uptimeComWebhook:
		check.Type = string(checkerdef.CheckTypeHeartbeat)

		warn.addf(name, "check_type", "imported as a SolidPing heartbeat check — "+
			"the ping URL changes, repoint the job that calls it after the import")
	case uptimeComAPI, uptimeComTransaction:
		warn.addf(name, "check_type", "check skipped: Uptime.com %s checks run a multi-step script, "+
			"recreate it as a SolidPing browser or JavaScript check", source.CheckType)

		return checks.ExportCheck{}, false
	case uptimeComGroup:
		warn.addf(name, "check_type", "check skipped: Uptime.com group checks aggregate other checks — "+
			"use SolidPing check groups and status page sections instead")

		return checks.ExportCheck{}, false
	default:
		warn.addf(name, "check_type",
			"check skipped: Uptime.com type %q has no SolidPing counterpart", source.CheckType)

		return checks.ExportCheck{}, false
	}

	check.Slug = slugs.unique(name)

	if source.Proxy != "" {
		warn.addf(name, "msp_proxy", "the proxy setting is not imported")
	}

	return check, true
}

// uptimeComHost extracts a bare host from an address that may be a hostname,
// an IP, a host:port or a URL.
func uptimeComHost(address string) string {
	trimmed := strings.TrimSpace(address)
	if strings.Contains(trimmed, "://") {
		if parsed, err := url.Parse(trimmed); err == nil && parsed.Hostname() != "" {
			return parsed.Hostname()
		}
	}

	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		return host
	}

	return strings.TrimSuffix(trimmed, "/")
}

// uptimeComHostPort builds a {host, port} config, omitting an unset port.
func uptimeComHostPort(host string, port int) map[string]any {
	cfg := map[string]any{cfgKeyHost: host}
	if port > 0 {
		cfg[cfgKeyPort] = port
	}

	return cfg
}

// uptimeComHTTPConfig builds the http checker config.
func uptimeComHTTPConfig(source *uptimeComCheck, name string, warn *warnings) map[string]any {
	cfg := map[string]any{cfgKeyURL: uptimeComHTTPURL(source)}

	if source.Threshold > 0 {
		cfg[cfgKeyTimeout] = secondsToPeriod(source.Threshold)
	}

	if source.SendString != "" {
		cfg["method"] = "POST"
		cfg["body"] = source.SendString
	}

	if source.ExpectString != "" {
		switch strings.ToUpper(source.ExpectStringType) {
		case uptimeComExpectRegex:
			cfg["body_pattern"] = source.ExpectString
		case uptimeComExpectInverseRegex:
			cfg["body_pattern_reject"] = source.ExpectString
		default:
			cfg["body_expect"] = source.ExpectString
		}
	}

	applyUptimeComStatusCodes(cfg, source.StatusCode, name, warn)

	if headers := parseUptimeComHeaders(source.Headers); len(headers) > 0 {
		applyImportedHeaders(cfg, headers, name, "msp_headers", warn)
	}

	if source.Username != "" || source.Password != "" {
		warn.addf(name, "msp_username",
			"basic-auth credentials were deliberately not imported (SolidPing never re-persists secrets "+
				"from a foreign export) — re-enter them on the check")
	}

	return cfg
}

// uptimeComHTTPURL builds the URL of an HTTP check: the address carries the
// scheme in current accounts; an older bare host gets one from msp_protocol,
// and a non-default msp_port is appended when the address names none.
func uptimeComHTTPURL(source *uptimeComCheck) string {
	address := strings.TrimSpace(source.Address)

	if !strings.Contains(address, "://") {
		scheme := strings.ToLower(strings.TrimSpace(source.Protocol))
		if scheme != srcHTTP && scheme != srcHTTPS {
			scheme = srcHTTPS
		}

		address = scheme + "://" + address
	}

	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.Port() != "" || source.Port <= 0 {
		return address
	}

	defaultPort := uptimeComHTTPSPort
	if parsed.Scheme == srcHTTP {
		defaultPort = uptimeComHTTPPort
	}

	if source.Port != defaultPort {
		parsed.Host = net.JoinHostPort(parsed.Hostname(), strconv.Itoa(source.Port))
	}

	return parsed.String()
}

// applyUptimeComStatusCodes maps msp_status_code ("200", "200,301", "2XX") to
// the http checker's expectations. Anything unreadable is reported.
func applyUptimeComStatusCodes(cfg map[string]any, raw, name string, warn *warnings) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '|'
	})

	codes := make([]string, 0, len(fields))

	for _, field := range fields {
		code := strings.ToUpper(strings.TrimSpace(field))
		if !isStatusCodeToken(code) {
			warn.addf(name, "msp_status_code",
				"status code rule %q is not imported — the check uses the default 2xx expectation", raw)

			return
		}

		codes = append(codes, code)
	}

	if len(codes) == 0 {
		return
	}

	if len(codes) == 1 {
		if code, err := strconv.Atoi(codes[0]); err == nil {
			cfg["expected_status"] = code

			return
		}
	}

	values := make([]any, 0, len(codes))
	for _, code := range codes {
		values = append(values, code)
	}

	cfg["expected_status_codes"] = values
}

// isStatusCodeToken accepts "200" and "2XX" style tokens.
func isStatusCodeToken(token string) bool {
	if len(token) != 3 || token[0] < '1' || token[0] > '5' {
		return false
	}

	allDigits := true

	for _, r := range token[1:] {
		if r < '0' || r > '9' {
			allDigits = false
		}
	}

	return allDigits || token[1:] == "XX"
}

// parseUptimeComHeaders parses the msp_headers text ("Name: value" lines).
// A header repeated on several lines keeps its last value.
func parseUptimeComHeaders(raw string) map[string]any {
	headers := map[string]any{}

	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		name, value, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(name) == "" {
			continue
		}

		headers[strings.TrimSpace(name)] = strings.TrimSpace(value)
	}

	return headers
}

// uptimeComDNSConfig builds the dns checker config.
func uptimeComDNSConfig(source *uptimeComCheck, host string) map[string]any {
	recordType := strings.ToUpper(strings.TrimSpace(source.DNSRecordType))
	if recordType == "" || recordType == "ANY" {
		recordType = "A"
	}

	cfg := map[string]any{cfgKeyHost: host, "record_type": recordType}

	if source.DNSServer != "" {
		cfg["nameserver"] = withDefaultPort(source.DNSServer, dnsDefaultPort)
	}

	expected := strings.FieldsFunc(source.ExpectString, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == ';'
	})

	if len(expected) > 0 {
		values := make([]any, 0, len(expected))
		for _, value := range expected {
			values = append(values, value)
		}

		key := "expected_values"
		if recordType == "A" || recordType == "AAAA" {
			key = "expected_ips"
		}

		cfg[key] = values
	}

	return cfg
}

// uptimeComExchangeConfig builds a tcp/udp config with the optional send/expect strings.
func uptimeComExchangeConfig(source *uptimeComCheck, host string) map[string]any {
	cfg := uptimeComHostPort(host, source.Port)

	if source.SendString != "" {
		cfg["send_data"] = source.SendString
	}

	if source.ExpectString != "" {
		cfg["expect_data"] = source.ExpectString
	}

	return cfg
}

// uptimeComMailConfig builds the smtp/pop3/imap config.
func uptimeComMailConfig(
	source *uptimeComCheck, host string, isSMTP bool, name string, warn *warnings,
) map[string]any {
	cfg := uptimeComHostPort(host, source.Port)

	if source.ExpectString != "" {
		cfg["expect_greeting"] = source.ExpectString
	}

	if source.Encryption == uptimeComEncryptionTLS {
		if isSMTP {
			// The SMTP checker has no tls field: port 465 is implicit TLS by itself,
			// any other port needs starttls.
			if source.Port != smtpImplicitTLSPort {
				cfg["starttls"] = true
			}
		} else {
			cfg["tls"] = true
		}
	}

	if source.Username != "" || source.Password != "" {
		warn.addf(name, "msp_username",
			"credentials were deliberately not imported (SolidPing never re-persists secrets "+
				"from a foreign export) — re-enter them on the check")
	}

	return cfg
}
