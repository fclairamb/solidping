package checks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
	"github.com/fclairamb/solidping/server/internal/config"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/regionquorum"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// ErrDockerNotAvailableInSaaS is returned when a docker check is created,
// updated or imported in SaaS mode without being pinned exclusively to
// private (agent-hosted) regions.
var ErrDockerNotAvailableInSaaS = errors.New("docker checks are not available on this deployment")

// ErrSystemdNotAvailableInSaaS is the systemd twin of
// ErrDockerNotAvailableInSaaS (issue #1000): a unit is read on the host that
// runs the check.
var ErrSystemdNotAvailableInSaaS = errors.New("systemd checks are not available on this deployment")

// ErrHostLocalNotAvailableInSaaS is the generic sibling of
// ErrDockerNotAvailableInSaaS for every other host-local check (a Unix socket
// target, spec 2026-11-24-01): on SaaS it must be pinned to private regions.
var ErrHostLocalNotAvailableInSaaS = errors.New(
	"checks on a local Unix socket are not available on this deployment's shared regions: " +
		"pin the check to one of your private locations to run it on your own agent")

// ErrInClusterNotAvailableInSaaS is its Kubernetes twin: an in-cluster check
// uses the service account of the pod that runs it.
var ErrInClusterNotAvailableInSaaS = errors.New(
	"in-cluster checks are not available on this deployment's shared regions: " +
		"pin the check to a private location whose agent runs in the cluster")

// ErrPluginTypeDisabled is returned when a check of a plugin type this
// deployment disables (spec 2026-10-17-05 §19) is created or updated on a
// cloud region.
var ErrPluginTypeDisabled = errors.New(
	"this plugin check type is disabled on this deployment's cloud regions: " +
		"pin the check to one of your private locations to run it on your own agent")

// Multi-step placement errors (spec 2026-10-03-03).
var (
	// ErrMultiStepSingleRegion refuses a crawl pinned to several regions.
	ErrMultiStepSingleRegion = errors.New("a website crawl runs from a single region")
)

// Machine codes carried by validate findings (spec 2026-08-26-05). They are
// the stable half of a finding: messages are prose and get reworded, codes are
// what a client may branch on.
const (
	// CodeUnsupportedType is reported when the check type has no checker.
	CodeUnsupportedType = "UNSUPPORTED_TYPE"
	// CodeInvalidConfig covers every config-level rejection: the checker's own
	// Validate, the uniform timeout cap, the address-family rule, the tunnel
	// reference rules and the SMTP send-mode rules.
	CodeInvalidConfig = "INVALID_CONFIG"
	// CodeInvalidPeriod is an unparseable period, or one outside the type's
	// min/max bounds.
	CodeInvalidPeriod = "INVALID_PERIOD"
	// CodeInvalidSlug is a slug that does not match the slug format.
	CodeInvalidSlug = "INVALID_SLUG"
	// CodeSlugTaken is a slug already used by another live check of the org.
	// Advisory by nature — the value can be taken between this answer and the
	// save, which is why creation keeps its own 409.
	CodeSlugTaken = "SLUG_TAKEN"
	// CodeInvalidDependsOn covers the dependsOn edge rules.
	CodeInvalidDependsOn = "INVALID_DEPENDS_ON"
	// CodeOrgRateOverLimit is the org-rate projection warning. It is also the
	// frontend's pointer to the check scheduling page: a client that sees this
	// code renders the "review scheduling" link, without parsing the message.
	CodeOrgRateOverLimit = "ORG_RATE_OVER_LIMIT"
	// CodeListenPeriodTight is the warning of a listening check whose period
	// is under three periods of its broker check (spec 2026-12-13-07).
	CodeListenPeriodTight = "LISTEN_PERIOD_TIGHT"
	// CodeInternalNotWritable is the machine code for the internal-field
	// refusal (spec 2026-08-27-01 / 2026-08-28-14).
	CodeInternalNotWritable = "INTERNAL_NOT_WRITABLE"
	// CodeInvalidRegionSpread covers a malformed or out-of-bound regionSpread.
	CodeInvalidRegionSpread = "INVALID_REGION_SPREAD"
	// CodeInvalidTracerouteOnFailure is an unrecognized tracerouteOnFailure value.
	CodeInvalidTracerouteOnFailure = "INVALID_TRACEROUTE_POLICY"
	// CodeInvalidFlappingField covers the three flapping knobs' floors.
	CodeInvalidFlappingField = "INVALID_FLAPPING_FIELD"
	// CodeInvalidIncidentPeriod covers confirmationPeriodSeconds /
	// recoveryPeriodSeconds falling outside [0, MaxIncidentPeriodSeconds].
	CodeInvalidIncidentPeriod = "INVALID_INCIDENT_PERIOD"
)

// fieldPeriod is the JSON/validation field name for the check period.
const fieldPeriod = "period"

// fieldName is the JSON/validation field name for the check name.
const fieldName = "name"

// msgNameRequired is the client-facing wording for a blank name. Capitalized
// because it is rendered verbatim as a field message in the dashboard, next to
// the other field messages in handler.go.
const msgNameRequired = "Name is required and cannot be blank"

// errCheckNameRequired is returned by create and update when the resulting
// check name would be empty or whitespace-only (spec 2026-09-11-02).
//
// Why the API ever accepted one: the validation treated an empty string as
// "present". The consequences only showed up two systems later — the exporter
// omits an empty string, and both ValidateDocument and the import path require
// `name`, so the instance produced a config-as-code document it would itself
// refuse to consume. One org's export failed its validator with `missing
// required key 'name'` and the offending check had to be excluded from the
// tracked file.
var errCheckNameRequired = errors.New("name is required and cannot be blank")

// validateCheckName enforces "required, min length 1 AFTER trimming".
//
// Trimming is the point: `" "` is exactly as unusable as `""` — it renders as
// a blank row in the dashboard and exports as a name nobody can search for —
// and accepting it would leave the same hole one space wide. The stored value
// is NOT trimmed here: this validates, it does not rewrite what the caller
// asked for.
func validateCheckName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errCheckNameRequired
	}

	return nil
}

// Field names for the request-level guards shared by CreateCheck and
// ValidateCheck (spec 2026-08-28-14) — mirror the JSON tags of both request
// structs exactly, since these are the same field on either shape.
const (
	fieldRegionSpread              = "regionSpread"
	fieldConfirmationPeriodSeconds = "confirmationPeriodSeconds"
	fieldRecoveryPeriodSeconds     = "recoveryPeriodSeconds"
	fieldTracerouteOnFailure       = "tracerouteOnFailure"
	fieldFlappingWindowSeconds     = "flappingWindowSeconds"
	fieldFlapBackoffFactor         = "flapBackoffFactor"
	fieldMaxRecoveryMultiplier     = "maxRecoveryMultiplier"
)

// defaultCheckPeriod is the flat fallback defaultPeriodForType uses for a
// check type that declares no DefaultPeriod of its own (http, tcp, icmp, …).
// It happens to equal models.NewCheck's own constant, but that is no longer
// load-bearing anywhere below NewCheck itself: every other reader resolves
// through defaultPeriodForType, which is type-aware. See NewCheck's comment
// for why NewCheck keeps this flat value directly instead of calling the
// resolver.
const defaultCheckPeriod = time.Minute

// defaultPeriodForType resolves the period a check of this type gets when a
// create/import/validate request supplies none (spec 2026-09-11-07). It is
// the ONE place that resolution happens — CreateCheck, planCreateCheck's
// effective period (for the regionSpread bound) and
// validateRequestFieldFindings (POST /checks/validate, same bound) all call
// this, so the three cannot answer differently about the same no-period
// request the way they used to when CreateCheck alone fell through to
// models.NewCheck's flat 1-minute constant regardless of type.
//
// Resolution: the type's own MinPeriod/DefaultPeriod (checkerdef metadata),
// clamped UP to MinPeriod if a meta ever declared a DefaultPeriod below its
// own floor — see TestCheckTypeMetaDefaultPeriodNeverBelowMinPeriod in
// checkerdef, which pins that no meta does today so the clamp here is a
// by-construction guarantee, not a rescue for a known-bad value. Falls back to
// defaultCheckPeriod for a type with no DefaultPeriod at all (0 = "use the
// global default").
func defaultPeriodForType(checkType string) time.Duration {
	meta := checkerdef.GetCheckTypeMeta(checkerdef.CheckType(checkType))
	if meta == nil || meta.DefaultPeriod == 0 {
		return defaultCheckPeriod
	}

	if meta.MinPeriod > 0 && meta.DefaultPeriod < meta.MinPeriod {
		return meta.MinPeriod
	}

	return meta.DefaultPeriod
}

// requestFieldValues is the request-level field set both CreateCheck and
// ValidateCheck check for exactly the same rules (spec 2026-08-28-14). Every
// rule here is decidable from the request alone — no DB lookup, no write —
// which is what makes sharing one function safe: a caller learns from
// validate exactly what create will refuse.
//
// Fields intentionally NOT here (checkGroupUid, escalationPolicyUid, name,
// description, labels, reopenCooldownMultiplier) have no create-time rule
// that rejects any value — see the spec's Decisions section.
type requestFieldValues struct {
	// Internal is checked first, mirroring CreateCheck's own gate (spec
	// 2026-08-27-01): any non-nil value is refused outright.
	Internal *bool

	// RegionSpreadPeriod is the period regionSpread is measured against —
	// the request's own proposed period when given, else defaultPeriodForType
	// (spec 2026-09-11-07), exactly as CreateCheck resolves check.Period
	// before validating regionSpread today.
	RegionSpreadPeriod time.Duration
	RegionSpread       *string

	ConfirmationPeriodSeconds *int
	RecoveryPeriodSeconds     *int
	TracerouteOnFailure       *string
	ReminderIntervalSeconds   *int
	FlappingWindowSeconds     *int
	FlapBackoffFactor         *int
	MaxRecoveryMultiplier     *int
	// FailQuorum is the multi-region quorum setting (spec 2026-09-25-10).
	FailQuorum *regionquorum.Value

	// Placement is the placement half of the request (spec 2026-09-25-06).
	// Nil skips the placement rules (the write paths run them earlier, in
	// resolveCreatePlacement / resolveUpdatePlacement, with the same
	// placementRequestFindings).
	Placement *placementRequest
}

// requestFieldFinding is one request-level guard's outcome: enough to build
// either a validate response field (Name/Code/Message) or, for the first one
// in the list, CreateCheck's typed error (Err) — so mapping back never has to
// re-derive it from the message.
type requestFieldFinding struct {
	Name string
	Code string
	// Rule names the specific rule behind the finding (wire contract with the
	// dashboard); empty when the code alone is the contract.
	Rule    string
	Message string
	Err     error
}

// requestFieldFindings runs, in the fixed order CreateCheck has always
// checked them in, every request-level (non-config) guard the write paths
// enforce. ValidateCheck turns every finding into a blocking field; CreateCheck
// takes only the first and returns its Err — same error values as before this
// spec, so the write paths' error shape is unchanged.
func requestFieldFindings(values *requestFieldValues) []requestFieldFinding {
	var findings []requestFieldFinding

	// `internal` is what exempts a check from the MaxChecks quota (spec
	// 2026-08-27-01) — nothing else is worth reporting once it's present.
	if values.Internal != nil {
		findings = append(findings, requestFieldFinding{
			Name: fieldInternal, Code: CodeInternalNotWritable,
			Message: msgInternalNotWritable, Err: ErrInternalFieldNotWritable,
		})
	}

	findings = appendRegionSpreadFinding(findings, values)
	findings = appendTracerouteFinding(findings, values)
	findings = appendFlappingFindings(findings, values)
	findings = appendIncidentPeriodFindings(findings, values)
	findings = appendReminderFinding(findings, values)
	findings = appendFailQuorumFinding(findings, values)

	if values.Placement != nil {
		findings = append(findings, placementRequestFindings(values.Placement)...)
	}

	return findings
}

// appendRegionSpreadFinding checks regionSpread's 0 <= spread < period bound
// (spec 2026-07-20-05) — split out of requestFieldFindings to keep its
// cyclomatic complexity down.
func appendRegionSpreadFinding(findings []requestFieldFinding, values *requestFieldValues) []requestFieldFinding {
	if values.RegionSpread == nil || *values.RegionSpread == "" {
		return findings
	}

	spread, err := scanRegionSpread(*values.RegionSpread)
	if err != nil {
		return append(findings, requestFieldFinding{
			Name: fieldRegionSpread, Code: CodeInvalidRegionSpread, Message: err.Error(), Err: err,
		})
	}

	if err = validateRegionSpread(time.Duration(spread), values.RegionSpreadPeriod); err != nil {
		return append(findings, requestFieldFinding{
			Name: fieldRegionSpread, Code: CodeInvalidRegionSpread, Message: err.Error(), Err: err,
		})
	}

	return findings
}

// appendTracerouteFinding checks the tracerouteOnFailure enum (spec
// 2026-08-21-10).
func appendTracerouteFinding(findings []requestFieldFinding, values *requestFieldValues) []requestFieldFinding {
	if values.TracerouteOnFailure == nil {
		return findings
	}

	if _, ok := parseTraceroutePolicy(*values.TracerouteOnFailure); !ok {
		findings = append(findings, requestFieldFinding{
			Name: fieldTracerouteOnFailure, Code: CodeInvalidTracerouteOnFailure,
			Message: errInvalidTraceroutePolicy.Error(), Err: errInvalidTraceroutePolicy,
		})
	}

	return findings
}

// appendFlappingFindings checks the three adaptive-recovery knobs' floors
// (spec 2026-06-30-07).
func appendFlappingFindings(findings []requestFieldFinding, values *requestFieldValues) []requestFieldFinding {
	if values.FlappingWindowSeconds != nil && *values.FlappingWindowSeconds < 0 {
		findings = append(findings, requestFieldFinding{
			Name: fieldFlappingWindowSeconds, Code: CodeInvalidFlappingField,
			Message: errFlappingWindowNegative.Error(), Err: errFlappingWindowNegative,
		})
	}
	if values.FlapBackoffFactor != nil && *values.FlapBackoffFactor < 1 {
		findings = append(findings, requestFieldFinding{
			Name: fieldFlapBackoffFactor, Code: CodeInvalidFlappingField,
			Message: errFlapBackoffTooSmall.Error(), Err: errFlapBackoffTooSmall,
		})
	}
	if values.MaxRecoveryMultiplier != nil && *values.MaxRecoveryMultiplier < 1 {
		findings = append(findings, requestFieldFinding{
			Name: fieldMaxRecoveryMultiplier, Code: CodeInvalidFlappingField,
			Message: errMaxRecoveryMultTooSmall.Error(), Err: errMaxRecoveryMultTooSmall,
		})
	}

	return findings
}

// appendIncidentPeriodFindings checks confirmationPeriodSeconds and
// recoveryPeriodSeconds against [0, MaxIncidentPeriodSeconds] (spec
// 2026-05-08-02).
func appendIncidentPeriodFindings(findings []requestFieldFinding, values *requestFieldValues) []requestFieldFinding {
	if values.ConfirmationPeriodSeconds != nil {
		if err := validateIncidentPeriod(*values.ConfirmationPeriodSeconds); err != nil {
			findings = append(findings, requestFieldFinding{
				Name: fieldConfirmationPeriodSeconds, Code: CodeInvalidIncidentPeriod, Message: err.Error(),
				Err: fmt.Errorf("%s: %w", fieldConfirmationPeriodSeconds, err),
			})
		}
	}
	if values.RecoveryPeriodSeconds != nil {
		if err := validateIncidentPeriod(*values.RecoveryPeriodSeconds); err != nil {
			findings = append(findings, requestFieldFinding{
				Name: fieldRecoveryPeriodSeconds, Code: CodeInvalidIncidentPeriod, Message: err.Error(),
				Err: fmt.Errorf("%s: %w", fieldRecoveryPeriodSeconds, err),
			})
		}
	}

	return findings
}

// validateFindings accumulates one validate pass.
//
// Blocking findings land in fields, advisory ones in warnings — the split the
// wire has always had. Every entry is severity- and code-tagged, so a client
// that merges the two lists can still tell them apart.
type validateFindings struct {
	fields   []base.ValidationErrorField
	warnings []base.ValidationErrorField
}

func (f *validateFindings) addError(name, code, message string) {
	f.addErrorRule(name, code, message, "")
}

// addErrorRule adds a field finding that carries a machine-readable rule.
func (f *validateFindings) addErrorRule(name, code, message, rule string) {
	f.fields = append(f.fields, base.ValidationErrorField{
		Name: name, Message: message, Severity: base.SeverityError, Code: code, Rule: rule,
	})
}

// addErrorFrom turns a validator error into a field finding, preferring the
// parameter name a *ConfigError names over the caller's fallback.
func (f *validateFindings) addErrorFrom(err error, fallbackName, code string) {
	name := fallbackName
	rule := ""

	if configErr := checkerdef.IsConfigError(err); configErr != nil {
		if configErr.Parameter != "" {
			name = configErr.Parameter
		}

		rule = configErr.Rule
	}

	f.addError(name, code, err.Error())

	if rule != "" {
		f.fields[len(f.fields)-1].Rule = rule
	}
}

func (f *validateFindings) addWarning(name, code, message string) {
	f.warnings = append(f.warnings, base.ValidationErrorField{
		Name: name, Message: message, Severity: base.SeverityWarning, Code: code,
	})
}

func (f *validateFindings) response() ValidateCheckResponse {
	return ValidateCheckResponse{
		Valid:    len(f.fields) == 0,
		Fields:   f.fields,
		Warnings: f.warnings,
	}
}

// configValidationErrors runs, in one pass, every config-level rule that the
// dry-run validate endpoint and the real create/update paths must agree on.
//
// It exists so those two can never drift: the write paths take the FIRST error
// (their contract is a single 400), the validate endpoint turns EVERY one into
// a field finding, but both read the same list from the same function. A rule
// added here is enforced and previewed at once, or not at all.
//
// orgUID may be empty on the validate path when the org could not be resolved;
// the two DB-backed validators are then skipped rather than guessed at (the
// write path re-runs them with a real org anyway).
func (s *Service) configValidationErrors(
	ctx context.Context, orgUID, checkType string, effective map[string]any, checkRegions []string,
) []error {
	if effective == nil {
		return nil
	}

	errs := s.orgFreeValidationErrors(checkType, effective, checkRegions)

	if orgUID == "" {
		return errs
	}

	// Tunnel reference rules (existence, type, fingerprint, chaining, regions —
	// spec 2026-07-18-07).
	if err := s.validateTunnelConfig(ctx, orgUID, checkType, effective, checkRegions); err != nil {
		errs = append(errs, err)
	}

	// An mqtt check's MQTT integration reference (issue #1410).
	if err := s.validateMQTTConnectionConfig(ctx, orgUID, checkType, effective); err != nil {
		errs = append(errs, err)
	}

	// Listening through a broker check (spec 2026-12-13-07): both ends of
	// the `brokerCheckUid` reference.
	if err := s.validateBrokerConfig(ctx, orgUID, checkType, effective, checkRegions); err != nil {
		errs = append(errs, err)
	}

	// Send-mode SMTP reference validation (spec 2026-08-19-04).
	if err := s.validateSMTPDeliveryConfig(ctx, orgUID, checkType, effective); err != nil {
		errs = append(errs, err)
	}

	// A connection-backed check (freebox_line, kubernetes) may only name one
	// of the org's own connections, of the type it expects.
	if err := s.validateConnectionReference(ctx, orgUID, checkType, effective); err != nil {
		errs = append(errs, err)
	}

	// A private-location monitor may only watch one of the org's own private
	// locations (spec 2026-09-25-05).
	if err := s.validatePrivateLocationConfig(ctx, orgUID, checkType, effective); err != nil {
		errs = append(errs, err)
	}

	if err := validateMultiStepPlacement(checkType, checkRegions); err != nil {
		errs = append(errs, err)
	}

	return errs
}

// orgFreeValidationErrors runs the rules of configValidationErrors that need no
// organization, in order.
func (s *Service) orgFreeValidationErrors(checkType string, effective map[string]any, checkRegions []string) []error {
	var errs []error

	// Uniform per-check timeout cap (spec 2026-07-11-05).
	if err := validateConfigTimeout(effective); err != nil {
		errs = append(errs, err)
	}

	// Uniform per-check address-family rule (spec 2026-08-09-02).
	if err := checkerdef.ValidateIPVersionConfig(checkType, effective); err != nil {
		errs = append(errs, err)
	}

	// Unknown generated-value names (`${var:nope}`): rejected before they can
	// reach a worker, where they would only surface as an error result.
	errs = append(errs, validateVarRefs(effective)...)

	// `${env:NAME}` outside the operator allowlist (spec 2026-10-16-03): it
	// would never resolve at run time, and must not be stored either.
	errs = append(errs, validateEnvRefs(effective, s.envRefAllow)...)

	// Host-local checks (docker, a Unix socket target): the SaaS placement
	// rule, then the socket path rules (spec 2026-11-24-01). Neither needs
	// the org, so they run before the org-backed validators.
	typed := parsedConfigForType(checkType, effective)
	if err := s.validateHostLocalDeploymentConfig(checkType, typed, checkRegions); err != nil {
		errs = append(errs, err)
	}

	if err := s.validateLocalSocketConfig(typed, checkRegions); err != nil {
		errs = append(errs, err)
	}

	// A plugin type this deployment's activation gate turns off (an unsafe
	// exec/nagios type on a SaaS cloud node, spec 2026-10-17-05 §19) has no
	// cloud worker to run it.
	if err := s.validateTypeActivation(checkType, checkRegions); err != nil {
		errs = append(errs, err)
	}

	// The generic `discovery` key (spec 2026-12-19-02): a type that lists,
	// values in range, never with a tunnel.
	if err := checkerdef.ValidateDiscoveryConfig(checkType, effective); err != nil {
		errs = append(errs, err)
	}

	// Automatic creation from the listings needs one region (spec 2026-12-22-01).
	if err := checkerdef.ValidateDiscoveryRegions(effective, checkRegions); err != nil {
		errs = append(errs, err)
	}

	return errs
}

// validateMultiStepPlacement holds a multi-step check (spec 2026-10-03-03) to
// one region: a run has one region, and a crawl from several regions costs
// that many times more for the same findings. A private location is fine: the
// run is a worker task its agent claims (spec 2026-10-22-03).
func validateMultiStepPlacement(checkType string, checkRegions []string) error {
	if !checkerdef.CheckType(checkType).IsMultiStep() {
		return nil
	}

	if len(checkRegions) > 1 {
		return checkerdef.NewConfigError("regions", ErrMultiStepSingleRegion.Error())
	}

	return nil
}

// onlyPrivateRegions reports whether checkRegions is non-empty and every one
// of them is a private (agent-hosted) region.
func onlyPrivateRegions(checkRegions []string) bool {
	if len(checkRegions) == 0 {
		return false
	}

	for _, region := range checkRegions {
		if !regions.IsPrivateRegion(region) {
			return false
		}
	}

	return true
}

// validateHostLocalDeploymentConfig rejects a host-local check (docker, systemd, or a
// config targeting a Unix socket — checkerdef.IsHostLocal) in SaaS mode
// unless checkRegions resolves to private (agent-hosted) regions only.
// checkRegions is the CALLER's already-resolved placement (auto placement
// included), never the raw request, so an auto-placed check — which never
// resolves onto a private region — is correctly rejected without
// special-casing placement here. A hard reject, not a warning: the
// alternative is a local-socket read primitive reachable by any org member.
// Self-hosted is unaffected — reaching the local daemon or socket is the
// feature working as intended there.
func (s *Service) validateHostLocalDeploymentConfig(
	checkType string, cfg checkerdef.Config, checkRegions []string,
) error {
	typ := checkerdef.CheckType(checkType)
	if !checkerdef.IsHostLocal(typ, cfg) {
		return nil
	}

	if s.deploymentMode != config.DeploymentModeSaaS || onlyPrivateRegions(checkRegions) {
		return nil
	}

	switch typ { //nolint:exhaustive // only the type-level host-local types have their own message
	case checkerdef.CheckTypeDocker:
		return checkerdef.NewConfigError("host", ErrDockerNotAvailableInSaaS.Error())
	case checkerdef.CheckTypeSystemd:
		return checkerdef.NewConfigError("unit", ErrSystemdNotAvailableInSaaS.Error())
	case checkerdef.CheckTypeHost:
		return checkerdef.NewConfigError("diskPath", ErrHostLocalNotAvailableInSaaS.Error())
	}

	if typ == checkerdef.CheckTypeKubernetes {
		return checkerdef.NewConfigError(checkerdef.HostLocalFieldOf(cfg), ErrInClusterNotAvailableInSaaS.Error())
	}

	return checkerdef.NewConfigError(checkerdef.HostLocalFieldOf(cfg), ErrHostLocalNotAvailableInSaaS.Error())
}

// validateLocalSocketConfig applies the socket path rules at save time, the
// same functions checkerdef.DialLocalSocket applies at dial time (spec
// 2026-11-24-01): the syntax always, the allowlist only when this server's
// own workers may run the check (a non-private region, or no region). A check
// pinned to private regions only runs on agents, whose allowlist the server
// does not know: the agent refuses at dial time.
//
// A docker check's unix:// host is held to checkers.docker_socket_paths the
// same way (spec 2026-11-27-03): the docker client dials it itself, so the
// checker applies that list at dial time and the save path mirrors it.
func (s *Service) validateLocalSocketConfig(cfg checkerdef.Config, checkRegions []string) error {
	if field, path, ok := checkerdef.DockerSocketOf(cfg); ok {
		if err := checkerdef.ValidateLocalSocketPath(path); err != nil {
			return checkerdef.NewConfigError(field, err.Error())
		}

		if onlyPrivateRegions(checkRegions) {
			return nil
		}

		if err := checkerdef.DockerSocketAllowed(s.dockerSocketAllowlistOrDefault(), path); err != nil {
			return checkerdef.NewConfigError(field, err.Error())
		}

		return nil
	}

	field, path, ok := checkerdef.LocalSocketOf(cfg)
	if !ok {
		return nil
	}

	if err := checkerdef.ValidateLocalSocketPath(path); err != nil {
		return checkerdef.NewConfigError(field, err.Error())
	}

	if onlyPrivateRegions(checkRegions) {
		return nil
	}

	if err := checkerdef.LocalSocketAllowed(s.localSocketAllowlist, path); err != nil {
		return checkerdef.NewConfigError(field, err.Error())
	}

	return nil
}

// validateRegionGates runs the type gates that depend only on where a check
// runs: host-local checks in SaaS (and their socket allowlist) and disabled
// check types. A region-only PATCH runs them on its own, since it skips the
// config validators; storedConfig is the check's current config, which says
// whether the check is host-local.
func (s *Service) validateRegionGates(checkType string, storedConfig map[string]any, checkRegions []string) error {
	typed := parsedConfigForType(checkType, storedConfig)
	if err := s.validateHostLocalDeploymentConfig(checkType, typed, checkRegions); err != nil {
		return err
	}

	if err := s.validateLocalSocketConfig(typed, checkRegions); err != nil {
		return err
	}

	if err := checkerdef.ValidateDiscoveryRegions(storedConfig, checkRegions); err != nil {
		return err
	}

	return s.validateTypeActivation(checkType, checkRegions)
}

// validateTypeActivation rejects a check of a known type the server's
// activation gate disables (checkers.enabled / checkers.disabled, plus the
// SaaS unsafe-plugin rule), unless every resolved region is a private
// location: the org's own agent runs it there under its own host's config.
// An agent-reported type is not a server type, so it never reaches the gate.
func (s *Service) validateTypeActivation(checkType string, checkRegions []string) error {
	typ := checkerdef.CheckType(checkType)
	if s.activation == nil || !configregistry.IsKnownType(typ) || s.activation.IsTypeEnabled(typ, nil) {
		return nil
	}

	if len(checkRegions) > 0 && !slices.ContainsFunc(checkRegions, func(region string) bool {
		return !regions.IsPrivateRegion(region)
	}) {
		return nil
	}

	if typ.IsPlugin() {
		return checkerdef.NewConfigError("type", ErrPluginTypeDisabled.Error())
	}

	return checkerdef.NewConfigError("type", fmt.Sprintf(
		"the %s check type is disabled on this deployment: "+
			"pin the check to one of your private locations to run it on your own agent", checkType))
}

// firstConfigValidationError is the write paths' view of
// configValidationErrors: one error, or nil.
func (s *Service) firstConfigValidationError(
	ctx context.Context, orgUID, checkType string, effective map[string]any, checkRegions []string,
) error {
	if errs := s.configValidationErrors(ctx, orgUID, checkType, effective, checkRegions); len(errs) > 0 {
		return errs[0]
	}

	// Only an admin adds, changes or removes the discovery settings.
	return s.validateDiscoveryGate(ctx, orgUID, effective)
}

// ValidateCheck validates a check configuration without persisting it.
//
// It reports EVERY finding it can compute, not just the first (spec
// 2026-08-26-05): a form that fixes one field at a time, learning of the next
// problem only after another round trip, is the thing this replaces. Findings
// carry a severity — only an `error` makes `valid` false, a `warning` never
// blocks — and a machine code.
//
// orgSlug is required for everything that needs the org's other rows (dependsOn
// parents, slug uniqueness, the rate projection, tunnel and SMTP references);
// with no resolvable org those checks are skipped rather than guessed at, and
// the create/update path re-validates regardless.
func (s *Service) ValidateCheck(
	ctx context.Context, orgSlug string, req *ValidateCheckRequest,
) (ValidateCheckResponse, error) {
	findings := &validateFindings{}

	orgUID := ""
	if org := s.lookupOrgForValidate(ctx, orgSlug); org != nil {
		orgUID = org.UID
	}

	if !s.isKnownTypeFor(ctx, orgUID, req.Type) {
		findings.addError(fieldType, CodeUnsupportedType, "unsupported check type")

		return findings.response(), nil
	}

	// Editing a check: a tunnel route back to it is a loop, and the checks
	// dialing through it count toward the hop limit.
	configCtx := ctx
	if req.ExcludeCheckUID != "" {
		configCtx = withTunnelSelf(ctx, req.ExcludeCheckUID)
	}

	effective := s.validateConfigFindings(configCtx, orgUID, req, findings)
	period := s.validatePeriodFindings(ctx, orgUID, req, effective, findings)
	s.validateSlugFindings(ctx, orgUID, req, findings)
	validateRequestFieldFindings(req, period, findings)

	depFields, depErr := s.validateDependsOn(ctx, orgSlug, req.Slug, req.DependsOn)
	if depErr != nil {
		return ValidateCheckResponse{}, depErr
	}

	for i := range depFields {
		findings.addError(depFields[i].Name, CodeInvalidDependsOn, depFields[i].Message)
	}

	// Advisory only, and evaluated LAST so it can never mask a real error.
	if orgUID != "" {
		proposedRegions := s.validatePlacementFindings(ctx, orgUID, req, effective, period, findings)

		findings.warnings = append(
			findings.warnings,
			s.regionCapabilityWarnings(ctx, orgUID, req.Type, effective, proposedRegions)...,
		)

		s.orgRateWarning(ctx, orgUID, req, period, proposedRegions, findings)
		s.listenPeriodWarning(ctx, orgUID, req.Type, effective, period, findings)
	}

	return findings.response(), nil
}

// validateConfigFindings runs the checker's own Validate, normalizes the
// config the way the write paths do, then runs the shared config validators.
// Returns the config the rest of the pass should reason about — normalized
// when normalization succeeded, the raw request config otherwise, so one bad
// rule never costs the caller every other finding.
func (s *Service) validateConfigFindings(
	ctx context.Context, orgUID string, req *ValidateCheckRequest, findings *validateFindings,
) map[string]any {
	effective := req.Config

	cfgErr := s.validateSpecFor(ctx, orgUID, req.Type, &checkerdef.CheckSpec{Config: req.Config})
	if cfgErr != nil {
		findings.addErrorFrom(cfgErr, configFieldName, CodeInvalidConfig)
	}

	if req.Config != nil {
		normalized, normErr := s.normalizeConfigFor(ctx, orgUID, req.Type, req.Config)
		if normErr != nil {
			findings.addErrorFrom(normErr, configFieldName, CodeInvalidConfig)
		} else {
			effective = normalized
		}
	}

	for _, err := range s.configValidationErrors(ctx, orgUID, req.Type, effective, req.Regions) {
		findings.addErrorFrom(err, configFieldName, CodeInvalidConfig)
	}

	return effective
}

// validatePeriodFindings parses the proposed period and holds it to the same
// bounds the write paths enforce. Returns the parsed period (0 when absent or
// unparseable) for the rate projection to reason about.
func (s *Service) validatePeriodFindings(
	ctx context.Context, orgUID string, req *ValidateCheckRequest, effective map[string]any, findings *validateFindings,
) time.Duration {
	if req.Period == "" {
		return 0
	}

	var scanned timeutils.Duration
	if err := scanned.Scan(req.Period); err != nil {
		findings.addError(fieldPeriod, CodeInvalidPeriod, fmt.Sprintf("invalid period %q", req.Period))

		return 0
	}

	period := time.Duration(scanned)

	// Nothing validated here can be internal — the flag is not writable
	// (spec 2026-08-27-01) — hence the constant false.
	if err := s.validatePeriodFor(
		ctx, orgUID, req.Type, period, false, parsedConfigForType(req.Type, effective),
	); err != nil {
		findings.addErrorFrom(err, fieldPeriod, CodeInvalidPeriod)
	}

	if err := validateSMTPSendInterval(req.Type, effective, period); err != nil {
		findings.addErrorFrom(err, fieldPeriod, CodeInvalidPeriod)
	}

	if err := validateEmailDeliveryDelay(req.Type, effective, period); err != nil {
		findings.addErrorFrom(err, configFieldName, CodeInvalidConfig)
	}

	return period
}

// validateSlugFindings reports a malformed slug, and a slug already taken by
// another LIVE check of the org — the collision that used to surface only as a
// 409 on submit (spec 2026-08-26-05).
//
// req.ExcludeCheckUID is the check being edited: its own slug must not be
// reported against itself. A soft-deleted check releases its slug (the unique
// index and the lookup both skip deleted rows), so reusing one never collides.
func (s *Service) validateSlugFindings(
	ctx context.Context, orgUID string, req *ValidateCheckRequest, findings *validateFindings,
) {
	if req.Slug == "" {
		return
	}

	if err := validateSlug(req.Slug); err != nil {
		findings.addError(fieldSlug, CodeInvalidSlug, err.Error())

		return
	}

	if orgUID == "" {
		return
	}

	existing, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, req.Slug)
	if err != nil || existing == nil {
		return
	}

	if existing.UID == req.ExcludeCheckUID {
		return
	}

	findings.addError(fieldSlug, CodeSlugTaken, msgSlugConflictOrg)
}

// validateRequestFieldFindings runs the request-level guards CreateCheck
// enforces (spec 2026-08-28-14) — internal, regionSpread's bound, the
// tracerouteOnFailure enum, the flapping knobs' floors, and the incident
// periods' bound — reporting EVERY finding as blocking, unlike CreateCheck
// which stops at the first. period is the proposed period parsed by
// validatePeriodFindings (0 when none was proposed).
func validateRequestFieldFindings(req *ValidateCheckRequest, period time.Duration, findings *validateFindings) {
	regionSpreadPeriod := period
	if period == 0 {
		regionSpreadPeriod = defaultPeriodForType(req.Type)
	}

	fieldFindings := requestFieldFindings(&requestFieldValues{
		Internal:                  req.Internal,
		RegionSpreadPeriod:        regionSpreadPeriod,
		RegionSpread:              req.RegionSpread,
		ConfirmationPeriodSeconds: req.ConfirmationPeriodSeconds,
		RecoveryPeriodSeconds:     req.RecoveryPeriodSeconds,
		TracerouteOnFailure:       req.TracerouteOnFailure,
		ReminderIntervalSeconds:   req.ReminderIntervalSeconds,
		FlappingWindowSeconds:     req.FlappingWindowSeconds,
		FlapBackoffFactor:         req.FlapBackoffFactor,
		MaxRecoveryMultiplier:     req.MaxRecoveryMultiplier,
		FailQuorum:                req.FailQuorum,
		Placement:                 validatePlacementRequest(req),
	})
	for i := range fieldFindings {
		findings.addErrorRule(fieldFindings[i].Name, fieldFindings[i].Code, fieldFindings[i].Message, fieldFindings[i].Rule)
	}
}

// orgRateWarning projects the org's checks-per-minute demand with this check's
// proposed period/regions substituted (or added, for a create) and warns when
// the result would exceed the resolved MaxChecksPerMinute.
//
// A WARNING, never an error: going over the cap does not make the config
// invalid, it makes some executions get skipped. Blocking the save would be
// worse than the problem — the user would be unable to fix an over-limit org
// by editing the very checks that put it there.
//
// Passive types (heartbeat, email) are exempt: they return before the token
// gate and so draw no execution budget at all.
func (s *Service) orgRateWarning(
	ctx context.Context, orgUID string, req *ValidateCheckRequest,
	period time.Duration, proposedRegions []string, findings *validateFindings,
) {
	if s.entitlements == nil || period <= 0 || checkerdef.CheckType(req.Type).IsPassive() {
		return
	}

	enabled := req.Enabled == nil || *req.Enabled
	if !enabled {
		return
	}

	// proposedRegions is the region set the write path would store — the
	// placement resolved by validatePlacementFindings, which for an empty
	// selection is the automatic placement (frequently more than one region).
	// Projecting the raw request would under-count exactly the case (a fresh
	// check, no regions touched) the warning exists for.
	projected, err := s.entitlements.ProjectChecksPerMinute(ctx, orgUID, &entcore.CheckRateProposal{
		ExcludeCheckUID: req.ExcludeCheckUID,
		Type:            req.Type,
		Config:          req.Config,
		Period:          period,
		Regions:         proposedRegions,
		Enabled:         true,
	})
	if err != nil || !projected.Over() {
		return
	}

	findings.addWarning(fieldPeriod, CodeOrgRateOverLimit, fmt.Sprintf(
		"this schedule would put the organization at %s checks/minute, "+
			"over its limit of %d — executions beyond the limit are skipped",
		formatRate(projected.Demand), *projected.Limit,
	))
}

// formatRate renders a per-minute rate the way a human reads it: whole numbers
// bare, fractions to one decimal.
func formatRate(rate float64) string {
	if rate == float64(int64(rate)) {
		return strconv.FormatInt(int64(rate), 10)
	}

	return fmt.Sprintf("%.1f", rate)
}
