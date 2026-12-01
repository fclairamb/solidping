package checkbrowser

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/cdproto/fetch"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// Chrome navigation failures, as chromedp reports them.
var (
	errProxyConnectionFailed = errors.New("page load error net::ERR_PROXY_CONNECTION_FAILED")
	errConnectionTimedOut    = errors.New("page load error net::ERR_CONNECTION_TIMED_OUT")
	errWaitingForSelector    = errors.New("waiting for selector")
	errNameNotResolved       = errors.New("page load error net::ERR_NAME_NOT_RESOLVED")
)

func setProxyEnv(t *testing.T, httpProxy, httpsProxy, noProxy string) {
	t.Helper()

	t.Setenv("HTTP_PROXY", httpProxy)
	t.Setenv("HTTPS_PROXY", httpsProxy)
	t.Setenv("NO_PROXY", noProxy)
	t.Setenv("http_proxy", "")
	t.Setenv("https_proxy", "")
	t.Setenv("no_proxy", "")
	t.Setenv("REQUEST_METHOD", "")
}

func TestEnvProxyFromEnvironment(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)

	setProxyEnv(t, "", "", "")
	r.Nil(envProxyFromEnvironment(), "no proxy set")

	setProxyEnv(t, "http://acme:s3cret@proxy.acme.com:3128", "proxy.acme.com:3128", ".internal.acme.com,acme.local")
	proxy := envProxyFromEnvironment()
	r.NotNil(proxy)
	r.Equal("http=http://proxy.acme.com:3128;https=http://proxy.acme.com:3128", proxy.rules)
	r.NotContains(proxy.rules, "s3cret", "Chrome never gets the credentials on its command line")
	r.Equal("*.internal.acme.com,acme.local,*.acme.local", proxy.bypass)
	r.Equal("proxy.acme.com:3128", proxy.display)
	r.Equal(map[string]proxyCreds{"http://proxy.acme.com:3128": {username: "acme", password: "s3cret"}}, proxy.creds)
	r.True(proxy.hasCredentials())

	flags := envProxyExecFlags(proxy)
	r.Equal(proxy.rules, flags["proxy-server"])
	r.Equal(proxy.bypass, flags["proxy-bypass-list"])
	r.Nil(envProxyExecFlags(nil))

	setProxyEnv(t, "", "https://proxy.acme.com", "")
	proxy = envProxyFromEnvironment()
	r.Equal("https=https://proxy.acme.com:443", proxy.rules,
		"HTTPS_PROXY does not fall back to HTTP_PROXY, nor the reverse")
	r.False(proxy.hasCredentials())

	setProxyEnv(t, "http://proxy.acme.com:3128", "", "*")
	r.Nil(envProxyFromEnvironment(), "NO_PROXY=* disables the proxy")
}

func TestChromeBypassList(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)

	r.Empty(chromeBypassList(""))
	r.Equal("acme.com,*.acme.com", chromeBypassList("acme.com"))
	r.Equal("*.acme.com", chromeBypassList(".acme.com"))
	r.Equal("acme.com,*.acme.com", chromeBypassList("*.acme.com"))
	r.Equal("10.0.0.0/8,192.168.1.10", chromeBypassList(" 10.0.0.0/8 , 192.168.1.10 "))
	r.Equal("acme.com:8080,*.acme.com:8080", chromeBypassList("acme.com:8080"))
	r.Equal("browser,*.browser", chromeBypassList("Browser"))
}

func proxySession(t *testing.T) *Session {
	t.Helper()

	setProxyEnv(t, "http://acme:s3cret@proxy.acme.com:3128", "http://acme:s3cret@proxy.acme.com:3128", "")

	session := armedSession("https://staging.acme.com:443")
	session.envProxy = envProxyFromEnvironment()

	return session
}

// TestAnswerChallengeProxyCredentials pins the authorization scope: the proxy
// credentials answer only a proxy challenge from the configured proxy, a
// bounded number of times; Basic credentials never answer a proxy, proxy
// credentials never answer a server.
func TestAnswerChallengeProxyCredentials(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)

	provide := fetch.AuthChallengeResponseResponseProvideCredentials
	cancel := fetch.AuthChallengeResponseResponseCancelAuth

	session := proxySession(t)

	other := session.answerChallenge(authEvent(fetch.AuthChallengeSourceProxy, "http://evil.acme.com:3128"))
	r.Equal(cancel, other.Response, "a proxy that is not the configured one gets nothing")
	r.Empty(other.Password)

	server := session.answerChallenge(authEvent(fetch.AuthChallengeSourceServer, "http://proxy.acme.com:3128"))
	r.Equal(cancel, server.Response, "a server challenge never gets the proxy credentials")
	r.NotEqual("s3cret", server.Password)

	basic := session.answerChallenge(authEvent(fetch.AuthChallengeSourceServer, "https://staging.acme.com"))
	r.Equal(provide, basic.Response)
	r.Equal("pw", basic.Password, "the server challenge gets the Basic credentials, never the proxy's")

	for attempt := range maxProxyAuthAttempts {
		answer := session.answerChallenge(authEvent(fetch.AuthChallengeSourceProxy, "http://proxy.acme.com:3128"))
		r.Equal(provide, answer.Response, "attempt %d", attempt)
		r.Equal("acme", answer.Username)
		r.Equal("s3cret", answer.Password)
	}

	r.Equal(0, session.proxyRejections())

	last := session.answerChallenge(authEvent(fetch.AuthChallengeSourceProxy, "http://proxy.acme.com:3128"))
	r.Equal(cancel, last.Response, "a proxy that keeps challenging refused the credentials")
	r.Equal(1, session.proxyRejections())

	// The challenger's origin without a scheme is still the configured proxy.
	fresh := proxySession(t)
	r.Equal(provide, fresh.answerChallenge(authEvent(fetch.AuthChallengeSourceProxy, "proxy.acme.com:3128")).Response)

	// No environment proxy: a proxy challenge is canceled.
	r.Equal(cancel, armedSession("").answerChallenge(
		authEvent(fetch.AuthChallengeSourceProxy, "http://proxy.acme.com:3128")).Response)
}

func TestNavigationError(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)

	session := proxySession(t)

	err := session.navigationError("https://acme.com/x",
		errProxyConnectionFailed, true)
	r.ErrorIs(err, ErrNavigationNotConnected)
	r.Contains(err.Error(), "could not connect to the HTTP proxy (proxy.acme.com:3128)")
	r.Contains(err.Error(), "acme.com")
	r.NotContains(err.Error(), "s3cret")

	err = session.navigationError("https://acme.com/x", ErrProxyAuthRejected, true)
	r.ErrorIs(err, ErrProxyAuthRejected)
	r.Contains(err.Error(), "proxy.acme.com:3128")
	r.NotContains(err.Error(), "s3cret")

	err = session.navigationError("https://acme.com/x",
		errConnectionTimedOut, true)
	r.ErrorIs(err, ErrNavigationNotConnected)
	r.Contains(err.Error(), "could not connect to acme.com through the HTTP proxy proxy.acme.com:3128")

	deadline := fmt.Errorf("navigate: %w", context.DeadlineExceeded)

	err = session.navigationError("https://acme.com/x", deadline, true)
	r.ErrorIs(err, ErrNavigationNotConnected)
	r.ErrorIs(err, context.DeadlineExceeded, "the deadline stays visible to the caller")

	r.Equal(deadline, session.navigationError("https://acme.com/x", deadline, false),
		"a page that answered and was slow is not a connection failure")

	other := errWaitingForSelector
	r.Equal(other, session.navigationError("https://acme.com/x", other, true))

	direct := &Session{}
	err = direct.navigationError("https://acme.com/x", errNameNotResolved, true)
	r.Equal("the navigation never connected: could not connect to acme.com: "+
		"page load error net::ERR_NAME_NOT_RESOLVED", err.Error())
}

func TestHandleBrowserErrorNamesANavigationThatNeverConnected(t *testing.T) { //nolint:paralleltest // t.Setenv
	r := require.New(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	notConnected := fmt.Errorf("%w: no response from acme.com before the timeout", ErrNavigationNotConnected)

	result := (&BrowserChecker{}).handleBrowserError(ctx, notConnected, time.Now(), map[string]any{}, map[string]any{})
	r.Equal(checkerdef.StatusTimeout, result.Status)
	r.Equal("browser check timed out: "+notConnected.Error(), result.Output["error"])

	result = (&BrowserChecker{}).handleBrowserError(ctx, context.Canceled, time.Now(), map[string]any{}, map[string]any{})
	r.Equal("browser check timed out", result.Output["error"])
}
