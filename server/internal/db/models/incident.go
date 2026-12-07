package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrIncidentNotFound is returned when an incident does not exist. It lives here
// (not in handlers/incidents) so integrations can match it without an import cycle.
var ErrIncidentNotFound = errors.New("incident not found")

// IncidentState represents the state of an incident.
type IncidentState int

const (
	// IncidentStateActive indicates the incident is ongoing.
	IncidentStateActive IncidentState = 1
	// IncidentStateResolved indicates the incident has been resolved.
	IncidentStateResolved IncidentState = 2
)

// Resolution type values for the resolution_type column. Manual = closed by a
// human action; auto = the adaptive resolution logic decided the check is up
// again; expired = future use for time-based resolution.
const (
	ResolutionTypeAuto    = "auto"
	ResolutionTypeManual  = "manual"
	ResolutionTypeExpired = "expired"
	// ResolutionTypeEscalated closes a degraded incident because a REAL outage
	// opened on the same check (spec 2026-09-22-03). There is deliberately no
	// in-place promotion: the degraded row resolves with this type and the
	// outage's caused_by_incident_uid points back at it, so nothing keyed on
	// `kind` ever has to cope with a kind changing mid-life.
	ResolutionTypeEscalated = "escalated"
	// ResolutionTypeDisabled closes a degraded incident because degraded
	// detection was turned off on its check (spec 2026-09-24-08). The check did
	// not necessarily recover: the evaluator simply stops looking at it.
	ResolutionTypeDisabled = "disabled"
	// ResolutionTypeCheckDeleted closes an active incident because its check
	// was deleted (spec 2026-10-08-02), by any path: a single-check delete, an
	// org deletion, the test API. The DB layer's DeleteCheck sets it in the
	// same transaction as the soft delete, so no incident outlives its check.
	ResolutionTypeCheckDeleted = "check_deleted"
	// ResolutionTypeCheckDisabled closes an active incident because its check
	// was disabled by hand with resolveOpenIncidents (spec 2026-10-23-01). The
	// check did not necessarily recover: it simply stopped running.
	ResolutionTypeCheckDisabled = "check_disabled"
)

// Incident kinds. `kind` discriminates what an incident row is ABOUT. It is a
// discriminator, not a category: everything downstream (notification fan-out,
// escalation policies, ack/snooze/resolve, the timeline) is deliberately
// identical for both, which is the whole reason burn alerts are incidents
// rather than a parallel object.
const (
	// IncidentKindCheck is a failing check — the original and default meaning,
	// so every pre-existing row keeps it with no backfill.
	IncidentKindCheck = "check"
	// IncidentKindSLOBurn is an SLO error-budget burn-rate alert (spec
	// 2026-08-21-08). It carries SLOUID + SLOAlertPolicyUID, and a
	// representative check in CheckUID purely so channel resolution and
	// escalation-policy resolution have an anchor to work from.
	IncidentKindSLOBurn = "slo_burn"
	// IncidentKindDegraded is a statistically degraded check (spec
	// 2026-09-22-03): M of the last N countable probes failed, or M of the last
	// N successful ones were slower than the check's threshold. The check may
	// well be UP right now — that is the point. It inherits history, timeline,
	// notifications, ack/snooze and MCP for free, with three deliberate
	// differences from a check outage: it never participates in
	// dependency-cascade suppression (a degraded ancestor must not suppress a
	// descendant's real outage), it schedules no escalation policy (notify-only,
	// or the distinct wording would be undone by paging on-call anyway), and it
	// does not auto-publish to a status page unless that page opted in.
	IncidentKindDegraded = "degraded"
)

// Incident represents a period when a check was down.
type Incident struct {
	UID string `bun:"uid,pk,type:varchar(36)"`
	// Number is the short, per-org, monotonically increasing reference rendered
	// as `#42` in the dashboard, Slack and Telegram. Nobody types a 36-char UUID
	// into a chat on a phone, so every human-facing surface addresses an
	// incident by this instead. Assigned once at creation and never reused —
	// soft-deleted incidents keep theirs.
	Number          int64  `bun:"number,notnull"`
	OrganizationUID string `bun:"organization_uid,notnull"`
	// CheckUID is the failing check. Empty (NULL in the database) only on a
	// declared incident that names no check (spec 2026-11-29-04): every reader
	// that loads the check must handle "".
	CheckUID       string        `bun:"check_uid,nullzero"`
	Region         *string       `bun:"region"`
	State          IncidentState `bun:"state,notnull"`
	StartedAt      time.Time     `bun:"started_at,notnull"`
	ResolvedAt     *time.Time    `bun:"resolved_at"`
	ResolvedBy     *string       `bun:"resolved_by"`
	ResolutionType *string       `bun:"resolution_type"`
	EscalatedAt    *time.Time    `bun:"escalated_at"`
	AcknowledgedAt *time.Time    `bun:"acknowledged_at"`
	AcknowledgedBy *string       `bun:"acknowledged_by"`
	SnoozedUntil   *time.Time    `bun:"snoozed_until"`
	SnoozedBy      *string       `bun:"snoozed_by"`
	SnoozeReason   *string       `bun:"snooze_reason"`
	FailureCount   int           `bun:"failure_count,notnull"`
	RelapseCount   int           `bun:"relapse_count,notnull"`
	// FlapLevel is the check's FlapCount at the moment this incident opened
	// or last reopened (spec 2026-08-24-05) — the "at what flap level did
	// this page fire" record. 0 = not flapping (first outage in the rolling
	// window). Unlike checks.flap_count this is a point-in-time snapshot, not
	// a live value, so it never needs lazy-reset handling.
	FlapLevel      int        `bun:"flap_level,notnull"`
	LastReopenedAt *time.Time `bun:"last_reopened_at"`
	Title          *string    `bun:"title"`
	// TitleI18n is the recipe of a generated title ("<check> is down"), so
	// the dashboard shows it in the reader's language. nil for titles written
	// by a person or stored before the column existed.
	TitleI18n   *LocalizedText `bun:"title_i18n,type:jsonb,nullzero"`
	Description *string        `bun:"description"`
	Details     JSONMap        `bun:"details,type:jsonb,nullzero"`
	// CheckGroupUID is set on group incidents — NULL keeps the existing per-check semantics.
	CheckGroupUID *string `bun:"check_group_uid"`
	// CausedByIncidentUID points to the root-cause incident this one was rolled up under.
	CausedByIncidentUID *string `bun:"caused_by_incident_uid"`
	// PagingSuppressed gates notifications and escalation: TRUE = skip.
	PagingSuppressed bool `bun:"paging_suppressed,notnull"`
	// ReminderCount is how many reminders went out for this incident (spec
	// 2026-10-12-16). It is also the compare-and-set token: a reminder job
	// carries the count it expects and only the one that bumps it sends.
	ReminderCount int `bun:"reminder_count,notnull"`
	// LastReminderAt is when the last reminder went out. Nil: none yet.
	LastReminderAt *time.Time `bun:"last_reminder_at"`
	// Kind is IncidentKindCheck or IncidentKindSLOBurn.
	Kind string `bun:"kind,notnull"`
	// SLOUID / SLOAlertPolicyUID bind a burn incident to what produced it.
	// Both are NULL on a check incident. Both are `on delete set null`: losing
	// the SLO must not erase the record of the pages it sent.
	SLOUID            *string `bun:"slo_uid"`
	SLOAlertPolicyUID *string `bun:"slo_alert_policy_uid"`
	// Source is IncidentSourceCheck (opened by the check pipeline) or
	// IncidentSourceDeclared (declared by a human from Slack or the API). The
	// check pipeline never matches, bumps or auto-resolves a declared incident.
	Source string `bun:"source,notnull"`
	// Postmortem is the markdown post-mortem, one per incident. Nil: none yet.
	Postmortem          *string    `bun:"postmortem"`
	PostmortemUpdatedAt *time.Time `bun:"postmortem_updated_at"`
	PostmortemUpdatedBy *string    `bun:"postmortem_updated_by"`
	CreatedAt           time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt           time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt           *time.Time `bun:"deleted_at"`
}

// Incident sources (spec 2026-11-29-04).
const (
	// IncidentSourceCheck is an incident the check pipeline opened.
	IncidentSourceCheck = "check"
	// IncidentSourceDeclared is an incident a human declared. Only a human
	// resolves it.
	IncidentSourceDeclared = "declared"
)

// IsDeclared reports whether a human declared this incident.
func (i *Incident) IsDeclared() bool {
	return i != nil && i.Source == IncidentSourceDeclared
}

// OptionalCheckUID returns a pointer to the incident's check UID, or nil for
// a declared incident without a check: event and notification rows carry a
// nullable check reference, and an empty string is not a valid one.
func (i *Incident) OptionalCheckUID() *string {
	if i == nil || i.CheckUID == "" {
		return nil
	}

	uid := i.CheckUID

	return &uid
}

// DeclaredIncidentCheck is the stand-in check a declared incident that does
// not cover exactly one check hands to code that needs one (notification
// senders, escalation resolution): it carries the incident's title as its
// name and no UID, slug, group or policy, so the org's defaults apply. The
// caller sets CheckGroupUID when the only target is a group (spec
// 2026-12-07-01, Decision 6).
func DeclaredIncidentCheck(incident *Incident) *Check {
	name := "Declared incident"
	if incident != nil && incident.Title != nil && *incident.Title != "" {
		name = *incident.Title
	}

	check := &Check{Name: &name, Type: IncidentSourceDeclared, Config: JSONMap{}}
	if incident != nil {
		check.OrganizationUID = incident.OrganizationUID
	}

	return check
}

// NewIncident creates a new incident with generated UID.
func NewIncident(orgUID, checkUID string, startedAt time.Time, title string) *Incident {
	now := time.Now()

	return &Incident{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		CheckUID:        checkUID,
		Kind:            IncidentKindCheck,
		Source:          IncidentSourceCheck,
		State:           IncidentStateActive,
		StartedAt:       startedAt,
		FailureCount:    1,
		Title:           &title,
		Details:         make(JSONMap),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// IncidentUpdate represents fields that can be updated.
type IncidentUpdate struct {
	Region              *string
	State               *IncidentState
	ResolvedAt          *time.Time
	ResolvedBy          *string
	ResolutionType      *string
	EscalatedAt         *time.Time
	AcknowledgedAt      *time.Time
	AcknowledgedBy      *string
	SnoozedUntil        *time.Time
	SnoozedBy           *string
	SnoozeReason        *string
	FailureCount        *int
	RelapseCount        *int
	FlapLevel           *int
	LastReopenedAt      *time.Time
	Title               *string
	Description         *string
	Details             *JSONMap
	CausedByIncidentUID *string
	PagingSuppressed    *bool
	Postmortem          *string
	PostmortemUpdatedAt *time.Time
	PostmortemUpdatedBy *string

	// Clear* fields set columns to NULL on reopen
	ClearResolvedAt          bool
	ClearResolvedBy          bool
	ClearResolutionType      bool
	ClearAcknowledgedAt      bool
	ClearAcknowledgedBy      bool
	ClearSnoozedUntil        bool
	ClearSnoozedBy           bool
	ClearSnoozeReason        bool
	ClearCausedByIncidentUID bool
}

// IncidentMemberCheck tracks a single check's state inside a group incident.
type IncidentMemberCheck struct {
	IncidentUID    string     `bun:"incident_uid,pk"`
	CheckUID       string     `bun:"check_uid,pk"`
	JoinedAt       time.Time  `bun:"joined_at,notnull,default:current_timestamp"`
	FirstFailureAt time.Time  `bun:"first_failure_at,notnull"`
	LastFailureAt  time.Time  `bun:"last_failure_at,notnull"`
	LastRecoveryAt *time.Time `bun:"last_recovery_at"`
	FailureCount   int        `bun:"failure_count,notnull"`
	// No `default:true` on the tag even though the column has one — see the
	// StatusPage.AutoPublishDelaySeconds note. A member row that is inserted
	// already recovered is legal, and the tag silently rewrote it to failing.
	CurrentlyFailing bool `bun:"currently_failing,notnull"`
}

// IncidentMemberUpdate represents fields that can be updated on a member row.
type IncidentMemberUpdate struct {
	LastFailureAt    *time.Time
	LastRecoveryAt   *time.Time
	FailureCount     *int
	CurrentlyFailing *bool
}

// ListIncidentsFilter provides filtering options for listing incidents.
type ListIncidentsFilter struct {
	OrganizationUID string          // Required: organization scope
	CheckUIDs       []string        // Optional: filter by check UIDs
	CheckGroupUID   string          // Optional: filter to group incidents on this group
	MemberCheckUID  string          // Optional: incidents that contain this check (per-check or group member)
	States          []IncidentState // Optional: filter by states (active, resolved)
	// Kinds restricts to these incident kinds. EMPTY MEANS ALL, on purpose:
	// the dashboard's incident list is meant to show burn alerts alongside
	// check outages. Callers that compute DOWNTIME from incidents (availability,
	// SLO status, uptime reports) pass IncidentKindCheck, or a burn alert would
	// count as downtime against the very objective that produced it.
	Kinds []string
	Since *time.Time // Optional: incidents started after this time
	Until *time.Time // Optional: incidents started before this time
	// ActiveSince keeps incidents still open or resolved at/after this instant
	// (resolved_at IS NULL OR resolved_at >= value). With Until it selects the
	// incidents overlapping a window.
	ActiveSince    *time.Time
	HideSuppressed bool // Optional: hide rolled-up (paging-suppressed) incidents
	// IncludeCoveringDeclared widens CheckUIDs to the declared incidents that
	// cover one of those checks, directly or through its group (spec
	// 2026-12-07-01), so they show on the check's page.
	IncludeCoveringDeclared bool
	CausedByUID             string // Optional: only incidents whose caused_by_incident_uid equals this
	// AckedOnly returns only incidents with non-NULL acknowledged_at (and
	// expired snoozes, since snoozed-but-expired is just acked again). Set by
	// the handler when ?state=acked is requested.
	AckedOnly bool
	// SnoozedOnly returns only incidents currently snoozed (snoozed_until in
	// the future). Set by the handler when ?state=snoozed is requested.
	SnoozedOnly bool

	// Cursor-based pagination
	CursorTimestamp *time.Time // Optional: incidents with started_at < this timestamp
	CursorUID       *string    // Optional: for same timestamp, incidents with UID < this

	// Ascending lists oldest first on (started_at, uid); the cursor then means
	// "strictly after" and the comparisons flip.
	Ascending bool
	// SettledBefore only admits incidents started before this instant.
	SettledBefore *time.Time

	Limit int // Optional: pagination limit
}

// FailureReason is the human-readable cause the incident recorded when it
// opened (an HTTP status, a timeout...), or "" when it recorded none.
func (i *Incident) FailureReason() string {
	if i == nil || i.Details == nil {
		return ""
	}

	for _, key := range []string{"failure_reason", "output"} {
		if reason, ok := i.Details[key].(string); ok && reason != "" {
			return reason
		}
	}

	return ""
}
