package maintenance

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// fakeLister answers IsActiveAt from a mutable window set, so a test can move
// the world behind the resolver's back the way a window create/edit does.
type fakeLister struct {
	windows []*models.MaintenanceWindow
}

func (f *fakeLister) ListMaintenanceWindowsForCheck(
	_ context.Context, _ string,
) ([]*models.MaintenanceWindow, error) {
	return f.windows, nil
}

func TestResolver_InvalidateAll(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := context.Background()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	lister := &fakeLister{}
	resolver := NewResolver(lister, clk)

	// A window opening in one minute does not exist yet: not in maintenance.
	in := now.Add(time.Minute)
	active, err := resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active)

	// The operator creates the window — behind the resolver's back, exactly
	// what a create does. The CACHED definitions still say "none", so the
	// answer stays false: this is the ≤CacheTTL staleness the invalidation
	// closes (issue #1615).
	lister.windows = []*models.MaintenanceWindow{
		{UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone},
	}
	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active, "cached definitions must not see the new window")

	// InvalidateAll drops the cache: the next call refetches and the window is
	// seen immediately, not up to CacheTTL later.
	resolver.InvalidateAll()
	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.True(active, "after invalidation the new window must resolve")

	// Deleting the window behind the resolver's back is the mirror case.
	lister.windows = nil
	resolver.InvalidateAll()
	active, err = resolver.IsActiveAt(ctx, "check-1", in)
	r.NoError(err)
	r.False(active, "after invalidation a deleted window must stop resolving")
}

func TestResolver_InvalidateAll_ClearsEveryCheck(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	ctx := context.Background()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	lister := &fakeLister{
		windows: []*models.MaintenanceWindow{
			{UID: "w1", StartAt: now, EndAt: now.Add(time.Hour), Recurrence: models.RecurrenceNone},
		},
	}
	resolver := NewResolver(lister, clk)

	in := now.Add(time.Minute)
	for _, uid := range []string{"check-1", "check-2", "check-3"} {
		active, err := resolver.IsActiveAt(ctx, uid, in)
		r.NoError(err)
		r.True(active)
	}

	// One invalidation must clear the whole cache, not one check's entry —
	// the write paths do not know which checks a window touched (group
	// linkage), so they drop everything.
	lister.windows = nil
	resolver.InvalidateAll()
	for _, uid := range []string{"check-1", "check-2", "check-3"} {
		active, err := resolver.IsActiveAt(ctx, uid, in)
		r.NoError(err)
		r.False(active)
	}
}
