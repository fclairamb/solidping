// Package caps raises the Linux file capability the Docker image gives the
// binary, so a non-root process can open raw ICMP sockets.
package caps

import (
	"errors"
	"fmt"
	"log/slog"
)

// capNetRaw is CAP_NET_RAW (include/uapi/linux/capability.h).
const capNetRaw = 13

// ErrNotPermitted reports that CAP_NET_RAW is not in the permitted set: the
// binary has no file capability, or the container dropped NET_RAW or runs with
// no_new_privs.
var ErrNotPermitted = errors.New("CAP_NET_RAW is not in the permitted set")

// capSets holds the first 32-bit word of the three capability sets, which is
// enough for capabilities below 32 (CAP_NET_RAW is 13). The second word is
// carried untouched so a capset call writes back exactly what capget read.
type capSets struct {
	effective, permitted, inheritable [2]uint32
}

// ops are the system calls the raise needs, injectable for tests.
type ops struct {
	capget func() (capSets, error)
	capset func(capSets) error
}

// raise adds CAP_NET_RAW to the effective set when it is permitted and not
// yet effective. It touches nothing else. It returns whether it changed
// anything; ErrNotPermitted when the capability is not available.
func raise(sys ops) (bool, error) {
	sets, err := sys.capget()
	if err != nil {
		return false, fmt.Errorf("capget: %w", err)
	}

	const bit = uint32(1) << (capNetRaw % 32)

	if sets.effective[0]&bit != 0 {
		return false, nil
	}

	if sets.permitted[0]&bit == 0 {
		return false, ErrNotPermitted
	}

	sets.effective[0] |= bit

	if err = sys.capset(sets); err != nil {
		return false, fmt.Errorf("capset: %w", err)
	}

	return true, nil
}

// RaiseNetRaw makes CAP_NET_RAW effective on every thread of the process when
// the binary carries it as a permitted file capability. It is best effort and
// never fatal: when it cannot, ICMP falls back to the unprivileged socket
// (net.ipv4.ping_group_range). It does nothing on non-Linux systems.
func RaiseNetRaw() {
	raiseAndLog(systemOps())
}

func raiseAndLog(sys ops) {
	changed, err := raise(sys)

	switch {
	case err != nil:
		slog.Debug("CAP_NET_RAW not raised, ICMP relies on unprivileged sockets", "error", err)
	case changed:
		slog.Debug("CAP_NET_RAW raised for raw ICMP sockets")
	}
}
