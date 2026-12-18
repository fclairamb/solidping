package notifications_test

import (
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/notifications"
)

var (
	errDialTimeout = errors.New("dial tcp: i/o timeout")
	errBoom        = errors.New("boom")
	errBadPayload  = errors.New("slack webhook failed: status 400: invalid_payload")
)

func TestMaskCredentialURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw, want string
	}{
		{"https://hooks.slack.com/services/T0/B0/secret", "https://hooks.slack.com/…"},
		{"https://chat.googleapis.com/v1/spaces/X/messages?key=k&token=t", "https://chat.googleapis.com/…"},
		{"https://user:pass@example.com:8443/hooks/abc", "https://example.com:8443/…"},
		{"not a url", "…"},
		{"", "…"},
		{"://bad", "…"},
	}

	for _, tt := range tests {
		require.Equal(t, tt.want, notifications.MaskCredentialURL(tt.raw), tt.raw)
	}
}

func TestDeliveryErrorText(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Empty(notifications.DeliveryErrorText(nil))

	secretURL := "https://hooks.slack.com/services/T0/B0/secret"
	urlErr := &url.Error{Op: "Post", URL: secretURL, Err: errDialTimeout}
	wrapped := fmt.Errorf("sending slack webhook: %w", urlErr)

	text := notifications.DeliveryErrorText(wrapped)
	r.NotContains(text, "secret")
	r.NotContains(text, "/services/")
	r.Equal(`sending slack webhook: Post https://hooks.slack.com/…: dial tcp: i/o timeout`, text)

	// A nested *url.Error (a redirect to another URL) is masked too.
	inner := &url.Error{Op: "Get", URL: "https://example.com/next?token=abc", Err: errBoom}
	outer := &url.Error{Op: "Post", URL: "https://example.com/first/secret", Err: inner}
	text = notifications.DeliveryErrorText(outer)
	r.NotContains(text, "abc")
	r.NotContains(text, "secret")
	r.Contains(text, "example.com")

	// No URL in the chain: unchanged.
	plain := errBadPayload
	r.Equal(plain.Error(), notifications.DeliveryErrorText(plain))

	// An empty URL is left alone.
	r.Equal(`Post "": boom`, notifications.DeliveryErrorText(&url.Error{Op: "Post", Err: errBoom}))
}
