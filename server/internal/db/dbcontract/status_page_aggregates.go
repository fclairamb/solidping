package dbcontract

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runStatusPageAggregates pins the aggregate resource queries (spec
// 2026-12-06-02) on every dialect: the exactly-one-target constraint, the
// members table writes, the members and status count reads, the page lookup
// the reconciler starts from, and the member cleanup when a resource stops
// being an aggregate.
//
//nolint:funlen // linear contract scenario
func runStatusPageAggregates(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	upCheck := models.NewCheck(fix.org.UID, "agg-up", "http")
	upCheck.Status = models.CheckStatusUp
	down := models.NewCheck(fix.org.UID, "agg-down", "http")
	down.Status = models.CheckStatusDown
	disabled := models.NewCheck(fix.org.UID, "agg-disabled", "http")
	disabled.Enabled = false

	for _, check := range []*models.Check{upCheck, down, disabled} {
		must.NoError(svc.CreateCheck(ctx, check))
	}

	page := models.NewStatusPage(fix.org.UID, "Aggregates", "aggregates")
	must.NoError(svc.CreateStatusPage(ctx, page))

	section := models.NewStatusPageSection(page.UID, "Core", "core", 0)
	must.NoError(svc.CreateStatusPageSection(ctx, section))

	// A page with only check resources is not revisited by the reconciler.
	pageUIDs, err := svc.ListSelectorSectionPageUIDs(ctx, fix.org.UID)
	must.NoError(err)
	must.NotContains(pageUIDs, page.UID)

	name := "Core API"
	aggA := models.NewStatusPageAggregateResource(section.UID,
		&models.ResourceSelector{Labels: map[string]string{"tier": "core"}}, 1)
	aggA.PublicName = &name
	aggB := models.NewStatusPageAggregateResource(section.UID,
		&models.ResourceSelector{CheckUIDs: []string{upCheck.UID}}, 2)
	aggB.PublicName = &name
	must.NoError(svc.CreateStatusPageResource(ctx, aggA))
	must.NoError(svc.CreateStatusPageResource(ctx, aggB))

	stored, err := svc.GetStatusPageResource(ctx, section.UID, aggA.UID)
	must.NoError(err)
	must.True(stored.IsAggregate())
	must.Equal(map[string]string{"tier": "core"}, stored.Selector.Labels)

	// A row with no target, or with two, is refused by the database.
	none := models.NewStatusPageAggregateResource(section.UID, nil, 3)
	must.Error(svc.CreateStatusPageResource(ctx, none))

	two := models.NewStatusPageAggregateResource(
		section.UID, &models.ResourceSelector{CheckUIDs: []string{upCheck.UID}}, 4)
	two.CheckUID = &upCheck.UID
	must.Error(svc.CreateStatusPageResource(ctx, two))

	pageUIDs, err = svc.ListSelectorSectionPageUIDs(ctx, fix.org.UID)
	must.NoError(err)
	must.Contains(pageUIDs, page.UID)

	// Members: the same check feeds both aggregates.
	must.NoError(svc.UpdateStatusPageResourceMembers(ctx, aggA.UID, []string{upCheck.UID, down.UID, disabled.UID}, nil))
	must.NoError(svc.UpdateStatusPageResourceMembers(ctx, aggB.UID, []string{upCheck.UID}, nil))
	// Adding an existing member is a no-op.
	must.NoError(svc.UpdateStatusPageResourceMembers(ctx, aggB.UID, []string{upCheck.UID}, nil))

	all, err := svc.ListStatusPageResourceMembers(ctx, []string{aggA.UID, aggB.UID}, false)
	must.NoError(err)
	must.ElementsMatch([]string{upCheck.UID, down.UID, disabled.UID}, all[aggA.UID])
	must.Equal([]string{upCheck.UID}, all[aggB.UID])

	enabled, err := svc.ListStatusPageResourceMembers(ctx, []string{aggA.UID}, true)
	must.NoError(err)
	must.ElementsMatch([]string{upCheck.UID, down.UID}, enabled[aggA.UID])

	empty, err := svc.ListStatusPageResourceMembers(ctx, nil, true)
	must.NoError(err)
	must.Empty(empty)

	counts, err := svc.GetStatusPageResourceMemberStatusCounts(ctx, fix.org.UID, []string{aggA.UID, aggB.UID})
	must.NoError(err)
	must.Equal(map[models.CheckStatus]int{models.CheckStatusUp: 1, models.CheckStatusDown: 1}, counts[aggA.UID])
	must.Equal(map[models.CheckStatus]int{models.CheckStatusUp: 1}, counts[aggB.UID])

	noCounts, err := svc.GetStatusPageResourceMemberStatusCounts(ctx, fix.org.UID, nil)
	must.NoError(err)
	must.Empty(noCounts)

	// A deleted check leaves the counts.
	must.NoError(svc.DeleteCheck(ctx, down.UID))

	counts, err = svc.GetStatusPageResourceMemberStatusCounts(ctx, fix.org.UID, []string{aggA.UID})
	must.NoError(err)
	must.Equal(map[models.CheckStatus]int{models.CheckStatusUp: 1}, counts[aggA.UID])

	must.NoError(svc.UpdateStatusPageResourceMembers(ctx, aggA.UID, nil, []string{down.UID, disabled.UID}))

	all, err = svc.ListStatusPageResourceMembers(ctx, []string{aggA.UID}, false)
	must.NoError(err)
	must.Equal([]string{upCheck.UID}, all[aggA.UID])

	// Replacing the rule keeps the members; leaving the aggregate kind drops them.
	must.NoError(svc.UpdateStatusPageResource(ctx, section.UID, aggA.UID, &models.StatusPageResourceUpdate{
		SetTarget: true, Selector: &models.ResourceSelector{CheckUIDs: []string{upCheck.UID}},
	}))

	all, err = svc.ListStatusPageResourceMembers(ctx, []string{aggA.UID}, false)
	must.NoError(err)
	must.Len(all[aggA.UID], 1)

	must.NoError(svc.UpdateStatusPageResource(ctx, section.UID, aggA.UID, &models.StatusPageResourceUpdate{
		SetTarget: true, CheckUID: &upCheck.UID,
	}))

	stored, err = svc.GetStatusPageResource(ctx, section.UID, aggA.UID)
	must.NoError(err)
	must.False(stored.IsAggregate())
	must.Equal(upCheck.UID, *stored.CheckUID)

	all, err = svc.ListStatusPageResourceMembers(ctx, []string{aggA.UID}, false)
	must.NoError(err)
	must.Empty(all[aggA.UID])

	// Deleting the resource cascades to its members.
	must.NoError(svc.DeleteStatusPageResource(ctx, section.UID, aggB.UID))

	all, err = svc.ListStatusPageResourceMembers(ctx, []string{aggB.UID}, false)
	must.NoError(err)
	must.Empty(all)

	pageUIDs, err = svc.ListSelectorSectionPageUIDs(ctx, fix.org.UID)
	must.NoError(err)
	must.NotContains(pageUIDs, page.UID)
}
