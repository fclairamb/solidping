// Package datakey rotates the data keys (spec 2026-12-20-04): it generates a new
// data key for a scope (an organization, or the system) and re-encrypts every
// sealed value of that scope under it, so a data key that leaked together with a
// database dump no longer opens the current database.
//
// The run is resumable and idempotent. The old data key is kept, wrapped, as the
// scope's previous key (`encryption.dek.previous`) until a verification pass
// finds no sealed value that still needs it; then it is deleted.
package datakey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// advisoryLockKey serializes concurrent rotations on PostgreSQL ("SPDK").
const advisoryLockKey int64 = 0x5350444b

// defaultBatchSize is how many rows one transaction re-encrypts.
const defaultBatchSize = 200

// Errors of a rotation.
var (
	// ErrNoDataKey marks a scope that has no data key: nothing was ever sealed in it.
	ErrNoDataKey = errors.New("the scope has no data key, nothing is sealed in it")
	// ErrStillInUse marks a previous data key a sealed value still needs.
	ErrStillInUse = errors.New("a sealed value is still under the previous data key")
	// ErrDisabled marks a rotation without a master key.
	ErrDisabled = credentials.ErrDisabled
)

// Options tune a rotation.
type Options struct {
	// BatchSize is the rows re-encrypted per transaction (default 200).
	BatchSize int
	// Settle is how long to wait between the first pass and the verification:
	// the time other processes need to reload the new data key
	// (credentials.DEKCacheTTL); anything they sealed under the old key in the
	// meantime is re-encrypted by a second pass. Zero skips the wait.
	Settle time.Duration
	// AfterBatch is called after each committed batch; an error aborts the run
	// (the tests use it to kill a rotation between batches).
	AfterBatch func(kind string, rows int) error
}

// Result is what a rotation did for one scope.
type Result struct {
	Scope string
	// Resumed is true when an unfinished rotation was continued.
	Resumed bool
	// OldID and NewID are the ids (`dkid`) of the previous and the current data key.
	OldID, NewID string
	// Reencrypted counts the values re-encrypted, per location.
	Reencrypted map[string]int
	// PreviousDeleted is true when the previous key was deleted.
	PreviousDeleted bool
}

// Total is the number of re-encrypted values.
func (r *Result) Total() int {
	total := 0
	for _, n := range r.Reencrypted {
		total += n
	}

	return total
}

// Rotator rotates data keys. DB must be the raw database.
type Rotator struct {
	DB   *bun.DB
	Ring *credentials.KeyRing
	Opts Options

	// beforeVerify runs between the re-encryption passes and the verification
	// (a test hook: a process that writes under the old key at that moment).
	beforeVerify func()
}

// OrgScopes lists the organizations that have a data key.
func (r *Rotator) OrgScopes(ctx context.Context) ([]Scope, error) {
	var rows []struct {
		UID  string `bun:"uid"`
		Slug string `bun:"slug"`
	}

	err := r.DB.NewRaw("SELECT CAST(o.uid AS TEXT) AS uid, o.slug AS slug FROM organizations o"+
		" WHERE EXISTS (SELECT 1 FROM parameters p WHERE p.organization_uid = o.uid"+
		" AND p.key = ? AND p.deleted_at IS NULL) ORDER BY o.slug", credentials.OrgDEKParameterKey).
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("list organizations with a data key: %w", err)
	}

	out := make([]Scope, 0, len(rows))
	for index := range rows {
		out = append(out, Scope{OrgUID: rows[index].UID, Name: rows[index].Slug})
	}

	return out, nil
}

func (r *Rotator) batchSize() int {
	if r.Opts.BatchSize > 0 {
		return r.Opts.BatchSize
	}

	return defaultBatchSize
}

// keys are the parameter keys holding a scope's current and previous data key.
func keys(scope Scope) (string, string) {
	if scope.System() {
		return credentials.SystemDEKParameterKey, credentials.SystemDEKPreviousParameterKey
	}

	return credentials.OrgDEKParameterKey, credentials.OrgDEKPreviousParameterKey
}

// Rotate rotates the data key of one scope and re-encrypts its sealed values.
func (r *Rotator) Rotate(ctx context.Context, scope Scope) (*Result, error) {
	if !r.Ring.Enabled() {
		return nil, ErrDisabled
	}

	if scope.Name == "" {
		scope.Name = "system"
		if !scope.System() {
			scope.Name = scope.OrgUID
		}
	}

	release, err := r.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	set, result, err := r.begin(ctx, scope)
	if err != nil {
		return nil, err
	}

	slog.InfoContext(ctx, "rotating the data key", "scope", scope.Name, "resumed", result.Resumed,
		"newId", result.NewID, "oldId", result.OldID)

	for _, loc := range For(scope) {
		count, walkErr := r.walk(ctx, loc, scope, set, false)
		if walkErr != nil {
			return result, walkErr
		}

		result.Reencrypted[loc.Kind] += count
	}

	if r.Opts.Settle > 0 {
		select {
		case <-ctx.Done():
			return result, fmt.Errorf("wait for the other processes to reload the data key: %w", ctx.Err())
		case <-time.After(r.Opts.Settle):
		}
	}

	// Second pass: values sealed under the old key by a process that had not
	// reloaded the new one yet.
	if err := r.finish(ctx, scope, set, result); err != nil {
		return result, err
	}

	return result, nil
}

// finish re-encrypts what is left under the previous key, verifies that nothing
// needs it, and deletes it.
func (r *Rotator) finish(ctx context.Context, scope Scope, set *credentials.DEKSet, result *Result) error {
	for _, loc := range For(scope) {
		count, err := r.walk(ctx, loc, scope, set, false)
		if err != nil {
			return err
		}

		result.Reencrypted[loc.Kind] += count
	}

	if r.beforeVerify != nil {
		r.beforeVerify()
	}

	for _, loc := range For(scope) {
		left, err := r.walk(ctx, loc, scope, set, true)
		if err != nil {
			return err
		}

		if left > 0 {
			return fmt.Errorf("%w: %d value(s) in %s; the previous data key is kept, run the command again",
				ErrStillInUse, left, loc.Kind)
		}
	}

	_, previousKey := keys(scope)

	del := r.DB.NewDelete().Model((*models.Parameter)(nil)).Where("key = ?", previousKey).ForceDelete()

	if scope.System() {
		del = del.Where("organization_uid IS NULL")
	} else {
		del = del.Where("organization_uid = ?", scope.OrgUID)
	}

	if _, err := del.Exec(ctx); err != nil {
		return fmt.Errorf("delete the previous data key: %w", err)
	}

	result.PreviousDeleted = true

	return nil
}

// lock serializes rotations on PostgreSQL for the whole run.
func (r *Rotator) lock(ctx context.Context) (func(), error) {
	if r.DB.Dialect().Name() != dialect.PG {
		return func() {}, nil
	}

	conn, err := r.DB.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire a connection: %w", err)
	}

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(?)", advisoryLockKey); err != nil {
		_ = conn.Close()

		return nil, fmt.Errorf("advisory lock: %w", err)
	}

	return func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(?)", advisoryLockKey)
		_ = conn.Close()
	}, nil
}

// dekRow is a stored wrapped data key.
type dekRow struct {
	uid     string
	wrapped []byte
}

func loadRow(ctx context.Context, db bun.IDB, scope Scope, key string) (*dekRow, error) {
	var params []*models.Parameter

	query := db.NewSelect().Model(&params).Where("key = ?", key).Where("deleted_at IS NULL")

	if scope.System() {
		query = query.Where("organization_uid IS NULL")
	} else {
		query = query.Where("organization_uid = ?", scope.OrgUID)
	}

	if err := query.Limit(1).Scan(ctx); err != nil {
		return nil, fmt.Errorf("read %s: %w", key, err)
	}

	if len(params) == 0 {
		return nil, nil //nolint:nilnil // absent row
	}

	raw, err := json.Marshal(params[0].Value)
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", key, err)
	}

	wrapped, err := credentials.ParseDEKParameterValue(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}

	return &dekRow{uid: params[0].UID, wrapped: wrapped}, nil
}

// begin starts a rotation, or resumes an unfinished one: one transaction moves
// the current key to the previous slot and stores a new current key.
func (r *Rotator) begin(ctx context.Context, scope Scope) (*credentials.DEKSet, *Result, error) {
	var (
		set    *credentials.DEKSet
		result = &Result{Scope: scope.Name, Reencrypted: map[string]int{}}
	)

	currentKey, previousKey := keys(scope)

	err := r.DB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		current, err := loadRow(ctx, tx, scope, currentKey)
		if err != nil {
			return err
		}

		if current == nil {
			return ErrNoDataKey
		}

		currentDEK, err := r.Ring.UnwrapDEK(current.wrapped)
		if err != nil {
			return fmt.Errorf("open the current data key: %w", err)
		}

		previous, err := loadRow(ctx, tx, scope, previousKey)
		if err != nil {
			return err
		}

		if previous != nil {
			previousDEK, openErr := r.Ring.UnwrapDEK(previous.wrapped)
			if openErr != nil {
				return fmt.Errorf("open the previous data key: %w", openErr)
			}

			set = credentials.NewDEKSet(currentDEK, previousDEK)
			result.Resumed = true
			result.OldID, result.NewID = set.PreviousID(), set.CurrentID()

			return nil
		}

		newDEK, err := credentials.GenerateDEK()
		if err != nil {
			return fmt.Errorf("generate the data key: %w", err)
		}

		oldWrapped, err := r.Ring.WrapDEK(currentDEK)
		if err != nil {
			return fmt.Errorf("wrap the previous data key: %w", err)
		}

		newWrapped, err := r.Ring.WrapDEK(newDEK)
		if err != nil {
			return fmt.Errorf("wrap the new data key: %w", err)
		}

		if insertErr := insertPrevious(ctx, tx, scope, previousKey, oldWrapped); insertErr != nil {
			return insertErr
		}

		_, err = tx.NewUpdate().
			Model((*models.Parameter)(nil)).
			Set("value = ?", models.ParameterValue(string(newWrapped))).
			Set("updated_at = CURRENT_TIMESTAMP").
			Where("uid = ?", current.uid).
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("store the new data key: %w", err)
		}

		set = credentials.NewDEKSet(newDEK, currentDEK)
		result.OldID, result.NewID = set.PreviousID(), set.CurrentID()

		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	return set, result, nil
}

func insertPrevious(ctx context.Context, tx bun.Tx, scope Scope, key string, wrapped []byte) error {
	secret := true
	now := time.Now()
	param := &models.Parameter{
		UID:       uuid.New().String(),
		Key:       key,
		Value:     models.ParameterValue(string(wrapped)),
		Secret:    &secret,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if !scope.System() {
		orgUID := scope.OrgUID
		param.OrganizationUID = &orgUID
	}

	if _, err := tx.NewInsert().Model(param).Exec(ctx); err != nil {
		return fmt.Errorf("store the previous data key: %w", err)
	}

	return nil
}

// pending is a value to write back.
type pending struct {
	it    item
	value string
}

// walk re-encrypts (or, with dryRun, only counts) the values of one location
// that are not under the current data key. It returns how many.
func (r *Rotator) walk(
	ctx context.Context, loc *Location, scope Scope, set *credentials.DEKSet, dryRun bool,
) (int, error) {
	total, after := 0, ""

	for {
		items, err := loc.source.list(ctx, r.DB, scope, after, r.batchSize())
		if err != nil {
			return total, err
		}

		if len(items) == 0 {
			return total, nil
		}

		after = items[len(items)-1].ID

		updates, err := resealItems(loc, items, set)
		if err != nil {
			return total, err
		}

		total += len(updates)

		if dryRun || len(updates) == 0 {
			continue
		}

		if err := r.writeBatch(ctx, loc, updates); err != nil {
			return total, err
		}
	}
}

// resealItems re-encrypts the values of a batch and returns those that changed.
func resealItems(loc *Location, items []item, set *credentials.DEKSet) ([]pending, error) {
	rewrite := loc.rewrite
	if rewrite == nil {
		rewrite = rewriteValue
	}

	var updates []pending

	for index := range items {
		value, changed, err := rewrite(items[index].Value, set.Reseal)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", loc.Kind, items[index].ID, err)
		}

		if changed {
			updates = append(updates, pending{it: items[index], value: value})
		}
	}

	return updates, nil
}

// writeBatch stores a batch in one transaction, then calls the AfterBatch hook.
func (r *Rotator) writeBatch(ctx context.Context, loc *Location, updates []pending) error {
	err := r.DB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for index := range updates {
			if err := loc.source.write(ctx, tx, updates[index].it, updates[index].value); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	if r.Opts.AfterBatch != nil {
		return r.Opts.AfterBatch(loc.Kind, len(updates))
	}

	return nil
}
