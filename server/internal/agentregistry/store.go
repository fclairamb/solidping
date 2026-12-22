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
	"log/slog"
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

// SpaceReporter is implemented by a Store on a local volume. Before
// downloading layers, the registry checks that the volume keeps a free-space
// margin, so the cache never takes the last bytes from the database sharing
// the volume (issue #1573).
type SpaceReporter interface {
	// FreeSpace returns the bytes still available on the volume, and its size.
	FreeSpace(ctx context.Context) (free, total uint64, err error)
}

// StoredFile is one entry of a Lister listing.
type StoredFile struct {
	// Name is the file name within the listed directory.
	Name    string
	ModTime time.Time
}

// Lister is implemented by a Store that can list a directory of keys. It lets
// the registry sweep the blobs its index no longer references (a lost or
// truncated index, a crash in the middle of a download).
type Lister interface {
	// List returns the files directly under dir; a missing dir is empty.
	List(ctx context.Context, dir string) ([]StoredFile, error)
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
	// inUseTTL is how long after the last pull the image stays worth
	// caching. Past it, the cache is emptied and new releases are no longer
	// downloaded, until an agent pulls again.
	inUseTTL = 30 * 24 * time.Hour
	// pullPersistInterval is how stale the persisted LastPulledAt must be
	// before a pull rewrites the index.
	pullPersistInterval = time.Hour
	// minFreeBytes and minFreeDivisor set the free space a download must
	// leave on the volume: the larger of 512 MiB and a tenth of the volume.
	minFreeBytes   = 512 << 20
	minFreeDivisor = 10
	// staleTempAge is how old a temporary file of the store must be before
	// the sweep deletes it: older than any download still running.
	staleTempAge = 2 * blobDownloadTimeout
	blobsDir     = "blobs"
)

var (
	errBlobSize      = errors.New("upstream blob has an unexpected size")
	errBlobDigest    = errors.New("upstream blob digest mismatch")
	errBlobNotCached = errors.New("blob not cached")
	errLowDiskSpace  = errors.New("not enough free disk space to cache the agent image")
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
	// LastPulledAt is when an agent last pulled from this registry, across
	// restarts (see inUse).
	LastPulledAt time.Time `json:"lastPulledAt,omitzero"`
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
		r.warnFailure(ctx, "could not store the manifest", err, "digest", digest)

		return
	}

	if ref != digest {
		if err := r.store.Write(ctx, tagKey(ref), bytes.NewReader(storedTagBody(digest))); err != nil {
			r.warnFailure(ctx, "could not store the tag", err, "ref", ref)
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
			r.warnFailure(ctx, "could not read the stored manifest", err, "digest", digest)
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

// inUse reports whether the image is worth keeping in the store: an agent
// pulled from this registry, in this process or before a restart, less than
// inUseTTL ago. Most servers never run an agent: they should not download a
// few hundred MB of image on every upgrade (issue #1483), nor keep doing it
// for good because an agent pulled once (issue #1573).
func (r *Registry) inUse(ctx context.Context) bool {
	last := r.lastPulled()

	index := r.loadIndex(ctx)

	// The pull of this process is persisted with the next index write.
	r.indexMu.Lock()
	if index.LastPulledAt.After(last) {
		last = index.LastPulledAt
	} else {
		index.LastPulledAt = last.UTC()
	}
	r.indexMu.Unlock()

	return !last.IsZero() && time.Since(last) < inUseTTL
}

// lastPulled is when this process last served a manifest, or zero.
func (r *Registry) lastPulled() time.Time {
	nanos := r.lastPull.Load()
	if nanos == 0 {
		return time.Time{}
	}

	return time.Unix(0, nanos)
}

// notePull records a pull in the index, persisting it at most once per
// pullPersistInterval, so that a restarted server knows the image is in use.
func (r *Registry) notePull(ctx context.Context) {
	index := r.loadIndex(ctx)
	now := time.Now().UTC()

	r.indexMu.Lock()

	persist := now.Sub(index.LastPulledAt) > pullPersistInterval
	index.LastPulledAt = now

	var (
		body []byte
		err  error
	)

	if persist {
		body, err = json.Marshal(index)
	}

	r.indexMu.Unlock()

	if persist {
		r.writeIndex(ctx, body, err)
	}
}

// writeIndex stores a marshaled index, logging a failure.
func (r *Registry) writeIndex(ctx context.Context, body []byte, err error) bool {
	if err == nil {
		err = r.store.Write(ctx, indexKey, bytes.NewReader(body))
	}

	if err != nil {
		r.warnFailure(ctx, "could not store the agent image index", err)

		return false
	}

	return true
}

// loadIndex returns the store's index, read once. An index written before
// LastPulledAt existed, by a server that cached images, gets one inUseTTL of
// grace from now, persisted so that restarts do not extend it.
func (r *Registry) loadIndex(ctx context.Context) *storeIndex {
	r.indexMu.Lock()

	if r.index != nil {
		defer r.indexMu.Unlock()

		return r.index
	}

	index := &storeIndex{Versions: map[string]*storedVersion{}}

	body, err := r.readStored(ctx, indexKey)
	if err == nil {
		if json.Unmarshal(body, index) != nil || index.Versions == nil {
			r.logger.WarnContext(ctx, "the agent image index is unreadable, starting from an empty one")

			index = &storeIndex{Versions: map[string]*storedVersion{}}
		}
	}

	r.index = index

	var (
		legacy  = len(index.Versions) > 0 && index.LastPulledAt.IsZero()
		payload []byte
		jsonErr error
	)

	if legacy {
		index.LastPulledAt = time.Now().UTC()
		payload, jsonErr = json.Marshal(index)
	}

	r.indexMu.Unlock()

	if legacy {
		r.writeIndex(ctx, payload, jsonErr)
	}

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

	if r.writeIndex(ctx, body, err) {
		r.deleteDropped(ctx, index, dropped)
	}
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

	if r.store == nil {
		return
	}

	if !r.inUse(ctx) {
		r.dropUnused(ctx)

		return
	}

	r.recordVersion(ctx, version, manifests, blobs)

	if !r.roomFor(ctx, version, r.missingBytes(ctx, blobs)) {
		return
	}

	for digest, size := range blobs {
		if err := r.ensureBlob(ctx, digest, size); err != nil {
			r.warnFailure(ctx, "could not cache an agent image layer", err, "version", version, "digest", digest)
		}
	}
}

// missingBytes sums the sizes of the blobs the store does not hold yet.
func (r *Registry) missingBytes(ctx context.Context, blobs map[string]int64) int64 {
	var missing int64

	for digest, size := range blobs {
		if !r.blobCached(ctx, digest) {
			missing += size
		}
	}

	return missing
}

// roomFor reports whether downloading need bytes leaves the volume its
// free-space margin. A store that cannot tell (S3) always has room. A refusal
// is logged as a warning once per version (what), then at debug level.
func (r *Registry) roomFor(ctx context.Context, what string, need int64) bool {
	reporter, ok := r.store.(SpaceReporter)
	if !ok || need <= 0 {
		return true
	}

	free, total, err := reporter.FreeSpace(ctx)
	if err != nil {
		r.logger.DebugContext(ctx, "could not read the free disk space", "error", err)

		return true
	}

	margin := max(uint64(minFreeBytes), total/minFreeDivisor)
	if free >= uint64(need)+margin {
		return true
	}

	level := slog.LevelDebug
	if _, warned := r.lowSpaceWarned.LoadOrStore(what, true); !warned {
		level = slog.LevelWarn
	}

	r.logger.Log(ctx, level, "not caching the agent image: the disk would run low on free space, "+
		"agents get the layers from the upstream registry instead",
		"version", what, "needed_bytes", need, "free_bytes", free, "min_free_bytes", margin)

	return false
}

// dropUnused empties the store once the image is no longer in use: every
// version, the blobs, and the files the index lost track of.
func (r *Registry) dropUnused(ctx context.Context) {
	index := r.loadIndex(ctx)

	r.indexMu.Lock()

	if len(index.Versions) == 0 {
		r.indexMu.Unlock()

		return
	}

	dropped := index.Versions
	index.Versions = map[string]*storedVersion{}
	body, err := json.Marshal(index)

	r.indexMu.Unlock()

	if !r.writeIndex(ctx, body, err) {
		return
	}

	r.logger.InfoContext(ctx, "no agent pulled the image for a while, emptying the agent image cache",
		"since", index.LastPulledAt, "versions", len(dropped))
	r.deleteDropped(ctx, index, dropped)
	r.sweepOrphans(ctx)
}

// sweepOrphans deletes the blobs no indexed version references (left by a
// lost or truncated index) and stale temporary files (a crash in the middle
// of a write). Stores that cannot list are not swept.
func (r *Registry) sweepOrphans(ctx context.Context) {
	lister, ok := r.store.(Lister)
	if !ok {
		return
	}

	files, err := lister.List(ctx, blobsDir)
	if err != nil {
		r.logger.WarnContext(ctx, "could not list the agent image cache", "error", err)

		return
	}

	index := r.loadIndex(ctx)

	r.indexMu.Lock()

	used := map[string]bool{}
	for _, version := range index.Versions {
		for digest := range version.Blobs {
			used[strings.TrimPrefix(digest, "sha256:")] = true
		}
	}

	r.indexMu.Unlock()

	deleted := 0

	for i := range files {
		file := &files[i]

		if strings.HasPrefix(file.Name, ".") {
			if time.Since(file.ModTime) < staleTempAge {
				continue
			}
		} else if used[strings.TrimSuffix(file.Name, ".ok")] {
			continue
		}

		if err := r.store.Delete(ctx, blobsDir+"/"+file.Name); err != nil {
			r.logger.WarnContext(ctx, "could not delete an orphaned agent image file", "name", file.Name, "error", err)

			continue
		}

		deleted++
	}

	if deleted > 0 {
		r.logger.InfoContext(ctx, "deleted orphaned files from the agent image cache", "files", deleted)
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

	if persist {
		r.writeIndex(ctx, body, err)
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
// caller should fall back to redirecting to the upstream, unless the client
// went away (the request context is canceled).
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
		r.warnFailure(ctx, "could not cache an agent image layer, redirecting", err, "digest", digest)

		return false
	}

	if err := r.serveStoredBlob(writer, req, digest, size); err != nil {
		r.warnFailure(ctx, "could not serve a cached agent image layer", err, "digest", digest)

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

	// On a canceled context the check above fails even for a blob that is
	// stored: do not start a download nobody waits for.
	if err := ctx.Err(); err != nil {
		return err
	}

	_, err, _ := r.downloads.Do(digest, func() (any, error) {
		if r.blobCached(ctx, digest) {
			return struct{}{}, nil
		}

		if !r.roomFor(ctx, digest, size) {
			return nil, errLowDiskSpace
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
		if err := ctx.Err(); err != nil {
			return err
		}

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
