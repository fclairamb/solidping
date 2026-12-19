package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// DefaultInventoryCap is how many active (live, unpromoted) discovered checks
// an organization may hold: past it, a scan chunk or a new row of a listing is
// refused, so a dishonest agent or target cannot flood the database.
const DefaultInventoryCap = 20_000

// FindingSuggester turns a finding into suggested checks. It runs on the
// server only: an agent never authors a check config (spec 2026-10-22-04).
// Facts are untrusted, from the target as much as from an agent: a suggester
// validates what enters a config and drops the rest. An empty answer refuses
// the finding.
type FindingSuggester interface {
	Suggest(source *models.Check, region string, finding checkerdef.Finding) []SuggestedCheck
}

// SuggesterFunc adapts a function to FindingSuggester.
type SuggesterFunc func(source *models.Check, region string, finding checkerdef.Finding) []SuggestedCheck

// Suggest implements FindingSuggester.
func (f SuggesterFunc) Suggest(source *models.Check, region string, finding checkerdef.Finding) []SuggestedCheck {
	return f(source, region, finding)
}

//nolint:gochecknoglobals // the process-wide suggester registry, filled at init
var (
	suggestersMu sync.RWMutex
	suggesters   = map[checkerdef.CheckType]FindingSuggester{}
)

// RegisterSuggester registers (or replaces) the suggester of a check type.
func RegisterSuggester(checkType checkerdef.CheckType, suggester FindingSuggester) {
	suggestersMu.Lock()
	defer suggestersMu.Unlock()

	suggesters[checkType] = suggester
}

// SuggesterFor returns the suggester of a check type.
func SuggesterFor(checkType checkerdef.CheckType) (FindingSuggester, bool) {
	suggestersMu.RLock()
	defer suggestersMu.RUnlock()

	suggester, ok := suggesters[checkType]

	return suggester, ok
}

// SuggesterTypes lists the check types with a suggester, sorted.
func SuggesterTypes() []checkerdef.CheckType {
	suggestersMu.RLock()
	defer suggestersMu.RUnlock()

	out := make([]checkerdef.CheckType, 0, len(suggesters))
	for checkType := range suggesters {
		out = append(out, checkType)
	}

	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })

	return out
}

// SourceFor is the discovery source a check type's findings are stored under.
func SourceFor(checkType checkerdef.CheckType) models.DiscoverySource {
	if checkType == checkerdef.CheckTypeDocker {
		return models.DiscoverySourceContainer
	}

	return models.DiscoverySource(checkType)
}

// Errors of the sink.
var (
	// ErrPageRejected is a page refused whole: nothing of it was stored.
	ErrPageRejected = errors.New("page of findings rejected")
	// ErrNoSuggester means no suggester is registered for the source type.
	ErrNoSuggester = errors.New("no suggester for this check type")
)

// RecordOutcome is what recording a page did.
type RecordOutcome struct {
	// Suggested is how many suggested checks were upserted.
	Suggested int
	// Skipped is how many findings the suggester refused.
	Skipped int
	// InventoryFull is set when a new row was refused by the inventory cap.
	InventoryFull bool
}

// Sink records the findings of listings (spec 2026-12-19-02). The same code
// runs for the in-process worker and for an agent.
type Sink struct {
	// InventoryCap is the most active rows an organization may hold.
	InventoryCap int
	// Updater reconciles the checks promoted from the rows (spec
	// 2026-12-19-03). Nil: promoted checks are not reconciled.
	Updater CheckUpdater
}

// NewSink returns a sink with the default inventory cap.
func NewSink() *Sink {
	return &Sink{InventoryCap: DefaultInventoryCap}
}

// RecordFindings validates a page, runs the suggester of the source type on
// each finding and upserts each suggested check on the identity of the source
// (source check, region, group, item). An invalid page is refused whole with
// ErrPageRejected and stores nothing. It never touches dismissed_at or
// promoted_to_check_uid. A promoted row whose suggestion differs from what
// promotion applied reconciles its check (spec 2026-12-19-03).
func (s *Sink) RecordFindings(
	ctx context.Context, idb bun.IDB, source *models.Check, region string, items []checkerdef.Finding,
) (RecordOutcome, error) {
	var outcome RecordOutcome

	if err := checkerdef.ValidateFindings(items); err != nil {
		return outcome, fmt.Errorf("%w: %w", ErrPageRejected, err)
	}

	suggester, ok := SuggesterFor(checkerdef.CheckType(source.Type))
	if !ok {
		return outcome, fmt.Errorf("%w: %s", ErrNoSuggester, source.Type)
	}

	rows := make([]*models.DiscoveredCheck, 0, len(items))

	for i := range items {
		finding := items[i]
		suggested := suggester.Suggest(source, region, finding)
		if len(suggested) == 0 {
			outcome.Skipped++

			continue
		}

		for i := range suggested {
			rows = append(rows, rowFor(source, region, finding, &suggested[i]))
		}
	}

	allowed, stored, err := s.allowNew(ctx, idb, source, region, rows)
	if err != nil {
		return outcome, err
	}

	_, isPG := idb.Dialect().(*pgdialect.Dialect)

	var candidates []*reconcileCandidate

	for _, row := range rows {
		key := row.GroupKey + "\x00" + row.ItemKey
		if !allowed[key] {
			outcome.InventoryFull = true

			continue
		}

		if err := upsertListed(ctx, idb, row, isPG); err != nil {
			return outcome, err
		}

		outcome.Suggested++

		if candidate := candidateFor(row, stored[key]); candidate != nil {
			candidates = append(candidates, candidate)
		}
	}

	s.reconcile(ctx, idb, source, candidates)

	return outcome, nil
}

// rowFor builds the row of one suggested check of a finding.
func rowFor(
	source *models.Check, region string, finding checkerdef.Finding, suggested *SuggestedCheck,
) *models.DiscoveredCheck {
	itemKey := suggested.ItemKey
	if itemKey == "" {
		itemKey = suggested.Slug
	}

	label := finding.Label
	if label == "" {
		label = finding.Key
	}

	row := models.NewDiscoveredCheck(
		source.OrganizationUID, "", SourceFor(checkerdef.CheckType(source.Type)),
		finding.Key, label, suggested.Name, suggested.Slug, suggested.Type,
		suggested.Config, withOwned(suggested.Metadata, suggested.Owned), region,
	)
	row.SourceCheckUID = &source.UID
	row.ItemKey = itemKey

	relation := suggested.Relation
	if relation == "" {
		relation = models.DiscoveryRelationAutonomous
	}

	row.Relation = &relation

	now := time.Now().UTC()
	row.LastSeenAt = &now
	row.DiscoveredAt, row.CreatedAt, row.UpdatedAt = now, now, now

	return row
}

// MetadataKeyOwned is the metadata key of a listed row naming the fields
// discovery owns on the check it is promoted to.
const MetadataKeyOwned = "owned"

// withOwned adds the owned fields of a suggested check to its metadata.
func withOwned(meta json.RawMessage, owned []string) json.RawMessage {
	if len(owned) == 0 {
		return meta
	}

	obj := map[string]any{}
	if len(meta) > 0 {
		_ = json.Unmarshal(meta, &obj)
	}

	obj[MetadataKeyOwned] = owned

	return mustJSON(obj)
}

// OwnedFields reads the owned fields of a row's metadata.
func OwnedFields(meta json.RawMessage) []string {
	var obj struct {
		Owned []string `json:"owned"`
	}

	if len(meta) == 0 || json.Unmarshal(meta, &obj) != nil {
		return nil
	}

	return obj.Owned
}

// allowNew decides which rows may be written: every row that exists already,
// and new rows while the organization stays under the inventory cap. It also
// returns the stored rows, by group and item, for the reconciliation.
func (s *Sink) allowNew(
	ctx context.Context, idb bun.IDB, source *models.Check, region string, rows []*models.DiscoveredCheck,
) (map[string]bool, map[string]*listedRow, error) {
	allowed := make(map[string]bool, len(rows))
	if len(rows) == 0 {
		return allowed, nil, nil
	}

	groups := make([]string, 0, len(rows))
	for _, row := range rows {
		groups = append(groups, row.GroupKey)
	}

	var existing []listedRow

	if err := idb.NewSelect().TableExpr("discovered_checks").
		Column("uid", "group_key", "item_key", "name", "config", "promoted_to_check_uid", "dismissed_at",
			"applied", "reconcile_error").
		Where("source_check_uid = ?", source.UID).
		Where("region = ?", region).
		Where("group_key IN (?)", bun.List(groups)).
		Where("deleted_at IS NULL").
		Scan(ctx, &existing); err != nil {
		return nil, nil, fmt.Errorf("load listed rows: %w", err)
	}

	stored := make(map[string]*listedRow, len(existing))

	for i := range existing {
		row := &existing[i]
		key := row.GroupKey + "\x00" + row.ItemKey
		allowed[key] = true
		stored[key] = row
	}

	active, err := idb.NewSelect().TableExpr("discovered_checks").
		Where("organization_uid = ?", source.OrganizationUID).
		Where("deleted_at IS NULL").
		Where("promoted_to_check_uid IS NULL").
		Count(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("count discovered checks: %w", err)
	}

	room := s.InventoryCap - active

	for _, row := range rows {
		key := row.GroupKey + "\x00" + row.ItemKey
		if allowed[key] {
			continue
		}

		if room > 0 {
			allowed[key] = true
			room--
		}
	}

	return allowed, stored, nil
}

// upsertListed upserts one row on the check identity index.
func upsertListed(ctx context.Context, idb bun.IDB, row *models.DiscoveredCheck, isPG bool) error {
	excluded := "excluded"
	if isPG {
		excluded = "EXCLUDED"
	}

	_, err := idb.NewInsert().Model(row).
		On("CONFLICT (source_check_uid, region, group_key, item_key) " +
			"WHERE source_check_uid IS NOT NULL AND deleted_at IS NULL DO UPDATE").
		Set("group_label = " + excluded + ".group_label").
		Set("name = " + excluded + ".name").
		Set("slug = " + excluded + ".slug").
		Set("type = " + excluded + ".type").
		Set("config = " + excluded + ".config").
		Set("metadata = " + excluded + ".metadata").
		Set("relation = " + excluded + ".relation").
		Set("last_seen_at = " + excluded + ".last_seen_at").
		Set("missed_listings = 0").
		Set("missing_since = NULL").
		Set("gone_at = NULL").
		Set("updated_at = " + excluded + ".updated_at").
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("upsert listed check: %w", err)
	}

	return nil
}

// CountMisses closes a complete listing that is not manual: every live row of
// the source and region not seen since the listing started counts one more
// miss. A promoted row reaching goneAfter is flagged gone, an unpromoted and
// undismissed one is removed, a dismissed one stays so its dismissal is
// remembered.
func CountMisses(
	ctx context.Context, idb bun.IDB, sourceUID, region string, since time.Time, goneAfter int,
) (int64, error) {
	now := time.Now().UTC()

	res, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("missed_listings = missed_listings + 1").
		Set("missing_since = coalesce(missing_since, ?)", now).
		Set("gone_at = CASE WHEN promoted_to_check_uid IS NOT NULL AND missed_listings + 1 >= ? "+
			"THEN coalesce(gone_at, ?) ELSE gone_at END", goneAfter, now).
		Set("deleted_at = CASE WHEN promoted_to_check_uid IS NULL AND dismissed_at IS NULL "+
			"AND missed_listings + 1 >= ? THEN ? ELSE deleted_at END", goneAfter, now).
		Set("updated_at = ?", now).
		Where("source_check_uid = ?", sourceUID).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Where("last_seen_at < ?", since.UTC()).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("count missed listings: %w", err)
	}

	n, _ := res.RowsAffected()

	return n, nil
}

// TouchListed marks every live row of the source and region as seen now: the
// shortcut of a listing identical to the last one.
func TouchListed(ctx context.Context, idb bun.IDB, sourceUID, region string) error {
	now := time.Now().UTC()

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("last_seen_at = ?", now).
		Set("updated_at = ?", now).
		Where("source_check_uid = ?", sourceUID).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Exec(ctx); err != nil {
		return fmt.Errorf("touch listed checks: %w", err)
	}

	return nil
}

// HasMissing reports whether a live row of the source and region has missed a
// listing.
func HasMissing(ctx context.Context, idb bun.IDB, sourceUID, region string) (bool, error) {
	exists, err := idb.NewSelect().TableExpr("discovered_checks").
		Where("source_check_uid = ?", sourceUID).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Where("missed_listings > 0").
		Exists(ctx)
	if err != nil {
		return false, fmt.Errorf("look for missing rows: %w", err)
	}

	return exists, nil
}

// CountSeen counts the things (groups) of the source and region seen since a
// listing started.
func CountSeen(ctx context.Context, idb bun.IDB, sourceUID, region string, since time.Time) (int, error) {
	var count int

	if err := idb.NewSelect().TableExpr("discovered_checks").
		ColumnExpr("count(DISTINCT group_key)").
		Where("source_check_uid = ?", sourceUID).
		Where("region = ?", region).
		Where("deleted_at IS NULL").
		Where("last_seen_at >= ?", since.UTC()).
		Scan(ctx, &count); err != nil {
		return 0, fmt.Errorf("count listed things: %w", err)
	}

	return count, nil
}

// PageHash is the hash of a page of findings, to recognize a listing identical
// to the last one.
func PageHash(items []checkerdef.Finding) string {
	raw, err := json.Marshal(items)
	if err != nil {
		return ""
	}

	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:])
}

// ReleaseSource is the lifecycle of a source whose discovery was turned off
// (spec 2026-12-19-02, section 12): its unpromoted and undismissed rows are
// soft-deleted, and the gone flag, the miss count and the reconcile error of
// its promoted rows are cleared. Promoted checks keep their dependency, dismissed rows stay.
func ReleaseSource(ctx context.Context, idb bun.IDB, sourceUID string) error {
	now := time.Now().UTC()

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("deleted_at = ?", now).
		Set("updated_at = ?", now).
		Where("source_check_uid = ?", sourceUID).
		Where("deleted_at IS NULL").
		Where("promoted_to_check_uid IS NULL").
		Where("dismissed_at IS NULL").
		Exec(ctx); err != nil {
		return fmt.Errorf("remove the suggestions of a source: %w", err)
	}

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("gone_at = NULL").
		Set("missing_since = NULL").
		Set("missed_listings = 0").
		Set("reconcile_error = NULL").
		Set("updated_at = ?", now).
		Where("source_check_uid = ?", sourceUID).
		Where("deleted_at IS NULL").
		Where("promoted_to_check_uid IS NOT NULL").
		Exec(ctx); err != nil {
		return fmt.Errorf("clear the gone flags of a source: %w", err)
	}

	return nil
}

// DeleteSource soft-deletes every row of a deleted source check.
func DeleteSource(ctx context.Context, idb bun.IDB, sourceUID string) error {
	now := time.Now().UTC()

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("deleted_at = ?", now).
		Set("updated_at = ?", now).
		Where("source_check_uid = ?", sourceUID).
		Where("deleted_at IS NULL").
		Exec(ctx); err != nil {
		return fmt.Errorf("remove the rows of a deleted source: %w", err)
	}

	return nil
}

// ForgetPromoted is the lifecycle of a deleted promoted check: its row becomes
// dismissed and forgets the check, so the thing is not suggested again until
// someone restores it.
func ForgetPromoted(ctx context.Context, idb bun.IDB, checkUID string) error {
	now := time.Now().UTC()

	if _, err := idb.NewUpdate().TableExpr("discovered_checks").
		Set("promoted_to_check_uid = NULL").
		Set("dismissed_at = coalesce(dismissed_at, ?)", now).
		Set("gone_at = NULL").
		Set("updated_at = ?", now).
		Where("promoted_to_check_uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Exec(ctx); err != nil {
		return fmt.Errorf("forget a deleted promoted check: %w", err)
	}

	return nil
}
