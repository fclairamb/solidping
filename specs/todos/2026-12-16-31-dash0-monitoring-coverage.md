---
model: fable
effort: high
---

# The coverage report has no screen: a "Monitoring coverage" section in Compliance

GitHub Issue: https://github.com/fclairamb/solidping/issues/1444

Part 2 of five (see the table in `2026-12-16-30-monitoring-coverage-report.md`).
**Implement part 1 first.**

## Source

Issue #1444 §2: "A report (dashboard and API, part of the #1434 evidence pack)".

## Problem

After part 1 the report exists as an API and as a CSV in the evidence pack. An admin who
prepares an audit, or who just wants to know that every check alerts somebody, has no screen
for it. The Compliance page (`web/dash0/src/routes/orgs/$org/organization_.compliance.tsx`)
only downloads the pack.

## Why a spec

A new section on an existing page, strings in eight locales, links from each finding to the
place that fixes it, and the feature docs.

## Proposal

### 1. Where

A second card on **Organization > Compliance**, under the evidence pack card, titled
"Monitoring coverage". Admins and owners only, as the page already is (a plain member gets
"Permission Denied", never a redirect).

It uses the period picker of the page: move the picker above both cards so that one period
drives the pack download and the coverage report. Changing the period refetches the report.

Read the design reference first (`/d/orgs/default/design-reference`) and reuse its
primitives. If the summary tiles or the collapsible finding list are not in it, add them to
the reference page in the same change.

### 2. Content

**Summary row**, four tiles, each a count with a one-line label and a state (ok when the
count is zero):

| Tile | Count | Subtitle |
|---|---|---|
| Checks that alert nobody | `checksUnrouted` | "of N enabled checks" |
| Policies with gaps | `policiesWithGaps` | "of N escalation policies" |
| Members no policy reaches | `membersUnreached` | "of N members" |
| Checks disabled in the period | `checksDisabledInPeriod` | total time off, humanized |

When everything is zero, one sentence under the tiles: "Every enabled check reaches a
person, and every escalation policy has someone to page."

**Four lists**, each collapsed by default when empty and open when it has findings:

1. *Checks that alert nobody*: name (link to the check), type, reason ("No escalation
   policy", "Its policy reaches nobody: <policy name>"). Below it, a secondary list
   "Checks that only post to a channel" (`channel_only`) with the channel names, with one
   sentence explaining the difference: a channel is told, nobody is paged.
2. *Escalation policy gaps*: policy name (link to the policy), then one line per gap with
   the step number and a sentence per kind, for example "Step 2 targets a schedule with
   nobody in it". Unused policies are listed at the end, muted.
3. *Members no policy reaches*: name, email, role, channel types as the icons already used
   on the members page, a badge "Only email" for `emailFallbackOnly`. Link to the member.
4. *Checks disabled in the period*: name (link), total time off, "Still disabled" badge,
   and the intervals with who disabled and who enabled. A row with `historyTruncated` shows
   a small note "History before <date> is not available".

Lists longer than 50 rows show the first 50 and a "Show all" button. No pagination call:
the API returns everything.

**Export**: a "Download CSV" button that produces the same rows as `coverage.csv` of the
pack. Add `?format=csv` to the endpoint of part 1 (reusing the pack's writer) rather than
building the CSV in the browser, so both files are identical.

Every page must work on a phone: the tiles wrap two by two, the lists become stacked rows,
no fixed width.

### 3. Errors and empty states

- 403: "Permission Denied", no redirect. 401: the usual redirect with `returnTo`.
- An org with no escalation policy at all: the first list holds every check. Show one
  callout above it, "This organization has no escalation policy", with a link to create
  one, instead of only N identical rows.
- Loading: skeleton tiles, not a spinner over the whole page.

### 4. Strings

`web/dash0/src/locales/<locale>/org.json`, under `compliance.coverage.*`, for every locale
of the directory (de, en, es, fr, pt-BR, pt-PT, ru, zh). The locale parity test fails
otherwise. The gap kinds and routing reasons get one key each. Reuse the wording of "My
alerts" for "no escalation policy reaches you" if PR #1528 has landed, so the same fact
reads the same in both places.

### 5. Docs

- New page `web/docs/docs/features/monitoring-coverage.md`: what the report answers, the
  four sections with the exact meaning of each status (copy the definitions of part 1, do
  not paraphrase them), what is a snapshot and what covers the period, the two limits of the
  disabled-time history, the API with one `curl` example, and the CSV columns. Start it with
  the version that introduces it (`Since vX.Y`, the next release at the time of the PR;
  never a version that is not being released).
- `web/docs/docs/features/evidence-pack.md`: link the `coverage.csv` row to the new page.
- `web/docs/docs/features/on-call.md`: one paragraph "Check that your policies reach
  someone" linking to the report.
- French translation of the new page and of the touched ones
  (`web/docs/i18n/README.md`).

One screenshot of the section with findings, compressed under 300 KB
(`make lint-docs-media`).

## Out of scope

- A coverage widget on the main dashboard.
- Fixing a finding from the report itself (assigning a policy in place): the links go to
  the existing edit pages.
- A scheduled email of the report.

## Tests

Playwright, in `web/dash0/e2e/`, against a side-car server (`wiki/testing/local-e2e.md`):

- As admin on the test org: the section renders, the four tiles show the counts the API
  returns, a check with no policy and no channel is in the first list and its link opens the
  check.
- Positive control for "no finding": after giving that check a policy that pages a user, it
  leaves the list and the tile count drops by one.
- Changing the period refetches and changes the disabled-time list.
- As a plain member: "Permission Denied".
- At a phone viewport the tiles and lists do not overflow.
- The CSV download has the header of `coverage.csv`.

Unit: `?format=csv` returns `text/csv` with the same bytes as the pack writer for the same
period (compare with a fixed clock).

## Open questions

1. **Own page or a section of Compliance?** Recommended: a section. The page is short today
   and the period picker is shared. Split it if the page gets a third card.
2. **A badge on the Organization menu when findings exist?** Recommended: no. A team that
   posts to a shared channel by choice would carry a permanent warning.

## Resolved open questions

1. **Own page or a section of Compliance?** a section. The page is short today and the period picker is shared. Split it if the page gets a third card. (autopilot: recommended answer)
2. **A badge on the Organization menu when findings exist?** no. A team that posts to a shared channel by choice would carry a permanent warning. (autopilot: recommended answer)

## Closing the issue

This spec does not close #1444, and neither do the five parts together: the connectors of
its §1 step 2 are not specified yet. The implementing PR body references it as
`Part of #1444`.
