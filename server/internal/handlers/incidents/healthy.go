package incidents

import (
	"context"
	"errors"
	"fmt"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/realtime"
)

// errSeveralRegions refuses the one-transaction save: the check now runs from
// several regions, whose readings are kept one by one.
var errSeveralRegions = errors.New("check runs from several regions")

// SaveHealthyResult saves a passing result of a check that was already up, and
// does everything ProcessCheckResult would do for it, in ONE transaction and
// with one write to the check's row. release runs in that transaction, so the
// caller's lease is released with the result.
//
// It returns false, with nothing written, whenever the result is anything
// else: a failure or a warning, a check that is not up, an open incident, a
// maintenance window, several regions. The caller then saves the result and
// calls ProcessCheckResult. An error also means that nothing was written, and
// that the caller can do the same.
//
// It must stay a strict shortcut: the outcome is the one ProcessCheckResult
// gives, which TestSaveHealthyResultMatchesTheFullPath_* pin.
func (s *Service) SaveHealthyResult(
	ctx context.Context, check *models.Check, result *models.Result,
	release func(ctx context.Context, tx bun.IDB) error,
) (bool, error) {
	if !s.looksHealthy(ctx, check, result) {
		return false, nil
	}

	resultAt := resultTime(result, s.clock.Now())

	state, err := s.db.SaveHealthyResult(ctx, result, resultAt,
		func(ctx context.Context, tx bun.IDB, state *models.CheckLiveState) error {
			live := *check
			state.Apply(&live)

			if tracksRegionStates(&live) {
				return errSeveralRegions
			}

			return release(ctx, tx)
		})
	if errors.Is(err, errSeveralRegions) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("save healthy result: %w", err)
	}

	if state == nil {
		return false, nil
	}

	if check.LastResultAt == nil || check.LastResultAt.Before(resultAt) {
		check.LastResultAt = &resultAt
	}

	state.Apply(check)

	s.rt.Publish(ctx, check.OrganizationUID, check.UID, realtime.KindResults)
	s.queueAIRepair(ctx, check, result)

	return true, nil
}

// looksHealthy rules out, on what the caller knows, the results that need
// ProcessCheckResult. The database has the last word on the check itself.
func (s *Service) looksHealthy(ctx context.Context, check *models.Check, result *models.Result) bool {
	if result.Status == nil || models.ResultStatus(*result.Status) != models.ResultStatusUp ||
		check.Status != models.CheckStatusUp || tracksRegionStates(check) {
		return false
	}

	// A screenshot is stored, or asked of an agent, by the full path.
	if result.Diagnostics != nil && result.Diagnostics.Screenshot != nil {
		return false
	}

	// Asked again because result.Maintenance is also false when the caller's
	// lookup failed. The answer is cached.
	inMaintenance, err := s.IsCheckInActiveMaintenance(ctx, check.UID)

	return err == nil && !inMaintenance && !result.Maintenance
}
