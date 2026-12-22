package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Reconciliation of promoted checks (spec 2026-12-19-03): a thing changed at
// its source updates the owned fields of the check promoted from it, unless a
// person changed that field on the check.

// ReconcileErrorManaged is the reconcile error of a check under config-as-code:
// its manifest owns it, discovery never updates it.
const ReconcileErrorManaged = "managed"

// maxReconcileError is the longest reconcile error stored on a row.
const maxReconcileError = 500

// ownedFieldName is the owned field of the check name.
const ownedFieldName = "name"

// ownedConfigPrefix starts an owned config field: config.<key>.
const ownedConfigPrefix = "config."

// appliedConfigKey is the key of the owned config values in applied.
const appliedConfigKey = "config"

// ErrManagedCheck refuses to update a check under config-as-code.
var ErrManagedCheck = errors.New("the check is managed by config-as-code")

// CheckUpdater is the checks service as reconciliation uses it.
type CheckUpdater interface {
	// NormalizeConfig returns a config as the check service stores it.
	NormalizeConfig(checkType string, config map[string]any) map[string]any
	// UpdateFromDiscovery applies an update to a check with the system
	// change source. It returns ErrManagedCheck for a check under
	// config-as-code, and the validation error of a refused update.
	UpdateFromDiscovery(ctx context.Context, check *models.Check, update *CheckUpdate) error
}

// CheckUpdate is what discovery changes on a promoted check: nil leaves a
// field as it is.
type CheckUpdate struct {
	Name   *string
	Config map[string]any
	// Enabled pauses or resumes a check created automatically (spec
	// 2026-12-22-01).
	Enabled *bool
	// Reason is stored on the version the update records.
	Reason string
}

// listedRow is what the sink knows of a stored row before its upsert.
type listedRow struct {
	UID                string          `bun:"uid"`
	GroupKey           string          `bun:"group_key"`
	ItemKey            string          `bun:"item_key"`
	Name               string          `bun:"name"`
	Config             json.RawMessage `bun:"config"`
	PromotedToCheckUID *string         `bun:"promoted_to_check_uid"`
	DismissedAt        *time.Time      `bun:"dismissed_at"`
	Applied            json.RawMessage `bun:"applied"`
	ReconcileError     *string         `bun:"reconcile_error"`
}

// reconcileCandidate is a promoted row whose suggestion differs from what
// promotion applied.
type reconcileCandidate struct {
	rowUID   string
	checkUID string
	// checkType is the type of the suggested check.
	checkType string
	owned     []string
	// suggested are the owned values the suggester gives now (S).
	suggested map[string]any
	// applied is the applied column of the row (A).
	applied map[string]any
	// changed are the owned fields where S differs from A.
	changed []string
}

// candidateFor compares the suggestion of a row with what promotion applied,
// in memory. Nil when there is nothing to reconcile: the row is not promoted,
// nothing differs, or the last update was refused and the source did not
// change since.
func candidateFor(row *models.DiscoveredCheck, stored *listedRow) *reconcileCandidate {
	if stored == nil || stored.PromotedToCheckUID == nil || stored.DismissedAt != nil || len(stored.Applied) == 0 {
		return nil
	}

	owned := OwnedFields(row.Metadata)
	if len(owned) == 0 {
		return nil
	}

	var applied map[string]any
	if err := json.Unmarshal(stored.Applied, &applied); err != nil || applied == nil {
		return nil
	}

	suggested := ownedValues(owned, row.Name, configMap(row.Config))
	appliedValues := appliedOwned(owned, applied)

	changed := make([]string, 0, len(owned))

	for _, field := range owned {
		if !sameValue(suggested, appliedValues, field) {
			changed = append(changed, field)
		}
	}

	if len(changed) == 0 {
		return nil
	}

	// A refused update is tried again only when the source value changes.
	if stored.ReconcileError != nil {
		previous := ownedValues(owned, stored.Name, configMap(stored.Config))
		if sameValues(previous, suggested, owned) {
			return nil
		}
	}

	return &reconcileCandidate{
		rowUID:    stored.UID,
		checkUID:  *stored.PromotedToCheckUID,
		checkType: row.Type,
		owned:     owned,
		suggested: suggested,
		applied:   applied,
		changed:   changed,
	}
}

// reconcile applies the three-way rule to the candidates of a page: the
// promoted checks are loaded in one query, each check gets at most one update.
// A failure is logged and never fails the page.
func (s *Sink) reconcile(
	ctx context.Context, idb bun.IDB, source *models.Check, candidates []*reconcileCandidate,
) {
	if len(candidates) == 0 || s.Updater == nil {
		return
	}

	uids := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		uids = append(uids, candidate.checkUID)
	}

	var checks []*models.Check
	if err := idb.NewSelect().Model(&checks).
		Where("uid IN (?)", bun.List(uids)).
		Where("organization_uid = ?", source.OrganizationUID).
		Where("deleted_at IS NULL").
		Scan(ctx); err != nil {
		slog.WarnContext(ctx, "Failed to load the promoted checks to reconcile", "source", source.UID, "error", err)

		return
	}

	byUID := make(map[string]*models.Check, len(checks))
	for _, check := range checks {
		byUID[check.UID] = check
	}

	for _, candidate := range candidates {
		check, ok := byUID[candidate.checkUID]
		if !ok {
			// A row that still points to a missing check is skipped.
			continue
		}

		if err := s.reconcileOne(ctx, idb, source, check, candidate); err != nil {
			slog.WarnContext(ctx, "Failed to reconcile a promoted check", "check_uid", check.UID, "error", err)
		}
	}
}

// reconcileOne updates the fields of one check where S differs from A and the
// check still holds A, in one update, then stores the new applied values or
// the reconcile error.
func (s *Sink) reconcileOne(
	ctx context.Context, idb bun.IDB, source *models.Check, check *models.Check, candidate *reconcileCandidate,
) error {
	if candidate.checkType != check.Type && candidate.checkType != checkTypePing {
		// A label turned from http:// to tcp://: the type of a check never
		// changes, and the values of another type mean nothing on it.
		return storeReconcileError(ctx, idb, candidate.rowUID, fmt.Sprintf(
			"the source now asks for a %s check and this one is a %s check: delete it, or give the new one another key",
			candidate.checkType, check.Type))
	}

	current := CheckOwnedValues(check, candidate.owned)
	applied := normalizedApplied(check, candidate.owned, candidate.applied, s.Updater.NormalizeConfig)

	update := make([]string, 0, len(candidate.changed))

	for _, field := range candidate.changed {
		// C ≠ A: a person changed the field, it is left alone for good.
		if sameValue(current, applied, field) {
			update = append(update, field)
		}
	}

	if len(update) == 0 {
		return nil
	}

	var name *string

	config := make(map[string]any, len(check.Config))
	for key, value := range check.Config {
		config[key] = value
	}

	for _, field := range update {
		if field == ownedFieldName {
			value, _ := candidate.suggested[field].(string)
			name = &value

			continue
		}

		key := strings.TrimPrefix(field, ownedConfigPrefix)
		if value, present := candidate.suggested[field]; present {
			config[key] = value
		} else {
			delete(config, key)
		}
	}

	reason := fmt.Sprintf("discovery: %s changed %s", sourceName(source), strings.Join(update, ", "))

	err := s.Updater.UpdateFromDiscovery(ctx, check, &CheckUpdate{Name: name, Config: config, Reason: reason})
	if err != nil {
		message := err.Error()
		if errors.Is(err, ErrManagedCheck) {
			message = ReconcileErrorManaged
		}

		return storeReconcileError(ctx, idb, candidate.rowUID, message)
	}

	return storeApplied(ctx, idb, candidate.rowUID, withApplied(candidate.applied, candidate.suggested, update))
}

// Normalizer returns a config as the check service stores it.
type Normalizer func(checkType string, config map[string]any) map[string]any

// normalizedApplied are the applied values as the check service would store
// them on this check, so a formatting difference is not a hand edit.
func normalizedApplied(
	check *models.Check, owned []string, applied map[string]any, normalize Normalizer,
) map[string]any {
	values := appliedOwned(owned, applied)

	config := make(map[string]any, len(check.Config))
	for key, value := range check.Config {
		config[key] = value
	}

	for _, field := range owned {
		key, isConfig := strings.CutPrefix(field, ownedConfigPrefix)
		if !isConfig {
			continue
		}

		if value, present := values[field]; present {
			config[key] = value
		} else {
			delete(config, key)
		}
	}

	normalized := normalize(check.Type, config)

	out := make(map[string]any, len(values))

	for _, field := range owned {
		key, isConfig := strings.CutPrefix(field, ownedConfigPrefix)
		if !isConfig {
			if value, present := values[field]; present {
				out[field] = value
			}

			continue
		}

		if value, present := normalized[key]; present {
			out[field] = value
		}
	}

	return out
}

// HandEdited lists the owned fields a person changed on a promoted check: the
// ones where the check no longer holds what discovery applied.
func HandEdited(check *models.Check, owned []string, applied map[string]any, normalize Normalizer) []string {
	if len(owned) == 0 || applied == nil {
		return nil
	}

	values := normalizedApplied(check, owned, applied, normalize)
	current := CheckOwnedValues(check, owned)

	var edited []string

	for _, field := range owned {
		if !sameValue(current, values, field) {
			edited = append(edited, field)
		}
	}

	return edited
}

// CheckOwnedValues reads the owned fields of a check.
func CheckOwnedValues(check *models.Check, owned []string) map[string]any {
	name := ""
	if check.Name != nil {
		name = *check.Name
	}

	return ownedValues(owned, name, check.Config)
}

// ownedValues picks the owned fields out of a name and a config. An absent
// config key stays absent.
func ownedValues(owned []string, name string, config map[string]any) map[string]any {
	out := make(map[string]any, len(owned))

	for _, field := range owned {
		if field == ownedFieldName {
			out[field] = name

			continue
		}

		if key, ok := strings.CutPrefix(field, ownedConfigPrefix); ok {
			if value, present := config[key]; present {
				out[field] = value
			}
		}
	}

	return out
}

// appliedOwned reads the owned fields of an applied column:
// {"name": ..., "config": {...}}.
func appliedOwned(owned []string, applied map[string]any) map[string]any {
	config, _ := applied[appliedConfigKey].(map[string]any)
	name, hasName := applied[ownedFieldName].(string)

	out := ownedValues(owned, name, config)
	if !hasName {
		delete(out, ownedFieldName)
	}

	return out
}

// withApplied is the applied column after an update: A = S for the updated
// fields, A kept for the others.
func withApplied(applied, suggested map[string]any, updated []string) map[string]any {
	out := make(map[string]any, len(applied))
	for key, value := range applied {
		out[key] = value
	}

	config := map[string]any{}
	if previous, ok := applied[appliedConfigKey].(map[string]any); ok {
		for key, value := range previous {
			config[key] = value
		}
	}

	for _, field := range updated {
		if field == ownedFieldName {
			out[ownedFieldName] = suggested[field]

			continue
		}

		key := strings.TrimPrefix(field, ownedConfigPrefix)
		if value, present := suggested[field]; present {
			config[key] = value
		} else {
			delete(config, key)
		}
	}

	out[appliedConfigKey] = config

	return out
}

// sameValue compares one field of two value sets after a JSON round trip, so
// 8080 and 8080.0 are the same. An absent field equals only an absent field.
func sameValue(left, right map[string]any, field string) bool {
	leftValue, leftOK := left[field]
	rightValue, rightOK := right[field]

	if leftOK != rightOK {
		return false
	}

	if !leftOK {
		return true
	}

	return canonical(leftValue) == canonical(rightValue)
}

// sameValues compares every owned field of two value sets.
func sameValues(left, right map[string]any, owned []string) bool {
	for _, field := range owned {
		if !sameValue(left, right, field) {
			return false
		}
	}

	return true
}

// canonical is the JSON form of a value, with sorted object keys.
func canonical(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}

	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return string(raw)
	}

	out, err := json.Marshal(decoded)
	if err != nil {
		return string(raw)
	}

	return string(out)
}

// configMap decodes a stored config, empty when it is not an object.
func configMap(raw json.RawMessage) map[string]any {
	config := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &config)
	}

	return config
}

// sourceName is the name of a check, its slug or uid when it has none.
func sourceName(check *models.Check) string {
	switch {
	case check.Name != nil && *check.Name != "":
		return *check.Name
	case check.Slug != nil && *check.Slug != "":
		return *check.Slug
	default:
		return check.UID
	}
}

// storeApplied stores the applied values after an update and clears the
// reconcile error.
func storeApplied(ctx context.Context, idb bun.IDB, rowUID string, applied map[string]any) error {
	raw, err := json.Marshal(applied)
	if err != nil {
		return fmt.Errorf("encode applied values: %w", err)
	}

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("applied = ?", string(raw)).
		Set("reconcile_error = NULL").
		Set("updated_at = ?", time.Now().UTC()).
		Where("uid = ?", rowUID).
		Exec(ctx); err != nil {
		return fmt.Errorf("store applied values: %w", err)
	}

	return nil
}

// clipError cuts a message to what a row stores.
func clipError(message string) string {
	if runes := []rune(message); len(runes) > maxReconcileError {
		return string(runes[:maxReconcileError])
	}

	return message
}

// storeReconcileError keeps why an update was refused, applied unchanged.
func storeReconcileError(ctx context.Context, idb bun.IDB, rowUID, message string) error {
	message = clipError(message)

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("reconcile_error = ?", message).
		Set("updated_at = ?", time.Now().UTC()).
		Where("uid = ?", rowUID).
		Exec(ctx); err != nil {
		return fmt.Errorf("store the reconcile error: %w", err)
	}

	return nil
}
