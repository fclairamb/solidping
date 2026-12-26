package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// IsCanonicalUID reports whether value is written as a UID is stored. Check a
// value taken from a URL with it before comparing it with a uuid column:
// Postgres answers anything else with an error, and uuid.Parse alone accepts
// spellings Postgres does not (urn:uuid:…).
func IsCanonicalUID(value string) bool {
	parsed, err := uuid.Parse(value)

	return err == nil && strings.EqualFold(parsed.String(), value)
}

// Teams (spec 2026-12-08-03). The bodies are shared by both engines: every
// statement here is plain SQL both accept.

// TeamLinkFilter narrows ListTeamLinksOn; an empty field matches everything.
type TeamLinkFilter struct {
	TeamUID    string
	EntityType models.TeamEntityType
	EntityUID  string
}

// CreateTeamOn inserts a team.
func CreateTeamOn(ctx context.Context, idb bun.IDB, team *models.Team) error {
	_, err := idb.NewInsert().Model(team).Exec(ctx)

	return err
}

// GetTeamOn returns a live team of the organization by UID or slug.
func GetTeamOn(ctx context.Context, idb bun.IDB, orgUID, identifier string) (*models.Team, error) {
	team := new(models.Team)

	query := idb.NewSelect().
		Model(team).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL")

	if _, err := uuid.Parse(identifier); err == nil {
		query = query.Where("uid = ?", identifier)
	} else {
		query = query.Where("slug = ?", identifier)
	}

	if err := query.Limit(1).Scan(ctx); err != nil {
		return nil, err
	}

	return team, nil
}

// ListTeamsOn returns the live teams of the organization, by name.
func ListTeamsOn(ctx context.Context, idb bun.IDB, orgUID string) ([]*models.Team, error) {
	var teams []*models.Team

	err := idb.NewSelect().
		Model(&teams).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Order("name ASC", "slug ASC").
		Scan(ctx)

	return teams, err
}

// UpdateTeamOn applies the set fields of update to a live team.
func UpdateTeamOn(ctx context.Context, idb bun.IDB, uid string, update *models.TeamUpdate) error {
	query := idb.NewUpdate().
		Model((*models.Team)(nil)).
		Where("uid = ?", uid).
		Where("deleted_at IS NULL").
		Set("updated_at = ?", time.Now())

	if update.Name != nil {
		query = query.Set("name = ?", *update.Name)
	}

	if update.Slug != nil {
		query = query.Set("slug = ?", *update.Slug)
	}

	if update.Description != nil {
		if *update.Description == "" {
			query = query.Set("description = NULL")
		} else {
			query = query.Set("description = ?", *update.Description)
		}
	}

	_, err := query.Exec(ctx)

	return err
}

// DeleteTeamOn soft-deletes a team and removes its members and links, so a
// deleted team grants nothing.
func DeleteTeamOn(ctx context.Context, idb bun.IDB, uid string) error {
	return idb.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*models.TeamLink)(nil)).Where("team_uid = ?", uid).Exec(ctx); err != nil {
			return fmt.Errorf("delete team links: %w", err)
		}

		if _, err := tx.NewDelete().Model((*models.TeamMember)(nil)).Where("team_uid = ?", uid).Exec(ctx); err != nil {
			return fmt.Errorf("delete team members: %w", err)
		}

		_, err := tx.NewUpdate().
			Model((*models.Team)(nil)).
			Where("uid = ?", uid).
			Where("deleted_at IS NULL").
			Set("deleted_at = ?", time.Now()).
			Exec(ctx)

		return err
	})
}

// ListTeamMembersOn returns the members of the organization's live teams,
// oldest first, with their user. An empty teamUID lists every team's members.
// Only current members of the organization are returned.
func ListTeamMembersOn(ctx context.Context, idb bun.IDB, orgUID, teamUID string) ([]*models.TeamMember, error) {
	var members []*models.TeamMember

	query := idb.NewSelect().
		Model(&members).
		Relation("User").
		Where("team_member.organization_uid = ?", orgUID).
		Where("EXISTS (SELECT 1 FROM teams AS t WHERE t.uid = team_member.team_uid AND t.deleted_at IS NULL)").
		Where(`EXISTS (SELECT 1 FROM organization_members AS om
			WHERE om.organization_uid = team_member.organization_uid
			AND om.user_uid = team_member.user_uid AND om.deleted_at IS NULL)`).
		Order("team_member.created_at ASC")

	if teamUID != "" {
		query = query.Where("team_member.team_uid = ?", teamUID)
	}

	err := query.Scan(ctx)

	return members, err
}

// AddTeamMemberOn adds a user to a team. Adding a member twice is not an
// error; it reports whether a row was inserted.
func AddTeamMemberOn(ctx context.Context, idb bun.IDB, member *models.TeamMember) (bool, error) {
	res, err := idb.NewInsert().Model(member).On("CONFLICT DO NOTHING").Exec(ctx)
	if err != nil {
		return false, err
	}

	affected, _ := res.RowsAffected()

	return affected > 0, nil
}

// RemoveTeamMemberOn removes a user from a team; it reports whether a row was
// removed.
func RemoveTeamMemberOn(ctx context.Context, idb bun.IDB, teamUID, userUID string) (bool, error) {
	if !IsCanonicalUID(userUID) {
		return false, nil
	}

	res, err := idb.NewDelete().
		Model((*models.TeamMember)(nil)).
		Where("team_uid = ?", teamUID).
		Where("user_uid = ?", userUID).
		Exec(ctx)
	if err != nil {
		return false, err
	}

	affected, _ := res.RowsAffected()

	return affected > 0, nil
}

// ListTeamLinksOn returns the links of the organization's live teams that
// match the filter, oldest first.
func ListTeamLinksOn(
	ctx context.Context, idb bun.IDB, orgUID string, filter TeamLinkFilter,
) ([]*models.TeamLink, error) {
	var links []*models.TeamLink

	query := idb.NewSelect().
		Model(&links).
		Where("team_link.organization_uid = ?", orgUID).
		Where("EXISTS (SELECT 1 FROM teams AS t WHERE t.uid = team_link.team_uid AND t.deleted_at IS NULL)").
		Order("team_link.created_at ASC")

	if filter.TeamUID != "" {
		query = query.Where("team_link.team_uid = ?", filter.TeamUID)
	}

	if filter.EntityType != "" {
		query = query.Where("team_link.entity_type = ?", filter.EntityType)
	}

	if filter.EntityUID != "" {
		query = query.Where("team_link.entity_uid = ?", filter.EntityUID)
	}

	err := query.Scan(ctx)

	return links, err
}

// SetTeamLinkOn creates the link, or changes the access of the existing link
// between the same team and entity.
func SetTeamLinkOn(ctx context.Context, idb bun.IDB, link *models.TeamLink) error {
	_, err := idb.NewInsert().
		Model(link).
		On("CONFLICT (team_uid, entity_type, entity_uid) DO UPDATE").
		Set("access = EXCLUDED.access").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)

	return err
}

// RemoveTeamLinkOn removes the link between a team and an entity; it reports
// whether a row was removed.
func RemoveTeamLinkOn(
	ctx context.Context, idb bun.IDB, teamUID string, entityType models.TeamEntityType, entityUID string,
) (bool, error) {
	res, err := idb.NewDelete().
		Model((*models.TeamLink)(nil)).
		Where("team_uid = ?", teamUID).
		Where("entity_type = ?", entityType).
		Where("entity_uid = ?", entityUID).
		Exec(ctx)
	if err != nil {
		return false, err
	}

	affected, _ := res.RowsAffected()

	return affected > 0, nil
}

// ListUserTeamLinksOn returns the links of the live teams a member of the
// organization belongs to, for one entity type. This is what a member's team
// rights are resolved from.
func ListUserTeamLinksOn(
	ctx context.Context, idb bun.IDB, orgUID, userUID string, entityType models.TeamEntityType,
) ([]*models.TeamLink, error) {
	var links []*models.TeamLink

	err := idb.NewSelect().
		Model(&links).
		Where("team_link.organization_uid = ?", orgUID).
		Where("team_link.entity_type = ?", entityType).
		Where(`team_link.team_uid IN (SELECT tm.team_uid FROM team_members AS tm
			JOIN teams AS t ON t.uid = tm.team_uid AND t.deleted_at IS NULL
			WHERE tm.organization_uid = ? AND tm.user_uid = ?)`, orgUID, userUID).
		Scan(ctx)

	return links, err
}

// RemoveEntityTeamLinksOn removes every team's right on an entity, when the
// entity is deleted. team_links.entity_uid has no foreign key (the column is
// shared by every entity type), so the owner of the entity calls this.
func RemoveEntityTeamLinksOn(
	ctx context.Context, idb bun.IDB, entityType models.TeamEntityType, entityUID string,
) error {
	_, err := idb.NewDelete().
		Model((*models.TeamLink)(nil)).
		Where("entity_type = ?", entityType).
		Where("entity_uid = ?", entityUID).
		Exec(ctx)

	return err
}
