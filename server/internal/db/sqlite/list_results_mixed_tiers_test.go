package sqlite

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// assertMixedTierParity walks every page of a list that straddles the raw/rollup
// split through ListResults and requires the uids, the order and the page
// boundaries of the single SELECT it replaced.
func assertMixedTierParity(t *testing.T, s *Service, name string, filter *models.ListResultsFilter, minRows int) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	var want []*models.Result

	reference := *filter
	reference.Limit = 0
	r.NoError(applyResultsFilter(selectResults(s.db, &want, &reference), &reference).Scan(ctx), name)
	r.GreaterOrEqual(len(want), minRows, "%s: the fixture must return rows", name)

	unlimited, err := s.ListResults(ctx, &reference)
	r.NoError(err, name)
	r.Equal(want, unlimited.Results, "%s: without a limit", name)

	const pageSize = 4

	page := *filter
	page.Limit = pageSize

	for start := 0; start < len(want); start += pageSize {
		resp, listErr := s.ListResults(ctx, &page)
		r.NoError(listErr, name)
		r.Equal(want[start:min(start+pageSize, len(want))], resp.Results, "%s: page at row %d", name, start)

		last := resp.Results[len(resp.Results)-1]
		page.CursorTimestamp, page.CursorUID = &last.PeriodStart, &last.UID
	}

	tail, err := s.ListResults(ctx, &page)
	r.NoError(err, name)
	r.Empty(tail.Results, "%s: nothing after the last row", name)
}

// seedMixedTiers creates two checks with raw rows, hour and day rollups. Every
// rollup shares its period_start with a raw row and with the other check's rows,
// so pages have to break ties on uid across the two sides.
func seedMixedTiers(t *testing.T, s *Service) (*models.Organization, []*models.Check) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization("mixed-tiers-org", "Mixed Tiers Org")
	r.NoError(s.CreateOrganization(ctx, org))

	base := time.Now().UTC().Truncate(24 * time.Hour)
	checks := make([]*models.Check, 0, 2)

	for _, slug := range []string{"acme-api", "acme-web"} {
		check := models.NewCheck(org.UID, slug, "http")
		r.NoError(s.CreateCheck(ctx, check))
		checks = append(checks, check)

		add := func(periodType string, start time.Time, status models.ResultStatus) {
			row := models.NewResult(org.UID, check.UID, status, 42)
			row.PeriodType = periodType
			row.PeriodStart = start
			row.Output = models.JSONMap{"body": "hello"}
			r.NoError(s.CreateResult(ctx, row))
		}

		for i := range 12 {
			status := models.ResultStatusUp
			if i%3 == 0 {
				status = models.ResultStatusDown
			}

			add(models.PeriodTypeRaw, base.Add(-time.Duration(i)*30*time.Minute), status)
		}

		for i := range 8 {
			add(models.PeriodTypeHour, base.Add(-time.Duration(i)*time.Hour), models.ResultStatusUp)
		}

		for i := range 3 {
			add(models.PeriodTypeDay, base.AddDate(0, 0, -i), models.ResultStatusUp)
		}
	}

	return org, checks
}

// assertMixedTierLists runs the parity walk over the filters a results list can
// combine with a tier list that straddles the split.
func assertMixedTierLists(t *testing.T, s *Service) {
	t.Helper()

	r := require.New(t)
	org, checks := seedMixedTiers(t, s)
	since := time.Now().UTC().Truncate(24 * time.Hour).Add(-5 * time.Hour)
	oneCheck := []string{checks[0].UID}

	for name, tc := range map[string]struct {
		filter  models.ListResultsFilter
		minRows int
	}{
		"no tier":            {models.ListResultsFilter{CheckUIDs: oneCheck}, 23},
		"no tier, whole org": {models.ListResultsFilter{}, 46},
		"raw and hour": {models.ListResultsFilter{
			CheckUIDs: oneCheck, PeriodTypes: []string{models.PeriodTypeRaw, models.PeriodTypeHour},
		}, 20},
		"status and window": {models.ListResultsFilter{
			Statuses: []int{int(models.ResultStatusUp)}, PeriodStartAfter: &since,
		}, 10},
		"check type, check info": {models.ListResultsFilter{
			CheckTypes: []string{"http"}, IncludeCheckInfo: true,
		}, 46},
		"no blobs": {models.ListResultsFilter{CheckUIDs: oneCheck, SkipBlobs: true}, 23},
	} {
		tc.filter.OrganizationUID = org.UID
		assertMixedTierParity(t, s, name, &tc.filter, tc.minRows)
	}

	// The projection and the join survive the merge.
	page, err := s.ListResults(t.Context(), &models.ListResultsFilter{
		OrganizationUID: org.UID, CheckUIDs: oneCheck, Limit: 5, IncludeCheckInfo: true, SkipBlobs: true,
	})
	r.NoError(err)
	r.Len(page.Results, 5)

	for _, row := range page.Results {
		r.NotNil(row.CheckSlug)
		r.Equal("acme-api", *row.CheckSlug)
	}
}

// TestListResults_MixedTiersParity pins that reading each side of the raw/rollup
// split apart changes the plan of a results list and nothing else.
func TestListResults_MixedTiersParity(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s, err := New(ctx, Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = s.Close() })
	r.NoError(s.Initialize(ctx))

	assertMixedTierLists(t, s)
}

// TestListResults_MixedTiersUseIndexes: a results list that names no tier, or
// both sides of the split, seeks both partial indexes. The same filter as one
// SELECT scans the table: that is the control.
func TestListResults_MixedTiersUseIndexes(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s, org, check := newResultsPlanService(t)

	for _, periodTypes := range [][]string{nil, {models.PeriodTypeRaw, models.PeriodTypeHour}} {
		filter := &models.ListResultsFilter{
			OrganizationUID: org.UID,
			CheckUIDs:       []string{check.UID},
			PeriodTypes:     periodTypes,
			Limit:           11,
		}

		plan := explainResultsFilter(ctx, t, s, filter)
		r.Contains(plan, "results_raw_idx", "period types %v:\n%s", periodTypes, plan)
		r.Contains(plan, "results_aggregated_idx", "period types %v:\n%s", periodTypes, plan)
		r.NotContains(plan, "SCAN result\n", "period types %v:\n%s", periodTypes, plan)

		control := explainSingleSelect(ctx, t, s, filter)
		r.Contains(control, "SCAN result\n", "one SELECT MUST scan, or this proves nothing:\n%s", control)
	}
}
