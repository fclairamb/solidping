---
model: sonnet
effort: high
---

# ICMP checks work in the Docker image with no extra flag

GitHub Issue: https://github.com/fclairamb/solidping/issues/1501

## Source

Filed after #1465: a user's ICMP monitor only worked once he added
`--sysctl net.ipv4.ping_group_range="0 2147483647"` to his `docker run`, and he asked for ICMP
to work for new users without that flag. The issue suggests giving the binary a file
capability at build time (`setcap cap_net_raw+ep`), lists the caveats to check (distroless has
no `setcap`, the xattr must survive the `COPY`, `no-new-privileges` or a dropped `NET_RAW`
block it, Kubernetes/Podman differ), and names two other options: a socket fallback and
documenting the sysctl.

Done when a default `docker run` of the image, on a host with a restrictive
`ping_group_range`, reports the `icmp` capability.

## Problem

- The image runs as `USER 65532:65532` (`Dockerfile:148`) on distroless. A non-root process
  gets no capability from Docker's default set: `CAP_NET_RAW` sits in the bounding set but not
  in its permitted/effective sets, so `--cap-add=NET_RAW` changes nothing for it
  (`server/internal/checkers/checkicmp/capability.go:26-34` already says so).
- Every ICMP opener already tries both socket kinds: unprivileged `udp4`/`udp6` first, raw
  `ip4:icmp`/`ip6:ipv6-icmp` second (`checkicmp/burst.go:583-610`, the probe at
  `checkicmp/capability.go:47-74`, `discovery/icmp_pinger.go`, `nettrace/prober_icmp.go`). So
  the "fall back from one socket to the other" option of the issue exists; what is missing is
  a way for the raw socket to open. On a host whose `ping_group_range` excludes GID 65532 both
  fail, the worker reports no `icmp` capability and the region is skipped for ICMP.
- Reproducible on any Docker host, Docker Desktop included, by forcing the restrictive range:
  `docker run --rm --sysctl net.ipv4.ping_group_range="1 0" ghcr.io/fclairamb/solidping`
  logs no `icmp` capability.
- The compose file (`docker-compose.yml:80-85`), Coolify (`deploy/coolify/solidping.yaml:19`)
  and Helm (`deploy/helm/solidping/templates/deployment.yaml:23-31`) already set the sysctl.
  A bare `docker run` and every third-party template that copies only the image do not.
- The docs are stale: `web/docs/docs/features/check-types.md:457` says Docker containers
  "typically need `NET_RAW`", and `:462` says to "grant `NET_RAW`", which does not help the
  non-root image.

The issue's `setcap cap_net_raw+ep` has a trap it does not list: with the file **effective**
bit set, the kernel refuses the `execve` with `EPERM` when it cannot grant every permitted file
capability (the "capability-dumb binary" check in `security/commoncap.c`). A container run with
`--cap-drop=ALL` or `--cap-drop=NET_RAW`, or a Kubernetes pod with `capabilities.drop: [ALL]`
(common hardening, and the Restricted Pod Security Standard), would then **fail to start**
instead of losing ICMP. `+p` without `e` has no such check: the binary always starts, and the
capability is only in the permitted set when the bounding set allows it.

## Why a spec

- Correctness hinging on authorization scope: it adds a file capability to the shipped binary,
  and the wrong flag makes hardened deployments fail to start.
- A design decision the reporter did not settle (`+ep` vs `+p` plus raising it at start).
- Several subsystems: the Dockerfile, process start-up code, the ICMP remedy message, the docs,
  and an image-level check that a unit test cannot give.

## Proposal

### 1. File capability in the build stage

In `backend-builder` (`Dockerfile:71-106`), after `go build`:

```dockerfile
# CAP_NET_RAW in the binary's permitted set only (no effective bit): the non-root
# process can raise it at start for raw ICMP sockets, and a container that dropped
# NET_RAW still starts (an effective bit would make execve fail with EPERM).
RUN apt-get update && apt-get install -y --no-install-recommends libcap2-bin \
    && setcap cap_net_raw+p /solidping && getcap /solidping \
    && rm -rf /var/lib/apt/lists/*
```

The `COPY --from=backend-builder /solidping /app/solidping` (`Dockerfile:113`) must keep the
`security.capability` xattr. BuildKit's copy keeps xattrs; verify it on the built image (see
Tests) rather than assume it. `libcap2-bin` only lives in the build stage, never in the
distroless runtime image.

### 2. Raise CAP_NET_RAW at start

A small Linux-only helper, e.g. `server/internal/caps/netraw_linux.go` (no-op stub on other
OSes), called first thing in `main()` (`server/main.go:37`):

- Read the current sets with `unix.Capget`. If `CAP_NET_RAW` is in permitted and not in
  effective, add it to effective and apply it to **every** OS thread with
  `syscall.AllThreadsSyscall(SYS_CAPSET, …)`: a raw socket is opened from arbitrary goroutines,
  and capset only affects the calling thread. `AllThreadsSyscall` needs `CGO_ENABLED=0`, which
  the image build uses (`Dockerfile:95`); with cgo it returns `ENOTSUP`, which is fine (cgo
  builds don't carry the file capability).
- Best effort, never fatal: not permitted (dropped `NET_RAW`, `no-new-privileges`,
  `allowPrivilegeEscalation: false`, Podman rootless without it) means a debug log line and
  ICMP falls back to the sysctl path as today.
- Touch no other capability, and drop nothing.

The existing ICMP capability probe then succeeds through the raw socket, with no change to
`checkicmp`, `discovery` or `nettrace`.

### 3. Remedy text and docs

- `checkicmp.Fix` (`capability.go:31-34`): the image normally pings with no flag now; the
  message names the cases where it cannot (`NET_RAW` dropped, `no-new-privileges` /
  `allowPrivilegeEscalation: false`) and keeps the sysctl as the remedy.
- `web/docs/docs/features/check-types.md:457-462`: replace the "need `NET_RAW`" sentences with
  how the image gets ICMP (unprivileged socket, else the binary's `CAP_NET_RAW`), and the two
  ways it can still lack it, with the sysctl.
- Keep the sysctl in `docker-compose.yml`, Coolify and Helm: Helm sets
  `allowPrivilegeEscalation: false` (`deployment.yaml:80`), which sets `no_new_privs` and
  disables file capabilities, so the sysctl stays its only way to ICMP. Update the comments that
  say "NET_RAW would not help a non-root process", which becomes untrue for the image.
- `deploy/fly/README.md` (agent run as root for ICMP): check whether the file capability makes
  root unnecessary there; update if so, otherwise leave it.

## Tests

- Unit test of the raise helper with injected capget/capset functions: raises when permitted
  and not effective, does nothing when already effective, returns no error and changes nothing
  when not permitted. Must fail before the helper exists.
- An image-level check in CI where the image is built (or a `make` target if CI only builds it
  on tags): `docker run --rm --sysctl net.ipv4.ping_group_range="1 0" <image>` reports the
  `icmp` capability, and `docker run --rm --cap-drop=ALL <image> healthcheck`-style start still
  starts (no `EPERM` at exec). Also confirm with `--security-opt no-new-privileges` that the
  container starts and simply lacks `icmp` under the restrictive range.

## Open questions

1. **`+p` with a raise at start, or `+ep`?** Recommended: `+p` plus the helper. `+ep` needs no
   Go code but makes the container fail to start whenever `NET_RAW` is dropped (`--cap-drop=ALL`,
   restricted Kubernetes pods). `+p` costs ~60 lines and a test, and degrades to today's
   behaviour instead.
2. **The derived images.** `deploy/digitalocean/Dockerfile` (`FROM` the image, non-root) gets
   the capability for free. `Dockerfile.chrome` copies the binary with `COPY --from=app`
   (`Dockerfile.chrome:20`): check that copy keeps the xattr too, and add a `getcap`-equivalent
   check if it does not. `deploy/fly/Dockerfile` and `deploy/fly/server/Dockerfile` run as root
   (`USER 0`) for ICMP: recommended to try them as non-root once this lands, in a follow-up,
   since fly.io's runtime is not Docker. `Dockerfile.sp` (CLI) does not ping and stays as is.

## Resolved open questions

1. Use `cap_net_raw+p` on the binary and raise it to the effective set at start-up with the helper; never `+ep`. (autopilot: recommended answer)
2. Check that `Dockerfile.chrome`'s `COPY --from=app` keeps the xattr, and add a `getcap`-equivalent check if it does not. Leave the fly.io images (`USER 0`) as they are; trying them as non-root is a follow-up. `Dockerfile.sp` stays as is. (autopilot: recommended answer)

## Closing the issue

This spec closes #1501. The implementing PR body **must** carry one `Closes #1501` line so the
squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed
and, if the merge did not close it, close it by hand:

    gh issue close 1501 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
