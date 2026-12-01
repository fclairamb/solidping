---
model: opus     # credentials of every hop, egress policy on hop 1 only, cycle/depth guards, agent protocol change
effort: high
---

# A check can reach its target through one SSH bastion only: no SOCKS5 proxy, no multi-hop route

GitHub Issue: https://github.com/fclairamb/solidping/issues/1157

## Source

Filed by the maintainer as the TCP follow-up of #1155 (spec `2026-12-01-01`, outbound HTTP proxy). Nobody has asked for it yet. Goal: a target behind several hops, e.g. `smtp` → `ssh` → `socks5` → `ssh` → remote host. The issue proposes a `socks5` check type, renaming "SSH Tunnel" to "Tunnel" (ssh or socks5 referenced checks), and chained tunnels (cycle refusal, 4-hop cap, per-hop `tunnel_failed`, reverse-order close). A worker-wide `ALL_PROXY` was the first version of the issue and is explicitly out of scope.

The issue's code facts hold on this branch, with one correction: the tunnel-capable types are those with `SupportsTunnel: true` in `server/internal/checkers/checkerdef/types.go` (24 today, including http and prometheus), not only the 23 listed.

## Problem

- `checkerdef.ContextDialer` (`server/internal/checkers/checkerdef/tunnel.go:20`) is the dial seam, already documented as SOCKS-compatible (`golang.org/x/net/proxy.ContextDialer`). `golang.org/x/net` is a direct dependency (`server/go.mod`), the `proxy` package is not imported yet.
- The worker resolves one tunnel per execution: `setupTunnel` (`server/internal/checkworker/tunnel.go:37`) reads `tunnelCheckUid`, calls `sshtunnel.Resolve`, records `tunnel_setup_ms`; `activeTunnel.close` / `annotate` / `saveTunnelFailureResult` / `tunnelFailureOutput` (same file) report it.
- `sshtunnel.LoadConfig` (`server/internal/integrations/sshtunnel/sshtunnel.go:226`) refuses any non-`ssh` check (`ErrNotSSHCheck`, line 234) and any tunneled ssh check (`ErrChained`, line 243). `Dial` (line 312) dials the bastion with a plain dialer; nothing lets it dial through a parent.
- Deported agents get the tunnel as one dispatched block (`server/internal/checkworker/backend/ws_tunnel.go`, `buildTunnelConfig`, hard-coded to `CheckTypeSSH`; protocol in `server/internal/agents/protocol.go`): a chain needs the protocol to carry an ordered list of hops.
- dash0: the option and the picker are `web/dash0/src/components/checks/form/tunnel-select.tsx`, `tunnel-detail.tsx`, `form/types/context.tsx`, `shared/check-form.tsx`; they list ssh checks only.
- Docs: `web/docs/docs/features/ssh-tunnels.md`.

## Why a spec

- New check type and resource validation (a new job type in the registry, OpenAPI/check-type list).
- Agent protocol change for multi-hop dispatch.
- Cross-cutting: checkers registry, worker, sshtunnel, agent backend, dash0, docs; far over ~150 lines.
- Correctness hinges on authorization scope: each hop's credentials, and only hop 1 subject to the egress policy.

## Proposal

### 1. `socks5` check type

- New `checksocks5` package + `CheckTypeSOCKS5` in `checkerdef/types.go` (labels: network; `SupportsTunnel: true`, so it can itself be a hop's child). Config: `host`, `port` (default 1080), `username`, `password` (credential field, encrypted like the ssh one, `${env:}` allowed through the same allowlist), `timeout`, optional `testTarget` (`host:port`).
- Execution: dial the proxy (through the egress guard / the execution's tunnel dialer, like every TCP checker), SOCKS5 handshake + user/pass auth via `golang.org/x/net/proxy.SOCKS5`; with `testTarget`, CONNECT to it and close. Metrics: connect, handshake, CONNECT durations. Statuses: down on handshake/auth/CONNECT failure, with a message naming the step and the SOCKS reply code.
- Hostnames are passed to the proxy unresolved (remote resolution), same rule as the SSH tunnel.
- Register it everywhere a check type is registered (registry, samples / MCP validation, dash0 form, i18n, docs check-types page); follow what `2026-07-18-04-ssh-tunnel-more-check-types` and the last added check type touched.

### 2. "SSH Tunnel" becomes "Tunnel"

- Generalize `sshtunnel` into a tunnel resolver (rename the package or add `internal/integrations/tunnel` and keep `sshtunnel` for the SSH hop): it loads the referenced check and dispatches on its type, `ssh` or `socks5`; anything else refused with an error renamed from `ErrNotSSHCheck` to "referenced check is not a tunnel (ssh or socks5)".
- Config key stays `tunnelCheckUid`. No migration.
- A disabled tunnel check still works as a tunnel (test).
- dash0: "SSH Tunnel" → "Tunnel"; the select lists ssh and socks5 checks with their type badge.

### 3. Chained tunnels

- Resolution: start from the check's `tunnelCheckUid`, walk the parents (each hop's own `tunnelCheckUid`) with a visited set; refuse a cycle (`ErrTunnelCycle`, naming the uids) and more than 4 hops (`ErrTunnelTooDeep`). Then dial from the outermost hop inward: hop 1 dials from the worker (egress guard applies, as today), each next hop dials through the previous hop's `ContextDialer` (`ssh.NewClientConn` over the parent's conn; `proxy.SOCKS5(..., forward=parent)`). Hops 2+ are not subject to the egress policy (they are on the previous hop's network); document it.
- `activeTunnel` holds the ordered hops; close in reverse order. `tunnel_setup_ms` covers the whole chain; add `tunnel_hops` (count) to the output.
- `tunnel_failed` names the failing hop (uid, type, position) via a wrapped error type; `IsTunnelError` keeps matching.
- Agents: extend the dispatched tunnel block to an ordered list of hops (each with its type, config, sealed config), keeping the single-hop form readable by older agents or bumping the protocol version per the repo's agent-compat rules; `buildTunnelConfig` per hop.
- Validation at save time (API): refuse a `tunnelCheckUid` that would create a cycle or exceed the depth, so the error surfaces in the form, not only at run time.

### Tests

- Local authenticated SOCKS5 server in tests (small in-process implementation or `github.com/things-go/go-socks5` if acceptable; prefer in-process to avoid a dependency): a tcp, an ssl and a postgres-shaped check pass through a `socks5` tunnel; positive control that the direct connection is refused (target listening only where the proxy can reach, or the test proxy asserting it saw the CONNECT).
- 2-hop chains: ssh → socks5 and socks5 → ssh (reuse the in-process SSH server of the existing sshtunnel tests).
- Cycle and 5-hop chain refused with a clear error, at save time and at run time.
- A broken middle hop gives `tunnel_failed` naming that hop.
- A single SSH tunnel: output and metrics unchanged (existing tests stay green).
- A disabled socks5 check works as a tunnel.
- Hops closed in reverse order.

### Docs

Rename `features/ssh-tunnels.md` to a "Tunnels" page (keep a redirect/alias), document the `socks5` check, chaining (max 4, egress on hop 1 only, response times include the hops' setup), and what stays out of scope (below).

### Not covered (from the issue)

Pooling of tunnels; a worker-wide `ALL_PROXY`; UDP/ICMP checks; TCP checkers not on the seam (ssh, sftp, minecraft, WHOIS part of domain); browser checks (Chrome has no SOCKS auth).

## Open questions

1. Package layout: rename `sshtunnel` to a generic `tunnel` package, or add a dispatcher above it? **Recommended:** a new `internal/integrations/tunnel` dispatcher with `sshtunnel` and a `socks5tunnel` hop each; smaller diff, error names stay stable for logs. Trade-off: one more package.
2. Agent protocol: extend the existing block or add a `hops` list? **Recommended:** add `hops` and keep filling the old single block when the chain has one hop, so old agents keep working; a multi-hop job sent to an old agent fails with `ErrNotAvailableOnAgent`-style clarity.

## Resolved open questions

1. Package layout: add a new `internal/integrations/tunnel` dispatcher, with an `sshtunnel` hop and a `socks5tunnel` hop; keep `sshtunnel` and its error names as they are. (autopilot: recommended answer)
2. Agent protocol: add a `hops` list, and keep filling the old single tunnel block when the chain has one hop so old agents keep working; a multi-hop job sent to an old agent fails with an `ErrNotAvailableOnAgent`-style error. (autopilot: recommended answer)

## Closing the issue

This spec closes #1157. The implementing PR body **must** carry a `Closes #1157` line. When the spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 1157 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
