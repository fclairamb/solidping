package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// StatusRecorder wraps http.ResponseWriter to capture the response status
// code and body size, for metrics and for the HTTP access log. Defaults to 200
// since net/http auto-writes 200 if no WriteHeader call happens before the
// first Write.
type StatusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

// NewStatusRecorder wraps writer, with the status defaulting to 200.
func NewStatusRecorder(writer http.ResponseWriter) *StatusRecorder {
	return &StatusRecorder{ResponseWriter: writer, status: http.StatusOK}
}

// Status returns the status the client got. A handler that returned err
// without writing anything is answered with a 500 further up the chain, so
// that is what it reports then.
func (sr *StatusRecorder) Status(err error) int {
	if err != nil && !sr.wroteHeader {
		return http.StatusInternalServerError
	}

	return sr.status
}

// Bytes returns how many body bytes the handler wrote: the uncompressed size,
// since the gzip wrapper sits around the whole router.
func (sr *StatusRecorder) Bytes() int64 {
	return sr.bytes
}

// WriteHeader records the status code and forwards to the underlying writer.
func (sr *StatusRecorder) WriteHeader(code int) {
	if !sr.wroteHeader {
		sr.status = code
		sr.wroteHeader = true
	}
	sr.ResponseWriter.WriteHeader(code)
}

// Write defaults the status to 200 if WriteHeader was not called first,
// matching the net/http behavior.
func (sr *StatusRecorder) Write(b []byte) (int, error) {
	if !sr.wroteHeader {
		sr.status = http.StatusOK
		sr.wroteHeader = true
	}
	n, err := sr.ResponseWriter.Write(b)
	sr.bytes += int64(n)

	return n, err
}

// Flush forwards to the underlying writer when it supports flushing, so
// streaming handlers keep working through the metrics wrapper.
func (sr *StatusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap exposes the underlying writer for http.ResponseController, which
// walks Unwrap chains to find Flush/deadline support.
func (sr *StatusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

// HTTPMetrics is a middleware that records per-route HTTP
// duration and request-count metrics. Routes are taken from the matched
// pattern via httpx.RoutePattern(req) so cardinality stays bounded
// (one series per registered route, not per raw URL path).
func HTTPMetrics(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		start := time.Now()
		rec := NewStatusRecorder(writer)

		err := next(rec, req)

		// Some handlers return an error without writing a status; Status
		// reports that as 500 so the histogram doesn't lie. The error itself
		// is logged upstream by the logging middleware.
		status := rec.Status(err)

		prommetrics.RecordHTTPRequest(
			req.Method,
			httpx.RoutePattern(req),
			strconv.Itoa(status),
			time.Since(start).Seconds(),
		)

		return err
	}
}
