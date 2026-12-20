package checklanscan_test

import (
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checklanscan"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// listener accepts on loopback and counts the connections.
func listener(t *testing.T) (int, *atomic.Int32) {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	var accepted atomic.Int32

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}

			accepted.Add(1)
			_ = conn.Close()
		}
	}()

	addr, ok := ln.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return addr.Port, &accepted
}

func loopbackConfig(port int) *checklanscan.LANScanConfig {
	return &checklanscan.LANScanConfig{CIDRs: []string{"127.0.0.1/32"}, Ports: []int{port}}
}

//nolint:paralleltest // Configure sets process settings
func TestLANScan(t *testing.T) {
	r := require.New(t)
	checker := &checklanscan.LANScanChecker{}
	port, accepted := listener(t)
	cfg := loopbackConfig(port)

	r.Equal(checkerdef.CheckTypeLANScan, checker.Type())
	r.NoError(checker.Validate(&checkerdef.CheckSpec{Config: cfg.GetConfig()}))

	t.Cleanup(func() { checklanscan.Configure(checklanscan.Settings{}) })

	// An agent without SP_AGENT_DISCOVERY_ENABLED: down, nothing probed.
	checklanscan.Configure(checklanscan.Settings{Agent: true})

	res, err := checker.Execute(t.Context(), cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusDown, res.Status)
	r.Contains(res.Output[checkerdef.OutputKeyError], "SP_AGENT_DISCOVERY_ENABLED")

	_, err = checker.Discover(t.Context(), cfg, "")
	r.Equal(checkerdef.ListingCodeDiscoveryDisabled, checkerdef.ListingErrorCode(err))

	// A range outside the allow-list: down, nothing probed.
	checklanscan.Configure(checklanscan.Settings{
		Agent: true, Enabled: true, Allowed: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	})

	res, err = checker.Execute(t.Context(), cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusDown, res.Status)
	r.Contains(res.Output[checkerdef.OutputKeyError], "SP_AGENT_DISCOVERY_CIDRS")

	_, err = checker.Discover(t.Context(), cfg, "")
	r.Equal(checkerdef.ListingCodeNotAllowed, checkerdef.ListingErrorCode(err))
	r.Zero(accepted.Load(), "nothing is probed")

	// Under an egress policy that refuses private targets: down.
	checklanscan.Configure(checklanscan.Settings{})

	enforcing := egress.WithGuard(t.Context(), egress.New(false))
	res, err = checker.Execute(enforcing, cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusDown, res.Status)
	r.Contains(res.Output[checkerdef.OutputKeyError], egress.EnvAllowPrivate)

	_, err = checker.Discover(enforcing, cfg, "")
	r.Equal(checkerdef.ListingCodeEgressRefused, checkerdef.ListingErrorCode(err))
	r.Zero(accepted.Load())

	// Positive control: an allowed range is probed.
	checklanscan.Configure(checklanscan.Settings{
		Agent: true, Enabled: true, Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	})

	res, err = checker.Execute(t.Context(), cfg)
	r.NoError(err)
	r.Equal(checkerdef.StatusUp, res.Status)
	r.Equal(1, res.Output["addresses"])

	findings, err := checker.Discover(t.Context(), cfg, "")
	r.NoError(err)
	r.Empty(findings.Next)
	r.Len(findings.Items, 1)
	r.Equal("127.0.0.1", findings.Items[0].Key)
	r.Equal([]any{port}, findings.Items[0].Facts["openPorts"])
	// The listener counts a connection after Accept returns, which may be
	// after the probe that opened it has ended: wait for the count.
	r.Eventually(func() bool { return accepted.Load() > 0 }, 5*time.Second, 5*time.Millisecond)

	// Past the last chunk: nothing; a bad cursor or config: an error.
	findings, err = checker.Discover(t.Context(), cfg, "1")
	r.NoError(err)
	r.Empty(findings.Items)

	_, err = checker.Discover(t.Context(), cfg, "x")
	r.Error(err)

	_, err = checker.Discover(t.Context(), &checklanscan.LANScanConfig{}, "")
	r.Error(err)

	_, err = checker.Discover(t.Context(), &checklanscan.LANScanConfig{
		CIDRs: []string{"127.0.0.1/32"}, Ports: []int{0},
	}, "")
	r.Error(err)

	res, err = checker.Execute(t.Context(), &checklanscan.LANScanConfig{})
	r.NoError(err)
	r.Equal(checkerdef.StatusDown, res.Status)
}

//nolint:paralleltest // Configure sets process settings
func TestLANScanPages(t *testing.T) {
	r := require.New(t)
	checker := &checklanscan.LANScanChecker{}
	port, _ := listener(t)

	// A /24 is two chunks: the first page points to the second.
	cfg := &checklanscan.LANScanConfig{CIDRs: []string{"127.0.0.0/24"}, Ports: []int{port}}

	findings, err := checker.Discover(t.Context(), cfg, "")
	r.NoError(err)
	r.Equal("1", findings.Next)

	// Where ICMP is available every loopback address answers the echo, and the
	// items come in the order the probes end: the listener's address is looked
	// up by its key, not expected first.
	var found *checkerdef.Finding

	for i := range findings.Items {
		if findings.Items[i].Key == "127.0.0.1" {
			found = &findings.Items[i]
		}
	}

	r.NotNil(found)
	r.Equal([]any{port}, found.Facts["openPorts"])

	findings, err = checker.Discover(t.Context(), cfg, strconv.Itoa(1))
	r.NoError(err)
	r.Empty(findings.Next)
}
