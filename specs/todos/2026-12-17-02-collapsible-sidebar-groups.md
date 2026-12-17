---
model: sonnet
effort: medium
---

# The sidebar shows every section expanded, so a new single-user instance looks overwhelming

GitHub Issue: https://github.com/fclairamb/solidping/issues/1515

## Source

A German YouTube tutorial of SolidPing (Easy Tec, "Monitoring einfach gemacht: SolidPing - Unraid
Tutorial", 2026-11-02, so v0.43 or close; read from auto-translated captions). Opening the dashboard,
the author says SolidPing "has a great many features… really many tabs on the left", and skips
several of them as "not that interesting" (Events, Jobs). The breadth reads as a strength, but on a
homelab single-user instance most of the sidebar is irrelevant on day one (on-call, escalation
policies, SLOs, maintenance). Since v0.43 the menu shows that it scrolls (#1056) and gained one more
item (Dependency tree, #1285).

The issue lists three ideas: collapsible groups with Alerting and Administration collapsed until
used; hide or dim empty items behind a "More" entry; move Jobs out of the organization sidebar.

Where the report is already out of date: Jobs is no longer visible to regular users or org admins,
only to super-admins (`gate: "isSuperAdmin"`, see below). Its third idea is therefore done for the
homelab case unless the single user is the super-admin, which is the default on a fresh install.

## Problem

- `web/dash0/src/components/layout/AppSidebar.tsx:94-151`: `navGroups` is a static list of four
  groups (Monitoring 6 items, Alerting 4, Public status 3, Administration 2), rendered at
  `AppSidebar.tsx:231-277` as `SidebarGroup` + `SidebarGroupLabel` + `SidebarGroupContent`, always
  expanded. A super-admin on a fresh install sees 15 entries plus the header and footer.
- Nothing in the sidebar knows whether a section has content: On-call, Escalation policies, SLOs,
  Status pages and Maintenance windows look the same with zero or fifty entries.
- The building blocks exist: `web/dash0/src/components/ui/collapsible.tsx` (Radix Collapsible) and
  the per-user, cross-device ui-state store (`useUiState` / `useSetUiState` in
  `web/dash0/src/api/hooks`, used by `components/dashboard/github-star-prompt.tsx`). The sidebar's own
  open/closed rail state is a cookie (`components/ui/sidebar.tsx:18`).
- E2E coverage of the groups: `web/dash0/e2e/sidebar.spec.ts` (selects on
  `sidebar-group-<name>` test ids).

## Why a spec

- A product/UX decision the reporter didn't settle: which groups start collapsed, whether empty
  items are hidden, dimmed or left alone, and how the state persists.

## Proposal

1. **Collapsible groups.** Make each group label a `CollapsibleTrigger` (chevron on the right,
   `data-testid="sidebar-group-<name>-toggle"`, `aria-expanded`), the items its `CollapsibleContent`.
   Keep `navGroups` a data structure: add `defaultCollapsed?: boolean` to `NavGroup`.
2. **Defaults.** Monitoring and Public status expanded; Alerting and Administration collapsed by
   default (the issue's suggestion).
3. **Never hide the current page.** A group containing the active route is always rendered expanded,
   whatever the saved state, so a deep link or a command-menu jump never lands on a page whose
   sidebar entry is hidden.
4. **Persistence.** Save the expanded/collapsed state per user in ui-state under one key
   (`sidebar.groups`, a map `group -> boolean`), only once the user toggles a group; until then the
   defaults apply. Fallback while ui-state loads: the defaults, no flicker of all-open.
5. **Icon rail.** In the collapsed (icon-only) sidebar, groups are not collapsible: every icon stays
   visible, as today (`SidebarGroupLabel` already hides itself there).
6. **i18n.** Only an `aria-label` for the toggle ("Expand/Collapse {{group}}") in `nav.json`, every
   locale (English text as placeholder where the repo's convention allows it).
7. **Tests.**
   - Vitest on `AppSidebar`: default collapsed groups, the active-route override, the toggle writes
     ui-state.
   - Extend `web/dash0/e2e/sidebar.spec.ts`: Alerting collapsed on a fresh user, expands on click,
     stays expanded after a reload; navigating to `/orgs/$org/on-call` shows Alerting expanded.
8. **Screenshots** of the sidebar before and after for the PR (fresh user, then Alerting expanded).

Out of scope unless the open question below says otherwise: hiding or dimming empty items.

## Open questions

1. **Empty sections: hide, dim, or leave them?** Recommended: leave them as they are, rely on the
   collapsed groups. Hiding an item behind "More" when it has no content removes the only way to
   discover the feature and needs a count query per section on every page load (a new aggregate
   endpoint or five list calls). Dimming is cheaper but still needs the counts and reads as
   "disabled". Trade-off: the sidebar stays at 15 entries once every group is expanded.
2. **Where does the collapsed state live?** Recommended: server ui-state (follows the user across
   devices, like the onboarding and GitHub-star prompts). Alternative: localStorage, simpler but per
   browser.
3. **Jobs for the super-admin.** Recommended: leave it in Administration (collapsed by default). The
   issue's idea of a separate server-admin area is a larger navigation change for one item.

## Resolved open questions

1. Empty sections: leave them as they are and rely on the collapsed groups; no count queries, no hiding or dimming. (autopilot: recommended answer)
2. Store the collapsed state in the server ui-state (`useUiState`), so it follows the user across devices. (autopilot: recommended answer)
3. Keep Jobs in Administration, collapsed by default; no separate server-admin area. (autopilot: recommended answer)

## Closing the issue

This spec closes #1515. The implementing PR body **must** carry a `Closes #1515` line so the
squash-merge closes it. When the spec is archived to `specs/done/`, verify the issue is closed and,
if the merge did not close it, close it by hand:

    gh issue close 1515 --comment "Implemented by <PR or commit>; spec: <archived spec path>"
