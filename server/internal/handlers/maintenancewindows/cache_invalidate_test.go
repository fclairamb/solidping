package maintenancewindows

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// fakeInvalidator counts InvalidateAll calls, standing in for the shared
// *maintenance.Resolver the app wiring hands the service.
type fakeInvalidator struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeInvalidator) InvalidateAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
}

func (f *fakeInvalidator) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// newInvalidateFixture is the minimal db + org + wired service the invalidation
// tests need — publishFixture's subscriber machinery is out of scope here.
func newInvalidateFixture(t *testing.T) (*Service, *fakeInvalidator, string) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	r.NoError(dbSvc.Initialize(ctx))

	org := models.NewOrganization("mw-inval", "mw-inval")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := NewService(dbSvc)
	inv := &fakeInvalidator{}
	svc.SetMaintenanceCacheInvalidator(inv)

	return svc, inv, org.Slug
}

// TestInvalidate_OnWritePaths pins issue #1615's wiring: every successful
// window write drops the shared maintenance cache so the ingest paths
// re-resolve windows on their next result, and every FAILED write leaves the
// cache alone (there is nothing new to see).
func TestInvalidate_OnWritePaths(t *testing.T) {
	t.Parallel()

	svc, inv, orgSlug := newInvalidateFixture(t)
	ctx := t.Context()
	r := require.New(t)

	now := time.Now().UTC()

	// A rejected create validates nothing and writes nothing: no invalidation.
	_, err := svc.CreateMaintenanceWindow(ctx, orgSlug, &CreateRequest{
		Title: "backwards", StartAt: now.Add(time.Hour), EndAt: now,
	})
	r.ErrorIs(err, ErrInvalidTimeRange)
	r.Equal(0, inv.count(), "a failed create must not invalidate")

	created, err := svc.CreateMaintenanceWindow(ctx, orgSlug, &CreateRequest{
		Title: "deploy", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
	})
	r.NoError(err)
	r.Equal(1, inv.count(), "a created window must invalidate")

	title := "deploy v2"
	_, err = svc.UpdateMaintenanceWindow(ctx, orgSlug, created.UID, &UpdateRequest{Title: &title})
	r.NoError(err)
	r.Equal(2, inv.count(), "an updated window must invalidate")

	// A failed update (unknown window) changed nothing: no invalidation.
	_, err = svc.UpdateMaintenanceWindow(ctx, orgSlug, "no-such-window", &UpdateRequest{Title: &title})
	r.ErrorIs(err, ErrMaintenanceWindowNotFound)
	r.Equal(2, inv.count(), "a failed update must not invalidate")

	r.NoError(svc.DeleteMaintenanceWindow(ctx, orgSlug, created.UID))
	r.Equal(3, inv.count(), "a deleted window must invalidate")

	err = svc.DeleteMaintenanceWindow(ctx, orgSlug, created.UID)
	r.ErrorIs(err, ErrMaintenanceWindowNotFound)
	r.Equal(3, inv.count(), "a failed delete must not invalidate")
}

// TestInvalidate_SetChecks pins the association write too (issue #1615): the UI
// creates a maintenance window and PUTs its checks in a second request, so a
// resolver cache filled between the two would otherwise keep answering "no
// window targets this check" for up to CacheTTL.
func TestInvalidate_SetChecks(t *testing.T) {
	t.Parallel()

	svc, inv, orgSlug := newInvalidateFixture(t)
	ctx := t.Context()
	r := require.New(t)

	now := time.Now().UTC()
	created, err := svc.CreateMaintenanceWindow(ctx, orgSlug, &CreateRequest{
		Title: "assoc", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
	})
	r.NoError(err)
	r.Equal(1, inv.count(), "a created window must invalidate")

	r.NoError(svc.SetChecks(ctx, orgSlug, created.UID, SetChecksRequest{}))
	r.Equal(2, inv.count(), "re-associating a window's checks must invalidate")

	err = svc.SetChecks(ctx, orgSlug, "no-such-window", SetChecksRequest{})
	r.ErrorIs(err, ErrMaintenanceWindowNotFound)
	r.Equal(2, inv.count(), "a failed association write must not invalidate")
}

// TestInvalidate_NilInvalidatorIsNoOp keeps the constructor contract: a service
// without the wiring (every existing test) never panics.
func TestInvalidate_NilInvalidatorIsNoOp(t *testing.T) {
	t.Parallel()

	svc, _, orgSlug := newInvalidateFixture(t)
	svc.maintenanceCache = nil // the fixture wired one; undo it.
	ctx := t.Context()
	r := require.New(t)

	now := time.Now().UTC()
	created, err := svc.CreateMaintenanceWindow(ctx, orgSlug, &CreateRequest{
		Title: "no wiring", StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
	})
	r.NoError(err)
	r.NoError(svc.DeleteMaintenanceWindow(ctx, orgSlug, created.UID))
}
