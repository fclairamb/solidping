package agentregistry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
)

// memStore is an in-memory agentregistry.Store.
type memStore struct {
	mu    sync.Mutex
	files map[string][]byte
}

func newMemStore() *memStore { return &memStore{files: map[string][]byte{}} }

func (m *memStore) Read(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	body, ok := m.files[key]
	if !ok {
		return nil, agentregistry.ErrStoreMiss
	}

	return io.NopCloser(bytes.NewReader(body)), nil
}

func (m *memStore) Write(_ context.Context, key string, reader io.Reader) error {
	body, err := io.ReadAll(reader)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.files[key] = body

	return nil
}

func (m *memStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.files, key)

	return nil
}

func (m *memStore) has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	_, ok := m.files[key]

	return ok
}

func (m *memStore) hasBlob(digest string) bool {
	return m.has("blobs/" + strings.TrimPrefix(digest, "sha256:") + ".ok")
}

// testImage is one version of a multi-platform image: an index, one platform
// manifest, and its config and layer blobs.
type testImage struct {
	index, platform []byte
	indexDigest     string
	platformDigest  string
	blobs           map[string][]byte // digest → content
	layerDigest     string
}

func newTestImage(version string) *testImage {
	img := &testImage{blobs: map[string][]byte{}}

	config := []byte(`{"version":"` + version + `"}`)
	layer := []byte(strings.Repeat("layer of "+version+" ", 1000))
	img.blobs[digestOf(config)] = config
	img.blobs[digestOf(layer)] = layer
	img.layerDigest = digestOf(layer)

	img.platform = fmt.Appendf(nil,
		`{"schemaVersion":2,"config":{"digest":"%s","size":%d},"layers":[{"digest":"%s","size":%d}]}`,
		digestOf(config), len(config), digestOf(layer), len(layer))
	img.platformDigest = digestOf(img.platform)
	img.index = fmt.Appendf(nil, `{"schemaVersion":2,"mediaType":"%s","manifests":[{"digest":"%s"}]}`,
		indexType, img.platformDigest)
	img.indexDigest = digestOf(img.index)

	return img
}

// imageUpstream serves images by version, with ghcr's blob redirect to a CDN
// path on the same server.
type imageUpstream struct {
	server    *httptest.Server
	mu        sync.Mutex
	images    map[string]*testImage
	corrupt   atomic.Bool // the CDN serves wrong bytes
	cdnCalls  atomic.Int32
	blobCalls atomic.Int32
}

func newImageUpstream(t *testing.T, versions ...string) *imageUpstream {
	t.Helper()

	up := &imageUpstream{images: map[string]*testImage{}}
	for _, version := range versions {
		up.images[version] = newTestImage(version)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"token":"t"}`)
	})
	mux.HandleFunc("/v2/acme/solidping/manifests/", func(w http.ResponseWriter, req *http.Request) {
		ref := strings.TrimPrefix(req.URL.Path, "/v2/acme/solidping/manifests/")

		up.mu.Lock()
		defer up.mu.Unlock()

		for version, img := range up.images {
			switch ref {
			case version, img.indexDigest:
				w.Header().Set("Content-Type", indexType)
				_, _ = w.Write(img.index)

				return
			case img.platformDigest:
				w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
				_, _ = w.Write(img.platform)

				return
			}
		}

		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/v2/acme/solidping/blobs/", func(w http.ResponseWriter, req *http.Request) {
		up.blobCalls.Add(1)
		http.Redirect(w, req, "/cdn/"+strings.TrimPrefix(req.URL.Path, "/v2/acme/solidping/blobs/"),
			http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/cdn/", func(w http.ResponseWriter, req *http.Request) {
		up.cdnCalls.Add(1)

		digest := strings.TrimPrefix(req.URL.Path, "/cdn/")

		up.mu.Lock()
		defer up.mu.Unlock()

		for _, img := range up.images {
			if body, ok := img.blobs[digest]; ok {
				if up.corrupt.Load() {
					body = bytes.ToUpper(body)
				}

				_, _ = w.Write(body)

				return
			}
		}

		w.WriteHeader(http.StatusNotFound)
	})

	up.server = httptest.NewServer(mux)
	t.Cleanup(up.server.Close)

	return up
}

func (up *imageUpstream) image(version string) *testImage {
	up.mu.Lock()
	defer up.mu.Unlock()

	return up.images[version]
}

func newStoredRegistry(up *imageUpstream, store agentregistry.Store, version func() string) *agentregistry.Registry {
	return agentregistry.New(&agentregistry.Config{
		Upstream:           up.server.URL,
		UpstreamRepository: "acme/solidping",
		Version:            version,
		TagTTL:             time.Hour,
		Store:              store,
		KeepVersions:       2,
	})
}

// warmOnce runs one warm-up pass to completion, on a registry agents already
// pull from (an unused one caches nothing, see TestUnusedRegistryCachesNothing).
func warmOnce(t *testing.T, reg *agentregistry.Registry) {
	t.Helper()

	reg.MarkPulled()
	reg.Warm(t.Context())
}

// TestUnusedRegistryCachesNothing: a server no agent pulls from never
// downloads the image into its store (issue #1483), however often it warms.
// The first pull caches the current version, and a restarted server whose
// store holds a version keeps caching the next ones.
func TestUnusedRegistryCachesNothing(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3", "1.3.0")
	store := newMemStore()

	var current atomic.Value

	current.Store("1.2.3")

	version := func() string { v, _ := current.Load().(string); return v }

	reg := newStoredRegistry(up, store, version)
	reg.Warm(t.Context())
	reg.Warm(t.Context())

	_, err := store.Read(t.Context(), "index.json")
	r.ErrorIs(err, agentregistry.ErrStoreMiss, "no index without a pull")
	r.False(store.hasBlob(up.image("1.2.3").layerDigest), "no layer without a pull")
	r.Zero(up.cdnCalls.Load(), "nothing downloaded")

	rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/current")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	r.Eventually(func() bool { return store.hasBlob(up.image("1.2.3").layerDigest) },
		5*time.Second, 5*time.Millisecond, "the first pull caches the current version")

	current.Store("1.3.0")

	restarted := newStoredRegistry(up, store, version)
	restarted.Warm(t.Context())

	r.True(store.hasBlob(up.image("1.3.0").layerDigest), "a used registry caches the next version at warm-up")
}

// TestNewServerInstallsAgentWhileUpstreamIsDown is the target scenario: a
// server cached the current image, ghcr.io then goes completely down, and a
// fresh server process (nothing in memory) on the same storage directory
// still serves every manifest and layer an agent install needs.
func TestNewServerInstallsAgentWhileUpstreamIsDown(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3")
	img := up.image("1.2.3")
	store := newMemStore()
	current := func() string { return "1.2.3" }

	warmOnce(t, newStoredRegistry(up, store, current))

	for digest := range img.blobs {
		r.True(store.hasBlob(digest), "blob %s cached at warm-up", digest)
	}

	up.server.Close()

	fresh := newStoredRegistry(up, store, current)

	rec := do(t, fresh, http.MethodGet, "/v2/solidping/manifests/current")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Equal(img.indexDigest, rec.Header().Get("Docker-Content-Digest"))
	r.Equal(img.index, rec.Body.Bytes())

	rec = do(t, fresh, http.MethodGet, "/v2/solidping/manifests/"+img.platformDigest)
	r.Equal(http.StatusOK, rec.Code)
	r.Equal(img.platform, rec.Body.Bytes())

	for digest, body := range img.blobs {
		rec = do(t, fresh, http.MethodGet, "/v2/solidping/blobs/"+digest)
		r.Equal(http.StatusOK, rec.Code, digest)
		r.Equal(digest, rec.Header().Get("Docker-Content-Digest"))
		r.Equal(strconv.Itoa(len(body)), rec.Header().Get("Content-Length"))
		r.Equal(body, rec.Body.Bytes())

		head := do(t, fresh, http.MethodHead, "/v2/solidping/blobs/"+digest)
		r.Equal(http.StatusOK, head.Code)
		r.Empty(head.Body.Bytes())
	}

	// A layer the store never held is still a 502 with the upstream gone.
	rec = do(t, fresh, http.MethodGet, "/v2/solidping/blobs/sha256:"+strings.Repeat("d", 64))
	r.Equal(http.StatusBadGateway, rec.Code)
}

// TestLayersAreDownloadedOnce: once cached, a layer is served from the store
// with no upstream call, however many agents pull it.
func TestLayersAreDownloadedOnce(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3")
	img := up.image("1.2.3")
	reg := newStoredRegistry(up, newMemStore(), func() string { return "1.2.3" })

	warmOnce(t, reg)

	downloads := up.cdnCalls.Load()
	r.Equal(int32(len(img.blobs)), downloads)

	for range 3 {
		rec := do(t, reg, http.MethodGet, "/v2/solidping/blobs/"+img.layerDigest)
		r.Equal(http.StatusOK, rec.Code)
	}

	warmOnce(t, reg)
	r.Equal(downloads, up.cdnCalls.Load(), "no layer is downloaded again")
}

// TestCorruptLayerIsNotCached: a layer whose bytes do not match its digest is
// dropped, and the request falls back to the upstream redirect.
func TestCorruptLayerIsNotCached(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3")
	up.corrupt.Store(true)

	img := up.image("1.2.3")
	store := newMemStore()
	reg := newStoredRegistry(up, store, func() string { return "1.2.3" })

	warmOnce(t, reg)
	r.False(store.hasBlob(img.layerDigest))
	r.False(store.has("blobs/"+strings.TrimPrefix(img.layerDigest, "sha256:")), "the bad bytes are deleted")

	rec := do(t, reg, http.MethodGet, "/v2/solidping/blobs/"+img.layerDigest)
	r.Equal(http.StatusTemporaryRedirect, rec.Code)

	// Once the upstream serves the right bytes, the layer is cached on demand.
	up.corrupt.Store(false)

	rec = do(t, reg, http.MethodGet, "/v2/solidping/blobs/"+img.layerDigest)
	r.Equal(http.StatusOK, rec.Code)
	r.True(store.hasBlob(img.layerDigest))
}

// TestOldVersionsAreDropped: the store keeps the newest KeepVersions
// versions, always including the current one, and deletes what only the
// dropped ones referenced.
func TestOldVersionsAreDropped(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.0.0", "1.1.0", "1.2.0")
	store := newMemStore()

	var current atomic.Value

	reg := newStoredRegistry(up, store, func() string { v, _ := current.Load().(string); return v })

	for _, version := range []string{"1.0.0", "1.1.0", "1.2.0"} {
		current.Store(version)
		warmOnce(t, reg)
		time.Sleep(2 * time.Millisecond) // distinct AddedAt
	}

	r.False(store.hasBlob(up.image("1.0.0").layerDigest), "the oldest version is dropped")
	r.False(store.has("tags/1.0.0"))
	r.False(store.has("manifests/" + strings.TrimPrefix(up.image("1.0.0").indexDigest, "sha256:")))
	r.True(store.hasBlob(up.image("1.1.0").layerDigest))
	r.True(store.hasBlob(up.image("1.2.0").layerDigest))

	// Rolling back to an older version keeps the current one protected.
	current.Store("1.0.0")
	warmOnce(t, reg)
	r.True(store.hasBlob(up.image("1.0.0").layerDigest))
	r.True(store.hasBlob(up.image("1.2.0").layerDigest), "the newest kept beside the current one")
	r.False(store.hasBlob(up.image("1.1.0").layerDigest))
}

// TestPinnedVersionIsCachedOnFirstPull: a version asked by tag that is not
// the server's own gets cached in the background after its first pull.
func TestPinnedVersionIsCachedOnFirstPull(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3", "1.1.0")
	store := newMemStore()
	reg := newStoredRegistry(up, store, func() string { return "1.2.3" })

	rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/1.1.0")
	r.Equal(http.StatusOK, rec.Code)

	pinned := up.image("1.1.0")
	r.Eventually(func() bool { return store.hasBlob(pinned.layerDigest) }, 5*time.Second, 5*time.Millisecond)

	rec = do(t, reg, http.MethodGet, "/v2/solidping/blobs/"+pinned.layerDigest)
	r.Equal(http.StatusOK, rec.Code)
	r.Equal(pinned.blobs[pinned.layerDigest], rec.Body.Bytes())
}

// waitIdle waits until the upstream has served no layer for a while, i.e. the
// background caches started so far are done.
func waitIdle(t *testing.T, up *imageUpstream) {
	t.Helper()

	last := up.cdnCalls.Load()

	for range 100 {
		time.Sleep(20 * time.Millisecond)

		now := up.cdnCalls.Load()
		if now == last {
			return
		}

		last = now
	}

	t.Fatal("the background caches never settled")
}

// TestOldTagsDoNotChurnTheCache is the regression for the anonymous
// amplification: asking in turn for the manifests of many releases must not
// make the server download (and evict) whole images. Old releases are not
// cached at all, and recent ones at most once per hour.
func TestOldTagsDoNotChurnTheCache(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	old := []string{"1.0.0", "1.1.0", "1.2.0", "1.3.0", "1.4.0"}
	recent := []string{"2.4.0", "2.4.1", "2.5.1", "2.4.2", "2.5.2"}
	up := newImageUpstream(t, append(append([]string{"2.5.0"}, old...), recent...)...)
	store := newMemStore()
	reg := newStoredRegistry(up, store, func() string { return "2.5.0" })

	for range 2 {
		for _, version := range old {
			rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/"+version)
			r.Equal(http.StatusOK, rec.Code, "an old tag is still served")
		}
	}

	waitIdle(t, up)
	r.Zero(up.cdnCalls.Load(), "no layer of an old release is downloaded")
	r.Empty(storedVersions(t, store), "no old release is recorded")

	for range 2 {
		for _, version := range recent {
			rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/"+version)
			r.Equal(http.StatusOK, rec.Code)
		}

		waitIdle(t, up)
	}

	first := up.image(recent[0])
	r.Equal(int32(len(first.blobs)), up.cdnCalls.Load(), "only one recent release is cached per hour")
	r.True(store.hasBlob(first.layerDigest))

	for _, version := range recent[1:] {
		r.False(store.hasBlob(up.image(version).layerDigest), version)
	}
}

// TestAllowedPinnedVersionServedWhileUpstreamIsDown: a pinned release of the
// previous minor, pulled once, is then served from the store by a fresh
// server with the upstream gone.
func TestAllowedPinnedVersionServedWhileUpstreamIsDown(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "2.5.0", "2.4.3")
	store := newMemStore()
	current := func() string { return "2.5.0" }
	reg := newStoredRegistry(up, store, current)

	warmOnce(t, reg)
	r.True(store.hasBlob(up.image("2.5.0").layerDigest), "the current version is cached by Run")

	rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/2.4.3")
	r.Equal(http.StatusOK, rec.Code)

	pinned := up.image("2.4.3")
	r.Eventually(func() bool { return store.hasBlob(pinned.layerDigest) }, 5*time.Second, 5*time.Millisecond)
	waitIdle(t, up)

	up.server.Close()

	fresh := newStoredRegistry(up, store, current)

	rec = do(t, fresh, http.MethodGet, "/v2/solidping/manifests/2.4.3")
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())
	r.Equal(pinned.index, rec.Body.Bytes())

	rec = do(t, fresh, http.MethodGet, "/v2/solidping/blobs/"+pinned.layerDigest)
	r.Equal(http.StatusOK, rec.Code)
	r.Equal(pinned.blobs[pinned.layerDigest], rec.Body.Bytes())
}

// TestRequestedVersionIsKeptOverOlderOnes: pulling a cached version moves it
// to the front of the keep list (and persists it), so one new version drops
// a version nobody pulls instead.
func TestRequestedVersionIsKeptOverOlderOnes(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "2.3.0", "2.4.0", "2.5.0", "2.6.0")
	store := newMemStore()

	var current atomic.Value

	version := func() string { v, _ := current.Load().(string); return v }
	newReg := func() *agentregistry.Registry {
		return agentregistry.New(&agentregistry.Config{
			Upstream:           up.server.URL,
			UpstreamRepository: "acme/solidping",
			Version:            version,
			TagTTL:             time.Hour,
			Store:              store,
			KeepVersions:       3,
		})
	}

	reg := newReg()
	for _, v := range []string{"2.3.0", "2.4.0", "2.5.0"} {
		current.Store(v)
		warmOnce(t, reg)
	}

	// Age the persisted versions, oldest first, as if cached hours ago.
	var index struct {
		Versions map[string]map[string]any `json:"versions"`
	}

	raw, err := io.ReadAll(must(store.Read(t.Context(), "index.json")))
	r.NoError(err)
	r.NoError(json.Unmarshal(raw, &index))

	for i, v := range []string{"2.3.0", "2.4.0", "2.5.0"} {
		index.Versions[v]["addedAt"] = time.Now().Add(time.Duration(i-3) * time.Hour).UTC()
	}

	raw, err = json.Marshal(index)
	r.NoError(err)
	r.NoError(store.Write(t.Context(), "index.json", bytes.NewReader(raw)))

	reg = newReg()

	rec := do(t, reg, http.MethodGet, "/v2/solidping/manifests/2.3.0")
	r.Equal(http.StatusOK, rec.Code)

	// The refreshed AddedAt is persisted, the version is not downloaded again.
	raw, err = io.ReadAll(must(store.Read(t.Context(), "index.json")))
	r.NoError(err)
	r.NoError(json.Unmarshal(raw, &index))

	addedAtText, ok := index.Versions["2.3.0"]["addedAt"].(string)
	r.True(ok)

	addedAt, err := time.Parse(time.RFC3339Nano, addedAtText)
	r.NoError(err)
	r.WithinDuration(time.Now(), addedAt, time.Minute)

	current.Store("2.6.0")
	warmOnce(t, reg)

	r.True(store.hasBlob(up.image("2.3.0").layerDigest), "the pulled version is kept")
	r.True(store.hasBlob(up.image("2.5.0").layerDigest))
	r.True(store.hasBlob(up.image("2.6.0").layerDigest))
	r.False(store.hasBlob(up.image("2.4.0").layerDigest), "the unused version is dropped")
}

func must(reader io.ReadCloser, err error) io.ReadCloser {
	if err != nil {
		panic(err)
	}

	return reader
}
