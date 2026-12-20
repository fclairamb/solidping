package checkdomain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"
)

// defaultLookupRetryDelay is the pause before the single retry of a lookup
// that failed on a transient network error. WHOIS and RDAP servers throttle
// by resetting connections or answering 429: an immediate retry would be
// throttled the same way.
const defaultLookupRetryDelay = 2 * time.Second

// minRetryBudget is the time a retry needs, after its delay, to be worth
// starting before the check deadline.
const minRetryBudget = time.Second

// rdapHTTPError is a non-200 answer of an RDAP server.
type rdapHTTPError struct {
	what   string // "bootstrap fetch" or "domain query"
	status int
}

func (e *rdapHTTPError) Error() string {
	return fmt.Sprintf("%s: %s status %d", errRDAPRequestFailed, e.what, e.status)
}

func (e *rdapHTTPError) Unwrap() error { return errRDAPRequestFailed }

// isTransientLookupError reports whether err says the lookup service could not
// be reached or refused us for now (connection reset or refused, a dropped
// connection, a DNS failure of the server's name, an HTTP timeout, a 429 or a
// 5xx), as opposed to an answer about the domain itself. Such a failure tells
// nothing about the domain: it is retried once, and reported as an error
// rather than as a down domain. The check's own deadline is not transient:
// it is reported as a timeout.
func isTransientLookupError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	for _, errno := range []syscall.Errno{
		syscall.ECONNRESET, syscall.ECONNREFUSED, syscall.ECONNABORTED,
		syscall.EPIPE, syscall.ENETUNREACH, syscall.EHOSTUNREACH,
	} {
		if errors.Is(err, errno) {
			return true
		}
	}

	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}

	var httpErr *rdapHTTPError
	if errors.As(err, &httpErr) {
		return httpErr.status == http.StatusTooManyRequests || httpErr.status >= http.StatusInternalServerError
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return !dnsErr.IsNotFound
	}

	var netErr net.Error

	return errors.As(err, &netErr) && netErr.Timeout()
}

// retryTransient runs attempt, and once more after delay when it failed on a
// transient error and the context leaves time for a second attempt.
func retryTransient[T any](ctx context.Context, delay time.Duration, attempt func() (T, error)) (T, error) {
	value, err := attempt()
	if err == nil || !isTransientLookupError(err) || ctx.Err() != nil {
		return value, err
	}

	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < delay+minRetryBudget {
		return value, err
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return value, err
	case <-timer.C:
	}

	return attempt()
}
