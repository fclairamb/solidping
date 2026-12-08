package models

import (
	"time"

	"github.com/google/uuid"
)

// Teams (spec 2026-12-08-03, discussion #1257): a team is a named list of
// members of the organization, linked to entities of the organization with a
// view or edit right. The organization role stays the base: a link only adds
// to it, it never removes anything.

// TeamEntityType names the kind of entity a team link points at. The link is
// generic; each type is opened when the rights on it are enforced.
type TeamEntityType string

const (
	// TeamEntityCheckGroup links a team to a check group and its sub-groups.
	TeamEntityCheckGroup TeamEntityType = "check_group"
)

// Valid reports whether the entity type can be linked today.
func (t TeamEntityType) Valid() bool {
	return t == TeamEntityCheckGroup
}

// TeamAccess is the right a team link grants.
type TeamAccess string

const (
	// TeamAccessView lets the team's members read the entity. Every member
	// reads everything until the guest role exists (spec 2026-12-08-05), so
	// it adds nothing today.
	TeamAccessView TeamAccess = "view"
	// TeamAccessEdit lets the team's members change the entity.
	TeamAccessEdit TeamAccess = "edit"
)

// Valid reports whether the access is one of the known rights.
func (a TeamAccess) Valid() bool {
	return a == TeamAccessView || a == TeamAccessEdit
}

// Team is a named list of members of one organization.
type Team struct {
	UID             string     `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string     `bun:"organization_uid,notnull"`
	Slug            string     `bun:"slug,notnull"`
	Name            string     `bun:"name,notnull"`
	Description     *string    `bun:"description"`
	CreatedAt       time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt       time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt       *time.Time `bun:"deleted_at"`
}

// NewTeam builds a team with a generated UID.
func NewTeam(orgUID, name, slug string) *Team {
	now := time.Now()

	return &Team{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		Slug:            slug,
		Name:            name,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// TeamUpdate holds the fields of a team that change; nil leaves a field as is.
type TeamUpdate struct {
	Name        *string
	Slug        *string
	Description *string
}

// TeamMember is one user in a team.
type TeamMember struct {
	UID             string    `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string    `bun:"organization_uid,notnull"`
	TeamUID         string    `bun:"team_uid,notnull"`
	UserUID         string    `bun:"user_uid,notnull"`
	CreatedAt       time.Time `bun:"created_at,notnull,default:current_timestamp"`

	User *User `bun:"rel:belongs-to,join:user_uid=uid"`
}

// NewTeamMember builds a team membership with a generated UID.
func NewTeamMember(orgUID, teamUID, userUID string) *TeamMember {
	return &TeamMember{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		TeamUID:         teamUID,
		UserUID:         userUID,
		CreatedAt:       time.Now(),
	}
}

// TeamLink is the right a team holds on one entity of the organization.
type TeamLink struct {
	UID             string         `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string         `bun:"organization_uid,notnull"`
	TeamUID         string         `bun:"team_uid,notnull"`
	EntityType      TeamEntityType `bun:"entity_type,notnull"`
	EntityUID       string         `bun:"entity_uid,notnull"`
	Access          TeamAccess     `bun:"access,notnull"`
	CreatedAt       time.Time      `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt       time.Time      `bun:"updated_at,notnull,default:current_timestamp"`
}

// NewTeamLink builds a link with a generated UID.
func NewTeamLink(orgUID, teamUID string, entityType TeamEntityType, entityUID string, access TeamAccess) *TeamLink {
	now := time.Now()

	return &TeamLink{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		TeamUID:         teamUID,
		EntityType:      entityType,
		EntityUID:       entityUID,
		Access:          access,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}
