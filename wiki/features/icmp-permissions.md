# ICMP permissions: how the server gets to ping

Read when: an ICMP check is refused with "no region can run this ICMP check", a worker logs
`ICMP checks cannot run on this worker`, or you touch the Dockerfile's `setxattr` line,
`internal/netcap` or `internal/checkers/checkicmp/capability.go`.

## The two sockets

A ping needs one of two sockets (`checkicmp/capability.go` probes both at start and reports the
`icmp` worker capability, which automatic placement requires for `icmp` checks):

| Socket | Needs |
|---|---|
| Unprivileged datagram (`udp4`/`udp6`) | the process's group inside `net.ipv4.ping_group_range` |
| Raw (`ip4:icmp`/`ip6:ipv6-icmp`) | `CAP_NET_RAW` in the effective set (root, or a file capability) |

## Why the image carries a file capability (issue #1465)

The image runs as the non-root user `65532`. Docker grants `CAP_NET_RAW` to every container by
default, but a non-root process does not get it: capabilities reach a non-root process only
through file capabilities. So the image could ping only through the unprivileged socket, which
depends on `ping_group_range`. Docker sets that range on most hosts but not all, and a sysctl can
only be set by whoever starts the container (`--sysctl`), never by the image. A user on such a
host could not create an ICMP check, and our first advice (`--cap-add=NET_RAW`) could not work
for a non-root process.

The fix, so that a plain `docker run` pings:

1. The Dockerfile writes the file capability `cap_net_raw=p` on the binary (a raw `setxattr` of
   `security.capability`, as the builder has no `setcap`). `COPY --from` keeps it, so the final
   image and `Dockerfile.chrome` inherit it.
2. At exec, the kernel puts `CAP_NET_RAW` in the process's permitted set when the container's
   bounding set has it.
3. At start, `serveTo` calls `netcap.Raise`, which moves it to the effective set on every thread
   (`syscall.AllThreadsSyscall`, which needs the cgo-free build the image uses). It logs
   `CAP_NET_RAW enabled from the binary's file capability`.

## Why permitted only, never `+ep`

With the effective bit (`setcap cap_net_raw+ep`), the kernel refuses to exec a binary whose file
capabilities it cannot fully grant. Wherever `NET_RAW` is dropped (Kubernetes `drop: [ALL]`,
CRI-O's default set, Podman, `--cap-drop`), the container would not start at all:
`exec /app/solidping: operation not permitted`. Checked on 2026-12-15 with a local build.

With `=p`, the binary always starts. When the capability is not granted, `Raise` reports
`not_permitted`, the probe falls back to the unprivileged socket, and if that fails too the
worker logs the warning with the fix (`checkicmp.Fix`).

## What was verified (2026-12-15, local Docker 29, image run as 65532)

| Container | Result |
|---|---|
| default, `ping_group_range="1 0"` (unprivileged ping off) | raised, ICMP check `up` |
| `--security-opt no-new-privileges` | raised |
| `--cap-drop NET_RAW`, `ping_group_range="1 0"` | starts, `ICMP checks cannot run` warning |
| `--cap-drop ALL` (Docker's default `ping_group_range`) | starts, pings through the datagram socket |
| same binary with `+ep`, `--cap-drop NET_RAW` | does not start |

## Deploy files

`docker-compose.yml`, the Coolify template and the Helm chart also set
`net.ipv4.ping_group_range=0 2147483647`. It is now a fallback for runtimes that drop `NET_RAW`,
not the main path. The Helm chart needs it most: CRI-O does not grant `NET_RAW` by default.
