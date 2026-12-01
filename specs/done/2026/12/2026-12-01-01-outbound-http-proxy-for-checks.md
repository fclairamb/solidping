---
model: opus     # egress-policy interaction and proxy credentials (never answering a server challenge with them)
effort: high
---

# Checks ignore the environment's outbound HTTP proxy, except by accident on the pooled transport

GitHub Issue: https://github.com/fclairamb/solidping/issues/1155

## Source

Filed by the maintainer from #1152 (self-hosted, Docker, v0.60.0): a worker whose only way to the web is an authenticated HTTP proxy, with `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` set. Browser checks time out (Chrome connects directly and the firewall drops it); HTTP checks work only when they land on the pooled transport. Chrome cannot take proxy credentials from `--proxy-server` or the environment, so the operator cannot fix it Chrome-side. A workaround (an auth-less forwarder next to Chrome) is posted on #1152. SOCKS5 for TCP checks is #1157 (spec `2026-12-01-02`).

The issue already settles the decisions (below); the code citations in it are accurate, checked on this branch.

## Problem

HTTP transports (`server/internal/checkers/checkerdef/httptransport.go`):

- Only the shared `checkTransport` has `Proxy: http.ProxyFromEnvironment` (line ~96). `buildHTTPTransport` (line ~123) returns it only when there is no tunnel, no `verifySsl: false` and no pinned `ipVersion`; every private transport it builds (line ~136) has no `Proxy`, so those checks dial directly.
- The HTTP/2 and HTTP/3 probe transports (`checkerdef/httpprotocol.go`, `buildHTTP2Transport` / `buildHTTP3Transport`) have no proxy either. HTTP/3 (QUIC/UDP) cannot go through an HTTP proxy at all.
- Under an enforcing policy `guard.HTTPTransport()` is used; it must stay proxy-less (the guard must see the destination IP).
- websocket (`checkwebsocket/checker.go:122-170`): the client keeps net/http's default transport only when nothing is customized; with `TLSSkipVerify` or an outbound dialer it builds `&http.Transport{}` with no `Proxy`.
- JS `fetch` (`checkjs/checker.go:1222`) goes through `HTTPTransportFor`, so it inherits the gap above; JS websocket and sockets go through their own dial path (`checkjs/socket.go`).
- Domain RDAP (`checkdomain/rdap.go:97`) uses `CheckHTTPTransport()`, so it already honours the environment, enforcing policy or not (inconsistent with the decision below).
- The CDP availability probe (`checkbrowser/availability.go:183`) runs on `CheckHTTPTransport()`, so `http://browser:9222/json/version` is sent to the proxy unless `NO_PROXY` names the Chrome host: wrong for an internal control-plane call.
- Nothing logs that the proxy variables are ignored under an enforcing policy. The docs (`web/docs/docs/configuration/`) never mention `HTTP_PROXY`.

Browser checks (`server/internal/checkers/checkbrowser/`):

- `startProxy` (`session.go`) starts the guarded `egressProxy` only under an enforcing policy, and `proxyReachableFrom` (`checker.go:662`) only when Chrome shares the worker's loopback, so a sidecar Chrome (`ws://browser:9222`, the documented compose setup) never gets a proxy.
- `egressproxy.go:85`: `Proxy: nil // never chain to an environment proxy`.
- `browserContext` (`checker.go:698-718`) already sets a per-context `proxyServer` / `proxyBypassList` through `Target.createBrowserContext` on the remote path; the exec path sets `--proxy-server` (`egressExecFlags`, `checker.go:604`).
- `answerChallenge` (`basicauth.go:174-180`) cancels every `Proxy` challenge, so a 407 is never answered; the Fetch domain is only enabled when Basic auth is armed.
- A failed navigation surfaces as `screenshot capture failed ... context deadline exceeded`; nothing says the navigation never connected.

## Why a spec

- Cross-cutting: every HTTP-speaking checker plus the browser session (over ~4 files / ~150 lines).
- Correctness hinges on authorization scope: proxy credentials must only ever answer a `Proxy` challenge, and the proxy must never bypass an enforcing egress policy.

## Proposal

Decisions (from the issue, settled): no new setting, only `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` (lower-case variants as net/http reads them); the proxy applies only when the egress policy is **not** enforcing (`SP_EGRESS_ALLOW_PRIVATE=true`), otherwise ignored for checks with a boot warning; per process (a private-location worker is its own process); scope: http, websocket, JS fetch/websocket, domain RDAP, browser. TCP is #1157; UDP/ICMP connect directly.

### Part 1: HTTP transports

1. `checkerdef`: one helper, e.g. `checkProxyFunc(dialer ContextDialer, guard *egress.Guard) func(*http.Request) (*url.URL, error)`, returning `http.ProxyFromEnvironment` when there is no tunnel dialer and the guard is not enforcing, nil otherwise. A tunneled check never goes through the proxy (the tunnel is its route). Use it in `checkTransport`'s construction path, every private transport of `buildHTTPTransport`, and `buildHTTP2Transport`. HTTP/3 stays direct; document it.
   - Under an enforcing policy, `CheckHTTPTransport()` (RDAP) must stop honouring the environment too: give it a proxy-less twin, or route RDAP through `HTTPTransportFor` with the execution context.
2. websocket: set `transport.Proxy` with the same helper whenever a custom transport is built; the untunneled default path already uses the environment via net/http's default transport, keep it consistent (proxy-less under an enforcing policy).
3. JS: `fetch` follows from 1; give the JS websocket the same treatment as the websocket checker. Raw JS sockets are TCP, out of scope (#1157).
4. CDP probe: a dedicated transport (or `checkTransport` clone) with `Proxy: nil` for `probeCDP`, and any other worker→Chrome HTTP call.
5. Boot warning: when any proxy variable is set and the policy is enforcing, one `slog.Warn` at startup saying checks ignore it and why (`SP_EGRESS_ALLOW_PRIVATE`).

### Part 2: browser checks

1. Resolve the proxy for the navigated URL with `httpproxy.FromEnvironment().ProxyFunc()` (`golang.org/x/net/http/httpproxy`), keeping the userinfo for auth and stripping it from what is handed to Chrome.
2. Apply it when the policy is not enforcing: on the remote path through `browserContext`'s `WithProxyServer` (+ `WithProxyBypassList` built from `NO_PROXY`, mapped to Chrome's bypass syntax); on the exec path via `--proxy-server` / `--proxy-bypass-list`. Under an enforcing policy nothing changes (the guarded `egressProxy` stays, never chained).
3. Answer 407 through `Fetch.authRequired`: enable the Fetch domain with `handleAuthRequests` whenever proxy credentials exist (not only when Basic auth is armed), and in `answerChallenge` answer a challenge with `Source == Proxy` with the proxy credentials, a bounded number of times, and only when the challenge origin is the configured proxy. Server challenges keep today's rules; proxy credentials never answer them, and Basic credentials never answer a proxy.
4. Clear error: when the navigation fails before any response (net error from `Page.navigate` / `Network.loadingFailed` of the main frame: `ERR_PROXY_CONNECTION_FAILED`, `ERR_TUNNEL_CONNECTION_FAILED`, `ERR_PROXY_AUTH_*`, timeout before first byte), report a message naming it (proxy unreachable / proxy refused credentials / could not connect), not "screenshot capture failed".

### Tests

- `checkerdef`: a local authenticated proxy (`httptest` server implementing CONNECT + `Proxy-Authorization`), `t.Setenv("HTTPS_PROXY", ...)` / `HTTP_PROXY` with credentials: a plain HTTP check, a `verifySsl: false` one and a pinned `ipVersion` one all go through it; positive control that the target refuses direct connections (e.g. target only reachable via the proxy, or assert the proxy saw the request). Under an enforcing guard the proxy sees nothing. A tunneled check ignores it. `NO_PROXY` honoured. Note: `http.ProxyFromEnvironment` caches env on first use; use `httpproxy.FromEnvironment()` per call or a test seam so `t.Setenv` works.
- websocket: same matrix for `TLSSkipVerify`.
- CDP probe never hits the proxy.
- browser (live test, skipped without Chrome, like the existing live tests): a navigation through an authenticated proxy passes on the remote path; a wrong password gives the proxy-auth error; `answerChallenge` unit tests: proxy creds answer only `Proxy` challenges, Basic creds only server challenges.

### Docs

New page `web/docs/docs/configuration/outbound-proxy.md`: the variables, the enforcing-policy rule and the boot warning, which check types go through the proxy (and which do not: TCP, UDP, ICMP, HTTP/3, tunneled checks), credentials in the URL. Link it from `configuration/index.md`, `egress-policy.md` and the browser section of `installation/docker-compose.md`; drop the workaround reference once shipped.

## Closing the issue

This spec closes #1155. The implementing PR body **must** carry a `Closes #1155` line. When the spec is archived to `specs/done/`, verify the issue is closed and, if the merge did not close it, close it by hand:

    gh issue close 1155 --comment "Implemented by <PR or commit>; spec: <archived spec path>"

Also comment on #1152 that the workaround can be dropped once released.
