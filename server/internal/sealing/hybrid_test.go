package sealing_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// agentsFailingStore fails every active-agent lookup.
type agentsFailingStore struct {
	sealing.Store
}

func (agentsFailingStore) ListActiveAgentsByRegion(context.Context, string, string) ([]*models.Agent, error) {
	return nil, errStore
}

// rawParamStore returns a parameter whose value cannot be encoded.
type rawParamStore struct {
	sealing.Store
}

func (rawParamStore) GetOrgParameter(_ context.Context, _, key string) (*models.Parameter, error) {
	return &models.Parameter{Key: key, Value: models.JSONMap{models.ParameterValueKey: make(chan int)}}, nil
}

// TestIsClassicPerAgentRegion: a region with a shared key is never a
// per-agent region, and a store failure is propagated.
func TestIsClassicPerAgentRegion(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	store, org := newStore(t)

	classic, err := sealing.IsClassicPerAgentRegion(ctx, store, org.UID, "@dc1")
	r.NoError(err)
	r.False(classic, "no agent: hybrid")

	_, err = sealing.IsClassicPerAgentRegion(ctx, agentsFailingStore{Store: store}, org.UID, "@dc1")
	r.ErrorIs(err, errStore)

	_, err = sealing.IsClassicPerAgentRegion(ctx, failingStore{Store: store}, org.UID, "@dc1")
	r.ErrorIs(err, errStore)

	key, err := sealing.NewRegionKey(newRecipient(t), time.Now())
	r.NoError(err)
	r.NoError(sealing.SetRegionKeys(ctx, store, org.UID, map[string]sealing.RegionKey{"@dc1": key}))
	r.NoError(store.SetOrgParameter(ctx, org.UID, regions.ParamCustomRegions,
		[]regions.RegionDefinition{{Slug: "dc1", Name: "DC1"}}, false))

	classic, err = sealing.IsClassicPerAgentRegion(ctx, agentsFailingStore{Store: store}, org.UID, "@dc1")
	r.NoError(err, "a shared-key region does not look its agents up")
	r.False(classic)
}

// TestRegionWindows: a window opens once, closes, and store failures are
// propagated.
func TestRegionWindows(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	store, org := newStore(t)
	now := time.Now()

	r.NoError(sealing.CloseRegionWindow(ctx, store, org.UID, "@dc1"), "closing no window is a no-op")

	opened, err := sealing.OpenRegionWindow(ctx, store, org.UID, "@dc1", now)
	r.NoError(err)
	r.True(opened)

	opened, err = sealing.OpenRegionWindow(ctx, store, org.UID, "@dc1", now.Add(time.Hour))
	r.NoError(err)
	r.False(opened, "an open window is kept")

	windows, err := sealing.RegionWindows(ctx, store, org.UID)
	r.NoError(err)
	r.True(windows["@dc1"].StartedAt.Equal(now.UTC()), "the first opening is kept")

	r.NoError(sealing.CloseRegionWindow(ctx, store, org.UID, "@dc1"))

	windows, err = sealing.RegionWindows(ctx, store, org.UID)
	r.NoError(err)
	r.Empty(windows)

	_, err = sealing.OpenRegionWindow(ctx, failingStore{Store: store}, org.UID, "@dc1", now)
	r.ErrorIs(err, errStore)

	r.ErrorIs(sealing.CloseRegionWindow(ctx, failingStore{Store: store}, org.UID, "@dc1"), errStore)

	_, err = sealing.RegionWindows(ctx, failingStore{Store: store}, org.UID)
	r.ErrorIs(err, errStore)

	windows, err = sealing.RegionWindows(ctx, rawParamStore{Store: store}, org.UID)
	r.NoError(err, "a malformed row reads as none")
	r.Empty(windows)
}

// TestClassicNotice: no state reads as nil, a stored one round-trips, and a
// store failure is propagated.
func TestClassicNotice(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()
	store, org := newStore(t)

	notice, err := sealing.GetClassicNotice(ctx, store, org.UID)
	r.NoError(err)
	r.Nil(notice)

	seen := time.Now().UTC().Truncate(time.Second)
	r.NoError(sealing.SetClassicNotice(ctx, store, org.UID, sealing.ClassicNotice{FirstSeenAt: seen}))

	notice, err = sealing.GetClassicNotice(ctx, store, org.UID)
	r.NoError(err)
	r.NotNil(notice)
	r.True(notice.FirstSeenAt.Equal(seen))
	r.True(notice.SentAt.IsZero())

	_, err = sealing.GetClassicNotice(ctx, failingStore{Store: store}, org.UID)
	r.ErrorIs(err, errStore)
}
