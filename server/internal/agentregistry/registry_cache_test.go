package agentregistry_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
)

// switchableUpstream serves an index for 1.2.3 that lists one platform
// manifest, until down is set: then every manifest request answers 503 (the
// token keeps working, as when only the registry backend is failing) or, with
// gone, 404.
type switchableUpstream struct {
	url           string
	index, child  []byte
	childDigest   string
	indexDigest   string
	down, gone    atomic.Bool
	manifestCalls atomic.Int32
}

func digestOf(body []byte) string {
	sum := sha256.Sum256(body)

	return "sha256:" + hex.EncodeToString(sum[:])
}

func newSwitchableUpstream(t *testing.T) *switchableUpstream {
	t.Helper()

	up := &switchableUpstream{child: []byte(`{"schemaVersion":2,"layers":[]}`)}
	up.childDigest = digestOf(up.child)
	up.index = []byte(`{"schemaVersion":2,"mediaType":"` + indexType + `","manifests":[{"digest":"` +
		up.childDigest + `"},{"digest":"not-a-digest"}]}`)
	up.indexDigest = digestOf(up.index)

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"token":"t"}`)
	})
	mux.HandleFunc("/v2/acme/solidping/manifests/", func(w http.ResponseWriter, req *http.Request) {
		up.manifestCalls.Add(1)

		switch {
		case up.gone.Load():
			w.WriteHeader(http.StatusNotFound)

			return
		case up.down.Load():
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		w.Header().Set("Content-Type", indexType)

		switch strings.TrimPrefix(req.URL.Path, "/v2/acme/solidping/manifests/") {
		case "1.2.3", up.indexDigest:
			_, _ = w.Write(up.index)
		case up.childDigest:
			_, _ = w.Write(up.child)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	up.url = server.URL

	return up
}

func newCachingRegistry(upstream string, tagTTL time.Duration) *agentregistry.Registry {
	return agentregistry.New(agentregistry.Config{
		Upstream:           upstream,
		UpstreamRepository: "acme/solidping",
		Version:            func() string { return "1.2.3" },
		TagTTL:             tagTTL,
	})
}

// TestStaleTagServedWhenUpstreamFails: past its TTL, a tag whose upstream
// now fails is answered from its last digest instead of a 502. A tag the
// upstream says is gone is not.
func TestStaleTagServedWhenUpstreamFails(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newSwitchableUpstream(t)
	reg := newCachingRegistry(up.url, time.Millisecond)

	first := do(t, reg, http.MethodGet, "/v2/solidping/manifests/current")
	r.Equal(http.StatusOK, first.Code)

	up.down.Store(true)
	time.Sleep(5 * time.Millisecond)

	for _, path := range []string{"/v2/solidping/manifests/current", "/v2/solidping/manifests/1.2.3"} {
		rec := do(t, reg, http.MethodGet, path)
		r.Equal(http.StatusOK, rec.Code, path)
		r.Equal(up.indexDigest, rec.Header().Get("Docker-Content-Digest"))
		r.Equal(first.Body.Bytes(), rec.Body.Bytes())
	}

	r.Greater(up.manifestCalls.Load(), int32(1), "the expired tag was asked upstream first")

	// A tag never resolved has nothing to fall back on.
	rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/9.9.9")
	r.Equal(http.StatusBadGateway, rec.Code)

	// Not found upstream is final, cached or not.
	up.gone.Store(true)

	rec = do(t, reg, http.MethodGet, "/v2/solidping/manifests/1.2.3")
	r.Equal(http.StatusNotFound, rec.Code)
}

// TestRunWarmsTheCurrentImage: Run fetches the current index and its platform
// manifests, so both are served after the upstream goes down, without a
// request ever having asked for them.
func TestRunWarmsTheCurrentImage(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newSwitchableUpstream(t)
	reg := newCachingRegistry(up.url, time.Hour)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	t.Cleanup(func() {
		cancel()
		<-done
	})

	go func() {
		defer close(done)

		reg.Run(ctx)
	}()

	r.Eventually(func() bool { return up.manifestCalls.Load() >= 2 }, 5*time.Second, 5*time.Millisecond,
		"the index and its platform manifest are fetched")

	up.down.Store(true)

	for _, ref := range []string{"current", up.childDigest} {
		rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/"+ref)
		r.Equal(http.StatusOK, rec.Code, ref)
	}

	r.Equal(int32(2), up.manifestCalls.Load(), "requests are answered from the warmed cache")
}

// TestRunOnDevBuildDoesNothing: an untagged build has no current image to warm.
func TestRunOnDevBuildDoesNothing(t *testing.T) {
	t.Parallel()

	up := newSwitchableUpstream(t)
	reg := agentregistry.New(agentregistry.Config{
		Upstream: up.url, UpstreamRepository: "acme/solidping", Version: func() string { return "dev" },
	})

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	reg.Run(ctx)
	require.Zero(t, up.manifestCalls.Load())
}
