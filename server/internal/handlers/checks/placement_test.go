package checks_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// Automatic region placement on the write paths (spec 2026-09-25-06 A1/A3).

type placementWorld struct {
	svc *checks.Service
	db  *sqlite.Service
	org *models.Organization
}

// newPlacementWorld declares four cloud regions and the system default
// ["gravelines"], with a live worker in each region named in liveRegions.
// tokyo's worker reports no headless Chrome. maxPerMinute (0 = unlimited)
// caps the org's checks-per-minute.
func newPlacementWorld(t *testing.T, maxPerMinute int, liveRegions ...string) *placementWorld {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	r.NoError(dbSvc.SetSystemParameter(ctx, regions.ParamRegions, []regions.RegionDefinition{
		{Slug: "tokyo"}, {Slug: "gravelines"}, {Slug: "lauterbourg"}, {Slug: "paris"},
	}, false))
	r.NoError(dbSvc.SetSystemParameter(ctx, regions.ParamDefaultRegions, []string{"gravelines"}, false))

	for _, region := range liveRegions {
		worker := models.NewWorker("w-"+region, "w-"+region)
		slug := region
		worker.Region = &slug
		registered, regErr := dbSvc.RegisterOrUpdateWorker(ctx, worker)
		r.NoError(regErr)

		capabilities := []string{models.CapabilityIPv4, models.CapabilityIPv6, models.CapabilityBrowser}
		if region == "tokyo" {
			capabilities = []string{models.CapabilityIPv4, models.CapabilityIPv6}
		}

		r.NoError(dbSvc.UpdateWorkerHeartbeat(ctx, registered.UID, capabilities, ""))
	}

	org := models.NewOrganization("placement-org", "Placement Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	if maxPerMinute > 0 {
		r.NoError(entSvc.Set(ctx, org.UID, entcore.Entitlements{
			Limits: entcore.Limits{MaxChecksPerMinute: entcore.Int(maxPerMinute)},
			Source: models.EntitlementSourceAdmin,
		}, "user:test", ""))
	}

	return &placementWorld{
		svc: checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc),
		db:  dbSvc,
		org: org,
	}
}

func (w *placementWorld) create(t *testing.T, req checks.CreateCheckRequest) checks.CheckResponse {
	t.Helper()

	if req.Type == "" {
		req.Type = "http"
	}

	if req.Config == nil {
		req.Config = map[string]any{"url": "https://acme.com"}
	}

	resp, err := w.svc.CreateCheck(t.Context(), w.org.Slug, req)
	require.NoError(t, err)

	return resp
}

func (w *placementWorld) jobRegions(t *testing.T, uid string) []string {
	t.Helper()

	jobs, err := w.db.ListCheckJobsByCheckUID(t.Context(), uid)
	require.NoError(t, err)

	out := make([]string, 0, len(jobs))
	for _, job := range jobs {
		if job.Region != nil {
			out = append(out, *job.Region)
		}
	}

	return out
}

func TestNewCheckIsPlacedAutomaticallyOnTwoHealthyRegions(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newPlacementWorld(t, 0, "tokyo", "gravelines", "paris")

	resp := w.create(t, checks.CreateCheckRequest{})
	r.Equal(models.PlacementAuto, resp.Placement)
	r.NotNil(resp.RegionCount)
	r.Equal(2, *resp.RegionCount)
	r.Nil(resp.RegionPool)
	// System default first, then the declared order — lauterbourg has no live
	// worker, so the next healthy one (paris) is taken instead.
	r.Equal([]string{"gravelines", "tokyo"}, resp.Regions)
	r.ElementsMatch([]string{"gravelines", "tokyo"}, w.jobRegions(t, resp.UID))

	// A browser check skips tokyo, which has no headless Chrome.
	browser := w.create(t, checks.CreateCheckRequest{
		Type: "browser", Config: map[string]any{"url": "https://acme.com"},
	})
	r.Equal([]string{"gravelines", "paris"}, browser.Regions)

	// Deterministic: the same inputs give the same placement.
	again := w.create(t, checks.CreateCheckRequest{})
	r.Equal(resp.Regions, again.Regions)
}

func TestExplicitRegionsStayPinned(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newPlacementWorld(t, 0, "gravelines", "paris")

	resp := w.create(t, checks.CreateCheckRequest{Regions: []string{"lauterbourg"}})
	r.Equal(models.PlacementPinned, resp.Placement)
	r.Equal([]string{"lauterbourg"}, resp.Regions, "an explicit list is pinned, healthy or not")
	r.Nil(resp.RegionCount)

	pinnedDefault := w.create(t, checks.CreateCheckRequest{Placement: strPtr(models.PlacementPinned)})
	r.Equal(models.PlacementPinned, pinnedDefault.Placement)
	r.Equal([]string{"gravelines"}, pinnedDefault.Regions, "pinned without regions resolves the defaults as before")
}

func TestPoolAndCountAreHonored(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newPlacementWorld(t, 0, "tokyo", "gravelines", "lauterbourg", "paris")

	three := 3
	resp := w.create(t, checks.CreateCheckRequest{
		RegionCount: &three, RegionPool: []string{"paris", "lauterbourg"},
	})
	r.Equal(models.PlacementAuto, resp.Placement, "regionCount / regionPool imply auto")
	r.Equal([]string{"lauterbourg", "paris"}, resp.Regions)
	r.Equal(2, *resp.RegionCount, "N is capped by the pool")
	r.Equal([]string{"paris", "lauterbourg"}, resp.RegionPool)
	r.NotEmpty(resp.Warnings)
	r.Equal(checks.CodePlacementRegionCountReduced, resp.Warnings[len(resp.Warnings)-1].Code)
}

func TestPlacementRequestContradictionsAreRejected(t *testing.T) {
	t.Parallel()

	w := newPlacementWorld(t, 0, "gravelines")
	two := 2
	zero := 0

	cases := []struct {
		name string
		req  checks.CreateCheckRequest
	}{
		{"unknown placement", checks.CreateCheckRequest{Placement: strPtr("sometimes")}},
		{"auto with regions", checks.CreateCheckRequest{
			Placement: strPtr(models.PlacementAuto), Regions: []string{"paris"},
		}},
		{"regions with a count", checks.CreateCheckRequest{Regions: []string{"paris"}, RegionCount: &two}},
		{"pinned with a count", checks.CreateCheckRequest{Placement: strPtr(models.PlacementPinned), RegionCount: &two}},
		{"count below 1", checks.CreateCheckRequest{RegionCount: &zero}},
		{"private pool", checks.CreateCheckRequest{RegionPool: []string{"@office"}}},
		{"unknown pool", checks.CreateCheckRequest{RegionPool: []string{"mars"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := tc.req
			req.Type = "http"
			req.Config = map[string]any{"url": "https://acme.com"}

			_, err := w.svc.CreateCheck(t.Context(), w.org.Slug, req)
			require.Error(t, err)
		})
	}
}

// TestRegionCountIsCappedByTheChecksPerMinuteLimit: N is reduced to what the
// org's maxChecksPerMinute allows, and the response says so.
func TestRegionCountIsCappedByTheChecksPerMinuteLimit(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	// A 1-minute check costs 1 run/minute per region: a limit of 1 fits one.
	w := newPlacementWorld(t, 1, "gravelines", "paris")

	resp := w.create(t, checks.CreateCheckRequest{})
	r.Equal(models.PlacementAuto, resp.Placement)
	r.Equal([]string{"gravelines"}, resp.Regions)
	r.Equal(1, *resp.RegionCount)

	var reduced *string

	for i := range resp.Warnings {
		if resp.Warnings[i].Code == checks.CodePlacementRegionCountReduced {
			reduced = &resp.Warnings[i].Message
		}
	}

	r.NotNil(reduced, "the response says the count was reduced")
	r.Contains(*reduced, "limit of 1 checks/minute")

	// Positive control: the same org with room for two gets two.
	roomy := newPlacementWorld(t, 10, "gravelines", "paris")
	r.Len(roomy.create(t, checks.CreateCheckRequest{}).Regions, 2)
}

func TestOrgDefaultComesFirstInTheCandidateOrder(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newPlacementWorld(t, 0, "gravelines", "paris")
	r.NoError(w.db.SetOrgParameter(t.Context(), w.org.UID, regions.ParamDefaultRegions, []string{"paris"}, false))

	resp := w.create(t, checks.CreateCheckRequest{})
	r.Equal(models.PlacementAuto, resp.Placement)
	r.Equal([]string{"paris", "gravelines"}, resp.Regions, "org default, then system default")
}

// TestPrivateOrgDefaultKeepsThePinnedResolution: an org that made its own
// private location the default keeps getting pinned checks there — auto never
// places into a private region.
func TestPrivateOrgDefaultKeepsThePinnedResolution(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newPlacementWorld(t, 0, "gravelines", "paris")
	r.NoError(w.db.SetOrgParameter(t.Context(), w.org.UID, regions.ParamDefaultRegions, []string{"@office"}, false))

	resp := w.create(t, checks.CreateCheckRequest{})
	r.Equal(models.PlacementPinned, resp.Placement)
	r.Equal([]string{"@office"}, resp.Regions)
}

func TestUpdateSwitchesPlacement(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	w := newPlacementWorld(t, 0, "gravelines", "lauterbourg", "paris")

	pinned := w.create(t, checks.CreateCheckRequest{Regions: []string{"paris"}})

	// placement: auto keeps the current region and the current count.
	auto, err := w.svc.UpdateCheck(ctx, w.org.Slug, pinned.UID, &checks.UpdateCheckRequest{
		Placement: strPtr(models.PlacementAuto),
	})
	r.NoError(err)
	r.Equal(models.PlacementAuto, auto.Placement)
	r.Equal([]string{"paris"}, auto.Regions, "switching keeps a still-good placement")
	r.Equal(1, *auto.RegionCount)

	// regionCount grows it.
	two := 2
	grown, err := w.svc.UpdateCheck(ctx, w.org.Slug, pinned.UID, &checks.UpdateCheckRequest{RegionCount: &two})
	r.NoError(err)
	r.Equal([]string{"paris", "gravelines"}, grown.Regions)
	r.ElementsMatch([]string{"paris", "gravelines"}, w.jobRegions(t, pinned.UID))

	// An explicit region list pins it again.
	repinned, err := w.svc.UpdateCheck(ctx, w.org.Slug, pinned.UID, &checks.UpdateCheckRequest{
		Regions: &[]string{"lauterbourg"},
	})
	r.NoError(err)
	r.Equal(models.PlacementPinned, repinned.Placement)
	r.Equal([]string{"lauterbourg"}, repinned.Regions)
	r.Nil(repinned.RegionCount)
	r.Equal([]string{"lauterbourg"}, w.jobRegions(t, pinned.UID))

	// placement: pinned alone freezes the current placement.
	backToAuto, err := w.svc.UpdateCheck(ctx, w.org.Slug, pinned.UID, &checks.UpdateCheckRequest{
		Regions: &[]string{},
	})
	r.NoError(err)
	r.Equal(models.PlacementAuto, backToAuto.Placement, "regions: [] is back to the default placement")
	r.Equal(2, *backToAuto.RegionCount)

	frozen, err := w.svc.UpdateCheck(ctx, w.org.Slug, pinned.UID, &checks.UpdateCheckRequest{
		Placement: strPtr(models.PlacementPinned),
	})
	r.NoError(err)
	r.Equal(models.PlacementPinned, frozen.Placement)
	r.Equal(backToAuto.Regions, frozen.Regions)

	// A plain rename touches nothing about the placement.
	renamed, err := w.svc.UpdateCheck(ctx, w.org.Slug, pinned.UID, &checks.UpdateCheckRequest{Name: strPtr("Renamed")})
	r.NoError(err)
	r.Equal(frozen.Regions, renamed.Regions)
	r.Equal(models.PlacementPinned, renamed.Placement)
}

// TestUpdateToAutoRejectsPrivateRegion: a PATCH placement: auto on a check
// whose regions include a private (@) region is refused — auto never places
// into, or out of, an @ region (mirrors the bulk switch's private_region
// skip). The check must be left untouched, not silently switched to auto on
// whatever cloud regions remain.
func TestUpdateToAutoRejectsPrivateRegion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	w := newPlacementWorld(t, 0, "gravelines", "paris")

	private := w.create(t, checks.CreateCheckRequest{Regions: []string{"@office", "paris"}})

	_, err := w.svc.UpdateCheck(ctx, w.org.Slug, private.UID, &checks.UpdateCheckRequest{
		Placement: strPtr(models.PlacementAuto),
	})
	r.Error(err)

	unchanged, getErr := w.svc.GetCheck(ctx, w.org.Slug, private.UID, checks.GetCheckOptions{})
	r.NoError(getErr)
	r.Equal(models.PlacementPinned, unchanged.Placement)
	r.Equal([]string{"@office", "paris"}, unchanged.Regions, "the private region is not silently dropped")

	// The same rejection applies when the reset ("regions: []") path would
	// otherwise resolve to the default (auto) placement.
	_, err = w.svc.UpdateCheck(ctx, w.org.Slug, private.UID, &checks.UpdateCheckRequest{
		Regions: &[]string{},
	})
	r.Error(err)

	stillUnchanged, getErr := w.svc.GetCheck(ctx, w.org.Slug, private.UID, checks.GetCheckOptions{})
	r.NoError(getErr)
	r.Equal(models.PlacementPinned, stillUnchanged.Placement)
	r.Equal([]string{"@office", "paris"}, stillUnchanged.Regions)
}

// TestPassiveChecksAreNeverAutoPlaced: a heartbeat has no region to place.
func TestPassiveChecksAreNeverAutoPlaced(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newPlacementWorld(t, 0, "gravelines", "paris")

	resp := w.create(t, checks.CreateCheckRequest{Type: "heartbeat", Config: map[string]any{}})
	r.Equal(models.PlacementPinned, resp.Placement)
	r.Empty(resp.Regions)
	r.Nil(resp.RegionCount)
}

// TestSwitchToAutoPlacementBulk: the checks list's bulk action converts every
// eligible pinned check the way the migration does (same regions, count =
// region count, empty pool), skips what cannot be auto, and dry-runs.
func TestSwitchToAutoPlacementBulk(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	w := newPlacementWorld(t, 0, "gravelines", "paris")

	pinned := w.create(t, checks.CreateCheckRequest{Regions: []string{"paris", "lauterbourg"}})
	private := w.create(t, checks.CreateCheckRequest{Regions: []string{"@office"}})
	auto := w.create(t, checks.CreateCheckRequest{})
	heartbeat := w.create(t, checks.CreateCheckRequest{Type: "heartbeat", Config: map[string]any{}})

	dry, err := w.svc.SwitchToAutoPlacement(ctx, w.org.Slug, &checks.AutoPlacementRequest{DryRun: true})
	r.NoError(err)
	r.True(dry.DryRun)
	r.Len(dry.Data, 1, "only the cloud-pinned check is eligible")
	r.Equal(pinned.UID, dry.Data[0].UID)
	r.Empty(dry.Skipped, "skips are only reported for named checks")

	stillPinned, err := w.svc.GetCheck(ctx, w.org.Slug, pinned.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal(models.PlacementPinned, stillPinned.Placement, "a dry run writes nothing")

	named, err := w.svc.SwitchToAutoPlacement(ctx, w.org.Slug, &checks.AutoPlacementRequest{
		CheckUIDs: []string{pinned.UID, private.UID, auto.UID, heartbeat.UID, "00000000-0000-0000-0000-000000000000"},
	})
	r.NoError(err)
	r.Len(named.Data, 1)

	reasons := map[string]string{}
	for _, skip := range named.Skipped {
		reasons[skip.UID] = skip.Reason
	}

	r.Equal(checks.AutoPlacementSkipPrivate, reasons[private.UID])
	r.Equal(checks.AutoPlacementSkipAlready, reasons[auto.UID])
	r.Equal(checks.AutoPlacementSkipPassive, reasons[heartbeat.UID])
	r.Equal(checks.AutoPlacementSkipNotFound, reasons["00000000-0000-0000-0000-000000000000"])

	switched, err := w.svc.GetCheck(ctx, w.org.Slug, pinned.UID, checks.GetCheckOptions{})
	r.NoError(err)
	r.Equal(models.PlacementAuto, switched.Placement)
	r.Equal([]string{"paris", "lauterbourg"}, switched.Regions, "regions untouched")
	r.Equal(2, *switched.RegionCount, "same cost")
	r.Nil(switched.RegionPool)
	r.ElementsMatch([]string{"paris", "lauterbourg"}, w.jobRegions(t, pinned.UID), "jobs untouched")
}

// TestCapabilityRefusalIsAutomaticPlacementOnly: an instance whose every
// region reports "no" for a capability is exactly what a bare CI runner or a
// single-region self-hosted box looks like, and it must fail in three
// different ways depending on what the write actually asked for.
func TestCapabilityRefusalIsAutomaticPlacementOnly(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	// Every declared region has a live worker, so no region reads as
	// "unknown" — each one gives a real verdict.
	w := newPlacementWorld(t, 0, "tokyo", "gravelines", "lauterbourg", "paris")

	workers, listErr := w.db.ListLiveWorkers(ctx, time.Now().Add(-regions.WorkerLivenessWindow))
	r.NoError(listErr)
	r.Len(workers, 4)

	for _, worker := range workers {
		r.NoError(w.db.UpdateWorkerHeartbeat(ctx, worker.UID, []string{models.CapabilityIPv4}, ""))
	}

	browserConfig := map[string]any{"url": "https://acme.com"}

	// 1. Automatic placement of a browser check: refused, nothing eligible.
	_, err := w.svc.CreateCheck(ctx, w.org.Slug, checks.CreateCheckRequest{
		Type: "browser", Config: browserConfig,
	})
	r.ErrorContains(err, "no cloud region can run this check")

	// 2. The very same check with a pinned region: created. A pinned region
	// is the operator's explicit list and is never capability-filtered —
	// the capability is a hint for choosing, not a write gate.
	pinned := w.create(t, checks.CreateCheckRequest{
		Type: "browser", Config: browserConfig,
		Placement: strPtr(models.PlacementPinned), Regions: []string{"tokyo"},
	})
	r.Equal(models.PlacementPinned, pinned.Placement)
	r.Equal([]string{"tokyo"}, pinned.Regions)

	// 3. A pin the check cannot accept at all is answered by config
	// validation, not by placement: dns has no address-family seam, so
	// asking placement for IPv6 first would report the regions error
	// instead of the field error the caller can fix.
	_, err = w.svc.CreateCheck(ctx, w.org.Slug, checks.CreateCheckRequest{
		Type: "dns", Config: map[string]any{"host": "example.com", checkerdef.IPVersionConfigKey: "ipv6"},
	})
	r.ErrorContains(err, "cannot be pinned")

	// 4. Where the family requirement does apply, the refusal still stands.
	_, err = w.svc.CreateCheck(ctx, w.org.Slug, checks.CreateCheckRequest{
		Type:   "http",
		Config: map[string]any{"url": "https://acme.com", checkerdef.IPVersionConfigKey: "ipv6"},
	})
	r.ErrorContains(err, "no cloud region can run this check")
}

// TestICMPPlacementRefusalNamesTheMissingCapability: when every region lacks
// the `icmp` capability (Docker without NET_RAW nor ping_group_range), the
// refusal says so and points at the fix instead of the generic "no cloud
// region can run this check" (issue #1467).
func TestICMPPlacementRefusalNamesTheMissingCapability(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	w := newPlacementWorld(t, 0, "tokyo", "gravelines", "lauterbourg", "paris")

	workers, listErr := w.db.ListLiveWorkers(ctx, time.Now().Add(-regions.WorkerLivenessWindow))
	r.NoError(listErr)
	r.Len(workers, 4)

	for _, worker := range workers {
		r.NoError(w.db.UpdateWorkerHeartbeat(ctx, worker.UID, []string{models.CapabilityIPv4}, ""))
	}

	_, err := w.svc.CreateCheck(ctx, w.org.Slug, checks.CreateCheckRequest{
		Type: "icmp", Config: map[string]any{"host": "1.1.1.1"},
	})
	r.ErrorContains(err, "`icmp` capability")
	r.ErrorContains(err, "ping_group_range")
	r.ErrorContains(err, "NET_RAW alone does not help")
	r.ErrorContains(err, "https://solidping.io/docs/features/check-types#icmp")

	// A refusal for another capability keeps the generic message.
	_, err = w.svc.CreateCheck(ctx, w.org.Slug, checks.CreateCheckRequest{
		Type: "browser", Config: map[string]any{"url": "https://acme.com"},
	})
	r.ErrorContains(err, "no cloud region can run this check")
}

// TestPlacementValidationFindingsCarryRules: the validate path reports each
// placement rejection with a machine-readable rule the dashboard localizes
// (`checks:validation.placement.<rule>`). errRegionCountOutOfRange keeps the
// server sentence instead of a rule on purpose.
func TestPlacementValidationFindingsCarryRules(t *testing.T) {
	t.Parallel()

	type wantField struct {
		Name string
		Code string
		Rule string
	}

	ninetyNine := 99
	two := 2
	cases := []struct {
		name      string
		live      []string
		checkType string
		req       checks.ValidateCheckRequest
		want      wantField
	}{
		{
			name: "invalidPlacement",
			live: []string{"gravelines"},
			req:  checks.ValidateCheckRequest{Placement: strPtr("bogus")},
			want: wantField{Name: "placement", Rule: "invalidPlacement"},
		},
		{
			name: "regionCountOutOfRange carries no rule on purpose",
			live: []string{"gravelines"},
			req:  checks.ValidateCheckRequest{RegionCount: &ninetyNine},
			want: wantField{Name: "regionCount", Rule: ""},
		},
		{
			name: "regionPoolPrivate",
			live: []string{"gravelines"},
			req:  checks.ValidateCheckRequest{RegionPool: []string{"@office"}},
			want: wantField{Name: "regionPool", Rule: "regionPoolPrivate"},
		},
		{
			name: "regionsWithAutoPlacement",
			live: []string{"gravelines"},
			req:  checks.ValidateCheckRequest{Placement: strPtr(models.PlacementAuto), Regions: []string{"gravelines"}},
			want: wantField{Name: "regions", Rule: "regionsWithAutoPlacement"},
		},
		{
			name: "autoFieldsOnPinned",
			live: []string{"gravelines"},
			req:  checks.ValidateCheckRequest{Placement: strPtr(models.PlacementPinned), RegionCount: &two},
			want: wantField{Name: "placement", Rule: "autoFieldsOnPinned"},
		},
		{
			name: "regionPoolUnknown",
			live: []string{"gravelines"},
			req:  checks.ValidateCheckRequest{RegionPool: []string{"atlantis"}},
			want: wantField{Name: "regionPool", Rule: "regionPoolUnknown"},
		},
		{
			name:      "noEligibleRegion",
			live:      []string{"tokyo"},
			checkType: "browser",
			req:       checks.ValidateCheckRequest{RegionPool: []string{"tokyo"}},
			want:      wantField{Name: "regions", Rule: "noEligibleRegion"},
		},
		{
			name:      "regionNoICMP",
			live:      []string{"tokyo", "gravelines", "lauterbourg", "paris"},
			checkType: "icmp",
			req:       checks.ValidateCheckRequest{Config: map[string]any{"host": "1.1.1.1"}},
			want:      wantField{Name: "regions", Rule: "regionNoICMP"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			w := newPlacementWorld(t, 0, testCase.live...)

			req := testCase.req
			req.Type = testCase.checkType
			if req.Type == "" {
				req.Type = "http"
			}
			if req.Config == nil {
				req.Config = map[string]any{"url": "https://acme.com"}
			}

			out, err := w.svc.ValidateCheck(t.Context(), w.org.Slug, &req)
			r.NoError(err)
			r.False(out.Valid, "valid=true: fields=%+v warnings=%+v", out.Fields, out.Warnings)

			matched := false
			for _, field := range out.Fields {
				if field.Code == checks.CodeInvalidPlacement {
					matched = true
					r.Equal(testCase.want.Name, field.Name)
					r.Equal(testCase.want.Rule, field.Rule)
					r.NotEmpty(field.Message)
				}
			}
			r.True(matched, "no INVALID_PLACEMENT finding in fields: %+v", out.Fields)
		})
	}
}

// TestWritePathPlacementErrorCarriesRule: a create the placement refuses is
// answered with a 400 VALIDATION_ERROR body whose fields[0] carries the
// machine-readable rule while keeping the English message verbatim.
func TestWritePathPlacementErrorCarriesRule(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The handler rig declares no regions by itself; declare tokyo (whose
	// worker reports no headless Chrome) and try to auto-place a browser
	// check from it: no eligible region. A create the placement refuses
	// exercises writeCheckFieldValidationError end to end.
	router, dbSvc := newFullChecksRouterWithDB(t)
	ctx := t.Context()
	r.NoError(dbSvc.SetSystemParameter(ctx, regions.ParamRegions, []regions.RegionDefinition{
		{Slug: "tokyo"},
	}, false))
	worker := models.NewWorker("w-tokyo", "w-tokyo")
	tokyo := "tokyo"
	worker.Region = &tokyo
	registered, regErr := dbSvc.RegisterOrUpdateWorker(ctx, worker)
	r.NoError(regErr)
	r.NoError(dbSvc.UpdateWorkerHeartbeat(ctx, registered.UID, []string{models.CapabilityIPv4, models.CapabilityIPv6}, ""))

	rec := checksCall(t, router, http.MethodPost, "/orgs/acme/checks",
		`{"name":"Site","slug":"site","type":"browser","config":{"url":"https://acme.com"},"regionPool":["tokyo"]}`)
	r.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())

	var body struct {
		Code   string `json:"code"`
		Fields []struct {
			Name    string `json:"name"`
			Message string `json:"message"`
			Code    string `json:"code"`
			Rule    string `json:"rule"`
		} `json:"fields"`
	}
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &body))
	r.Equal("VALIDATION_ERROR", body.Code)
	r.Len(body.Fields, 1)
	r.Equal("regions", body.Fields[0].Name)
	r.Equal("INVALID_PLACEMENT", body.Fields[0].Code)
	r.Equal("noEligibleRegion", body.Fields[0].Rule)
	r.Contains(body.Fields[0].Message, "no cloud region can run this check")
}
