// Package checkdomain provides domain expiration monitoring via RDAP (with
// a WHOIS fallback/override).
package checkdomain

import (
	"context"
	"errors"
	"fmt"
	"time"

	whoisparser "github.com/likexian/whois-parser"

	checkconfig "github.com/fclairamb/solidping/server/internal/checkers/checkdomain/config"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// outputKeyMethod is the Output key naming which lookup path answered.
const outputKeyMethod = "method"

// hoursPerDay converts a duration-until-expiry to whole days remaining.
const hoursPerDay = 24

// microsecondsPerMillisecond converts check duration to milliseconds.
const microsecondsPerMillisecond = 1000.0

// errWHOISNoExpirationDate is returned when the WHOIS parser found no
// expiration date in the raw WHOIS reply.
var errWHOISNoExpirationDate = errors.New("could not find expiration date in WHOIS data")

// DomainChecker implements the Checker interface for domain expiration checks.
type DomainChecker struct {
	// rdapClient, whoisFunc and whoisServer are test seams: zero values (the
	// production default) use defaultRDAPClient.lookup / queryWHOIS against
	// the IANA referral. registry.GetChecker constructs a fresh
	// &DomainChecker{} per call, so these must stay optional overrides rather
	// than required constructor args.
	rdapClient  *rdapClient
	whoisFunc   func(ctx context.Context, domain string) (string, error)
	whoisServer string
	// retryDelay is the pause before retrying a WHOIS lookup that failed on a
	// transient error; zero means defaultLookupRetryDelay.
	retryDelay time.Duration
}

// Type returns the check type identifier.
func (c *DomainChecker) Type() checkerdef.CheckType {
	return checkerdef.CheckTypeDomain
}

// Validate checks if the configuration is valid. Every rule lives in the light
// `config` sub-package so an offline validator (`sp checks validate`) can run it
// without linking this checker's execution client.
func (c *DomainChecker) Validate(spec *checkerdef.CheckSpec) error {
	return checkconfig.ValidateSpec(spec)
}

func errorResult(domain string, duration time.Duration, errMsg string) *checkerdef.Result {
	return &checkerdef.Result{
		Status:   checkerdef.StatusDown,
		Duration: duration,
		Output:   map[string]any{checkerdef.OutputKeyDomain: domain, "error": errMsg},
	}
}

func (c *DomainChecker) lookupRDAP(ctx context.Context, domain string) (*rdapResult, error) {
	client := c.rdapClient
	if client == nil {
		client = defaultRDAPClient
	}

	return client.lookup(ctx, domain)
}

func (c *DomainChecker) lookupWHOIS(ctx context.Context, domain string) (*whoisparser.WhoisInfo, error) {
	rawFunc := c.whoisFunc
	if rawFunc == nil {
		rawFunc = func(ctx context.Context, d string) (string, error) { return queryWHOIS(ctx, d, c.whoisServer) }
	}

	retryDelay := c.retryDelay
	if retryDelay == 0 {
		retryDelay = defaultLookupRetryDelay
	}

	raw, err := retryTransient(ctx, retryDelay, func() (string, error) { return rawFunc(ctx, domain) })
	if err != nil {
		return nil, fmt.Errorf("WHOIS lookup failed: %w", err)
	}

	parsed, err := whoisparser.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("failed to parse WHOIS data: %w", err)
	}

	if parsed.Domain.ExpirationDate == "" {
		return nil, errWHOISNoExpirationDate
	}

	return &parsed, nil
}

// Execute performs the domain expiration check and returns the result.
func (c *DomainChecker) Execute(ctx context.Context, config checkerdef.Config) (*checkerdef.Result, error) {
	cfg, err := checkerdef.AssertConfig[*DomainConfig](config)
	if err != nil {
		return nil, err
	}

	start := time.Now()

	expiryDate, registrar, method, lookupErr := c.lookupExpiration(ctx, cfg)
	duration := time.Since(start)

	if lookupErr != nil {
		result := errorResult(cfg.Domain, duration, lookupErr.Error())

		switch {
		case ctx.Err() != nil || errors.Is(lookupErr, context.DeadlineExceeded):
			// The check ran out of time: report it as such, not as a down domain.
			result.Status = checkerdef.StatusTimeout
		case isTransientLookupError(lookupErr):
			// The registry could not be reached (reset, refused, 429, 5xx):
			// that says nothing about the domain, so it is not a down domain.
			result.Status = checkerdef.StatusError
		}

		return result, nil
	}

	daysRemaining := int(time.Until(expiryDate).Hours() / hoursPerDay)

	var status checkerdef.Status

	var severity string

	if cfg.AutoRenew {
		status, severity = autoRenewStatus(time.Now(), expiryDate, cfg.AutoRenewGraceDays)
	} else {
		warningDays, criticalDays := cfg.EffectiveThresholds()
		status, severity = checkerdef.GradedExpiryStatus(daysRemaining, warningDays, criticalDays)
	}

	output := map[string]any{
		checkerdef.OutputKeyDomain: cfg.Domain,
		"expiry_date":              expiryDate.Format(time.RFC3339),
		"days_remaining":           daysRemaining,
		"registrar":                registrar,
		outputKeyMethod:            method,
		"severity":                 severity,
	}

	if cfg.AutoRenew {
		output["auto_renew"] = true
		output["alerts_deferred_until"] = autoRenewDeadline(expiryDate, cfg.AutoRenewGraceDays).UTC().Format(time.RFC3339)
	}

	return &checkerdef.Result{
		Status:   status,
		Duration: duration,
		Metrics: map[string]any{
			"days_remaining": daysRemaining,
			"duration_ms":    float64(duration.Microseconds()) / microsecondsPerMillisecond,
		},
		Output: output,
	}, nil
}

// lookupExpiration resolves the expiration date and registrar for cfg.Domain
// according to cfg.EffectiveMethod():
//   - "rdap": RDAP only, no fallback.
//   - "whois": WHOIS only (legacy path), RDAP never invoked.
//   - "auto" (default): RDAP first, WHOIS fallback on ANY RDAP failure.
func (c *DomainChecker) lookupExpiration(
	ctx context.Context, cfg *DomainConfig,
) (time.Time, string, string, error) {
	switch cfg.EffectiveMethod() {
	case MethodRDAP:
		res, rdapErr := c.lookupRDAP(ctx, cfg.Domain)
		if rdapErr != nil {
			return time.Time{}, "", "", fmt.Errorf("RDAP lookup failed: %w", rdapErr)
		}

		return res.ExpiryDate, res.Registrar, MethodRDAP, nil

	case MethodWHOIS:
		expiry, registrar, err := c.lookupExpirationWHOIS(ctx, cfg.Domain)

		return expiry, registrar, MethodWHOIS, err

	default: // MethodAuto
		res, rdapErr := c.lookupRDAP(ctx, cfg.Domain)
		if rdapErr == nil {
			return res.ExpiryDate, res.Registrar, MethodRDAP, nil
		}

		expiry, registrar, err := c.lookupExpirationWHOIS(ctx, cfg.Domain)
		if err != nil {
			// Keep why RDAP was skipped: the WHOIS error alone hid it.
			err = fmt.Errorf("RDAP lookup failed: %w; %w", rdapErr, err)
		}

		return expiry, registrar, MethodWHOIS, err
	}
}

// lookupExpirationWHOIS performs the WHOIS lookup and parses its expiration
// date, shared by the explicit "whois" method and "auto"'s fallback path.
func (c *DomainChecker) lookupExpirationWHOIS(ctx context.Context, domain string) (time.Time, string, error) {
	parsed, whoisErr := c.lookupWHOIS(ctx, domain)
	if whoisErr != nil {
		return time.Time{}, "", whoisErr
	}

	expiry, parseErr := parseWHOISExpiry(parsed.Domain.ExpirationDate)
	if parseErr != nil {
		return time.Time{}, "", parseErr
	}

	return expiry, parsed.Registrar.Name, nil
}

func parseWHOISExpiry(expiryDateStr string) (time.Time, error) {
	expiryDate, err := time.Parse(time.RFC3339, expiryDateStr)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to parse expiration date %q: %w", expiryDateStr, err)
	}

	return expiryDate, nil
}

// autoRenewDeadline is the moment an auto-renewed domain is late: its expiry
// date plus the grace days.
func autoRenewDeadline(expiryDate time.Time, graceDays int) time.Time {
	return expiryDate.Add(time.Duration(graceDays) * hoursPerDay * time.Hour)
}

// autoRenewStatus grades a domain the registrar renews on its own: up until
// its expiry date (the renewal is expected by then), warning during the grace
// days after it, down once the grace is over without a new expiry date.
func autoRenewStatus(now, expiryDate time.Time, graceDays int) (checkerdef.Status, string) {
	switch {
	case now.Before(expiryDate):
		return checkerdef.StatusUp, checkerdef.SeverityNone
	case now.Before(autoRenewDeadline(expiryDate, graceDays)):
		return checkerdef.StatusWarning, checkerdef.SeverityWarning
	default:
		return checkerdef.StatusDown, checkerdef.SeverityCritical
	}
}
