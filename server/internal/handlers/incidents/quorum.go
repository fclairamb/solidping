package incidents

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/regionquorum"
)

// resultSignal is what one result means for the check-level state machine.
//
// In legacy mode (one region, a regionless/passive check, or a quorum of every
// region — the N <= 2 default) it is the result's own status, exactly as
// ProcessCheckResult has always read it: isSuccess/isFailure/isWarning from
// the status, openable == isFailure, regional == false. Every expression that
// reads the two added fields reduces to its previous form with those values,
// which is what keeps single- and dual-region incident timing unchanged.
//
// The exception is a split (split == true): the check needs every region to
// fail, and its regions disagree. Read one by one, the results would flip the
// status forever and keep an open incident from ever resolving. See
// splitSignal.
//
// In quorum mode (spec 2026-09-25-10) it is derived from the per-region
// states of the check's CURRENT regions instead:
//
//   - at least Q regions failing: a failure (arms / keeps the confirmation
//     clock, clears the recovery clock);
//   - some, but fewer than Q, failing: a success for the clocks and the
//     incident (so recovery mirrors the down rule), shown as `warning` —
//     the regional issue (regional == true);
//   - none failing: the result's own up / warning.
type resultSignal struct {
	isSuccess bool
	isFailure bool
	isWarning bool
	// regional marks the regional issue: counted as a success, shown as
	// warning.
	regional bool
	// openable is true when the result ITSELF failed. Only such a result may
	// open (or reopen) an incident, count toward failure_count, or flip the
	// check to `down`: a passing region's result while the quorum is failing
	// keeps the check validating, so the check never reads `down` with no
	// incident behind it. The next failing region's result opens it.
	openable bool
	// eval is the quorum evaluation behind the signal, kept so an incident
	// opened (or escalated) on this result can snapshot the regions without a
	// second ListCheckRegionStates query. Nil when the regions were not read.
	eval *regionquorum.Evaluation
	// split marks a legacy-mode check whose regions disagree. The status is
	// then the same whichever region reported, and nothing opens.
	split bool
	// splitSettled is true once a split has lasted the confirmation period.
	splitSettled bool
}

// known reports whether the result carries a status the state machine acts
// on (created/running and unknown statuses are skipped).
func (sig resultSignal) known() bool {
	return sig.isSuccess || sig.isFailure || sig.isWarning
}

// legacySignal is the per-result reading ProcessCheckResult has always used.
func legacySignal(status models.ResultStatus) resultSignal {
	isFailure := status.IsFailure()

	return resultSignal{
		isSuccess: status == models.ResultStatusUp,
		isFailure: isFailure,
		isWarning: status == models.ResultStatusWarning,
		openable:  isFailure,
	}
}

// resultRegion is the region a result ran in, "" for none.
func resultRegion(result *models.Result) string {
	if result.Region == nil {
		return ""
	}

	return *result.Region
}

// resultTime is the result's execution time, clamped to `now` (a result is
// never "from the future", and a zero PeriodStart reads as now).
func resultTime(result *models.Result, now time.Time) time.Time {
	if result.PeriodStart.IsZero() || result.PeriodStart.After(now) {
		return now
	}

	return result.PeriodStart
}

// tracksRegionStates reports whether per-region readings are kept for this
// check: a non-passive check with two or more regions. A single-region check
// has nothing to agree with and does not pay the extra write.
func tracksRegionStates(check *models.Check) bool {
	return regionquorum.RegionCount(check) >= 2
}

// recordRegionState stores the region's newest reading (spec 2026-09-25-10).
//
// Called after the freshness prelude (whose live-row read supplies the
// CURRENT regions) and before the maintenance return: a reading is an
// observation, not an incident decision, so a window must not freeze it.
// Best-effort — a failed write is logged, and the quorum evaluation of THIS
// result does not depend on it (deriveSignal overrides the result's own
// region with the result itself).
func (s *Service) recordRegionState(
	ctx context.Context, check *models.Check, result *models.Result, status models.ResultStatus,
) {
	region := resultRegion(result)
	if region == "" || !status.IsRealForFreshness() || !tracksRegionStates(check) {
		return
	}

	now := s.clock.Now()
	readingAt := resultTime(result, now)

	if err := s.db.UpsertCheckRegionState(ctx, &models.CheckRegionState{
		CheckUID:        check.UID,
		Region:          region,
		OrganizationUID: check.OrganizationUID,
		Status:          status,
		StatusSince:     readingAt,
		LastResultAt:    readingAt,
		UpdatedAt:       now,
	}); err != nil {
		slog.WarnContext(ctx, "Failed to record the region's reading",
			"checkUID", check.UID, "region", region, "error", err)
	}
}

// withIncident adapts a split's signal to an open incident: fewer regions fail
// than it takes to be down, so the recovery clock runs whichever region
// reported, as in quorum mode.
func (sig resultSignal) withIncident(incident *models.Incident) resultSignal {
	if sig.split && incident != nil {
		sig.isSuccess, sig.isFailure = true, false
	}

	return sig
}

// splitStatus is the visible status of a split. Until it has lasted the
// confirmation period it is `validating`, so a blip in one region stays out of
// the INFO log and off the public page, and dependent checks keep waiting. It
// is a regional issue (`warning`) after that, or at once behind an incident.
func (sig resultSignal) splitStatus(incident *models.Incident) models.CheckStatus {
	if sig.splitSettled || incident != nil {
		return models.CheckStatusWarning
	}

	return models.CheckStatusValidating
}

// failingRegions lists the regions behind a regional issue, nil otherwise.
func (sig resultSignal) failingRegions() []string {
	if (sig.regional || sig.split) && sig.eval != nil {
		return sig.eval.Failing
	}

	return nil
}

// splitSignal is the legacy signal of a check with several regions, adjusted
// when those regions disagree.
//
// With no incident open, the clocks still follow each result, which keeps the
// moment an incident opens unchanged; only the opening itself waits for the
// passing region to fail or go silent.
//
// The regions are not read for a passing result on a check that is `up`: a
// failing region would have moved it off `up`. A healthy check pays nothing.
func (s *Service) splitSignal(
	ctx context.Context, check *models.Check, result *models.Result, status models.ResultStatus, quorum int,
) resultSignal {
	sig := legacySignal(status)

	region := resultRegion(result)
	if region == "" || !tracksRegionStates(check) ||
		(!sig.isFailure && check.Status == models.CheckStatusUp) {
		return sig
	}

	states, err := s.regionStates(ctx, check, &regionquorum.RegionState{
		Region:       region,
		Status:       status,
		LastResultAt: resultTime(result, s.clock.Now()),
	})
	if err != nil {
		// The per-result reading needs no region state: better a flip than a
		// dropped result.
		slog.WarnContext(ctx, "Failed to compare the check's regions",
			"checkUID", check.UID, "error", err)

		return sig
	}

	now := s.clock.Now()
	eval := regionquorum.Evaluate(check.Regions, states, quorum, now, check.StaleThreshold())
	sig.eval = &eval

	onTimeWithin := time.Duration(check.Period) + check.TimeoutOrDefault(s.defaultCheckTimeout)

	split := regionquorum.SplitOf(&eval, states, now, onTimeWithin)
	if !split.Active {
		return sig
	}

	confirmation := time.Duration(check.ConfirmationPeriodSeconds) * time.Second

	sig.split = true
	sig.splitSettled = now.Sub(split.FailingSince) >= confirmation
	sig.openable = false
	// A checker warning is a passing region here, so it clears the
	// confirmation clock like any other pass.
	sig.isSuccess = !sig.isFailure
	sig.isWarning = false

	return sig
}

// deriveSignal reads a result as a check-level signal: the result's own
// status in legacy mode (adjusted when the regions disagree), the quorum over
// the current regions otherwise.
func (s *Service) deriveSignal(
	ctx context.Context, check *models.Check, result *models.Result, status models.ResultStatus,
) (resultSignal, error) {
	legacy := legacySignal(status)
	if !legacy.known() {
		return legacy, nil
	}

	_, regionCount, quorum := regionquorum.ForCheck(check)
	if !regionquorum.UsesQuorum(quorum, regionCount) {
		return s.splitSignal(ctx, check, result, status, quorum), nil
	}

	// A result with no region cannot say which region it speaks for; read it
	// the only way it can be read.
	region := resultRegion(result)
	if region == "" {
		return legacy, nil
	}

	eval, err := s.evaluateQuorum(ctx, check, quorum, &regionquorum.RegionState{
		Region:       region,
		Status:       status,
		LastResultAt: resultTime(result, s.clock.Now()),
	})
	if err != nil {
		return resultSignal{}, err
	}

	sig := resultSignal{openable: legacy.isFailure, eval: &eval}

	switch {
	case eval.QuorumFailing():
		sig.isFailure = true
	case eval.RegionalIssue():
		sig.isSuccess = true
		sig.regional = true
	case legacy.isWarning:
		sig.isWarning = true
	default:
		sig.isSuccess = true
	}

	return sig, nil
}

// evaluateQuorum evaluates the check's current regions from the stored
// readings, with `current` (the result being processed) standing in for its
// own region's row unless a newer reading is already stored.
func (s *Service) evaluateQuorum(
	ctx context.Context, check *models.Check, quorum int, current *regionquorum.RegionState,
) (regionquorum.Evaluation, error) {
	states, err := s.regionStates(ctx, check, current)
	if err != nil {
		return regionquorum.Evaluation{}, err
	}

	return regionquorum.Evaluate(check.Regions, states, quorum, s.clock.Now(), check.StaleThreshold()), nil
}

// regionStates reads the stored readings, one per region, with `current` in
// place of its own region's row unless that row already holds this reading or
// a newer one (recordRegionState has normally just written it).
func (s *Service) regionStates(
	ctx context.Context, check *models.Check, current *regionquorum.RegionState,
) ([]regionquorum.RegionState, error) {
	stored, err := s.db.ListCheckRegionStates(ctx, check.UID)
	if err != nil {
		return nil, fmt.Errorf("failed to list region states: %w", err)
	}

	states := regionquorum.StatesOf(stored)
	if current == nil {
		return states, nil
	}

	for i := range states {
		if states[i].Region != current.Region {
			continue
		}

		if states[i].LastResultAt.Before(current.LastResultAt) {
			// Also true of the row just written for this very result: the
			// database rounds to the microsecond. Keep when the region
			// entered this side, which only the row knows.
			since := states[i].Since
			sameSide := states[i].Status.IsFailure() == current.Status.IsFailure()
			states[i] = *current

			if sameSide && current.Since.IsZero() {
				states[i].Since = since
			}
		}

		return states, nil
	}

	return append(states, *current), nil
}

// Keys of the regions snapshot kept in incident.Details. They mirror the
// checks API block RegionalIssueResponse; the notifications package reads
// them back (notifications/regions.go) — keep the strings in sync.
const (
	regionsDetailsKey     = "regions"
	regionsKeyFailing     = "failingRegions"
	regionsKeyRegionCount = "regionCount"
	regionsKeyFailQuorum  = "failQuorum"
)

// regionsSnapshot builds the `regions` block stored on an incident: which
// regions fail right now, out of how many, against which quorum. Nil for a
// single-region or passive check (senders fall back to the result's region).
//
// `eval` is the evaluation deriveSignal already computed. When it is nil and
// the check still has several regions, the regions are evaluated once here.
func (s *Service) regionsSnapshot(
	ctx context.Context, check *models.Check, result *models.Result, eval *regionquorum.Evaluation,
) models.JSONMap {
	if regionquorum.RegionCount(check) < 2 {
		return nil
	}

	if eval == nil {
		_, _, quorum := regionquorum.ForCheck(check)

		var current *regionquorum.RegionState
		if region := resultRegion(result); region != "" && result.Status != nil {
			current = &regionquorum.RegionState{
				Region:       region,
				Status:       models.ResultStatus(*result.Status),
				LastResultAt: resultTime(result, s.clock.Now()),
			}
		}

		evaluated, err := s.evaluateQuorum(ctx, check, quorum, current)
		if err != nil {
			slog.WarnContext(ctx, "Failed to snapshot incident regions",
				"checkUID", check.UID, "error", err)

			return nil
		}

		eval = &evaluated
	}

	failing := eval.Failing
	if failing == nil {
		failing = []string{}
	}

	return models.JSONMap{
		regionsKeyFailing:     failing,
		regionsKeyRegionCount: eval.Regions,
		regionsKeyFailQuorum:  eval.Quorum,
	}
}
