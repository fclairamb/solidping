package models

import (
	"time"

	"github.com/google/uuid"
)

// MaxCheckGroupDepth is the deepest a check group can sit: a top-level group
// has depth 1, its sub-groups 2, theirs 3 (spec 2026-12-08-02). The SQL that
// expands a group to its subtree (db.CheckGroupSubtreeSQL) is a fixed
// self-join written for this depth: raising it means rewriting that fragment.
const MaxCheckGroupDepth = 3

// CheckGroup represents an organizational group for checks. A group can sit
// under another group of the same organization (ParentUID), at most
// MaxCheckGroupDepth levels deep.
type CheckGroup struct {
	UID             string `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string `bun:"organization_uid,notnull"`
	// ParentUID is the parent group, nil for a top-level group.
	ParentUID   *string `bun:"parent_uid"`
	Name        string  `bun:"name,notnull"`
	Slug        string  `bun:"slug,notnull"`
	Description *string `bun:"description"`
	SortOrder   int16   `bun:"sort_order,notnull"`
	// Optional escalation policy. NULL = no group-level policy.
	EscalationPolicyUID *string    `bun:"escalation_policy_uid"`
	CreatedAt           time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt           time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt           *time.Time `bun:"deleted_at"`

	// Computed field (not stored in DB)
	CheckCount int `bun:"check_count,scanonly"`
}

// NewCheckGroup creates a new check group with generated UID.
func NewCheckGroup(orgUID, name, slug string) *CheckGroup {
	now := time.Now()

	return &CheckGroup{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		Name:            name,
		Slug:            slug,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// CheckGroupUpdate represents fields that can be updated on a check group.
type CheckGroupUpdate struct {
	Name                *string
	Slug                *string
	Description         *string
	SortOrder           *int16
	EscalationPolicyUID *string
	// ParentUID moves the group under another group; ClearParentUID moves it
	// to the top level. The caller validates the move (CheckGroupTree).
	ParentUID *string

	ClearEscalationPolicyUID bool
	ClearParentUID           bool
}
