package backend

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
	"github.com/fclairamb/solidping/server/internal/resultinvert"
)

// Listening through a broker check (spec 2026-12-13-07), server side of the
// in-process worker: what a broker check's job carries when it is claimed,
// and what its result leaves behind.

// attachBrokerListeners marks the claimed job of a broker check and gives it
// the enabled listening checks attached to it, their `${param:}` references
// resolved as the job's own are.
//
// When the list cannot be read the job is left unmarked: this run then probes
// on a connection of its own, as before the option existed, and the kept
// connection is not told to drop listeners it should have kept.
func (b *DirectBackend) attachBrokerListeners(ctx context.Context, job *models.CheckJob) {
	if job.Type != string(checkerdef.CheckTypeMQTT) || !checkerdef.SharesConnection(job.Config) {
		return
	}

	checks, err := b.dbService.ListChecksByBrokerCheckUID(ctx, job.OrganizationUID, job.CheckUID)
	if err != nil {
		slog.WarnContext(ctx, "Cannot list the listening checks of a broker check",
			"error", err, "check_uid", job.CheckUID)

		return
	}

	listeners := make([]checkerdef.BrokerListener, 0, len(checks))

	for _, check := range checks {
		if !check.Enabled || check.Type != string(checkerdef.CheckTypeMQTTListen) {
			continue
		}

		if len(listeners) == checkerdef.MaxBrokerListeners {
			break
		}

		config, cfgErr := b.listenerConfig(ctx, check)
		if cfgErr != nil {
			// The reference is named in the error, never its value.
			slog.WarnContext(ctx, "Listening check left out of its broker check's run",
				"error", cfgErr, "check_uid", check.UID, "broker_check_uid", job.CheckUID)

			continue
		}

		listeners = append(listeners, checkerdef.BrokerListener{CheckUID: check.UID, Config: config})
	}

	job.KeepsConnection = true
	job.BrokerListeners = listeners
}

// listenerConfig is a listening check's config with its `${param:}`
// references resolved.
func (b *DirectBackend) listenerConfig(ctx context.Context, check *models.Check) (map[string]any, error) {
	overlay, err := checkjobsvc.ParamOverlay(ctx, b.dbService, check.OrganizationUID, check.Config)
	if err != nil {
		return nil, err
	}

	config := make(map[string]any, len(check.Config))
	for key, value := range check.Config {
		config[key] = value
	}

	for key, value := range overlay {
		config[key] = value
	}

	return config, nil
}

// updateStickyWorker reserves the next run of a broker check to the worker
// that keeps its connection, and frees a job whose run keeps none (the check
// stopped sharing, or its connection could not be kept). Written before the
// release, while the worker still holds the lease, and only when it changes.
func (b *DirectBackend) updateStickyWorker(
	ctx context.Context, job *models.CheckJob, workerUID string, req *SubmitResultRequest,
) {
	var want *string
	if req.KeepsConnection {
		want = &workerUID
	}

	current := job.StickyWorkerUID
	if (current == nil && want == nil) || (current != nil && want != nil && *current == *want) {
		return
	}

	if current != nil && want != nil {
		// The job was reserved to another worker, which let it go past the
		// lease margin.
		prommetrics.RecordBrokerTakeover()
	}

	if err := b.checkJobSvc.SetStickyWorker(ctx, checkjobsvc.LeaseOf(job, workerUID), want); err != nil {
		// The run is not lost: at worst another worker claims the next one and
		// opens a connection of its own.
		slog.WarnContext(ctx, "Cannot reserve a broker check's job to its worker",
			"error", err, "check_uid", job.CheckUID, "job_uid", job.UID)

		return
	}

	job.StickyWorkerUID = want
}

// recordBrokerSignals writes what the listening checks of a broker check
// heard since its previous run: one result row per check, the way a heartbeat
// beat is written (no worker on the row, which is what makes it a signal for
// LastSignals), then the incident pipeline.
//
// A signal is trusted for a check only when that check, as stored now, is an
// enabled listening check of this very broker check.
func (b *DirectBackend) recordBrokerSignals(
	ctx context.Context, job *models.CheckJob, req *SubmitResultRequest,
) {
	signals := req.Signals
	if len(signals) > checkerdef.MaxBrokerListeners {
		signals = signals[:checkerdef.MaxBrokerListeners]
	}

	for i := range signals {
		signal := &signals[i]

		check, err := b.dbService.GetCheck(ctx, job.OrganizationUID, signal.CheckUID)
		if err != nil || check == nil {
			continue
		}

		if !check.Enabled ||
			check.Type != string(checkerdef.CheckTypeMQTTListen) ||
			checkerdef.BrokerCheckUIDFromConfig(check.Config) != job.CheckUID {
			continue
		}

		if err := b.recordBrokerSignal(ctx, check, signal, req.Region); err != nil {
			slog.WarnContext(ctx, "Cannot record what a listening check heard",
				"error", err, "check_uid", check.UID, "broker_check_uid", job.CheckUID)

			continue
		}

		prommetrics.RecordBrokerSignal(signal.Messages)
	}
}

func (b *DirectBackend) recordBrokerSignal(
	ctx context.Context, check *models.Check, signal *checkerdef.BrokerSignal, region *string,
) error {
	resultUID, err := uuid.NewV7()
	if err != nil {
		return err
	}

	status := int(checkerdef.StatusUp)
	if signal.Status != checkerdef.StatusUp {
		status = int(checkerdef.StatusDown)
	}

	output := make(models.JSONMap, len(signal.Output)+2)
	for key, value := range signal.Output {
		output[key] = value
	}

	// The row is written when the broker check's run ends; the message came
	// before, at most one period of that check earlier.
	output[checkerdef.OutputKeyReceivedAt] = signal.ReceivedAt.UTC().Format(time.RFC3339Nano)
	output[checkerdef.OutputKeyMessagesSinceLastSignal] = signal.Messages

	duration := float32(0)
	now := time.Now()

	result := &models.Result{
		UID:             resultUID.String(),
		OrganizationUID: check.OrganizationUID,
		CheckUID:        check.UID,
		PeriodType:      models.PeriodTypeRaw,
		PeriodStart:     now,
		Region:          region,
		Status:          &status,
		Duration:        &duration,
		Metrics:         models.JSONMap{},
		Output:          output,
		CreatedAt:       now,
	}

	// Invert the result before anything downstream sees it (issue #1732): the
	// check was just fetched, so its current `inverted` applies.
	resultinvert.ApplyInverted(check, result)

	if inMaintenance, mwErr := b.incidentSvc.IsCheckInActiveMaintenance(ctx, check.UID); mwErr == nil {
		result.Maintenance = inMaintenance
	}

	if err := b.dbService.SaveResultWithStatusTracking(ctx, result); err != nil {
		return err
	}

	if err := b.incidentSvc.ProcessCheckResult(ctx, check, result); err != nil {
		slog.WarnContext(ctx, "Failed to process a listening check's signal for incidents",
			"error", err, "check_uid", check.UID)
	}

	return nil
}

// brokerCoverageRows bounds how many recent results of a broker check
// BrokerCoverage reads: two periods of a check in a handful of regions.
const brokerCoverageRows = 100

// BrokerCoverage implements BrokerCoverageReader.
func (b *DirectBackend) BrokerCoverage(
	ctx context.Context, orgUID, brokerCheckUID string, now time.Time,
) (*BrokerCoverage, error) {
	check, err := b.dbService.GetCheck(ctx, orgUID, brokerCheckUID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && check == nil) {
		// A broker check that is gone is an answer, not a failure: the
		// listening check says so in its verdict.
		return nil, nil //nolint:nilnil // see above
	}

	if err != nil {
		return nil, err
	}

	coverage := &BrokerCoverage{
		Name:         check.UID,
		Enabled:      check.Enabled,
		Shares:       check.Type == string(checkerdef.CheckTypeMQTT) && checkerdef.SharesConnection(check.Config),
		Period:       time.Duration(check.Period),
		LastResultAt: check.LastResultAt,
	}

	if check.Name != nil && *check.Name != "" {
		coverage.Name = *check.Name
	} else if check.Slug != nil && *check.Slug != "" {
		coverage.Name = *check.Slug
	}

	since := now.Add(-BrokerCoverageWindow(coverage.Period))

	rows, err := b.dbService.ListResults(ctx, &models.ListResultsFilter{
		OrganizationUID:  orgUID,
		CheckUIDs:        []string{brokerCheckUID},
		PeriodTypes:      []string{models.PeriodTypeRaw},
		ExcludeStatuses:  []int{int(models.ResultStatusCreated), int(models.ResultStatusRunning)},
		PeriodStartAfter: &since,
		Limit:            brokerCoverageRows,
	})
	if err != nil {
		return nil, err
	}

	// Newest first: the first row of a region is its latest.
	seen := make(map[string]bool)

	for _, row := range rows.Results {
		region := ""
		if row.Region != nil {
			region = *row.Region
		}

		if seen[region] {
			continue
		}

		seen[region] = true

		coverage.Latest = append(coverage.Latest, row)
	}

	return coverage, nil
}

// ReleaseStickyJobs implements StickyJobReleaser.
func (b *DirectBackend) ReleaseStickyJobs(ctx context.Context, workerUID string) (int, error) {
	return b.checkJobSvc.ClearStickyWorker(ctx, workerUID)
}
