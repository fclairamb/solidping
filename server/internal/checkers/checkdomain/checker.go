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

	output := map[string]any{
		checkerdef.OutputKeyDomain: cfg.Domain,
		"expiry_date":              expiryDate.Format(time.RFC3339),
		"days_remaining":           daysRemaining,
		"registrar":                registrar,
		outputKeyMethod:            method,
	}

	// The days the thresholds look at: until the registry expiry, or until the
	// date the renewal is already paid for at the registrar.
	gradedDays := daysRemaining

	if paidUntil, ok := cfg.PaidUntilTime(); ok {
		output["paid_until"] = cfg.PaidUntil

		if paidDays, applies := paidDaysRemaining(time.Now(), expiryDate, paidUntil); applies {
			gradedDays = paidDays
			output["paid_days_remaining"] = paidDays
		}
	}

	warningDays, criticalDays := cfg.EffectiveThresholds()
	status, severity := checkerdef.GradedExpiryStatus(gradedDays, warningDays, criticalDays)
	output["severity"] = severity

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

// paidDaysRemaining returns the whole days left until paidUntil, and whether
// they replace the days left until the registry expiry: only while that
// expiry is still ahead (past it, the domain did expire, whatever was paid)
// and when paidUntil is later (once the registrar renewed, the registry date
// is the one to trust).
func paidDaysRemaining(now, expiryDate, paidUntil time.Time) (int, bool) {
	if !now.Before(expiryDate) || !paidUntil.After(expiryDate) {
		return 0, false
	}

	return int(paidUntil.Sub(now).Hours() / hoursPerDay), true
}
