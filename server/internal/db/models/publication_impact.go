package models

import (
	"errors"
	"fmt"
	"sort"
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
	// SetByUID is the user who declared it; nil when the automation wrote it
	// or when the caller has no user (an API token, MCP).
	SetByUID *string `bun:"set_by_uid"`
	// SetBy is the kind of caller who declared it (ImpactSetByUser or
	// ImpactSetByAPIToken); nil only when the automation wrote it. This, not
	// SetByUID, is what keeps the automation off a level: it survives the
	// user's deletion and covers callers without a user.
	SetBy *string `bun:"set_by"`
}

// Kinds of caller stored in IncidentPublicationImpact.SetBy.
const (
	// ImpactSetByUser is a signed-in user (SetByUID names them).
	ImpactSetByUser = "user"
	// ImpactSetByAPIToken is a caller authenticated by a token without a
	// user behind it (MCP).
	ImpactSetByAPIToken = "api_token"
)

// ManuallySet reports whether a person (or a token acting for one) declared
// the level, which the automation never overwrites.
func (r *IncidentPublicationImpact) ManuallySet() bool {
	return r.SetBy != nil || r.SetByUID != nil
}

// NewIncidentPublicationImpact builds an open impact row.
func NewIncidentPublicationImpact(
	orgUID, pubUID, resourceUID string, impact ComponentImpact, startedAt time.Time,
) *IncidentPublicationImpact {
	return &IncidentPublicationImpact{
		UID:                    uuid.New().String(),
		OrganizationUID:        orgUID,
		IncidentPublicationUID: pubUID,
		StatusPageResourceUID:  resourceUID,
		Impact:                 impact,
		PreviousImpact:         ComponentImpactOperational,
		StartedAt:              startedAt,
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
	// SetByUID is the user making the change; nil for the automation and for
	// a caller without a user.
	SetByUID *string
	// SetBy is the kind of caller (ImpactSetByUser, ImpactSetByAPIToken); nil
	// for the automation.
	SetBy *string
	// Publication, when set, patches the publication row in the same
	// transaction (a state change and the impacts it closes).
	Publication *IncidentPublicationUpdate
	// StatusUpdateOnlyIfChanged inserts StatusUpdate only when the write
	// changes at least one level.
	StatusUpdateOnlyIfChanged bool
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

// ErrInvalidComponentImpact is returned for a level outside the four known.
var ErrInvalidComponentImpact = errors.New("invalid component impact")

// PlannedImpactWrite is one component whose level a write changes.
type PlannedImpactWrite struct {
	// Open is the row to close first; nil when the component was not affected.
	Open        *IncidentPublicationImpact
	ResourceUID string
	From        ComponentImpact
	To          ComponentImpact
}

// PlanImpactWrites decides, from a publication's open rows, which components
// a write changes and from which level, in a stable order: the rows CloseAll
// closes (by resource UID), then the changes in the order given. A change to
// the current level is dropped, and with AutomaticOnly (and no CloseAll) so is
// a change to a level a person set.
func PlanImpactWrites(
	open []*IncidentPublicationImpact, changes []ImpactChange, opts ImpactWriteOptions,
) ([]PlannedImpactWrite, error) {
	openByResource := make(map[string]*IncidentPublicationImpact, len(open))
	for _, row := range open {
		openByResource[row.StatusPageResourceUID] = row
	}

	wanted := make(map[string]ComponentImpact, len(changes)+len(open))
	order := make([]string, 0, len(changes)+len(open))

	if opts.CloseAll {
		for resourceUID := range openByResource {
			order = append(order, resourceUID)
			wanted[resourceUID] = ComponentImpactOperational
		}

		sort.Strings(order)
	}

	for i := range changes {
		change := &changes[i]
		if !change.Impact.IsValid() {
			return nil, fmt.Errorf("%w: %q", ErrInvalidComponentImpact, change.Impact)
		}

		if _, seen := wanted[change.ResourceUID]; !seen {
			order = append(order, change.ResourceUID)
		}

		wanted[change.ResourceUID] = change.Impact
	}

	planned := make([]PlannedImpactWrite, 0, len(order))

	for _, resourceUID := range order {
		write := PlannedImpactWrite{
			Open: openByResource[resourceUID], ResourceUID: resourceUID,
			From: ComponentImpactOperational, To: wanted[resourceUID],
		}

		if write.Open != nil {
			// The automation never overwrites a person's level. A resolve
			// (CloseAll) is not the automation guessing a level: it closes
			// everything, a person's level included.
			if opts.AutomaticOnly && write.Open.ManuallySet() && !opts.CloseAll {
				continue
			}

			write.From = write.Open.Impact
		}

		if write.From != write.To {
			planned = append(planned, write)
		}
	}

	return planned, nil
}

// NextRow is the row a planned write inserts. A change to operational inserts
// a row closed at once: it only exists for the timeline ("now operational").
func (w *PlannedImpactWrite) NextRow(
	orgUID, pubUID string, opts *ImpactWriteOptions,
) *IncidentPublicationImpact {
	next := NewIncidentPublicationImpact(orgUID, pubUID, w.ResourceUID, w.To, opts.At)
	next.PreviousImpact = w.From
	next.SetByUID = opts.SetByUID
	next.SetBy = opts.SetBy

	if opts.StatusUpdate != nil {
		next.StatusUpdateUID = &opts.StatusUpdate.UID
	}

	if w.To == ComponentImpactOperational {
		ended := opts.At
		next.EndedAt = &ended
	}

	return next
}
