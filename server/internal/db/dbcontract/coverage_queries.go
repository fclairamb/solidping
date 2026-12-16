package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runCoverageQueries covers the two org-wide reads of the monitoring coverage
// report (spec 2026-12-16-30): the enabled history of the period and the
// check-channel links.
//
//nolint:funlen // linear contract scenario
func runCoverageQueries(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("coverage-org", "Coverage Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "coverage-check", "http")
	must.NoError(svc.CreateCheck(ctx, check))

	disabled, enabled := false, true
	must.NoError(svc.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Enabled: &disabled}))
	must.NoError(svc.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Enabled: &enabled}))

	versions, err := svc.ListCheckVersions(ctx, check.UID, 0)
	must.NoError(err)
	must.Len(versions, 3, "creation, disable and enable each record a version")

	now := time.Now().UTC()
	ages := map[int]time.Duration{1: 10 * 24 * time.Hour, 2: 5 * 24 * time.Hour, 3: 24 * time.Hour}

	for number, age := range ages {
		_, err = svc.DB().NewUpdate().Table("check_versions").
			Set("created_at = ?", now.Add(-age)).
			Where("check_uid = ? AND version = ?", check.UID, number).
			Exec(ctx)
		must.NoError(err)
	}

	from := now.Add(-3 * 24 * time.Hour)

	got, err := svc.ListCheckVersionsForPeriod(ctx, org.UID, from, now.Add(time.Hour))
	must.NoError(err)
	must.Len(got, 2, "the last version before the period, then the one inside")
	must.Equal(2, got[0].Version)
	must.Equal(3, got[1].Version)

	// A period after every version: only the last one, as the state at from.
	got, err = svc.ListCheckVersionsForPeriod(ctx, org.UID, now, now.Add(time.Hour))
	must.NoError(err)
	must.Len(got, 1)
	must.Equal(3, got[0].Version)

	// Another org sees nothing of it.
	got, err = svc.ListCheckVersionsForPeriod(ctx, fix.org.UID, from, now.Add(time.Hour))
	must.NoError(err)

	for _, version := range got {
		must.NotEqual(check.UID, version.CheckUID)
	}

	live := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "live")
	gone := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "gone")
	must.NoError(svc.CreateChannel(ctx, live))
	must.NoError(svc.CreateChannel(ctx, gone))
	must.NoError(svc.SetCheckConnections(ctx, check.UID, []string{live.UID, gone.UID}))
	must.NoError(svc.DeleteChannel(ctx, gone.UID))

	links, err := svc.ListCheckChannelLinks(ctx, org.UID)
	must.NoError(err)
	must.Len(links, 1)
	must.Equal(check.UID, links[0].CheckUID)
	must.Equal(live.UID, links[0].ConnectionUID)
}
