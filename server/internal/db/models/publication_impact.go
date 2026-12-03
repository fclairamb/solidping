package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ComponentImpact is the impact level a status page incident declares on one
// of the page's components (spec 2026-12-03-03). The set is fixed and ordered:
// operational is "not affected", major_outage the worst.
type ComponentImpact string

const (
	// ComponentImpactOperational means the component is not affected. Setting
	// it removes the component from the incident.
	ComponentImpactOperational ComponentImpact = "operational"
	// ComponentImpactDegraded means the component works, slower or less well.
	ComponentImpactDegraded ComponentImpact = "degraded_performance"
	// ComponentImpactPartial means part of the component is down.
	ComponentImpactPartial ComponentImpact = "partial_outage"
	// ComponentImpactMajor means the component is down.
	ComponentImpactMajor ComponentImpact = "major_outage"
)

// IsValid reports whether the level is one of the four known ones.
func (c ComponentImpact) IsValid() bool {
	return c.Rank() >= 0
}

// Rank orders the levels, worst last: operational is 0, major_outage 3, an
// unknown level -1.
func (c ComponentImpact) Rank() int {
	switch c {
	case ComponentImpactOperational:
		return 0
	case ComponentImpactDegraded:
		return 1
	case ComponentImpactPartial:
		return 2
	case ComponentImpactMajor:
		return 3
	default:
		return -1
	}
}

// WorseImpact returns the worse of two levels.
func WorseImpact(a, b ComponentImpact) ComponentImpact {
	if b.Rank() > a.Rank() {
		return b
	}

	return a
}

// GroupImpact is the level of a group component from its member counts: none
// down is operational, all down a major outage, anything between a partial
// one.
func GroupImpact(down, total int) ComponentImpact {
	switch {
	case down <= 0 || total <= 0:
		return ComponentImpactOperational
	case down >= total:
		return ComponentImpactMajor
	default:
		return ComponentImpactPartial
	}
}

// PageStatus maps a declared level onto the page status it rolls up to.
func (c ComponentImpact) PageStatus() PageStatus {
	switch c {
	case ComponentImpactDegraded:
		return PageStatusDegraded
	case ComponentImpactPartial:
		return PageStatusPartial
	case ComponentImpactMajor:
		return PageStatusDown
	case ComponentImpactOperational:
		return PageStatusOperational
	default:
		return PageStatusOperational
	}
}

// IncidentPublicationImpact is one period of one component's impact level on a
// publication. EndedAt nil is the current level; at most one such row exists
// per (publication, component), enforced by a partial unique index.
type IncidentPublicationImpact struct {
	bun.BaseModel `bun:"table:incident_publication_impacts,alias:ipi"`

	UID                    string          `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID        string          `bun:"organization_uid,notnull"`
	IncidentPublicationUID string          `bun:"incident_publication_uid,notnull"`
	StatusPageResourceUID  string          `bun:"status_page_resource_uid,notnull"`
	Impact                 ComponentImpact `bun:"impact,notnull"`
	StartedAt              time.Time       `bun:"started_at,notnull"`
	EndedAt                *time.Time      `bun:"ended_at"`
	// PreviousImpact is the level this row replaced (operational when the
	// component was not affected yet): the "from" of the timeline change. A
	// removal is recorded as an operational row closed at once.
	PreviousImpact ComponentImpact `bun:"previous_impact,notnull"`
	// StatusUpdateUID is the timeline update that made the change.
	StatusUpdateUID *string `bun:"status_update_uid"`
	// SetByUID is the user who declared it; nil when the automation wrote it.
	SetByUID *string `bun:"set_by_uid"`
}

// NewIncidentPublicationImpact builds an open impact row.
func NewIncidentPublicationImpact(
	orgUID, pubUID, resourceUID string, impact ComponentImpact, at time.Time,
) *IncidentPublicationImpact {
	return &IncidentPublicationImpact{
		UID:                    uuid.New().String(),
		OrganizationUID:        orgUID,
		IncidentPublicationUID: pubUID,
		StatusPageResourceUID:  resourceUID,
		Impact:                 impact,
		PreviousImpact:         ComponentImpactOperational,
		StartedAt:              at,
	}
}

// ImpactChange asks for one component's level to become Impact.
type ImpactChange struct {
	ResourceUID string
	Impact      ComponentImpact
}

// ImpactTransition is one change actually applied: From is operational when
// the component was not affected yet, To operational when it was removed.
type ImpactTransition struct {
	ResourceUID string
	From        ComponentImpact
	To          ComponentImpact
}

// ImpactWriteOptions qualifies a SetPublicationImpacts call.
type ImpactWriteOptions struct {
	// At is the time of the change (started_at / ended_at).
	At time.Time
	// SetByUID is the person making the change; nil for the automation.
	SetByUID *string
	// AutomaticOnly skips every component whose open level a person set: the
	// automation never overwrites a person's level. Checked inside the write
	// transaction, so a person's edit racing the job is never clobbered.
	AutomaticOnly bool
	// CloseAll closes every open level of the publication (on resolve), on top
	// of Changes.
	CloseAll bool
	// StatusUpdate, when set, is inserted in the same transaction and the new
	// rows point at it.
	StatusUpdate *StatusUpdate
}
