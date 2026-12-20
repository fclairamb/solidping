// Package checkgroups provides HTTP handlers for check group management endpoints.
package checkgroups

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/slugs"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// slugFallback is the slug a group gets when its name has nothing usable
// ("日本", "🚀"), and the suffix a too-short name gets ("DE" -> "de-group").
const slugFallback = "group"

var (
	// ErrOrganizationNotFound is returned when an organization is not found.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrCheckGroupNotFound is returned when a check group is not found.
	ErrCheckGroupNotFound = errors.New("check group not found")
	// ErrSlugConflict is returned when a slug already exists.
	ErrSlugConflict = errors.New("slug already exists")
	// ErrInvalidSlugFormat is returned when a slug has an invalid format.
	ErrInvalidSlugFormat = errors.New("invalid slug format")
	// ErrParentNotFound is returned when parentUid names no group of the org.
	ErrParentNotFound = errors.New("parent group not found")
	// ErrParentCycle is returned when a group would sit under itself or under
	// one of its own sub-groups.
	ErrParentCycle = errors.New("a group cannot be moved under itself or one of its sub-groups")
	// ErrTooDeep is returned when a group and its sub-groups would go deeper
	// than models.MaxCheckGroupDepth levels.
	ErrTooDeep = errors.New("check groups are limited to 3 levels")
)

func validateSlug(slug string) error {
	if slug == "" {
		return nil
	}

	if _, err := uuid.Parse(slug); err == nil {
		return ErrInvalidSlugFormat
	}

	if !slugs.Entity().Valid(slug) {
		return ErrInvalidSlugFormat
	}

	return nil
}

// GenerateSlug derives the slug a group named name would get, before any
// numeric suffix. It always satisfies the slug rule (internal/slugs).
func GenerateSlug(name string) string {
	return slugs.Entity().Generate(name, slugFallback)
}

// Service provides business logic for check group management.
type Service struct {
	db         db.Service
	reconciler StatusPageReconciler
	// maintenanceCache drops the maintenance-window resolver's cache after a
	// write that changes a check's group membership (issue #1627). Optional;
	// nil = not wired (unit tests).
	maintenanceCache MaintenanceCacheInvalidator
}

// MaintenanceCacheInvalidator drops the process's cached maintenance-window
// definitions (issue #1627). Kept local so checkgroups does not import the
// handler package that owns the shared resolver.
type MaintenanceCacheInvalidator interface {
	InvalidateAll()
}

// StatusPageReconciler is the small best-effort contract needed after a group
// is deleted. Kept local to avoid coupling checkgroups to statuspages.
type StatusPageReconciler interface {
	ReconcileOrgSelectors(ctx context.Context, orgUID string)
}

// NewService creates a new check groups service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService}
}

// SetStatusPageReconciler wires dynamic status-page membership. Optional: a
// group delete must never fail merely because a page cannot be reconciled.
func (s *Service) SetStatusPageReconciler(reconciler StatusPageReconciler) {
	s.reconciler = reconciler
}

// SetMaintenanceCacheInvalidator wires the shared maintenance resolver, so a
// group move/delete that changes which windows cover its member checks re-
// resolves on the next probe (issue #1627). Optional: nil relies on CacheTTL.
func (s *Service) SetMaintenanceCacheInvalidator(inv MaintenanceCacheInvalidator) {
	s.maintenanceCache = inv
}

func (s *Service) invalidateMaintenanceCache() {
	if s.maintenanceCache != nil {
		s.maintenanceCache.InvalidateAll()
	}
}

// CheckGroupResponse represents a check group in API responses.
type CheckGroupResponse struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	// ParentUID is the parent group, absent for a top-level group (spec
	// 2026-12-08-02).
	ParentUID   *string `json:"parentUid,omitempty"`
	Description *string `json:"description,omitempty"`
	SortOrder   int16   `json:"sortOrder"`
	// CheckCount is the number of checks directly in the group, not in its
	// sub-groups: it is what a delete leaves without a group.
	CheckCount int `json:"checkCount"`
	// Status is the derived, read-time rollup of enabled member checks'
	// statuses (spec 2026-08-01-01): see models.RollupGroupStatus for the
	// exact rules. Never stored — recomputed on every read. It covers the
	// checks of the sub-groups too, and so does MemberStatusCounts.
	Status string `json:"status"`
	// MemberStatusCounts is the per-status count of enabled member checks
	// (wire status name -> count), omitting statuses with zero members, so
	// clients can render e.g. "3/4 up" without a second call.
	MemberStatusCounts map[string]int `json:"memberStatusCounts,omitempty"`
	// EscalationPolicyUID is the group-level escalation policy that its member
	// checks inherit when they have no policy of their own. nil = no group
	// policy (checks then fall back to the org default, then none).
	EscalationPolicyUID *string `json:"escalationPolicyUid,omitempty"`
	// CanEdit tells whether the caller may change the group and the checks in
	// it: always for the user role and above, through a team for a viewer
	// (spec 2026-12-08-03).
	CanEdit   bool      `json:"canEdit"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CreateCheckGroupRequest represents a request to create a new check group.
type CreateCheckGroupRequest struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	// ParentUID creates the group under another group (UID or slug).
	ParentUID           *string `json:"parentUid"`
	Description         *string `json:"description"`
	SortOrder           *int16  `json:"sortOrder"`
	EscalationPolicyUID *string `json:"escalationPolicyUid"`
}

// UpdateCheckGroupRequest represents a request to update a check group.
type UpdateCheckGroupRequest struct {
	Name        *string `json:"name,omitempty"`
	Slug        *string `json:"slug,omitempty"`
	Description *string `json:"description,omitempty"`
	SortOrder   *int16  `json:"sortOrder,omitempty"`
	// EscalationPolicyUID: a non-empty UID sets the group policy; an empty
	// string clears it; omit to leave unchanged.
	EscalationPolicyUID *string `json:"escalationPolicyUid,omitempty"`
	// ParentUID moves the group: a group UID or slug puts it under that
	// group, an empty string moves it to the top level, omit to leave it.
	ParentUID *string `json:"parentUid,omitempty"`
}

// ListCheckGroups retrieves all check groups for an organization.
func (s *Service) ListCheckGroups(ctx context.Context, orgSlug string) ([]CheckGroupResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	groups, err := s.db.ListCheckGroups(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	statusCounts, err := s.db.GetCheckGroupStatusCounts(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	scope := teamaccess.FromContext(ctx)
	responses := make([]CheckGroupResponse, len(groups))
	for i, g := range groups {
		responses[i] = convertGroupToResponse(g, statusCounts[g.UID])
		responses[i].CanEdit = scope.CanEditGroup(g.UID)
	}

	return responses, nil
}

// CreateCheckGroup creates a new check group.
func (s *Service) CreateCheckGroup(
	ctx context.Context, orgSlug string, req CreateCheckGroupRequest,
) (CheckGroupResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckGroupResponse{}, ErrOrganizationNotFound
	}

	if req.Name == "" {
		return CheckGroupResponse{}, ErrInvalidSlugFormat
	}

	slug, err := s.resolveCreateSlug(ctx, org.UID, req.Slug, req.Name)
	if err != nil {
		return CheckGroupResponse{}, err
	}

	group := models.NewCheckGroup(org.UID, req.Name, slug)

	if req.ParentUID != nil && *req.ParentUID != "" {
		parentUID, errParent := s.resolveParent(ctx, org.UID, "", *req.ParentUID)
		if errParent != nil {
			return CheckGroupResponse{}, errParent
		}

		group.ParentUID = &parentUID
	}

	// A team creates sub-groups of its groups; a top-level group needs the
	// user role (spec 2026-12-08-03).
	if !teamaccess.FromContext(ctx).CanEditIn(group.ParentUID) {
		return CheckGroupResponse{}, teamaccess.ErrForbidden
	}

	if req.Description != nil {
		group.Description = req.Description
	}

	if req.SortOrder != nil {
		group.SortOrder = *req.SortOrder
	}

	if req.EscalationPolicyUID != nil && *req.EscalationPolicyUID != "" {
		group.EscalationPolicyUID = req.EscalationPolicyUID
	}

	if err := s.db.CreateCheckGroup(ctx, group); err != nil {
		return CheckGroupResponse{}, err
	}

	// A brand-new group has no member checks yet — no query needed, the
	// rollup of an empty/nil counts map is always "created".
	resp := convertGroupToResponse(group, nil)
	resp.CanEdit = true

	return resp, nil
}

// GetCheckGroup retrieves a single check group by UID or slug.
func (s *Service) GetCheckGroup(
	ctx context.Context, orgSlug, identifier string,
) (CheckGroupResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckGroupResponse{}, ErrOrganizationNotFound
	}

	group, err := s.db.GetCheckGroupByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || group == nil {
		return CheckGroupResponse{}, ErrCheckGroupNotFound
	}

	return s.fetchGroupResponse(ctx, org.UID, group.UID)
}

// UpdateCheckGroup updates an existing check group.
func (s *Service) UpdateCheckGroup(
	ctx context.Context, orgSlug, identifier string, req UpdateCheckGroupRequest,
) (CheckGroupResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckGroupResponse{}, ErrOrganizationNotFound
	}

	group, err := s.db.GetCheckGroupByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || group == nil {
		return CheckGroupResponse{}, ErrCheckGroupNotFound
	}

	if !teamaccess.FromContext(ctx).CanEditGroup(group.UID) {
		return CheckGroupResponse{}, teamaccess.ErrForbidden
	}

	if errSlug := s.checkNewSlug(ctx, org.UID, group, req.Slug); errSlug != nil {
		return CheckGroupResponse{}, errSlug
	}

	update := models.CheckGroupUpdate{
		Name:        req.Name,
		Slug:        req.Slug,
		Description: req.Description,
		SortOrder:   req.SortOrder,
	}

	// Escalation policy: empty string clears, non-empty sets, omission leaves
	// untouched (mirrors the check form's inherit/set/silent semantics).
	if req.EscalationPolicyUID != nil {
		if *req.EscalationPolicyUID == "" {
			update.ClearEscalationPolicyUID = true
		} else {
			update.EscalationPolicyUID = req.EscalationPolicyUID
		}
	}

	moved, err := s.applyParentChange(ctx, org.UID, group, req.ParentUID, &update)
	if err != nil {
		return CheckGroupResponse{}, err
	}

	if errUpdate := s.db.UpdateCheckGroup(ctx, org.UID, group.UID, &update); errUpdate != nil {
		return CheckGroupResponse{}, errUpdate
	}

	// A parent move changes which maintenance windows cover the group's
	// subtree (issue #1627).
	if moved {
		s.invalidateMaintenanceCache()
	}

	// A status page section that selects a group shows its sub-groups' checks:
	// a move changes which checks it shows.
	if moved && s.reconciler != nil {
		s.reconciler.ReconcileOrgSelectors(ctx, org.UID)
	}

	return s.fetchGroupResponse(ctx, org.UID, group.UID)
}

// checkNewSlug validates the slug an update sets, and refuses one another
// group of the org already uses. A nil or empty slug is no change.
func (s *Service) checkNewSlug(ctx context.Context, orgUID string, group *models.CheckGroup, slug *string) error {
	if slug == nil || *slug == "" {
		return nil
	}

	if errValidate := validateSlug(*slug); errValidate != nil {
		return errValidate
	}

	if *slug == group.Slug {
		return nil
	}

	existing, errGet := s.db.GetCheckGroupBySlug(ctx, orgUID, *slug)
	if errGet != nil && !errors.Is(errGet, sql.ErrNoRows) {
		return errGet
	}

	if existing != nil {
		return ErrSlugConflict
	}

	return nil
}

// fetchGroupResponse re-fetches a group by UID and its member status counts,
// combining them into the API response. Shared by GetCheckGroup and
// UpdateCheckGroup's post-write refetch.
func (s *Service) fetchGroupResponse(ctx context.Context, orgUID, groupUID string) (CheckGroupResponse, error) {
	group, err := s.db.GetCheckGroup(ctx, orgUID, groupUID)
	if err != nil {
		return CheckGroupResponse{}, err
	}

	statusCounts, err := s.db.GetCheckGroupStatusCounts(ctx, orgUID)
	if err != nil {
		return CheckGroupResponse{}, err
	}

	resp := convertGroupToResponse(group, statusCounts[group.UID])
	resp.CanEdit = teamaccess.FromContext(ctx).CanEditGroup(group.UID)

	return resp, nil
}

// DeleteCheckGroup deletes a check group by UID or slug (soft delete).
func (s *Service) DeleteCheckGroup(ctx context.Context, orgSlug, identifier string) error {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return ErrOrganizationNotFound
	}

	group, err := s.db.GetCheckGroupByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || group == nil {
		return ErrCheckGroupNotFound
	}

	// A team deletes the sub-groups of its groups, never the linked group
	// itself: deleting is a change to the parent (spec 2026-12-08-03).
	if !teamaccess.FromContext(ctx).CanEditIn(group.ParentUID) {
		return teamaccess.ErrForbidden
	}

	if err := s.db.DeleteCheckGroup(ctx, group.UID); err != nil {
		return err
	}
	// Deleting a group detaches its member checks and re-parents its
	// sub-groups, changing which windows cover them (issue #1627).
	s.invalidateMaintenanceCache()
	if s.reconciler != nil {
		s.reconciler.ReconcileOrgSelectors(ctx, org.UID)
	}
	return nil
}

// convertGroupToResponse builds the API response for a group given the
// per-status counts of its enabled member checks (nil/empty for a group with
// no such members, e.g. one that was just created).
func convertGroupToResponse(group *models.CheckGroup, statusCounts map[models.CheckStatus]int) CheckGroupResponse {
	rollup := models.RollupGroupStatus(statusCounts)

	var memberStatusCounts map[string]int
	if len(statusCounts) > 0 {
		memberStatusCounts = make(map[string]int, len(statusCounts))

		for status, count := range statusCounts {
			if count == 0 {
				continue
			}

			memberStatusCounts[status.String()] = count
		}
	}

	return CheckGroupResponse{
		UID:                 group.UID,
		Name:                group.Name,
		Slug:                group.Slug,
		ParentUID:           group.ParentUID,
		Description:         group.Description,
		SortOrder:           group.SortOrder,
		CheckCount:          group.CheckCount,
		Status:              rollup.String(),
		MemberStatusCounts:  memberStatusCounts,
		EscalationPolicyUID: group.EscalationPolicyUID,
		CreatedAt:           group.CreatedAt,
		UpdatedAt:           group.UpdatedAt,
	}
}

// slugTaken reports whether a slug is used by a live group of the org.
func (s *Service) slugTaken(orgUID string) slugs.Taken {
	return func(ctx context.Context, slug string) (bool, error) {
		existing, err := s.db.GetCheckGroupBySlug(ctx, orgUID, slug)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}

		return existing != nil, nil
	}
}

// resolveCreateSlug settles the slug of a new group. A slug the caller typed
// is validated and must be free (a clash is ErrSlugConflict, never a silent
// rename); an absent one is generated from the name and suffixed when taken.
func (s *Service) resolveCreateSlug(ctx context.Context, orgUID, requested, name string) (string, error) {
	if requested == "" {
		return s.resolveGeneratedSlug(ctx, orgUID, name)
	}

	if err := validateSlug(requested); err != nil {
		return "", err
	}

	used, err := s.slugTaken(orgUID)(ctx, requested)
	if err != nil {
		return "", err
	}

	if used {
		return "", ErrSlugConflict
	}

	return requested, nil
}

// resolveGeneratedSlug derives a slug from name and walks -2, -3, ... until
// one is free in the org.
func (s *Service) resolveGeneratedSlug(ctx context.Context, orgUID, name string) (string, error) {
	slug, err := slugs.Entity().Resolve(ctx, GenerateSlug(name), s.slugTaken(orgUID))
	if errors.Is(err, slugs.ErrExhausted) {
		return "", ErrSlugConflict
	}

	return slug, err
}

// SlugSuggestion is the slug a create with an empty slug would store right
// now, so a client can show it before the user clicks Create.
type SlugSuggestion struct {
	// Slug is the slug the group would get.
	Slug string `json:"slug"`
	// Base is the slug derived from the name, before any numeric suffix.
	Base string `json:"base"`
	// Taken is true when Base is already used, so Slug carries a suffix.
	Taken bool `json:"taken"`
}

// SuggestSlug answers which slug CreateCheckGroup would generate for name. It
// is a preview: another create can take the slug before this one runs, and
// the create then moves on to the next free suffix.
func (s *Service) SuggestSlug(ctx context.Context, orgSlug, name string) (SlugSuggestion, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return SlugSuggestion{}, ErrOrganizationNotFound
	}

	slug, err := s.resolveGeneratedSlug(ctx, org.UID, name)
	if err != nil {
		return SlugSuggestion{}, err
	}

	base := GenerateSlug(name)

	return SlugSuggestion{Slug: slug, Base: base, Taken: slug != base}, nil
}

// applyParentChange validates a requested move and records it on update. It
// reports whether the parent actually changes. requested nil leaves the parent
// as it is, "" moves the group to the top level.
func (s *Service) applyParentChange(
	ctx context.Context, orgUID string, group *models.CheckGroup, requested *string, update *models.CheckGroupUpdate,
) (bool, error) {
	if requested == nil {
		return false, nil
	}

	current := ""
	if group.ParentUID != nil {
		current = *group.ParentUID
	}

	scope := teamaccess.FromContext(ctx)

	if *requested == "" {
		if current == "" {
			return false, nil
		}

		// Moving needs the edit right on the source and the destination; the
		// top level is only for the user role (spec 2026-12-08-03).
		if !scope.CanEditIn(group.ParentUID) || !scope.CanEditIn(nil) {
			return false, teamaccess.ErrForbidden
		}

		update.ClearParentUID = true

		return true, nil
	}

	parentUID, err := s.resolveParent(ctx, orgUID, group.UID, *requested)
	if err != nil {
		return false, err
	}

	if parentUID == current {
		return false, nil
	}

	if !scope.CanEditIn(group.ParentUID) || !scope.CanEditIn(&parentUID) {
		return false, teamaccess.ErrForbidden
	}

	update.ParentUID = &parentUID

	return true, nil
}

// resolveParent turns a parent reference (UID or slug) into the UID of a live
// group of the org, and checks that groupUID (empty for a new group) can sit
// under it: not under itself or its own sub-groups, and no deeper than
// models.MaxCheckGroupDepth levels, its own sub-groups included.
func (s *Service) resolveParent(ctx context.Context, orgUID, groupUID, reference string) (string, error) {
	groups, err := s.db.ListCheckGroups(ctx, orgUID)
	if err != nil {
		return "", err
	}

	tree := models.NewCheckGroupTree(groups)

	parent := tree.Get(reference)
	if parent == nil {
		for _, candidate := range groups {
			if candidate.Slug == reference {
				parent = candidate

				break
			}
		}
	}

	if parent == nil {
		return "", ErrParentNotFound
	}

	height := 1
	if groupUID != "" {
		if tree.IsInSubtree(groupUID, parent.UID) {
			return "", ErrParentCycle
		}

		height = tree.Height(groupUID)
	}

	if tree.Depth(parent.UID)+height > models.MaxCheckGroupDepth {
		return "", ErrTooDeep
	}

	return parent.UID, nil
}

// GroupTeamResponse is one team with a right on a check group.
type GroupTeamResponse struct {
	TeamUID  string `json:"teamUid"`
	TeamSlug string `json:"teamSlug"`
	TeamName string `json:"teamName"`
	Access   string `json:"access"`
	// InheritedFrom names the parent group the right comes from; absent when
	// the team is linked to this group itself.
	InheritedFrom *GroupRef `json:"inheritedFrom,omitempty"`
}

// GroupRef names a check group.
type GroupRef struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// GroupTeamsResponse wraps the teams of a check group.
type GroupTeamsResponse struct {
	Data []GroupTeamResponse `json:"data"`
}

// ListCheckGroupTeams returns the teams with a right on the group: its own
// links first, then the ones it inherits from its parents, nearest first
// (spec 2026-12-08-03).
func (s *Service) ListCheckGroupTeams(
	ctx context.Context, orgSlug, identifier string,
) (GroupTeamsResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return GroupTeamsResponse{}, ErrOrganizationNotFound
	}

	group, err := s.db.GetCheckGroupByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || group == nil {
		return GroupTeamsResponse{}, ErrCheckGroupNotFound
	}

	groups, err := s.db.ListCheckGroups(ctx, org.UID)
	if err != nil {
		return GroupTeamsResponse{}, err
	}

	teams, err := s.db.ListTeams(ctx, org.UID)
	if err != nil {
		return GroupTeamsResponse{}, err
	}

	teamsByUID := make(map[string]*models.Team, len(teams))
	for _, team := range teams {
		teamsByUID[team.UID] = team
	}

	out := GroupTeamsResponse{Data: []GroupTeamResponse{}}

	for _, holder := range models.NewCheckGroupTree(groups).Ancestors(group.UID) {
		links, errLinks := s.db.ListTeamLinks(ctx, org.UID, db.TeamLinkFilter{
			EntityType: models.TeamEntityCheckGroup, EntityUID: holder.UID,
		})
		if errLinks != nil {
			return GroupTeamsResponse{}, errLinks
		}

		for _, link := range links {
			team, ok := teamsByUID[link.TeamUID]
			if !ok {
				continue
			}

			item := GroupTeamResponse{
				TeamUID: team.UID, TeamSlug: team.Slug, TeamName: team.Name, Access: string(link.Access),
			}
			if holder.UID != group.UID {
				item.InheritedFrom = &GroupRef{UID: holder.UID, Slug: holder.Slug, Name: holder.Name}
			}

			out.Data = append(out.Data, item)
		}
	}

	return out, nil
}
