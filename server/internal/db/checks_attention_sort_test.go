package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// attentionSortFixture seeds the sort=attention fixture of spec 2026-12-18-10
// in a fresh org and returns the org UID and the slugs in the order the sort
// must produce: warning (changed at T2), down (changed at T1), a stale check
// without a status change, the healthy enabled checks by name without case
// ("A", "b", the created "c", "zeta", then the non-ASCII names "Étoile" before
// "école": the case is folded on ASCII letters only, on both stores, so the
// key of "Étoile" keeps its capital and sorts before "école" byte-wise), then
// the disabled checks by name whatever their stored status ("D was up" before
// "E was down").
func attentionSortFixture(ctx context.Context, t *testing.T, svc db.Service) (string, []string) {
	t.Helper()

	r := require.New(t)

	org := models.NewOrganization("attention-sort-org", "Attention Sort Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	t1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	mkCheck := func(
		slug, name string, status models.CheckStatus, enabled bool, changedAt *time.Time, offset int,
	) {
		c := models.NewCheck(org.UID, slug, "http")
		c.Name = &name
		c.Config = models.JSONMap{"url": "https://acme.example.com/" + slug}
		c.Status = status
		c.Enabled = enabled
		c.StatusChangedAt = changedAt
		// The oldest check is the one that is down: a created_at ordering
		// would list it last.
		c.CreatedAt = created.Add(time.Duration(offset) * time.Minute)
		r.NoError(svc.CreateCheck(ctx, c))
	}

	mkCheck("att-down", "Zulu down", models.CheckStatusDown, true, &t1, 0)
	mkCheck("att-warning", "Yankee warning", models.CheckStatusWarning, true, &t2, 1)
	mkCheck("att-stale", "Xray stale", models.CheckStatusStale, true, nil, 2)
	mkCheck("att-up-b", "b", models.CheckStatusUp, true, &t2, 3)
	mkCheck("att-up-a", "A", models.CheckStatusUp, true, &t1, 4)
	mkCheck("att-created", "c", models.CheckStatusCreated, true, nil, 5)
	mkCheck("att-disabled-down", "E was down", models.CheckStatusDown, false, &t2, 6)
	mkCheck("att-disabled-up", "D was up", models.CheckStatusUp, false, &t1, 7)
	mkCheck("att-up-ecole", "école", models.CheckStatusUp, true, &t1, 8)
	mkCheck("att-up-zeta", "zeta", models.CheckStatusUp, true, &t1, 9)
	mkCheck("att-up-etoile", "Étoile", models.CheckStatusUp, true, &t1, 10)

	return org.UID, []string{
		"att-warning", "att-down", "att-stale",
		"att-up-a", "att-up-b", "att-created",
		"att-up-zeta", "att-up-etoile", "att-up-ecole",
		"att-disabled-up", "att-disabled-down",
	}
}

// walkAttentionSorted pages through the org with sort=attention, threading the
// composite cursor as the checks service does, and returns every slug seen.
func walkAttentionSorted(ctx context.Context, t *testing.T, svc db.Service, orgUID string, limit int) []string {
	t.Helper()

	r := require.New(t)

	var (
		order     []string
		bucket    *int
		changedAt *time.Time
		nameKey   *string
		uid       *string
	)

	for range 100 {
		checks, total, err := svc.ListChecks(ctx, orgUID, &models.ListChecksFilter{
			Limit:                    limit,
			SortByAttention:          true,
			CursorAttentionBucket:    bucket,
			CursorAttentionChangedAt: changedAt,
			CursorAttentionNameKey:   nameKey,
			CursorUID:                uid,
		})
		r.NoError(err)
		r.Equal(int64(11), total, "the total counts the whole org, not the page")

		hasMore := len(checks) > limit
		if hasMore {
			checks = checks[:limit]
		}

		for _, c := range checks {
			order = append(order, *c.Slug)
		}

		if !hasMore || len(checks) == 0 {
			break
		}

		last := checks[len(checks)-1]
		lastBucket, lastName, lastUID := last.AttentionBucket, last.AttentionNameKey, last.UID
		bucket, nameKey, uid = &lastBucket, &lastName, &lastUID
		changedAt = nil
		if lastBucket == 0 {
			changedAt = last.StatusChangedAt
		}
	}

	return order
}

// testChecksAttentionSort pins sort=attention on the store: the single-page
// order, and a keyset walk at every page size that returns each check exactly
// once in that order.
func testChecksAttentionSort(ctx context.Context, t *testing.T, svc db.Service) {
	t.Helper()

	r := require.New(t)

	orgUID, want := attentionSortFixture(ctx, t, svc)

	checks, _, err := svc.ListChecks(ctx, orgUID, &models.ListChecksFilter{Limit: 100, SortByAttention: true})
	r.NoError(err)

	got := make([]string, len(checks))
	for i, c := range checks {
		got[i] = *c.Slug
	}

	r.Equal(want, got,
		"sort=attention: attention items by latest change (none last), then healthy by name, then disabled by name")

	wantBuckets := []int{0, 0, 0, 1, 1, 1, 1, 1, 1, 2, 2}
	for i, c := range checks {
		r.Equalf(wantBuckets[i], c.AttentionBucket, "bucket of %s", *c.Slug)
	}

	r.Equal("a", checks[3].AttentionNameKey, "the name key is the name without case")
	r.Equal("Étoile", checks[7].AttentionNameKey,
		"the name key folds ASCII letters only, the same on SQLite and PostgreSQL")

	for _, limit := range []int{1, 2, 3, 5, 7, 8, 10, 11, 100} {
		r.Equalf(want, walkAttentionSorted(ctx, t, svc, orgUID, limit),
			"the keyset walk at limit=%d must return every check exactly once, in order", limit)
	}

	// The filters still apply with the sort: only the enabled attention
	// statuses, in the same relative order.
	filtered, total, err := svc.ListChecks(ctx, orgUID, &models.ListChecksFilter{
		Limit:           100,
		SortByAttention: true,
		Statuses:        []models.CheckStatus{models.CheckStatusDown, models.CheckStatusWarning},
	})
	r.NoError(err)
	r.Equal(int64(2), total)
	r.Len(filtered, 2)
	r.Equal("att-warning", *filtered[0].Slug)
	r.Equal("att-down", *filtered[1].Slug)
}
