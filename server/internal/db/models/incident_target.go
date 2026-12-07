package models

import (
	"time"

	"github.com/google/uuid"
)

// MaxIncidentTargets bounds how many checks and check groups one declared
// incident may cover (spec 2026-12-07-01).
const MaxIncidentTargets = 50

// IncidentTarget is one check or check group a declared incident covers
// (spec 2026-12-07-01, issue #1272). Exactly one of CheckUID / CheckGroupUID is
// set. A group row covers the group's checks live: its members are resolved
// when they are needed, so a check added to the group later is covered too.
// Rows are inserted and deleted, never updated.
type IncidentTarget struct {
	UID             string    `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string    `bun:"organization_uid,notnull"`
	IncidentUID     string    `bun:"incident_uid,notnull"`
	CheckUID        *string   `bun:"check_uid"`
	CheckGroupUID   *string   `bun:"check_group_uid"`
	CreatedAt       time.Time `bun:"created_at,notnull,default:current_timestamp"`
	// CreatedByUID is the user who added the target; nil for a caller without one.
	CreatedByUID *string `bun:"created_by_uid"`
}

// NewIncidentCheckTarget builds a target row for one check.
func NewIncidentCheckTarget(orgUID, incidentUID, checkUID string, createdBy *string) *IncidentTarget {
	return &IncidentTarget{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		IncidentUID:     incidentUID,
		CheckUID:        &checkUID,
		CreatedAt:       time.Now(),
		CreatedByUID:    createdBy,
	}
}

// NewIncidentGroupTarget builds a target row for one check group.
func NewIncidentGroupTarget(orgUID, incidentUID, groupUID string, createdBy *string) *IncidentTarget {
	return &IncidentTarget{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		IncidentUID:     incidentUID,
		CheckGroupUID:   &groupUID,
		CreatedAt:       time.Now(),
		CreatedByUID:    createdBy,
	}
}

// IsGroup reports whether the row targets a check group.
func (t *IncidentTarget) IsGroup() bool {
	return t != nil && t.CheckGroupUID != nil && *t.CheckGroupUID != ""
}
