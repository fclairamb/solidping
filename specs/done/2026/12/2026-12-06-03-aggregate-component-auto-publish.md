---
model: opus     # publication consolidation and resolution rules, races between debounce jobs
effort: high
pr: status-page-aggregates
automerge: false
---

# Incidents on an aggregate component's checks are never auto-published

Depends on 2026-12-06-02 (aggregate components and their members table). Ships
in the same release: without this spec, an aggregate component would stay
green on the public page while its members are down and have open incidents.

## Problem

Incident auto-publish finds the components that cover a failing check with
`ListStatusPageTargetsForCheck(checkUID, checkGroupUID)`
(`server/internal/db/{postgres,sqlite}/incident_publication.go`): a resource
targeting the check, or its group. An aggregate resource targets neither, so:

- `eligiblePages` (`incidentpublications/policy.go`) finds no page, and nothing
  is published for a check shown only through an aggregate;
- `automaticImpacts` (`automation.go`) declares no level on the aggregate;
- consolidation ("one group, one public entry per page", spec 2026-08-24-14,
  `group.go`) is keyed on the check's single group. Several members of one
  aggregate failing together would each open their own public entry, and an
  entry would close when its own check recovers even if other members of the
  same component are still down.

## Decisions

- An aggregate component is treated like a group component in every
  publication rule: one public entry per outage of the component, the level
  computed from how many members are down, the entry closing when the last
  covered member recovers.
- The sibling set of an aggregate is **per page**: the other members of the
  aggregates that cover the check on that page. A group's sibling set stays as
  it is today (page-independent); this spec does not change group behaviour.
- A check covered by several components of a page (two aggregates, or an
  aggregate and its own check component) still gets one publication per page,
  with an impact on each covering component.

## Proposal

1. **Targets.** `ListStatusPageTargetsForCheck` (both engines) also returns the
   aggregate resources whose `status_page_resource_members` contain the check
   (`r.uid in (select resource_uid from status_page_resource_members where check_uid = ?)`,
   served by `status_page_resource_members_check_idx`). `db.StatusPageTarget`
   gains `ViaAggregate bool`. Its `ResourcePublicName` is always set for an
   aggregate (spec 2026-12-06-02 requires it), so `eligiblePages` and the
   templated title name the component without any change.
2. **Siblings.** Add, next to `groupSiblingIncidents` in `group.go`:
   - `coveringAggregates(ctx, pageUID, checkUID) []string`: the aggregate
     resource UIDs of the page whose members contain the check;
   - `aggregateSiblingIncidents(ctx, incident, pageUID, activeOnly)`: the
     check-kind incidents of the other members of those aggregates, oldest
     first with the same UID tie-break, bounded by `groupSiblingIncidentLimit`.
3. **Consolidation on open** (`AutoPublish`, `policy.go` ~246): after the group
   attempt, try `consolidateIntoSibling` with the aggregate siblings of this
   page. Same rules: only an auto-created, unresolved publication of a sibling
   is reused, and the incident appends the rate-limited "also affecting" note.
4. **Resolution** (`OnIncidentResolved`, `policy.go` ~374): the publications to
   reconsider also include those hanging off aggregate siblings on each page
   (`groupSiblingPublications` gets an aggregate counterpart), and
   `publicationCoversActiveSibling` receives the active aggregate siblings of
   the publication's page, so the entry stays open while a covered member is
   still down.
5. **Levels** (`automation.go`): `automaticImpacts` also collects the active
   aggregate siblings of the publication's page. A target with `ViaAggregate`
   gets `aggregateLevel`: the same computation as `groupLevel`, over the
   aggregate's member status counts
   (`GetStatusPageResourceMemberStatusCounts`, spec 2026-12-06-02) and the
   active incidents **of its members only**. Extract the shared part of
   `groupLevel` (counts plus incidents to `models.GroupImpact`) into one
   function both call, so a group and an aggregate with the same members
   always get the same level.
6. **Maintenance and opt-outs are unchanged**: a check in maintenance publishes
   nothing (`checkInMaintenance`), and the resource-level `autoPublish`
   override applies to an aggregate resource like any other.
7. **Membership changes while an entry is open.** A check that leaves an
   aggregate (label removed, unpicked) does not close or edit an open entry;
   the entry follows the normal resolution of the incidents it hangs off.
   Removing an aggregate resource or switching it to another kind is handled
   like removing a group resource today (`selector_removal_test.go` covers the
   section case; add the aggregate case).

## Acceptance criteria

- [ ] A member of an aggregate going down publishes on a page that shows it only
      through that aggregate, named by the component's public name.
- [ ] Two members of one aggregate going down produce one public entry on the
      page, with an "also affecting" note, and the level goes from
      partial_outage to major_outage when all enabled members are down.
- [ ] The entry stays open until the last down member of the component recovers.
- [ ] A shared check in aggregates A and B of one page: its outage gives one
      entry with impacts on A and B. A member of B failing next joins that entry.
      When the shared check recovers first, the entry stays open while B's member
      is still down, and A's level returns to operational.
- [ ] A page showing a check both alone and through an aggregate gets one entry
      with an impact on each component.
- [ ] Group components behave exactly as before (the existing group tests pass
      unchanged).

## Tests

Next to the group consolidation tests in
`server/internal/handlers/incidentpublications/publication_test.go` and
`impacts_test.go`, one case per acceptance criterion, plus:

- the target query on both engines (a dialect parity case for an aggregate
  target, a check covered by two aggregates, a non-member check);
- a member removed from an aggregate while an entry is open;
- the debounce race: two members' publish jobs firing in either order still
  produce one entry owned by the oldest incident.

## To verify

- Whether `pageResources` / `affectedName` in `impacts.go` and the publication
  templates need anything beyond the public name for an aggregate (spec
  2026-12-06-02 already names aggregates there).
- The cost of the extra target lookup on a check with many pages; the index on
  `status_page_resource_members.check_uid` should make it one index probe.
