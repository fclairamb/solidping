package incidentpublications

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// The automation's impact levels (spec 2026-12-03-03).
//
// The auto-publish pipeline declares, on the page components covering an
// incident's check, the level the incidents open right now imply:
//
//   - a check component whose check is down: major_outage;
//   - a check component whose check is degraded: degraded_performance;
//   - a group or aggregate component: partial_outage while some members are
//     down, major_outage once all are (degraded_performance when members are
//     only degraded);
//   - a component nothing is wrong with any more: its level closes.
//
// It writes with set_by NULL and AutomaticOnly, so a level a person declared
// is never overwritten, on escalation or on recovery (the check and the write
// are one transaction, see db.Service.SetPublicationImpacts).

// automaticImpacts computes the automation's levels for the components of the
// publication's page that cover ref's check, directly, through its group or
// through an aggregate of that page (spec 2026-12-06-03), and for those
// covering the active siblings the entry speaks for. refActive says whether
// ref itself is still open (false on a recovery).
func (s *Service) automaticImpacts(
	ctx context.Context, pub *models.IncidentPublication, ref *models.Incident, refActive bool,
) []models.ImpactChange {
	groupUID, groupActive, active := s.activeSiblingSets(ctx, pub, ref, refActive)

	checkUIDs := make([]string, 0, 1+len(active))
	checkUIDs = append(checkUIDs, ref.CheckUID)

	for _, incident := range active {
		checkUIDs = append(checkUIDs, incident.CheckUID)
	}

	levels := map[string]models.ComponentImpact{}
	order := []string{}

	seenCheck := map[string]struct{}{}

	for _, checkUID := range checkUIDs {
		if _, dup := seenCheck[checkUID]; dup || checkUID == "" {
			continue
		}

		seenCheck[checkUID] = struct{}{}

		targets, err := s.db.ListStatusPageTargetsForCheck(ctx, checkUID, groupUID)
		if err != nil {
			continue
		}

		for _, target := range targets {
			if target.PageUID != pub.StatusPageUID {
				continue
			}

			if _, known := levels[target.ResourceUID]; known {
				continue
			}

			switch {
			case target.ViaAggregate:
				levels[target.ResourceUID] = s.aggregateLevel(
					ctx, ref.OrganizationUID, target.ResourceUID, checkUID, ref, refActive)
			case target.ViaGroup && groupUID != nil:
				levels[target.ResourceUID] = s.groupLevel(ctx, ref.OrganizationUID, *groupUID, groupActive)
			default:
				levels[target.ResourceUID] = checkLevel(checkUID, active)
			}

			order = append(order, target.ResourceUID)
		}
	}

	changes := make([]models.ImpactChange, 0, len(order))
	for _, resourceUID := range order {
		changes = append(changes, models.ImpactChange{ResourceUID: resourceUID, Impact: levels[resourceUID]})
	}

	return changes
}

// activeSiblingSets returns ref's group, the active incidents of that group
// (ref included when refActive), and those plus the active aggregate siblings
// on the publication's page. The aggregate siblings only widen the set of
// checks whose components are looked at; an aggregate's own level reads its
// members' incidents itself.
func (s *Service) activeSiblingSets(
	ctx context.Context, pub *models.IncidentPublication, ref *models.Incident, refActive bool,
) (*string, []*models.Incident, []*models.Incident) {
	groupUID := s.incidentGroupUID(ctx, ref)

	var groupActive []*models.Incident
	if refActive {
		groupActive = append(groupActive, ref)
	}

	if groupUID != nil {
		groupActive = append(groupActive, s.groupSiblingIncidents(ctx, ref, *groupUID, true)...)
	}

	active := appendNewIncidents(groupActive, s.aggregateSiblingIncidents(ctx, ref, pub.StatusPageUID, true))

	return groupUID, groupActive, active
}

// appendNewIncidents appends the incidents of extra not already in base.
func appendNewIncidents(base, extra []*models.Incident) []*models.Incident {
	if len(extra) == 0 {
		return base
	}

	seen := make(map[string]struct{}, len(base))
	for _, incident := range base {
		seen[incident.UID] = struct{}{}
	}

	out := append([]*models.Incident{}, base...)

	for _, incident := range extra {
		if _, dup := seen[incident.UID]; dup {
			continue
		}

		seen[incident.UID] = struct{}{}
		out = append(out, incident)
	}

	return out
}

// checkLevel is the level of a check component: the worst its open incidents
// imply.
func checkLevel(checkUID string, active []*models.Incident) models.ComponentImpact {
	level := models.ComponentImpactOperational

	for _, incident := range active {
		if incident.CheckUID == checkUID {
			level = models.WorseImpact(level, incidentLevel(incident))
		}
	}

	return level
}

// incidentLevel is the level one open incident implies on its own check.
func incidentLevel(incident *models.Incident) models.ComponentImpact {
	if incident.Kind == models.IncidentKindDegraded {
		return models.ComponentImpactDegraded
	}

	return models.ComponentImpactMajor
}

// groupLevel is the level of a group component from how many of its members
// are down, counted the way the status page counts them: the enabled, live
// members of GetCheckGroupStatusCounts, the same numbers its group roll-up
// reads.
func (s *Service) groupLevel(
	ctx context.Context, orgUID, groupUID string, active []*models.Incident,
) models.ComponentImpact {
	var counts map[models.CheckStatus]int

	allCounts, err := s.db.GetCheckGroupStatusCounts(ctx, orgUID)
	if err != nil {
		s.logger.WarnContext(ctx, "impacts: failed to count group members",
			"checkGroupUid", groupUID, "error", err)
	} else {
		counts = allCounts[groupUID]
	}

	return rollupLevel(counts, active)
}

// rollupLevel is the level of a rolled-up component (a group, or an aggregate)
// from its members' status counts (through models.GroupCounts) and the active
// incidents of its members. A member with an open incident counts as down
// even before its check's status says so (the incident is the newer news); a
// recovered one is not. Shared by groupLevel and aggregateLevel so the two
// kinds can never drift apart.
func rollupLevel(counts map[models.CheckStatus]int, active []*models.Incident) models.ComponentImpact {
	incidentDown := map[string]struct{}{}
	degraded := false

	for _, incident := range active {
		if incident.Kind == models.IncidentKindDegraded {
			degraded = true

			continue
		}

		incidentDown[incident.CheckUID] = struct{}{}
	}

	down, total := models.GroupCounts(counts)
	down = max(down, len(incidentDown))

	level := models.GroupImpact(down, max(total, down))
	if level == models.ComponentImpactOperational && degraded {
		return models.ComponentImpactDegraded
	}

	return level
}

// automaticWrite is the automation's impact write for ref on pub.
func (s *Service) automaticWrite(
	ctx context.Context, pub *models.IncidentPublication, ref *models.Incident, refActive bool,
) *impactWrite {
	return &impactWrite{changes: s.automaticImpacts(ctx, pub, ref, refActive), automaticOnly: true}
}

// syncAutomaticImpacts re-declares the automation's levels outside any
// timeline update (a member recovering while the entry stays open).
func (s *Service) syncAutomaticImpacts(
	ctx context.Context, pub *models.IncidentPublication, ref *models.Incident, refActive bool,
) {
	s.applyImpactsNow(ctx, pub, s.automaticWrite(ctx, pub, ref, refActive))
}
