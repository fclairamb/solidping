package checkdomain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// bootstrapURL is the IANA RDAP bootstrap registry that maps a TLD to the
// RDAP base URL(s) that answer for it.
const bootstrapURL = "https://data.iana.org/rdap/dns.json"

// bootstrapCacheTTL is how long the bootstrap document is cached in-process
// before being re-fetched, so per-check executions don't hit IANA every run.
const bootstrapCacheTTL = 24 * time.Hour

// rdapHTTPTimeout bounds both the bootstrap fetch and the domain query.
const rdapHTTPTimeout = 10 * time.Second

const rdapRoleRegistrar = "registrar"

const rdapEventActionExpiration = "expiration"

// rdapIdentityDigital is the RDAP server of Identity Digital, the registry of
// .io, .sh and .ac.
const rdapIdentityDigital = "https://rdap.identitydigital.services/rdap/"

// rdapServersMissingFromBootstrap lists RDAP servers that answer for TLDs the
// IANA bootstrap registry does not list (ccTLDs are not required to register
// theirs). Without them those TLDs fall back to WHOIS, the less reliable path:
// the IANA WHOIS referral resets connections under load. The bootstrap
// registry wins whenever it lists the TLD, and this table also covers a failed
// bootstrap fetch. Checked on 2026-12-15: absent from the bootstrap file of
// 2026-12-02, and answering with an expiration event.
//
//nolint:gochecknoglobals // read-only table
var rdapServersMissingFromBootstrap = map[string]string{
	"ac": rdapIdentityDigital,
	"io": rdapIdentityDigital,
	"sh": rdapIdentityDigital,
}

// errRDAPUnknownTLD is returned when the bootstrap document has no RDAP
// service registered for the domain's TLD.
var errRDAPUnknownTLD = errors.New("no RDAP service found for TLD")

// errRDAPNoExpirationEvent is returned when the RDAP domain response has no
// "expiration" event.
var errRDAPNoExpirationEvent = errors.New("no expiration event in RDAP response")

// errRDAPRequestFailed is returned when an RDAP HTTP request returns a
// non-200 status.
var errRDAPRequestFailed = errors.New("RDAP request failed")

// rdapResult is the outcome of a successful RDAP lookup.
type rdapResult struct {
	ExpiryDate time.Time
	Registrar  string
}

// bootstrapDoc mirrors the shape of https://data.iana.org/rdap/dns.json:
//
//	{"services": [[["ac"], ["https://rdap.nic.ac/"]], ...]}
//
// Each service entry is a 2-element array: a list of TLDs, and a list of
// RDAP base URLs that serve them.
type bootstrapDoc struct {
	Services [][][]string `json:"services"`
}

// rdapEvent is one entry of a domain response's "events" array.
type rdapEvent struct {
	EventAction string `json:"eventAction"`
	EventDate   string `json:"eventDate"`
}

// rdapEntity is one entry of a domain response's "entities" array.
type rdapEntity struct {
	Roles      []string        `json:"roles"`
	VCardArray json.RawMessage `json:"vcardArray"`
}

// rdapDomainResponse is the subset of RFC 9083's domain object this package
// reads: expiration event and registrar entity.
type rdapDomainResponse struct {
	Events   []rdapEvent  `json:"events"`
	Entities []rdapEntity `json:"entities"`
}

// rdapClient looks up domain expiration/registrar data via RDAP (RFC
// 7480-7484), caching the IANA bootstrap document in-process.
type rdapClient struct {
	httpClient   *http.Client
	bootstrapURL string
	cacheTTL     time.Duration
	// extraServers maps a TLD missing from the bootstrap document to its RDAP
	// base URL (rdapServersMissingFromBootstrap in production).
	extraServers map[string]string
	// retryDelay is the pause before retrying a domain query that failed on a
	// transient error.
	retryDelay time.Duration

	mu          sync.Mutex
	bootstrap   *bootstrapDoc
	bootstrapAt time.Time
}

// newRDAPClient builds a client pointed at the real IANA bootstrap registry.
func newRDAPClient() *rdapClient {
	return &rdapClient{
		// The shared HTTP/1.1 check transport, not http.DefaultTransport: over
		// HTTP/2 one RDAP request canceled mid-blip would strand its pooled
		// connection and fail every later lookup to that registry until the
		// kernel gave up on it (spec 2026-09-28-04).
		httpClient:   &http.Client{Timeout: rdapHTTPTimeout, Transport: checkerdef.CheckHTTPTransport()},
		bootstrapURL: bootstrapURL,
		cacheTTL:     bootstrapCacheTTL,
		extraServers: rdapServersMissingFromBootstrap,
		retryDelay:   defaultLookupRetryDelay,
	}
}

// defaultRDAPClient is the singleton used by production DomainChecker
// instances. It lives at package scope (not on DomainChecker) because
// registry.GetChecker constructs a fresh &DomainChecker{} on every call, so
// an instance-level cache would never actually be reused across executions.
//
//nolint:gochecknoglobals // deliberate process-lifetime cache, see comment above.
var defaultRDAPClient = newRDAPClient()

// lookup resolves the domain's expiration date and registrar via RDAP.
func (c *rdapClient) lookup(ctx context.Context, domain string) (*rdapResult, error) {
	tld := extractTLD(domain)

	base, err := c.baseURLForTLD(ctx, tld)
	if err != nil {
		return nil, err
	}

	return retryTransient(ctx, c.retryDelay, func() (*rdapResult, error) {
		return c.queryDomain(ctx, base, domain)
	})
}

// extractTLD returns the last label of domain, lowercased, with any
// trailing root dot stripped.
func extractTLD(domain string) string {
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))

	idx := strings.LastIndex(domain, ".")
	if idx < 0 {
		return domain
	}

	return domain[idx+1:]
}

// baseURLForTLD resolves tld to an RDAP base URL using the (cached)
// bootstrap document, then the servers it is known to miss.
func (c *rdapClient) baseURLForTLD(ctx context.Context, tld string) (string, error) {
	doc, err := c.bootstrapDocument(ctx)
	if err != nil {
		if extra, ok := c.extraServers[tld]; ok {
			return extra, nil
		}

		return "", err
	}

	const serviceEntryLen = 2 // [tlds, urls]

	for _, entry := range doc.Services {
		if len(entry) < serviceEntryLen {
			continue
		}

		tlds, urls := entry[0], entry[1]
		if len(urls) == 0 {
			continue
		}

		for _, t := range tlds {
			if strings.EqualFold(t, tld) {
				return urls[0], nil
			}
		}
	}

	if extra, ok := c.extraServers[tld]; ok {
		return extra, nil
	}

	return "", fmt.Errorf("%w: %s", errRDAPUnknownTLD, tld)
}

// bootstrapDocument returns the cached bootstrap document, fetching a fresh
// one if the cache is empty or older than cacheTTL.
func (c *rdapClient) bootstrapDocument(ctx context.Context) (*bootstrapDoc, error) {
	c.mu.Lock()
	if c.bootstrap != nil && time.Since(c.bootstrapAt) < c.cacheTTL {
		doc := c.bootstrap
		c.mu.Unlock()

		return doc, nil
	}
	c.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.bootstrapURL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("failed to build RDAP bootstrap request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch RDAP bootstrap document: %w", err)
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, &rdapHTTPError{what: "bootstrap fetch", status: resp.StatusCode}
	}

	var doc bootstrapDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("failed to decode RDAP bootstrap document: %w", err)
	}

	c.mu.Lock()
	c.bootstrap = &doc
	c.bootstrapAt = time.Now()
	c.mu.Unlock()

	return &doc, nil
}

// queryDomain performs GET {base}/domain/{domain} and extracts the
// expiration date and registrar name.
func (c *rdapClient) queryDomain(ctx context.Context, base, domain string) (*rdapResult, error) {
	url := strings.TrimRight(base, "/") + "/domain/" + domain

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("failed to build RDAP domain request: %w", err)
	}

	req.Header.Set("Accept", "application/rdap+json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("RDAP domain query failed: %w", err)
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, &rdapHTTPError{what: "domain query", status: resp.StatusCode}
	}

	var doc rdapDomainResponse
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("failed to decode RDAP domain response: %w", err)
	}

	return parseDomainResponse(&doc)
}

// parseDomainResponse extracts the expiration date and registrar from a
// decoded RDAP domain response.
func parseDomainResponse(doc *rdapDomainResponse) (*rdapResult, error) {
	var expiryStr string

	for i := range doc.Events {
		if doc.Events[i].EventAction == rdapEventActionExpiration {
			expiryStr = doc.Events[i].EventDate

			break
		}
	}

	if expiryStr == "" {
		return nil, errRDAPNoExpirationEvent
	}

	expiry, err := time.Parse(time.RFC3339, expiryStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse RDAP expiration date %q: %w", expiryStr, err)
	}

	var registrar string

	for i := range doc.Entities {
		if hasRole(doc.Entities[i].Roles, rdapRoleRegistrar) {
			registrar = vcardFN(doc.Entities[i].VCardArray)

			break
		}
	}

	return &rdapResult{ExpiryDate: expiry, Registrar: registrar}, nil
}

func hasRole(roles []string, role string) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}

	return false
}

// vcardFN extracts the "fn" (formatted name) property from a jCard
// (RFC 7095) vCardArray, as used by RDAP entities:
//
//	["vcard", [["version", {}, "text", "4.0"], ["fn", {}, "text", "Example Registrar"]]]
//
// Returns "" if the array is malformed or has no "fn" property.
func vcardFN(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	const jCardLen = 2 // [vcard, props]

	var arr []any
	if err := json.Unmarshal(raw, &arr); err != nil || len(arr) < jCardLen {
		return ""
	}

	props, ok := arr[1].([]any)
	if !ok {
		return ""
	}

	const fnPropValueIndex = 3

	for _, p := range props {
		prop, ok := p.([]any)
		if !ok || len(prop) <= fnPropValueIndex {
			continue
		}

		name, _ := prop[0].(string)
		if name != "fn" {
			continue
		}

		if value, ok := prop[fnPropValueIndex].(string); ok {
			return value
		}
	}

	return ""
}
