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

	// A live organization is never purged.
	r.Error(dbService.PurgeOrganization(ctx, orgUID))

	_, err := deleteOrgAsOwner(ctx, t, svc, seeded, seeded.org.Slug)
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
