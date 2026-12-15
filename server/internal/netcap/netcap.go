// Package netcap turns on CAP_NET_RAW when the binary was given it as a
// "permitted only" file capability, so that ICMP checks work in the official
// Docker image without any `docker run` flag (issue #1465).
//
// Why this exists:
//
//   - The image runs as the non-root user 65532. Docker grants CAP_NET_RAW to
//     every container by default, but a non-root process gets no capability
//     from that: only root does. So, without help, the image can only ping
//     through an unprivileged ICMP socket, which needs the
//     net.ipv4.ping_group_range sysctl to include its group. Docker sets that
//     range on most hosts, not all, and a sysctl can only be set by whoever
//     starts the container (`--sysctl`), never by the image.
//   - The image therefore marks /app/solidping with `cap_net_raw=p` (see the
//     Dockerfile). At exec, the kernel puts CAP_NET_RAW in the process's
//     permitted set when the container's bounding set has it (Docker's
//     default), and Raise moves it to the effective set.
//   - "Permitted only", never `+ep`: with the effective bit, the kernel refuses
//     to start a binary whose file capabilities it cannot fully grant. Where
//     NET_RAW is dropped (Kubernetes `drop: [ALL]`, Podman, the restricted Pod
//     Security profile) the server would not start at all. With `=p` it
//     starts, Raise finds nothing to raise, and the ICMP probe falls back to
//     the unprivileged socket, then logs a warning with the fix.
//
// Raise grants nothing the process does not already hold: it only makes a
// permitted capability effective. It is a no-op outside Linux.
package netcap

// RaiseResult says what Raise did.
type RaiseResult string

const (
	// RaiseResultRaised means CAP_NET_RAW was permitted and is now effective.
	RaiseResultRaised RaiseResult = "raised"
	// RaiseResultAlreadyEffective means it was effective already (root).
	RaiseResultAlreadyEffective RaiseResult = "already_effective"
	// RaiseResultNotPermitted means the process does not hold it: no file
	// capability, NET_RAW dropped from the container, or no_new_privs.
	RaiseResultNotPermitted RaiseResult = "not_permitted"
	// RaiseResultUnsupported means the platform has no capabilities.
	RaiseResultUnsupported RaiseResult = "unsupported"
)
