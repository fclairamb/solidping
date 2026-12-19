package statuspages

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Issue 1638: a public status page with a resource publicName must not leak
// the underlying check or group name in the public payload; the internal name
// stays admin-only.
func TestPublicStatusPageHidesInternalNameBehindPublicName(t *testing.T) {
	t.Parallel()

	internalCheck := "Canary Secret Check"
	publicCheck := "Public Canary"
	internalGroup := "Internal Web Group"
	publicGroup := "Public Web"

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	check := models.NewCheck(org.UID, "", "http")
	check.Name = &internalCheck
	check.Status = models.CheckStatusUp
	r.NoError(svc.db.CreateCheck(ctx, check))
	_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID,
		CreateResourceRequest{CheckUID: check.UID, PublicName: &publicCheck})
	r.NoError(err)

	group := models.NewCheckGroup(org.UID, internalGroup, "web")
	r.NoError(svc.db.CreateCheckGroup(ctx, group))
	_, err = svc.CreateResource(ctx, org.Slug, page.UID, section.UID,
		CreateResourceRequest{CheckGroupUID: group.UID, PublicName: &publicGroup})
	r.NoError(err)

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Len(view.Sections, 1)
	r.Len(view.Sections[0].Resources, 2)

	byCheckUID := map[string]StatusPageResourceResponse{}
	for _, res := range view.Sections[0].Resources {
		switch {
		case res.CheckUID != nil && *res.CheckUID == check.UID:
			byCheckUID["check"] = res
		case res.CheckGroupUID != nil && *res.CheckGroupUID == group.UID:
			byCheckUID["group"] = res
		}
	}

	checkRes := byCheckUID["check"]
	r.NotNil(checkRes.Check, "the public check resource carries its live block")
	r.NotNil(checkRes.Check.Name)
	r.Equal(publicCheck, *checkRes.Check.Name)

	groupRes := byCheckUID["group"]
	r.NotNil(groupRes.Check, "the public group resource carries its live block")
	r.NotNil(groupRes.Check.Name)
	r.Equal(publicGroup, *groupRes.Check.Name)

	raw := mustMarshalJSON(t, view)
	r.NotContains(raw, internalCheck, "the public payload must not contain the real check name")
	r.NotContains(raw, internalGroup, "the public payload must not contain the real group name")

	// Admin keeps the internal names for the editor, alongside the aliases.
	admin, err := svc.GetStatusPage(ctx, org.Slug, page.UID, GetStatusPageOptions{IncludeSections: true})
	r.NoError(err)
	r.Len(admin.Sections[0].Resources, 2)

	adminNames := map[string]string{}
	for _, res := range admin.Sections[0].Resources {
		r.NotNil(res.Check)
		r.NotNil(res.Check.Name)
		if res.CheckUID != nil && *res.CheckUID == check.UID {
			adminNames["check"] = *res.Check.Name
		}
		if res.CheckGroupUID != nil && *res.CheckGroupUID == group.UID {
			adminNames["group"] = *res.Check.Name
		}
	}

	r.Equal(internalCheck, adminNames["check"])
	r.Equal(internalGroup, adminNames["group"])
}

// Positive control: without a publicName the public payload keeps showing the
// check's own name, and a disabled check behind a publicName is still masked.
func TestPublicStatusPageNameWithoutAndDisabledCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx, svc, org := setupStatusPagesTest(t)
	page, section := seedPageWithSection(ctx, t, svc, org.Slug, "")

	plainName := "Public Plain Check"
	plain := models.NewCheck(org.UID, "", "http")
	plain.Name = &plainName
	r.NoError(svc.db.CreateCheck(ctx, plain))
	_, err := svc.CreateResource(ctx, org.Slug, page.UID, section.UID,
		CreateResourceRequest{CheckUID: plain.UID})
	r.NoError(err)

	hiddenInternal := "Disabled Secret Check"
	hiddenPublic := "Disabled Public"
	disabled := models.NewCheck(org.UID, "", "http")
	disabled.Name = &hiddenInternal
	disabled.Enabled = false
	r.NoError(svc.db.CreateCheck(ctx, disabled))
	_, err = svc.CreateResource(ctx, org.Slug, page.UID, section.UID,
		CreateResourceRequest{CheckUID: disabled.UID, PublicName: &hiddenPublic})
	r.NoError(err)

	view, err := svc.ViewStatusPage(ctx, org.Slug, page.Slug, AllViewOptions())
	r.NoError(err)
	r.Len(view.Sections[0].Resources, 2)

	for _, res := range view.Sections[0].Resources {
		r.NotNil(res.Check)

		switch {
		case res.CheckUID != nil && *res.CheckUID == plain.UID:
			r.Equal(plainName, *res.Check.Name)
		case res.CheckUID != nil && *res.CheckUID == disabled.UID:
			r.Equal(hiddenPublic, *res.Check.Name)
		}
	}

	r.NotContains(mustMarshalJSON(t, view), hiddenInternal,
		"a disabled check behind a publicName must not leak its real name either")
}
