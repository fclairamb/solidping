package discovery_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/discovery"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/regions"
)

type discoveryFixture struct {
	svc    *discovery.Service
	checks *checks.Service
	dbSvc  db.Service
	org    *models.Organization
}

func newDiscoveryFixture(t *testing.T) *discoveryFixture {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return newDiscoveryFixtureOn(t, dbSvc)
}

// newDiscoveryFixtureOn builds the fixture on an initialized database.
func newDiscoveryFixtureOn(t *testing.T, dbSvc db.Service) *discoveryFixture {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	org := models.NewOrganization("disc", "Discovery Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	checksSvc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), creds, nil)
	svc := discovery.NewService(dbSvc.DB(), dbSvc, checksSvc)

	return &discoveryFixture{svc: svc, checks: checksSvc, dbSvc: dbSvc, org: org}
}

// insertCheck inserts a discovered check with the given source/group under a
// freshly created job (to satisfy the scan rollup), returning its UID.
func (f *discoveryFixture) insertCheck(
	t *testing.T, jobUID, group, slug, checkType string, source models.DiscoverySource, cfg json.RawMessage,
) string {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dc := models.NewDiscoveredCheck(
		f.org.UID, jobUID, source, group, group, group+" · "+slug, slug, checkType, cfg, nil, "",
	)
	_, err := f.dbSvc.DB().NewInsert().Model(dc).Exec(ctx)
	r.NoError(err)

	return dc.UID
}

// newScanJob creates the job row of a past scan (its type was removed by spec
// 2026-12-19-05) and returns its UID, the scan UID of its discovered checks.
func (f *discoveryFixture) newScanJob(t *testing.T) string {
	t.Helper()

	r := require.New(t)
	job := models.NewJob(&f.org.UID, "network_discovery")
	r.NoError(f.dbSvc.CreateJob(t.Context(), job))

	return job.UID
}

func TestPromoteChecksMultiple(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	ctx := t.Context()

	jobUID := f.newScanJob(t)
	httpUID := f.insertCheck(t, jobUID, "192.168.1.6", "http-192-168-1-6", "http",
		models.DiscoverySourceLAN, json.RawMessage(`{"url":"http://192.168.1.6"}`))
	icmpUID := f.insertCheck(t, jobUID, "192.168.1.6", "icmp-192-168-1-6", "ping",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.6"}`))

	resp, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{
		UIDs: []string{httpUID, icmpUID},
	})
	r.NoError(err)
	r.Len(resp, 2)

	// Each created check is labeled auto-discovery and has a distinct slug.
	r.NotEqual(*resp[0].Slug, *resp[1].Slug)
	for _, cr := range resp {
		r.Equal("true", cr.Labels["auto-discovery"])
		r.Equal(jobUID, cr.Labels["discovery-job"])
	}

	// The "ping" suggestion must have been normalized to a valid "icmp" check.
	types := map[string]bool{}
	for _, cr := range resp {
		types[*cr.Type] = true
	}
	r.True(types["http"])
	r.True(types["icmp"], "ping must normalize to icmp")

	// Both rows are now promoted.
	for _, uid := range []string{httpUID, icmpUID} {
		row, gErr := f.svc.GetCheck(ctx, f.org.UID, uid)
		r.NoError(gErr)
		r.NotNil(row.PromotedToCheckUID)
	}
}

func TestPromoteChecksSingle(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	ctx := t.Context()

	jobUID := f.newScanJob(t)
	uid := f.insertCheck(t, jobUID, "192.168.1.5", "tcp-192-168-1-5-22", "tcp",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.5","port":22}`))

	resp, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{UIDs: []string{uid}})
	r.NoError(err)
	r.Len(resp, 1)
	r.Equal("tcp", *resp[0].Type)

	row, err := f.svc.GetCheck(ctx, f.org.UID, uid)
	r.NoError(err)
	r.NotNil(row.PromotedToCheckUID)
	r.Equal(resp[0].UID, *row.PromotedToCheckUID)
}

func TestPromoteChecksNameOverride(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	ctx := t.Context()

	jobUID := f.newScanJob(t)
	uid := f.insertCheck(t, jobUID, "192.168.1.8", "tcp-192-168-1-8-22", "tcp",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.8","port":22}`))

	period := "PT2M"
	resp, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{
		UIDs:      []string{uid},
		Overrides: discovery.PromoteOverrides{Name: "Custom Name", Period: &period},
	})
	r.NoError(err)
	r.Len(resp, 1)
	r.Equal("Custom Name", *resp[0].Name)
}

func TestPromoteChecksAlreadyPromoted(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	ctx := t.Context()

	jobUID := f.newScanJob(t)
	uid := f.insertCheck(t, jobUID, "192.168.1.7", "tcp-192-168-1-7-22", "tcp",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.7","port":22}`))

	_, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{UIDs: []string{uid}})
	r.NoError(err)

	_, err = f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{UIDs: []string{uid}})
	r.ErrorIs(err, discovery.ErrAlreadyPromoted)
}

func TestPromoteChecksNotFound(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)

	_, err := f.svc.PromoteChecks(t.Context(), f.org.UID, f.org.Slug, discovery.PromoteRequest{
		UIDs: []string{"00000000-0000-0000-0000-000000000000"},
	})
	r.ErrorIs(err, discovery.ErrCheckNotFound)
}

func TestListDiscoveredChecksFilters(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	jobUID := f.newScanJob(t)

	f.insertCheck(t, jobUID, "192.168.1.10", "a-tcp", "tcp",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.10","port":22}`))
	f.insertCheck(t, jobUID, "192.168.1.20", "b-icmp", "ping",
		models.DiscoverySourceFreebox, json.RawMessage(`{"host":"192.168.1.20"}`))

	all, err := f.svc.ListDiscoveredChecks(t.Context(), f.org.UID, &discovery.ListChecksOptions{})
	r.NoError(err)
	r.Len(all, 2)

	fbOnly, err := f.svc.ListDiscoveredChecks(t.Context(), f.org.UID, &discovery.ListChecksOptions{
		Sources: []models.DiscoverySource{models.DiscoverySourceFreebox},
	})
	r.NoError(err)
	r.Len(fbOnly, 1)
	r.Equal(models.DiscoverySourceFreebox, fbOnly[0].Source)
	r.Equal("192.168.1.20", fbOnly[0].GroupKey)

	grouped, err := f.svc.ListDiscoveredChecks(t.Context(), f.org.UID, &discovery.ListChecksOptions{
		Group: "192.168.1.10",
	})
	r.NoError(err)
	r.Len(grouped, 1)
	r.Equal("192.168.1.10", grouped[0].GroupKey)
}

func TestDismissCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	jobUID := f.newScanJob(t)

	uid := f.insertCheck(t, jobUID, "192.168.1.30", "x-tcp", "tcp",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.30","port":22}`))

	r.NoError(f.svc.SoftDeleteCheck(t.Context(), f.org.UID, uid))

	all, err := f.svc.ListDiscoveredChecks(t.Context(), f.org.UID, &discovery.ListChecksOptions{})
	r.NoError(err)
	r.Empty(all, "a dismissed check must not appear in the list")

	r.ErrorIs(f.svc.SoftDeleteCheck(t.Context(), f.org.UID, uid), discovery.ErrCheckNotFound)
}

func TestDismissGroup(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	jobUID := f.newScanJob(t)

	f.insertCheck(t, jobUID, "192.168.1.40", "g-http", "http",
		models.DiscoverySourceLAN, json.RawMessage(`{"url":"http://192.168.1.40"}`))
	f.insertCheck(t, jobUID, "192.168.1.40", "g-icmp", "ping",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.40"}`))
	// A different group must survive.
	f.insertCheck(t, jobUID, "192.168.1.41", "h-tcp", "tcp",
		models.DiscoverySourceLAN, json.RawMessage(`{"host":"192.168.1.41","port":22}`))

	n, err := f.svc.SoftDeleteGroup(t.Context(), f.org.UID, jobUID, "192.168.1.40", "")
	r.NoError(err)
	r.Equal(2, n)

	remaining, err := f.svc.ListDiscoveredChecks(t.Context(), f.org.UID, &discovery.ListChecksOptions{})
	r.NoError(err)
	r.Len(remaining, 1)
	r.Equal("192.168.1.41", remaining[0].GroupKey)
}

// insertRegionCheck inserts a discovered check found from the given region.
func (f *discoveryFixture) insertRegionCheck(t *testing.T, jobUID, group, slug, region string) string {
	t.Helper()

	dc := models.NewDiscoveredCheck(
		f.org.UID, jobUID, models.DiscoverySourceLAN, group, group, group+" · "+slug, slug, "tcp",
		json.RawMessage(`{"host":"`+group+`","port":22}`), nil, region,
	)
	_, err := f.dbSvc.DB().NewInsert().Model(dc).Exec(t.Context())
	require.NoError(t, err)

	return dc.UID
}

func (f *discoveryFixture) setRegions(t *testing.T, slugs ...string) {
	t.Helper()

	defs := make([]regions.RegionDefinition, 0, len(slugs))
	for _, s := range slugs {
		defs = append(defs, regions.RegionDefinition{Slug: s, Name: s})
	}

	require.NoError(t, regions.NewService(f.dbSvc).SetOrgCustomRegions(t.Context(), f.org.UID, defs))
}

func TestPromoteChecksRegion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	ctx := t.Context()
	jobUID := f.newScanJob(t)
	f.setRegions(t, "dc1")

	uid := f.insertRegionCheck(t, jobUID, "10.0.0.5", "tcp-10-0-0-5-22", "@dc1")

	resp, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{UIDs: []string{uid}})
	r.NoError(err)
	r.Len(resp, 1)
	r.Equal([]string{"@dc1"}, resp[0].Regions)
	r.Equal(models.PlacementPinned, resp[0].Placement)
}

func TestPromoteChecksRegionUnavailable(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	ctx := t.Context()
	jobUID := f.newScanJob(t)
	f.setRegions(t, "dc2")

	serverUID := f.insertRegionCheck(t, jobUID, "10.0.0.6", "tcp-10-0-0-6-22", "")
	goneUID := f.insertRegionCheck(t, jobUID, "10.0.0.5", "tcp-10-0-0-5-22", "@dc1")

	_, err := f.svc.PromoteChecks(ctx, f.org.UID, f.org.Slug, discovery.PromoteRequest{
		UIDs: []string{serverUID, goneUID},
	})
	r.ErrorIs(err, discovery.ErrRegionUnavailable)

	// Nothing was created: the server-side row stays unpromoted too.
	row, err := f.svc.GetCheck(ctx, f.org.UID, serverUID)
	r.NoError(err)
	r.Nil(row.PromotedToCheckUID)

	n, err := f.dbSvc.DB().NewSelect().TableExpr("checks").Where("organization_uid = ?", f.org.UID).Count(ctx)
	r.NoError(err)
	r.Zero(n)
}

func TestPromoteChecksNoRegionKeepsDefaultPlacement(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	uid := f.insertRegionCheck(t, f.newScanJob(t), "10.0.0.7", "tcp-10-0-0-7-22", "")

	resp, err := f.svc.PromoteChecks(t.Context(), f.org.UID, f.org.Slug, discovery.PromoteRequest{UIDs: []string{uid}})
	r.NoError(err)
	r.Len(resp, 1)
	r.NotContains(resp[0].Regions, "")
	r.NotContains(resp[0].Regions, "@dc1")
}

func TestDismissGroupScopedByRegion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newDiscoveryFixture(t)
	ctx := t.Context()
	jobUID := f.newScanJob(t)

	f.insertRegionCheck(t, jobUID, "10.0.0.5", "tcp-10-0-0-5-22", "")
	f.insertRegionCheck(t, jobUID, "10.0.0.5", "tcp-10-0-0-5-80", "@dc1")

	n, err := f.svc.SoftDeleteGroup(ctx, f.org.UID, "", "10.0.0.5", "@dc1")
	r.NoError(err)
	r.Equal(1, n)

	remaining, err := f.svc.ListDiscoveredChecks(ctx, f.org.UID, &discovery.ListChecksOptions{})
	r.NoError(err)
	r.Len(remaining, 1)
	r.Empty(remaining[0].Region, "the server-side row with the same IP is untouched")
}
