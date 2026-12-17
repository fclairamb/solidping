package agentregistry_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agentregistry"
)

// storedIndex is the part of index.json the tests look at.
type storedIndex struct {
	Versions     map[string]json.RawMessage `json:"versions"`
	LastPulledAt time.Time                  `json:"lastPulledAt"`
}

func readIndex(t *testing.T, store *memStore) storedIndex {
	t.Helper()

	var index storedIndex

	store.mu.Lock()
	body, ok := store.files["index.json"]
	store.mu.Unlock()

	if ok {
		require.NoError(t, json.Unmarshal(body, &index))
	}

	return index
}

// storedVersions lists the versions index.json records.
func storedVersions(t *testing.T, store *memStore) []string {
	t.Helper()

	versions := readIndex(t, store).Versions

	names := make([]string, 0, len(versions))
	for name := range versions {
		names = append(names, name)
	}

	slices.Sort(names)

	return names
}

// setLastPulledAt rewrites index.json with another LastPulledAt; the zero
// time removes it, as in an index written before it existed.
func setLastPulledAt(t *testing.T, store *memStore, at time.Time) {
	t.Helper()

	store.mu.Lock()
	defer store.mu.Unlock()

	var index map[string]any

	require.NoError(t, json.Unmarshal(store.files["index.json"], &index))

	if at.IsZero() {
		delete(index, "lastPulledAt")
	} else {
		index["lastPulledAt"] = at
	}

	body, err := json.Marshal(index)
	require.NoError(t, err)

	store.files["index.json"] = body
}

// diskStore is a memStore on a volume with a given free space, which can list
// its directories.
type diskStore struct {
	*memStore

	free, total uint64
	modTimes    map[string]time.Time
}

func (d *diskStore) FreeSpace(context.Context) (uint64, uint64, error) { return d.free, d.total, nil }

func (d *diskStore) List(_ context.Context, dir string) ([]agentregistry.StoredFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var files []agentregistry.StoredFile

	for key := range d.files {
		name, ok := strings.CutPrefix(key, dir+"/")
		if !ok || strings.Contains(name, "/") {
			continue
		}

		modTime, ok := d.modTimes[key]
		if !ok {
			modTime = time.Now()
		}

		files = append(files, agentregistry.StoredFile{Name: name, ModTime: modTime})
	}

	return files, nil
}

// TestCacheExpiresWhenNoAgentPulls: a server that cached the image once, and
// that no agent pulled from for over a month, empties its cache and stops
// downloading new releases (issue #1573). Before, any version in the index
// kept the registry "in use" for good.
func TestCacheExpiresWhenNoAgentPulls(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3", "1.3.0")
	store := newMemStore()

	warmOnce(t, newStoredRegistry(up, store, func() string { return "1.2.3" }))
	r.True(store.hasBlob(up.image("1.2.3").layerDigest))
	r.False(readIndex(t, store).LastPulledAt.IsZero(), "the pull is persisted")

	setLastPulledAt(t, store, time.Now().Add(-31*24*time.Hour))

	downloads := up.cdnCalls.Load()
	restarted := newStoredRegistry(up, store, func() string { return "1.3.0" })
	restarted.Warm(t.Context())

	r.Equal(downloads, up.cdnCalls.Load(), "the new release is not downloaded")
	r.Empty(storedVersions(t, store), "the cache is emptied")
	r.False(store.hasBlob(up.image("1.2.3").layerDigest))
	r.False(store.has("blobs/"+strings.TrimPrefix(up.image("1.2.3").layerDigest, "sha256:")),
		"the layer itself is deleted")

	rec := do(t, restarted, http.MethodGet, "/v2/solidping/manifests/current")
	r.Equal(http.StatusOK, rec.Code)
	r.Eventually(func() bool { return store.hasBlob(up.image("1.3.0").layerDigest) },
		5*time.Second, 5*time.Millisecond, "a new pull caches again")
}

// TestIndexWithoutLastPullGetsAGracePeriod: an index written before
// LastPulledAt existed keeps the image in use for one more period, and that
// period starts once, not at every restart.
func TestIndexWithoutLastPullGetsAGracePeriod(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3", "1.3.0")
	store := newMemStore()

	warmOnce(t, newStoredRegistry(up, store, func() string { return "1.2.3" }))
	setLastPulledAt(t, store, time.Time{})

	restarted := newStoredRegistry(up, store, func() string { return "1.3.0" })
	restarted.Warm(t.Context())

	r.True(store.hasBlob(up.image("1.3.0").layerDigest), "still in use")

	grace := readIndex(t, store).LastPulledAt
	r.WithinDuration(time.Now(), grace, time.Minute, "the grace period is persisted")

	newStoredRegistry(up, store, func() string { return "1.3.0" }).Warm(t.Context())
	r.Equal(grace, readIndex(t, store).LastPulledAt, "a restart does not extend it")
}

// TestLowDiskSpaceSkipsCaching: when downloading the image would leave the
// volume under its free-space margin, nothing is downloaded and agents get the
// layers from the upstream (issue #1573: the cache filled a 1 GB volume and
// the SQLite database could no longer write).
func TestLowDiskSpaceSkipsCaching(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3")
	store := &diskStore{memStore: newMemStore(), free: 500 << 20, total: 1 << 30}
	reg := newStoredRegistry(up, store, func() string { return "1.2.3" })

	warmOnce(t, reg)
	warmOnce(t, reg)

	r.Zero(up.cdnCalls.Load(), "no layer downloaded")
	r.False(store.hasBlob(up.image("1.2.3").layerDigest))

	rec := do(t, reg, http.MethodGet, "/v2/solidping/blobs/"+up.image("1.2.3").layerDigest)
	r.Equal(http.StatusTemporaryRedirect, rec.Code, "the layer is redirected to the upstream")
	r.Zero(up.cdnCalls.Load(), "still nothing downloaded")

	store.mu.Lock()
	store.free = 4 << 30
	store.mu.Unlock()

	warmOnce(t, reg)
	r.True(store.hasBlob(up.image("1.2.3").layerDigest), "cached once there is room")
}

// TestOrphanedBlobsAreSwept: blobs no indexed version references (a truncated
// index, issue #1573) and stale temporary files are deleted; referenced blobs
// and a temporary file still being written are kept.
func TestOrphanedBlobsAreSwept(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	up := newImageUpstream(t, "1.2.3")
	store := &diskStore{memStore: newMemStore(), free: 100 << 30, total: 200 << 30, modTimes: map[string]time.Time{}}

	warmOnce(t, newStoredRegistry(up, store, func() string { return "1.2.3" }))

	layer := up.image("1.2.3").layerDigest
	r.True(store.hasBlob(layer))

	orphan := strings.Repeat("ab", 32)
	store.files["blobs/"+orphan] = []byte("orphan")
	store.files["blobs/"+orphan+".ok"] = []byte("orphan")
	store.files["blobs/.old.tmp-1"] = []byte("crashed write")
	store.modTimes["blobs/.old.tmp-1"] = time.Now().Add(-24 * time.Hour)
	store.files["blobs/.fresh.tmp-2"] = []byte("write in progress")

	restarted := newStoredRegistry(up, store, func() string { return "1.2.3" })
	restarted.SweepOrphans(t.Context())

	r.False(store.has("blobs/"+orphan), "orphaned blob deleted")
	r.False(store.has("blobs/" + orphan + ".ok"))
	r.False(store.has("blobs/.old.tmp-1"), "stale temporary file deleted")
	r.True(store.has("blobs/.fresh.tmp-2"), "recent temporary file kept")
	r.True(store.hasBlob(layer), "referenced blob kept")

	// A truncated index loses track of every blob: the sweep reclaims them.
	store.files["index.json"] = []byte(`{"versions":{"1.2.3":{"addedAt":"2026-12-14T00:00:00Z","blo`)

	truncated := newStoredRegistry(up, store, func() string { return "" })
	truncated.SweepOrphans(t.Context())

	r.False(store.hasBlob(layer), "blobs of a lost index are reclaimed")
}
