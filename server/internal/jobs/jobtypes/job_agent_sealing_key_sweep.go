package jobtypes

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
)

// agentSealingKeySweepInterval is how often the sweep runs.
const agentSealingKeySweepInterval = time.Hour

// AgentSealingKeySweepJobDefinition is the factory for the sweep that clears
// the previous sealing keys no blob lists any more (issue #1177 part B). The
// re-wrap clears it as it completes; this sweep covers the blobs deleted or
// re-sealed by another path (a check deleted, its secrets saved again).
type AgentSealingKeySweepJobDefinition struct{}

// Type returns the job type.
func (d *AgentSealingKeySweepJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeAgentSealingKeySweep
}

// CreateJobRun builds an executable instance.
func (d *AgentSealingKeySweepJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	if len(config) > 0 {
		var ignored struct{}
		if err := json.Unmarshal(config, &ignored); err != nil {
			return nil, err
		}
	}

	return &AgentSealingKeySweepJobRun{}, nil
}

// AgentSealingKeySweepJobRun is one sweep.
type AgentSealingKeySweepJobRun struct{}

// Run clears every unused previous sealing key, then reschedules itself.
func (r *AgentSealingKeySweepJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	if jctx.DBService == nil {
		jctx.Logger.InfoContext(ctx, "Skipping agent sealing key sweep (database service not available)")

		return nil
	}

	cleared, err := db.ClearUnusedPreviousSealingKeys(ctx, jctx.DBService.DB(), "")
	if err != nil {
		return jobdef.NewRetryableError(fmt.Errorf("clear previous sealing keys: %w", err))
	}

	if len(cleared) > 0 {
		jctx.Logger.InfoContext(ctx, "Cleared the unused previous sealing keys of agents", "agents", len(cleared))
	}

	// The switch of per-agent regions to hybrid keys (issue #1177 part C):
	// the 30-day deadline, the window emails and the classic key notice.
	if jctx.Services != nil && jctx.Services.SealingSwitch != nil {
		if err := jctx.Services.SealingSwitch.Sweep(ctx); err != nil {
			jctx.Logger.WarnContext(ctx, "Sealing key switch sweep failed", "error", err)
		}
	}

	if jctx.Services != nil && jctx.Services.Jobs != nil {
		scheduledAt := time.Now().Add(agentSealingKeySweepInterval)

		if _, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeAgentSealingKeySweep), nil,
			&jobsvc.JobOptions{ScheduledAt: &scheduledAt}); err != nil {
			jctx.Logger.WarnContext(ctx, "Failed to reschedule agent sealing key sweep", "error", err)
		}
	}

	return nil
}
