package listingtask

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checklanscan"
	lanconfig "github.com/fclairamb/solidping/server/internal/checkers/checklanscan/config"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// errFixture is the error of a fixture listing that refuses to run.
var errFixture = errors.New("refused")

// fixtureLAN is a lan-scan checker whose listing reports fixed hosts per
// chunk instead of probing: the facts a scan of the range gives.
type fixtureLAN struct {
	checklanscan.LANScanChecker

	hosts map[int][]discovery.DiscoveredHost
	err   error
}

func (f *fixtureLAN) Discover(
	_ context.Context, config checkerdef.Config, cursor string,
) (*checkerdef.Findings, error) {
	if f.err != nil {
		return nil, f.err
	}

	cfg, err := checkerdef.AssertConfig[*checklanscan.LANScanConfig](config)
	if err != nil {
		return nil, err
	}

	prefixes, err := cfg.Prefixes()
	if err != nil {
		return nil, err
	}

	index, err := lanconfig.ParseCursor(cursor)
	if err != nil {
		return nil, err
	}

	page := &checkerdef.Findings{}
	for i := range f.hosts[index] {
		page.Items = append(page.Items, checklanscan.HostFinding(&f.hosts[index][i]))
	}

	if index+1 < lanconfig.ChunkCount(prefixes) {
		page.Next = string(rune('0' + index + 1))
	}

	return page, nil
}

// fixtureHosts are three hosts of 192.168.1.0/24, two in the first chunk and
// one in the second.
func fixtureHosts() map[int][]discovery.DiscoveredHost {
	return map[int][]discovery.DiscoveredHost{
		0: {
			{IP: "192.168.1.10", Hostname: "nas.lan", ICMPReachable: true, OpenPorts: []int{22, 80, 443}},
			{IP: "192.168.1.20", OpenPorts: []int{5432, 8080}},
		},
		1: {{IP: "192.168.1.130", Hostname: "printer", ICMPReachable: true}},
	}
}

// scanRows returns the rows the LAN scan gave for the fixture hosts, captured
// from its code (SuggestChecks over each host) before it was removed: group,
// label, name, slug, type and config.
func scanRows() [][6]string {
	return [][6]string{
		{"192.168.1.10", "nas.lan", "nas.lan · ICMP", "icmp-nas-lan", "ping", `{"host":"192.168.1.10"}`},
		{
			"192.168.1.10", "nas.lan", "nas.lan · TCP/22", "tcp-nas-lan-22",
			"tcp", `{"host":"192.168.1.10","port":22}`,
		},
		{"192.168.1.10", "nas.lan", "nas.lan · HTTP", "http-nas-lan-80", "http", `{"url":"http://192.168.1.10"}`},
		{
			"192.168.1.10", "nas.lan", "nas.lan · HTTPS", "https-nas-lan-443",
			"http", `{"url":"https://192.168.1.10"}`,
		},
		{"192.168.1.130", "printer", "printer · ICMP", "icmp-printer", "ping", `{"host":"192.168.1.130"}`},
		{
			"192.168.1.20", "192.168.1.20", "192.168.1.20 · TCP/5432", "tcp-192-168-1-20-5432",
			"tcp", `{"host":"192.168.1.20","port":5432}`,
		},
		{
			"192.168.1.20", "192.168.1.20", "192.168.1.20 · TCP/8080", "tcp-192-168-1-20-8080",
			"tcp", `{"host":"192.168.1.20","port":8080}`,
		},
	}
}

func lanHarness(t *testing.T, slug string, fixture *fixtureLAN, quota QuotaFunc, live LiveAgents) *harness {
	t.Helper()

	h := newHarness(t, newSQLite(t), slug, live, nil)
	h.srv.deps.Quota = quota
	h.exec = NewExecutor(func(checkType checkerdef.CheckType) (checkerdef.Checker, bool) {
		if checkType == checkerdef.CheckTypeLANScan {
			return fixture, true
		}

		return registry.GetChecker(checkType)
	}, parseJobConfig)

	return h
}

// lanCheck creates a lan-scan check over 192.168.1.0/24 (two chunks).
func (h *harness) lanCheck(slug string, discoveryConfig map[string]any, regions ...string) *models.Check {
	h.t.Helper()

	check := models.NewCheck(h.org.UID, slug, string(checkerdef.CheckTypeLANScan))
	check.Config = models.JSONMap{"cidrs": []any{"192.168.1.0/24"}, "discovery": discoveryConfig}
	check.Regions = regions

	require.NoError(h.t, h.db.CreateCheck(h.t.Context(), check))
	require.NoError(h.t, SyncStates(h.t.Context(), h.db.DB(), check))

	return check
}

// The same range gives the same rows through a lan-scan listing as the scan
// gave, a host missed fewer than goneAfter (4) times is kept, and a promoted
// check of a host is autonomous.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestLANListingRows(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	fixture := &fixtureLAN{hosts: fixtureHosts()}
	h := lanHarness(t, "acme-lan", fixture, nil, nil)
	worker := cloudWorker("worker-lan")
	check := h.lanCheck("lan", map[string]any{})

	r.Equal(2, h.listUp(check, worker), "one slice per chunk")

	rows := h.rows(check, "")
	got := make([][6]string, 0, len(rows))

	for _, row := range rows {
		got = append(got, [6]string{
			row.GroupKey, row.GroupLabel, row.Name, row.Slug, row.Type, string(row.Config),
		})
		r.Equal(models.DiscoveryRelationAutonomous, *row.Relation)
		r.Equal(models.DiscoverySource(checkerdef.CheckTypeLANScan), row.Source)
	}

	r.ElementsMatch(scanRows(), got)
	r.True(*h.state(check, "").Complete)
	r.Equal(3, *h.state(check, "").ItemCount)

	_, err := h.db.DB().NewUpdate().Model((*models.DiscoveredCheck)(nil)).
		Set("promoted_to_check_uid = ?", check.UID).
		Where("source_check_uid = ?", check.UID).Where("group_key = ?", "192.168.1.130").Exec(ctx)
	r.NoError(err)

	// The printer leaves: three misses keep it, the fourth flags it gone.
	fixture.hosts = map[int][]discovery.DiscoveredHost{0: fixtureHosts()[0]}

	for range 3 {
		h.listUp(check, worker)
	}

	printer := h.row(check, "192.168.1.130")
	r.Equal(3, printer.MissedListings)
	r.Nil(printer.GoneAt)
	r.Nil(printer.DeletedAt)

	h.listUp(check, worker)
	r.NotNil(h.row(check, "192.168.1.130").GoneAt)
}

// The quota is drawn per chunk; a listing that exhausts it stops as partial
// and flags nothing gone.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestLANListingQuota(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	limit := 256
	fixture := &fixtureLAN{hosts: fixtureHosts()}
	quota := func(context.Context, string) (*int, error) { return &limit, nil }
	h := lanHarness(t, "acme-quota", fixture, quota, nil)
	worker := cloudWorker("worker-quota")
	check := h.lanCheck("lan", map[string]any{"goneAfter": float64(1)})

	h.listUp(check, worker)
	r.Len(h.rows(check, ""), len(scanRows()))

	used, err := h.db.GetMonthlyUsage(ctx, h.org.UID, UsageCounterKindLANAddresses,
		time.Now().UTC().Format(time.DateOnly))
	r.NoError(err)
	r.Equal(256, used, "two chunks of 128 addresses")

	// The quota is spent: the next listing lists nothing, ends partial, and
	// flags nothing gone even with goneAfter 1.
	h.listUp(check, worker)

	state := h.state(check, "")
	r.False(*state.Complete)
	r.Equal(models.ListingErrorQuotaExceeded, *state.Error)
	r.Len(h.rows(check, ""), len(scanRows()))

	for _, row := range h.rows(check, "") {
		r.Zero(row.MissedListings)
	}

	// One chunk left in the quota: the first chunk lists, the second stops.
	limit = 384
	h.listUp(check, worker)
	r.False(*h.state(check, "").Complete)
	r.Equal(models.ListingErrorQuotaExceeded, *h.state(check, "").Error)

	// Quota errors surface; no limit draws nothing.
	h.srv.deps.Quota = func(context.Context, string) (*int, error) { return nil, errFixture }
	task := &models.WorkerTask{OrganizationUID: h.org.UID}
	_, _, err = h.srv.prepareLAN(ctx, task, worker, h.job(check, ""), nil)
	r.ErrorIs(err, errFixture)

	h.srv.deps.Quota = func(context.Context, string) (*int, error) { return nil, nil } //nolint:nilnil // nil: no limit
	prepared, stop, err := h.srv.prepareLAN(ctx, task, worker, h.job(check, ""), nil)
	r.NoError(err)
	r.Nil(prepared)
	r.False(stop)

	r.Zero(chunkAddresses(models.JSONMap{}, nil))
	r.Zero(chunkAddresses(check.Config, json.RawMessage(`{`)))
	r.Equal(128, chunkAddresses(check.Config, json.RawMessage(`{"cursor":"1"}`)))

	drawn, err := drawAddresses(ctx, h.db.DB(), h.org.UID, 512, 256)
	r.NoError(err)
	r.False(drawn)
}

// capableAgents records the capabilities asked and answers live.
type capableAgents struct {
	live  bool
	asked *[]string
}

func (c capableAgents) HasLiveAgentWith(_ context.Context, _, _ string, capabilities ...string) (bool, error) {
	*c.asked = capabilities

	return c.live, nil
}

// A LAN listing goes only to an agent that scans networks; one that cannot
// run it says why.
//
//nolint:paralleltest // AfterResult reaches the last server registered
func TestLANListingAgents(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()
	asked := []string{}
	fixture := &fixtureLAN{hosts: fixtureHosts()}
	h := lanHarness(t, "acme-lan-agent", fixture, nil, capableAgents{live: true, asked: &asked})
	check := h.lanCheck("lan", map[string]any{}, "@dc1")

	out, err := h.srv.RunNow(ctx, check, "@dc1")
	r.NoError(err)
	r.True(out[0].Started)
	r.ElementsMatch([]string{Capability, models.CapabilityDiscovery}, asked)

	// The claiming agent does not report discovery while another one does:
	// the claim is deferred.
	plain := models.NewAgent(h.org.UID, "@dc1", "plain", "ed-plain", "x-plain", "fp-plain")
	_, err = h.db.DB().NewInsert().Model(plain).Exec(ctx)
	r.NoError(err)
	_, err = h.db.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: plain.UID, Slug: agents.WorkerSlug(plain.UID), Name: "agent:plain", Capabilities: []string{Capability},
	})
	r.NoError(err)

	identity := &workertasks.WorkerIdentity{
		UID: plain.UID, Region: "@dc1", OrgUID: h.org.UID, IsAgent: true, Kinds: []string{Kind},
	}

	claim, err := h.tasks.Claim(ctx, identity)
	r.NoError(err)
	r.Nil(claim, "deferred for an agent that scans")
	r.Equal(1, h.taskCount(check))

	// No other capable agent: the listing is canceled and the state says why.
	h.srv.deps.Agents = capableAgents{asked: &asked}
	h.makeDue(check)
	_, err = h.db.DB().NewUpdate().Model((*models.WorkerTask)(nil)).Set("not_before = ?", past()).
		Where("check_uid = ?", check.UID).Exec(ctx)
	r.NoError(err)

	claim, err = h.tasks.Claim(ctx, identity)
	r.NoError(err)
	r.Nil(claim)
	r.Equal(models.ListingErrorNoCapableWorker, *h.state(check, "@dc1").Error)

	// An agent reporting both runs it, and a refusal on its side is the
	// state's error.
	capable := models.NewAgent(h.org.UID, "@dc1", "capable", "ed-capable", "x-capable", "fp-capable")
	_, err = h.db.DB().NewInsert().Model(capable).Exec(ctx)
	r.NoError(err)
	_, err = h.db.RegisterOrUpdateWorker(ctx, &models.Worker{
		UID: capable.UID, Slug: agents.WorkerSlug(capable.UID), Name: "agent:capable",
		Capabilities: []string{Capability, models.CapabilityDiscovery},
	})
	r.NoError(err)

	h.srv.deps.Agents = capableAgents{live: true, asked: &asked}
	fixture.err = checkerdef.NewListingError(checkerdef.ListingCodeNotAllowed, errFixture)

	out, err = h.srv.RunNow(ctx, check, "@dc1")
	r.NoError(err)
	r.True(out[0].Started)

	capableIdentity := &workertasks.WorkerIdentity{
		UID: capable.UID, Region: "@dc1", OrgUID: h.org.UID, IsAgent: true, Kinds: []string{Kind},
	}

	claim, err = h.tasks.Claim(ctx, capableIdentity)
	r.NoError(err)
	r.NotNil(claim)
	r.Equal((10 * time.Minute).Milliseconds(), claim.SliceBudgetMs, "the slice budget of lan-scan")

	r.NoError(h.exec.Run(ctx, claim, &serviceReporter{svc: h.tasks, uid: claim.UID, worker: capable.UID}))
	h.drive(capableIdentity)
	r.Equal(models.ListingErrorNotAllowed, *h.state(check, "@dc1").Error)
	r.Empty(h.rows(check, "@dc1"), "nothing listed")
}

func TestListingCodesMatchTheModels(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal(models.ListingErrorDiscoveryDisabled, checkerdef.ListingCodeDiscoveryDisabled)
	r.Equal(models.ListingErrorNotAllowed, checkerdef.ListingCodeNotAllowed)
	r.Equal(models.ListingErrorEgressRefused, checkerdef.ListingCodeEgressRefused)
	r.Equal(models.ListingErrorFreeboxNotGranted, checkerdef.ListingCodeFreeboxNotGranted)
	r.Equal(SliceBudget, sliceBudgetOf("sleep"))
}
