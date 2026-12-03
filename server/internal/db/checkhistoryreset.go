package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Check history reset (issue #1211). Both engines delegate here: every query
// is plain bun, identical on PostgreSQL and SQLite.

// maxEffectiveDateSteps bounds the loop that moves the reset date to the end
// of the bucket it falls in. The tiers do not overlap (raw, hour, day, month),
// so one step per tier is enough; the bound only guards against a corrupt row.
const maxEffectiveDateSteps = 8

// resetHistoryChunk is the largest IN list a reset statement carries, well
// under SQLite's bound parameter limit.
const resetHistoryChunk = 500

// errHistoryResetDryRun rolls back the transaction of a dry run.
var errHistoryResetDryRun = errors.New("history reset dry run")

// ResetCheckHistory deletes the history of check checkUID before `before`, in
// one transaction:
//
//   - the result rows, raw and aggregated, that start before the effective
//     date. The effective date is `before`, moved to the end of any aggregated
//     bucket it falls inside: a bucket cannot be split.
//   - the incidents of the check resolved before the effective date (soft
//     delete), with their status page publications and the status updates
//     threaded under them (soft delete), and the timeline events of those
//     incidents. An incident still open, or resolved after the date, stays.
//
// The current status of the check is not touched. With dryRun the counts and
// the effective date are computed and everything is rolled back.
func ResetCheckHistory(
	ctx context.Context, bunDB *bun.DB, orgUID, checkUID string, before time.Time, dryRun bool,
) (*models.CheckHistoryReset, error) {
	var outcome *models.CheckHistoryReset

	err := bunDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var txErr error

		outcome, txErr = resetCheckHistoryTx(ctx, tx, orgUID, checkUID, before.UTC())
		if txErr != nil {
			return txErr
		}

		if dryRun {
			return errHistoryResetDryRun
		}

		return nil
	})
	if err != nil && !errors.Is(err, errHistoryResetDryRun) {
		return nil, err
	}

	return outcome, nil
}

func resetCheckHistoryTx(
	ctx context.Context, tx bun.Tx, orgUID, checkUID string, before time.Time,
) (*models.CheckHistoryReset, error) {
	effective, err := effectiveResetDate(ctx, tx, orgUID, checkUID, before)
	if err != nil {
		return nil, err
	}

	outcome := &models.CheckHistoryReset{EffectiveBefore: effective}

	outcome.Buckets, err = resetBuckets(ctx, tx, orgUID, checkUID, effective)
	if err != nil {
		return nil, err
	}

	outcome.DeletedResults, err = deleteResultsBefore(ctx, tx, orgUID, checkUID, effective)
	if err != nil {
		return nil, err
	}

	if err := deleteResolvedIncidentsBefore(ctx, tx, orgUID, checkUID, effective, outcome); err != nil {
		return nil, err
	}

	return outcome, nil
}

// effectiveResetDate moves before to the end of the aggregated bucket it falls
// inside, if any, until no bucket straddles it.
func effectiveResetDate(
	ctx context.Context, tx bun.Tx, orgUID, checkUID string, before time.Time,
) (time.Time, error) {
	effective := before

	for range maxEffectiveDateSteps {
		var rows []models.Result

		// period_end is the bucket end minus one millisecond: the candidates are
		// loosened by a second and the real end is computed below.
		err := tx.NewSelect().
			Model(&rows).
			Column("uid", "period_type", "period_start", "period_end").
			Where("organization_uid = ?", orgUID).
			Where("check_uid = ?", checkUID).
			Where("period_type != ?", models.PeriodTypeRaw).
			Where("period_start < ?", effective).
			Where("period_end IS NULL OR period_end >= ?", effective.Add(-time.Second)).
			Scan(ctx)
		if err != nil {
			return time.Time{}, fmt.Errorf("find straddling bucket: %w", err)
		}

		moved := false

		for i := range rows {
			if end := BucketEnd(&rows[i]); end.After(effective) {
				effective = end
				moved = true
			}
		}

		if !moved {
			return effective, nil
		}
	}

	return effective, nil
}

// BucketEnd returns the exclusive end of an aggregated result row: the start
// of the next bucket of its tier, in UTC. The stored period_end is one
// millisecond before it.
func BucketEnd(row *models.Result) time.Time {
	start := row.PeriodStart.UTC()

	switch row.PeriodType {
	case models.PeriodTypeHour:
		return start.Add(time.Hour)
	case models.PeriodTypeDay:
		return start.AddDate(0, 0, 1)
	case models.PeriodTypeMonth:
		return start.AddDate(0, 1, 0)
	default:
		if row.PeriodEnd != nil {
			return row.PeriodEnd.UTC().Add(time.Millisecond)
		}

		return start
	}
}

// resetBuckets lists the aggregated rows about to be deleted, deduplicated by
// tier and start (one row per region).
func resetBuckets(
	ctx context.Context, tx bun.Tx, orgUID, checkUID string, effective time.Time,
) ([]models.CheckHistoryResetBucket, error) {
	var rows []models.Result

	err := tx.NewSelect().
		Model(&rows).
		Column("uid", "period_type", "period_start").
		Where("organization_uid = ?", orgUID).
		Where("check_uid = ?", checkUID).
		Where("period_type != ?", models.PeriodTypeRaw).
		Where("period_start < ?", effective).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list aggregated results: %w", err)
	}

	seen := make(map[models.CheckHistoryResetBucket]struct{}, len(rows))
	buckets := make([]models.CheckHistoryResetBucket, 0, len(rows))

	for i := range rows {
		bucket := models.CheckHistoryResetBucket{PeriodType: rows[i].PeriodType, Start: rows[i].PeriodStart.UTC()}
		if _, ok := seen[bucket]; ok {
			continue
		}

		seen[bucket] = struct{}{}
		buckets = append(buckets, bucket)
	}

	return buckets, nil
}

// deleteResultsBefore deletes the rows starting before effective, raw and
// aggregated in two statements so each one stays on its partial index.
func deleteResultsBefore(
	ctx context.Context, tx bun.Tx, orgUID, checkUID string, effective time.Time,
) (int64, error) {
	var total int64

	for _, tierPredicate := range []string{"period_type = ?", "period_type != ?"} {
		res, err := tx.NewDelete().
			Model((*models.Result)(nil)).
			Where("organization_uid = ?", orgUID).
			Where("check_uid = ?", checkUID).
			Where(tierPredicate, models.PeriodTypeRaw).
			Where("period_start < ?", effective).
			Exec(ctx)
		if err != nil {
			return 0, fmt.Errorf("delete results: %w", err)
		}

		affected, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("delete results: %w", err)
		}

		total += affected
	}

	return total, nil
}

// deleteResolvedIncidentsBefore soft-deletes the incidents of the check
// resolved before effective, their publications and the status updates
// threaded under them, and deletes their timeline events.
func deleteResolvedIncidentsBefore(
	ctx context.Context, tx bun.Tx, orgUID, checkUID string, effective time.Time,
	outcome *models.CheckHistoryReset,
) error {
	var incidentUIDs []string

	err := tx.NewSelect().
		Model((*models.Incident)(nil)).
		Column("uid").
		Where("organization_uid = ?", orgUID).
		Where("check_uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Where("state = ?", models.IncidentStateResolved).
		Where("resolved_at IS NOT NULL").
		Where("resolved_at < ?", effective).
		Scan(ctx, &incidentUIDs)
	if err != nil {
		return fmt.Errorf("list resolved incidents: %w", err)
	}

	outcome.DeletedIncidents = len(incidentUIDs)
	now := time.Now().UTC()
	pages := map[string]struct{}{}

	for chunk := range slices.Chunk(incidentUIDs, resetHistoryChunk) {
		var publications []models.IncidentPublication

		if err := tx.NewSelect().
			Model(&publications).
			Column("uid", "status_page_uid").
			Where("incident_uid IN (?)", bun.List(chunk)).
			Where("deleted_at IS NULL").
			Scan(ctx); err != nil {
			return fmt.Errorf("list incident publications: %w", err)
		}

		publicationUIDs := make([]string, 0, len(publications))

		for i := range publications {
			publicationUIDs = append(publicationUIDs, publications[i].UID)
			pages[publications[i].StatusPageUID] = struct{}{}
		}

		outcome.DeletedPublications += len(publications)

		if err := softDeleteIncidentRows(ctx, tx, chunk, publicationUIDs, now); err != nil {
			return err
		}
	}

	for page := range pages {
		outcome.StatusPageUIDs = append(outcome.StatusPageUIDs, page)
	}

	slices.Sort(outcome.StatusPageUIDs)

	return nil
}

// softDeleteIncidentRows withdraws one chunk of incidents and what hangs off
// them.
func softDeleteIncidentRows(
	ctx context.Context, tx bun.Tx, incidentUIDs, publicationUIDs []string, now time.Time,
) error {
	statusUpdates := tx.NewUpdate().
		Model((*models.StatusUpdate)(nil)).
		Set("deleted_at = ?", now).
		Where("deleted_at IS NULL")

	if len(publicationUIDs) > 0 {
		statusUpdates = statusUpdates.WhereGroup(" AND ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
			return q.Where("incident_uid IN (?)", bun.List(incidentUIDs)).
				WhereOr("incident_publication_uid IN (?)", bun.List(publicationUIDs))
		})
	} else {
		statusUpdates = statusUpdates.Where("incident_uid IN (?)", bun.List(incidentUIDs))
	}

	if _, err := statusUpdates.Exec(ctx); err != nil {
		return fmt.Errorf("withdraw status updates: %w", err)
	}

	if len(publicationUIDs) > 0 {
		if _, err := tx.NewUpdate().
			Model((*models.IncidentPublication)(nil)).
			Set("deleted_at = ?", now).
			Where("uid IN (?)", bun.List(publicationUIDs)).
			Where("deleted_at IS NULL").
			Exec(ctx); err != nil {
			return fmt.Errorf("withdraw incident publications: %w", err)
		}
	}

	if _, err := tx.NewDelete().
		Model((*models.Event)(nil)).
		Where("incident_uid IN (?)", bun.List(incidentUIDs)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete incident events: %w", err)
	}

	if _, err := tx.NewUpdate().
		Model((*models.Incident)(nil)).
		Set("deleted_at = ?", now).
		Set("updated_at = ?", now).
		Where("uid IN (?)", bun.List(incidentUIDs)).
		Where("deleted_at IS NULL").
		Exec(ctx); err != nil {
		return fmt.Errorf("delete incidents: %w", err)
	}

	return nil
}
