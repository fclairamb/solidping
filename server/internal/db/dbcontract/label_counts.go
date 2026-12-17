package dbcontract

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

const (
	lblEnv  = "env"
	lblProd = "prod"
	lblTeam = "team"
)

func suggestionCounts(list []models.LabelSuggestion) map[string]int {
	out := make(map[string]int, len(list))
	for _, item := range list {
		out[item.Value] = item.Count
	}

	return out
}

// runLabelCountsScopedToSelection checks that label suggestion counts follow
// the checks-list filter, and are org-wide without one.
//
//nolint:funlen // one scenario, sequential assertions
func runLabelCountsScopedToSelection(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("label-counts-org", "Label Counts Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	label := func(key, value string) string {
		l, err := svc.GetOrCreateLabel(ctx, org.UID, key, value)
		must.NoError(err)

		return l.UID
	}

	prod, staging := label(lblEnv, lblProd), label("env", "staging")
	web, db := label("team", "web"), label("team", "db")

	add := func(slug string, status models.CheckStatus, labels ...string) *models.Check {
		check := models.NewCheck(org.UID, slug, "http")
		check.Status = status
		must.NoError(svc.CreateCheck(ctx, check))
		must.NoError(svc.SetCheckLabels(ctx, check.UID, labels))

		return check
	}

	add("chk-a", models.CheckStatusDown, prod, web)
	add("chk-b", models.CheckStatusUp, prod, web)
	add("chk-c", models.CheckStatusUp, prod, db)
	add("chk-d", models.CheckStatusDown, staging, db)
	gone := add("chk-e", models.CheckStatusUp, prod, db)
	must.NoError(svc.DeleteCheck(ctx, gone.UID))

	keys := func(filter *models.ListChecksFilter) map[string]int {
		list, err := svc.ListDistinctLabelKeys(ctx, org.UID, "", 50, filter)
		must.NoError(err)

		return suggestionCounts(list)
	}
	values := func(key string, filter *models.ListChecksFilter) map[string]int {
		list, err := svc.ListDistinctLabelValues(ctx, org.UID, key, "", 50, filter)
		must.NoError(err)

		return suggestionCounts(list)
	}

	// No filter: org-wide counts (live checks a-d).
	must.Equal(map[string]int{lblEnv: 4, lblTeam: 4}, keys(nil))
	must.Equal(map[string]int{lblProd: 3, "staging": 1}, values(lblEnv, nil))

	// Labels filter: only prod checks, entries with no match disappear.
	prodOnly := &models.ListChecksFilter{Labels: map[string]string{lblEnv: lblProd}}
	must.Equal(map[string]int{lblEnv: 3, lblTeam: 3}, keys(prodOnly))
	must.Equal(map[string]int{"web": 2, "db": 1}, values("team", prodOnly))

	// Status filter.
	down := &models.ListChecksFilter{Statuses: []models.CheckStatus{models.CheckStatusDown}}
	must.Equal(map[string]int{lblEnv: 2, lblTeam: 2}, keys(down))
	must.Equal(map[string]int{lblProd: 1, "staging": 1}, values(lblEnv, down))

	// Combined: down + prod leaves one check.
	downProd := &models.ListChecksFilter{
		Labels:   map[string]string{lblEnv: lblProd},
		Statuses: []models.CheckStatus{models.CheckStatusDown},
	}
	must.Equal(map[string]int{"web": 1}, values("team", downProd))

	// Type and search filters.
	must.Empty(keys(&models.ListChecksFilter{Types: []string{"tcp"}}))
	must.Equal(map[string]int{lblEnv: 1, lblTeam: 1}, keys(&models.ListChecksFilter{Query: "chk-a"}))
}

// runStatusFilterDisabled checks that the live status tokens only match
// enabled checks, and that StatusDisabled matches paused checks whatever their
// stored status.
func runStatusFilterDisabled(t *testing.T, fix *fixture) {
	t.Helper()

	must := require.New(t)
	ctx := t.Context()
	svc := fix.svc

	add := func(slug string, enabled bool) *models.Check {
		check := models.NewCheck(fix.org.UID, slug, "http")
		check.Status = models.CheckStatusDown
		check.Enabled = enabled
		must.NoError(svc.CreateCheck(ctx, check))

		return check
	}

	live := add("sf-live", true)
	paused := add("sf-paused", false)

	has := func(filter *models.ListChecksFilter, uid string) bool {
		filter.Internal = ptr("all")
		items, _, err := svc.ListChecks(ctx, fix.org.UID, filter)
		must.NoError(err)

		for _, item := range items {
			if item.UID == uid {
				return true
			}
		}

		return false
	}

	down := []models.CheckStatus{models.CheckStatusDown}

	must.True(has(&models.ListChecksFilter{Statuses: down}, live.UID))
	must.False(has(&models.ListChecksFilter{Statuses: down}, paused.UID))

	must.False(has(&models.ListChecksFilter{StatusDisabled: true}, live.UID))
	must.True(has(&models.ListChecksFilter{StatusDisabled: true}, paused.UID))

	both := &models.ListChecksFilter{Statuses: down, StatusDisabled: true}
	must.True(has(both, live.UID))
	must.True(has(&models.ListChecksFilter{Statuses: down, StatusDisabled: true}, paused.UID))

	must.True(has(&models.ListChecksFilter{}, live.UID))
	must.True(has(&models.ListChecksFilter{}, paused.UID))
}
