package regions_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/regions"
)

func newManageEnv(t *testing.T) (*regions.Service, *models.Organization) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	r.NoError(dbSvc.SetSystemParameter(ctx, regions.ParamRegions, []regions.RegionDefinition{
		{Slug: "paris", Emoji: "🇫🇷", Name: "Paris"},
		{Slug: "kansas-city", Emoji: "🇺🇸", Name: "Kansas City"},
	}, false))

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := regions.NewService(dbSvc)
	r.NoError(svc.SetOrgCustomRegions(ctx, org.UID, []regions.RegionDefinition{{Slug: "office", Name: "Office"}}))

	return svc, org
}

func TestSetOrgDefaultRegions(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, org := newManageEnv(t)

	inherited, err := svc.InheritedDefaultRegions(ctx)
	r.NoError(err)
	r.Equal([]string{"paris", "kansas-city"}, inherited)

	// A cloud region and the org's own private location, deduplicated.
	stored, err := svc.SetOrgDefaultRegions(ctx, org.UID, []string{"paris", "@office", "paris"})
	r.NoError(err)
	r.Equal([]string{"paris", "@office"}, stored)

	resolved, err := svc.ResolveRegionsForCheck(ctx, nil, org.UID)
	r.NoError(err)
	r.Equal([]string{"paris", "@office"}, resolved)

	// Unknown regions are refused and leave the stored list alone.
	for _, bad := range []string{"tokyo", "@elsewhere", "@other-org/office"} {
		_, err = svc.SetOrgDefaultRegions(ctx, org.UID, []string{bad})
		r.Errorf(err, "region %q must be refused", bad)
	}

	own, err := svc.GetOrgDefaultRegions(ctx, org.UID)
	r.NoError(err)
	r.Equal([]string{"paris", "@office"}, own)

	// An empty list puts the org back on the inherited default.
	stored, err = svc.SetOrgDefaultRegions(ctx, org.UID, nil)
	r.NoError(err)
	r.Nil(stored)

	resolved, err = svc.ResolveRegionsForCheck(ctx, nil, org.UID)
	r.NoError(err)
	r.Equal([]string{"paris", "kansas-city"}, resolved)
}

func TestNormalizeGlobalRegions(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	defs, err := regions.NormalizeGlobalRegions([]regions.RegionDefinition{
		{Slug: " paris ", Emoji: "🇫🇷", Name: " Paris ", Capabilities: map[string]string{"ipv6": "yes"}},
		{Slug: "us-1"},
	})
	r.NoError(err)
	r.Equal([]regions.RegionDefinition{
		{Slug: "paris", Emoji: "🇫🇷", Name: "Paris"},
		{Slug: "us-1", Name: "us-1"},
	}, defs)

	_, err = regions.NormalizeGlobalRegions(nil)
	r.ErrorIs(err, regions.ErrNoRegions)

	_, err = regions.NormalizeGlobalRegions([]regions.RegionDefinition{{Slug: "a"}, {Slug: "a"}})
	r.ErrorIs(err, regions.ErrDuplicateRegionSlug)

	for _, bad := range []string{"", "@office", "Paris", "eu/1", "-eu", "a b"} {
		_, err = regions.NormalizeGlobalRegions([]regions.RegionDefinition{{Slug: bad}})
		r.ErrorIsf(err, regions.ErrInvalidCloudRegionSlug, "slug %q must be refused", bad)
	}
}

func TestSetGlobalRegions(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, _ := newManageEnv(t)

	defs := []regions.RegionDefinition{{Slug: "paris", Name: "Paris"}, {Slug: "tokyo", Name: "Tokyo"}}

	r.ErrorIs(svc.SetGlobalRegions(ctx, defs, []string{"kansas-city"}), regions.ErrUnknownRegion)

	r.NoError(svc.SetGlobalRegions(ctx, defs, []string{"tokyo"}))

	got, err := svc.GetGlobalRegions(ctx)
	r.NoError(err)
	r.Equal(defs, got)

	defaults, err := svc.SystemDefaultRegions(ctx)
	r.NoError(err)
	r.Equal([]string{"tokyo"}, defaults)

	// No default: every region again.
	r.NoError(svc.SetGlobalRegions(ctx, defs, nil))

	inherited, err := svc.InheritedDefaultRegions(ctx)
	r.NoError(err)
	r.Equal([]string{"paris", "tokyo"}, inherited)
}
