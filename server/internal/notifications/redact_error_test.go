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

func TestMaskCredentialURLsInText(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The *url.Error shape a webhook test surfaces to a member: the URL is
	// quoted, and the quote and everything after it must survive.
	r.Equal(
		`Post "https://webhook.invalid/…": dial tcp: connection refused`,
		notifications.MaskCredentialURLsInText(
			`Post "https://webhook.invalid/SECRET_PATH?token=SECRET_QUERY": dial tcp: connection refused`))

	// A bare URL in prose.
	r.Equal(
		"failed to reach https://hooks.slack.com/…, giving up",
		notifications.MaskCredentialURLsInText("failed to reach https://hooks.slack.com/services/T0/B0/secret, giving up"))

	// Several URLs in one text, including one with user info.
	r.Equal(
		"Get https://first.invalid/… and https://host.example/…: boom",
		notifications.MaskCredentialURLsInText(
			"Get https://first.invalid/a/b and https://SECRET_USER:SECRET_PASS@host.example/path?token=q: boom"))

	// Trailing punctuation and the closing parenthesis do not belong to the
	// URL and are preserved.
	r.Equal(
		"see https://docs.example/…. and (https://status.example/…)",
		notifications.MaskCredentialURLsInText(
			"see https://docs.example/page/secret-path. and (https://status.example/incidents/secret?id=7)"))

	// Host:port and IPv6 hosts are kept whole.
	r.Equal(
		"Post \"http://127.0.0.1:1/…\": refused",
		notifications.MaskCredentialURLsInText(`Post "http://127.0.0.1:1/SECRET_PATH?token=SECRET": refused`))
	r.Equal(
		"Get \"https://[::1]:6443/…\": refused",
		notifications.MaskCredentialURLsInText(`Get "https://[::1]:6443/SECRET_PATH?token=SECRET": refused`))

	// Non-URL text is unchanged: no scheme://, nothing to mask.
	plain := "dial tcp 10.0.0.5:443: connect: connection refused; mailto:ops@example.com; urn:uuid:1234"
	r.Equal(plain, notifications.MaskCredentialURLsInText(plain))

	// Empty text stays empty.
	r.Equal("", notifications.MaskCredentialURLsInText(""))
}
