package incidentpublications

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Consolidating group members at the PUBLICATION layer (spec 2026-08-24-14).
//
// Incidents are per-check now: six members of a "RabbitMQ" group going down
// produce six incidents, and that is deliberate — prod and nonprod deserve
// distinct paging. But a status page is not a pager. A reader who sees one
// component named "RabbitMQ" must see ONE public entry for it, however many
// internal checks are behind it, or the page turns an outage into a wall of
// near-identical notices that says less than a single line would.
//
// So the "N/M checks down" framing keeps exactly one home, and this is it:
// the first member to publish owns the public entry, later members append a
// rate-limited "also affecting X" note to it, and the entry closes when the
// LAST member recovers rather than when the first one does.
//
// Nothing here reads incident.CheckGroupUID as the source of truth. That
// column is historical: it is set only on group incidents written before the
// migration, and a per-check incident for a grouped check has it NULL. The
// group comes from the CHECK, which is where it has always actually lived.

// groupSiblingIncidentLimit bounds the sibling scan. A check group with more
// than this many incidents in flight is pathological; consolidating the first
// hundred is still the right public answer.
const groupSiblingIncidentLimit = 100

// incidentGroupUID resolves the check group an incident belongs to, from the
// CHECK rather than from incidents.check_group_uid.
//
// The distinction is the whole point of the spec: after per-check incidents,
// an incident for a grouped check carries check_group_uid = NULL, and reading
// the column would report "not in a group" for every check in every group.
// Status pages that display a group as one resource would stop publishing
// their outages entirely — a silent regression on the customer-facing surface.
//
// The legacy column still wins when it is set, so historical group incidents
// resolve to their group without a second query.
func (s *Service) incidentGroupUID(ctx context.Context, incident *models.Incident) *string {
	if incident == nil {
		return nil
	}

	if incident.CheckGroupUID != nil {
		return incident.CheckGroupUID
	}

	if incident.CheckUID == "" {
		return nil
	}

	// Including deleted: deleting a check resolves its incidents AFTER the soft
	// delete, and that resolve must still find the group, or the entries its
	// siblings were waiting on never get a second look.
	check, err := s.db.GetCheckIncludingDeleted(ctx, incident.OrganizationUID, incident.CheckUID)
	if err != nil || check == nil {
		return nil
	}

	return check.CheckGroupUID
}

// groupMemberCheckUIDs lists every check in a group, enabled or not. Disabled
// members cannot have an active incident anyway, so filtering them would only
// add a branch.
func (s *Service) groupMemberCheckUIDs(ctx context.Context, orgUID, groupUID string) []string {
	checks, _, err := s.db.ListChecks(ctx, orgUID, &models.ListChecksFilter{CheckGroupUID: &groupUID})
	if err != nil {
		s.logger.WarnContext(ctx, "group consolidation: failed to list group members",
			"checkGroupUid", groupUID, "error", err)

		return nil
	}

	out := make([]string, 0, len(checks))
	for _, check := range checks {
		out = append(out, check.UID)
	}

	return out
}

// groupSiblingIncidents returns the other incidents of the same check group,
// oldest first, optionally restricted to the active ones.
//
// Oldest-first is load-bearing: it makes "which incident owns the public
// entry" a stable answer (the first member to fail) instead of a race between
// two debounce jobs firing in whatever order the scheduler picked.
func (s *Service) groupSiblingIncidents(
	ctx context.Context, incident *models.Incident, groupUID string, activeOnly bool,
) []*models.Incident {
	memberUIDs := s.groupMemberCheckUIDs(ctx, incident.OrganizationUID, groupUID)

	return s.siblingIncidentsAmong(ctx, incident, memberUIDs, activeOnly)
}

// siblingIncidentsAmong returns the check-kind incidents of the given member
// checks other than incident itself, oldest first with a UID tie-break,
// optionally restricted to the active ones. It is the shared half of the group
// and the aggregate sibling sets: only the member list differs.
func (s *Service) siblingIncidentsAmong(
	ctx context.Context, incident *models.Incident, memberUIDs []string, activeOnly bool,
) []*models.Incident {
	if len(memberUIDs) == 0 {
		return nil
	}

	filter := &models.ListIncidentsFilter{
		OrganizationUID: incident.OrganizationUID,
		CheckUIDs:       memberUIDs,
		Kinds:           []string{models.IncidentKindCheck},
		Limit:           groupSiblingIncidentLimit,
	}
	if activeOnly {
		filter.States = []models.IncidentState{models.IncidentStateActive}
	}

	incidents, _, err := s.db.ListIncidents(ctx, filter)
	if err != nil {
		s.logger.WarnContext(ctx, "consolidation: failed to list sibling incidents",
			"incidentUid", incident.UID, "error", err)

		return nil
	}

	out := make([]*models.Incident, 0, len(incidents))

	for _, sibling := range incidents {
		if sibling == nil || sibling.UID == incident.UID {
			continue
		}

		out = append(out, sibling)
	}

	sort.SliceStable(out, func(i, j int) bool { return olderIncident(out[i], out[j]) })

	return out
}

// publicationCoversActiveSibling reports whether an open publication must stay
// open because a group member it speaks for is still down.
//
// A member counts only when the entry actually covers it: the entry hangs off
// its own incident, or it failed after the entry's incident did and has no
// entry of its own on the page. That is the shape consolidateIntoSibling
// leaves behind. A member that was already down
// before the entry's incident started was never folded into it. Counting it
// anyway is how one check that stayed down for six weeks kept every other
// member's entry open on a status page: none of them could close until it
// recovered, and it never did.
//
// A failed lookup keeps the entry open: amber for a while is better than
// green during an outage.
func (s *Service) publicationCoversActiveSibling(
	ctx context.Context, resolving *models.Incident, pub *models.IncidentPublication, active []*models.Incident,
) bool {
	if len(active) == 0 || pub.IncidentUID == nil {
		return false
	}

	owner := resolving
	if *pub.IncidentUID != resolving.UID {
		var err error

		owner, err = s.db.GetIncident(ctx, pub.OrganizationUID, *pub.IncidentUID)
		if err != nil || owner == nil {
			return true
		}
	}

	for _, sibling := range active {
		if sibling.UID == owner.UID {
			return true
		}

		if sibling.StartedAt.Before(owner.StartedAt) {
			continue
		}

		own, err := s.db.FindIncidentPublication(ctx, sibling.UID, pub.StatusPageUID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return true
		}

		if own == nil || err != nil {
			return true
		}
	}

	return false
}

// consolidateIntoSibling is the AutoPublish branch that keeps one group (or one
// aggregate, spec 2026-12-06-03) to one public entry per page. If an active
// auto-created publication already exists on this page for one of the given
// active sibling incidents, oldest first, the new member does
// not mint a second one — it appends the rate-limited "also affecting X" note
// to the existing entry and reports true.
//
// Hand-authored publications are never consolidated into: an operator writing
// their own narrative owns it, and a machine appending to it would be exactly
// the editorial override auto_resolve's human_touched_at rule exists to avoid.
func (s *Service) consolidateIntoSibling(
	ctx context.Context, page *models.StatusPage, incident *models.Incident, siblings []*models.Incident,
) bool {
	for _, sibling := range siblings {
		pub, err := s.db.FindIncidentPublication(ctx, sibling.UID, page.UID)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				s.logger.WarnContext(ctx, "group consolidation: failed to look up sibling publication",
					"incidentUid", sibling.UID, "statusPageUid", page.UID, "error", err)
			}

			continue
		}

		if pub == nil || !pub.AutoCreated || pub.IsResolved() {
			continue
		}

		s.logger.DebugContext(ctx, "consolidation: reusing sibling publication",
			"incidentUid", incident.UID, "siblingIncidentUid", sibling.UID,
			"publicationUid", pub.UID)

		s.noteAlsoAffecting(ctx, page, pub, incident)

		return true
	}

	return false
}

// groupSiblingPublications returns the still-open, incident-linked publications
// that belong to OTHER incidents of the same group.
//
// Resolution needs them because consolidation deliberately breaks the
// one-incident-one-publication assumption: the public entry hangs off the
// FIRST member's incident, so when the last member recovers, listing
// publications by its own incident UID finds nothing and the entry would stay
// open forever.
//
// Its only caller is OnIncidentResolved, so the filter here is auto-resolve
// scope and nothing else — and it uses the same rule that function does
// ("linked to an incident", never "created by a machine"). Filtering on
// auto_created would have re-created, for the consolidated-group case alone,
// exactly the hole spec 2026-09-02-05 closed everywhere else: a hand-published
// entry owning a group outage would never close when a SIBLING was the last
// member to recover.
func (s *Service) groupSiblingPublications(
	ctx context.Context, incident *models.Incident, groupUID string,
) []*models.IncidentPublication {
	var out []*models.IncidentPublication

	for _, sibling := range s.groupSiblingIncidents(ctx, incident, groupUID, false) {
		pubs, err := s.db.ListIncidentPublications(ctx, &models.ListIncidentPublicationsFilter{
			OrganizationUID: incident.OrganizationUID,
			IncidentUID:     sibling.UID,
			ActiveOnly:      true,
			Limit:           groupSiblingIncidentLimit,
		})
		if err != nil {
			continue
		}

		for _, pub := range pubs {
			if pub == nil || pub.IncidentUID == nil || pub.IsResolved() {
				continue
			}

			out = append(out, pub)
		}
	}

	return out
}

// groupMemberNoteInterval is the minimum spacing between two "also affecting"
// notes on the same publication. A group whose members fail one after another
// within seconds must read as one incident, not as a wall of near-identical
// posts — so the notes are coalesced rather than queued.
const groupMemberNoteInterval = 5 * time.Minute

// noteAlsoAffecting appends the rate-limited "also affecting X" note for a
// member check that joined an already-published group outage.
//
// It is driven from inside this package now rather than pushed in by the
// incident state machine (the PublicationHook lost OnGroupMemberJoined with
// the group write path): consolidation is a publication decision, and only
// this package knows whether a sibling entry exists on this page.
//
// The member's impact levels (spec 2026-12-03-03) are written either way: a
// member only visible through a group resource has nothing new to say in the
// timeline, but it does move the group from partial to major outage.
func (s *Service) noteAlsoAffecting(
	ctx context.Context, page *models.StatusPage, pub *models.IncidentPublication, incident *models.Incident,
) {
	orgUID, checkUID := incident.OrganizationUID, incident.CheckUID
	write := s.automaticWrite(ctx, pub, incident, true)

	// nil group UID ON PURPOSE: this asks "does the JOINING CHECK have a
	// component of its own on this page?", not "is its group displayed here?".
	// Passing the group through would match the group resource and announce
	// "also affecting <group>" — naming the component the publication is
	// already about, which tells the reader nothing and reads as a stutter. A
	// group resource renders as ONE component and never lists its members, so
	// a member that is only visible through it has nothing new to say.
	// Aggregates are left out for the same reason (spec 2026-12-06-03): an
	// aggregate renders as one component and never lists its members.
	names := s.namesOnPage(ctx, orgUID, page.UID, checkUID, nil, false)
	if len(names) == 0 || s.recentlyNotedMember(ctx, pub) {
		if transitions := s.applyImpactsNow(ctx, pub, write); len(transitions) > 0 {
			s.emitWithChanges(ctx, orgUID, models.EventTypeStatusPageIncidentUpdated, pub, "",
				transitionChanges(transitions, s.pageResources(ctx, orgUID, page.UID)))
		}

		return
	}

	tpl := templatesFor(page.Language)

	_, changes := s.postUpdateWithImpacts(ctx, page, pub, models.StatusUpdateKindInfo,
		tpl.render(keyAlsoAffectingTitle, names[0]),
		tpl.render(keyAlsoAffectingBody, names[0]), nil, write)

	s.emitWithChanges(ctx, orgUID, models.EventTypeStatusPageIncidentUpdated, pub, "", changes)
}

// recentlyNotedMember reports whether an "also affecting" note was already
// posted on this publication inside groupMemberNoteInterval.
func (s *Service) recentlyNotedMember(ctx context.Context, pub *models.IncidentPublication) bool {
	updates, err := s.db.ListStatusUpdates(ctx, pub.OrganizationUID, models.StatusUpdatesFilter{
		StatusPageUID:          pub.StatusPageUID,
		IncidentPublicationUID: &pub.UID,
		Limit:                  50,
	})
	if err != nil {
		return false
	}

	cutoff := s.clock.Now().Add(-groupMemberNoteInterval)

	for _, upd := range updates {
		if upd.Kind == models.StatusUpdateKindInfo && upd.PublishedAt.After(cutoff) {
			return true
		}
	}

	return false
}
