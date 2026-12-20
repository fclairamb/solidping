package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// KnowledgeKind is the kind of a knowledge entry (spec 2026-12-11-11). The
// column is free text checked in Go: runbooks arrive in a later phase.
type KnowledgeKind string

const (
	// KnowledgeKindContext is the one description of a scope: how it is set
	// up, who owns it, where its logs are.
	KnowledgeKindContext KnowledgeKind = "context"
	// KnowledgeKindNote is a short fact worth knowing about a scope.
	KnowledgeKindNote KnowledgeKind = "note"
)

// IsValid reports whether the kind is one the server accepts.
func (k KnowledgeKind) IsValid() bool {
	return k == KnowledgeKindContext || k == KnowledgeKindNote
}

// KnowledgeStatus is the lifecycle state of a knowledge entry.
type KnowledgeStatus string

const (
	// KnowledgeStatusActive is an entry in use.
	KnowledgeStatusActive KnowledgeStatus = "active"
	// KnowledgeStatusArchived is an entry kept but no longer shown to agents.
	KnowledgeStatusArchived KnowledgeStatus = "archived"
)

// IsValid reports whether the status is known.
func (s KnowledgeStatus) IsValid() bool {
	return s == KnowledgeStatusActive || s == KnowledgeStatusArchived
}

// KnowledgeAuthorType says who wrote a version: only users in this phase.
type KnowledgeAuthorType string

// KnowledgeAuthorUser is a member of the organization.
const KnowledgeAuthorUser KnowledgeAuthorType = "user"

// KnowledgeVersionRetention is how many previous versions are kept per entry.
const KnowledgeVersionRetention = 50

// KnowledgeEntry is one context or note about the organization, a check group
// or a check. At most one of CheckGroupUID and CheckUID is set; both nil is
// the organization itself.
type KnowledgeEntry struct {
	bun.BaseModel `bun:"table:knowledge_entries,alias:knowledge_entry"`

	UID             string              `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string              `bun:"organization_uid,notnull"`
	CheckGroupUID   *string             `bun:"check_group_uid"`
	CheckUID        *string             `bun:"check_uid"`
	Kind            KnowledgeKind       `bun:"kind,notnull"`
	Title           *string             `bun:"title"`
	Body            string              `bun:"body,notnull"`
	Fields          JSONMap             `bun:"fields,type:jsonb"`
	Status          KnowledgeStatus     `bun:"status,notnull"`
	AuthorType      KnowledgeAuthorType `bun:"author_type,notnull"`
	AuthorUID       *string             `bun:"author_uid"`
	ValidatedAt     *time.Time          `bun:"validated_at"`
	ValidatedBy     *string             `bun:"validated_by"`
	Version         int                 `bun:"version,notnull"`
	CreatedAt       time.Time           `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt       time.Time           `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt       *time.Time          `bun:"deleted_at"`
}

// NewKnowledgeEntry builds a fresh entry at version 1.
func NewKnowledgeEntry(orgUID string, kind KnowledgeKind) *KnowledgeEntry {
	now := time.Now()

	return &KnowledgeEntry{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		Kind:            kind,
		Status:          KnowledgeStatusActive,
		AuthorType:      KnowledgeAuthorUser,
		Version:         1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// KnowledgeEntryVersion is a previous state of a knowledge entry.
type KnowledgeEntryVersion struct {
	bun.BaseModel `bun:"table:knowledge_entry_versions,alias:knowledge_entry_version"`

	EntryUID   string              `bun:"entry_uid,pk"`
	Version    int                 `bun:"version,pk"`
	Title      *string             `bun:"title"`
	Body       string              `bun:"body,notnull"`
	Fields     JSONMap             `bun:"fields,type:jsonb"`
	AuthorType KnowledgeAuthorType `bun:"author_type,notnull"`
	AuthorUID  *string             `bun:"author_uid"`
	CreatedAt  time.Time           `bun:"created_at,notnull,default:current_timestamp"`
}

// KnowledgeScopeFilter selects one scope. Both nil is the organization.
type KnowledgeScopeFilter struct {
	CheckGroupUID *string
	CheckUID      *string
}

// KnowledgeFilter selects knowledge entries of an organization. Empty Scopes
// is every scope; Kind and Status are ignored when empty.
type KnowledgeFilter struct {
	OrganizationUID string
	Scopes          []KnowledgeScopeFilter
	Kind            KnowledgeKind
	Status          KnowledgeStatus
}
