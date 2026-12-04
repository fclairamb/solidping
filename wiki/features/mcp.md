# Model Context Protocol (MCP)

A first-party MCP server lets an LLM client (Claude Desktop, the
Anthropic SDK, custom agents) talk to SolidPing as a *tool*. The LLM
can list checks, read incidents, propose changes, and run diagnostic
prompts — all over a single HTTP endpoint with the same auth and org
isolation as the REST API.

## Endpoint

Mounted at `/api/v1/mcp`
([`server/internal/app/server.go`](../../server/internal/app/server.go)).
JSON-RPC traffic goes over **POST**, behind `RequireMCPAuth` — with one hole
punched in it for the handshake, see *Anonymous handshake* below. The transport
is **MCP Streamable HTTP** (the spec's HTTP+SSE binding); requests carry a
JSON-RPC envelope and the server responds with either a single JSON-RPC
reply or an SSE stream depending on the request type.

The other methods are handled per the transport spec
([`mcp/handler.go`](../../server/internal/mcp/handler.go)):

- **GET** (unauthenticated): a client probing with
  `Accept: text/event-stream` gets `405` + `Allow` (we don't serve
  server-initiated SSE streams); anything else — a human in a browser —
  gets a `302` to the dashboard's MCP setup page (`/d/mcp?from=get`),
  which shows a "you opened the API endpoint in a browser" hint.
- **DELETE** (behind `RequireMCPAuth`): explicit session termination —
  deletes the session named by `Mcp-Session-Id` (404 if unknown or
  belonging to another org, 204 on success).

Unmatched paths under `/api/` never fall through to the SPA shell — they
answer the standard JSON error shape (`NOT_FOUND`).

The supported protocol versions are **`2025-06-18`** (latest — the
revision that introduced tool `annotations`, `outputSchema` and
`structuredContent`, all of which this server now provides) and
**`2025-03-26`** ([`mcp/handler.go`](../../server/internal/mcp/handler.go)).
Newer versions get added to the front of the supported list as they're
adopted.

Protocol negotiation per MCP spec: if the client requests a version we
support, we echo it back; otherwise we return our latest. The client
is responsible for disconnecting if it can't speak what we returned.

## Anonymous handshake

`initialize` and `notifications/initialized` are served with **no credentials**
(spec 2026-09-16-15). MCP directories probe a server by sending `initialize`;
answering 401 made the listing fail, and handing a directory a real bearer token
was the worse trade. What the handshake returns — the negotiated protocol
version, three static capability flags, `ServerInfo{"solidping", …}` — is public
and identical for every caller, so it fingerprints no tenant.

The hole is deliberately narrow
([`mcp/anonymous.go`](../../server/internal/mcp/anonymous.go)):

- The gate wraps `RequireMCPAuth` rather than replacing it. It peeks the body
  (capped at 64 KiB, then restored byte-for-byte) and lets the request through
  only when the body is a **single JSON-RPC object** whose `method` matches one
  of the two handshake names **exactly** — no prefix, no case folding. A batch
  (`[{initialize},{tools/list}]`), two concatenated objects, an oversized body,
  or `initialize_and_dump` all fall through to `RequireMCPAuth` and get the
  usual 401 + `WWW-Authenticate` challenge.
- A caller that presents any credential always goes through `RequireMCPAuth`,
  so a stale token still gets the challenge that starts OAuth discovery instead
  of silently degrading to an anonymous answer.
- The anonymous handshake mints **no session** and sets no `Mcp-Session-Id`:
  nothing is left behind for a later unauthenticated call to reuse, and a probe
  loop cannot grow the session map.
- `Handler.handleAnonymous` re-checks the method independently of the routing,
  so a method added to `dispatch` later cannot become anonymously reachable by
  accident.

Tests: [`internal/mcp/anonymous_test.go`](../../server/internal/mcp/anonymous_test.go)
(gate + handler) and
[`internal/app/mcp_anonymous_test.go`](../../server/internal/app/mcp_anonymous_test.go)
(the real router end to end).

## Authentication & scopes

Every other MCP request carries the same JWT or PAT as any other API call. Sessions
inherit the org from the token; the `orgSlug` is implicit.

Two custom scopes gate access:

| Scope | Permission |
|---|---|
| `mcp` | All tools (read + write). |
| `mcp:read` | Read-only tools only. The server denies every call `toolMutates` classifies as a write ([`access.go`](../../server/internal/mcp/access.go)). |

A token with **no scopes at all** (a full dashboard JWT) is treated as
having full access — back-compat for the dashboard's own MCP-over-PAT
flow that pre-dates the scope split. The explicit access table (rather
than trusting per-tool annotations) is the enforcement mechanism, and
it fails closed: a tool missing from it is a write. The MCP 2025-06-18
`annotations` every tool carries (`readOnlyHint`, `destructiveHint`,
`idempotentHint`, `openWorldHint`, in [`annotations.go`](../../server/internal/mcp/annotations.go),
`readOnlyHint` pinned to the table by a test)
are advisory metadata for the *client*, not an authorization input —
the spec requires clients to treat them as untrusted, so the server
never makes a gate decision from them.

PAT tokens can be issued with `mcp:read` for safer agent embedding —
"let the assistant browse our infra without letting it create or
delete anything".

**Probes that execute on the server** (spec 2026-11-19-03). `probe`
`kind=script` and `kind=browser` (and their legacy names `run_js_script`,
`browser_snapshot`) write nothing, but they run arbitrary js or hold a
headless browser on the API node, so the access table classes them as
writes: they need the `mcp` scope, the `user` role, and are refused to the
demo, exactly like `POST /orgs/:org/checks/test-run`. `probe` is classified
on its `kind` (`byArgTool`), and only `kind=fetch` (`fetch_page`) stays a
read open to `mcp:read`. Every probe is admitted by the process-wide
[`testruns.Limiter`](../../server/internal/testruns/limiter.go), the one the
REST test run and the AI authoring loop (`POST …/checks/ai/generate`) share:

- one run per org at a time, four per process; a refused probe gets the tool
  error "too many runs in progress, … retry in 5 s";
- 20 probes per org per minute;
- every probe context is marked `checkbrowser.WithTestRunBudget`, so MCP
  browsers take at most `MaxTestRunBrowsers` (2) of the node's browser slots.

The limiter is keyed on the org UID (resolved from the token's org slug), so
a REST test run and an MCP probe of one org cannot both be in flight. The AI
loop waits for a slot (`AcquireWait`) instead of failing. The `ai_repair` job
runs on job nodes and is not admitted by it.

## Available tools

Tools are static, registered once at startup
([`mcp/tools.go`](../../server/internal/mcp/tools.go), `listedTools()` and
`legacyTools()`). Spec 2026-10-12-06 cut the default `tools/list` from 46 to 23
(Glama scores tool count, and agent tool selection degrades past ~25).

**Toolsets** (`mcp/toolsets.go`). Every registered tool carries one tag:

| Toolset | Default | Count | Tools |
|---|---|---|---|
| `core` | yes | 15 | checks CRUD, `validate_check`, `run_check`, `diagnose_check`, `list_results`, `list_incidents`, `get_incident`, `list_check_types`, `list_regions`, `list_check_groups`, `probe` |
| `statuspages` | yes | 8 | status page CRUD, `manage_status_page_section`, `manage_status_page_resource`, `manage_status_page_incident` |
| `admin` | no | 8 | integrations (`list_`, `create_`), maintenance windows (5 CRUD + `set_maintenance_window_checks`) |
| `legacy` | no | 19 | the deprecated names the merges replaced |

- Selected with `?toolsets=core,statuspages,admin,legacy` or `all` (= the three
  non-legacy sets) on the endpoint URL, read **per request** in `Handle` and
  carried in the context. Nothing is stored on the handler or the session, so
  concurrent sessions with different selections never race on `h.tools`.
- Stdio: `solidping mcp --stdio --toolsets ...` / `SP_MCP_TOOLSETS`.
- Unknown name: JSON-RPC `-32602` naming the valid values.
- **Listing only.** `h.toolMap` resolves every name, listed or not, and the
  gates below never look at the selection.

**Merged tools** (`mcp/tools_merged.go`), each calling the code of the tools it
replaced:

- `probe(kind: script|fetch|browser)` ← `run_js_script`, `fetch_page`, `browser_snapshot`
- `list_check_types(type?)` ← `get_check_type_samples`
- `get_incident(include: [notifications], status, limit)` ← `incident_notifications_list`
- `get_status_page(include: [sections, resources, incidents], sectionIdentifier, state, active)`
  ← the three `list_status_page_*` tools. `include: []` returns the page only, an
  unknown include value is a tool error.
- `manage_status_page_section` / `_resource` (`action: create|update|delete`) and
  `manage_status_page_incident` (`action: create|update|add_update|publish|unpublish`)
  ← the 11 sub-resource write tools. Annotated for their worst action
  (`manageAnnotations`: destructive, not idempotent).

**Legacy aliases.** A write alias is `withFixedArg(manageTool, "action", ...)`; a
read alias is the very list function the merged tool's `include` calls. Their
descriptions start with "Deprecated: use ...". Lifetime: one release callable and
listed under `legacy`, then dropped from the listing and kept callable for one
more release, then deleted (follow-up spec).

**Write gate** (`mcp/access.go`). `toolMutates(name, args)` reads
`toolAccessTable` (read / write / by-action) and feeds the scope, demo and role
gates in `handleToolsCall`. It fails closed: a name with no entry, or a by-action
tool whose `action` is missing, not a string or not a declared read action
(exact match, so `Delete` is a write), counts as a write. Every `manage_*` call
is a write. `TestEveryToolHasAnAccessEntry` keeps the table and the registry in
step. Before this spec the gate was a tool-name prefix deny-list
(`create_`/`update_`/`delete_`/`set_`), which a merged name would have escaped.

Tool descriptions are LLM-facing prose: they explain *when* to pick a
tool, not just what it does. Pagination (`limit` / `cursor`) is
exposed where relevant; `with` flags surface eager-load options.

## Smithery server card

Smithery scans the live URL. `tools/list` and friends answer 401, so its
indexer saw an empty server ("No capabilities", "No config schema provided",
quality score 60/100). The fix is a static server card (spec 2026-09-30-03):
`GET /.well-known/mcp/server-card.json`, public, served on every host like the
OAuth `.well-known` routes ([`mcp/servercard.go`](../../server/internal/mcp/servercard.go),
wired next to `/mcp` in `internal/app/server.go`).

- It is **generated from the live registry** (the default toolsets of
  `h.tools`, `getResourceDefinitions`, `listPrompts`), so it cannot drift from
  the default `tools/list` (23 tools). It is byte-identical for every caller
  (no org data).
- Keys read by Smithery (https://smithery.ai/docs/build/external): `serverInfo`,
  `authentication` (`required: true`, `oauth2`), `tools`, `resources`,
  `prompts`, and `configSchema` (empty object, no `required`: sign-in is OAuth,
  no key to paste). `instructions`, `description`, `iconUrl`,
  `documentationUrl` and `serverInfo.{title,websiteUrl,repository,license}` are
  SEP-1649 metadata: Smithery's page does not list them, so they may be ignored.
- `initialize` also returns `instructions` (routing guidance), authed and
  anonymous. The same text is on the card.
- `isAnonymousMethod` is unchanged: `tools/list`, `resources/list` and every
  `tools/call` still need a token. The card is the only new anonymous surface.
- Tool names stay snake_case (a dotted name is invalid for Anthropic/OpenAI
  tool APIs and would break existing clients), so the target is 95/100.
- The registry lint (`TestEveryToolPassesTheRegistryLint`) enforces verb-first
  descriptions and a description on every input property, nested and array
  items included.

Re-scan after a release: Smithery dashboard, server settings, "Rescan".

Rubric as documented in the spec (from two public write-ups, NOT yet checked
against the dashboard tooltips): server metadata 30, config UX 25, tool
descriptions 12, parameter descriptions 11, annotations 7, tool names 5 (skipped
on purpose), prompts 5, resources 5, instructions varies. Score reached: not
measured yet (needs a prod deploy).

### Manual steps for Florent

1. After the next release is deployed to prod, open
   https://smithery.ai/servers/fclairamb/solidping/settings logged in, trigger a
   re-scan, and check the scan finds the tools, prompts and resources and no
   longer warns "No config schema provided".
2. Record each rubric dimension's points and tooltip here, correct the table
   above if it differs, and write down the score reached. Done at 95/100 (only
   tool names missing); if another dimension is short, fix it first.
3. Set in the settings UI whatever the card does not carry:
   - Description: `Uptime and incident monitoring. List, create and diagnose
     checks, read incidents and results, manage status pages and maintenance
     windows.`
   - Homepage `https://www.solidping.io`, docs `https://docs.solidping.io/docs`,
     repository `https://github.com/fclairamb/solidping`, license AGPL-3.0,
     icon `web/dash0/public/logo.png`.
   - Categories: `monitoring`, `devops`, `observability`.
   - Tags: `uptime`, `incident-management`, `status-page`, `alerting`,
     `synthetic-monitoring`.

## Prompts

The server registers three named prompts
([`mcp/prompts.go:34`](../../server/internal/mcp/prompts.go)). A prompt is
a parameterized message-template the client can request by name and
hand to the LLM; they're shortcuts for common multi-tool workflows.

| Prompt | Args | What it produces |
|---|---|---|
| `triage_incident` | `incidentUid` | Pulls the incident, its event timeline, and the affected check's recent results. Asks the model to summarize what's happening, the likely cause, and what to check next. |
| `summarize_org_health` | (none) | One-paragraph summary of the org's monitoring posture. |
| `draft_status_update` | `incidentUid`, optional `tone` | Drafts a customer-facing status-page update for human review. Tone is `technical` or `non-technical`. |

Prompts are not auto-published — they're seeds for a conversation
between the client and the LLM. The output never bypasses human
review.

## Sessions

Each successful **authenticated** `initialize` call mints a session ID
(`session.id`). Subsequent calls echo it in the `Mcp-Session-Id`
header. Sessions carry the negotiated protocol version, the client
info, the org slug, and timestamps.

The in-process stdio server mints no session: the process is the session
(see below).

Sessions expire after **1 hour of inactivity** (`sessionTTL`,
[`handler.go:33`](../../server/internal/mcp/handler.go)) and a cleanup
loop sweeps every 5 minutes. After expiry the client must re-initialize.

## stdio bridge (`sp mcp`)

Some consumers want a command that speaks MCP on stdin/stdout rather than a
URL: desktop agents (Claude Desktop, Cursor) that are simplest to configure
with a command, and MCP directories that run `mcp-proxy -- <command>`.
`sp mcp` (also reachable as `solidping client mcp`) is that command, in front
of a remote instance (spec 2026-09-26-04,
[`pkg/cli/mcp.go`](../../server/pkg/cli/mcp.go)).

It adds no server surface: each stdin line is POSTed to
`<url>/api/v1/mcp` with the CLI's bearer credential, so every auth, role,
scope and demo rule above applies unchanged.

- **Framing.** Newline-delimited JSON-RPC both ways. Nothing but JSON-RPC
  ever reaches stdout; logs go to stderr (`-v` for per-request debug lines).
  Multi-line JSON from the server is compacted to one line, and both
  `application/json` and `text/event-stream` replies are relayed.
- **Session.** The `Mcp-Session-Id` returned by `initialize` is sent on every
  later request. EOF on stdin, SIGINT or SIGTERM closes it with
  `DELETE /api/v1/mcp`.
- **Credential.** `--token` / `SP_TOKEN` uses a PAT verbatim and never writes
  it to disk. Otherwise the credential is resolved like every other `sp`
  command (token file from `sp auth login`, PAT in `settings.json`,
  auto-login). On a 401 the bridge renews it without prompting (a newer
  token file, then the refresh grant, then auto-login; stdin is the protocol
  stream, so it can never ask for a password) and replays the request once.
  A failed renewal is not retried for 30 s.
- **Errors.** A reply that is not JSON-RPC (the auth middleware's REST error
  shape, a proxy's HTML page, an unreachable server) becomes a JSON-RPC error
  for the request's id: `-32001` for a 401 (the message names `sp auth login`
  and `SP_TOKEN`), `-32603` otherwise, with `data.httpStatus` and the REST
  `code`. A notification never gets a reply, not even the server's own
  error for it (the id-less 403 for a token without the `mcp` scope); it
  only gets a stderr line. A server error that answers a request without an
  id gets the request's id stamped on, so the client can match it.
- **Batches.** The endpoint takes one message per POST, so a JSON array is
  relayed member by member and answered with one array of the requests'
  replies (nothing for an all-notification batch; a single null-id
  `Invalid Request` for an empty one, as JSON-RPC mandates).
- **Exit.** `sp mcp` never hands an error back to the binary's `main`: it
  logs to stderr and exits 1. The `solidping client` subtree also points
  slog at stderr, because the server binary's default logger writes to
  stdout.
- **Order.** Messages are relayed one at a time, so replies come back in
  request order and `initialize` always lands its session id first. A long
  `tools/call` therefore delays the next request.
- **No credential at all** still starts: the anonymous handshake works, and
  every other call gets the error above.

Claude Desktop (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "solidping": {
      "command": "sp",
      "args": ["mcp"],
      "env": {
        "SOLIDPING_URL": "https://solidping.acme.com",
        "SP_TOKEN": "pat_..."
      }
    }
  }
}
```

Drop `SP_TOKEN` to use the login saved by `sp auth login` instead.

This does not by itself solve directories that build a container with no
server in it: there is still no instance and no token to give the
bridge. That is the in-process variant below, which lives on the server
binary's top-level `mcp` command. The two cannot clash: the bridge sits under
`solidping client`, the in-process server at the root.

## In-process stdio server (`solidping mcp --stdio`)

MCP directories such as Glama build a container and run
`mcp-proxy -- <stdio command>`, and refuse `mcp-remote`. `solidping mcp --stdio`
(spec 2026-09-26-05, [`cmd_mcp.go`](../../server/cmd_mcp.go),
[`mcp/stdio.go`](../../server/internal/mcp/stdio.go)) runs from the image
alone: no running server, no token, no bridge. It replaces the old Glama
script (serve in the background, log in as the seeded admin, rotate its
password, bridge with supergateway).

```json
["solidping", "mcp", "--stdio"]
```

- **What runs.** Everything `serve` runs except the HTTP listener: database,
  migrations, system-config overlay, startup seeds, the startup job, the job
  worker and the check workers. Checks created over MCP therefore produce
  results. `app.Server.SetHeadless` also drops the other inbound surfaces of
  the api role: the TLS edge, the heartbeat beat listeners, the Telegram
  webhook self-heal, Slack Socket Mode and the Discord Gateway. `SP_NODE_ROLE`
  still picks jobs and checks (`jobs` alone runs no check). `agent` is refused:
  it has no database.
- **Principal.** No token: the process already holds the database
  credentials, so acting as a member grants nothing SQL access would not.
  The session acts as the **owner of `--org`** (the global flag, default
  `default`, env `SOLIDPING_ORG`): the oldest live owner membership when there
  are several, ties on `created_at` broken by membership uid, soft-deleted
  memberships and users skipped. `--user <email|uid>` picks another member
  instead. A value with no `@` must be a canonical uuid, or it is "user not
  found" without a query (Postgres would answer a uuid syntax error). An unknown
  org, an unknown user, a user who is not a member, or an org with no owner
  (and no `--user`) stops the command with a message on stderr and exit
  code 1. The principal is resolved once, after the startup job, so on a
  fresh database it is the seeded `admin@solidping.io`.
- **must_change_password is ignored.** That rotation protects a password, and
  none is involved. The seeded admin works as is.
- **Claims.** The principal's claims are those of a full-scope (`mcp`) PAT of
  the same user in the same org: role from the membership row (`superadmin`
  for a super admin). They go on the context through
  `middleware.WithMCPPrincipal`, the same function `RequireMCPAuth` ends with,
  so `checks.Service` stamps `created_by`, the demo flag is re-derived from
  the user row, and the scope, demo and role gates of `tools/call` run as
  over HTTP. A `viewer` principal can read and cannot write.
- **Framing.** Newline-delimited JSON-RPC, answered one message at a time, in
  order. Ids are echoed byte for byte. A notification (no id, or a null id)
  is never answered, not even with an error. Batches are answered with one
  array (nothing for an all-notification batch). An unparseable line gets a
  null-id parse error. A panicking tool costs one `-32603`, not the process.
- **Stdout is JSON-RPC only.** The command's `Before` hook points slog at
  stderr, the config's logger goes to stderr, and `os.Stdout` is swapped for
  `os.Stderr` for the whole run, so anything printing to stdout on its own
  (embedded Postgres, a stray `fmt.Print`) lands on stderr. A bad flag is
  reported on stderr too (`OnUsageError`), since urfave would print the help
  on stdout. `TestMCPStdioCommandFreshDatabase` runs the real command in a
  child process and fails on any non-JSON-RPC stdout line.
- **Session.** The process is the session: `initialize` mints no
  `Mcp-Session-Id` and adds nothing to the HTTP session map.
- **Exit.** EOF on stdin, SIGINT or SIGTERM stops the session and shuts the
  server down through the normal path (exit 0). A database fault that stops
  the server ends the session too. SIGPIPE is notified, so a client that
  closes its end of stdout makes the next reply fail with EPIPE and the
  command shuts down gracefully with exit 1, instead of the Go runtime
  killing it mid-flight.

A directory that builds its own image around the binary (Glama) uses the
command above as is. Glama's config lives only in its admin page
(`/mcp/servers/fclairamb/solidping/admin/dockerfile`), not in any repo. Since
2026-11-25 (solidping-business#111) it is:

```json
[
  "for t in $(curl -fsSL https://github.com/fclairamb/solidping/releases.atom | grep -o 'releases/tag/v[0-9.]*' | cut -d/ -f3 | head -5); do curl -fsSL \"https://github.com/fclairamb/solidping/releases/download/$t/solidping-linux-$(dpkg --print-architecture).gz\" | gunzip > /usr/local/bin/solidping && break; done",
  "chmod +x /usr/local/bin/solidping",
  "solidping --version"
]
```

with CMD `["solidping", "mcp", "--stdio"]`. The build takes the newest of the
last 5 releases that carries the server binary, and `solidping --version`
fails it when none did. Never go back to the old login script: since v0.52.0
the seeded admin password is random, so its `solidpass` login loops until
Glama's 60 s `initialize` timeout. After a config change, a successful test
build still has to be published as a Glama release from that page, or the
public listing keeps serving the previous one. With the published image, override its entrypoint (it
is `solidping serve`) and its HTTP healthcheck, which has nothing to probe
here. The image already defaults to SQLite under `/data`:

```json
{
  "mcpServers": {
    "solidping": {
      "command": "docker",
      "args": ["run", "-i", "--rm", "--no-healthcheck",
               "--entrypoint", "/app/solidping", "-v", "solidping-data:/data",
               "ghcr.io/fclairamb/solidping", "mcp", "--stdio"]
    }
  }
}
```

## Adding a tool

1. **Define the tool**: add a `…Def()` function in the matching
   `tools_<area>.go` file returning a `ToolDefinition` with `Name`,
   `Description`, and `InputSchema`. Use the schema helpers in
   `tools.go` (`objectSchema`, `stringProp`, `intProp`,
   `objectProp`).
2. **Declare its annotations**: pick the constructor in
   `annotations.go` matching the verb class — `readOnlyAnnotations`,
   `createAnnotations`, `updateAnnotations`, `replaceAnnotations`
   (full-replacement writes that can clear a collection),
   `deleteAnnotations`, `manageAnnotations` (by-action tools) — with a
   sentence-case title. The title is mirrored onto the definition
   automatically. The `TestEveryToolDeclaresAnnotationsAndOutputSchema`
   gate fails the build if `readOnlyHint` drifts from the access table,
   so the class you pick must match the entry you add in step 6.
3. **Declare an output schema**: `OutputSchema` with an object root
   (`objectSchema(...)` / `dataOutputSchema(...)`), matching what
   `marshalResult` will actually return. If the handler returns a bare
   slice, wrap it as `{data: [...]}` first — `structuredContent` must
   be a JSON object, and once an `outputSchema` is declared the server
   MUST return conforming structured content (MCP 2025-06-18). Never
   pair an output schema with `textResult`.
4. **Implement the handler**: a method on `*Handler` with the
   signature `func(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult`.
5. **Register it**: add a `{def, fn, toolset}` entry to `listedTools()`
   ([`tools.go`](../../server/internal/mcp/tools.go)). Think twice before
   growing the default `core` / `statuspages` lists (the test caps them at 25);
   a rarely used tool belongs in `admin`.
6. **Classify it** in `toolAccessTable` ([`access.go`](../../server/internal/mcp/access.go)):
   `readTool()`, `writeTool()`, or `byActionTool(readActions...)` for a tool
   with an `action` argument. Writes are refused to `mcp:read`, viewers and the
   demo. Keep the name a verb_noun (`create_…`, `list_…`).
7. **Use `objectProp("description")` for nested-object args** — the
   LLM will pass JSON; `stringProp` would force the model to stringify
   first.
8. **Limit response size**. Tools that can return many rows must accept
   `limit` (and ideally `cursor`) and clamp to a reasonable max
   (existing tools cap at 100). LLMs degrade fast on huge responses.
9. **Test**: add an entry to the matching `tools_<area>_test.go`. The
   test framework spins up the handler with a fake DB and invokes the
   tool over the JSON-RPC surface — same shape the LLM client uses.

### Writing the description

Every fact has one home. Writing it in two places is what starts the
add-then-remove edits described below.

| Fact | Home |
|---|---|
| What the tool does and returns (shape and volume, one sentence, never a field list) | description |
| Side effects, prerequisites, what is refused | description |
| A rule that involves several parameters (which combine, which only apply with another) | description |
| Sibling routing (`Use X instead of Y when Z.`) | description |
| The auth trailer | description, last sentence |
| Anything about one parameter: default, bounds, what an out-of-range value does, accepted forms, where the value comes from | that parameter's schema description |
| Returned fields | output schema |
| Read-only, destructive, idempotent | annotations (say why only when a hint looks wrong, as `probe` does) |

The auth trailer is exact. Reads end with
`Read-only: works with mcp:read tokens.` Writes end with
`Requires the mcp scope (mcp:read tokens are refused) and at least
the user role in the organization.`

Names in a description must be tools the default list exposes: point to
`manage_status_page_*` with an `action`, never the legacy per-verb names.

Two tests hold the bounds. `TestAllToolDescriptionsMeetMinimum` is the
floor. `TestToolDescriptionsStayWithinBudget` is the ceiling (900
characters for a listed tool, 1500 for `manage_status_page_incident` and
its five actions). Never raise the ceiling to fit a
description: move a per-parameter fact to the schema, or replace a
sentence.

### When a description changes

A description changes when the tool's behavior changes, when a sentence
is false, or when an agent was seen picking the wrong tool or the wrong
parameters because of it. Nothing else.

A directory grade is not a reason. Glama's TDQS
(`glama.ai/mcp/connectors/io.github.fclairamb/solidping`) is marked by a
model. It gives a different mark to the same text on another day, and
its dimensions pull against each other: Behavior and Parameters ask for
more facts, Conciseness asks for fewer.

From 2026-11-11 to 2026-12-04 a daily job rewrote descriptions from the
reviewer's latest rationale. It made nine PRs for +0.2 (4.3 to 4.5, the
grade was A the whole time):

- `list_checks` lost its page sizes in #1094 ("repeats the schema"), got
  them back in #1181 ("no default page size"), lost them again in #1202.
  Its score went 4.6, 4.7, 4.4, 4.3 while it was edited every day.
- `get_status_page` lost its `state` / `active` / `sectionIdentifier`
  rules in #1140 ("restates the schema") and got them back in #1181
  ("left to the schema").
- The same reviewer run marked `create_status_page` down for listing its
  returned fields and `list_checks` down for not describing its response.
- Glama scored the server again after each release, and each new score
  started the next run.
- Quality is 0.6 × mean + 0.4 × minimum of 23 noisy tool scores. There
  is always a lowest tool, so there was always a next PR.

What is left is not description work. Coherence (30 % of the score) is
4.25: Tool Count 4 (23 listed tools, 15 or fewer scores 5), Naming 4
(`probe` is a bare verb), Completeness 4 (no tool to acknowledge or
resolve an incident, check groups are read-only). Each needs a rename, a
merge or a new tool, which breaks clients or adds to the count. These
are product decisions.

## Caveats

- **Org isolation is per-token**. There is no "list other orgs" tool;
  the session's org is fixed at initialize time. To work in two orgs,
  open two sessions with two PATs.
- **No streaming partial results** today. A `list_*` tool returns the
  full slice (capped by `limit`); the SSE binding is used for the
  protocol envelope, not for chunked tool output.
- **`structuredContent` and `outputSchema` are wired (2025-06-18).**
  Every tool declares an object-rooted `outputSchema` and returns its
  payload both as `structuredContent` and as stringified JSON in
  `Content` (the dual-form transition pattern). Two shape changes came
  with it: list tools that used to return a bare JSON array now wrap
  rows as `{data: [...]}` (what MCP requires for `structuredContent`,
  and what the REST API already does), and the delete / replace tools
  that used to return a plain confirmation sentence now return a small
  object (`{deleted: true, identifier: ...}` etc.).

## Where to look in the code

| Concern | File |
|---|---|
| HTTP entrypoint, session lifecycle | [`server/internal/mcp/handler.go`](../../server/internal/mcp/handler.go) |
| JSON-RPC envelope and protocol types | [`server/internal/mcp/protocol.go`](../../server/internal/mcp/protocol.go) |
| Protocol version negotiation | [`server/internal/mcp/handler.go:45`](../../server/internal/mcp/handler.go) |
| Scope gating | [`server/internal/mcp/scope.go`](../../server/internal/mcp/scope.go) |
| Tool registry | [`server/internal/mcp/tools.go`](../../server/internal/mcp/tools.go) |
| Tool annotation constructors | [`server/internal/mcp/annotations.go`](../../server/internal/mcp/annotations.go) |
| Tool implementations | [`server/internal/mcp/tools_*.go`](../../server/internal/mcp/) |
| Prompts | [`server/internal/mcp/prompts.go`](../../server/internal/mcp/prompts.go) |
| stdio bridge (`sp mcp`) | [`server/pkg/cli/mcp.go`](../../server/pkg/cli/mcp.go) |
| In-process stdio server (`solidping mcp --stdio`) | [`server/cmd_mcp.go`](../../server/cmd_mcp.go), [`server/internal/mcp/stdio.go`](../../server/internal/mcp/stdio.go) |

## Origin

The MCP surface shipped across more than a dozen specs in May 2026.
Highlights:

- [`2026-05-03-25-mcp-diagnose-check.md`](../../specs/done/2026/05/2026-05-03-25-mcp-diagnose-check.md) — the diagnose tool
- [`2026-05-03-26-mcp-incident-events.md`](../../specs/done/2026/05/2026-05-03-26-mcp-incident-events.md) — incident timeline access
- [`2026-05-03-27-mcp-status-pages.md`](../../specs/done/2026/05/2026-05-03-27-mcp-status-pages.md) — status-page CRUD
- [`2026-05-03-28-mcp-maintenance-windows.md`](../../specs/done/2026/05/2026-05-03-28-mcp-maintenance-windows.md)
- [`2026-05-03-29-mcp-check-types-samples-validate.md`](../../specs/done/2026/05/2026-05-03-29-mcp-check-types-samples-validate.md)
- [`2026-05-03-30-mcp-tighten-tool-descriptions.md`](../../specs/done/2026/05/2026-05-03-30-mcp-tighten-tool-descriptions.md)
- [`2026-05-03-34-mcp-prompts.md`](../../specs/done/2026/05/2026-05-03-34-mcp-prompts.md)
- [`2026-05-03-38-mcp-scoped-tokens.md`](../../specs/done/2026/05/2026-05-03-38-mcp-scoped-tokens.md) — `mcp:read` scope
- [`2026-05-03-39-mcp-protocol-version-negotiation.md`](../../specs/done/2026/05/2026-05-03-39-mcp-protocol-version-negotiation.md)
