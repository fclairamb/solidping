package statuspages

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestBulkCreateResources_OrderSkipAndValidation(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	uids := make([]string, 0, 3)

	for _, slug := range []string{"alpha", "beta", "gamma"} {
		check := models.NewCheck(org.UID, slug, "http")
		r.NoError(svc.db.CreateCheck(ctx, check))

		uids = append(uids, check.UID)
	}

	// One check is already on the page.
	_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID, CreateResourceRequest{CheckUID: uids[1]})
	r.NoError(err)

	res, err := svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID,
		BulkCreateResourcesRequest{CheckUIDs: []string{uids[2], uids[1], uids[0], uids[2]}})
	r.NoError(err)
	r.Len(res.Created, 2)
	r.Equal(uids[2], *res.Created[0].CheckUID)
	r.Equal(uids[0], *res.Created[1].CheckUID)
	r.Equal([]string{uids[1]}, res.Skipped)
	r.Less(res.Created[0].Position, res.Created[1].Position)

	listed, err := svc.db.ListStatusPageResources(ctx, section.UID)
	r.NoError(err)
	r.Len(listed, 3)

	// Another org's check is refused and nothing is added.
	other := models.NewOrganization("acme-other", "Acme Other")
	r.NoError(svc.db.CreateOrganization(ctx, other))

	foreign := models.NewCheck(other.UID, "foreign", "http")
	r.NoError(svc.db.CreateCheck(ctx, foreign))

	fresh := models.NewCheck(org.UID, "delta", "http")
	r.NoError(svc.db.CreateCheck(ctx, fresh))

	_, err = svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID,
		BulkCreateResourcesRequest{CheckUIDs: []string{fresh.UID, foreign.UID}})
	r.ErrorIs(err, ErrCheckNotFound)

	listed, err = svc.db.ListStatusPageResources(ctx, section.UID)
	r.NoError(err)
	r.Len(listed, 3)

	// Empty list.
	_, err = svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID, BulkCreateResourcesRequest{})
	r.ErrorIs(err, ErrBulkResourcesInvalid)
}

func TestBulkCreateResources_Cap(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	tooMany := make([]string, MaxBulkResources+1)
	for i := range tooMany {
		tooMany[i] = "check-" + strconv.Itoa(i)
	}

	_, err := svc.BulkCreateResources(ctx, org.Slug, page.UID, section.UID,
		BulkCreateResourcesRequest{CheckUIDs: tooMany})
	r.ErrorIs(err, ErrBulkResourcesTooMany)
}
