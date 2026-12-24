---
sidebar_position: 3
title: Status Pages
---

# Public Status Pages

SolidPing includes built-in public status pages that let you share service availability with your users, customers, or team members — no authentication required.

## Overview

Status pages provide a real-time view of your monitored services. Each organization can publish multiple pages, and each page displays:

- Current status of each service (up / down / degraded)
- Uptime percentage over a configurable history window
- Per-check response-time history
- Whole check groups published as a single aggregated component, hiding your internal probe topology
- Aggregated components built from labels or from checks you pick, so one check can feed several public components
- Recent incident history
- Locale-aware date and time formatting

## A new check isn't showing up

You created a check and the status page still doesn't list it. Nothing is
broken: a section decides what it contains, and there are four ways it can
decide.

| The section's membership mode | What happens to a check created later |
|---|---|
| **Manual** (the default) | Nothing. You add each component yourself. |
| **All checks** | It appears on its own, as soon as it exists. |
| **By label** | It appears on its own, if it carries all of the rule's labels. |
| **By group** | It appears on its own, if it is a member of the rule's check group. |

Every section that already exists is **manual**, because auto-inclusion is never
applied to a page you did not ask for it on — on a public page it is a
disclosure decision, not a convenience.

Two ways to fix it:

- **Add this one check.** On the check's page, click **Publish on a status
  page** and pick the section. If the check is already published — directly,
  through its check group, or through a membership rule — the dialog says so
  instead of adding it twice.
- **Stop doing it by hand.** Open the status page, edit the section, and set
  **Membership** to *All checks*, *By label* or *By group*. From then on,
  matching checks appear by themselves. See [Dynamic sections](#dynamic-sections).

On a public page, prefer **By label** with an opt-in label such as
`public=true`: *All checks* publishes every future check the moment it is
created, including scratch checks named after internal hostnames.

## Structure

A status page is organized into **sections** and **resources**:

- **Sections** group related services (for example, "API", "Database", "Frontend"). Sections are ordered and can be reordered.
- **Resources** are the components inside a section. A resource targets **one check, one check group, or an aggregate of checks** (see [Aggregated components](#aggregated-components)) — exactly one of them. Each resource can have a public display name and an explanation that override the internal name, so you control exactly what visitors see.

### Disabled checks

A disabled check stays on the page, grayed out. Its label keeps the last known
status (for example "Outage"), and hovering it shows "Disabled, last status:
Outage". It does not count in the status of the page or of its section, and a
section with only disabled checks reads "No active checks". An impact that an
open incident declares on the component is still shown as usual. In the public
payload, the component's `check` carries `disabled: true`.

### Collapsible sections

On a long page, switch on **Collapsed by default** in a section's dialog. On the
public page the section then starts closed and its header still shows a coloured
dot and a summary such as "8/10 operational". A section that is not fully
operational (degraded, down, in maintenance or unknown) always opens by itself,
so a collapsed section can never hide an outage. Visitors can open and close
sections freely; their choice is not remembered. The API exposes it as
`settings.collapsedByDefault` on sections (the top-level `collapsedByDefault`
of v0.63.0 is gone), and the public payload carries each section's live `status`
and `statusCounts`.

### Section columns

A section with many components can list them in 2 or 3 columns instead of one:
pick **Columns** in the section's dialog. On the public page the rows sit side
by side from a tablet width up (3 columns need a desktop width), and a phone
always shows one column. A multi-column section drops the per-row response time
chart to stay compact, and the page gets wider when at least one section uses
columns. The API exposes it as `settings.columns` (1 to 3, 1 when unset) on
sections. The manifest carries `settings.columns` and
`settings.collapsedByDefault` too.

A section's contents are hand-curated by default. It can instead carry a
membership rule — "all checks", or "every check labelled `public=true`" — so
services created later appear on their own; see [Dynamic
sections](#dynamic-sections).

In the dashboard, the **+** dialog on a section lets you tick several checks and add them in one go, or press **Add all checks** to add every check not yet in the section (untick the ones to leave out). Via the API, `POST .../sections/{section}/resources/bulk` takes `checkUids` (up to 200); checks already in the section are skipped, and the whole request is applied in a single transaction.

## Group components

A single host is often probed several times over — TCP, HTTP, TLS, RDP. Publishing all four checks tells your visitors far more about your internal monitoring topology than they need to know, and it quadruples the length of your page.

Point a resource at a **check group** instead and it renders as **one** component. Nothing about the group's members reaches the public page: no member names, no member types, not even how many there are.

### Status

The component's status is rolled up from the group's **enabled** member checks:

| Members | Component reads |
|---|---|
| All up | **Up** |
| All down | **Down** |
| Some — but not all — down | **Degraded** |
| None down, at least one warning | **Warning** |
| None down or warning, at least one member stopped reporting | **No data** |
| No members, or none reporting yet | **No data** |

A single check that stopped reporting (no real result for `max(3 × period, 5 min)`)
reads **No data, last checked 13:41**, never "operational". A page whose components
all read no data shows **Status unknown**.

A member in the transient "validating" state still reads up publicly, exactly as a standalone check does — the component only turns red once a failure is confirmed. Disabled members are ignored entirely.

### Availability

Per time bucket (a day, or an hour in the 24h view), availability is the **weighted average** across members:

```
availability = sum(successful checks across members) / sum(total checks across members) × 100
```

This is the same formula a single check already uses, extended across the group — not an average of per-member percentages. So a member probed every 10 seconds carries proportionally more weight in a bucket than one probed every 5 minutes, which is what you want: the number reflects how many probes actually succeeded.

A member with **no data at all** in a bucket contributes nothing to it — it is not counted as a zero. A bucket in which no member reported renders as "no data", exactly like a silent single check.

Group components do not publish a response-time chart. Interleaving several members' latencies into one plot would be meaningless, and it would expose per-member timing — precisely what the group component exists to hide. The availability bar is the group's public performance surface.

### Maintenance

A group component shows the "Scheduled Maintenance" badge when an active maintenance window targets **the group** *or* **any of its member checks**. You can therefore schedule maintenance at whichever granularity is natural and the public page stays correct.

### Setting one up

In the dashboard, open the status page, click **+** on a section, switch the dialog to the **Group** tab and pick the group. An existing component's target can be changed later — including switching it between a check and a group — with the pencil icon on its row.

Via the API, `POST .../sections/{section}/resources` accepts `checkUid` **or** `checkGroupUid` (a UID or a slug for either). Sending both — or neither — is a `VALIDATION_ERROR` naming both fields. `PATCH` on an existing resource accepts the same pair to move it to a different target.

From the CLI:

```bash
sp status-pages resources create public core --check-group web-frontend
```

## Aggregated components

A group component ties the public page to how you organize checks: a check
belongs to one group at most, so a shared dependency (a database, a core API)
could only ever feed one public component. An **aggregated component** lifts
that limit. It renders exactly like a group component — one name, one rolled-up
status, one availability bar, no response-time chart, members never listed —
but you choose its members on the status page itself, in one of three ways:

| Source | Members |
|---|---|
| **Check group** | The group's checks (the group component above) |
| **Labels** | Every check carrying **all** the given `key=value` labels, now and in the future. Internal checks never match. |
| **Checks** | The checks you pick by hand (internal checks included). |

A check can be a member of any number of aggregated components, on any number
of pages, and can also be shown on its own on the same page — while it stays in
its single group. The status, availability and maintenance rules are the group
rules: all enabled members down reads down, some down reads degraded, disabled
members are ignored, and a maintenance window on any member (or on a member's
group) puts the component in maintenance. An aggregated component needs a
**public name**: there is no group name to fall back on.

Membership follows the labels on its own. Add the label to a check and it joins
the component; remove it, or delete the check, and it leaves — with no action on
the status page. A hand-picked check that is deleted leaves the component too;
the dashboard lists it as deleted and drops it from the list when you next save.
Above 200 matching checks, the first 200 by name are members and the dashboard
says how many were left out.

Incidents on the members are auto-published like a group's: one public entry
per outage of the component on each page, named by its public name, joined by
the other members that fail while it is open, and closed when the last of them
recovers. A check in several aggregated components of one page (or shown on its
own there too) still gets one entry on that page, with a level on each
component. A check leaving the component while an entry is open does not touch
the entry.

In the dashboard, click **+** on a section, switch to the **Aggregated** tab and
pick the source. The row then shows how many checks the component rolls up, and
warns when the rule matches nothing.

Via the API, `POST .../sections/{section}/resources` takes a `selector` instead
of `checkUid` or `checkGroupUid`, with a `publicName`:

```json
{ "selector": { "labels": { "tier": "core" } }, "publicName": "Core API" }
{ "selector": { "checkUids": ["api-health", "db-primary"] }, "publicName": "Checkout" }
```

`checkUids` accepts UIDs or slugs and stores UIDs. The selector and the member
count are only on authenticated responses: the public page never shows the
rule, the members or how many there are.

## Dynamic sections

By default a section is **hand-curated**: you add each component yourself, and
that is exactly what happens for every section that already exists. The problem
with a hand-curated page is silent: a new service ships, its check is created,
the check goes down — and the page (or the office wallboard reading it) stays
**green**, because nobody remembered to attach it. A board that lies green is
worse than no board.

A section can instead carry a **membership rule**, and SolidPing keeps its
components in sync for you. Three rules are available:

| Rule | Meaning |
|---|---|
| **All checks** | Every check in the organization, now and in the future |
| **By label** | Every check carrying **all** of the given `key=value` labels |
| **By group** | Every check in one [check group](./check-groups.md), now and in the future |

Label matching is AND, and values are exact — a check labelled `env=staging`
does not match `env=prod`. There is no wildcard.

Internal checks are never matched by any rule.

If a **By group** rule's group is deleted, the rule matches nothing: the
components it owned are removed and the dashboard shows an amber warning on the
section, so an empty section never looks like a deliberate choice. The rule
itself is kept — pick another group or another mode to fill the section again.

### Recommended: label opt-in

Prefer **By label** with a label you control, such as `public=true`
(see [Labels](./labels.md)):

```bash
curl -X PATCH http://localhost:4000/api/v1/orgs/default/checks/payments-api \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"labels": {"public": "true"}}'
```

You can also set it in the check form's **Labels** field, or in a
[config-as-code](./config-as-code.md) document.

This inverts the risk. With **All checks**, every check you create is published
unless you remember to stop it. With a label, a check is private until someone
deliberately adds the label — the publish decision lives on the check, next to
the person who knows whether the service is safe to name.

### On a public page, read this twice

A membership rule on a **public** page means every current **and future**
matching check appears on the public internet, including checks created later.
A scratch check named `pg-primary-eu-west-1.internal` becomes visible the moment
you create it. The dashboard shows a warning whenever you enable a rule on a
public page, with stronger wording for **All checks** — it is there because this
is genuinely easy to get wrong.

Private and password-protected pages carry no such risk, and no warning.

### How it behaves

- **Manual placement wins.** A check you added by hand anywhere on the page is
  never duplicated by a rule. Adding one by hand for a check the rule already
  placed in that section takes the component over, keeping your public name.
  Remove the manual component and the rule adopts the check again on its next
  pass.
- **Automatic components are owned by the rule.** They carry an `auto` badge and
  cannot be deleted, reordered or repositioned individually — the dashboard
  hides those controls and the API answers `409 CONFLICT`, because such an edit
  would be undone on the next pass and a change that reports success then
  silently reverts is worse than a refusal. Change the rule instead. Their
  public name and explanation *are* still editable. They are otherwise ordinary
  components: same status, same uptime history, same behaviour on the public
  page.
- **Order is stable.** Manual components keep their positions and come first;
  automatic ones follow in alphabetical order. Two page loads never shuffle.
- **Removal is immediate.** Remove the label, or delete the check, and the
  component goes away.
- **Sections mix freely.** One page can hold a hand-curated "Core" section and a
  dynamic "Everything else" section.
- **Check groups are untouched.** A rule only ever adds individual checks; a
  group component stays exactly as you configured it.
- **Large rules are capped** at 200 automatic components per section. Above that
  the section shows a stable alphabetical prefix and the dashboard tells you how
  many are hidden — narrow the rule with labels to see the rest.

Two things keep the page honest: a rule is re-applied immediately after any
check is created, updated or deleted, and re-applied again when the page is
viewed, so a component can never quietly go missing.

### Publishing "a whole group": two mechanisms, not one

"Show everything in that group" has two answers in SolidPing, and they are not
interchangeable — they differ in what a visitor sees. A membership rule only
ever adds **individual checks**; it never adopts a group.

| | **Group component** | **Group rule** |
|---|---|---|
| What you configure | A resource targeting a check **group** | A section whose membership is **By group** (or **By label**) |
| What the page shows | **One** component for the whole group | **One component per member check** |
| Member names, types, count | Never published | Published, one row each |
| Status | Rolled up: degraded when some members are down | Each check's own status, side by side |
| Availability | Weighted average across members | Per check |
| Response-time chart | None | One per check |
| A new check joins | Appears inside the roll-up as soon as it joins the group | Appears as a new row as soon as it joins the group (or carries the labels) |
| Removing one | Move the check out of the group | Move the check out of the group (or remove the label) |
| The group is deleted | The component renders with no live info | The section empties and the dashboard warns you |

Pick the **group component** when the group is an implementation detail — four
probes against one host, say — and the public page should show one service.
Pick the **group rule** when each member check is a service your visitors
recognize by name and want to see the status of individually — including
checks added to the group next month, with no label to remember to set.

They compose — a page can carry a hand-curated section of group components and a
dynamic section of labelled checks — but they do not know about each other. A
rule deduplicates against **individual** check components anywhere on the page,
and against other rules; it does **not** look inside a group component. So a
check that is both a member of a published group and matched by a label rule is
published twice: once folded into the group's roll-up, once as its own row. If
that is not what you want, drop the label on the member checks you publish
through the group.

### Via the API

`selector` is a field on a section:

```bash
# Every check labelled public=true
curl -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Services","slug":"services","selector":{"labels":{"public":"true"}}}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections'

# Every check in the organization
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"selector":{"all":true}}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections/services'

# Every check in one check group (the group's UID; its slug is accepted too
# and canonicalised to the UID on save)
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"selector":{"checkGroupUid":"b6c1…"}}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections/services'

# Back to hand-curated (removes the components the rule owned)
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"selector":null}' \
  'https://solidping.io/api/v1/orgs/acme/status-pages/public/sections/services'
```

Omitting `selector` on a `PATCH` leaves the rule alone; sending `null` clears it.
Unknown keys are rejected, and so are `{}`, an empty `labels` object, and setting
more than one of `all`, `labels` and `checkGroupUid` — a rule that quietly
matches nothing forever is the failure this feature exists to remove, so a typo
is a `VALIDATION_ERROR` rather than an empty section. A `checkGroupUid` that
does not exist in the page's organization (unknown, deleted, or belonging to
another organization) is rejected the same way.

Automatic components are marked `managedBySelector: true` in the API response.

## Configuration

Status pages are managed per organization from the dashboard (**Settings → Status Pages**) or via the API. Key options per page:

| Option | Description |
|--------|-------------|
| Name / Slug | Page identity and public URL path |
| Description | Optional intro text |
| Enabled | Toggle public visibility |
| Default | Mark one page as the org's default |
| Show Availability | Display overall and per-day uptime percentages |
| Show Response Time | Display per-check response-time history |
| Show Recent Updates | Display the Recent updates timeline (and its Show older updates control) on the public page |
| Show Past Incidents | Let visitors expand the past-incident history on the public page |
| History Days | Size of the lookback window (default 90 days) |
| Exclude planned maintenance | Leave probes run during an active maintenance window out of the bars and the uptime percentages (on by default, see below) |
| Default language | Language of the public page for a visitor who has not picked one (see [below](#default-language-and-the-visitors-language)) |
| Visibility | `Public`, `Private` (signed-in members only) or `Password protected` (see below) |
| Logo / Favicon | Your own brand assets, replacing the SolidPing mark (see below) |
| Hide "Powered by SolidPing" | White-label the footer, when your plan includes it (see below) |
| Custom CSS | Your own stylesheet, applied to the public page (see below) |
| Auto-publish incidents | Turn monitoring incidents into public incidents automatically (see below) |
| Publication delay | Debounce before an incident goes public (default 60 s) |
| When the incident resolves | `always` / `if_untouched` / `never` |

### Default language and the visitor's language

**Default language** is in the status page form, under Display Options. It offers
**From browser** (the default, no language set) and the languages the public page
ships. The dashboard control and the remembered visitor pick come with
SolidPing 0.78.

The public page uses the first of these that applies:

1. `?lang=` in the address, for example `?lang=fr`. It applies to that load and
   does not change what the visitor picked before.
2. The language the visitor picked in the page's language menu. It is
   remembered in their browser, for this page only.
3. The page's default language.
4. The browser's language.
5. English.

The setting is more than a display default: the messages the server writes
itself (automatic incident text, subscriber emails) use it too, and are in
English with **From browser**. The server-rendered view shown without
JavaScript also uses the page's language, or English, and never varies per
visitor.

### Planned maintenance and availability

By default, planned maintenance does not count as downtime on a status page. Probes recorded while an active [maintenance window](./maintenance-windows.md) covered the check are left out of every availability bar and every uptime percentage, including the page-level one. A bar whose failures all happened during maintenance, or that was measured only during maintenance, is drawn in the maintenance color (blue) and its tooltip says "Scheduled Maintenance", so the planned work stays visible. A real outage outside the window keeps its amber or red.

This works for past windows too: every result recorded during a window is tagged when it is written, so a page reads the right numbers as soon as it is upgraded. To count maintenance like any other probe, turn off **Exclude planned maintenance** in the page's display options, or send `settings.availability.excludeMaintenance: false` through the API.

This page setting is independent of the organization's **Exclude planned maintenance** setting, which drives the dashboard, badges and the uptime report email (see [Maintenance windows](./maintenance-windows.md#dashboard-availability)). SLOs have their own `excludeMaintenance` option.

### Region names on the chart

When a check runs from several regions, the chart's tooltip and legend label each region with its name and emoji (for example "Europe West"), not its slug. A region without a name falls back to its slug. A private location is renamed from its edit page in the dashboard (Organization > Private locations).

### What a response-time point is

Every point on a component's response-time chart is a **p95 over a period**, not
a single probe, and the period depends on how old the point is:

| Where on the chart | One point covers | Computed from |
|---|---|---|
| The recent end (the last ~26 h) | 15 minutes on a 24 h page, 1 hour on any longer one | every probe in that bin |
| The middle | 1 hour | the hourly rollup |
| The old end | 1 day | the daily rollup |

So the whole chart is the same kind of number end to end, and the tooltip's probe
count ("58/60") tells you how many probes the point was computed from. The newest
point is the bin that is still open, and it moves as probes land.

Before SolidPing 0.30 the recent end worked differently: it plotted individual
probes, thinned out to fit the chart, so a point could be one arbitrary probe
standing in for ninety minutes of monitoring. Those charts were noisier, and
their spikes were not necessarily representative of anything.

## Branding

A status page can wear your brand rather than ours.

### Logo and favicon

Upload them from **Status page → Edit → Branding**:

- **Logo** — PNG, JPEG, WebP, GIF or SVG, up to 1 MB. When set, it *replaces*
  the SolidPing mark in the page header rather than sitting next to it.
- **Favicon** — ICO, PNG, WebP, GIF or SVG, up to 256 KB. It applies on your
  custom domain too, not just on the SolidPing-hosted URL.

Both are served from a stable public URL you can paste anywhere. That URL stops
working the moment the asset is **replaced**, **removed**, or the page is
**deleted**.

:::caution Disabling a page does not hide its logo

Turning a page off — or setting it to **private** or **password** — takes the
*page* offline, but the logo and favicon URLs keep resolving. They are stable,
unguessable links to an image, not to anything about your monitoring, and on a
password-protected page the logo is what visitors see above the prompt anyway.

To take an uploaded image offline, **clear it** (or replace it). Disabling the
page is not enough.

:::

The `sp-logo` CSS hook still applies to an uploaded logo, so existing custom CSS
keeps working.

### Organization name and logo

The header also shows your organization's name next to the logo, on the page
and on its [TV view](#tv-mode). When the page has no logo of its own, the
organization's logo (set in the organization profile) is shown instead of the
SolidPing mark; a page logo always wins. Only a logo uploaded to SolidPing is
shown: an organization logo given as an external URL is skipped, because status
pages only load images from their own origin. White label does not hide the
organization's name or logo.

### White label

Turning on **Hide "Powered by SolidPing"** removes the footer link from the
public page. It takes effect when your plan includes white labelling — on a
self-hosted instance that is always, and on SolidPing Cloud it comes with a paid
plan. The setting is stored either way, so upgrading applies it immediately with
nothing to re-tick. The version line stays: it is information about the
instance, not an advertisement, and support answers depend on it.

## Private and password-protected pages

Visibility has three settings:

| Setting | What visitors see |
|---|---|
| **Public** | Anyone with the link sees the page. |
| **Private** | Only signed-in members of your organization see the page. To everyone else its public URLs answer exactly as if the page did not exist. |
| **Password protected** | The page asks for a password, then shows normally. |

**Private** is the one to use for an internal page. A member of the
organization who is signed in to the dashboard opens it with **View** and sees it
like any visitor, with a "Private" notice at the top. Anyone else, including a
member of another organization, gets "Status Page Not Found". A private page is
never served to members on a custom domain: the dashboard session lives on the
SolidPing host only, so use the SolidPing URL for an internal page. Signed-in
members also skip the password of a password-protected page of their own
organization.

**Password protected** is the one to use for a status page you share with
customers but not with the internet. Set a password (at least 6 characters) and
send it to the people who should see the page.

A visitor who opens the page gets a single password field. Once they enter it,
their browser holds an unlock for 12 hours — on that hostname only, so an unlock
obtained on your custom domain never travels anywhere else. Everything the page
exposes is gated behind it: the page itself, the incident history, the Atom feed,
the summary endpoint, the badge, and the subscribe form.

Two things worth knowing:

- **Changing the password signs everyone out immediately.** There is no separate
  revocation step; the previous password's unlocks simply stop working.
- **People already subscribed keep receiving notifications.** Locking a page down
  gates who can *look* at it, never who has already opted into updates.

Wrong-password attempts are rate-limited, so the password does not have to be
long enough to survive a brute-force script on its own.

## TV mode

Any status page can be put on an office television by adding `/tv` to its URL:
a single non-scrolling view with big type, one dominant state signal, a live
uptime number and ticking incident durations. Nothing to configure — it reuses
this page's curation, branding and thresholds.

A non-public page needs a **kiosk token** so an unattended screen can render it
(the 12-hour password unlock cannot survive a night; a private page 404s). See
[TV Mode](status-page-tv-mode.md).

Combine it with a [dynamic section](#dynamic-sections) for a wallboard nobody
has to maintain: a **private** page, a section set to **All checks**, and a
kiosk token on the television. Every check the team creates is on the screen
from the moment it exists, and because the page is private there is nothing to
disclose — which is what makes **All checks** the right rule here and the wrong
one on a public page.

## Without JavaScript

A visitor with JavaScript turned off gets a plain snapshot of a public page
instead of a blank screen: the overall status, every component with its current
status, its uptime percentage and its uptime bar, active incidents and
maintenance, and the feed link. It reloads every minute. Response-time charts
and the incident history need JavaScript.

Password-protected and private pages show nothing without JavaScript.

## Caching

A **public** page is served with `Cache-Control: public, max-age=60` (the Atom
feed gets 300 s), so browsers, CDNs and corporate proxies can absorb the traffic
spike that arrives exactly when your infrastructure is already having a bad day.
A status change still surfaces within a minute.

A **private** or **password-protected** page is served with `Cache-Control:
private, no-store` instead, on every one of its public URLs — the page, the
summary, the badge, the incident history, the feed — so no shared cache
anywhere retains its body.
That stays true after a visitor unlocks it: the unlock belongs to that visitor,
not to the proxy in front of them. The "not found" answers are `no-store` too,
so a cache cannot be probed for which pages exist.

## Incidents

A status page shows two different things, and it is worth keeping them apart:

- the **component grid** — a dot per check or group, flipping green/amber/red
  on its own;
- **incidents** — the narrative. A title, a state, and an append-only list of
  updates explaining what is going on.

### Page, publication, update

Three things in this family have similar names and mean different things. The
whole section below reads more easily once they are apart:

| Term | What it is | Where you edit it |
|---|---|---|
| **Status page** | the public site itself — its components, branding, domain and settings | **Status pages** |
| **Incident publication** | one public incident on that page: a customer-readable title, a public state, and the thread of updates under it | **Status pages → the page → the incident** |
| **Status update** | one post on the timeline | **Updates & notices**, or from inside a publication |

**A publication is not the incident.** The operational incident is the internal
record: it carries acknowledgement and snooze metadata, an auto-generated
internal title and raw probe diagnostics, none of which may ever reach a
customer. The publication is the overlay that says "this incident is visible on
this status page, under this customer-readable title, in this state". A
publication can also exist with no incident behind it at all — that is what you
get when you write one by hand.

**An update is one post.** It always belongs to a status page. When it is
threaded under a publication it is one entry in that incident's timeline, and
the list on **Updates & notices** links back to the publication it belongs to.
An update can equally stand alone: a `maintenance` notice or an `info`
announcement has no incident behind it and links nowhere. Updates written by
the auto-publish pipeline have no author; ones you write do.

**The public state vocabulary is deliberately its own.** A publication walks
`investigating → identified → monitoring → resolved`, which is the vocabulary
customers already read on the timeline. The internal incident is simply active
or resolved. The two are kept separate on purpose: moving a publication to
`monitoring` is a statement to your customers, not a change to the operational
record, and a resolved incident whose publication is still `investigating` is a
real (and visible) state you can be in.

Before this feature, only the grid was automatic: a check going down turned a
dot red and said nothing else. If nobody was awake to write an update, visitors
saw a red dot with no explanation. Incidents fix that.

### Automatic publication

When `Auto-publish incidents` is on, an incident that opens on a check
displayed by the page becomes a public incident, with a templated title built
from the component's **public name** and a first "investigating" update.

Four things stop a publication:

| Situation | Behaviour |
|---|---|
| The incident resolves inside the publication delay | Nothing is ever published — a short blip stays private |
| The incident is rolled up under a parent | The parent (or group) incident publishes; members never do |
| The check is inside a maintenance window | Planned work is not an incident |
| The page — or that one component — has auto-publish off | Nothing is published |

The per-component override is three-state: leaving it unset means "inherit the
page", which is not the same as switching it off. So you can turn a page on
without silently opting in a component you deliberately excluded — and vice
versa.

:::info Existing pages are not opted in
Pages that existed before this feature shipped keep `auto-publish` **off**.
Nobody's internal blips become public because they upgraded. Pages created
since default to **on**.
:::

### What customers see — and what they never see

Public incident copy is built from exactly one incident-derived value: the
**public display name** of the affected component (falling back to the check
name, which is the same fallback the component list already uses).

Probe output, error strings, response bodies and internal hostnames are
**never** written into a public field. This is a structural guarantee, not a
convention — the publication table has no column any of it could land in, and
the templates interpolate only that one name.

### Resolving

When the underlying incident recovers, what happens depends on the page's
`When the incident resolves` setting and on whether a human has touched the
public incident:

| Setting | Nobody edited it | Somebody edited it |
|---|---|---|
| `if_untouched` (default) | Resolved automatically, with a "resolved" update | A "component has recovered" note is posted; **you** close it |
| `always` | Resolved automatically | Resolved automatically |
| `never` | Nothing posted, nothing resolved | Nothing posted, nothing resolved |

The default exists because the moment you edit a public incident, its narrative
is yours. Auto-resolving under you would overwrite a deliberate editorial
decision with a machine's opinion.

**Deleting a check** is different: a deleted check never recovers, so its public
incidents are resolved whatever the setting says and whether or not somebody
edited them, with a "the monitored resource was removed" update. A grouped
incident still stays open while another member it covers is down. Public
incidents of checks deleted before this rule existed are closed the same way
when SolidPing starts, and by a periodic cleanup.

If the check relapses shortly after recovering, the **same** incident is
reopened rather than a second one being created — a flapping service reads as
one incident with a history, not five.

### Writing them by hand

You do not need an underlying monitoring incident at all. From
**Status Pages → (page) → Incidents** you can publish a hand-written incident
with its own title, severity badge (`minor` / `major` / `critical`) and
updates. You can also publish an existing incident onto a page from the
incident's own detail view, and take it down again later.

Updates are **append-only**: there is no edit and no delete. A posted update is
a promise, not a draft — correcting one means posting the correction.

### Component impact

A public incident says **which components** it affects and **how badly**, one
level per component:

| Level | Reads | Color |
|---|---|---|
| `operational` | Not affected (removes the component from the incident) | green |
| `degraded_performance` | Degraded performance | amber |
| `partial_outage` | Partial outage | orange |
| `major_outage` | Major outage | red |

**While the incident is open, the declared level wins over the live check
status** on the component list, the overall banner ("Partial system outage"
when the worst level is a partial outage), the TV board and the summary
counts. A component reads "Degraded performance" because you said so, even if
its check is green; once the incident is resolved, the live status is back.
Two open incidents on one component: the worse level wins.

**Uptime is never affected.** Availability bars and percentages still come from
the checks' results only; a declared level changes what the component *reads*,
not its history. The severity badge (`minor` / `major` / `critical`) is
unchanged too: it describes the incident, the levels describe the components.

Each level is part of the timeline: an update that changes levels shows
"API: Major outage → Partial outage" under its text, on the page, in subscriber
mails and in webhooks. An update can change levels without any text. Resolving
the incident closes every level in the same step, and the resolving update
records those changes; setting the state to `resolved` directly (without an
update) posts a `resolved` update carrying them when levels were still open.

**Automation.** An auto-published incident declares levels on the components
covering the check: `major_outage` for a check that is down,
`degraded_performance` for a degraded one, and for a group or aggregated
component `partial_outage` while some members are down, `major_outage` once all
of them are. A member recovering lowers the component's level, a recovery
closes it. The
automation **never overrides a level a person set**: once you pick a level for
a component, the automation leaves that component alone until the incident is
resolved. Every caller counts as a person here: a level written through MCP,
whose API token has no user behind it, is stamped `api_token` (`setByKind`) and
is just as safe from the automation as one a user picked.

In the dashboard, **Status Pages → (page) → Declare incident** opens a
hand-written incident with its components; an incident's page lists the
affected components (declared level, live status, who set it) and the update
form takes level changes, with a preview of the line it will add.

Through the API, create, `PATCH` and append-update requests take `components`,
the levels to change (others are left as they are):

```json
{
  "kind": "identified",
  "bodyMarkdown": "The database failover is complete.",
  "components": [
    { "resourceUid": "<page resource uid>", "impact": "partial_outage" }
  ]
}
```

`impact: "operational"` removes a component. A resource that is not on the
page, or an unknown level, answers `VALIDATION_ERROR`. Publications return
`components` (the open levels, with `since` and, for operators, `setBy`), and
each update returns `componentChanges` (`name`, `from`, `to`). The public
payload carries the same `components` and `componentChanges`, and each
component of the page gets an `impact` field while an incident declares one;
the page's overall status can now be `partial`. The MCP tool
`manage_status_page_incident` takes the same `components` argument.

### Writing an update in several languages

A status page is written in one language (its **Default language** setting,
English with **From browser**): the title and body you type are that language. Text the server
writes itself (an auto-published incident, its updates) is already translated
for every visitor. Text you write by hand is not, so a visitor reading the page
in French would get your English.

To fix that, a status update and a publication title take **Other languages**:
the full title and, for an update, the full markdown body, once per language
(`en`, `fr`, `de`, `es`, `zh`, `ru`, `pl`, `ja`, `ko`, `it`, `uk`, `pt-BR`, `pt-PT`). In the dashboard, open the update or the publication
and use the **Other languages** block, with one collapsible group per
language; a group left empty means no translation. There is no group for the
page's own language: that is the title and body above.

A visitor sees, in this order:

1. the translation for their language, if there is one;
2. otherwise, for text the server generated, the generated sentence in their
   language;
3. otherwise the text you typed.

An entry is complete or absent: a translation needs a title, and an update
translation needs a body too. Editing the text you typed does not touch the
translations, so update them yourself when you change the original. Mails,
webhooks and feeds cannot choose a language and keep the text you typed.

Through the API, `POST` and `PATCH` of status updates and publications accept a
`translations` object, keyed by language code:

```json
{
  "title": "Payments are failing",
  "bodyMarkdown": "We are investigating.",
  "translations": {
    "fr": { "title": "Les paiements échouent", "body": "Nous enquêtons." }
  }
}
```

A publication's entries only have a `title`. In a `PATCH`, `translations`
replaces the whole map, `{}` or `null` clears it, and leaving the field out
keeps it. An unknown language code, the page's own language, an empty title or
an oversized text answer `VALIDATION_ERROR`.

### API

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/orgs/{org}/status-pages/{page}/incidents` | List publications |
| `POST /api/v1/orgs/{org}/status-pages/{page}/incidents` | Publish a hand-written incident |
| `GET`/`PATCH` `…/incidents/{uid}` | Read / edit title, severity, state |
| `POST …/incidents/{uid}/updates` | Append an update |
| `GET`/`POST` `/api/v1/orgs/{org}/incidents/{uid}/publications` | List / publish from the incident side |
| `DELETE …/publications/{uid}` | Unpublish |
| `GET /api/v1/status-pages/{org}/{slug}/incidents` | **Public** incident history (`?active=true` for open ones) |

The public page payload also gains an `activeIncidents[]` array, so a single
request renders the banner, the components and the incidents together.

### Maintenance

A public page announces the maintenance windows **published on it**. Nothing is
guessed from the window's checks: some maintenance is internal, so a window only
appears on the pages an operator picked (see
[Maintenance windows](maintenance-windows.md#publishing-on-status-pages)).

The page shows up to three blocks below the active incidents, each one hidden
when it is empty:

- **Ongoing maintenance**: occurrences in progress now, with their end time. Always shown.
- **Upcoming maintenance**: each window's next occurrence starting within the next
  `maintenanceUpcomingDays` days (default 7).
- **Past maintenance**: each window's last occurrence that ended within the last
  `maintenancePastDays` days (default 7), most recent first.

A recurring window appears at most once per block: its next occurrence in
"upcoming", its last one in "past". Each block holds up to 10 entries. Entries
show the title, the time range in the visitor's timezone, the window's
description as plain text and the page's own names of the affected resources
(which may be empty when the page shows none of the window's checks).

Both horizons are page settings between 0 and 90 days, in the status page edit
form or through the API (`maintenanceUpcomingDays`, `maintenancePastDays`); `0`
hides the block. The per-check "Under maintenance" badge is unchanged. The
payload carries the blocks as `maintenance: { ongoing, upcoming, past }`;
`upcomingMaintenance[]` (ongoing + upcoming) is still emitted for one minor
version and is deprecated. The TV board keeps showing live state only.

### Webhooks

Publication lifecycle fires its own events on your `webhook` connections,
separate from the internal incident events:

| Event | When |
|---|---|
| `statuspage.incident.published` | An incident became visible on a page |
| `statuspage.incident.updated` | Title, severity, state or narrative changed |
| `statuspage.incident.resolved` | The public incident was closed or unpublished |

Their payload carries the incident's open `components` levels and, for an
update, its `componentChanges`.

`incident.created` / `incident.resolved` are unchanged and still describe the
internal incident. The two are deliberately distinct: they happen at different
times (the publication delay sits between them), and most incidents never
produce a public one at all.

### Subscriber storm cap

Each public incident may trigger at most **4 subscriber email waves per hour**
(org parameter `status_page.publication_notify_cap`). Beyond that, updates are
still posted to the page and the feed — only the mail stops. A flapping group
incident must not fill anyone's inbox.

## Themes

A theme re-brands the public status page from the dashboard, with **no CSS to
write**. It is a free feature, like [Custom CSS](#custom-css), and works on the
default `/s/{org}/{slug}` URL and on a [custom domain](./custom-domains.md).

### Editing it

Open the page in the dashboard, choose **Appearance**, and use the **Theme**
card above the CSS editor:

- Pick a **preset** (Default, Ocean, Forest, Sunset, Graphite, High contrast).
  Picking one copies its colors into the form; no preset name is stored, so a
  saved page never changes behind your back.
- Switch between the **Light** and **Dark** tabs and set one color per token.
  Each field has a color picker and a `#rrggbb` text box; the clear button
  removes the override and the built-in color applies again.
- Drag the **corner radius** slider (0 to 24 px).
- **Save theme** publishes it, **Reset theme** removes it. Both are independent
  from the CSS **Save** button.

The live preview on the right follows the draft as you edit (the Dark tab shows
the dark variant) without touching your own light/dark preference. Nothing is
published until you save.

### Copy, export and import

Since v0.77. The buttons under the presets move a theme to another status page,
another organization or another SolidPing instance:

- **Copy theme** puts the theme in the editor on the clipboard as JSON, and
  **Export** downloads the same JSON as a file. Both include unsaved edits.
- **Import** takes that JSON, pasted or from a file. It lists every invalid
  field, and fills the editor once the theme is valid. **Save theme** then
  publishes it.

The JSON is the `settings.theme` object described in [API and CLI](#api-and-cli),
so an exported file also works with `--theme-file`.

### Tokens

Every color is a `#rrggbb` hex value, set separately for `light` and `dark`.

| Token | What it controls |
|-------|------------------|
| `brand` | Logo tint and outbound links |
| `primary` | Buttons, links, maintenance state, response-time chart |
| `background` | Page background |
| `foreground` | Default text color |
| `card` | Section card background |
| `cardForeground` | Text inside section cards |
| `border` | Hairlines, separators and card outlines |
| `statusOk` | "Operational" color |
| `statusWarning` | "Degraded" color |
| `statusPartial` | "Partial outage" color (a declared component impact) |
| `statusError` | "Down" color |

`radius` is a number of pixels between 0 and 24.

Text drawn on top of `brand` and `primary` (button labels, badges) is picked
automatically, black or white, whichever reads better. The tinted text of the
status badges is derived from the status color by mixing it with the page text
color.

### Light and dark fallback rules

- A token you leave empty keeps the **built-in** color of that mode.
- In dark mode, the **accent** tokens (`brand`, `primary`, `statusOk`,
  `statusWarning`, `statusError`) left empty reuse the **light** value, so one
  brand color is enough to brand both modes.
- The neutral tokens (`background`, `foreground`, `card`, `cardForeground`,
  `border`) never carry over: a light background on a dark page would be
  unreadable, so dark falls back to the built-in dark color instead.
- Check the contrast yourself when you pick colors: text should keep at least a
  4.5:1 ratio against its background (WCAG AA). The presets all do.

### Cascade

The page is styled in this order, each layer overriding the previous one:

1. the **built-in** SolidPing styles;
2. the **theme** (`settings.theme`);
3. your [Custom CSS](#custom-css).

So a custom stylesheet that sets `--background` still wins over the theme's
`background`, and you can mix both.

### API and CLI

The theme is the `settings.theme` field of the status page. It is replaced as a
whole on update; `null` removes it:

```json
{
  "settings": {
    "theme": {
      "radius": 12,
      "light": { "brand": "#0077b6", "primary": "#0369a1", "background": "#eef6fb" },
      "dark": { "background": "#08202e", "foreground": "#e6f3fa" }
    }
  }
}
```

```bash
sp status-pages update <uid> --theme-file theme.json   # "-" reads stdin
sp status-pages update <uid> --reset-theme
```

An invalid color or a radius outside 0 to 24 is rejected with a `422` naming the
offending field (for instance `settings.theme.light.brand`).

## Custom CSS

Every status page can carry its own stylesheet, so the page matches your brand
instead of SolidPing's. It is a **free** feature — no plan gating — and works
on the default `/s/{org}/{slug}` URL and on a
[custom domain](./custom-domains.md) alike.

### Editing it

Open the page in the dashboard and choose **Appearance** (also reachable from
the edit screen). The editor is a plain CSS text box beside a **live preview**:
the preview is the real status page in an iframe, restyled as you type, so what
you see is exactly what visitors get. Nothing is published until you press
**Save**; emptying the box and saving removes the stylesheet again.

If the page has no CSS yet, **Insert starter template** drops in a commented
template listing every supported variable.

### CSS variables

The public page paints everything from CSS custom properties, so overriding a
handful of them re-themes the whole page without touching a single selector:

| Variable | What it controls |
|----------|------------------|
| `--brand` | Brand color: logo tint and outbound links |
| `--brand-foreground` | Text/icon color drawn on top of `--brand` |
| `--background` | Page background |
| `--foreground` | Default text color |
| `--card` | Section card background |
| `--card-foreground` | Text inside section cards |
| `--border` | Hairlines, separators and card outlines |
| `--muted` / `--muted-foreground` | Secondary surfaces and secondary text |
| `--primary` | Buttons, links, maintenance state (also tints the button shadow and the response-time chart) |
| `--primary-foreground` | Text drawn on a solid `--primary` fill (badges) |
| `--primary-gradient` | Button fill; set it to your color (a flat `linear-gradient(<c>, <c>)` works) to drop the gradient |
| `--gradient-foreground` | Button label, drawn on `--primary-gradient` |
| `--status-ok` | "Operational" green: dots, badges, uptime bars |
| `--status-warning` | "Degraded" amber |
| `--status-partial` | "Partial outage" orange (declared component impact) |
| `--status-error` | "Down" red |
| `--radius` | Corner radius used across the page |

Colors accept any CSS color syntax (`#rrggbb`, `rgb()`, `oklch()`, …).

The subscribe and unlock buttons paint `--primary-gradient` on top of
`--primary`. If your stylesheet already sets `--primary`, set
`--primary-gradient` too, or the buttons keep SolidPing's blue gradient:

```css
:root {
  --primary: #ff5500;
  --primary-gradient: linear-gradient(#ff5500, #ff5500);
}
```

Rules placed inside a `.dark { … }` block apply when the page is in dark mode;
rules in `:root { … }` apply to light mode. A visitor lands in dark mode
either because they explicitly picked it with the sun/moon toggle in the page
header (their choice is remembered on that browser) or, absent a stored
choice, because their OS/browser requests it. Either way SolidPing adds a
`dark` class to `<html>` before the page paints, so `.dark { … }` overrides
apply consistently regardless of which of the two triggered it. You are not
limited to variables — any CSS you write is applied to the live page.

### Element hooks

Variables re-theme the page; the `sp-*` classes let you retarget individual
elements — replace the logo, hide the version, white-label the footer. They are
a **stable, supported API**: unlike the utility classes you may see in the
generated markup, these will not change under you.

| Class | Element |
|-------|---------|
| `sp-logo` | Header logo wrapper (the `<img>` sits inside it) |
| `sp-page-name` | Status page name shown next to the logo |
| `sp-page-title` | Page heading (`<h1>`) at the top of the body |
| `sp-page-description` | Page description under the heading |
| `sp-status-banner` | Overall-status banner strip below the heading |
| `sp-footer` | Footer container |
| `sp-powered-by` | "Powered by SolidPing" outbound link |
| `sp-version` | Version line (`v1.2.3`) |

The page also carries a `dark` class on its `<html>` ancestor whenever the
visitor is in dark mode (see [CSS variables](#css-variables) above) — you can
target it directly, e.g. `.dark .sp-logo img { content: url(data:…); }` for a
logo variant with better contrast on dark backgrounds. Most custom CSS never
needs this: an override written against the `--*` variables (`--brand`,
`--card`, `--status-ok`, …) already applies correctly in both modes, since the
tokens themselves swap value inside `.dark`. Reach for `.dark <selector>` only
when an override needs to differ structurally between modes — not just in
color — such as swapping an image asset.

#### Replacing the logo

The simplest way is to upload the logo under [Branding](#logo-and-favicon).
To swap it from CSS instead, the image has to be one the page's
[security policy](/configuration/security-headers#status-pages) allows: served
from the status page's own origin, or inlined as a `data:` URI. External hosts
are blocked. The logo is a plain `<img>` inside `.sp-logo`, and its size comes
from CSS (not from an inline style), so both of these work:

```css
/* Simplest: swap the image the <img> paints (Chrome, Edge, Safari). */
.sp-logo img {
  content: url("data:image/svg+xml;base64,PHN2Zy8+");
}
```

```css
/* Widest browser support: hide the <img>, paint the wrapper instead. */
.sp-logo img {
  display: none;
}

.sp-logo {
  background: url("data:image/svg+xml;base64,PHN2Zy8+") center / contain no-repeat;
  width: 120px;
  height: 32px;
}
```

A non-square logo also just needs its own box:

```css
.sp-logo img {
  content: url("data:image/svg+xml;base64,PHN2Zy8+");
  width: 140px;
  height: 32px;
}
```

#### Hiding the version and the credit

```css
.sp-version {
  display: none;
}

/* Fully white-label footer */
.sp-powered-by {
  display: none;
}
```

### Example

```css
/* Light mode: warm brand, near-white page */
:root {
  --brand: #ff5500;
  --brand-foreground: #ffffff;
  --background: #fdfaf7;
  --card: #ffffff;
  --border: #ece4dc;
}

/* Dark mode: deep neutral background */
.dark {
  --background: #12100e;
  --foreground: #f2ede8;
  --card: #1c1917;
  --border: #2e2a26;
}
```

### Limits

- **Maximum size: 64 KB.** A larger stylesheet is rejected with a
  `VALIDATION_ERROR`.
- **`@import` is not allowed**, anywhere in the stylesheet and in any casing.
  It would let the page pull in further third-party stylesheets that were never
  reviewed; inline the rules you need instead.
- **External `url()` is blocked.** The status page is served with a
  `Content-Security-Policy` that only lets images and fonts load from the
  page's own origin or from `data:` URIs, so a stylesheet cannot send
  visitors' data to another server. Upload the logo under Branding, or inline
  small assets as `data:` URIs. A self-hosted operator can allow specific hosts
  with [`SP_HEADERS_CSP_EXTRA_SOURCES`](/configuration/security-headers#widening-the-policy).

The stylesheet is stored verbatim and rendered as a text node inside a
`<style>` element, so it cannot inject markup or scripts into the page.

## Subscribers

A status page can notify people and systems on three channels: **email**,
**webhook** and **Slack**.

### Email — self-serve

Visitors subscribe themselves from the page:

- **Double opt-in** — a confirmation link is emailed before any updates are sent.
- Subscribers can unsubscribe at any time via a link in every message.
- The subscriber list is admin-only; addresses are redacted in API responses.

To remove the subscription widget (email form and RSS/Atom link) from a page,
turn off **Show Subscriptions** in the page's settings, or send
`settings.subscriptions.hidden: true`:

```bash
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"settings":{"subscriptions":{"hidden":true}}}' \
  http://localhost:4000/api/v1/orgs/default/status-pages/public
```

This only hides the widget: existing subscribers keep receiving updates and the
feeds keep answering. `"subscriptions": null` shows it again.

The **Show Recent Updates** and **Show Past Incidents** display switches hide two
other blocks on the public page. Through the API they live in the same `settings`
object:

```bash
curl -X PATCH -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"settings":{"recentUpdates":{"hidden":true},"pastIncidents":{"hidden":true}}}' \
  http://localhost:4000/api/v1/orgs/default/status-pages/public
```

`recentUpdates.hidden` hides the on-page timeline (and its **Show older updates**
control; the timeline is also omitted from the public payload even when `updates`
is included). RSS/Atom feeds and subscriber digests keep delivering updates.
`pastIncidents.hidden` hides only the collapsed **Show past incidents** section:
the public incidents endpoint, feeds and TV mode's resolved tiles keep answering.
Active incidents and scheduled maintenance are unaffected. `null` resets either
section to the default (shown).

### Webhook and Slack — you set these up

Webhook and Slack deliveries are registered by *you*, from **Status page → Edit
→ Subscribers**, not by visitors. That is deliberate: an incoming-webhook URL is
a credential, and there is no way to check that a visitor pasting one actually
owns the channel it posts to. The public subscribe form says so, so nobody goes
looking for a control that is not there.

Add one by choosing the channel and pasting the delivery URL:

- **Slack** — an [incoming webhook](https://api.slack.com/messaging/webhooks)
  URL (`https://hooks.slack.com/services/…`). Updates arrive as a Slack message.
- **Webhook** — any `https` endpoint of yours. It receives a JSON POST:

  ```json
  {
    "event": "status_update.published",
    "statusPageUid": "…",
    "pageName": "Acme Status",
    "incidentUid": "…",
    "kind": "info",
    "title": "Database degraded",
    "bodyMarkdown": "We are investigating.",
    "publishedAt": "2026-08-21T09:00:00Z"
  }
  ```

  The payload carries only what the public page already shows — never probe
  output, check identifiers or internal hostnames.

**Signed deliveries.** Every webhook POST carries an HMAC-SHA256 signature so
your receiver can prove it came from SolidPing:

| Header | Value |
|---|---|
| `X-SP-Signature` | `v1,<base64 HMAC>` |
| `X-SP-Timestamp` | Unix seconds, part of the signed string |
| `X-SP-Key-Id` | `status-page-subscriber` |

The signed string is `<timestamp>.POST.<path>.<sha256 of the raw body, hex>`.

You can paste your own signing secret when adding the subscription — useful if
your receiver already verifies a secret you control. Leave the field empty and
SolidPing generates one and **shows it to you once, right after you add the
delivery**. Copy it then: it is stored encrypted and is never displayed again,
so losing it means removing the subscription and adding it back.

**Public endpoints only, under an enforcing egress policy.** The delivery URL
follows the instance's [egress policy](/configuration/egress-policy), like every
other notification URL. Where that policy refuses private targets (the SaaS
default), the endpoint must be public: a loopback, private, CGNAT, link-local or
cloud-metadata address is refused when you add the subscription, including a
hostname that resolves to one. Each delivery, and each redirect it follows, is
checked again. A self-hosted instance allows private targets by default
(`SP_EGRESS_ALLOW_PRIVATE`), so it accepts receivers on its own network.

**Your URL stays secret.** It is stored encrypted, and the dashboard and API only
ever show a masked form of it — enough to tell two webhooks apart, useless to
anyone who gets hold of a response.

**Broken endpoints stop being retried.** After five consecutive failed
deliveries the subscription is disabled, and an audit event records that it was
and why. One successful delivery resets the counter, so a receiver that blips
during a deploy is never disabled.

## Feeds

Each page also publishes an **Atom feed** (`/feed.xml`) of status updates, so users can follow along in a feed reader or pipe updates into other tools.

## Summary endpoint

For integrators who just want "is this service up right now?" without the full page payload, `GET /api/v1/status-pages/{org}/{slug}/summary` returns a lightweight JSON rollup:

```json
{
  "status": "operational",
  "counts": { "operational": 12, "degraded": 1, "down": 0, "maintenance": 0, "unknown": 0 },
  "page": { "name": "SolidPing", "slug": "main", "url": "https://status.example.com/" },
  "generatedAt": "2026-08-08T12:00:00Z"
}
```

It's public (no authentication), caches like the page it summarizes (see [Caching](#caching)), and computes `status`/`counts` from the exact same server-side rollup as the full page view — so the two can never disagree.

### Fetch less

The two public page views (`GET /api/v1/status-pages/{org}/{slug}` and the default-page equivalent) accept `?include=availability,responseTime` to leave out one or both of the optional, expensive sections. A caller that renders neither the availability bar nor the response-time chart can ask for `?include=` and skip both the payload and the server-side query that builds it. The [TV wallboard](#tv-mode) does exactly this: it polls every 15-30s and never draws either chart, so it always requests `?include=` — the cost of that is the page-level uptime number going along with it (it lives inside the `availability` section too), which the board currently just omits, the same way it already does for a page with availability turned off. The parameter is omit-only: leaving it out returns exactly what every existing integration already gets, and it can never turn on a section the page's own settings have hidden.

A third token, `updates`, controls the `recentUpdates` timeline. Without `updates` in an explicit `include`, the timeline (and the query behind it) is left out. With it, the window is the last 7 days, or `updatesDays=N` (bounded by the page's history window) for more. Active incidents are always returned. Leaving `include` out still returns the timeline over the full history window, so existing integrations, the embed widget and the Atom feed see no change.

The public page itself loads in stages with these tokens: `?include=` first (sections and current statuses), then `?include=availability,responseTime` (bars and charts) and `?include=updates` (timeline, with a "show older updates" action that asks for the full history window).

## Badge

`GET /api/v1/status-pages/{org}/{slug}/badge` returns an SVG badge showing the page's overall status — the static, script-free counterpart to the JS embed widget, for places scripts can't run (a GitHub README, a wiki, an email footer):

```markdown
![Status](https://your-solidping-instance/api/v1/status-pages/default/main/badge)
```

It's public, caches like the page it reflects (see [Caching](#caching)), and applies the same visibility gate and rollup as the summary endpoint above, so the badge can never disagree with the status page. Colors follow the rollup status: green (operational), yellow (degraded), red (down), blue (maintenance), gray (unknown). Customize with `label`, `style` (`flat` or `flat-square`), `minWidth`, and `width` query parameters, matching the per-check badges.

## Embeddable Live Widget

`GET /embed/v1/widget.js` serves a small, self-contained script that renders a live status pill on **your own** site — the "⊙ All systems operational" badge that links back to your status page:

```html
<script async src="https://your-solidping-instance/embed/v1/widget.js" data-page="default/main"></script>
```

The pill renders where the tag sits, in a shadow root, so your site's CSS can neither break it nor be affected by it. It polls the [summary endpoint](#summary-endpoint) every 60 seconds with an uncredentialed request, and if that request fails — or the page doesn't exist, or is private — it renders **nothing at all**, never an error state on your site.

Customization is entirely by data-attribute:

| Attribute | Values | Default |
|---|---|---|
| `data-page` | `org/slug` — required | — |
| `data-mode` | `inline`, `floating` | `inline` |
| `data-position` | `bottom-right`, `bottom-left` (floating only) | `bottom-right` |
| `data-theme` | `light`, `dark`, `auto` (follows `prefers-color-scheme`) | `auto` |
| `data-size` | `sm`, `md`, `lg` | `md` |
| `data-label-operational`<br/>`data-label-degraded`<br/>`data-label-down`<br/>`data-label-maintenance`<br/>`data-label-unknown` | any text | built-in English labels |
| `data-force-status` | `operational`, `degraded`, `down`, `maintenance`, `unknown` | — (normal polling) |

`data-force-status` skips polling entirely and renders that status statically, with no link — mainly useful for previewing the widget (the dashboard's snippet generator uses it) or for a demo/staging page that isn't backed by a real status page yet. An unrecognized value is ignored and normal polling resumes.

Everything under `/embed/v1/` is a **frozen contract**: once you've pasted the snippet it will keep working, and any future behavior change ships under `/embed/v2/` instead. The script is served with `Cache-Control: public, max-age=3600`.

The dashboard generates the snippet for you under **Status Pages → (your page) → Appearance**.

## Accessing Status Pages

Status pages are served directly by SolidPing at a dedicated URL path, making them easy to embed or link to from your own website. The default page is reachable at the organization root path, and named pages at their slug.

To show a status page in an `<iframe>` on another site, add that site's origin under **Organization → Settings → Status page embedding**. Without it, browsers refuse to frame the page anywhere but SolidPing itself. See [Security Headers](/configuration/security-headers#embedding-a-status-page).

## Use Cases

- **Customer-facing status**: Show your users the health of your services
- **Internal dashboards**: Give teams visibility into infrastructure status
- **Incident communication**: Automatically reflect incidents on the status page
- **SLA reporting**: Track and display uptime metrics
