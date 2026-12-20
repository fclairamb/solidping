package discovery

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// candidateFor leaves alone a row with nothing to compare: no owned fields,
// or applied values it cannot read.
func TestCandidateForWithoutAnythingToCompare(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	checkUID := "check"
	row := &models.DiscoveredCheck{Name: "acme", Config: json.RawMessage(`{}`)}
	stored := &listedRow{PromotedToCheckUID: &checkUID, Applied: json.RawMessage(`{"name":"old"}`)}

	r.Nil(candidateFor(row, stored), "no owned fields")

	row.Metadata = json.RawMessage(`{"owned":["name"]}`)
	r.NotNil(candidateFor(row, stored))

	stored.Applied = json.RawMessage(`[1]`)
	r.Nil(candidateFor(row, stored), "applied is not an object")
}

// A config field the source no longer gives is removed from the check and
// from applied.
func TestWithAppliedDropsAnAbsentField(t *testing.T) {
	t.Parallel()

	applied := withApplied(
		map[string]any{"name": "acme", "config": map[string]any{"port": 80, "path": "/"}},
		map[string]any{"name": "acme"},
		[]string{"config.port"},
	)

	require.Equal(t, map[string]any{"name": "acme", "config": map[string]any{"path": "/"}}, applied)
}

func TestCanonicalAndSourceName(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Equal(`{"a":1,"b":2}`, canonical(map[string]any{"b": 2, "a": 1.0}))
	r.NotEmpty(canonical(make(chan int)), "a value JSON cannot encode still compares")

	name, slug := "acme", "acme-slug"
	r.Equal("acme", sourceName(&models.Check{UID: "u", Name: &name, Slug: &slug}))
	r.Equal("acme-slug", sourceName(&models.Check{UID: "u", Slug: &slug}))
	r.Equal("u", sourceName(&models.Check{UID: "u"}))
}

// The writes of the reconciliation report their failure, and reconcile logs a
// failed load instead of failing the page.
func TestReconcileStorageErrors(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	r.NoError(dbSvc.Close())

	idb := dbSvc.DB()

	r.Error(storeApplied(ctx, idb, "row", map[string]any{"bad": make(chan int)}))
	r.Error(storeApplied(ctx, idb, "row", map[string]any{"name": "acme"}))
	r.Error(storeReconcileError(ctx, idb, "row", "refused"))

	sink := &Sink{Updater: noopUpdater{}}
	sink.reconcile(ctx, idb, &models.Check{UID: "source"}, []*reconcileCandidate{{checkUID: "check"}})
}

type noopUpdater struct{}

func (noopUpdater) NormalizeConfig(_ string, config map[string]any) map[string]any { return config }

func (noopUpdater) UpdateFromDiscovery(
	_ context.Context, _ *models.Check, _ *string, _ map[string]any, _ string,
) error {
	return nil
}
