package checkdomain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

func TestDomainChecker_Type(t *testing.T) {
	t.Parallel()

	checker := &DomainChecker{}
	require.Equal(t, checkerdef.CheckTypeDomain, checker.Type())
}

func TestDomainChecker_Validate(t *testing.T) {
	t.Parallel()

	checker := &DomainChecker{}

	tests := []struct {
		name     string
		spec     *checkerdef.CheckSpec
		wantErr  bool
		wantSlug string
	}{
		{
			name: "valid config",
			spec: &checkerdef.CheckSpec{
				Config: map[string]any{
					"domain": "google.com",
				},
			},
			wantErr: false,
			// The checker itself does not sanitize dots; that happens later
			// in the service's sanitizeSlug/ensureUniqueSlug pass.
			wantSlug: "domain-google.com",
		},
		{
			name: "missing domain",
			spec: &checkerdef.CheckSpec{
				Config: map[string]any{},
			},
			wantErr: true,
		},
		{
			name: "valid explicit method",
			spec: &checkerdef.CheckSpec{
				Config: map[string]any{
					"domain": "google.com",
					"method": "rdap",
				},
			},
			wantErr: false,
		},
		{
			name: "invalid method",
			spec: &checkerdef.CheckSpec{
				Config: map[string]any{
					"domain": "google.com",
					"method": "carrier-pigeon",
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := checker.Validate(tt.spec)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.NotEmpty(t, tt.spec.Name)
				require.NotEmpty(t, tt.spec.Slug)
				if tt.wantSlug != "" {
					require.Equal(t, tt.wantSlug, tt.spec.Slug)
				}
			}
		})
	}
}

// ── RDAP/WHOIS dispatch tests ──
//
// These use an httptest fake serving both an IANA-shaped bootstrap document
// and RDAP domain responses, wired in via DomainChecker's unexported
// rdapClient test seam. No real network access.

// fakeRDAPServer serves a bootstrap document advertising rdapTLDs and routes
// GET /rdap/domain/{name} to domainHandler. bootstrapHits/domainHits count
// calls, so tests can assert a path was (not) taken.
type fakeRDAPServer struct {
	*httptest.Server

	bootstrapHits atomic.Int32
	domainHits    atomic.Int32
}

func newFakeRDAPServer(t *testing.T, rdapTLDs []string, domainHandler http.HandlerFunc) *fakeRDAPServer {
	t.Helper()

	fs := &fakeRDAPServer{}

	mux := http.NewServeMux()
	mux.HandleFunc("/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		fs.bootstrapHits.Add(1)

		base := "http://" + r.Host + "/rdap/"
		doc := map[string]any{
			"services": []any{
				[]any{rdapTLDs, []any{base}},
			},
		}
		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(doc); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("/rdap/domain/", func(w http.ResponseWriter, r *http.Request) {
		fs.domainHits.Add(1)
		domainHandler(w, r)
	})

	fs.Server = httptest.NewServer(mux)
	t.Cleanup(fs.Close)

	return fs
}

// client returns an rdapClient wired to this fake server, for injection into
// DomainChecker.rdapClient.
func (fs *fakeRDAPServer) client() *rdapClient {
	return &rdapClient{
		httpClient:   fs.Client(),
		bootstrapURL: fs.URL + "/bootstrap",
		cacheTTL:     time.Hour,
	}
}

// rdapSuccessHandler answers every domain query with an expiration event and
// a registrar entity.
func rdapSuccessHandler(expiry time.Time, registrar string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		resp := map[string]any{
			"events": []any{
				map[string]any{"eventAction": "expiration", "eventDate": expiry.Format(time.RFC3339)},
			},
			"entities": []any{
				map[string]any{
					"roles": []string{"registrar"},
					"vcardArray": []any{
						"vcard",
						[]any{
							[]any{"version", map[string]any{}, "text", "4.0"},
							[]any{"fn", map[string]any{}, "text", registrar},
						},
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/rdap+json")
		writeJSON(w, resp)
	}
}

// rdapMissingExpirationHandler answers with an events array that has no
// "expiration" action.
func rdapMissingExpirationHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		resp := map[string]any{
			"events": []any{
				map[string]any{"eventAction": "registration", "eventDate": "2015-01-01T00:00:00Z"},
			},
		}
		w.Header().Set("Content-Type", "application/rdap+json")
		writeJSON(w, resp)
	}
}

// writeJSON encodes v as the response body, falling back to a 500 on
// encoding failure (which should never happen for these fixed test
// payloads).
func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// rdapErrorHandler answers every domain query with a 500.
func rdapErrorHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// whoisFixtureRegistrar is the registrar name embedded in whoisFixture, for
// tests to assert against.
const whoisFixtureRegistrar = "WHOIS Registrar LLC"

// whoisFixture builds raw WHOIS text (generic gTLD format) that
// likexian/whois-parser can parse, with a fixed registrar and a far-future
// expiration date.
func whoisFixture() string {
	return "Domain Name: EXAMPLE-WHOIS-TEST.COM\n" +
		"Registry Domain ID: 123456_DOMAIN_COM-VRSN\n" +
		"Registrar WHOIS Server: whois.example-registrar.test\n" +
		"Registrar URL: http://www.example-registrar.test\n" +
		"Updated Date: 2025-01-01T00:00:00.0Z\n" +
		"Creation Date: 2015-01-01T00:00:00.0Z\n" +
		"Registrar Registration Expiration Date: 2099-01-01T00:00:00.0Z\n" +
		"Registrar: " + whoisFixtureRegistrar + "\n" +
		"Registrar IANA ID: 9999\n" +
		"Registrar Abuse Contact Email: abuse@example-registrar.test\n" +
		"Registrar Abuse Contact Phone: +1.5555555555\n" +
		"Domain Status: clientTransferProhibited\n" +
		"Name Server: ns1.example-registrar.test\n" +
		"Name Server: ns2.example-registrar.test\n" +
		"DNSSEC: unsigned\n" +
		">>> Last update of WHOIS database: 2025-01-01T00:00:00.0Z <<<\n"
}

// countingWhoisFunc returns an always-succeeding whoisFunc stub returning
// raw, plus a call counter so tests can assert WHOIS was (not) invoked.
func countingWhoisFunc(raw string) (func(context.Context, string) (string, error), *atomic.Int32) {
	var calls atomic.Int32

	return func(context.Context, string) (string, error) {
		calls.Add(1)

		return raw, nil
	}, &calls
}

func TestDomainChecker_Execute_RDAPSuccess(t *testing.T) {
	t.Parallel()

	expiry := time.Now().AddDate(1, 0, 0) // ~1 year out, well past any threshold
	srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(expiry, "RDAP Registrar Inc."))
	whoisFunc, whoisCalls := countingWhoisFunc("")

	for _, method := range []string{"", "auto", "rdap"} {
		t.Run("method="+method, func(t *testing.T) {
			t.Parallel()

			checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
			cfg := &DomainConfig{Domain: "example.com", ThresholdDays: 30, Method: method}

			result, err := checker.Execute(context.Background(), cfg)
			require.NoError(t, err)
			require.Equal(t, checkerdef.StatusUp, result.Status)
			require.Equal(t, "rdap", result.Output["method"])
			require.Equal(t, "RDAP Registrar Inc.", result.Output["registrar"])
			require.Equal(t, int32(0), whoisCalls.Load(), "WHOIS must not be called when RDAP succeeds (positive control)")
		})
	}
}

func TestDomainChecker_Execute_RDAPFailureFallsBackToWHOIS(t *testing.T) {
	t.Parallel()

	srv := newFakeRDAPServer(t, []string{"com"}, rdapErrorHandler())
	whoisFunc, whoisCalls := countingWhoisFunc(whoisFixture())

	checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
	cfg := &DomainConfig{Domain: "example.com", ThresholdDays: 30, Method: "auto"}

	result, err := checker.Execute(context.Background(), cfg)
	require.NoError(t, err)
	require.Equal(t, checkerdef.StatusUp, result.Status)
	require.Equal(t, "whois", result.Output["method"])
	require.Equal(t, whoisFixtureRegistrar, result.Output["registrar"])
	require.Equal(t, int32(1), whoisCalls.Load())
}

func TestDomainChecker_Execute_UnknownTLD(t *testing.T) {
	t.Parallel()

	// Bootstrap only knows "com"; the domain under test is ".zzz".
	srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(time.Now().AddDate(0, 0, 1), "irrelevant"))

	t.Run("auto falls back to whois", func(t *testing.T) {
		t.Parallel()

		whoisFunc, whoisCalls := countingWhoisFunc(whoisFixture())
		checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
		cfg := &DomainConfig{Domain: "example.zzz", ThresholdDays: 30, Method: "auto"}

		result, err := checker.Execute(context.Background(), cfg)
		require.NoError(t, err)
		require.Equal(t, "whois", result.Output["method"])
		require.Equal(t, int32(1), whoisCalls.Load())
	})

	t.Run("rdap does not fall back", func(t *testing.T) {
		t.Parallel()

		whoisFunc, whoisCalls := countingWhoisFunc("")
		checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
		cfg := &DomainConfig{Domain: "example.zzz", ThresholdDays: 30, Method: "rdap"}

		result, err := checker.Execute(context.Background(), cfg)
		require.NoError(t, err)
		require.Equal(t, checkerdef.StatusDown, result.Status)
		require.Contains(t, result.Output["error"], "RDAP lookup failed")
		require.Equal(t, int32(0), whoisCalls.Load())
	})
}

func TestDomainChecker_Execute_MissingExpirationEvent(t *testing.T) {
	t.Parallel()

	srv := newFakeRDAPServer(t, []string{"com"}, rdapMissingExpirationHandler())

	t.Run("auto falls back to whois", func(t *testing.T) {
		t.Parallel()

		whoisFunc, whoisCalls := countingWhoisFunc(whoisFixture())
		checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
		cfg := &DomainConfig{Domain: "example.com", ThresholdDays: 30, Method: "auto"}

		result, err := checker.Execute(context.Background(), cfg)
		require.NoError(t, err)
		require.Equal(t, "whois", result.Output["method"])
		require.Equal(t, int32(1), whoisCalls.Load())
	})

	t.Run("rdap does not fall back", func(t *testing.T) {
		t.Parallel()

		whoisFunc, whoisCalls := countingWhoisFunc("")
		checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
		cfg := &DomainConfig{Domain: "example.com", ThresholdDays: 30, Method: "rdap"}

		result, err := checker.Execute(context.Background(), cfg)
		require.NoError(t, err)
		require.Equal(t, checkerdef.StatusDown, result.Status)
		require.Contains(t, result.Output["error"], "no expiration event")
		require.Equal(t, int32(0), whoisCalls.Load())
	})
}

func TestDomainChecker_Execute_MethodWhoisSkipsRDAPEntirely(t *testing.T) {
	t.Parallel()

	// Even though the fake server would happily answer, method=whois must
	// never contact it at all.
	srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(time.Now().AddDate(0, 0, 1), "irrelevant"))
	whoisFunc, whoisCalls := countingWhoisFunc(whoisFixture())

	checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
	cfg := &DomainConfig{Domain: "example.com", ThresholdDays: 30, Method: "whois"}

	result, err := checker.Execute(context.Background(), cfg)
	require.NoError(t, err)
	require.Equal(t, "whois", result.Output["method"])
	require.Equal(t, int32(1), whoisCalls.Load())
	require.Equal(t, int32(0), srv.bootstrapHits.Load(), "method=whois must never contact RDAP")
	require.Equal(t, int32(0), srv.domainHits.Load(), "method=whois must never contact RDAP")
}

func TestDomainChecker_Execute_GradedExpiryTiers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		daysOut      int
		warningDays  int
		criticalDays int
		wantStatus   checkerdef.Status
		wantSeverity string
	}{
		{
			name: "beyond both tiers → up, no severity",
			// Comfortably beyond both tiers even after the whole-day floor.
			daysOut: 100, warningDays: 30, criticalDays: 7,
			wantStatus: checkerdef.StatusUp, wantSeverity: checkerdef.SeverityNone,
		},
		{
			name:    "inside warning, outside critical → warning",
			daysOut: 20, warningDays: 30, criticalDays: 7,
			wantStatus: checkerdef.StatusWarning, wantSeverity: checkerdef.SeverityWarning,
		},
		{
			name:    "inside critical → down",
			daysOut: 5, warningDays: 30, criticalDays: 7,
			wantStatus: checkerdef.StatusDown, wantSeverity: checkerdef.SeverityCritical,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// A 12h buffer keeps the floor(time.Until/24h) computation from
			// landing one day short of tt.daysOut due to test execution time.
			expiry := time.Now().Add(time.Duration(tt.daysOut)*24*time.Hour + 12*time.Hour)
			srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(expiry, "Registrar"))
			whoisFunc, _ := countingWhoisFunc("")

			checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
			cfg := &DomainConfig{
				Domain:       "example.com",
				WarningDays:  tt.warningDays,
				CriticalDays: tt.criticalDays,
			}

			result, err := checker.Execute(context.Background(), cfg)
			require.NoError(t, err)
			require.Equal(t, tt.wantStatus, result.Status)
			require.Equal(t, tt.wantSeverity, result.Output["severity"])
			require.Equal(t, tt.daysOut, result.Metrics["days_remaining"])
		})
	}
}

func TestDomainChecker_Execute_ContextCancellation(t *testing.T) {
	t.Parallel()

	srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(time.Now().AddDate(0, 0, 1), "irrelevant"))
	whoisFunc, whoisCalls := countingWhoisFunc("")

	checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
	cfg := &DomainConfig{Domain: "example.com", ThresholdDays: 30, Method: "rdap"}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, err := checker.Execute(ctx, cfg)
	require.NoError(t, err)
	require.Equal(t, checkerdef.StatusTimeout, result.Status)
	require.Contains(t, result.Output["error"], "context canceled")
	require.Equal(t, int32(0), whoisCalls.Load(), "method=rdap must not fall back even on ctx cancellation")
}

func TestDomainChecker_Execute_PaidUntil(t *testing.T) {
	t.Parallel()

	day := 24 * time.Hour

	tests := []struct {
		name         string
		expiryIn     time.Duration
		paidUntilIn  time.Duration
		wantStatus   checkerdef.Status
		wantPaidDays bool
	}{
		{
			// Inside the warning tier of the registry date, renewal paid a year ahead.
			name: "registry expiry close, paid ahead → up", expiryIn: 5*day + 12*time.Hour, paidUntilIn: 370 * day,
			wantStatus: checkerdef.StatusUp, wantPaidDays: true,
		},
		{
			name: "paid date close too → thresholds on the paid date", expiryIn: 2*day + 12*time.Hour, paidUntilIn: 20 * day,
			wantStatus: checkerdef.StatusWarning, wantPaidDays: true,
		},
		{
			// The registrar renewed: the registry date is later than the paid date.
			name: "paid date before registry expiry → ignored", expiryIn: 5*day + 12*time.Hour, paidUntilIn: 2 * day,
			wantStatus: checkerdef.StatusDown, wantPaidDays: false,
		},
		{
			name: "registry expiry passed → down whatever was paid", expiryIn: -day, paidUntilIn: 360 * day,
			wantStatus: checkerdef.StatusDown, wantPaidDays: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			expiry := time.Now().Add(tt.expiryIn)
			srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(expiry, "Registrar"))
			whoisFunc, _ := countingWhoisFunc("")

			paidUntil := time.Now().Add(tt.paidUntilIn).UTC().Format("2006-01-02")
			checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc}
			cfg := &DomainConfig{Domain: "example.com", WarningDays: 30, CriticalDays: 7, PaidUntil: paidUntil}

			result, err := checker.Execute(context.Background(), cfg)
			r.NoError(err)
			r.Equal(tt.wantStatus, result.Status)
			r.Equal(paidUntil, result.Output["paid_until"])

			_, hasPaidDays := result.Output["paid_days_remaining"]
			r.Equal(tt.wantPaidDays, hasPaidDays)
		})
	}
}
