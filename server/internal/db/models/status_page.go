package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// StatusPagePeriod is the history window a status page renders. It mirrors the
// badge uptime-bar vocabulary: 24h is hourly (24 one-hour buckets), the rest
// are daily (N 24-hour buckets). It is the source of truth for bucketing;
// HistoryDays is kept populated for one release for backward-compat.
type StatusPagePeriod string

// StatusPagePeriod values.
const (
	StatusPagePeriod24h StatusPagePeriod = "24h"
	StatusPagePeriod7d  StatusPagePeriod = "7d"
	StatusPagePeriod30d StatusPagePeriod = "30d"
	StatusPagePeriod90d StatusPagePeriod = "90d"
)

// Valid reports whether the period is one of the four supported values.
func (p StatusPagePeriod) Valid() bool {
	switch p {
	case StatusPagePeriod24h, StatusPagePeriod7d, StatusPagePeriod30d, StatusPagePeriod90d:
		return true
	default:
		return false
	}
}

// IsHourly reports whether the period buckets by hour (only 24h does).
func (p StatusPagePeriod) IsHourly() bool {
	return p == StatusPagePeriod24h
}

// PeriodFromDays maps a legacy history_days count to the closest period enum,
// used to backfill rows and to accept the deprecated historyDays input for one
// release. 7→7d, 30→30d, everything else (including 90) →90d.
func PeriodFromDays(days int) StatusPagePeriod {
	switch days {
	case 7:
		return StatusPagePeriod7d
	case 30:
		return StatusPagePeriod30d
	default:
		return StatusPagePeriod90d
	}
}

// Status page visibility values. `public` is world-readable, `private` is
// visible only to signed-in members of the organization (the public endpoints
// 404 to everyone else as if it did not exist, and always on a custom domain;
// spec 2026-11-27-01), and `password` is shared-with-a-secret: the public
// endpoints answer 401 until the visitor unlocks the page (spec 2026-08-21-07),
// except to a signed-in member of the organization.
const (
	StatusPageVisibilityPublic   = "public"
	StatusPageVisibilityPrivate  = "private"
	StatusPageVisibilityPassword = "password"
)

// ValidStatusPageVisibility reports whether v is one of the three supported
// visibility values.
func ValidStatusPageVisibility(v string) bool {
	switch v {
	case StatusPageVisibilityPublic, StatusPageVisibilityPrivate, StatusPageVisibilityPassword:
		return true
	default:
		return false
	}
}

// StatusPage represents a public status page for an organization.
type StatusPage struct {
	UID             string  `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string  `bun:"organization_uid,notnull"`
	Name            string  `bun:"name,notnull"`
	Slug            string  `bun:"slug,notnull"`
	Description     *string `bun:"description"`
	Visibility      string  `bun:"visibility,notnull"`
	IsDefault       bool    `bun:"is_default,notnull"`
	// Enabled, ShowAvailability and ShowResponseTime all default to TRUE in the
	// DDL and all three are legal as `false` on create, so none of them may
	// carry a `default:` clause here — see the AutoPublishDelaySeconds note
	// below for why the tag would make the zero value unwritable. NewStatusPage
	// supplies the true-by-default, and the DDL default still covers rows
	// inserted outside the application (spec 2026-08-30-04).
	Enabled          bool `bun:"enabled,notnull"`
	ShowAvailability bool `bun:"show_availability,notnull"`
	ShowResponseTime bool `bun:"show_response_time,notnull"`
	// HistoryDays is the deprecated back-compat column; HistoryPeriod is the
	// source of truth and NewStatusPage sets both. Its `default:90` was dropped
	// with the rest rather than kept as the one surviving exception: nothing
	// writes 0 here, so the tag bought nothing, and keeping it would mean
	// carrying a permanent allowlist entry in the guard test below for a
	// deprecated column (spec 2026-08-30-04, "open question" — decided: drop).
	HistoryDays int `bun:"history_days,notnull"`
	// RefreshIntervalSeconds is how often the public page refreshes itself; 0
	// means "off". Legal values: StatusPageRefreshIntervals. 0 is writable, so
	// no `default:` on the tag (spec 2026-08-30-04); NewStatusPage supplies 30.
	RefreshIntervalSeconds int     `bun:"refresh_interval_seconds,notnull"`
	HistoryPeriod          string  `bun:"history_period,notnull"`
	Language               *string `bun:"language"`
	// AutoPublish turns the incident auto-publication pipeline on for this
	// page. The DDL default is FALSE so that upgrading an existing
	// installation never makes yesterday's internal blips public; NEW pages
	// opt in through NewStatusPage instead (spec 2026-08-19-08).
	AutoPublish bool `bun:"auto_publish,notnull"`
	// AutoPublishDelaySeconds debounces publication: an incident must still be
	// open this long after it opened before customers hear about it.
	//
	// 0 is legal and means "publish immediately", which is why the bun tag
	// carries NO `default:` clause even though the column has one. bun omits a
	// zero-valued field from an INSERT when the tag declares a default, so
	// `default:60` here would silently turn an operator's deliberate "publish
	// immediately" into a one-minute delay — the value would never reach the
	// database at all. The DDL default still applies to rows inserted outside
	// the application (an upgraded installation's existing pages).
	AutoPublishDelaySeconds int `bun:"auto_publish_delay_seconds,notnull"`
	// AutoResolve decides what an auto-created publication does when its
	// incident resolves: always | if_untouched | never.
	AutoResolve string `bun:"auto_resolve,notnull"`
	// PublishDegraded opts this page in to publishing DEGRADED incidents (spec
	// 2026-09-22-03). FALSE everywhere, including on new pages: "3 of the last 6
	// probes were slow" is an internal operations signal, and a page that agreed
	// to announce outages has not thereby agreed to announce intermittence.
	// Deliberately a second flag rather than a widening of AutoPublish, which is
	// why NewStatusPage leaves it at the zero value.
	PublishDegraded bool `bun:"publish_degraded,notnull"`
	// MaintenanceUpcomingDays / MaintenancePastDays are the horizons of the
	// public page's upcoming and past maintenance blocks, in days (0 hides the
	// block, 0..90). No `default:` tag: 0 is a legal value that must reach the
	// INSERT; NewStatusPage supplies 7 (spec 2026-12-01-03).
	MaintenanceUpcomingDays int `bun:"maintenance_upcoming_days,notnull"`
	MaintenancePastDays     int `bun:"maintenance_past_days,notnull"`
	// CustomCSS is operator-authored CSS injected into the public status page
	// as a <style> text node (never dangerouslySetInnerHTML). nil = none.
	// Capped at 64 KB and @import-free by API validation; unlike the
	// custom-domain columns it IS exposed on public responses, since the
	// public renderer is its only consumer.
	CustomCSS *string `bun:"custom_css"`
	// CustomDomain is a customer-owned hostname (punycode/ASCII, lowercased)
	// the page is served on. nil = none. Globally unique among live rows.
	CustomDomain *string `bun:"custom_domain"`
	// CustomDomainToken is the opaque, DNS-label-safe token (lowercase base32),
	// set while a domain is configured; in token mode it is the leading label of
	// the expected CNAME target. Never exposed on public endpoints.
	CustomDomainToken *string `bun:"custom_domain_token"`
	// CustomDomainVerifiedAt is when the domain last passed CNAME verification.
	// nil = unverified — only verified pages are served on the custom host.
	CustomDomainVerifiedAt *time.Time `bun:"custom_domain_verified_at"`
	// CustomDomainCheckedAt is when the periodic re-verification job last
	// checked this domain.
	CustomDomainCheckedAt *time.Time `bun:"custom_domain_checked_at"`
	// CustomDomainFailures counts consecutive re-verification failures. At
	// CustomDomainGraceAfterFailures the domain enters `grace` (still served);
	// only at CustomDomainHardDemoteAfterFailures is the verification cleared
	// (domain release/takeover protection).
	CustomDomainFailures int `bun:"custom_domain_failures,notnull"`
	// CustomDomainState is the explicit lifecycle state — one of the
	// CustomDomainState* constants. It exists because a single failure counter
	// was doing two jobs ("flaky right now" and "gone for good"), which made a
	// DNS blip indistinguishable from a domain transfer and took status pages
	// dark permanently (spec 2026-08-23-03). NewStatusPage sets it — the tag
	// must not carry the DDL's `default:'none'`, or bun would drop any state
	// the Go side sets to its zero value from the INSERT entirely.
	CustomDomainState string `bun:"custom_domain_state,notnull"`
	// CustomDomainSuccesses counts consecutive SUCCESSFUL re-verifications. It
	// is the counter re-promotion is earned with: a demoted domain needs
	// CustomDomainRepromoteSuccesses of them in a row (plus a still-valid
	// certificate) before the sweep trusts it again.
	CustomDomainSuccesses int `bun:"custom_domain_successes,notnull"`
	// CustomDomainGraceSince is when the domain last entered `grace`. nil
	// outside grace. Makes "how long has this been degrading" readable instead
	// of inferred from a counter times a job interval.
	CustomDomainGraceSince *time.Time `bun:"custom_domain_grace_since"`
	// CustomDomainLastCheck is a human-readable diagnostic from the last
	// re-verification: the mode used, the expected CNAME target, what DNS
	// actually returned, and the lookup error if any. Without it, "verification
	// fails but dig says the record is right" is only investigable by
	// correlating server logs with manual dig runs.
	CustomDomainLastCheck *string `bun:"custom_domain_last_check"`
	// PasswordHash is the password hash gating a `visibility = password` page.
	// It is produced by internal/utils/passwords, whose active policy is
	// argon2id by default (bcrypt is selectable) — the same policy user
	// passwords use, so there is one hashing decision in the system, not two.
	// It is NEVER serialized onto any response — reads expose `hasPassword`
	// only. nil on public/private pages.
	PasswordHash *string `bun:"password_hash"`
	// KioskTokenHash is the sha256 hex of the page's kiosk token (spec
	// 2026-08-29-08) — the long-lived, revocable, read-only grant a wallboard
	// screen presents as `?kiosk=<token>` so it can render a `password` or
	// `private` page unattended.
	//
	// sha256 rather than the argon2id used for PasswordHash, and that is a
	// deliberate difference rather than an inconsistency: the token is 32
	// bytes of CSPRNG output with no dictionary to slow down, and a TV
	// re-presents it every 15-30 s, so a memory-hard verification per request
	// would buy nothing and cost a lot.
	//
	// Like PasswordHash it is NEVER serialized — reads expose `hasKioskToken`
	// only, and the plaintext token is shown exactly once, at mint time. nil
	// means the page has no kiosk token.
	KioskTokenHash *string `bun:"kiosk_token_hash"`
	// Settings holds per-page display customization — availability color
	// thresholds and the page's brand identity (logo, favicon, white-label
	// opt-in) — typed rather than a free-form map so keys stay discoverable
	// (specs 2026-08-03-01, 2026-08-22-03). Column is NOT NULL DEFAULT '{}'.
	//
	// Read the branding keys through the Settings accessors
	// (Settings.LogoFileUID(), .FaviconFileUID(), .HideBranding()) rather than
	// reaching into .Branding, which is nil on a page that never set one.
	Settings  StatusPageSettings `bun:"settings,type:jsonb,notnull"`
	CreatedAt time.Time          `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt time.Time          `bun:"updated_at,notnull,default:current_timestamp"`
	// ManagedBy names the `sp apply` manifest that owns the page; prune only
	// deletes pages it owns.
	ManagedBy *string    `bun:"managed_by"`
	DeletedAt *time.Time `bun:"deleted_at"`
}

// NewStatusPage creates a new status page with generated UID.
func NewStatusPage(orgUID, name, slug string) *StatusPage {
	now := time.Now()

	return &StatusPage{
		UID:              uuid.New().String(),
		OrganizationUID:  orgUID,
		Name:             name,
		Slug:             slug,
		Visibility:       "public",
		Enabled:          true,
		ShowAvailability: true,
		ShowResponseTime: true,
		HistoryDays:      90,
		HistoryPeriod:    string(StatusPagePeriod90d),

		RefreshIntervalSeconds: DefaultRefreshIntervalSeconds,
		// Auto-publish is ON for pages created from here on. The migration
		// deliberately leaves existing rows at false — see the column comment.
		AutoPublish:             true,
		AutoPublishDelaySeconds: DefaultAutoPublishDelaySeconds,
		AutoResolve:             string(AutoResolveIfUntouched),
		// Explicit rather than inherited from the DDL: the column's
		// `default:'none'` is no longer declared on the bun tag, so a page
		// created here must name its own starting lifecycle state.
		CustomDomainState:       CustomDomainStateNone,
		MaintenanceUpcomingDays: DefaultMaintenanceDays,
		MaintenancePastDays:     DefaultMaintenanceDays,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
}

// DefaultRefreshIntervalSeconds is the default public refresh interval.
const DefaultRefreshIntervalSeconds = 30

// StatusPageRefreshIntervals lists the legal values of
// StatusPage.RefreshIntervalSeconds; 0 means "off". 15 s is the floor: it
// equals the server-side memo TTL, so a faster poll could only re-read the memo.
//
//nolint:gochecknoglobals // immutable list of legal values
var StatusPageRefreshIntervals = []int{0, 15, 30, 60, 300}

// IsValidRefreshInterval reports whether seconds is one of StatusPageRefreshIntervals.
func IsValidRefreshInterval(seconds int) bool {
	return slices.Contains(StatusPageRefreshIntervals, seconds)
}

// Maintenance block horizons of a status page, in days.
const (
	// DefaultMaintenanceDays is the default of both horizons.
	DefaultMaintenanceDays = 7
	// MaxMaintenanceDays is the largest accepted horizon.
	MaxMaintenanceDays = 90
)

// StatusPageUpdate represents fields that can be updated on a status page.
type StatusPageUpdate struct {
	// ManagedBy is written by `sp apply` only.
	ManagedBy        *string
	Name             *string
	Slug             *string
	Description      *string
	Visibility       *string
	IsDefault        *bool
	Enabled          *bool
	ShowAvailability *bool
	ShowResponseTime *bool
	HistoryDays      *int
	HistoryPeriod    *string
	// Language has three states: nil leaves the column untouched, a pointer to
	// "" clears it (NULL), any other value is stored as is.
	Language *string
	// RefreshIntervalSeconds sets the public refresh interval; nil leaves it.
	RefreshIntervalSeconds *int
	// AutoPublish / AutoPublishDelaySeconds / AutoResolve are the incident
	// auto-publication settings (spec 2026-08-19-08). nil leaves untouched.
	AutoPublish             *bool
	AutoPublishDelaySeconds *int
	AutoResolve             *string
	// PublishDegraded flips the degraded-incident opt-in (spec 2026-09-22-03).
	PublishDegraded *bool
	// MaintenanceUpcomingDays / MaintenancePastDays set the horizons of the
	// public maintenance blocks (spec 2026-12-01-03). nil leaves untouched.
	MaintenanceUpcomingDays *int
	MaintenancePastDays     *int
	// CustomCSS updates the page's custom stylesheet. A pointer to the empty
	// string clears the column (the appearance editor's "empty textarea"), a
	// nil pointer leaves it untouched.
	CustomCSS *string
	// HideBranding flips the page-level white-label opt-in, stored in
	// `settings -> branding -> hideBranding`. nil leaves it. The DB layer
	// merges it into the JSON rather than overwriting the column — and folds
	// it into Settings when that is set in the same call, since two
	// `SET settings = ...` clauses in one UPDATE is a Postgres error.
	HideBranding *bool
	// PasswordHash writes the password hash gating a password page. A pointer to
	// the empty string CLEARS the column (the page stopped being password
	// protected); a nil pointer leaves it untouched, which is what keeps an
	// unrelated PATCH from silently unlocking a page.
	PasswordHash *string
	// KioskTokenHash writes the page's kiosk token hash. Same three-state
	// convention as PasswordHash: nil leaves it untouched, a pointer to the
	// empty string CLEARS it (revoke), and a value replaces it — which is what
	// makes "regenerate" invalidate the previous token with no extra bookkeeping.
	KioskTokenHash *string
	// Settings overwrites the whole settings column when non-nil (the caller
	// — statuspages.Service — has already applied the no-deep-merge
	// section-replace-or-reset semantics against the current value). A nil
	// pointer leaves the column untouched.
	Settings *StatusPageSettings
}

// StatusPageCustomDomainUpdate is the whole-lifecycle writer for a status
// page's custom-domain columns. Every field is written verbatim (a full
// overwrite of all five columns plus updated_at), so it expresses every
// transition — set, clear, verify-now, and the periodic re-verify job — in one
// shape. Domain/Token nil clears the columns to NULL; VerifiedAt/CheckedAt nil
// clears those timestamps.
type StatusPageCustomDomainUpdate struct {
	Domain     *string
	Token      *string
	VerifiedAt *time.Time
	CheckedAt  *time.Time
	Failures   int
	// State is the lifecycle state to write. The zero value is deliberately
	// NOT a legal state: every caller states its intent, and the DB layer
	// normalizes "" to CustomDomainStateNone so a forgotten field clears the
	// domain rather than silently keeping a stale `active`.
	State string
	// Successes is the consecutive-success counter (see the model field).
	Successes int
	// GraceSince is when the domain entered grace; nil clears it.
	GraceSince *time.Time
	// LastCheck is the diagnostic string from the last re-verification; nil
	// clears it.
	LastCheck *string
}

// Custom-domain lifecycle states. Stored in status_pages.custom_domain_state.
//
// The states are ordered by trust: none -> pending -> active, with grace as the
// "still serving but the re-checks are failing" holding pen and demoted as the
// terminal-until-recovered state. ONLY `demoted` has
// custom_domain_verified_at = NULL; `grace` keeps it set, and that is precisely
// what makes a DNS blip invisible to the page's visitors.
const (
	// CustomDomainStateNone means no custom domain is configured.
	CustomDomainStateNone = "none"
	// CustomDomainStatePending means a domain is configured but has never
	// verified. The sweep NEVER auto-promotes out of this state — a first
	// verification is an operator action, so a hostname someone else parked a
	// CNAME on cannot bootstrap itself into being served.
	CustomDomainStatePending = "pending"
	// CustomDomainStateActive means verified and serving.
	CustomDomainStateActive = "active"
	// CustomDomainStateGrace means still verified and STILL SERVING, but
	// re-verification is currently failing. The common case (a transient DNS
	// fault) lives and dies here without a visitor ever noticing.
	CustomDomainStateGrace = "grace"
	// CustomDomainStateDemoted means the domain stayed unreachable well past
	// the grace window and verification was cleared. Recoverable: the sweep
	// re-promotes it after CustomDomainRepromoteSuccesses consecutive
	// successes while a valid certificate is still held.
	CustomDomainStateDemoted = "demoted"
)

// ValidCustomDomainState reports whether s is one of the lifecycle states.
func ValidCustomDomainState(s string) bool {
	switch s {
	case CustomDomainStateNone, CustomDomainStatePending, CustomDomainStateActive,
		CustomDomainStateGrace, CustomDomainStateDemoted:
		return true
	default:
		return false
	}
}

// StatusPageBrandingUpdate is the whole-SECTION writer for a status page's
// branding: it replaces `settings -> branding` in full on every call, so one
// shape expresses set, replace and clear and no caller can accidentally leave
// a stale file UID behind and keep a retired blob publicly reachable.
//
// "In full" stops at the branding section. The write is a two-level JSON merge
// in SQL (see UpdateStatusPageBranding in each dialect), never a
// read-modify-write of the whole settings column in Go — that would clobber a
// concurrent `availability` change, which is the single most likely regression
// this storage move could introduce.
type StatusPageBrandingUpdate struct {
	LogoFileUID    *string
	FaviconFileUID *string
	HideBranding   bool
}

// brandingPatch is the JSON merge patch a StatusPageBrandingUpdate becomes.
//
// It exists instead of reusing BrandingSettings because BrandingSettings has
// `omitempty` on the file UIDs: a cleared slot would be OMITTED from the patch
// and the previous value would survive the merge — a retired blob staying
// publicly reachable, which is exactly the failure the whole-section write
// shape exists to prevent. Here a nil pointer travels as an explicit JSON
// null, which Postgres stores as null and SQLite's json_patch removes; both
// decode back to a nil *string.
type brandingPatch struct {
	LogoFileUID    *string `json:"logoFileUid"`
	FaviconFileUID *string `json:"faviconFileUid"`
	HideBranding   bool    `json:"hideBranding"`
}

// settingsPatch wraps a branding patch at the `settings` level, which is the
// shape SQLite's json_patch (RFC 7386, recursive) takes directly.
type settingsPatch struct {
	Branding brandingPatch `json:"branding"`
}

// BrandingPatchJSON returns the merge patch for the `branding` SECTION alone —
// what Postgres concatenates onto `settings->'branding'`.
func (u *StatusPageBrandingUpdate) BrandingPatchJSON() (string, error) {
	data, err := json.Marshal(u.patch())
	if err != nil {
		return "", fmt.Errorf("failed to marshal branding patch: %w", err)
	}

	return string(data), nil
}

// SettingsPatchJSON returns the merge patch rooted at `settings` — what SQLite
// hands to json_patch.
func (u *StatusPageBrandingUpdate) SettingsPatchJSON() (string, error) {
	data, err := json.Marshal(settingsPatch{Branding: u.patch()})
	if err != nil {
		return "", fmt.Errorf("failed to marshal branding patch: %w", err)
	}

	return string(data), nil
}

func (u *StatusPageBrandingUpdate) patch() brandingPatch {
	return brandingPatch{
		LogoFileUID:    u.LogoFileUID,
		FaviconFileUID: u.FaviconFileUID,
		HideBranding:   u.HideBranding,
	}
}

// HideBrandingSectionPatch returns the `branding`-rooted merge patch that flips
// ONLY the white-label opt-in, leaving the two asset keys alone — what Postgres
// concatenates onto `settings->'branding'`. It is the generic PATCH path's
// write (StatusPageUpdate.HideBranding).
func HideBrandingSectionPatch(hide bool) string {
	return `{"hideBranding":` + strconv.FormatBool(hide) + `}`
}

// HideBrandingSettingsPatch returns the same patch rooted at `settings` — what
// SQLite hands to json_patch.
func HideBrandingSettingsPatch(hide bool) string {
	return `{"branding":` + HideBrandingSectionPatch(hide) + `}`
}

// SectionSelectorMaxLabels caps how many key=value pairs one selector may
// carry. Each pair becomes its own correlated subquery in ListChecks, so the
// cap is what stops a single section from authoring an arbitrarily expensive
// query.
const SectionSelectorMaxLabels = 10

// SectionSelectorMaxValueLen caps a selector label value. It IS the label
// value cap (LabelValueMaxLen), aliased here so selector code reads in its own
// vocabulary; a selector that could not match an authorable value would be a
// filter matching nothing forever.
const SectionSelectorMaxValueLen = LabelValueMaxLen

// Selector validation errors. They are returned to the API layer, which maps
// them onto VALIDATION_ERROR.
var (
	// ErrSelectorEmpty is returned for `{}` — no membership rule.
	ErrSelectorEmpty = errors.New("selector must set one of all, labels, or checkGroupUid")
	// ErrSelectorAmbiguous is returned when multiple membership rules are set.
	ErrSelectorAmbiguous = errors.New("selector must set exactly one of all, labels, or checkGroupUid")
	// ErrSelectorGroupNotFound is returned when the requested group is absent
	// from the status page's organization.
	ErrSelectorGroupNotFound = errors.New("selector check group does not exist in this organization")
	// ErrSelectorLabelsEmpty is returned for an empty `labels` object, which
	// would silently mean "every check" — the caller must say `all` for that.
	ErrSelectorLabelsEmpty = errors.New("selector labels must not be empty")
	// ErrSelectorTooManyLabels is returned above SectionSelectorMaxLabels.
	ErrSelectorTooManyLabels = errors.New("selector has too many labels")
	// ErrSelectorLabelKeyInvalid is returned for a key that no label could have.
	ErrSelectorLabelKeyInvalid = errors.New("selector label key is invalid")
	// ErrSelectorLabelValueInvalid is returned for an empty or over-long value.
	// Existence-only matching ("*") is deliberately NOT supported in v1.
	ErrSelectorLabelValueInvalid = errors.New("selector label value is invalid")
)

// SectionSelector is the dynamic-membership rule of a status page section
// (spec 2026-08-29-11). A section with a selector has its check resources
// MATERIALIZED by the reconciler rather than hand-curated: real
// StatusPageResource rows flagged ManagedBySelector, so every downstream
// consumer (availability enrichment, positions, badge/summary/embed,
// publications' affectedResources) keeps working unchanged.
//
// Exactly one of the three shapes is legal:
//
//	{"all": true}                              — every non-internal check in the org
//	{"labels": {"env": "prod", "public": "true"}} — AND over exact key=value pairs
//	{"checkGroupUid": "..."}                  — every check in that group
//
// Values are exact in v1: there is no existence-only ("*") matching. `all` and
// `labels` are mutually exclusive, and an empty `labels` object is rejected
// rather than quietly meaning `all` — "select everything" must be typed out.
type SectionSelector struct {
	// All selects every check in the organization. Internal checks are
	// excluded (see Filter) — auto-publishing an internal probe onto a public
	// page is precisely the disclosure footgun this feature has to avoid.
	All bool `json:"all,omitempty"`
	// Labels selects checks carrying ALL of these exact key=value labels.
	Labels map[string]string `json:"labels,omitempty"`
	// CheckGroupUID selects every check in one check group. It is always
	// canonicalised to a UID by the status-pages service before storage.
	CheckGroupUID string `json:"checkGroupUid,omitempty"`
}

// Validate reports whether the selector is a legal v1 selector.
func (sel *SectionSelector) Validate() error {
	if sel == nil {
		return ErrSelectorEmpty
	}

	hasLabels := len(sel.Labels) > 0
	hasGroup := sel.CheckGroupUID != ""
	hasShape := 0
	for _, set := range []bool{sel.All, hasLabels, hasGroup} {
		if set {
			hasShape++
		}
	}

	switch {
	case hasShape > 1:
		return ErrSelectorAmbiguous
	case sel.All || hasGroup:
		return nil
	case sel.Labels != nil && !hasLabels:
		return ErrSelectorLabelsEmpty
	case !hasLabels:
		return ErrSelectorEmpty
	}

	return validateSelectorLabels(sel.Labels)
}

// validateSelectorLabels holds the label rules every selector shares: the
// section selector and the aggregated resource selector call it, so the two
// cannot drift. A nil or empty map is ErrSelectorLabelsEmpty.
func validateSelectorLabels(labels map[string]string) error {
	if len(labels) == 0 {
		return ErrSelectorLabelsEmpty
	}

	if len(labels) > SectionSelectorMaxLabels {
		return ErrSelectorTooManyLabels
	}

	for key, value := range labels {
		if !LabelKeyPattern.MatchString(key) {
			return fmt.Errorf("%w: %q", ErrSelectorLabelKeyInvalid, key)
		}

		if value == "" || len(value) > SectionSelectorMaxValueLen {
			return fmt.Errorf("%w: %q", ErrSelectorLabelValueInvalid, key)
		}
	}

	return nil
}

// labelsEqual compares two label maps as sets of key=value pairs.
func labelsEqual(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}

	for key, value := range left {
		if otherValue, ok := right[key]; !ok || otherValue != value {
			return false
		}
	}

	return true
}

// Filter renders the selector as a ListChecksFilter, so selector matching is
// literally the same query the checks list uses — there is no second matching
// implementation to drift.
//
// Internal is left nil on purpose, which ListChecks reads as `internal =
// FALSE`. Internal checks are the org's own plumbing probes; a selector must
// never sweep one onto a status page.
func (sel *SectionSelector) Filter() *ListChecksFilter {
	filter := &ListChecksFilter{}
	if sel == nil || sel.All {
		return filter
	}
	if sel.CheckGroupUID != "" {
		filter.CheckGroupUID = &sel.CheckGroupUID
		return filter
	}

	filter.Labels = make(map[string]string, len(sel.Labels))
	for key, value := range sel.Labels {
		filter.Labels[key] = value
	}

	return filter
}

// Equal reports whether two selectors describe the same membership rule. Used
// to decide whether a section update actually changed anything.
func (sel *SectionSelector) Equal(other *SectionSelector) bool {
	if sel == nil || other == nil {
		return sel == nil && other == nil
	}

	if sel.All != other.All || sel.CheckGroupUID != other.CheckGroupUID {
		return false
	}

	return labelsEqual(sel.Labels, other.Labels)
}

// ResourceSelectorMaxChecks caps a hand-picked aggregate, and the number of
// members a label aggregate keeps (the first ones in alphabetical order).
const ResourceSelectorMaxChecks = 200

// Aggregate resource selector validation errors, mapped to VALIDATION_ERROR.
var (
	// ErrResourceSelectorEmpty is returned when neither labels nor checkUids is set.
	ErrResourceSelectorEmpty = errors.New("selector must set one of labels or checkUids")
	// ErrResourceSelectorAmbiguous is returned when both are set.
	ErrResourceSelectorAmbiguous = errors.New("selector must set exactly one of labels or checkUids")
	// ErrResourceSelectorTooManyChecks is returned above ResourceSelectorMaxChecks.
	ErrResourceSelectorTooManyChecks = errors.New("selector has too many checkUids")
	// ErrResourceSelectorDuplicateCheck is returned when a check is listed twice.
	ErrResourceSelectorDuplicateCheck = errors.New("selector lists the same check twice")
)

// ResourceSelector is the membership rule of an AGGREGATED status page
// resource (issue #1273): one public component rolled up from several checks,
// like a group component, but whose members are picked by labels or by hand.
// A check can feed any number of aggregates while staying in one group.
//
// Exactly one shape is legal:
//
//	{"labels": {"tier": "core"}}  — every non-internal check carrying ALL these labels
//	{"checkUids": ["...", "..."]} — the checks listed, picked by hand
//
// The selector is the source of truth; the members are materialized in
// status_page_resource_members by the reconciler, and readers only ever read
// that table.
type ResourceSelector struct {
	Labels    map[string]string `json:"labels,omitempty"`
	CheckUIDs []string          `json:"checkUids,omitempty"`
}

// Validate reports whether the selector is a legal aggregate selector.
func (sel *ResourceSelector) Validate() error {
	if sel == nil {
		return ErrResourceSelectorEmpty
	}

	hasLabels := sel.Labels != nil
	hasChecks := len(sel.CheckUIDs) > 0

	switch {
	case hasLabels && hasChecks:
		return ErrResourceSelectorAmbiguous
	case hasLabels:
		return validateSelectorLabels(sel.Labels)
	case !hasChecks:
		return ErrResourceSelectorEmpty
	}

	if len(sel.CheckUIDs) > ResourceSelectorMaxChecks {
		return ErrResourceSelectorTooManyChecks
	}

	seen := make(map[string]struct{}, len(sel.CheckUIDs))

	for _, uid := range sel.CheckUIDs {
		if uid == "" {
			return ErrResourceSelectorEmpty
		}

		if _, dup := seen[uid]; dup {
			return fmt.Errorf("%w: %q", ErrResourceSelectorDuplicateCheck, uid)
		}

		seen[uid] = struct{}{}
	}

	return nil
}

// Filter renders a labels selector as a ListChecksFilter, the same shape
// SectionSelector.Filter returns. Internal is left nil, so internal checks
// never match a label rule. A checkUids selector has no filter (nil).
func (sel *ResourceSelector) Filter() *ListChecksFilter {
	if sel == nil || sel.Labels == nil {
		return nil
	}

	filter := &ListChecksFilter{Labels: make(map[string]string, len(sel.Labels))}
	for key, value := range sel.Labels {
		filter.Labels[key] = value
	}

	return filter
}

// Equal reports whether two selectors describe the same membership rule. The
// order of checkUids does not matter.
func (sel *ResourceSelector) Equal(other *ResourceSelector) bool {
	if sel == nil || other == nil {
		return sel == nil && other == nil
	}

	if !labelsEqual(sel.Labels, other.Labels) || len(sel.CheckUIDs) != len(other.CheckUIDs) {
		return false
	}

	listed := make(map[string]int, len(sel.CheckUIDs))
	for _, uid := range sel.CheckUIDs {
		listed[uid]++
	}

	for _, uid := range other.CheckUIDs {
		if listed[uid] == 0 {
			return false
		}

		listed[uid]--
	}

	return true
}

// StatusPageSection represents a section within a status page.
type StatusPageSection struct {
	UID           string `bun:"uid,pk,type:varchar(36)"`
	StatusPageUID string `bun:"status_page_uid,notnull"`
	Name          string `bun:"name,notnull"`
	Slug          string `bun:"slug,notnull"`
	Position      int    `bun:"position,notnull"`
	// Selector is the section's dynamic-membership rule, or nil for a
	// hand-curated section (the default, and what every pre-existing section
	// stays). Never defaulted to anything non-nil: auto-inclusion has to be an
	// explicit, deliberate act (spec 2026-08-29-11).
	Selector *SectionSelector `bun:"selector,type:jsonb"`
	// CollapsedByDefault is LEGACY (spec 2026-12-03-05): the value now lives in
	// Settings.CollapsedByDefault. The column is still written (the previous
	// release reads it during a rolling deploy) and read only as a fallback,
	// through IsCollapsedByDefault. Dropped by the contract step
	// (specs/backlog/2026-12-03-06-drop-section-collapsed-column.md).
	CollapsedByDefault bool `bun:"collapsed_by_default,notnull"`
	// Settings holds the section's display knobs (spec 2026-12-03-04), read
	// only while rendering. Later knobs need no migration.
	Settings  StatusPageSectionSettings `bun:"settings,type:jsonb,notnull"`
	CreatedAt time.Time                 `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt time.Time                 `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt *time.Time                `bun:"deleted_at"`
}

// IsCollapsedByDefault is the effective "starts closed" value: the settings key
// when present, else the legacy column (a row written by a previous-release pod
// during a rolling deploy only has the column).
func (s *StatusPageSection) IsCollapsedByDefault() bool {
	if s.Settings.CollapsedByDefault != nil {
		return *s.Settings.CollapsedByDefault
	}

	return s.CollapsedByDefault
}

// NewStatusPageSection creates a new section with generated UID.
func NewStatusPageSection(pageUID, name, slug string, position int) *StatusPageSection {
	now := time.Now()

	return &StatusPageSection{
		UID:           uuid.New().String(),
		StatusPageUID: pageUID,
		Name:          name,
		Slug:          slug,
		Position:      position,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// StatusPageSectionUpdate represents fields that can be updated on a section.
type StatusPageSectionUpdate struct {
	Name     *string
	Slug     *string
	Position *int
	// Settings is a patch merged into the stored settings in SQL: a nil field
	// inside it leaves the stored value alone. nil = no write at all. A
	// non-nil Settings.CollapsedByDefault is also written to the legacy
	// collapsed_by_default column (previous release still reads it).
	Settings *StatusPageSectionSettings
	// SetSelector must be true for Selector to be written at all; that is what
	// lets a caller CLEAR a selector (SetSelector true, Selector nil — the
	// section reverts to hand-curated) as distinct from "leave alone".
	SetSelector bool
	Selector    *SectionSelector
}

// StatusPageResource represents a check, a check group or an aggregate
// assigned to a status page section (specs 2026-08-01-03, 2026-12-06-02).
// Exactly one of CheckUID / CheckGroupUID / Selector is set — the database
// enforces it with a check constraint.
//
// A group resource renders as ONE public component: rolled-up status, weighted
// average availability across members, and maintenance from a group- or
// member-targeted window. Members are never listed publicly.
type StatusPageResource struct {
	UID        string `bun:"uid,pk,type:varchar(36)"`
	SectionUID string `bun:"section_uid,notnull"`
	// CheckUID is the individual check to display. nil when the resource
	// targets a group.
	CheckUID *string `bun:"check_uid"`
	// CheckGroupUID is the check group to display as one aggregated component.
	// nil when the resource targets an individual check.
	CheckGroupUID *string `bun:"check_group_uid"`
	// Selector makes the resource an AGGREGATE: one component rolled up from
	// the checks it selects (by labels or by hand). nil for a check or a group
	// resource. Its members live in status_page_resource_members.
	Selector    *ResourceSelector `bun:"selector,type:jsonb"`
	PublicName  *string           `bun:"public_name"`
	Explanation *string           `bun:"explanation"`
	// AutoPublish overrides the page-level auto-publish setting for this one
	// resource. nil (the default) means "inherit the page" — it is a
	// three-state column on purpose, so a page can be flipped on or off
	// without silently rewriting every resource's intent.
	AutoPublish *bool `bun:"auto_publish"`
	// ManagedBySelector marks a row the section's selector owns: the
	// reconciler created it and the reconciler will remove it when the check
	// stops matching (spec 2026-08-29-11). Operators cannot delete or reorder
	// a managed row — the selector is the source of truth for it.
	//
	// The inverse — a MANUAL row — is never touched by the reconciler, which
	// is what makes "manual placement wins" true rather than a race.
	ManagedBySelector bool      `bun:"managed_by_selector,notnull"`
	Position          int       `bun:"position,notnull"`
	CreatedAt         time.Time `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt         time.Time `bun:"updated_at,notnull,default:current_timestamp"`
}

// IsGroup reports whether the resource targets a check group rather than an
// individual check.
func (r *StatusPageResource) IsGroup() bool {
	return r.CheckGroupUID != nil && *r.CheckGroupUID != ""
}

// IsAggregate reports whether the resource is an aggregate of selected checks.
func (r *StatusPageResource) IsAggregate() bool {
	return r.Selector != nil
}

// NewStatusPageResource creates a new check-targeting resource with generated UID.
func NewStatusPageResource(sectionUID, checkUID string, position int) *StatusPageResource {
	now := time.Now()

	return &StatusPageResource{
		UID:        uuid.New().String(),
		SectionUID: sectionUID,
		CheckUID:   &checkUID,
		Position:   position,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// NewManagedStatusPageResource creates a check-targeting resource OWNED by the
// section's selector (spec 2026-08-29-11). Identical to NewStatusPageResource
// apart from the ownership flag, so a materialized row is indistinguishable
// from a manual one to every reader — which is the whole point of
// materializing instead of virtualizing.
func NewManagedStatusPageResource(sectionUID, checkUID string, position int) *StatusPageResource {
	resource := NewStatusPageResource(sectionUID, checkUID, position)
	resource.ManagedBySelector = true

	return resource
}

// NewStatusPageGroupResource creates a new group-targeting resource with
// generated UID.
func NewStatusPageGroupResource(sectionUID, checkGroupUID string, position int) *StatusPageResource {
	now := time.Now()

	return &StatusPageResource{
		UID:           uuid.New().String(),
		SectionUID:    sectionUID,
		CheckGroupUID: &checkGroupUID,
		Position:      position,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// NewStatusPageAggregateResource creates a new aggregate resource with
// generated UID. Its members are written by the reconciler.
func NewStatusPageAggregateResource(sectionUID string, selector *ResourceSelector, position int) *StatusPageResource {
	now := time.Now()

	return &StatusPageResource{
		UID:        uuid.New().String(),
		SectionUID: sectionUID,
		Selector:   selector,
		Position:   position,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// StatusPageResourceMember is one check of an aggregate resource, as last
// materialized by the reconciler from the resource's selector.
type StatusPageResourceMember struct {
	bun.BaseModel `bun:"table:status_page_resource_members,alias:sprm"`

	ResourceUID string    `bun:"resource_uid,pk"`
	CheckUID    string    `bun:"check_uid,pk"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// StatusPageResourceUpdate represents fields that can be updated on a resource.
type StatusPageResourceUpdate struct {
	PublicName  *string
	Explanation *string
	Position    *int
	// SetAutoPublish must be true for AutoPublish to be written at all; that
	// is what lets a caller reset the override back to "inherit" (SetAutoPublish
	// true, AutoPublish nil) as distinct from "leave alone".
	SetAutoPublish bool
	AutoPublish    *bool
	// SetTarget switches the resource's target kind. When true, ALL THREE
	// target columns are written: exactly one of CheckUID / CheckGroupUID /
	// Selector must be non-nil and the others are set to NULL, so the
	// constraint always holds. Leaving the aggregate kind (Selector nil) also
	// deletes the member rows, in the same transaction. When false the target
	// is left untouched.
	SetTarget     bool
	CheckUID      *string
	CheckGroupUID *string
	Selector      *ResourceSelector
}
