// Package statuspages provides HTTP handlers for status page management endpoints.
package statuspages

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/analytics"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sloghook"
	"github.com/fclairamb/solidping/server/internal/domainverify"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/badges"
	"github.com/fclairamb/solidping/server/internal/handlers/files"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspageassets"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/slugs"
	"github.com/fclairamb/solidping/server/internal/statuspagekiosk"
	"github.com/fclairamb/solidping/server/internal/statuspagelock"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/uptimebar"
)

// slugRegex validates slug format: lowercase letter, then 2-99 lowercase letters/digits/hyphens.
var slugRegex = regexp.MustCompile(`^[a-z][a-z0-9-]{2,99}$`)

const (
	// minSlugLen and maxSlugLen mirror slugRegex, which is itself kept in step
	// with the `status_pages_slug_check` / `status_page_sections_slug_check`
	// database constraints (migration 009).
	minSlugLen = 3
	maxSlugLen = 100

	// Fallbacks for names that normalize away entirely ("###", "…"), and the
	// suffix a too-short name gets ("ok" -> "ok-section").
	// Both satisfy slugRegex by construction, which is what makes
	// generateSlug total.
	slugFallbackPage    = "status-page"
	slugFallbackSection = "section"

	// defaultSectionName / defaultSectionSlug name the section every new
	// status page is seeded with (spec 2026-08-28-16). The slug is a fixed
	// literal, not generated: it's always the first section on a brand-new
	// page, so there is nothing to collide with yet.
	defaultSectionName = "Services"
	defaultSectionSlug = "services"
)

// generateSlug derives a slug from a display name. It is TOTAL: every input,
// including "" and strings made purely of punctuation, yields a string that
// satisfies slugRegex — see TestGenerateSlugAlwaysValid. The rules are shared
// with every other resource (internal/slugs).
func generateSlug(name, fallback string) string {
	return slugs.Entity().Generate(name, fallback)
}

// suffixSlug appends "-<n>", shortening the base first so the result still
// fits maxSlugLen.
func suffixSlug(base string, n int) string {
	return slugs.Entity().Suffix(base, n)
}

// slugTaken reports whether a candidate slug is already used within a scope.
type slugTaken = slugs.Taken

// resolveGeneratedSlug walks base, base-2, base-3, ... until one is free.
// Only ever used for slugs WE generated: a slug the caller supplied must
// collide loudly (ErrSlugConflict) rather than be silently renamed.
func resolveGeneratedSlug(ctx context.Context, base string, taken slugTaken) (string, error) {
	slug, err := slugs.Entity().Resolve(ctx, base, taken)
	if errors.Is(err, slugs.ErrExhausted) {
		return "", ErrSlugConflict
	}

	return slug, err
}

// resolveCreateSlug settles the slug for a newly created page or section.
//
// The two branches deliberately differ on collision. A slug the caller typed
// is part of their request, so a clash is an error they need to see
// (ErrSlugConflict); silently storing something else would be a surprise. A
// slug we generated carries no such intent, so it is disambiguated with a
// numeric suffix instead.
//
// Only a wholly absent slug ("") is generated. Whitespace ("   ") still fails
// validation as it does today — it is far more likely a mistake than an
// intent to auto-name, and turning it into a silent success would hide that.
func (s *Service) resolveCreateSlug(
	ctx context.Context, requested, name, fallback string, taken slugTaken,
) (string, error) {
	if requested == "" {
		return resolveGeneratedSlug(ctx, generateSlug(name, fallback), taken)
	}

	if err := validateSlug(requested); err != nil {
		return "", err
	}

	used, err := taken(ctx, requested)
	if err != nil {
		return "", err
	}

	if used {
		return "", ErrSlugConflict
	}

	return requested, nil
}

var (
	// ErrOrganizationNotFound is returned when an organization is not found.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrStatusPageNotFound is returned when a status page is not found.
	ErrStatusPageNotFound = errors.New("status page not found")
	// ErrStatusPageSectionNotFound is returned when a section is not found.
	ErrStatusPageSectionNotFound = errors.New("status page section not found")
	// ErrStatusPageResourceNotFound is returned when a resource (component) is
	// not found in the addressed section. A resource of another section, page
	// or org answers this too: resource UIDs are public on the status page.
	ErrStatusPageResourceNotFound = errors.New("status page resource not found")
	// ErrBulkResourcesInvalid is returned when a bulk create has no check.
	ErrBulkResourcesInvalid = errors.New("checkUids must list at least one check")
	// ErrBulkResourcesTooMany is returned when a bulk create exceeds MaxBulkResources.
	ErrBulkResourcesTooMany = errors.New("too many checks in one request")
	// ErrCheckNotFound is returned when a check is not found.
	ErrCheckNotFound = errors.New("check not found")
	// ErrCheckUIDInvalid is returned when an entry in a create-status-page
	// request's checkUids does not resolve to a check in the org. Always
	// wrapped with the offending UID via fmt.Errorf("%w: %s", ...) so
	// err.Error() names it, mirroring ErrSettingsUnknownField.
	ErrCheckUIDInvalid = errors.New("checkUids contains an unknown check uid")
	// ErrCheckGroupNotFound is returned when a check group is not found.
	ErrCheckGroupNotFound = errors.New("check group not found")
	// ErrResourceTargetInvalid is returned when a resource write sets zero or
	// several of checkUid / checkGroupUid / selector. A resource targets
	// exactly one of them (specs 2026-08-01-03, 2026-12-06-02), mirroring the
	// database's check constraint.
	ErrResourceTargetInvalid = errors.New("exactly one of checkUid, checkGroupUid or selector must be set")
	// ErrSlugConflict is returned when a slug already exists.
	ErrSlugConflict = errors.New("slug already exists")
	// ErrInvalidSlugFormat is returned when a slug has an invalid format.
	ErrInvalidSlugFormat = errors.New("invalid slug format")
	// ErrInvalidHistoryPeriod is returned when historyPeriod is not one of the
	// supported enum values (24h, 7d, 30d, 90d).
	ErrInvalidHistoryPeriod = errors.New("invalid history period")
	// ErrInvalidHistoryDays is returned when the legacy historyDays is sent
	// without historyPeriod and falls outside [MinHistoryDays, MaxHistoryDays].
	ErrInvalidHistoryDays = errors.New("invalid history days")
	// ErrInvalidAutoResolve is returned when autoResolve is not one of
	// always | if_untouched | never.
	ErrInvalidAutoResolve = errors.New("invalid auto-resolve policy")
	// ErrInvalidAutoPublishDelay is returned when autoPublishDelaySeconds is
	// outside 0–86400. Zero is legal and means "publish immediately".
	ErrInvalidAutoPublishDelay = errors.New("auto-publish delay must be between 0 and 86400 seconds")
	// ErrInvalidRefreshInterval is returned when refreshIntervalSeconds is not
	// one of models.StatusPageRefreshIntervals.
	ErrInvalidRefreshInterval = errors.New("refresh interval must be one of 0, 15, 30, 60, 300 seconds")
	// ErrInvalidMaintenanceDays is returned when maintenanceUpcomingDays or
	// maintenancePastDays is outside 0..90.
	ErrInvalidMaintenanceDays = errors.New("maintenance days must be between 0 and 90")
	// ErrReorderUIDsMismatch is returned when a reorder request's UID list
	// does not exactly match the section's current resources (missing,
	// extra, or duplicate UIDs).
	ErrReorderUIDsMismatch = errors.New("reorder uids do not match the section's resources")
	// ErrCustomCSSTooLarge is returned when customCss exceeds MaxCustomCSSBytes.
	ErrCustomCSSTooLarge = errors.New("custom css is too large")
	// ErrCustomCSSImport is returned when customCss contains an @import rule.
	ErrCustomCSSImport = errors.New("custom css must not contain @import")
	// ErrInvalidAvailabilityThresholds is returned when the effective
	// (submitted or defaulted) availability thresholds don't satisfy
	// 0 < thresholdDegraded < thresholdUp <= 100.
	ErrInvalidAvailabilityThresholds = errors.New(
		"thresholdDegraded must be greater than 0, less than thresholdUp, and thresholdUp must be at most 100")
	// ErrSettingsUnknownField is returned when the settings object (or a
	// section within it) contains a key that doesn't match the typed struct —
	// DisallowUnknownFields catches typos instead of silently dropping them.
	ErrSettingsUnknownField = errors.New("settings contains an unknown field")
	// ErrSelectorInvalid is returned when a section `selector` is not valid
	// JSON or carries a key the SectionSelector struct does not define.
	// Strict on purpose: a lenient decode would turn `{"lables":{...}}` into a
	// selector that silently matches nothing forever, which is the exact
	// failure mode dynamic sections exist to remove (spec 2026-08-29-11).
	ErrSelectorInvalid = errors.New("selector is not a valid membership rule")
	// ErrResourceManagedBySelector is returned when an operator tries to delete
	// or re-target a resource the section's selector owns. The selector is the
	// source of truth for those rows: allowing the delete would look like it
	// worked and then silently undo itself on the next reconcile, which is a
	// worse answer than refusing. Editing the selector (or adding the check
	// manually, which always wins) is the way to change the membership.
	ErrResourceManagedBySelector = errors.New("resource is managed by the section selector")
)

// MaxCustomCSSBytes caps a status page's custom stylesheet. 64 KB is far more
// than a re-theme needs (the whole status0 variable set is a few hundred
// bytes) while keeping the value cheap to store and to ship on every public
// page render.
const MaxCustomCSSBytes = 64 * 1024

// validateCustomCSS enforces the two write-side rules on a custom stylesheet:
// a 64 KB cap, and no @import — which would let the page chain arbitrary
// third-party stylesheets (and, through them, fetch-on-render URLs) beyond
// what the operator actually reviewed. External url() references (web fonts,
// background images) stay deliberately allowed: the page admin is trusted for
// their own public page, and blocking them would make the feature useless.
// A nil pointer (field omitted) is valid.
func validateCustomCSS(css *string) error {
	if css == nil {
		return nil
	}

	if len(*css) > MaxCustomCSSBytes {
		return ErrCustomCSSTooLarge
	}

	// Case-insensitive, position-independent: "@IMPORT", a mid-file
	// "\n  @import", and an in-comment one are all rejected. Being stricter
	// than the CSS grammar is intentional — there is no legitimate reason for
	// the substring to appear in a status-page theme.
	if strings.Contains(strings.ToLower(*css), "@import") {
		return ErrCustomCSSImport
	}

	return nil
}

// validateAvailabilitySettings validates the EFFECTIVE (submitted-or-default)
// availability thresholds: 0 < thresholdDegraded < thresholdUp <= 100. A nil
// section resolves to the defaults, which always pass — this is the positive
// control that defaults are never invalid.
func validateAvailabilitySettings(a *models.AvailabilitySettings) error {
	up, degraded := a.EffectiveThresholds()

	if !(degraded > 0 && degraded < up && up <= 100) {
		return ErrInvalidAvailabilityThresholds
	}

	return nil
}

// resolveSettingsUpdate applies the no-deep-merge PATCH semantics for
// status_pages.settings against the page's current value:
//   - req not mentioning "settings" at all (SettingsPresent=false) ⇒ nil,
//     nil: the caller must leave the column untouched.
//   - "settings" present but the "availability" key absent from it ⇒ the
//     section is left as current (sections not mentioned are untouched).
//   - "availability" present as an object ⇒ replaces the section wholly
//     (not a field-by-field merge).
//   - "availability" present as explicit null ⇒ resets the section to
//     defaults (nil).
//
// A top-level explicit `"settings": null` (Settings==nil but
// SettingsPresent==true) has no sections to inspect, so it is a no-op —
// consistent with "sections not mentioned are untouched" since there are no
// section keys to mention.
func resolveSettingsUpdate(
	current models.StatusPageSettings, req *UpdateStatusPageRequest,
) (*models.StatusPageSettings, error) {
	if !req.SettingsPresent {
		return nil, nil //nolint:nilnil // nil,nil is the documented "leave untouched" sentinel
	}

	next := current

	if req.Settings != nil && req.Settings.AvailabilitySet {
		if req.Settings.Availability == nil {
			next.Availability = nil
		} else {
			next.Availability = &models.AvailabilitySettings{
				ThresholdUp:        req.Settings.Availability.ThresholdUp,
				ThresholdDegraded:  req.Settings.Availability.ThresholdDegraded,
				ExcludeMaintenance: req.Settings.Availability.ExcludeMaintenance,
			}
		}
	}

	if req.Settings != nil && req.Settings.ThemeSet {
		next.Theme = req.Settings.Theme
	}

	if req.Settings != nil && req.Settings.SubscriptionsSet {
		next.Subscriptions = req.Settings.Subscriptions
	}

	if req.Settings != nil && req.Settings.RecentUpdatesSet {
		next.RecentUpdates = req.Settings.RecentUpdates
	}

	if req.Settings != nil && req.Settings.PastIncidentsSet {
		next.PastIncidents = req.Settings.PastIncidents
	}

	if err := validateAvailabilitySettings(next.Availability); err != nil {
		return nil, err
	}

	if err := validateThemeSettings(next.Theme); err != nil {
		return nil, err
	}

	return &next, nil
}

func validateSlug(slug string) error {
	if slug == "" {
		return nil
	}

	if _, err := uuid.Parse(slug); err == nil {
		return ErrInvalidSlugFormat
	}

	if !slugRegex.MatchString(slug) {
		return ErrInvalidSlugFormat
	}

	return nil
}

// validateHistoryPeriod rejects a non-nil historyPeriod that is not one of the
// supported enum values. A nil pointer (field omitted) is valid.
func validateHistoryPeriod(period *string) error {
	if period == nil {
		return nil
	}

	if !models.StatusPagePeriod(*period).Valid() {
		return ErrInvalidHistoryPeriod
	}

	return nil
}

// Bounds of the legacy historyDays input and of the day count every read path
// sizes its window, buckets and slices with. 90 is the longest period the
// enum offers (90d); a larger stored value used to size allocations directly
// (spec 2026-11-16-01).
const (
	MinHistoryDays = 1
	MaxHistoryDays = 90
)

// validateHistoryDays rejects a legacy historyDays outside
// [MinHistoryDays, MaxHistoryDays]. It only applies when historyPeriod is
// absent: when the enum is present, historyDays is ignored (the enum wins).
func validateHistoryDays(period *string, days *int) error {
	if period != nil || days == nil {
		return nil
	}

	if *days < MinHistoryDays || *days > MaxHistoryDays {
		return ErrInvalidHistoryDays
	}

	return nil
}

// ClampHistoryDays bounds a stored history_days to [MinHistoryDays,
// MaxHistoryDays]. Defense in depth for rows written before the write path
// validated the value: every read path that sizes a window, a bucket count or
// a slice from the column goes through it.
func ClampHistoryDays(days int) int {
	return min(max(days, MinHistoryDays), MaxHistoryDays)
}

// maxAutoPublishDelaySeconds bounds the debounce at a day. A longer delay is
// indistinguishable from "never publish", which autoPublish=false already says.
const maxAutoPublishDelaySeconds = 86400

// validateAutoPublishSettings rejects an unknown auto-resolve policy or an
// out-of-range debounce. Nil pointers (fields omitted) are valid.
func validateAutoPublishSettings(autoResolve *string, delaySeconds *int) error {
	if autoResolve != nil && !models.AutoResolvePolicy(*autoResolve).IsValid() {
		return ErrInvalidAutoResolve
	}

	if delaySeconds != nil && (*delaySeconds < 0 || *delaySeconds > maxAutoPublishDelaySeconds) {
		return ErrInvalidAutoPublishDelay
	}

	return nil
}

// validateRefreshInterval rejects a value outside the allowed list. Nil (field
// omitted) is valid.
func validateRefreshInterval(seconds *int) error {
	if seconds != nil && !models.IsValidRefreshInterval(*seconds) {
		return ErrInvalidRefreshInterval
	}

	return nil
}

// validateMaintenanceDays rejects an out-of-range maintenance horizon. Nil
// pointers (fields omitted) are valid.
func validateMaintenanceDays(days ...*int) error {
	for _, d := range days {
		if d != nil && (*d < 0 || *d > models.MaxMaintenanceDays) {
			return ErrInvalidMaintenanceDays
		}
	}

	return nil
}

// Service provides business logic for status page management.
type Service struct {
	db  db.Service
	cfg *config.Config
	// ent gates MaxCustomDomains when setting a new custom domain. nil disables
	// the quota check (e.g. the MCP handler, which never sets domains).
	ent *entitlements.Service
	// verifier runs the custom-domain DNS checks. Injectable for tests.
	verifier *domainverify.Verifier
	// unlockLimiter throttles password-page unlock attempts per (IP, page).
	unlockLimiter *unlockRateLimiter
	// verifyLimiter throttles the synchronous verify-now endpoint per org.
	verifyLimiter *verifyRateLimiter
	// certStatus reports the in-server-ACME certificate state for a custom
	// domain. nil when in-server TLS is off (self-hosted behind an external
	// proxy, or acme.enabled = false), in which case the response simply omits
	// customDomainCertStatus.
	certStatus CertStatusProvider
	// forgetDomain drops TLS state for a domain that stopped being ours. Same
	// object as certStatus when the edge is running; nil otherwise.
	forgetDomain DomainForgetter
	// analytics receives the status_page_published product event. Injectable
	// for tests: nil means "use the process-wide client" (the no-op unless
	// PostHog is configured), while a test attaches its OWN recorder here.
	//
	// This is deliberately per-Service rather than a swapped-out global. Every
	// test that creates or updates a status page goes through a capture path,
	// so a shared mutable global made any two such tests collide under
	// t.Parallel() — one test's events landing in another's assertions. Per
	// spec 2026-08-02-08's own convention, that is a bug to design out, not a
	// flake to re-run past.
	analytics analytics.Client
	// publicIncidents supplies the activeIncidents[] block on the public view.
	// nil = the feature is not wired (tests, or a build without status-page
	// publications), in which case the field is simply omitted.
	publicIncidents PublicIncidentProvider
	// jobs queues the operator email sent when a custom domain is hard-demoted
	// by the synchronous Verify button. nil (the MCP handler, most tests) still
	// records the audit event — only the mail is skipped.
	jobs jobsvc.Service
	// reconcileMarks rate-limits the page-view backstop reconcile of selector
	// sections (spec 2026-08-29-11). Process-local: it only throttles an
	// idempotent operation, so replicas converge on the same rows regardless.
	reconcileMarks selectorReconcileMarks
	// memo holds the computed public views for statuspagecache.PageMemoTTL
	// (spec 2026-09-22-09). Per process, never consulted before the access gate
	// has passed — see memo.go. nil is valid and computes through, which is what
	// a Service built as a struct literal gets.
	memo *pageMemo
	// regionLabels resolves region display names for the response-time chart.
	regionLabels RegionLabelProvider
}

// SetJobsService wires the job queue used to deliver the custom-domain
// demotion alert. Optional: without it the demotion is still recorded as an
// audit event, it simply reaches nobody's inbox.
func (s *Service) SetJobsService(jobs jobsvc.Service) {
	s.jobs = jobs
}

// SetPublicIncidentProvider wires the incident-publication projection into the
// public page view. Optional.
func (s *Service) SetPublicIncidentProvider(p PublicIncidentProvider) {
	s.publicIncidents = p
}

// CertStatusProvider reports the TLS certificate state of a custom domain so
// the dashboard can explain why HTTPS is not live yet. Implemented by
// internal/tlsedge; injected via Service.SetCertStatusProvider to keep this
// package free of a certmagic dependency.
type CertStatusProvider interface {
	// CertStatus returns "issued", "error" or "none" for a (normalized) domain.
	CertStatus(domain string) string
}

// DomainForgetter drops every trace of a hostname the instance no longer
// serves — the cached certificate, its private key and the memoized "this host
// is ours" answer. Implemented by internal/tlsedge.
//
// This is hygiene, not the security boundary: the edge refuses to serve any
// host that is not currently mapped, whether or not the material was cleaned
// up. It exists so a private key for a domain someone else may now control does
// not sit in tls_storage until natural expiry.
type DomainForgetter interface {
	ForgetDomain(ctx context.Context, domain string)
}

// SetCertStatusProvider wires the in-server ACME edge into the custom-domain
// responses. Safe to skip entirely — a nil provider just omits the field.
//
// The same object is picked up as a DomainForgetter when it implements one,
// which avoids a second injection point in the app wiring for what is always
// the same edge.
func (s *Service) SetCertStatusProvider(provider CertStatusProvider) {
	s.certStatus = provider

	if forgetter, ok := provider.(DomainForgetter); ok {
		s.forgetDomain = forgetter
	}
}

// forget drops edge state for a domain that stopped being ours. No-op when
// in-server TLS is off, which is the default.
func (s *Service) forget(ctx context.Context, domain *string) {
	if s.forgetDomain == nil || domain == nil || *domain == "" {
		return
	}

	s.forgetDomain.ForgetDomain(ctx, *domain)
}

// NewService creates a new status pages service. cfg may be nil (e.g. the MCP
// handler doesn't have an app config to hand) — the uptime-bar query's safety
// cap then falls back to the documented retention defaults instead of the
// org's actual configured values. ent may be nil to disable custom-domain quota
// enforcement (callers that never set domains).
func NewService(dbService db.Service, cfg *config.Config, ent *entitlements.Service) *Service {
	return &Service{
		db:            dbService,
		cfg:           cfg,
		ent:           ent,
		verifier:      domainverify.New(),
		verifyLimiter: newVerifyRateLimiter(customDomainVerifyPerMinute, time.Minute),
		unlockLimiter: newUnlockRateLimiter(),
		memo:          newPageMemo(),
		regionLabels:  newRegionsLabelProvider(dbService),
	}
}

// uptimebarHints resolves everything uptimebar needs to bound its queries, ONCE
// per request: the live raw/hour aggregation retention.
//
// Retention is resolved with the same precedence as the aggregation job itself —
// env > performance.* global parameter > legacy koanf field > documented default
// (systemconfig.ResolveReadSideRetention). It must NOT read the koanf config
// alone: the server "Aggregation" settings tab writes the performance.*
// parameters, which never reach the koanf struct, so a stale hint would make
// uptimebar clamp its raw-tier query shorter than the window the job actually
// keeps raw for — silently dropping raw rows no rollup covers yet.
func (s *Service) uptimebarHints(ctx context.Context) uptimebar.Hints {
	rawHours, hourDays := systemconfig.ResolveReadSideRetention(ctx, s.db, s.cfg)

	return uptimebar.Hints{
		RetentionRawHours: rawHours,
		RetentionHourDays: hourDays,
	}
}

// --- Response types ---

// StatusUpdatePublicResponse represents a status update for public display.
type StatusUpdatePublicResponse struct {
	UID          string  `json:"uid"`
	SectionUID   *string `json:"sectionUid,omitempty"`
	CheckUID     *string `json:"checkUid,omitempty"`
	IncidentUID  *string `json:"incidentUid,omitempty"`
	Title        string  `json:"title"`
	BodyMarkdown string  `json:"bodyMarkdown"`
	// TitleI18n / BodyI18n are the recipes of a machine-written update, so
	// the page renders it in the visitor's language.
	TitleI18n *models.LocalizedText `json:"titleI18n,omitempty"`
	BodyI18n  *models.LocalizedText `json:"bodyI18n,omitempty"`
	// Translations is the hand-written title and body in other languages.
	Translations models.Translations `json:"translations,omitempty"`
	LinkURL      *string             `json:"linkUrl,omitempty"`
	Kind         string              `json:"kind"`
	PublishedAt  time.Time           `json:"publishedAt"`
}

// PublicIncidentProvider supplies the active incident publications rendered on
// a public status page (spec 2026-08-19-08). It is a small interface set by
// server.go rather than a direct dependency, which keeps the import edge
// one-way: incidentpublications resolves pages through db.Service, and this
// package never has to import it.
type PublicIncidentProvider interface {
	ListPublicIncidents(ctx context.Context, page *models.StatusPage, activeOnly bool) ([]PublicIncident, error)
}

// PublicIncident is the wire shape of one publicly visible incident. It mirrors
// incidentpublications.PublicIncident field for field; it is redeclared here so
// the provider interface can be satisfied without an import cycle, and so this
// package's response type stays self-describing.
type PublicIncident struct {
	UID               string                `json:"uid"`
	Title             string                `json:"title"`
	TitleI18n         *models.LocalizedText `json:"titleI18n,omitempty"`
	Translations      models.Translations   `json:"translations,omitempty"`
	State             string                `json:"state"`
	Severity          *string               `json:"severity,omitempty"`
	StartedAt         time.Time             `json:"startedAt"`
	ResolvedAt        *time.Time            `json:"resolvedAt,omitempty"`
	AffectedResources []string              `json:"affectedResources,omitempty"`
	// Components are the declared impact levels open on the incident.
	Components []PublicIncidentComponent `json:"components,omitempty"`
	Updates    []PublicIncidentUpdate    `json:"updates,omitempty"`
}

// PublicIncidentComponent is the impact level an incident declares on one
// component of the page (spec 2026-12-03-03).
type PublicIncidentComponent struct {
	ResourceUID string                 `json:"resourceUid"`
	Name        string                 `json:"name"`
	Impact      models.ComponentImpact `json:"impact"`
	Since       time.Time              `json:"since"`
}

// PublicIncidentComponentChange is one impact change an update made.
type PublicIncidentComponentChange struct {
	ResourceUID string                 `json:"resourceUid"`
	Name        string                 `json:"name"`
	From        models.ComponentImpact `json:"from"`
	To          models.ComponentImpact `json:"to"`
}

// PublicIncidentUpdate is one narrative entry on a public incident.
type PublicIncidentUpdate struct {
	UID          string                `json:"uid"`
	Kind         string                `json:"kind"`
	Title        string                `json:"title"`
	BodyMarkdown string                `json:"bodyMarkdown"`
	TitleI18n    *models.LocalizedText `json:"titleI18n,omitempty"`
	BodyI18n     *models.LocalizedText `json:"bodyI18n,omitempty"`
	Translations models.Translations   `json:"translations,omitempty"`
	PublishedAt  time.Time             `json:"publishedAt"`
	// ComponentChanges are the impact changes this update made.
	ComponentChanges []PublicIncidentComponentChange `json:"componentChanges,omitempty"`
}

// StatusPageResponse represents a status page in API responses.
type StatusPageResponse struct {
	UID              string  `json:"uid"`
	Name             string  `json:"name"`
	Slug             string  `json:"slug"`
	Description      *string `json:"description,omitempty"`
	Visibility       string  `json:"visibility"`
	IsDefault        bool    `json:"isDefault"`
	Enabled          bool    `json:"enabled"`
	ShowAvailability bool    `json:"showAvailability"`
	ShowResponseTime bool    `json:"showResponseTime"`
	HistoryDays      int     `json:"historyDays"`
	HistoryPeriod    string  `json:"historyPeriod"`
	Language         *string `json:"language,omitempty"`
	// AutoPublish / AutoPublishDelaySeconds / AutoResolve are the incident
	// auto-publication settings (spec 2026-08-19-08). They are OPERATOR
	// settings and are echoed on both admin and public payloads, like the other
	// display settings — none of them reveals anything the page does not
	// already show.
	AutoPublish             bool   `json:"autoPublish"`
	AutoPublishDelaySeconds int    `json:"autoPublishDelaySeconds"`
	AutoResolve             string `json:"autoResolve"`
	// PublishDegraded is the degraded-incident opt-in (spec 2026-09-22-03).
	// Always emitted: false is the meaningful default and the form has to be
	// able to tell it from "not sent".
	PublishDegraded bool `json:"publishDegraded"`
	// MaintenanceUpcomingDays / MaintenancePastDays are the horizons of the
	// public maintenance blocks, in days (0 hides the block; spec
	// 2026-12-01-03). Always emitted.
	MaintenanceUpcomingDays int `json:"maintenanceUpcomingDays"`
	MaintenancePastDays     int `json:"maintenancePastDays"`
	// RefreshIntervalSeconds is how often the public page refreshes itself
	// (0 = off; spec 2026-12-12-01). Always emitted, on the public payloads too.
	RefreshIntervalSeconds int `json:"refreshIntervalSeconds"`
	// HideBranding means different things on the two payload families, and
	// that is deliberate.
	//
	//   * On the ADMIN payloads it is the page's raw opt-in column, so the
	//     dash0 toggle round-trips honestly even while the org is not
	//     entitled. `WhiteLabelAllowed` alongside says whether it has any
	//     effect right now.
	//   * On the PUBLIC payload it is the RESOLVED decision — already ANDed
	//     with the org's `whiteLabel` entitlement — so status0 never has to
	//     know what a plan is, and a downgrade restores the badge with no
	//     client-side logic at all.
	HideBranding bool `json:"hideBranding"`
	// WhiteLabelAllowed reports the org's `whiteLabel` entitlement. Admin
	// payloads only: it is plan information, and a public status page has no
	// business disclosing which plan pays for it.
	WhiteLabelAllowed *bool `json:"whiteLabelAllowed,omitempty"`
	// HasPassword reports that the page is gated by a password. The hash
	// itself is never serialized anywhere.
	HasPassword bool `json:"hasPassword,omitempty"`
	// LogoURL / FaviconURL are the stable public paths of the page's uploaded
	// brand assets (spec 2026-08-21-07), or absent when the slot is unset.
	// They are set on BOTH admin and public payloads: a brand asset is
	// deliberately world-readable, and status0 is the primary consumer.
	LogoURL    *string `json:"logoUrl,omitempty"`
	FaviconURL *string `json:"faviconUrl,omitempty"`
	// OrgName / OrgLogoURL carry the owning organization's identity on the
	// PUBLIC payload so status0 can show it. OrgLogoURL is only ever a
	// first-party `/pub/assets/<uid>` path: status0 runs under `img-src
	// 'self'`, so an external http(s) org logo would be blocked and is omitted.
	OrgName    string  `json:"orgName,omitempty"`
	OrgLogoURL *string `json:"orgLogoUrl,omitempty"`
	// CustomCSS is the operator-authored stylesheet the public page injects as
	// a <style> text node. Unlike the custom-domain fields below it is set on
	// the PUBLIC responses too — status0 is its only consumer.
	CustomCSS     *string                      `json:"customCss,omitempty"`
	Sections      []StatusPageSectionResponse  `json:"sections,omitempty"`
	RecentUpdates []StatusUpdatePublicResponse `json:"recentUpdates,omitempty"`
	CreatedAt     *time.Time                   `json:"createdAt,omitempty"`
	// Custom-domain fields are populated ONLY on the authenticated org
	// endpoints (see enrichCustomDomain); the public ViewStatusPage path never
	// sets them, so a custom domain and its challenge token never leak publicly.
	CustomDomain        *string               `json:"customDomain,omitempty"`
	CustomDomainStatus  string                `json:"customDomainStatus,omitempty"`
	CustomDomainRecords []domainverify.Record `json:"customDomainRecords,omitempty"`
	// CustomDomainCertStatus is the in-server-ACME certificate state:
	// "none" (nothing issued yet), "issued", or "error" (last issuance
	// attempt failed — see the server log for the reason). Empty when
	// in-server TLS is disabled or the domain is not verified yet.
	CustomDomainCertStatus string `json:"customDomainCertStatus,omitempty"`
	// CustomDomainState is the lifecycle state (spec 2026-08-23-03):
	// none | pending | active | grace | demoted. `grace` is the one that
	// customDomainStatus cannot express — the page is still being served, but
	// its DNS re-checks are failing and it will go dark if nothing is done.
	CustomDomainState string `json:"customDomainState,omitempty"`
	// CustomDomainDegradedSince is when the domain entered `grace`. Nil
	// otherwise.
	CustomDomainDegradedSince *time.Time `json:"customDomainDegradedSince,omitempty"`
	// CustomDomainLastCheck is the diagnostic from the last re-verification:
	// the mode used, the target expected, what DNS returned. Admin-only, like
	// the domain itself.
	CustomDomainLastCheck *string `json:"customDomainLastCheck,omitempty"`
	// Settings mirrors the status_pages.settings storage shape: nil
	// sub-fields mean "using the default". Present on both admin and public
	// payloads (spec 2026-08-03-01).
	Settings *SettingsResponse `json:"settings,omitempty"`
	// AvailabilityThresholds carries the RESOLVED effective thresholds (never
	// nil/omitted) so public consumers don't need to know the defaults.
	AvailabilityThresholds AvailabilityThresholdsResponse `json:"availabilityThresholds"`
	// OverallStatus is the page-level rollup (spec 2026-08-08-05): one of
	// operational | degraded | down | maintenance | unknown, computed once
	// server-side via models.RollupPageStatus so status0, the public summary
	// endpoint (spec 2026-08-08-06) and the SVG badge (spec 2026-08-08-07)
	// always agree. Only populated on the live public view paths
	// (ViewStatusPage / ViewDefaultStatusPage) — omitted on admin listings
	// that don't load live resource data.
	OverallStatus string `json:"overallStatus,omitempty"`
	// StatusCounts tallies resources per OverallStatus category. Same
	// population rule as OverallStatus.
	StatusCounts *StatusCountsResponse `json:"statusCounts,omitempty"`
	// ActiveIncidents are the currently-open incident publications for this
	// page (spec 2026-08-19-08) — what the banner and the active-incidents
	// section render. Same population rule as OverallStatus: public view paths
	// only. Every field on them is operator-authored or templated from the
	// page's own public resource names; no probe diagnostics can reach here.
	ActiveIncidents []PublicIncident `json:"activeIncidents,omitempty"`
	// UpcomingMaintenance lists the maintenance windows (spec
	// 2026-11-27-06) that are in progress or start within
	// upcomingMaintenanceHorizon and target a resource this page shows.
	// Public view paths only, like ActiveIncidents; never on admin listings.
	//
	// Deprecated: ongoing + upcoming, kept for one minor version so a cached
	// old status0 bundle keeps working; read Maintenance instead.
	UpcomingMaintenance []PublicMaintenance `json:"upcomingMaintenance,omitempty"`
	// Maintenance is the page's three maintenance blocks (spec 2026-12-01-03):
	// ongoing, upcoming and past, built from the windows published on this page.
	Maintenance *PublicMaintenanceBlocks `json:"maintenance,omitempty"`
	// OverallAvailabilityPct is the PAGE-level uptime over the page's own
	// history period (spec 2026-08-29-08) — the mean of the per-resource
	// `availability.overallAvailabilityPct` values, resources with no data
	// excluded. Omitted when `showAvailability` is off, and when no resource
	// has any data at all. Public view paths only, like OverallStatus.
	OverallAvailabilityPct *float64 `json:"overallAvailabilityPct,omitempty"`
	// HasKioskToken reports that a kiosk token is minted for this page (spec
	// 2026-08-29-08). ADMIN payloads only: it says something about how the
	// page is reachable, and the token itself is never serialized after the
	// mint call that created it.
	HasKioskToken bool `json:"hasKioskToken,omitempty"`
}

// StatusCountsResponse mirrors models.PageStatusCounts on the wire (spec
// 2026-08-08-05).
type StatusCountsResponse struct {
	Operational int `json:"operational"`
	Degraded    int `json:"degraded"`
	// Partial counts the resources an open incident declares in partial
	// outage (spec 2026-12-03-03).
	Partial     int `json:"partial"`
	Down        int `json:"down"`
	Maintenance int `json:"maintenance"`
	Unknown     int `json:"unknown"`
}

// StatusPageSummary is the lightweight page-level rollup a status page
// resolves to (spec 2026-08-08-06). It carries just enough for the handler to
// build the public summary response — the URL itself is built by the handler
// since it needs the incoming request's scheme/host.
type StatusPageSummary struct {
	Status   models.PageStatus
	Counts   models.PageStatusCounts
	PageName string
	PageSlug string
	// CustomDomain is the verified, active custom domain for this page, or ""
	// when the page is served path-based only.
	CustomDomain string
	// Visibility is the page's stored visibility (`public`, `password` or
	// `private`). It never reaches the wire — it exists so the handler can
	// decide who may cache the response, which depends on the page rather than
	// on whether this particular caller was let in (spec 2026-08-22-06).
	Visibility string
	// RefreshIntervalSeconds is the page's refresh interval; the handler derives
	// the response's max-age from it (spec 2026-12-12-01).
	RefreshIntervalSeconds int
	// OverallAvailabilityPct is the page-level uptime over the page's history
	// period (spec 2026-08-29-08), or nil when the page hides availability,
	// nothing has data, or the caller asked for the cheap variant (the SVG
	// badge, which has nowhere to render a percentage).
	OverallAvailabilityPct *float64
}

// AvailabilitySettingsResponse mirrors models.AvailabilitySettings on the
// wire — nil fields mean "using the default".
type AvailabilitySettingsResponse struct {
	ThresholdUp        *float64 `json:"thresholdUp,omitempty"`
	ThresholdDegraded  *float64 `json:"thresholdDegraded,omitempty"`
	ExcludeMaintenance *bool    `json:"excludeMaintenance,omitempty"`
}

// SettingsResponse mirrors models.StatusPageSettings on the wire.
type SettingsResponse struct {
	Availability *AvailabilitySettingsResponse `json:"availability,omitempty"`
	Theme        *models.ThemeSettings         `json:"theme,omitempty"`
	// Subscriptions is on public payloads too: status0 reads it to decide
	// whether to render the subscription widget.
	Subscriptions *models.SubscriptionsSettings `json:"subscriptions,omitempty"`
	// RecentUpdates and PastIncidents are on public payloads too: status0
	// reads them to decide whether to render those blocks.
	RecentUpdates *models.RecentUpdatesSettings `json:"recentUpdates,omitempty"`
	PastIncidents *models.PastIncidentsSettings `json:"pastIncidents,omitempty"`
}

// AvailabilityThresholdsResponse carries the resolved (never-nil) effective
// availability thresholds for a page, e.g. for a future legend/target line.
type AvailabilityThresholdsResponse struct {
	ThresholdUp       float64 `json:"thresholdUp"`
	ThresholdDegraded float64 `json:"thresholdDegraded"`
}

// StatusPageSectionSettingsResponse is the display settings of a section.
// Columns is always present (1 when unset).
type StatusPageSectionSettingsResponse struct {
	Columns            int  `json:"columns"`
	CollapsedByDefault bool `json:"collapsedByDefault"`
}

// SectionSettingsRequest is the settings object of a section write. A key left
// out is unchanged (create: the default).
type SectionSettingsRequest struct {
	Columns            *int  `json:"columns,omitempty"`
	CollapsedByDefault *bool `json:"collapsedByDefault,omitempty"`
}

// toModel validates the request and returns the settings patch.
func (r *SectionSettingsRequest) toModel() (*models.StatusPageSectionSettings, error) {
	if r == nil {
		return nil, nil //nolint:nilnil // absent settings = no write
	}

	settings := models.StatusPageSectionSettings{Columns: r.Columns, CollapsedByDefault: r.CollapsedByDefault}
	if err := settings.Validate(); err != nil {
		return nil, err
	}

	return &settings, nil
}

// StatusPageSectionResponse represents a section in API responses.
type StatusPageSectionResponse struct {
	UID      string `json:"uid"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Position int    `json:"position"`
	// Settings is the section's display settings, on admin AND public payloads.
	Settings StatusPageSectionSettingsResponse `json:"settings"`
	// Status / StatusCounts are the section's own live rollup, computed by the
	// server on the public view paths only (like the page's OverallStatus), so
	// status0 never recomputes it. An empty section is operational with zero
	// counts.
	Status       string                `json:"status,omitempty"`
	StatusCounts *StatusCountsResponse `json:"statusCounts,omitempty"`
	// Selector is the section's dynamic-membership rule (spec 2026-08-29-11),
	// absent on a hand-curated section.
	//
	// ADMIN RESPONSES ONLY. The public payload strips it: a selector spells out
	// the org's internal label taxonomy ("env=prod", "tier=internal"), which is
	// exactly the kind of topology hint every other field on this struct is
	// careful not to leak.
	Selector *models.SectionSelector `json:"selector,omitempty"`
	// SelectorMatchTotal is how many checks the selector matches in total, and
	// SelectorTruncated says whether that exceeded maxManagedResourcesPerSection
	// so the section is showing a prefix. Admin-only, like Selector; they exist
	// so the dashboard can say "and N more" instead of quietly showing a subset.
	SelectorMatchTotal int  `json:"selectorMatchTotal,omitempty"`
	SelectorTruncated  bool `json:"selectorTruncated,omitempty"`
	// SelectorGroupMissing reports that a group-based selector's saved group
	// was deleted. It is admin-only like Selector: public pages simply show an
	// empty dynamic section rather than exposing internal group topology.
	SelectorGroupMissing bool `json:"selectorGroupMissing,omitempty"`
	// SelectorClaimedElsewhere is how many of the selector's matched checks are
	// already displayed by resource rows OUTSIDE this section — earlier
	// selector sections and manual rows both count (spec
	// 2026-08-31-01: a section that renders empty or partial because every
	// match was claimed elsewhere used to give the operator no way to tell
	// that apart from a broken label rule). SelectorClaimedSectionName names
	// the section holding the most of them, so the dashboard can say "already
	// shown in '{{name}}'" — kept to a single name rather than a full list to
	// keep the payload minimal. Admin-only, like SelectorMatchTotal; a failed
	// lookup leaves both fields zero rather than failing the page load.
	SelectorClaimedElsewhere   int                          `json:"selectorClaimedElsewhere,omitempty"`
	SelectorClaimedSectionName string                       `json:"selectorClaimedSectionName,omitempty"`
	Resources                  []StatusPageResourceResponse `json:"resources,omitempty"`
	CreatedAt                  *time.Time                   `json:"createdAt,omitempty"`
}

// StatusPageResourceResponse represents a resource in API responses. On the
// admin payload exactly one of CheckUID / CheckGroupUID / Selector is set
// (specs 2026-08-01-03, 2026-12-06-02). On the public payload an aggregate
// carries none of the three.
type StatusPageResourceResponse struct {
	UID string `json:"uid"`
	// CheckUID is set when the resource targets an individual check.
	CheckUID *string `json:"checkUid,omitempty"`
	// CheckGroupUID is set when the resource targets a check group, rendered as
	// one aggregated component. It is an opaque UUID and reveals no topology,
	// so it is carried on the public payload too — unlike the group's members,
	// which are never exposed.
	CheckGroupUID *string `json:"checkGroupUid,omitempty"`
	// Selector is the membership rule of an AGGREGATE resource (spec
	// 2026-12-06-02). Admin only: it spells out the organization's label
	// taxonomy, so no public payload carries it.
	Selector *models.ResourceSelector `json:"selector,omitempty"`
	// MemberCount, SelectorMatchTotal, SelectorTruncated and
	// SelectorMissingCheckUIDs are the admin-only diagnostics of an aggregate:
	// how many members it holds, how many checks match before the 200 cap,
	// whether the cap bit, and which hand-picked checks no longer exist.
	MemberCount              *int     `json:"memberCount,omitempty"`
	SelectorMatchTotal       int      `json:"selectorMatchTotal,omitempty"`
	SelectorTruncated        bool     `json:"selectorTruncated,omitempty"`
	SelectorMissingCheckUIDs []string `json:"selectorMissingCheckUids,omitempty"`
	PublicName               *string  `json:"publicName,omitempty"`
	Explanation              *string  `json:"explanation,omitempty"`
	// AutoPublish is the per-resource auto-publication override (spec
	// 2026-08-19-08). Three-state: absent/null means "inherit the page", which
	// is NOT the same as an explicit false.
	AutoPublish *bool `json:"autoPublish,omitempty"`
	// ManagedBySelector marks a row materialized and owned by the section's
	// selector (spec 2026-08-29-11). The dashboard renders those with an "auto"
	// badge and without a delete control — the selector decides, not the
	// operator. Absent (false) means a normal manual row.
	ManagedBySelector bool               `json:"managedBySelector,omitempty"`
	Position          int                `json:"position"`
	Check             *ResourceCheckInfo `json:"check,omitempty"`
	// Impact is the level an open status page incident declares on the
	// resource (spec 2026-12-03-03). While it is set it replaces the live
	// status on the public page and in the rollup; check.status stays the live
	// value. Absent when no open incident declares one.
	Impact       *models.ComponentImpact   `json:"impact,omitempty"`
	Availability *ResourceAvailabilityData `json:"availability,omitempty"`
	CreatedAt    *time.Time                `json:"createdAt,omitempty"`
	// aggregate marks an aggregate resource on every payload, public ones
	// included, without putting anything on the wire.
	aggregate bool
	// aggregateMembers are the aggregate's enabled, non-deleted members, read
	// from the members table. Never on the wire.
	aggregateMembers []string
}

// ResourceCheckInfo contains live data for a resource. For a group resource it
// carries the GROUP's name and its rolled-up status; Type is deliberately left
// empty (a "group" type string would itself hint that the component aggregates
// several probes), and no member name, type or count ever appears here.
type ResourceCheckInfo struct {
	Name *string `json:"name,omitempty"`
	// Type is the check type ("http", "tcp", …) for a check resource, and empty
	// for a group resource — strict topology hiding (spec 2026-08-01-03).
	Type   string `json:"type"`
	Status string `json:"status"`
	// InMaintenance is true when the check — or, for a group resource, the group
	// or any of its members — is inside an active maintenance window at request
	// time, so the public page can show a "Scheduled Maintenance" badge instead
	// of a raw up/down state.
	InMaintenance bool `json:"inMaintenance"`
	// StatusChangedAt is when the check entered its CURRENT status, so a
	// reader can tell how long this has been going on. Without it a wallboard
	// naming a failing component can say what broke but not whether it broke a
	// minute ago or last night.
	//
	// CHECK RESOURCES ONLY. A group's status is rolled up from a status→count
	// map that carries no timestamps, so filling this for a group would mean an
	// extra per-group query on a public, polled endpoint. Absent rather than
	// guessed: the board simply omits the duration it does not know.
	StatusChangedAt *time.Time `json:"statusChangedAt,omitempty"`
	// LastResultAt is when the component was last actually measured — set only
	// when Status is "stale", so the page can say "No data, last checked 13:41"
	// instead of a bare gray dot (spec 2026-09-25-02). Absent otherwise, and
	// absent for a group resource (same no-extra-query rule as
	// StatusChangedAt). Nil on a stale check that never produced a result.
	LastResultAt *time.Time `json:"lastResultAt,omitempty"`
	// Disabled is true for a CHECK resource whose check is turned off: Status is
	// then the last one it had, not a live one. It keeps the check out of the
	// rollups and their counts, and lets the page gray the component out instead
	// of showing a live outage (issue #1729). Absent otherwise, and always
	// absent for a group resource, whose disabled members are ignored.
	Disabled bool `json:"disabled,omitempty"`
}

// ResourceAvailabilityData contains availability and performance data for public display.
type ResourceAvailabilityData struct {
	OverallAvailabilityPct *float64 `json:"overallAvailabilityPct,omitempty"`
	// DailyAvailability holds the per-bucket availability points. The JSON key is
	// kept for back-compat even when BucketUnit is "hour" (hourly buckets); read
	// BucketUnit/Period to label the axis correctly.
	DailyAvailability []AvailabilityPoint `json:"dailyAvailability,omitempty"`
	// ResponseTimeSeries holds one series per region the check has reported
	// results from (spec 2026-08-14-04). Replaces the old flat
	// `responseTimeData: []ResponseTimePoint` field, which interleaved every
	// region's points into one meaningless saw-tooth series — status0 (the
	// SPA and the embed widget) was the only consumer of that field and this
	// substructure was never documented in openapi.yaml, so it is dropped
	// rather than kept alongside.
	ResponseTimeSeries []ResponseTimeSeries `json:"responseTimeSeries,omitempty"`
	// Period is the active history period ("24h"|"7d"|"30d"|"90d").
	Period string `json:"period,omitempty"`
	// BucketUnit is the granularity of each point: "day" or "hour".
	BucketUnit string `json:"bucketUnit,omitempty"`
}

// AvailabilityPoint represents availability data for a single bucket (a day in
// daily mode, an hour in 24h mode). Date is the UTC calendar date (kept for
// back-compat); Time is the bucket start as RFC3339 and is the authoritative
// anchor for hourly buckets.
type AvailabilityPoint struct {
	Date            string  `json:"date"`
	Time            string  `json:"time,omitempty"`
	AvailabilityPct float64 `json:"availabilityPct"`
	Status          string  `json:"status"`
	// CoveragePct is how much of the bucket was actually measured: probes
	// received ÷ probes expected (Σ bucket / period × max(1, regions) over the
	// resource's checks, clamped to their lifetime and to now) × 100, capped at
	// 100 (spec 2026-09-25-02). The day-bar tooltip says "measured 67% of the
	// day" from it. Omitted when nothing was expected (before the check
	// existed, or a future bucket).
	CoveragePct *float64 `json:"coveragePct,omitempty"`
}

// ResponseTimePoint represents response time data for a single time period (hourly granularity).
type ResponseTimePoint struct {
	Time        string   `json:"time"`
	DurationP95 *float32 `json:"durationP95,omitempty"`
	// Status indicates the check's outcome at this point: "up", "down",
	// "timeout", "error", or "" when not applicable.
	Status string `json:"status,omitempty"`
	// AvailabilityPct is the probe-ratio availability of the slice this point
	// covers: 100 or 0 for a single raw probe, the rollup's
	// successful/total × 100 for an aggregated one. Null when the row carries
	// no countable probe (a lifecycle marker, an abandoned attempt) — no data
	// is not 100%.
	//
	// It exists so the strip under the public response-time chart can be
	// colored by AVAILABILITY while staying aligned to the chart's own slots:
	// the point IS the slot, so there is nothing left to align (spec
	// 2026-08-26-10 phase 2).
	AvailabilityPct *float64 `json:"availabilityPct,omitempty"`
	// TotalChecks / SuccessfulChecks are the counts behind AvailabilityPct,
	// carried so the front end can render "59 / 60 probes up" without doing any
	// availability math of its own.
	TotalChecks      int `json:"totalChecks,omitempty"`
	SuccessfulChecks int `json:"successfulChecks,omitempty"`
	// MaintenanceChecks / MaintenanceFailures are the probes of this slot that
	// ran during an active maintenance window, and how many of them failed.
	// They are set only on a page that excludes maintenance (spec
	// 2026-12-08-06), where TotalChecks / SuccessfulChecks no longer include
	// them: the client needs them to classify a merged multi-region slot.
	MaintenanceChecks   int `json:"maintenanceChecks,omitempty"`
	MaintenanceFailures int `json:"maintenanceFailures,omitempty"`
	// AvailabilityStatus is the shared up/degraded/down/noData/maintenance vocabulary
	// (uptimebar.Classify) applied to AvailabilityPct with the PAGE's effective
	// thresholds — the same classifier and the same thresholds as the
	// availability bar above the chart, so the two can never disagree about the
	// same numbers. Distinct from Status, which is the probe's own outcome.
	AvailabilityStatus string `json:"availabilityStatus,omitempty"`
}

// ResponseTimeSeries is one region's response-time points for a resource.
// Region is nil for results with no recorded region (NULL — legacy rows from
// before regions were tracked, or a check with a single implicit region).
type ResponseTimeSeries struct {
	Region *string `json:"region,omitempty"`
	// RegionName / RegionEmoji are the region's display label, resolved
	// server-side for cloud and private regions. Omitted when the key has no
	// definition (deleted region, legacy row) or an empty name.
	RegionName  *string             `json:"regionName,omitempty"`
	RegionEmoji *string             `json:"regionEmoji,omitempty"`
	Points      []ResponseTimePoint `json:"points"`
}

// --- Request types ---

// AvailabilitySettingsInput is the wire shape for a page's availability
// threshold section on write, decoded with unknown keys rejected
// (DisallowUnknownFields, applied by the handler — see parseSettingsField).
type AvailabilitySettingsInput struct {
	ThresholdUp        *float64 `json:"thresholdUp,omitempty"`
	ThresholdDegraded  *float64 `json:"thresholdDegraded,omitempty"`
	ExcludeMaintenance *bool    `json:"excludeMaintenance,omitempty"`
}

// SettingsInput mirrors status_pages.settings on write. Availability is nil
// when the "availability" key is either absent or an explicit JSON null;
// AvailabilitySet (populated by the handler via raw-body presence detection,
// not by the JSON decode itself) distinguishes "absent" (leave untouched)
// from "present" (object ⇒ replace the section wholly, null ⇒ reset it to
// defaults) per the PATCH no-deep-merge semantics (spec 2026-08-03-01).
type SettingsInput struct {
	Availability    *AvailabilitySettingsInput `json:"availability,omitempty"`
	AvailabilitySet bool                       `json:"-"`
	// Theme mirrors the "theme" section (spec 2026-11-29-01); ThemeSet has the
	// same present/absent/null meaning as AvailabilitySet.
	Theme    *models.ThemeSettings `json:"theme,omitempty"`
	ThemeSet bool                  `json:"-"`
	// Subscriptions mirrors the "subscriptions" section (spec 2026-12-05-01);
	// SubscriptionsSet has the same present/absent/null meaning.
	Subscriptions    *models.SubscriptionsSettings `json:"subscriptions,omitempty"`
	SubscriptionsSet bool                          `json:"-"`
	// RecentUpdates and PastIncidents mirror those sections (issue #1593),
	// with the same present/absent/null meaning.
	RecentUpdates    *models.RecentUpdatesSettings `json:"recentUpdates,omitempty"`
	RecentUpdatesSet bool                          `json:"-"`
	PastIncidents    *models.PastIncidentsSettings `json:"pastIncidents,omitempty"`
	PastIncidentsSet bool                          `json:"-"`
}

// CreateStatusPageRequest represents a request to create a status page.
type CreateStatusPageRequest struct {
	// ManagedBy is set by `sp apply` only (never decoded from a body).
	ManagedBy        *string `json:"-"`
	Name             string  `json:"name"`
	Slug             string  `json:"slug"`
	Description      *string `json:"description,omitempty"`
	Visibility       *string `json:"visibility,omitempty"`
	IsDefault        *bool   `json:"isDefault,omitempty"`
	ShowAvailability *bool   `json:"showAvailability,omitempty"`
	ShowResponseTime *bool   `json:"showResponseTime,omitempty"`
	HistoryDays      *int    `json:"historyDays,omitempty"`
	HistoryPeriod    *string `json:"historyPeriod,omitempty"`
	Language         *string `json:"language,omitempty"`
	// AutoPublish / AutoPublishDelaySeconds / AutoResolve configure the
	// incident auto-publication pipeline (spec 2026-08-19-08). Omitting
	// autoPublish on a NEW page leaves it at the create-path default, which is
	// ON — existing pages stay off, new ones opt in.
	AutoPublish             *bool   `json:"autoPublish,omitempty"`
	AutoPublishDelaySeconds *int    `json:"autoPublishDelaySeconds,omitempty"`
	AutoResolve             *string `json:"autoResolve,omitempty"`
	// PublishDegraded opts this page in to publishing degraded incidents
	// (spec 2026-09-22-03). nil leaves it untouched; it defaults to false.
	PublishDegraded *bool `json:"publishDegraded,omitempty"`
	// MaintenanceUpcomingDays / MaintenancePastDays set the horizons of the
	// public maintenance blocks (0..90, 0 hides the block; default 7).
	MaintenanceUpcomingDays *int `json:"maintenanceUpcomingDays,omitempty"`
	// RefreshIntervalSeconds: one of 0 (off), 15, 30, 60, 300.
	RefreshIntervalSeconds *int `json:"refreshIntervalSeconds,omitempty"`
	MaintenancePastDays    *int `json:"maintenancePastDays,omitempty"`
	// HideBranding opts the new page out of the "powered by SolidPing" footer.
	// It only takes effect while the org holds the `whiteLabel` entitlement —
	// the flag is stored either way, so an upgrade does not need the operator
	// to come back and re-tick it.
	HideBranding *bool `json:"hideBranding,omitempty"`
	// Password sets the unlock password for a `visibility: password` page.
	// WRITE-ONLY: it is hashed on the way in (internal/utils/passwords —
	// argon2id by default) and never appears on
	// any response.
	Password *string `json:"password,omitempty"`
	// CustomCSS optionally sets the page's custom stylesheet at create time.
	// Max 64 KB, no @import (see validateCustomCSS).
	CustomCSS *string `json:"customCss,omitempty"`
	// CustomDomain optionally sets a custom domain on the new page (a non-empty
	// value generates a token; empty/nil means no domain). Verification still
	// happens afterward via the verify endpoint.
	CustomDomain *string `json:"customDomain,omitempty"`
	// Settings optionally sets the page's settings (e.g. availability
	// thresholds) at create time. Populated by the handler from a strict,
	// unknown-key-rejecting decode — NOT by the default request decode (hence
	// json:"-").
	Settings *SettingsInput `json:"-"`
	// CheckUIDs optionally seeds the page's default "Services" section with
	// one resource per check, in request order (spec 2026-08-28-16). Every
	// entry must resolve to a check in this org, or the WHOLE request is
	// rejected — nothing is written, including the page itself.
	CheckUIDs []string `json:"checkUids,omitempty"`
}

// UpdateStatusPageRequest represents a request to update a status page.
type UpdateStatusPageRequest struct {
	// ManagedBy is set by `sp apply` only (never decoded from a body).
	ManagedBy        *string `json:"-"`
	Name             *string `json:"name,omitempty"`
	Slug             *string `json:"slug,omitempty"`
	Description      *string `json:"description,omitempty"`
	Visibility       *string `json:"visibility,omitempty"`
	IsDefault        *bool   `json:"isDefault,omitempty"`
	Enabled          *bool   `json:"enabled,omitempty"`
	ShowAvailability *bool   `json:"showAvailability,omitempty"`
	ShowResponseTime *bool   `json:"showResponseTime,omitempty"`
	HistoryDays      *int    `json:"historyDays,omitempty"`
	HistoryPeriod    *string `json:"historyPeriod,omitempty"`
	// Language sets the page's default language: null or "" clears it (the
	// public page then follows the visitor's browser), an omitted key leaves it
	// untouched. See LanguageSet.
	Language *string `json:"language,omitempty"`
	// LanguageSet is populated by the handler from the raw body, NOT from
	// JSON. It distinguishes "language omitted" from an explicit null.
	// Internal callers leave it false and set Language directly.
	LanguageSet bool `json:"-"`
	// AutoPublish / AutoPublishDelaySeconds / AutoResolve configure the
	// incident auto-publication pipeline (spec 2026-08-19-08).
	AutoPublish             *bool   `json:"autoPublish,omitempty"`
	AutoPublishDelaySeconds *int    `json:"autoPublishDelaySeconds,omitempty"`
	AutoResolve             *string `json:"autoResolve,omitempty"`
	// PublishDegraded opts this page in to publishing degraded incidents
	// (spec 2026-09-22-03). nil leaves it untouched; it defaults to false.
	PublishDegraded *bool `json:"publishDegraded,omitempty"`
	// MaintenanceUpcomingDays / MaintenancePastDays set the horizons of the
	// public maintenance blocks (0..90, 0 hides the block; default 7).
	MaintenanceUpcomingDays *int `json:"maintenanceUpcomingDays,omitempty"`
	// RefreshIntervalSeconds: one of 0 (off), 15, 30, 60, 300.
	RefreshIntervalSeconds *int `json:"refreshIntervalSeconds,omitempty"`
	MaintenancePastDays    *int `json:"maintenancePastDays,omitempty"`
	// HideBranding flips the page's white-label opt-in. nil leaves it.
	HideBranding *bool `json:"hideBranding,omitempty"`
	// Password sets, replaces or clears the unlock password: a non-empty
	// string re-hashes it (which also invalidates every outstanding unlock
	// cookie, since the cookie's HMAC key is derived from the hash), an empty
	// string clears it, and an omitted field leaves it untouched.
	// WRITE-ONLY — never echoed back.
	Password *string `json:"password,omitempty"`
	// CustomCSS sets, replaces or clears the page's custom stylesheet: an empty
	// string clears the column, an omitted field leaves it untouched. Max
	// 64 KB, no @import (see validateCustomCSS).
	CustomCSS *string `json:"customCss,omitempty"`
	// CustomDomain sets/changes/clears the page's custom domain. A non-empty
	// value sets it (generating a fresh token); null or "" clears it. Whether
	// the key was present at all is carried in CustomDomainSet (presence
	// detection) so an omitted field leaves the domain untouched.
	CustomDomain *string `json:"customDomain,omitempty"`
	// CustomDomainSet is populated by the handler from the raw body, NOT from
	// JSON — it distinguishes "customDomain omitted" from an explicit null/"".
	CustomDomainSet bool `json:"-"`
	// Settings updates the page's settings (e.g. availability thresholds).
	// Populated by the handler from a strict, unknown-key-rejecting decode of
	// the raw body — NOT by the default request decode (hence json:"-").
	// SettingsPresent distinguishes "settings key absent" (leave untouched)
	// from "present" (Settings nil ⇒ explicit top-level null; non-nil ⇒
	// object, see SettingsInput.AvailabilitySet for section-level presence).
	Settings        *SettingsInput `json:"-"`
	SettingsPresent bool           `json:"-"`
}

// CreateSectionRequest represents a request to create a section.
type CreateSectionRequest struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Position *int   `json:"position,omitempty"`
	// Settings are the display settings (spec 2026-12-03-04); absent = defaults.
	Settings *SectionSettingsRequest `json:"settings,omitempty"`
	// Selector optionally makes the section dynamic (spec 2026-08-29-11):
	// {"all":true} or {"labels":{k:v,...}}. Omitted — the default, and what the
	// seeded "Services" section keeps — means hand-curated. Raw so the decode
	// can be STRICT: a mistyped key must be a 400, not a selector that silently
	// matches nothing forever.
	Selector json.RawMessage `json:"selector,omitempty"`
}

// UpdateSectionRequest represents a request to update a section.
type UpdateSectionRequest struct {
	Name     *string `json:"name,omitempty"`
	Slug     *string `json:"slug,omitempty"`
	Position *int    `json:"position,omitempty"`
	// Settings absent leaves the settings unchanged; so does a key left out of it.
	Settings *SectionSettingsRequest `json:"settings,omitempty"`
	// Selector is three-state, which json.RawMessage gives for free: nil means
	// the key was absent (leave the rule alone), the literal `null` means clear
	// it (back to hand-curated), and an object replaces it.
	Selector json.RawMessage `json:"selector,omitempty"`
}

// CreateResourceRequest represents a request to add a check, a check group or
// an aggregate to a section. Exactly one of CheckUID / CheckGroupUID /
// Selector must be set (specs 2026-08-01-03, 2026-12-06-02).
type CreateResourceRequest struct {
	// CheckUID is a check UID or slug. Mutually exclusive with CheckGroupUID.
	CheckUID string `json:"checkUid"`
	// CheckGroupUID is a check group UID or slug. Mutually exclusive with
	// CheckUID. A group resource renders as one aggregated public component.
	CheckGroupUID string `json:"checkGroupUid"`
	// Selector makes the resource an aggregate: {"labels":{...}} or
	// {"checkUids":[...]} (UIDs or slugs). Decoded strictly. An aggregate
	// needs a PublicName.
	// A pointer keeps the request small; absent and null both decode to nil.
	Selector    *json.RawMessage `json:"selector,omitempty"`
	PublicName  *string          `json:"publicName,omitempty"`
	Explanation *string          `json:"explanation,omitempty"`
	// AutoPublish overrides the page's auto-publish setting for this resource.
	// Omitted = inherit.
	AutoPublish *bool `json:"autoPublish,omitempty"`
	Position    *int  `json:"position,omitempty"`
}

// UpdateResourceRequest represents a request to update a resource. Supplying
// CheckUID, CheckGroupUID or Selector switches the resource's target kind (or
// replaces an aggregate's rule); supplying more than one is a validation
// error, supplying none leaves the target untouched.
type UpdateResourceRequest struct {
	CheckUID      *string `json:"checkUid,omitempty"`
	CheckGroupUID *string `json:"checkGroupUid,omitempty"`
	// Selector, when an object, makes the resource an aggregate or replaces
	// its rule. Absent or null leaves the target alone.
	// A pointer keeps the request small; absent and null both decode to nil.
	Selector    *json.RawMessage `json:"selector,omitempty"`
	PublicName  *string          `json:"publicName,omitempty"`
	Explanation *string          `json:"explanation,omitempty"`
	// AutoPublish sets or clears the per-resource override. AutoPublishSet is
	// populated by the handler from the raw body so an omitted key ("leave
	// alone") stays distinguishable from an explicit null ("reset to inherit").
	AutoPublish    *bool `json:"autoPublish,omitempty"`
	AutoPublishSet bool  `json:"-"`
	Position       *int  `json:"position,omitempty"`
}

// --- Options ---

// GetStatusPageOptions contains optional parameters for getting a status page.
type GetStatusPageOptions struct {
	IncludeSections bool
}

// --- StatusPage CRUD ---

// ListStatusPages retrieves all status pages for an organization.
func (s *Service) ListStatusPages(ctx context.Context, orgSlug string) ([]StatusPageResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	pages, err := s.db.ListStatusPages(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	// One entitlement resolve for the whole list, not one per page: the flag is
	// org-wide, and a list of 50 pages must not become 50 lookups.
	allowed := s.whiteLabelAllowed(ctx, org.UID)

	responses := make([]StatusPageResponse, len(pages))
	for i, page := range pages {
		responses[i] = convertPageToResponse(page)
		s.enrichCustomDomain(&responses[i], page)
		s.enrichAdminBranding(&responses[i], allowed)
	}

	return responses, nil
}

// applyCreateFields sets optional fields from the create request onto the page model.
// applyCreatePublicationFields copies the incident-publication settings — the
// auto-publish trio (spec 2026-08-19-08) plus the degraded opt-in (spec
// 2026-09-22-03) — off a create request. Split from applyCreateFields so neither
// grows past the complexity cap as the publication policy gains flags.
func applyCreatePublicationFields(page *models.StatusPage, req *CreateStatusPageRequest) {
	if req.AutoPublish != nil {
		page.AutoPublish = *req.AutoPublish
	}

	if req.AutoPublishDelaySeconds != nil {
		page.AutoPublishDelaySeconds = *req.AutoPublishDelaySeconds
	}

	if req.AutoResolve != nil {
		page.AutoResolve = *req.AutoResolve
	}

	if req.PublishDegraded != nil {
		page.PublishDegraded = *req.PublishDegraded
	}

	if req.RefreshIntervalSeconds != nil {
		page.RefreshIntervalSeconds = *req.RefreshIntervalSeconds
	}

	if req.MaintenanceUpcomingDays != nil {
		page.MaintenanceUpcomingDays = *req.MaintenanceUpcomingDays
	}

	if req.MaintenancePastDays != nil {
		page.MaintenancePastDays = *req.MaintenancePastDays
	}
}

// updatedLanguage resolves the three states of `language` on update into
// models.StatusPageUpdate.Language: a value is passed on, an explicit null
// (present key, nil value) becomes "" (clear), an omitted key stays nil.
func updatedLanguage(req *UpdateStatusPageRequest) *string {
	if req.Language == nil && req.LanguageSet {
		empty := ""

		return &empty
	}

	return req.Language
}

func applyCreateFields(page *models.StatusPage, req *CreateStatusPageRequest) {
	page.ManagedBy = req.ManagedBy

	if req.Description != nil {
		page.Description = req.Description
	}

	if req.Visibility != nil {
		page.Visibility = *req.Visibility
	}

	if req.ShowAvailability != nil {
		page.ShowAvailability = *req.ShowAvailability
	}

	if req.ShowResponseTime != nil {
		page.ShowResponseTime = *req.ShowResponseTime
	}

	// History window: the period enum is the source of truth. Accept the legacy
	// historyDays too (mapped to the enum) for one release. When the enum is set,
	// keep history_days roughly in sync for back-compat (24h → 1).
	if req.HistoryPeriod != nil {
		page.HistoryPeriod = *req.HistoryPeriod
		page.HistoryDays = daysForPeriod(models.StatusPagePeriod(*req.HistoryPeriod))
	} else if req.HistoryDays != nil {
		page.HistoryDays = *req.HistoryDays
		page.HistoryPeriod = string(models.PeriodFromDays(*req.HistoryDays))
	}

	// An empty language is "no language": leave the column NULL, never ''.
	if req.Language != nil && *req.Language != "" {
		page.Language = req.Language
	}

	if req.HideBranding != nil {
		// The white-label opt-in lives in settings -> branding, alongside the
		// two brand-asset UIDs (spec 2026-08-22-03). A brand-new page has no
		// branding section yet, so it is created here rather than merged.
		page.Settings.Branding = &models.BrandingSettings{HideBranding: *req.HideBranding}
	}

	applyCreatePublicationFields(page, req)

	// An empty stylesheet is "no stylesheet": leave the column NULL rather than
	// storing '', matching the update path's clear semantics.
	if req.CustomCSS != nil && *req.CustomCSS != "" {
		page.CustomCSS = req.CustomCSS
	}

	applyCreateSettings(page, req)
}

// applyCreateSettings copies the create request's settings sections onto the
// new page. No PATCH merge semantics at create time (nothing to merge
// against): a given section object sets it directly; an explicit null or an
// omitted key both leave it at the zero value (defaults).
func applyCreateSettings(page *models.StatusPage, req *CreateStatusPageRequest) {
	if avail := createRequestAvailability(req); avail != nil {
		page.Settings.Availability = avail
	}

	if req.Settings == nil {
		return
	}

	if req.Settings.Theme != nil {
		page.Settings.Theme = req.Settings.Theme
	}

	if req.Settings.Subscriptions != nil {
		page.Settings.Subscriptions = req.Settings.Subscriptions
	}

	if req.Settings.RecentUpdates != nil {
		page.Settings.RecentUpdates = req.Settings.RecentUpdates
	}

	if req.Settings.PastIncidents != nil {
		page.Settings.PastIncidents = req.Settings.PastIncidents
	}
}

// createRequestAvailability copies the create request's availability section
// (if a non-null object was given) into a fresh models.AvailabilitySettings,
// or nil when absent/explicit-null (both mean "use the defaults" at create
// time, since there's no prior value to preserve).
func createRequestAvailability(req *CreateStatusPageRequest) *models.AvailabilitySettings {
	if req.Settings == nil || req.Settings.Availability == nil {
		return nil
	}

	return &models.AvailabilitySettings{
		ThresholdUp:        req.Settings.Availability.ThresholdUp,
		ThresholdDegraded:  req.Settings.Availability.ThresholdDegraded,
		ExcludeMaintenance: req.Settings.Availability.ExcludeMaintenance,
	}
}

// daysForPeriod returns a back-compat history_days count for a period enum.
// 24h has no day equivalent, so it maps to 1 (the smallest sane value) purely
// to keep the deprecated column populated; bucketing always uses the enum.
func daysForPeriod(period models.StatusPagePeriod) int {
	switch period {
	case models.StatusPagePeriod24h:
		return 1
	case models.StatusPagePeriod7d:
		return 7
	case models.StatusPagePeriod30d:
		return 30
	case models.StatusPagePeriod90d:
		return 90
	default:
		return 90
	}
}

// validateCreateStatusPage runs every pre-write validation for a create
// request and returns the password hash to store (nil = none). Bundled into
// one function so CreateStatusPage itself stays under the
// cyclomatic-complexity budget, mirroring validateStatusPageUpdate.
func validateCreateStatusPage(req *CreateStatusPageRequest) (*string, error) {
	if err := validateHistoryPeriod(req.HistoryPeriod); err != nil {
		return nil, err
	}

	if err := validateHistoryDays(req.HistoryPeriod, req.HistoryDays); err != nil {
		return nil, err
	}

	if err := validateAutoPublishSettings(req.AutoResolve, req.AutoPublishDelaySeconds); err != nil {
		return nil, err
	}

	if err := cmp.Or(
		validateMaintenanceDays(req.MaintenanceUpcomingDays, req.MaintenancePastDays),
		validateRefreshInterval(req.RefreshIntervalSeconds),
	); err != nil {
		return nil, err
	}

	if err := validateCustomCSS(req.CustomCSS); err != nil {
		return nil, err
	}

	if err := validateVisibility(req.Visibility); err != nil {
		return nil, err
	}

	if err := validateAvailabilitySettings(createRequestAvailability(req)); err != nil {
		return nil, err
	}

	if req.Settings != nil {
		if err := validateThemeSettings(req.Settings.Theme); err != nil {
			return nil, err
		}
	}

	// nil `current` — there is no page yet, so "password visibility needs a
	// password" has no prior hash to fall back on.
	return resolvePasswordChange(nil, req.Visibility, req.Password)
}

// resolveCreateCheckUIDs resolves every entry of a create-status-page
// request's checkUids to a canonical check UID within the org, preserving
// request order. It is called BEFORE any write so a bad entry rejects the
// whole request with nothing persisted — see CreateStatusPage.
func (s *Service) resolveCreateCheckUIDs(
	ctx context.Context, orgUID string, requested []string,
) ([]string, error) {
	if len(requested) == 0 {
		return nil, nil
	}

	resolved := make([]string, len(requested))

	for i, uid := range requested {
		check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, uid)
		if err != nil || check == nil || db.IsTemplateCheck(ctx, s.db, check.UID) {
			return nil, fmt.Errorf("%w: %s", ErrCheckUIDInvalid, uid)
		}

		resolved[i] = check.UID
	}

	return resolved, nil
}

// CreateStatusPage creates a new status page.
func (s *Service) CreateStatusPage(
	ctx context.Context, orgSlug string, req *CreateStatusPageRequest,
) (StatusPageResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return StatusPageResponse{}, ErrOrganizationNotFound
	}

	passwordHash, errValidate := validateCreateStatusPage(req)
	if errValidate != nil {
		return StatusPageResponse{}, errValidate
	}

	taken := func(ctx context.Context, slug string) (bool, error) {
		existing, errGet := s.db.GetStatusPageBySlug(ctx, org.UID, slug)
		if errGet != nil && !errors.Is(errGet, sql.ErrNoRows) {
			return false, errGet
		}

		return existing != nil, nil
	}

	slug, err := s.resolveCreateSlug(ctx, req.Slug, req.Name, slugFallbackPage, taken)
	if err != nil {
		return StatusPageResponse{}, err
	}

	// Resolve every requested check BEFORE writing anything: an unknown or
	// foreign-org UID must reject the whole request with nothing persisted,
	// not even the page (spec 2026-08-28-16).
	checkUIDs, err := s.resolveCreateCheckUIDs(ctx, org.UID, req.CheckUIDs)
	if err != nil {
		return StatusPageResponse{}, err
	}

	page := models.NewStatusPage(org.UID, req.Name, slug)
	applyCreateFields(page, req)
	page.PasswordHash = passwordHash

	// Check if this should be default (first page or explicitly set)
	existingPages, _ := s.db.ListStatusPages(ctx, org.UID)
	if len(existingPages) == 0 {
		page.IsDefault = true
	} else if req.IsDefault != nil && *req.IsDefault {
		if errClear := s.clearDefaultStatusPage(ctx, org.UID); errClear != nil {
			return StatusPageResponse{}, errClear
		}
		page.IsDefault = true
	}

	// Every new page gets a default "Services" section (spec 2026-08-28-16)
	// — nobody wants zero sections, and it stays renamable/deletable like any
	// other. Page + section + any initial resources land in ONE transaction:
	// no half-created page if a resource insert fails.
	section := models.NewStatusPageSection(page.UID, defaultSectionName, defaultSectionSlug, 0)

	resources := make([]*models.StatusPageResource, len(checkUIDs))
	for i, checkUID := range checkUIDs {
		resources[i] = models.NewStatusPageResource(section.UID, checkUID, i)
	}

	if errCreate := s.createStatusPageRow(ctx, WritePathCreateStatusPage, page, section, resources); errCreate != nil {
		return StatusPageResponse{}, errCreate
	}

	// Product analytics (spec 2026-08-02-08). Captured at the SERVICE layer,
	// not in the REST handler: the MCP create-status-page tool
	// (internal/mcp/tools_statuspages.go) calls this method directly, so a
	// handler-level capture would silently miss every MCP-created page. Same
	// reasoning as the update path's capturePublishTransition.
	s.capturePublishTransition(ctx, org.UID, nil, page)

	audit.Record(ctx, s.db, org.UID, models.EventTypeStatusPageCreated,
		auditTarget(page), models.JSONMap{
			fieldSlug:       page.Slug,
			fieldVisibility: page.Visibility,
			"enabled":       page.Enabled,
		})

	page, err = s.applyCreateCustomDomain(ctx, org.UID, page, req)
	if err != nil {
		return StatusPageResponse{}, err
	}

	response := convertPageToResponse(page)
	s.enrichCustomDomain(&response, page)
	s.enrichAdminBranding(&response, s.whiteLabelAllowed(ctx, org.UID))

	return response, nil
}

// applyCreateCustomDomain binds a custom domain supplied at create time. It runs
// as a second step because it needs the persisted UID for the conflict check
// and token write, and reloads the page so the response reflects it.
func (s *Service) applyCreateCustomDomain(
	ctx context.Context, orgUID string, page *models.StatusPage, req *CreateStatusPageRequest,
) (*models.StatusPage, error) {
	if req.CustomDomain == nil || strings.TrimSpace(*req.CustomDomain) == "" {
		return page, nil
	}

	if err := s.setCustomDomain(ctx, orgUID, page, strings.TrimSpace(*req.CustomDomain)); err != nil {
		return nil, err
	}

	return s.db.GetStatusPage(ctx, orgUID, page.UID)
}

// GetStatusPage retrieves a single status page by UID or slug.
func (s *Service) GetStatusPage(
	ctx context.Context, orgSlug, identifier string, opts GetStatusPageOptions,
) (StatusPageResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return StatusPageResponse{}, ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || page == nil {
		return StatusPageResponse{}, ErrStatusPageNotFound
	}

	response := convertPageToResponse(page)
	s.enrichCustomDomain(&response, page)
	s.enrichAdminBranding(&response, s.whiteLabelAllowed(ctx, org.UID))

	if opts.IncludeSections {
		// The dashboard's own page view is a fine backstop moment: it is not a
		// hot path, and an operator opening the page is exactly when a stale
		// section would be noticed.
		s.maybeReconcileOnView(ctx, org.UID, page.UID)

		sections, states, err := s.loadSectionsWithResources(ctx, page.UID, true)
		if err != nil {
			return StatusPageResponse{}, err
		}

		// Enrich resources with live check / group data. This admin path does
		// not surface OverallStatus/StatusCounts — those are populated only on
		// the public view paths (ViewStatusPage / ViewDefaultStatusPage).
		s.enrichResourceInfo(ctx, org.UID, sections, s.declaredImpacts(ctx, org.UID, page.UID), false)
		clearSectionRollups(sections)

		// The same admin-only selector diagnostics the section list carries
		// (match total, truncation, claimed-elsewhere, deleted-group) must be
		// present here too: the editor's page view reads THIS payload, and a
		// missing-group rule that renders nothing must warn (spec
		// 2026-09-20-02), not look like a neutral empty section.
		for i := range sections {
			s.enrichSelectorCounts(ctx, org.UID, &sections[i], states[i].section, states)
			s.enrichAggregateAdmin(ctx, org.UID, sections[i].Resources)
		}

		response.Sections = sections
	}

	return response, nil
}

// validateStatusPageUpdate runs every pre-write validation for an update
// request (slug conflict, history period enum, custom CSS, settings PATCH
// semantics + effective-threshold check) and returns the resolved settings
// value to persist (nil = leave the column untouched). Bundled into one
// function so UpdateStatusPage itself stays under the cyclomatic-complexity
// budget.
func (s *Service) validateStatusPageUpdate(
	ctx context.Context, orgUID string, page *models.StatusPage, req *UpdateStatusPageRequest,
) (*models.StatusPageSettings, error) {
	if err := s.validatePageSlugChange(ctx, orgUID, page.Slug, req.Slug); err != nil {
		return nil, err
	}

	if err := validateHistoryPeriod(req.HistoryPeriod); err != nil {
		return nil, err
	}

	if err := validateHistoryDays(req.HistoryPeriod, req.HistoryDays); err != nil {
		return nil, err
	}

	if err := validateAutoPublishSettings(req.AutoResolve, req.AutoPublishDelaySeconds); err != nil {
		return nil, err
	}

	if err := cmp.Or(
		validateMaintenanceDays(req.MaintenanceUpcomingDays, req.MaintenancePastDays),
		validateRefreshInterval(req.RefreshIntervalSeconds),
	); err != nil {
		return nil, err
	}

	if err := validateCustomCSS(req.CustomCSS); err != nil {
		return nil, err
	}

	if err := validateVisibility(req.Visibility); err != nil {
		return nil, err
	}

	return resolveSettingsUpdate(page.Settings, req)
}

// UpdateStatusPage updates an existing status page.
func (s *Service) UpdateStatusPage(
	ctx context.Context, orgSlug, identifier string, req *UpdateStatusPageRequest,
) (StatusPageResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return StatusPageResponse{}, ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || page == nil {
		return StatusPageResponse{}, ErrStatusPageNotFound
	}

	newSettings, errVal := s.validateStatusPageUpdate(ctx, org.UID, page, req)
	if errVal != nil {
		return StatusPageResponse{}, errVal
	}

	passwordHash, errPwd := resolvePasswordChange(page, req.Visibility, req.Password)
	if errPwd != nil {
		return StatusPageResponse{}, errPwd
	}

	// Handle default toggle
	if req.IsDefault != nil && *req.IsDefault && !page.IsDefault {
		if errClear := s.clearDefaultStatusPage(ctx, org.UID); errClear != nil {
			return StatusPageResponse{}, errClear
		}
	}

	update := models.StatusPageUpdate{
		ManagedBy:               req.ManagedBy,
		Name:                    req.Name,
		Slug:                    req.Slug,
		Description:             req.Description,
		Visibility:              req.Visibility,
		IsDefault:               req.IsDefault,
		Enabled:                 req.Enabled,
		ShowAvailability:        req.ShowAvailability,
		ShowResponseTime:        req.ShowResponseTime,
		HistoryDays:             req.HistoryDays,
		HistoryPeriod:           req.HistoryPeriod,
		Language:                updatedLanguage(req),
		RefreshIntervalSeconds:  req.RefreshIntervalSeconds,
		HideBranding:            req.HideBranding,
		PasswordHash:            passwordHash,
		CustomCSS:               req.CustomCSS,
		Settings:                newSettings,
		AutoPublish:             req.AutoPublish,
		AutoPublishDelaySeconds: req.AutoPublishDelaySeconds,
		AutoResolve:             req.AutoResolve,
		PublishDegraded:         req.PublishDegraded,
		MaintenanceUpcomingDays: req.MaintenanceUpcomingDays,
		MaintenancePastDays:     req.MaintenancePastDays,
	}

	// The period enum is the source of truth; keep history_days in sync for
	// back-compat when only the enum is sent. When the legacy historyDays is
	// sent without an enum, derive the enum so the column stays consistent.
	if req.HistoryPeriod != nil {
		days := daysForPeriod(models.StatusPagePeriod(*req.HistoryPeriod))
		update.HistoryDays = &days
	} else if req.HistoryDays != nil {
		derived := string(models.PeriodFromDays(*req.HistoryDays))
		update.HistoryPeriod = &derived
	}

	if errUpdate := s.writeStatusPageRow(ctx, WritePathUpdateStatusPage, page.UID, &update); errUpdate != nil {
		return StatusPageResponse{}, errUpdate
	}

	updated, err := s.db.GetStatusPage(ctx, org.UID, page.UID)
	if err != nil {
		return StatusPageResponse{}, err
	}

	s.capturePublishTransition(ctx, org.UID, page, updated)

	if changed, safe := audit.Changes(auditSnapshot(page), auditSnapshot(updated)); len(changed) > 0 {
		audit.Record(ctx, s.db, org.UID, models.EventTypeStatusPageUpdated,
			auditTarget(updated), audit.ChangePayload(changed, safe, nil, nil))
	}

	return s.finalizeCustomDomainUpdate(ctx, org.UID, updated, req)
}

// auditTarget names a status page for the audit trail.
func auditTarget(page *models.StatusPage) audit.Target {
	return audit.Target{Type: "status_page", UID: page.UID, Name: page.Name}
}

// auditSnapshot is the scalar shape the audit trail diffs an update against.
//
// password_hash is present ON PURPOSE and is exactly why audit.Changes
// separates "which fields moved" from "what they moved to": IsSensitiveKey
// matches it, so the rotation is reported as a changed field name and the hash
// itself never leaves this function.
func auditSnapshot(page *models.StatusPage) map[string]any {
	description := ""
	if page.Description != nil {
		description = *page.Description
	}

	customDomain := ""
	if page.CustomDomain != nil {
		customDomain = *page.CustomDomain
	}

	passwordHash := ""
	if page.PasswordHash != nil {
		passwordHash = *page.PasswordHash
	}

	return map[string]any{
		"name":               page.Name,
		fieldSlug:            page.Slug,
		"description":        description,
		fieldVisibility:      page.Visibility,
		"enabled":            page.Enabled,
		"is_default":         page.IsDefault,
		"show_availability":  page.ShowAvailability,
		"show_response_time": page.ShowResponseTime,
		"history_period":     page.HistoryPeriod,
		"custom_domain":      customDomain,
		"auto_publish":       page.AutoPublish,
		"auto_resolve":       page.AutoResolve,
		"password_hash":      passwordHash,
	}
}

// isPublished reports whether a status page is live and world-readable, which
// is what "published" means for the status_page_published product event.
func isPublished(page *models.StatusPage) bool {
	return page != nil && page.Enabled && page.Visibility == visibilityPublic
}

// finalizeCustomDomainUpdate applies the custom-domain set/clear (a separate
// write with its own normalization, quota, conflict, and token semantics),
// reloads the page if the domain changed, and builds the enriched response.
func (s *Service) finalizeCustomDomainUpdate(
	ctx context.Context, orgUID string, page *models.StatusPage, req *UpdateStatusPageRequest,
) (StatusPageResponse, error) {
	if err := s.applyCustomDomainChange(ctx, orgUID, page, req); err != nil {
		return StatusPageResponse{}, err
	}

	if req.CustomDomainSet {
		reloaded, err := s.db.GetStatusPage(ctx, orgUID, page.UID)
		if err != nil {
			return StatusPageResponse{}, err
		}

		page = reloaded
	}

	response := convertPageToResponse(page)
	s.enrichCustomDomain(&response, page)
	s.enrichAdminBranding(&response, s.whiteLabelAllowed(ctx, orgUID))

	return response, nil
}

// DeleteStatusPage soft-deletes a status page.
func (s *Service) DeleteStatusPage(ctx context.Context, orgSlug, identifier string) error {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || page == nil {
		return ErrStatusPageNotFound
	}

	if delErr := s.deleteStatusPageRow(ctx, WritePathDeleteStatusPage, page.UID); delErr != nil {
		return delErr
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeStatusPageDeleted,
		auditTarget(page), models.JSONMap{fieldSlug: page.Slug})

	// Reap the page's brand assets. This is NOT housekeeping: a status-page
	// logo is public exactly while its file row is live, so without this the
	// deleted page's logo stays readable on /pub/assets/:uid forever. Before
	// spec 2026-08-22-03 the page row disappearing handled it implicitly,
	// because the access check went through the page; now nothing does.
	//
	// db.DeleteFilesByTopicPrefix is the same primitive files.DeleteAttachments
	// wraps — used directly because this service holds no files.Service and
	// injecting one to reach the identical query would be ceremony.
	if _, reapErr := s.db.DeleteFilesByTopicPrefix(
		ctx, org.UID, files.StatusPageTopicPrefix(page.UID),
	); reapErr != nil {
		// Best-effort: the page is already gone. Surfacing the error would turn
		// a successful delete into a 500 the caller cannot act on.
		slog.WarnContext(ctx, "failed to reap status page attachments",
			"error", reapErr, "orgUID", org.UID, "statusPageUID", page.UID)
	}

	return nil
}

// --- Section CRUD ---

// ListSections retrieves all sections for a status page.
func (s *Service) ListSections(
	ctx context.Context, orgSlug, pageIdentifier string,
) ([]StatusPageSectionResponse, error) {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return nil, err
	}

	// loadPageState (not a plain ListStatusPageSections) so every section's
	// resource rows are already in hand for enrichSelectorCounts's
	// claimed-elsewhere tally below — one query set for the whole page rather
	// than one per section.
	states, err := s.loadPageState(ctx, page.UID)
	if err != nil {
		return nil, err
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	responses := make([]StatusPageSectionResponse, len(states))
	for i := range states {
		responses[i] = convertSectionToAdminResponse(states[i].section)
		s.enrichSelectorCounts(ctx, org.UID, &responses[i], states[i].section, states)
	}

	return responses, nil
}

// enrichSelectorCounts fills the admin-only match-total / truncation /
// claimed-elsewhere fields on a dynamic section, so the dashboard can warn
// "showing 200 of 431" and explain a section that renders empty or partial
// because every match is already shown elsewhere on the page (spec
// 2026-08-31-01). `states` is the target page's full section+resource state
// (from loadPageState) so the claimed-elsewhere tally can see every other
// section's rows; a nil/empty slice just yields zero claims. Best-effort: a
// failed lookup leaves every counter at zero rather than failing the page
// load.
func (s *Service) enrichSelectorCounts(
	ctx context.Context, orgUID string, response *StatusPageSectionResponse,
	section *models.StatusPageSection, states []sectionState,
) {
	if section.Selector == nil {
		return
	}
	if section.Selector.CheckGroupUID != "" {
		_, err := s.db.GetCheckGroup(ctx, orgUID, section.Selector.CheckGroupUID)
		if errors.Is(err, sql.ErrNoRows) {
			response.SelectorGroupMissing = true
			return
		}
		if err != nil {
			// Best-effort like the rest of this function: a failed lookup
			// leaves every counter at zero rather than failing the page load.
			logLoadFailure(ctx, slog.LevelError, "Failed to check selector group existence",
				err, "orgUid", orgUID, "sectionUid", section.UID)

			return
		}
	}

	// Unbounded query: Filter() sets no Limit, so `matched` and `total` cover
	// every match, not just a page. Called directly (rather than through a
	// count-only helper) because, unlike the truncation notice, the
	// claimed-elsewhere tally needs the actual matched UIDs.
	matched, total, err := s.db.ListChecks(ctx, orgUID, section.Selector.Filter())
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to count status page selector matches",
			err, "orgUid", orgUID, "sectionUid", section.UID)

		return
	}

	response.SelectorMatchTotal = int(total)
	response.SelectorTruncated = int(total) > maxManagedResourcesPerSection

	claimedElsewhere, claimantName := claimedElsewhereBySection(states, section.UID, matched)
	response.SelectorClaimedElsewhere = claimedElsewhere
	response.SelectorClaimedSectionName = claimantName
}

// resolveSectionPosition picks the position for a new section: the caller's
// requested value if any, otherwise max(existing) + 1 so the section appends
// at the end. Defaulting to 0 would force every new section to share
// position=0, breaking the swap-based reorder UI.
func (s *Service) resolveSectionPosition(ctx context.Context, pageUID string, requested *int) (int, error) {
	if requested != nil {
		return *requested, nil
	}

	maxPosition, err := s.db.MaxStatusPageSectionPosition(ctx, pageUID)
	if err != nil {
		return 0, fmt.Errorf("failed to compute next section position: %w", err)
	}

	return maxPosition + 1, nil
}

// resolveResourcePosition is the per-section equivalent of resolveSectionPosition.
func (s *Service) resolveResourcePosition(ctx context.Context, sectionUID string, requested *int) (int, error) {
	if requested != nil {
		return *requested, nil
	}

	maxPosition, err := s.db.MaxStatusPageResourcePosition(ctx, sectionUID)
	if err != nil {
		return 0, fmt.Errorf("failed to compute next resource position: %w", err)
	}

	return maxPosition + 1, nil
}

// CreateSection creates a new section within a status page.
func (s *Service) CreateSection(
	ctx context.Context, orgSlug, pageIdentifier string, req CreateSectionRequest,
) (StatusPageSectionResponse, error) {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	taken := func(ctx context.Context, slug string) (bool, error) {
		existing, errGet := s.db.GetStatusPageSectionBySlug(ctx, page.UID, slug)
		if errGet != nil && !errors.Is(errGet, sql.ErrNoRows) {
			return false, errGet
		}

		return existing != nil, nil
	}

	slug, err := s.resolveCreateSlug(ctx, req.Slug, req.Name, slugFallbackSection, taken)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	position, err := s.resolveSectionPosition(ctx, page.UID, req.Position)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	selector, err := parseSelector(req.Selector)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}
	if errGroup := s.resolveSelectorGroup(ctx, page.OrganizationUID, selector); errGroup != nil {
		return StatusPageSectionResponse{}, errGroup
	}

	settings, err := req.Settings.toModel()
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	section := models.NewStatusPageSection(page.UID, req.Name, slug, position)
	section.Selector = selector
	if settings != nil {
		section.Settings = *settings
		if settings.CollapsedByDefault != nil {
			// Dual write: the previous release still reads the column.
			section.CollapsedByDefault = *settings.CollapsedByDefault
		}
	}

	if errCreate := s.createStatusPageSectionRow(
		ctx, WritePathCreateSection, page.UID, section,
	); errCreate != nil {
		return StatusPageSectionResponse{}, errCreate
	}

	// A dynamic section must be populated by the time the operator looks at
	// it. Best-effort: the section was created either way, and the page-view
	// backstop will fill it in if this fails.
	if selector != nil {
		s.reconcilePageBestEffort(ctx, page.OrganizationUID, page.UID)
	}

	return convertSectionToAdminResponse(section), nil
}

// GetSection retrieves a single section.
func (s *Service) GetSection(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier string,
) (StatusPageSectionResponse, error) {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	response := convertSectionToAdminResponse(section)
	s.enrichSelectorCountsIfDynamic(ctx, page.OrganizationUID, page.UID, &response, section)

	return response, nil
}

// enrichSelectorCountsIfDynamic loads the page's section+resource state and
// enriches response's selector fields, but only for a dynamic section — a
// hand-curated one has no claimed-elsewhere tally to compute, so this is a
// no-op for it (and skips the extra loadPageState query). Best-effort like
// enrichSelectorCounts itself: a failed load is logged and leaves the fields
// at zero.
func (s *Service) enrichSelectorCountsIfDynamic(
	ctx context.Context, orgUID, pageUID string, response *StatusPageSectionResponse, section *models.StatusPageSection,
) {
	if section.Selector == nil {
		return
	}

	states, err := s.loadPageState(ctx, pageUID)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to load page state for selector enrichment",
			err, "orgUid", orgUID, "statusPageUid", pageUID)

		return
	}

	s.enrichSelectorCounts(ctx, orgUID, response, section, states)
}

// UpdateSection updates an existing section.
func (s *Service) UpdateSection(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier string, req UpdateSectionRequest,
) (StatusPageSectionResponse, error) {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	if errSlugChange := s.checkSectionSlugChange(ctx, page.UID, section.Slug, req.Slug); errSlugChange != nil {
		return StatusPageSectionResponse{}, errSlugChange
	}

	settings, err := req.Settings.toModel()
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	update := models.StatusPageSectionUpdate{
		Name:     req.Name,
		Slug:     req.Slug,
		Position: req.Position,
		Settings: settings,
	}

	// An absent `selector` key leaves the membership rule alone; an explicit
	// null clears it and turns the section back into a hand-curated one, which
	// is why presence has to be tracked separately from the value.
	if req.Selector != nil {
		selector, errSel := parseSelector(req.Selector)
		if errSel != nil {
			return StatusPageSectionResponse{}, errSel
		}
		if errSel := s.resolveSelectorGroup(ctx, page.OrganizationUID, selector); errSel != nil {
			return StatusPageSectionResponse{}, errSel
		}

		update.SetSelector = true
		update.Selector = selector
	}

	if errUpdate := s.writeStatusPageSectionRow(
		ctx, WritePathUpdateSection, page.UID, section.UID, &update,
	); errUpdate != nil {
		return StatusPageSectionResponse{}, errUpdate
	}

	updated, err := s.db.GetStatusPageSection(ctx, page.UID, section.UID)
	if err != nil {
		return StatusPageSectionResponse{}, err
	}

	// Clearing a selector has to remove the rows it owned just as promptly as
	// setting one has to create them — otherwise a page keeps showing checks
	// whose rule no longer exists.
	if update.SetSelector {
		s.reconcilePageBestEffort(ctx, page.OrganizationUID, page.UID)
	}

	response := convertSectionToAdminResponse(updated)
	s.enrichSelectorCountsIfDynamic(ctx, page.OrganizationUID, page.UID, &response, updated)

	return response, nil
}

// resolveSelectorGroup verifies a group selector belongs to the page's
// organization and canonicalises a supported slug input to its immutable UID.
//
// Not-found, soft-deleted and foreign-org groups all collapse onto the same
// VALIDATION_ERROR (via ErrSelectorGroupNotFound): the message says the group
// does not exist in THIS organization and nothing more — the API must never
// reveal whether a UID exists in some other organization.
func (s *Service) resolveSelectorGroup(ctx context.Context, orgUID string, selector *models.SectionSelector) error {
	if selector == nil || selector.CheckGroupUID == "" {
		return nil
	}

	group, err := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, selector.CheckGroupUID)
	switch {
	case err == nil && group != nil:
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return err
	default:
		return models.ErrSelectorGroupNotFound
	}

	selector.CheckGroupUID = group.UID

	return nil
}

// checkSectionSlugChange validates a requested slug change against the page's
// existing sections. A nil/empty/unchanged slug is a no-op.
func (s *Service) checkSectionSlugChange(
	ctx context.Context, pageUID, currentSlug string, requested *string,
) error {
	if requested == nil || *requested == "" || *requested == currentSlug {
		return nil
	}
	if errSlug := validateSlug(*requested); errSlug != nil {
		return errSlug
	}
	existing, errCheck := s.db.GetStatusPageSectionBySlug(ctx, pageUID, *requested)
	if errCheck != nil && !errors.Is(errCheck, sql.ErrNoRows) {
		return errCheck
	}
	if existing != nil {
		return ErrSlugConflict
	}
	return nil
}

// DeleteSection soft-deletes a section.
func (s *Service) DeleteSection(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier string,
) error {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return err
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return err
	}

	if errDelete := s.deleteStatusPageSectionRow(
		ctx, WritePathDeleteSection, page.UID, section.UID,
	); errDelete != nil {
		return errDelete
	}

	return nil
}

// --- Resource CRUD ---

// ListResources retrieves all resources for a section.
func (s *Service) ListResources(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier string,
) ([]StatusPageResourceResponse, error) {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return nil, err
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return nil, err
	}

	resources, err := s.db.ListStatusPageResources(ctx, section.UID)
	if err != nil {
		return nil, err
	}

	responses := make([]StatusPageResourceResponse, len(resources))
	for i, resource := range resources {
		responses[i] = convertResourceToAdminResponse(resource)
	}

	s.enrichAggregateAdmin(ctx, page.OrganizationUID, responses)

	return responses, nil
}

// resolveResourceTarget validates the checkUid-XOR-checkGroupUid pair on a
// resource write and resolves the supplied identifier (UID or slug) to a
// canonical UID. Exactly one of the two must be non-empty; zero or both is
// ErrResourceTargetInvalid, whose message names both fields (spec
// 2026-08-01-03). Returns (checkUID, checkGroupUID) with exactly one set.
func (s *Service) resolveResourceTarget(
	ctx context.Context, orgUID, checkIdentifier, groupIdentifier string,
) (*string, *string, error) {
	hasCheck := checkIdentifier != ""
	hasGroup := groupIdentifier != ""

	if hasCheck == hasGroup {
		return nil, nil, ErrResourceTargetInvalid
	}

	if hasCheck {
		// A template is not a check a page can show (spec 2026-12-17-30).
		check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, checkIdentifier)
		if err != nil || check == nil || db.IsTemplateCheck(ctx, s.db, check.UID) {
			return nil, nil, ErrCheckNotFound
		}

		return &check.UID, nil, nil
	}

	group, err := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, groupIdentifier)
	if err != nil || group == nil {
		return nil, nil, ErrCheckGroupNotFound
	}

	return nil, &group.UID, nil
}

// resolveCreateTarget resolves the target of a create request: exactly one of
// a check, a check group or a selector, which must exist in the organization.
// An aggregate also needs a public name.
func (s *Service) resolveCreateTarget(
	ctx context.Context, orgUID string, req *CreateResourceRequest,
) (resourceTarget, error) {
	selector, err := parseResourceSelector(req.Selector)
	if err != nil {
		return resourceTarget{}, err
	}

	target, err := s.resolveTarget(ctx, orgUID, req.CheckUID, req.CheckGroupUID, selector)
	if err != nil {
		return resourceTarget{}, err
	}

	if target.selector != nil {
		if errName := requireAggregatePublicName(req.PublicName); errName != nil {
			return resourceTarget{}, errName
		}
	}

	return target, nil
}

// CreateResource adds a check, a check group or an aggregate to a section.
func (s *Service) CreateResource(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier string, req CreateResourceRequest,
) (StatusPageResourceResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return StatusPageResourceResponse{}, ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageByUidOrSlug(ctx, org.UID, pageIdentifier)
	if err != nil || page == nil {
		return StatusPageResourceResponse{}, ErrStatusPageNotFound
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return StatusPageResourceResponse{}, err
	}

	target, err := s.resolveCreateTarget(ctx, org.UID, &req)
	if err != nil {
		return StatusPageResourceResponse{}, err
	}

	position, err := s.resolveResourcePosition(ctx, section.UID, req.Position)
	if err != nil {
		return StatusPageResourceResponse{}, err
	}

	checkUID := target.checkUID

	var resource *models.StatusPageResource

	switch {
	case checkUID != nil:
		resource = models.NewStatusPageResource(section.UID, *checkUID, position)
	case target.groupUID != nil:
		resource = models.NewStatusPageGroupResource(section.UID, *target.groupUID, position)
	default:
		resource = models.NewStatusPageAggregateResource(section.UID, target.selector, position)
	}

	resource.PublicName = req.PublicName
	resource.Explanation = req.Explanation
	resource.AutoPublish = req.AutoPublish

	// "Manual placement wins" has to work even when the selector got there
	// first: a managed row for the same check in the SAME section would
	// otherwise trip the (section_uid, check_uid) unique index and the
	// operator's perfectly reasonable "pin this component" would come back as
	// a constraint failure. Dropping the managed row hands ownership over —
	// the reconciler then skips the check, because it is manual now.
	if checkUID != nil {
		if errDrop := s.dropManagedRowForCheck(ctx, page.UID, section.UID, *checkUID); errDrop != nil {
			return StatusPageResourceResponse{}, errDrop
		}
	}

	if err := s.createStatusPageResourceRow(
		ctx, WritePathCreateResource, page.UID, resource,
	); err != nil {
		return StatusPageResourceResponse{}, fmt.Errorf("failed to create resource: %w", err)
	}

	// Manual placement wins: if a selector had already materialized this check
	// somewhere on the page, the reconcile below drops that managed row so the
	// component is not listed twice. It also materializes an aggregate's
	// members, so the response already carries the member count.
	s.reconcilePageBestEffort(ctx, org.UID, page.UID)

	responses := []StatusPageResourceResponse{convertResourceToAdminResponse(resource)}
	s.enrichAggregateAdmin(ctx, org.UID, responses)

	return responses[0], nil
}

// MaxBulkResources caps how many components one bulk create may add.
const MaxBulkResources = 200

// BulkCreateResourcesRequest adds several checks to a section in one call.
type BulkCreateResourcesRequest struct {
	// CheckUIDs are check UIDs or slugs, added in this order at the end of the section.
	CheckUIDs []string `json:"checkUids"`
}

// BulkCreateResourcesResponse reports what a bulk create did.
type BulkCreateResourcesResponse struct {
	Created []StatusPageResourceResponse `json:"created"`
	// Skipped lists the check UIDs already present in the section.
	Skipped []string `json:"skipped"`
}

// BulkCreateResources adds several checks to a section at once. Every check is
// validated before anything is written, checks already in the section are
// skipped, and a failure while writing removes the rows added so far.
func (s *Service) BulkCreateResources(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier string, req BulkCreateResourcesRequest,
) (BulkCreateResourcesResponse, error) {
	if len(req.CheckUIDs) == 0 {
		return BulkCreateResourcesResponse{}, ErrBulkResourcesInvalid
	}

	if len(req.CheckUIDs) > MaxBulkResources {
		return BulkCreateResourcesResponse{}, ErrBulkResourcesTooMany
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return BulkCreateResourcesResponse{}, ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageByUidOrSlug(ctx, org.UID, pageIdentifier)
	if err != nil || page == nil {
		return BulkCreateResourcesResponse{}, ErrStatusPageNotFound
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return BulkCreateResourcesResponse{}, err
	}

	existing, err := s.db.ListStatusPageResources(ctx, section.UID)
	if err != nil {
		return BulkCreateResourcesResponse{}, err
	}

	toAdd, skipped, err := s.partitionBulkChecks(ctx, org.UID, existing, req.CheckUIDs)
	if err != nil {
		return BulkCreateResourcesResponse{}, err
	}

	return s.insertBulkResources(ctx, org.UID, page.UID, section.UID, toAdd, skipped)
}

// partitionBulkChecks resolves every identifier (failing on the first unknown
// one), drops duplicates, and splits the checks into those to add and those
// already manually placed in the section.
func (s *Service) partitionBulkChecks(
	ctx context.Context, orgUID string, existing []*models.StatusPageResource, identifiers []string,
) ([]string, []string, error) {
	present := make(map[string]bool, len(existing))

	for _, resource := range existing {
		if resource.CheckUID != nil && !resource.ManagedBySelector {
			present[*resource.CheckUID] = true
		}
	}

	toAdd := make([]string, 0, len(identifiers))
	skipped := []string{}
	seen := make(map[string]bool, len(identifiers))

	for _, identifier := range identifiers {
		check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, identifier)
		if err != nil || check == nil || db.IsTemplateCheck(ctx, s.db, check.UID) {
			return nil, nil, ErrCheckNotFound
		}

		if seen[check.UID] {
			continue
		}

		seen[check.UID] = true

		if present[check.UID] {
			skipped = append(skipped, check.UID)
		} else {
			toAdd = append(toAdd, check.UID)
		}
	}

	return toAdd, skipped, nil
}

// insertBulkResources writes the validated checks in one transaction, so a
// failure leaves the section untouched.
func (s *Service) insertBulkResources(
	ctx context.Context, orgUID, pageUID, sectionUID string, checkUIDs, skipped []string,
) (BulkCreateResourcesResponse, error) {
	created := make([]*models.StatusPageResource, 0, len(checkUIDs))

	position, err := s.resolveResourcePosition(ctx, sectionUID, nil)
	if err != nil {
		return BulkCreateResourcesResponse{}, err
	}

	dropUIDs, err := s.managedRowUIDsForChecks(ctx, sectionUID, checkUIDs)
	if err != nil {
		return BulkCreateResourcesResponse{}, err
	}

	for _, checkUID := range checkUIDs {
		created = append(created, models.NewStatusPageResource(sectionUID, checkUID, position))
		position++
	}

	if errCreate := s.bulkCreateStatusPageResourceRows(
		ctx, WritePathCreateResource, pageUID, sectionUID, dropUIDs, created,
	); errCreate != nil {
		return BulkCreateResourcesResponse{}, fmt.Errorf("failed to create resources: %w", errCreate)
	}

	if len(created) > 0 {
		s.reconcilePageBestEffort(ctx, orgUID, pageUID)
	}

	response := BulkCreateResourcesResponse{
		Created: make([]StatusPageResourceResponse, 0, len(created)),
		Skipped: skipped,
	}
	for _, resource := range created {
		response.Created = append(response.Created, convertResourceToResponse(resource))
	}

	return response, nil
}

// assertResourceEditable refuses the parts of an update the section's selector
// owns (spec 2026-08-29-11).
//
// Re-targeting or repositioning a selector-owned row would be undone on the
// next reconcile, so both are refused rather than accepted-then-silently-
// reverted. The cosmetic fields (publicName, explanation, autoPublish) are
// deliberately still writable: the reconciler never touches them, so an
// operator's edit there has nothing to fight with.
func assertResourceEditable(existing *models.StatusPageResource, req UpdateResourceRequest) error {
	if req.CheckUID == nil && req.CheckGroupUID == nil && req.Selector == nil && req.Position == nil {
		return nil
	}

	if existing.ManagedBySelector {
		return ErrResourceManagedBySelector
	}

	return nil
}

// loadSectionResource loads a resource of the section, answering
// ErrStatusPageResourceNotFound when that UID does not live in it. It is the
// tenancy gate of the resource writes: the page and section were resolved in
// the caller's org, so a resource found here belongs to that org.
func (s *Service) loadSectionResource(
	ctx context.Context, sectionUID, resourceUID string,
) (*models.StatusPageResource, error) {
	resource, err := s.db.GetStatusPageResource(ctx, sectionUID, resourceUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrStatusPageResourceNotFound
		}

		return nil, err
	}

	if resource == nil {
		return nil, ErrStatusPageResourceNotFound
	}

	return resource, nil
}

// resourceWriteError maps a section-scoped write that affected no row (the
// resource vanished after loadSectionResource) to not-found.
func resourceWriteError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrStatusPageResourceNotFound
	}

	return err
}

// UpdateResource updates a resource. Supplying checkUid or checkGroupUid
// switches the target kind; supplying both is a validation error and supplying
// neither leaves the target untouched.
func (s *Service) UpdateResource(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier, resourceUID string,
	req UpdateResourceRequest,
) (StatusPageResourceResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return StatusPageResourceResponse{}, ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageByUidOrSlug(ctx, org.UID, pageIdentifier)
	if err != nil || page == nil {
		return StatusPageResourceResponse{}, ErrStatusPageNotFound
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return StatusPageResourceResponse{}, err
	}

	existing, err := s.loadSectionResource(ctx, section.UID, resourceUID)
	if err != nil {
		return StatusPageResourceResponse{}, err
	}

	update := models.StatusPageResourceUpdate{
		PublicName:     req.PublicName,
		SetAutoPublish: req.AutoPublishSet,
		AutoPublish:    req.AutoPublish,
		Explanation:    req.Explanation,
		Position:       req.Position,
	}

	if errManaged := assertResourceEditable(existing, req); errManaged != nil {
		return StatusPageResourceResponse{}, errManaged
	}

	if errTarget := s.applyTargetUpdate(ctx, org.UID, existing, req, &update); errTarget != nil {
		return StatusPageResourceResponse{}, errTarget
	}

	if errUpdate := s.writeStatusPageResourceRow(
		ctx, WritePathUpdateResource, page.UID, section.UID, existing.UID, &update,
	); errUpdate != nil {
		return StatusPageResourceResponse{}, resourceWriteError(errUpdate)
	}

	// A new aggregate rule (or a switch to or from an aggregate) changes the
	// members: sync them now, so the response carries the new member count.
	if update.SetTarget {
		s.reconcilePageBestEffort(ctx, org.UID, page.UID)
	}

	updated, err := s.loadSectionResource(ctx, section.UID, existing.UID)
	if err != nil {
		return StatusPageResourceResponse{}, err
	}

	responses := []StatusPageResourceResponse{convertResourceToAdminResponse(updated)}
	s.enrichAggregateAdmin(ctx, org.UID, responses)

	return responses[0], nil
}

// applyTargetUpdate resolves a target switch of an update request into
// update, and enforces the aggregate's public name on the resulting resource:
// one that is (or becomes) an aggregate must keep a non-empty public name.
func (s *Service) applyTargetUpdate(
	ctx context.Context, orgUID string, existing *models.StatusPageResource,
	req UpdateResourceRequest, update *models.StatusPageResourceUpdate,
) error {
	selector, err := parseResourceSelector(req.Selector)
	if err != nil {
		return err
	}

	if req.CheckUID != nil || req.CheckGroupUID != nil || selector != nil {
		target, errTarget := s.resolveTarget(
			ctx, orgUID, derefOrEmpty(req.CheckUID), derefOrEmpty(req.CheckGroupUID), selector,
		)
		if errTarget != nil {
			return errTarget
		}

		update.SetTarget = true
		update.CheckUID = target.checkUID
		update.CheckGroupUID = target.groupUID
		update.Selector = target.selector
	}

	isAggregate := existing.IsAggregate()
	if update.SetTarget {
		isAggregate = update.Selector != nil
	}

	if !isAggregate {
		return nil
	}

	name := existing.PublicName
	if req.PublicName != nil {
		name = req.PublicName
	}

	return requireAggregatePublicName(name)
}

// ReorderResources rewrites the section's resources so that orderedUIDs[i]
// gets position i+1. Validates that orderedUIDs is exactly the current set
// of resources in the section before applying — partial or stale orderings
// are rejected so the dashboard can't accidentally drop or duplicate rows.
func (s *Service) ReorderResources(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier string, orderedUIDs []string,
) error {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return err
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return err
	}

	existing, err := s.db.ListStatusPageResources(ctx, section.UID)
	if err != nil {
		return fmt.Errorf("failed to list resources: %w", err)
	}
	if len(existing) != len(orderedUIDs) {
		return ErrReorderUIDsMismatch
	}
	known := make(map[string]struct{}, len(existing))
	for _, r := range existing {
		known[r.UID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(orderedUIDs))
	for _, uid := range orderedUIDs {
		if _, ok := known[uid]; !ok {
			return ErrReorderUIDsMismatch
		}
		if _, dup := seen[uid]; dup {
			return ErrReorderUIDsMismatch
		}
		seen[uid] = struct{}{}
	}

	if errManaged := assertManagedOrderPreserved(existing, orderedUIDs); errManaged != nil {
		return errManaged
	}

	if errReorder := s.reorderStatusPageResourceRows(
		ctx, WritePathReorderResources, page.UID, section.UID, orderedUIDs,
	); errReorder != nil {
		return errReorder
	}

	return nil
}

// assertManagedOrderPreserved refuses a reorder that would move a
// selector-owned row (spec 2026-08-29-11).
//
// A blanket "no reordering in a dynamic section" would be wrong: such a section
// may hold manual rows too, and those stay freely reorderable. The rule that
// makes "the selector owns its rows" true without taking anything away from the
// operator is narrower — managed rows must stay AFTER every manual row, and
// keep their current relative order among themselves, which is exactly the
// arrangement the reconciler maintains.
//
// Without this the API accepted the renumbering, answered 204, and the next
// reconcile silently undid it. An edit that reports success and then reverts is
// a worse answer than a refusal, and the docs promise the refusal.
func assertManagedOrderPreserved(existing []*models.StatusPageResource, orderedUIDs []string) error {
	managedRank := make(map[string]int, len(existing))
	rank := 0

	for _, resource := range existing {
		if resource.ManagedBySelector {
			managedRank[resource.UID] = rank
			rank++
		}
	}

	if len(managedRank) == 0 {
		return nil
	}

	seenManaged := false
	previousRank := -1

	for _, uid := range orderedUIDs {
		currentRank, managed := managedRank[uid]
		if !managed {
			// A manual row after a managed one means the managed block moved.
			if seenManaged {
				return ErrResourceManagedBySelector
			}

			continue
		}

		if currentRank != previousRank+1 {
			return ErrResourceManagedBySelector
		}

		seenManaged = true
		previousRank = currentRank
	}

	return nil
}

// ReorderSections rewrites the page's sections so that orderedUIDs[i] gets
// position i+1. Validates that orderedUIDs is exactly the current set of
// sections on the page before applying — partial or stale orderings are
// rejected so the dashboard can't accidentally drop or duplicate sections.
func (s *Service) ReorderSections(
	ctx context.Context, orgSlug, pageIdentifier string, orderedUIDs []string,
) error {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return err
	}

	existing, err := s.db.ListStatusPageSections(ctx, page.UID)
	if err != nil {
		return fmt.Errorf("failed to list sections: %w", err)
	}
	if len(existing) != len(orderedUIDs) {
		return ErrReorderUIDsMismatch
	}
	known := make(map[string]struct{}, len(existing))
	for _, sec := range existing {
		known[sec.UID] = struct{}{}
	}
	seen := make(map[string]struct{}, len(orderedUIDs))
	for _, uid := range orderedUIDs {
		if _, ok := known[uid]; !ok {
			return ErrReorderUIDsMismatch
		}
		if _, dup := seen[uid]; dup {
			return ErrReorderUIDsMismatch
		}
		seen[uid] = struct{}{}
	}

	if errReorder := s.reorderStatusPageSectionRows(
		ctx, WritePathReorderSections, page.UID, orderedUIDs,
	); errReorder != nil {
		return errReorder
	}

	return nil
}

// DeleteResource removes a check from a section (hard delete).
func (s *Service) DeleteResource(
	ctx context.Context, orgSlug, pageIdentifier, sectionIdentifier, resourceUID string,
) error {
	page, err := s.resolveStatusPage(ctx, orgSlug, pageIdentifier)
	if err != nil {
		return err
	}

	section, err := s.resolveSection(ctx, page.UID, sectionIdentifier)
	if err != nil {
		return err
	}

	resource, err := s.loadSectionResource(ctx, section.UID, resourceUID)
	if err != nil {
		return err
	}

	if resource.ManagedBySelector {
		return ErrResourceManagedBySelector
	}

	if err := s.deleteStatusPageResourceRow(
		ctx, WritePathDeleteResource, page.UID, section.UID, resource.UID,
	); err != nil {
		return resourceWriteError(err)
	}

	// Removing the MANUAL row releases the check back to the selectors: if one
	// of them matches it, the next reconcile re-adopts it as a managed row.
	s.reconcilePageBestEffort(ctx, page.OrganizationUID, page.UID)

	return nil
}

// --- White label (spec 2026-08-21-07) ---

// whiteLabelAllowed reports the org's `whiteLabel` entitlement.
//
// It FAILS CLOSED in both directions that can go wrong: a nil entitlements
// service (the MCP wiring and most unit tests) and a resolve error both mean
// "keep the badge". Showing the badge when it should have been hidden is a
// cosmetic annoyance; hiding it when the plan does not include it is a silent
// revenue leak, so the asymmetry is deliberate.
func (s *Service) whiteLabelAllowed(ctx context.Context, orgUID string) bool {
	if s.ent == nil {
		return false
	}

	return s.ent.WhiteLabelAllowed(ctx, orgUID)
}

// enrichAdminBranding annotates an ADMIN payload with the entitlement, leaving
// HideBranding as the raw stored opt-in. The dashboard needs both halves: the
// toggle reflects what is stored, and the note next to it explains whether it
// currently does anything.
func (s *Service) enrichAdminBranding(resp *StatusPageResponse, allowed bool) {
	resp.WhiteLabelAllowed = &allowed
}

// resolvePublicBranding collapses the two halves into the single boolean the
// public payload carries: the badge disappears only when the page opted in AND
// the org is entitled. WhiteLabelAllowed is stripped — which plan an
// organization pays for is nobody else's business.
func (s *Service) resolvePublicBranding(ctx context.Context, orgUID string, resp *StatusPageResponse) {
	resp.HideBranding = resp.HideBranding && s.whiteLabelAllowed(ctx, orgUID)
	resp.WhiteLabelAllowed = nil
	// Strip the admin-only kiosk flag (spec 2026-08-29-08). Whether a page has
	// a wallboard token is operator information: publishing it would tell an
	// anonymous reader that a second way in exists and is worth guessing at.
	resp.HasKioskToken = false
}

// --- Public view ---

// publicAccessError maps the shared public-access gate onto this package's
// errors. It exists so ViewStatusPage and ViewStatusPageSummary cannot drift
// apart on who may read a page — and so the kiosk token, the unlock cookie and
// the visibility column are all considered in ONE place.
func publicAccessError(ctx context.Context, page *models.StatusPage) error {
	switch statuspagekiosk.Decide(ctx, page) {
	case statuspagekiosk.DecisionNotFound:
		return ErrStatusPageNotFound
	case statuspagekiosk.DecisionLocked:
		return statuspagelock.ErrLocked
	case statuspagekiosk.DecisionAllow:
		return nil
	default:
		return ErrStatusPageNotFound
	}
}

// ViewStatusPage returns a public view of a status page with sections,
// resources, and live check status. opts narrows which optional sections
// (availability, response time) are computed and returned — see
// ParseViewOptions and ViewOptions.
// The gate, the memo, and the order between them (spec 2026-09-22-09)
//
// ViewStatusPage, ViewDefaultStatusPage, ViewStatusPageSummary and
// GenerateBadge all follow the same three steps, in this order and no other:
//
//  1. RESOLVE — org slug and page slug to rows. Never memoized: it is two
//     indexed lookups, and it is what the gate reads.
//  2. GATE — publicAccessError, on EVERY request. Never memoized, never
//     skipped, never reordered behind anything.
//  3. COMPUTE — the expensive body, memoized for statuspagecache.PageMemoTTL.
//
// Step 3 producing a shared answer is safe precisely because step 2 already
// ran for this caller: the memo holds a body, not a permission. Moving the memo
// above step 2 would turn a page somebody has to type a password for into a
// page anybody can read for fifteen seconds, which is why resolveAndGate below
// is a separate function whose only job is to be impossible to skip.

// resolveAndGate resolves the org and page for a public read and applies the
// access gate, plus the selector backstop. Every public surface starts here and
// nothing it does is memoized.
func (s *Service) resolveAndGate(
	ctx context.Context, orgSlug, slug string,
) (*models.Organization, *models.StatusPage, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, nil, ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageBySlug(ctx, org.UID, slug)
	if err != nil || page == nil {
		return nil, nil, ErrStatusPageNotFound
	}

	// One gate for every public surface (statuspagekiosk.Decide): disabled or
	// `private` is indistinguishable from not existing, a `password` page is
	// KNOWN to exist and answers 401, and a valid kiosk token overrides both
	// for the one screen holding it. An invalid token is byte-identical to no
	// token.
	//
	// This runs before the memo is consulted, on every request. A warm memo
	// changes nothing here — a caller without the unlock cookie gets the 401
	// whether or not somebody else's request already computed the body.
	if accessErr := publicAccessError(ctx, page); accessErr != nil {
		return nil, nil, accessErr
	}

	// Backstop (spec 2026-08-29-11): even if every write-path trigger were
	// missed — a direct database edit, a crashed process, a replica that was
	// down — a selector section cannot stay stale for longer than
	// selectorBackstopInterval. Rate-limited, so a hot page pays this at most
	// once a minute, and best-effort, so it can never take the page down.
	//
	// It sits here, ahead of the memo, so a reconcile that DID change rows has
	// already evicted the stale view by the time this very request looks the
	// page up.
	s.maybeReconcileOnView(ctx, org.UID, page.UID)

	return org, page, nil
}

// ViewStatusPage returns a public view of a status page with sections,
// resources, and live check status. opts narrows which optional sections
// (availability, response time) are computed and returned — see
// ParseViewOptions and ViewOptions.
//
// Gate first, then memo: see the block comment above resolveAndGate.
func (s *Service) ViewStatusPage(
	ctx context.Context, orgSlug, slug string, opts ViewOptions,
) (StatusPageResponse, error) {
	org, page, err := s.resolveAndGate(ctx, orgSlug, slug)
	if err != nil {
		return StatusPageResponse{}, err
	}

	return memoDo(s.memo, pageViewKey(org.UID, page.UID, opts),
		func() (StatusPageResponse, error) {
			return s.computeStatusPageView(ctx, org, page, opts)
		})
}

// computeStatusPageView builds the public payload for an ALREADY-RESOLVED,
// ALREADY-GATED page. It is the memoized half of ViewStatusPage and must stay
// free of any lookup that could deny the request: everything it touches is
// derived from the page row it was handed.
func (s *Service) computeStatusPageView(
	ctx context.Context, org *models.Organization, page *models.StatusPage, opts ViewOptions,
) (StatusPageResponse, error) {
	response := convertPageToResponse(page)
	s.resolvePublicBranding(ctx, org.UID, &response)
	response.OrgName = org.Name
	response.OrgLogoURL = publicOrgLogoURL(org)

	sections, _, err := s.loadSectionsWithResources(ctx, page.UID, false)
	if err != nil {
		return StatusPageResponse{}, err
	}

	// Enrich resources with live check / group data, and compute the
	// page-level rollup from that same live data (spec 2026-08-08-05).
	overallStatus, statusCounts := s.enrichResourceInfo(
		ctx, org.UID, sections, s.declaredImpacts(ctx, org.UID, page.UID), true)
	response.OverallStatus = string(overallStatus)
	response.StatusCounts = &StatusCountsResponse{
		Operational: statusCounts.Operational,
		Degraded:    statusCounts.Degraded,
		Partial:     statusCounts.Partial,
		Down:        statusCounts.Down,
		Maintenance: statusCounts.Maintenance,
		Unknown:     statusCounts.Unknown,
	}

	response.Maintenance = s.loadMaintenance(ctx, page, sections, time.Now())
	response.UpcomingMaintenance = response.Maintenance.legacyUpcoming()

	// The `include` query param can only NARROW what the page's own settings
	// would produce, never widen it — ANDed into a shallow copy of the page
	// (the same trick summaryAvailability uses with lean.ShowResponseTime),
	// so enrichWithAvailability and the OverallAvailabilityPct gate below read
	// the narrowed flags while convertPageToResponse above already read the
	// ORIGINAL page. That is what keeps showAvailability/showResponseTime in
	// the response describing the page's settings, not the payload the caller
	// asked for.
	lean := *page
	lean.ShowAvailability = page.ShowAvailability && opts.Availability
	lean.ShowResponseTime = page.ShowResponseTime && opts.ResponseTime

	// Enrich resources with availability data
	if lean.ShowAvailability || lean.ShowResponseTime {
		s.enrichWithAvailability(ctx, org.UID, &lean, sections)

		if lean.ShowResponseTime {
			s.applyRegionLabels(ctx, org.UID, sections)
		}
	}

	// Page-level uptime for the same window (spec 2026-08-29-08). Derived from
	// the per-resource numbers just computed, so it is free here and can never
	// disagree with the rows it summarizes. Gated on ShowAvailability: a page
	// whose operator chose not to publish per-resource uptime must not publish
	// the aggregate either.
	if lean.ShowAvailability {
		response.OverallAvailabilityPct = meanResourceAvailability(sections)
	}

	response.Sections = sections

	// Active incident publications drive the banner and the active-incidents
	// section. Failing to load them must never blank the page — a status page
	// that cannot render its incidents is still far more useful than a 500.
	if s.publicIncidents != nil {
		active, incErr := s.publicIncidents.ListPublicIncidents(ctx, page, true)
		if incErr != nil {
			logLoadFailure(ctx, slog.LevelError, "Failed to load active incident publications for status page",
				incErr, "statusPageUID", page.UID, "orgUID", org.UID)
		} else {
			response.ActiveIncidents = active
		}
	}

	// The timeline is the slowest optional section after availability: only
	// computed when asked for (absent `include` asks for it, with the full
	// historyDays window; see ParseViewOptions). The page's own
	// recentUpdates.hidden setting is a hard ceiling: an explicit include cannot
	// widen it, matching showAvailability/showResponseTime.
	if opts.Updates && !page.Settings.HideRecentUpdates() {
		response.RecentUpdates = s.loadRecentUpdates(ctx, org.UID, page, opts.UpdatesDays)
	}

	return response, nil
}

// loadRecentUpdates fetches the page's public status-update timeline.
//
// It never fails the page: a broken updates query used to silently render an
// empty timeline, which masked the Postgres `$1`-placeholder bug for both this
// page and the Atom feed, so the error is LOGGED rather than swallowed —
// it can't hide again, and a status page that cannot render its timeline is
// still far more useful than a 500.
func (s *Service) loadRecentUpdates(
	ctx context.Context, orgUID string, page *models.StatusPage, days int,
) []StatusUpdatePublicResponse {
	if page.HistoryDays <= 0 {
		return nil
	}

	// days == 0 means the page's whole history window; otherwise it can only
	// narrow it.
	window := ClampHistoryDays(page.HistoryDays)
	if days > 0 && days < window {
		window = days
	}

	updates, err := s.db.ListPublicStatusUpdates(ctx, page.UID, window)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to load public status updates for status page",
			err, "statusPageUID", page.UID, "orgUID", orgUID)

		return nil
	}

	if len(updates) == 0 {
		return nil
	}

	recentUpdates := make([]StatusUpdatePublicResponse, len(updates))
	for i, upd := range updates {
		recentUpdates[i] = StatusUpdatePublicResponse{
			UID:          upd.UID,
			SectionUID:   upd.SectionUID,
			CheckUID:     upd.CheckUID,
			IncidentUID:  upd.IncidentUID,
			Title:        upd.Title,
			BodyMarkdown: upd.BodyMarkdown,
			TitleI18n:    upd.TitleI18n,
			BodyI18n:     upd.BodyI18n,
			Translations: upd.Translations,
			LinkURL:      upd.LinkURL,
			Kind:         upd.Kind,
			PublishedAt:  upd.PublishedAt,
		}
	}

	return recentUpdates
}

// ViewDefaultStatusPage returns the default status page for an organization.
// opts narrows which optional sections are computed — see ViewStatusPage.
func (s *Service) ViewDefaultStatusPage(
	ctx context.Context, orgSlug string, opts ViewOptions,
) (StatusPageResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return StatusPageResponse{}, ErrOrganizationNotFound
	}

	page, err := s.db.GetDefaultStatusPage(ctx, org.UID)
	if err != nil || page == nil {
		return StatusPageResponse{}, ErrStatusPageNotFound
	}

	return s.ViewStatusPage(ctx, orgSlug, page.Slug, opts)
}

// ViewStatusPageSummary returns the lightweight page-level rollup for a
// status page (spec 2026-08-08-06) — the cheap "is it up?" companion to
// ViewStatusPage. It applies the IDENTICAL visibility gate (disabled or
// non-public → ErrStatusPageNotFound, same as ViewStatusPage) and computes the
// rollup from the exact same live data via models.RollupPageStatus, but skips
// the availability/response-time enrichment and recent-updates lookup that
// make the full page view expensive.
func (s *Service) ViewStatusPageSummary(
	ctx context.Context, orgSlug, slug string,
) (StatusPageSummary, error) {
	return s.viewStatusPageSummary(ctx, orgSlug, slug, true)
}

// viewStatusPageSummary is ViewStatusPageSummary with one extra knob:
// withAvailability decides whether the page-level uptime percentage (spec
// 2026-08-29-08) is computed.
//
// It is a knob rather than an unconditional addition because the aggregate is
// NOT free — it costs the same bucket query the full page view pays — and the
// summary has a second consumer with nowhere to put a percentage: the SVG
// badge (GenerateBadge), which is embedded in READMEs and is the hottest
// caller of this method. So the JSON summary endpoint asks for it and the
// badge does not.
// The same gate-then-memo order as ViewStatusPage, for the same reason: the
// summary and the badge answer for gated pages too, and resolveAndGate — which
// also carries the selector backstop the summary and badge need, since for many
// pages they are the ONLY surface anybody looks at — runs before the memo on
// every request.
func (s *Service) viewStatusPageSummary(
	ctx context.Context, orgSlug, slug string, withAvailability bool,
) (StatusPageSummary, error) {
	org, page, err := s.resolveAndGate(ctx, orgSlug, slug)
	if err != nil {
		return StatusPageSummary{}, err
	}

	return memoDo(s.memo, summaryKey(org.UID, page.UID, withAvailability),
		func() (StatusPageSummary, error) {
			return s.computeStatusPageSummary(ctx, org, page, withAvailability)
		})
}

// computeStatusPageSummary builds the rollup for an ALREADY-RESOLVED,
// ALREADY-GATED page. Memoized half of viewStatusPageSummary; shared by the
// summary endpoint and the SVG badge.
func (s *Service) computeStatusPageSummary(
	ctx context.Context, org *models.Organization, page *models.StatusPage, withAvailability bool,
) (StatusPageSummary, error) {
	sections, _, err := s.loadSectionsWithResources(ctx, page.UID, false)
	if err != nil {
		return StatusPageSummary{}, err
	}

	status, counts := s.enrichResourceInfo(ctx, org.UID, sections, s.declaredImpacts(ctx, org.UID, page.UID), true)

	customDomain := ""
	if page.CustomDomain != nil && page.CustomDomainVerifiedAt != nil {
		customDomain = *page.CustomDomain
	}

	return StatusPageSummary{
		Status:                 status,
		Counts:                 counts,
		PageName:               page.Name,
		PageSlug:               page.Slug,
		CustomDomain:           customDomain,
		Visibility:             page.Visibility,
		RefreshIntervalSeconds: page.RefreshIntervalSeconds,
		OverallAvailabilityPct: s.summaryAvailability(ctx, org.UID, page, sections, withAvailability),
	}, nil
}

// summaryAvailability computes the page-level uptime for the summary endpoint.
//
// It runs the SAME enrichment the full page view runs, with response time
// forced off, and then the SAME mean. Reimplementing a cheaper aggregate here
// is exactly how two numbers on two surfaces start disagreeing about the same
// page, so the duplication is avoided rather than optimized.
func (s *Service) summaryAvailability(
	ctx context.Context, orgUID string, page *models.StatusPage,
	sections []StatusPageSectionResponse, withAvailability bool,
) *float64 {
	if !withAvailability || !page.ShowAvailability {
		return nil
	}

	// A shallow copy: enrichWithAvailability reads ShowResponseTime twice, and
	// the summary has no chart to feed — fetching a hundred raw result rows per
	// (check, region) for a number nobody renders is the one part of the full
	// view worth skipping here.
	lean := *page
	lean.ShowResponseTime = false

	s.enrichWithAvailability(ctx, orgUID, &lean, sections)

	return meanResourceAvailability(sections)
}

// --- Badge (spec 2026-08-08-07) ---

// Badge is a rendered page badge together with the visibility of the page it
// reflects. The SVG alone is not enough for the handler: the badge text
// discloses the rollup status of a page the requester may not be entitled to
// see, so the caching directive has to travel with it (spec 2026-08-22-06).
type Badge struct {
	SVG        string
	Visibility string
}

// BadgeOptions are the caller-supplied rendering options for the page-level
// SVG badge. Mirrors badges.BadgeOptions' Label/Style/MinWidth/Width shape so
// the two badge surfaces stay consistent, but is defined locally to avoid the
// statuspages package depending on badges' check-specific option set.
type BadgeOptions struct {
	Label    string // Custom left-side text (default: page name).
	Style    string // "flat", "flat-square".
	MinWidth int    // 0 = no minimum.
	Width    int    // Alternative width knob; the page badge has no bar/graph
	// rows, so this simply feeds the same single-row stretch as MinWidth
	// (the larger of the two wins) — see badges.Service.GenerateBadge's
	// text-only path for the sibling behavior.
}

// pageBadgeColor maps a page-level rollup status to the badge's fill color.
// The right-side text is the rollup status's own wire value (string(status)) —
// reusing models.PageStatus's vocabulary directly rather than a parallel set
// of string literals, so the badge's text can never drift from the
// summary/full-page JSON. English text in v1 (localization out of scope, per
// spec).
func pageBadgeColor(status models.PageStatus) string {
	switch status {
	case models.PageStatusOperational:
		return badges.ColorGreen
	case models.PageStatusDegraded:
		return badges.ColorYellow
	case models.PageStatusPartial:
		return badges.ColorOrange
	case models.PageStatusDown:
		return badges.ColorRed
	case models.PageStatusMaintenance:
		return badges.ColorBlue
	case models.PageStatusUnknown:
		return badges.ColorGray
	default:
		return badges.ColorGray
	}
}

// GenerateBadge renders the page-level SVG badge for a status page (spec
// 2026-08-08-07): a shields.io-style "page name | rollup status" badge for
// embedding in READMEs, wikis, or email footers. It resolves through
// ViewStatusPageSummary, so it applies the IDENTICAL visibility gate
// (disabled/non-public → ErrStatusPageNotFound) and the same
// models.RollupPageStatus rollup as the summary endpoint and the full status
// page — a badge that disagreed with either would be worse than no badge.
// Rendering itself reuses badges.GenerateSVG/ComposeBadgeSVG rather than a
// second SVG renderer.
func (s *Service) GenerateBadge(ctx context.Context, orgSlug, slug string, opts BadgeOptions) (Badge, error) {
	// withAvailability=false: a badge is "name | status" and has nowhere to put
	// a percentage, so it must not pay for one.
	summary, err := s.viewStatusPageSummary(ctx, orgSlug, slug, false)
	if err != nil {
		return Badge{}, err
	}

	label := opts.Label
	if label == "" {
		label = summary.PageName
	}

	style := opts.Style
	if style == "" {
		style = "flat"
	}

	minWidth := opts.MinWidth
	if opts.Width > minWidth {
		minWidth = opts.Width
	}

	value := string(summary.Status)
	color := pageBadgeColor(summary.Status)

	return Badge{
		SVG:        badges.GenerateSVG(label, value, color, style, minWidth),
		Visibility: summary.Visibility,
	}, nil
}

// --- Availability enrichment ---

// statusPagePeriodInfo returns the bucket period type, the number of buckets,
// and the bucket duration for a status-page history period. It mirrors the
// badges endpoint's uptimeBarPeriodInfo so the two surfaces bucket identically:
// 24h → (hour, 24, 1h); 7d/30d/90d → (day, N, 24h). An unknown value defaults
// to 90 daily buckets.
func statusPagePeriodInfo(period models.StatusPagePeriod) (string, int, time.Duration) {
	switch period {
	case models.StatusPagePeriod24h:
		return models.PeriodTypeHour, 24, time.Hour
	case models.StatusPagePeriod7d:
		return models.PeriodTypeDay, 7, 24 * time.Hour
	case models.StatusPagePeriod30d:
		return models.PeriodTypeDay, 30, 24 * time.Hour
	case models.StatusPagePeriod90d:
		return models.PeriodTypeDay, 90, 24 * time.Hour
	default:
		return models.PeriodTypeDay, 90, 24 * time.Hour
	}
}

// pagePeriod resolves a page's effective history period. It prefers the
// history_period enum; for legacy rows whose column is empty or invalid it
// falls back to mapping history_days.
func pagePeriod(page *models.StatusPage) models.StatusPagePeriod {
	p := models.StatusPagePeriod(page.HistoryPeriod)
	if p.Valid() {
		return p
	}

	return models.PeriodFromDays(page.HistoryDays)
}

// resourceMembers is the expansion of every resource on a page into the check
// UIDs whose results back it: one UID for a check resource, and the group's
// enabled non-deleted members for a group resource (spec 2026-08-01-03). It is
// keyed by resource UID.
type resourceMembers map[string][]string

// expandResourceMembers builds the resource → member check UIDs map and the
// deduplicated union of every check UID involved, so the whole page still costs
// exactly ONE uptimebar.BucketAvailability query. A group whose members can't
// be listed simply expands to nothing and renders as "no data" rather than
// failing the page.
func (s *Service) expandResourceMembers(
	ctx context.Context, orgUID string, sections []StatusPageSectionResponse,
) (resourceMembers, []string) {
	members := make(resourceMembers)
	seen := make(map[string]struct{})

	var union []string

	add := func(uid string) {
		if _, dup := seen[uid]; dup {
			return
		}

		seen[uid] = struct{}{}
		union = append(union, uid)
	}

	for i := range sections {
		for j := range sections[i].Resources {
			resource := &sections[i].Resources[j]

			switch {
			case resource.aggregate:
				// From the members table, loaded with the page: an aggregate
				// merges its members' availability exactly like a group.
				members[resource.UID] = resource.aggregateMembers

				for _, uid := range resource.aggregateMembers {
					add(uid)
				}
			case resource.CheckGroupUID != nil:
				uids, err := s.db.ListCheckUIDsByGroup(ctx, orgUID, *resource.CheckGroupUID)
				if err != nil {
					logLoadFailure(ctx, slog.LevelError, "Failed to list check group members for status page",
						err, "orgUID", orgUID, "checkGroupUID", *resource.CheckGroupUID)

					continue
				}

				members[resource.UID] = uids

				for _, uid := range uids {
					add(uid)
				}
			case resource.CheckUID != nil:
				members[resource.UID] = []string{*resource.CheckUID}

				add(*resource.CheckUID)
			}
		}
	}

	return members, union
}

// mergeBuckets sums the per-bucket stats of several checks into one series.
// Summing Up and Total (rather than averaging percentages) is exactly the
// weighted average the single-check path already computes — sum of successful
// over sum of total — so a group and a check share one formula. A member with
// no rows in a bucket contributes nothing to that bucket, which is not the same
// as contributing zero.
func mergeBuckets(
	bucketsByCheck map[string]map[time.Time]uptimebar.BucketStats, checkUIDs []string,
) map[time.Time]uptimebar.BucketStats {
	if len(checkUIDs) == 1 {
		return bucketsByCheck[checkUIDs[0]]
	}

	merged := make(map[time.Time]uptimebar.BucketStats)

	for _, checkUID := range checkUIDs {
		byBucket := bucketsByCheck[checkUID]
		for bucket := range byBucket {
			stats := byBucket[bucket]
			acc := merged[bucket]
			acc.Add(stats)
			merged[bucket] = acc
		}
	}

	return merged
}

func (s *Service) enrichWithAvailability(
	ctx context.Context, orgUID string, page *models.StatusPage, sections []StatusPageSectionResponse,
) {
	members, checkUIDs := s.expandResourceMembers(ctx, orgUID, sections)

	if len(checkUIDs) == 0 {
		return
	}

	// 24h renders 24 hourly buckets — a separate code path from the daily mode,
	// mirroring the badges period=24h hourly bucketing.
	if pagePeriod(page).IsHourly() {
		s.enrichHourly(ctx, orgUID, page, sections, members, checkUIDs)

		return
	}

	// Bucket daily availability from the shared raw+hour+day union, exactly like
	// the badge: every day with any row (raw OR rollup) is filled, so a recent day
	// whose raw rows haven't been rolled up yet no longer reads "No data".
	// historyStart matches the loop in buildAvailabilityData: the oldest of the
	// HistoryDays buckets is (HistoryDays-1) days before today (UTC midnight).
	now := time.Now().UTC()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	// Clamped, never the raw column: a stored value near the int32 maximum
	// used to size the allocation in buildAvailabilityData (spec 2026-11-16-01).
	historyDays := ClampHistoryDays(page.HistoryDays)
	historyStart := todayStart.AddDate(0, 0, -(historyDays - 1))

	hints := s.uptimebarHints(ctx)

	bucketsByCheck, err := uptimebar.BucketAvailability(
		ctx, s.db, orgUID, checkUIDs, 24*time.Hour, historyStart, historyDays,
		hints,
	)
	if err != nil {
		return
	}

	// The response-time series is bounded to the SAME window the availability
	// bar renders — the page's HistoryDays — so a chart advertising
	// "the last 30 days" cannot carry 80 days of another region's rollups
	// (spec 2026-09-21-03 A.1).
	recentByCheck := s.fetchRecentResults(ctx, orgUID, checkUIDs, page.ShowResponseTime, historyStart, hints)

	// Build availability data for each resource
	period := string(pagePeriod(page))
	upThreshold, degradedThreshold := page.Settings.EffectiveThresholds()
	excludeMaintenance := page.Settings.EffectiveExcludeMaintenance()

	memberChecks := s.memberChecks(ctx, orgUID, checkUIDs)

	for i := range sections {
		for j := range sections[i].Resources {
			resource := &sections[i].Resources[j]
			memberUIDs := members[resource.UID]
			merged := mergeBuckets(bucketsByCheck, memberUIDs)
			availData := buildAvailabilityData(
				merged, resourceRecentResults(recentByCheck, resource, memberUIDs),
				todayStart, historyDays, page.ShowAvailability, page.ShowResponseTime,
				upThreshold, degradedThreshold, excludeMaintenance,
			)
			applyCoverage(availData, bucketsByCheck, 24*time.Hour, pickChecks(memberChecks, memberUIDs), now)
			availData.Period = period
			availData.BucketUnit = models.PeriodTypeDay
			resource.Availability = availData
		}
	}
}

// meanResourceAvailability is the PAGE-level uptime number (spec
// 2026-08-29-08): the arithmetic mean of the per-resource
// `overallAvailabilityPct` values already computed for this page's history
// period.
//
// The mean, not a time-weighted union of every probe. Both are defensible; the
// mean wins on the one property that matters for a number printed a meter high
// on an office wall — a reader can verify it. Every per-resource percentage is
// on the page directly under it, and their average is a sum a person can do in
// their head. A union ("any resource down = the page is down") is stricter and
// arguably truer to how customers experience an outage, but it cannot be
// reconciled with the rows above it without explaining probe weighting, so it
// would read as a number that disagrees with the page it sits on. The docs
// (web/docs/docs/features/status-page-tv-mode.md) state the definition.
//
// Resources with NO data are EXCLUDED rather than counted as 0 % or 100 %:
// a check that has never reported is not an outage, and it is not perfect
// uptime either. Returns nil when nothing has data — the caller omits the
// field, and the board shows no number rather than a confident lie.
func meanResourceAvailability(sections []StatusPageSectionResponse) *float64 {
	var (
		sum   float64
		count int
	)

	for i := range sections {
		for j := range sections[i].Resources {
			avail := sections[i].Resources[j].Availability
			if avail == nil || avail.OverallAvailabilityPct == nil {
				continue
			}

			sum += *avail.OverallAvailabilityPct
			count++
		}
	}

	if count == 0 {
		return nil
	}

	mean := sum / float64(count)

	return &mean
}

// resourceRecentResults returns the per-region response-time results for a
// resource, keyed by region ("" for a NULL/legacy region).
//
// A GROUP resource gets NO series: interleaving several members' p95 points
// into one chart produces a meaningless plot, and it would publish per-member
// latency — the one thing a group component exists to hide. The aggregated
// availability bar is the group's public performance surface (spec
// 2026-08-01-03). An AGGREGATE gets none either, even with a single member
// (spec 2026-12-06-02): that member's response times would leak.
func resourceRecentResults(
	recentByCheck map[string]map[string][]*models.Result, resource *StatusPageResourceResponse, memberUIDs []string,
) map[string][]*models.Result {
	if resource.CheckGroupUID != nil || resource.aggregate || len(memberUIDs) != 1 {
		return nil
	}

	return recentByCheck[memberUIDs[0]]
}

// regionFanoutCap generously bounds the number of distinct regions
// fetchRecentResults assumes for a check whose own region set it cannot see.
// Real deployments run a handful of regions (2-5 is typical for a multi-region
// check); it is generous enough never to bite under a realistic topology, the
// same reasoning uptimebar's row caps used before spec 2026-09-22-05 removed
// them by folding buckets in the database instead.
//
// It used to multiply a GLOBAL row limit (responseTimeLimit x regionFanoutCap x
// len(checkUIDs) = 40 000 rows for a 20-check page, ~85 % of them discarded).
// It is now only the per-check fallback for an unknown region set: per-check
// isolation comes from the query shape itself (spec 2026-08-22-05).
const regionFanoutCap = 20

// responseTimeLimit is the number of points the response-time chart keeps per
// (check, region) pair.
const responseTimeLimit = 100

// responseTimeRollupSpan is how far back the ROLLUP branch reads:
// responseTimeLimit day-buckets, doubled for slack. That is the widest window
// the chart can meaningfully render — 100 points at the coarsest tier a status
// page has any business plotting — and it reaches comfortably past the default
// day-rollup retention (2 months), so the `month` tier still contributes the
// 60-200 day band rather than being requested and never matched.
//
// Rollups are cheap to bound generously: one row per bucket per tier per
// region, against raw's one row per probe. The raw branch is the expensive one
// and is clamped to actual raw retention instead (see uptimebar.RawTierStart).
const responseTimeRollupSpan = 2 * responseTimeLimit * 24 * time.Hour

// responseTimeRollupTiers is the ROLLUP half of the fetch. It names every
// aggregated tier and NO raw tier, which is what lets the whole branch ride
// results_aggregated_idx (partial on period_type != 'raw').
//
// The tiers matter for real pages, not just for completeness: the per-(check,
// region) budget is 100 points, so a 1-minute check fills it from ~100 minutes
// of raw, but a 1-hour check needs 100 hours — past the 24 h raw retention, so
// those points exist ONLY as hour rollups. Dropping this branch would silently
// empty the chart for every slow check.
func responseTimeRollupTiers() []string {
	return []string{models.PeriodTypeHour, models.PeriodTypeDay, models.PeriodTypeMonth}
}

// fetchRecentResults loads the last responseTimeLimit results per
// (check, region) pair for the response-time chart, newest first. Returns an
// empty map when the response-time chart is disabled. The region key is "" for
// a NULL/legacy region (spec 2026-08-14-04 — that budget is per region, so a
// check running in N regions gets 100 points each, not 100/N).
//
// windowStart is the page's own history window (the same span the availability
// bar renders — todayStart − (HistoryDays−1) for a daily page, the 24 hourly
// buckets' start for a 24h page, spec 2026-09-21-03). A zero windowStart means
// unbounded: the rollup branch falls back to the full responseTimeRollupSpan
// and the trim keeps the newest responseTimeLimit rows per region, exactly as
// before the window existed (the parity tests drive that path).
//
// A WINDOWED fetch issues TWO reads, one per tier, and they are deliberately
// different shapes (spec 2026-09-22-06):
//
//   - the ROLLUP tier is a row fetch (RecentResultsPerCheck), because a rollup row
//     already IS one chart point — one bucket per tier per region;
//   - the SEAM (raw) tier is an AGGREGATE (AggregateResponseTimeBins): one row per
//     (check, region, bin), with a p95 over the bin. Fetched as rows it was ~1 337
//     probes per check — 292 843 on a 200-check, 7-day page — of which the trim
//     kept roughly one in ninety and plotted them as individual probes.
//
// An UNBOUNDED fetch (zero windowStart) keeps the single row query with both
// tiers: with no window there is no span to size a bin from, and that path's
// contract is about rows.
//
// Both reads are tier-aligned and time-bounded, on the same side-of-the-split
// reasoning (spec 2026-08-22-05). What all of this replaced had neither a
// period-type filter nor a time bound, so no index on `results` was eligible and
// every public page view cost a sequential scan of the largest table in the
// system plus an external merge sort to disk.
//
// hints carries the org's LIVE raw retention, resolved once per request through
// systemconfig by the caller's uptimebarHints. It must not be re-derived from
// cfg.Aggregation.RetentionRaw here: the Aggregation settings tab writes
// performance.* DB parameters that never reach the koanf struct, so a koanf
// reader clamping to 24 h while the job keeps 168 h would silently drop six
// days of raw rows that no rollup covers yet.
func (s *Service) fetchRecentResults(
	ctx context.Context, orgUID string, checkUIDs []string, showResponseTime bool,
	windowStart time.Time, hints uptimebar.Hints,
) map[string]map[string][]*models.Result {
	recentByCheck := make(map[string]map[string][]*models.Result)

	if !showResponseTime || len(checkUIDs) == 0 {
		return recentByCheck
	}

	now := time.Now().UTC()

	// The window is the page's own history span, hard-capped at
	// responseTimeRollupSpan so an absurd HistoryDays cannot reintroduce an
	// unbounded fetch (spec 2026-09-21-03 A.1). Zero keeps its sentinel
	// meaning ("unbounded — legacy trim") all the way to the trim; the rollup
	// branch then reads the full flat span.
	rollupSince := now.Add(-responseTimeRollupSpan)
	if !windowStart.IsZero() {
		if windowStart.Before(rollupSince) {
			windowStart = rollupSince
		}

		rollupSince = windowStart
	}

	// The raw clamp, from the same resolved retention every other raw-tier
	// reader uses: raw older than this has been rolled up and deleted, so a
	// wider bound only widens the index descent — and a NARROWER one would open
	// a gap between the newest hour rollup and the seam.
	rawSince := uptimebar.RawTierStart(rollupSince, now, hints.RetentionRawHours)

	tiers := []models.RecentResultsTier{
		{PeriodTypes: responseTimeRollupTiers(), Since: rollupSince},
	}

	// The UNBOUNDED path (zero windowStart — the legacy behavior the parity
	// tests drive) keeps fetching raw ROWS: with no window there is no span to
	// size a seam bin from, and that path's contract is "the newest
	// responseTimeLimit rows per region", which is a statement about rows.
	if windowStart.IsZero() {
		tiers = append(tiers, models.RecentResultsTier{
			PeriodTypes: []string{models.PeriodTypeRaw},
			Since:       rawSince,
		})
	}

	filter := &models.RecentResultsPerCheckFilter{
		OrganizationUID:      orgUID,
		CheckUIDs:            checkUIDs,
		Tiers:                tiers,
		PerCheckLimits:       s.responseTimeBudgets(ctx, orgUID, checkUIDs, windowStart, now),
		DefaultPerCheckLimit: responseTimeLimit * regionFanoutCap,
	}

	rows, err := s.db.RecentResultsPerCheck(sloghook.WithCallsite(ctx, "statuspages.recent_results"), filter)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to load status page response-time results",
			err, "orgUID", orgUID, "checks", len(checkUIDs))

		return recentByCheck
	}

	if !windowStart.IsZero() {
		rows = append(rows, s.fetchResponseTimeSeam(ctx, orgUID, checkUIDs, rawSince, now.Sub(windowStart))...)
	}

	for _, result := range rows {
		regionKey := ""
		if result.Region != nil {
			regionKey = *result.Region
		}

		byRegion := recentByCheck[result.CheckUID]
		if byRegion == nil {
			byRegion = make(map[string][]*models.Result)
			recentByCheck[result.CheckUID] = byRegion
		}

		byRegion[regionKey] = append(byRegion[regionKey], result)
	}

	trimResponseTimeSeries(recentByCheck, windowStart, now, hints.RetentionRawHours)

	return recentByCheck
}

// seamBinWidth picks the raw seam's bin width so the seam alone never exceeds
// the point budget, never goes below the probe period floor, and never gets
// coarser than the hour tier it sits next to.
//
// The ideal is windowSpan / responseTimeLimit — one bin per point the chart can
// hold — rounded UP to the next step of a fixed ladder, so the width is always a
// round, human-readable interval a tooltip can name. Then clamped to
// [1 min, 1 h]:
//
//   - 1 minute is the floor because it is the finest check period the product
//     schedules; a narrower bin would hold one probe and buy nothing over the
//     row fetch this replaces;
//   - 1 hour is the ceiling because the seam sits immediately next to the HOUR
//     rollups on the same chart. A coarser seam would make the recent end of the
//     series less detailed than its middle, which reads as the chart degrading
//     as data gets fresher.
//
// 24 h page → 15 min (~96 seam points, and the raw retention default is 24 h so
// the seam is the whole window). 7, 30 and 90 day pages → 1 h, where the seam is
// the newest ~26 h and the hour rollups continue at the same resolution.
func seamBinWidth(windowSpan time.Duration) time.Duration {
	steps := []time.Duration{
		time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute,
		15 * time.Minute, 30 * time.Minute, time.Hour,
	}

	ideal := windowSpan / responseTimeLimit

	for _, step := range steps {
		if step >= ideal {
			return step
		}
	}

	return time.Hour
}

// fetchResponseTimeSeam loads the seam half of the response-time series: the raw
// probes newer than the rollups, pre-folded by the database into one point per
// (check, region, bin), and materialized as in-memory models.PeriodTypeSeam rows
// so the trim and the point builder downstream keep working on one []*Result.
//
// This is the spec's whole point. The seam used to be fetched as ROWS — ~1 337
// raw probes per check on a 7-day page, 292 843 for a 200-check one — of which
// subsampleRows kept about one in ninety and plotted them as if they were
// representative. A probe picked every ninety minutes is not a response-time
// series. Each bin is now a p95 over every probe in it, which is the same kind of
// number the hour rollup beside it carries and the same kind of number the hour
// rollup that eventually REPLACES it will carry.
//
// A failed fetch degrades to "no seam" rather than to no chart: the rollup tier
// has already been read and still renders the older part of the window.
func (s *Service) fetchResponseTimeSeam(
	ctx context.Context, orgUID string, checkUIDs []string, since time.Time, windowSpan time.Duration,
) []*models.Result {
	bins, err := s.db.AggregateResponseTimeBins(
		sloghook.WithCallsite(ctx, "statuspages.response_time_seam"),
		&models.ResponseTimeBinFilter{
			OrganizationUID: orgUID,
			CheckUIDs:       checkUIDs,
			Since:           since,
			BinDuration:     seamBinWidth(windowSpan),
		})
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to load status page response-time seam bins",
			err, "orgUID", orgUID, "checks", len(checkUIDs))

		return nil
	}

	rows := make([]*models.Result, 0, len(bins))

	for i := range bins {
		rows = append(rows, seamResult(&bins[i]))
	}

	return rows
}

// seamResult lifts one database-computed bin into the in-memory Result the rest
// of the response-time path speaks. It is the seam's counterpart to
// uptimebar.StatsForBucket, and the ONLY translation between the two shapes.
//
// The row is shaped like a ROLLUP, not like a probe, and that is deliberate:
// TotalChecks/SuccessfulChecks carry the bin's counts so
// uptimebar.StatsForResult's accumulateAgg folds it exactly as it folds an hour
// row, and DurationP95 is what buildResponseTimeData already prefers over
// Duration. `Duration` stays nil — a bin has no single response time, and filling
// it with the average would hand a fallback to any reader that checked Duration
// first.
//
// PeriodStart is the bin start, like a rollup's period_start, so the point's x
// position is the bin and not the last probe in it. PeriodEnd stays nil: this row
// is never persisted (see models.PeriodTypeSeam) and nothing on the read path
// reads it.
func seamResult(bin *models.ResponseTimeBin) *models.Result {
	status := uptimebar.DominantStatus(bin.StatusCounts)
	totalChecks, successfulChecks := bin.Total, bin.Up
	maintChecks, maintSuccessful := bin.MaintTotal, bin.MaintUp

	row := &models.Result{
		PeriodType:                  models.PeriodTypeSeam,
		CheckUID:                    bin.CheckUID,
		Region:                      bin.Region,
		PeriodStart:                 bin.BinStart,
		TotalChecks:                 &totalChecks,
		SuccessfulChecks:            &successfulChecks,
		MaintenanceChecks:           &maintChecks,
		MaintenanceSuccessfulChecks: &maintSuccessful,
		DurationP95:                 bin.DurationP95,
		DurationAvg:                 bin.DurationAvg,
		DurationMin:                 bin.DurationMin,
		DurationMax:                 bin.DurationMax,
	}

	// A bin with no countable probe at all has no status to report; leaving it
	// nil is what makes buildResponseTimeData render the point as "no data"
	// rather than inventing one.
	if status != 0 {
		row.Status = &status
	}

	return row
}

// isFineResponseTimeTier reports whether a row belongs to the FINE end of the
// response-time series: a raw probe or a seam bin. Both sort ahead of a rollup on
// a period_start tie and both draw from the same tier budget, because the seam IS
// the raw tier — the same probes, folded in the database instead of in Go.
func isFineResponseTimeTier(periodType string) bool {
	return periodType == models.PeriodTypeRaw || periodType == models.PeriodTypeSeam
}

// sortResponseTimeRows is the total order shared by every trim path: newest
// period_start first, preferring the FINER tier on a tie, then uid DESC.
//
// Raw and rollups are disjoint by construction — the aggregation job compacts a
// bucket and deletes its source raw rows in one transaction — so in practice
// raw simply occupies the recent end and rollups fill the older tail. The
// raw-wins tie-break only matters while the aggregation job is mid-rollup, and
// it resolves that window in favor of the more precise row.
//
// A third, final rung breaks ties between two ROLLUP points that share a
// period_start — e.g. the hour bucket at midnight and the day bucket for that
// same day, which happens daily (all three tiers collide at a month
// boundary). Without it, sort.SliceStable falls back to whatever order the DB
// happened to return, which is nondeterministic. uid DESC restores the
// determinism the pre-2026-08-22-05 query guaranteed
// (ORDER BY period_start DESC, uid DESC), so it stays total (UIDs are unique)
// without disturbing the raw-wins rung above it.
func sortResponseTimeRows(rows []*models.Result) {
	sort.SliceStable(rows, func(i, j int) bool {
		if !rows[i].PeriodStart.Equal(rows[j].PeriodStart) {
			return rows[i].PeriodStart.After(rows[j].PeriodStart)
		}

		iFine := isFineResponseTimeTier(rows[i].PeriodType)
		jFine := isFineResponseTimeTier(rows[j].PeriodType)

		if iFine != jFine {
			return iFine
		}

		return rows[i].UID > rows[j].UID // uid DESC — matches the pre-2026-08-22-05 query
	})
}

// trimResponseTimeSeries merges the two tier branches into one per-(check,
// region) series.
//
// Unbounded (zero windowStart): newest-responseTimeLimit rows per region,
// exactly the pre-window behavior.
//
// Windowed (spec 2026-09-21-03): the series is bounded to the page's own
// history window AND spread across it. Taking the newest 100 rows would hand
// the live region ~100 minutes of raw while a slower one fills the same 100
// from day rollups — the disjoint-in-time chart the spec fixes — so the
// per-region budget is instead split across the tier buckets (raw seam / hour
// rollups / day+month rollups) proportionally to the time span each tier
// covers inside the window, and each bucket is evenly sub-sampled within its
// span (newest and oldest always kept). Every region is subject to the same
// window and the same allocation, which is what makes a live region and a
// dead one comparable on one chart even though day rollups only exist for
// days older than the hour retention.
//
// A region whose series comes out empty — no point inside the window, or no
// point carrying a duration — is DELETED: a region with no in-window signal
// must not appear in the chart's legend at all.
func trimResponseTimeSeries(
	recentByCheck map[string]map[string][]*models.Result, windowStart, now time.Time, retentionRawHours int,
) {
	windowed := !windowStart.IsZero()

	for _, byRegion := range recentByCheck {
		for regionKey, rows := range byRegion {
			sortResponseTimeRows(rows)

			if !windowed {
				if len(rows) > responseTimeLimit {
					rows = rows[:responseTimeLimit]
				}

				byRegion[regionKey] = rows

				continue
			}

			rows = trimWindowedResponseTimeRows(rows, windowStart, now, retentionRawHours)
			if len(rows) == 0 || !responseTimeRowsHaveSignal(rows) {
				delete(byRegion, regionKey)

				continue
			}

			byRegion[regionKey] = rows
		}
	}
}

// responseTimeRowsHaveSignal reports whether any row carries a usable
// duration — the same rule buildResponseTimeData + responseTimePointsHaveSignal
// apply to built points, applied one step earlier so a windowed series made up
// only of lifecycle markers (the check-creation marker's NULL-region bucket,
// possibly carrying a literal 0) never reaches the chart as a phantom region
// series (spec 2026-09-21-03 A.4). The unbounded path keeps the legacy
// behavior: the signal check happens at the series level there, and the parity
// tests pin the raw map shape.
func responseTimeRowsHaveSignal(rows []*models.Result) bool {
	for _, row := range rows {
		duration := row.DurationP95
		if duration == nil {
			duration = row.Duration
		}

		if duration != nil && *duration > 0 {
			return true
		}
	}

	return false
}

// tierBudgetFloor is the smallest number of points a tier with rows inside the
// window keeps, whatever its share of the window's span: a tier whose rows
// cluster at one edge (a region that came back an hour ago) still shows.
const tierBudgetFloor = 8

// responseTimePerRegionBudget sizes the per-REGION row budget the WINDOWED
// fetch's ROLLUP branch may return. It must cover every bucket inside the window
// (one row per bucket per tier: ~25 rows per day — 24 hours + 1 day), or the day
// rollups that anchor the window's old end are truncated away at the database and
// the budget split in trimWindowedResponseTimeRows never sees them.
//
// It used to have to cover a second, much larger appetite: the RAW branch needed
// one row per probe across the whole seam — 1 440 rows for a 1-minute check,
// 8 640 for a 10-second one — because the seam was fetched as rows and had to
// arrive whole before Go could sub-sample it evenly. That is gone (spec
// 2026-09-22-06): the seam is now folded per bin in the database, so it is not
// subject to this budget at all, and neither the check's period nor the raw
// retention is an input here any more. The row cap that bounded the raw appetite
// went with it — the rollup appetite is inherently bounded by
// responseTimeRollupSpan and describes rows that really exist, rather than a
// cadence that could be arbitrarily fast.
//
// A zero windowSpan keeps the legacy budget: the unbounded path trims to the
// newest responseTimeLimit rows anyway, so reading more would only cost I/O.
func responseTimePerRegionBudget(windowSpan time.Duration) int {
	if windowSpan <= 0 {
		return responseTimeLimit
	}

	// ~25 buckets per day, rounded up, plus slack for the month tier and the
	// window's partial first day.
	rollupAppetite := int(math.Ceil(windowSpan.Hours()/24))*25 + 2

	return max(rollupAppetite, responseTimeLimit)
}

// trimWindowedResponseTimeRows spreads one region's in-window rows across the
// window within responseTimeLimit points. rows arrive newest-first.
func trimWindowedResponseTimeRows(
	rows []*models.Result, windowStart, now time.Time, retentionRawHours int,
) []*models.Result {
	if len(rows) == 0 {
		return rows
	}

	windowSpan := now.Sub(windowStart)
	if windowSpan <= 0 {
		return rows[:min(len(rows), responseTimeLimit)]
	}

	// A row outside the window never survives the trim, whatever tier fetched
	// it: the rollup branch's Since already stops at windowStart, and this
	// filter makes the trim enforce the same bound on whatever it is handed
	// (a day rollup whose bucket starts before windowStart is out of the
	// chart's span — spec 2026-09-21-03 A.3).
	inWindow := make([]*models.Result, 0, len(rows))
	for _, row := range rows {
		if !row.PeriodStart.Before(windowStart) && !row.PeriodStart.After(now) {
			inWindow = append(inWindow, row)
		}
	}

	rows = inWindow

	if len(rows) == 0 {
		return nil
	}

	var rawRows, hourRows, dayRows []*models.Result

	for _, row := range rows {
		switch row.PeriodType {
		// The seam is budgeted as the raw tier, because it IS the raw tier: the
		// same probes over the same span, folded per bin in the database instead
		// of streamed into Go. That keeps responseTimeTierBudgets' meaning
		// intact — its raw share is the share of the window the raw clamp covers
		// — and it is why the seam's own budget is now a formality: the
		// aggregate already returns at most one bin per point.
		case models.PeriodTypeRaw, models.PeriodTypeSeam:
			rawRows = append(rawRows, row)
		case models.PeriodTypeHour:
			hourRows = append(hourRows, row)
		default:
			dayRows = append(dayRows, row) // day + month — the coarse tail
		}
	}

	rawBudget, hourBudget, dayBudget := responseTimeTierBudgets(
		windowSpan, rawRows, hourRows, dayRows, now, windowStart, retentionRawHours,
	)

	kept := make([]*models.Result, 0, len(rawRows)+len(hourRows)+len(dayRows))
	kept = append(kept, subsampleRows(rawRows, rawBudget)...)
	kept = append(kept, subsampleRows(hourRows, hourBudget)...)
	kept = append(kept, subsampleRows(dayRows, dayBudget)...)

	// The buckets were sub-sampled independently; restore the shared newest-
	// first order so the series and the client's pivot see one timeline.
	sortResponseTimeRows(kept)

	return kept
}

// responseTimeTierBudgets splits the per-region responseTimeLimit budget
// across the three tier buckets, proportionally to the time span each tier
// covers inside the window — floored, so a thin tier (a region that came back
// an hour ago) still shows, and never above the tier's own row count. The raw
// span is the theoretical seam — now − max(windowStart, now − (retention +
// margin)) — rather than whatever span the returned raw rows happen to cover,
// so a region that stopped probing mid-seam does not lose its seam budget to
// its own silence. If the floored shares overflow the budget, the coarsest
// tier gives points back first: it has the most rows to spare.
func responseTimeTierBudgets(
	windowSpan time.Duration, rawRows, hourRows, dayRows []*models.Result,
	now, windowStart time.Time, retentionRawHours int,
) (int, int, int) {
	limit := responseTimeLimit

	rawSpan := now.Sub(uptimebar.RawTierStart(windowStart, now, retentionRawHours))
	if rawSpan < 0 {
		rawSpan = 0
	}

	// Rollup span is whatever the window has left after the raw seam; the
	// hour/day split inside it comes from the rows each bucket actually covers.
	rollupSpan := max(windowSpan-rawSpan, 0)
	hourSpan, daySpan := tierRowSpan(hourRows), tierRowSpan(dayRows)

	share := func(span, total time.Duration, count int) int {
		if count == 0 {
			return 0
		}

		points := 0
		if total > 0 && span > 0 {
			points = int(math.Round(float64(span) / float64(total) * float64(limit)))
		}

		return min(max(points, tierBudgetFloor), count, limit)
	}

	rawBudget := share(rawSpan, windowSpan, len(rawRows))
	hourBudget := share(hourSpan, rollupSpan, len(hourRows))
	dayBudget := share(daySpan, rollupSpan, len(dayRows))

	if overflow := rawBudget + hourBudget + dayBudget - limit; overflow > 0 {
		// Give back from the coarsest tier first, then the middle one, never
		// below one point while the tier has rows at all.
		dayBudget = max(min(dayBudget, len(dayRows))-overflow, min(1, len(dayRows)))
		if still := rawBudget + hourBudget + dayBudget - limit; still > 0 {
			hourBudget = max(min(hourBudget, len(hourRows))-still, min(1, len(hourRows)))
		}
	}

	return rawBudget, hourBudget, dayBudget
}

// tierRowSpan is the time span a NEWEST-FIRST bucket of rows covers, from its
// newest to its oldest row (0 when the bucket holds fewer than two rows).
func tierRowSpan(rows []*models.Result) time.Duration {
	if len(rows) < 2 {
		return 0
	}

	return rows[0].PeriodStart.Sub(rows[len(rows)-1].PeriodStart)
}

// subsampleRows keeps `keep` rows evenly spaced across a NEWEST-FIRST slice,
// always including the first (newest) and last (oldest) rows, so a tier's
// sub-sample covers the tier's full span. keep >= len(rows) returns the slice
// unchanged.
func subsampleRows(rows []*models.Result, keep int) []*models.Result {
	if keep >= len(rows) {
		return rows
	}

	if keep <= 0 {
		return nil
	}

	out := make([]*models.Result, 0, keep)
	n := len(rows)

	for i := range keep {
		index := i * (n - 1) / (keep - 1)
		out = append(out, rows[index])
	}

	return out
}

// responseTimeBudgets sizes each check's row budget from ITS OWN region
// fan-out: responseTimeLimit points per configured region, plus one region's
// worth of slack for the NULL/legacy region bucket — a check created before
// regions existed carries a NULL region, and so does every check's one-time
// "Check created" lifecycle marker, which would otherwise eat a point out of a
// real region's budget.
//
// The budget has to cover every region at once because the branch is ordered by
// period_start across the whole check, not per region: a 3-region check's
// newest 100 rows would be ~33 points each. It is capped at the regionFanoutCap
// product so a check configured with an absurd region list cannot reintroduce
// an unbounded fetch.
//
// A check with an EMPTY region list gets no entry at all, and so falls back to
// DefaultPerCheckLimit (the pre-fix per-check budget). An empty list does not
// mean "one region": createCheckJobs turns it into ONE region-less job, and
// CheckWorker.resolveResultRegion then stamps that result with the WORKER's own
// region — so a region-less check's rows can carry as many different region
// labels as there are workers that ever claimed it. The fan-out is genuinely
// unknown, and only the generous cap is safe.
//
// That path is rare in production: every check created or patched through the
// API has its regions resolved and PERSISTED
// (checks.Service.CreateCheck -> regions.ResolveRegionsForCheck, which never
// returns an empty list). An empty column means a check written straight to the
// database — fixtures, seeds, very old rows. Same fallback for a check that
// vanished between resource expansion and this lookup, and for a failed lookup
// (every check then uses the default).
//
// The per-region budget itself is window-aware (spec 2026-09-21-03): a windowed
// fetch must be able to pull every rollup bucket in the window
// (responseTimePerRegionBudget), while a zero windowStart keeps the legacy
// responseTimeLimit-per-region sizing the unbounded trim expects. It no longer
// has to cover the raw seam as well — the seam is fetched as bins, outside this
// budget (spec 2026-09-22-06) — which is also why the check's own period is no
// longer an input.
//
// GetChecksByUIDs is still the one query this costs: the budget is per region
// and the multiplier is the check's OWN region fan-out, which only the check row
// carries.
func (s *Service) responseTimeBudgets(
	ctx context.Context, orgUID string, checkUIDs []string,
	windowStart, now time.Time,
) map[string]int {
	checks, err := s.db.GetChecksByUIDs(ctx, orgUID, checkUIDs)
	if err != nil {
		logLoadFailure(ctx, slog.LevelWarn, "Failed to size status page response-time budgets from check regions; "+
			"falling back to the region fan-out cap",
			err, "orgUID", orgUID)

		return nil
	}

	// The window the fetch will actually read, after the hard rollup-span
	// ceiling — mirrors the clamp in fetchRecentResults. A zero windowStart
	// keeps the LEGACY per-region budget: the unbounded path trims to the
	// newest responseTimeLimit rows anyway, so a wider branch budget would
	// only cost I/O.
	windowed := !windowStart.IsZero()

	budgetWindow := windowStart
	if budgetWindow.Before(now.Add(-responseTimeRollupSpan)) {
		budgetWindow = now.Add(-responseTimeRollupSpan)
	}

	windowSpan := now.Sub(budgetWindow)

	budgets := make(map[string]int, len(checkUIDs))

	for _, checkUID := range checkUIDs {
		check := checks[checkUID]
		if check == nil || len(check.Regions) == 0 {
			continue
		}

		perRegion := responseTimeLimit
		if windowed {
			perRegion = responseTimePerRegionBudget(windowSpan)
		}

		budgets[checkUID] = perRegion * min(len(check.Regions)+1, regionFanoutCap)
	}

	return budgets
}

// hourlyBucketCount is the number of hourly buckets the 24h view renders.
const hourlyBucketCount = 24

// enrichHourly populates each resource's availability with 24 hourly buckets for
// the 24h period, bucketed from the shared raw+hour+day union (uptimebar) exactly
// like the badges period=24h path. A past hour with raw-only data (the raw→hour
// rollup lags by RetentionRaw) is filled from raw rather than reading "No data".
func (s *Service) enrichHourly(
	ctx context.Context, orgUID string, page *models.StatusPage,
	sections []StatusPageSectionResponse, members resourceMembers, checkUIDs []string,
) {
	now := time.Now().UTC()
	// The newest of the 24 buckets is the current, in-progress hour; the oldest is
	// 23 hours earlier. -(n-1) keeps the current hour inside the window.
	bucketStart := now.Truncate(time.Hour).Add(-time.Duration(hourlyBucketCount-1) * time.Hour)

	hints := s.uptimebarHints(ctx)

	bucketsByCheck, err := uptimebar.BucketAvailability(
		ctx, s.db, orgUID, checkUIDs, time.Hour, bucketStart, hourlyBucketCount,
		hints,
	)
	if err != nil {
		return
	}

	recentByCheck := s.fetchRecentResults(ctx, orgUID, checkUIDs, page.ShowResponseTime, bucketStart, hints)
	upThreshold, degradedThreshold := page.Settings.EffectiveThresholds()
	excludeMaintenance := page.Settings.EffectiveExcludeMaintenance()

	memberChecks := s.memberChecks(ctx, orgUID, checkUIDs)

	for i := range sections {
		for j := range sections[i].Resources {
			resource := &sections[i].Resources[j]
			memberUIDs := members[resource.UID]
			merged := mergeBuckets(bucketsByCheck, memberUIDs)
			availData := buildHourlyAvailabilityData(
				merged,
				resourceRecentResults(recentByCheck, resource, memberUIDs), bucketStart,
				page.ShowAvailability, page.ShowResponseTime,
				upThreshold, degradedThreshold, excludeMaintenance,
			)
			applyCoverage(availData, bucketsByCheck, time.Hour, pickChecks(memberChecks, memberUIDs), now)
			availData.Period = string(models.StatusPagePeriod24h)
			availData.BucketUnit = models.PeriodTypeHour
			resource.Availability = availData
		}
	}
}

// memberChecks loads every check behind the page's resources in one query, for
// the per-bucket expected-probe count. A failure only costs the coverage
// figure: the page still renders.
func (s *Service) memberChecks(ctx context.Context, orgUID string, checkUIDs []string) map[string]*models.Check {
	checks, err := s.db.GetChecksByUIDs(ctx, orgUID, checkUIDs)
	if err != nil {
		logLoadFailure(ctx, slog.LevelWarn, "Failed to load checks for status page coverage", err)

		return nil
	}

	return checks
}

// pickChecks selects one resource's member checks.
func pickChecks(byUID map[string]*models.Check, uids []string) []*models.Check {
	out := make([]*models.Check, 0, len(uids))

	for _, uid := range uids {
		if check, ok := byUID[uid]; ok {
			out = append(out, check)
		}
	}

	return out
}

// applyCoverage stamps every availability point with how much of its bucket
// was actually measured, by the same region-independent rule as the check's
// Availability card and the SLO budgets (spec 2026-11-08-05): per member
// check, the bucket is measured in proportion to min(results, ceil(bucket
// length / period)) with no region multiplier, so a check whose region set
// changed, or whose second region went dark, still reads fully measured as
// long as some region reported every period. Members are tallied separately
// and summed, so one busy member cannot hide a silent one. Kept out of
// uptimebar.BucketStats on purpose: that struct is passed by value on every
// read path and is size-capped.
func applyCoverage(
	data *ResourceAvailabilityData, bucketsByCheck map[string]map[time.Time]uptimebar.BucketStats,
	bucketLen time.Duration, checks []*models.Check, now time.Time,
) {
	if data == nil || len(checks) == 0 {
		return
	}

	for i := range data.DailyAvailability {
		point := &data.DailyAvailability[i]

		start, err := time.Parse(time.RFC3339, point.Time)
		if err != nil {
			continue
		}

		var tally models.CoverageTally

		for _, check := range checks {
			periods := check.ExpectedPeriodsBetween(start, start.Add(bucketLen), now)
			tally.AddExpected(periods)
			tally.AddBucket(bucketsByCheck[check.UID][start.UTC()].Total, periods)
		}

		if coverage, ok := tally.Coverage(); ok {
			pct := coverage * 100
			point.CoveragePct = &pct
		}
	}
}

// buildHourlyAvailabilityData builds the 24 hourly availability points anchored
// on bucketStart (oldest → newest, newest = current hour) from per-bucket stats.
// Buckets absent from byBucket (no rows) get status "noData". The overall
// weighted average matches the daily path.
func buildHourlyAvailabilityData(
	byBucket map[time.Time]uptimebar.BucketStats, recentResultsByRegion map[string][]*models.Result,
	bucketStart time.Time,
	showAvailability, showResponseTime bool, upThreshold, degradedThreshold float64,
	excludeMaintenance bool,
) *ResourceAvailabilityData {
	data := &ResourceAvailabilityData{}

	if showAvailability {
		points := make([]AvailabilityPoint, 0, hourlyBucketCount)

		var (
			totalWeightedAvail float64
			totalChecksSum     int
		)

		for i := range hourlyBucketCount {
			bucket := bucketStart.Add(time.Duration(i) * time.Hour)

			point := AvailabilityPoint{
				Date:   bucket.Format("2006-01-02"),
				Time:   bucket.Format(time.RFC3339),
				Status: statusNoData,
			}

			if stats, ok := byBucket[bucket]; ok {
				weighted, total := fillAvailabilityPoint(
					&point, stats, upThreshold, degradedThreshold, excludeMaintenance)
				totalWeightedAvail += weighted
				totalChecksSum += total
			}

			points = append(points, point)
		}

		data.DailyAvailability = points

		if totalChecksSum > 0 {
			overall := totalWeightedAvail / float64(totalChecksSum)
			data.OverallAvailabilityPct = &overall
		}
	}

	if showResponseTime {
		data.ResponseTimeSeries = buildResponseTimeSeries(
			recentResultsByRegion, upThreshold, degradedThreshold, excludeMaintenance)
	}

	return data
}

// buildAvailabilityData builds the daily availability points over the history
// window (oldest → newest, newest = today) from per-bucket stats keyed by the
// day's UTC-midnight start. Buckets absent from byBucket (no rows) get status
// "noData". todayStart is the UTC-midnight of the current day; the window's
// oldest bucket is (historyDays-1) days earlier, matching the BucketAvailability
// call in enrichWithAvailability.
func buildAvailabilityData(
	byBucket map[time.Time]uptimebar.BucketStats, recentResultsByRegion map[string][]*models.Result,
	todayStart time.Time, historyDays int, showAvailability, showResponseTime bool,
	upThreshold, degradedThreshold float64, excludeMaintenance bool,
) *ResourceAvailabilityData {
	data := &ResourceAvailabilityData{}
	historyDays = ClampHistoryDays(historyDays)

	if showAvailability {
		daily := make([]AvailabilityPoint, 0, historyDays)

		var totalWeightedAvail float64

		var totalChecksSum int

		for dayOffset := historyDays - 1; dayOffset >= 0; dayOffset-- {
			day := todayStart.AddDate(0, 0, -dayOffset)
			dateStr := day.Format("2006-01-02")

			point := AvailabilityPoint{
				Date:   dateStr,
				Time:   day.Format(time.RFC3339),
				Status: statusNoData,
			}

			if stats, ok := byBucket[day]; ok {
				weighted, total := fillAvailabilityPoint(
					&point, stats, upThreshold, degradedThreshold, excludeMaintenance)
				totalWeightedAvail += weighted
				totalChecksSum += total
			}

			daily = append(daily, point)
		}

		data.DailyAvailability = daily

		if totalChecksSum > 0 {
			overall := totalWeightedAvail / float64(totalChecksSum)
			data.OverallAvailabilityPct = &overall
		}
	}

	if showResponseTime {
		data.ResponseTimeSeries = buildResponseTimeSeries(
			recentResultsByRegion, upThreshold, degradedThreshold, excludeMaintenance)
	}

	return data
}

// buildResponseTimeSeries groups a resource's recent results into one series
// per region (spec 2026-08-14-04), replacing the old single-series flattening
// that interleaved every region's points. Region keys are sorted so the
// output order is stable; the empty-string key (NULL/legacy region) sorts
// first automatically and needs no special-casing.
//
// A region group with NO real duration signal at all is dropped entirely —
// this matters because every check gets one lifecycle "created" marker result
// (CreateCheck) with no region and no duration. Pre-region-splitting, that
// marker was harmless: one more null-duration entry lost in a single combined
// list. Post-splitting it would otherwise manufacture a phantom one-point
// "unknown region" series (and legend entry) for every single-region check. A
// region group that mixes the marker with real data keeps it, exactly as the
// old single-series behavior always did.
func buildResponseTimeSeries(
	recentResultsByRegion map[string][]*models.Result, upThreshold, degradedThreshold float64,
	excludeMaintenance bool,
) []ResponseTimeSeries {
	if len(recentResultsByRegion) == 0 {
		return nil
	}

	regionKeys := make([]string, 0, len(recentResultsByRegion))
	for key := range recentResultsByRegion {
		regionKeys = append(regionKeys, key)
	}

	sort.Strings(regionKeys)

	series := make([]ResponseTimeSeries, 0, len(regionKeys))

	for _, key := range regionKeys {
		points := buildResponseTimeData(
			recentResultsByRegion[key], upThreshold, degradedThreshold, excludeMaintenance)
		if !responseTimePointsHaveSignal(points) {
			continue
		}

		var region *string
		if key != "" {
			regionValue := key
			region = &regionValue
		}

		series = append(series, ResponseTimeSeries{Region: region, Points: points})
	}

	if len(series) == 0 {
		return nil
	}

	return series
}

// responseTimePointsHaveSignal reports whether at least one point carries a
// real duration — false for a region group made up entirely of lifecycle
// markers (e.g. the check-creation "created" result) or other durationless
// rows. A literal 0 counts as no signal too: a response time of exactly
// 0 ms is what a marker with a zeroed duration column looks like after the
// point builder, and a one-point 0 ms "series" is the phantom the chart must
// never render (spec 2026-09-21-03 A.4).
func responseTimePointsHaveSignal(points []ResponseTimePoint) bool {
	for i := range points {
		if points[i].DurationP95 != nil && *points[i].DurationP95 > 0 {
			return true
		}
	}

	return false
}

func buildResponseTimeData(
	recentResults []*models.Result, upThreshold, degradedThreshold float64, excludeMaintenance bool,
) []ResponseTimePoint {
	rtData := make([]ResponseTimePoint, 0, len(recentResults))

	for _, recentResult := range recentResults {
		var duration *float32
		if recentResult.DurationP95 != nil {
			duration = recentResult.DurationP95
		} else if recentResult.Duration != nil {
			duration = recentResult.Duration
		}

		var statusStr string
		if recentResult.Status != nil {
			statusStr = strings.ToLower(models.StatusToString(*recentResult.Status))
		}

		// A lifecycle marker (created/running, or the reaper's abandoned
		// attempt) carries no duration signal even when a literal 0 leaked
		// into the row — spec 2026-09-21-03 A.4. Left alone, one NULL-region
		// 0 ms marker would survive responseTimePointsHaveSignal and
		// manufacture a phantom one-point "unknown region" series.
		if recentResult.Status != nil &&
			models.ResultStatus(*recentResult.Status).ExcludedFromAvailability() {
			duration = nil
		}

		// The canonical fold, never a local status count: lifecycle markers and
		// abandoned attempts leave both numerator and denominator alone, and
		// warning counts as up.
		stats := uptimebar.StatsForResult(recentResult)

		// On a page that excludes maintenance (spec 2026-12-08-06) the counts
		// the strip shows are the ones left once the maintenance probes are
		// removed, and the maintenance subset travels alongside so the client
		// can classify a merged multi-region slot by the same rule. The page's
		// own setting is its uptimebar.Policy (spec 2026-12-10-01).
		policy := uptimebar.Policy{ExcludeMaintenance: excludeMaintenance}

		var maintTotal, maintFailures int
		if policy.ExcludeMaintenance {
			maintTotal, maintFailures = stats.MaintenanceCounts()
		}

		stats, availabilityStatus := policy.Classify(stats, upThreshold, degradedThreshold)

		point := ResponseTimePoint{
			Time:                recentResult.PeriodStart.UTC().Format(time.RFC3339),
			DurationP95:         duration,
			Status:              statusStr,
			TotalChecks:         stats.Total,
			SuccessfulChecks:    stats.Up,
			MaintenanceChecks:   maintTotal,
			MaintenanceFailures: maintFailures,
			AvailabilityStatus:  availabilityStatus,
		}

		if pct, ok := stats.AvailabilityPct(); ok {
			point.AvailabilityPct = &pct
		}

		rtData = append(rtData, point)
	}

	for i, j := 0, len(rtData)-1; i < j; i, j = i+1, j-1 {
		rtData[i], rtData[j] = rtData[j], rtData[i]
	}

	return rtData
}

// The public status vocabulary. Both the live per-resource status (check or
// rolled-up group) and the per-bucket availability status are spoken in these
// words, so the front end has a single set of values to render.
const (
	// statusNoData is the availability-point status for a bucket that has no
	// rows in the shared raw+hour+day union — the front end renders it gray.
	statusNoData    = uptimebar.StatusNoData
	statusCreated   = "created"
	statusUp        = uptimebar.StatusUp
	statusWarning   = "warning"
	statusDegraded  = uptimebar.StatusDegraded
	statusDownValue = uptimebar.StatusDown
	// statusMaintenance is an availability bucket that failed only during
	// planned maintenance, or was measured only during it (spec 2026-12-08-06).
	statusMaintenance = uptimebar.StatusMaintenance
	// statusStale is a component nobody is measuring right now (spec
	// 2026-09-25-02): rendered as the neutral "No data, last checked …",
	// never as "operational".
	statusStale = models.WireStatusStale
)

// availabilityToStatus classifies a bucket's availability percentage into the
// up/degraded/down wire vocabulary using the page's effective thresholds
// (upThreshold/degradedThreshold — resolved once per request via
// models.StatusPageSettings.EffectiveThresholds, nil-safe fallback to
// 99.9/99.0).
//
// Small-bucket calibration guard (spec 2026-08-03-01 §4): a bucket with
// exactly ONE failed sample never renders "down", only at worst "degraded" —
// red requires >= 2 failed samples. failures is stats.Total - stats.Up. This
// fixes the hourly "one failed minute = red hour" cliff without changing
// percentage-threshold behavior on buckets large enough that one sample can't
// swing the classification anyway.
//
// The rule itself lives in uptimebar.Classify — the same package that owns the
// counting rules every strip shares — so the status page and the dash0 chart
// availability strip cannot drift apart on the same numbers. (The badge SVG
// keeps its own four-tier scale on purpose; see uptimebar.Classify.) This
// wrapper stays because the local vocabulary constants below are what the rest
// of this file reads.
func availabilityToStatus(pct float64, failures int, upThreshold, degradedThreshold float64) string {
	return uptimebar.Classify(pct, failures, upThreshold, degradedThreshold)
}

// fillAvailabilityPoint sets one availability bar segment from its bucket and
// returns what the bucket adds to the resource's overall percentage: the
// weighted percentage and the probe count it weighs.
//
// With excludeMaintenance (the page default, spec 2026-12-08-06) the probes
// recorded during an active maintenance window leave both the segment's
// percentage and the overall one, and a segment that failed only during
// maintenance reads "maintenance" instead of amber or red. A segment measured
// only during maintenance therefore adds nothing to the overall percentage,
// exactly like a day with no data, but it renders blue rather than gray.
func fillAvailabilityPoint(
	point *AvailabilityPoint, stats uptimebar.BucketStats,
	upThreshold, degradedThreshold float64, excludeMaintenance bool,
) (float64, int) {
	policy := uptimebar.Policy{ExcludeMaintenance: excludeMaintenance}

	stats, status := policy.Classify(stats, upThreshold, degradedThreshold)
	if status == statusMaintenance {
		point.Status = status
	}

	pct, hasData := stats.AvailabilityPct()
	if !hasData {
		return 0, 0
	}

	point.AvailabilityPct = pct

	if point.Status != statusMaintenance {
		point.Status = availabilityToStatus(pct, stats.Total-stats.Up, upThreshold, degradedThreshold)
	}

	return pct * float64(stats.Total), stats.Total
}

// --- Helpers ---

func (s *Service) resolveStatusPage(
	ctx context.Context, orgSlug, identifier string,
) (*models.StatusPage, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	page, err := s.db.GetStatusPageByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || page == nil {
		return nil, ErrStatusPageNotFound
	}

	return page, nil
}

func (s *Service) resolveSection(
	ctx context.Context, pageUID, identifier string,
) (*models.StatusPageSection, error) {
	var section *models.StatusPageSection
	var err error

	if _, parseErr := uuid.Parse(identifier); parseErr == nil {
		section, err = s.db.GetStatusPageSection(ctx, pageUID, identifier)
	} else {
		section, err = s.db.GetStatusPageSectionBySlug(ctx, pageUID, identifier)
	}

	if err != nil || section == nil {
		return nil, ErrStatusPageSectionNotFound
	}

	return section, nil
}

func (s *Service) validatePageSlugChange(
	ctx context.Context, orgUID, currentSlug string, newSlug *string,
) error {
	if newSlug == nil || *newSlug == "" || *newSlug == currentSlug {
		return nil
	}

	if errSlug := validateSlug(*newSlug); errSlug != nil {
		return errSlug
	}

	existing, errCheck := s.db.GetStatusPageBySlug(ctx, orgUID, *newSlug)
	if errCheck != nil && !errors.Is(errCheck, sql.ErrNoRows) {
		return errCheck
	}

	if existing != nil {
		return ErrSlugConflict
	}

	return nil
}

// clearDefaultStatusPage demotes whatever page is currently the org's default,
// so the one being promoted can take the flag.
//
// The demoted page is a SECOND page this write changes, and its public body
// carries `isDefault` — so it has to be evicted too, not just the page the
// caller is promoting. It wasn't, until the write choke points made "write
// without naming the page you changed" impossible: the demotion is the write
// path nobody thought to list, and a reader of the old default page kept being
// told it was the default for up to the TTL (spec 2026-09-22-09).
func (s *Service) clearDefaultStatusPage(ctx context.Context, orgUID string) error {
	pages, err := s.db.ListStatusPages(ctx, orgUID)
	if err != nil {
		return err
	}

	for _, page := range pages {
		if !page.IsDefault {
			continue
		}

		falseVal := false
		if err := s.writeStatusPageRow(ctx, WritePathClearDefaultStatusPage, page.UID,
			&models.StatusPageUpdate{IsDefault: &falseVal}); err != nil {
			return err
		}
	}

	return nil
}

// loadSectionsWithResources reads a page's sections and their resources. It
// also returns the raw section+resource state so admin callers can run
// enrichSelectorCounts without a second round of section/resource queries
// (the public callers ignore it).
//
// includeSelector picks the conversion: the authenticated dashboard sees the
// membership rule, every PUBLIC surface does not — a selector spells out the
// org's internal label taxonomy, which the public payload is otherwise careful
// never to hint at.
func (s *Service) loadSectionsWithResources(
	ctx context.Context, pageUID string, includeSelector bool,
) ([]StatusPageSectionResponse, []sectionState, error) {
	sections, err := s.db.ListStatusPageSections(ctx, pageUID)
	if err != nil {
		return nil, nil, err
	}

	responses := make([]StatusPageSectionResponse, len(sections))
	states := make([]sectionState, len(sections))
	for i, section := range sections {
		if includeSelector {
			responses[i] = convertSectionToAdminResponse(section)
		} else {
			responses[i] = convertSectionToResponse(section)
		}

		resources, err := s.db.ListStatusPageResources(ctx, section.UID)
		if err != nil {
			return nil, nil, err
		}
		states[i] = sectionState{section: section, resources: resources}

		resourceResponses := make([]StatusPageResourceResponse, len(resources))
		for j, resource := range resources {
			if includeSelector {
				resourceResponses[j] = convertResourceToAdminResponse(resource)
			} else {
				resourceResponses[j] = convertResourceToResponse(resource)
			}
			// A materialized row renders publicly EXACTLY like a manual one
			// (spec 2026-08-29-11 §5). How a component got onto the page is
			// operator context, and the public payload keeps none of it — the
			// same reason it carries no selector and no group membership.
			if !includeSelector {
				resourceResponses[j].ManagedBySelector = false
			}
		}
		responses[i].Resources = resourceResponses
	}

	s.loadAggregateMembers(ctx, responses)

	return responses, states, nil
}

// enrichResourceInfo fills each resource's Check block with live data: a check
// resource gets its check's own status, a group resource gets the group's
// rolled-up status (spec 2026-08-01-03). The per-group status counts are read
// ONCE per page rather than per resource. A lookup failure leaves Check nil,
// exactly as before — a broken target must never take the page down (it is
// still counted as an unknown-status resource in the page-level rollup below).
//
// It also computes and returns the page-level rollup (spec 2026-08-08-05)
// from the exact same live data, so the two can never disagree.
//
// impacts are the levels open status page incidents declare, by resource UID
// (spec 2026-12-03-03): a declared resource carries it in `impact` and is
// rolled up by it instead of its live status.
func (s *Service) enrichResourceInfo(
	ctx context.Context, orgUID string, sections []StatusPageSectionResponse,
	impacts map[string]models.ComponentImpact, public bool,
) (models.PageStatus, models.PageStatusCounts) {
	var groupCounts map[string]map[models.CheckStatus]int

	hasGroup, aggregateUIDs := rollupResourceKinds(sections)

	if hasGroup {
		counts, err := s.db.GetCheckGroupStatusCounts(ctx, orgUID)
		if err != nil {
			logLoadFailure(ctx, slog.LevelError, "Failed to load check group status counts for status page",
				err, "orgUID", orgUID)
		} else {
			groupCounts = counts
		}
	}

	rollups := rollupCounts{groups: groupCounts, aggregates: s.aggregateStatusCounts(ctx, orgUID, aggregateUIDs)}

	resourceCount := 0
	for i := range sections {
		resourceCount += len(sections[i].Resources)
	}

	rollupInputs := make([]models.PageResourceStatus, 0, resourceCount)
	// bounds[i] is where section i's inputs start in rollupInputs.
	bounds := make([]int, len(sections))

	for i := range sections {
		bounds[i] = len(rollupInputs)

		for j := range sections[i].Resources {
			resource := &sections[i].Resources[j]

			var declared *models.ComponentImpact
			if impact, ok := impacts[resource.UID]; ok {
				declared = &impact
				resource.Impact = declared
			}

			input, ok := s.resourceRollupInput(ctx, orgUID, resource, rollups, declared)
			if public && resource.Check != nil && resource.PublicName != nil && *resource.PublicName != "" {
				name := *resource.PublicName
				resource.Check.Name = &name
			}

			if ok {
				rollupInputs = append(rollupInputs, input)
			}
		}
	}

	// The section's own rollup is the SAME function over its slice of the same
	// inputs, so it can never disagree with the page's.
	for i := range sections {
		end := len(rollupInputs)
		if i+1 < len(sections) {
			end = bounds[i+1]
		}

		setSectionRollup(&sections[i], rollupInputs[bounds[i]:end])
	}

	return models.RollupPageStatus(rollupInputs)
}

// rollupCounts are the member status counts read once per page: by group UID
// and by aggregate resource UID.
type rollupCounts struct {
	groups     map[string]map[models.CheckStatus]int
	aggregates map[string]map[models.CheckStatus]int
}

// resourceRollupInput fills the resource's Check block and returns its rollup
// input; ok is false when the resource stays out of the rollup (a disabled
// check without a declared impact, or a row with no target).
func (s *Service) resourceRollupInput(
	ctx context.Context, orgUID string, resource *StatusPageResourceResponse,
	counts rollupCounts, declared *models.ComponentImpact,
) (models.PageResourceStatus, bool) {
	unknown := models.PageResourceStatus{Status: models.CheckStatusCreated, Impact: declared}

	switch {
	case resource.aggregate:
		info, rawStatus := s.getAggregateInfo(ctx, resource, counts.aggregates)
		resource.Check = info

		return models.PageResourceStatus{
			Status: rawStatus, InMaintenance: info.InMaintenance, Impact: declared,
		}, true
	case resource.CheckGroupUID != nil:
		info, rawStatus, err := s.getGroupInfo(ctx, orgUID, *resource.CheckGroupUID, counts.groups)
		if err != nil {
			return unknown, true
		}

		resource.Check = info

		return models.PageResourceStatus{
			Status: rawStatus, InMaintenance: info.InMaintenance, Impact: declared,
		}, true
	case resource.CheckUID != nil:
		info, rawStatus, err := s.getCheckInfo(ctx, orgUID, *resource.CheckUID)
		if err != nil {
			return unknown, true
		}

		resource.Check = info
		// A disabled check is not monitored: its frozen status says nothing
		// about the service, so it stays out of the rollup (as disabled members
		// already do in a group's rollup). A declared impact is a person's
		// word, not a probe's: it counts.
		if info.Disabled && declared == nil {
			return models.PageResourceStatus{}, false
		}

		return models.PageResourceStatus{
			Status: rawStatus, InMaintenance: info.InMaintenance, Impact: declared,
		}, true
	}

	return models.PageResourceStatus{}, false
}

// setSectionRollup stores a section's live status and counts. An empty section
// (no resources, or only disabled checks) is operational with zero counts:
// RollupPageStatus alone would say "unknown" for it, which is right for a
// whole page but would make a section nobody put anything in look broken.
func setSectionRollup(section *StatusPageSectionResponse, inputs []models.PageResourceStatus) {
	status, counts := models.RollupPageStatus(inputs)
	if len(inputs) == 0 {
		status = models.PageStatusOperational
	}

	section.Status = string(status)
	section.StatusCounts = &StatusCountsResponse{
		Operational: counts.Operational,
		Degraded:    counts.Degraded,
		Partial:     counts.Partial,
		Down:        counts.Down,
		Maintenance: counts.Maintenance,
		Unknown:     counts.Unknown,
	}
}

// clearSectionRollups drops the per-section live status again: it belongs to
// the public view paths only, like the page's OverallStatus.
func clearSectionRollups(sections []StatusPageSectionResponse) {
	for i := range sections {
		sections[i].Status = ""
		sections[i].StatusCounts = nil
	}
}

// declaredImpacts returns the levels the page's open incidents declare, by
// resource UID; the worst wins when several cover the same resource. A failed
// read is logged and renders the live status, never an error page.
func (s *Service) declaredImpacts(ctx context.Context, orgUID, pageUID string) map[string]models.ComponentImpact {
	rows, err := s.db.ListOpenImpactsForPage(ctx, orgUID, pageUID)
	if err != nil {
		logLoadFailure(ctx, slog.LevelError, "Failed to load declared component impacts for status page",
			err, "statusPageUID", pageUID, "orgUID", orgUID)

		return nil
	}

	out := make(map[string]models.ComponentImpact, len(rows))

	for _, row := range rows {
		if row.Impact.Rank() <= 0 {
			continue
		}

		out[row.StatusPageResourceUID] = models.WorseImpact(out[row.StatusPageResourceUID], row.Impact)
	}

	return out
}

// rollupResourceKinds reports whether any resource on the page targets a check
// group, and lists the aggregate resources, so each status-counts query is
// skipped entirely on the (common) check-only page.
func rollupResourceKinds(sections []StatusPageSectionResponse) (bool, []string) {
	hasGroup := false

	var aggregateUIDs []string

	for i := range sections {
		for j := range sections[i].Resources {
			resource := &sections[i].Resources[j]

			switch {
			case resource.aggregate:
				aggregateUIDs = append(aggregateUIDs, resource.UID)
			case resource.CheckGroupUID != nil:
				hasGroup = true
			}
		}
	}

	return hasGroup, aggregateUIDs
}

// publicCheckStatus maps an internal check status onto the vocabulary the
// public status page renders. It is shared by the check and the group path so
// a group's rolled-up status is spoken in exactly the same words as a check's.
func publicCheckStatus(status models.CheckStatus) string {
	switch status {
	case models.CheckStatusCreated:
		return statusCreated
	case models.CheckStatusUp:
		return statusUp
	case models.CheckStatusDown:
		return statusDownValue
	case models.CheckStatusValidating:
		// Validating is a transient internal state — the public status page
		// should still read "up" until the failure is confirmed and an
		// incident opens.
		return statusUp
	case models.CheckStatusWarning:
		// Live "up, but something to report" — surfaced amber on the public
		// page (counts as up for availability, but is not hidden like
		// validating: the operator deliberately flagged something).
		return statusWarning
	case models.CheckStatusDegraded:
		return statusDegraded
	case models.CheckStatusStale:
		return statusStale
	default:
		return statusCreated
	}
}

// getCheckInfo returns the public live-data block for a CHECK resource, plus
// the check's raw (pre-publicCheckStatus) models.CheckStatus — the latter is
// the input the page-level rollup (models.RollupPageStatus) needs, since the
// public status string is a lossier, display-only vocabulary.
func (s *Service) getCheckInfo(
	ctx context.Context, orgUID, checkUID string,
) (*ResourceCheckInfo, models.CheckStatus, error) {
	check, err := s.db.GetCheck(ctx, orgUID, checkUID)
	if err != nil {
		return nil, models.CheckStatusCreated, err
	}

	// Flag the resource as under maintenance when the check sits inside an
	// active maintenance window right now. A lookup error must never take the
	// public page down, so we log nothing fatal and default to false.
	inMaintenance := false

	if windows, errMW := s.db.ListMaintenanceWindowsForCheck(ctx, checkUID); errMW == nil {
		inMaintenance = anyWindowActive(windows)
	}

	info := &ResourceCheckInfo{
		Name:            check.Name,
		Type:            check.Type,
		Status:          publicCheckStatus(check.Status),
		InMaintenance:   inMaintenance,
		StatusChangedAt: check.StatusChangedAt,
		Disabled:        !check.Enabled,
	}

	if check.Status == models.CheckStatusStale {
		info.LastResultAt = check.LastResultAt
	}

	return info, check.Status, nil
}

// getGroupInfo builds the live block for a GROUP resource: the group's name,
// its status rolled up from its enabled members via models.RollupGroupStatus
// (the shared helper from spec 2026-08-01-01), and a maintenance flag that is
// true when a window targets the group OR any member check.
//
// Type is deliberately left empty and no member name, type or count is ever
// included — the whole point of a group component is hiding internal topology.
func (s *Service) getGroupInfo(
	ctx context.Context, orgUID, groupUID string, groupCounts map[string]map[models.CheckStatus]int,
) (*ResourceCheckInfo, models.CheckStatus, error) {
	group, err := s.db.GetCheckGroup(ctx, orgUID, groupUID)
	if err != nil {
		return nil, models.CheckStatusCreated, err
	}

	if group == nil {
		return nil, models.CheckStatusCreated, ErrCheckGroupNotFound
	}

	inMaintenance := false

	if windows, errMW := s.db.ListMaintenanceWindowsForCheckGroup(ctx, groupUID); errMW == nil {
		inMaintenance = anyWindowActive(windows)
	}

	name := group.Name
	rolled := models.RollupGroupStatus(groupCounts[groupUID])

	return &ResourceCheckInfo{
		Name:          &name,
		Type:          "",
		Status:        publicCheckStatus(rolled),
		InMaintenance: inMaintenance,
	}, rolled, nil
}

// anyWindowActive reports whether any of the windows is active right now.
func anyWindowActive(windows []*models.MaintenanceWindow) bool {
	now := time.Now()
	for _, w := range windows {
		if models.IsActiveAt(w, now) {
			return true
		}
	}

	return false
}

// publicOrgLogoURL returns the org logo only when it is a first-party public
// asset path (served unauthenticated, same origin on custom domains, allowed by
// status0's `img-src 'self'`). External URLs and an unset logo yield nil.
func publicOrgLogoURL(org *models.Organization) *string {
	if org == nil || org.LogoURL == nil {
		return nil
	}

	logo := *org.LogoURL
	if !strings.HasPrefix(logo, files.PublicAssetPathPrefix) || len(logo) == len(files.PublicAssetPathPrefix) {
		return nil
	}

	return &logo
}

func convertPageToResponse(page *models.StatusPage) StatusPageResponse {
	thresholdUp, thresholdDegraded := page.Settings.EffectiveThresholds()

	return StatusPageResponse{
		UID:                     page.UID,
		Name:                    page.Name,
		Slug:                    page.Slug,
		Description:             page.Description,
		Visibility:              page.Visibility,
		IsDefault:               page.IsDefault,
		Enabled:                 page.Enabled,
		ShowAvailability:        page.ShowAvailability,
		ShowResponseTime:        page.ShowResponseTime,
		HistoryDays:             page.HistoryDays,
		HistoryPeriod:           string(pagePeriod(page)),
		Language:                page.Language,
		AutoPublish:             page.AutoPublish,
		AutoPublishDelaySeconds: page.AutoPublishDelaySeconds,
		AutoResolve:             page.AutoResolve,
		PublishDegraded:         page.PublishDegraded,
		MaintenanceUpcomingDays: page.MaintenanceUpcomingDays,
		MaintenancePastDays:     page.MaintenancePastDays,
		RefreshIntervalSeconds:  page.RefreshIntervalSeconds,
		CustomCSS:               page.CustomCSS,
		HideBranding:            page.Settings.HideBranding(),
		HasPassword:             page.PasswordHash != nil && *page.PasswordHash != "",
		HasKioskToken:           page.KioskTokenHash != nil && *page.KioskTokenHash != "",
		LogoURL:                 statuspageassets.PublicURL(page.Settings.LogoFileUID()),
		FaviconURL:              statuspageassets.PublicURL(page.Settings.FaviconFileUID()),
		CreatedAt:               &page.CreatedAt,
		Settings:                convertSettingsToResponse(page.Settings),
		AvailabilityThresholds: AvailabilityThresholdsResponse{
			ThresholdUp:       thresholdUp,
			ThresholdDegraded: thresholdDegraded,
		},
	}
}

// convertSettingsToResponse mirrors the storage shape: an unset section
// (nil) round-trips as nil, not as zero-valued numbers, so the admin UI can
// tell "no override" from "override set to 0".
func convertSettingsToResponse(settings models.StatusPageSettings) *SettingsResponse {
	resp := &SettingsResponse{
		Theme:         settings.Theme,
		Subscriptions: settings.Subscriptions,
		RecentUpdates: settings.RecentUpdates,
		PastIncidents: settings.PastIncidents,
	}

	if settings.Availability != nil {
		resp.Availability = &AvailabilitySettingsResponse{
			ThresholdUp:        settings.Availability.ThresholdUp,
			ThresholdDegraded:  settings.Availability.ThresholdDegraded,
			ExcludeMaintenance: settings.Availability.ExcludeMaintenance,
		}
	}

	return resp
}

// convertSectionToResponse renders a section for a PUBLIC payload: the
// selector is deliberately omitted (see StatusPageSectionResponse.Selector).
func convertSectionToResponse(section *models.StatusPageSection) StatusPageSectionResponse {
	return StatusPageSectionResponse{
		UID:       section.UID,
		Name:      section.Name,
		Slug:      section.Slug,
		Position:  section.Position,
		CreatedAt: &section.CreatedAt,

		Settings: StatusPageSectionSettingsResponse{
			Columns:            section.Settings.EffectiveColumns(),
			CollapsedByDefault: section.IsCollapsedByDefault(),
		},
	}
}

// convertSectionToAdminResponse is convertSectionToResponse plus the selector.
// Only reachable from authenticated org-scoped endpoints.
func convertSectionToAdminResponse(section *models.StatusPageSection) StatusPageSectionResponse {
	response := convertSectionToResponse(section)
	response.Selector = section.Selector

	return response
}

func convertResourceToResponse(resource *models.StatusPageResource) StatusPageResourceResponse {
	return StatusPageResourceResponse{
		UID:               resource.UID,
		CheckUID:          resource.CheckUID,
		CheckGroupUID:     resource.CheckGroupUID,
		PublicName:        resource.PublicName,
		Explanation:       resource.Explanation,
		AutoPublish:       resource.AutoPublish,
		ManagedBySelector: resource.ManagedBySelector,
		Position:          resource.Position,
		CreatedAt:         &resource.CreatedAt,
		aggregate:         resource.IsAggregate(),
	}
}

// derefOrEmpty returns the pointed-to string, or "" for a nil pointer.
func derefOrEmpty(v *string) string {
	if v == nil {
		return ""
	}

	return *v
}

// managedRowUIDsForChecks returns the UIDs of the selector-managed rows of a
// section that hold one of the checks, which a manual placement replaces.
func (s *Service) managedRowUIDsForChecks(
	ctx context.Context, sectionUID string, checkUIDs []string,
) ([]string, error) {
	resources, err := s.db.ListStatusPageResources(ctx, sectionUID)
	if err != nil {
		return nil, err
	}

	wanted := make(map[string]bool, len(checkUIDs))
	for _, uid := range checkUIDs {
		wanted[uid] = true
	}

	uids := []string{}

	for _, resource := range resources {
		if resource.ManagedBySelector && resource.CheckUID != nil && wanted[*resource.CheckUID] {
			uids = append(uids, resource.UID)
		}
	}

	return uids, nil
}
