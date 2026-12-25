package scrub_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/scrub"
	"github.com/fclairamb/solidping/server/internal/statuspagekiosk"
)

func TestTextRedactsEmbeddedURLs(t *testing.T) {
	t.Parallel()

	out := scrub.Text(`get "https://x.example/cb?code=abc&page=2#access_token=zzz": boom`)
	require.NotContains(t, out, "abc")
	require.NotContains(t, out, "zzz")
	require.Contains(t, out, "page=2")
	require.Contains(t, out, "boom")
}

func TestQueryKeepsOtherParams(t *testing.T) {
	t.Parallel()
	require.Equal(t, "a=1&token=[FILTERED]", scrub.Query("a=1&token=s3"))
}

// The status-page kiosk token rides every TV-mode poll as a query parameter;
// it is a bearer credential and must not reach Sentry. Referencing
// statuspagekiosk.QueryParam makes a rename of the parameter break this test
// instead of silently un-redacting it.
func TestQueryRedactsKioskToken(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	param := statuspagekiosk.QueryParam

	r.Equal(param+"="+scrub.Filtered+"&theme=dark", scrub.Query(param+"=abc&theme=dark"))

	out := scrub.URL("https://status.acme.com/api/v1/status-pages/acme/main?theme=dark&" + param + "=abc")
	r.NotContains(out, "abc")
	r.Contains(out, param+"="+scrub.Filtered)
	r.Contains(out, "theme=dark")
}

// The payment provider appends a billing portal session token to the checkout
// return URL.
func TestURLRedactsCustomerSessionToken(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		"https://solidping.example/d/orgs/acme/organization/usage?upgraded=1&customer_session_token="+scrub.Filtered,
		scrub.URL("https://solidping.example/d/orgs/acme/organization/usage?upgraded=1&customer_session_token=cst_abc"),
	)
}

func TestQueryRedactsUnlistedTokenSuffix(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal("acme_portal_token="+scrub.Filtered+"&page=2", scrub.Query("acme_portal_token=abc&page=2"))
	r.Equal("Acme%5FToken="+scrub.Filtered, scrub.Query("Acme%5FToken=abc"))
	r.Equal("token_type=bearer&token_count=3", scrub.Query("token_type=bearer&token_count=3"))
}

func TestQueryLeavesNonCredentialParams(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal("kioskMode=1&theme=dark", scrub.Query("kioskMode=1&theme=dark"))
	r.Equal("token="+scrub.Filtered, scrub.Query("token=s3"))
}
