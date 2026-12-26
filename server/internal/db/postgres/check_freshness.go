package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// checkLiveStateColumns are the columns of models.CheckLiveState.
const checkLiveStateColumns = "status, status_streak, status_changed_at, first_failure_at, " +
	"first_success_since_failure_at, regions, fail_quorum, sample_state"

// TouchCheckLastResult advances last_result_at and returns the live row
// (spec 2026-09-25-02). See db.Service for why the touch precedes the read.
func (s *Service) TouchCheckLastResult(
	ctx context.Context, checkUID string, resultAt time.Time,
) (*models.CheckLiveState, error) {
	resultAt = resultAt.UTC()

	if _, err := s.db.NewUpdate().
		Model((*models.Check)(nil)).
		Set("last_result_at = ?", resultAt).
		Where("uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Where("(last_result_at IS NULL OR last_result_at < ?)", resultAt).
		Exec(ctx); err != nil {
		return nil, fmt.Errorf("touch check last result: %w", err)
	}

	return s.readCheckLiveState(ctx, checkUID)
}

func (s *Service) readCheckLiveState(ctx context.Context, checkUID string) (*models.CheckLiveState, error) {
	var state models.CheckLiveState

	err := s.db.NewSelect().
		TableExpr("checks").
		ColumnExpr(checkLiveStateColumns).
		Where("uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Scan(ctx, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented "check is gone" signal
	}

	if err != nil {
		return nil, fmt.Errorf("read check live state: %w", err)
	}

	return &state, nil
}

// errNotHealthy rolls SaveHealthyResult back when the live row does not match.
var errNotHealthy = errors.New("check is not in its healthy state")

// SaveHealthyResult writes a passing result of a healthy check in one
// transaction. See db.Service for the contract.
func (s *Service) SaveHealthyResult(
	ctx context.Context, result *models.Result, resultAt time.Time,
	finish func(ctx context.Context, tx bun.IDB, state *models.CheckLiveState) error,
) (*models.CheckLiveState, error) {
	resultAt = resultAt.UTC()

	var state models.CheckLiveState

	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The same incident FindActiveIncidentByCheckUID looks for.
		activeIncident := tx.NewSelect().
			Model((*models.Incident)(nil)).
			ColumnExpr("1").
			Where("kind = ?", models.IncidentKindCheck).
			Where("source = ?", models.IncidentSourceCheck).
			Where("state = ?", models.IncidentStateActive).
			Where("deleted_at IS NULL").
			Where("check_uid = ?", result.CheckUID)

		_, err := tx.NewUpdate().
			Model((*models.Check)(nil)).
			Set("last_result_at = CASE WHEN last_result_at > ? THEN last_result_at ELSE ? END", resultAt, resultAt).
			Set("status_streak = status_streak + 1").
			Set("updated_at = ?", time.Now()).
			Where("uid = ?", result.CheckUID).
			Where("deleted_at IS NULL").
			Where("status = ?", models.CheckStatusUp).
			Where("first_failure_at IS NULL").
			Where("(sample_state IS NULL OR sample_state = ?)", models.SampleStateOK).
			Where("NOT EXISTS (?)", activeIncident).
			Returning(checkLiveStateColumns).
			Exec(ctx, &state)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotHealthy
		}

		if err != nil {
			return fmt.Errorf("update healthy check: %w", err)
		}

		if _, err = tx.NewInsert().Model(result).Exec(ctx); err != nil {
			return fmt.Errorf("insert result: %w", err)
		}

		return finish(ctx, tx, &state)
	})
	if errors.Is(err, errNotHealthy) {
		return nil, nil //nolint:nilnil // documented "not the healthy case" signal
	}

	if err != nil {
		return nil, err
	}

	return &state, nil
}

// ListStaleCandidates returns the sweep's candidates. The first coalesce
// predicate is the floor; the second applies the exact max(3 × period, 5 min)
// threshold in SQL, which Postgres can do natively on the interval column.
//
// It scans the table, once a minute, on purpose: an index on last_result_at
// would make every result rewrite the entries of every index of checks.
func (s *Service) ListStaleCandidates(ctx context.Context, now time.Time, limit int) ([]*models.Check, error) {
	now = now.UTC()
	floor := now.Add(-models.StaleThreshold(0))

	var checks []*models.Check

	err := s.db.NewSelect().
		Model(&checks).
		Where("deleted_at IS NULL").
		Where("enabled = ?", true).
		Where("internal = ?", false).
		Where("status <> ?", models.CheckStatusStale).
		// A private-location monitor awaiting its first agent writes no result
		// on purpose (models.Check.AwaitingFirstAgent). Excluded here, not just
		// skipped by the caller: otherwise every empty location's monitor would
		// sit at the head of this oldest-first batch forever and starve it.
		Where("NOT (type = ? AND status = ?)", string(checkerdef.CheckTypePrivateLocation), models.CheckStatusCreated).
		Where("coalesce(last_result_at, created_at) < ?", floor).
		Where("coalesce(last_result_at, created_at) < ?::timestamptz - greatest(period * 3, interval '5 minutes')", now).
		OrderExpr("coalesce(last_result_at, created_at) ASC").
		Limit(limit).
		Scan(ctx)
	if err != nil {
		return nil, fmt.Errorf("list stale candidates: %w", err)
	}

	return checks, nil
}

// MarkCheckStale is the guarded compare-and-set into CheckStatusStale.
func (s *Service) MarkCheckStale(
	ctx context.Context, checkUID string, oldStatus models.CheckStatus, cutoff, now time.Time,
) (bool, error) {
	res, err := s.db.NewUpdate().
		Model((*models.Check)(nil)).
		Set("status = ?", models.CheckStatusStale).
		Set("status_changed_at = ?", now.UTC()).
		Set("first_failure_at = NULL").
		Set("first_success_since_failure_at = NULL").
		Set("updated_at = ?", now.UTC()).
		Where("uid = ?", checkUID).
		Where("deleted_at IS NULL").
		Where("enabled = ?", true).
		Where("status = ?", oldStatus).
		Where("coalesce(last_result_at, created_at) < ?", cutoff.UTC()).
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("mark check stale: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("mark check stale rows affected: %w", err)
	}

	return affected == 1, nil
}

// ListStaleCheckPlacements joins every stale check to its placement regions.
// LEFT JOIN: a stale check with no job row still counts, under region "".
func (s *Service) ListStaleCheckPlacements(ctx context.Context) ([]models.StaleCheckPlacement, error) {
	var rows []models.StaleCheckPlacement

	err := s.db.NewSelect().
		TableExpr("checks AS c").
		Join("JOIN organizations AS o ON o.uid = c.organization_uid").
		Join("LEFT JOIN check_jobs AS cj ON cj.check_uid = c.uid").
		ColumnExpr("c.uid AS check_uid, c.organization_uid, o.slug AS organization_slug").
		ColumnExpr("c.slug AS check_slug, c.name AS check_name").
		ColumnExpr("coalesce(cj.region, '') AS region, c.last_result_at, c.created_at").
		Where("c.status = ?", models.CheckStatusStale).
		Where("c.deleted_at IS NULL").
		Where("c.enabled = ?", true).
		OrderExpr("c.uid, region").
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("list stale check placements: %w", err)
	}

	return rows, nil
}

// ListLastRealResultPerRegion returns the newest real raw result per region.
func (s *Service) ListLastRealResultPerRegion(
	ctx context.Context, orgUID, checkUID string,
) ([]models.RegionLastResult, error) {
	var rows []models.RegionLastResult

	err := s.db.NewSelect().
		TableExpr("results").
		ColumnExpr("coalesce(region, '') AS region, MAX(period_start) AS last_at").
		Where("organization_uid = ?", orgUID).
		Where("check_uid = ?", checkUID).
		Where("period_type = ?", models.PeriodTypeRaw).
		Where("status IN (?)", bun.List(models.RealResultStatuses())).
		GroupExpr("coalesce(region, '')").
		OrderExpr("region").
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("last real result per region: %w", err)
	}

	return rows, nil
}

// upsertCheckRegionStateSQL is shared by both engines: ON CONFLICT … DO UPDATE
// with `excluded` is the same on Postgres and SQLite. The right-hand sides of
// SET read the OLD row, which is what lets status_since compare the stored
// side with the incoming one. Failing = down (4), timeout (5), error (6),
// mirroring models.ResultStatus.IsFailure.
const upsertCheckRegionStateSQL = `
INSERT INTO check_region_states
  (check_uid, region, organization_uid, status, status_since, last_result_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (check_uid, region) DO UPDATE SET
  status_since = CASE
    WHEN (check_region_states.status IN (4, 5, 6)) = (excluded.status IN (4, 5, 6))
      THEN check_region_states.status_since
    ELSE excluded.status_since
  END,
  status = excluded.status,
  last_result_at = excluded.last_result_at,
  updated_at = excluded.updated_at
WHERE check_region_states.last_result_at <= excluded.last_result_at`

// UpsertCheckRegionState records a region's newest real reading (spec
// 2026-09-25-10). See db.Service for the contract.
func (s *Service) UpsertCheckRegionState(ctx context.Context, state *models.CheckRegionState) error {
	if _, err := s.db.ExecContext(ctx, upsertCheckRegionStateSQL,
		state.CheckUID, state.Region, state.OrganizationUID, int(state.Status),
		state.StatusSince.UTC(), state.LastResultAt.UTC(), state.UpdatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("upsert check region state: %w", err)
	}

	return nil
}

// ListCheckRegionStates returns every stored per-region reading of a check.
func (s *Service) ListCheckRegionStates(ctx context.Context, checkUID string) ([]models.CheckRegionState, error) {
	var states []models.CheckRegionState

	if err := s.db.NewSelect().
		Model(&states).
		Where("check_uid = ?", checkUID).
		OrderExpr("region").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list check region states: %w", err)
	}

	return states, nil
}
