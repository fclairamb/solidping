package checks

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/activation"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkheartbeat"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/dbctx"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sloghook"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/egress"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/attachments"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/jmap"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/regionquorum"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/sealing"
	"github.com/fclairamb/solidping/server/internal/secretref"
	"github.com/fclairamb/solidping/server/internal/slugs"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// ValidateCheckRequest is the request body for the validate check endpoint.
//
// Slug and DependsOn are optional. When DependsOn is supplied, validation
// resolves parent slugs against the org's existing checks and runs the same
// cycle/self/cross-org/kind validators that PUT-by-slug runs — without
// writing anything. The frontend uses this for inline cycle errors on the
// create form before the user clicks save.
type ValidateCheckRequest struct {
	Type   string         `json:"type"`
	Slug   string         `json:"slug,omitempty"`
	Config map[string]any `json:"config"`
	// Regions is the check's selected region set. Supplied so the tunnel region
	// rules (spec 2026-07-18-07) can be validated live — a `tunnelCheckUid`
	// reference is legal or not depending on which regions the check runs in.
	Regions []string `json:"regions,omitempty"`
	// Placement / RegionCount / RegionPool mirror CreateCheckRequest (spec
	// 2026-09-25-06), checked by the same rules.
	Placement   *string              `json:"placement,omitempty"`
	RegionCount *int                 `json:"regionCount,omitempty"`
	RegionPool  []string             `json:"regionPool,omitempty"`
	DependsOn   []ExportedDependency `json:"dependsOn,omitempty"`
	// Period is the proposed execution interval ("HH:MM:SS" or a Go duration).
	// Optional: supplied so the period bounds and the org-rate projection
	// (spec 2026-08-26-05) can be evaluated live. Absent means "not proposed"
	// and neither runs.
	Period string `json:"period,omitempty"`
	// Enabled is the proposed enabled state; absent means enabled. A disabled
	// check is scheduled nowhere, so it can never push the org over its rate
	// cap.
	Enabled *bool `json:"enabled,omitempty"`
	// ExcludeCheckUID is the check being edited. Slug uniqueness must not flag
	// a check's own slug, and the rate projection must REPLACE its stored row
	// rather than add a second one. Empty for a create.
	ExcludeCheckUID string `json:"excludeCheckUid,omitempty"`

	// The fields below mirror CreateCheckRequest's request-level guards (spec
	// 2026-08-28-14), so a payload validate accepts is a payload create
	// accepts too. Each is decoded only so it can be checked against the same
	// rule CreateCheck enforces — see requestFieldFindings in validate.go.

	// Internal is DECODED ONLY SO IT CAN BE REFUSED, exactly like
	// CreateCheckRequest.Internal (spec 2026-08-27-01). Any non-nil value —
	// including an explicit `false` — is a blocking finding.
	Internal *bool `json:"internal,omitempty"`
	// RegionSpread is the proposed inter-region scheduling offset (spec
	// 2026-07-20-05). Checked against 0 <= regionSpread < period, using the
	// proposed Period above when given, else the same type-aware default
	// CreateCheck falls back to (defaultPeriodForType, spec 2026-09-11-07).
	RegionSpread *string `json:"regionSpread,omitempty"`
	// ConfirmationPeriodSeconds / RecoveryPeriodSeconds are the wall-clock
	// incident-tracking periods (spec 2026-05-08-02), checked against
	// [0, MaxIncidentPeriodSeconds].
	ConfirmationPeriodSeconds *int `json:"confirmationPeriodSeconds,omitempty"`
	RecoveryPeriodSeconds     *int `json:"recoveryPeriodSeconds,omitempty"`
	// TracerouteOnFailure is the per-check path-trace policy (spec
	// 2026-08-21-10): `inherit`, `on` or `off`.
	TracerouteOnFailure *string `json:"tracerouteOnFailure,omitempty"`
	// ReminderIntervalSeconds is checked against 0 or 900..86400 (spec
	// 2026-10-12-16). Null or absent: inherit the org default.
	ReminderIntervalSeconds *int `json:"reminderIntervalSeconds,omitempty"`
	// FailQuorum is how many of the check's regions must be failing, for the
	// confirmation period, before it is down (spec 2026-09-25-10): "default",
	// "all", "majority" or a whole number (a JSON number or string). Absent
	// leaves it unchanged (create: default).
	FailQuorum *regionquorum.Value `json:"failQuorum,omitempty"`
	// Adaptive resolution / flapping settings (spec 2026-06-30-07).
	FlappingWindowSeconds *int `json:"flappingWindowSeconds,omitempty"`
	FlapBackoffFactor     *int `json:"flapBackoffFactor,omitempty"`
	MaxRecoveryMultiplier *int `json:"maxRecoveryMultiplier,omitempty"`
}

// ValidateCheckResponse is the response body for the validate check endpoint.
//
// Every entry in either list carries a severity and a machine code (spec
// 2026-08-26-05). The two lists are the severity split: fields holds the
// blocking findings, warnings the advisory ones. `valid` is false exactly when
// fields is non-empty — a warning never blocks.
type ValidateCheckResponse struct {
	Valid bool `json:"valid"`
	// Fields are the blocking findings, ALL of them: a validate pass no longer
	// stops at the first error, so a form can fix everything in one round trip.
	Fields []base.ValidationErrorField `json:"fields,omitempty"`
	// Warnings are advisory, per-field notes that do NOT make the config
	// invalid — `valid` stays true and the write path accepts it. Sources: the
	// IPv6/browser region-capability hints (specs 2026-08-15-11, 2026-08-19-03),
	// which are never rejections because the advertised capability lags reality
	// and the run-time probe is the authority; and the org checks-per-minute
	// projection (spec 2026-08-26-05), which must not block precisely because
	// an over-limit org has to be able to edit its way back under the cap.
	Warnings []base.ValidationErrorField `json:"warnings,omitempty"`
}

// eventPayloadCheckUIDKey is the JSON key used in check.* event payloads
// for the check UID. Centralized so producers and consumers (notably the
// express runner) cannot drift out of sync.
const eventPayloadCheckUIDKey = "check_uid"

// eventPayloadCheckSlugKey / eventPayloadCheckNameKey name the check's slug
// and name in check.* event payloads.
const (
	eventPayloadCheckSlugKey = "check_slug"
	eventPayloadCheckNameKey = "check_name"
)

// dependsOnFieldName is the JSON/validation field name for the dependency
// payload — extracted to a constant because it appears in multiple per-row
// validation messages.
const dependsOnFieldName = "dependsOn"

// configFieldName is the JSON/validation field name for the config payload.
const configFieldName = "config"

// slugRegex validates slug format: lowercase letter, then 2-99 lowercase letters/digits/hyphens.
// Total length: 3-100 characters.
var slugRegex = regexp.MustCompile(`^[a-z][a-z0-9-]{2,99}$`)

var (
	// ErrOrganizationNotFound is returned when an organization is not found.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrCheckNotFound is returned when a check is not found.
	ErrCheckNotFound = errors.New("check not found")
	// ErrCheckGroupNotFound is returned when a check's checkGroupUid names no
	// group of the org (neither a UID nor a slug of one).
	ErrCheckGroupNotFound = errors.New("check group not found: pass the UID or slug of one of the org's check groups")
	// ErrInvalidCheckType is returned when an unsupported check type is provided.
	ErrInvalidCheckType = errors.New("invalid check type")
	// ErrNotHeartbeatCheck is returned when a heartbeat-only operation (e.g.
	// rotate-token) is attempted on a check of a different type.
	ErrNotHeartbeatCheck = errors.New("check is not a heartbeat type")
	// ErrNoAgentsToSealTo is returned when a check targeting ONLY private
	// region(s) carries secrets but no active agent exists to seal them to
	// (spec 2026-07-16-02, Decision 4). The write is refused rather than
	// falling back to a server-decryptable copy: "targeting private region(s)
	// only → seal-only, no org-DEK copy" is an unconditional invariant, and a
	// check whose secrets cannot be sealed cannot run on an agent anyway (the
	// agent would receive public config only and merge nothing).
	ErrNoAgentsToSealTo = errors.New("no active agent to seal credentials to")
	// ErrInternalFieldNotWritable is returned when a write request carries the
	// `internal` field (spec 2026-08-27-01).
	//
	// `internal` marks server-created plumbing (worker self-stat checks) and is
	// the flag that exempts a check from the MaxChecks quota, from the
	// checks-per-minute demand figure and — since this spec — from the per-org
	// rate gates. A client able to set it would create checks that count
	// nowhere, so this service refuses the field on EVERY write path it owns:
	// create, update, upsert and import. Legitimate internal checks are written
	// straight through db.CreateCheck by the workers and never reach here.
	//
	// Refused rather than silently dropped, on purpose: a caller that sends
	// `internal` is either automating against a stale contract or probing the
	// quota, and both deserve to be told.
	ErrInternalFieldNotWritable = errors.New("internal is not a writable field")
	// ErrSlugConflict is returned when a slug already exists.
	ErrSlugConflict = errors.New("slug already exists")
	// ErrSlugGenerationFailed is returned when a unique slug cannot be
	// generated — after the readable "-2".."-99" ladder AND the random
	// discriminator fallback have all come back taken.
	ErrSlugGenerationFailed = errors.New("could not generate a unique slug")
	// ErrInvalidSlugFormat is returned when a slug has an invalid format (e.g., looks like a UUID).
	ErrInvalidSlugFormat = errors.New("invalid slug format")
	// ErrInvalidCursor is returned when the cursor parameter is malformed.
	ErrInvalidCursor = errors.New("invalid cursor")
	// ErrUnsupportedExportVersion is returned when the export document has an unsupported version.
	ErrUnsupportedExportVersion = errors.New("unsupported export version")
	// ErrEmptyChecksArray is returned when the import document has no checks.
	ErrEmptyChecksArray = errors.New("checks array must not be empty")

	// Dependency-related sentinel errors used by the import / PUT-by-slug
	// dependency apply paths. Each is wrapped with %w plus context (the
	// offending parent slug, etc.) so callers can both errors.Is for the
	// shape and read the message for diagnostics.
	errDepEmptyParentSlug   = errors.New("dependsOn: empty parentSlug")
	errDepUnknownParent     = errors.New("dependsOn: unknown parent slug")
	errDepCrossOrg          = errors.New("dependsOn: cross-org parent not allowed")
	errDepSelfEdge          = errors.New("dependsOn: self-edge not allowed")
	errDepInvalidKind       = errors.New("dependsOn: invalid kind")
	errDepDuplicateParent   = errors.New("dependsOn: duplicate parent")
	errDepCycleDetected     = errors.New("dependsOn: cycle detected")
	errDepCycleSimpleEdge   = errors.New("cycle detected")
	errDepInvalidImportKind = errors.New("invalid kind")
	errDepImportSelfEdge    = errors.New("self-edge not allowed")
)

// isUUID checks if a string is a valid UUID.
func isUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// errIncidentPeriodOutOfRange is returned when ConfirmationPeriodSeconds
// or RecoveryPeriodSeconds is outside [0, 2592000]. Cap is 30 days so
// typos can't accidentally suspend alerting indefinitely.
var errIncidentPeriodOutOfRange = errors.New("must be between 0 and 2592000 seconds (30 days)")

// MaxIncidentPeriodSeconds is the inclusive upper bound on
// ConfirmationPeriodSeconds / RecoveryPeriodSeconds. Exported so callers
// outside this package (the third-party importers) can clamp foreign values
// into range instead of failing the whole check on import.
const MaxIncidentPeriodSeconds = 30 * 86400

// validateIncidentPeriod range-checks a confirmation/recovery period in
// seconds. 0 is allowed and means "fire immediately on the first signal".
func validateIncidentPeriod(seconds int) error {
	if seconds < 0 || seconds > MaxIncidentPeriodSeconds {
		return errIncidentPeriodOutOfRange
	}

	return nil
}

// errRegionSpreadOutOfRange is returned when regionSpread is negative or is
// not strictly less than the check's period (spec 2026-07-20-05). Absent/null
// regionSpread reverts to the period/region_count default and is never
// validated here.
var errRegionSpreadOutOfRange = errors.New("regionSpread must be at least 0 and less than the check period")

// validateRegionSpread enforces 0 <= spread < period. period is the check's
// effective period (the new value on a period edit, else the stored one).
func validateRegionSpread(spread, period time.Duration) error {
	if spread < 0 || spread >= period {
		return errRegionSpreadOutOfRange
	}

	return nil
}

// applyRegionSpreadUpdate maps a PATCH's regionSpread string onto a CheckUpdate
// (spec 2026-07-20-05): an explicit empty string clears the override back to
// the period/region_count default; a value is parsed and validated against the
// effective period before being set.
func applyRegionSpreadUpdate(update *models.CheckUpdate, raw string, effectivePeriod time.Duration) error {
	if raw == "" {
		update.ClearRegionSpread = true

		return nil
	}

	spread, err := scanRegionSpread(raw)
	if err != nil {
		return err
	}

	if err = validateRegionSpread(time.Duration(spread), effectivePeriod); err != nil {
		return err
	}

	update.RegionSpread = &spread

	return nil
}

// periodBoundError reports a check period outside its type's allowed bounds
// (spec 2026-07-01-04 D1). It is a distinct error type (not a sentinel)
// because the message embeds the per-type bound ("period for browser checks
// must be at least 60s") and must surface verbatim as a 400 VALIDATION_ERROR.
type periodBoundError struct {
	CheckType string
	Bound     time.Duration
	TooLong   bool
	// Reason names WHY the floor is higher than the type's own, when a
	// config-derived hint raised it (spec 2026-09-12-06 §7). Empty for the
	// plain per-type bound, so every existing message is byte-for-byte
	// unchanged.
	Reason string
}

func (e *periodBoundError) Error() string {
	direction := "at least"
	if e.TooLong {
		direction = "at most"
	}

	msg := fmt.Sprintf("period for %s checks must be %s %s", e.CheckType, direction, formatPeriodBound(e.Bound))
	if e.Reason != "" {
		msg += ": " + e.Reason
	}

	return msg
}

// parsedConfigForType parses a raw config map into its per-type Config so a
// validator can ask it questions the map cannot answer. Returns nil for an
// unknown type or a config the type refuses — a period check must never fail
// because the CONFIG is malformed; the config validators report that, with a
// message about the config.
func parsedConfigForType(checkType string, configMap map[string]any) checkerdef.Config {
	if configMap == nil {
		return nil
	}

	cfg, ok := configregistry.ParseConfig(checkerdef.CheckType(checkType))
	if !ok {
		return nil
	}

	if err := cfg.FromMap(configMap); err != nil {
		return nil
	}

	return cfg
}

// browserFloorReason is the explanation attached to a `js` check refused for
// the browser floor. It has to say what the user can DO about it — either
// raise the period or stop opening a browser — because the type's own
// documented floor is 30s and the error would otherwise read as a bug.
const browserFloorReason = "scripts that open a browser have the browser check's 1m floor"

// rdpFloorReason is the same idea for an authenticated RDP run (a `js` script
// calling rdp.connect, or an rdp check with credentials): the floor exists
// because every such run is a real interactive Windows logon, and the message
// must say so rather than read as a bug.
const rdpFloorReason = "authenticated RDP runs are real interactive logons; the floor keeps the interval long"

// validateConfigOnlyPatchFloor re-checks the config-derived period floor on a
// config-only PATCH (req.Period unset): see the call site in Update for why —
// a config-only PATCH must not be a way around the floor either.
func validateConfigOnlyPatchFloor(check *models.Check, reqPeriod *string) error {
	if reqPeriod != nil || check.Internal {
		return nil
	}

	return validateConfigDerivedFloor(
		check.Type, time.Duration(check.Period), parsedConfigForType(check.Type, check.Config),
	)
}

// validateConfigDerivedFloor holds an unchanged period to the floor a NEW
// config raises (see configPeriodHint) and to the ceiling it sets (see
// configMaxPeriodHint), and to nothing else.
func validateConfigDerivedFloor(checkType string, period time.Duration, config checkerdef.Config) error {
	if period == 0 || checkerdef.CheckType(checkType) == checkerdef.CheckTypeSleep {
		return nil
	}

	if hint, reason := configPeriodHint(config); hint > 0 && period < hint {
		return &periodBoundError{CheckType: checkType, Bound: hint, Reason: reason}
	}

	if ceiling, reason := configMaxPeriodHint(config); ceiling > 0 && period > ceiling {
		return &periodBoundError{CheckType: checkType, Bound: ceiling, TooLong: true, Reason: reason}
	}

	return nil
}

// configMaxPeriodHint is the config-derived ceiling and the sentence
// explaining it (an HTTP check reusing its connection, issue 1291).
func configMaxPeriodHint(config checkerdef.Config) (time.Duration, string) {
	hinter, ok := config.(checkerdef.MaxPeriodHint)
	if !ok || config == nil {
		return 0, ""
	}

	ceiling := hinter.MaxPeriodHint()
	if ceiling == 0 {
		return 0, ""
	}

	reason := ""
	if reasoner, hasReason := config.(checkerdef.MaxPeriodHintReason); hasReason {
		reason = reasoner.MaxPeriodHintReason()
	}

	return ceiling, reason
}

// configPeriodHint is the config-derived floor and the sentence explaining it:
// the reason follows the heuristic that actually produced the hint (a `js`
// script calling rdp.connect gets the RDP reason, not the browser one).
func configPeriodHint(config checkerdef.Config) (time.Duration, string) {
	hinter, ok := config.(checkerdef.MinPeriodHint)
	if !ok || config == nil {
		return 0, ""
	}

	hint := hinter.MinPeriodHint()
	if hint == 0 {
		return 0, ""
	}

	source := ""
	if sourcer, hasSource := config.(checkerdef.MinPeriodHintSource); hasSource {
		source = sourcer.MinPeriodHintSource()
	}

	switch source {
	case checkerdef.MinPeriodSourceRDP:
		return hint, rdpFloorReason
	case checkerdef.MinPeriodSourceBrowser:
		return hint, browserFloorReason
	default:
		return hint, ""
	}
}

// formatPeriodBound renders a period bound compactly, the way users write
// periods: whole hours as "6h", whole minutes at or above ten minutes as
// "15m", and everything else in seconds ("60s", "30s", "10s") so the common
// floors read exactly as the spec states them.
func formatPeriodBound(bound time.Duration) string {
	switch {
	case bound >= time.Hour && bound%time.Hour == 0:
		return fmt.Sprintf("%dh", bound/time.Hour)
	case bound >= 10*time.Minute && bound%time.Minute == 0:
		return fmt.Sprintf("%dm", bound/time.Minute)
	default:
		return fmt.Sprintf("%ds", bound/time.Second)
	}
}

// validatePeriodForType enforces the server-side period bounds for a check
// type (spec 2026-07-01-04 D1): min = the type's MinPeriod (else the global
// 10s floor), max = the type's MaxPeriod (else none). A zero period means
// "not provided" (the default applies) and always passes. Internal checks
// (worker self-stats etc.) and the synthetic `sleep` type are exempt — sleep
// is the load-harness dial (spec 2026-07-01-01) and must stay free to express
// pathological mixes. Existing rows are grandfathered: this runs only on
// create/update writes, never via migration.
//
// `config` is the check's PARSED config, or nil when the caller has none. It
// is consulted for a checkerdef.MinPeriodHint — a floor the config's CONTENT
// raises above the type's own, today only "this script opens a browser"
// (spec 2026-09-12-06 §7).
func validatePeriodForType(
	checkType string, period time.Duration, internal bool, config checkerdef.Config,
) error {
	meta := checkerdef.GetCheckTypeMeta(checkerdef.CheckType(checkType))

	return validatePeriodBounds(checkType, period, internal, config, meta)
}

// validatePeriodBounds is validatePeriodForType with the type's metadata
// given: an agent-reported type's bounds come from its manifest, not from
// the server's registry (spec 2026-10-17-05 §18).
func validatePeriodBounds(
	checkType string, period time.Duration, internal bool, config checkerdef.Config, meta *checkerdef.CheckTypeMeta,
) error {
	if period == 0 || internal || checkerdef.CheckType(checkType) == checkerdef.CheckTypeSleep {
		return nil
	}

	minPeriod := checkerdef.GlobalMinPeriod

	var maxPeriod time.Duration

	if meta != nil {
		if meta.MinPeriod > 0 {
			minPeriod = meta.MinPeriod
		}

		maxPeriod = meta.MaxPeriod
	}

	// max(type floor, config-derived floor).
	var reason string

	if hint, hintReason := configPeriodHint(config); hint > minPeriod {
		minPeriod, reason = hint, hintReason
	}

	if period < minPeriod {
		return &periodBoundError{CheckType: checkType, Bound: minPeriod, Reason: reason}
	}

	// min(type ceiling, config-derived ceiling).
	var maxReason string

	if ceiling, ceilingReason := configMaxPeriodHint(config); ceiling > 0 && (maxPeriod == 0 || ceiling < maxPeriod) {
		maxPeriod, maxReason = ceiling, ceilingReason
	}

	if maxPeriod > 0 && period > maxPeriod {
		return &periodBoundError{CheckType: checkType, Bound: maxPeriod, TooLong: true, Reason: maxReason}
	}

	return nil
}

// Flapping (adaptive recovery) validation errors — spec 2026-06-30-07.
var (
	errFlappingWindowNegative  = errors.New("flappingWindowSeconds must be >= 0 (0 = off)")
	errFlapBackoffTooSmall     = errors.New("flapBackoffFactor must be >= 1 (1 = off)")
	errMaxRecoveryMultTooSmall = errors.New("maxRecoveryMultiplier must be >= 1")
)

// validateFlappingFields range-checks the optional flapping knobs on a
// create/update request. nil fields are skipped (left at their stored value /
// default). Out-of-range values surface as VALIDATION_ERROR upstream.
func validateFlappingFields(windowSeconds, backoffFactor, maxRecoveryMult *int) error {
	if windowSeconds != nil && *windowSeconds < 0 {
		return errFlappingWindowNegative
	}
	if backoffFactor != nil && *backoffFactor < 1 {
		return errFlapBackoffTooSmall
	}
	if maxRecoveryMult != nil && *maxRecoveryMult < 1 {
		return errMaxRecoveryMultTooSmall
	}

	return nil
}

// validateSlug validates that a slug has a valid format.
// Valid slugs: start with lowercase letter, followed by 2-99 lowercase letters, digits, or hyphens.
// Total length: 3-100 characters. Must not look like a UUID.
func validateSlug(slug string) error {
	if slug == "" {
		return nil // Empty slug is allowed (will be auto-generated)
	}

	if isUUID(slug) {
		return ErrInvalidSlugFormat
	}

	if !slugRegex.MatchString(slug) {
		return ErrInvalidSlugFormat
	}

	return nil
}

// sanitizeSlug cleans a slug by removing invalid characters, ensuring it starts with a letter,
// is at least 3 characters long, and truncating to the max slug length (50 chars). This is used
// for auto-generated slugs. Check slugs derive from the target, so a leading digit (an IP
// address) gets an "x" prefix rather than being dropped.
func sanitizeSlug(slug string) string {
	const (
		maxSlugLen = 50
		minSlugLen = 3
		fallback   = "check"
	)

	slug = slugs.Normalize(slug)

	if slug == "" {
		return fallback
	}

	if slug[0] >= '0' && slug[0] <= '9' {
		slug = "x" + slug
	}

	if len(slug) < minSlugLen {
		slug += "-" + fallback
	}

	// Truncate to max length and trim any trailing hyphen from truncation
	if len(slug) > maxSlugLen {
		slug = strings.TrimRight(slug[:maxSlugLen], "-")
	}

	return slug
}

// validateAndCheckSlugConflict validates a slug and checks for conflicts in the database.
func (s *Service) validateAndCheckSlugConflict(
	ctx context.Context, orgUID, newSlug string, currentSlug *string,
) error {
	if errValidate := validateSlug(newSlug); errValidate != nil {
		return errValidate
	}

	// Check for slug conflict (only if slug is different from current)
	if currentSlug != nil && *currentSlug == newSlug {
		return nil // Same slug, no conflict
	}

	existingCheck, errCheck := s.db.GetCheckByUidOrSlug(ctx, orgUID, newSlug)
	if errCheck != nil && !errors.Is(errCheck, sql.ErrNoRows) {
		return errCheck
	}
	if existingCheck != nil {
		return ErrSlugConflict
	}

	return nil
}

// Service provides business logic for check management.
type Service struct {
	db            db.Service
	eventNotifier notifier.EventNotifier
	regions       *regions.Service
	// creds is always non-nil — its .Enabled() reports whether a master
	// key is configured. When disabled, write paths fall back to plaintext.
	creds credentials.Service
	// entitlements enforces the per-org MaxChecks cap at creation. May be
	// nil in tests / paths that don't construct it; guards no-op when nil.
	entitlements *entcore.Service
	// checkStats caches the per-org aggregate counters served by
	// GetCheckStats (spec 2026-08-02-06). Zero value is a usable empty cache.
	checkStats checkStatsCache
	// checkStatsTTL overrides defaultCheckStatsTTL. Zero = use the default;
	// only tests set it.
	checkStatsTTL time.Duration
	// availabilityCache caches the availability part of GetCheckStats
	// (fclairamb/solidping-business#140). Zero value is usable.
	availabilityCache availabilityStatsCache
	// filteredAvailability caches the availability of filtered stats
	// requests (spec 2026-12-18-12), bounded. Zero value is usable.
	filteredAvailability filteredAvailabilityCache
	// availabilityStatsTTL overrides defaultAvailabilityStatsTTL. Zero = use
	// the default; only tests set it.
	availabilityStatsTTL time.Duration
	// tasks cancels a crawl's run in progress (SetTaskCanceler). Nil = not
	// wired: the run is canceled at its next claim.
	tasks TaskCanceler
	// rewrap sends peer re-wraps of sealed secrets (spec 2026-11-10-03).
	rewrap Rewrapper
	// now is the injectable clock RegionHealth reads "now" through (spec
	// 2026-08-24-09), so tests can pin it and assert the exact liveness
	// boundary instead of racing a live wall clock. Defaults to time.Now in
	// NewService; only tests override it, via SetRegionHealthNowForTest.
	now func() time.Time
	// statusPageReconciler keeps selector-driven status page sections in sync
	// after a check write (spec 2026-08-29-11). nil = not wired (the MCP
	// handler, most unit tests), in which case nothing is reconciled here and
	// the page-view backstop is the only mechanism — which is exactly the
	// fallback it exists to be.
	statusPageReconciler StatusPageReconciler
	// degradedResolver closes a check's open degraded incident when its
	// degraded detection is turned off (spec 2026-09-24-08). nil = not wired,
	// in which case nothing is resolved; see SetDegradedIncidentResolver.
	degradedResolver DegradedIncidentResolver
	// disableResolver closes a check's open incidents when it is disabled with
	// resolveOpenIncidents (spec 2026-10-23-01). nil = not wired, nothing resolved.
	disableResolver CheckDisableIncidentResolver
	// checkDeletedNotifier tells whoever was paged that a deleted check's
	// incident closed (spec 2026-10-08-02). nil = not wired: the incidents
	// still resolve, silently. See SetCheckDeletedIncidentNotifier.
	checkDeletedNotifier CheckDeletedIncidentNotifier
	// maintenanceCache drops the maintenance-window resolver's cache after a
	// write that changes which windows cover a check (issue #1627). Optional;
	// nil = not wired (most unit tests). See SetMaintenanceCacheInvalidator.
	maintenanceCache MaintenanceCacheInvalidator
	// deploymentMode gates checker types that hand a shared SaaS worker a
	// local-machine primitive (spec 2026-09-25-22, docker's local socket).
	// Zero value "" behaves like self-hosted (no gate) — only tests and paths
	// that never construct a real config leave it unset; see
	// SetDeploymentMode.
	deploymentMode string
	// envRefAllow is the operator allowlist of `${env:NAME}` names
	// (config.Config.EnvRefAllowed, spec 2026-10-16-03). nil = deny every
	// `${env:}` reference — the secure default for an unwired Service. See
	// SetEnvRefAllow.
	envRefAllow secretref.EnvAllowFunc
	// activation is the server-level check-type gate. Writes of a plugin type
	// it disables are refused on cloud regions (spec 2026-10-17-05 §19). nil
	// = not wired: no plugin type is refused. See SetActivationResolver.
	activation *checkerdef.ActivationResolver
	// localSocketAllowlist is this server's checkers.unix_socket_paths (spec
	// 2026-11-24-01). nil = refuse every socket target its own workers would
	// run. See SetLocalSocketAllowlist.
	localSocketAllowlist []string
	// dockerSocketAllowlist is this server's checkers.docker_socket_paths
	// (spec 2026-11-27-03). Unwired (dockerSocketAllowlistSet false), the
	// default list applies. See SetDockerSocketAllowlist.
	dockerSocketAllowlist    []string
	dockerSocketAllowlistSet bool
	// templateSharingDisabled is checks.template_sharing turned off (spec
	// 2026-12-17-32): no template can be shared, the public reads answer 404.
	templateSharingDisabled bool
	// egressGuard returns the policy a template URL is fetched under. nil =
	// not wired: every destination is allowed. See SetEgressGuard.
	egressGuard func() *egress.Guard
	// templateFetchTLS is the TLS config of the template fetcher; tests only.
	templateFetchTLS *tls.Config
}

// StatusPageReconciler re-materializes the org's selector-driven status page
// sections. It is an interface rather than a direct dependency for the obvious
// reason (statuspages already reads checks) and for a less obvious one: the
// signature returns NOTHING, which makes it structurally impossible for a
// status page reconcile to fail a check write. A new check must never be
// rejected because somebody's status page selector could not be updated; the
// page-view backstop picks that up.
type StatusPageReconciler interface {
	ReconcileOrgSelectors(ctx context.Context, orgUID string)
}

// SetStatusPageReconciler wires the status page selector reconciler. Optional:
// without it, dynamic sections still self-heal on the next page view.
func (s *Service) SetStatusPageReconciler(reconciler StatusPageReconciler) {
	s.statusPageReconciler = reconciler
}

// SetDeploymentMode wires the process's deployment mode (config.Deployment.Mode)
// so create/update/import can reject checker types that are SaaS-restricted.
// Optional: an unwired Service (most unit tests) behaves like self-hosted.
func (s *Service) SetDeploymentMode(mode string) {
	s.deploymentMode = mode
}

// SetActivationResolver wires the server-level check-type gate, so
// create/update/import refuse a plugin type it disables on cloud regions.
func (s *Service) SetActivationResolver(resolver *checkerdef.ActivationResolver) {
	s.activation = resolver
}

// TaskCanceler cancels a check's worker tasks (workertasks.Service).
type TaskCanceler interface {
	Cancel(ctx context.Context, filter workertasks.CancelFilter) (int, error)
}

// SetTaskCanceler wires the worker-task service, so pausing, deleting or
// re-configuring a website crawl cancels its run in progress (spec
// 2026-10-22-03). Unwired, the run is canceled at its next slice's claim.
func (s *Service) SetTaskCanceler(tasks TaskCanceler) {
	s.tasks = tasks
}

// MaintenanceCacheInvalidator drops the process's cached maintenance-window
// definitions (issue #1627). Kept local so checks does not import the handler
// package that owns the shared resolver.
type MaintenanceCacheInvalidator interface {
	InvalidateAll()
}

// SetMaintenanceCacheInvalidator wires the shared maintenance resolver, so a
// check moved into or out of a group re-resolves its windows on the next probe
// (issue #1627). Optional: an unwired Service relies on the 60 s CacheTTL.
func (s *Service) SetMaintenanceCacheInvalidator(inv MaintenanceCacheInvalidator) {
	s.maintenanceCache = inv
}

func (s *Service) invalidateMaintenanceCache() {
	if s.maintenanceCache != nil {
		s.maintenanceCache.InvalidateAll()
	}
}

// cancelRuns cancels the check's run in progress, if any, and reports
// whether one was. Best-effort: an uncanceled run is canceled at its next
// claim anyway.
func (s *Service) cancelRuns(ctx context.Context, checkUID string) bool {
	if s.tasks == nil {
		return false
	}

	canceled, err := s.tasks.Cancel(ctx, workertasks.CancelFilter{CheckUID: checkUID})
	if err != nil {
		slog.WarnContext(ctx, "Failed to cancel the check's run in progress", "check_uid", checkUID, "error", err)
	}

	return canceled > 0
}

// SetLocalSocketAllowlist wires this server's Unix-socket allowlist
// (config.CheckersConfig.UnixSocketPaths), so a socket target outside it is
// refused at save time rather than failing on every run.
func (s *Service) SetLocalSocketAllowlist(allowlist []string) {
	s.localSocketAllowlist = allowlist
}

// SetDockerSocketAllowlist wires this server's Docker socket allowlist
// (config.CheckersConfig.DockerSocketPaths), so a docker check whose unix://
// host is outside it is refused at save time. An empty list refuses every
// unix:// docker host.
func (s *Service) SetDockerSocketAllowlist(allowlist []string) {
	s.dockerSocketAllowlist = allowlist
	s.dockerSocketAllowlistSet = true
}

func (s *Service) dockerSocketAllowlistOrDefault() []string {
	if !s.dockerSocketAllowlistSet {
		return checkerdef.DefaultDockerSocketPaths()
	}

	return s.dockerSocketAllowlist
}

// SetEnvRefAllow wires the operator allowlist of `${env:NAME}` names
// (config.Config.EnvRefAllowed). Save paths refuse, and the document resolver
// fails, any `${env:}` reference it does not admit. Unwired (nil) denies all.
func (s *Service) SetEnvRefAllow(allow secretref.EnvAllowFunc) {
	s.envRefAllow = allow
}

// reconcileStatusPageSelectors notifies the status page layer that the org's
// check set (or a check's labels) changed. Best-effort and non-failing by
// construction — see StatusPageReconciler.
func (s *Service) reconcileStatusPageSelectors(ctx context.Context, orgUID string) {
	if s.statusPageReconciler == nil {
		return
	}

	s.statusPageReconciler.ReconcileOrgSelectors(ctx, orgUID)
}

// NewService creates a new checks service. entSvc enforces the MaxChecks
// quota at creation; pass nil to disable enforcement (e.g. in unit tests
// that don't exercise quotas).
func NewService(
	dbService db.Service,
	eventNotifier notifier.EventNotifier,
	creds credentials.Service,
	entSvc *entcore.Service,
) *Service {
	return &Service{
		db:            dbService,
		eventNotifier: eventNotifier,
		regions:       regions.NewService(dbService),
		creds:         creds,
		entitlements:  entSvc,
		now:           time.Now,
	}
}

// validateDependsOn runs the same edge validators (parent existence, self,
// cross-org, kind, cycle) that the PUT-by-slug path uses, but without
// touching the DB beyond reads. Returns per-field validation errors when
// caller-supplied input is bad; returns a server error only on DB failures.
func (s *Service) validateDependsOn(
	ctx context.Context, orgSlug, childSlug string, deps []ExportedDependency,
) ([]base.ValidationErrorField, error) {
	if len(deps) == 0 {
		return nil, nil
	}

	if orgSlug == "" {
		return []base.ValidationErrorField{
			{Name: dependsOnFieldName, Message: "org context required to validate dependsOn"},
		}, nil
	}

	// Translate a DB miss on org lookup into a user-facing field error
	// rather than surfacing a 500 — caller is asking us to validate the
	// payload, not to commit.
	org := s.lookupOrgForValidate(ctx, orgSlug)
	if org == nil {
		return []base.ValidationErrorField{
			{Name: dependsOnFieldName, Message: "organization not found"},
		}, nil
	}

	childUID, childExists := s.lookupChildForValidate(ctx, org.UID, childSlug)

	resolvedParents, resolvedDescs, fields := s.resolveDeclaredDeps(ctx, org.UID, childUID, childExists, deps)

	if len(fields) > 0 {
		return fields, nil
	}

	return s.cycleCheckProposedDeps(ctx, org.UID, childUID, childExists, resolvedParents, resolvedDescs)
}

// lookupOrgForValidate returns the org by slug, or nil if not found. Folds
// the (org, error) result into a single nilable pointer so the validate
// surface can translate "missing org" into a user-facing field error
// without tripping the nilerr lint.
func (s *Service) lookupOrgForValidate(ctx context.Context, orgSlug string) *models.Organization {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil
	}

	return org
}

// lookupChildForValidate resolves the child check by slug for the validate
// path. Missing is fine — for create flows the slug isn't in the DB yet.
// Returns (uid, true) when found, ("", false) otherwise.
func (s *Service) lookupChildForValidate(
	ctx context.Context, orgUID, childSlug string,
) (string, bool) {
	if childSlug == "" {
		return "", false
	}

	existing, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, childSlug)
	if err != nil || existing == nil {
		return "", false
	}

	return existing.UID, true
}

// resolveDeclaredDeps walks the declared deps and per-row reports validation
// errors (parent existence, self, cross-org, kind, duplicate). Returns the
// resolved parent map, per-parent description map, and any per-row field
// errors collected along the way.
func (s *Service) resolveDeclaredDeps(
	ctx context.Context, orgUID, childUID string, childExists bool, deps []ExportedDependency,
) (
	map[string]models.CheckDependencyKind,
	map[string]*string,
	[]base.ValidationErrorField,
) {
	resolvedParents := make(map[string]models.CheckDependencyKind, len(deps))
	resolvedDescs := make(map[string]*string, len(deps))
	fields := make([]base.ValidationErrorField, 0)

	for i := range deps {
		dep := &deps[i]
		fieldName := fmt.Sprintf("dependsOn[%d]", i)

		if dep.ParentSlug == "" {
			fields = append(fields, base.ValidationErrorField{Name: fieldName, Message: "parentSlug is required"})

			continue
		}

		parent, getErr := s.db.GetCheckByUidOrSlug(ctx, orgUID, dep.ParentSlug)
		if getErr != nil || parent == nil {
			fields = append(fields, base.ValidationErrorField{
				Name:    fieldName,
				Message: "unknown parent slug: " + dep.ParentSlug,
			})

			continue
		}

		if parent.OrganizationUID != orgUID {
			fields = append(fields, base.ValidationErrorField{Name: fieldName, Message: "cross-org parent not allowed"})

			continue
		}

		if childExists && parent.UID == childUID {
			fields = append(fields, base.ValidationErrorField{Name: fieldName, Message: "self-edge not allowed"})

			continue
		}

		kind := models.CheckDependencyKind(dep.Kind)
		if !kind.IsValid() {
			fields = append(fields, base.ValidationErrorField{Name: fieldName, Message: "invalid kind: " + dep.Kind})

			continue
		}

		if _, dup := resolvedParents[parent.UID]; dup {
			fields = append(fields, base.ValidationErrorField{Name: fieldName, Message: "duplicate parent: " + dep.ParentSlug})

			continue
		}

		resolvedParents[parent.UID] = kind

		if dep.Description != "" {
			desc := dep.Description
			resolvedDescs[parent.UID] = &desc
		}
	}

	return resolvedParents, resolvedDescs, fields
}

// cycleCheckProposedDeps runs the cycle DFS against the proposed post-state.
// childExists==false means a create flow where there are no existing edges
// to swap out; we simulate as if the child has only the declared parents.
func (s *Service) cycleCheckProposedDeps(
	ctx context.Context, orgUID, childUID string, childExists bool,
	resolvedParents map[string]models.CheckDependencyKind,
	_ map[string]*string,
) ([]base.ValidationErrorField, error) {
	if !childExists {
		if msg := s.cycleMsg(ctx, orgUID, childUID, nil, resolvedParents); msg != "" {
			return []base.ValidationErrorField{{Name: dependsOnFieldName, Message: msg}}, nil
		}

		return nil, nil
	}

	existing, listErr := s.db.ListCheckDependencyParents(ctx, childUID)
	if listErr != nil {
		return nil, fmt.Errorf("list parents: %w", listErr)
	}

	existingByParent := make(map[string]*models.CheckDependency, len(existing))
	for _, edge := range existing {
		existingByParent[edge.ParentCheckUID] = edge
	}

	if msg := s.cycleMsg(ctx, orgUID, childUID, existingByParent, resolvedParents); msg != "" {
		return []base.ValidationErrorField{{Name: dependsOnFieldName, Message: msg}}, nil
	}

	return nil, nil
}

// cycleMsg returns the cycle-detection error message as a plain string, or
// empty when the proposed graph is acyclic. Folds the error away so the
// validate surface can convert it to a field-level message without nilerr.
func (s *Service) cycleMsg(
	ctx context.Context, orgUID, childUID string,
	existingByParent map[string]*models.CheckDependency,
	resolvedParents map[string]models.CheckDependencyKind,
) string {
	if err := s.assertProposedNoCycle(ctx, orgUID, childUID, existingByParent, resolvedParents); err != nil {
		return err.Error()
	}

	return ""
}

// CheckResponse represents a check in API responses.
type CheckResponse struct {
	UID           string  `json:"uid"`
	Name          *string `json:"name,omitempty"`
	Slug          *string `json:"slug,omitempty"`
	Description   *string `json:"description,omitempty"`
	CheckGroupUID *string `json:"checkGroupUid,omitempty"`
	// CanEdit tells whether the caller may change the check: always for the
	// user role and above, through a team for a viewer (spec 2026-12-08-03).
	// Set on the single-check and list routes; absent elsewhere.
	CanEdit *bool          `json:"canEdit,omitempty"`
	Type    *string        `json:"type,omitempty"`
	Config  map[string]any `json:"config,omitempty"`
	// TargetHost is derived at read time from the public Config — see
	// checkerdef.ExtractTargetHost. Not stored; omitted (never sent as
	// explicit null) when the check's config carries no host/url/target
	// field (e.g. heartbeat/email).
	TargetHost *string `json:"targetHost,omitempty"`
	// ConfigPrivateKeys lists the keys whose values are encrypted at rest
	// for this check. The dashboard uses it to render placeholder hints
	// (●●●●●●●●) for fields it can't display. Non-secret by construction
	// — these are key names, not values.
	ConfigPrivateKeys []string `json:"configPrivateKeys,omitempty"`
	// RedactedConfigKeys lists the keys of Config whose value IS sent in
	// clear but is a credential: the checker's ExportRedactedFields() (the
	// heartbeat/email `token`, the SMTP send-probe `delivery_to`) plus any
	// declared SecretFields() key. The dashboard renders those values out of
	// the session replay (spec 2026-11-16-02). Key names only, sorted.
	RedactedConfigKeys []string `json:"redactedConfigKeys,omitempty"`
	// NeedsReseal (detail responses only) flags a private-region check whose
	// sealed credential blob no longer matches the region's active agent set
	// (agent enrolled or revoked since the write), or that could not be sealed
	// at write time. Fix: re-save the check's credentials. Nil when the check
	// targets no private region.
	NeedsReseal *bool `json:"needsReseal,omitempty"`
	// SecretsEncryption is "browser" when the check's secrets were sealed by
	// the client for the agents' keys (spec 2026-11-08-01), "server" when the
	// server encrypted them, absent when the check has no secret.
	SecretsEncryption *string `json:"secretsEncryption,omitempty"`
	// Warnings are advisory notes attached to a successful create/update — the
	// check WAS written and will run. Today the only one is "you pinned IPv6 in
	// a region whose live workers report no IPv6 egress" (spec 2026-08-15-11).
	// Never populated on read paths, and never a reason to reject a write.
	Warnings []base.ValidationErrorField `json:"warnings,omitempty"`
	// RegionWarnings (detail responses only) says why the check does not run
	// in some of its regions right now. Today: a plugin-type check in a region
	// whose live workers did not load the plugin (spec 2026-10-17-05 §17,
	// code REGION_NO_PLUGIN). Recomputed on every read, unlike Warnings.
	RegionWarnings []base.ValidationErrorField `json:"regionWarnings,omitempty"`
	// Regions is where the check runs: the user's list for a pinned check,
	// the current placement for an automatic one.
	Regions []string `json:"regions,omitempty"`
	// Placement is `pinned` or `auto` (spec 2026-09-25-06). RegionCount and
	// RegionPool are set for an automatic check only.
	Placement   string   `json:"placement,omitempty"`
	RegionCount *int     `json:"regionCount,omitempty"`
	RegionPool  []string `json:"regionPool,omitempty"`
	Enabled     *bool    `json:"enabled,omitempty"`
	Internal    *bool    `json:"internal,omitempty"`
	Period      *string  `json:"period,omitempty"`
	// RegionSpread is the resolved inter-region scheduling offset override
	// (spec 2026-07-20-05), a duration string (HH:MM:SS). Omitted when the
	// check uses the default period/region_count spread.
	RegionSpread *string           `json:"regionSpread,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	// Template is set on a check template, TemplateSource on a check made
	// from one: read-only projections of the reserved template labels (spec
	// 2026-12-17-30).
	Template       *TemplateInfo       `json:"template,omitempty"`
	TemplateSource *TemplateSourceInfo `json:"templateSource,omitempty"`
	// Status is the synthesized check-level status: "up", "down",
	// "validating" (failure observed but threshold not crossed), "created",
	// or "degraded". Distinct from LastResult.Status, which echoes the raw
	// result row.
	Status string `json:"status,omitempty"`
	// StatusChangedAt is when the check entered its CURRENT status (the row's
	// status_changed_at). Always emitted when set, so a "down for 12 min" /
	// "no data since 13:41" timer never depends on with=last_status_change.
	StatusChangedAt *time.Time `json:"statusChangedAt,omitempty"`
	// DisabledAt is when the check was last disabled. Omitted while it is
	// enabled.
	DisabledAt *time.Time `json:"disabledAt,omitempty"`
	// LastResultAt is the newest REAL result across every region (never an
	// abandoned or lifecycle row) — the fact the freshness rule measures
	// (spec 2026-09-25-02). Omitted for a check that never produced one.
	LastResultAt *time.Time `json:"lastResultAt,omitempty"`
	// StaleThresholdSeconds is max(3 × period, 5 min): how long the check may
	// go without a real result before it is `stale`. Exposed so a client can
	// apply the same rule per region instead of re-deriving it.
	StaleThresholdSeconds int `json:"staleThresholdSeconds,omitempty"`
	// RegionFreshness is the per-region newest real result (detail only,
	// with=region_freshness). A check still reporting from some region is still
	// being checked; this list is how a silent region shows up anyway.
	RegionFreshness []RegionFreshnessResponse `json:"regionFreshness,omitempty"`
	// FailQuorum is the multi-region quorum setting (spec 2026-09-25-10):
	// "default", "all", "majority" or a number. EffectiveFailQuorum is what it
	// resolves to for the check's current regions. Both omitted for a passive
	// check, which has no regions.
	FailQuorum          *regionquorum.Value `json:"failQuorum,omitempty"`
	EffectiveFailQuorum *int                `json:"effectiveFailQuorum,omitempty"`
	// RegionalIssue is set (detail, with=region_freshness) while some, but
	// fewer than the quorum, of the check's regions are failing: the check is
	// `warning` and no incident opens.
	RegionalIssue *RegionalIssueResponse `json:"regionalIssue,omitempty"`
	LastResult    *LastResultResponse    `json:"lastResult,omitempty"`
	// Discovery is where a check promoted from a listing comes from, and how
	// it stands with its source (spec 2026-12-19-03): on the single-check
	// route, and on the list with with=discovery.
	Discovery        *CheckDiscovery           `json:"discovery,omitempty"`
	LastStatusChange *LastStatusChangeResponse `json:"lastStatusChange,omitempty"`
	CreatedAt        *time.Time                `json:"createdAt,omitempty"`
	// CreatedBy is the users.uid of whoever created the check, omitted when
	// nobody did — the startup job's seeded checks, and everything created
	// before the column existed (spec 2026-09-06-02). The dashboard compares
	// it with the current user's uid to decide whether a demo visitor may
	// offer edit/delete on this row.
	CreatedBy *string `json:"createdBy,omitempty"`

	// TracerouteOnFailure is the per-check path-trace policy (spec
	// 2026-08-21-10): `inherit`, `on` or `off`.
	//
	// A TRI-STATE STRING RATHER THAN A NULLABLE BOOLEAN, and that is a
	// deliberate API choice. Over PATCH a `*bool` cannot express "put this
	// check back to inheriting": an explicit JSON `null` and an absent field
	// both decode to nil, so the third state would be unreachable from the
	// dashboard. The column underneath is still a nullable boolean.
	//
	// ALWAYS EMITTED on read (never omitempty) — a missing field would send
	// the form back to guessing which of the three states it is looking at.
	TracerouteOnFailure string `json:"tracerouteOnFailure"`

	// ReminderIntervalSeconds re-notifies the check's channels while an
	// incident stays open and unacknowledged (spec 2026-10-12-16): null
	// inherits the org default, 0 is off, otherwise 900..86400 seconds.
	// Always emitted, so null is visibly "inherit".
	ReminderIntervalSeconds *int `json:"reminderIntervalSeconds"`

	// Adaptive resolution / flapping settings.
	ReopenCooldownMultiplier *int `json:"reopenCooldownMultiplier,omitempty"`
	FlappingWindowSeconds    int  `json:"flappingWindowSeconds"`
	FlapBackoffFactor        int  `json:"flapBackoffFactor"`
	MaxRecoveryMultiplier    int  `json:"maxRecoveryMultiplier"`

	// Degraded detection (spec 2026-09-22-03). ALWAYS emitted, never
	// omitempty: 0 is a meaningful value for every one of them (it turns a rule
	// off), so a missing field would leave the form unable to tell "off" from
	// "not sent".
	//
	// These are the RESOLVED values, not the raw columns. A check that never
	// configured degraded detection stores NULL for all five, and the API
	// answers with the code default it is actually running under — the wire
	// contract is deliberately unchanged by the nullable-column switch, so a
	// client never has to know where the number came from and the dash0 form's
	// blank-means-default input keeps working.
	DegradedFailures       int  `json:"degradedFailures"`
	DegradedFailuresWindow int  `json:"degradedFailuresWindow"`
	DegradedSlow           int  `json:"degradedSlow"`
	DegradedSlowWindow     int  `json:"degradedSlowWindow"`
	SlowThresholdMs        int  `json:"slowThresholdMs"`
	DegradedEnabled        bool `json:"degradedEnabled"`

	// Inverted flips the meaning of the check's condition (issue #1732): up
	// reports as down, down/timeout report as up, warning reports as down and
	// error stays error. Always present, like DegradedEnabled: false is a
	// meaningful, common state, not an absence to omit.
	Inverted bool `json:"inverted"`

	// FlapState is the check's LIVE adaptive-recovery state (spec
	// 2026-08-24-05) — the effective (lazy-reset-aware) counterpart of the
	// raw flapping_window_seconds/flap_backoff_factor/max_recovery_multiplier
	// config above. Omitted when the flapping feature is off for this check,
	// or when no flap state has accumulated (no outage yet, or the rolling
	// window has since lapsed).
	FlapState *FlapStateResponse `json:"flapState,omitempty"`

	// Sample is true for a check the server seeded at first boot, omitted for
	// an ordinary check; SampleState is then pending, ok or unavailable (spec
	// 2026-12-16-21).
	Sample      bool    `json:"sample,omitempty"`
	SampleState *string `json:"sampleState,omitempty"`

	// Wall-clock incident-tracking periods (seconds), per spec 2026-05-08-02.
	// 0 means "open / resolve immediately on first signal".
	ConfirmationPeriodSeconds int `json:"confirmationPeriodSeconds"`
	RecoveryPeriodSeconds     int `json:"recoveryPeriodSeconds"`

	// EscalationPolicyUID points to the escalation policy that fires when
	// an incident on this check opens. Empty/nil = no policy on the check
	// (the group's policy may still apply at run time).
	EscalationPolicyUID *string `json:"escalationPolicyUid,omitempty"`

	// Scheduling is the read-only scheduling telemetry block (spec
	// 2026-07-01-04 D3). Detail responses only (GET by uid/slug) — list
	// responses never carry it — and omitted until the check's first run
	// produces a cost signal.
	Scheduling *CheckSchedulingResponse `json:"scheduling,omitempty"`
}

// RegionFreshnessResponse is one region's freshness for a check (spec
// 2026-09-25-02): "no result from lauterbourg since 13:41, 2 other regions
// reporting". Region is "" for results that carry no region.
type RegionFreshnessResponse struct {
	Region string `json:"region"`
	// LastResultAt is the region's newest real raw result. Nil when a
	// configured region has none inside the raw retention (about a day).
	LastResultAt *time.Time `json:"lastResultAt"`
	// Stale is true when that result is older than the check's threshold (or
	// missing altogether).
	Stale bool `json:"stale"`
	// Status is the region's newest reading ("up", "down", "timeout",
	// "error", "warning") and StatusSince when it last crossed between failing
	// and passing (spec 2026-09-25-10). Kept for checks with 2+ regions only.
	Status      *string    `json:"status,omitempty"`
	StatusSince *time.Time `json:"statusSince,omitempty"`
}

// FlapStateResponse surfaces a check's live adaptive-recovery (flapping)
// state (spec 2026-08-24-05). FlapCount and EffectiveRecoveryPeriodSeconds
// are both computed as of "now" via models.Check.EffectiveFlapCount /
// EffectiveRecoveryPeriodAt — the lazy-reset-aware values, never the raw
// (possibly stale) flap_count column.
type FlapStateResponse struct {
	// FlapCount is the number of outages counted inside the current rolling
	// flapping window. 1 means "2nd outage within the window" (the first
	// outage that actually counts as a flap) — see models.Check.FlapCount.
	FlapCount int `json:"flapCount"`
	// LastOutageAt is the wall-clock of the most recent outage onset that
	// counted against the window.
	LastOutageAt *time.Time `json:"lastOutageAt,omitempty"`
	// EffectiveRecoveryPeriodSeconds is the stability currently required
	// before an open incident on this check auto-resolves, given FlapCount.
	EffectiveRecoveryPeriodSeconds int `json:"effectiveRecoveryPeriodSeconds"`
}

// CheckSchedulingResponse surfaces the scheduler's per-check telemetry on the
// detail response (spec 2026-07-01-04 D3), derived from the check's
// per-region check_jobs rows (max across regions).
type CheckSchedulingResponse struct {
	// CostEwmaMs is the smoothed execution cost in milliseconds.
	CostEwmaMs float64 `json:"costEwmaMs"`
	// DelayEwmaMs is the smoothed start lateness in milliseconds (pure
	// telemetry; never steers the claim order).
	DelayEwmaMs float64 `json:"delayEwmaMs"`
	// DutyCyclePct is round(100 × cost_ewma_ms / period_ms): the share of a
	// runner slot this check permanently occupies. 100 means the check takes
	// as long to run as its period — a full-time slot hog.
	DutyCyclePct int `json:"dutyCyclePct"`
}

// CheckStatus represents the current status of a check.
type CheckStatus struct {
	LastResult  *string    `json:"lastResult,omitempty"`
	LastChecked *time.Time `json:"lastChecked,omitempty"`
	Uptime24h   *float64   `json:"uptime24h,omitempty"`
}

// LastResultResponse represents the last execution result for a check.
type LastResultResponse struct {
	UID        string         `json:"uid"`
	Status     string         `json:"status"`
	Timestamp  time.Time      `json:"timestamp"`
	DurationMs *float32       `json:"durationMs,omitempty"`
	Output     map[string]any `json:"output,omitempty"`
	Metrics    map[string]any `json:"metrics,omitempty"`
}

// LastStatusChangeResponse represents when and to what status a check last changed.
type LastStatusChangeResponse struct {
	Time   time.Time `json:"time"`
	Status string    `json:"status"`
}

// lastStatusChangeOf builds the `lastStatusChange` embed from the check row
// itself: checks.status_changed_at plus the derived checks.status the UI
// already shows next to it, maintained on the incident path by
// deriveCheckStatus/UpdateCheckStatusAndClocks.
//
// It deliberately does NOT re-derive transitions from `results` any more
// (spec 2026-08-09-07). That query scanned the organization's whole raw
// history, and — because the oldest surviving raw row of a partition always
// looked like a transition — it reported the raw-retention horizon (a
// timestamp that slid forward on every compaction run) for any check that had
// not genuinely changed status inside the retention window.
//
// Contract when checks.status_changed_at is NULL (a check that has never
// recorded a transition): the field is omitted entirely — no fallback to
// created_at, no fallback to the old query. That matches what clients already
// saw for a check with no history.
func lastStatusChangeOf(check *models.Check) *LastStatusChangeResponse {
	if check == nil || check.StatusChangedAt == nil {
		return nil
	}

	return &LastStatusChangeResponse{
		Time: *check.StatusChangedAt,
		// Uppercase to keep the wire value byte-identical in shape to the
		// former result-status serialization ("UP"/"DOWN"/…), which is what
		// the CLI, the Slack/Teams commands and the OpenAPI enum consume.
		Status: strings.ToUpper(check.Status.String()),
	}
}

// StatusNoDataLabel is how a human-facing surface (chat commands, CLI) says
// "stale": the wire keeps the machine token, people read "no data".
const StatusNoDataLabel = "no data"

// StatusChangeLabel renders a lastStatusChange status for humans: the wire
// value ("UP", "DOWN", …) as-is, except STALE, which reads "no data" (spec
// 2026-09-25-02) — "STALE for 3h" means nothing to someone on call.
func StatusChangeLabel(status string) string {
	if strings.EqualFold(status, models.WireStatusStale) {
		return StatusNoDataLabel
	}

	return status
}

// ListChecksOptions contains options for listing checks.
type ListChecksOptions struct {
	IncludeLastResult       bool
	IncludeLastStatusChange bool
	// IncludeDiscovery attaches the discovery object (with=discovery, spec
	// 2026-12-19-03). One query.
	IncludeDiscovery bool
	// GoneFromSource keeps the checks whose thing is gone from the source
	// that listed it (`?goneFromSource=true`).
	GoneFromSource bool
	Labels         map[string]string
	CheckGroupUID  *string
	Query          string
	// Types optionally restricts the listing to given check types (`?type=ssh`).
	// The dashboard's tunnel selector needs "the org's ssh checks" and there is
	// no other primitive for it; comma-separated multi-value, per the API's
	// singular-name convention.
	Types    []string
	Internal *string
	Statuses []models.CheckStatus
	// StatusDisabled also matches disabled checks (`?status=disabled`).
	StatusDisabled bool
	// Sample filters on the first-boot sample marker (`?sample=true|false`,
	// spec 2026-12-16-21); nil lists both.
	Sample *bool
	// Template lists the templates only (`?template=true`, spec
	// 2026-12-17-30); nil or false leaves them out.
	Template *bool
	Cursor   string
	Limit    int
	// Sort opts into an alternate ordering. "group" = group sort_order asc,
	// ungrouped last, then created_at DESC / uid DESC within a bucket.
	// "targetHost" = targetHost ascending, none-of-host/url/target last, then
	// name ascending. "attention" = the dashboard order: enabled checks that
	// need attention first (latest status change first), then healthy enabled
	// checks by name, then disabled checks by name. Empty = the default
	// created_at DESC ordering. The handler validates the value.
	Sort string
}

// PaginationResponse contains pagination metadata.
type PaginationResponse struct {
	Total  int64  `json:"total"`
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit"`
}

// ListChecksResponse is the response for listing checks.
type ListChecksResponse struct {
	Data       []CheckResponse    `json:"data"`
	Pagination PaginationResponse `json:"pagination"`
}

// GetCheckOptions contains optional parameters for getting a single check.
type GetCheckOptions struct {
	IncludeLastResult       bool
	IncludeLastStatusChange bool
	// IncludeRegionFreshness attaches the per-region newest real result
	// (with=region_freshness, spec 2026-09-25-02). One grouped query.
	IncludeRegionFreshness bool
	// IncludeDiscovery attaches the discovery object of a promoted check
	// (spec 2026-12-19-03). One query.
	IncludeDiscovery bool
}

// ListChecks retrieves checks for an organization with pagination and filtering.
//
//nolint:cyclop,gocognit,funlen,gocritic // Complex due to optional field handling and label filtering
func (s *Service) ListChecks(ctx context.Context, orgSlug string, opts ListChecksOptions) (*ListChecksResponse, error) {
	// Get organization by slug
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	sortByGroup := opts.Sort == "group"
	sortByTargetHost := opts.Sort == "targetHost"
	sortByAttention := opts.Sort == sortAttention

	// Build filter
	filter := &models.ListChecksFilter{
		Labels:           opts.Labels,
		CheckGroupUID:    opts.CheckGroupUID,
		Query:            opts.Query,
		Types:            opts.Types,
		Internal:         opts.Internal,
		Statuses:         opts.Statuses,
		StatusDisabled:   opts.StatusDisabled,
		Sample:           opts.Sample,
		Template:         opts.Template,
		GoneFromSource:   opts.GoneFromSource,
		Limit:            opts.Limit,
		SortByGroup:      sortByGroup,
		SortByTargetHost: sortByTargetHost,
		SortByAttention:  sortByAttention,
	}

	// Parse cursor. sort=group and sort=targetHost each carry their own
	// composite cursor; the default ordering keeps the two-part cursor.
	if opts.Cursor != "" {
		if sortByAttention {
			if cursorErr := s.applyAttentionCursor(filter, opts.Cursor); cursorErr != nil {
				return nil, cursorErr
			}
		} else if cursorErr := s.applyListCursor(filter, opts.Cursor, sortByGroup, sortByTargetHost); cursorErr != nil {
			return nil, cursorErr
		}
	}

	// Get checks for the organization
	checks, total, err := s.db.ListChecks(sloghook.WithCallsite(ctx, "checks.list"), org.UID, filter)
	if err != nil {
		return nil, err
	}

	// Detect "has more" and trim
	hasMore := filter.Limit > 0 && len(checks) > filter.Limit
	if hasMore {
		checks = checks[:filter.Limit]
	}

	// Convert to response format
	responses := make([]CheckResponse, len(checks))
	for i, check := range checks {
		responses[i] = s.convertCheckToResponse(check)
	}

	// Fetch labels for all checks
	if len(checks) > 0 {
		checkUIDs := make([]string, len(checks))
		for i, check := range checks {
			checkUIDs[i] = check.UID
		}

		labelsMap, err := s.db.GetLabelsForChecks(ctx, checkUIDs)
		if err != nil {
			return nil, err
		}

		// Attach labels to responses
		for i := range responses {
			if labels, ok := labelsMap[checks[i].UID]; ok && len(labels) > 0 {
				labelMap := make(map[string]string)
				for _, label := range labels {
					labelMap[label.Key] = label.Value
				}
				responses[i].Labels = labelMap
				applyTemplateProjection(&responses[i], checks[i])
			}
		}
	}

	// If last result is requested, fetch them in a single query
	if opts.IncludeLastResult && len(checks) > 0 {
		checkUIDs := make([]string, len(checks))
		for i, check := range checks {
			checkUIDs[i] = check.UID
		}

		lastResults, err := s.db.GetLastResultForChecks(ctx, org.UID, checkUIDs)
		if err != nil {
			return nil, err
		}

		// Attach last results to responses — slim shape (no output/metrics):
		// list consumers only read status/durationMs (spec 2026-07-06-01 Part B).
		for i := range responses {
			if result, ok := lastResults[checks[i].UID]; ok {
				responses[i].LastResult = s.convertResultToLastResultResponseSlim(result)
			}
		}
	}

	// Last status change comes straight off the check rows already in hand —
	// no extra query at all (spec 2026-08-09-07). IncludeLastStatusChange is
	// now purely response-shaping.
	if opts.IncludeLastStatusChange {
		for i := range responses {
			responses[i].LastStatusChange = lastStatusChangeOf(checks[i])
		}
	}

	if opts.IncludeDiscovery {
		found, discErr := s.discoveryOf(ctx, checks)
		if discErr != nil {
			return nil, discErr
		}

		for i := range responses {
			responses[i].Discovery = found[checks[i].UID]
		}
	}

	// Build next cursor. sort=group emits the composite cursor carrying the
	// last row's effective group sort key (scanned into GroupSortKey by the
	// store) so the next page resumes at the right group boundary. sort=
	// targetHost similarly carries the scanned TargetHostSortKey plus the
	// tiebreaker name.
	var nextCursor string
	if hasMore && len(checks) > 0 {
		lastCheck := checks[len(checks)-1]
		switch {
		case sortByAttention:
			nextCursor = s.encodeAttentionCursor(lastCheck)
		case sortByGroup:
			nextCursor = s.encodeGroupCursor(lastCheck.GroupSortKey, lastCheck.CreatedAt, lastCheck.UID)
		case sortByTargetHost:
			name := ""
			if lastCheck.Name != nil {
				name = *lastCheck.Name
			}
			nextCursor = s.encodeTargetHostCursor(lastCheck.TargetHostSortKey, name, lastCheck.UID)
		default:
			nextCursor = s.encodeCursor(lastCheck.CreatedAt, lastCheck.UID)
		}
	}

	limit := opts.Limit
	if limit == 0 {
		limit = len(responses)
	}

	return &ListChecksResponse{
		Data: responses,
		Pagination: PaginationResponse{
			Total:  total,
			Cursor: nextCursor,
			Limit:  limit,
		},
	}, nil
}

// applyListCursor decodes the pagination cursor and populates the filter's
// cursor fields. sort=group expects the composite (group key, created_at, uid)
// cursor; sort=targetHost expects the composite (target host key, name, uid)
// cursor; the default ordering expects the two-part (created_at, uid) cursor.
func (s *Service) applyListCursor(
	filter *models.ListChecksFilter, cursor string, sortByGroup, sortByTargetHost bool,
) error {
	if sortByGroup {
		groupKey, ts, uid, err := s.decodeGroupCursor(cursor)
		if err != nil {
			return ErrInvalidCursor
		}
		filter.CursorGroupSortKey = &groupKey
		filter.CursorCreatedAt = &ts
		filter.CursorUID = &uid

		return nil
	}

	if sortByTargetHost {
		hostKey, name, uid, err := s.decodeTargetHostCursor(cursor)
		if err != nil {
			return ErrInvalidCursor
		}
		filter.CursorTargetHostKey = &hostKey
		filter.CursorTargetHostName = &name
		filter.CursorUID = &uid

		return nil
	}

	ts, uid, err := s.decodeCursor(cursor)
	if err != nil {
		return ErrInvalidCursor
	}
	filter.CursorCreatedAt = &ts
	filter.CursorUID = &uid

	return nil
}

func (s *Service) encodeCursor(createdAt time.Time, uid string) string {
	cursorStr := fmt.Sprintf("%s|%s", createdAt.Format(time.RFC3339Nano), uid)
	return base64.URLEncoding.EncodeToString([]byte(cursorStr))
}

func (s *Service) decodeCursor(cursor string) (time.Time, string, error) {
	decoded, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", err
	}

	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return time.Time{}, "", ErrInvalidCursor
	}

	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", err
	}

	return ts, parts[1], nil
}

// encodeGroupCursor encodes the composite sort=group cursor: the effective
// group sort key, then the created_at/uid pair, pipe-delimited. Distinct from
// the two-part default cursor so decodeGroupCursor can reject a default cursor
// fed to a group listing (and vice versa).
func (s *Service) encodeGroupCursor(groupSortKey int64, createdAt time.Time, uid string) string {
	cursorStr := fmt.Sprintf("%d|%s|%s", groupSortKey, createdAt.Format(time.RFC3339Nano), uid)
	return base64.URLEncoding.EncodeToString([]byte(cursorStr))
}

func (s *Service) decodeGroupCursor(cursor string) (int64, time.Time, string, error) {
	decoded, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, time.Time{}, "", err
	}

	parts := strings.SplitN(string(decoded), "|", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return 0, time.Time{}, "", ErrInvalidCursor
	}

	groupSortKey, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, time.Time{}, "", ErrInvalidCursor
	}

	ts, err := time.Parse(time.RFC3339Nano, parts[1])
	if err != nil {
		return 0, time.Time{}, "", err
	}

	return groupSortKey, ts, parts[2], nil
}

// targetHostCursorPayload is the composite sort=targetHost cursor: the
// scanned TargetHostSortKey, then name, then uid as the final tiebreaker.
// JSON-encoded (rather than pipe-delimited like the other cursors) because
// both the sort key (derived from free-form config) and name are
// user-controlled text that could itself contain "|".
type targetHostCursorPayload struct {
	Host string `json:"h"`
	Name string `json:"n"`
	UID  string `json:"u"`
}

// encodeTargetHostCursor encodes the composite sort=targetHost cursor.
// targetHostCursorPayload is a plain string struct, so Marshal cannot fail in
// practice; the error is still checked (never ignored) to satisfy errchkjson
// and because an encode failure should yield an empty (invalid, rejected on
// decode) cursor rather than a corrupt one.
func (s *Service) encodeTargetHostCursor(hostKey, name, uid string) string {
	payload, err := json.Marshal(targetHostCursorPayload{Host: hostKey, Name: name, UID: uid})
	if err != nil {
		return ""
	}

	return base64.URLEncoding.EncodeToString(payload)
}

func (s *Service) decodeTargetHostCursor(cursor string) (string, string, string, error) {
	decoded, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", "", err
	}

	var payload targetHostCursorPayload
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return "", "", "", ErrInvalidCursor
	}

	if payload.UID == "" {
		return "", "", "", ErrInvalidCursor
	}

	return payload.Host, payload.Name, payload.UID, nil
}

// sortAttention is the sort value of the dashboard order (spec 2026-12-18-10).
const sortAttention = "attention"

// attentionCursorPayload is the composite sort=attention cursor: the bucket,
// the status change time (bucket 0 only, nil when the row has none), the name
// key (buckets 1 and 2 only), then uid. JSON-encoded because the name key is
// user-controlled text. Sort carries "attention" so the cursor of another sort
// (the JSON sort=targetHost one included) is refused rather than misread.
type attentionCursorPayload struct {
	Sort      string     `json:"s"`
	Bucket    int        `json:"b"`
	ChangedAt *time.Time `json:"t,omitempty"`
	NameKey   string     `json:"n,omitempty"`
	UID       string     `json:"u"`
}

// encodeAttentionCursor encodes the sort=attention cursor of the last row of
// a page, from the keys the store selected (AttentionBucket, AttentionNameKey).
func (s *Service) encodeAttentionCursor(last *models.Check) string {
	payload := attentionCursorPayload{Sort: sortAttention, Bucket: last.AttentionBucket, UID: last.UID}
	if last.AttentionBucket == 0 {
		payload.ChangedAt = last.StatusChangedAt
	} else {
		payload.NameKey = last.AttentionNameKey
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return ""
	}

	return base64.URLEncoding.EncodeToString(encoded)
}

// applyAttentionCursor decodes a sort=attention cursor into the filter. Any
// other cursor, or a malformed one, is ErrInvalidCursor.
func (s *Service) applyAttentionCursor(filter *models.ListChecksFilter, cursor string) error {
	decoded, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return ErrInvalidCursor
	}

	var payload attentionCursorPayload
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return ErrInvalidCursor
	}

	if payload.Sort != sortAttention || payload.UID == "" || payload.Bucket < 0 || payload.Bucket > 2 {
		return ErrInvalidCursor
	}

	bucket := payload.Bucket
	nameKey := payload.NameKey
	uid := payload.UID
	filter.CursorAttentionBucket = &bucket
	filter.CursorAttentionChangedAt = payload.ChangedAt
	filter.CursorAttentionNameKey = &nameKey
	filter.CursorUID = &uid

	return nil
}

// CreateCheckRequest represents a request to create a new check.
type CreateCheckRequest struct {
	Name          string         `json:"name"`
	Slug          string         `json:"slug"`
	Description   string         `json:"description"`
	CheckGroupUID *string        `json:"checkGroupUid"`
	Type          string         `json:"type"`
	Config        map[string]any `json:"config"`
	// SealedSecrets is a client-sealed secret map (spec 2026-11-08-01): the
	// server never receives those secrets in plaintext. Private regions only.
	SealedSecrets *SealedSecretsRequest `json:"sealedSecrets,omitempty"`
	Regions       []string              `json:"regions"`
	// Placement is `pinned` or `auto` (spec 2026-09-25-06). Absent: an
	// explicit regions list means pinned; otherwise the check is placed
	// automatically (unless the org's default_regions names a private
	// location).
	Placement *string `json:"placement,omitempty"`
	// RegionCount is N for an automatic placement (default 2); RegionPool
	// restricts its candidates to these cloud slugs (empty = any). Either one
	// implies placement auto.
	RegionCount *int     `json:"regionCount,omitempty"`
	RegionPool  []string `json:"regionPool,omitempty"`
	Enabled     *bool    `json:"enabled"`
	// Internal is DECODED ONLY SO IT CAN BE REFUSED (spec 2026-08-27-01).
	// Any non-nil value — including an explicit `false` — fails the request
	// with ErrInternalFieldNotWritable. See that error for why.
	Internal *bool             `json:"internal,omitempty"`
	Period   *string           `json:"period"`
	Labels   map[string]string `json:"labels"`

	// RegionSpread is the optional inter-region scheduling offset (spec
	// 2026-07-20-05), a duration string like the period. Absent/empty = the
	// default of period/region_count; "0s" fires all regions together. Must
	// satisfy 0 <= regionSpread < period.
	RegionSpread *string `json:"regionSpread,omitempty"`

	// Wall-clock incident-tracking periods (seconds), per spec
	// 2026-05-08-02. 0 means "open / resolve immediately on first signal".
	ConfirmationPeriodSeconds *int `json:"confirmationPeriodSeconds,omitempty"`
	RecoveryPeriodSeconds     *int `json:"recoveryPeriodSeconds,omitempty"`

	// TracerouteOnFailure is the per-check path-trace policy (spec
	// 2026-08-21-10): `inherit`, `on` or `off`. Absent leaves it unchanged
	// (create: inherit); `inherit` is what puts a check that had an explicit
	// answer back under the org default.
	TracerouteOnFailure *string `json:"tracerouteOnFailure,omitempty"`
	// ReminderIntervalSeconds (spec 2026-10-12-16): null or absent inherits
	// the org default, 0 is off, otherwise 900..86400 seconds.
	ReminderIntervalSeconds *int `json:"reminderIntervalSeconds,omitempty"`
	// FailQuorum is how many of the check's regions must be failing, for the
	// confirmation period, before it is down (spec 2026-09-25-10): "default",
	// "all", "majority" or a whole number (a JSON number or string). Absent
	// leaves it unchanged (create: default).
	FailQuorum *regionquorum.Value `json:"failQuorum,omitempty"`

	// Adaptive resolution / flapping settings.
	ReopenCooldownMultiplier *int `json:"reopenCooldownMultiplier,omitempty"`
	FlappingWindowSeconds    *int `json:"flappingWindowSeconds,omitempty"`
	FlapBackoffFactor        *int `json:"flapBackoffFactor,omitempty"`
	MaxRecoveryMultiplier    *int `json:"maxRecoveryMultiplier,omitempty"`

	// Degraded detection (spec 2026-09-22-03): M of the last N countable probes.
	// 0 for an M turns that rule off; slowThresholdMs 0 turns the slow rule off.
	// nil leaves the value untouched (create -> code default; update ->
	// unchanged).
	DegradedFailures       *int  `json:"degradedFailures,omitempty"`
	DegradedFailuresWindow *int  `json:"degradedFailuresWindow,omitempty"`
	DegradedSlow           *int  `json:"degradedSlow,omitempty"`
	DegradedSlowWindow     *int  `json:"degradedSlowWindow,omitempty"`
	SlowThresholdMs        *int  `json:"slowThresholdMs,omitempty"`
	DegradedEnabled        *bool `json:"degradedEnabled,omitempty"`
	// Inverted flips the meaning of the check's condition (issue #1732).
	// nil leaves it untouched (create -> false; update -> unchanged).
	Inverted *bool `json:"inverted,omitempty"`

	// EscalationPolicyUID points to the escalation policy that fires when
	// an incident on this check opens.
	EscalationPolicyUID *string `json:"escalationPolicyUid,omitempty"`
}

// CreateCheck creates a new check for an organization.
//
//nolint:cyclop,funlen,gocritic,gocognit // Complex due to validation and field handling
func (s *Service) CreateCheck(ctx context.Context, orgSlug string, req CreateCheckRequest) (CheckResponse, error) {
	// Version 1 of the check's history names the caller (spec 2026-10-03-06).
	ctx = withCallerChangeSource(ctx)
	// A freshly generated script records origin ai_generate (spec 2026-10-03-07).
	markAIGenerated(ctx, req.Type, req.Config, nil)

	// Get organization by slug
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	// EVERY request-level rule this path enforces lives in planCreateCheck,
	// which writes nothing and hands back the resolved values used below. The
	// import dry run calls the same function, which is what makes a dry run
	// that says "all good" mean the real run will succeed (spec
	// 2026-09-10-01) — the two cannot drift because there is only one copy.
	plan, err := s.planCreateCheck(ctx, org, req, 0)
	if err != nil {
		return CheckResponse{}, err
	}

	spec := plan.spec
	userProvidedSlug, resolvedRegions, effective := plan.userProvidedSlug, plan.regions, plan.effective

	// Handle slug conflicts
	finalSlug, err := s.ensureUniqueSlug(ctx, org.UID, spec.Slug, userProvidedSlug)
	if err != nil {
		return CheckResponse{}, err
	}

	// Create check with unique slug
	check := models.NewCheck(org.UID, finalSlug, req.Type)

	// Record the creator for EVERY caller, not only demo sessions — "who made
	// this" is useful audit data in its own right, and a column populated on
	// one path only is a column nobody can trust. Nil when there is no human
	// caller (the startup job's seeded catalog), which is precisely what
	// makes those checks immutable to a demo session.
	check.CreatedBy = createdByForCaller(ctx)

	// Set check group, resolved within the org (a UID or a slug).
	if req.CheckGroupUID != nil && *req.CheckGroupUID != "" {
		groupUID, groupErr := s.resolveCheckGroupUID(ctx, org.UID, *req.CheckGroupUID)
		if groupErr != nil {
			return CheckResponse{}, groupErr
		}

		check.CheckGroupUID = &groupUID
	}

	// A team creates checks inside its groups only (spec 2026-12-08-03).
	if !teamaccess.FromContext(ctx).CanEditIn(check.CheckGroupUID) {
		return CheckResponse{}, teamaccess.ErrForbidden
	}

	// Set the name from the validated spec, falling back to the resolved slug.
	//
	// The fallback is what keeps the "a check always has a non-blank name"
	// invariant true for the check types whose Validate derives no name at all
	// (tcp, udp, icmp, …). Before spec 2026-09-11-02 those checks were stored
	// with a NULL name, which exports as an absent `name` key — a document
	// ValidateDocument and the import path both reject. The slug is the same
	// answer the backfill migration gives existing rows, and the one
	// checkDisplayName has always rendered for them.
	resolvedName := spec.Name
	if strings.TrimSpace(resolvedName) == "" {
		resolvedName = finalSlug
	}

	check.Name = &resolvedName

	// Set description
	if req.Description != "" {
		check.Description = &req.Description
	}

	// The resolved region set must be on the model before applyEncryption
	// runs: credential sealing keys off the check's private regions.
	check.Regions = resolvedRegions
	plan.placement.applyTo(check)

	// Split the (already normalized and validated) config's secrets out and
	// encrypt them under the org DEK — and/or seal them to the private
	// region's agents — before persisting. Plaintext fallback when no master
	// key is configured.
	switch {
	case req.SealedSecrets != nil:
		if sealErr := s.applyClientSealing(ctx, check, effective, req.Config, req.SealedSecrets); sealErr != nil {
			return CheckResponse{}, sealErr
		}
	case req.Config != nil:
		if encErr := s.applyEncryption(ctx, check, effective); encErr != nil {
			return CheckResponse{}, encErr
		}
	}

	// Set enabled (default is true from NewCheck)
	if req.Enabled != nil {
		check.Enabled = *req.Enabled
	}

	// No internal flag to set: a request carrying one was refused at the top
	// of this function (spec 2026-08-27-01), so every check created here is a
	// normal, fully metered customer check.

	// Set period: the request's own value when it proposed one (already
	// parsed and bounds-checked against the type by planCreateCheck via
	// planPeriod, above); otherwise the type's own default via
	// defaultPeriodForType (spec 2026-09-11-07), replacing NewCheck's flat
	// one-minute constant — a type with a MinPeriod above one minute (ssl,
	// domain, dnsbl, js, browser) must not silently start out below its own
	// floor. See NewCheck's own comment for why NewCheck keeps that flat
	// constant instead of resolving it there.
	if req.Period != nil && *req.Period != "" {
		duration, err := scanPeriod(*req.Period) //nolint:govet
		if err != nil {
			return CheckResponse{}, err
		}
		check.Period = duration
	} else {
		check.Period = timeutils.Duration(defaultPeriodForType(req.Type))
	}

	// The remaining request-level guards — regionSpread's bound, the
	// tracerouteOnFailure enum, the flapping knobs' floors, and the incident
	// periods' bound — already ran inside planCreateCheck, against the same
	// effective period computed there. The fields are set from the (now
	// known-valid) request below.

	// Set the optional inter-region spread override (spec 2026-07-20-05).
	// Empty string = default. Bound already checked above.
	if req.RegionSpread != nil && *req.RegionSpread != "" {
		spread, err := scanRegionSpread(*req.RegionSpread) //nolint:govet
		if err != nil {
			return CheckResponse{}, err
		}
		check.RegionSpread = &spread
	}

	// Set adaptive resolution / flapping settings.
	check.ReopenCooldownMultiplier = req.ReopenCooldownMultiplier

	if req.TracerouteOnFailure != nil {
		// Enum already checked above; ok is always true here.
		value, _ := parseTraceroutePolicy(*req.TracerouteOnFailure)
		check.TracerouteOnFailure = value
	}

	// Range already checked by planCreateCheck.
	check.ReminderIntervalSeconds = copyIntPtr(req.ReminderIntervalSeconds)

	if req.FailQuorum != nil {
		// Already checked above. A passive check drops it on insert
		// (models.Check.NormalizePassiveRegions).
		stored, fqErr := storedFailQuorum(req.FailQuorum)
		if fqErr != nil {
			return CheckResponse{}, fqErr
		}

		check.FailQuorum = stored
	}

	if req.FlappingWindowSeconds != nil {
		check.FlappingWindowSeconds = *req.FlappingWindowSeconds
	}
	if req.FlapBackoffFactor != nil {
		check.FlapBackoffFactor = *req.FlapBackoffFactor
	}
	if req.MaxRecoveryMultiplier != nil {
		check.MaxRecoveryMultiplier = *req.MaxRecoveryMultiplier
	}

	if vErr := applyDegradedCreate(check, &req); vErr != nil {
		return CheckResponse{}, vErr
	}

	// Inverted flips the meaning of the check's condition at save time
	// (issue #1732). nil means "not requested" -> false, the safe default; an
	// explicit false is indistinguishable from it, which is fine on create.
	if req.Inverted != nil {
		check.Inverted = *req.Inverted
	}

	if req.ConfirmationPeriodSeconds != nil {
		check.ConfirmationPeriodSeconds = *req.ConfirmationPeriodSeconds
	}
	if req.RecoveryPeriodSeconds != nil {
		check.RecoveryPeriodSeconds = *req.RecoveryPeriodSeconds
	}

	if req.EscalationPolicyUID != nil && *req.EscalationPolicyUID != "" {
		check.EscalationPolicyUID = req.EscalationPolicyUID
	}

	// Create check in DB. The slug resolved above is an optimistic guess: a
	// concurrent create in this org can claim it in the gap before the insert,
	// so the insert re-resolves and retries rather than surfacing the raw
	// unique-index violation.
	if errCreate := s.insertCheckResolvingSlugRace(
		ctx, org.UID, spec.Slug, userProvidedSlug, check,
	); errCreate != nil {
		return CheckResponse{}, errCreate
	}

	// Handle labels if provided. Keys and values were validated at the top of
	// this function, so anything failing here is infrastructure (DB down
	// mid-item, a unique race) — and the check row is ALREADY written. It must
	// not survive: see compensateFailedCreate (spec 2026-09-10-01).
	if len(req.Labels) > 0 {
		if labelErr := s.attachLabels(ctx, org.UID, check.UID, req.Labels); labelErr != nil {
			return CheckResponse{}, s.compensateFailedCreate(ctx, check, labelErr)
		}
	}

	// Auto-attach default connections
	defaultConnections, err := s.db.ListDefaultChannels(ctx, org.UID)
	if err == nil {
		for _, conn := range defaultConnections {
			checkConn := models.NewCheckConnection(check.UID, conn.UID, org.UID)
			_ = s.db.CreateCheckConnection(ctx, checkConn)
		}
	}

	// Emit check.created event
	if err := s.emitEvent(ctx, org.UID, models.EventTypeCheckCreated, check); err != nil {
		slog.WarnContext(ctx, "failed to emit check.created event", "error", err)
		// Don't fail check creation for event emission errors
	}

	s.announceTaskJobs(ctx, check.Type, check.UID)

	// Activation funnel: idempotent — only fires for the org's first check.
	// A check the server created on its own (a private location's liveness
	// monitor) is not the org activating anything.
	if !isSystemCreate(ctx) {
		activation.Emit(ctx, s.db, org.UID,
			models.EventTypeOrgActivationFirstCheckCreated,
			activation.SourceAPI, "")
	}

	// Fetch the check with labels for response
	response := s.convertCheckToResponse(check)
	if len(req.Labels) > 0 {
		response.Labels = req.Labels
		applyTemplateProjection(&response, check)
	}

	// The check is already written at this point — a region-capability mismatch
	// (IPv6, headless Chrome) is reported, never enforced.
	response.Warnings = append(
		s.regionCapabilityWarnings(ctx, org.UID, check.Type, check.Config, check.Regions),
		plan.placement.warnings...,
	)

	// A brand-new check that matches a status page selector has to appear on
	// that page with no manual action — that is the entire point of dynamic
	// sections (spec 2026-08-29-11).
	s.reconcileStatusPageSelectors(ctx, org.UID)

	return response, nil
}

// GetCheck retrieves a single check by UID or slug.
func (s *Service) GetCheck(
	ctx context.Context, orgSlug, identifier string, opts GetCheckOptions,
) (CheckResponse, error) {
	// Get organization by slug
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	// Resolve check by UID or slug (auto-detected)
	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || check == nil {
		return CheckResponse{}, ErrCheckNotFound
	}

	// Convert to response
	response := s.convertCheckToResponse(check)

	// Attach the read-only scheduling telemetry (spec 2026-07-01-04 D3).
	// Detail-only by design: a single indexed lookup by check_uid here, no
	// join fan-out on list responses.
	if schedErr := s.attachSchedulingInfo(ctx, check, &response); schedErr != nil {
		return CheckResponse{}, schedErr
	}

	// Needs-re-seal flag for private-region checks (spec 2026-07-16-02).
	// Detail-only: it costs an agent lookup per private region.
	response.NeedsReseal = s.computeNeedsReseal(ctx, check)

	// A plugin-type check whose regions have no worker that loaded the
	// plugin never runs there (spec 2026-10-17-05 §17). Detail-only, and a
	// no-op for every other type.
	response.RegionWarnings = s.pluginRegionWarnings(ctx, org.UID, check.Type, check.Regions)

	// Fetch and attach labels
	labels, err := s.db.GetLabelsForCheck(ctx, check.UID)
	if err != nil {
		return CheckResponse{}, fmt.Errorf("failed to get labels: %w", err)
	}
	if len(labels) > 0 {
		labelMap := make(map[string]string)
		for _, label := range labels {
			labelMap[label.Key] = label.Value
		}
		response.Labels = labelMap
		applyTemplateProjection(&response, check)
		// Detail-only: the state of a linked check against its template
		// (spec 2026-12-17-31).
		s.attachTemplateLinkState(ctx, &response)
	}

	// Fetch last result if requested
	if opts.IncludeLastResult {
		lastResults, err := s.db.GetLastResultForChecks(ctx, org.UID, []string{check.UID})
		if err != nil {
			return CheckResponse{}, fmt.Errorf("failed to get last result: %w", err)
		}
		if result, ok := lastResults[check.UID]; ok {
			response.LastResult = s.convertResultToLastResultResponse(result)
		}
	}

	// Last status change is carried by the check row itself — no query
	// (spec 2026-08-09-07), same contract as the list path.
	if opts.IncludeLastStatusChange {
		response.LastStatusChange = lastStatusChangeOf(check)
	}

	if err := s.attachDetailExtras(ctx, check, opts, &response); err != nil {
		return CheckResponse{}, err
	}

	return response, nil
}

// attachDetailExtras attaches the optional parts of the single-check route
// that cost a query: the region freshness and the discovery object.
func (s *Service) attachDetailExtras(
	ctx context.Context, check *models.Check, opts GetCheckOptions, response *CheckResponse,
) error {
	if opts.IncludeRegionFreshness {
		freshness, freshErr := s.regionFreshness(ctx, check)
		if freshErr != nil {
			return freshErr
		}

		response.RegionFreshness = freshness

		if statesErr := s.attachRegionStates(ctx, check, response); statesErr != nil {
			return statesErr
		}
	}

	if opts.IncludeDiscovery {
		found, discErr := s.discoveryOf(ctx, []*models.Check{check})
		if discErr != nil {
			return discErr
		}

		response.Discovery = found[check.UID]
	}

	return nil
}

// regionFreshness builds the per-region freshness list: every region that
// produced a real raw result, plus every configured region that did not (with
// a nil time — silent for longer than the raw retention, or never ran).
func (s *Service) regionFreshness(ctx context.Context, check *models.Check) ([]RegionFreshnessResponse, error) {
	rows, err := s.db.ListLastRealResultPerRegion(ctx, check.OrganizationUID, check.UID)
	if err != nil {
		return nil, fmt.Errorf("failed to get region freshness: %w", err)
	}

	return BuildRegionFreshness(check, rows, s.now()), nil
}

// BuildRegionFreshness is the pure half of regionFreshness, shared with the MCP
// diagnose tool. Rows keep the query's region order; configured regions with
// no row are appended in their configured order. When the check has configured
// regions, rows for any other region (one the check was moved out of, e.g. by
// automatic placement) are dropped: their silence is expected. With no
// configured regions there is nothing to compare against and rows pass through.
func BuildRegionFreshness(
	check *models.Check, rows []models.RegionLastResult, now time.Time,
) []RegionFreshnessResponse {
	threshold := check.StaleThreshold()
	out := make([]RegionFreshnessResponse, 0, len(rows)+len(check.Regions))
	seen := make(map[string]bool, len(rows))

	placed := make(map[string]bool, len(check.Regions))
	for _, region := range check.Regions {
		placed[region] = true
	}

	for i := range rows {
		if len(placed) > 0 && !placed[rows[i].Region] {
			continue
		}

		at := rows[i].LastResultAt
		seen[rows[i].Region] = true
		out = append(out, RegionFreshnessResponse{
			Region:       rows[i].Region,
			LastResultAt: &at,
			Stale:        now.Sub(at) > threshold,
		})
	}

	for _, region := range check.Regions {
		if seen[region] {
			continue
		}

		seen[region] = true
		out = append(out, RegionFreshnessResponse{Region: region, Stale: true})
	}

	return out
}

// UpdateCheckRequest represents a request to update a check.
type UpdateCheckRequest struct {
	Name          *string         `json:"name,omitempty"`
	Slug          *string         `json:"slug,omitempty"`
	Description   *string         `json:"description,omitempty"`
	CheckGroupUID *string         `json:"checkGroupUid"`
	Config        *map[string]any `json:"config,omitempty"`
	// SealedSecrets replaces the check's secrets with a client-sealed blob
	// (spec 2026-11-08-01). It must cover every stored secret key.
	SealedSecrets *SealedSecretsRequest `json:"sealedSecrets,omitempty"`
	// Regions set to a non-empty list pins the check to it; an empty list
	// puts the check back on the default placement (spec 2026-09-25-06).
	Regions *[]string `json:"regions,omitempty"`
	// Placement switches the placement intent. `pinned` without regions
	// freezes the current placement; `auto` without regionCount keeps the
	// current region count.
	Placement   *string   `json:"placement,omitempty"`
	RegionCount *int      `json:"regionCount,omitempty"`
	RegionPool  *[]string `json:"regionPool,omitempty"`
	Enabled     *bool     `json:"enabled,omitempty"`
	// ResolveOpenIncidents closes the check's open incidents with resolution
	// type `check_disabled` in the same write. Only valid alongside
	// `enabled: false` (spec 2026-10-23-01).
	ResolveOpenIncidents *bool `json:"resolveOpenIncidents,omitempty"`
	// Internal is decoded only so it can be refused — see
	// ErrInternalFieldNotWritable (spec 2026-08-27-01).
	Internal *bool              `json:"internal,omitempty"`
	Period   *string            `json:"period,omitempty"`
	Labels   *map[string]string `json:"labels,omitempty"`
	// Sample false keeps a first-boot sample: it becomes an ordinary check
	// (spec 2026-12-16-21). true is refused: a check cannot become a sample.
	Sample *bool `json:"sample,omitempty"`

	// RegionSpread is the optional inter-region scheduling offset override
	// (spec 2026-07-20-05). A duration string sets it; an explicit empty
	// string "" clears it back to the period/region_count default; absent
	// (nil) leaves it unchanged.
	RegionSpread *string `json:"regionSpread,omitempty"`

	// EscalationPolicyUID points to the escalation policy that fires when
	// an incident on this check opens. nil = no policy on the check
	// itself (the group's policy may still apply); empty string = clear.
	EscalationPolicyUID *string `json:"escalationPolicyUid,omitempty"`

	// Wall-clock incident-tracking periods (seconds), per spec
	// 2026-05-08-02. 0 means "open / resolve immediately on first signal".
	ConfirmationPeriodSeconds *int `json:"confirmationPeriodSeconds,omitempty"`
	RecoveryPeriodSeconds     *int `json:"recoveryPeriodSeconds,omitempty"`

	// TracerouteOnFailure is the per-check path-trace policy (spec
	// 2026-08-21-10): `inherit`, `on` or `off`. Absent leaves it unchanged
	// (create: inherit); `inherit` is what puts a check that had an explicit
	// answer back under the org default.
	TracerouteOnFailure *string `json:"tracerouteOnFailure,omitempty"`
	// ReminderIntervalSeconds (spec 2026-10-12-16): absent leaves it
	// unchanged, null puts the check back on the org default, 0 is off,
	// otherwise 900..86400 seconds.
	ReminderIntervalSeconds OptionalInt `json:"reminderIntervalSeconds,omitzero"`
	// FailQuorum is how many of the check's regions must be failing, for the
	// confirmation period, before it is down (spec 2026-09-25-10): "default",
	// "all", "majority" or a whole number (a JSON number or string). Absent
	// leaves it unchanged (create: default).
	FailQuorum *regionquorum.Value `json:"failQuorum,omitempty"`

	// Adaptive resolution / flapping settings.
	ReopenCooldownMultiplier *int `json:"reopenCooldownMultiplier,omitempty"`
	FlappingWindowSeconds    *int `json:"flappingWindowSeconds,omitempty"`
	FlapBackoffFactor        *int `json:"flapBackoffFactor,omitempty"`
	MaxRecoveryMultiplier    *int `json:"maxRecoveryMultiplier,omitempty"`

	// Degraded detection (spec 2026-09-22-03): M of the last N countable probes.
	// 0 for an M turns that rule off; slowThresholdMs 0 turns the slow rule off.
	// nil leaves the value untouched (create -> code default; update ->
	// unchanged).
	DegradedFailures       *int  `json:"degradedFailures,omitempty"`
	DegradedFailuresWindow *int  `json:"degradedFailuresWindow,omitempty"`
	DegradedSlow           *int  `json:"degradedSlow,omitempty"`
	DegradedSlowWindow     *int  `json:"degradedSlowWindow,omitempty"`
	SlowThresholdMs        *int  `json:"slowThresholdMs,omitempty"`
	DegradedEnabled        *bool `json:"degradedEnabled,omitempty"`
	// Inverted flips the meaning of the check's condition (issue #1732).
	// nil leaves it untouched (update -> unchanged).
	Inverted *bool `json:"inverted,omitempty"`
}

// UpsertCheckRequest represents a request to create or update a check by slug.
//
// DependsOn is a pointer-typed slice so the handler can distinguish three
// states: absent (nil — leave existing edges alone), explicit empty
// (`*req.DependsOn == nil` after decode is impossible; an explicit `[]` decodes
// to a non-nil zero-length slice — wipe all edges for this check), and
// non-empty (set the edges to exactly this list).
type UpsertCheckRequest struct {
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	CheckGroupUID *string        `json:"checkGroupUid"`
	Type          string         `json:"type"`
	Config        map[string]any `json:"config"`
	Regions       []string       `json:"regions,omitempty"`
	// Placement / RegionCount / RegionPool (spec 2026-09-25-06). A document
	// is declarative: `placement: auto` with no regionPool means "any region",
	// and switches an existing pinned check even though `regions` is empty.
	Placement   *string   `json:"placement,omitempty"`
	RegionCount *int      `json:"regionCount,omitempty"`
	RegionPool  *[]string `json:"regionPool,omitempty"`
	Enabled     *bool     `json:"enabled"`
	// Internal is decoded only so it can be refused — see
	// ErrInternalFieldNotWritable (spec 2026-08-27-01).
	Internal *bool             `json:"internal,omitempty"`
	Period   *string           `json:"period"`
	Labels   map[string]string `json:"labels"`

	// Wall-clock incident-tracking periods (seconds), per spec
	// 2026-05-08-02. 0 means "open / resolve immediately on first signal".
	ConfirmationPeriodSeconds *int `json:"confirmationPeriodSeconds,omitempty"`
	RecoveryPeriodSeconds     *int `json:"recoveryPeriodSeconds,omitempty"`

	// TracerouteOnFailure is the per-check path-trace policy: `inherit`, `on`
	// or `off`. nil leaves it unchanged.
	TracerouteOnFailure *string `json:"tracerouteOnFailure,omitempty"`
	// ReminderIntervalSeconds (spec 2026-10-12-16): absent leaves it
	// unchanged, null inherits the org default, 0 is off, otherwise
	// 900..86400 seconds.
	ReminderIntervalSeconds OptionalInt `json:"reminderIntervalSeconds,omitzero"`
	// FailQuorum is how many of the check's regions must be failing, for the
	// confirmation period, before it is down (spec 2026-09-25-10): "default",
	// "all", "majority" or a whole number (a JSON number or string). Absent
	// leaves it unchanged (create: default).
	FailQuorum *regionquorum.Value `json:"failQuorum,omitempty"`

	// Adaptive resolution / flapping settings. nil leaves the value untouched
	// (create → system default; update → unchanged).
	ReopenCooldownMultiplier *int `json:"reopenCooldownMultiplier,omitempty"`
	FlappingWindowSeconds    *int `json:"flappingWindowSeconds,omitempty"`
	FlapBackoffFactor        *int `json:"flapBackoffFactor,omitempty"`
	MaxRecoveryMultiplier    *int `json:"maxRecoveryMultiplier,omitempty"`

	// Degraded detection (spec 2026-09-22-03): M of the last N countable
	// probes. nil leaves the value untouched (create -> code default; update
	// -> unchanged); an explicit 0 for an M (or for slowThresholdMs) turns
	// that rule off.
	DegradedFailures       *int  `json:"degradedFailures,omitempty"`
	DegradedFailuresWindow *int  `json:"degradedFailuresWindow,omitempty"`
	DegradedSlow           *int  `json:"degradedSlow,omitempty"`
	DegradedSlowWindow     *int  `json:"degradedSlowWindow,omitempty"`
	SlowThresholdMs        *int  `json:"slowThresholdMs,omitempty"`
	DegradedEnabled        *bool `json:"degradedEnabled,omitempty"`
	// Inverted flips the meaning of the check's condition (issue #1732).
	// nil leaves it untouched (create -> false; update -> unchanged).
	Inverted *bool `json:"inverted,omitempty"`

	DependsOn *[]ExportedDependency `json:"dependsOn,omitempty"`

	// SealedSecrets is a client-sealed secret map (spec 2026-11-10-03 §4).
	SealedSecrets *SealedSecretsRequest `json:"sealedSecrets,omitempty"`
}

// UpdateCheck updates an existing check by UID or slug.
func (s *Service) UpdateCheck(
	ctx context.Context, orgSlug, identifier string, req *UpdateCheckRequest,
) (CheckResponse, error) {
	// Every write of this PATCH (row, labels) folds into one version of the
	// check's history, attributed to the caller (spec 2026-10-03-06).
	ctx = withCallerChangeSource(ctx)

	// `internal` is not writable, on update no more than on create (spec
	// 2026-08-27-01): flipping it on would un-meter an existing check, and
	// flipping it off would re-meter a plumbing check the server owns.
	if req.Internal != nil {
		return CheckResponse{}, ErrInternalFieldNotWritable
	}

	// Get organization by slug
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	// Resolve check by UID or slug (auto-detected)
	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || check == nil {
		return CheckResponse{}, ErrCheckNotFound
	}

	// "" keeps meaning "remove from its group"; anything else must name a
	// group of this org. Resolved on a copy so the caller's request is kept.
	if req.CheckGroupUID != nil && *req.CheckGroupUID != "" {
		groupUID, groupErr := s.resolveCheckGroupUID(ctx, org.UID, *req.CheckGroupUID)
		if groupErr != nil {
			return CheckResponse{}, groupErr
		}

		resolved := *req
		resolved.CheckGroupUID = &groupUID
		req = &resolved
	}

	// A team edits the checks of its groups, and moves one only between them
	// (spec 2026-12-08-03).
	if errTeam := checkTeamEdit(ctx, check, req.CheckGroupUID); errTeam != nil {
		return CheckResponse{}, errTeam
	}

	plan, err := s.prepareCheckUpdate(ctx, check, req)
	if err != nil {
		return CheckResponse{}, err
	}

	return s.writeCheckUpdate(ctx, plan, req)
}

// checkUpdatePlan is a PATCH validated against one check and not written yet:
// the row update, the placement outcome, and what the write follows up on.
type checkUpdatePlan struct {
	check          *models.Check
	update         models.CheckUpdate
	placement      *placementOutcome
	regionsChanged bool
	// configBefore is the stored config before this PATCH, to spot a dns
	// baseline reset once the write landed.
	configBefore models.JSONMap
}

// prepareCheckUpdate runs every validation of a PATCH on check and builds the
// row update without writing anything. The bulk update's dry run stops here
// (spec 2026-11-05-01).
//
//nolint:cyclop,funlen,gocognit // Complex due to multiple validation and field update paths
func (s *Service) prepareCheckUpdate(
	ctx context.Context, check *models.Check, req *UpdateCheckRequest,
) (*checkUpdatePlan, error) {
	// A demo session edits only what it created (spec 2026-09-06-02). The
	// seeded catalog carries created_by = NULL and is therefore immutable
	// here without any "protected" column.
	if demoErr := assertDemoMayWriteCheck(ctx, check); demoErr != nil {
		return nil, demoErr
	}

	if req.Config != nil {
		markAIGenerated(ctx, check.Type, *req.Config, check.Config)
	}

	// Validate slug if provided
	if req.Slug != nil && *req.Slug != "" {
		if errSlug := s.validateAndCheckSlugConflict(ctx, check.OrganizationUID, *req.Slug, check.Slug); errSlug != nil {
			return nil, errSlug
		}
	}

	// A PATCH may not blank the name (spec 2026-09-11-02). Absent leaves it
	// alone; a supplied value must survive trimming, because this is the path
	// that produced the nameless check whose export the server could not
	// re-import.
	if req.Name != nil {
		if nameErr := validateCheckName(*req.Name); nameErr != nil {
			return nil, nameErr
		}
	}

	// Labels are validated before ANY write, for the same reason as on create
	// (spec 2026-09-10-01): the label loop runs at the very end of this
	// function, so a bad key used to be discovered only after the check row,
	// its jobs and its schedule had already been updated.
	if req.Labels != nil {
		if labelErr := models.ValidateLabels(*req.Labels); labelErr != nil {
			return nil, labelErr
		}
	}

	// The reserved template labels, and what a template refuses (spec
	// 2026-12-17-30).
	storedLabels, err := s.storedLabelMap(ctx, check.UID)
	if err != nil {
		return nil, err
	}

	if templateErr := templateRules(ctx, check, storedLabels, req); templateErr != nil {
		return nil, templateErr
	}

	// Build update object
	update := models.CheckUpdate{}
	if req.CheckGroupUID != nil {
		update.CheckGroupUID = req.CheckGroupUID
	}
	if req.Name != nil {
		update.Name = req.Name
	}
	if req.Slug != nil {
		update.Slug = req.Slug
	}
	if req.Description != nil {
		update.Description = req.Description
	}
	if req.EscalationPolicyUID != nil {
		if *req.EscalationPolicyUID == "" {
			update.ClearEscalationPolicyUID = true
		} else {
			update.EscalationPolicyUID = req.EscalationPolicyUID
		}
	}
	// Resolve the placement (and so the regions) BEFORE the config handling so
	// credential sealing sees the regions the check will have after this
	// PATCH (spec 2026-09-25-06). A nil outcome leaves them untouched.
	placement, placementErr := s.resolveUpdatePlacement(
		ctx, check, s.updatePlacementSubject(check, req), updatePlacementRequest(req),
		req.Config != nil || (req.Enabled != nil && *req.Enabled && !check.Enabled),
	)
	if placementErr != nil {
		if isPlacementError(placementErr) {
			return nil, placementErr
		}

		return nil, fmt.Errorf("failed to resolve regions: %w", placementErr)
	}

	regionsChanged := placement != nil
	if regionsChanged {
		// A browser-sealed blob is sealed to the recipients of the current
		// regions, and the server cannot re-seal it: a region change must
		// bring a new blob or plaintext secrets (spec 2026-11-08-01 §4).
		if isBrowserSealed(check) && req.SealedSecrets == nil && !sameRegionSet(check.Regions, placement.regions) &&
			(req.Config == nil || len(secretKeysWithValues(*req.Config,
				s.secretFieldsForType(ctx, check.OrganizationUID, check.Type))) == 0) {
			return nil, s.recipientsChangedFor(ctx, check.OrganizationUID, placement.regions)
		}

		check.Regions = placement.regions
		placement.applyToUpdate(&update)

		// A region-only PATCH (no config in the same request) never reaches
		// applyConfigUpdate below, so it would otherwise bypass every config
		// validator including the docker SaaS gate — silently re-pinning an
		// existing docker check from a private location onto a shared region
		// with no rejection at write time (spec 2026-09-25-22). The runtime
		// guard in checkworker.executeJob would still catch it on the next
		// scheduled run, but a hard reject belongs here, at the PATCH that
		// causes it.
		if req.Config == nil {
			if cfgErr := s.validateRegionGates(check.Type, check.Config, check.Regions); cfgErr != nil {
				return nil, cfgErr
			}
		}
	}
	// The stored config before this PATCH, to spot a dns baseline reset
	// ("Accept current records", spec 2026-10-03-04) once the write landed.
	configBefore := check.Config
	if req.Config != nil || req.SealedSecrets != nil {
		if cfgErr := s.applyConfigUpdate(
			ctx, check, configPatchBase(check, req), req.SealedSecrets, &update,
		); cfgErr != nil {
			return nil, cfgErr
		}

		if floorErr := validateConfigOnlyPatchFloor(check, req.Period); floorErr != nil {
			return nil, floorErr
		}
	} else if regionsChanged {
		// A regions-only PATCH still has to re-validate a tunnel reference: the
		// dependent's private regions must stay covered by the SSH check (spec
		// 2026-07-18-07, decisions 1–2). When req.Config is set, applyConfigUpdate
		// already ran this against the new regions; here we run it against the
		// unchanged stored config (its tunnelCheckUid is on the public side).
		if refErr := s.validateReferencesOnRegionChange(ctx, check); refErr != nil {
			return nil, refErr
		}
	}
	// Guard the SSH check's own side: narrowing its regions (or making it
	// sealed-only) while other checks tunnel through it must not silently strand
	// them. Runs against the post-update state (regions resolved above; sealing
	// applied by applyConfigUpdate when config changed).
	if regionsChanged || req.Config != nil {
		if coverErr := s.assertTunnelRegionsStillCover(ctx, check); coverErr != nil {
			return nil, coverErr
		}
	}
	if validateErr := validateResolveOpenIncidents(req); validateErr != nil {
		return nil, validateErr
	}
	if req.Enabled != nil {
		update.Enabled = req.Enabled
	}
	if sampleErr := planSampleUpdate(check, req, configBefore, &update); sampleErr != nil {
		return nil, sampleErr
	}
	if req.Period != nil {
		duration, errScan := scanPeriod(*req.Period)
		if errScan != nil {
			return nil, errScan
		}
		// Enforce per-type period bounds on the new value (spec
		// 2026-07-01-04 D1) — existing rows are grandfathered until the
		// next write to the period. The internal flag comes from the stored
		// row: a PATCH can no longer toggle it (spec 2026-08-27-01), and the
		// type cannot change on PATCH either.
		// check.Config is the POST-merge config when this PATCH also changed
		// it (applyConfigUpdate ran above), and the stored one otherwise — so
		// a period-only PATCH is held to the stored script's floor, and a
		// script+period PATCH to the new script's.
		if periodErr := s.validatePeriodFor(
			ctx, check.OrganizationUID, check.Type, time.Duration(duration), check.Internal,
			parsedConfigForType(check.Type, check.Config),
		); periodErr != nil {
			return nil, periodErr
		}
		update.Period = &duration
	}
	// Optional inter-region spread override (spec 2026-07-20-05).
	if req.RegionSpread != nil {
		effectivePeriod := time.Duration(check.Period)
		if update.Period != nil {
			effectivePeriod = time.Duration(*update.Period)
		}
		if applyErr := applyRegionSpreadUpdate(&update, *req.RegionSpread, effectivePeriod); applyErr != nil {
			return nil, applyErr
		}
	}
	if req.TracerouteOnFailure != nil {
		value, ok := parseTraceroutePolicy(*req.TracerouteOnFailure)
		if !ok {
			return nil, errInvalidTraceroutePolicy
		}

		// nil is the INHERIT answer, and it has to travel as an explicit clear
		// rather than as "no change" — otherwise a check could be moved onto an
		// explicit on/off and never moved back.
		update.TracerouteOnFailure = value
		update.ClearTracerouteOnFailure = value == nil
	}

	if riErr := applyReminderIntervalUpdate(&update, req.ReminderIntervalSeconds); riErr != nil {
		return nil, riErr
	}

	if fqErr := applyFailQuorumUpdate(&update, check, req.FailQuorum); fqErr != nil {
		return nil, fqErr
	}

	if req.ReopenCooldownMultiplier != nil {
		update.ReopenCooldownMultiplier = req.ReopenCooldownMultiplier
	}
	if vErr := validateFlappingFields(
		req.FlappingWindowSeconds, req.FlapBackoffFactor, req.MaxRecoveryMultiplier,
	); vErr != nil {
		return nil, vErr
	}
	if req.FlappingWindowSeconds != nil {
		update.FlappingWindowSeconds = req.FlappingWindowSeconds
	}
	if req.FlapBackoffFactor != nil {
		update.FlapBackoffFactor = req.FlapBackoffFactor
	}
	if req.MaxRecoveryMultiplier != nil {
		update.MaxRecoveryMultiplier = req.MaxRecoveryMultiplier
	}
	if vErr := applyDegradedUpdate(&update, req, check); vErr != nil {
		return nil, vErr
	}

	// Inverted (issue #1732): nil leaves the toggle unchanged, an explicit
	// true/false applies from the next saved result (no recompute of history).
	if req.Inverted != nil {
		update.Inverted = req.Inverted
	}
	if req.ConfirmationPeriodSeconds != nil {
		if vErr := validateIncidentPeriod(*req.ConfirmationPeriodSeconds); vErr != nil {
			return nil, fmt.Errorf("confirmationPeriodSeconds: %w", vErr)
		}
		update.ConfirmationPeriodSeconds = req.ConfirmationPeriodSeconds
	}
	if req.RecoveryPeriodSeconds != nil {
		if vErr := validateIncidentPeriod(*req.RecoveryPeriodSeconds); vErr != nil {
			return nil, fmt.Errorf("recoveryPeriodSeconds: %w", vErr)
		}
		update.RecoveryPeriodSeconds = req.RecoveryPeriodSeconds
	}

	// Send-mode SMTP checks need a period floor so the paired inbox can't be
	// flooded (spec 2026-08-19-04). Checked here, after both config and period
	// are finalized, so a PATCH that flips send_email on AND shortens the
	// period in the same request is caught regardless of field order.
	if req.Config != nil || req.Period != nil {
		effectivePeriod := time.Duration(check.Period)
		if update.Period != nil {
			effectivePeriod = time.Duration(*update.Period)
		}

		if intervalErr := validateSMTPSendInterval(check.Type, check.Config, effectivePeriod); intervalErr != nil {
			return nil, intervalErr
		}

		if delayErr := validateEmailDeliveryDelay(check.Type, check.Config, effectivePeriod); delayErr != nil {
			return nil, delayErr
		}
	}

	return &checkUpdatePlan{
		check: check, update: update, placement: placement,
		regionsChanged: regionsChanged, configBefore: configBefore,
	}, nil
}

// writeCheckUpdate persists a prepared PATCH and its follow-ups: jobs,
// incidents, labels, status page sections.
//
//nolint:cyclop // One follow-up per kind of change
func (s *Service) writeCheckUpdate(
	ctx context.Context, plan *checkUpdatePlan, req *UpdateCheckRequest,
) (CheckResponse, error) {
	check, update, placement := plan.check, plan.update, plan.placement
	regionsChanged, configBefore := plan.regionsChanged, plan.configBefore

	// Update check in DB. A rename carries the same optimistic-slug gap as
	// creation — validateAndCheckSlugConflict above only proves the slug was
	// free when it looked — but a rename slug is always user-provided, so the
	// loser reports the conflict it would have reported synchronously instead
	// of being silently renamed to something else.
	if errUpdate := s.db.UpdateCheck(ctx, check.UID, &update); errUpdate != nil {
		if update.Slug != nil && db.IsCheckSlugCollision(errUpdate) {
			return CheckResponse{}, ErrSlugConflict
		}

		return CheckResponse{}, errUpdate
	}

	// A group assignment/removal changes which maintenance windows cover this
	// check: drop the resolver cache so the next probe is tagged against the
	// new membership (issue #1627). Non-nil covers "" (remove from group) too;
	// writes are rare, so no old/new comparison is needed.
	if update.CheckGroupUID != nil {
		s.invalidateMaintenanceCache()
	}

	// Turning degraded detection off closes the open degraded incident in the
	// same request: the evaluator no longer sweeps this check, so nothing else
	// ever would. Every write path (PATCH, /apply, import, MCP update_check)
	// lands here.
	if resolveErr := s.resolveDegradedOnDisable(ctx, check, &update); resolveErr != nil {
		return CheckResponse{}, resolveErr
	}

	if resolveErr := s.resolveIncidentsOnDisable(ctx, check, req); resolveErr != nil {
		return CheckResponse{}, resolveErr
	}

	// Reconcile check jobs if regions, period, spread, enabled, or config
	// changed (a regionSpread-only edit re-levels the per-region phases).
	if regionsChanged || req.Period != nil || req.RegionSpread != nil ||
		req.Enabled != nil || req.Config != nil {
		updatedCheck, fetchErr := s.db.GetCheck(ctx, check.OrganizationUID, check.UID)
		if fetchErr != nil {
			return CheckResponse{}, fetchErr
		}

		// A region_spread-only edit changes the phase stagger but nothing on the
		// job row, so force a re-level in that case (period / region changes are
		// already detected from the row itself).
		relevel := req.RegionSpread != nil
		if reconcileErr := s.reconcileCheckJobs(ctx, updatedCheck, relevel); reconcileErr != nil {
			return CheckResponse{}, fmt.Errorf("failed to reconcile check jobs: %w", reconcileErr)
		}
	}

	// Discovery turned off by this save (spec 2026-12-19-02, section 12).
	if req.Config != nil {
		s.discoveryTurnedOff(ctx, check.UID, configBefore, check.Config)
	}

	// check.Config holds the stored public config once applyConfigUpdate ran.
	if req.Config != nil && dnsBaselineReset(check.Type, configBefore, check.Config) {
		if dueErr := s.makeCheckJobsDue(ctx, check.UID); dueErr != nil {
			return CheckResponse{}, dueErr
		}
	}

	// Handle labels if provided (nil means no change, empty map means clear all).
	// Keys/values were validated before the update above.
	if req.Labels != nil {
		if labelErr := s.attachLabels(ctx, check.OrganizationUID, check.UID, *req.Labels); labelErr != nil {
			return CheckResponse{}, labelErr
		}
	}

	// Fetch updated check
	updatedCheck, err := s.db.GetCheck(ctx, check.OrganizationUID, check.UID)
	if err != nil {
		return CheckResponse{}, err
	}

	// Convert to response
	response := s.convertCheckToResponse(updatedCheck)

	// Same advisory as on create: the update is already persisted, this only
	// tells the user what the region last reported about IPv6 / headless Chrome.
	response.Warnings = s.regionCapabilityWarnings(
		ctx, check.OrganizationUID, updatedCheck.Type, updatedCheck.Config, updatedCheck.Regions,
	)
	if placement != nil {
		response.Warnings = append(response.Warnings, placement.warnings...)
	}

	// Fetch and attach labels
	if labelErr := s.attachResponseLabels(ctx, &response, updatedCheck); labelErr != nil {
		return CheckResponse{}, labelErr
	}

	// Labels are replaced wholesale by UpdateCheck (SetCheckLabels), so this is
	// also the label attach/detach trigger: adding `public=true` must put the
	// check on the matching section, and removing it must take it off.
	s.reconcileStatusPageSelectors(ctx, check.OrganizationUID)

	return response, nil
}

// RotateHeartbeatToken mints a fresh heartbeat ping token for a heartbeat
// check and persists it, invalidating every previously issued ping URL
// immediately (no grace period: heartbeat pings are frequent and the operator
// updates the sender right after rotating, unlike webhook signing secrets
// which keep a 24h grace window for slower-moving receivers). The token is
// public-by-design (see checkheartbeat/secret_fields.go) so this is a plain
// config-column write, not a secret-envelope rotation.
func (s *Service) RotateHeartbeatToken(ctx context.Context, orgSlug, identifier string) (CheckResponse, error) {
	// Get organization by slug
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	// Resolve check by UID or slug (auto-detected)
	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || check == nil {
		return CheckResponse{}, ErrCheckNotFound
	}

	if checkerdef.CheckType(check.Type) != checkerdef.CheckTypeHeartbeat {
		return CheckResponse{}, ErrNotHeartbeatCheck
	}

	newToken, err := checkheartbeat.GenerateToken()
	if err != nil {
		return CheckResponse{}, fmt.Errorf("failed to generate heartbeat token: %w", err)
	}

	newConfig := models.JSONMap{}
	for k, v := range check.Config {
		newConfig[k] = v
	}
	newConfig["token"] = newToken

	if err := s.db.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Config: &newConfig}); err != nil {
		return CheckResponse{}, fmt.Errorf("failed to update check: %w", err)
	}

	return s.GetCheck(ctx, orgSlug, check.UID, GetCheckOptions{})
}

// UpsertCheck creates or updates a check by slug (idempotent operation).
func (s *Service) UpsertCheck(
	ctx context.Context, orgSlug, slug string, req *UpsertCheckRequest,
) (CheckResponse, bool, error) {
	// Same refusal as create/update — PUT-by-slug is the third door into the
	// same write (spec 2026-08-27-01). Checked here rather than only in the
	// branches below so an upsert that would UPDATE fails identically to one
	// that would CREATE.
	if req.Internal != nil {
		return CheckResponse{}, false, ErrInternalFieldNotWritable
	}

	// Get organization by slug
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, false, ErrOrganizationNotFound
	}

	// Try to get existing check by slug
	existingCheck, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, slug)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return CheckResponse{}, false, fmt.Errorf("failed to query check: %w", err)
	}

	// No demo assertion here on purpose: PUT-by-slug is not on the demo route
	// allowlist, and both branches below delegate to UpdateCheck / CreateCheck,
	// which enforce ownership and the payload rules themselves. Repeating them
	// here would be a second copy to keep in step.
	if existingCheck != nil {
		// A template's type stays once checks follow it (spec 2026-12-17-31).
		if typeErr := s.assertTemplateTypeKept(ctx, org, existingCheck, req.Type); typeErr != nil {
			return CheckResponse{}, false, typeErr
		}

		// Check exists - update it
		updateReq := UpdateCheckRequest{
			Name:          &req.Name,
			Description:   &req.Description,
			CheckGroupUID: req.CheckGroupUID,
			Config:        &req.Config,
			Enabled:       req.Enabled,
			// Internal is deliberately NOT forwarded: it was refused above,
			// so it is always nil here (spec 2026-08-27-01).
			Period:                    req.Period,
			Labels:                    &req.Labels,
			ConfirmationPeriodSeconds: req.ConfirmationPeriodSeconds,
			RecoveryPeriodSeconds:     req.RecoveryPeriodSeconds,
			TracerouteOnFailure:       req.TracerouteOnFailure,
			ReminderIntervalSeconds:   req.ReminderIntervalSeconds,
			FailQuorum:                req.FailQuorum,
			ReopenCooldownMultiplier:  req.ReopenCooldownMultiplier,
			FlappingWindowSeconds:     req.FlappingWindowSeconds,
			FlapBackoffFactor:         req.FlapBackoffFactor,
			MaxRecoveryMultiplier:     req.MaxRecoveryMultiplier,
			DegradedFailures:          req.DegradedFailures,
			DegradedFailuresWindow:    req.DegradedFailuresWindow,
			DegradedSlow:              req.DegradedSlow,
			DegradedSlowWindow:        req.DegradedSlowWindow,
			SlowThresholdMs:           req.SlowThresholdMs,
			DegradedEnabled:           req.DegradedEnabled,
			Inverted:                  req.Inverted,
			SealedSecrets:             req.SealedSecrets,
		}
		if len(req.Regions) > 0 {
			updateReq.Regions = &req.Regions
		}

		applyUpsertPlacement(&updateReq, req)

		updatedCheck, updateErr := s.UpdateCheck(ctx, orgSlug, slug, &updateReq)
		if updateErr != nil {
			return updatedCheck, false, updateErr
		}

		if depErr := s.applyUpsertDeps(ctx, org.UID, existingCheck.UID, req.DependsOn); depErr != nil {
			return updatedCheck, false, depErr
		}

		return updatedCheck, false, nil
	}

	// Check doesn't exist - create it. Built through the same helper the
	// dry-run planner uses, so the plan is made from exactly the request that
	// will be written.
	createReq := upsertToCreateRequest(slug, req)

	check, err := s.CreateCheck(ctx, orgSlug, createReq)
	if err != nil {
		return check, true, err
	}

	if depErr := s.applyUpsertDeps(ctx, org.UID, check.UID, req.DependsOn); depErr != nil {
		return check, true, depErr
	}

	return check, true, nil
}

// applyUpsertDeps applies the destructive PUT-by-slug dependency sync. nil
// pointer means "deps absent — leave alone." Non-nil (including zero-length)
// means "set deps to exactly this list." Validates cycle/self/cross-org/kind
// before any write — if any entry fails, no edges are mutated.
//
// Atomicity caveat: this runs after the check upsert outside any wrapping
// transaction; a failed dep apply leaves the check itself updated. The spec
// names this as a known limitation pending a transaction wrapper around the
// whole upsert path.
//
//nolint:cyclop,funlen,gocognit // resolve, validate-all, apply diff
func (s *Service) applyUpsertDeps(
	ctx context.Context, orgUID, childUID string, declared *[]ExportedDependency,
) error {
	if declared == nil {
		return nil
	}

	desired := *declared

	resolvedParents := make(map[string]models.CheckDependencyKind, len(desired))
	resolvedDescs := make(map[string]*string, len(desired))

	for i := range desired {
		dep := &desired[i]
		if dep.ParentSlug == "" {
			return errDepEmptyParentSlug
		}

		parent, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, dep.ParentSlug)
		if err != nil || parent == nil {
			return fmt.Errorf("%w: %s", errDepUnknownParent, dep.ParentSlug)
		}

		if parent.OrganizationUID != orgUID {
			return fmt.Errorf("%w: %s", errDepCrossOrg, dep.ParentSlug)
		}

		if parent.UID == childUID {
			return errDepSelfEdge
		}

		kind := models.CheckDependencyKind(dep.Kind)
		if !kind.IsValid() {
			return fmt.Errorf("%w: %s", errDepInvalidKind, dep.Kind)
		}

		if _, dup := resolvedParents[parent.UID]; dup {
			return fmt.Errorf("%w: %s", errDepDuplicateParent, dep.ParentSlug)
		}

		resolvedParents[parent.UID] = kind

		if dep.Description != "" {
			desc := dep.Description
			resolvedDescs[parent.UID] = &desc
		}
	}

	existing, err := s.db.ListCheckDependencyParents(ctx, childUID)
	if err != nil {
		return fmt.Errorf("list existing parents: %w", err)
	}

	existingByParent := make(map[string]*models.CheckDependency, len(existing))
	for _, edge := range existing {
		existingByParent[edge.ParentCheckUID] = edge
	}

	// Cycle check: simulate the proposed graph (current org graph, minus this
	// child's existing edges, plus the desired edges) and run a DFS. We do
	// this before any mutation so failures keep the DB untouched.
	if cycleErr := s.assertProposedNoCycle(ctx, orgUID, childUID, existingByParent, resolvedParents); cycleErr != nil {
		return cycleErr
	}

	for parentUID, edge := range existingByParent {
		if _, keep := resolvedParents[parentUID]; !keep {
			if delErr := s.db.DeleteCheckDependency(ctx, edge.UID); delErr != nil {
				return fmt.Errorf("delete edge: %w", delErr)
			}
		}
	}

	for parentUID, kind := range resolvedParents {
		desc := resolvedDescs[parentUID]
		existing, ok := existingByParent[parentUID]
		if !ok {
			newEdge := models.NewCheckDependency(orgUID, parentUID, childUID, kind, desc)
			if cErr := s.db.CreateCheckDependency(ctx, newEdge); cErr != nil {
				return fmt.Errorf("create edge: %w", cErr)
			}

			continue
		}

		if uErr := s.maybeUpdateEdge(ctx, existing, kind, desc); uErr != nil {
			return uErr
		}
	}

	return nil
}

// maybeUpdateEdge issues an UpdateCheckDependency only if the kind or
// description differs from `existing`. Centralized so applyUpsertDeps doesn't
// nest the diff-vs-noop branch.
func (s *Service) maybeUpdateEdge(
	ctx context.Context, existing *models.CheckDependency,
	kind models.CheckDependencyKind, desc *string,
) error {
	update := models.CheckDependencyUpdate{}
	needs := false

	if existing.Kind != kind {
		update.Kind = &kind
		needs = true
	}

	if !sameDesc(existing.Description, desc) {
		if desc == nil {
			update.ClearDescription = true
		} else {
			update.Description = desc
		}

		needs = true
	}

	if !needs {
		return nil
	}

	if err := s.db.UpdateCheckDependency(ctx, existing.UID, &update); err != nil {
		return fmt.Errorf("update edge: %w", err)
	}

	return nil
}

// assertProposedNoCycle runs the cycle DFS on the post-state of a destructive
// dep sync (existing graph minus child's current edges, plus desired edges).
func (s *Service) assertProposedNoCycle(
	ctx context.Context, orgUID, childUID string,
	existingByParent map[string]*models.CheckDependency,
	resolvedParents map[string]models.CheckDependencyKind,
) error {
	const depthCap = 32

	allDeps, err := s.db.ListCheckDependenciesByOrg(ctx, orgUID)
	if err != nil {
		return fmt.Errorf("list deps for cycle check: %w", err)
	}

	adjacency := make(map[string]map[string]struct{}, len(allDeps))
	addEdge := func(parent, child string) {
		if _, ok := adjacency[parent]; !ok {
			adjacency[parent] = make(map[string]struct{})
		}
		adjacency[parent][child] = struct{}{}
	}
	removeEdge := func(parent, child string) {
		if children, ok := adjacency[parent]; ok {
			delete(children, child)
		}
	}

	for _, dep := range allDeps {
		addEdge(dep.ParentCheckUID, dep.ChildCheckUID)
	}

	for parentUID := range existingByParent {
		removeEdge(parentUID, childUID)
	}

	for parentUID := range resolvedParents {
		addEdge(parentUID, childUID)
	}

	for parentUID := range resolvedParents {
		if existing, ok := existingByParent[parentUID]; ok && existing.Kind == resolvedParents[parentUID] {
			continue
		}

		stack := []string{childUID}
		visited := map[string]struct{}{childUID: {}}

		for depth := 0; depth < depthCap && len(stack) > 0; depth++ {
			next := stack[len(stack)-1]
			stack = stack[:len(stack)-1]

			for child := range adjacency[next] {
				if child == parentUID {
					return fmt.Errorf("%w via parent %s", errDepCycleDetected, parentUID)
				}

				if _, seen := visited[child]; seen {
					continue
				}

				visited[child] = struct{}{}
				stack = append(stack, child)
			}
		}
	}

	return nil
}

// DeleteCheck deletes a check by UID or slug (soft delete).
func (s *Service) DeleteCheck(ctx context.Context, orgSlug, identifier string) error {
	// Get organization by slug
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return ErrOrganizationNotFound
	}

	// Resolve check by UID or slug (auto-detected)
	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, identifier)
	if err != nil || check == nil {
		return ErrCheckNotFound
	}

	if guardErr := s.assertCheckDeletable(ctx, check); guardErr != nil {
		return guardErr
	}

	return s.deleteCheckRow(ctx, org, check)
}

// assertCheckDeletable holds the rules shared by the single and the bulk
// delete.
func (s *Service) assertCheckDeletable(ctx context.Context, check *models.Check) error {
	if !teamaccess.FromContext(ctx).CanEditIn(check.CheckGroupUID) {
		return teamaccess.ErrForbidden
	}

	// A demo session deletes only what it created (spec 2026-09-06-02). This
	// is also what stops the demo cleanup job — which runs with no claims and
	// therefore is not a demo session — from being blocked by its own rule.
	if demoErr := assertDemoMayWriteCheck(ctx, check); demoErr != nil {
		return demoErr
	}

	// Refuse to delete a broker check other checks listen through (spec
	// 2026-12-13-07): they would all stop hearing their topics.
	if brokerErr := s.assertNotUsedAsBroker(ctx, check); brokerErr != nil {
		return brokerErr
	}

	// Refuse to delete a check another one was promoted from with the
	// relation "through" (spec 2026-12-19-02): it runs through it.
	if sourceErr := s.assertNotDiscoverySource(ctx, check); sourceErr != nil {
		return sourceErr
	}

	// Refuse to delete a bastion other checks tunnel through — they would all
	// start failing on their next execution with no explanation.
	return s.assertNotUsedAsTunnel(ctx, check)
}

// deleteCheckRow deletes an already resolved and vetted check.
func (s *Service) deleteCheckRow(ctx context.Context, org *models.Organization, check *models.Check) error {
	// The active incidents DeleteCheck is about to resolve (it does so in the
	// same transaction as the soft delete, spec 2026-10-08-02). Listed first so
	// the event payload can count them and the notifier can tell whoever was
	// paged that they closed.
	activeIncidents, _, err := s.db.ListIncidents(ctx, &models.ListIncidentsFilter{
		OrganizationUID: org.UID,
		CheckUIDs:       []string{check.UID},
		States:          []models.IncidentState{models.IncidentStateActive},
	})
	if err != nil {
		return fmt.Errorf("failed to list active incidents: %w", err)
	}

	activeIncidentCount := len(activeIncidents)

	s.cancelRuns(ctx, check.UID)

	// Delete all check jobs for this check
	existingJobs, err := s.db.ListCheckJobsByCheckUID(ctx, check.UID)
	if err != nil {
		return fmt.Errorf("failed to list check jobs: %w", err)
	}
	for _, job := range existingJobs {
		if delErr := s.db.DeleteCheckJob(ctx, job.UID); delErr != nil {
			return fmt.Errorf("failed to delete check job: %w", delErr)
		}
	}

	// Delete dependency edges referencing this check (either side), so they
	// don't outlive the check and later resolve to an empty check ref (#129).
	if err := s.db.DeleteCheckDependenciesForCheck(ctx, check.UID); err != nil {
		return fmt.Errorf("failed to delete check dependencies: %w", err)
	}

	// Delete check
	if err := s.db.DeleteCheck(ctx, check.UID); err != nil {
		return fmt.Errorf("failed to delete check: %w", err)
	}

	s.notifyCheckDeletedIncidents(ctx, org.UID, check, activeIncidents)

	// Discovery: its rows as a source go, its row as a promoted check becomes
	// dismissed (spec 2026-12-19-02, section 12).
	s.releaseDiscovery(ctx, check.UID)

	s.reapCheckAttachments(ctx, org.UID, check.UID)

	// The check just left the in-scope set — bust the stats cache so the
	// next fetch recomputes instead of riding out the TTL (spec
	// 2026-09-01-01). ApplyChecks' prune path calls this same method, so
	// bulk deletes are covered too.
	s.invalidateCheckStats(org.UID)

	// Emit check.deleted event (actor-attributed — see emitEvent).
	event := audit.NewEvent(ctx, org.UID, models.EventTypeCheckDeleted,
		audit.Target{Type: KindCheck, UID: check.UID, Name: checkDisplayName(check)},
		models.JSONMap{
			eventPayloadCheckUIDKey:  check.UID,
			eventPayloadCheckSlugKey: check.Slug,
			eventPayloadCheckNameKey: check.Name,
			"check_type":             check.Type,
			"active_incidents_count": activeIncidentCount,
		})
	event.CheckUID = &check.UID

	if err := s.db.CreateEvent(ctx, event); err != nil {
		slog.WarnContext(ctx, "failed to emit check.deleted event", "error", err)
	}

	// Deleting a private location's liveness monitor is an opt-out the
	// backfill must respect (spec 2026-09-25-05).
	s.recordPrivateLocationOptOut(ctx, check)

	// A deleted check's managed row must disappear from every dynamic section.
	s.reconcileStatusPageSelectors(ctx, org.UID)

	return nil
}

// CheckDeletedIncidentNotifier sends the one "resolved, check deleted"
// notification for each incident a single-check delete closed (spec
// 2026-10-08-02, resolved open question). The DB layer has already resolved
// them; this only cancels their pending escalation and notifies. An interface
// because the incidents package already depends on this one.
type CheckDeletedIncidentNotifier interface {
	NotifyCheckDeletedIncidents(ctx context.Context, orgUID string, check *models.Check, incidentUIDs []string)
}

// SetCheckDeletedIncidentNotifier wires the notifier. Without it a delete
// still resolves the check's incidents (the DB layer guarantees that), it just
// tells nobody. Org deletion never goes through here, by design: nobody is
// left to read it.
func (s *Service) SetCheckDeletedIncidentNotifier(notifier CheckDeletedIncidentNotifier) {
	s.checkDeletedNotifier = notifier
}

func (s *Service) notifyCheckDeletedIncidents(
	ctx context.Context, orgUID string, check *models.Check, incidents []*models.Incident,
) {
	if s.checkDeletedNotifier == nil || len(incidents) == 0 {
		return
	}

	uids := make([]string, 0, len(incidents))
	for _, incident := range incidents {
		uids = append(uids, incident.UID)
	}

	s.checkDeletedNotifier.NotifyCheckDeletedIncidents(ctx, orgUID, check, uids)
}

// ensureUniqueSlug ensures the slug is unique within the organization.
// If userProvided is false and slug exists, it appends a number to make it unique.
// If userProvided is true and slug exists, it returns ErrSlugConflict.
func (s *Service) ensureUniqueSlug(ctx context.Context, orgUID, slug string, userProvided bool) (string, error) {
	const maxSlugLength = 50
	const minSlugLength = 3

	// Sanitize auto-generated slugs to remove invalid characters
	if !userProvided {
		slug = sanitizeSlug(slug)
	}

	// Truncate slug if too long (reserve space for suffix like "-99")
	if len(slug) > maxSlugLength && !userProvided {
		// Auto-generated slug is too long, truncate it
		// Reserve 3 characters for potential "-XX" suffix
		slug = slug[:maxSlugLength-3]
	}

	// Check if slug already exists
	existingCheck, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, slug)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		// Real error occurred during lookup (not just "not found")
		return "", err
	}

	// Slug exists
	if existingCheck != nil { //nolint:nestif // Slug conflict resolution logic
		if userProvided {
			// User explicitly provided this slug, return conflict error
			return "", ErrSlugConflict
		}

		// Slug was auto-generated, find a unique one by appending numbers
		baseSlug := slug
		for i := 2; i <= maxNumericSlugSuffix; i++ { // Try up to 99 (fits in 2 chars)
			suffix := fmt.Sprintf("-%d", i)
			// Ensure base + suffix doesn't exceed max length
			maxBaseLen := maxSlugLength - len(suffix)
			if len(baseSlug) > maxBaseLen {
				baseSlug = baseSlug[:maxBaseLen]
			}

			candidateSlug := baseSlug + suffix

			// Ensure we're above minimum length
			if len(candidateSlug) < minSlugLength {
				continue
			}

			existing, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, candidateSlug)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				// Real error occurred during lookup (not just "not found")
				return "", err
			}
			if existing == nil {
				// Slug is available
				return candidateSlug, nil
			}
		}

		// The readable numeric ladder is exhausted: this org already has 99
		// checks sharing this base slug. That is a perfectly ordinary shape —
		// an auto-generated slug derives from the check's TARGET, not its
		// name, so 100 checks on `api.acme.com` all want `http-api-acme-com` —
		// and it used to end in a 500. Fall back to a short random
		// discriminator rather than refusing the write: the slug stops being
		// pretty, but creating the 100th check on a host is a legitimate
		// operation and must succeed.
		return s.randomSuffixedSlug(ctx, orgUID, slug)
	}

	return slug, nil
}

// maxNumericSlugSuffix is the last readable "-N" suffix ensureUniqueSlug will
// try before switching to a random discriminator. Two digits keeps the slug
// short and the ladder scannable; it is a formatting choice, not a ceiling on
// how many checks may share a base slug (randomSuffixedSlug carries past it).
const maxNumericSlugSuffix = 99

// slugRandomSuffixAttempts bounds the random-discriminator fallback. Each try
// draws slugRandomSuffixLen base36 characters (~2.2 billion values), so a
// single collision is already implausible; the retries exist so that a
// pathological run of collisions degrades into another attempt instead of an
// error, and the bound exists so the loop cannot hold a request open forever
// if the lookup itself keeps reporting "taken".
const slugRandomSuffixAttempts = 8

// slugRandomSuffixLen is the number of base36 characters in the random
// discriminator. 6 is short enough to stay readable and wide enough that the
// birthday bound is irrelevant at any plausible per-org check count.
const slugRandomSuffixLen = 6

// slugRandomAlphabet is deliberately [a-z0-9] only, so a suffixed slug still
// satisfies slugRegex.
const slugRandomAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// randomSuffix draws a slugRandomSuffixLen-character base36 string from the
// crypto RNG. crypto/rand rather than math/rand so concurrent creations in the
// same process cannot be handed correlated suffixes from a shared seed — the
// collision this fallback exists to break is precisely the concurrent one.
func randomSuffix() (string, error) {
	buf := make([]byte, slugRandomSuffixLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	out := make([]byte, slugRandomSuffixLen)
	for i, b := range buf {
		out[i] = slugRandomAlphabet[int(b)%len(slugRandomAlphabet)]
	}

	return string(out), nil
}

// randomSuffixedSlug appends a random discriminator to baseSlug until it finds
// one no check in the org holds. Used only once the numeric ladder in
// ensureUniqueSlug is exhausted.
func (s *Service) randomSuffixedSlug(ctx context.Context, orgUID, baseSlug string) (string, error) {
	const maxSlugLength = 50

	// Reserve room for "-" + the suffix.
	trimmed := strings.TrimRight(baseSlug, "-")
	if maxBaseLen := maxSlugLength - slugRandomSuffixLen - 1; len(trimmed) > maxBaseLen {
		trimmed = strings.TrimRight(trimmed[:maxBaseLen], "-")
	}

	for range slugRandomSuffixAttempts {
		suffix, err := randomSuffix()
		if err != nil {
			return "", err
		}

		candidateSlug := trimmed + "-" + suffix

		existing, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, candidateSlug)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if existing == nil {
			return candidateSlug, nil
		}
	}

	return "", ErrSlugGenerationFailed
}

// checkSlugStallAttempts bounds how many CONSECUTIVE inserts the slug loop may
// make WITHOUT MAKING PROGRESS before it gives up and surfaces the violation.
//
// It counts stalls, not retries, and the distinction is the whole point. Losing
// the slug race is not a failure: it means a competing creation committed, so
// the re-read that follows returns a DIFFERENT slug and the next insert aims
// somewhere new. N simultaneous creations for one target make the unluckiest
// one lose up to N-1 times, and N is set by the caller — a scripted import, a
// burst of dashboard tabs, parallel E2E workers — not by this loop. Charging
// those legitimate losses to a small constant is what made a 24-way burst fail
// outright while a 2-way one looked perfectly healthy; the same lesson is
// written up on IncidentNumberAttempts in internal/db/incidentnumber.go.
//
// A stall is the genuinely pathological case: the re-read handed back the very
// slug that just failed, so retrying it can only fail identically. Termination
// does not rest on this constant alone — ensureUniqueSlug itself is bounded
// (the numeric ladder, then slugRandomSuffixAttempts draws) — but a bounded
// stall keeps a spinning loop from holding a request open while it re-reads
// the same answer forever.
const checkSlugStallAttempts = 8

// insertCheckResolvingSlugRace inserts a check, re-resolving an auto-generated
// slug and retrying whenever a concurrent creation committed the same one first.
//
// ensureUniqueSlug is a SELECT-then-INSERT with a gap in the middle: between the
// two, another request in the same organization can take the slug it just found
// free. checks_slug_idx — not the SELECT — is what actually guarantees
// uniqueness, so the read is only an optimistic guess and losing the race costs
// one retry rather than a duplicate.
//
// This is not a rare interleaving. An auto-generated slug derives from the
// check's target, not from its name, so two checks pointed at the same URL get
// the same base slug by construction — two dashboard tabs, a scripted import,
// or two parallel E2E workers creating checks for one host collide on the first
// try. Before this loop the loser surfaced as a bare 23505 from the driver,
// which the handler could only render as a 500 "Internal server error".
//
// A user-provided slug is never re-resolved: silently storing something other
// than what was asked for would be a surprise. Its collision becomes
// ErrSlugConflict — the same 400 the pre-check returns when it sees the row —
// so the outcome no longer depends on which side of the gap the conflict landed.
//
// The whole insert (check + check_jobs + initial result) runs in one
// transaction, so a losing attempt leaves nothing behind to clean up before the
// next one.
func (s *Service) insertCheckResolvingSlugRace(
	ctx context.Context, orgUID, baseSlug string, userProvidedSlug bool, check *models.Check,
) error {
	err := insertResolvingSlugRace(ctx, check, userProvidedSlug,
		func(ctx context.Context) error {
			return s.db.CreateCheck(ctx, check)
		},
		func(ctx context.Context) (string, error) {
			return s.ensureUniqueSlug(ctx, orgUID, baseSlug, false)
		},
	)
	if err == nil {
		// The single chokepoint both CreateCheck and CloneCheck funnel
		// through — busting here covers create, upsert-create, import,
		// apply, and clone in one place (spec 2026-09-01-01).
		s.invalidateCheckStats(orgUID)

		// Its listing state, when it lists what its target holds (spec
		// 2026-12-19-02).
		s.syncDiscoveryStates(ctx, check)
	}

	return err
}

// insertResolvingSlugRace is the loop itself, with the database reached only
// through the two closures its caller supplies: insert writes the check as it
// currently stands, resolve re-reads a free slug for it.
//
// Split out this way for the same reason db.CreateIncidentWithNumber is — the
// interesting behavior is entirely in the interleaving, and whether two
// goroutines actually collide is up to the scheduler. With the I/O injected,
// every branch (retry, stall, give up, refuse to retry) is pinned by a
// deterministic test instead of by a lucky run.
func insertResolvingSlugRace(
	ctx context.Context,
	check *models.Check,
	userProvidedSlug bool,
	insert func(context.Context) error,
	resolve func(context.Context) (string, error),
) error {
	stalls := 0

	for {
		err := insert(ctx)
		if err == nil || !db.IsCheckSlugCollision(err) {
			return err
		}

		if userProvidedSlug {
			return ErrSlugConflict
		}

		lost := ""
		if check.Slug != nil {
			lost = *check.Slug
		}

		nextSlug, resolveErr := resolve(ctx)
		if resolveErr != nil {
			return resolveErr
		}

		if nextSlug == lost {
			// No progress: the re-read handed back the slug that just failed,
			// so the next insert can only fail the same way. Bounded, then
			// surfaced as the violation it is.
			stalls++
			if stalls >= checkSlugStallAttempts {
				return err
			}
		} else {
			// A competing creation committed and we aimed elsewhere. That is
			// contention to ride out, not a livelock — it must not be charged
			// to the stall budget.
			stalls = 0
		}

		check.Slug = &nextSlug
	}
}

// ReconcileStaleJobSchedules re-reconciles every enabled check that has at
// least one check_job whose period no longer matches the check's period, and
// returns the number of checks reconciled (spec 2026-07-20-05). It exists for
// the one-shot startup pass: multi-region checks written before the
// per-region-full-period change carry a stale basePeriod×region_count job
// period and would keep it until the check is next edited. reconcileCheckJobs
// recomputes period, scheduled_at, and effective_scheduled_at for those jobs.
// Idempotent — a check whose jobs already match is never returned by the
// query, and a second run finds nothing to fix.
func (s *Service) ReconcileStaleJobSchedules(ctx context.Context) (int, error) {
	stale, err := s.db.ListChecksWithStaleJobPeriods(ctx)
	if err != nil {
		return 0, fmt.Errorf("list checks with stale job periods: %w", err)
	}

	// Stale REGIONS are the symmetric drift and are healed by the very same
	// reconcile (spec 2026-08-24-08). Renaming a region's slug — an
	// SP_NODE_REGION / SP_REGIONS change, no check ever edited — leaves every
	// materialized job under the old spelling, and the claim predicate matches
	// worker region against job region by prefix, so those jobs become
	// unclaimable by every worker, forever and silently. Detecting them at boot
	// means that class of incident self-heals on the next deploy even if the
	// operator never calls POST /system/regions/migrate.
	staleRegions, err := s.db.ListChecksWithStaleJobRegions(ctx)
	if err != nil {
		return 0, fmt.Errorf("list checks with stale job regions: %w", err)
	}

	stale = mergeChecksByUID(stale, staleRegions)

	for _, check := range stale {
		// relevel=false: the stale jobs are detected by their mismatched period,
		// which already forces the phase recompute; correct jobs are untouched.
		if reconcileErr := s.reconcileCheckJobs(ctx, check, false); reconcileErr != nil {
			return 0, fmt.Errorf("reconcile check %s: %w", check.UID, reconcileErr)
		}
	}

	return len(stale), nil
}

// mergeChecksByUID unions two check slices, keeping first-seen order and
// reconciling each check at most once — a check whose jobs drifted on BOTH
// period and region appears in both queries.
func mergeChecksByUID(first, second []*models.Check) []*models.Check {
	seen := make(map[string]bool, len(first)+len(second))
	out := make([]*models.Check, 0, len(first)+len(second))

	for _, list := range [][]*models.Check{first, second} {
		for _, check := range list {
			if seen[check.UID] {
				continue
			}

			seen[check.UID] = true

			out = append(out, check)
		}
	}

	return out
}

// reconcileCheckJobs ensures the check_jobs match the check's current regions
// and period. relevel forces every surviving job's phase to be recomputed even
// when nothing on the row changed — needed for a region_spread-only edit, whose
// effect (the phase stagger) is an input to the phase formula but is not stored
// on the job row, so it cannot be detected by comparing job columns.
//
// Syncing the dispatch payload (config, secrets, plan weight) and re-leveling
// the schedule are two separate decisions — see the scheduleChanged /
// contentChanged split below (spec 2026-08-29-09).
func (s *Service) reconcileCheckJobs(ctx context.Context, check *models.Check, relevel bool) error {
	if err := s.reconcileJobRows(ctx, check, relevel); err != nil {
		return err
	}

	// The listing state follows the job rows (spec 2026-12-19-02).
	s.syncDiscoveryStates(ctx, check)

	s.announceTaskJobs(ctx, check.Type, check.UID)

	return nil
}

// announceTaskJobs tells the workers about a crawl check's jobs (spec
// 2026-12-19-01): workers claim worker tasks only on a signal, and a crawl
// job only becomes a task inside a claim. Best-effort.
func (s *Service) announceTaskJobs(ctx context.Context, checkType, checkUID string) {
	if s.eventNotifier == nil || checkType != string(checkerdef.CheckTypeCrawl) {
		return
	}

	jobs, err := s.db.ListCheckJobsByCheckUID(ctx, checkUID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list the jobs of a crawl check to announce", "check", checkUID, "error", err)

		return
	}

	workertasks.AnnounceJobs(ctx, s.eventNotifier, jobs)
}

// reconcileJobRows is the check_jobs half of reconcileCheckJobs.
//
//nolint:cyclop,gocognit,funlen // Reconciliation handles multiple update paths
func (s *Service) reconcileJobRows(ctx context.Context, check *models.Check, relevel bool) error {
	existingJobs, err := s.db.ListCheckJobsByCheckUID(ctx, check.UID)
	if err != nil {
		return fmt.Errorf("failed to list check jobs: %w", err)
	}

	// Denormalize the org's plan weight onto every (re)materialized job so the
	// cost-aware scheduler can reserve capacity and credit paid orgs without a
	// per-claim entitlements lookup (spec 2026-06-30-09). Refreshed here on every
	// reconcile, so a plan change propagates to the jobs the next time the check
	// is touched. Free (weight 0) when entitlements are disabled.
	planWeight := entcore.PlanWeightFree
	if s.entitlements != nil {
		planWeight = s.entitlements.PlanWeight(ctx, check.OrganizationUID)
	}

	// If check is disabled, delete all jobs (and cancel a crawl's run).
	if !check.Enabled {
		if len(existingJobs) > 0 {
			s.cancelRuns(ctx, check.UID)
		}

		for _, job := range existingJobs {
			if err := s.db.DeleteCheckJob(ctx, job.UID); err != nil {
				return fmt.Errorf("failed to delete check job: %w", err)
			}
		}

		return nil
	}

	// Sort a copy of the target regions so index i is stable and matches
	// scheduling.RegionIndex's own sort (spec 2026-07-05-08 D2) — both must
	// agree on the same region ordering for the phase formula to level
	// correctly. RegionIndex re-sorting this already-sorted slice internally
	// is a cheap no-op, not a mismatch.
	//
	// JobRegions, not Regions: a passive check (heartbeat, email) always owns
	// exactly one NULL-region job, evaluated on the jobs node, whatever its
	// row says (spec 2026-09-25-04). Reading Regions here is what let the boot
	// repair recreate regional passive jobs at every start.
	jobRegions := check.JobRegions()
	targetRegions := make([]string, len(jobRegions))
	copy(targetRegions, jobRegions)
	sort.Strings(targetRegions)

	basePeriod := time.Duration(check.Period)
	n := len(targetRegions)

	// Inter-region offset ("spread"), resolved once from the same inputs the
	// worker's release path uses (spec 2026-07-20-05) so the phase is
	// reproducible across processes: default period/n, or the check's
	// region_spread override. Every region's job now runs at the FULL base
	// period (no split) — the spread only staggers their phases.
	spread := scheduling.RegionSpread(basePeriod, n, check.RegionSpreadDuration())

	// No regions: ensure exactly one job without a region. Still jitters the
	// single job (NextAligned with region=nil) so identical checks don't
	// herd on creation (D1's "single/no-region jobs get jitter-only phase").
	if n == 0 {
		return s.reconcileRegionlessJob(ctx, check, existingJobs, planWeight, relevel)
	}

	// Build map of existing regions
	existingByRegion := make(map[string]*models.CheckJob)
	for _, job := range existingJobs {
		if job.Region != nil {
			existingByRegion[*job.Region] = job
		}
	}

	targetSet := make(map[string]bool, n)
	for _, r := range targetRegions {
		targetSet[r] = true
	}

	// Region-set change (add/remove of a sibling region) shifts every
	// survivor's index even when nothing else about the job changed, so it
	// must also force re-leveling (D2). Compare the existing job region set
	// to the target set; a mismatch in either direction (removed or added)
	// counts as changed.
	regionSetChanged := len(existingByRegion) != n
	if !regionSetChanged {
		for existingRegion := range existingByRegion {
			if !targetSet[existingRegion] {
				regionSetChanged = true

				break
			}
		}
	}

	// Delete jobs for removed regions (and any null-region jobs)
	for _, job := range existingJobs {
		if job.Region == nil || !targetSet[*job.Region] {
			if err := s.db.DeleteCheckJob(ctx, job.UID); err != nil {
				return fmt.Errorf("failed to delete check job: %w", err)
			}
		}
	}

	// Create jobs for new regions, update period for existing. Every region's
	// job runs at the full base period (spec 2026-07-20-05 — no more split
	// period); the spread staggers their phases.
	for _, region := range targetRegions {
		if existing, ok := existingByRegion[region]; ok {
			regionCopy := region
			scheduleChanged := relevel || regionSetChanged

			if err := s.syncExistingJob(ctx, existing, check, planWeight, scheduleChanged, func() time.Time {
				return scheduling.NextAlignedOffset(
					time.Now(), basePeriod, basePeriod, check.UID, check.PhaseOffsetDuration(),
					&regionCopy, targetRegions, spread,
				)
			}); err != nil {
				return err
			}
		} else {
			// Create new job, phase-aligned per D1 (replaces the old one-shot
			// time.Now().Add(basePeriod * i) stagger, which was never
			// maintained after creation — F1).
			regionCopy := region
			scheduledAt := scheduling.NextAlignedOffset(
				time.Now(), basePeriod, basePeriod, check.UID, check.PhaseOffsetDuration(),
				&regionCopy, targetRegions, spread,
			)

			job := newCheckJobFor(check, planWeight, &regionCopy, scheduledAt)

			if err := s.db.CreateCheckJob(ctx, job); err != nil {
				return fmt.Errorf("failed to create check job: %w", err)
			}
		}
	}

	return nil
}

// reconcileRegionlessJob keeps exactly one region-less job for a check with
// no job region (a passive check, or one with no region at all). The one that
// is there is updated in place: deleting and recreating it, as this used to do
// on every edit, made an in-flight run's release fail and dropped the edit's
// effect for that run (spec 2026-10-12-05). Any other row is deleted.
func (s *Service) reconcileRegionlessJob(
	ctx context.Context, check *models.Check, existingJobs []*models.CheckJob, planWeight int, relevel bool,
) error {
	basePeriod := time.Duration(check.Period)
	nextAligned := func() time.Time {
		return scheduling.NextAlignedOffset(
			time.Now(), basePeriod, basePeriod, check.UID, check.PhaseOffsetDuration(), nil, nil, 0,
		)
	}

	var kept *models.CheckJob

	for _, job := range existingJobs {
		if kept == nil && job.Region == nil {
			kept = job

			continue
		}

		if err := s.db.DeleteCheckJob(ctx, job.UID); err != nil {
			return fmt.Errorf("failed to delete check job: %w", err)
		}
	}

	if kept != nil {
		return s.syncExistingJob(ctx, kept, check, planWeight, relevel, nextAligned)
	}

	scheduledAt := nextAligned()

	return s.db.CreateCheckJob(ctx, newCheckJobFor(check, planWeight, nil, scheduledAt))
}

// newCheckJobFor materializes a new job row for one region (nil: none) of a
// check.
func newCheckJobFor(check *models.Check, planWeight int, region *string, scheduledAt time.Time) *models.CheckJob {
	job := models.NewCheckJob(check.OrganizationUID, check.UID, check.Period)
	job.Type = check.Type
	job.Lane = models.InitialLaneForType(check.Type)
	job.Config = check.Config
	job.ConfigPrivate = check.ConfigPrivate
	job.ConfigPrivateKeys = check.ConfigPrivateKeys
	job.ConfigSealed = check.ConfigSealed
	job.Encrypted = check.ConfigPrivate != nil
	job.Region = region
	job.ScheduledAt = &scheduledAt
	job.EffectiveScheduledAt = &scheduledAt
	job.PlanWeight = planWeight

	return job
}

// syncExistingJob brings one surviving job row in step with its check, in
// place. forceSchedule re-levels the phase even when the row's own columns did
// not change (a region-set change or an explicit relevel); nextScheduledAt
// gives the re-leveled due time.
//
//nolint:cyclop // the two reasons to touch a row, and the multi-step cases
func (s *Service) syncExistingJob(
	ctx context.Context, existing *models.CheckJob, check *models.Check, planWeight int,
	forceSchedule bool, nextScheduledAt func() time.Time,
) error {
	// Two independent reasons to touch the row, deliberately kept
	// apart (spec 2026-08-29-09):
	//
	//   scheduleChanged — something that feeds the phase formula moved
	//     (period, region set, an explicit relevel) or the check
	//     changed type. Only these may rewrite scheduled_at.
	//   contentChanged — the dispatch payload drifted (config, secrets,
	//     plan weight). These must reach the job row, but must NOT
	//     shift when it runs: a config edit that also re-leveled the
	//     phase would silently drift the check's execution timing on
	//     every unrelated edit.
	//
	// Before the split, a stale config could only be repaired as a
	// side effect of "we decided to reschedule", so any miss in the
	// comparison stranded the job's config forever.
	scheduleChanged := forceSchedule ||
		existing.Period != check.Period ||
		existing.Type != check.Type

	contentChanged := existing.PlanWeight != planWeight ||
		!configEqual(existing.Config, check.Config) ||
		!optStrEqual(existing.ConfigPrivate, check.ConfigPrivate) ||
		!optStrEqual(existing.ConfigPrivateKeys, check.ConfigPrivateKeys) ||
		!optStrEqual(existing.ConfigSealed, check.ConfigSealed)

	if !scheduleChanged && !contentChanged {
		return nil
	}

	query := s.db.DB().NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("period = ?", check.Period).
		Set("type = ?", check.Type).
		Set("config = ?", check.Config).
		// Keep the job's secret columns in step with the check so an
		// updated credential (v1 envelope or region-sealed blob) reaches the
		// dispatch row without waiting for a region-set change (spec
		// 2026-07-16-02).
		Set("config_private = ?", check.ConfigPrivate).
		Set("config_private_keys = ?", check.ConfigPrivateKeys).
		Set("config_sealed = ?", check.ConfigSealed).
		Set("encrypted = ?", check.ConfigPrivate != nil).
		Set("plan_weight = ?", planWeight).
		Set("updated_at = ?", time.Now()).
		Where("uid = ?", existing.UID)

	// A crawl run in progress was started against the old config: cancel
	// it, and the next one starts fresh right away rather than a full period
	// later (specs 2026-10-03-03, 2026-10-22-03). The cancel's end hook has
	// already released the job; this update sets it due after that.
	rerunNow := checkerdef.CheckType(existing.Type).IsMultiStep() &&
		(existing.Type != check.Type || !configEqual(existing.Config, check.Config)) &&
		s.cancelRuns(ctx, existing.CheckUID)

	// A type change crossing the multi-step boundary moves the job between
	// the bulk lane and the fast lane (spec 2026-10-03-03): the cost
	// classifier never moves a job out of bulk on its own.
	if existing.Type != check.Type &&
		checkerdef.CheckType(existing.Type).IsMultiStep() != checkerdef.CheckType(check.Type).IsMultiStep() {
		query = query.Set("lane = ?", models.InitialLaneForType(check.Type))
	}

	switch {
	case rerunNow:
		now := time.Now()
		query = query.
			Set("scheduled_at = ?", now).
			Set("effective_scheduled_at = ?", now)
	case scheduleChanged:
		scheduledAt := nextScheduledAt()
		query = query.
			Set("scheduled_at = ?", scheduledAt).
			Set("effective_scheduled_at = ?", scheduledAt)
	}

	if _, err := query.Exec(ctx); err != nil {
		return fmt.Errorf("failed to update check job: %w", err)
	}

	// A plan-weight drift alone changes nothing a run sees.
	if !scheduleChanged && configEqual(existing.Config, check.Config) &&
		optStrEqual(existing.ConfigPrivate, check.ConfigPrivate) &&
		optStrEqual(existing.ConfigPrivateKeys, check.ConfigPrivateKeys) &&
		optStrEqual(existing.ConfigSealed, check.ConfigSealed) {
		return nil
	}

	return s.rerunInFlight(ctx, existing.UID)
}

// rerunInFlight parks a run request on a job a worker holds right now (spec
// 2026-10-12-05). That worker runs the config and period it claimed, and its
// release reschedules from the old period: without this an edit made mid-run
// (a 1 h check moved to 10 s, a new DNS baseline) waited a whole old period.
// The release makes the job due at once, so the edited config runs next. An
// idle job is left alone: it picks the edit up on its next claim.
func (s *Service) rerunInFlight(ctx context.Context, jobUID string) error {
	now := time.Now()

	if _, err := s.db.DB().NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("run_requested_at = COALESCE(run_requested_at, ?)", now).
		Where("uid = ?", jobUID).
		Where("lease_expires_at >= ?", now).
		Exec(ctx); err != nil {
		return fmt.Errorf("re-run in-flight check job: %w", err)
	}

	return nil
}

// optStrEqual compares two optional strings by value.
func optStrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// configEqual reports whether two JSONMap configs are the SAME config as a
// worker would see it — that is, whether they serialize to identical JSON.
//
// It used to compare values with fmt.Sprintf("%v", …), which is type-blind:
// []any{float64(200), float64(403)} and []any{"200", "403"} both render as
// "[200 403]", so a PATCH that fixed a config's value *types* was judged
// "equal" and never reached check_jobs.config. The job then kept dispatching
// the broken snapshot forever while the check's own config column looked
// correct (spec 2026-08-29-09). "true" vs true is the same trap.
//
// Both sides are decoded-JSON values (float64 / string / bool / map / slice),
// so canonical JSON equality is exactly "would the worker see a different
// config". encoding/json sorts map keys, so key order is not a false
// difference (pinned by TestConfigEqualKeyOrderIsNotADifference). A marshal
// error is treated as "not equal", which errs towards re-syncing the job.
func configEqual(configA, configB models.JSONMap) bool {
	if len(configA) != len(configB) {
		return false
	}

	// Both empty (or nil): equal. Handled before marshaling because a nil map
	// encodes as "null" and an empty one as "{}", which are not byte-equal
	// even though neither carries any configuration.
	if len(configA) == 0 {
		return true
	}

	rawA, errA := json.Marshal(map[string]any(configA))
	rawB, errB := json.Marshal(map[string]any(configB))

	if errA != nil || errB != nil {
		return false
	}

	return bytes.Equal(rawA, rawB)
}

// convertCheckToResponse converts a database Check model to a CheckResponse.
// Returns the public config plus the list of encrypted-key names — secret
// values are never echoed back to the client. The dashboard uses
// configPrivateKeys to render placeholder dots.
func (s *Service) convertCheckToResponse(check *models.Check) CheckResponse {
	// Convert Period to database string format (HH:MM:SS)
	periodValue, _ := check.Period.Value()
	periodStr, _ := periodValue.(string)

	// RegionSpread (optional): same HH:MM:SS string form as the period; left
	// nil in the response when the check uses the default period/region_count.
	var regionSpreadStr *string
	if check.RegionSpread != nil {
		spreadValue, _ := check.RegionSpread.Value()
		if s, ok := spreadValue.(string); ok {
			regionSpreadStr = &s
		}
	}

	var privateKeys []string
	if check.ConfigPrivateKeys != nil {
		_ = json.Unmarshal([]byte(*check.ConfigPrivateKeys), &privateKeys)
	}

	// Defense-in-depth: strip any declared-secret key from the outgoing public
	// config and union it into configPrivateKeys, regardless of storage mode.
	// The storage split (applyEncryption) already keeps secrets out of the
	// public column, but this protects not-yet-migrated rows and any future
	// write path that forgets to split — the invariant "a secret value never
	// leaves the API" holds even if the row is malformed. Mirrors
	// stripSecretKeysForExport.
	publicConfig, privateKeys := redactSecretConfig(check, privateKeys)

	response := CheckResponse{
		UID:                       check.UID,
		Name:                      check.Name,
		Slug:                      check.Slug,
		Description:               check.Description,
		CheckGroupUID:             check.CheckGroupUID,
		Type:                      &check.Type,
		Config:                    publicConfig,
		TargetHost:                checkerdef.ExtractTargetHost(publicConfig),
		ConfigPrivateKeys:         privateKeys,
		RedactedConfigKeys:        redactedConfigKeys(check.Type, publicConfig),
		SecretsEncryption:         secretsEncryptionOf(check, privateKeys),
		Regions:                   check.Regions,
		Placement:                 check.EffectivePlacement(),
		RegionCount:               autoOnlyCount(check),
		RegionPool:                autoOnlyPool(check),
		Enabled:                   &check.Enabled,
		Internal:                  &check.Internal,
		Period:                    &periodStr,
		RegionSpread:              regionSpreadStr,
		Status:                    check.Status.String(),
		StatusChangedAt:           check.StatusChangedAt,
		DisabledAt:                check.DisabledAt,
		LastResultAt:              check.LastResultAt,
		StaleThresholdSeconds:     int(check.StaleThreshold().Seconds()),
		CreatedAt:                 &check.CreatedAt,
		CreatedBy:                 check.CreatedBy,
		ReopenCooldownMultiplier:  check.ReopenCooldownMultiplier,
		FlappingWindowSeconds:     check.FlappingWindowSeconds,
		FlapBackoffFactor:         check.FlapBackoffFactor,
		MaxRecoveryMultiplier:     check.MaxRecoveryMultiplier,
		ConfirmationPeriodSeconds: check.ConfirmationPeriodSeconds,
		RecoveryPeriodSeconds:     check.RecoveryPeriodSeconds,
		EscalationPolicyUID:       check.EscalationPolicyUID,
		TracerouteOnFailure:       renderTraceroutePolicy(check.TracerouteOnFailure),
		ReminderIntervalSeconds:   copyIntPtr(check.ReminderIntervalSeconds),
		FlapState:                 buildFlapStateResponse(check, time.Now()),
		DegradedFailures:          check.EffectiveDegradedFailures(),
		DegradedFailuresWindow:    check.EffectiveDegradedFailuresWindow(),
		DegradedSlow:              check.EffectiveDegradedSlow(),
		DegradedSlowWindow:        check.EffectiveDegradedSlowWindow(),
		SlowThresholdMs:           check.EffectiveSlowThresholdMs(),
		DegradedEnabled:           check.DegradedEnabled,
		Inverted:                  check.Inverted,
		Sample:                    check.IsSample(),
		SampleState:               check.SampleState,
	}

	failQuorumResponse(check, &response)

	return response
}

// buildFlapStateResponse computes the check's live flapState block (spec
// 2026-08-24-05), or nil when there is nothing to report: an effective flap
// count of 0 covers both "the flapping feature is off for this check" and
// "no flap state has accumulated" (never happened, or the rolling window has
// since lapsed — see models.Check.EffectiveFlapCount, the lazy-reset trap).
func buildFlapStateResponse(check *models.Check, now time.Time) *FlapStateResponse {
	effectiveCount := check.EffectiveFlapCount(now)
	if effectiveCount == 0 {
		return nil
	}

	return &FlapStateResponse{
		FlapCount:                      effectiveCount,
		LastOutageAt:                   check.LastOutageAt,
		EffectiveRecoveryPeriodSeconds: int(check.EffectiveRecoveryPeriodAt(now) / time.Second),
	}
}

// attachSchedulingInfo populates response.Scheduling from the check's
// per-region check_jobs rows (spec 2026-07-01-04 D3): the cost/delay EWMAs
// are the max across regions (the worst region is the one occupying a slot),
// and dutyCyclePct = round(100 × cost_ewma_ms / period_ms). The block stays
// absent until the first run produces a cost signal (cost_ewma_ms == 0).
func (s *Service) attachSchedulingInfo(ctx context.Context, check *models.Check, response *CheckResponse) error {
	jobs, err := s.db.ListCheckJobsByCheckUID(ctx, check.UID)
	if err != nil {
		return fmt.Errorf("failed to get check jobs: %w", err)
	}

	var costMs, delayMs float64

	for _, job := range jobs {
		costMs = math.Max(costMs, job.CostEWMAMs)
		delayMs = math.Max(delayMs, job.DelayEWMAMs)
	}

	// No cost signal yet (never ran) → the block is omitted.
	if costMs <= 0 {
		return nil
	}

	dutyCyclePct := 0
	if periodMs := time.Duration(check.Period).Milliseconds(); periodMs > 0 {
		dutyCyclePct = int(math.Round(100 * costMs / float64(periodMs)))
	}

	response.Scheduling = &CheckSchedulingResponse{
		CostEwmaMs:   costMs,
		DelayEwmaMs:  delayMs,
		DutyCyclePct: dutyCyclePct,
	}

	return nil
}

// resultStatusString converts a Result's raw status int to its string form,
// shared by both the full (detail) and slim (list) LastResultResponse
// conversions.
func resultStatusString(result *models.Result) string {
	statusStr := "unknown"
	if result.Status != nil {
		switch *result.Status {
		case int(models.ResultStatusUp):
			statusStr = "up"
		case int(models.ResultStatusWarning):
			statusStr = "warning"
		case int(models.ResultStatusDegraded):
			statusStr = "degraded"
		case int(models.ResultStatusDown):
			statusStr = "down"
		case int(models.ResultStatusTimeout):
			statusStr = "timeout"
		case int(models.ResultStatusError):
			statusStr = "error"
		case int(models.ResultStatusCreated):
			statusStr = "created"
		case int(models.ResultStatusAbandoned):
			// Reaper-minted terminal status: the attempt was never reported
			// on. Rendered neutrally, never as a failure (spec 2026-08-18-10).
			statusStr = "abandoned"
		}
	}

	return statusStr
}

// convertResultToLastResultResponse converts a Result model to the full
// LastResultResponse, including Output/Metrics. Detail responses
// (GetCheck) only — the detail page renders Output, Metrics, and the
// SSL-chain card from these fields.
func (s *Service) convertResultToLastResultResponse(result *models.Result) *LastResultResponse {
	if result == nil {
		return nil
	}

	return &LastResultResponse{
		UID:        result.UID,
		Status:     resultStatusString(result),
		Timestamp:  result.PeriodStart,
		DurationMs: result.Duration,
		Output:     result.Output,
		Metrics:    result.Metrics,
	}
}

// convertResultToLastResultResponseSlim converts a Result model to a slim
// LastResultResponse for list responses (ListChecks): {uid, status,
// timestamp, durationMs} only — Output/Metrics are omitted (spec
// 2026-07-06-01 Part B). No list consumer (checks.index.tsx,
// dashboard-page.tsx, status-dashboard.tsx) reads those fields; carrying
// them made list payloads ~48% larger for data that's never rendered.
func (s *Service) convertResultToLastResultResponseSlim(result *models.Result) *LastResultResponse {
	if result == nil {
		return nil
	}

	return &LastResultResponse{
		UID:        result.UID,
		Status:     resultStatusString(result),
		Timestamp:  result.PeriodStart,
		DurationMs: result.Duration,
	}
}

// reapCheckAttachments soft-deletes a deleted check's check-scoped attachments
// (spec 2026-09-25-34: the captures of runs that opened no incident, and
// "Capture now" captures). Best-effort and run after the delete, like every
// reaper: the check is gone either way, and the state-cleanup orphan sweep
// catches whatever this misses.
func (s *Service) reapCheckAttachments(ctx context.Context, orgUID, checkUID string) {
	if _, err := s.db.DeleteFilesByTopicPrefix(ctx, orgUID, attachments.CheckTopicPrefix(checkUID)); err != nil {
		slog.WarnContext(ctx, "Failed to reap check attachments", "checkUid", checkUID, "error", err)
	}
}

// emitEvent creates an event for the check lifecycle.
func (s *Service) emitEvent(
	ctx context.Context,
	orgUID string,
	eventType models.EventType,
	check *models.Check,
) error {
	// Built through internal/audit so a check event carries the same actor
	// identity (user/token, source IP, user agent) as every other audit event.
	// Before spec 2026-08-21-09 these rows hardcoded actor_type=user and never
	// set actor_uid at all, so "who deleted this check?" had no answer.
	event := audit.NewEvent(ctx, orgUID, eventType,
		audit.Target{Type: "check", UID: check.UID, Name: checkDisplayName(check)},
		models.JSONMap{
			eventPayloadCheckUIDKey:  check.UID,
			eventPayloadCheckSlugKey: check.Slug,
			eventPayloadCheckNameKey: check.Name,
			"check_type":             check.Type,
		})
	event.CheckUID = &check.UID

	// A created check is version 1 of its history (spec 2026-10-03-06);
	// check.updated is emitted with its version by the DB layer.
	if eventType == models.EventTypeCheckCreated {
		event.Payload["version"] = 1

		// Why the server created it on its own (spec 2026-12-22-01).
		if source := dbctx.ChangeSourceFromContext(ctx); source != nil && source.Reason != "" {
			event.Payload["reason"] = source.Reason
		}
	}

	if err := s.db.CreateEvent(ctx, event); err != nil {
		return fmt.Errorf("failed to create event: %w", err)
	}

	// Notify workers to pick up the new check immediately. The express
	// runner subscribes to check.created and pulls the check_uid out of
	// the payload so it can claim the new job without going through the
	// regular fetcher pool.
	if s.eventNotifier != nil {
		payload := "{}"
		if encoded, err := json.Marshal(map[string]string{eventPayloadCheckUIDKey: check.UID}); err == nil {
			payload = string(encoded)
		}

		if err := s.eventNotifier.Notify(ctx, string(eventType), payload); err != nil {
			slog.WarnContext(ctx, "failed to send real-time notification",
				"event_type", eventType,
				"error", err,
			)
			// Don't fail check creation for notification errors
		}
	}

	return nil
}

// Export/Import types

// SecretsMarkerStripped is the value of ExportDocument.Secrets when the export
// had every secret-bearing config key removed. It is a string enum (rather than
// a bool) so a future trusted-transport export can add "included".
const SecretsMarkerStripped = "stripped"

// ExportDocument represents the top-level JSON export format. It is the canonical
// in-memory representation shared by export, import, and apply; the JSON tags
// carry the v1 shape (for backward-compatible v1 decode), while v2 in/out is
// handled by the wire layer in export_v2.go and the custom UnmarshalJSON below.
type ExportDocument struct {
	Version      int    `json:"version"`
	ExportedAt   string `json:"exportedAt"`
	Organization string `json:"organization"`
	// Secrets flags whether secret-bearing keys (passwords, tokens, private
	// keys, ...) were removed from every check's Config. "stripped" means the
	// operator re-enters secrets after import. Serialized as the v2 `secrets`
	// marker; import accepts the legacy `_secretsStripped` bool too (see
	// UnmarshalJSON).
	Secrets string        `json:"secrets,omitempty"`
	Checks  []ExportCheck `json:"checks"`
	// Channels, MaintenanceWindows and StatusPages are the other kinds `sp
	// apply` reconciles (spec 2026-11-21-01). Optional.
	Channels           []ExportChannel           `json:"channels,omitempty"`
	MaintenanceWindows []ExportMaintenanceWindow `json:"maintenanceWindows,omitempty"`
	StatusPages        []ExportStatusPage        `json:"statusPages,omitempty"`
	// Groups carries the knowledge of existing check groups, by slug (spec
	// 2026-12-11-11). Apply never creates a group from it.
	Groups []ExportGroupKnowledge `json:"groups,omitempty"`
}

// ExportCheck represents a single check in the export format. The alerting
// fields are pointers so import can distinguish "absent" (resolve to the
// document default, then the system default) from an explicit value.
type ExportCheck struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	// PreviousSlug, when set on an apply manifest, makes a slug rename
	// reconcile in place (rather than delete+create). Ignored by export and
	// import; only the apply reconcile path consults it.
	PreviousSlug string         `json:"previousSlug,omitempty"`
	Description  string         `json:"description,omitempty"`
	Type         string         `json:"type"`
	Config       map[string]any `json:"config"`
	Regions      []string       `json:"regions,omitempty"`
	// SealedSecrets carries client-sealed secrets in a config-as-code
	// document (spec 2026-11-10-03 §4), e.g. the output of `solidping seal`.
	// Import and apply validate it exactly like the write API. Export never
	// writes it: secrets are stripped.
	SealedSecrets *SealedSecretsRequest `json:"sealedSecrets,omitempty"`
	// Placement / RegionCount / RegionPool (spec 2026-09-25-06). Placement is
	// "auto" for an automatically placed check; absent reads as pinned when
	// regions are listed, and as "no opinion" otherwise. An auto check's
	// regions belong to the scheduler, so the v2 exporter omits them.
	Placement                 string            `json:"placement,omitempty"`
	RegionCount               *int              `json:"regionCount,omitempty"`
	RegionPool                []string          `json:"regionPool,omitempty"`
	Labels                    map[string]string `json:"labels,omitempty"`
	Enabled                   bool              `json:"enabled"`
	Internal                  bool              `json:"internal,omitempty"`
	Period                    string            `json:"period,omitempty"`
	Group                     string            `json:"group,omitempty"`
	ConfirmationPeriodSeconds *int              `json:"confirmationPeriodSeconds,omitempty"`
	EscalationThreshold       *int              `json:"escalationThreshold,omitempty"`
	RecoveryPeriodSeconds     *int              `json:"recoveryPeriodSeconds,omitempty"`
	// TracerouteOnFailure is the per-check path-trace policy (spec
	// 2026-08-21-10): `inherit`, `on` or `off`, absent meaning `inherit`.
	//
	// IT MUST TRAVEL. An operator who set `off` on a check probing somebody
	// else's network is expressing a POLICY, and a round-trip that silently
	// dropped it would resolve back to the org default — which is ON. An
	// explicit opt-out quietly becoming an opt-in on restore, with no diff to
	// notice, is the worst direction this field could fail in.
	TracerouteOnFailure string `json:"tracerouteOnFailure,omitempty"`
	// ReminderIntervalSeconds (spec 2026-10-12-16): absent means inherit the
	// org default, 0 is off. Like TracerouteOnFailure it must travel, and
	// absent is imported as an explicit inherit.
	ReminderIntervalSeconds *int `json:"reminderIntervalSeconds,omitempty"`
	// FailQuorum is the multi-region quorum (spec 2026-09-25-10); absent is
	// the default. Like TracerouteOnFailure, absent is imported as an explicit
	// "default", so a re-import resets a check that was taken off it.
	FailQuorum               *regionquorum.Value `json:"failQuorum,omitempty"`
	ReopenCooldownMultiplier *int                `json:"reopenCooldownMultiplier,omitempty"`
	FlappingWindowSeconds    *int                `json:"flappingWindowSeconds,omitempty"`
	FlapBackoffFactor        *int                `json:"flapBackoffFactor,omitempty"`
	MaxRecoveryMultiplier    *int                `json:"maxRecoveryMultiplier,omitempty"`
	// Degraded detection (spec 2026-09-22-03): the raw per-check columns, NOT
	// the resolved Effective*() values.
	//
	// IT MUST TRAVEL, for the same reason as TracerouteOnFailure above but in
	// the mirror direction: an unconfigured check (nil) has to round-trip as
	// unconfigured, not freeze today's code default into the document — a
	// later retune of models.Default* would otherwise pin every previously-
	// unconfigured check to a stale value, and every diff/plan would report a
	// spurious change the moment the default changes. An operator's explicit
	// 0 (a rule turned off) must equally survive as an explicit 0, not
	// collapse into "unset".
	//
	// DegradedEnabled is deliberately a plain, always-present bool rather than
	// a pointer, mirroring Enabled above: it is NOT nullable on the model
	// (check.go), and false is itself a meaningful, common state (every
	// pre-existing check, and any new check the operator has not yet opted
	// into paging for) rather than an absence to omit.
	DegradedFailures       *int `json:"degradedFailures,omitempty"`
	DegradedFailuresWindow *int `json:"degradedFailuresWindow,omitempty"`
	DegradedSlow           *int `json:"degradedSlow,omitempty"`
	DegradedSlowWindow     *int `json:"degradedSlowWindow,omitempty"`
	SlowThresholdMs        *int `json:"slowThresholdMs,omitempty"`
	DegradedEnabled        bool `json:"degradedEnabled"`
	// Inverted flips the meaning of the check's condition (issue #1732).
	// Deliberately a plain, always-present bool like DegradedEnabled above:
	// false is itself a meaningful state (every pre-existing check), not an
	// absence to omit, so a re-import never reads a stale default into it.
	Inverted  bool                 `json:"inverted"`
	DependsOn []ExportedDependency `json:"dependsOn,omitempty"`
	// Knowledge is the check's context and notes (spec 2026-12-11-11),
	// upserted by apply. Nil leaves them alone.
	Knowledge *ExportKnowledge `json:"knowledge,omitempty"`
}

// ExportedDependency mirrors an edge in slug-keyed form. Slug-keyed because
// export documents are portable across instances where UIDs differ.
type ExportedDependency struct {
	ParentSlug  string `json:"parentSlug"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
}

// ImportPlanEntry is one reconcile decision for a single document entry: what
// the import would do to that slug and, for an update, exactly which fields
// move. It is the per-check half of the counts below — a caller that needs to
// know WHY a file does not match reads this rather than diffing client-side.
type ImportPlanEntry struct {
	Slug   string `json:"slug"`
	Action string `json:"action"`
	// Changes is populated for `update` only. Secret-bearing and
	// reference-derived values are masked (see CheckFieldChange).
	Changes []CheckFieldChange `json:"changes,omitempty"`
}

// ImportResult represents the result of an import operation.
type ImportResult struct {
	Created int `json:"created"`
	// Updated counts the entries that would change at least one field.
	// Before spec 2026-09-11-04 it counted every MATCHED slug, changed or
	// not: re-importing a file that was byte-for-byte the current export
	// answered `created=1 updated=482`, so the one question config-as-code
	// exists to answer — does this file match the instance? — had no answer
	// short of a client-side diff.
	Updated int `json:"updated"`
	// Unchanged counts the matched entries whose NORMALIZED EFFECTIVE state
	// is already what the document asks for. `created=0 updated=0 deleted=0`
	// with a non-zero Unchanged is the machine-readable "the file matches".
	Unchanged int `json:"unchanged"`
	// Deleted and Unmanaged are structurally zero for /import — it has no
	// managed scope and never deletes by absence. They are reported anyway so
	// /import and /apply answer with the same five counters and a CI job can
	// read one shape (see ApplyResult for the endpoint that moves them).
	Deleted   int `json:"deleted"`
	Unmanaged int `json:"unmanaged"`
	// Plan is the per-entry decision, in document order.
	Plan []ImportPlanEntry `json:"plan"`
	// Skipped counts the document entries whose dependsOn edges were NOT
	// applied: on a real run, those whose own upsert failed in pass 1; on a
	// dry run, every entry carrying dependsOn, since pass 2 cannot resolve
	// edges against state the dry run did not write. It was declared and never
	// incremented until spec 2026-09-10-01 — a field that always reads 0
	// implies a semantics the endpoint does not have.
	Skipped int           `json:"skipped"`
	Errors  []ImportError `json:"errors"`
	// DryRun echoes whether this was a dry run, and Caveats names the
	// validations THIS dry run could not perform without writing (see
	// DryRunCaveat). A dry run reports the same created/updated/errors a real
	// run would, EXCEPT where a caveat says otherwise — which is why the
	// caveats travel in the response rather than in the documentation.
	DryRun  bool           `json:"dryRun"`
	Caveats []DryRunCaveat `json:"caveats,omitempty"`
	// Warnings carries the same advisory notes /apply returns — today, the one
	// about ${env:} resolving on the executing process. Import and apply take
	// the same document; they answer the same way about it.
	Warnings []string `json:"warnings,omitempty"`
}

// ImportError represents an error for a specific check during import.
type ImportError struct {
	Index int    `json:"index"`
	Slug  string `json:"slug"`
	Error string `json:"error"`
	// State is set only in the one outcome where an item failed AND left
	// something behind: "created-incomplete" means the check row was inserted,
	// finishing it failed, and the compensating delete failed too — so the row
	// really is on disk. Absent means nothing was written for this item.
	State string `json:"state,omitempty"`
	// Code is the machine code of the refusal when it has one, e.g.
	// SEALING_RECIPIENTS_CHANGED for sealedSecrets sealed to a stale
	// recipient set (spec 2026-11-10-03 §4).
	Code string `json:"code,omitempty"`
	// Recipients are the current recipients, with SEALING_RECIPIENTS_CHANGED.
	Recipients []sealing.Recipient `json:"recipients,omitempty"`
}

// importErrorFor builds the item error of a failed plan or write.
func importErrorFor(index int, slug string, err error) *ImportError {
	importErr := &ImportError{Index: index, Slug: slug, Error: err.Error()}

	var changed *SealingRecipientsChangedError
	if errors.As(err, &changed) {
		importErr.Code = string(errorCodeSealingRecipientsChanged)
		importErr.Recipients = changed.Recipients
	}

	if errors.Is(err, ErrSealedTargetChanged) {
		importErr.Code = string(errorCodeSealedTargetChanged)
	}

	return importErr
}

// ImportStateCreatedIncomplete is the ImportError.State value for a check that
// exists but is not fully configured. Named because callers key on it.
const ImportStateCreatedIncomplete = "created-incomplete"

// ExportChecks exports checks for an organization in the portable JSON format.
//
//nolint:gocritic // group/label/dep resolution in one pass
func (s *Service) ExportChecks(
	ctx context.Context, orgSlug string, opts ListChecksOptions,
) (*ExportDocument, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	// Fetch all checks (no pagination limit for export)
	filter := &models.ListChecksFilter{
		Labels:        opts.Labels,
		CheckGroupUID: opts.CheckGroupUID,
		Query:         opts.Query,
	}

	checks, _, err := s.db.ListChecks(ctx, org.UID, filter)
	if err != nil {
		return nil, err
	}

	labelsMap, groupMap, depsByChild, err := s.loadExportSidecars(ctx, org.UID, checks)
	if err != nil {
		return nil, err
	}

	exportChecks := projectChecksToExport(checks, labelsMap, groupMap, depsByChild)

	// Deterministic ordering: group (empty group last), then slug. Keeps
	// git-committed exports diff-clean and groups related checks together.
	sort.SliceStable(exportChecks, func(i, j int) bool {
		groupI, groupJ := exportChecks[i].Group, exportChecks[j].Group
		if groupI != groupJ {
			switch {
			case groupI == "":
				return false
			case groupJ == "":
				return true
			default:
				return groupI < groupJ
			}
		}

		return exportChecks[i].Slug < exportChecks[j].Slug
	})

	return &ExportDocument{
		Version:      ExportVersionV2,
		ExportedAt:   time.Now().UTC().Format(time.RFC3339),
		Organization: orgSlug,
		Checks:       exportChecks,
		Secrets:      SecretsMarkerStripped,
	}, nil
}

// loadExportSidecars reads everything a check projection needs besides the
// rows themselves: the labels, the group UID → name map, and the dependency
// edges keyed by child UID and rendered slug-first (export documents are
// portable across instances where UIDs differ).
//
// Factored out of ExportChecks so the import/apply planner can project the
// org's CURRENT state through the very same code the exporter uses — which is
// what makes "a fresh export plans as unchanged" a property of the code rather
// than a coincidence between two implementations (spec 2026-09-11-04).
func (s *Service) loadExportSidecars(
	ctx context.Context, orgUID string, checks []*models.Check,
) (map[string][]*models.Label, map[string]string, map[string][]ExportedDependency, error) {
	checkUIDs := make([]string, len(checks))
	for i, c := range checks {
		checkUIDs[i] = c.UID
	}

	labelsMap, err := s.db.GetLabelsForChecks(ctx, checkUIDs)
	if err != nil {
		return nil, nil, nil, err
	}

	groups, err := s.db.ListCheckGroups(ctx, orgUID)
	if err != nil {
		return nil, nil, nil, err
	}

	groupMap := make(map[string]string, len(groups))
	for _, g := range groups {
		groupMap[g.UID] = g.Name
	}

	allDeps, err := s.db.ListCheckDependenciesByOrg(ctx, orgUID)
	if err != nil {
		return nil, nil, nil, err
	}

	slugByUID := make(map[string]string, len(checks))
	for _, c := range checks {
		if c.Slug != nil {
			slugByUID[c.UID] = *c.Slug
		}
	}

	depsByChild := make(map[string][]ExportedDependency, len(checks))
	for _, dep := range allDeps {
		parentSlug, ok := slugByUID[dep.ParentCheckUID]
		// Skip edges whose parent isn't in the projected set (filtered out by
		// the caller's labels/group filter, or otherwise unreachable). The dep
		// is left intact in the DB; the document simply can't represent it.
		if !ok || parentSlug == "" {
			continue
		}

		entry := ExportedDependency{ParentSlug: parentSlug, Kind: string(dep.Kind)}
		if dep.Description != nil {
			entry.Description = *dep.Description
		}

		depsByChild[dep.ChildCheckUID] = append(depsByChild[dep.ChildCheckUID], entry)
	}

	for childUID := range depsByChild {
		sort.Slice(depsByChild[childUID], func(i, j int) bool {
			return depsByChild[childUID][i].ParentSlug < depsByChild[childUID][j].ParentSlug
		})
	}

	return labelsMap, groupMap, depsByChild, nil
}

// projectChecksToExport turns stored rows into the canonical ExportCheck shape
// — the ONE place that mapping lives. The exporter renders the result; the
// import/apply planner diffs a document against it.
func projectChecksToExport(
	checks []*models.Check,
	labelsMap map[string][]*models.Label,
	groupMap map[string]string,
	depsByChild map[string][]ExportedDependency,
) []ExportCheck {
	exportChecks := make([]ExportCheck, 0, len(checks))

	for _, check := range checks {
		periodValue, _ := check.Period.Value()
		periodStr, _ := periodValue.(string)

		exported := ExportCheck{
			Type:                      check.Type,
			Config:                    stripSecretKeysForExport(check),
			Regions:                   check.Regions,
			Enabled:                   check.Enabled,
			Internal:                  check.Internal,
			Period:                    periodStr,
			ConfirmationPeriodSeconds: intPtr(check.ConfirmationPeriodSeconds),
			EscalationThreshold:       intPtr(check.EscalationThreshold),
			RecoveryPeriodSeconds:     intPtr(check.RecoveryPeriodSeconds),
			TracerouteOnFailure:       renderTraceroutePolicy(check.TracerouteOnFailure),
			ReminderIntervalSeconds:   copyIntPtr(check.ReminderIntervalSeconds),
			FailQuorum:                exportedFailQuorum(check),
			ReopenCooldownMultiplier:  check.ReopenCooldownMultiplier,
			FlappingWindowSeconds:     intPtr(check.FlappingWindowSeconds),
			FlapBackoffFactor:         intPtr(check.FlapBackoffFactor),
			MaxRecoveryMultiplier:     intPtr(check.MaxRecoveryMultiplier),
			// Raw pointer copies, not check.Effective*() — see the field
			// comment on ExportCheck for why the distinction is load-bearing.
			DegradedFailures:       check.DegradedFailures,
			DegradedFailuresWindow: check.DegradedFailuresWindow,
			DegradedSlow:           check.DegradedSlow,
			DegradedSlowWindow:     check.DegradedSlowWindow,
			SlowThresholdMs:        check.SlowThresholdMs,
			DegradedEnabled:        check.DegradedEnabled,
			Inverted:               check.Inverted,
		}

		if check.Name != nil {
			exported.Name = *check.Name
		}
		if check.Slug != nil {
			exported.Slug = *check.Slug
		}
		if check.Description != nil {
			exported.Description = *check.Description
		}

		projectPlacementToExport(check, &exported)

		if check.CheckGroupUID != nil {
			if name, ok := groupMap[*check.CheckGroupUID]; ok {
				exported.Group = name
			}
		}

		if labels, ok := labelsMap[check.UID]; ok && len(labels) > 0 {
			exported.Labels = make(map[string]string, len(labels))
			for _, label := range labels {
				exported.Labels[label.Key] = label.Value
			}
		}

		if deps := depsByChild[check.UID]; len(deps) > 0 {
			exported.DependsOn = deps
		}

		exportChecks = append(exportChecks, exported)
	}

	return exportChecks
}

// intPtr returns a pointer to v. Used by the exporter to populate the
// pointer-typed ExportCheck alerting fields from concrete model values.
func intPtr(v int) *int { return &v }

// ExportedConfigFor returns the config a check would carry in an export
// document: its stored config minus every key the exporter strips.
//
// Exported for the cross-checker export-leak tripwire in checkers/registry
// (TestExportNeverCarriesAMintedToken), which has to run the REAL exporter —
// a test that re-implemented the stripping rule would stay green against an
// exporter that stopped applying it, which is exactly the regression that let
// a live ingest token reach a customer's git history.
func ExportedConfigFor(check *models.Check) map[string]any {
	return stripSecretKeysForExport(check)
}

// stripSecretKeysForExport returns the check's Config with every key
// declared as secret by the checker (and every key already in
// ConfigPrivateKeys) removed. Exports are portable across instances and
// re-encrypting under a different KEK is out of scope, so the safe
// default is "operator re-enters secrets after import".
//
// It strips SecretFields() ∪ ExportRedactedFields() — the second set being the
// keys that are public AT REST but must never reach a committed file (the email
// ingest token, an SMTP probe's delivery_to). Before spec 2026-09-11-02 only
// the first set was stripped, so a document stamped `secrets: stripped` carried
// a live 48-hex-char ingest token twice over. Redacted fields are RESTORED on
// import/apply (preserveAbsentRedactedFields / deriveRedactedFields), so the
// round trip loses nothing.
func stripSecretKeysForExport(check *models.Check) map[string]any {
	out := make(map[string]any, len(check.Config))
	for k, v := range check.Config {
		out[k] = v
	}

	// The stripped set lives in hiddenExportConfigKeys so the import/apply
	// differ compares the two sides on exactly the keys the exporter keeps.
	for k := range hiddenExportConfigKeys(check.Type, check.ConfigPrivateKeys) {
		delete(out, k)
	}

	return out
}

// redactSecretConfig computes the (publicConfig, configPrivateKeys) pair for a
// read response: the check's Config with every declared-secret key (and every
// key already advertised in ConfigPrivateKeys) stripped out, plus the union of
// the already-advertised private keys with any secret key that was actually
// present in the public config.
//
// This is the read-time defense-in-depth for convertCheckToResponse: the
// storage split (applyEncryption) already keeps secrets out of the public
// column in every mode, but this guarantees the "no secret value leaves the
// API" invariant even for a row whose split was never applied — a
// not-yet-migrated plaintext row, or a future write path that forgets to
// split. A copy is returned so the cached model is never mutated.
func redactSecretConfig(check *models.Check, privateKeys []string) (map[string]any, []string) {
	secretSet := map[string]struct{}{}
	if cfg, ok := configregistry.ParseConfig(checkerdef.CheckType(check.Type)); ok {
		for _, k := range credentials.SecretFieldsFor(cfg) {
			secretSet[k] = struct{}{}
		}
	}

	advertised := make(map[string]struct{}, len(privateKeys))
	for _, k := range privateKeys {
		secretSet[k] = struct{}{}
		advertised[k] = struct{}{}
	}

	public := make(map[string]any, len(check.Config))
	for key, value := range check.Config {
		if _, isSecret := secretSet[key]; isSecret {
			// Present-but-secret: strip it from the public config and make sure
			// it is advertised as a private key (placeholder dot), since the
			// value has to live somewhere the operator can re-enter it.
			advertised[key] = struct{}{}

			continue
		}

		public[key] = value
	}

	if len(advertised) == 0 {
		return public, nil
	}

	keys := make([]string, 0, len(advertised))
	for k := range advertised {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return public, keys
}

// redactedConfigKeys returns the keys of publicConfig that hold a credential
// sent in clear: the check type's ExportRedactedFields() and SecretFields(),
// sorted, nil when none is present. The dashboard keeps those values out of
// the session replay; the list comes from the checker so dash0 never needs a
// hard-coded copy.
func redactedConfigKeys(checkType string, publicConfig map[string]any) []string {
	cfg, ok := configregistry.ParseConfig(checkerdef.CheckType(checkType))
	if !ok {
		return nil
	}

	candidates := append(credentials.ExportRedactedFieldsFor(cfg), credentials.SecretFieldsFor(cfg)...)

	var keys []string

	for _, key := range candidates {
		if _, present := publicConfig[key]; present && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}

	sort.Strings(keys)

	return keys
}

// ImportChecks imports checks from an export document.
func (s *Service) ImportChecks(
	ctx context.Context, orgSlug string, doc *ExportDocument, dryRun bool,
) (*ImportResult, error) {
	// Config-as-code: versions written by an import say so (spec 2026-10-03-06).
	ctx = WithChangeOrigin(ctx, models.CheckVersionOriginApply)

	// A plain import stamps no managed label, so the label is ordinary user
	// data here and a document that drops it really would drop it.
	return s.importChecks(ctx, orgSlug, doc, dryRun, diffOptions{})
}

// importChecks is ImportChecks with the comparison options /apply needs (it
// stamps the managed label itself, after the plan is computed).
func (s *Service) importChecks(
	ctx context.Context, orgSlug string, doc *ExportDocument, dryRun bool, diffOpts diffOptions,
) (*ImportResult, error) {
	if !isSupportedExportVersion(doc.Version) {
		return nil, ErrUnsupportedExportVersion
	}

	if len(doc.Checks) == 0 {
		return nil, ErrEmptyChecksArray
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	// Pre-fetch existing groups for name matching
	existingGroups, err := s.db.ListCheckGroups(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	groupByName := make(map[string]*models.CheckGroup, len(existingGroups))
	for _, g := range existingGroups {
		groupByName[strings.ToLower(g.Name)] = g
	}

	result, snapshot, caveats, prepErr := s.prepareImport(ctx, org, doc, dryRun)
	if prepErr != nil {
		return nil, prepErr
	}

	pass1Failed := make(map[string]struct{}, 0)

	for i := range doc.Checks {
		// pendingCreates only matters on a dry run: it is how many creations
		// this document has already decided on but not written, which is what
		// lets the quota gate see the document as a whole. On a real run the
		// creations are on disk and the gate counts them itself.
		pendingCreates := 0
		if dryRun {
			pendingCreates = result.Created
		}

		action, changes, importErr := s.importSingleCheck(ctx, &importItem{
			org: org, orgSlug: orgSlug, entry: &doc.Checks[i], index: i, dryRun: dryRun,
			groupByName: groupByName, pendingCreates: pendingCreates, caveats: caveats,
			snapshot: snapshot, diffOpts: diffOpts, notes: &result.Warnings,
		})
		if importErr != nil {
			result.Errors = append(result.Errors, *importErr)
			pass1Failed[doc.Checks[i].Slug] = struct{}{}

			continue
		}

		result.record(doc.Checks[i].Slug, action, changes)
	}

	result.Warnings = append(result.Warnings, unappliableWarnings(unappliableFromImportPlan(result.Plan))...)

	// Pass 2: apply dependsOn after every check has been upserted, so a
	// payload can declare both endpoints of an edge for the first time.
	// Skipped on dry-run since pass 1 only simulated the upserts.
	if !dryRun {
		s.importDependencies(ctx, org.UID, doc.Checks, pass1Failed, result)

		return result, nil
	}

	countSkippedDependencies(doc.Checks, result)
	result.Caveats = caveats.list()

	return result, nil
}

// unappliableFromImportPlan indexes an import plan by the unappliable fields it
// changes. Separate from the apply adapter only because the two plan entry
// types differ; both feed the same unappliableWarnings.
func unappliableFromImportPlan(plan []ImportPlanEntry) map[string][]string {
	changedSlugs := map[string][]string{}
	for i := range plan {
		collectUnappliable(changedSlugs, plan[i].Slug, plan[i].Changes)
	}

	return changedSlugs
}

// record files one decided entry: the plan row plus the counter it belongs to.
func (r *ImportResult) record(slug, action string, changes []CheckFieldChange) {
	r.Plan = append(r.Plan, ImportPlanEntry{Slug: slug, Action: action, Changes: changes})

	switch action {
	case ActionCreate:
		r.Created++
	case ActionUnchanged:
		r.Unchanged++
	default:
		r.Updated++
	}
}

// countSkippedDependencies is the dry run's accounting for the pass-2 work it
// is not doing: it cannot resolve edges against state it did not write, so it
// counts them as skipped rather than pretending there was none.
func countSkippedDependencies(checks []ExportCheck, result *ImportResult) {
	for i := range checks {
		if len(checks[i].DependsOn) > 0 {
			result.Skipped++
		}
	}
}

// prepareImport does everything an import must settle BEFORE it touches a
// single entry: prove every secret reference resolves (so a missing one fails
// before any mutation), read the org's current state once, and seed the result
// and the dry run's caveat collector.
func (s *Service) prepareImport(
	ctx context.Context, org *models.Organization, doc *ExportDocument, dryRun bool,
) (*ImportResult, *orgCheckSnapshot, *caveatSet, error) {
	// Import and apply take the SAME document, so they must treat secret
	// references the same way (spec 2026-09-11-03). Before that spec only
	// ApplyChecks validated them: a manifest that /apply handled correctly was
	// stored LITERALLY by /import, and the probe then sent the string
	// "${env:SP_SSO_AUTHTEST_PASSWORD}" to the target. Validation is shared now
	// — the reference is stored either way, and an unresolvable one is a hard
	// 400 from both endpoints, dry run included.
	refWarnings, refErr := s.validateSecretRefs(ctx, org.UID, doc)
	if refErr != nil {
		return nil, nil, nil, refErr
	}

	// The org's CURRENT state, projected through the exporter's own code, is
	// what "unchanged" is measured against. Read ONCE, before any mutation, so
	// a real run reports the same actions its dry run did.
	snapshot, snapErr := s.loadOrgCheckSnapshot(ctx, org.UID)
	if snapErr != nil {
		return nil, nil, nil, snapErr
	}

	result := &ImportResult{
		Errors:   []ImportError{},
		Plan:     make([]ImportPlanEntry, 0, len(doc.Checks)),
		DryRun:   dryRun,
		Warnings: refWarnings,
	}

	// A dry run reports what it could not fully reproduce. The slug race is
	// unconditional (it is a property of planning ahead of writing at all);
	// the rest are discovered per item as the document is planned.
	var caveats *caveatSet

	if dryRun {
		caveats = newCaveatSet()
		caveats.add(DryRunCaveatSlugRace)
	}

	return result, snapshot, caveats, nil
}

// anyDependsOn reports whether any entry in the document declares a dependency
// — pass 2 is skipped entirely when none does.
func anyDependsOn(checks []ExportCheck) bool {
	for i := range checks {
		if len(checks[i].DependsOn) > 0 {
			return true
		}
	}

	return false
}

// importDependencies applies the additive dep merge for pass 2 of import.
// Skipped silently for any check whose pass-1 upsert failed; otherwise
// resolves slugs, runs validators, and writes/updates edges. Errors land in
// result.Errors with the same shape as pass-1 errors.
func (s *Service) importDependencies(
	ctx context.Context,
	orgUID string,
	checks []ExportCheck,
	pass1Failed map[string]struct{},
	result *ImportResult,
) {
	if !anyDependsOn(checks) {
		return
	}

	currentChecks, _, err := s.db.ListChecks(ctx, orgUID, &models.ListChecksFilter{})
	if err != nil {
		result.Errors = append(result.Errors, ImportError{
			Index: -1, Slug: "", Error: "list checks for dep import: " + err.Error(),
		})

		return
	}

	uidBySlug := make(map[string]string, len(currentChecks))
	for _, c := range currentChecks {
		if c.Slug != nil {
			uidBySlug[*c.Slug] = c.UID
		}
	}

	for i := range checks {
		entry := &checks[i]
		if len(entry.DependsOn) == 0 {
			continue
		}

		if _, failed := pass1Failed[entry.Slug]; failed {
			result.Skipped++
			result.Errors = append(result.Errors, ImportError{
				Index: i, Slug: entry.Slug,
				Error: "skipped dependsOn: pass-1 upsert failed for this check",
			})

			continue
		}

		childUID, ok := uidBySlug[entry.Slug]
		if !ok {
			result.Errors = append(result.Errors, ImportError{
				Index: i, Slug: entry.Slug,
				Error: "dependsOn: cannot resolve own slug after upsert",
			})

			continue
		}

		for j := range entry.DependsOn {
			dep := &entry.DependsOn[j]
			parentUID, ok := uidBySlug[dep.ParentSlug]
			if !ok {
				result.Errors = append(result.Errors, ImportError{
					Index: i, Slug: entry.Slug,
					Error: "dependsOn: unknown parent slug: " + dep.ParentSlug,
				})

				continue
			}

			if applyErr := s.applyImportEdge(ctx, orgUID, parentUID, childUID, dep); applyErr != nil {
				result.Errors = append(result.Errors, ImportError{
					Index: i, Slug: entry.Slug,
					Error: "dependsOn[" + dep.ParentSlug + "]: " + applyErr.Error(),
				})
			}
		}
	}
}

// applyImportEdge writes (or updates) one edge for pass-2 import. Returns the
// validation error if any. Additive: existing edges with same kind+desc are
// no-ops; differing kind/desc triggers update; absent edges are created after
// a cycle check.
func (s *Service) applyImportEdge(
	ctx context.Context, orgUID, parentUID, childUID string, dep *ExportedDependency,
) error {
	if parentUID == childUID {
		return errDepImportSelfEdge
	}

	kind := models.CheckDependencyKind(dep.Kind)
	if !kind.IsValid() {
		return fmt.Errorf("%w: %s", errDepInvalidImportKind, dep.Kind)
	}

	existing, err := s.db.FindCheckDependencyEdge(ctx, parentUID, childUID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find edge: %w", err)
	}

	var descPtr *string
	if dep.Description != "" {
		desc := dep.Description
		descPtr = &desc
	}

	if existing != nil {
		return s.maybeUpdateEdge(ctx, existing, kind, descPtr)
	}

	if cycleErr := s.assertEdgeNoCycle(ctx, orgUID, parentUID, childUID); cycleErr != nil {
		return cycleErr
	}

	newEdge := models.NewCheckDependency(orgUID, parentUID, childUID, kind, descPtr)

	return s.db.CreateCheckDependency(ctx, newEdge)
}

// sameDesc reports whether two optional descriptions carry the same value.
func sameDesc(left, right *string) bool {
	if left == nil && right == nil {
		return true
	}

	if left == nil || right == nil {
		return false
	}

	return *left == *right
}

// assertEdgeNoCycle is the package-local mirror of
// checkdependencies.Service.assertNoCycle — kept inline to avoid coupling the
// checks handler to the dependency handler. DFS over the existing org graph;
// if `parent` is reachable from `child`, adding (parent → child) closes a
// cycle.
func (s *Service) assertEdgeNoCycle(ctx context.Context, orgUID, parentUID, childUID string) error {
	const depthCap = 32

	deps, err := s.db.ListCheckDependenciesByOrg(ctx, orgUID)
	if err != nil {
		return fmt.Errorf("list deps for cycle check: %w", err)
	}

	adjacency := make(map[string][]string, len(deps))
	for _, dep := range deps {
		adjacency[dep.ParentCheckUID] = append(adjacency[dep.ParentCheckUID], dep.ChildCheckUID)
	}

	stack := []string{childUID}
	visited := map[string]struct{}{childUID: {}}

	for depth := 0; depth < depthCap && len(stack) > 0; depth++ {
		next := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		for _, child := range adjacency[next] {
			if child == parentUID {
				return errDepCycleSimpleEdge
			}

			if _, ok := visited[child]; ok {
				continue
			}

			visited[child] = struct{}{}
			stack = append(stack, child)
		}
	}

	return nil
}

// validateImportedCheck rejects a document entry that cannot be turned into a
// check at all: missing required fields, an unknown type, or a client reaching
// for the server-owned `internal` flag. Split out of importSingleCheck so the
// per-entry contract lives in one readable place.
func validateImportedCheck(exportedCheck *ExportCheck, index int, types docTypes) *ImportError {
	// Validate required fields
	if exportedCheck.Slug == "" {
		return &ImportError{Index: index, Slug: exportedCheck.Slug, Error: "slug is required"}
	}
	if exportedCheck.Type == "" {
		return &ImportError{Index: index, Slug: exportedCheck.Slug, Error: "type is required"}
	}
	if exportedCheck.Config == nil {
		return &ImportError{Index: index, Slug: exportedCheck.Slug, Error: "config is required"}
	}
	// A document is client-supplied input like any request body, so `internal`
	// is refused here too (spec 2026-08-27-01). This server never PRODUCES a
	// document containing it — ExportChecks lists with the default filter,
	// which is `internal = FALSE` — so the only way to get here is a
	// hand-written manifest reaching for the quota exemption.
	if exportedCheck.Internal {
		return &ImportError{
			Index: index, Slug: exportedCheck.Slug,
			Error: "internal: " + ErrInternalFieldNotWritable.Error(),
		}
	}

	// Validate check type
	if !types.known(exportedCheck.Type) {
		return &ImportError{
			Index: index, Slug: exportedCheck.Slug, Error: "invalid check type: " + exportedCheck.Type,
		}
	}

	return nil
}

// importSingleCheck imports a single check in two phases.
//
// PLAN (always runs, dry run included): the per-entry contract, the
// created-vs-updated lookup, group resolution, building the
// UpsertCheckRequest, and then the SAME request validation the write path
// performs — label keys/values, the checker's own Validate, regions, period
// and alerting bounds, and the entitlement quota for a would-create item.
// Before spec 2026-09-10-01 the dry run returned right after the slug lookup,
// so a document that could not possibly be written dry-ran clean.
//
// APPLY (real run only): the group creation and the upsert itself.
//
// Returns (action, changes, error): the action is one of ActionCreate,
// ActionUpdate or ActionUnchanged, and changes is populated for ActionUpdate.
func (s *Service) importSingleCheck(
	ctx context.Context, item *importItem,
) (string, []CheckFieldChange, *ImportError) {
	exportedCheck, index := item.entry, item.index
	org, orgSlug, dryRun := item.org, item.orgSlug, item.dryRun

	if validationErr := validateImportedCheck(exportedCheck, index, s.documentTypes(ctx, org.UID)); validationErr != nil {
		return "", nil, validationErr
	}

	// Resolve the group. On a dry run an absent group is "would create" —
	// recorded in the local map so a second entry naming the same group plans
	// against the same decision, but never written.
	checkGroupUID, groupErr := s.resolveImportGroup(ctx, org, exportedCheck, item.groupByName, dryRun)
	if groupErr != nil {
		return "", nil, &ImportError{
			Index: index, Slug: exportedCheck.Slug, Error: "failed to create group: " + groupErr.Error(),
		}
	}

	if note := s.reconcileImportTemplateLabels(ctx, org.UID, exportedCheck); note != "" && item.notes != nil {
		*item.notes = append(*item.notes, fmt.Sprintf("check %q: %s", exportedCheck.Slug, note))
	}

	upsertReq := buildImportUpsertRequest(exportedCheck, checkGroupUID)

	// Computed from the PRE-write snapshot, so a real run reports the same
	// decision its dry run did rather than "everything I just wrote changed".
	// It never decides create-vs-update on its own — see resolveImportAction.
	action, changes := s.planImportAction(ctx, org, item)

	if dryRun {
		created, planErr := s.PlanUpsert(
			ctx, org, exportedCheck.Slug, &upsertReq, item.pendingCreates, item.caveats)
		if planErr != nil {
			return "", nil, importErrorFor(index, exportedCheck.Slug, planErr)
		}

		resolved, resolvedChanges := resolveImportAction(created, action, changes)

		return resolved, resolvedChanges, nil
	}

	_, created, upsertErr := s.UpsertCheck(ctx, orgSlug, exportedCheck.Slug, &upsertReq)
	if upsertErr != nil {
		importErr := importErrorFor(index, exportedCheck.Slug, upsertErr)

		// The one case where a failed item still left a row on disk: the
		// check was inserted and neither completed nor removed. Reported so
		// the caller can see exactly which slugs exist instead of trusting a
		// created count that would be a lie (spec 2026-09-10-01).
		if errors.Is(upsertErr, ErrCheckCreatedIncomplete) {
			importErr.State = ImportStateCreatedIncomplete
		}

		return "", nil, importErr
	}

	resolved, resolvedChanges := resolveImportAction(created, action, changes)

	return resolved, resolvedChanges, nil
}

// resolveImportAction is the ONE place create-vs-update is decided, and it
// defers to what the upsert actually did rather than to what the planner could
// see.
//
// The distinction is not academic. The snapshot is keyed by SLUG, while the
// upsert resolves uid-or-slug (GetCheckByUidOrSlug) and nothing constrains a
// document entry's `slug` to be a slug — so an entry naming a UID matches a row
// the snapshot never indexed. Letting the planner's "I don't know this slug"
// stand would then count an UPDATE as a create, which is the counting lie this
// whole spec exists to remove, reintroduced one layer down.
//
// So: `created` from the write (or from PlanUpsert's identical lookup) decides.
// A planner that saw nothing for a row the upsert did find yields `update` with
// no field list — an equality that cannot be proven is never reported as
// equality.
func resolveImportAction(
	created bool, planned string, changes []CheckFieldChange,
) (string, []CheckFieldChange) {
	if created {
		return ActionCreate, nil
	}

	if planned == "" {
		return ActionUpdate, nil
	}

	return planned, changes
}

// importItem carries one document entry plus everything the planner and the
// writer need for it. A struct rather than nine positional parameters, which
// is also what keeps the argument-limit linter quiet.
type importItem struct {
	org            *models.Organization
	orgSlug        string
	entry          *ExportCheck
	index          int
	dryRun         bool
	groupByName    map[string]*models.CheckGroup
	pendingCreates int
	caveats        *caveatSet
	snapshot       *orgCheckSnapshot
	diffOpts       diffOptions
	// notes collects the plan notes of the document (the reserved template
	// labels kept or dropped, spec 2026-12-17-30).
	notes *[]string
}

// planImportAction decides update-vs-unchanged for one entry against the
// pre-write snapshot, and ONLY that: an entry the snapshot does not know
// answers "" — "no opinion" — because whether that is a create is the upsert's
// answer to give, not the planner's (see resolveImportAction).
func (s *Service) planImportAction(
	ctx context.Context, org *models.Organization, item *importItem,
) (string, []CheckFieldChange) {
	current, existing := item.snapshot.lookup(item.entry.Slug)
	if current == nil || existing == nil {
		return "", nil
	}

	changes := s.diffCheck(ctx, org, existing, current, item.entry, item.diffOpts)
	if len(changes) == 0 {
		return ActionUnchanged, nil
	}

	return ActionUpdate, changes
}

// resolveImportGroup resolves (and, on a real run, auto-creates) the check
// group named by a document entry, returning nil when the entry names none.
func (s *Service) resolveImportGroup(
	ctx context.Context,
	org *models.Organization,
	exportedCheck *ExportCheck,
	groupByName map[string]*models.CheckGroup,
	dryRun bool,
) (*string, error) {
	if exportedCheck.Group == "" {
		return nil, nil //nolint:nilnil // no group is a valid absence, not an error
	}

	key := strings.ToLower(exportedCheck.Group)

	group, ok := groupByName[key]
	if !ok {
		groupSlug, slugErr := s.resolveImportGroupSlug(ctx, org.UID, exportedCheck.Group, groupByName)
		if slugErr != nil {
			return nil, slugErr
		}

		group = models.NewCheckGroup(org.UID, exportedCheck.Group, groupSlug)

		if !dryRun {
			if createErr := s.db.CreateCheckGroup(ctx, group); createErr != nil {
				return nil, createErr
			}
		}

		groupByName[key] = group
	}

	// On a dry run this UID belongs to a group that does not exist. That is
	// fine and deliberate: nothing downstream of here writes on a dry run, and
	// the planner never dereferences the group — what matters is that the
	// planned request has the same SHAPE the real one will.
	return &group.UID, nil
}

// importGroupSlugFallback is the slug an imported group gets when its name has
// nothing usable, and the suffix a too-short name gets ("DE" -> "de-group"),
// the same as a group created from the dashboard.
const importGroupSlugFallback = "group"

// resolveImportGroupSlug derives the slug of a group the import auto-creates.
// It follows the dashboard's rules (internal/slugs): always a valid slug, and
// a -2, -3, ... suffix when the derived one is used by a group of the org or
// by a group this same import already planned (two names such as "EU West"
// and "eu-west" derive the same slug but are different groups).
func (s *Service) resolveImportGroupSlug(
	ctx context.Context, orgUID, name string, planned map[string]*models.CheckGroup,
) (string, error) {
	taken := func(ctx context.Context, slug string) (bool, error) {
		for _, group := range planned {
			if group.Slug == slug {
				return true, nil
			}
		}

		existing, err := s.db.GetCheckGroupBySlug(ctx, orgUID, slug)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}

		return existing != nil, nil
	}

	slug, err := slugs.Entity().Resolve(ctx, slugs.Entity().Generate(name, importGroupSlugFallback), taken)
	if errors.Is(err, slugs.ErrExhausted) {
		return "", ErrSlugConflict
	}

	return slug, err
}

// buildImportUpsertRequest turns one document entry into the upsert request
// both the plan and the apply phase use — one construction, so a dry run can
// never validate a different request from the one that gets written.
//
// The alerting fields are already resolved (check value → document default →
// absent) by the time the document is decoded, so a nil pointer here means
// "use the system default".
func buildImportUpsertRequest(exportedCheck *ExportCheck, checkGroupUID *string) UpsertCheckRequest {
	upsertReq := UpsertCheckRequest{
		Name:          exportedCheck.Name,
		Description:   exportedCheck.Description,
		CheckGroupUID: checkGroupUID,
		Type:          exportedCheck.Type,
		Config:        exportedCheck.Config,
		Regions:       exportedCheck.Regions,
		Enabled:       &exportedCheck.Enabled,
		// Internal is never forwarded — refused above (spec 2026-08-27-01).
		Labels:                    exportedCheck.Labels,
		ConfirmationPeriodSeconds: exportedCheck.ConfirmationPeriodSeconds,
		RecoveryPeriodSeconds:     exportedCheck.RecoveryPeriodSeconds,
		ReopenCooldownMultiplier:  exportedCheck.ReopenCooldownMultiplier,
		FlappingWindowSeconds:     exportedCheck.FlappingWindowSeconds,
		FlapBackoffFactor:         exportedCheck.FlapBackoffFactor,
		MaxRecoveryMultiplier:     exportedCheck.MaxRecoveryMultiplier,
		DegradedFailures:          exportedCheck.DegradedFailures,
		DegradedFailuresWindow:    exportedCheck.DegradedFailuresWindow,
		DegradedSlow:              exportedCheck.DegradedSlow,
		DegradedSlowWindow:        exportedCheck.DegradedSlowWindow,
		SlowThresholdMs:           exportedCheck.SlowThresholdMs,
		// DegradedEnabled is a plain bool on the document (never absent),
		// unlike the five numerics above — always forwarded explicitly, the
		// same way Enabled is a few lines up. Inverted is the same shape.
		DegradedEnabled: &exportedCheck.DegradedEnabled,
		Inverted:        &exportedCheck.Inverted,
		SealedSecrets:   exportedCheck.SealedSecrets,
	}
	if exportedCheck.Period != "" {
		upsertReq.Period = &exportedCheck.Period
	}

	upsertReq.TracerouteOnFailure = importedTraceroutePolicy(exportedCheck.TracerouteOnFailure)
	// Absent is an explicit inherit, so a re-import resets an override.
	upsertReq.ReminderIntervalSeconds = optionalIntOf(copyIntPtr(exportedCheck.ReminderIntervalSeconds))
	upsertReq.FailQuorum = importedFailQuorum(exportedCheck.FailQuorum)

	if exportedCheck.Placement != "" {
		placement := exportedCheck.Placement
		upsertReq.Placement = &placement
	}

	upsertReq.RegionCount = exportedCheck.RegionCount

	if exportedCheck.RegionPool != nil {
		pool := append([]string(nil), exportedCheck.RegionPool...)
		upsertReq.RegionPool = &pool
	}

	return upsertReq
}

// importedTraceroutePolicy resolves a document's path-trace field to something
// always sent on the upsert.
//
// Absent means `inherit`, which is what an omitted field would resolve to
// anyway — but sending it EXPLICITLY is what makes a re-import idempotent for a
// check that had been moved off `inherit` and is now being moved back. An
// import that "leaves it unchanged" would make the applied state depend on
// whatever the check happened to be before, which is the opposite of what
// applying a manifest means.
func importedTraceroutePolicy(value string) *string {
	policy := value
	if policy == "" {
		policy = TraceroutePolicyInherit
	}

	return &policy
}

// CloneCheckRequest carries the optional overrides for the clone endpoint.
// All fields are optional — an empty body produces a clone with safe defaults
// (`(copy)` suffix on name, `-copy` suffix on slug, enabled=true).
type CloneCheckRequest struct {
	Name          *string `json:"name,omitempty"`
	Slug          *string `json:"slug,omitempty"`
	Description   *string `json:"description,omitempty"`
	CheckGroupUID *string `json:"checkGroupUid,omitempty"`
	Enabled       *bool   `json:"enabled,omitempty"`
}

// cloneValidate runs the save-time rules on a clone before it is inserted:
// the demo shape rules, then the same config validation as create/PATCH. The
// clone is a new save of the source's stored config, so a `${env:NAME}` stored
// before the operator allowlist existed (or since removed from it) is refused
// here rather than copied (spec 2026-10-16-03).
//
// It also replaces the server-managed config fields the clone copied from its
// source with fresh ones (remintServerManagedFields), so what is validated is
// what gets stored.
func (s *Service) cloneValidate(ctx context.Context, orgUID string, clone *models.Check) error {
	if mintErr := s.remintServerManagedFields(ctx, orgUID, clone); mintErr != nil {
		return mintErr
	}

	if demoErr := assertDemoCheckShape(
		ctx, clone.Type, time.Duration(clone.Period), clone.Regions,
	); demoErr != nil {
		return demoErr
	}

	effective, err := s.cloneEffectiveConfig(ctx, clone)
	if err != nil {
		return err
	}

	return s.firstConfigValidationError(ctx, orgUID, clone.Type, effective, clone.Regions)
}

// remintServerManagedFields gives a clone fresh values for the server-managed
// config fields instead of the source's (spec 2026-11-14-01): two email checks
// sharing an inbound token would share an inbound address, which the unique
// index refuses anyway. The checker's Validate mints them, as on create.
func (s *Service) remintServerManagedFields(ctx context.Context, orgUID string, clone *models.Check) error {
	fields := s.serverManagedFieldsFor(ctx, orgUID, clone.Type)
	if len(fields) == 0 {
		return nil
	}

	config := maps.Clone(clone.Config)
	if config == nil {
		config = map[string]any{}
	}

	for _, field := range fields {
		delete(config, field)
	}

	spec := &checkerdef.CheckSpec{Config: config}
	if err := s.validateSpecFor(ctx, orgUID, clone.Type, spec); err != nil {
		return err
	}

	clone.Config = spec.Config

	return nil
}

// CloneCheck creates a near-identical copy of an existing check, server-side.
// Runtime state (status streak, results, incidents, scheduler row) is not
// copied; status-page and maintenance-window references are not copied
// either. Labels and check_connections (with their per-check setting
// overrides) are re-linked to the new check. The secrets are copied too, for
// a caller who may edit the source (cloneCopySecrets).
//
//nolint:cyclop // one branch per refusal, plus the template rule
func (s *Service) CloneCheck(
	ctx context.Context, orgSlug, sourceIdentifier string, req *CloneCheckRequest,
) (CheckResponse, error) {
	ctx = withCallerChangeSource(ctx)

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckResponse{}, ErrOrganizationNotFound
	}

	source, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, sourceIdentifier)
	if err != nil || source == nil {
		return CheckResponse{}, ErrCheckNotFound
	}

	finalSlug, baseSlug, userProvidedSlug, err := s.cloneResolveSlug(ctx, org.UID, source, req)
	if err != nil {
		return CheckResponse{}, err
	}

	clone := s.cloneBuildCheck(org.UID, source, req, finalSlug)
	clone.CreatedBy = createdByForCaller(ctx)
	cloneCopySecrets(ctx, source, clone, req)

	// The clone of a template is a template (it copies the label): it never
	// runs (spec 2026-12-17-30).
	if templateErr := s.cloneTemplateRule(ctx, source, clone, req); templateErr != nil {
		return CheckResponse{}, templateErr
	}

	// Cloning is deliberately NOT ownership-gated, unlike PATCH and DELETE: it
	// mutates nothing, and the spec's own rule ("cloning a seeded check
	// produces an owned copy the visitor can then edit") is what turns the
	// read-only catalog into something a visitor can experiment with. The
	// clone lands with created_by = the caller, so the copy — and only the
	// copy — is theirs to change.
	//
	// The clone's SHAPE is still checked, so a demo session cannot use clone
	// as a side door around the type allowlist or the period floor by copying
	// a seeded check the catalog is allowed to have but a visitor is not.
	//
	// A caller below admin gets a copy that does not list: a second listing
	// is the admin's call (spec 2026-12-20-01).
	if _, lists := clone.Config[checkerdef.DiscoveryConfigKey]; lists && !CanEditDiscovery(ctx) {
		clone.Config = maps.Clone(clone.Config)
		delete(clone.Config, checkerdef.DiscoveryConfigKey)
	}

	if validateErr := s.clonePrepare(ctx, org.UID, clone, req); validateErr != nil {
		return CheckResponse{}, validateErr
	}

	// Clone bypasses CreateCheck (calls s.db.CreateCheck directly), so the
	// MaxChecks quota guard must be applied here too. Every clone is metered:
	// cloneBuildCheck never marks one internal (spec 2026-08-27-01).
	if s.entitlements != nil {
		if quotaErr := s.entitlements.CheckCreateAllowed(ctx, org.UID); quotaErr != nil {
			return CheckResponse{}, quotaErr
		}
	}

	// Same optimistic-slug race as CreateCheck: two clones of one check, or a
	// clone racing a create for the same target, resolve to the same slug.
	if createErr := s.insertCheckResolvingSlugRace(
		ctx, org.UID, baseSlug, userProvidedSlug, clone,
	); createErr != nil {
		// %w keeps errors.Is(err, ErrSlugConflict) true, so the handler still
		// maps a lost user-named-slug race to the same 400 as the pre-check.
		return CheckResponse{}, fmt.Errorf("create clone: %w", createErr)
	}

	if labelErr := s.cloneCopyLabels(ctx, source.UID, clone.UID); labelErr != nil {
		slog.WarnContext(ctx, "failed to copy labels for clone",
			"source_uid", source.UID, "clone_uid", clone.UID, "error", labelErr)
	}

	if connErr := s.cloneCopyConnections(ctx, source.UID, clone.UID, org.UID); connErr != nil {
		slog.WarnContext(ctx, "failed to copy check connections for clone",
			"source_uid", source.UID, "clone_uid", clone.UID, "error", connErr)
	}

	if eventErr := s.emitEvent(ctx, org.UID, models.EventTypeCheckCreated, clone); eventErr != nil {
		slog.WarnContext(ctx, "failed to emit check.created event for clone", "error", eventErr)
	}

	response := s.convertCheckToResponse(clone)

	if labels, lerr := s.db.GetLabelsForCheck(ctx, clone.UID); lerr == nil && len(labels) > 0 {
		response.Labels = make(map[string]string, len(labels))
		for _, lbl := range labels {
			response.Labels[lbl.Key] = lbl.Value
		}

		applyTemplateProjection(&response, clone)
	}

	// A clone is a new check with the source's labels, so it can match a
	// status page selector the instant it exists. Without this it would wait
	// for the page-view backstop — the same "new service, silently missing
	// from the board" gap dynamic sections exist to close (spec 2026-08-29-11).
	s.reconcileStatusPageSelectors(ctx, org.UID)

	return response, nil
}

// cloneResolveSlug picks the clone's slug. It returns the resolved slug, the
// base it was derived from and whether the caller asked for it by name — the
// last two so the insert can re-resolve after losing the slug race (see
// insertCheckResolvingSlugRace).
func (s *Service) cloneResolveSlug(
	ctx context.Context, orgUID string, source *models.Check, req *CloneCheckRequest,
) (string, string, bool, error) {
	sourceSlug := ""
	if source.Slug != nil {
		sourceSlug = *source.Slug
	}

	var (
		baseSlug         string
		userProvidedSlug bool
	)

	if req != nil && req.Slug != nil && *req.Slug != "" {
		if err := validateSlug(*req.Slug); err != nil {
			return "", "", false, err
		}

		baseSlug = *req.Slug
		userProvidedSlug = true
	} else {
		base := sourceSlug
		if base == "" {
			base = source.Type
		}

		baseSlug = stripCopySuffix(base) + "-copy"
	}

	finalSlug, err := s.ensureUniqueSlug(ctx, orgUID, baseSlug, userProvidedSlug)
	if err != nil {
		return "", "", false, err
	}

	return finalSlug, baseSlug, userProvidedSlug, nil
}

func (s *Service) cloneBuildCheck(
	orgUID string, source *models.Check, req *CloneCheckRequest, finalSlug string,
) *models.Check {
	targetName := resolveCloneName(source, req, finalSlug)

	clone := models.NewCheck(orgUID, finalSlug, source.Type)
	clone.Name = &targetName
	clone.Description = resolveCloneDescription(source, req)

	clone.Config = source.Config
	clone.Regions = append([]string(nil), source.Regions...)
	// The placement intent travels with the regions (spec 2026-09-25-06): a
	// clone of an automatic check is automatic, starting from the same
	// placement.
	clone.Placement = source.EffectivePlacement()
	if source.RegionCount != nil {
		count := *source.RegionCount
		clone.RegionCount = &count
	}
	clone.RegionPool = append([]string(nil), source.RegionPool...)
	clone.Period = source.Period
	// A clone is NEVER internal, whatever the source is (spec 2026-08-27-01).
	// Copying the flag would be the same quota bypass as accepting `internal`
	// on create, one door further in: an org can see its worker plumbing
	// checks by slug, and cloning one would mint an unmetered check.
	// models.NewCheck already leaves Internal false — this comment is the
	// assignment, deliberately absent.
	clone.ConfirmationPeriodSeconds = source.ConfirmationPeriodSeconds
	clone.EscalationThreshold = source.EscalationThreshold
	clone.RecoveryPeriodSeconds = source.RecoveryPeriodSeconds
	clone.TracerouteOnFailure = source.TracerouteOnFailure
	clone.ReminderIntervalSeconds = copyIntPtr(source.ReminderIntervalSeconds)
	clone.ReopenCooldownMultiplier = source.ReopenCooldownMultiplier
	clone.FlappingWindowSeconds = source.FlappingWindowSeconds
	// Degraded detection is configuration, so a clone inherits it — including
	// degraded_enabled.
	//
	// The five numerics copy the RAW pointers, not the resolved values: a source
	// that never configured them must clone to an unconfigured check too, or the
	// clone would freeze today's defaults into its own row and stop tracking a
	// future change to them.
	clone.DegradedFailures = source.DegradedFailures
	clone.DegradedFailuresWindow = source.DegradedFailuresWindow
	clone.DegradedSlow = source.DegradedSlow
	clone.DegradedSlowWindow = source.DegradedSlowWindow
	clone.SlowThresholdMs = source.SlowThresholdMs
	clone.DegradedEnabled = source.DegradedEnabled
	clone.Inverted = source.Inverted
	clone.FailQuorum = source.FailQuorum
	clone.FlapBackoffFactor = source.FlapBackoffFactor
	clone.MaxRecoveryMultiplier = source.MaxRecoveryMultiplier
	clone.EscalationPolicyUID = source.EscalationPolicyUID
	clone.CheckGroupUID = resolveCloneGroup(source, req)

	// A clone is enabled by default so it starts running immediately, like a
	// normal create. An explicit `enabled` in the request still wins.
	clone.Enabled = true
	if req != nil && req.Enabled != nil {
		clone.Enabled = *req.Enabled
	}

	return clone
}

func resolveCloneName(source *models.Check, req *CloneCheckRequest, fallback string) string {
	if req != nil && req.Name != nil && *req.Name != "" {
		return *req.Name
	}

	if source.Name != nil && *source.Name != "" {
		return stripCopyNameSuffix(*source.Name) + " (copy)"
	}

	return fallback
}

var (
	copySlugSuffixRe = regexp.MustCompile(`-copy(-\d+)?$`)
	copyNameSuffixRe = regexp.MustCompile(` \(copy\)$`)
)

// stripCopySuffix removes a trailing "-copy" or "-copy-<n>" so cloning a clone
// does not stack suffixes; ensureUniqueSlug numbers the collisions instead.
func stripCopySuffix(slug string) string {
	if stripped := copySlugSuffixRe.ReplaceAllString(slug, ""); stripped != "" {
		return stripped
	}

	return slug
}

// stripCopyNameSuffix removes a trailing " (copy)" from a check name.
func stripCopyNameSuffix(name string) string {
	if stripped := copyNameSuffixRe.ReplaceAllString(name, ""); stripped != "" {
		return stripped
	}

	return name
}

func resolveCloneDescription(source *models.Check, req *CloneCheckRequest) *string {
	if req != nil && req.Description != nil {
		copied := *req.Description

		return &copied
	}

	if source.Description != nil {
		copied := *source.Description

		return &copied
	}

	return nil
}

// checkTeamEdit refuses a change to a check the caller's teams do not cover:
// the check must sit in one of their groups, and a move must land in one too
// (spec 2026-12-08-03). newGroup is the requested group, nil when unchanged,
// "" for no group.
func checkTeamEdit(ctx context.Context, check *models.Check, newGroup *string) error {
	scope := teamaccess.FromContext(ctx)
	if scope.Unrestricted() {
		return nil
	}

	if !scope.CanEditIn(check.CheckGroupUID) {
		return teamaccess.ErrForbidden
	}

	if newGroup != nil && !scope.CanEditIn(newGroup) {
		return teamaccess.ErrForbidden
	}

	return nil
}

// resolveCheckGroupUID returns the UID of the org's check group named by
// identifier (its UID or its slug), or ErrCheckGroupNotFound. Scoping the
// lookup to the org keeps a check from being linked to another org's group,
// and a slug no longer reaches the database as an invalid uuid.
func (s *Service) resolveCheckGroupUID(ctx context.Context, orgUID, identifier string) (string, error) {
	group, err := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, identifier)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && group == nil) {
		return "", fmt.Errorf("%w (got %q)", ErrCheckGroupNotFound, identifier)
	}

	if err != nil {
		return "", fmt.Errorf("resolve check group: %w", err)
	}

	return group.UID, nil
}

// clonePrepare resolves, within the org, the group a clone request asked for
// (an inherited source group is already the org's own), then runs
// cloneValidate.
func (s *Service) clonePrepare(
	ctx context.Context, orgUID string, clone *models.Check, req *CloneCheckRequest,
) error {
	if clone.CheckGroupUID != nil && req != nil && req.CheckGroupUID != nil {
		groupUID, err := s.resolveCheckGroupUID(ctx, orgUID, *clone.CheckGroupUID)
		if err != nil {
			return err
		}

		clone.CheckGroupUID = &groupUID
	}

	// A team clones into its own groups only (spec 2026-12-08-03).
	if !teamaccess.FromContext(ctx).CanEditIn(clone.CheckGroupUID) {
		return teamaccess.ErrForbidden
	}

	return s.cloneValidate(ctx, orgUID, clone)
}

func resolveCloneGroup(source *models.Check, req *CloneCheckRequest) *string {
	if req == nil || req.CheckGroupUID == nil {
		return source.CheckGroupUID
	}

	if *req.CheckGroupUID == "" {
		return nil
	}

	value := *req.CheckGroupUID

	return &value
}

func (s *Service) cloneCopyLabels(ctx context.Context, sourceUID, cloneUID string) error {
	labels, err := s.db.GetLabelsForCheck(ctx, sourceUID)
	if err != nil {
		return fmt.Errorf("load source labels: %w", err)
	}

	if len(labels) == 0 {
		return nil
	}

	uids := make([]string, 0, len(labels))
	for _, lbl := range labels {
		// It names the one check a listed row became (spec 2026-12-22-01).
		if lbl.Key == discovery.ItemLabelKey {
			continue
		}

		uids = append(uids, lbl.UID)
	}

	if err := s.db.SetCheckLabels(ctx, cloneUID, uids); err != nil {
		return fmt.Errorf("set clone labels: %w", err)
	}

	return nil
}

func (s *Service) cloneCopyConnections(ctx context.Context, sourceUID, cloneUID, orgUID string) error {
	srcConns, err := s.db.ListCheckConnectionsWithSettings(ctx, sourceUID)
	if err != nil {
		return fmt.Errorf("list source check connections: %w", err)
	}

	for _, src := range srcConns {
		newConn := models.NewCheckConnection(cloneUID, src.ConnectionUID, orgUID)

		if src.Settings != nil {
			copied := make(models.JSONMap, len(*src.Settings))
			for key, value := range *src.Settings {
				copied[key] = value
			}

			newConn.Settings = &copied
		}

		if err := s.db.CreateCheckConnection(ctx, newConn); err != nil {
			return fmt.Errorf("create clone check connection: %w", err)
		}
	}

	return nil
}

// normalizeCheckConfig rewrites an effective config map into the canonical
// shape its checker wants stored, via the optional
// checkerdef.ConfigNormalizer interface. Unknown checker types and configs
// that don't implement it pass through untouched.
//
// It MUST be called on the effective (post-merge) config, never on a raw PATCH
// body: normalizing a patch would fold half a credential and then replace the
// stored map with it.
func normalizeCheckConfig(checkType string, effective map[string]any) (map[string]any, error) {
	cfg, ok := configregistry.ParseConfig(checkerdef.CheckType(checkType))
	if !ok {
		return effective, nil
	}

	effective = configregistry.NormalizeTarget(checkerdef.CheckType(checkType), effective)

	return checkerdef.NormalizeConfigFor(cfg, effective)
}

// applyEncryption splits the effective config into public/private using the
// checker's declared SecretFields and writes the resulting columns onto the
// check. Secrets are ALWAYS split out of the public `Config` column — the
// public column must never carry a secret value, in any mode (spec
// 2026-07-18-06).
//
// The private side is stored as: a region-sealed (age) envelope for private
// regions, an AES-GCM envelope when a master key is configured, or a plaintext
// envelope (the documented self-hosted no-key fallback) otherwise. The
// plaintext envelope keeps secrets out of the public column and out of API
// responses even though it does not encrypt them at rest.
func (s *Service) applyEncryption(ctx context.Context, check *models.Check, effective map[string]any) error {
	cfg, ok := s.parseConfigFor(ctx, check.OrganizationUID, check.Type)
	if !ok {
		// Unknown checker — keep the existing behavior: store the map as
		// plaintext and let validation fail elsewhere. Don't silently lose
		// data on the encryption seam.
		check.Config = effective
		check.ConfigPrivate = nil
		check.ConfigPrivateKeys = nil
		return nil
	}

	secrets := credentials.SecretFieldsFor(cfg)
	public, private := credentials.SplitConfig(effective, secrets)
	check.Config = public

	sealedOnly, sealErr := s.applyRegionSealing(ctx, check, private)
	if sealErr != nil {
		return sealErr
	}

	if sealedOnly {
		// Sealed-only: never store a server-decryptable copy. Placeholder
		// key names stay visible to the dashboard.
		check.ConfigPrivate = nil

		return setConfigPrivateKeys(check, private)
	}

	if len(private) == 0 {
		check.ConfigPrivate = nil
		check.ConfigPrivateKeys = nil

		return nil
	}

	// Secrets are ALWAYS split out of the public `Config` column and stored in
	// `config_private`, in every mode — the public column must never carry a
	// secret value (the leak this fixes). When a master key is configured we
	// store an AES-GCM envelope; when it is not, we store a clearly-marked
	// plaintext envelope (the documented V1 self-hosted fallback). Either way
	// `config_private_keys` is set so the dashboard renders placeholder dots.
	var (
		envelope string
		err      error
	)

	if s.creds.Enabled() {
		envelope, err = s.creds.EncryptForOrg(ctx, check.OrganizationUID, private)
		if err != nil {
			return fmt.Errorf("encrypt check config: %w", err)
		}
	} else {
		envelope, err = credentials.SealPlaintext(private)
		if err != nil {
			return fmt.Errorf("seal plaintext check config: %w", err)
		}
	}

	check.ConfigPrivate = &envelope

	return setConfigPrivateKeys(check, private)
}

// applyConfigUpdate handles a PATCHed config: the preserve-absent-secrets
// merge, timeout validation, encryption/sealing, and the sealed-only PATCH
// contract (spec 2026-07-16-02: when the request carries no secret values the
// server cannot re-seal what it cannot read — the previous sealed blob is kept
// AS-IS; secrets provided → a fresh blob replaces it). Fills the update
// struct's config columns.
//
//nolint:cyclop,funlen // one linear gate per rule
func (s *Service) applyConfigUpdate(
	ctx context.Context, check *models.Check, patch map[string]any, sealed *SealedSecretsRequest,
	update *models.CheckUpdate,
) error {
	// PATCH-merge rule: read the existing effective config (decrypting
	// the private side) and apply the spec's preserve-absent-secrets
	// behavior. A naive replace here would silently wipe encrypted
	// secrets the user can't see in their dashboard.
	oldSealed := check.ConfigSealed
	oldPrivateKeys := check.ConfigPrivateKeys

	// Sealed-only (spec 2026-07-16-02): the server cannot decrypt this row's
	// secrets, so loadDecryptedConfig below returns the public config only and
	// `merged` will lack them too. Captured now, before applyEncryption
	// changes check.ConfigPrivate — see validatePatchedConfig.
	wasSealedOnly := oldSealed != nil && check.ConfigPrivate == nil
	secretFields := s.secretFieldsForType(ctx, check.OrganizationUID, check.Type)

	if sealed != nil {
		// Regions first (spec 2026-11-08-01 §4 order): check.Regions already
		// holds the regions this PATCH leaves the check on.
		if !allPrivateRegions(check.Regions) {
			return ErrSealedSecretsRequirePrivateRegions
		}

		if shapeErr := validateSealedSecretsShape(sealed, secretFields, patch); shapeErr != nil {
			return shapeErr
		}
	}

	// A `required` org refuses plaintext secrets (spec 2026-11-08-01 §1).
	if sealed == nil {
		if modeErr := s.assertPlaintextSecretsAllowed(ctx, check.OrganizationUID, check.Type, patch); modeErr != nil {
			return modeErr
		}
	}

	merged, mergeErr := s.applyConfigPatch(ctx, check, patch)
	if mergeErr != nil {
		return mergeErr
	}

	s.preserveAbsentRedactedFields(ctx, check, merged)

	if immutableErr := assertPrivateLocationRegionUnchanged(check, merged); immutableErr != nil {
		return immutableErr
	}

	// An export-redacted field the document omitted and that preservation
	// could not supply (a check that never had one, e.g. an SMTP send-mode
	// check newly paired with an email check) is derived from what the
	// document DID carry — see deriveRedactedFields.
	merged = withInjectedConfig(merged, s.deriveRedactedFields(ctx, check.OrganizationUID, check.Type, merged))

	// Normalize the EFFECTIVE config, after the merge and before encryption —
	// never the raw patch, whose folded output would replace the stored map
	// wholesale and wipe unrelated keys.
	merged, normErr := s.normalizeConfigFor(ctx, check.OrganizationUID, check.Type, merged)
	if normErr != nil {
		return normErr
	}

	// The checker's own Validate — the same per-type structural rules create
	// and the dry-run validate endpoint enforce (e.g. HTTP's
	// expectedStatusCodes must be strings, method must be a known verb).
	// Runs first so a malformed type never reaches the shared validators
	// below. See validatePatchedConfig for the sealed-only handling.
	// A client-sealed blob replaces every secret: the merged config keeps
	// none of the stored ones, and the checker validates placeholders.
	validated := merged
	if sealed != nil {
		merged, _ = credentials.SplitConfig(merged, secretFields)
		validated = withInjectedConfig(merged, sealedPlaceholders(check.Type, sealed.Keys))
	}

	// A browser-sealed blob is bound to the check's target (spec
	// 2026-11-11-01): a new URL, host or port needs new secrets.
	if targetErr := s.assertSealedTargetKept(ctx, check, merged,
		sealed != nil || len(secretKeysWithValues(merged, secretFields)) > 0 ||
			len(storedKeysIn(oldPrivateKeys, explicitlyClearedKeys(patch, secretFields))) > 0,
	); targetErr != nil {
		return targetErr
	}

	if cfgErr := s.validatePatchedConfig(
		ctx, check.OrganizationUID, check.Type, validated, wasSealedOnly, oldPrivateKeys,
	); cfgErr != nil {
		return cfgErr
	}

	// The shared config validators — the uniform timeout cap, the
	// address-family rule, the tunnel reference rules and the SMTP send-mode
	// rules — all on the MERGED config, so a PATCH cannot smuggle any of them
	// past the gate. Same list the create path and the dry-run validate
	// endpoint read.
	if cfgErr := s.firstConfigValidationError(
		withTunnelSelf(ctx, check.UID), check.OrganizationUID, check.Type, validated, check.Regions,
	); cfgErr != nil {
		return cfgErr
	}

	cleared := explicitlyClearedKeys(patch, secretFields)

	if sealed != nil {
		if coverErr := assertCoversStoredSecrets(oldPrivateKeys, sealed.Keys, cleared); coverErr != nil {
			return coverErr
		}

		if sealErr := s.applyClientSealing(ctx, check, merged, patch, sealed); sealErr != nil {
			return sealErr
		}
	} else if encErr := s.applySealedOnlyReplacement(
		ctx, check, merged, secretFields, cleared, wasSealedOnly, oldSealed, oldPrivateKeys,
	); encErr != nil {
		return encErr
	}

	configMap := check.Config
	update.Config = &configMap
	update.ConfigPrivate = check.ConfigPrivate
	update.ConfigPrivateKeys = check.ConfigPrivateKeys

	if check.ConfigPrivate == nil {
		update.ClearConfigPrivate = true
	}

	update.ConfigSealed = check.ConfigSealed
	if check.ConfigSealed == nil {
		update.ClearConfigSealed = true
	}

	return nil
}

// placeholderSecretValue stands in for an ordinary secret field (password,
// token, apiKey, a basicAuth blob, …) that a sealed-only check's merged
// config can't carry — see validatePatchedConfig. It is a plain non-empty
// string, so it satisfies both a "must be a string" type check and a
// "must be non-empty" presence check. It is only ever fed to a throwaway
// checker.Validate call on a deep copy — never persisted.
const placeholderSecretValue = "solidping-sealed-secret-placeholder"

// placeholderPrivateKeyPEM stands in for a config key literally named
// "private_key". checksftp and checkssh's Validate (via their shared
// validatePrivateKey helper in config.go) runs pem.Decode on it and rejects
// with "invalid PEM format" when that fails — the generic string placeholder
// above would trip that and falsely reject an unrelated PATCH on a
// sealed-only check whose secret is a private key rather than a password.
// Once pem.Decode succeeds, both checkers swallow every further x509 parse
// failure ("Accept anyway — golang.org/x/crypto/ssh can parse OpenSSH format
// keys") and return nil regardless of the key's actual content, so a
// syntactically valid but content-empty PEM block is enough — it never needs
// to look like a real key, and real key parsing only happens later, at
// Execute, on the real (non-placeholder) secret.
const placeholderPrivateKeyPEM = "-----BEGIN PLACEHOLDER-----\n" +
	"c29saWRwaW5nLXNlYWxlZC1zZWNyZXQtcGxhY2Vob2xkZXI=\n" +
	"-----END PLACEHOLDER-----\n"

// validatePatchedConfig runs the checker's own Validate against a PATCH's
// merged effective config — the validation applyConfigUpdate used to skip
// entirely (this is the fix). Unknown check types pass through unchanged:
// the registry doesn't know them, so there is nothing to validate, same as
// today's behavior.
//
// The checker gets a deep copy, never merged itself: HTTP autogenerates
// name/slug from the URL and heartbeat/email autogenerate a token when
// absent, and none of that may leak into the stored row — mirrors the
// offline document validator's use of deepCopyConfig.
//
// wasSealedOnly gates placeholder injection: a sealed-only check's merged
// config is missing its own secret values (the server cannot decrypt what it
// never held — spec 2026-07-16-02), so every name in oldPrivateKeys absent
// from the copy gets a placeholder, letting an unrelated PATCH (rename,
// timeout bump) pass the checker's presence/type checks without the real
// secret. This must NOT run for a plaintext/AES-envelope row: there, a
// secret key absent from merged means the request explicitly cleared it
// (mergePatchConfig honors an explicit null/empty), and a real "is required"
// rejection is the correct outcome — injecting a placeholder there would
// silently mask it.
func (s *Service) validatePatchedConfig(
	ctx context.Context, orgUID, checkType string, merged map[string]any, wasSealedOnly bool, oldPrivateKeys *string,
) error {
	if !s.isKnownTypeFor(ctx, orgUID, checkType) {
		return nil
	}

	configCopy, copyErr := deepCopyConfig(merged)
	if copyErr != nil {
		return fmt.Errorf("deep copy config for validation: %w", copyErr)
	}

	if wasSealedOnly {
		injectSecretPlaceholders(checkType, configCopy, parseConfigPrivateKeys(oldPrivateKeys))
	}

	return s.validateSpecFor(ctx, orgUID, checkType, &checkerdef.CheckSpec{Config: configCopy})
}

// parseConfigPrivateKeys decodes the ConfigPrivateKeys JSON-array-of-strings
// column, returning nil on an absent or unparsable value (never an error —
// this only widens or narrows which keys get a validation placeholder, it is
// not itself a source of truth for what's stored).
func parseConfigPrivateKeys(configPrivateKeys *string) []string {
	if configPrivateKeys == nil || *configPrivateKeys == "" {
		return nil
	}

	var keys []string
	if err := json.Unmarshal([]byte(*configPrivateKeys), &keys); err != nil {
		return nil
	}

	return keys
}

// injectSecretPlaceholders fills in a placeholder value, in place, for every
// key that's absent from config — see validatePatchedConfig for when this is
// safe to call. checkType resolves each key's placeholder to the shape the
// checker's own config struct declares for it — see
// secretPlaceholderShapeFor.
func injectSecretPlaceholders(checkType string, config map[string]any, keys []string) {
	for _, key := range keys {
		if _, present := config[key]; present {
			continue
		}

		config[key] = secretPlaceholderShapeFor(checkType, key)
	}
}

// secretPlaceholderShapeFor resolves the placeholder value for a single
// secret config key, shaped to match what checkType's config struct declares
// for that key rather than always the plain string placeholder.
//
// `private_key` keeps its dedicated PEM-shaped value (placeholderPrivateKeyPEM)
// — that is a VALUE rule (checksftp/checkssh PEM-decode it), not a shape rule,
// and reflection cannot derive it.
//
// Otherwise, look up the checker's own config struct via
// registry.ParseConfig, find the field whose `json` tag matches key, and
// pick the placeholder from the field's reflect.Kind:
//   - Map (e.g. secretHeaders, secretMetadata, secrets — all
//     map[string]string) → an EMPTY map[string]any{}. Every map-shaped secret
//     field is optional and none requires a non-empty map, so an empty map
//     passes both decode and validation; a populated map risks tripping a
//     checker's own key-name validation (checkgrpc's metadata name rules,
//     checkhttp's empty-header-name rejection).
//   - anything else — including no matching field, or an unknown check
//     type — falls back to placeholderSecretValue, i.e. today's behavior.
//     This must never be a hard error: the injector only widens or narrows
//     what a throwaway Validate call sees, it is not a source of truth.
func secretPlaceholderShapeFor(checkType, key string) any {
	if key == "private_key" {
		return placeholderPrivateKeyPEM
	}

	cfg, ok := configregistry.ParseConfig(checkerdef.CheckType(checkType))
	if !ok {
		return placeholderSecretValue
	}

	val := reflect.ValueOf(cfg)
	for val.Kind() == reflect.Pointer {
		val = val.Elem()
	}

	if val.Kind() != reflect.Struct {
		return placeholderSecretValue
	}

	if field, found := structFieldByJSONTag(val.Type(), key); found && field.Type.Kind() == reflect.Map {
		return map[string]any{}
	}

	return placeholderSecretValue
}

// structFieldByJSONTag finds the field whose `json` name is key, looking through
// embedded structs (the health check embeds the http check's config, so its
// secretHeaders field lives one level down).
func structFieldByJSONTag(typ reflect.Type, key string) (reflect.StructField, bool) {
	for i := range typ.NumField() {
		field := typ.Field(i)

		jsonTag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if jsonTag == key {
			return field, true
		}

		if field.Anonymous && jsonTag == "" && field.Type.Kind() == reflect.Struct {
			if inner, found := structFieldByJSONTag(field.Type, key); found {
				return inner, true
			}
		}
	}

	return reflect.StructField{}, false
}

// applyRegionSealing implements phase 2 of spec 2026-07-16-02. When the check
// targets private region(s) and carries secrets, it seals them to the X25519
// keys of every ACTIVE agent of those regions and stores the blob on
// check.ConfigSealed. Returns true when the check is sealed-ONLY (private
// regions only): the caller must then skip the v1 envelope so the server holds
// no decryptable copy. Mixed private+cloud checks dual-store (sealed blob here
// + v1 envelope in the caller).
//
// Decision 4 is unconditional — a private-only check's secrets are sealed-only
// or the write does not happen. When no active agent exists to seal to, the
// write is REFUSED with ErrNoAgentsToSealTo rather than silently degraded to a
// server-decryptable envelope. There is nothing to lose by refusing: without a
// sealed blob the agent receives public config only and the check could not
// work regardless, so the fallback would buy a broken check AND a
// plaintext-recoverable secret on the server.
func (s *Service) applyRegionSealing(
	ctx context.Context, check *models.Check, private map[string]any,
) (bool, error) {
	check.ConfigSealed = nil
	privateRegions := filterPrivateRegions(check.Regions)
	sealedOnly := len(privateRegions) > 0 && len(privateRegions) == len(check.Regions)

	if len(private) == 0 || len(privateRegions) == 0 {
		return false, nil
	}

	recipients, recErr := s.activeRecipientsForRegions(ctx, check.OrganizationUID, privateRegions)
	if recErr != nil {
		return false, recErr
	}

	if len(recipients) == 0 {
		if sealedOnly {
			return false, fmt.Errorf(
				"%w: enroll an agent in %s before saving credentials for a check that runs only there",
				ErrNoAgentsToSealTo, strings.Join(privateRegions, ", "))
		}

		// Mixed private+cloud: the cloud side still works off the org-DEK
		// envelope, so the write proceeds without a sealed blob. The check is
		// flagged needs-re-seal until an agent enrolls and the credentials are
		// re-saved (or auto re-sealed — the server can decrypt this one).
		slog.WarnContext(ctx,
			"mixed-region check has no active agents to seal to; agents cannot run it until re-sealed",
			"checkUid", check.UID, "regions", privateRegions)

		return false, nil
	}

	sealed, sealErr := credentials.SealForRecipients(recipients, private)
	if sealErr != nil {
		return false, fmt.Errorf("seal check config: %w", sealErr)
	}

	check.ConfigSealed = &sealed

	return sealedOnly, nil
}

// setConfigPrivateKeys records the secret key names (dashboard placeholders).
// A nil map clears the column.
func setConfigPrivateKeys(check *models.Check, private map[string]any) error {
	if len(private) == 0 {
		check.ConfigPrivateKeys = nil

		return nil
	}

	keysJSON, err := json.Marshal(sortedKeys(private))
	if err != nil {
		return fmt.Errorf("marshal config private keys: %w", err)
	}

	keysStr := string(keysJSON)
	check.ConfigPrivateKeys = &keysStr

	return nil
}

// filterPrivateRegions returns the org-private (`@…`) regions of a region set.
func filterPrivateRegions(regionSlugs []string) []string {
	out := make([]string, 0, len(regionSlugs))
	for _, region := range regionSlugs {
		if regions.IsPrivateRegion(region) {
			out = append(out, region)
		}
	}

	return out
}

// computeNeedsReseal reports whether a private-region check's sealed blob is
// out of step with the active agent set (nil when the check targets no private
// region, or on lookup failure — the flag is advisory, never a hard error).
func (s *Service) computeNeedsReseal(ctx context.Context, check *models.Check) *bool {
	privateRegions := filterPrivateRegions(check.Regions)
	if len(privateRegions) == 0 {
		return nil
	}

	hasSecrets := check.ConfigPrivateKeys != nil && *check.ConfigPrivateKeys != "" && *check.ConfigPrivateKeys != "[]"

	if check.ConfigSealed == nil || *check.ConfigSealed == "" {
		if hasSecrets {
			// Secrets exist but were never sealed (e.g. written before any
			// agent enrolled) — agents cannot decrypt them.
			need := true

			return &need
		}

		return nil
	}

	recipients, err := s.activeRecipientsForRegions(ctx, check.OrganizationUID, privateRegions)
	if err != nil {
		return nil
	}

	fingerprints := make([]string, 0, len(recipients))
	for _, recipient := range recipients {
		fingerprints = append(fingerprints, credentials.RecipientFingerprint(recipient))
	}

	need, err := credentials.NeedsReseal(*check.ConfigSealed, fingerprints)
	if err != nil {
		return nil
	}

	return &need
}

// activeRecipientsForRegions collects the X25519 recipients (age public keys)
// a credential blob for the given private regions is sealed to at write time:
// the shared region key of a `shared` region, every active agent's key of a
// `perAgent` one (spec 2026-11-08-01 §2).
func (s *Service) activeRecipientsForRegions(
	ctx context.Context, orgUID string, privateRegions []string,
) ([]string, error) {
	recipients, err := sealing.RecipientsForRegions(ctx, s.db, orgUID, privateRegions)
	if err != nil {
		return nil, err
	}

	return sealing.RecipientKeys(recipients), nil
}

// loadDecryptedConfig returns the merged plaintext effective config of a
// check. Used by the PATCH path so the secret-preservation rule has the
// existing values to merge into. Returns the public config unchanged when
// the row has no private payload (legacy or unencrypted checks).
func (s *Service) loadDecryptedConfig(ctx context.Context, check *models.Check) (map[string]any, error) {
	if check.ConfigPrivate == nil || *check.ConfigPrivate == "" {
		// Defensive copy so callers can mutate freely.
		out := make(map[string]any, len(check.Config))
		for k, v := range check.Config {
			out[k] = v
		}
		return out, nil
	}

	// A plaintext envelope opens without a master key; only AES-GCM / sealed
	// envelopes require one. Gate the disabled error on that so a no-key
	// self-hosted PATCH can still read (and thus preserve) its own secrets.
	if credentials.RequiresKey(*check.ConfigPrivate) && !s.creds.Enabled() {
		return nil, fmt.Errorf("decrypt check %s: %w", check.UID, credentials.ErrDisabled)
	}

	private, err := s.creds.DecryptForOrg(ctx, check.OrganizationUID, *check.ConfigPrivate)
	if err != nil {
		return nil, fmt.Errorf("decrypt check %s: %w", check.UID, err)
	}

	out := make(map[string]any, len(check.Config)+len(private))
	for k, v := range check.Config {
		out[k] = v
	}
	for k, v := range private {
		out[k] = v
	}
	return out, nil
}

// mergePatchConfig applies the PATCH-merge rule: existing secret values
// are preserved unless the request explicitly sends them. Sending a key
// with null, an empty string or an empty collection clears it.
func mergePatchConfig(existing, patch map[string]any, secretFields []string) map[string]any {
	merged := make(map[string]any, max(len(existing), len(patch)))

	// Keep all of existing as the base.
	for k, v := range existing {
		merged[k] = v
	}

	// Layer the patch — but for *non-secret* keys the patch wins fully
	// (replace semantics). For secret keys, an absent key preserves
	// existing; an explicit null/empty clears.
	secretSet := map[string]struct{}{}
	for _, k := range secretFields {
		secretSet[k] = struct{}{}
	}

	for key, val := range patch {
		if _, isSecret := secretSet[key]; isSecret {
			// An empty map ({}) is how the dashboard clears a map-valued
			// secret (secretHeaders, secretMetadata, secrets); treat it like
			// null/"" so the key is gone instead of lingering as a private
			// placeholder with nothing behind it.
			if !hasSecretValue(val) {
				delete(merged, key)
				continue
			}
		}
		merged[key] = val
	}

	// Non-secret keys absent from patch should also be removed (PATCH
	// semantics on the public side: replace wholesale). But the existing
	// PATCH contract for checks already replaces the whole config map, so
	// we honor that — public keys absent from patch are dropped.
	for k := range merged {
		if _, isSecret := secretSet[k]; isSecret {
			continue
		}
		if _, present := patch[k]; !present {
			delete(merged, k)
		}
	}

	return merged
}

// sortedKeys returns the keys of m in lexicographic order. Stable output
// matters for ConfigPrivateKeys so the dashboard placeholder list doesn't
// flicker between renders.
func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// applyConfigPatch implements the PATCH-merge rule from the spec: secret
// keys absent from the incoming config are preserved from the existing
// config_private; explicitly-supplied keys (including null/empty)
// overwrite/clear. Non-secret keys follow the existing replace-wholesale
// PATCH semantics.
func (s *Service) applyConfigPatch(
	ctx context.Context, check *models.Check, patch map[string]any,
) (map[string]any, error) {
	existing, err := s.loadDecryptedConfig(ctx, check)
	if err != nil {
		return nil, err
	}

	cfg, ok := s.parseConfigFor(ctx, check.OrganizationUID, check.Type)
	if !ok {
		// Unknown checker — fall back to plain replace.
		return patch, nil
	}

	return mergePatchConfig(existing, patch, credentials.SecretFieldsFor(cfg)), nil
}

// dnsBaselineReset reports whether a config update cleared a dns check's
// change-detection baseline while detection stays on: the "Accept current
// records" action (spec 2026-10-03-04), which must be followed by a run so
// every region captures the new answer right away.
func dnsBaselineReset(checkType string, before, after map[string]any) bool {
	if checkType != string(checkerdef.CheckTypeDNS) {
		return false
	}

	if on, _ := after["detect_changes"].(bool); !on {
		return false
	}

	return hasBaseline(before) && !hasBaseline(after)
}

func hasBaseline(config map[string]any) bool {
	baseline, _ := config["baseline"].(map[string]any)

	return len(baseline) > 0
}

// makeCheckJobsDue makes every job of a check due now, without touching its
// phase for the runs after this one. A job a worker holds keeps the request
// for its release (db.RequestCheckRunOn, spec 2026-10-12-05): a due time
// written under the lease would be overwritten.
func (s *Service) makeCheckJobsDue(ctx context.Context, checkUID string) error {
	jobs, err := s.db.ListCheckJobsByCheckUID(ctx, checkUID)
	if err != nil {
		return fmt.Errorf("make check jobs due: %w", err)
	}

	now := time.Now()

	for _, job := range jobs {
		if err := db.RequestCheckRunOn(ctx, s.db.DB(), job.UID, now); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("make check jobs due: %w", err)
		}
	}

	return nil
}

// preserveAbsentRedactedFields carries a check's existing export-redacted
// config values across a config PATCH that does not mention them.
//
// It is the generalization of what used to be preserveHeartbeatToken (spec
// 2026-09-11-02), with heartbeat's `token` as its first user and identical
// behavior for that field. The rule it encodes:
//
// The public side of a config PATCH is REPLACE, not merge (see
// mergePatchConfig), and an export-redacted field is deliberately NOT a
// declared secret — it lives in the public column because a feature queries or
// renders it (the heartbeat ping URL, the email inbound address). Those two
// facts together mean a PATCH of any other key,
// `{"config":{"require_hmac":true}}` for instance, silently destroys it: every
// existing sender starts failing, and nothing in the response says why. The
// checker's Validate would mint a replacement, but it runs on a deep COPY, so
// the new value is discarded too.
//
// The same rule is what makes a config-as-code round trip safe now that the
// exporter omits these fields: a document that does not carry the value is
// never a request to destroy it. Rotation is an explicit, separate operation
// (RotateHeartbeatToken), which is the ONE supported way to change one.
func (s *Service) preserveAbsentRedactedFields(ctx context.Context, check *models.Check, merged map[string]any) {
	cfg, ok := s.parseConfigFor(ctx, check.OrganizationUID, check.Type)
	if !ok {
		return
	}

	for _, field := range credentials.ExportRedactedFieldsFor(cfg) {
		if value, present := merged[field].(string); present && value != "" {
			continue
		}

		if stored, present := check.Config[field].(string); present && stored != "" {
			merged[field] = stored
		}
	}

	// Server-managed fields (spec 2026-11-14-01) are stricter still: the stored
	// value wins even over one the request carries, so a caller can never point
	// a check at a value they chose, such as another org's email token.
	applyStoredServerManagedFields(serverManagedFields(cfg), check.Config, merged)

	// Server-maintained fields follow the same "omitted is kept" rule: the dns
	// change-detection baseline (spec 2026-10-03-04) is captured by the
	// server, so a manifest exported before the capture must not reset it on
	// every apply. An explicit value (including `{}`) is honored.
	if preserver, ok := cfg.(checkerdef.AbsentFieldPreserver); ok {
		preserver.PreserveAbsentFields(check.Config, merged)
	}
}

// serverManagedFields returns the config keys of cfg that only the server
// writes (checkerdef.ServerManagedFielder), nil for a config with none.
func serverManagedFields(cfg checkerdef.Config) []string {
	if managed, ok := cfg.(checkerdef.ServerManagedFielder); ok {
		return managed.ServerManagedFields()
	}

	return nil
}

// serverManagedFieldsFor is serverManagedFields for a check type of the org.
func (s *Service) serverManagedFieldsFor(ctx context.Context, orgUID, checkType string) []string {
	cfg, ok := s.parseConfigFor(ctx, orgUID, checkType)
	if !ok {
		return nil
	}

	return serverManagedFields(cfg)
}

// withoutServerManagedFields returns config without the server-managed keys, so
// the checker's Validate mints them (spec 2026-11-14-01). The caller's map is
// never written: a copy is returned when there is anything to drop, and config
// itself otherwise.
func withoutServerManagedFields(config map[string]any, fields []string) map[string]any {
	present := false

	for _, field := range fields {
		if _, ok := config[field]; ok {
			present = true

			break
		}
	}

	if !present {
		return config
	}

	out := maps.Clone(config)
	for _, field := range fields {
		delete(out, field)
	}

	return out
}

// applyStoredServerManagedFields makes merged carry the stored value of every
// server-managed field, whatever the update asked for: the stored value when
// there is one, no value at all otherwise.
func applyStoredServerManagedFields(fields []string, stored, merged map[string]any) {
	for _, field := range fields {
		if value, ok := stored[field]; ok && value != nil && value != "" {
			merged[field] = value

			continue
		}

		delete(merged, field)
	}
}

// deriveRedactedFields computes the export-redacted config values a document
// omitted and that are DERIVABLE from what it did carry, so a re-import of a
// stripped export reconstructs them instead of failing validation.
//
// Today there is exactly one: a send-mode SMTP check's `delivery_to`. It is the
// tokenized address of the email check named by `delivery_check_uid` — which
// stays exported precisely because it is the non-secret half of that pair — so
// an absent `delivery_to` with a resolvable `delivery_check_uid` is
// reconstructed from the referenced check's token and the instance's inbox
// domain.
//
// It returns only the keys to inject, and it is BEST EFFORT: a uid that names
// nothing (a document imported into a different instance, say) yields nothing
// here and is then reported by validateSMTPDeliveryConfig, which owns that
// error message. Silently deriving a wrong address would be far worse than
// letting the normal validator speak.
func (s *Service) deriveRedactedFields(
	ctx context.Context, orgUID, checkType string, config map[string]any,
) map[string]any {
	if checkerdef.CheckType(checkType) != checkerdef.CheckTypeSMTP {
		return nil
	}

	if sendEmail, _ := config["send_email"].(bool); !sendEmail {
		return nil
	}

	if deliveryTo, _ := config[smtpDeliveryToField].(string); deliveryTo != "" {
		return nil
	}

	deliveryCheckUID, _ := config[smtpDeliveryCheckUIDField].(string)
	if deliveryCheckUID == "" {
		return nil
	}

	address := s.emailCheckAddress(ctx, orgUID, deliveryCheckUID)
	if address == "" {
		return nil
	}

	return map[string]any{smtpDeliveryToField: address}
}

// emailCheckAddress renders the inbound address of an email check in this org,
// or "" when it cannot be resolved (not found, wrong type, no token, or no
// email inbox configured on the instance).
func (s *Service) emailCheckAddress(ctx context.Context, orgUID, checkUID string) string {
	target, err := s.db.GetCheck(ctx, orgUID, checkUID)
	if err != nil || target == nil || target.Type != string(checkerdef.CheckTypeEmail) {
		return ""
	}

	token, _ := target.Config["token"].(string)
	if token == "" {
		return ""
	}

	param, err := s.db.GetSystemParameter(ctx, jmap.SystemParameterKey)
	if err != nil || param == nil {
		return ""
	}

	inboxCfg, err := jmap.JSONMapToConfig(param.Value)
	if err != nil || inboxCfg.AddressDomain == "" {
		return ""
	}

	return token + "@" + inboxCfg.AddressDomain
}

// withInjectedConfig returns config plus the given keys, without mutating the
// caller's map — the request's own config map is shared with the caller and
// several validators run against it, so the derived values must not appear
// there by side effect.
func withInjectedConfig(config, injected map[string]any) map[string]any {
	if len(injected) == 0 {
		return config
	}

	out := make(map[string]any, max(len(config), len(injected)))
	for k, v := range config {
		out[k] = v
	}

	for k, v := range injected {
		out[k] = v
	}

	return out
}

// checkDisplayName is the check's name for the audit trail, falling back to
// its slug when the optional name is unset.
func checkDisplayName(check *models.Check) string {
	if check.Name != nil && *check.Name != "" {
		return *check.Name
	}

	if check.Slug != nil {
		return *check.Slug
	}

	return ""
}

// Traceroute policy wire values (spec 2026-08-21-10). The column is a nullable
// boolean; these are its three states named so a PATCH can reach all of them.
const (
	// TraceroutePolicyInherit defers to the org default.
	TraceroutePolicyInherit = "inherit"
	// TraceroutePolicyOn always traces this check's network failures.
	TraceroutePolicyOn = "on"
	// TraceroutePolicyOff never traces this check, whatever the org says.
	TraceroutePolicyOff = "off"
)

// errInvalidTraceroutePolicy rejects anything outside the three-value set. It
// is listed in isCheckFieldValidationError so a bad value is a 400, not a 500.
var errInvalidTraceroutePolicy = errors.New(
	"tracerouteOnFailure must be one of: " +
		TraceroutePolicyInherit + ", " + TraceroutePolicyOn + ", " + TraceroutePolicyOff,
)

// parseTraceroutePolicy maps a wire value to the column. The nil return is the
// INHERIT state, not a failure — ok is what reports validity.
func parseTraceroutePolicy(value string) (*bool, bool) {
	switch value {
	case TraceroutePolicyInherit, "":
		return nil, true
	case TraceroutePolicyOn:
		enabled := true

		return &enabled, true
	case TraceroutePolicyOff:
		disabled := false

		return &disabled, true
	default:
		return nil, false
	}
}

// renderTraceroutePolicy maps the column back to its wire value.
func renderTraceroutePolicy(value *bool) string {
	switch {
	case value == nil:
		return TraceroutePolicyInherit
	case *value:
		return TraceroutePolicyOn
	default:
		return TraceroutePolicyOff
	}
}
