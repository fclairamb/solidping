package jobtypes

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// signingKeyMaintenanceInterval is the self-reschedule delay: the rotation interval
// is in days, so an hourly check is plenty and the expired keys go within the
// hour.
const signingKeyMaintenanceInterval = time.Hour

// SigningKeyMaintenanceJobDefinition is the factory of the signing key ring maintenance
// (spec 2026-12-20-02).
type SigningKeyMaintenanceJobDefinition struct{}

// Type returns the job type.
func (d *SigningKeyMaintenanceJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeSigningKeyMaintenance
}

// SigningKeyMaintenanceJobConfig is the empty config of the job.
type SigningKeyMaintenanceJobConfig struct{}

// CreateJobRun builds an executable instance.
func (d *SigningKeyMaintenanceJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg SigningKeyMaintenanceJobConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}

	return &SigningKeyMaintenanceJobRun{}, nil
}

// SigningKeyMaintenanceJobRun is one execution of the maintenance.
type SigningKeyMaintenanceJobRun struct{}

// Run rotates the active signing key when it is older than
// auth.signing_key_rotation_interval (0 turns the rotation off), deletes the retired keys
// past their verify_until, then reschedules itself. It is global: concurrent
// instances converge on one rotation through the unique index on the active key.
func (r *SigningKeyMaintenanceJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	if jctx.AppConfig != nil {
		if err := maintainSigningKeys(ctx, jctx); err != nil {
			return err
		}
	}

	r.rescheduleSelf(ctx, jctx)

	return nil
}

func (r *SigningKeyMaintenanceJobRun) rescheduleSelf(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	scheduledAt := time.Now().Add(signingKeyMaintenanceInterval)

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeSigningKeyMaintenance), nil, &jobsvc.JobOptions{
		ScheduledAt: &scheduledAt,
	})
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to reschedule signing key maintenance", "error", err)
	}
}

// maintainSigningKeys runs one rotation-and-cleanup pass on each configured ring
// (session keys, then link keys).
func maintainSigningKeys(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	rings := []struct {
		keyType string
		source  signingkeys.Source
	}{
		{"session", jctx.AppConfig.Auth.Keys},
		{"link", jctx.AppConfig.Auth.LinkKeys},
	}

	for i := range rings {
		ring := &rings[i]
		maintainer, ok := ring.source.(signingkeys.Maintainer)
		if !ok {
			continue
		}

		rotated, deleted, err := maintainer.Maintain(ctx, jctx.AppConfig.Auth.SigningKeyRotationInterval)
		if err != nil {
			log.ErrorContext(ctx, "signing key maintenance failed", "type", ring.keyType, "error", err)

			return jobdef.NewRetryableError(err)
		}

		if rotated {
			log.WarnContext(ctx, "signing key rotated", "type", ring.keyType, "trigger", "automatic")
		}

		if deleted > 0 {
			log.InfoContext(ctx, "deleted expired signing keys", "type", ring.keyType, "count", deleted)
		}
	}

	return nil
}
