package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runAuditRetention covers the two deletes of the per-organization audit
// sweep (spec 2026-12-16-32): one organization keeps 730 days, the other the
// server window. The other contract groups only hold recent events, so the
// cutoffs here never reach them.
//
//nolint:funlen // linear contract scenario
func runAuditRetention(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	server := models.NewOrganization("retention-server", "Retention Server")
	must.NoError(svc.CreateOrganization(ctx, server))

	kept := models.NewOrganization("retention-kept", "Retention Kept")
	must.NoError(svc.CreateOrganization(ctx, kept))

	now := time.Now().UTC()
	seed := func(orgUID string, days int) string {
		event := models.NewEvent(orgUID, models.EventTypeCheckCreated, models.ActorTypeSystem)
		event.CreatedAt = now.AddDate(0, 0, -days)
		must.NoError(svc.CreateEvent(ctx, event))

		return event.UID
	}

	serverMid, serverOld := seed(server.UID, 400), seed(server.UID, 800)
	keptMid, keptOld := seed(kept.UID, 400), seed(kept.UID, 800)

	// Step 1: the organization that keeps 730 days.
	deleted, err := svc.DeleteOrgEventsBefore(ctx, kept.UID, now.AddDate(0, 0, -730), 100)
	must.NoError(err)
	must.Equal(int64(1), deleted)

	n, err := svc.DeleteOrgEventsBefore(ctx, kept.UID, now, 0)
	must.NoError(err)
	must.Zero(n, "a zero limit deletes nothing")

	// Step 2: everybody else at the server window.
	deleted, err = svc.DeleteEventsBeforeExcludingOrgs(ctx, now.AddDate(0, 0, -365), []string{kept.UID}, 100)
	must.NoError(err)
	must.Equal(int64(2), deleted)

	n, err = svc.DeleteEventsBeforeExcludingOrgs(ctx, now, []string{kept.UID}, 0)
	must.NoError(err)
	must.Zero(n)

	remaining := func(orgUID string) map[string]bool {
		rows, listErr := svc.ListEvents(ctx, &models.ListEventsFilter{OrganizationUID: orgUID, Limit: 100})
		must.NoError(listErr)

		out := map[string]bool{}
		for _, row := range rows {
			out[row.UID] = true
		}

		return out
	}

	serverLeft := remaining(server.UID)
	must.False(serverLeft[serverMid], "400 days is past the server window")
	must.False(serverLeft[serverOld])

	keptLeft := remaining(kept.UID)
	must.True(keptLeft[keptMid], "the organization keeps 730 days")
	must.False(keptLeft[keptOld])

	// No exclusion is the plain server sweep.
	deleted, err = svc.DeleteEventsBeforeExcludingOrgs(ctx, now.AddDate(0, 0, -365), nil, 100)
	must.NoError(err)
	must.Equal(int64(1), deleted)
	must.Empty(remaining(kept.UID))
}
