// Package masterkey re-wraps the data keys under the current master key (spec
// 2026-12-20-01). The master key wraps only data keys (one per organization, one
// for the system scope), so rotating it rewrites a handful of parameter rows and
// touches no sealed value.
package masterkey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// advisoryLockKey serializes concurrent rotations on PostgreSQL ("SPMK").
const advisoryLockKey int64 = 0x53504d4b

// UnknownFingerprint is the count bucket of a data key no loaded key opens.
const UnknownFingerprint = "unknown"

// ErrReadBack is returned when a re-wrapped row does not open with the current
// key alone after the commit.
var ErrReadBack = errors.New("re-wrapped data key does not open with the current master key alone")

// Rewrapper re-wraps the stored data keys. DB must be the raw database (the
// sealing decorator is irrelevant: the DEK rows are never sealed).
type Rewrapper struct {
	DB   *bun.DB
	Ring *credentials.KeyRing
}

// Row is one stored wrapped data key.
type Row struct {
	UID     string
	Scope   string // organization UID, or "system"
	Wrapped []byte
}

// Report counts the data keys per wrapping key.
type Report struct {
	// Counts maps a fingerprint (or UnknownFingerprint) to the data keys it wraps.
	Counts map[string]int
	// Total is the number of data keys.
	Total int
	// Pending is the number of data keys not wrapped (with a kid) by the current key.
	Pending int
	// Unknown lists the scopes whose data key no loaded key opens, with the kid they need.
	Unknown []string
}

// rows lists the wrapped data keys, live rows only.
func (r *Rewrapper) rows(ctx context.Context, db bun.IDB) ([]Row, error) {
	var params []*models.Parameter

	err := db.NewSelect().
		Model(&params).
		Where("key IN (?)", bun.List([]string{
			credentials.OrgDEKParameterKey, credentials.OrgDEKPreviousParameterKey,
			credentials.SystemDEKParameterKey, credentials.SystemDEKPreviousParameterKey,
		})).
		Where("deleted_at IS NULL").
		Order("uid ASC").
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list data keys: %w", err)
	}

	out := make([]Row, 0, len(params))

	for _, param := range params {
		scope := "system"
		if param.OrganizationUID != nil {
			scope = *param.OrganizationUID
		}

		// An org row under the system key name (or the reverse) is not a data key.
		if credentials.IsSystemDEKKey(param.Key) != (param.OrganizationUID == nil) {
			continue
		}

		raw, marshalErr := json.Marshal(param.Value)
		if marshalErr != nil {
			return nil, fmt.Errorf("marshal data key %s: %w", scope, marshalErr)
		}

		wrapped, parseErr := credentials.ParseDEKParameterValue(raw)
		if parseErr != nil {
			return nil, fmt.Errorf("data key %s: %w", scope, parseErr)
		}

		out = append(out, Row{UID: param.UID, Scope: scope, Wrapped: wrapped})
	}

	return out, nil
}

// Inspect counts the data keys per wrapping key without changing anything.
func (r *Rewrapper) Inspect(ctx context.Context) (*Report, error) {
	rows, err := r.rows(ctx, r.DB)
	if err != nil {
		return nil, err
	}

	return r.report(rows), nil
}

func (r *Rewrapper) report(rows []Row) *Report {
	report := &Report{Counts: map[string]int{}, Total: len(rows)}
	current := r.Ring.CurrentFingerprint()

	for i := range rows {
		_, opener, err := r.Ring.Unwrap(rows[i].Wrapped)
		if err != nil {
			report.Counts[UnknownFingerprint]++
			report.Pending++
			report.Unknown = append(report.Unknown, fmt.Sprintf("%s: %v", rows[i].Scope, err))

			continue
		}

		report.Counts[opener]++

		if opener != current || !hasKID(rows[i].Wrapped) {
			report.Pending++
		}
	}

	sort.Strings(report.Unknown)

	return report
}

func hasKID(wrapped []byte) bool {
	var env struct {
		KID string `json:"kid"`
	}

	return json.Unmarshal(wrapped, &env) == nil && env.KID != ""
}

// Rewrap re-wraps every data key under the current key, in one transaction, then
// reads each row back and opens it with the current key alone. It returns how
// many rows it rewrote (0 when everything already is under the current key).
func (r *Rewrapper) Rewrap(ctx context.Context) (int, error) {
	if !r.Ring.Enabled() {
		return 0, credentials.ErrDisabled
	}

	rewrapped := 0

	err := r.DB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Two rotations at once leave one set of wrapped rows, not two: the second
		// waits here, then finds nothing left to do.
		if r.DB.Dialect().Name() == dialect.PG {
			if _, lockErr := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(?)", advisoryLockKey); lockErr != nil {
				return fmt.Errorf("advisory lock: %w", lockErr)
			}
		}

		rows, listErr := r.rows(ctx, tx)
		if listErr != nil {
			return listErr
		}

		for i := range rows {
			wrapped, changed, rewrapErr := r.Ring.Rewrap(rows[i].Wrapped)
			if rewrapErr != nil {
				return fmt.Errorf("re-wrap data key %s: %w", rows[i].Scope, rewrapErr)
			}

			if !changed {
				continue
			}

			_, updErr := tx.NewUpdate().
				Model((*models.Parameter)(nil)).
				Set("value = ?", models.ParameterValue(string(wrapped))).
				Set("updated_at = CURRENT_TIMESTAMP").
				Where("uid = ?", rows[i].UID).
				Exec(ctx)
			if updErr != nil {
				return fmt.Errorf("write data key %s: %w", rows[i].Scope, updErr)
			}

			rewrapped++
		}

		return nil
	})
	if err != nil {
		return 0, err
	}

	if err := r.verify(ctx); err != nil {
		return rewrapped, err
	}

	return rewrapped, nil
}

// verify reloads every data key and opens it with the current key alone.
func (r *Rewrapper) verify(ctx context.Context) error {
	rows, err := r.rows(ctx, r.DB)
	if err != nil {
		return fmt.Errorf("read-back: %w", err)
	}

	only := r.Ring.CurrentOnly()

	for i := range rows {
		if _, _, openErr := only.Unwrap(rows[i].Wrapped); openErr != nil {
			return fmt.Errorf("%w: %s: %w", ErrReadBack, rows[i].Scope, openErr)
		}
	}

	return nil
}
