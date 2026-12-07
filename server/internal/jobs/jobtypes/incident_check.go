package jobtypes

import (
	"context"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// LoadIncidentCheck returns the check an incident is about.
//
// A declared incident (spec 2026-11-29-04) reads its targets (spec
// 2026-12-07-01, Decision 6): exactly one check target returns that check;
// anything else returns the stand-in from models.DeclaredIncidentCheck, with
// CheckGroupUID set only when the single target is a group, so senders,
// reminders and escalation keep a check to read and fall back to the group's
// and the org's defaults. Several targets never pick "the first target's"
// policy.
//
// includeDeleted reads past deleted_at (an incident closed by its check's
// deletion still names that check).
func LoadIncidentCheck(
	ctx context.Context, dbSvc db.Service, incident *models.Incident, includeDeleted bool,
) (*models.Check, error) {
	checkUID := incident.CheckUID

	if incident.IsDeclared() {
		targets, err := dbSvc.ListIncidentTargets(ctx, incident.UID)
		if err != nil {
			return nil, fmt.Errorf("list incident targets: %w", err)
		}

		checkUID = singleCheckTarget(targets)
		if checkUID == "" {
			standIn := models.DeclaredIncidentCheck(incident)
			if len(targets) == 1 {
				standIn.CheckGroupUID = targets[0].CheckGroupUID
			}

			return standIn, nil
		}
	}

	if checkUID == "" {
		return models.DeclaredIncidentCheck(incident), nil
	}

	if includeDeleted {
		return dbSvc.GetCheckIncludingDeleted(ctx, incident.OrganizationUID, checkUID)
	}

	return dbSvc.GetCheck(ctx, incident.OrganizationUID, checkUID)
}

// singleCheckTarget is the check UID when it is the only target, "" otherwise.
func singleCheckTarget(targets []*models.IncidentTarget) string {
	if len(targets) == 1 && !targets[0].IsGroup() {
		return *targets[0].CheckUID
	}

	return ""
}

// CoveredCheckUIDs expands a declared incident's targets to the checks they
// cover: check targets as they are, group targets to the group's current
// members (a group target is live, spec 2026-12-07-01 Decision 7). Deduplicated,
// in target order.
func CoveredCheckUIDs(
	ctx context.Context, dbSvc db.Service, orgUID string, targets []*models.IncidentTarget,
) ([]string, error) {
	seen := make(map[string]bool)
	out := make([]string, 0, len(targets))

	add := func(uid string) {
		if uid == "" || seen[uid] {
			return
		}

		seen[uid] = true

		out = append(out, uid)
	}

	for _, target := range targets {
		if !target.IsGroup() {
			add(*target.CheckUID)

			continue
		}

		members, err := dbSvc.ListCheckUIDsByGroup(ctx, orgUID, *target.CheckGroupUID)
		if err != nil {
			return nil, err
		}

		for _, uid := range members {
			add(uid)
		}
	}

	return out, nil
}

// IncidentChannels resolves the channels an incident's lifecycle fan-out,
// comments and reminders reach. A check incident reaches its check's channels.
// A declared incident reaches the union of its covered checks' channels,
// deduplicated, and the org's default channels when that union is empty (spec
// 2026-12-07-01, Decision 5).
func IncidentChannels(
	ctx context.Context, dbSvc db.Service, incident *models.Incident,
) ([]*models.Integration, error) {
	if !incident.IsDeclared() {
		if incident.CheckUID == "" {
			return nil, nil
		}

		return dbSvc.ListChannelsForCheck(ctx, incident.CheckUID)
	}

	targets, err := dbSvc.ListIncidentTargets(ctx, incident.UID)
	if err != nil {
		return nil, fmt.Errorf("list incident targets: %w", err)
	}

	checkUIDs, err := CoveredCheckUIDs(ctx, dbSvc, incident.OrganizationUID, targets)
	if err != nil {
		return nil, fmt.Errorf("expand incident targets: %w", err)
	}

	seen := make(map[string]bool)

	var out []*models.Integration

	for _, checkUID := range checkUIDs {
		conns, err := dbSvc.ListChannelsForCheck(ctx, checkUID)
		if err != nil {
			return nil, fmt.Errorf("list channels for check: %w", err)
		}

		for _, conn := range conns {
			if seen[conn.UID] {
				continue
			}

			seen[conn.UID] = true

			out = append(out, conn)
		}
	}

	if len(out) > 0 {
		return out, nil
	}

	return dbSvc.ListDefaultChannels(ctx, incident.OrganizationUID)
}

// LoadIncidentTargets returns a declared incident's targets named for a
// notification body, nil for any other incident. Best-effort: names of
// deleted checks or groups fall back to their UID.
func LoadIncidentTargets(
	ctx context.Context, dbSvc db.Service, incident *models.Incident,
) ([]notifications.IncidentTarget, error) {
	if !incident.IsDeclared() {
		return nil, nil
	}

	targets, err := dbSvc.ListIncidentTargets(ctx, incident.UID)
	if err != nil || len(targets) == 0 {
		return nil, err
	}

	var checkUIDs, groupUIDs []string

	for _, target := range targets {
		if target.IsGroup() {
			groupUIDs = append(groupUIDs, *target.CheckGroupUID)
		} else {
			checkUIDs = append(checkUIDs, *target.CheckUID)
		}
	}

	checks := map[string]*models.Check{}
	if len(checkUIDs) > 0 {
		if checks, err = dbSvc.GetChecksByUIDs(ctx, incident.OrganizationUID, checkUIDs); err != nil {
			return nil, err
		}
	}

	groups := map[string]*models.CheckGroup{}
	if len(groupUIDs) > 0 {
		if groups, err = dbSvc.GetCheckGroupsByUIDs(ctx, incident.OrganizationUID, groupUIDs); err != nil {
			return nil, err
		}
	}

	out := make([]notifications.IncidentTarget, 0, len(targets))

	for _, target := range targets {
		if target.IsGroup() {
			uid := *target.CheckGroupUID
			info := notifications.IncidentTarget{CheckGroupUID: uid, Name: uid}

			if group, ok := groups[uid]; ok {
				info.Name = group.Name
				info.Slug = group.Slug
			}

			out = append(out, info)

			continue
		}

		uid := *target.CheckUID
		info := notifications.IncidentTarget{CheckUID: uid, Name: uid}

		if check, ok := checks[uid]; ok {
			info.Name = checkDisplayName(check)
			if check.Slug != nil {
				info.Slug = *check.Slug
			}
		}

		out = append(out, info)
	}

	return out, nil
}

// checkDisplayName is the check's name, else its slug, else its UID.
func checkDisplayName(check *models.Check) string {
	switch {
	case check.Name != nil && *check.Name != "":
		return *check.Name
	case check.Slug != nil && *check.Slug != "":
		return *check.Slug
	default:
		return check.UID
	}
}
