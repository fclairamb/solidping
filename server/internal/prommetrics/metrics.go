// Package prommetrics provides Prometheus metric definitions and recording helpers for SolidPing.
package prommetrics

import "github.com/prometheus/client_golang/prometheus"

// Prometheus metric label names used across multiple metrics.
const (
	labelCheckType    = "check_type"
	labelReason       = "reason"
	labelStatus       = "status"
	labelRegion       = "region"
	labelOrganization = "organization"
	labelEnabled      = "enabled"
	labelWorkerUID    = "worker_uid"
	labelBackend      = "backend"
	labelOperation    = "operation"
	labelCallsite     = "callsite"
	labelStage        = "stage"
	labelMethod       = "method"
	labelRoute        = "route"
	labelOutcome      = "outcome"
	labelJobType      = "job_type"
	labelTier         = "tier"
	labelLane         = "lane"
	labelMessageType  = "type"
	labelListener     = "listener"
	labelChannel      = "channel"
	labelSink         = "sink"
	labelEvent        = "event"
	labelContactType  = "contact_type"
	labelDetector     = "detector"
	labelSeverity     = "severity"
	labelProduct      = "product"
)

// Lane label values for CheckLaneClaims (spec 2026-07-01-03).
const (
	// LaneLabelFast is the lane label for fast-lane (lane 0) claims.
	LaneLabelFast = "fast"
	// LaneLabelSlow is the lane label for slow-lane (lane 1) claims.
	LaneLabelSlow = "slow"
)

//nolint:gochecknoglobals // Prometheus metrics are conventionally package-level vars
var (
	// CheckExecutions counts total check executions.
	CheckExecutions = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_check_executions_total",
			Help: "Total number of check executions",
		},
		[]string{labelCheckType, labelStatus, labelRegion, labelOrganization},
	)

	// CheckDuration observes check execution duration in seconds.
	CheckDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_check_duration_seconds",
			Help:    "Check execution duration in seconds",
			Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
		},
		[]string{labelCheckType, labelStatus, labelRegion, labelOrganization},
	)

	// SchedulingDelay observes delay between scheduled and actual execution time.
	SchedulingDelay = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_check_scheduling_delay_seconds",
			Help:    "Delay between scheduled and actual execution time",
			Buckets: []float64{0.1, 0.5, 1, 2, 5, 10, 30, 60},
		},
		[]string{labelRegion},
	)

	// WorkersActive is the live-worker count per CLOUD region, exactly as
	// checks.Service.RegionHealth computes it (spec 2026-09-25-01). It is
	// written by the per-minute region sweep (spec 2026-09-25-03: Reset, then
	// one series per cloud region), whatever the watchdog config says. That
	// sweep is its only writer — spec 03's proposed
	// `solidping_region_live_workers` would have meant exactly this, so it was
	// not added as a second name for the same number. Private (`@`) regions
	// are never exported: their slug is org-relative and one label would
	// merge every org's region of that name.
	WorkersActive = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_workers_active",
			Help: "Live workers serving each cloud region, as computed by the region health report. " +
				"Written every minute by the region sweep. Private regions are never exported.",
		},
		[]string{labelRegion},
	)

	// RegionDark is 1 while the region sweep holds a cloud region as dark
	// (assigned jobs and no live worker), 0 otherwise (spec 2026-09-25-03).
	// Every cloud region the report knows gets a series, so an alert on
	// `== 1` always has data to evaluate against.
	RegionDark = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_region_dark",
			Help: "1 while the region sweep holds this cloud region as dark (jobs assigned, no live worker), " +
				"0 otherwise. Private regions are never exported.",
		},
		[]string{labelRegion},
	)

	// ChecksStale is the number of checks currently in the `stale` ("No data")
	// status, by the region of their placement (spec 2026-09-25-02): one count
	// per check_jobs region, so a multi-region check counts once in each of its
	// regions. `any` stands for an any-region job (and for a stale check with
	// no job at all); every private (`@`) region folds into `private`, because
	// their slugs are org-relative and one label would merge orgs. Written by
	// the minute freshness sweep; a region that recovers is set back to 0
	// rather than dropped, so an alert on `> 0` keeps a series to evaluate.
	ChecksStale = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_checks_stale",
			Help: "Checks with no recent real result (status stale, UI \"No data\"), by placement region. " +
				"Private regions are folded into region=\"private\", any-region jobs into region=\"any\".",
		},
		[]string{labelRegion},
	)

	// RegionCheckCapacity and the three gauges below come from the daily
	// scheduling review (spec 2026-12-08-01), one series per job region, set
	// by the scheduling_review job. Private (`@`) regions fold into
	// region="private" and region-less jobs into region="any", as for
	// ChecksStale.
	RegionCheckCapacity = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_region_check_capacity",
			Help: "Runner slots reported by the live check workers serving a region (daily scheduling review).",
		},
		[]string{labelRegion},
	)
	// RegionCheckPeakBusy is the busiest second of a region's load, in runners.
	RegionCheckPeakBusy = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_region_check_peak_busy",
			Help: "Busiest second of a region's check load, in runners, after spreading (daily scheduling review).",
		},
		[]string{labelRegion},
	)
	// RegionCheckLoadPeakRatio is that busiest second over the mean.
	RegionCheckLoadPeakRatio = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_region_check_load_peak_ratio",
			Help: "Busiest second of a region's check load divided by its mean, after spreading (daily scheduling review).",
		},
		[]string{labelRegion},
	)
	// RegionSizingVerdict is -1 (remove workers), 0 (ok), 1 (add workers), or
	// NaN when unknown, so an alert on `== 1` always has a series.
	RegionSizingVerdict = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_region_sizing_verdict",
			Help: "Daily scheduling review verdict for a region: -1 remove workers, 0 ok, 1 add workers, NaN unknown.",
		},
		[]string{labelRegion},
	)

	// WorkerFreeRunners tracks available runner slots per worker.
	WorkerFreeRunners = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_worker_free_runners",
			Help: "Available runner slots per worker",
		},
		[]string{labelWorkerUID, labelRegion},
	)

	// CheckRunnerParked tracks runner slots per worker currently occupied by
	// a claimed job sleeping until its scheduled_at — claimed but not yet
	// due (spec 2026-07-05-08 D5). Visibility into how much of the pool the
	// bounded claim-ahead window (D3) is occupying; alongside
	// WorkerFreeRunners this distinguishes "idle" from "parked" instead of
	// both looking like "not free".
	CheckRunnerParked = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_check_runner_parked",
			Help: "Runner slots currently occupied by a claimed job sleeping until its scheduled time",
		},
		[]string{labelWorkerUID, labelRegion},
	)

	// WorkerJobsClaimed counts total jobs claimed by each worker.
	WorkerJobsClaimed = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_worker_jobs_claimed_total",
			Help: "Total jobs claimed by worker",
		},
		[]string{labelWorkerUID, labelRegion},
	)

	// CheckLeaseHeld observes how long a worker held a check-job lease, from
	// the claim to the release that follows the result (spec 2026-11-11-06).
	// Compared with the lease the claim granted (max(period, timeout) +
	// SP_CHECKERS_LEASE_MARGIN), it shows how much slack a region has left.
	CheckLeaseHeld = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_check_lease_held_seconds",
			Help:    "Time from a check job's claim to its lease release after the result, by region",
			Buckets: []float64{0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300},
		},
		[]string{labelRegion},
	)

	// CheckLeaseLost counts releases refused because the worker no longer
	// owned the lease: it expired and a peer re-claimed the job, so the check
	// ran twice (spec 2026-11-11-06). Non-zero on a region means its runs
	// outlive the lease: raise SP_CHECKERS_LEASE_MARGIN there.
	CheckLeaseLost = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_check_lease_lost_total",
			Help: "Check job lease releases refused because another worker had re-claimed the job, by region",
		},
		[]string{labelRegion},
	)

	// IncidentsActive tracks currently open incidents.
	IncidentsActive = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_incidents_active",
			Help: "Currently open incidents",
		},
		[]string{labelOrganization},
	)

	// IncidentsTotal counts total incidents created.
	IncidentsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_incidents_total",
			Help: "Total incidents created",
		},
		[]string{labelOrganization, labelCheckType},
	)

	// ChecksRateLimited counts check executions skipped because the
	// org's MaxChecksPerMinute entitlement was already drained for the
	// current bucket. Skipped jobs are simply rescheduled for next
	// period — no result row is written.
	ChecksRateLimited = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_checks_rate_limited_total",
			Help: "Total check executions skipped due to MaxChecksPerMinute entitlement",
		},
		[]string{labelOrganization},
	)

	// HTTPRateLimited counts requests intercepted by the per-IP HTTP rate or
	// concurrency limiters. The reason label has four values:
	//   "rate"               — rejected with 429: token bucket empty and slow lane full / waited out.
	//   "rate_delayed"       — succeeded after waiting in the rate-limit slow lane.
	//   "concurrency"        — rejected with 429: no slot free and waiting room full / waited out.
	//   "concurrency_queued" — succeeded after waiting for a concurrency slot.
	HTTPRateLimited = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_http_rate_limited_total",
			Help: "Total requests rejected or queued by the per-IP HTTP rate or concurrency limiter",
		},
		[]string{labelReason},
	)

	// HTTPRequestDuration observes HTTP handler latency by route pattern.
	HTTPRequestDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_http_request_duration_seconds",
			Help:    "HTTP handler duration in seconds, keyed by route pattern (low cardinality)",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
		},
		[]string{labelMethod, labelRoute, labelStatus},
	)

	// HTTPRequestsTotal counts HTTP requests by route pattern and status.
	HTTPRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_http_requests_total",
			Help: "Total HTTP requests by route pattern and status",
		},
		[]string{labelMethod, labelRoute, labelStatus},
	)

	// DBQueryDuration observes SQL query latency by operation, backend and
	// callsite. Recorded from the bun sloghook on every query (SELECT, INSERT,
	// UPDATE, DELETE, BEGIN/COMMIT). Status is "ok" or "error". callsite is a
	// low-cardinality label threaded through ctx by the calling package (see
	// internal/db/sloghook.WithCallsite) — bounded by construction to the
	// handful of packages that annotate their context, plus "unlabelled" for
	// everything else, so cardinality stays proportional to the number of
	// annotated call paths rather than to traffic or argument values.
	DBQueryDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_db_query_duration_seconds",
			Help:    "SQL query duration in seconds, by operation, backend and callsite",
			Buckets: []float64{0.0005, 0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5},
		},
		[]string{labelOperation, labelBackend, labelStatus, labelCallsite},
	)

	// ResultsRowCount gauges the total row count in the results table by
	// period_type (raw/hour/day/month), across all organizations. Refreshed on
	// the aggregation job's cadence (internal/jobs/jobtypes/job_aggregation.go),
	// never per-request — a table-wide COUNT(*) is exactly what this table
	// cannot afford on every page load. Makes ingest growth visible before it
	// crosses a shared_buffers cache cliff (spec 2026-08-17-04).
	ResultsRowCount = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			// Deliberately not "..._row_count": promlinter reserves the
			// "_count" suffix for histograms/summaries.
			Name: "solidping_results_rows",
			Help: "Total rows in the results table, by period_type",
		},
		[]string{"period_type"},
	)

	// DBBusyRetries counts SQLite SQLITE_BUSY and PostgreSQL
	// serialization-failure errors observed by the sloghook. A non-zero
	// rate indicates write contention; on SQLite it usually means the
	// 30s busy_timeout is being hit.
	DBBusyRetries = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_db_busy_retries_total",
			Help: "Database busy / serialization-failure errors (SQLite SQLITE_BUSY, PG 40001)",
		},
		[]string{labelBackend},
	)

	// CheckStageDuration breaks the per-check lifecycle into named stages
	// (claim, execute, save_result, process_incident, release_lease,
	// save_healthy_result, fetch). Lets us see where wall-clock time actually goes when
	// throughput plateaus.
	CheckStageDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_check_stage_duration_seconds",
			Help:    "Per-stage wall-clock duration inside the check execution lifecycle",
			Buckets: []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5, 30},
		},
		[]string{labelStage},
	)

	// ClaimJobsResult counts the outcome of each ClaimJobs call from
	// fetcherLoop. Distinguishes "jobs returned" from "no due jobs" and
	// "due jobs were locked by another worker / optimistic conflict".
	ClaimJobsResult = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_claim_jobs_result_total",
			Help: "Outcome of ClaimJobs calls (jobs, empty, lock_conflict, error)",
		},
		[]string{labelOutcome},
	)

	// CheckLaneClaims counts claimed check jobs by lane (fast | slow), the
	// per-lane companion to ClaimJobsResult (spec 2026-07-01-03 D6). A slow
	// lane pinned at zero while slow work is due means the reservation budget
	// is saturated (busySlow == pool − fast_lane_reserved) — the intended,
	// contained failure mode where slow checks degrade to best-effort while
	// fast checks stay on time.
	CheckLaneClaims = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_check_lane_claims_total",
			Help: "Check jobs claimed by the pool fetcher, by lane (fast, slow)",
		},
		[]string{labelLane},
	)

	// JobsProcessed counts background-jobs processed by the job worker,
	// labeled by job_type and terminal outcome (success | retried | failed).
	// job_type is bounded by the jobdef enum; never use job_uid, org, or error
	// text as labels (cardinality).
	JobsProcessed = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_jobs_processed_total",
			Help: "Total background jobs processed, by type and outcome",
		},
		[]string{labelJobType, labelOutcome},
	)

	// JobDuration observes background-job execution wall-clock duration in
	// seconds, labeled by job_type and outcome. Buckets span fast webhooks to
	// slow discovery fan-outs.
	JobDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_job_duration_seconds",
			Help:    "Background job execution duration in seconds, by type and outcome",
			Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120},
		},
		[]string{labelJobType, labelOutcome},
	)

	// JobSchedulingDelay observes the delay between a job's scheduled_at and the
	// time it actually started running (clamped >= 0) — the queue-lateness
	// signal, mirroring solidping_check_scheduling_delay_seconds.
	JobSchedulingDelay = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_job_scheduling_delay_seconds",
			Help:    "Delay between a job's scheduled time and when it started running",
			Buckets: []float64{0.1, 0.5, 1, 2, 5, 10, 30, 60, 300},
		},
		[]string{labelJobType},
	)

	// EmailDeliveryLatency observes the round-trip latency of a send-mode SMTP
	// probe email (spec 2026-08-19-04): time between the sending SMTP check's
	// X-SolidPing-Sent-At header and the receiving email check's JMAP
	// receivedAt. Only recorded when both headers are present and the
	// resulting latency passes the sanity clamp (non-negative, not absurdly
	// large) — see emailcheck/handler.go.
	EmailDeliveryLatency = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "solidping_email_delivery_latency_seconds",
			Help:    "Round-trip latency of a send-mode SMTP probe email from send to JMAP receipt",
			Buckets: []float64{0.5, 1, 2, 5, 10, 30, 60, 120, 300, 600, 1800},
		},
		[]string{labelOrganization},
	)

	// JobsQueueDepth is the point-in-time backlog of background jobs by status
	// (pending | running). Set by a periodic sampler that zero-fills statuses
	// with no rows so a drained status drops to 0 rather than going stale.
	JobsQueueDepth = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_jobs_queue_depth",
			Help: "Background-job queue depth by status (pending, running)",
		},
		[]string{labelStatus},
	)

	// JobsReaped counts jobs the stuck-job reaper recovered, by outcome
	// ("retried" = rescheduled via the retry chain, "failed" = retry cap
	// reached). A spike signals worker instability (orphaned jobs from
	// restarts/crashes/deploys), not normal operation.
	JobsReaped = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_jobs_reaped_total",
			Help: "Total background jobs recovered by the stuck-job reaper, by outcome (retried, failed)",
		},
		[]string{labelOutcome},
	)

	// JobsLeaseLost counts terminal job writes the worker discarded because the
	// reaper had already moved the row out of 'running' (the worker lost its
	// job to the reaper). Non-zero means the stuck-timeout is firing on jobs
	// that were still alive — consider raising SP_JOBS_STUCK_TIMEOUT.
	JobsLeaseLost = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_jobs_lease_lost_total",
			Help: "Worker terminal writes discarded because the reaper already transitioned the job, by job type",
		},
		[]string{labelJobType},
	)

	// ResultsReaped counts raw results the abandoned-result reaper finalized
	// from a stale created marker into a terminal error (spec 2026-08-18-03).
	// A spike signals a worker that crashed or restarted mid-cycle across many
	// checks, not normal operation — these results are deliberately excluded
	// from availability, so a spike here should never itself be read as a
	// customer-facing availability dip.
	ResultsReaped = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_results_reaped_total",
			Help: "Total raw results finalized by the abandoned-result reaper (stale created rows)",
		},
	)

	// ArchivedRows counts the result rows written to the Vortex archive of
	// compacted results (spec 2026-11-25-01), by target tier (hour, day).
	ArchivedRows = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_archive_rows_total",
			Help: "Result rows archived as Vortex files before compaction deleted them, by target tier",
		},
		[]string{labelTier},
	)
	// ArchivedBytes counts the bytes of archive files written, by target tier.
	ArchivedBytes = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_archive_bytes_total",
			Help: "Bytes of Vortex archive files written, by target tier",
		},
		[]string{labelTier},
	)
	// ArchiveFailures counts failed archive writes, by target tier. A failure
	// keeps the source rows: compaction of that bucket stalls until the storage
	// answers again, so a non-zero rate means the results table is growing.
	ArchiveFailures = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_archive_failures_total",
			Help: "Archive writes that failed (the compaction was rolled back), by target tier",
		},
		[]string{labelTier},
	)

	// RealtimeConnections tracks currently open realtime hint WebSocket
	// connections. Global gauge — no per-org label so cardinality stays bounded.
	RealtimeConnections = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_realtime_connections",
			Help: "Currently open realtime hint stream connections",
		},
	)

	// RealtimeHintsPublished counts org hint events published to the notifier
	// bus (after coalescing).
	RealtimeHintsPublished = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_realtime_hints_published_total",
			Help: "Total org hint events published to the notifier bus",
		},
	)

	// RealtimeHintsCoalesced counts hint publications absorbed by the
	// leading-edge coalescer (merged into a pending per-org dirty set instead
	// of producing an immediate bus publish).
	RealtimeHintsCoalesced = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_realtime_hints_coalesced_total",
			Help: "Total hint publications merged by the coalescer instead of published immediately",
		},
	)

	// RealtimeHintsDelivered counts hint deliveries to local stream
	// subscribers (one increment per subscriber that received a hint).
	RealtimeHintsDelivered = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_realtime_hints_delivered_total",
			Help: "Total hint events delivered to local realtime stream subscribers",
		},
	)

	// RealtimeSubscriptions tracks currently active per-connection scope
	// subscriptions (sum across every open connection). Global gauge — no
	// per-org label so cardinality stays bounded.
	RealtimeSubscriptions = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_realtime_subscriptions",
			Help: "Currently active realtime scope subscriptions across all connections",
		},
	)

	// RealtimeMessagesReceived counts client->server WebSocket messages
	// processed by the realtime handler, labeled by message type (auth,
	// subscribe, unsubscribe, and unknown/malformed).
	RealtimeMessagesReceived = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_realtime_messages_received_total",
			Help: "Total client->server realtime WebSocket messages processed, by type",
		},
		[]string{labelMessageType},
	)

	// CheckRunnerAbandoned counts checker executions the watchdog gave up on
	// because the checker did not honor its context deadline within
	// execTimeout + abandonGrace (spec 2026-07-05-05 D1/D3). A lost runner
	// goroutine is otherwise silent and cumulative; this is the loud signal.
	CheckRunnerAbandoned = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_check_runner_abandoned_total",
			Help: "Total checker executions abandoned by the watchdog, by reason " +
				"(ignored_context, connection_lost or process_paused)",
		},
		[]string{labelCheckType, labelReason},
	)

	// CheckRunnerAbandonedActive gauges checker goroutines currently
	// abandoned-but-still-running: incremented when the watchdog gives up on
	// an execution, decremented by the child goroutine's own deferred
	// cleanup if it ever returns (normally or via a late panic). Non-zero
	// for longer than a few executions means leaked goroutines are
	// accumulating (the exact failure mode from the 2026-07-04/05
	// incident) — this is the direct "leaked goroutines right now" signal
	// that was invisible then. No labels: a single fleet-wide count per D3.
	CheckRunnerAbandonedActive = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_check_runner_abandoned_active",
			Help: "Checker goroutines currently abandoned by the watchdog but still running (leaked)",
		},
	)

	// TLSEdgeConnections counts connections classified by the TLS edge's
	// fallback splitter, per listener ("http"/"https") and outcome
	// ("local", "forwarded", "refused", "dial_failed"). A chained deployment
	// is otherwise silent: without this, "the downstream instance stopped
	// getting traffic" and "the next hop is unreachable" look identical.
	TLSEdgeConnections = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_tlsedge_connections_total",
			Help: "Connections classified by the TLS edge fallback splitter",
		},
		[]string{labelListener, labelOutcome},
	)

	// SupportCapture counts inbound human messages the support inbox tried to
	// capture, per channel and outcome ("captured", "deduplicated", "throttled",
	// "failed"). Capture is best-effort for the request — a failure must never
	// break the channel it came from — so without a counter a silent capture
	// outage is indistinguishable from nobody writing in (spec 2026-08-22-02).
	SupportCapture = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_support_capture_total",
			Help: "Inbound support messages by channel and capture outcome",
		},
		[]string{labelChannel, labelOutcome},
	)

	// SupportMirror counts the notification emails mirroring captured messages
	// to the support mailbox, by outcome ("sent", "folded", "throttled",
	// "failed", "disabled").
	SupportMirror = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_support_mirror_total",
			Help: "Support-inbox mirror notifications by outcome",
		},
		[]string{labelOutcome},
	)

	// OperatorNotice counts instance-level operator notices by event
	// ("support.message", "user.registered", "watchdog.digest", "test"),
	// contact type and outcome ("sent", "failed", "skipped"). Mirrors
	// solidping_support_mirror_total: a notice that never reaches anybody is
	// otherwise indistinguishable from an instance where nothing happened.
	OperatorNotice = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_operator_notice_total",
			Help: "Operator notices by event, contact type and delivery outcome",
		},
		[]string{labelEvent, labelContactType, labelOutcome},
	)

	// SupportDMUnavailable reports how many connected integrations cannot
	// deliver direct messages because they were installed before the DM scope
	// existed and have not been re-authorized.
	//
	// It is the observable half of "degrade cleanly". Slack does not grant new
	// scopes to an existing install, so such a workspace simply never delivers
	// message.im — which from the inbox looks exactly like nobody writing in. A
	// gauge rather than a counter because this is a STATE (how many workspaces
	// still owe a reinstall), not an event stream.
	SupportDMUnavailable = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_support_dm_unavailable",
			Help: "Connected integrations whose DM capture needs a reinstall to work",
		},
		[]string{labelChannel},
	)

	// OrgProviderLinksDangling reports how many LIVE organization_providers rows
	// point at an organization that no longer resolves.
	//
	// Same "degrade cleanly and observably" treatment as SupportDMUnavailable,
	// and for a failure mode that is even quieter: such a link silently wins the
	// partial unique lookup on (provider_type, provider_id), so the workspace or
	// guild behind it cannot sign in or reinstall, and the only symptom is a
	// server-side error nobody reads. The healers clear a row the moment someone
	// tries again — this gauge is what makes the rows visible BEFORE that.
	//
	// A gauge, not a counter: it is a state (how many rows are dangling right
	// now), sampled once at boot.
	OrgProviderLinksDangling = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_org_provider_links_dangling",
			Help: "Live organization_providers rows whose organization no longer resolves",
		},
	)

	// WatchdogAnomalies reports how many platform anomalies the hourly
	// watchdog found, per detector and severity (spec 2026-08-24-10).
	//
	// This is the OUT-OF-BAND half of the watchdog. The in-band digest is
	// delivered by the very process it is monitoring, which is better than
	// nothing but must never be the only signal: if the API is what broke, the
	// message reporting it does not go out. A scraped gauge lets an external
	// Prometheus alert on the same facts without depending on us at all.
	WatchdogAnomalies = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_watchdog_anomalies",
			Help: "Platform anomalies found by the last watchdog run, by detector and severity",
		},
		[]string{labelDetector, labelSeverity},
	)

	// WatchdogStrandedJobs is the total overdue-job count across every region
	// the watchdog reported as dark or backlogged. 419 stranded jobs is the
	// single number that told the story on 2026-08-24, so it gets its own
	// series rather than living inside a label.
	WatchdogStrandedJobs = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_watchdog_stranded_jobs",
			Help: "Overdue check_jobs across every region the watchdog flagged",
		},
	)

	// WatchdogStaleIncidents is the count of active incidents whose check has
	// stopped producing results — the "frozen incident" symptom.
	WatchdogStaleIncidents = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_watchdog_stale_incidents",
			Help: "Active incidents whose check has produced no result for longer than its staleness threshold",
		},
	)

	// WatchdogDetectorFailures counts detector errors. A detector that cannot
	// run is a blind spot, and a blind spot in the thing that watches for
	// blind spots has to be visible from outside.
	WatchdogDetectorFailures = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_watchdog_detector_failures_total",
			Help: "Watchdog detector runs that ended in an error",
		},
		[]string{labelDetector},
	)

	// WatchdogLastRun is the unix timestamp of the last completed watchdog
	// run. Its absence or staleness is itself alertable — a watchdog that
	// stopped running is exactly the failure nobody notices.
	WatchdogLastRun = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_watchdog_last_run_timestamp_seconds",
			Help: "Unix timestamp of the last completed platform watchdog run",
		},
	)

	// HeartbeatPushBeats counts beats seen by the embedded TCP/UDP heartbeat
	// listeners. transport is "tcp" or "udp"; outcome is one of:
	//   "accepted"     — verified and recorded as a heartbeat result.
	//   "malformed"    — did not parse as an SP1/SP2 line.
	//   "rejected"     — parsed but refused (unknown target, bad token, bad
	//                    MAC, replayed counter, stale timestamp, require_hmac).
	//                    Deliberately ONE bucket: the wire must not distinguish
	//                    these, and neither should a dashboard that someone
	//                    might screenshot into a ticket.
	//   "rate_limited" — dropped by the per-source-IP budget before parsing.
	//   "error"        — an internal fault (a database failure), the only
	//                    outcome worth alerting on.
	HeartbeatPushBeats = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_heartbeat_push_beats_total",
			Help: "Total beats seen by the embedded TCP/UDP heartbeat listeners, by transport and outcome",
		},
		[]string{"transport", "outcome"},
	)

	// StatusPageMemoHits counts public status-page reads answered from the
	// in-process memo (spec 2026-09-22-09), by product ("page", "summary").
	//
	// The hit/miss pair is the only way to tell a memo that is absorbing an
	// incident spike from one that is being invalidated out of existence by a
	// write loop, and those two look identical in a latency graph.
	StatusPageMemoHits = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_statuspage_memo_hits_total",
			Help: "Public status-page reads served from the in-process view memo, by product",
		},
		[]string{labelProduct},
	)

	// StatusPageMemoMisses counts public status-page reads that had to compute
	// their view. Counted per CALLER, not per computation: fifty concurrent
	// readers of a cold page are fifty misses and (see
	// StatusPageMemoSingleflightShared) one computation.
	StatusPageMemoMisses = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_statuspage_memo_misses_total",
			Help: "Public status-page reads that had to compute the view, by product",
		},
		[]string{labelProduct},
	)

	// StatusPageMemoSingleflightShared counts reads whose computation was
	// collapsed with at least one other in-flight read of the same view. This is
	// the metric that shows the thundering-herd protection working: it rises
	// precisely when everybody opens the status page at once.
	StatusPageMemoSingleflightShared = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_statuspage_memo_singleflight_shared_total",
			Help: "Public status-page reads whose view computation was shared with a concurrent read, by product",
		},
		[]string{labelProduct},
	)

	// HeartbeatPushConnections counts TCP connections accepted by the embedded
	// heartbeat listener, and those refused because the connection cap was
	// already reached ("refused").
	HeartbeatPushConnections = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_heartbeat_push_connections_total",
			Help: "Total TCP connections handled by the embedded heartbeat listener, by outcome",
		},
		[]string{"outcome"},
	)

	// AgentWSConnStale counts agent WebSocket connections going live → stale:
	// a keepalive probe went unanswered (spec 2026-09-28-03). A stale
	// connection recovers on its next observed frame, ping or pong; only a
	// second consecutive silent cycle closes it.
	AgentWSConnStale = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_agent_ws_conn_stale_total",
			Help: "Agent WebSocket connections that went stale (a keepalive probe went unanswered)",
		},
	)

	// AgentWSConnClosed counts agent WebSocket connections ended, by the
	// recorded disconnect reason (ping_timeout, revoked, server_shutdown,
	// error). A burst of reason="ping_timeout" is the flapping signature.
	AgentWSConnClosed = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_agent_ws_conn_closed_total",
			Help: "Agent WebSocket connections closed, by disconnect reason",
		},
		[]string{labelReason},
	)

	// AgentWSReconnects counts agent WebSocket reconnects (signed-header
	// connections, as opposed to first-time enrollments).
	AgentWSReconnects = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_agent_ws_reconnects_total",
			Help: "Agent WebSocket reconnections (signed reconnects, not enrollments)",
		},
	)

	// BrokerConnections is how many connections of broker checks this process
	// keeps between runs (spec 2026-12-13-07), by state: "alive", or "lost"
	// for one that broke and waits for the next run of its check to be
	// reopened.
	BrokerConnections = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "solidping_broker_connections",
			Help: "Connections of broker checks kept between runs by this process, by state",
		},
		[]string{"state"},
	)

	// BrokerConnectionsOpened counts the connections broker checks opened to
	// keep. A check that keeps reopening its connection shows here.
	BrokerConnectionsOpened = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_broker_connections_opened_total",
			Help: "Connections opened by broker checks to be kept between runs",
		},
	)

	// BrokerSignals counts the signals recorded for listening checks: at most
	// one per listening check and per run of its broker check.
	BrokerSignals = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_broker_signals_total",
			Help: "Signals recorded for listening checks",
		},
	)

	// BrokerMessages counts the messages those signals stand for.
	BrokerMessages = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_broker_messages_total",
			Help: "Messages accepted by listening checks",
		},
	)

	// BrokerTakeovers counts the runs of a broker check that moved its kept
	// connection to another worker, after the one that held it went away.
	BrokerTakeovers = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "solidping_broker_takeovers_total",
			Help: "Broker checks whose kept connection moved to another worker",
		},
	)

	// AgentLegacySignatureRequests counts agent requests still authenticated
	// with the legacy v1 signature, by channel ("http" for the signed plain
	// HTTP calls, "reconnect" for the WebSocket reconnect). The deprecation
	// WARN is throttled per agent, so this is what shows the legacy channel
	// going quiet before it is removed.
	AgentLegacySignatureRequests = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_agent_legacy_signature_requests_total",
			Help: "Agent requests authenticated with the deprecated v1 signature, by channel",
		},
		[]string{labelChannel},
	)

	// AuditStreamEventsDelivered counts the audit events receivers accepted
	// from audit streams, by sink type (spec 2026-12-16-02). No org or
	// integration label: the cardinality would follow the customer count.
	AuditStreamEventsDelivered = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_audit_stream_events_delivered_total",
			Help: "Audit events accepted by the receivers of audit streams, by sink type.",
		},
		[]string{labelSink},
	)

	// AuditStreamDeliveryFailures counts failed audit stream delivery
	// attempts, by sink type.
	AuditStreamDeliveryFailures = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "solidping_audit_stream_delivery_failures_total",
			Help: "Failed audit stream delivery attempts, by sink type.",
		},
		[]string{labelSink},
	)

	// AuditStreamFailing is the number of enabled audit streams whose last
	// attempt failed. Written by the audit stream sweep every 30 s.
	AuditStreamFailing = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "solidping_audit_stream_failing",
			Help: "Enabled audit streams with a failure since their last success. Written by the audit stream sweep.",
		},
	)

	allCollectors = []prometheus.Collector{
		SupportCapture, SupportMirror, SupportDMUnavailable, OrgProviderLinksDangling,
		OperatorNotice,
		WatchdogAnomalies, WatchdogStrandedJobs, WatchdogStaleIncidents,
		WatchdogDetectorFailures, WatchdogLastRun,
		CheckExecutions, CheckDuration, SchedulingDelay,
		WorkersActive, RegionDark, ChecksStale, WorkerFreeRunners, CheckRunnerParked, WorkerJobsClaimed,
		CheckLeaseHeld, CheckLeaseLost,
		IncidentsActive, IncidentsTotal,
		ChecksRateLimited,
		HTTPRateLimited,
		HTTPRequestDuration, HTTPRequestsTotal,
		DBQueryDuration, DBBusyRetries, ResultsRowCount,
		CheckStageDuration, ClaimJobsResult, CheckLaneClaims,
		JobsProcessed, JobDuration, JobSchedulingDelay, JobsQueueDepth,
		EmailDeliveryLatency,
		JobsReaped, JobsLeaseLost, ResultsReaped,
		ArchivedRows, ArchivedBytes, ArchiveFailures,
		RealtimeConnections, RealtimeHintsPublished,
		RealtimeHintsCoalesced, RealtimeHintsDelivered,
		RealtimeSubscriptions, RealtimeMessagesReceived,
		CheckRunnerAbandoned, CheckRunnerAbandonedActive,
		TLSEdgeConnections,
		HeartbeatPushBeats, HeartbeatPushConnections,
		StatusPageMemoHits, StatusPageMemoMisses, StatusPageMemoSingleflightShared,
		AgentWSConnStale, AgentWSConnClosed, AgentWSReconnects,
		AgentLegacySignatureRequests,
		AuditStreamEventsDelivered, AuditStreamDeliveryFailures, AuditStreamFailing,
		BrokerConnections, BrokerConnectionsOpened, BrokerSignals, BrokerMessages, BrokerTakeovers,
		RegionCheckCapacity,
		RegionCheckPeakBusy,
		RegionCheckLoadPeakRatio,
		RegionSizingVerdict,
	}
)

// Register registers all SolidPing metrics with the given registerer, plus the
// Go runtime and process collectors (heap/RSS/goroutine/GC time series) that
// memory leak detection depends on. Called for every node role so the API
// server and worker expose the same /metrics surface.
func Register(reg prometheus.Registerer) {
	for _, c := range allCollectors {
		reg.MustRegister(c)
	}
	registerRuntimeCollectors(reg)
	// The Linux /proc + cgroup breakdown. Namespaced solidping_*, so it cannot
	// collide with the Go/process collectors just registered; emits nothing at
	// all where the sources are absent (macOS dev).
	reg.MustRegister(NewMemInfoCollector())
}
