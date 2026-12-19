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

// IsTransientDBError reports whether err is a database slowness condition worth
// retrying rather than a server bug: a socket timeout, a context deadline or a
// Postgres query_canceled (57014).
func IsTransientDBError(err error) bool {
	if err == nil {
		return false
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	// pgdriver.Error satisfies this; matching on the method keeps it testable.
	var pgErr interface{ Field(k byte) string }
	if errors.As(err, &pgErr) && pgErr.Field('C') == pgQueryCanceled {
		return true
	}

	return false
}
