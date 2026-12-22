package checkerdef

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"regexp"
	"time"
)

// Discoverer is implemented by a checker whose target holds things worth
// checking (spec 2026-12-19-02). Discover runs where the check runs, in a
// worker task of the check, never inside Execute.
type Discoverer interface {
	// Discover returns one page of what the target holds. An empty cursor
	// asks for the first page. Pages are in a stable order.
	Discover(ctx context.Context, config Config, cursor string) (*Findings, error)
}

// Findings is one page of a listing.
type Findings struct {
	Items   []Finding `json:"items"`
	Next    string    `json:"next,omitempty"`    // cursor of the next page; empty on the last one
	Partial bool      `json:"partial,omitempty"` // the target did not give everything
	// IncludesStopped tells that the listing holds the things that exist
	// without running (a stopped container), so a thing it misses was removed
	// (spec 2026-12-22-01). A worker older than that never sets it.
	IncludesStopped bool `json:"includesStopped,omitempty"`
}

// Finding is one thing the target holds, as raw facts.
type Finding struct {
	Key   string         `json:"key"`   // stable identity of the thing at this source
	Label string         `json:"label"` // name shown to a person
	Facts map[string]any `json:"facts"` // what the server half needs to suggest checks
}

// Limits of a page of findings: a page stays under the 1 MiB of a task request.
const (
	// MaxFindingsPerPage is the most findings one page may carry.
	MaxFindingsPerPage = 200
	// MaxFindingKeyBytes caps the key of a finding.
	MaxFindingKeyBytes = 200
	// MaxFindingLabelBytes caps the label of a finding.
	MaxFindingLabelBytes = 200
	// MaxFindingFactsBytes caps the marshaled facts of a finding.
	MaxFindingFactsBytes = 4 * 1024
)

// Errors of a page of findings.
var (
	ErrTooManyFindings  = errors.New("too many findings in a page")
	ErrFindingKey       = errors.New("finding key is empty or too long")
	ErrFindingLabel     = errors.New("finding label is too long")
	ErrFindingFacts     = errors.New("finding facts are too large or not JSON")
	ErrDuplicateFinding = errors.New("duplicate finding key in a page")
)

// ValidateFindings checks a page against the limits: at most
// MaxFindingsPerPage findings, key and label lengths, facts size, and no
// duplicate key. A page that fails is refused whole.
func ValidateFindings(items []Finding) error {
	if len(items) > MaxFindingsPerPage {
		return fmt.Errorf("%w: %d > %d", ErrTooManyFindings, len(items), MaxFindingsPerPage)
	}

	seen := make(map[string]struct{}, len(items))

	for i := range items {
		item := &items[i]

		if item.Key == "" || len(item.Key) > MaxFindingKeyBytes {
			return fmt.Errorf("%w: item %d", ErrFindingKey, i)
		}

		if len(item.Label) > MaxFindingLabelBytes {
			return fmt.Errorf("%w: item %d", ErrFindingLabel, i)
		}

		raw, err := json.Marshal(item.Facts)
		if err != nil || len(raw) > MaxFindingFactsBytes {
			return fmt.Errorf("%w: item %d", ErrFindingFacts, i)
		}

		if _, dup := seen[item.Key]; dup {
			return fmt.Errorf("%w: %q", ErrDuplicateFinding, item.Key)
		}

		seen[item.Key] = struct{}{}
	}

	return nil
}

// DiscoveryConfigKey is the generic check-config key holding the discovery
// settings of a check. Like `tunnelCheckUid`, it is read off the raw config
// map and every typed checker config ignores it.
const DiscoveryConfigKey = "discovery"

// Bounds of the discovery settings.
const (
	DefaultDiscoveryPeriod = 15 * time.Minute
	MinDiscoveryPeriod     = 5 * time.Minute
	MaxDiscoveryPeriod     = 24 * time.Hour
	MinGoneAfter           = 1
	MaxGoneAfter           = 30
	// fallbackGoneAfter is the default of a type that does not set one.
	fallbackGoneAfter = 2
)

// Values of `discovery.schedule` (spec 2026-12-19-05).
const (
	// DiscoverySchedulePeriodic lists once per period, after an up result.
	DiscoverySchedulePeriodic = "periodic"
	// DiscoveryScheduleManual lists only on "Discover now". Such a listing
	// counts no miss, so nothing it found is ever flagged gone.
	DiscoveryScheduleManual = "manual"
)

// Values of `discovery.autoCreate` (spec 2026-12-22-01).
const (
	// AutoCreateOff only suggests: a person promotes.
	AutoCreateOff = "off"
	// AutoCreateLabeled creates the checks of the things that ask for it.
	AutoCreateLabeled = "labeled"
	// AutoCreateAll creates the checks of everything listed, unless it opts out.
	AutoCreateAll = "all"
)

// maxDiscoveryAddress is the longest `discovery.address`: a DNS name.
const maxDiscoveryAddress = 253

// discoveryHostRe is a host name: dot-separated labels, no scheme, no port.
var discoveryHostRe = regexp.MustCompile(
	`^[a-zA-Z0-9_]([a-zA-Z0-9_-]*[a-zA-Z0-9_])?(\.[a-zA-Z0-9_]([a-zA-Z0-9_-]*[a-zA-Z0-9_])?)*\.?$`)

// DiscoverySettings are the normalized discovery settings of a check.
type DiscoverySettings struct {
	// Present is true when the config carries the key at all.
	Present bool
	// Enabled is true when the check lists what its target holds. It
	// defaults to true when the key is present without it.
	Enabled bool
	// Period is how often a listing is due.
	Period time.Duration
	// GoneAfter is the number of complete listings in a row a thing may be
	// missing from before it counts as gone. 0: the type's default.
	GoneAfter int
	// Schedule is DiscoverySchedulePeriodic or DiscoveryScheduleManual.
	Schedule string
	// AutoCreate is AutoCreateOff, AutoCreateLabeled or AutoCreateAll.
	AutoCreate string
	// Address is the host name or IP the published ports are reached on from
	// where the check runs. Empty: not known.
	Address string
}

// AutoCreates reports whether the check creates checks from its listings.
func (d DiscoverySettings) AutoCreates() bool {
	return d.Enabled && (d.AutoCreate == AutoCreateLabeled || d.AutoCreate == AutoCreateAll)
}

// Manual reports whether the check lists only on "Discover now".
func (d DiscoverySettings) Manual() bool {
	return d.Schedule == DiscoveryScheduleManual
}

// ErrInvalidDiscovery is the error of a malformed discovery key.
var ErrInvalidDiscovery = errors.New("invalid discovery settings")

// DiscoverySettingsFrom reads and normalizes the discovery settings of a raw
// check config. A config without the key gives settings that are not Present
// and not Enabled.
func DiscoverySettingsFrom(config map[string]any) (DiscoverySettings, error) {
	raw, ok := config[DiscoveryConfigKey]
	if !ok || raw == nil {
		return DiscoverySettings{}, nil
	}

	obj, ok := raw.(map[string]any)
	if !ok {
		return DiscoverySettings{}, fmt.Errorf("%w: must be an object", ErrInvalidDiscovery)
	}

	settings := DiscoverySettings{
		Present: true, Enabled: true, Period: DefaultDiscoveryPeriod, Schedule: DiscoverySchedulePeriodic,
		AutoCreate: AutoCreateOff,
	}

	for key, value := range obj {
		var err error

		switch key {
		case "enabled":
			settings.Enabled, err = discoveryBool(value)
		case "period":
			settings.Period, err = discoveryPeriod(value)
		case "goneAfter":
			settings.GoneAfter, err = discoveryGoneAfter(value)
		case "schedule":
			settings.Schedule, err = discoverySchedule(value)
		case "autoCreate":
			settings.AutoCreate, err = discoveryAutoCreate(value)
		case "address":
			settings.Address, err = discoveryAddress(value)
		default:
			err = fmt.Errorf("%w: unknown field %q", ErrInvalidDiscovery, key)
		}

		if err != nil {
			return DiscoverySettings{}, err
		}
	}

	if err := settings.checkManual(obj); err != nil {
		return DiscoverySettings{}, err
	}

	return settings, nil
}

// checkManual refuses what has no effect on a check that lists only when asked.
func (d *DiscoverySettings) checkManual(obj map[string]any) error {
	if !d.Manual() {
		return nil
	}

	// A manual listing counts no miss: a period or a goneAfter would
	// have no effect, and a stored value without effect misleads (A2).
	for _, key := range []string{"period", "goneAfter"} {
		if _, set := obj[key]; set {
			return fmt.Errorf(
				"%w: %s cannot be set with schedule %q: a manual check lists only when asked and never flags "+
					"anything gone", ErrInvalidDiscovery, key, DiscoveryScheduleManual)
		}
	}

	if d.AutoCreate != AutoCreateOff {
		return fmt.Errorf(
			"%w: autoCreate %q cannot be set with schedule %q: a manual listing never sees that a thing was "+
				"removed, so its checks would never be paused",
			ErrInvalidDiscovery, d.AutoCreate, DiscoveryScheduleManual)
	}

	return nil
}

func discoverySchedule(value any) (string, error) {
	text, ok := value.(string)
	if !ok || (text != DiscoverySchedulePeriodic && text != DiscoveryScheduleManual) {
		return "", fmt.Errorf("%w: schedule must be %q or %q", ErrInvalidDiscovery,
			DiscoverySchedulePeriodic, DiscoveryScheduleManual)
	}

	return text, nil
}

func discoveryAutoCreate(value any) (string, error) {
	text, ok := value.(string)
	if !ok || (text != AutoCreateOff && text != AutoCreateLabeled && text != AutoCreateAll) {
		return "", fmt.Errorf("%w: autoCreate must be %q, %q or %q", ErrInvalidDiscovery,
			AutoCreateOff, AutoCreateLabeled, AutoCreateAll)
	}

	return text, nil
}

func discoveryAddress(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%w: address must be a string", ErrInvalidDiscovery)
	}

	if text == "" || net.ParseIP(text) != nil {
		return text, nil
	}

	if len(text) > maxDiscoveryAddress || !discoveryHostRe.MatchString(text) {
		return "", fmt.Errorf("%w: address must be a host name or an IP, without scheme or port", ErrInvalidDiscovery)
	}

	return text, nil
}

func discoveryBool(value any) (bool, error) {
	b, ok := value.(bool)
	if !ok {
		return false, fmt.Errorf("%w: enabled must be a boolean", ErrInvalidDiscovery)
	}

	return b, nil
}

func discoveryPeriod(value any) (time.Duration, error) {
	text, ok := value.(string)
	if !ok {
		return 0, fmt.Errorf("%w: period must be a duration string", ErrInvalidDiscovery)
	}

	period, err := time.ParseDuration(text)
	if err != nil {
		return 0, fmt.Errorf("%w: period: %w", ErrInvalidDiscovery, err)
	}

	if period < MinDiscoveryPeriod || period > MaxDiscoveryPeriod {
		return 0, fmt.Errorf("%w: period must be between %s and %s", ErrInvalidDiscovery,
			MinDiscoveryPeriod, MaxDiscoveryPeriod)
	}

	return period, nil
}

func discoveryGoneAfter(value any) (int, error) {
	var count int

	switch number := value.(type) {
	case float64:
		if number != float64(int(number)) {
			return 0, fmt.Errorf("%w: goneAfter must be an integer", ErrInvalidDiscovery)
		}

		count = int(number)
	case int:
		count = number
	case int64:
		count = int(number)
	default:
		return 0, fmt.Errorf("%w: goneAfter must be an integer", ErrInvalidDiscovery)
	}

	if count < MinGoneAfter || count > MaxGoneAfter {
		return 0, fmt.Errorf("%w: goneAfter must be between %d and %d", ErrInvalidDiscovery, MinGoneAfter, MaxGoneAfter)
	}

	return count, nil
}

// EffectiveGoneAfter is GoneAfter, or the default of the check type when the
// settings do not set it.
func (d DiscoverySettings) EffectiveGoneAfter(checkType CheckType) int {
	if d.GoneAfter > 0 {
		return d.GoneAfter
	}

	if meta := GetCheckTypeMeta(checkType); meta != nil && meta.DefaultGoneAfter > 0 {
		return meta.DefaultGoneAfter
	}

	return fallbackGoneAfter
}

// Equal compares two normalized settings.
func (d DiscoverySettings) Equal(other DiscoverySettings) bool {
	return reflect.DeepEqual(d, other)
}

// ValidateDiscoveryConfig enforces the rules of the discovery key on a check
// config: the type lists (SupportsDiscovery), the values are in range, and the
// key is not combined with `tunnelCheckUid` (the task input carries no tunnel
// route). Errors are config errors on the field `discovery`.
func ValidateDiscoveryConfig(checkType string, config map[string]any) error {
	settings, err := DiscoverySettingsFrom(config)
	if err != nil {
		return NewConfigError(DiscoveryConfigKey, err.Error())
	}

	if !settings.Present {
		return nil
	}

	meta := GetCheckTypeMeta(CheckType(checkType))
	if meta == nil || !meta.SupportsDiscovery {
		return NewConfigErrorf(DiscoveryConfigKey, "check type %q cannot list what its target holds", checkType)
	}

	if _, tunneled := TunnelCheckUIDFrom(config); tunneled {
		return NewConfigError(DiscoveryConfigKey, "discovery is not available on a check that runs through a tunnel")
	}

	if (settings.AutoCreate != AutoCreateOff || settings.Address != "") && !meta.SupportsAutoCreate {
		return NewConfigErrorf(DiscoveryConfigKey,
			"check type %q cannot create checks from its listings: autoCreate and address are not available", checkType)
	}

	return nil
}

// ValidateDiscoveryRegions refuses automatic creation on a check that runs in
// several regions: each thing would get its checks once per region (spec
// 2026-12-22-01). The error is on the field `discovery`.
func ValidateDiscoveryRegions(config map[string]any, regions []string) error {
	settings, err := DiscoverySettingsFrom(config)
	if err != nil || settings.AutoCreate == "" || settings.AutoCreate == AutoCreateOff || len(regions) < 2 {
		// A malformed key is reported by ValidateDiscoveryConfig.
		return nil //nolint:nilerr // not this rule's error
	}

	return NewConfigErrorf(DiscoveryConfigKey,
		"autoCreate needs a check that runs in one region, this one runs in %d: each thing would get its checks "+
			"once per region", len(regions))
}

// ListingError is a listing that cannot run where it was sent, with the code
// the listing state shows (spec 2026-12-19-05): an agent not allowed to scan,
// a Freebox not paired. The worker side fails the listing with Code.
type ListingError struct {
	Code string
	Err  error
}

// Error implements error.
func (e *ListingError) Error() string {
	return e.Code + ": " + e.Err.Error()
}

// Unwrap returns the cause.
func (e *ListingError) Unwrap() error {
	return e.Err
}

// NewListingError builds a coded listing error.
func NewListingError(code string, err error) error {
	return &ListingError{Code: code, Err: err}
}

// ListingErrorCode returns the code of a coded listing error, "" otherwise.
func ListingErrorCode(err error) string {
	var coded *ListingError
	if errors.As(err, &coded) {
		return coded.Code
	}

	return ""
}

// Codes of a ListingError, as the listing state stores them (the same values
// as the models.ListingError* constants, pinned by a test).
const (
	ListingCodeDiscoveryDisabled = "discovery_disabled"
	ListingCodeNotAllowed        = "discovery_not_allowed"
	ListingCodeEgressRefused     = "egress_refused"
	ListingCodeFreeboxNotGranted = "FREEBOX_NOT_GRANTED"
)
