package incidents

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
)

// Coverage (spec 2026-12-07-01): a declared incident that names a check, or a
// group the check belongs to, is the cause of that check's own incidents while
// it is open. It is the dependency rollup (rollup.go) with a person as the
// root cause instead of a parent check, and it reuses its machinery: the
// child carries caused_by_incident_uid and paging_suppressed, attaches through
// the same guarded update, and is re-evaluated by reEvaluateRollupChildren
// when the declared incident resolves.
//
// Dependency rollup wins (Decision 11): coverage only attaches an incident
// that has no cause yet.

// coverageAttachHorizon bounds how far ahead of now an open automatic incident
// may have started and still be attached. Clocks between workers drift; a
// result's period start is never far in the future.
const coverageAttachHorizon = time.Hour

// applyCoverage is applyRollup's second source, called right after it on
// incident open and reopen: when no rollup parent was found and a declared
// incident covers the check, the incident opens attached to it, suppressed.
// Best-effort: a lookup error logs and leaves the incident paging.
func (s *Service) applyCoverage(ctx context.Context, check *models.Check, incident *models.Incident) {
	if incident == nil || check == nil || incident.CausedByIncidentUID != nil {
		return
	}

	if incident.Kind != models.IncidentKindCheck || incidentSource(incident) != models.IncidentSourceCheck {
		return
	}

	groupUID := ""
	if check.CheckGroupUID != nil {
		groupUID = *check.CheckGroupUID
	}

	declared, err := s.db.FindCoveringDeclaredIncident(ctx, check.OrganizationUID, check.UID, groupUID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.WarnContext(ctx, "Failed to look up a covering declared incident",
				"checkUid", check.UID, "error", err)
		}

		return
	}

	declaredUID := declared.UID
	incident.CausedByIncidentUID = &declaredUID
	incident.PagingSuppressed = true

	// INFO like applyRollup: "why did this incident not page?" must be
	// answerable from production logs.
	slog.InfoContext(ctx, "Attaching incident to the declared incident covering its check",
		"childIncidentUid", incident.UID,
		"childCheckUid", check.UID,
		"declaredIncidentUid", declaredUID,
	)
}

// attachCoveredIncidents attaches the open automatic incidents of the checks
// the targets cover to the declared incident (Decision 2): on declare and on
// target add. Each attachment goes through the guarded update, so only the
// call that flips the row emits incident.rolled_up, and an incident that
// already has a rollup parent (suppressed) is left alone.
func (s *Service) attachCoveredIncidents(
	ctx context.Context, declared *models.Incident, targets []*models.IncidentTarget,
) {
	if len(targets) == 0 {
		return
	}

	checkUIDs, err := jobtypes.CoveredCheckUIDs(ctx, s.db, declared.OrganizationUID, targets)
	if err != nil {
		slog.WarnContext(ctx, "Failed to expand declared incident targets",
			"incidentUid", declared.UID, "error", err)

		return
	}

	open, err := s.db.FindActiveIncidentsForChecksInWindow(
		ctx, checkUIDs, time.Unix(0, 0).UTC(), s.clock.Now().Add(coverageAttachHorizon),
	)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list incidents to attach to a declared incident",
			"incidentUid", declared.UID, "error", err)

		return
	}

	for _, child := range open {
		if child.UID == declared.UID || child.IsDeclared() {
			continue
		}

		s.attachChildToRollupParent(ctx, child, declared, 0)
	}
}

// reEvaluateUncoveredChildren re-evaluates, after a target removal, the
// attached children whose check the declared incident no longer covers.
// Children it still covers stay attached.
func (s *Service) reEvaluateUncoveredChildren(ctx context.Context, declared *models.Incident) {
	children, err := s.db.ListSuppressedChildIncidents(ctx, declared.UID)
	if err != nil || len(children) == 0 {
		if err != nil {
			slog.WarnContext(ctx, "Failed to list children of a declared incident",
				"incidentUid", declared.UID, "error", err)
		}

		return
	}

	targets, err := s.db.ListIncidentTargets(ctx, declared.UID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list declared incident targets",
			"incidentUid", declared.UID, "error", err)

		return
	}

	covered, err := jobtypes.CoveredCheckUIDs(ctx, s.db, declared.OrganizationUID, targets)
	if err != nil {
		slog.WarnContext(ctx, "Failed to expand declared incident targets",
			"incidentUid", declared.UID, "error", err)

		return
	}

	still := make(map[string]bool, len(covered))
	for _, uid := range covered {
		still[uid] = true
	}

	for _, child := range children {
		if still[child.CheckUID] {
			continue
		}

		if err := s.reEvaluateChild(ctx, child, declared); err != nil {
			slog.WarnContext(ctx, "Failed to re-evaluate an uncovered child",
				"childIncidentUid", child.UID, "error", err)
		}
	}
}
