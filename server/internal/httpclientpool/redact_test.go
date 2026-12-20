package httpclientpool

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var errOther = errors.New("boom")

func TestRedactURLError(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	in := &url.Error{
		Op:  "Post",
		URL: "https://user:pass@hooks.acme.test/actions/T0/123/s3cr3t-t0k3n?sig=abc",
		Err: context.Canceled,
	}

	out := RedactURLError(in)
	r.Error(out)
	r.Equal(`Post "https://hooks.acme.test": context canceled`, out.Error())

	for _, secret := range []string{"actions", "T0", "123", "s3cr3t-t0k3n", "sig", "abc", "user", "pass"} {
		r.NotContains(out.Error(), secret)
	}

	r.ErrorIs(out, context.Canceled)

	var urlErr *url.Error
	r.ErrorAs(out, &urlErr)
	r.Equal("https://user:pass@hooks.acme.test/actions/T0/123/s3cr3t-t0k3n?sig=abc", in.URL,
		"the original error must not be mutated")
}

func TestRedactURLError_UnparsableURL(t *testing.T) {
	t.Parallel()

	out := RedactURLError(&url.Error{Op: "Get", URL: "://bad/s3cr3t", Err: errOther})
	require.NotContains(t, out.Error(), "s3cr3t")
	require.ErrorIs(t, out, errOther)
}

func TestRedactURLError_PassesOtherErrorsThrough(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.NoError(RedactURLError(nil))
	r.Same(errOther, RedactURLError(errOther))
}

// TestRedactURLError_RealTransportFailure runs it on what client.Do returns.
func TestRedactURLError_RealTransportFailure(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://hooks.acme.test/actions/T0/123/s3cr3t-t0k3n", strings.NewReader("{}"))
	require.NoError(t, err)

	resp, err := NewClient(0).Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}

	require.Error(t, err)
	require.Contains(t, err.Error(), "s3cr3t-t0k3n", "precondition: the raw error leaks the URL")

	redacted := RedactURLError(err)
	require.NotContains(t, redacted.Error(), "s3cr3t-t0k3n")
	require.ErrorIs(t, redacted, context.Canceled)
}
