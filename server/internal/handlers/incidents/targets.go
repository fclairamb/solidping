package incidents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// The checks and check groups a declared incident covers (spec 2026-12-07-01,
// issue #1272): resolving the references a caller sends, the target rows, the
// API that adds and removes them, and their shape in responses.

const (
	payloadKeyTargets = "targets"
	payloadKeyAdded   = "added"
	payloadKeyRemoved = "removed"
	targetKeyCheck    = "checkUid"
	targetKeyGroup    = "checkGroupUid"
	targetKeyName     = "name"
)

var (
	// ErrTargetsNotDeclared is returned when targets are changed on an
	// incident a check opened: only a declared incident has targets.
	ErrTargetsNotDeclared = errors.New("only a declared incident has targets")
	// ErrTargetsIncidentResolved is returned when targets are changed on a
	// resolved incident (Decision 8).
	ErrTargetsIncidentResolved = errors.New("the targets of a resolved incident cannot change")
	// ErrTargetNotFound is returned when the incident has no such target.
	ErrTargetNotFound = errors.New("target not found")
)

// IncidentTargetResponse is one target of a declared incident: either a check
// (checkUid, checkSlug, checkName) or a check group (checkGroupUid,
// checkGroupSlug, checkGroupName). The uid addresses it for removal.
type IncidentTargetResponse struct {
	UID            string  `json:"uid"`
	CheckUID       *string `json:"checkUid,omitempty"`
	CheckSlug      *string `json:"checkSlug,omitempty"`
	CheckName      *string `json:"checkName,omitempty"`
	CheckGroupUID  *string `json:"checkGroupUid,omitempty"`
	CheckGroupSlug *string `json:"checkGroupSlug,omitempty"`
	CheckGroupName *string `json:"checkGroupName,omitempty"`
}

// ChangeTargetsRequest adds checks and check groups (UIDs or slugs) to a
// declared incident.
type ChangeTargetsRequest struct {
	IncidentUID string
	Checks      []string
	CheckGroups []string
	ActorUID    string
}

// resolvedTargets are the checks and groups a request named, deduplicated,
// in request order.
type resolvedTargets struct {
	checks []*models.Check
	groups []*models.CheckGroup
}

// singleCheck is the check when it is the only target, nil otherwise.
func (r *resolvedTargets) singleCheck() *models.Check {
	if len(r.checks) == 1 && len(r.groups) == 0 {
		return r.checks[0]
	}

	return nil
}

// rows builds the target rows of an incident.
func (r *resolvedTargets) rows(orgUID, incidentUID string, createdBy *string) []*models.IncidentTarget {
	out := make([]*models.IncidentTarget, 0, len(r.checks)+len(r.groups))

	for _, check := range r.checks {
		out = append(out, models.NewIncidentCheckTarget(orgUID, incidentUID, check.UID, createdBy))
	}

	for _, group := range r.groups {
		out = append(out, models.NewIncidentGroupTarget(orgUID, incidentUID, group.UID, createdBy))
	}

	// Rows list oldest first: a millisecond apart, they keep the request's
	// order on both engines whatever their timestamp precision.
	base := time.Now()
	for i, target := range out {
		target.CreatedAt = base.Add(time.Duration(i) * time.Millisecond)
	}

	return out
}

// payload lists the targets for an event payload: `[{checkUid|checkGroupUid, name}]`.
func (r *resolvedTargets) payload() []any {
	out := make([]any, 0, len(r.checks)+len(r.groups))

	for _, check := range r.checks {
		out = append(out, models.JSONMap{targetKeyCheck: check.UID, targetKeyName: displayCheckName(check)})
	}

	for _, group := range r.groups {
		out = append(out, models.JSONMap{targetKeyGroup: group.UID, targetKeyName: group.Name})
	}

	return out
}

// mergeRefs folds the legacy single reference into the list, trimmed, with
// empty entries dropped. Duplicates are dropped once resolved.
func mergeRefs(single string, list []string) []string {
	out := make([]string, 0, len(list)+1)

	for _, ref := range append([]string{single}, list...) {
		if ref = strings.TrimSpace(ref); ref != "" {
			out = append(out, ref)
		}
	}

	return out
}

// resolveTargetRefs resolves check and group references (UIDs or slugs). An
// unknown one refuses the whole request, so nothing is created.
func (s *Service) resolveTargetRefs(
	ctx context.Context, orgUID string, checkRefs, groupRefs []string,
) (*resolvedTargets, error) {
	if len(checkRefs)+len(groupRefs) > 2*models.MaxIncidentTargets {
		// Refuse a pathological list before resolving it one by one.
		return nil, ErrTooManyTargets
	}

	out := &resolvedTargets{}
	seen := make(map[string]bool)

	for _, ref := range checkRefs {
		check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, ref)
		if err != nil || check == nil {
			return nil, ErrDeclareCheckNotFound
		}

		if !seen[check.UID] {
			seen[check.UID] = true

			out.checks = append(out.checks, check)
		}
	}

	for _, ref := range groupRefs {
		group, err := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, ref)
		if err != nil || group == nil {
			return nil, ErrDeclareGroupNotFound
		}

		if !seen[group.UID] {
			seen[group.UID] = true

			out.groups = append(out.groups, group)
		}
	}

	return out, nil
}

// optionalUID returns nil for an empty UID.
func optionalUID(uid string) *string {
	if uid == "" {
		return nil
	}

	return &uid
}

// loadChangeableIncident loads a declared, open incident whose targets may
// change.
func (s *Service) loadChangeableIncident(ctx context.Context, orgUID, incidentUID string) (*models.Incident, error) {
	incident, err := s.GetIncidentByUID(ctx, orgUID, incidentUID)
	if err != nil {
		return nil, err
	}

	if !incident.IsDeclared() {
		return nil, ErrTargetsNotDeclared
	}

	if incident.State != models.IncidentStateActive {
		return nil, ErrTargetsIncidentResolved
	}

	return incident, nil
}

// AddIncidentTargets adds checks and check groups to an open declared
// incident (Decision 8). An existing target is a no-op. The automatic
// incidents already open on the newly covered checks attach to it.
func (s *Service) AddIncidentTargets(
	ctx context.Context, orgSlug string, req *ChangeTargetsRequest,
) (*IncidentResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	incident, err := s.loadChangeableIncident(ctx, org.UID, req.IncidentUID)
	if err != nil {
		return nil, err
	}

	resolved, err := s.resolveTargetRefs(ctx, org.UID, mergeRefs("", req.Checks), mergeRefs("", req.CheckGroups))
	if err != nil {
		return nil, err
	}

	existing, err := s.db.ListIncidentTargets(ctx, incident.UID)
	if err != nil {
		return nil, fmt.Errorf("failed to list incident targets: %w", err)
	}

	if len(existing)+len(resolved.checks)+len(resolved.groups) > models.MaxIncidentTargets {
		// Over-counts the ones already there, which is fine: they are no-ops
		// and a caller near the cap can drop them from the request.
		return nil, ErrTooManyTargets
	}

	rows := resolved.rows(org.UID, incident.UID, optionalUID(req.ActorUID))

	added, err := s.db.AddIncidentTargets(ctx, incident.UID, rows)
	if err != nil {
		return nil, fmt.Errorf("failed to add incident targets: %w", err)
	}

	if len(added) > 0 {
		s.recordTargetsChanged(ctx, incident, req.ActorUID, targetsPayload(resolved, added), []any{})

		// After the rows commit: a result processed meanwhile either saw the
		// row (and opened suppressed) or opened before it, and is attached here.
		s.attachCoveredIncidents(ctx, incident, added)
	}

	return s.incidentResponseWithTargets(ctx, org.UID, incident.UID)
}

// RemoveIncidentTarget removes one target from an open declared incident. The
// attached automatic incidents of the checks it no longer covers are
// re-evaluated like rollup children: recovered ones detach silently, failing
// ones page now.
func (s *Service) RemoveIncidentTarget(
	ctx context.Context, orgSlug, incidentUID, targetUID, actorUID string,
) (*IncidentResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	incident, err := s.loadChangeableIncident(ctx, org.UID, incidentUID)
	if err != nil {
		return nil, err
	}

	if _, parseErr := uuid.Parse(targetUID); parseErr != nil {
		return nil, ErrTargetNotFound
	}

	removed, err := s.db.RemoveIncidentTarget(ctx, incident.UID, targetUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTargetNotFound
		}

		return nil, fmt.Errorf("failed to remove incident target: %w", err)
	}

	s.recordTargetsChanged(ctx, incident, actorUID, []any{}, []any{s.targetEntry(ctx, org.UID, removed)})

	s.reEvaluateUncoveredChildren(ctx, incident)

	return s.incidentResponseWithTargets(ctx, org.UID, incident.UID)
}

// targetsPayload lists the rows actually inserted, named from what was
// resolved.
func targetsPayload(resolved *resolvedTargets, added []*models.IncidentTarget) []any {
	names := make(map[string]string, len(resolved.checks)+len(resolved.groups))

	for _, check := range resolved.checks {
		names[check.UID] = displayCheckName(check)
	}

	for _, group := range resolved.groups {
		names[group.UID] = group.Name
	}

	out := make([]any, 0, len(added))

	for _, target := range added {
		if target.IsGroup() {
			out = append(out, models.JSONMap{targetKeyGroup: *target.CheckGroupUID, targetKeyName: names[*target.CheckGroupUID]})
		} else {
			out = append(out, models.JSONMap{targetKeyCheck: *target.CheckUID, targetKeyName: names[*target.CheckUID]})
		}
	}

	return out
}

// targetEntry names one target row for an event payload.
func (s *Service) targetEntry(ctx context.Context, orgUID string, target *models.IncidentTarget) models.JSONMap {
	if target.IsGroup() {
		entry := models.JSONMap{targetKeyGroup: *target.CheckGroupUID}
		if group, err := s.db.GetCheckGroup(ctx, orgUID, *target.CheckGroupUID); err == nil && group != nil {
			entry[targetKeyName] = group.Name
		}

		return entry
	}

	entry := models.JSONMap{targetKeyCheck: *target.CheckUID}
	if check, err := s.db.GetCheckIncludingDeleted(ctx, orgUID, *target.CheckUID); err == nil && check != nil {
		entry[targetKeyName] = displayCheckName(check)
	}

	return entry
}

// recordTargetsChanged writes the incident.targets_changed timeline event.
// It never pages (queueLifecycleNotifications lists it as silent).
func (s *Service) recordTargetsChanged(
	ctx context.Context, incident *models.Incident, actorUID string, added, removed []any,
) {
	payload := models.JSONMap{payloadKeyAdded: added, payloadKeyRemoved: removed}
	if actorUID != "" {
		payload[payloadKeyActorUIDCamel] = actorUID
	}

	err := s.emitEvent(ctx, incident.OrganizationUID, models.EventTypeIncidentTargetsChanged, incident, payload)
	if err != nil {
		slog.WarnContext(ctx, "Failed to record incident targets change",
			"incidentUid", incident.UID, "error", err)
	}
}

// incidentResponseWithTargets re-reads the incident (its legacy check_uid may
// have moved) and returns it with its targets.
func (s *Service) incidentResponseWithTargets(
	ctx context.Context, orgUID, incidentUID string,
) (*IncidentResponse, error) {
	incident, err := s.GetIncidentByUID(ctx, orgUID, incidentUID)
	if err != nil {
		return nil, err
	}

	response := s.IncidentResponseFor(ctx, incident)

	return &response, nil
}

// IncidentResponseFor converts an incident to its API response, with its
// targets when it is a declared one.
func (s *Service) IncidentResponseFor(ctx context.Context, incident *models.Incident) IncidentResponse {
	response := incidentToResponse(incident)
	s.applyTargets(ctx, incident.OrganizationUID, []*models.Incident{incident}, []*IncidentResponse{&response})

	return response
}

// applyTargets fills the targets of the declared incidents of a page in three
// queries at most (targets, checks, groups), whatever the page size.
func (s *Service) applyTargets(
	ctx context.Context, orgUID string, incidents []*models.Incident, responses []*IncidentResponse,
) {
	var declaredUIDs []string

	for _, inc := range incidents {
		if inc.IsDeclared() {
			declaredUIDs = append(declaredUIDs, inc.UID)
		}
	}

	if len(declaredUIDs) == 0 {
		return
	}

	byIncident, err := s.db.ListIncidentTargetsByIncidentUIDs(ctx, declaredUIDs)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list incident targets for response", "error", err)

		return
	}

	checks, groups := s.loadTargetNames(ctx, orgUID, byIncident)

	for i, inc := range incidents {
		if !inc.IsDeclared() {
			continue
		}

		targets := byIncident[inc.UID]
		out := make([]IncidentTargetResponse, 0, len(targets))

		for _, target := range targets {
			out = append(out, targetToResponse(target, checks, groups))
		}

		responses[i].Targets = out
	}
}

// loadTargetNames batch-loads the checks and groups the targets name.
func (s *Service) loadTargetNames(
	ctx context.Context, orgUID string, byIncident map[string][]*models.IncidentTarget,
) (map[string]*models.Check, map[string]*models.CheckGroup) {
	var checkUIDs, groupUIDs []string

	for _, targets := range byIncident {
		for _, target := range targets {
			if target.IsGroup() {
				groupUIDs = append(groupUIDs, *target.CheckGroupUID)
			} else {
				checkUIDs = append(checkUIDs, *target.CheckUID)
			}
		}
	}

	checks := map[string]*models.Check{}

	if len(checkUIDs) > 0 {
		if loaded, err := s.db.GetChecksByUIDs(ctx, orgUID, checkUIDs); err == nil {
			checks = loaded
		}
	}

	groups := map[string]*models.CheckGroup{}

	if len(groupUIDs) > 0 {
		if loaded, err := s.db.GetCheckGroupsByUIDs(ctx, orgUID, groupUIDs); err == nil {
			groups = loaded
		}
	}

	return checks, groups
}

func targetToResponse(
	target *models.IncidentTarget, checks map[string]*models.Check, groups map[string]*models.CheckGroup,
) IncidentTargetResponse {
	resp := IncidentTargetResponse{UID: target.UID}

	if target.IsGroup() {
		resp.CheckGroupUID = target.CheckGroupUID
		if group, ok := groups[*target.CheckGroupUID]; ok {
			resp.CheckGroupSlug = &group.Slug
			resp.CheckGroupName = &group.Name
		}

		return resp
	}

	resp.CheckUID = target.CheckUID
	if check, ok := checks[*target.CheckUID]; ok {
		resp.CheckSlug = check.Slug
		resp.CheckName = check.Name
	}

	return resp
}
