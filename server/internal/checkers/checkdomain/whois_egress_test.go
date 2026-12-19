package checkdomain

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// TestWHOISDialObeysEgressGuard: the domain WHOIS checker used a plain
// net.Dialer, so under an enforcing egress policy a referral server resolving
// to a private address was dialed anyway. The context dialer now goes through
// checkerdef.GuardDialerOr: loopback is refused and recorded with no connect,
// while a permissive policy still reaches the server (positive control).
func TestWHOISDialObeysEgressGuard(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var hits atomic.Int32

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	r.NoError(err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}

			hits.Add(1)
			_ = conn.Close()
		}
	}()

	addr := ln.Addr().String()

	// Enforcing policy: the loopback WHOIS server must never be contacted.
	deniedCtx, rec := egress.WithRecorder(egress.WithGuard(t.Context(), egress.New(false)))
	deniedDialer := &contextDialer{ctx: deniedCtx}
	conn, dialErr := deniedDialer.Dial("tcp", addr)
	r.Error(dialErr)
	r.Nil(conn)
	r.NotNil(rec.Denied(), "the refusal must be recorded on the execution")
	r.Zero(hits.Load(), "the guarded dial must not open a connection")

	// Positive control: permissive policy reaches the same listener.
	allowedCtx := egress.WithGuard(t.Context(), egress.New(true))
	allowedDialer := &contextDialer{ctx: allowedCtx}
	conn, dialErr = allowedDialer.Dial("tcp", addr)
	r.NoError(dialErr)
	r.NotNil(conn)
	_ = conn.Close()
	r.Eventually(func() bool { return hits.Load() > 0 }, time.Second, 10*time.Millisecond,
		"the permissive dial reaches the listener")

	// The guard also applies to the whole explicit-server WHOIS query path.
	checker := &DomainChecker{whoisServer: addr}
	cfg := &DomainConfig{Domain: "acme.test", ThresholdDays: 30, Method: MethodWHOIS}

	queryCtx, cancel := context.WithTimeout(deniedCtx, 2*time.Second)
	defer cancel()

	before := hits.Load()
	result, execErr := checker.Execute(queryCtx, cfg)
	r.NoError(execErr)
	r.NotNil(result)
	r.NotEqual(checkerdef.StatusUp, result.Status, "an egress refusal fails the check, output: %#v", result.Output)
	r.Zero(hits.Load()-before, "the query path must not reach the private WHOIS server")

	// The referral lookup (empty server -> askReferral over the same dialer)
	// is refused too: a fresh cache points the referral at our loopback
	// listener, and no connection may reach it.
	referralQuerier := &whoisQuerier{
		dialer:  &contextDialer{ctx: deniedCtx},
		timeout: 2 * time.Second,
		cache:   &whoisServerCache{ttl: time.Hour, referral: addr},
	}
	before = hits.Load()
	_, err = referralQuerier.query("acme.test", "")
	r.Error(err)
	r.Zero(hits.Load()-before, "the guarded referral lookup must not reach the private server")
	r.NotNil(rec.Denied())
}
