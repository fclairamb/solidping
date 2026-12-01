package backend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/agents"
)

// releasesPath is the prefix of the release download route (spec
// 2026-12-01-05): the server answers a signed GET with a redirect to the
// release asset of the requested version.
const releasesPath = "/api/v1/agent/releases"

// releaseDownloadTimeout bounds one release asset download, redirect
// included: the binary is tens of megabytes.
const releaseDownloadTimeout = 10 * time.Minute

// ErrReleaseDownload is a release asset the server or its upstream refused.
var ErrReleaseDownload = errors.New("release download failed")

// errTooManyRedirects stops a redirect loop.
var errTooManyRedirects = errors.New("too many redirects")

// signedHeaderPrefix starts every agent signature header; none of them is
// forwarded to the redirect's host.
const signedHeaderPrefix = "X-Sp-"

// releaseClient follows the server's redirect without forwarding the agent's
// signed headers to the release host.
func releaseClient() *http.Client {
	return &http.Client{
		Timeout: releaseDownloadTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			const maxRedirects = 10
			if len(via) >= maxRedirects {
				return errTooManyRedirects
			}

			for key := range req.Header {
				if strings.HasPrefix(http.CanonicalHeaderKey(key), signedHeaderPrefix) {
					req.Header.Del(key)
				}
			}

			return nil
		},
	}
}

// FetchRelease downloads asset of release version through the agent's server
// (signed GET, then the redirect). The caller closes the body.
func (b *WSBackend) FetchRelease(ctx context.Context, version, asset string) (io.ReadCloser, error) {
	b.mu.Lock()
	identity := *b.identity
	client := b.releaseHTTP
	b.mu.Unlock()

	if identity.AgentUID == "" {
		return nil, ErrNotEnrolled
	}

	path := releasesPath + "/" + url.PathEscape(version) + "/" + url.PathEscape(asset)
	timestamp := time.Now().UTC().Format(time.RFC3339)

	nonce, err := randomID()
	if err != nil {
		return nil, err
	}

	signature, err := identity.SignV2(http.MethodGet, path, timestamp, nonce, nil)
	if err != nil {
		return nil, fmt.Errorf("sign release request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpBaseURL(b.serverURL)+path, nil)
	if err != nil {
		return nil, fmt.Errorf("build release request: %w", err)
	}

	req.Header.Set("X-Sp-Agent-Uid", identity.AgentUID)
	req.Header.Set("X-Sp-Timestamp", timestamp)
	req.Header.Set("X-Sp-Nonce", nonce)
	req.Header.Set("X-Sp-Signature", signature)
	req.Header.Set(agents.HeaderSignatureVersion, agents.SignatureVersionV2)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", asset, err)
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()

		return nil, fmt.Errorf("%w: %s: status %d", ErrReleaseDownload, asset, resp.StatusCode)
	}

	return resp.Body, nil
}
