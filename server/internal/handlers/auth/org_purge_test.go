package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestPurgeOrganization: a deleted organization holding a row in each table
// that does not cascade (status updates, subscribers, incidents, SLOs, email
// suppressions...) is purged for good, and a live organization is refused.
func TestPurgeOrganization(t *testing.T) {
	t.Parallel()
	testPurgeOrganization(t, setupAuthTestService)
}

func testPurgeOrganization(t *testing.T, setup gdprSetup) {
	t.Helper()

	r := require.New(t)
	svc, dbService, ctx := setup(t)
	seeded := seedDeletableOrg(ctx, t, dbService, "acme-purge")
	orgUID := seeded.org.UID

	page := models.NewStatusPage(orgUID, "Status", "status")
	r.NoError(dbService.CreateStatusPage(ctx, page))

	sub := models.NewStatusPageSubscriber(orgUID, page.UID, "alice@acme.com", models.SubscriberScopePage)
	r.NoError(dbService.CreateSubscriber(ctx, sub))

	update := models.NewStatusUpdate(orgUID, page.UID, seeded.owner.UID)
	update.Kind = models.StatusUpdateKindInvestigating
	update.Title = "Investigating"
	r.NoError(dbService.CreateStatusUpdate(ctx, update))

	incident := models.NewIncident(orgUID, seeded.check.UID, time.Now(), "API down")
	r.NoError(dbService.CreateIncident(ctx, incident))

	slo := models.NewSLO(orgUID, "API", "api", 99.9)
	slo.CheckUID = &seeded.check.UID
	r.NoError(dbService.CreateSLO(ctx, slo))
	r.NoError(dbService.CreateEmailSuppression(ctx,
		models.NewEmailSuppression(orgUID, "bob@acme.com", &seeded.check.UID, "link")))

	// The purge lists every file row of the org, soft-deleted ones included,
	// to reap their blobs first (spec 2026-12-16-35).
	liveFile := models.NewFile(orgUID, "a.png", "image/png", "file://"+orgUID+"/screenshots/a.png", 1, nil)
	r.NoError(dbService.CreateFile(ctx, liveFile))
	goneFile := models.NewFile(orgUID, "b.png", "image/png", "file://"+orgUID+"/screenshots/b.png", 1, nil)
	r.NoError(dbService.CreateFile(ctx, goneFile))
	r.NoError(dbService.DeleteFile(ctx, orgUID, goneFile.UID))

	listed, err := dbService.ListOrganizationFilesForPurge(ctx, orgUID, "", 10)
	r.NoError(err)
	r.Len(listed, 2, "soft-deleted file rows must be listed too")
	r.Less(listed[0].UID, listed[1].UID, "rows come in uid order")

	next, err := dbService.ListOrganizationFilesForPurge(ctx, orgUID, listed[0].UID, 10)
	r.NoError(err)
	r.Len(next, 1)
	r.Equal(listed[1].UID, next[0].UID)

	// A live organization is never purged.
	r.Error(dbService.PurgeOrganization(ctx, orgUID))

	_, err = deleteOrgAsOwner(ctx, t, svc, seeded, seeded.org.Slug)
	r.NoError(err)

	// Not yet past the grace period seen from "now"...
	pending, err := dbService.ListOrganizationsDeletedBefore(ctx, time.Now().Add(-time.Hour), 10)
	r.NoError(err)
	for _, org := range pending {
		r.NotEqual(orgUID, org.UID)
	}

	// ...but listed with a cutoff after the deletion.
	due, err := dbService.ListOrganizationsDeletedBefore(ctx, time.Now().Add(time.Minute), 10)
	r.NoError(err)

	found := false
	for _, org := range due {
		found = found || org.UID == orgUID
	}

	r.True(found)

	r.NoError(dbService.PurgeOrganization(ctx, orgUID))

	listed, err = dbService.ListOrganizationFilesForPurge(ctx, orgUID, "", 10)
	r.NoError(err)
	r.Empty(listed, "the purge drops the file rows with the org")

	due, err = dbService.ListOrganizationsDeletedBefore(ctx, time.Now().Add(time.Minute), 10)
	r.NoError(err)

	for _, org := range due {
		r.NotEqual(orgUID, org.UID)
	}

	subs, err := dbService.ListSubscribers(ctx, page.UID)
	r.NoError(err)
	r.Empty(subs)

	_, err = dbService.GetCheckJobByUID(ctx, seeded.job.UID)
	r.Error(err)
}
