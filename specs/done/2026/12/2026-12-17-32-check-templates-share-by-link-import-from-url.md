---
model: fable
effort: high
pr: check-templates
---

# Check templates: share one by link, add it from another instance or from a URL

GitHub Issue: https://github.com/fclairamb/solidping/issues/1592

Third of five specs for #1592 (`pr: check-templates`), after `2026-12-17-30` (templates,
`from-template`, reserved labels, `TemplateHash`) and `2026-12-17-31` (linked updates). This
one is the sharing half: a template readable by people outside its organization, always **by
copy**. Nothing here resyncs a check.

## Source

What #1592 wanted, reduced to what has a user today: someone made a check that works and wants
to tell someone else "just monitor it like this", with a link. The maintainer's frame in the
issue's Discord thread:

- our own "templates" organization on solidping.io holds templates shared as links, and anyone
  can share theirs the same way;
- a self-hosted reader is handled "like Home Assistant": the link goes through solidping.io,
  which sends the reader to their own instance;
- an instance can also add a check "from URL", loading a JSON template;
- people who want to share in public use solidping.io, the others keep their templates
  internal. Sharing must never require exposing a self-hosted instance.

Done when a template set to "link" can be added, from its address alone, to an organization on
the same instance, on solidping.io or on a self-hosted instance, after a review step, and the
created check records where it came from and the hash of what was copied.

## What exists

- Templates carry `solidping-template: private` and are readable by members of their
  organization only (spec `-30`).
- The public organization routes (`publicOrgAPI`, `server/internal/app/server.go:1007`): no
  auth, and the organization-slug redirect middleware, so an address survives an organization
  rename. The status badges are served there (line 1443).
- The export document and its parser (`ExportDocument.UnmarshalJSON`,
  `server/internal/handlers/checks/export_v2.go:277`), used by `/checks/import`.
- `/d/monitor` (`web/dash0/src/routes/monitor.tsx`): an entry point without an organization in
  its path, which survives login and registration through `pending-check.ts`, and carries an
  allowlist of prefill keys.
- The dashboard runs under `connect-src 'self'` (`dashboardPolicy`,
  `server/internal/securityheaders/securityheaders.go:127`): the browser cannot fetch a
  third-party URL. An outbound fetch has to be made by the server, under `egress.Guard`
  (`server/internal/egress/egress.go:246`), as sender URLs are validated in
  `server/internal/notifications/urlvalidate.go`.
- `RequireSuperAdmin` (`server/internal/middleware/auth.go:998`).

## Proposal

### 1. Visibility

The value of `solidping-template`:

| Value | Who can read the template |
|---|---|
| `private` | members of its organization (default) |
| `link` | anyone who has its address, without signing in. Listed nowhere |
| `listed` | as `link`, and returned by the public list of this instance |

`PUT /api/v1/orgs/:org/checks/:checkUid/template/visibility`, body `{"visibility": "link"}`.

- `private` and `link`: organization admin.
- `listed`: super admin only (`403` otherwise). On solidping.io that keeps the list ours to
  curate.
- Refused on a check that is not a template (`409`), in a demo session, and when the operator
  switch below is off (`403`, code `TEMPLATE_SHARING_DISABLED`), except to go back to `private`.
- Each change writes an audit event with the old and the new value.
- Going back to `private` takes effect at once. It does not recall the copies already made.

Operator switch: `SP_CHECK_TEMPLATE_SHARING` (config key `checks.template_sharing`), default
`true`. When `false`, the public routes below answer `404` and no template can be set to `link`
or `listed`. Document it in `web/docs/docs/configuration/`.

### 2. Public read

On `publicOrgAPI`, no auth:

- `GET /api/v1/orgs/:org/check-templates/:slug` returns the template as an **export document**
  holding that one check: the shape `/checks/export` gives, `secrets: stripped`, plus a
  `template` object: `{"ref": "acme/keycloak-login", "hash": "<TemplateHash>", "name": …,
  "description": …, "expectedSecrets": ["config.secrets.PASSWORD"], "updatedAt": …}`.
  Left out of the check in that document: labels (all of them), group, regions and placement,
  channels, dependencies, `previousSlug`, and anything naming the organization beyond its slug.
- `GET /api/v1/check-templates` returns `{"data": [...]}`: the `listed` templates of the
  instance, each `{ref, name, description, type, hash, updatedAt}`, with `q`, `type` and
  `limit`.
- Both return **template checks only**. The handler loads the check, then requires the label
  `solidping-template` with `link` or `listed`; any other check, an internal one, a deleted
  one, or a `private` template answers the same `404`. A mistake on a flag can therefore never
  expose a live check.
- Rate-limited per IP like the other public routes, `Cache-Control: public, max-age=60`, CORS
  open for `GET` (the document holds nothing private, and the website reads the list at build
  time).

Extend `from-template` (spec `-30`) to accept a template of this instance the caller is not a
member of when it is `link` or `listed`. `linked: true` stays refused there: a template of an
organization the caller does not belong to is copied, never followed.

### 2b. Download a template as a file

`GET /api/v1/orgs/:org/checks/:checkUid/template/document`, for any member of the template's
organization, whatever the visibility (a `private` template included). It returns the same
document as the public read of §2, with
`Content-Disposition: attachment; filename="<slug>.template.json"`.

The template page gets "Download JSON" next to the address. This is the path that needs no
public instance at all: download the file, put it anywhere that serves it over `https` (a git
repository, a gist, an internal web server), and the address of that file is a template
address for "From a URL" (§5) on any instance. Today's `/checks/export` cannot do it: it is
admin-only and exports a whole organization (`ExportChecks`,
`server/internal/handlers/checks/handler.go`).

### 3. The share action

On the template page, an admin sees "Share":

- the visibility choice, with what each value means in one line;
- before `link` or `listed` is saved, the page shows **exactly what becomes readable**: the
  document of §2, rendered. For a JavaScript check that is the whole script and every `env`
  value. The save button reads "Make this readable by anyone with the link";
- once shared: the address `https://<this instance>/d/add?template=acme/keycloak-login`, a copy
  button, and a Markdown and an HTML snippet of a small "Add to SolidPing" link for a README.
  No hosted image badge in this spec.

### 4. The entry point: `/d/add`

A dash0 route without an organization in its path, next to `/monitor`.

`/d/add?template=<org>/<slug>` (a template of **this** instance) shows, signed in or not, the
template's name, description, type, and two choices:

1. **Add to this instance**: continues as `/monitor` does today (login or registration, then
   the organization, the pending value kept in `localStorage` across the hops), and lands on
   `/orgs/<org>/checks/new?template=<org>/<slug>`.
2. **Add to my own SolidPing**: a field for the address of the reader's instance, remembered
   in `localStorage`. It must be `https://`, or `http://` for a private or loopback address.
   "Continue" sends the browser to
   `<their instance>/d/add?template=<the public document URL of §2>`. The page shows the host
   it is about to open. This is the Home Assistant model: the link everyone shares points to
   solidping.io, and the reader's own instance does the work.

`/d/add?template=<https URL>` (a template somewhere else) skips the choice: login, then the
organization, then `/orgs/<org>/checks/new?template=<URL>`.

The `template` value is validated against two shapes only (`<org>/<slug>` with the slug rules,
or an absolute `https` URL of at most 2,000 characters). Anything else shows "This link is not
a template link" and forwards nothing.

A demo session sees the template but cannot add it, as with `/monitor`.

### 5. Import from a URL

`POST /api/v1/orgs/:org/check-templates/resolve`, body `{"source": "<org>/<slug> or URL>"}`,
role: the same as creating a check. It returns `{document, template: {ref, hash, name,
description, expectedSecrets}}` and creates nothing.

- A local `<org>/<slug>`: read from the database with the visibility rule.
- A URL: fetched **by the server**. `https` only; the host is checked by `egress.Guard` before
  the request and on every redirect (at most 3); 10 s timeout; 256 KiB body cap; the response
  is parsed with the import parser, which takes JSON or YAML (`ImportChecks`). It must
  hold **exactly one check**, else `400` saying how many it holds. `hash` is `TemplateHash`
  computed here from the parsed check, never read from the document.
- The fetch errors are told apart in the message: host refused by the egress policy, not
  reachable, not a template document, too large.
- The same endpoint accepts `{"document": {...}}` in place of `source`, for an instance with no
  outbound access: the reader pastes the JSON. `ref` is then empty.

The new-check form with `?template=` calls it, then behaves as in spec `-30` §6 (expected
secrets and the target marked, type locked). On save, `from-template` is extended with:

```json
{ "template": "https://solidping.io/api/v1/orgs/acme/check-templates/keycloak-login",
  "document": { …the resolved document… }, "hash": "…" }
```

The server recomputes `TemplateHash` from the document it receives and refuses a mismatch with
`hash`. It does not fetch a second time. Labels written:

- `solidping-template-source`: for a template of another instance served by §2,
  `<host>/<org>/<slug>`; for any other URL, the URL when it fits in 200 characters, else its
  origin; for a pasted document, `document`.
- `solidping-template-hash`: the hash.

Also add "From a URL" on the new-check page: a field for the address, or a paste area, then
the same form.

### 6. The review step

Nothing is created before the reader saves the form. The form opened from a template that
does not belong to the reader's organization shows, above the fields:

- where it comes from (the `ref` or the host) and "Copied once: later changes to the template
  do not reach this check";
- for a JavaScript check: the script, read-only and expanded, and the hosts it is allowed to
  contact when the template declares them (spec `-33`). Without such a list and with expected
  secrets, a warning says the script can send those credentials to any host, and saving needs
  a checkbox;
- unknown fields in a document are refused by the parser, not dropped.

### 7. "Changed since you copied it"

On the page of a check with `solidping-template-source`, a "Check the template" action calls
`resolve` on the stored source and compares hashes: "unchanged", "the template changed" (with
a link to add it again as a new check), or "not reachable". No automatic poll, no resync.

### 8. API contract, docs

- OpenAPI for the routes above, `TEMPLATE_SHARING_DISABLED`, and the extended `from-template`.
- `features/check-templates.md`: sharing, visibility, what is readable, the self-hosted path,
  importing from a URL or a pasted document. `guides/prefill-check-links.md` points to it as
  the way to share a whole check; the query-parameter links stay for simple cases.
- Screenshots in the PR: the share page with the preview, `/d/add` with its two choices on
  desktop and phone, the review step of a JavaScript template.

## Mockups

Drawings of the screens this spec describes. They illustrate the proposal: layout, wording and sample
data are not binding, and the text of the spec wins where they differ.

The share page: visibility, link, button snippet, download:

![The share page: visibility, link, button snippet, download](/specs/assets/2026-12-17-check-templates/06-share-a-template.png)

The shared link (`/d/add`) on a desktop:

![The shared link (/d/add) on a desktop](/specs/assets/2026-12-17-check-templates/07-shared-link-add.png)

The shared link (`/d/add`) on a phone:

![The shared link (/d/add) on a phone](/specs/assets/2026-12-17-check-templates/08-shared-link-add-phone.png)

The review of a template that comes from a URL:

![The review of a template that comes from a URL](/specs/assets/2026-12-17-check-templates/09-review-template-from-url.png)

## Tests

- Go: the public read returns a `link` template and answers `404` for a private one, a normal
  check, a check carrying a hand-written `solidping-template` attempt (refused upstream by the
  guard of `-30`), and for everything when the switch is off. The document holds no label, no
  secret, no group, no region.
- Go: the downloaded document of a private template, served back by an `httptest` server,
  resolves to the same hash as the template (the round trip file → URL → check).
- Go: visibility needs an admin, `listed` a super admin, each change is audited.
- Go: `resolve` on a URL, against an `httptest` server: one check accepted; two refused; a
  redirect to a private address refused; an oversized body refused; a plain HTTP URL refused.
- Go: `from-template` with a document refuses a hash mismatch and writes the two labels with
  the shapes of §5, including the 200-character fallback.
- Playwright: set a template to "link", open `/d/add` signed out, sign in, land on the
  prefilled form, save, see the source on the new check. Open `/d/add` and choose another
  instance: the browser is sent to the typed host with the document URL (assert the target
  URL, with a positive control that a bad address is refused).
- `status-page-appearance`-style CSP assertion: the flow raises no CSP violation.

## Open questions

1. **Default of the operator switch.** Recommended: on. An admin still has to set a template to
   `link` for anything to be readable, and off by default would make the share links of
   self-hosted users fail silently for their readers.
2. **Publishing from a self-hosted instance to solidping.io.** A self-hosted user who wants a
   public link has to create the template in an organization on solidping.io. Recommended: no
   push endpoint now; they import their own exported check there with "From a URL" or the paste
   area, then share it. Revisit if people ask.
3. **The gallery pages on www.solidping.io** (one indexable page per listed template, built
   from `GET /api/v1/check-templates`) belong to `solidping-website` and get their own spec
   there once this endpoint is released.

## Resolved open questions

1. The operator switch defaults to on. (autopilot: recommended answer)
2. No push endpoint from self-hosted to solidping.io now; users import there with "From a URL" or the paste area. (autopilot: recommended answer)
3. The gallery pages are out of scope here; they belong to `solidping-website`. (autopilot: recommended answer)
