package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Checks of the recent failures fixture.
const (
	failMany     = "many"
	failBroken   = "broken"
	failPaused   = "paused"
	failNothing  = "no-such-check"
	statsTypeDNS = "dns"
)

// failureSpec is one check of the recent failures fixture.
type failureSpec struct {
	slug     string
	kind     string
	status   models.CheckStatus
	enabled  bool
	group    *models.CheckGroup
	prod     bool
	internal bool
	template bool
	deleted  bool
	// runs are (status, age) pairs.
	runs []failedRun
}

type failedRun struct {
	status      models.ResultStatus
	age         time.Duration
	maintenance bool
	periodType  string
}

func runsAt(status models.ResultStatus, ages ...time.Duration) []failedRun {
	out := make([]failedRun, len(ages))
	for i, age := range ages {
		out[i] = failedRun{status: status, age: age}
	}

	return out
}

// runRecentFailures checks ListRecentFailures (spec 2026-12-24-01): one row
// per check, the failed statuses only, the window, the check scope, the order
// and the maintenance rule.
//
//nolint:funlen // one fixture, then the assertions on it
func runRecentFailures(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("recent-failures-org", "Recent Failures Org")
	must.NoError(svc.CreateOrganization(ctx, org))
	other := models.NewOrganization("recent-fail-other", "Recent Failures Other")
	must.NoError(svc.CreateOrganization(ctx, other))

	group := models.NewCheckGroup(org.UID, "Production", "production")
	must.NoError(svc.CreateCheckGroup(ctx, group))

	prodLabel, err := svc.GetOrCreateLabel(ctx, org.UID, lblEnv, lblProd)
	must.NoError(err)
	templateLabel, err := svc.GetOrCreateLabel(ctx, org.UID, "solidping-template", "true")
	must.NoError(err)

	now := time.Now().UTC()
	since := now.Add(-24 * time.Hour)
	minutes := func(n int) time.Duration { return time.Duration(n) * time.Minute }

	// failMany has 7 failures: down, timeout and error count; the other
	// statuses, the rollup row and the run before the window do not.
	many := runsAt(models.ResultStatusDown, minutes(10), minutes(20), minutes(30))
	many = append(many, runsAt(models.ResultStatusTimeout, minutes(40), minutes(50))...)
	many = append(many, runsAt(models.ResultStatusError, minutes(60), minutes(70))...)
	many = append(many, runsAt(models.ResultStatusUp, minutes(1))...)
	many = append(many, runsAt(models.ResultStatusWarning, minutes(2))...)
	many = append(many, runsAt(models.ResultStatusDegraded, minutes(3))...)
	many = append(many, runsAt(models.ResultStatusAbandoned, minutes(4))...)
	many = append(many, runsAt(models.ResultStatusDown, 25*time.Hour)...)
	many = append(many, failedRun{status: models.ResultStatusDown, age: minutes(5), periodType: models.PeriodTypeHour})

	specs := []failureSpec{
		{
			slug: failMany, kind: statsTypeHTTP, status: models.CheckStatusUp, enabled: true, group: group, prod: true,
			runs: many,
		},
		{
			// The latest failure of all, but with an active incident: listed last.
			slug: failBroken, kind: statsTypeTCP, status: models.CheckStatusDown, enabled: true,
			runs: runsAt(models.ResultStatusDown, minutes(1)),
		},
		{
			slug: failPaused, kind: statsTypeHTTP, status: models.CheckStatusDown, enabled: false,
			runs: runsAt(models.ResultStatusDown, minutes(90)),
		},
		{
			slug: "maint-only", kind: statsTypeDNS, status: models.CheckStatusUp, enabled: true,
			runs: []failedRun{{status: models.ResultStatusDown, age: minutes(15), maintenance: true}},
		},
		{
			slug: "healthy", kind: statsTypeHTTP, status: models.CheckStatusUp, enabled: true,
			runs: runsAt(models.ResultStatusUp, minutes(1)),
		},
		{
			slug: "old", kind: statsTypeHTTP, status: models.CheckStatusUp, enabled: true,
			runs: runsAt(models.ResultStatusDown, 25*time.Hour),
		},
		{
			slug: "internal", kind: statsTypeHTTP, status: models.CheckStatusUp, enabled: true, internal: true,
			runs: runsAt(models.ResultStatusDown, minutes(1)),
		},
		{
			slug: "template", kind: statsTypeHTTP, status: models.CheckStatusUp, enabled: true, template: true,
			runs: runsAt(models.ResultStatusDown, minutes(1)),
		},
		{
			slug: "deleted", kind: statsTypeHTTP, status: models.CheckStatusDown, enabled: true, deleted: true,
			runs: runsAt(models.ResultStatusDown, minutes(1)),
		},
	}

	uidOf := map[string]string{}
	slugOf := map[string]string{}
	addCheck := func(orgUID string, spec *failureSpec) {
		check := models.NewCheck(orgUID, spec.slug, spec.kind)
		check.Status = spec.status
		check.Enabled = spec.enabled
		check.Internal = spec.internal

		if spec.group != nil {
			check.CheckGroupUID = &spec.group.UID
		}

		must.NoError(svc.CreateCheck(ctx, check))
		uidOf[spec.slug] = check.UID
		slugOf[check.UID] = spec.slug

		if spec.prod {
			must.NoError(svc.SetCheckLabels(ctx, check.UID, []string{prodLabel.UID}))
		}

		if spec.template {
			must.NoError(svc.SetCheckLabels(ctx, check.UID, []string{templateLabel.UID}))
		}

		for i := range spec.runs {
			run := &spec.runs[i]
			result := models.NewResult(orgUID, check.UID, run.status, 10)
			result.PeriodStart = now.Add(-run.age)
			result.Maintenance = run.maintenance

			if run.periodType != "" {
				result.PeriodType = run.periodType
			}

			must.NoError(svc.CreateResult(ctx, result))
		}

		if spec.deleted {
			must.NoError(svc.DeleteCheck(ctx, check.UID))
		}
	}

	for i := range specs {
		addCheck(org.UID, &specs[i])
	}

	addCheck(other.UID, &failureSpec{
		slug: "foreign", kind: statsTypeHTTP, status: models.CheckStatusDown, enabled: true,
		runs: runsAt(models.ResultStatusDown, minutes(1)),
	})

	incident := models.NewIncident(org.UID, uidOf[failBroken], now.Add(-time.Minute), "broken is down")
	must.NoError(svc.CreateIncident(ctx, incident))

	opts := func(limit int, excludeMaintenance bool) *models.RecentFailuresOptions {
		return &models.RecentFailuresOptions{
			Since: since, Limit: limit, PerCheck: 5, ExcludeMaintenance: excludeMaintenance,
		}
	}
	slugsOf := func(rows []models.CheckRecentFailures) []string {
		out := make([]string, len(rows))
		for i := range rows {
			out[i] = slugOf[rows[i].CheckUID]
		}

		return out
	}

	rows, total, err := svc.ListRecentFailures(ctx, org.UID, nil, opts(10, true))
	must.NoError(err)
	// Without an active incident first, by latest failure; then the others.
	must.Equal([]string{failMany, failPaused, failBroken}, slugsOf(rows))
	must.Equal(3, total)

	must.Equal(7, rows[0].FailureCount)
	must.Len(rows[0].Failures, 5)

	for i, age := range []int{10, 20, 30, 40, 50} {
		must.WithinDuration(now.Add(-minutes(age)), rows[0].Failures[i].PeriodStart, time.Second)
		must.Equal(uidOf[failMany], rows[0].Failures[i].CheckUID)
	}

	must.Equal(int(models.ResultStatusTimeout), *rows[0].Failures[3].Status)
	must.Equal(1, rows[1].FailureCount)

	// Maintenance counts when the organization does not exclude it.
	rows, total, err = svc.ListRecentFailures(ctx, org.UID, nil, opts(10, false))
	must.NoError(err)
	must.Equal([]string{failMany, "maint-only", failPaused, failBroken}, slugsOf(rows))
	must.Equal(4, total)

	// The total counts every check, not the page.
	rows, total, err = svc.ListRecentFailures(ctx, org.UID, nil, opts(1, true))
	must.NoError(err)
	must.Equal([]string{failMany}, slugsOf(rows))
	must.Equal(3, total)

	// Each filter returns only checks ListChecks returns for it.
	filters := []struct {
		name   string
		filter *models.ListChecksFilter
		want   []string
	}{
		{"by group", &models.ListChecksFilter{CheckGroupUID: &group.UID}, []string{failMany}},
		{"by label", &models.ListChecksFilter{Labels: map[string]string{lblEnv: lblProd}}, []string{failMany}},
		{"search", &models.ListChecksFilter{Query: "brok"}, []string{failBroken}},
		{"type", &models.ListChecksFilter{Types: []string{statsTypeTCP}}, []string{failBroken}},
		{
			"status", &models.ListChecksFilter{Statuses: []models.CheckStatus{models.CheckStatusDown}},
			[]string{failBroken},
		},
		{"disabled", &models.ListChecksFilter{StatusDisabled: true}, []string{failPaused}},
		{"excluded uid", &models.ListChecksFilter{ExcludeUIDs: []string{uidOf[failMany]}}, []string{failPaused, failBroken}},
		{
			"internal switch ignored", &models.ListChecksFilter{Internal: new("all")},
			[]string{failMany, failPaused, failBroken},
		},
		{"matches nothing", &models.ListChecksFilter{Query: failNothing}, []string{}},
	}

	for i := range filters {
		tcase := &filters[i]
		rows, total, err = svc.ListRecentFailures(ctx, org.UID, tcase.filter, opts(10, true))
		must.NoError(err, tcase.name)
		must.Equal(tcase.want, slugsOf(rows), tcase.name)
		must.Equal(len(tcase.want), total, tcase.name)

		listFilter := *tcase.filter
		listFilter.Internal = nil

		listed, _, listErr := svc.ListChecks(ctx, org.UID, &listFilter)
		must.NoError(listErr, tcase.name)

		listedUIDs := map[string]bool{}
		for _, check := range listed {
			listedUIDs[check.UID] = true
		}

		for i := range rows {
			must.True(listedUIDs[rows[i].CheckUID], tcase.name)
		}
	}
}
