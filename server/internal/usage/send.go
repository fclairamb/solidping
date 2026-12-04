package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/fclairamb/solidping/server/internal/httpclientpool"
	"github.com/fclairamb/solidping/server/internal/version"
)

// SendTimeout bounds one ping.
const SendTimeout = 10 * time.Second

// StatusError is a non-2xx answer from the receiver.
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return fmt.Sprintf("receiver answered HTTP %d", e.Code) }

// NewClient returns the outbound client (follows the proxy settings).
func NewClient() *http.Client {
	return httpclientpool.NewClient(SendTimeout)
}

// Send posts the report. Any 2xx is a success; the body is only drained.
func Send(ctx context.Context, client *http.Client, url string, report *Report) error {
	body, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encode usage report: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build usage request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", version.DefaultUserAgent())

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send usage report: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &StatusError{Code: resp.StatusCode}
	}

	return nil
}

// StatusOf renders a send outcome for usage.last_status: "ok", or
// "error: <HTTP status or network error class>". Never a response body, never
// the URL.
func StatusOf(err error) string {
	if err == nil {
		return "ok"
	}

	var statusErr *StatusError
	if errors.As(err, &statusErr) {
		return fmt.Sprintf("error: HTTP %d", statusErr.Code)
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "error: timeout"
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "error: dns"
	}

	return "error: network"
}
