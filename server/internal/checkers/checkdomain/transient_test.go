package checkdomain

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/likexian/whois"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// errConnReset is what the WHOIS library returns when the server resets the
// connection, as IANA's whois server does under load.
func errConnReset() error {
	return fmt.Errorf("whois: read from whois server failed: %w",
		&net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET})
}

func TestIsTransientLookupError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"connection reset", errConnReset(), true},
		{"connection refused", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, true},
		{"eof", fmt.Errorf("read: %w", io.EOF), true},
		{"rdap 429", &rdapHTTPError{what: "domain query", status: http.StatusTooManyRequests}, true},
		{"rdap 503", &rdapHTTPError{what: "domain query", status: http.StatusServiceUnavailable}, true},
		{"rdap 404", &rdapHTTPError{what: "domain query", status: http.StatusNotFound}, false},
		{"dns temporary", &net.DNSError{Err: "server misbehaving", IsTemporary: true}, true},
		{"dns not found", &net.DNSError{Err: "no such host", IsNotFound: true}, false},
		{"deadline", fmt.Errorf("x: %w", context.DeadlineExceeded), false},
		{"canceled", context.Canceled, false},
		{"unknown tld", errRDAPUnknownTLD, false},
		{"no expiration", errWHOISNoExpirationDate, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, isTransientLookupError(tc.err))
		})
	}
}

func TestRDAPHTTPError_Message(t *testing.T) {
	t.Parallel()

	err := &rdapHTTPError{what: "domain query", status: http.StatusNotFound}
	require.Equal(t, "RDAP request failed: domain query status 404", err.Error())
	require.ErrorIs(t, err, errRDAPRequestFailed)
}

// flakyWhoisFunc fails with err on its first `failures` calls, then returns
// raw.
func flakyWhoisFunc(
	raw string, failures int32, err error,
) (func(context.Context, string) (string, error), *atomic.Int32) {
	var calls atomic.Int32

	return func(context.Context, string) (string, error) {
		if calls.Add(1) <= failures {
			return "", err
		}

		return raw, nil
	}, &calls
}

func TestExecute_WHOISRetriesOnceOnReset(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	whoisFunc, calls := flakyWhoisFunc(whoisFixture(), 1, errConnReset())
	checker := &DomainChecker{whoisFunc: whoisFunc, retryDelay: time.Millisecond}
	cfg := &DomainConfig{Domain: "acme.test", ThresholdDays: 30, Method: MethodWHOIS}

	result, err := checker.Execute(t.Context(), cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusUp, result.Status)
	r.Equal(int32(2), calls.Load())
}

func TestExecute_WHOISPersistentResetIsAnError(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	whoisFunc, calls := flakyWhoisFunc(whoisFixture(), 10, errConnReset())
	checker := &DomainChecker{whoisFunc: whoisFunc, retryDelay: time.Millisecond}
	cfg := &DomainConfig{Domain: "acme.test", ThresholdDays: 30, Method: MethodWHOIS}

	result, err := checker.Execute(t.Context(), cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusError, result.Status, "an unreachable registry is not a down domain")
	r.Contains(result.Output["error"], "connection reset by peer")
	r.Equal(int32(2), calls.Load(), "retried exactly once")
}

func TestExecute_WHOISNotTransientIsNotRetried(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	whoisFunc, calls := flakyWhoisFunc(whoisFixture(), 10, whois.ErrDomainEmpty)
	checker := &DomainChecker{whoisFunc: whoisFunc, retryDelay: time.Millisecond}
	cfg := &DomainConfig{Domain: "acme.test", ThresholdDays: 30, Method: MethodWHOIS}

	result, err := checker.Execute(t.Context(), cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusDown, result.Status)
	r.Equal(int32(1), calls.Load())
}

func TestExecute_RetrySkippedWithoutTimeLeft(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	whoisFunc, calls := flakyWhoisFunc(whoisFixture(), 10, errConnReset())
	checker := &DomainChecker{whoisFunc: whoisFunc, retryDelay: 2 * time.Second}
	cfg := &DomainConfig{Domain: "acme.test", ThresholdDays: 30, Method: MethodWHOIS}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	start := time.Now()
	result, err := checker.Execute(ctx, cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusError, result.Status)
	r.Equal(int32(1), calls.Load())
	r.Less(time.Since(start), 500*time.Millisecond)
}

func TestRetryTransient_StopsWhenContextEnds(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx, cancel := context.WithCancel(t.Context())

	var calls atomic.Int32

	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	_, err := retryTransient(ctx, time.Minute, func() (string, error) {
		calls.Add(1)

		return "", errConnReset()
	})
	r.Error(err)
	r.Equal(int32(1), calls.Load())
}

func TestExecute_AutoKeepsTheRDAPError(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	srv := newFakeRDAPServer(t, []string{"com"}, rdapErrorHandler())
	whoisFunc, _ := flakyWhoisFunc("", 10, errConnReset())
	checker := &DomainChecker{rdapClient: srv.client(), whoisFunc: whoisFunc, retryDelay: time.Millisecond}
	cfg := &DomainConfig{Domain: "acme.zzz", ThresholdDays: 30}

	result, err := checker.Execute(t.Context(), cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusError, result.Status)

	msg, _ := result.Output["error"].(string)
	r.Contains(msg, "RDAP lookup failed: no RDAP service found for TLD: zzz")
	r.Contains(msg, "WHOIS lookup failed")
}

func TestRDAP_ServerMissingFromBootstrap(t *testing.T) {
	t.Parallel()

	t.Run("used when the bootstrap does not list the TLD", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(time.Now().AddDate(1, 0, 0), "Acme Registrar"))
		client := srv.client()
		client.extraServers = map[string]string{"io": srv.URL + "/rdap/"}

		whoisFunc, whoisCalls := countingWhoisFunc(whoisFixture())
		checker := &DomainChecker{rdapClient: client, whoisFunc: whoisFunc}

		result, err := checker.Execute(t.Context(), &DomainConfig{Domain: "acme.io", ThresholdDays: 30})
		r.NoError(err)
		r.Equal(checkerdef.StatusUp, result.Status)
		r.Equal(MethodRDAP, result.Output["method"])
		r.Equal("Acme Registrar", result.Output["registrar"])
		r.Equal(int32(0), whoisCalls.Load(), "no WHOIS for a TLD with a known RDAP server")
	})

	t.Run("used when the bootstrap cannot be fetched", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		srv := newFakeRDAPServer(t, []string{"com"}, rdapSuccessHandler(time.Now().AddDate(1, 0, 0), "Acme Registrar"))
		client := srv.client()
		client.bootstrapURL = srv.URL + "/missing"
		client.extraServers = map[string]string{"io": srv.URL + "/rdap/"}

		res, err := client.lookup(t.Context(), "acme.io")
		r.NoError(err)
		r.Equal("Acme Registrar", res.Registrar)

		_, err = client.lookup(t.Context(), "acme.com")
		r.ErrorIs(err, errRDAPRequestFailed, "a TLD only the bootstrap knows still fails")
	})

	t.Run("production table", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		r.Equal(rdapServersMissingFromBootstrap, newRDAPClient().extraServers)
		r.Contains(rdapServersMissingFromBootstrap, "io")
	})
}

func TestRDAP_RetriesTransientStatusOnce(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	success := rdapSuccessHandler(time.Now().AddDate(1, 0, 0), "Acme Registrar")

	var hits atomic.Int32

	srv := newFakeRDAPServer(t, []string{"com"}, func(w http.ResponseWriter, req *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "slow down", http.StatusTooManyRequests)

			return
		}

		success(w, req)
	})

	res, err := srv.client().lookup(t.Context(), "acme.com")
	r.NoError(err)
	r.Equal("Acme Registrar", res.Registrar)
	r.Equal(int32(2), srv.domainHits.Load())
}

func TestReferralServer(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, raw, want string
	}{
		{
			"iana answer",
			"% IANA WHOIS server\n\ndomain:       IO\nrefer:        whois.nic.io\n\nwhois:        whois.nic.io\n",
			"whois.nic.io",
		},
		{"refer only", "domain: ZZ\nrefer: whois.nic.zz\n", "whois.nic.zz"},
		{"empty whois line", "domain: ZZ\nwhois:\n", ""},
		{"nothing", "% no match\n", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, referralServer(tc.raw))
		})
	}
}

func TestWHOISServerCache(t *testing.T) {
	t.Parallel()

	t.Run("asks once per TLD", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		cache := &whoisServerCache{ttl: time.Hour}

		var queries atomic.Int32

		query := func(tld string) (string, error) {
			queries.Add(1)

			return "whois: whois.nic." + tld + "\n", nil
		}

		for range 3 {
			server, err := cache.serverFor("io", query)
			r.NoError(err)
			r.Equal("whois.nic.io", server)
		}

		r.Equal(int32(1), queries.Load())

		server, err := cache.serverFor("sh", query)
		r.NoError(err)
		r.Equal("whois.nic.sh", server)
		r.Equal(int32(2), queries.Load())
	})

	t.Run("expires", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		cache := &whoisServerCache{ttl: time.Hour}
		cache.put("io", "old.nic.io")
		cache.servers["io"] = cachedWHOISServer{server: "old.nic.io", at: time.Now().Add(-2 * time.Hour)}

		server, err := cache.serverFor("io", func(string) (string, error) { return "whois: whois.nic.io\n", nil })
		r.NoError(err)
		r.Equal("whois.nic.io", server)
	})

	t.Run("failures are not cached", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		cache := &whoisServerCache{ttl: time.Hour}

		_, err := cache.serverFor("io", func(string) (string, error) { return "", errConnReset() })
		r.ErrorContains(err, "query for whois server failed")
		r.True(isTransientLookupError(err))

		_, err = cache.serverFor("zz", func(string) (string, error) { return "% nothing\n", nil })
		r.ErrorIs(err, whois.ErrWhoisServerNotFound)

		_, ok := cache.get("io")
		r.False(ok)
	})
}

// fakeWHOISServer answers port-43 queries: a bare TLD gets IANA's referral to
// this same server, a domain gets domainReply. referrals counts TLD queries.
func fakeWHOISServer(t *testing.T, domainReply string) (string, *atomic.Int32) {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	t.Cleanup(func() { _ = listener.Close() })

	addr := listener.Addr().String()

	var referrals atomic.Int32

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			go func() {
				defer func() { _ = conn.Close() }()

				line, _ := bufio.NewReader(conn).ReadString('\n')
				if strings.Contains(strings.TrimSpace(line), ".") {
					_, _ = io.WriteString(conn, domainReply)

					return
				}

				referrals.Add(1)
				_, _ = io.WriteString(conn, "domain: TEST\nwhois: "+addr+"\n")
			}()
		}
	}()

	return addr, &referrals
}

func TestQueryWHOISWith_UsesCachedReferral(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	const reply = "Domain Name: ACME.TEST\nRegistry Expiry Date: 2099-01-01T00:00:00Z\n"

	addr, referrals := fakeWHOISServer(t, reply)
	querier := &whoisQuerier{
		dialer:  &contextDialer{ctx: t.Context()},
		timeout: 5 * time.Second,
		cache:   &whoisServerCache{ttl: time.Hour, referral: addr},
	}

	for range 2 {
		raw, err := querier.query("acme.test", "")
		r.NoError(err)
		r.Contains(raw, "ACME.TEST")
	}

	r.Equal(int32(1), referrals.Load(), "IANA is asked once, then the cache answers")

	querier.cache = &whoisServerCache{ttl: time.Hour, referral: "127.0.0.1:1"}
	_, err := querier.query("acme.test", "")
	r.ErrorIs(err, syscall.ECONNREFUSED)
	r.True(isTransientLookupError(err))

	r.Equal(whoisReferralServer+":"+whoisPort, (&whoisServerCache{}).referralAddr())
}
