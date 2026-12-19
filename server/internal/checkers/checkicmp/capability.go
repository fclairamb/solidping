package checkicmp

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"

	"golang.org/x/net/icmp"
)

// DocsURL is where the ICMP permission requirements are explained.
const DocsURL = "https://docs.solidping.io/features/check-types#icmp"

const (
	anyIPv4 = "0.0.0.0"
	anyIPv6 = "::"
)

// errNoICMPSocket marks a host that cannot open any ICMP socket.
var errNoICMPSocket = errors.New("this worker cannot open an ICMP socket")

// Fix is the one-line remedy for a worker that cannot open an ICMP socket.
//
// The official image normally pings with no flag: its binary carries
// CAP_NET_RAW as a file capability (issue #1501). It cannot when NET_RAW is
// dropped (--cap-drop) or privilege escalation is blocked (no-new-privileges,
// allowPrivilegeEscalation: false), so the sysctl stays the remedy.
const Fix = "the official image pings with its binary's CAP_NET_RAW unless NET_RAW is dropped " +
	"or no-new-privileges / allowPrivilegeEscalation: false is set; otherwise " +
	"allow unprivileged ping sockets for this process's group " +
	"(Docker: --sysctl net.ipv4.ping_group_range=\"0 2147483647\", " +
	"Compose: sysctls: [\"net.ipv4.ping_group_range=0 2147483647\"]), " +
	"or run as root with CAP_NET_RAW"

// noSocketError wraps the raw Go error with an actionable message.
func noSocketError(cause error) error {
	return fmt.Errorf("%w (%s, see %s): %w", errNoICMPSocket, Fix, DocsURL, cause)
}

// IsNoSocket reports whether err is the "cannot open an ICMP socket" failure.
func IsNoSocket(err error) bool { return errors.Is(err, errNoICMPSocket) }

// listenPacket is the injectable socket opener of the capability probe.
type listenPacket func(network, address string) (net.PacketConn, error)

type probeCandidate struct{ network, address string }

//nolint:gochecknoglobals // constant table
var probeCandidates = []probeCandidate{
	{"udp4", anyIPv4}, {"ip4:icmp", anyIPv4}, {"udp6", anyIPv6}, {"ip6:ipv6-icmp", anyIPv6},
}

// ProbeICMP reports whether a socket of either kind (unprivileged datagram or
// raw), IPv4 or IPv6, can be opened and closed. It never sends a packet. When
// none opens, the returned error joins the failure of every attempt, each
// prefixed with its network, so the operator sees which permission is missing.
func ProbeICMP(listen listenPacket) (bool, error) {
	failures := make([]error, 0, len(probeCandidates))

	for i := range probeCandidates {
		conn, err := listen(probeCandidates[i].network, probeCandidates[i].address)
		if err == nil {
			_ = conn.Close()

			return true, nil
		}

		failures = append(failures, fmt.Errorf("%s: %w", probeCandidates[i].network, err))
	}

	return false, errors.Join(failures...)
}

//nolint:gochecknoglobals // process-lifetime probe: sockets do not appear at runtime
var (
	probeOnce   sync.Once
	probeResult bool
)

// Available probes once per process (at first report) whether this worker can
// ping. It is the value behind the `icmp` worker capability. A failed probe is
// logged once, with the reason and the fix: without it, the first sign of the
// problem is a refused ICMP check, with nothing in the logs to explain it.
func Available() bool {
	probeOnce.Do(func() {
		var err error

		probeResult, err = ProbeICMP(func(network, address string) (net.PacketConn, error) {
			conn, listenErr := icmp.ListenPacket(network, address)
			if listenErr != nil {
				return nil, listenErr //nolint:wrapcheck // ProbeICMP prefixes the network
			}

			return conn, nil
		})
		if !probeResult {
			slog.Warn("ICMP checks cannot run on this worker: it cannot open an ICMP socket",
				"uid", os.Getuid(), "gid", os.Getgid(), "error", err,
				"how_to_fix", Fix, "docs", DocsURL)
		}
	})

	return probeResult
}
