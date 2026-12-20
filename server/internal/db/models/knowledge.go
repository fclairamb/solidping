package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// KnowledgeKind is the kind of a knowledge entry (spec 2026-12-11-11). The
// column is free text checked in Go.
type KnowledgeKind string

const (
	// KnowledgeKindContext is the one description of a scope: how it is set
	// up, who owns it, where its logs are.
	KnowledgeKindContext KnowledgeKind = "context"
	// KnowledgeKindNote is a short fact worth knowing about a scope.
	KnowledgeKindNote KnowledgeKind = "note"
	// KnowledgeKindRunbook is a procedure, with a trigger saying when it
	// applies (spec 2026-12-11-12).
	KnowledgeKindRunbook KnowledgeKind = "runbook"
)

// IsValid reports whether the kind is one the server accepts.
func (k KnowledgeKind) IsValid() bool {
	return k == KnowledgeKindContext || k == KnowledgeKindNote || k == KnowledgeKindRunbook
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

// KnowledgeAuthorType says who wrote a version.
type KnowledgeAuthorType string

const (
	// KnowledgeAuthorUser is a member of the organization.
	KnowledgeAuthorUser KnowledgeAuthorType = "user"
	// KnowledgeAuthorAgent is the service-account user of an AI agent (A2A)
	// integration (spec 2026-12-11-12).
	KnowledgeAuthorAgent KnowledgeAuthorType = "agent"
)

// KnowledgeTrigger says when a runbook applies (spec 2026-12-11-12). Every
// key is optional and all given keys must match; an empty trigger always
// matches within the runbook's scope.
type KnowledgeTrigger struct {
	CheckTypes            []string `json:"checkTypes,omitempty"`
	FailureReasonContains []string `json:"failureReasonContains,omitempty"`
	Labels                []string `json:"labels,omitempty"`
	On                    string   `json:"on,omitempty"`
}

// Trigger "on" values.
const (
	TriggerOnIncident = "incident"
	TriggerOnDegraded = "degraded"
	TriggerOnAny      = "any"
)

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
	Trigger         *KnowledgeTrigger   `bun:"trigger,type:jsonb"`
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

// IsUnverifiedAgentNote reports whether an AI agent wrote the entry and no
// human validated it yet.
func (e *KnowledgeEntry) IsUnverifiedAgentNote() bool {
	return e.AuthorType == KnowledgeAuthorAgent && e.ValidatedAt == nil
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
