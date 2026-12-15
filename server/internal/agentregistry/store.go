package agentregistry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrStoreMiss is what a Store returns for a key it does not hold.
var ErrStoreMiss = errors.New("not in the agent image cache")

// Store persists the agent image, so that it can be served while the upstream
// registry is down, including by a server that just restarted. The server
// backs it with the file storage (the local storage directory, or S3). Keys
// are slash-separated relative paths.
type Store interface {
	// Read opens key, or returns ErrStoreMiss.
	Read(ctx context.Context, key string) (io.ReadCloser, error)
	// Write replaces key with the reader's bytes.
	Write(ctx context.Context, key string, reader io.Reader) error
	// Delete removes key; a missing key is not an error.
	Delete(ctx context.Context, key string) error
}

const (
	// DefaultKeepVersions is how many versions of the image the store keeps.
	DefaultKeepVersions = 3
	// maxBlobBytes caps one cached layer.
	maxBlobBytes = 2 << 30
	// blobDownloadTimeout bounds the download of one layer into the store.
	blobDownloadTimeout = 15 * time.Minute
	// indexKey holds the versions in the store and what each references.
	indexKey = "index.json"
	// backgroundCacheInterval is the minimum time between two background
	// caches of a version other than the current one, per process. The
	// registry is anonymous: without it, a client asking in turn for the
	// manifests of a few releases would make the server download, store and
	// evict whole images over and over.
	backgroundCacheInterval = time.Hour
	// touchPersistInterval is how stale a version's persisted AddedAt must be
	// before a request for it rewrites the index; a fresher one is only
	// refreshed in memory (and persisted with the next index write).
	touchPersistInterval = time.Minute
)

var (
	errBlobSize      = errors.New("upstream blob has an unexpected size")
	errBlobDigest    = errors.New("upstream blob digest mismatch")
	errBlobNotCached = errors.New("blob not cached")
)

// Store layout:
//
//	index.json              versions kept, and the manifests and blobs of each
//	tags/<version>          the digest the version's tag resolved to
//	manifests/<hex>         "<content type>\n<body>"
//	blobs/<hex>             a layer or config blob
//	blobs/<hex>.ok          written once blobs/<hex> is complete and verified
func tagKey(tag string) string { return "tags/" + tag }

func manifestKey(digest string) string   { return "manifests/" + strings.TrimPrefix(digest, "sha256:") }
func blobKey(digest string) string       { return "blobs/" + strings.TrimPrefix(digest, "sha256:") }
func blobDoneKey(digest string) string   { return blobKey(digest) + ".ok" }
func isNotStored(err error) bool         { return errors.Is(err, ErrStoreMiss) }
func storedTagBody(digest string) []byte { return []byte(digest) }

// storeIndex records, per version, what the store holds for it, so old
// versions can be dropped without listing the store.
type storeIndex struct {
	Versions map[string]*storedVersion `json:"versions"`
}

type storedVersion struct {
	AddedAt   time.Time        `json:"addedAt"`
	Manifests []string         `json:"manifests"`
	Blobs     map[string]int64 `json:"blobs"` // digest → size
}

// readStored reads a whole small key.
func (r *Registry) readStored(ctx context.Context, key string) ([]byte, error) {
	reader, err := r.store.Read(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()

	body, err := io.ReadAll(io.LimitReader(reader, maxManifestBytes+1024))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", key, err)
	}

	return body, nil
}

// storeManifest persists a verified manifest, and the tag's resolution when
// ref is a tag. Best effort: the store failing never fails a request.
func (r *Registry) storeManifest(ctx context.Context, ref, digest string, manifest cachedManifest) {
	if r.store == nil {
		return
	}

	payload := append([]byte(manifest.contentType+"\n"), manifest.body...)
	if err := r.store.Write(ctx, manifestKey(digest), bytes.NewReader(payload)); err != nil {
		r.logger.WarnContext(ctx, "could not store the manifest", "digest", digest, "error", err)

		return
	}

	if ref != digest {
		if err := r.store.Write(ctx, tagKey(ref), bytes.NewReader(storedTagBody(digest))); err != nil {
			r.logger.WarnContext(ctx, "could not store the tag", "ref", ref, "error", err)
		}
	}
}

// storedManifest reads a manifest back from the store and checks its digest.
func (r *Registry) storedManifest(ctx context.Context, digest string) (cachedManifest, bool) {
	if r.store == nil || !digestPattern.MatchString(digest) {
		return cachedManifest{}, false
	}

	payload, err := r.readStored(ctx, manifestKey(digest))
	if err != nil {
		if !isNotStored(err) {
			r.logger.WarnContext(ctx, "could not read the stored manifest", "digest", digest, "error", err)
		}

		return cachedManifest{}, false
	}

	contentType, body, ok := bytes.Cut(payload, []byte("\n"))
	if !ok || len(contentType) == 0 || sha256Digest(body) != digest {
		return cachedManifest{}, false
	}

	manifest := cachedManifest{body: body, contentType: string(contentType)}
	r.rememberManifest(digest, manifest)

	return manifest, true
}

// storedTag returns the digest a tag resolved to, from the store.
func (r *Registry) storedTag(ctx context.Context, tag string) (string, bool) {
	if r.store == nil {
		return "", false
	}

	body, err := r.readStored(ctx, tagKey(tag))
	if err != nil {
		return "", false
	}

	digest := strings.TrimSpace(string(body))

	return digest, digestPattern.MatchString(digest)
}

// rememberManifest puts a manifest in the memory cache.
func (r *Registry) rememberManifest(digest string, manifest cachedManifest) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if len(r.manifests) >= maxCachedManifests {
		clear(r.manifests)
	}

	r.manifests[digest] = manifest
}

func sha256Digest(body []byte) string {
	sum := sha256.Sum256(body)

	return "sha256:" + hex.EncodeToString(sum[:])
}

// inUse reports whether the image is worth keeping in the store: something
// pulled from this registry, now or before a restart (the store then holds a
// version). Most servers never run an agent: they should not download a few
// hundred MB of image on every upgrade (issue #1483).
func (r *Registry) inUse(ctx context.Context) bool {
	if r.pulled.Load() {
		return true
	}

	index := r.loadIndex(ctx)

	r.indexMu.Lock()
	defer r.indexMu.Unlock()

	return len(index.Versions) > 0
}

// loadIndex returns the store's index, read once.
func (r *Registry) loadIndex(ctx context.Context) *storeIndex {
	r.indexMu.Lock()
	defer r.indexMu.Unlock()

	if r.index != nil {
		return r.index
	}

	index := &storeIndex{Versions: map[string]*storedVersion{}}

	if body, err := r.readStored(ctx, indexKey); err == nil {
		if json.Unmarshal(body, index) != nil || index.Versions == nil {
			index = &storeIndex{Versions: map[string]*storedVersion{}}
		}
	}

	r.index = index

	return index
}

// blobSize returns the size of a blob some stored version references.
func (r *Registry) blobSize(ctx context.Context, digest string) (int64, bool) {
	index := r.loadIndex(ctx)

	r.indexMu.Lock()
	defer r.indexMu.Unlock()

	for _, version := range index.Versions {
		if size, ok := version.Blobs[digest]; ok {
			return size, true
		}
	}

	return 0, false
}

// recordVersion adds a version, its manifests and blobs to the index, drops
// the oldest versions beyond keepVersions (never current), deletes what only
// they referenced, and writes the index.
func (r *Registry) recordVersion(
	ctx context.Context, version string, manifests []string, blobs map[string]int64,
) {
	index := r.loadIndex(ctx)

	r.indexMu.Lock()

	entry, ok := index.Versions[version]
	if ok && slices.Equal(entry.Manifests, manifests) && maps.Equal(entry.Blobs, blobs) {
		r.indexMu.Unlock()

		return
	}

	if !ok {
		entry = &storedVersion{AddedAt: time.Now().UTC()}
		index.Versions[version] = entry
	}

	entry.Manifests = manifests
	entry.Blobs = blobs

	dropped := r.pruneLocked(index, version, r.currentVersion())

	body, err := json.Marshal(index)
	r.indexMu.Unlock()

	if err == nil {
		err = r.store.Write(ctx, indexKey, bytes.NewReader(body))
	}

	if err != nil {
		r.logger.WarnContext(ctx, "could not store the agent image index", "error", err)

		return
	}

	r.deleteDropped(ctx, index, dropped)
}

// pruneLocked removes from index the versions beyond keepVersions, oldest
// first, and returns them. The versions in protect are always kept.
func (r *Registry) pruneLocked(index *storeIndex, protect ...string) map[string]*storedVersion {
	names := make([]string, 0, len(index.Versions))
	for name := range index.Versions {
		names = append(names, name)
	}

	sort.Slice(names, func(i, j int) bool {
		return index.Versions[names[i]].AddedAt.After(index.Versions[names[j]].AddedAt)
	})

	dropped := map[string]*storedVersion{}
	kept := 0

	protected := 0

	for _, name := range names {
		if slices.Contains(protect, name) {
			protected++
		}
	}

	for _, name := range names {
		if slices.Contains(protect, name) {
			continue
		}

		if kept < r.keepVersions-protected {
			kept++

			continue
		}

		dropped[name] = index.Versions[name]
		delete(index.Versions, name)
	}

	return dropped
}

// deleteDropped deletes the keys of dropped versions that no kept version
// references.
func (r *Registry) deleteDropped(ctx context.Context, index *storeIndex, dropped map[string]*storedVersion) {
	if len(dropped) == 0 {
		return
	}

	r.indexMu.Lock()

	used := map[string]bool{}
	for _, version := range index.Versions {
		for _, digest := range version.Manifests {
			used[digest] = true
		}

		for digest := range version.Blobs {
			used[digest] = true
		}
	}

	r.indexMu.Unlock()

	var keys []string

	for name, version := range dropped {
		keys = append(keys, tagKey(name))

		for _, digest := range version.Manifests {
			if !used[digest] {
				keys = append(keys, manifestKey(digest))
			}
		}

		for digest := range version.Blobs {
			if !used[digest] {
				keys = append(keys, blobDoneKey(digest), blobKey(digest))
			}
		}
	}

	for _, key := range keys {
		if err := r.store.Delete(ctx, key); err != nil {
			r.logger.WarnContext(ctx, "could not delete an old agent image file", "key", key, "error", err)
		}
	}

	r.logger.InfoContext(ctx, "dropped old agent image versions from the cache", "versions", len(dropped))
}

// cacheVersion records a version's manifests and blobs in the store and
// downloads the blobs it does not hold yet.
func (r *Registry) cacheVersion(ctx context.Context, version, indexDigest string, index cachedManifest) {
	manifests := []string{indexDigest}
	blobs := imageRefs(index.body) // a single-platform image has no index

	for _, child := range indexChildren(index.body) {
		_, manifest, err := r.manifest(ctx, child)
		if err != nil {
			r.logger.DebugContext(ctx, "could not fetch a platform manifest", "digest", child, "error", err)

			continue
		}

		manifests = append(manifests, child)
		maps.Copy(blobs, imageRefs(manifest.body))
	}

	if r.store == nil || !r.inUse(ctx) {
		return
	}

	r.recordVersion(ctx, version, manifests, blobs)

	for digest, size := range blobs {
		if err := r.ensureBlob(ctx, digest, size); err != nil {
			r.logger.WarnContext(ctx, "could not cache an agent image layer", "version", version,
				"digest", digest, "error", err)
		}
	}
}

// useVersion is called when a version other than the current one is pulled
// by tag. A version the store already holds is marked as recently used, so
// the pruning (oldest AddedAt first) keeps the versions agents use. Otherwise
// it is cached in the background only if it is one of the server's recent
// releases (same or previous minor), and at most once per
// backgroundCacheInterval. Any other tag is still served, from the upstream.
func (r *Registry) useVersion(ctx context.Context, version, indexDigest string, index cachedManifest) {
	if r.touchVersion(ctx, version) {
		return
	}

	if !isRecentRelease(version, r.currentVersion()) {
		r.logger.DebugContext(ctx, "not caching an old agent image version", "version", version)

		return
	}

	if !r.claimBackgroundCache() {
		r.logger.DebugContext(ctx, "an agent image version was cached recently, not caching this one",
			"version", version)

		return
	}

	r.cacheVersionInBackground(ctx, version, indexDigest, index)
}

// touchVersion refreshes the AddedAt of a version the store holds and reports
// whether it holds it. The index is rewritten only when the persisted AddedAt
// is older than touchPersistInterval, so repeated pulls do not turn into
// store writes.
func (r *Registry) touchVersion(ctx context.Context, version string) bool {
	index := r.loadIndex(ctx)
	now := time.Now().UTC()

	r.indexMu.Lock()

	entry, ok := index.Versions[version]
	if !ok {
		r.indexMu.Unlock()

		return false
	}

	persist := now.Sub(entry.AddedAt) > touchPersistInterval
	entry.AddedAt = now

	var (
		body []byte
		err  error
	)

	if persist {
		body, err = json.Marshal(index)
	}

	r.indexMu.Unlock()

	if persist && err == nil {
		err = r.store.Write(ctx, indexKey, bytes.NewReader(body))
	}

	if err != nil {
		r.logger.WarnContext(ctx, "could not store the agent image index", "error", err)
	}

	return true
}

// claimBackgroundCache reports whether a background cache may start now, and
// if so records it.
func (r *Registry) claimBackgroundCache() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	if !r.lastBackgroundCache.IsZero() && now.Sub(r.lastBackgroundCache) < backgroundCacheInterval {
		return false
	}

	r.lastBackgroundCache = now

	return true
}

// isRecentRelease reports whether version has the same major as current and
// the same or the previous minor.
func isRecentRelease(version, current string) bool {
	major, minor, ok := majorMinor(version)
	curMajor, curMinor, curOK := majorMinor(current)

	if !ok || !curOK || major != curMajor {
		return false
	}

	return minor == curMinor || minor == curMinor-1
}

// majorMinor parses the "<major>.<minor>" prefix of a version tag.
func majorMinor(version string) (int, int, bool) {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}

	minorPart, _, _ := strings.Cut(parts[1], "-")

	major, errMajor := strconv.Atoi(parts[0])
	minor, errMinor := strconv.Atoi(minorPart)

	if errMajor != nil || errMinor != nil {
		return 0, 0, false
	}

	return major, minor, true
}

// cacheVersionInBackground runs cacheVersion detached from the request, once
// at a time per version.
func (r *Registry) cacheVersionInBackground(ctx context.Context, version, indexDigest string, index cachedManifest) {
	ctx = context.WithoutCancel(ctx)

	go func() {
		_, _, _ = r.downloads.Do("version:"+version, func() (any, error) {
			r.cacheVersion(ctx, version, indexDigest, index)

			return struct{}{}, nil
		})
	}()
}

// serveCachedBlob serves a blob from the store when a stored version
// references it, downloading it first if needed. It returns false when the
// caller should fall back to redirecting to the upstream.
func (r *Registry) serveCachedBlob(writer http.ResponseWriter, req *http.Request, digest string) bool {
	if r.store == nil {
		return false
	}

	ctx := req.Context()

	size, ok := r.blobSize(ctx, digest)
	if !ok {
		return false
	}

	if err := r.ensureBlob(ctx, digest, size); err != nil {
		r.logger.WarnContext(ctx, "could not cache an agent image layer, redirecting", "digest", digest, "error", err)

		return false
	}

	if err := r.serveStoredBlob(writer, req, digest, size); err != nil {
		r.logger.WarnContext(ctx, "could not serve a cached agent image layer", "digest", digest, "error", err)

		return false
	}

	return true
}

// blobCached reports whether a blob is complete in the store.
func (r *Registry) blobCached(ctx context.Context, digest string) bool {
	reader, err := r.store.Read(ctx, blobDoneKey(digest))
	if err != nil {
		return false
	}

	_ = reader.Close()

	return true
}

// ensureBlob downloads a blob into the store unless it is already there.
// Concurrent calls for one digest share a single download.
func (r *Registry) ensureBlob(ctx context.Context, digest string, size int64) error {
	if r.blobCached(ctx, digest) {
		return nil
	}

	_, err, _ := r.downloads.Do(digest, func() (any, error) {
		if r.blobCached(ctx, digest) {
			return struct{}{}, nil
		}

		// The download outlives the request that started it: a client giving
		// up must not waste what was already fetched for the next one.
		dlCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), blobDownloadTimeout)
		defer cancel()

		return struct{}{}, r.downloadBlob(dlCtx, digest, size)
	})

	return err
}

// downloadBlob fetches a blob through the upstream's redirect, writes it to
// the store while hashing it, and marks it complete only when its digest and
// size match.
func (r *Registry) downloadBlob(ctx context.Context, digest string, size int64) error {
	location, err := r.blobLocation(ctx, digest)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return fmt.Errorf("build blob request: %w", err)
	}

	resp, err := r.blobClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: blob download: %w", errUpstreamNetwork, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: blob %d", errUpstreamStatus, resp.StatusCode)
	}

	hasher := sha256.New()
	counter := &countingReader{reader: io.LimitReader(resp.Body, maxBlobBytes+1)}

	if err := r.store.Write(ctx, blobKey(digest), io.TeeReader(counter, hasher)); err != nil {
		return fmt.Errorf("store blob: %w", err)
	}

	got := "sha256:" + hex.EncodeToString(hasher.Sum(nil))

	switch {
	case got != digest:
		_ = r.store.Delete(ctx, blobKey(digest))

		return fmt.Errorf("%w: asked %s, got %s", errBlobDigest, digest, got)
	case size > 0 && counter.n != size:
		_ = r.store.Delete(ctx, blobKey(digest))

		return fmt.Errorf("%w: %d bytes, expected %d", errBlobSize, counter.n, size)
	}

	if err := r.store.Write(ctx, blobDoneKey(digest), strings.NewReader(digest)); err != nil {
		return fmt.Errorf("mark blob stored: %w", err)
	}

	r.logger.InfoContext(ctx, "agent image layer cached", "digest", digest, "bytes", counter.n)

	return nil
}

type countingReader struct {
	reader io.Reader
	n      int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	c.n += int64(n)

	return n, err //nolint:wrapcheck // an io.Reader returns io.EOF as is
}

// serveStoredBlob streams a blob from the store. It returns errBlobNotCached
// when the store does not hold it complete.
func (r *Registry) serveStoredBlob(writer http.ResponseWriter, req *http.Request, digest string, size int64) error {
	ctx := req.Context()

	if !r.blobCached(ctx, digest) {
		return errBlobNotCached
	}

	reader, err := r.store.Read(ctx, blobKey(digest))
	if err != nil {
		return fmt.Errorf("open stored blob: %w", err)
	}
	defer func() { _ = reader.Close() }()

	header := writer.Header()
	header.Set("Content-Type", "application/octet-stream")
	header.Set("Docker-Content-Digest", digest)
	header.Set("Content-Length", strconv.FormatInt(size, 10))
	writer.WriteHeader(http.StatusOK)

	if req.Method == http.MethodGet {
		_, _ = io.Copy(writer, reader)
	}

	return nil
}

// imageRefs lists what a per-platform manifest references: its config and
// layers, with their sizes. An index has none.
func imageRefs(body []byte) map[string]int64 {
	var manifest struct {
		Config struct {
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"config"`
		Layers []struct {
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"layers"`
	}

	refs := map[string]int64{}

	if json.Unmarshal(body, &manifest) != nil {
		return refs
	}

	if digestPattern.MatchString(manifest.Config.Digest) {
		refs[manifest.Config.Digest] = manifest.Config.Size
	}

	for _, layer := range manifest.Layers {
		if digestPattern.MatchString(layer.Digest) {
			refs[layer.Digest] = layer.Size
		}
	}

	return refs
}

// indexChildren lists the per-platform manifests of an index.
func indexChildren(body []byte) []string {
	var index struct {
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}

	if json.Unmarshal(body, &index) != nil {
		return nil
	}

	children := make([]string, 0, len(index.Manifests))

	for _, child := range index.Manifests {
		if len(children) >= maxWarmedChildren {
			break
		}

		if digestPattern.MatchString(child.Digest) {
			children = append(children, child.Digest)
		}
	}

	return children
}
