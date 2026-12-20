// Package sloghook provides a bun query hook that logs queries using slog
// and emits Prometheus histograms for query latency.
package sloghook

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// defaultSlowQueryThrottleInterval bounds how often the same normalized
// statement can log a "slow SQL query" WARN. A slow query on a hot path is
// slow on every request, so without this a pathological statement floods the
// log; with it, it produces a steady trickle carrying a suppressed count
// instead.
const defaultSlowQueryThrottleInterval = time.Minute

// maxLoggedStatementBytes caps the SQL text carried by a log line. Container
// runtimes split log lines at 16 KiB, and a split JSON record is two lines no
// parser or level filter can use; a statement past this size is truncated
// with a "…" marker.
const maxLoggedStatementBytes = 2048

// QueryHook is a bun query hook that logs SQL queries via slog and
// observes query latency via Prometheus.
type QueryHook struct {
	// Verbose includes the full query in logs (may contain sensitive data).
	// Affects logging only; metrics are always emitted.
	Verbose bool

	// Backend is the label value used on Prometheus metrics
	// ("sqlite" or "postgres").
	Backend string

	// SlowThreshold logs a successful query at WARN when it takes at least
	// this long. Zero (the default zero value) disables slow-query logging
	// entirely — failures still log at WARN and everything else at DEBUG.
	SlowThreshold time.Duration

	// ThrottleInterval bounds how often the same normalized statement may
	// log a slow-query WARN. Zero (the default zero value) falls back to
	// defaultSlowQueryThrottleInterval; only tests override this.
	ThrottleInterval time.Duration

	// Now overrides the clock used for throttling (tests). Nil uses time.Now.
	Now func() time.Time

	mu sync.Mutex
	// slowQueries has no eviction, but is bounded by construction: the key is
	// the NORMALIZED statement (see normalizeStatement), so its size tracks
	// the number of distinct query shapes in the codebase — not traffic and
	// not argument values. A hot endpoint hammered by many requests, or the
	// same query run with many different WHERE values, still collapses to
	// one entry. This invariant depends on normalizeStatement actually
	// stripping literals; if that regressed (e.g. started leaving IDs or
	// timestamps in the key), this map would become traffic-proportional and
	// leak.
	slowQueries map[string]*slowQueryState
}

// slowQueryState tracks the last time a normalized statement logged a
// slow-query WARN, and how many occurrences were suppressed since.
type slowQueryState struct {
	lastLogged time.Time
	suppressed int
}

// New creates a new bun query hook. verbose controls whether full
// statements are written to slog; backend ("sqlite" or "postgres") is
// attached as a label to the emitted Prometheus metrics. slowThreshold logs
// a successful query at WARN once it takes at least that long; 0 disables
// slow-query logging.
func New(verbose bool, backend string, slowThreshold time.Duration) *QueryHook {
	return &QueryHook{Verbose: verbose, Backend: backend, SlowThreshold: slowThreshold}
}

// BeforeQuery is called before executing a query.
func (h *QueryHook) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

// AfterQuery is called after executing a query. Emits the query-latency
// histogram, increments busy-retry counter on contention errors, and writes
// a slog line at DEBUG (success, below threshold), WARN (slow success), or
// WARN (failure) level.
func (h *QueryHook) AfterQuery(ctx context.Context, event *bun.QueryEvent) {
	duration := time.Since(event.StartTime)
	operation := event.Operation()

	failed := event.Err != nil && !errors.Is(event.Err, sql.ErrNoRows)

	prommetrics.RecordDBQuery(operation, h.Backend, callsiteFromContext(ctx), duration.Seconds(), !failed)

	if failed && isContentionError(event.Err) {
		prommetrics.RecordDBBusyRetry(h.Backend)
	}

	attrs := []slog.Attr{
		slog.Duration("duration", duration),
		slog.String("operation", operation),
	}

	if h.Verbose {
		attrs = append(attrs, slog.String("query", truncateStatement(event.Query)))
	}

	switch {
	case failed && canceledByCaller(ctx, event.Err):
		attrs = append(attrs, slog.String("error", event.Err.Error()))
		slog.LogAttrs(ctx, slog.LevelDebug, "SQL query canceled", attrs...)
	case failed:
		attrs = append(attrs, slog.String("error", event.Err.Error()))
		slog.LogAttrs(ctx, slog.LevelWarn, "SQL query failed", attrs...)
	case h.SlowThreshold > 0 && duration >= h.SlowThreshold:
		h.logSlowQuery(ctx, event, attrs)
	default:
		slog.LogAttrs(ctx, slog.LevelDebug, "SQL query", attrs...)
	}
}

// canceledByCaller reports whether a query failed only because its context
// was canceled (a client that went away, or a shutdown). database/sql rolls a
// transaction back as soon as its context is canceled, so the COMMIT that
// follows fails with sql.ErrTxDone rather than context.Canceled. Neither is a
// database fault, so it logs at DEBUG instead of WARN. A deadline is not
// filtered: a timeout stays a WARN.
func canceledByCaller(ctx context.Context, err error) bool {
	if !errors.Is(ctx.Err(), context.Canceled) {
		return false
	}

	return errors.Is(err, context.Canceled) || errors.Is(err, sql.ErrTxDone)
}

// logSlowQuery emits the "slow SQL query" WARN, throttled to at most once
// per ThrottleInterval per normalized statement. The statement is always
// logged with literal values stripped (normalizeStatement), regardless of
// Verbose — Verbose only controls whether the separate raw "query" attr
// (already appended to attrs by the caller) is present, so a secret literal
// never reaches this line when Verbose is off.
func (h *QueryHook) logSlowQuery(ctx context.Context, event *bun.QueryEvent, attrs []slog.Attr) {
	statement := normalizeStatement(event.Query)
	interval := h.ThrottleInterval
	if interval <= 0 {
		interval = defaultSlowQueryThrottleInterval
	}

	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}

	h.mu.Lock()
	if h.slowQueries == nil {
		h.slowQueries = make(map[string]*slowQueryState)
	}

	state, seen := h.slowQueries[statement]
	if seen && now.Sub(state.lastLogged) < interval {
		state.suppressed++
		h.mu.Unlock()

		return
	}

	suppressed := 0
	if seen {
		suppressed = state.suppressed
	}

	h.slowQueries[statement] = &slowQueryState{lastLogged: now}
	h.mu.Unlock()

	attrs = append(attrs,
		slog.String("statement", truncateStatement(statement)),
		slog.Int("suppressed", suppressed),
	)
	slog.LogAttrs(ctx, slog.LevelWarn, "slow SQL query", attrs...)
}

// reStringLiteral and reNumberLiteral strip argument values from a SQL
// statement for logging: single-quoted string literals (with ” escapes)
// and bare numeric literals both collapse to a single placeholder. This is a
// heuristic, not a SQL parser, but it is sufficient to keep secrets and
// other row values out of the slow-query log line. Two shapes are
// deliberately not handled: backslash-escaped strings (non-standard-conforming
// Postgres mode, i.e. standard_conforming_strings=off) and dollar-quoted
// strings (`$$...$$`). Neither is ever produced by bun's query builder — bun
// always emits standard ” escaping and never dollar-quoting — so this is a
// known, considered gap rather than an oversight; it would need revisiting if
// a raw statement from outside bun's builder were ever fed through this hook.
var (
	reStringLiteral = regexp.MustCompile(`'(?:[^']|'')*'`)
	reNumberLiteral = regexp.MustCompile(`\b\d+(\.\d+)?\b`)

	// rePlaceholderRun matches a list of two or more placeholders, as left by
	// the literal stripping of an `IN ('a', 'b', …)` list or a VALUES row.
	rePlaceholderRun = regexp.MustCompile(`\?(?:\s*,\s*\?)+`)
	// reRowRun matches two or more collapsed rows, as left by a multi-row
	// VALUES list once each row went through rePlaceholderRun.
	reRowRun = regexp.MustCompile(`\(\?(?:, \.\.\.)?\)(?:\s*,\s*\(\?(?:, \.\.\.)?\))+`)
)

// normalizeStatement strips literal values from a SQL statement so the
// result is safe to log even when the query embedded sensitive data, and so
// occurrences of the "same" query with different argument values collapse to
// one throttle key. Lists of placeholders collapse to `?, ...` (and runs of
// such rows to `(?, ...), ...`), whatever their length: a query sent with 3
// or 5000 IDs is one shape, so one throttle key and one short log line.
func normalizeStatement(query string) string {
	normalized := reStringLiteral.ReplaceAllString(query, "?")
	normalized = reNumberLiteral.ReplaceAllString(normalized, "?")
	normalized = rePlaceholderRun.ReplaceAllString(normalized, "?, ...")
	normalized = reRowRun.ReplaceAllStringFunc(normalized, func(run string) string {
		end := strings.IndexByte(run, ')')

		return run[:end+1] + ", ..."
	})

	return normalized
}

// truncateStatement caps a statement at maxLoggedStatementBytes, cutting on a
// UTF-8 boundary and marking the cut with "…".
func truncateStatement(statement string) string {
	if len(statement) <= maxLoggedStatementBytes {
		return statement
	}

	cut := maxLoggedStatementBytes
	for cut > 0 && !utf8.RuneStart(statement[cut]) {
		cut--
	}

	return statement[:cut] + "…"
}

// isContentionError returns true for SQLite SQLITE_BUSY / SQLITE_LOCKED
// and Postgres serialization-failure / deadlock errors. Heuristic
// string-match because the bun-wrapped error doesn't reliably expose
// the underlying driver-specific error type across both backends.
func isContentionError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "database is locked"),
		strings.Contains(msg, "sqlite_busy"),
		strings.Contains(msg, "sqlite_locked"),
		strings.Contains(msg, "serialization_failure"),
		strings.Contains(msg, "deadlock detected"),
		strings.Contains(msg, "could not serialize access"):
		return true
	}
	return false
}
