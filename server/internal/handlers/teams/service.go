// Package teams serves the teams of an organization (spec 2026-12-08-03,
// discussion #1257): named lists of members, linked to entities of the
// organization with a right. The whole surface is org-admin only; what a team
// right lets a member do is decided by internal/teamaccess.
package teams

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/slugs"
)

// slugFallback is the slug a team gets when its name has nothing usable.
const slugFallback = "team"

// auditKeyAction is the payload key saying what a members or links event did.
const auditKeyAction = "action"

// maxSlugAttempts bounds the numeric suffixes tried for a generated slug.
const maxSlugAttempts = 100

var (
	// ErrOrganizationNotFound is returned when the organization does not exist.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrTeamNotFound is returned when no live team has this UID or slug.
	ErrTeamNotFound = errors.New("team not found")
	// ErrNameRequired is returned when a team is created or renamed without a name.
	ErrNameRequired = errors.New("name is required")
	// ErrInvalidSlug is returned when a slug breaks the slug rule.
	ErrInvalidSlug = errors.New("invalid slug format")
	// ErrSlugConflict is returned when another team of the org has the slug.
	ErrSlugConflict = errors.New("slug already exists")
	// ErrNotAMember is returned when the user to add is not a member of the org.
	ErrNotAMember = errors.New("user is not a member of this organization")
	// ErrInvalidEntityType is returned for an entity type that cannot be linked.
	ErrInvalidEntityType = errors.New("invalid entity type")
	// ErrInvalidAccess is returned for an access other than view or edit.
	ErrInvalidAccess = errors.New("invalid access")
	// ErrEntityNotFound is returned when the linked entity does not exist.
	ErrEntityNotFound = errors.New("entity not found")
	// ErrLinkNotFound is returned when the team has no link to the entity.
	ErrLinkNotFound = errors.New("link not found")
	// ErrMemberNotInTeam is returned when removing a user the team does not hold.
	ErrMemberNotInTeam = errors.New("user is not in this team")
)

// Service implements the teams API.
type Service struct {
	db db.Service
}

// NewService constructs a Service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService}
}

// TeamMemberResponse is one member of a team.
type TeamMemberResponse struct {
	UserUID   string    `json:"userUid"`
	Email     string    `json:"email"`
	Name      string    `json:"name,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// TeamLinkResponse is one right of a team on an entity.
type TeamLinkResponse struct {
	UID        string `json:"uid"`
	EntityType string `json:"entityType"`
	EntityUID  string `json:"entityUid"`
	// EntityName and EntitySlug name the entity, when it still exists.
	EntityName string    `json:"entityName,omitempty"`
	EntitySlug string    `json:"entitySlug,omitempty"`
	Access     string    `json:"access"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// TeamResponse is a team with its members and links.
type TeamResponse struct {
	UID         string               `json:"uid"`
	Slug        string               `json:"slug"`
	Name        string               `json:"name"`
	Description *string              `json:"description,omitempty"`
	Members     []TeamMemberResponse `json:"members"`
	Links       []TeamLinkResponse   `json:"links"`
	CreatedAt   time.Time            `json:"createdAt"`
	UpdatedAt   time.Time            `json:"updatedAt"`
}

// ListResponse wraps the teams of an organization.
type ListResponse struct {
	Data []TeamResponse `json:"data"`
}

// CreateRequest is the body of POST /orgs/:org/teams.
type CreateRequest struct {
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
}

// UpdateRequest is the body of PATCH /orgs/:org/teams/:team. An empty
// description clears it.
type UpdateRequest struct {
	Name        *string `json:"name"`
	Slug        *string `json:"slug"`
	Description *string `json:"description"`
}

// SetLinkRequest is the body of PUT /orgs/:org/teams/:team/links.
type SetLinkRequest struct {
	EntityType string `json:"entityType"`
	EntityUID  string `json:"entityUid"`
	Access     string `json:"access"`
}

// List returns every team of the organization with its members and links.
func (s *Service) List(ctx context.Context, orgSlug string) (ListResponse, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return ListResponse{}, err
	}

	teams, err := s.db.ListTeams(ctx, org.UID)
	if err != nil {
		return ListResponse{}, err
	}

	names, err := s.entityNames(ctx, org.UID)
	if err != nil {
		return ListResponse{}, err
	}

	out := ListResponse{Data: make([]TeamResponse, 0, len(teams))}

	for _, team := range teams {
		resp, errResp := s.response(ctx, org.UID, team, names)
		if errResp != nil {
			return ListResponse{}, errResp
		}

		out.Data = append(out.Data, resp)
	}

	return out, nil
}

// Get returns one team by UID or slug.
func (s *Service) Get(ctx context.Context, orgSlug, identifier string) (TeamResponse, error) {
	org, team, err := s.team(ctx, orgSlug, identifier)
	if err != nil {
		return TeamResponse{}, err
	}

	return s.fullResponse(ctx, org.UID, team)
}

// Create adds a team.
func (s *Service) Create(ctx context.Context, orgSlug string, req CreateRequest) (TeamResponse, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return TeamResponse{}, err
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		return TeamResponse{}, ErrNameRequired
	}

	slug, err := s.createSlug(ctx, org.UID, req.Slug, name)
	if err != nil {
		return TeamResponse{}, err
	}

	team := models.NewTeam(org.UID, name, slug)
	if req.Description != nil && strings.TrimSpace(*req.Description) != "" {
		description := strings.TrimSpace(*req.Description)
		team.Description = &description
	}

	if err := s.db.CreateTeam(ctx, team); err != nil {
		return TeamResponse{}, err
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeTeamCreated, auditTarget(team), nil)

	return s.fullResponse(ctx, org.UID, team)
}

// Update renames a team, changes its slug or its description.
func (s *Service) Update(
	ctx context.Context, orgSlug, identifier string, req UpdateRequest,
) (TeamResponse, error) {
	org, team, err := s.team(ctx, orgSlug, identifier)
	if err != nil {
		return TeamResponse{}, err
	}

	update := models.TeamUpdate{}
	changed := []string{}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return TeamResponse{}, ErrNameRequired
		}

		if name != team.Name {
			update.Name = &name
			changed = append(changed, "name")
		}
	}

	if req.Slug != nil && *req.Slug != team.Slug {
		if errSlug := s.checkSlug(ctx, org.UID, *req.Slug); errSlug != nil {
			return TeamResponse{}, errSlug
		}

		update.Slug = req.Slug
		changed = append(changed, "slug")
	}

	if req.Description != nil {
		description := strings.TrimSpace(*req.Description)
		update.Description = &description
		changed = append(changed, "description")
	}

	if len(changed) > 0 {
		if errUpdate := s.db.UpdateTeam(ctx, team.UID, &update); errUpdate != nil {
			return TeamResponse{}, errUpdate
		}

		audit.Record(ctx, s.db, org.UID, models.EventTypeTeamUpdated, auditTarget(team),
			models.JSONMap{"changed": changed})
	}

	updated, err := s.db.GetTeam(ctx, org.UID, team.UID)
	if err != nil {
		return TeamResponse{}, err
	}

	return s.fullResponse(ctx, org.UID, updated)
}

// Delete removes a team, its members and its links. The rights it gave end
// with it.
func (s *Service) Delete(ctx context.Context, orgSlug, identifier string) error {
	org, team, err := s.team(ctx, orgSlug, identifier)
	if err != nil {
		return err
	}

	if err := s.db.DeleteTeam(ctx, team.UID); err != nil {
		return err
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeTeamDeleted, auditTarget(team), nil)

	return nil
}

// AddMember puts a member of the organization in the team. Adding a user the
// team already holds changes nothing.
func (s *Service) AddMember(ctx context.Context, orgSlug, identifier, userUID string) (TeamResponse, error) {
	org, team, err := s.team(ctx, orgSlug, identifier)
	if err != nil {
		return TeamResponse{}, err
	}

	if _, errMember := s.db.GetMemberByUserAndOrg(ctx, userUID, org.UID); errMember != nil {
		return TeamResponse{}, ErrNotAMember
	}

	added, err := s.db.AddTeamMember(ctx, models.NewTeamMember(org.UID, team.UID, userUID))
	if err != nil {
		return TeamResponse{}, err
	}

	if added {
		audit.Record(ctx, s.db, org.UID, models.EventTypeTeamMembersChanged, auditTarget(team),
			models.JSONMap{auditKeyAction: "added", "userUid": userUID})
	}

	return s.fullResponse(ctx, org.UID, team)
}

// RemoveMember takes a user out of the team.
func (s *Service) RemoveMember(ctx context.Context, orgSlug, identifier, userUID string) error {
	org, team, err := s.team(ctx, orgSlug, identifier)
	if err != nil {
		return err
	}

	removed, err := s.db.RemoveTeamMember(ctx, team.UID, userUID)
	if err != nil {
		return err
	}

	if !removed {
		return ErrMemberNotInTeam
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeTeamMembersChanged, auditTarget(team),
		models.JSONMap{auditKeyAction: "removed", "userUid": userUID})

	return nil
}

// SetLink gives the team a right on an entity, or changes the right it has.
func (s *Service) SetLink(ctx context.Context, orgSlug, identifier string, req SetLinkRequest) (TeamResponse, error) {
	org, team, err := s.team(ctx, orgSlug, identifier)
	if err != nil {
		return TeamResponse{}, err
	}

	entityType := models.TeamEntityType(req.EntityType)
	if !entityType.Valid() {
		return TeamResponse{}, ErrInvalidEntityType
	}

	access := models.TeamAccess(req.Access)
	if !access.Valid() {
		return TeamResponse{}, ErrInvalidAccess
	}

	entityUID, err := s.resolveEntity(ctx, org.UID, entityType, req.EntityUID)
	if err != nil {
		return TeamResponse{}, err
	}

	link := models.NewTeamLink(org.UID, team.UID, entityType, entityUID, access)
	if err := s.db.SetTeamLink(ctx, link); err != nil {
		return TeamResponse{}, err
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeTeamLinksChanged, auditTarget(team), models.JSONMap{
		auditKeyAction: "set", "entityType": string(entityType), "entityUid": entityUID, "access": string(access),
	})

	return s.fullResponse(ctx, org.UID, team)
}

// RemoveLink takes the team's right on an entity away.
func (s *Service) RemoveLink(ctx context.Context, orgSlug, identifier, entityType, entityUID string) error {
	org, team, err := s.team(ctx, orgSlug, identifier)
	if err != nil {
		return err
	}

	kind := models.TeamEntityType(entityType)
	if !kind.Valid() {
		return ErrInvalidEntityType
	}

	removed, err := s.db.RemoveTeamLink(ctx, team.UID, kind, entityUID)
	if err != nil {
		return err
	}

	if !removed {
		return ErrLinkNotFound
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeTeamLinksChanged, auditTarget(team), models.JSONMap{
		auditKeyAction: "removed", "entityType": entityType, "entityUid": entityUID,
	})

	return nil
}

func (s *Service) org(ctx context.Context, orgSlug string) (*models.Organization, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	return org, nil
}

func (s *Service) team(ctx context.Context, orgSlug, identifier string) (*models.Organization, *models.Team, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return nil, nil, err
	}

	team, err := s.db.GetTeam(ctx, org.UID, identifier)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrTeamNotFound
	}

	if err != nil {
		return nil, nil, err
	}

	return org, team, nil
}

// resolveEntity checks that the entity exists in the organization and
// returns its UID (a check group can be named by slug).
func (s *Service) resolveEntity(
	ctx context.Context, orgUID string, entityType models.TeamEntityType, identifier string,
) (string, error) {
	switch entityType {
	case models.TeamEntityCheckGroup:
		group, err := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, identifier)
		if err != nil || group == nil {
			return "", ErrEntityNotFound
		}

		return group.UID, nil
	default:
		return "", ErrInvalidEntityType
	}
}

func (s *Service) createSlug(ctx context.Context, orgUID, requested, name string) (string, error) {
	if requested != "" {
		if err := s.checkSlug(ctx, orgUID, requested); err != nil {
			return "", err
		}

		return requested, nil
	}

	base := slugs.Entity().Generate(name, slugFallback)

	for attempt := 1; attempt <= maxSlugAttempts; attempt++ {
		candidate := base
		if attempt > 1 {
			candidate = fmt.Sprintf("%s-%d", base, attempt)
		}

		if err := s.checkSlug(ctx, orgUID, candidate); err == nil {
			return candidate, nil
		} else if !errors.Is(err, ErrSlugConflict) {
			return "", err
		}
	}

	return "", ErrSlugConflict
}

func (s *Service) checkSlug(ctx context.Context, orgUID, slug string) error {
	if _, err := uuid.Parse(slug); err == nil || !slugs.Entity().Valid(slug) {
		return ErrInvalidSlug
	}

	_, err := s.db.GetTeam(ctx, orgUID, slug)
	if err == nil {
		return ErrSlugConflict
	}

	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}

	return err
}

type entityName struct{ name, slug string }

// entityNames names the entities a link can point to, by UID.
func (s *Service) entityNames(ctx context.Context, orgUID string) (map[string]entityName, error) {
	groups, err := s.db.ListCheckGroups(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	names := make(map[string]entityName, len(groups))
	for _, group := range groups {
		names[string(models.TeamEntityCheckGroup)+":"+group.UID] = entityName{group.Name, group.Slug}
	}

	return names, nil
}

func (s *Service) fullResponse(ctx context.Context, orgUID string, team *models.Team) (TeamResponse, error) {
	names, err := s.entityNames(ctx, orgUID)
	if err != nil {
		return TeamResponse{}, err
	}

	return s.response(ctx, orgUID, team, names)
}

func (s *Service) response(
	ctx context.Context, orgUID string, team *models.Team, names map[string]entityName,
) (TeamResponse, error) {
	members, err := s.db.ListTeamMembers(ctx, orgUID, team.UID)
	if err != nil {
		return TeamResponse{}, err
	}

	links, err := s.db.ListTeamLinks(ctx, orgUID, db.TeamLinkFilter{TeamUID: team.UID})
	if err != nil {
		return TeamResponse{}, err
	}

	resp := TeamResponse{
		UID:         team.UID,
		Slug:        team.Slug,
		Name:        team.Name,
		Description: team.Description,
		Members:     make([]TeamMemberResponse, 0, len(members)),
		Links:       make([]TeamLinkResponse, 0, len(links)),
		CreatedAt:   team.CreatedAt,
		UpdatedAt:   team.UpdatedAt,
	}

	for _, member := range members {
		item := TeamMemberResponse{UserUID: member.UserUID, CreatedAt: member.CreatedAt}
		if member.User != nil {
			item.Email = member.User.Email
			item.Name = member.User.Name
		}

		resp.Members = append(resp.Members, item)
	}

	for _, link := range links {
		item := TeamLinkResponse{
			UID:        link.UID,
			EntityType: string(link.EntityType),
			EntityUID:  link.EntityUID,
			Access:     string(link.Access),
			CreatedAt:  link.CreatedAt,
			UpdatedAt:  link.UpdatedAt,
		}

		if named, ok := names[string(link.EntityType)+":"+link.EntityUID]; ok {
			item.EntityName = named.name
			item.EntitySlug = named.slug
		}

		resp.Links = append(resp.Links, item)
	}

	return resp, nil
}

func auditTarget(team *models.Team) audit.Target {
	return audit.Target{Type: "team", UID: team.UID, Name: team.Name}
}
