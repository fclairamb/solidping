---
model: sonnet
effort: medium
---

# Hide Recent updates and past incidents on a status page

GitHub Issue: https://github.com/fclairamb/solidping/issues/1593

## Problem

The public status page always renders its **Recent updates** timeline (with the
**Show older updates** control) and the collapsed **Show past incidents**
section. Owners who want to show only current component status, or who publish
incidents selectively, have no display option to hide these historical blocks.

## Decisions

- Two typed JSONB settings sections, mirroring `SubscriptionsSettings`:
  - `settings.recentUpdates.hidden` — hides the Recent updates timeline and its
    Show older updates control. It is a hard ceiling on the public payload: the
    timeline is not fetched or sent, even with an explicit `include=updates`.
    RSS/Atom feeds and subscriber digests keep delivering updates.
  - `settings.pastIncidents.hidden` — hides only the status0 `IncidentHistory`
    section. The public `/incidents` endpoint, feeds and TV-mode resolved tiles
    keep answering (the TV board reads `/incidents` directly).
- Absent/nil section (or `hidden: false`) = shown; existing pages do not change.
  PATCH semantics match the other settings sections: absent leaves untouched,
  object replaces, explicit `null` resets to shown.
- status0 render-gates only (`status-page-view.tsx`); the staged loader is
  untouched. Disabling the `updates` query would leave `isPending` true forever
  and break `settled`/full-cache consolidation; the server gate already skips
  the expensive work and the stage request is a cheap memoized no-op.
- Dashboard: separate **Show Recent Updates** and **Show Past Incidents**
  switches in Display Options; MCP gains `hideRecentUpdates` /
  `hidePastIncidents`; CLI flags deferred (no settings flags exist there today).
- OpenAPI documents the two new settings schemas; generated client is not
  regenerated per commit (batch regeneration convention).
