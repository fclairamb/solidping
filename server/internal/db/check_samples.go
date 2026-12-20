package db

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// First-boot samples (spec 2026-12-16-21). Both engines delegate here: every
// query is plain bun, identical on PostgreSQL and SQLite.

// PauseUnavailableSample disables a pending sample that never succeeded, marks
// it unavailable, clears its incident clocks and deletes its jobs, in one
// transaction. The update is guarded (pending, enabled, not deleted), so of two
// concurrent calls only one pauses. Returns whether this call paused it.
func PauseUnavailableSample(ctx context.Context, conn *bun.DB, checkUID string, now time.Time) (bool, error) {
	paused := false

	err := conn.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().
			Model((*models.Check)(nil)).
			Set("enabled = ?", false).
			Set("sample_state = ?", models.SampleStateUnavailable).
			Set("first_failure_at = NULL").
			Set("first_success_since_failure_at = NULL").
			Set("updated_at = ?", now).
			Where("uid = ?", checkUID).
			Where("sample_state = ?", models.SampleStatePending).
			Where("enabled = ?", true).
			Where("deleted_at IS NULL").
			Exec(ctx)
		if err != nil {
			return fmt.Errorf("pause sample: %w", err)
		}

		if affected, _ := res.RowsAffected(); affected == 0 {
			return nil
		}

		if _, err := tx.NewDelete().
			Model((*models.CheckJob)(nil)).
			Where("check_uid = ?", checkUID).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete paused sample jobs: %w", err)
		}

		paused = true

		return nil
	})

	return paused, err
}

// MarkSampleOK turns a pending sample into an ok one after its first
// successful run. Guarded on pending, so it writes once per sample. Returns
// whether this call changed the row.
func MarkSampleOK(ctx context.Context, conn bun.IDB, checkUID string) (bool, error) {
	res, err := conn.NewUpdate().
		Model((*models.Check)(nil)).
		Set("sample_state = ?", models.SampleStateOK).
		Where("uid = ?", checkUID).
		Where("sample_state = ?", models.SampleStatePending).
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("mark sample ok: %w", err)
	}

	affected, _ := res.RowsAffected()

	return affected > 0, nil
}

// ListNeverWorkedSampleUIDs returns the org's checks whose sample_state is
// pending or unavailable, soft-deleted ones included: their results stay out
// of the org-wide availability figure.
func ListNeverWorkedSampleUIDs(ctx context.Context, conn bun.IDB, orgUID string) ([]string, error) {
	uids := []string{}

	err := conn.NewSelect().
		TableExpr("checks").
		ColumnExpr("uid").
		Where("organization_uid = ?", orgUID).
		Where("sample_state IN (?, ?)", models.SampleStatePending, models.SampleStateUnavailable).
		Scan(ctx, &uids)
	if err != nil {
		return nil, fmt.Errorf("list never-worked samples: %w", err)
	}

	return uids, nil
}
