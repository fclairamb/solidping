package checks

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

func newFilteredStatsService(t *testing.T) (*Service, db.Service, *models.Organization) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	return NewService(dbSvc, notifier.NewLocalEventNotifier(), nil, nil), dbSvc, org
}

func seedFilteredCheck(
	t *testing.T, dbSvc db.Service, orgUID, slug string, status models.CheckStatus, results ...models.ResultStatus,
) {
	t.Helper()

	check := models.NewCheck(orgUID, slug, "http")
	check.Config = models.JSONMap{"url": "https://" + slug + ".acme.com"}
	check.Status = status
	require.NoError(t, dbSvc.CreateCheck(t.Context(), check))

	for idx, result := range results {
		row := models.NewResult(orgUID, check.UID, result, 10)
		row.PeriodStart = time.Now().UTC().Add(-time.Duration(idx+1) * time.Minute)
		require.NoError(t, dbSvc.CreateResult(t.Context(), row))
	}
}

// TestFilteredStatsBypassUnfilteredCache: a filtered request neither reads nor
// writes the unfiltered cache entries (spec 2026-12-18-12).
func TestFilteredStatsBypassUnfilteredCache(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	svc, dbSvc, org := newFilteredStatsService(t)

	seedFilteredCheck(t, dbSvc, org.UID, "api-up", models.CheckStatusUp)

	primed, err := svc.GetCheckStats(ctx, org.Slug)
	r.NoError(err)
	r.Equal(1, primed.Total)
	r.Nil(primed.Availability24h)

	// Behind the caches' back: a down check with results.
	seedFilteredCheck(t, dbSvc, org.UID, "api-down", models.CheckStatusDown,
		models.ResultStatusUp, models.ResultStatusDown)

	down := &CheckFilter{Statuses: []models.CheckStatus{models.CheckStatusDown}}

	filtered, err := svc.GetCheckStatsParts(ctx, org.Slug, AllCheckStatsParts(), down)
	r.NoError(err)
	r.Equal(1, filtered.Total, "not read from the unfiltered counters")
	r.Equal(1, filtered.Down)
	r.NotNil(filtered.Availability24h, "not read from the unfiltered availability")
	r.InDelta(50, *filtered.Availability24h, 1e-9)

	again, err := svc.GetCheckStats(ctx, org.Slug)
	r.NoError(err)
	r.Equal(1, again.Total, "the unfiltered counters were not rewritten")
	r.Nil(again.Availability24h, "the unfiltered availability was not rewritten")

	// An empty filter is no filter: the unfiltered cache answers.
	empty, err := svc.GetCheckStatsParts(ctx, org.Slug, AllCheckStatsParts(), &CheckFilter{})
	r.NoError(err)
	r.Equal(1, empty.Total)

	r.Len(svc.availabilityCache.entries, 1, "only the unfiltered entry there")
	r.Equal(1, svc.filteredAvailability.len())

	// The filtered availability is cached on its own: served from it within
	// the TTL.
	seedFilteredCheck(t, dbSvc, org.UID, "api-down-too", models.CheckStatusDown, models.ResultStatusDown)

	cached, err := svc.GetCheckStatsParts(ctx, org.Slug, CheckStatsParts{Availability: true}, down)
	r.NoError(err)
	r.InDelta(50, *cached.Availability24h, 1e-9)
}

// TestFilteredAvailabilityLeavesNeverWorkedSamplesOut: as the org-wide
// figure, the filtered one does not count a sample that never worked.
func TestFilteredAvailabilityLeavesNeverWorkedSamplesOut(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	svc, dbSvc, org := newFilteredStatsService(t)

	seedFilteredCheck(t, dbSvc, org.UID, "api", models.CheckStatusUp, models.ResultStatusUp)

	pending := models.SampleStatePending
	sample := models.NewCheck(org.UID, "api-sample", "http")
	sample.Config = models.JSONMap{"url": "https://sample.acme.com"}
	sample.SampleState = &pending
	r.NoError(dbSvc.CreateCheck(ctx, sample))

	row := models.NewResult(org.UID, sample.UID, models.ResultStatusDown, 10)
	row.PeriodStart = time.Now().UTC().Add(-time.Minute)
	r.NoError(dbSvc.CreateResult(ctx, row))

	stats, err := svc.GetCheckStatsParts(ctx, org.Slug, CheckStatsParts{Availability: true}, &CheckFilter{Query: "api"})
	r.NoError(err)
	r.NotNil(stats.Availability24h)
	r.InDelta(100, *stats.Availability24h, 1e-9)

	nothing, err := svc.GetCheckStatsParts(ctx, org.Slug, AllCheckStatsParts(), &CheckFilter{Query: "nope"})
	r.NoError(err)
	r.Zero(nothing.Total)
	r.Nil(nothing.Availability24h, "no data, never 100")
}

// TestCreateCheckDropsFilteredAvailabilityOfItsOrg: a new check can match a
// cached filter, so creating one drops every filtered entry of its org, and
// only of its org.
func TestCreateCheckDropsFilteredAvailabilityOfItsOrg(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)
	svc, _, org := newFilteredStatsService(t)

	svc.filteredAvailability.put(org.UID, org.UID+"|a", [3]*float64{})
	svc.filteredAvailability.put(org.UID, org.UID+"|b", [3]*float64{})
	svc.filteredAvailability.put("other-org", "other-org|a", [3]*float64{})

	_, err := svc.CreateCheck(ctx, org.Slug, CreateCheckRequest{
		Type: "http", Config: map[string]any{"url": "https://new.acme.com"},
	})
	r.NoError(err)

	r.Equal(1, svc.filteredAvailability.len())
	_, kept := svc.filteredAvailability.get("other-org|a", time.Hour)
	r.True(kept)
}

// TestFilteredAvailabilityCacheIsBounded: hand-made filters cannot grow the
// process; the oldest entry goes first.
func TestFilteredAvailabilityCacheIsBounded(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	cache := filteredAvailabilityCache{bound: 3}

	for idx := range 6 {
		cache.put("org", fmt.Sprintf("key-%d", idx), [3]*float64{})
		r.LessOrEqual(cache.len(), 3)
		time.Sleep(time.Millisecond)
	}

	r.Equal(3, cache.len())

	for idx := range 3 {
		_, ok := cache.get(fmt.Sprintf("key-%d", idx), time.Hour)
		r.False(ok, "key-%d dropped", idx)
	}

	_, ok := cache.get("key-5", time.Hour)
	r.True(ok)

	// Rewriting a held key never evicts another.
	cache.put("org", "key-5", [3]*float64{})
	r.Equal(3, cache.len())

	// The default bound applies to a zero value.
	var unbounded filteredAvailabilityCache
	for idx := range defaultFilteredAvailabilityCacheSize + 5 {
		unbounded.put("org", fmt.Sprintf("key-%d", idx), [3]*float64{})
	}

	r.Equal(defaultFilteredAvailabilityCacheSize, unbounded.len())

	_, ok = unbounded.get("key-0", -time.Second)
	r.False(ok, "an expired entry is a miss")
}

// TestCheckFilterCacheKeyIsCanonical: two spellings of one filter share a key,
// two filters never do.
func TestCheckFilterCacheKeyIsCanonical(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	group := "g1"

	one := CheckFilter{
		Labels: map[string]string{"env": "prod", "team": "web"}, CheckGroupUID: &group, Query: "api",
		Types: []string{"http", "tcp"}, Statuses: []models.CheckStatus{models.CheckStatusUp, models.CheckStatusDown},
		StatusDisabled: true,
	}
	two := CheckFilter{
		Labels: map[string]string{"team": "web", "env": "prod"}, CheckGroupUID: &group, Query: "api",
		Types: []string{"tcp", "http", "tcp"}, Statuses: []models.CheckStatus{models.CheckStatusDown, models.CheckStatusUp},
		StatusDisabled: true,
	}

	r.Equal(one.cacheKey(), two.cacheKey())
	r.False(one.IsZero())
	r.True((&CheckFilter{}).IsZero())

	forged := CheckFilter{Query: `api"|group="g1`}
	r.NotEqual(forged.cacheKey(), (&CheckFilter{Query: "api", CheckGroupUID: &group}).cacheKey())

	disabledOnly := CheckFilter{StatusDisabled: true}
	r.NotEqual(disabledOnly.cacheKey(), (&CheckFilter{}).cacheKey())
}
