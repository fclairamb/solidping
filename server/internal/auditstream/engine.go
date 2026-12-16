package auditstream

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math/bits"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

const (
	// LeaseDuration is how long a delivery job holds a stream; renewed after
	// each slice.
	LeaseDuration = 2 * time.Minute
	// PageSize is how many events one read takes.
	PageSize = 100
	// MaxEventsPerRun bounds the events of one delivery job.
	MaxEventsPerRun = 500
	// MaxRunDuration bounds the duration of one delivery job.
	MaxRunDuration = 45 * time.Second
	// LastWordLimit is how long a stopping stream keeps trying to deliver its
	// last word before the change is applied anyway (§7).
	LastWordLimit = time.Hour
	// MaxErrorLength caps last_error.
	MaxErrorLength = 1000
	// retentionSlack keeps the retention skip to once per cleanup cycle: the
	// events_cleanup sweep runs daily, so a cursor less than a day behind the
	// horizon has lost nothing yet.
	retentionSlack = 24 * time.Hour
	// foldGrace is how long after its fold window a failed sign-in row is
	// still re-read (§6).
	foldGrace = time.Minute
	// defaultFoldWindow mirrors the default of audit.failed_login_fold_window_minutes.
	defaultFoldWindow = 10 * time.Minute
	// targetTypeIntegration is the audit target type of the stream events.
	targetTypeIntegration = "integration"
	// payloadKeyCount is the fold counter of an auth.login_failed payload.
	payloadKeyCount = "count"
)

// backoffSteps is the wait after the Nth consecutive failure; the last step
// repeats. It never gives up while the stream is enabled.
//
//nolint:gochecknoglobals // constant schedule
var backoffSteps = []time.Duration{
	30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour,
}

// BackoffStep returns the un-jittered wait after the given number of
// consecutive failures (1 for the first).
func BackoffStep(failures int) time.Duration {
	if failures < 1 {
		failures = 1
	}

	if failures > len(backoffSteps) {
		return backoffSteps[len(backoffSteps)-1]
	}

	return backoffSteps[failures-1]
}

// Engine delivers streams. One Engine serves one delivery job.
type Engine struct {
	DB       db.Service
	Renderer Renderer
	Sinks    SinkResolver
	Creds    credentials.Service
	Guard    *egress.Guard
	Config   *config.Config
	Logger   *slog.Logger
	// RetentionDays is the server audit retention (0 keeps forever), the
	// horizon of the server-wide streams.
	RetentionDays int
	// OrgRetentionDays resolves the retention of one organization (spec
	// 2026-12-16-32), the horizon of that organization's streams. Nil uses
	// RetentionDays.
	OrgRetentionDays func(ctx context.Context, orgUID string) int
	// UpdateChannel persists an integration a sink changed. May be nil.
	UpdateChannel func(ctx context.Context, channel *models.Integration) error
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Jitter spreads the backoff; jobsvc.Jitter when nil.
	Jitter func(time.Duration) time.Duration
	// Notifier sends the recovery notice on the first delivery after a
	// failing notice (spec 2026-12-16-04). Nil sends none.
	Notifier *Notifier
	// SystemSinks resolves the sink of a server-wide stream (spec
	// 2026-12-16-07). Nil, or false, pauses those streams.
	SystemSinks SystemSinkResolver
	// SystemNotifier tells the operator about a server-wide stream: its
	// recovery and a retention gap. Nil sends none.
	SystemNotifier *SystemNotifier

	// Budgets, overridable by tests; the package constants when zero.
	PageSize    int
	MaxEvents   int
	MaxDuration time.Duration
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}

	return time.Now()
}

// baseURL is the configured server.base_url, empty without a config.
func (e *Engine) baseURL() string {
	if e.Config == nil {
		return ""
	}

	return e.Config.Server.BaseURL
}

func (e *Engine) logger() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}

	return slog.Default()
}

func orDefault[T int | time.Duration](value, fallback T) T {
	if value > 0 {
		return value
	}

	return fallback
}

// Run delivers what a stream has pending, within the run budgets. It returns
// an error only when the stream could not even be read: delivery failures are
// the stream's business (backoff, last_error), never a job retry.
func (e *Engine) Run(ctx context.Context, streamUID string) error {
	stream, err := e.DB.GetAuditStream(ctx, streamUID)
	if err != nil {
		return err
	}

	if stream == nil || !stream.Enabled || (stream.IntegrationUID == nil && stream.SystemSink == nil) {
		return nil
	}

	if stream.FoldState == nil {
		stream.FoldState = map[string]models.AuditStreamFoldEntry{}
	}

	now := e.now()
	owner := uuid.New().String()

	won, err := e.DB.ClaimAuditStreamLease(ctx, stream.UID, owner, now.Add(LeaseDuration), now)
	if err != nil || !won {
		return err
	}

	job := &run{engine: e, stream: stream, owner: owner, started: now}

	if failed := job.execute(ctx); failed {
		return nil // the failure write released the lease
	}

	if job.deleted {
		return nil
	}

	return e.DB.ReleaseAuditStreamLease(ctx, stream.UID, owner, job.nextAttempt)
}

// run is the state of one delivery job.
type run struct {
	engine      *Engine
	stream      *models.AuditStream
	owner       string
	started     time.Time
	integration *models.Integration
	org         *models.Organization
	// orgs caches the organizations of a server-wide stream's events.
	orgs      map[string]*models.Organization
	sink      Sink
	target    *Target
	sinkName  string
	delivered int
	attempted bool
	deleted   bool
	failed    bool
	// recoveryChecked is set once the first success of the run looked for a
	// recovery notice to send.
	recoveryChecked bool
	nextAttempt     time.Time
}

// execute runs the stream once; it reports whether an attempt failed.
func (r *run) execute(ctx context.Context) bool {
	eng := r.engine
	r.nextAttempt = eng.now()

	if !r.load(ctx) {
		return r.failed
	}

	if failed := r.deliverFoldFollowUps(ctx); failed {
		return true
	}

	drained, failed := r.deliverBacklog(ctx)
	if failed {
		return true
	}

	stop := r.stream.StopAfterAt
	if stop != nil && drained && eng.now().Add(-base.SettleWindow).After(*stop) {
		r.applyStop(ctx)
	}

	return false
}

// load resolves the integration, org and sink, and applies the rules that
// stop a run before anything is sent: a stopping stream past its last-word
// limit, a paused stream, a type that cannot stream. False ends the run.
func (r *run) load(ctx context.Context) bool {
	eng := r.engine
	stream := r.stream

	if stream.SystemSink != nil {
		return r.loadSystem(ctx)
	}

	integration, err := eng.DB.GetChannelIncludingDeleted(ctx, *stream.IntegrationUID)
	if errors.Is(err, sql.ErrNoRows) {
		r.deleteStream(ctx)

		return false
	}

	if err != nil {
		eng.logger().WarnContext(ctx, "Audit stream: loading the integration failed", "streamUid", stream.UID, "error", err)

		return false
	}

	r.integration = integration

	if stream.StopAfterAt != nil {
		if eng.now().After(stream.StopAfterAt.Add(LastWordLimit)) {
			r.applyStop(ctx)

			return false
		}
	} else if !Usable(integration, eng.Config) {
		if integration.DeletedAt != nil {
			r.deleteStream(ctx)
		}

		return false // paused: cursor kept, resumes with the backlog
	}

	sink, ok := eng.Sinks(integration.Type)
	if !ok {
		return false
	}

	org, err := eng.DB.GetOrganization(ctx, integration.OrganizationUID)
	if err != nil {
		eng.logger().WarnContext(ctx, "Audit stream: loading the organization failed", "streamUid", stream.UID, "error", err)

		return false
	}

	r.org = org
	r.sink = sink
	r.sinkName = string(integration.Type)

	settings, err := credentials.OpenConnectionSettings(ctx, eng.Creds, integration)
	if err != nil {
		r.fail(ctx, nil, err)

		return false
	}

	opened := *integration
	opened.Settings = models.JSONMap(settings)
	r.target = &Target{
		Integration: &opened, Guard: eng.Guard, Logger: eng.logger(), UpdateChannel: eng.UpdateChannel,
		BaseURL: eng.baseURL(),
	}

	r.applyRetention(ctx)

	return true
}

// Usable reports whether a stream delivers through this integration outside
// a stop: present, enabled, and its type allowed by the operator policy.
func Usable(integration *models.Integration, cfg *config.Config) bool {
	return integration.DeletedAt == nil && integration.Enabled && cfg.IntegrationTypeAllowed(string(integration.Type))
}

// deliverBacklog sends the settled events after the cursor, page by page,
// within the run budgets. drained is true when nothing settled is left.
func (r *run) deliverBacklog(ctx context.Context) (bool, bool) {
	eng := r.engine
	pageSize := orDefault(eng.PageSize, PageSize)
	maxEvents := orDefault(eng.MaxEvents, MaxEventsPerRun)
	maxDuration := orDefault(eng.MaxDuration, MaxRunDuration)

	for r.delivered < maxEvents && eng.now().Sub(r.started) < maxDuration {
		filter := EventFilter(r.stream, min(pageSize, maxEvents-r.delivered))
		settled := eng.now().Add(-base.SettleWindow)
		filter.SettledBefore = &settled

		rows, err := ReadEvents(ctx, eng.DB, r.stream, filter)
		if err != nil {
			eng.logger().WarnContext(ctx, "Audit stream: reading the trail failed", "streamUid", r.stream.UID, "error", err)

			return false, false
		}

		if len(rows) == 0 {
			return true, false
		}

		if failed := r.deliverRows(ctx, rows, true); failed {
			return false, true
		}

		if len(rows) < filter.Limit {
			return true, false
		}
	}

	return false, false
}

// deliverRows hands rows to the sink in slices and persists after each one.
// advance moves the cursor; follow-ups (advance false) only update the fold
// state. It reports whether an attempt failed.
func (r *run) deliverRows(ctx context.Context, rows []*models.Event, advance bool) bool {
	wire := r.buildWire(ctx, rows)

	if !advance {
		for i := range wire {
			wire[i].DeliveryID = fmt.Sprintf("%s.%d", rows[i].UID, payloadCount(rows[i]))
		}
	}

	for start := 0; start < len(wire); {
		size := max(r.sink.MaxBatch(), 1)
		if r.stream.ConsecutiveFailures > 0 && !r.attempted {
			size = 1 // after a failure, offer the receiver one event
		}

		end := min(start+size, len(wire))
		r.attempted = true

		accepted, err := r.sink.Deliver(ctx, r.target, wire[start:end])
		accepted = max(0, min(accepted, end-start))

		if accepted > 0 {
			r.accept(ctx, rows[start:start+accepted], advance)
		}

		if err != nil {
			return r.fail(ctx, rows[start+accepted], err)
		}

		start = end
	}

	return false
}

// accept persists what the receiver took: the cursor (when advancing), the
// fold state, the success fields and a renewed lease.
func (r *run) accept(ctx context.Context, rows []*models.Event, advance bool) {
	eng := r.engine
	stream := r.stream
	now := eng.now()
	// The state before this success: failing_since and the cursor the late
	// events are counted from.
	before := *stream

	for _, row := range rows {
		if row.EventType == models.EventTypeAuthLoginFailed {
			stream.FoldState[row.UID] = models.AuditStreamFoldEntry{Count: payloadCount(row), CreatedAt: row.CreatedAt}
		}
	}

	if advance {
		last := rows[len(rows)-1]
		stream.CursorAt = last.CreatedAt
		stream.CursorUID = last.UID
	}

	stream.ConsecutiveFailures = 0
	r.delivered += len(rows)
	prommetrics.AuditStreamEventsDelivered.WithLabelValues(r.sinkName).Add(float64(len(rows)))

	err := eng.DB.SaveAuditStreamProgress(ctx, &models.AuditStreamProgress{
		UID: stream.UID, LeaseOwner: r.owner, CursorAt: stream.CursorAt, CursorUID: stream.CursorUID,
		FoldState: stream.FoldState, LeaseUntil: now.Add(LeaseDuration), Delivered: true, At: now,
	})
	if err != nil {
		eng.logger().WarnContext(ctx, "Audit stream: saving the cursor failed", "streamUid", stream.UID, "error", err)

		return
	}

	r.checkRecovery(ctx, &before, now)
}

// checkRecovery sends the recovery notice on the first success of a run that
// follows failures (spec 2026-12-16-04). A stopping stream sends none.
func (r *run) checkRecovery(ctx context.Context, before *models.AuditStream, now time.Time) {
	if r.recoveryChecked {
		return
	}

	r.recoveryChecked = true

	if before.ConsecutiveFailures == 0 && before.FirstNoticeAt == nil {
		return
	}

	if r.stream.SystemSink != nil {
		if r.engine.SystemNotifier != nil {
			r.engine.SystemNotifier.Recovered(ctx, before, now)
		}

		return
	}

	if r.engine.Notifier == nil || before.StopAfterAt != nil {
		return
	}

	r.engine.Notifier.Recovered(ctx, before, r.integration, now)
}

// fail records a failed attempt on row (nil when nothing was sent), schedules
// the next one by the backoff and releases the lease. Always true.
func (r *run) fail(ctx context.Context, row *models.Event, cause error) bool {
	eng := r.engine
	stream := r.stream
	now := eng.now()
	failures := stream.ConsecutiveFailures + 1

	failingSince := now
	if stream.FailingSince != nil && stream.ConsecutiveFailures > 0 {
		failingSince = *stream.FailingSince
	}

	jitter := eng.Jitter
	if jitter == nil {
		jitter = jobsvc.Jitter
	}

	wait := jitter(BackoffStep(failures))

	failure := &models.AuditStreamFailure{
		UID: stream.UID, LeaseOwner: r.owner, ConsecutiveFailures: failures, FailingSince: failingSince,
		Error: CapError(cause.Error()), At: now,
	}

	var statusErr *jobdef.HTTPStatusError
	if errors.As(cause, &statusErr) {
		failure.Status = &statusErr.StatusCode
		wait = max(wait, statusErr.RetryAfter)
	}

	if row != nil {
		failure.EventUID = row.UID
		failure.EventType = string(row.EventType)
	}

	failure.NextAttemptAt = now.Add(wait)

	prommetrics.AuditStreamDeliveryFailures.WithLabelValues(r.sinkName).Inc()

	// One line per failure would flood the log during a long outage: log the
	// 1st, 2nd, 4th, 8th... like the job worker collapses repeats.
	if bits.OnesCount(uint(failures)) == 1 {
		eng.logger().InfoContext(ctx, "Audit stream delivery failed",
			"streamUid", stream.UID, "sink", r.sinkName,
			"consecutiveFailures", failures, "error", failure.Error)
	}

	if err := eng.DB.SaveAuditStreamFailure(ctx, failure); err != nil {
		eng.logger().WarnContext(ctx, "Audit stream: saving the failure failed", "streamUid", stream.UID, "error", err)
	}

	r.failed = true

	return true
}

// CapError truncates an error message to MaxErrorLength characters.
func CapError(message string) string {
	if utf8.RuneCountInString(message) <= MaxErrorLength {
		return message
	}

	return string([]rune(message)[:MaxErrorLength])
}

// applyStop applies the change a stopping stream was waiting for (§7).
func (r *run) applyStop(ctx context.Context) {
	eng := r.engine
	stream := r.stream

	reason := ""
	if stream.StopReason != nil {
		reason = *stream.StopReason
	}

	update := &models.AuditStreamConfigUpdate{ClearStop: true}

	switch reason {
	case models.AuditStreamStopIntegrationDeleted:
		r.deleteStream(ctx)

		return
	case models.AuditStreamStopDisabled:
		disabled := false
		update.Enabled = &disabled
	}

	if err := eng.DB.UpdateAuditStreamConfig(ctx, stream.UID, update); err != nil {
		eng.logger().WarnContext(ctx, "Audit stream: applying the stop failed", "streamUid", stream.UID, "error", err)
	}
}

func (r *run) deleteStream(ctx context.Context) {
	if err := r.engine.DB.DeleteAuditStream(ctx, r.stream.UID); err != nil {
		r.engine.logger().WarnContext(ctx, "Audit stream: deleting the stream failed",
			"streamUid", r.stream.UID, "error", err)

		return
	}

	r.deleted = true
}

// streamRetentionDays is the retention that deleted the stream's events: its
// organization's for an organization stream, the server's otherwise.
func (eng *Engine) streamRetentionDays(ctx context.Context, stream *models.AuditStream) int {
	if eng.OrgRetentionDays != nil && stream.OrganizationUID != nil {
		return eng.OrgRetentionDays(ctx, *stream.OrganizationUID)
	}

	return eng.RetentionDays
}

// applyRetention moves a cursor that fell behind the audit retention horizon:
// those events were deleted before they could be delivered. It records one
// integration.audit_stream.skipped, which the stream then delivers.
func (r *run) applyRetention(ctx context.Context) {
	eng := r.engine
	stream := r.stream

	retentionDays := eng.streamRetentionDays(ctx, stream)
	if retentionDays <= 0 {
		return
	}

	now := eng.now()
	horizon := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)

	if !stream.CursorAt.Before(horizon.Add(-retentionSlack)) {
		return
	}

	from := stream.CursorAt
	stream.CursorAt = horizon
	stream.CursorUID = ""

	err := eng.DB.SaveAuditStreamProgress(ctx, &models.AuditStreamProgress{
		UID: stream.UID, LeaseOwner: r.owner, CursorAt: horizon, FoldState: stream.FoldState,
		LeaseUntil: now.Add(LeaseDuration), At: now,
	})
	if err != nil {
		eng.logger().WarnContext(ctx, "Audit stream: moving the cursor to the horizon failed",
			"streamUid", stream.UID, "error", err)

		return
	}

	if stream.SystemSink != nil {
		// No organization to record the skip in: the operator's log and
		// notice carry it (spec 2026-12-16-07 §1).
		eng.logger().WarnContext(ctx, "Audit stream: events were deleted by the retention before delivery",
			"sink", *stream.SystemSink, "from", from, "to", horizon)

		if eng.SystemNotifier != nil {
			eng.SystemNotifier.RetentionGap(ctx, stream, from, horizon)
		}

		return
	}

	RecordSkipped(ctx, eng.DB, r.integration, SkipReasonRetention, from, horizon, -1)
}

// deliverFoldFollowUps re-reads the failed sign-ins the stream delivered and
// re-delivers those whose count grew (§6), before any new event. Entries past
// their fold window are dropped once checked.
func (r *run) deliverFoldFollowUps(ctx context.Context) bool {
	eng := r.engine
	stream := r.stream

	if len(stream.FoldState) == 0 {
		return false
	}

	uids := make([]string, 0, len(stream.FoldState))
	for uid := range stream.FoldState {
		uids = append(uids, uid)
	}

	filter := &models.ListEventsFilter{UIDs: uids, Ascending: true}
	if stream.OrganizationUID != nil {
		filter.OrganizationUID = *stream.OrganizationUID
	}

	rows, err := ReadEvents(ctx, eng.DB, stream, filter)
	if err != nil {
		return false
	}

	present := make(map[string]bool, len(rows))
	grown := make([]*models.Event, 0, len(rows))

	for _, row := range rows {
		present[row.UID] = true
		if payloadCount(row) > stream.FoldState[row.UID].Count {
			grown = append(grown, row)
		}
	}

	if len(grown) > 0 {
		if failed := r.deliverRows(ctx, grown, false); failed {
			return true
		}
	}

	r.expireFoldEntries(ctx, present)

	return false
}

// expireFoldEntries drops the entries whose row is gone or whose fold window
// closed, and persists the state when it changed.
func (r *run) expireFoldEntries(ctx context.Context, present map[string]bool) {
	eng := r.engine
	stream := r.stream
	now := eng.now()
	window := defaultFoldWindow

	if eng.Config != nil && eng.Config.Audit.FailedLoginFoldWindowMinutes > 0 {
		window = time.Duration(eng.Config.Audit.FailedLoginFoldWindowMinutes) * time.Minute
	}

	changed := false

	for uid := range stream.FoldState {
		if !present[uid] || now.After(stream.FoldState[uid].CreatedAt.Add(window+foldGrace)) {
			delete(stream.FoldState, uid)

			changed = true
		}
	}

	if !changed {
		return
	}

	err := eng.DB.SaveAuditStreamProgress(ctx, &models.AuditStreamProgress{
		UID: stream.UID, LeaseOwner: r.owner, CursorAt: stream.CursorAt, CursorUID: stream.CursorUID,
		FoldState: stream.FoldState, LeaseUntil: now.Add(LeaseDuration), At: now,
	})
	if err != nil {
		eng.logger().WarnContext(ctx, "Audit stream: saving the fold state failed", "streamUid", stream.UID, "error", err)
	}
}

// payloadCount reads the fold counter of a failed sign-in (1 when absent).
func payloadCount(row *models.Event) int {
	switch count := row.Payload[payloadKeyCount].(type) {
	case int:
		return count
	case int64:
		return int(count)
	case float64:
		return int(count)
	default:
		return 1
	}
}

// Skip reasons of integration.audit_stream.skipped.
const (
	SkipReasonAdmin     = "admin"
	SkipReasonRetention = "retention"
	// MaxSkippedCount caps skipped_count.
	MaxSkippedCount = 10000
)

// RecordSkipped records integration.audit_stream.skipped. count < 0 omits
// skipped_count (retention: the rows are gone, nothing is left to count).
func RecordSkipped(
	ctx context.Context, store audit.EventStore, integration *models.Integration,
	reason string, from, to time.Time, count int,
) *models.Event {
	payload := models.JSONMap{
		"reason": reason,
		"from":   from.UTC().Format(time.RFC3339Nano),
		"to":     to.UTC().Format(time.RFC3339Nano),
	}

	if count >= 0 {
		payload["skipped_count"] = min(count, MaxSkippedCount)
	}

	return audit.Record(ctx, store, integration.OrganizationUID, models.EventTypeIntegrationAuditStreamSkipped,
		audit.Target{Type: targetTypeIntegration, UID: integration.UID, Name: integration.Name}, payload)
}
