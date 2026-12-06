package incidentpublications

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Consolidating aggregate members at the publication layer (spec 2026-12-06-03).
//
// An aggregate component (spec 2026-12-06-02) renders like a group component:
// one public line rolled up from several checks. It gets the same publication
// rules (one public entry per outage of the component, a level computed from
// how many members are down, the entry closing when the last covered member
// recovers), with one difference: membership lives on the RESOURCE, not on
// the check, so the sibling set of an aggregate is per page. The siblings of
// a check on a page are the other members of the aggregates of that page that
// contain it. A group's sibling set stays page-independent.

// aggregateOwnerWindow bounds how much older a sibling may be for a member's
// publish job to publish the sibling's entry first (see
// publishOlderAggregateSiblings). Two debounce jobs of one page fire at most
// a few seconds apart for members that failed together; a sibling that failed
// long before and has no entry on the page was left off it on purpose (it
// predates the page, or an operator removed its entry), and is not revived.
const aggregateOwnerWindow = 5 * time.Minute

// aggregatesByPage returns, per page, the aggregate resources whose members
// contain the check.
func (s *Service) aggregatesByPage(ctx context.Context, checkUID string) map[string][]string {
	if checkUID == "" {
		return nil
	}

	targets, err := s.db.ListStatusPageTargetsForCheck(ctx, checkUID, nil)
	if err != nil {
		s.logger.WarnContext(ctx, "aggregate consolidation: failed to resolve covering aggregates",
			"checkUid", checkUID, "error", err)

		return nil
	}

	out := map[string][]string{}

	for _, target := range targets {
		if target.ViaAggregate {
			out[target.PageUID] = append(out[target.PageUID], target.ResourceUID)
		}
	}

	return out
}

// coveringAggregates returns the aggregate resource UIDs of the page whose
// members contain the check.
func (s *Service) coveringAggregates(ctx context.Context, pageUID, checkUID string) []string {
	return s.aggregatesByPage(ctx, checkUID)[pageUID]
}

// aggregateMemberCheckUIDs lists the members of the given aggregates, every
// member once, enabled or not (a disabled member cannot have an active
// incident anyway).
func (s *Service) aggregateMemberCheckUIDs(ctx context.Context, resourceUIDs []string) []string {
	if len(resourceUIDs) == 0 {
		return nil
	}

	members, err := s.db.ListStatusPageResourceMembers(ctx, resourceUIDs, false)
	if err != nil {
		s.logger.WarnContext(ctx, "aggregate consolidation: failed to list members", "error", err)

		return nil
	}

	seen := map[string]struct{}{}

	var out []string

	for _, resourceUID := range resourceUIDs {
		for _, checkUID := range members[resourceUID] {
			if _, dup := seen[checkUID]; dup {
				continue
			}

			seen[checkUID] = struct{}{}
			out = append(out, checkUID)
		}
	}

	return out
}

// aggregateSiblingIncidents returns the check-kind incidents of the other
// members of the aggregates that cover the incident's check on the page,
// oldest first, optionally restricted to the active ones. Same ordering and
// bound as groupSiblingIncidents, so "which incident owns the entry" is the
// same stable answer.
func (s *Service) aggregateSiblingIncidents(
	ctx context.Context, incident *models.Incident, pageUID string, activeOnly bool,
) []*models.Incident {
	aggregates := s.coveringAggregates(ctx, pageUID, incident.CheckUID)

	return s.siblingIncidentsAmong(ctx, incident, s.aggregateMemberCheckUIDs(ctx, aggregates), activeOnly)
}

// aggregateSiblingPublications returns the still-open, incident-linked
// publications of the page that hang off another member of the aggregates
// covering the incident's check there: the aggregate counterpart of
// groupSiblingPublications, scoped to one page.
func (s *Service) aggregateSiblingPublications(
	ctx context.Context, incident *models.Incident, pageUID string,
) []*models.IncidentPublication {
	var out []*models.IncidentPublication

	for _, sibling := range s.aggregateSiblingIncidents(ctx, incident, pageUID, false) {
		pub, err := s.db.FindIncidentPublication(ctx, sibling.UID, pageUID)
		if err != nil || pub == nil || pub.IncidentUID == nil || pub.IsResolved() {
			continue
		}

		out = append(out, pub)
	}

	return out
}

// publishOlderAggregateSiblings settles the debounce race between two members
// of one aggregate. Their publish jobs fire in whatever order the queue picks;
// if the newer member's job fires first and simply published, the entry would
// be owned by the newer incident, and the older one would join it. So, before
// a member publishes, an older active sibling of the same component that has
// no entry on the page yet (and failed within aggregateOwnerWindow) is
// published first through the normal path, which re-applies every fire-time
// guard to it. The member then joins that entry, and the sibling's own job,
// when it fires, finds the entry and does nothing.
func (s *Service) publishOlderAggregateSiblings(
	ctx context.Context, orgUID string, page *models.StatusPage, incident *models.Incident,
) {
	for _, sibling := range s.aggregateSiblingIncidents(ctx, incident, page.UID, true) {
		if !olderIncident(sibling, incident) || incident.StartedAt.Sub(sibling.StartedAt) > aggregateOwnerWindow {
			continue
		}

		if _, err := s.db.FindIncidentPublication(ctx, sibling.UID, page.UID); !errors.Is(err, sql.ErrNoRows) {
			continue
		}

		if err := s.AutoPublish(ctx, orgUID, sibling.UID, page.UID); err != nil {
			s.logger.WarnContext(ctx, "aggregate consolidation: failed to publish an older sibling first",
				"incidentUid", incident.UID, "siblingIncidentUid", sibling.UID, "error", err)
		}

		return
	}
}

// aggregateLevel is the level of an aggregate component: the group
// computation (rollupLevel) over the aggregate's member status counts and the
// active incidents of its members only. ref joins the incidents when it is
// active and a member (viaCheckUID, the check the aggregate was found
// through, is one by construction); the other active incidents are read like
// a group's siblings, so a group and an aggregate with the same members always
// get the same level.
func (s *Service) aggregateLevel(
	ctx context.Context, orgUID, resourceUID, viaCheckUID string, ref *models.Incident, refActive bool,
) models.ComponentImpact {
	members := s.aggregateMemberCheckUIDs(ctx, []string{resourceUID})

	var active []*models.Incident

	if refActive && (ref.CheckUID == viaCheckUID || slices.Contains(members, ref.CheckUID)) {
		active = append(active, ref)
	}

	active = append(active, s.siblingIncidentsAmong(ctx, ref, members, true)...)

	var counts map[models.CheckStatus]int

	allCounts, err := s.db.GetStatusPageResourceMemberStatusCounts(ctx, orgUID, []string{resourceUID})
	if err != nil {
		s.logger.WarnContext(ctx, "impacts: failed to count aggregate members",
			"statusPageResourceUid", resourceUID, "error", err)
	} else {
		counts = allCounts[resourceUID]
	}

	return rollupLevel(counts, active)
}

// olderIncident reports whether a comes before b in the sibling order: started
// earlier, or at the same instant with the smaller UID.
func olderIncident(a, b *models.Incident) bool {
	if a.StartedAt.Equal(b.StartedAt) {
		return a.UID < b.UID
	}

	return a.StartedAt.Before(b.StartedAt)
}
