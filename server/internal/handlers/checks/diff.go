package checks

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
	"github.com/fclairamb/solidping/server/internal/checkversion"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/secretref"
)

// Reconcile actions shared by /import and /apply. `create`, `update`,
// `delete` and `unmanaged` predate spec 2026-09-11-04; `unchanged` is the one
// it adds, and it is the whole point: an import of a file that is
// byte-for-byte the current export used to answer `updated=482`, so the single
// question config-as-code exists to answer — *does the file match the
// instance?* — had no answer short of a client-side diff.
const (
	// ActionCreate: the slug is in the document and not in the organization.
	ActionCreate = ApplyActionCreate
	// ActionUpdate: the slug is in both and at least one field differs.
	ActionUpdate = ApplyActionUpdate
	// ActionUnchanged: the slug is in both and the NORMALIZED EFFECTIVE state
	// is identical, so writing it would change nothing.
	ActionUnchanged = "unchanged"
	// ActionDelete: a managed check absent from the document (apply + prune).
	ActionDelete = ApplyActionDelete
	// ActionUnmanaged: the slug exists but is not owned by this manifest.
	ActionUnmanaged = ApplyActionUnmanaged
)

// fieldEscalationThreshold is the document field the exporter EMITS and no
// write path can apply — see unappliableChangeFields.
const fieldEscalationThreshold = "escalationThreshold"

// unappliableChangeFields are document fields a plan can DETECT but that no
// write path can act on, because the exporter emits them and no request struct
// carries them.
//
// Today that is `escalationThreshold` alone. It is emitted by the v2 exporter
// (and resolved from the defaults block on the way back in), but
// UpsertCheckRequest — like CreateCheckRequest and UpdateCheckRequest — has no
// such field, so editing it in a tracked file changes nothing anywhere.
//
// Reporting it as an ordinary change, plus a warning naming it, is the least
// dishonest option available here. Silence was worse than a false update: the
// plan said `unchanged`, apply wrote nothing, and the instance quietly did not
// match the file — a false no-op is exactly the failure this spec exists to
// remove, pointing the other way. Making the field writable is a real feature
// (create, update, bounds, dashboard, OpenAPI) and belongs to its own spec.
func unappliableChangeFields() []string {
	return []string{fieldEscalationThreshold}
}

// unappliableWarnings returns one advisory per unappliable field a plan
// actually changes, naming the slugs so the operator can act on it.
func unappliableWarnings(changedSlugs map[string][]string) []string {
	warnings := make([]string, 0, len(changedSlugs))

	for _, field := range unappliableChangeFields() {
		slugs := changedSlugs[field]
		if len(slugs) == 0 {
			continue
		}

		sort.Strings(slugs)

		warnings = append(warnings, fmt.Sprintf(
			"%s differs from the instance on %s, and no write path can apply it: the exporter emits the "+
				"stored value but no request carries the field. The plan reports the difference rather than "+
				"calling it unchanged — the instance keeps its current value until the field becomes writable.",
			field, strings.Join(slugs, ", ")))
	}

	if len(warnings) == 0 {
		return nil
	}

	return warnings
}

// collectUnappliable records the unappliable fields one plan entry changes.
func collectUnappliable(changedSlugs map[string][]string, slug string, changes []CheckFieldChange) {
	for _, field := range unappliableChangeFields() {
		for i := range changes {
			if changes[i].Field == field {
				changedSlugs[field] = append(changedSlugs[field], slug)

				break
			}
		}
	}
}

// maskedValue is what a field diff prints instead of a secret or a
// reference-derived value. A plan is printed in CI logs and pasted into
// tickets; it must never be the thing that publishes a credential.
const maskedValue = "***"

// CheckFieldChange is one field an update would change, with the values
// rendered as strings (JSON for anything structured) so the plan is directly
// printable. Secret-bearing and reference-derived values are masked.
type CheckFieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// diffOptions tunes the comparison for the endpoint doing it.
type diffOptions struct {
	// IgnoreManagedLabel drops ManagedLabelKey from the label comparison.
	// True for /apply, which stamps that label itself AFTER the plan is
	// computed — without this, every managed check would report a label
	// change that apply immediately makes true. False for /import, which
	// stamps nothing, so there the label is ordinary user data.
	IgnoreManagedLabel bool
}

// orgCheckSnapshot is the organization's current check set, projected into the
// SAME ExportCheck shape a document carries, plus the underlying rows.
//
// Projecting through the exporter's own code (projectChecksToExport) is what
// makes "a fresh export dry-runs as unchanged" true by construction rather
// than by two implementations happening to agree: whatever the exporter emits
// for a check is exactly what the differ compares the document against.
type orgCheckSnapshot struct {
	current map[string]*ExportCheck
	rows    map[string]*models.Check
	byUID   map[string]*models.Check
	labels  map[string][]*models.Label
}

// lookup resolves a document entry's identifier the way the WRITE path
// resolves it — uid-or-slug, as GetCheckByUidOrSlug does — and returns the
// projection and the row, or (nil, nil).
//
// Resolving both is what keeps the plan and the apply from disagreeing about
// whether a row exists. Nothing constrains a document entry's `slug` to be a
// slug, so an entry naming a UID is a row the upsert finds and a slug-only
// index does not; a planner that indexed only slugs called that a `create` for
// a check it was about to UPDATE.
func (snap *orgCheckSnapshot) lookup(identifier string) (*ExportCheck, *models.Check) {
	if snap == nil {
		return nil, nil
	}

	if row, ok := snap.rows[identifier]; ok {
		return snap.current[identifier], row
	}

	row, ok := snap.byUID[identifier]
	if !ok || row.Slug == nil {
		return nil, nil
	}

	return snap.current[*row.Slug], row
}

// ownedSlug is the SLUG of the row an identifier resolves to — which is not the
// identifier itself when the document named a UID.
func (snap *orgCheckSnapshot) ownedSlug(identifier string) string {
	_, row := snap.lookup(identifier)
	if row == nil || row.Slug == nil {
		return identifier
	}

	return *row.Slug
}

// loadOrgCheckSnapshot reads the org's whole check set — rows, labels, group
// names and dependency edges — and projects it. One query set per import/apply
// run, never one per check.
func (s *Service) loadOrgCheckSnapshot(ctx context.Context, orgUID string) (*orgCheckSnapshot, error) {
	rows, _, err := s.db.ListChecks(ctx, orgUID, &models.ListChecksFilter{})
	if err != nil {
		return nil, fmt.Errorf("list checks for plan: %w", err)
	}

	labelsMap, groupMap, depsByChild, err := s.loadExportSidecars(ctx, orgUID, rows)
	if err != nil {
		return nil, err
	}

	projected := projectChecksToExport(rows, labelsMap, groupMap, depsByChild)

	snap := &orgCheckSnapshot{
		current: make(map[string]*ExportCheck, len(projected)),
		rows:    make(map[string]*models.Check, len(rows)),
		byUID:   make(map[string]*models.Check, len(rows)),
		labels:  labelsMap,
	}

	for i := range projected {
		if projected[i].Slug != "" {
			snap.current[projected[i].Slug] = &projected[i]
		}
	}

	for _, row := range rows {
		snap.byUID[row.UID] = row

		if row.Slug != nil && *row.Slug != "" {
			snap.rows[*row.Slug] = row
		}
	}

	return snap, nil
}

// diffCheck reports every field an upsert of `desired` would change on the
// stored check `existing` (projected as `current`). An empty result is the
// definition of `unchanged`.
//
// It mirrors the WRITE semantics rather than comparing the two documents
// naively, because the two are not the same question:
//
//   - regions and group are compared only when the document names them — the
//     upsert leaves both alone otherwise;
//   - `escalationThreshold` IS compared even though no write path applies it,
//     and the plan carries a warning saying so (unappliableChangeFields);
//   - dependsOn is additive (import pass 2 merges), so only an edge the
//     document adds or re-kinds counts;
//   - a nil alerting pointer means "no opinion", never "reset to zero".
func (s *Service) diffCheck(
	ctx context.Context,
	org *models.Organization,
	existing *models.Check,
	current, desired *ExportCheck,
	opts diffOptions,
) []CheckFieldChange {
	changes := make([]CheckFieldChange, 0, 4)

	add := func(field, from, to string) {
		if from != to {
			changes = append(changes, CheckFieldChange{Field: field, From: from, To: to})
		}
	}

	add(fieldName, current.Name, desired.Name)
	add("description", current.Description, desired.Description)
	add(fieldType, current.Type, desired.Type)
	add("enabled", strconv.FormatBool(current.Enabled), strconv.FormatBool(desired.Enabled))
	addSealedSecretsChange(add, desired)
	add("tracerouteOnFailure",
		traceroutePolicyOrInherit(current.TracerouteOnFailure),
		traceroutePolicyOrInherit(desired.TracerouteOnFailure))
	// Absent is inherit, and the import sends it explicitly, so absent vs a
	// value is a real change (spec 2026-10-12-16).
	add(fieldReminderIntervalSeconds,
		reminderIntervalOrInherit(current.ReminderIntervalSeconds),
		reminderIntervalOrInherit(desired.ReminderIntervalSeconds))

	// failQuorum (spec 2026-09-25-10): absent is the default, and the import
	// sends it explicitly, so absent vs a value is a real change. A passive
	// check drops the setting on write, so a document naming one is not a
	// diff the upsert could ever close.
	if !checkerdef.CheckType(desired.Type).IsPassive() {
		add(fieldFailQuorum, failQuorumOrDefault(current.FailQuorum), failQuorumOrDefault(desired.FailQuorum))
	}

	if desired.Period != "" {
		currentSecs, _ := periodStringToSeconds(current.Period)
		if desiredSecs, err := periodStringToSeconds(desired.Period); err == nil {
			add(fieldPeriod,
				formatDurationSecondsCompact(currentSecs), formatDurationSecondsCompact(desiredSecs))
		}
	}

	// A document that names no group leaves the check's group alone
	// (CheckGroupUID stays nil on the upsert). Names are matched the way the
	// importer matches them: case-insensitively.
	if desired.Group != "" && !strings.EqualFold(desired.Group, current.Group) {
		add("group", current.Group, desired.Group)
	}

	alerting := []struct {
		name            string
		current, wanted *int
	}{
		// escalationThreshold is diffed even though no write path applies it —
		// see unappliableChangeFields for why reporting it beats silence.
		{fieldEscalationThreshold, current.EscalationThreshold, desired.EscalationThreshold},
		{fieldConfirmationPeriodSeconds, current.ConfirmationPeriodSeconds, desired.ConfirmationPeriodSeconds},
		{fieldRecoveryPeriodSeconds, current.RecoveryPeriodSeconds, desired.RecoveryPeriodSeconds},
		{"reopenCooldownMultiplier", current.ReopenCooldownMultiplier, desired.ReopenCooldownMultiplier},
		{fieldFlappingWindowSeconds, current.FlappingWindowSeconds, desired.FlappingWindowSeconds},
		{fieldFlapBackoffFactor, current.FlapBackoffFactor, desired.FlapBackoffFactor},
		{fieldMaxRecoveryMultiplier, current.MaxRecoveryMultiplier, desired.MaxRecoveryMultiplier},
		// Degraded detection (spec 2026-09-22-03): compared the same way as
		// the adaptive-resolution knobs above — a document that omits a field
		// (wanted == nil) has no opinion, so it is not a diff.
		{fieldDegradedFailures, current.DegradedFailures, desired.DegradedFailures},
		{fieldDegradedFailuresWindow, current.DegradedFailuresWindow, desired.DegradedFailuresWindow},
		{fieldDegradedSlow, current.DegradedSlow, desired.DegradedSlow},
		{fieldDegradedSlowWindow, current.DegradedSlowWindow, desired.DegradedSlowWindow},
		{fieldSlowThresholdMs, current.SlowThresholdMs, desired.SlowThresholdMs},
	}

	for i := range alerting {
		if alerting[i].wanted == nil {
			continue
		}

		add(alerting[i].name, intPtrString(alerting[i].current), strconv.Itoa(*alerting[i].wanted))
	}

	// DegradedEnabled is a plain, always-present bool on the document (unlike
	// the five numerics above), so it is compared unconditionally — the same
	// way "enabled" is a few lines up.
	add(fieldDegradedEnabled, strconv.FormatBool(current.DegradedEnabled), strconv.FormatBool(desired.DegradedEnabled))
	// Inverted is a plain, always-present bool on the document, same shape as
	// DegradedEnabled above (issue #1732).
	add("inverted", strconv.FormatBool(current.Inverted), strconv.FormatBool(desired.Inverted))

	changes = append(changes, s.diffRegions(ctx, org, existing, current, desired)...)

	changes = append(append(changes, s.diffPlacement(ctx, existing, current, desired)...),
		diffLabels(current.Labels, desired.Labels, opts)...)
	changes = append(changes, diffCheckConfig(existing, current, desired)...)
	changes = append(changes, diffDependsOn(current.DependsOn, desired.DependsOn)...)

	sort.SliceStable(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })

	return changes
}

// diffRegions reports the region change an upsert of desired would make — only
// when the document names regions (the upsert leaves them alone otherwise).
func (s *Service) diffRegions(
	ctx context.Context, org *models.Organization, existing *models.Check, current, desired *ExportCheck,
) []CheckFieldChange {
	if len(desired.Regions) > 0 {
		// ResolveRegionsForCheck is what folds the accepted long
		// "@org/location" spelling down to the stored, canonical "@location" —
		// the single biggest source of the 183 false "changes" this spec
		// exists to remove.
		// A passive check resolves to no regions at all (spec 2026-09-25-04),
		// so a file naming a region on a heartbeat diffs as unchanged.
		checkType := desired.Type
		if checkType == "" {
			checkType = current.Type
		}

		if resolved, err := s.resolveRegionsForType(ctx, checkType, desired.Regions, org.UID); err == nil {
			// existing.Regions, not current.Regions: an automatic check's
			// projection carries no regions (the document does not own them),
			// but pinning it to the regions it already runs from moves nothing.
			if from, to := joinSortedRegions(existing.Regions), joinSortedRegions(resolved); from != to {
				return []CheckFieldChange{{Field: fieldRegions, From: from, To: to}}
			}
		}
	}

	return nil
}

// traceroutePolicyOrInherit normalizes the absent path-trace policy to the
// `inherit` the importer always sends explicitly.
func traceroutePolicyOrInherit(value string) string {
	if value == "" {
		return TraceroutePolicyInherit
	}

	return value
}

// reminderIntervalOrInherit renders a reminder interval for a field diff: nil
// is the org default.
func reminderIntervalOrInherit(value *int) string {
	if value == nil {
		return TraceroutePolicyInherit
	}

	return strconv.Itoa(*value)
}

// intPtrString renders a nullable int for a field diff; an absent current
// value prints as empty rather than as a misleading "0".
func intPtrString(value *int) string {
	if value == nil {
		return ""
	}

	return strconv.Itoa(*value)
}

// joinSortedRegions renders a region set order-insensitively: the execution
// set is a set, and a reordering is not a change.
func joinSortedRegions(regions []string) string {
	out := append([]string(nil), regions...)
	sort.Strings(out)

	return strings.Join(out, ",")
}

// diffLabels compares the label sets. The upsert replaces labels wholesale
// (UpsertCheck forwards `&req.Labels`), so a key present on only one side is a
// change in either direction.
func diffLabels(current, desired map[string]string, opts diffOptions) []CheckFieldChange {
	keys := make(map[string]struct{}, max(len(current), len(desired)))
	for key := range current {
		keys[key] = struct{}{}
	}
	for key := range desired {
		keys[key] = struct{}{}
	}

	if opts.IgnoreManagedLabel {
		delete(keys, ManagedLabelKey)
	}

	// Apply and import keep the stored reserved template labels of a check
	// whatever the document says (spec 2026-12-17-30): they are never a change.
	for _, key := range models.ReservedTemplateLabelKeys() {
		delete(keys, key)
	}

	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)

	changes := make([]CheckFieldChange, 0, len(ordered))

	for _, key := range ordered {
		if current[key] != desired[key] {
			changes = append(changes, CheckFieldChange{
				Field: fieldLabelsPrefix + key, From: current[key], To: desired[key],
			})
		}
	}

	return changes
}

// diffCheckConfig compares the two configs on the NORMALIZED EFFECTIVE shape:
// the document's config is put through the same normalization the write path
// applies (normalizeCheckConfig — e.g. HTTP's username/password → basicAuth
// fold), and both sides are then projected through the exporter's own stripper
// so they are compared on exactly what a `secrets: stripped` document can
// carry.
//
// Two consequences worth stating, because they are the difference between a
// plan that converges and one that does not:
//
//   - Non-secret keys replace wholesale (mergePatchConfig drops public keys
//     absent from the patch), so a key on either side alone is a change.
//   - A key the exporter STRIPS cannot be compared — the stored value lives in
//     an encrypted column a dry run must not open. A document that supplies
//     one is therefore reported as a masked change rather than silently
//     called unchanged. An export never carries such a key, so the round trip
//     is unaffected; a hand-written manifest that inlines a password is the
//     case this covers.
func diffCheckConfig(existing *models.Check, current, desired *ExportCheck) []CheckFieldChange {
	if desired.Config == nil {
		return nil
	}

	normalized, err := normalizeCheckConfig(desired.Type, desired.Config)
	if err != nil {
		// A config that cannot be normalized is reported by the validators;
		// diffing the raw map is the honest fallback rather than claiming
		// "unchanged".
		normalized = desired.Config
	}

	hidden := hiddenExportConfigKeys(existing.Type, existing.ConfigPrivateKeys)

	desiredPublic := make(map[string]any, len(normalized))
	changes := make([]CheckFieldChange, 0, 2)

	for key, value := range normalized {
		if _, isHidden := hidden[key]; isHidden {
			changes = append(changes, CheckFieldChange{
				Field: fieldConfigPrefix + key, From: maskedValue, To: maskedValue,
			})

			continue
		}

		desiredPublic[key] = value
	}

	// A server-maintained field the document omits is kept by the write
	// (the dns baseline, spec 2026-10-03-04), so it is no drift either.
	if cfg, ok := configregistry.ParseConfig(checkerdef.CheckType(existing.Type)); ok {
		if preserver, isPreserver := cfg.(checkerdef.AbsentFieldPreserver); isPreserver {
			preserver.PreserveAbsentFields(current.Config, desiredPublic)
		}

		// A server-managed field keeps its stored value whatever the document
		// says (spec 2026-11-14-01), so a value in the document is no drift.
		applyStoredServerManagedFields(serverManagedFields(cfg), current.Config, desiredPublic)
	}

	keys := make(map[string]struct{}, max(len(current.Config), len(desiredPublic)))
	for key := range current.Config {
		keys[key] = struct{}{}
	}
	for key := range desiredPublic {
		keys[key] = struct{}{}
	}

	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)

	for _, key := range ordered {
		stored := canonicalConfigValue(current.Config[key])
		wanted := canonicalConfigValue(desiredPublic[key])

		if stored == wanted {
			continue
		}

		changes = append(changes, CheckFieldChange{
			Field: fieldConfigPrefix + key,
			From:  maskReferences(stored),
			To:    maskReferences(wanted),
		})
	}

	return changes
}

// hiddenExportConfigKeys is the set of config keys the exporter removes for a
// check of this type: the checker's declared secrets, the export-redacted
// fields (spec 2026-09-11-02), and whatever the row already advertises as
// private. Same set stripSecretKeysForExport computes, named so the differ and
// the exporter cannot drift.
func hiddenExportConfigKeys(checkType string, configPrivateKeys *string) map[string]struct{} {
	// One definition shared with the check version snapshot (spec
	// 2026-10-03-06), which strips exactly the same keys.
	return checkversion.HiddenConfigKeys(checkType, configPrivateKeys)
}

// canonicalConfigValue renders a config value so a YAML integer and a JSON
// float that mean the same number compare equal. An absent key renders as the
// empty string, which no JSON value produces.
func canonicalConfigValue(value any) string {
	if value == nil {
		return ""
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}

	return string(encoded)
}

// maskReferences replaces any ${env:…}/${param:…} reference inside a rendered
// value with the mask. A ${var:…} reference is left as is. The reference NAME is not itself a secret, but the
// value it stands for is, and a plan that prints
// `body: "…password=${param:sso-authtest-password}"` next to a real one is one
// copy-paste away from a leak.
func maskReferences(rendered string) string {
	if !strings.Contains(rendered, "${") {
		return rendered
	}

	// Only env/param references stand for a secret. A generated `${var:…}`
	// value is shown in clear: it is what the operator wants to read in a plan.
	return secretref.Pattern.ReplaceAllStringFunc(rendered, func(match string) string {
		if secretref.ContainsSecretRef(match) {
			return maskedValue
		}

		return match
	})
}

// diffDependsOn compares the dependency edges ADDITIVELY, which is what import
// pass 2 does: an edge in the document that the check does not carry (or
// carries with a different kind) is a change; an edge the check has and the
// document omits is not, because the import would not remove it.
func diffDependsOn(current, desired []ExportedDependency) []CheckFieldChange {
	if len(desired) == 0 {
		return nil
	}

	currentKinds := make(map[string]string, len(current))
	for i := range current {
		currentKinds[current[i].ParentSlug] = current[i].Kind
	}

	changes := make([]CheckFieldChange, 0, len(desired))

	for i := range desired {
		want := desired[i].Kind
		if want == "" {
			want = string(models.CheckDependencyKindHard)
		}

		have, present := currentKinds[desired[i].ParentSlug]
		if present && have == want {
			continue
		}

		changes = append(changes, CheckFieldChange{
			Field: "dependsOn." + desired[i].ParentSlug, From: have, To: want,
		})
	}

	sort.SliceStable(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })

	return changes
}

// addSealedSecretsChange reports a document's sealedSecrets (spec 2026-11-10-03
// §4) as a change: it always replaces the stored blob, the export never
// carries one, and the server cannot compare ciphertexts.
func addSealedSecretsChange(add func(field, from, to string), desired *ExportCheck) {
	if desired.SealedSecrets != nil {
		add("sealedSecrets", "", "replaced")
	}
}
