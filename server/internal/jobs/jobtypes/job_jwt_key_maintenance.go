package jobtypes

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/jwtkeys"
)

// jwtKeyMaintenanceInterval is the self-reschedule delay: the rotation interval
// is in days, so an hourly check is plenty and the expired keys go within the
// hour.
const jwtKeyMaintenanceInterval = time.Hour

// JWTKeyMaintenanceJobDefinition is the factory of the JWT key ring maintenance
// (spec 2026-12-20-02).
type JWTKeyMaintenanceJobDefinition struct{}

// Type returns the job type.
func (d *JWTKeyMaintenanceJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeJWTKeyMaintenance
}

// JWTKeyMaintenanceJobConfig is the empty config of the job.
type JWTKeyMaintenanceJobConfig struct{}

// CreateJobRun builds an executable instance.
func (d *JWTKeyMaintenanceJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg JWTKeyMaintenanceJobConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}

	return &JWTKeyMaintenanceJobRun{}, nil
}

// JWTKeyMaintenanceJobRun is one execution of the maintenance.
type JWTKeyMaintenanceJobRun struct{}

// Run rotates the active JWT signing key when it is older than
// auth.jwt_rotation_interval (0 turns the rotation off), deletes the retired keys
// past their verify_until, then reschedules itself. It is global: concurrent
// instances converge on one rotation through the unique index on the active key.
func (r *JWTKeyMaintenanceJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	if jctx.AppConfig != nil {
		if err := maintainJWTKeys(ctx, jctx); err != nil {
			return err
		}
	}

	r.rescheduleSelf(ctx, jctx)

	return nil
}

func (r *JWTKeyMaintenanceJobRun) rescheduleSelf(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.Services == nil || jctx.Services.Jobs == nil {
		return
	}

	scheduledAt := time.Now().Add(jwtKeyMaintenanceInterval)

	_, err := jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeJWTKeyMaintenance), nil, &jobsvc.JobOptions{
		ScheduledAt: &scheduledAt,
	})
	if err != nil {
		jctx.Logger.WarnContext(ctx, "Failed to reschedule JWT key maintenance", "error", err)
	}
}

// maintainJWTKeys runs one rotation-and-cleanup pass on each configured ring
// (session keys, then link keys).
func maintainJWTKeys(ctx context.Context, jctx *jobdef.JobContext) error {
	log := jctx.Logger

	rings := []struct {
		keyType string
		source  jwtkeys.Source
	}{
		{"session", jctx.AppConfig.Auth.Keys},
		{"link", jctx.AppConfig.Auth.LinkKeys},
	}

	for i := range rings {
		ring := &rings[i]
		maintainer, ok := ring.source.(jwtkeys.Maintainer)
		if !ok {
			continue
		}

		rotated, deleted, err := maintainer.Maintain(ctx, jctx.AppConfig.Auth.JWTRotationInterval)
		if err != nil {
			log.ErrorContext(ctx, "JWT key maintenance failed", "type", ring.keyType, "error", err)

			return jobdef.NewRetryableError(err)
		}

		if rotated {
			log.WarnContext(ctx, "jwt signing key rotated", "type", ring.keyType, "trigger", "automatic")
		}

		if deleted > 0 {
			log.InfoContext(ctx, "deleted expired JWT signing keys", "type", ring.keyType, "count", deleted)
		}
	}

	return nil
}
