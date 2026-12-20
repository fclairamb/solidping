package jobtypes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/auditsystem"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// auditStreamSweepInterval is how often due audit streams are looked for.
const auditStreamSweepInterval = 30 * time.Second

// auditStreamSweepIntervalFor returns the configured sweep interval
// (SP_JOBS_AUDIT_STREAM_SWEEP_INTERVAL), or the 30 s default.
func auditStreamSweepIntervalFor(cfg *config.Config) time.Duration {
	if cfg != nil && cfg.Jobs.AuditStreamSweepInterval > 0 {
		return cfg.Jobs.AuditStreamSweepInterval
	}

	return auditStreamSweepInterval
}

// errAuditStreamUIDMissing is the config error of a delivery job without a stream.
var errAuditStreamUIDMissing = errors.New("audit stream delivery: streamUid is required")

// AuditStreamSweepJobDefinition is the factory for the audit stream sweep
// (spec 2026-12-16-02).
type AuditStreamSweepJobDefinition struct{}

// Type returns the sweep job type.
func (d *AuditStreamSweepJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeAuditStreamSweep
}

// CreateJobRun builds an executable instance.
func (d *AuditStreamSweepJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	cfg, err := decodeSweepConfig(config, "audit stream sweep")
	if err != nil {
		return nil, err
	}

	return &AuditStreamSweepJobRun{config: cfg}, nil
}

// AuditStreamSweepJobRun is the runtime state for one sweep.
type AuditStreamSweepJobRun struct {
	config sweepIntervalConfig
}

// Run enqueues one delivery per due stream with something to deliver, then
// reschedules itself through periodicSweep.
func (r *AuditStreamSweepJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	return periodicSweep{
		jobType:         jobdef.JobTypeAuditStreamSweep,
		defaultInterval: auditStreamSweepIntervalFor(jctx.AppConfig),
		config:          r.config,
		what:            "audit streams",
		logMessage:      "Enqueued audit stream deliveries",
		run: func(ctx context.Context, jctx *jobdef.JobContext) (int, bool, error) {
			if jctx.Services == nil || jctx.Services.Jobs == nil || jctx.DBService == nil {
				return 0, false, nil
			}

			now := jctx.ClockNow()

			// The failing notices first: a stream that stays down is told
			// to its admins whether or not it is due (spec 2026-12-16-04).
			if _, err := newAuditStreamNotifier(jctx).Notices(ctx, now); err != nil {
				jctx.Logger.WarnContext(ctx, "Audit stream failing notices could not run", "error", err)
			}

			// The server-wide streams tell the operator (spec 2026-12-16-07).
			if _, err := newSystemAuditStreamNotifier(jctx).Notices(ctx, now); err != nil {
				jctx.Logger.WarnContext(ctx, "Server-wide audit stream notices could not run", "error", err)
			}

			enqueued, err := auditstream.Sweep(ctx, jctx.DBService, jctx.AppConfig, now,
				func(ctx context.Context, streamUID string) error {
					return enqueueAuditStreamDelivery(ctx, jctx, streamUID)
				})

			return enqueued, true, err
		},
	}.execute(ctx, jctx)
}

// enqueueAuditStreamDelivery creates the delivery job of a stream. CreateJob
// dedupes a pending job of the same type and config, so a slow delivery does
// not stack copies.
func enqueueAuditStreamDelivery(ctx context.Context, jctx *jobdef.JobContext, streamUID string) error {
	config, err := json.Marshal(AuditStreamDeliveryJobConfig{StreamUID: streamUID})
	if err != nil {
		return fmt.Errorf("marshal audit stream delivery config: %w", err)
	}

	_, err = jctx.Services.Jobs.CreateJob(ctx, "", string(jobdef.JobTypeAuditStreamDelivery), config, nil)

	return err
}

// AuditStreamDeliveryJobDefinition is the factory for one stream's delivery.
type AuditStreamDeliveryJobDefinition struct{}

// Type returns the delivery job type.
func (d *AuditStreamDeliveryJobDefinition) Type() jobdef.JobType {
	return jobdef.JobTypeAuditStreamDelivery
}

// AuditStreamDeliveryJobConfig names the stream to deliver.
type AuditStreamDeliveryJobConfig struct {
	StreamUID string `json:"streamUid"`
}

// CreateJobRun builds an executable instance.
func (d *AuditStreamDeliveryJobDefinition) CreateJobRun(config json.RawMessage) (jobdef.JobRunner, error) {
	var cfg AuditStreamDeliveryJobConfig

	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, fmt.Errorf("invalid audit stream delivery config: %w", err)
		}
	}

	if cfg.StreamUID == "" {
		return nil, errAuditStreamUIDMissing
	}

	return &AuditStreamDeliveryJobRun{config: cfg}, nil
}

// AuditStreamDeliveryJobRun is the runtime state for one delivery.
type AuditStreamDeliveryJobRun struct {
	config AuditStreamDeliveryJobConfig
}

// Run delivers the stream. It always returns nil: a failed attempt is
// recorded on the stream with its own backoff, never retried by the worker.
func (r *AuditStreamDeliveryJobRun) Run(ctx context.Context, jctx *jobdef.JobContext) error {
	engine := NewAuditStreamEngine(ctx, jctx)

	if err := engine.Run(ctx, r.config.StreamUID); err != nil {
		jctx.Logger.WarnContext(ctx, "Audit stream delivery could not run",
			"streamUid", r.config.StreamUID, "error", err)
	}

	return nil
}

// NewAuditStreamEngine wires the delivery engine from a job context.
func NewAuditStreamEngine(ctx context.Context, jctx *jobdef.JobContext) *auditstream.Engine {
	engine := &auditstream.Engine{
		DB:            jctx.DBService,
		Renderer:      events.NewService(jctx.DBService),
		Sinks:         notifications.AuditSinkFor,
		Config:        jctx.AppConfig,
		Logger:        jctx.Logger,
		RetentionDays: resolveAuditRetentionDays(ctx, jctx, os.LookupEnv),
		OrgRetentionDays: func(ctx context.Context, orgUID string) int {
			return orgAuditRetentionDays(ctx, jctx, orgUID)
		},
		UpdateChannel:  webhookChannelUpdater(jctx),
		Now:            jctx.ClockNow,
		Notifier:       newAuditStreamNotifier(jctx),
		SystemNotifier: newSystemAuditStreamNotifier(jctx),
	}

	resolver := &auditsystem.Resolver{Config: jctx.AppConfig, Logger: jctx.Logger, Now: jctx.ClockNow}

	if jctx.Services != nil {
		engine.Creds = jctx.Services.Credentials
		engine.Guard = jctx.Services.EgressGuard

		if jctx.Services.AuditLogs != nil {
			resolver.AuditLogs = jctx.Services.AuditLogs
		}
	}

	engine.SystemSinks = resolver.Resolve

	return engine
}

// newSystemAuditStreamNotifier wires the operator notices of the server-wide
// audit streams from a job context (spec 2026-12-16-07 §5).
func newSystemAuditStreamNotifier(jctx *jobdef.JobContext) *auditstream.SystemNotifier {
	notifier := &auditstream.SystemNotifier{
		DB:     jctx.DBService,
		Logger: jctx.Logger,
		RetentionDays: func(ctx context.Context) int {
			return resolveAuditRetentionDays(ctx, jctx, os.LookupEnv)
		},
	}

	if jctx.AppConfig != nil {
		notifier.BaseURL = jctx.AppConfig.Server.BaseURL
	}

	return notifier
}

// reconcileSystemAuditStreams brings the server-wide stream rows in line with
// the configuration at startup (spec 2026-12-16-07 §1). The configuration was
// validated at boot; an error here is logged, never fatal to the startup job.
func reconcileSystemAuditStreams(ctx context.Context, jctx *jobdef.JobContext) {
	if jctx.AppConfig == nil || jctx.DBService == nil {
		return
	}

	specs, err := auditsystem.Specs(jctx.AppConfig)
	if err == nil {
		err = auditstream.ReconcileSystemStreams(ctx, jctx.DBService, specs, jctx.ClockNow(), jctx.Logger)
	}

	if err != nil {
		jctx.Logger.ErrorContext(ctx, "Server-wide audit streams could not be reconciled", "error", err)
	}
}

// newAuditStreamNotifier wires the failing and recovery notices of the audit
// streams from a job context (spec 2026-12-16-04).
func newAuditStreamNotifier(jctx *jobdef.JobContext) *auditstream.Notifier {
	notifier := &auditstream.Notifier{
		DB:     jctx.DBService,
		Config: jctx.AppConfig,
		Logger: jctx.Logger,
		RetentionDays: func(ctx context.Context, orgUID string) int {
			return orgAuditRetentionDays(ctx, jctx, orgUID)
		},
	}

	if jctx.Services != nil {
		notifier.Jobs = jctx.Services.Jobs
	}

	if jctx.AppConfig != nil {
		notifier.BaseURL = jctx.AppConfig.Server.BaseURL
	}

	return notifier
}
