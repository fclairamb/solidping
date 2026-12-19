package base

import (
	"context"
	"errors"
	"net"
)

// transientRetryAfterSeconds is the Retry-After hint sent with a 503.
const transientRetryAfterSeconds = 5

// pgQueryCanceled is the SQLSTATE of a statement canceled (statement_timeout
// or a cancel request).
const pgQueryCanceled = "57014"

// Kinds of transient database error, as logged when answering 503. The log
// carries one of these fixed strings rather than the error itself: the error
// text can echo request data (a password field among them), which must never
// reach the logs.
const (
	TransientKindDeadline      = "deadline_exceeded"
	TransientKindNetTimeout    = "network_timeout"
	TransientKindQueryCanceled = "query_canceled"
)

// TransientDBErrorKind classifies err as a transient database error and returns
// one of the TransientKind* constants, or "" when err is not transient.
func TransientDBErrorKind(err error) string {
	if err == nil {
		return ""
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return TransientKindDeadline
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return TransientKindNetTimeout
	}

	// pgdriver.Error satisfies this; matching on the method keeps it testable.
	var pgErr interface{ Field(k byte) string }
	if errors.As(err, &pgErr) && pgErr.Field('C') == pgQueryCanceled {
		return TransientKindQueryCanceled
	}

	return ""
}

// IsTransientDBError reports whether err is a database slowness condition worth
// retrying rather than a server bug: a socket timeout, a context deadline or a
// Postgres query_canceled (57014).
func IsTransientDBError(err error) bool {
	return TransientDBErrorKind(err) != ""
}
