package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Check types and the ungrouped token of the stats filter fixture.
const (
	statsTypeHTTP = "http"
	statsTypeTCP  = "tcp"
	statsNoGroup  = "none"
)

// statusHistogram keys a status histogram by (status, enabled).
type statusHistogram map[[2]int]int

func histogramKey(status models.CheckStatus, enabled bool) [2]int {
	flag := 0
	if enabled {
		flag = 1
	}

	return [2]int{int(status), flag}
}

// runCheckStatsFilters checks the filtered dashboard numbers (spec
// 2026-12-18-12): GetCheckStatusCounts with a filter counts exactly the rows
// ListChecks returns for it, and GetMatchingChecksAvailability reads exactly
// the results of those rows.
//
//nolint:funlen // one fixture, then a table of filters
func runCheckStatsFilters(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("stats-filters-org", "Stats Filters Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	prodGroup := models.NewCheckGroup(org.UID, "Production", "production")
	must.NoError(svc.CreateCheckGroup(ctx, prodGroup))
	stagingGroup := models.NewCheckGroup(org.UID, "Staging", "staging")
	must.NoError(svc.CreateCheckGroup(ctx, stagingGroup))

	prodLabel, err := svc.GetOrCreateLabel(ctx, org.UID, lblEnv, lblProd)
	must.NoError(err)

	now := time.Now().UTC()

	type row struct {
		slug     string
		kind     string
		status   models.CheckStatus
		enabled  bool
		group    *models.CheckGroup
		prod     bool
		internal bool
		deleted  bool
		up, down int
	}

	rows := []row{
		{
			slug: "api-prod", kind: statsTypeHTTP, status: models.CheckStatusUp, enabled: true, group: prodGroup,
			prod: true, up: 3,
		},
		{
			slug: "db-prod", kind: statsTypeTCP, status: models.CheckStatusDown, enabled: true, group: prodGroup, prod: true,
			up: 1, down: 2,
		},
		{
			slug: "web-prod-paused", kind: statsTypeHTTP, status: models.CheckStatusDown, enabled: false, group: prodGroup,
			up: 2,
		},
		{
			slug: "api-staging", kind: statsTypeHTTP, status: models.CheckStatusDown, enabled: true, group: stagingGroup,
			prod: true, down: 4,
		},
		{slug: "dns-loose", kind: "dns", status: models.CheckStatusWarning, enabled: true, up: 5},
		{
			slug: "internal-prod", kind: statsTypeHTTP, status: models.CheckStatusUp, enabled: true, group: prodGroup,
			prod: true, internal: true, up: 7,
		},
		{
			slug: "gone-prod", kind: statsTypeHTTP, status: models.CheckStatusDown, enabled: true, group: prodGroup,
			prod: true, deleted: true, down: 9,
		},
	}

	uidOf := make(map[string]string, len(rows))

	for idx := range rows {
		spec := &rows[idx]
		check := models.NewCheck(org.UID, spec.slug, spec.kind)
		check.Status = spec.status
		check.Enabled = spec.enabled
		check.Internal = spec.internal

		if spec.group != nil {
			check.CheckGroupUID = &spec.group.UID
		}

		must.NoError(svc.CreateCheck(ctx, check))
		uidOf[spec.slug] = check.UID

		if spec.prod {
			must.NoError(svc.SetCheckLabels(ctx, check.UID, []string{prodLabel.UID}))
		}

		for i := range spec.up + spec.down {
			status := models.ResultStatusUp
			if i >= spec.up {
				status = models.ResultStatusDown
			}

			result := models.NewResult(org.UID, check.UID, status, 10)
			result.PeriodStart = now.Add(-time.Duration(i+1) * time.Minute)
			must.NoError(svc.CreateResult(ctx, result))
		}

		if spec.deleted {
			must.NoError(svc.DeleteCheck(ctx, check.UID))
		}
	}

	none := statsNoGroup
	windows := []time.Duration{24 * time.Hour, 7 * 24 * time.Hour}

	cases := []struct {
		name   string
		filter *models.ListChecksFilter
		total  int
	}{
		{name: "no filter", filter: nil, total: 5},
		{name: "one group", filter: &models.ListChecksFilter{CheckGroupUID: &prodGroup.UID}, total: 3},
		{name: "ungrouped", filter: &models.ListChecksFilter{CheckGroupUID: &none}, total: 1},
		{name: "label", filter: &models.ListChecksFilter{Labels: map[string]string{lblEnv: lblProd}}, total: 3},
		{name: "search", filter: &models.ListChecksFilter{Query: "api"}, total: 2},
		{name: "type", filter: &models.ListChecksFilter{Types: []string{statsTypeHTTP}}, total: 3},
		{name: "status", filter: &models.ListChecksFilter{Statuses: []models.CheckStatus{models.CheckStatusDown}}, total: 2},
		{name: "disabled", filter: &models.ListChecksFilter{StatusDisabled: true}, total: 1},
		{name: "group and status", filter: &models.ListChecksFilter{
			CheckGroupUID: &prodGroup.UID, Statuses: []models.CheckStatus{models.CheckStatusDown},
		}, total: 1},
		{name: "label and type", filter: &models.ListChecksFilter{
			Labels: map[string]string{lblEnv: lblProd}, Types: []string{statsTypeTCP},
		}, total: 1},
		{name: "matches nothing", filter: &models.ListChecksFilter{Query: "no-such-check"}, total: 0},
		{name: "internal switch ignored", filter: &models.ListChecksFilter{Internal: new("all")}, total: 5},
	}

	for idx := range cases {
		tcase := &cases[idx]
		// ListChecks applies no predicate at all without a filter (internal
		// checks included): the list the dashboard shows is the zero filter.
		listFilter := tcase.filter
		if listFilter == nil || listFilter.Internal != nil {
			listFilter = &models.ListChecksFilter{}
		}

		listed, listedTotal, listErr := svc.ListChecks(ctx, org.UID, listFilter)
		must.NoError(listErr, tcase.name)

		counts, countErr := svc.GetCheckStatusCounts(ctx, org.UID, tcase.filter)
		must.NoError(countErr, tcase.name)

		want := statusHistogram{}
		uids := make([]string, 0, len(listed))

		for _, check := range listed {
			want[histogramKey(check.Status, check.Enabled)]++
			uids = append(uids, check.UID)
		}

		got := statusHistogram{}
		total := 0

		for idx := range counts {
			got[histogramKey(counts[idx].Status, counts[idx].Enabled)] += counts[idx].Count
			total += counts[idx].Count
		}

		must.Equal(tcase.total, total, tcase.name)
		must.Equal(int(listedTotal), total, tcase.name)
		must.Equal(want, got, tcase.name)

		matching, availErr := svc.GetMatchingChecksAvailability(ctx, org.UID, tcase.filter, now, windows)
		must.NoError(availErr, tcase.name)

		byUIDs, availErr := svc.GetChecksAvailability(ctx, org.UID, uids, now, windows)
		must.NoError(availErr, tcase.name)
		must.Equal(byUIDs, matching, tcase.name)
	}

	// The prod group: api-prod 3/3, db-prod 1/3, the paused one 2/2.
	group, err := svc.GetMatchingChecksAvailability(
		ctx, org.UID, &models.ListChecksFilter{CheckGroupUID: &prodGroup.UID}, now, windows)
	must.NoError(err)
	must.Equal(int64(6), group[0].Success)
	must.Equal(int64(8), group[0].Total)

	// Nothing matches: no data at all, never a full score.
	empty, err := svc.GetMatchingChecksAvailability(
		ctx, org.UID, &models.ListChecksFilter{Query: "no-such-check"}, now, windows)
	must.NoError(err)
	must.Equal([]models.AvailabilityCounts{{}, {}}, empty)

	// ExcludeUIDs leaves a matching check out.
	excluded, err := svc.GetMatchingChecksAvailability(ctx, org.UID, &models.ListChecksFilter{
		CheckGroupUID: &prodGroup.UID, ExcludeUIDs: []string{uidOf["db-prod"]},
	}, now, windows)
	must.NoError(err)
	must.Equal(int64(5), excluded[0].Success)
	must.Equal(int64(5), excluded[0].Total)
}
