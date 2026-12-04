package jobtypes

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/usage"
)

// usageInterval is the cadence of the usage ping.
const usageInterval = 24 * time.Hour

// UsageJobDefinition is the factory for the daily usage ping.
type UsageJobDefinition struct{}

// Type returns the usage job type.
func (d *UsageJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeUsage
}

// CreateJobRun builds an executable instance.
func (d *UsageJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	cfg, err := decodeSweepConfig(config, "usage")
	if err != nil {
		return nil, err
	}

	return &UsageJobRun{config: cfg}, nil
}

// UsageJobRun is the runtime state for one execution.
type UsageJobRun struct {
	config sweepIntervalConfig
}

// Run sends one anonymous usage ping and reschedules itself. A disabled ping
// returns without sending and without rescheduling. A failed build or send is
// logged and recorded, never retried and never surfaced.
func (r *UsageJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	if jctx.AppConfig == nil || jctx.DBService == nil {
		return nil
	}

	if enabled, _ := usage.Enabled(jctx.AppConfig); !enabled {
		return nil
	}

	return periodicSweep{
		jobType:         jobdef.JobTypeUsage,
		defaultInterval: usageInterval,
		config:          r.config,
		what:            "usage ping",
		logMessage:      "Sent usage ping",
		run: func(ctx context.Context, jctx *jobdef.JobContext) (int, bool, error) {
			sendUsagePing(ctx, jctx)

			return 1, true, nil
		},
	}.execute(ctx, jctx)
}

// sendUsagePing builds and sends the report, then records the outcome.
func sendUsagePing(ctx context.Context, jctx *jobdef.JobContext) {
	now := jctx.ClockNow()

	report, err := usage.Build(ctx, usage.Deps{DB: jctx.DBService, Config: jctx.AppConfig})
	if err == nil {
		err = usage.Send(ctx, usage.NewClient(), jctx.AppConfig.Usage.URL, report)
	}

	status := usage.StatusOf(err)
	if err != nil {
		jctx.Logger.InfoContext(ctx, "Usage ping not sent", "status", status)
	}

	if setErr := jctx.DBService.SetAppSettings(ctx, map[string]string{
		usage.KeyLastSentAt: now.UTC().Format(time.RFC3339),
		usage.KeyLastStatus: status,
	}); setErr != nil {
		jctx.Logger.InfoContext(ctx, "Usage ping status not stored", "error", setErr)
	}
}
