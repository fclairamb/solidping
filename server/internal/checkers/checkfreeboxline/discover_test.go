package checkfreeboxline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkfreeboxline"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/integrations/freebox"
)

// lanHost is one host of the LAN browser.
func lanHost(id, name, ip string, reachable bool) map[string]any {
	return map[string]any{
		"id": id, "primary_name": name, "host_type": "workstation", "active": true, "reachable": reachable,
		"l3connectivities": []any{map[string]any{"addr": ip, "af": "ipv4", "active": true, "last_activity": 1}},
	}
}

func discoverConfig() *checkfreeboxline.FreeboxLineConfig {
	return &checkfreeboxline.FreeboxLineConfig{ConnectionUID: "conn-1", LinkType: "xdsl"}
}

// The suggestions of a listing equal those of the Freebox scan for the same
// hosts: hosts that answer nothing keep the box's reachability (a ping when
// reachable, nothing otherwise). Promoted checks are autonomous.
func TestDiscoverMatchesTheScan(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	fb := &fakeFreebox{
		t: t, appToken: "token-1", challenge: "ch-1", session: "sess-1",
		lanResp: []any{
			lanHost("ether-1", "Living room TV", "192.0.2.10", true),
			lanHost("ether-2", "printer", "192.0.2.11", false),
			lanHost("ether-3", "zz-dup", "192.0.2.10", true),
		},
	}
	ctx := ctxWithResolver(resolverFor(startFakeFreebox(t, fb), fb.appToken))
	checker := &checkfreeboxline.FreeboxLineChecker{}

	page, err := checker.Discover(ctx, discoverConfig(), "")
	r.NoError(err)
	r.Empty(page.Next)
	r.Len(page.Items, 2, "one finding per address")
	r.NoError(checkerdef.ValidateFindings(page.Items))
	r.Equal("Living room TV", page.Items[0].Label)

	raw, err := json.Marshal(page.Items)
	r.NoError(err)

	var items []checkerdef.Finding
	r.NoError(json.Unmarshal(raw, &items))

	source := models.NewCheck("org", "box", string(checkerdef.CheckTypeFreeboxLine))

	listed := make([]discovery.SuggestedCheck, 0, len(items))
	for _, item := range items {
		listed = append(listed, discovery.SuggestFreeboxFinding(source, "", item)...)
	}

	// What the scan did with hosts it could not reach (buildFreeboxRows).
	scan := discovery.SuggestChecks("192.0.2.10", "Living room TV", true, nil)
	scan = append(scan, discovery.SuggestChecks("192.0.2.11", "printer", false, nil)...)

	r.Len(listed, len(scan))

	for i := range scan {
		r.Equal(scan[i].Name, listed[i].Name)
		r.Equal(scan[i].Slug, listed[i].Slug)
		r.Equal(string(scan[i].Config), string(listed[i].Config))
		r.Equal(scan[i].GroupLabel, listed[i].GroupLabel)
		r.Equal(models.DiscoveryRelationAutonomous, listed[i].Relation)
	}

	// Past the last host: nothing.
	page, err = checker.Discover(ctx, discoverConfig(), "5")
	r.NoError(err)
	r.Empty(page.Items)
}

// Hosts are listed a page at a time.
func TestDiscoverPages(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	hosts := make([]any, 0, 40)
	for i := range 40 {
		hosts = append(hosts, lanHost(fmt.Sprintf("e-%d", i), "", fmt.Sprintf("198.51.100.%d", i+1), false))
	}

	fb := &fakeFreebox{t: t, appToken: "token-1", challenge: "ch-1", session: "sess-1", lanResp: hosts}
	ctx := ctxWithResolver(resolverFor(startFakeFreebox(t, fb), fb.appToken))

	page, err := (&checkfreeboxline.FreeboxLineChecker{}).Discover(ctx, discoverConfig(), "")
	r.NoError(err)
	r.Len(page.Items, 32)
	r.Equal("32", page.Next)
	r.Equal("198.51.100.1", page.Items[0].Label, "a host without a name is labeled by its address")
}

// Without the pairing grant, the listing fails with FREEBOX_NOT_GRANTED.
func TestDiscoverNotGranted(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	checker := &checkfreeboxline.FreeboxLineChecker{}

	ctx := ctxWithResolver(func(context.Context, string) (*checkfreeboxline.ResolvedConnection, error) {
		return nil, fmt.Errorf("connection has no app_token: %w", freebox.ErrFreeboxNotGranted)
	})

	_, err := checker.Discover(ctx, discoverConfig(), "")
	r.Equal(checkerdef.ListingCodeFreeboxNotGranted, checkerdef.ListingErrorCode(err))

	_, err = checker.Discover(ctx, discoverConfig(), "nope")
	r.ErrorIs(err, checkerdef.ErrInvalidDiscovery)

	_, err = checker.Discover(context.Background(), discoverConfig(), "")
	r.ErrorIs(err, checkfreeboxline.ErrResolverNotConfigured)

	_, err = checker.Discover(ctx, nil, "")
	r.Error(err)

	// A box that refuses the session is a listing failure, not a grant.
	fb := &fakeFreebox{t: t, appToken: "token-1", challenge: "ch-1", session: "sess-1", lanResp: []any{}}
	ctx = ctxWithResolver(resolverFor(startFakeFreebox(t, fb), "wrong-token"))

	_, err = checker.Discover(ctx, discoverConfig(), "")
	r.Error(err)
	r.Empty(checkerdef.ListingErrorCode(err))
}
