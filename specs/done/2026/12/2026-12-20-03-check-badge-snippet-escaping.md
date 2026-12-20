---
model: opus
effort: low
---

# The check badge embed snippets put the check name in unescaped

## Problem

Found by the security scan of 2026-12-20 (finding N3).

Severity: Low. Who can trigger it: any member who can name a check (`user` role, a viewer with a team edit right, a PAT or a config-as-code apply). It only takes effect when someone copies the snippet into another page, so it runs on that page and not on the SolidPing origin.

- The check badge page builds three copy-paste snippets from the check name, unescaped (`web/dash0/src/routes/orgs/$org/checks.$checkUid.badges.tsx:205-210`):
  - Markdown: ``![${check.name || identifier} badge](${badgeUrl})``;
  - HTML: `alt="${check.name || identifier} badge"`;
  - the `<object>` embed, which wraps the HTML one.
- A check name has no character restriction beyond "not blank" (`server/internal/handlers/checks/validate.go:124-130`). A name containing `"` and an event-handler attribute, or `<` and markup, breaks out of the `alt` attribute. A name with `]` or `)` rewrites the Markdown link.
- Impact: a member names a check so that the "HTML embed" snippet carries their markup. An admin who copies it into the company's site or an internal wiki that renders raw HTML runs that markup there (script injection on that site, or a link to a page of the attacker's choice). The dashboard itself renders the snippet as text, so SolidPing is not affected.
- The status-page badge snippets already do it right: `escapeHtmlAttribute` and `escapeMarkdownAltText` in `web/dash0/src/lib/status-page-badge-embed.ts:24-49`, used at `:74-75`. The check badge page was never switched to them.

## Proposal

1. In `checks.$checkUid.badges.tsx:205-210`, run the label (`check.name || identifier`) through `escapeHtmlAttribute` for `htmlCode` (and therefore `objectCode`) and through `escapeMarkdownAltText` for `markdownCode`, both imported from `@/lib/status-page-badge-embed`.
2. Move the snippet building into a pure helper next to `buildStatusPageBadgeEmbed` (for example `buildCheckBadgeEmbed(name, badgeUrl)` in `web/dash0/src/lib/`) so it can be unit-tested like the status-page one.

## Tests

- Unit test of the helper (vitest, next to `status-page-badge-embed.test.ts`): a name with `"`, `<`, `>`, `&` gives an `alt` with no raw `"` or `<`, and parsing the HTML snippet with `DOMParser` yields one `img` with only `src` and `alt` attributes. It fails before the fix. A name with `[`, `]` gives Markdown whose link target is still the badge URL.
- Positive control: a plain name (`API health`) gives the same snippets as today.
