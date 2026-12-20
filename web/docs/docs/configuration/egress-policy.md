---
sidebar_position: 5.5
title: Egress Policy
---

# Egress policy

A check connects to a target someone in the organization chose. On a
self-hosted instance, monitoring your internal network is the whole point. On
a shared, multi-tenant deployment it is not: a check aimed at
`http://169.254.169.254/latest/meta-data/` or `http://localhost:4000/` would
read the worker's own cloud credentials or internal API back into its results.

The egress policy decides whether the check workers of a process may connect
to **non-public addresses**.

## Defaults

| Where the check runs | Private targets |
|---|---|
| Self-hosted (`SP_DEPLOYMENT_MODE=self-hosted`, the default) | Allowed |
| SaaS shared workers (`SP_DEPLOYMENT_MODE=saas`) | **Denied** |
| [Private-location agent](/features/private-locations) (`SP_NODE_ROLE=agent`) | Allowed |

The policy is evaluated in the process that dials, from its own configuration.
A check placed on a private location runs on your agent and may reach your
network. The same check placed on a shared SaaS region runs on a shared worker
and is refused.

## Configuration

| Variable | System parameter | Default | Description |
|---|---|---|---|
| `SP_EGRESS_ALLOW_PRIVATE` | `egress.allow_private_targets` | derived (see above) | `true` lets this process's check workers reach non-public addresses, `false` refuses them. Unset or empty keeps the derived default |

The environment variable wins over the system parameter. The parameter is read
at startup, so restart the workers after changing it. Agents have no database
and only read the environment variable.

## What is refused

A target is refused when it **resolves** to one of these ranges:

| Range | What it is |
|---|---|
| `127.0.0.0/8`, `::1` | Loopback |
| `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` | RFC 1918 private networks |
| `100.64.0.0/10` | Carrier-grade NAT, used as internal space by some clouds |
| `169.254.0.0/16` | Link-local, including the `169.254.169.254` cloud metadata endpoint |
| `fc00::/7` | IPv6 unique local addresses |
| `fe80::/10`, `fec0::/10` | IPv6 link-local and deprecated site-local |
| `0.0.0.0/8`, `::/96` | "This network", the unspecified address and deprecated IPv4-compatible IPv6 (`::a.b.c.d`) |
| `192.0.0.0/24`, `198.18.0.0/15`, `100::/64` | Protocol assignments, benchmarking, discard |
| `224.0.0.0/4`, `ff00::/8`, `240.0.0.0/4` | Multicast, reserved and broadcast |

IPv4-mapped IPv6 addresses (`::ffff:10.0.0.1`), NAT64 addresses
(`64:ff9b::/96`) and 6to4 addresses (`2002::/16`) are judged by the IPv4
address they carry.

## How it works

The check is guarded where the connection is made, not on the URL string:

1. The hostname is resolved **once**.
2. Every non-public answer is dropped. If nothing public is left, the check is
   refused.
3. The connection goes to the IP that was just checked, never to the hostname
   again. A DNS answer that changes between the check and the connection (DNS
   rebinding) cannot slip through.
4. The socket re-checks the address it actually connects to, as a last line of
   defense.

Redirects, extra connections (FTP passive mode, Kafka brokers advertised by the
cluster, database drivers) and JavaScript checks (`http`, `tcp`, `udp`,
websockets, sub-checks) all go through the same guard.

A refused check reports **Error** (not Down) with this message:

```
target resolves to a non-public address, denied by egress policy: internal.acme.com;
an operator can allow private targets on this worker with SP_EGRESS_ALLOW_PRIVATE=true
(system parameter egress.allow_private_targets)
```

The message names the host you configured, never the address it resolved to:
on a shared worker that address comes from the worker's internal DNS. The
resolved address is only written to the server log.

The result also carries `egress_denied: true`. No path trace is ever run
towards a refused address.

## Per check type

| Check types | Guarded |
|---|---|
| http, prometheus, websocket, tcp, ssl, udp, grpc, ssh, sftp, ftp, smtp, imap, pop3, rdp, sip, ntp, snmp, a2s, minecraft, icmp | The target host |
| postgresql, mysql, mssql, oracle, mongodb, redis, clickhouse, kafka, rabbitmq (incl. the management API), mqtt | Every connection the driver opens |
| js | Every `http`, socket and websocket call, and every sub-check |
| dns, dnsbl | A custom `nameserver`. The worker's own system resolver is not a target and is not guarded |
| freebox_line, kubernetes | The box's base URL, the cluster's API server |
| browser, js `browser.open()` | Every connection Chrome makes, WebSockets included, through a guarded proxy; the navigated URL before Chrome loads it (see limits) |
| Any check with a [tunnel](/features/tunnels) | The first hop only (the SSH bastion or SOCKS5 proxy dialed from the worker). What it reaches — the target, or the next hops of a chain — is its own network, not the worker's |
| domain | Not guarded: it queries the registries' RDAP and WHOIS servers, not a host you choose |
| heartbeat, email, private_location | Not guarded: passive, they make no outbound connection |

### Outbound HTTP proxy

An enforcing policy ignores `HTTP_PROXY` / `HTTPS_PROXY` for checks: a proxy
would hide the destination address from the guard. SolidPing logs a warning at
startup when they are set and ignored. Under a permissive policy checks go
through them; see [Outbound HTTP proxy](/configuration/outbound-proxy). The
browser's guarded egress proxy is never chained to an environment proxy.

## Notification senders

A notification integration's URL is chosen the same way a check's target is —
by an org member — so it is covered by the same policy, evaluated from the
same `SP_EGRESS_ALLOW_PRIVATE` / `egress.allow_private_targets` configuration.
The difference is *where* it runs: notification deliveries happen in the API
or jobs process, not on a check worker, so the policy is built and applied
there instead.

| Channel | Guarded field |
|---|---|
| webhook | `url` |
| gotify | `server_url` |
| waha | `server_url` |
| mqtt | `broker_url` |
| ntfy | `serverUrl` |
| matrix | `homeserverUrl` |
| Google Chat | `webhook_url` |
| Mattermost | `webhook_url` |
| Status page webhook / Slack subscriber | the delivery URL |
| webhook (status-page publication fan-out) | `url`, on every publication change |

Two checks, for the same reason redirects get a second check on a browser
check (see limits below):

1. **At save time** (creating or updating the integration), the URL is
   parsed the way a browser reads a host — including legacy IPv4 spellings
   (`2130706433`, `0x7f000001`, `127.1`) — and, under an enforcing policy,
   resolved and rejected if nothing public comes back. This is what turns a
   bad URL into an immediate `VALIDATION_ERROR` instead of a silent failure
   the first time an incident fires.
2. **At delivery time**, the sender dials through the same guarded transport
   a check worker uses: the host is resolved once, non-public answers are
   dropped, and the connection goes to the pinned address that was just
   checked — never to the hostname again, so DNS rebinding between the two
   checks above cannot slip through. This also catches a row saved before
   this validation existed, or while the policy allowed private targets and
   was tightened afterwards.

Redirects are followed, and every hop is dialed through the same guarded
transport, so a public receiver answering `307` to an internal address gets
no further than the first hop.

A refused status-page subscriber delivery counts as a failed delivery: after
five in a row the subscription is disabled and the audit event names the
refusal. A refused publication webhook job fails at once, without retries.

A refused delivery fails with the same `egress_denied` marker and operator
message as a refused check, and — for a manual
`POST /orgs/:org/integrations/:uid/test` — the target receives no request at
all.

Slack, Discord and Microsoft Teams bot delivery, Telegram, PagerDuty,
Pushover and Twilio all POST to a fixed vendor host chosen by SolidPing, not
one an org member supplies, so none of them go through this check.

## Limits

### Browser checks

Chrome has its own network stack and resolver, so it cannot be handed the
guard. Under an enforcing policy a browser check (or a script's
`browser.open()`) gets these layers instead:

1. **Every connection goes through the guard.** Each browser session starts
   its own proxy on the worker's loopback and Chrome is told to send all its
   traffic through it, localhost included: the main document,
   subresources, `fetch`/XHR calls, redirects and WebSockets. The proxy
   resolves and connects with the guard, so a non-public destination is
   refused **before it is contacted**. The check then fails with the egress
   error.
2. **Before navigating**, the URL is read the way Chrome reads it. Only
   `http`/`https` URLs with a host are accepted (`http:127.0.0.1/` is
   refused). Legacy IPv4 spellings (`2130706433`, `0x7f000001`,
   `0177.0.0.1`, `127.1`) are judged as the address they mean. A host that
   resolves to a non-public address is refused, and so is a host that does
   not resolve at all.
3. **Chrome's own resolver denies by default** when SolidPing starts Chrome
   itself (no `SP_CHECKERS_BROWSER_CDP_URL`): only the navigated host maps
   to the address the pre-flight approved, every other name fails to
   resolve. Anything that would not go through the proxy cannot reach a
   host by name.
4. **While the page loads**, the address Chrome actually connected to is
   checked for every response and redirect, and the host of every WebSocket
   the page opens. The first non-public one fails the check with the egress
   error. Nothing read from the page after that (title, text, `evaluate`,
   screenshot) reaches the result.
5. **WebRTC is off.** Its traffic does not go through an HTTP proxy (ICE
   sends UDP straight to the addresses a page names), so the checked page
   and its iframes lose `RTCPeerConnection` before their own scripts run. A
   Chrome SolidPing starts itself also runs with a WebRTC policy that
   forbids UDP outside the proxy.
6. **No popups.** A check never needs a second tab, and a popup is a page
   of its own that layers 4 and 5 do not reach. `window.open` returns
   `null`. A popup opened another way (a `target="_blank"` link, a form) is
   closed as soon as Chrome creates it, and the check fails with "the page
   opened a new window or tab". A browser or JS check that clicks such a link
   has to navigate to its URL instead.

A remote Chrome **must** be started with the WebRTC policy flags, as the
[Kubernetes](/installation/kubernetes#browser-checks-headless-chrome-sidecar)
and [Docker Compose](/installation/docker-compose#browser-checks-headless-chrome)
examples do: `--force-webrtc-ip-handling-policy=disable_non_proxied_udp`
(headless-shell) and `--webrtc-ip-handling-policy=disable_non_proxied_udp`
(desktop Chrome). They are not optional: without them, WebRTC containment
rests on SolidPing's script alone, and a page that runs before the script
reaches it (a popup closed a moment too late) can still send UDP to an
internal address. A sidecar deployed before these flags were documented
needs its manifest updated.

The proxy (layer 1) needs Chrome to reach the worker's loopback. That is
the case when SolidPing starts Chrome itself, and for a remote Chrome whose
`SP_CHECKERS_BROWSER_CDP_URL` is on the loopback (`127.0.0.1`, `::1` or
`localhost`), such as the [Kubernetes sidecar](/installation/kubernetes#browser-checks-headless-chrome-sidecar).
A remote Chrome on another host (a separate Docker Compose service reached
as `ws://browser:9222`) cannot reach it. It only gets layers 2 and 4, with
these limits:

- **The request itself.** Layer 4 sees a response after it arrived, so a
  request to a private address (a redirect, a subresource, a rebound DNS
  answer) has been sent. Its content never reaches the result.
- **Requests that get no response** (connection refused, timeouts) are not
  seen. Their timing can still tell whether an internal address answers.
- **A WebSocket** to a private host fails the check, but the page's own
  JavaScript may already have read its frames and sent them to the page's
  origin.

To get the proxy with Docker Compose, run the browser in SolidPing's network
namespace (`network_mode: "service:solidping"`) and point
`SP_CHECKERS_BROWSER_CDP_URL` at `ws://127.0.0.1:9222`.

### Outside the check workers

The policy covers checks executed by the workers. Notification senders (see
above) are guarded too, from the same configuration, even though they run in
the API/jobs process rather than on a worker. A few other calls about the
same kinds of targets still are not:

- The Freebox pairing calls made when you connect a box.

The public tools endpoint (`POST /api/v1/tools/run`, off unless
`SP_TOOLS_ENABLED=true`) does not follow this policy: it always refuses
non-public targets, even with `SP_EGRESS_ALLOW_PRIVATE=true`, and also refuses
a name when any of its addresses is non-public. Its DNS lookup asks a public
resolver (1.1.1.1, then 8.8.8.8), never the system one, and refuses internal
names (`.local`, `.internal`, `.cluster.local`, single labels...).

### Discovery

On the server, [network discovery](../features/discovery.md)
follows the same policy:

- **LAN listings are refused on the server** whenever the policy refuses
  private targets (SaaS by default, or `SP_EGRESS_ALLOW_PRIVATE=false`). A
  [`lan-scan` check](../features/check-types.md#lan-scan) run by the server is
  then down with the reason (`egress_refused`), and its listing probes
  nothing. A public-only LAN listing would only turn the server into an
  internet port scanner. A `lan-scan` check can still run from a
  [private location](../features/private-locations.md#scan-the-locations-network):
  its agent scans its own network, bounded by the agent's own allow-list.
  Under an enforcing policy, a private location is the only way to list a
  LAN.
- **Every probed address is checked** before any ICMP echo, TCP connect or
  reverse-DNS lookup, and TCP connects dial through the policy. For a Freebox
  listing this means the hosts the box reports are not probed from a
  shared server: they are still listed from the box's own data, with a ping
  suggestion when the box sees them as reachable.
- **Container listings** follow the `docker` check: they are refused wherever
  docker checks are (SaaS, except on an agent node). Elsewhere, when the policy refuses private targets, a
  `unix://` socket is refused and a `tcp://` endpoint is dialed through the
  policy.
- **Kubernetes** listings and the connection test dial the API server
  through the policy, with the environment proxy (and any kubeconfig
  `proxy-url`) switched off. A refused API server reports the policy's
  message, naming the host but not the address it resolved to. On SaaS this
  also refuses `inCluster` connections, whose API server is a private
  service address.

These are tracked separately.

#### Freebox pairing's own contract

Freebox pairing intentionally reaches into the member's own network — a home
LAN address or `mafreebox.freebox.fr` is the normal case, not something to
guard against — so it is exempt from the policy above by design, not by
oversight. It still enforces its own URL contract on the `baseUrl` override:
`https://`, or `http://` only for a private-range IP or a `*.freebox.fr`
host; no userinfo; a port of 80, 443 or 8443. A URL outside that contract is
rejected as a `VALIDATION_ERROR` before any request is made. On a SaaS
deployment the override is disabled entirely — pairing only ever targets the
documented default, `http://mafreebox.freebox.fr` — since a shared worker is
never the member's own network. Self-hosted deployments are unaffected.

### Scope

The policy is per process. A SaaS operator who needs a shared worker to reach
a private address should run that check from a private-location agent instead
of opening the whole worker.
