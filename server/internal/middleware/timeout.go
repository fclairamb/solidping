package middleware

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// aiAuthoringSegment marks the AI authoring endpoints (spec 2026-10-03-07):
// an agent loop of several LLM calls and script runs, bounded by its own
// budget (turn cap x per-call timeout) rather than the per-request one. They
// stay rate limited: only the timeout is lifted.
const aiAuthoringSegment = "/checks/ai/"

// auditExportSuffix marks the streamed audit-log export (spec 2026-12-13-12):
// a year of rows outlives the request timeout. Only the timeout is skipped; the
// normal per-user rate limit still applies.
const auditExportSuffix = "/events/export"

// evidencePackSuffix marks the streamed evidence pack (spec 2026-12-13-12),
// which builds a year of reports and exports before its last byte.
const evidencePackSuffix = "/evidence-pack"

// bulkApplyTimeout is the budget of a config-as-code apply or import
// (fclairamb/solidping-business#194). Such a request writes one check per
// manifest entry, and a first apply of several hundred checks outlives the
// per-request timeout: the client got a 504 while the server went on and
// committed every check. A bounded, longer budget lets a large manifest
// finish; the per-request one stays the floor when it is configured higher.
const bulkApplyTimeout = 5 * time.Minute

// bulkApplyTimeoutDetail replaces the generic 504 detail on those routes: the
// checks written before the deadline stay committed, and an apply is
// idempotent, so the caller must know a re-run is safe rather than read "failed".
const bulkApplyTimeoutDetail = "The apply took too long and may be partially committed; " +
	"re-running it is safe, it only applies what is still missing"

// isBulkApply matches the config-as-code write routes:
// POST /orgs/:org/apply, /orgs/:org/checks/apply, /orgs/:org/checks/import
// and /orgs/:org/checks/import/convert.
func isBulkApply(path string) bool {
	return strings.HasPrefix(path, "/api/v1/orgs/") &&
		(strings.HasSuffix(path, "/apply") || strings.HasSuffix(path, "/checks/import") ||
			strings.HasSuffix(path, "/checks/import/convert"))
}

// defaultTimeoutDetail is the detail of a 504 on every other route.
const defaultTimeoutDetail = "The server took too long to produce a response"

func isLongRunningAI(path string) bool {
	return strings.HasPrefix(path, "/api/v1/orgs/") &&
		(strings.Contains(path, aiAuthoringSegment) || strings.HasSuffix(path, auditExportSuffix) ||
			strings.HasSuffix(path, evidencePackSuffix))
}

// RequestTimeout returns a middleware that aborts a request with
// 504 REQUEST_TIMEOUT when the handler (plus any time it spent in earlier
// middlewares wrapped beneath this one) takes longer than maxDuration.
//
// A maxDuration of 0 disables the middleware: the handler runs unconditionally.
// Paths in excludedPrefixes (workers, heartbeat, /api/mgmt/, /metrics) and the
// realtime hint WebSocket (/api/v1/orgs/:org/events/ws) bypass the timeout —
// long-running worker endpoints, Prometheus scrapes and held-open WebSocket
// connections must not be capped.
func RequestTimeout(maxDuration time.Duration) func(httpx.HandlerFunc) httpx.HandlerFunc {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(writer http.ResponseWriter, req *http.Request) error {
			if maxDuration <= 0 || isExcluded(req.URL.Path) || isLongRunningAI(req.URL.Path) {
				return next(writer, req)
			}

			budget := maxDuration
			detail := defaultTimeoutDetail
			if isBulkApply(req.URL.Path) {
				budget = max(maxDuration, bulkApplyTimeout)
				detail = bulkApplyTimeoutDetail
			}

			ctx, cancel := context.WithTimeout(req.Context(), budget)
			defer cancel()

			req = req.WithContext(ctx)
			guarded := &timeoutWriter{ResponseWriter: writer, detail: detail}

			done := make(chan error, 1)
			go func() {
				done <- next(guarded, req)
			}()

			select {
			case err := <-done:
				return err
			case <-ctx.Done():
				// writeTimeout serializes the 504 response with the
				// still-running handler goroutine via the guard's mutex, and
				// only emits it if the handler has not already started writing.
				// This prevents both sides from mutating the shared http.Header
				// map at once ("fatal error: concurrent map writes").
				if guarded.writeTimeout() {
					// The 504 is on the wire and every future handler write is
					// a swallowed no-op, so returning is safe. Drain the
					// handler in the background — we cannot stop it, but we
					// have already responded to the client.
					go func() { <-done }() //nolint:errcheck // already answered, outcome irrelevant
					return nil
				}
				// The handler committed its own response before the deadline
				// and may still be streaming it. Returning now would let
				// net/http finish the request and recycle the connection's
				// write buffers while that write is in flight — a guaranteed
				// SIGSEGV (observed as a bufio.Writer nil dereference under
				// CI load). The request context is already canceled, so the
				// handler aborts at its next ctx-aware call; wait it out.
				return <-done
			}
		}
	}
}

// timeoutWriter guards the underlying ResponseWriter so the middleware and the
// handler cannot race on the response. It follows the standard library's
// http.TimeoutHandler pattern: the handler always writes into a *private*
// header map (never the connection's), so a handler that is still running in
// the background after a timeout can keep mutating headers without ever
// touching the same map as the 504 the middleware writes — eliminating the
// "fatal error: concurrent map writes" the shared map otherwise triggers.
//
// The two sides are mutually exclusive: whoever flips the writer first
// (handler via WriteHeader/Write, or the middleware via writeTimeout) wins;
// the loser's subsequent calls become no-ops. When the handler wins, the
// middleware must keep ServeHTTP alive until the handler returns (see
// RequestTimeout): net/http recycles the connection's write buffers the moment
// ServeHTTP returns, so returning under a still-streaming handler crashes the
// process.
type timeoutWriter struct {
	http.ResponseWriter

	header http.Header // private header map mutated by the handler
	detail string      // detail of the 504 body

	mu       sync.Mutex
	wroteHdr bool // handler has committed its header to the connection
	timedOut bool // the 504 has been (or is being) written
}

// Header returns the handler's private header map. Copied onto the real
// ResponseWriter only when the handler first writes (WriteHeader/Write).
func (w *timeoutWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *timeoutWriter) WriteHeader(status int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timedOut || w.wroteHdr {
		return
	}
	w.wroteHdr = true
	w.flushHeaderLocked()
	w.ResponseWriter.WriteHeader(status)
}

// Write forwards to the real writer while holding the mutex for the whole
// write. Releasing the lock before the underlying Write (as an earlier version
// did) reopens the crash this guard exists to prevent: writeTimeout could run
// in the gap, see no committed header, 504 and let the middleware return —
// recycling the connection's buffers under the in-flight write.
func (w *timeoutWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timedOut {
		return len(data), nil
	}
	if !w.wroteHdr {
		w.wroteHdr = true
		w.flushHeaderLocked()
	}
	return w.ResponseWriter.Write(data)
}

// flushHeaderLocked copies the handler's private header map onto the real
// response writer. Caller must hold w.mu.
func (w *timeoutWriter) flushHeaderLocked() {
	dst := w.ResponseWriter.Header()
	for k, vv := range w.header {
		dst[k] = vv
	}
}

// writeTimeout emits the 504 response, but only if the handler has not already
// committed its own header to the connection. It runs under the same mutex as
// the handler's WriteHeader/Write, and writes only to the real ResponseWriter's
// header map (never the handler's private one), so the two never collide.
//
// It reports whether the middleware now owns the response (the 504 was written,
// or a previous call already did): the caller may then return and leave the
// handler draining in the background. A false return means the handler
// committed a response first — the caller MUST wait for the handler to finish
// before returning, because the connection is still being written to.
func (w *timeoutWriter) writeTimeout() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timedOut {
		return true
	}
	if w.wroteHdr {
		return false
	}
	w.timedOut = true

	w.ResponseWriter.Header().Set("Content-Type", "application/json")
	w.ResponseWriter.WriteHeader(http.StatusGatewayTimeout)
	body, err := json.Marshal(base.ErrorResponse{
		Title:  "Request timed out",
		Code:   string(base.ErrorCodeRequestTimeout),
		Detail: w.detail,
	})
	if err == nil {
		_, _ = w.ResponseWriter.Write(body)
	}

	return true
}
