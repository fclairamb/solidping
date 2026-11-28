---
model: sonnet
effort: medium
pr: vendor-status-more-formats
automerge: false
---

# vendor-status cannot read Slack's status API or a plain RSS/Atom status feed

## Problem

- **Slack**: `https://slack-status.com/api/v2.0.0/current` →
  `{"status":"ok","date_created":"…","date_updated":"…","active_incidents":[
  {"id":…,"title":"…","type":"incident|notice|outage","status":"active|resolved",
  "url":"…","services":["Messaging",…]}]}` (probed 2026-11-28, no open incident).
- **Azure** and many smaller vendors only publish an RSS or Atom feed
  (`https://azure.status.microsoft/en-us/status/feed/` is an RSS 2.0 document,
  empty when nothing is wrong). A feed has no components and no machine status:
  only dated entries.

## Proposal

1. **`slack`**: detection by host (`slack-status.com`, `status.slack.com`).
   Components are Slack's fixed service names (the `services` values); a watched
   service is judged from the active incidents that list it: `outage` → down;
   `incident` → warning; `notice` → up. No component selected: worst active
   incident. Add Slack to `catalog/catalog.json`.
2. **`feed`** (generic RSS 2.0 / Atom), never auto-detected as a first choice:
   - Used when the user sets `format: feed`, or as the **last** detection rule
     when `url` itself answers an RSS/Atom document. `url` is then the feed URL
     (`NormalizeURL` must not strip its path for this format).
   - No components: `components` must be empty (config error otherwise).
   - An entry is "open" when it is newer than `feedWindow` (24 h) and neither its
     title nor its summary contains a resolution word (`resolved`, `completed`,
     `mitigated`, `restored`, `closed`, case-insensitive). An open entry →
     **warning**, never down: a feed cannot tell an outage from a notice.
   - Empty feed, or only old / resolved entries → up.
   - The message quotes the entry title and link.
   - Parse with `encoding/xml`, no new dependency; cap the entries read.
3. Docs: state plainly that `feed` is a best-effort fallback and what it cannot do.
   Add Azure to the catalog with `format: feed`.

## How a format is added (same for every spec of this group)

The Uptime.com format (#1099) is the model: `server/internal/checkers/checkvendorstatus/uptimecom.go` (reader that
converts the host's document into the internal `summary`, so `judge` in
`checker.go` is reused), `server/internal/checkers/checkvendorstatus/detect.go:67` (`detect`: first run only, the result
is saved on the check through `Result.ConfigPatch`), `server/internal/checkers/checkvendorstatus/config/config.go:24-48`
(`Format*` constants, `pageSlug`).

For each format below:
- a `Format<Name>` constant accepted by `Validate()`, a `SchemaNotes` mention, the
  regenerated schema (`go generate ./internal/checkers/schemas/...`);
- one reader file and one fixture in `testdata/` (vendor named `acme`, never a real one);
- one detection rule in `detect`, tried after the existing ones, cheapest first,
  and never more requests than needed once `format` is saved (one per run, unless
  stated);
- `errUnsupported` (`detect.go:16`) lists the new host;
- the components lookup (`ListComponents`, `summary.go`) lists its leaf components;
- an unreadable or unrecognised document is `StatusError`, never `StatusDown`; an
  unknown status value is `StatusError`;
- docs `web/docs/docs/features/check-types.md`, `CHANGELOG.md`.

If several specs of this group add detection rules, keep `detect` a table of
`{format, probe}` entries rather than a growing if-chain.

## Tests

- `slack_test.go`: no incident → up; each `type` mapped; a `resolved` incident
  ignored (positive control: same incident `active` is not); watched service not
  in the incident → up; wrong document → error.
- `feed_test.go`: RSS 2.0 and Atom fixtures; empty feed → up; recent open entry →
  warning with title and link; recent entry containing "Resolved" → up; entry
  older than the window → up; non-XML / HTML page → error, not down;
  `components` set with `format: feed` → config error.
- `checker_test.go`: a Statuspage page that also links a feed is still detected
  as Statuspage (the feed rule is last).
- `config/validate_test.go`: `NormalizeURL` keeps a feed path for `format: feed`.

## To verify

- Slack: the exact `type` and `status` vocabularies, and the list of service names.
- Azure feed entry shape during an incident (the probe saw an empty channel).

## Open questions

- An open feed entry is a warning, never down. Recommended: yes; a user who wants
  it to page can set the check's own escalation on warning.
- The 24 h window for a feed entry with no resolution word. Recommended: 24 h,
  fixed, not configurable in this spec.

## Resolved open questions

- An open feed entry is a warning, never down; users who want it to page set the check escalation on warning. (autopilot: recommended answer)
- A feed entry with no resolution word stays open for a fixed 24 h window, not configurable in this spec. (autopilot: recommended answer)
