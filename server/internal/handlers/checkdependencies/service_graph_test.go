package checkdependencies

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// graphFixtureDB builds a fresh in-memory SQLite service (the dialect `make
// test` exercises; the Postgres sibling self-skips under -short).
func graphFixtureDB(t *testing.T) db.Service {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

// seedGraphOrg creates an org with an A → B hard edge and an isolated check C.
// Its parent check carries a fixed statusChangedAt timestamp (returned
// alongside via `a`).
func seedGraphOrg(t *testing.T, dbSvc db.Service) (*models.Organization, *models.Check, *models.Check, *models.Check) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization("graph-org", "Graph Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	a := models.NewCheck(org.UID, "parent-svc", "tcp")
	b := models.NewCheck(org.UID, "child-svc", "http")
	// The confirmation-margin lint would otherwise fire against the shipped
	// defaults; these tests are about the graph payload, not the lint.
	b.ConfirmationPeriodSeconds = 3600
	c := models.NewCheck(org.UID, "lonely-svc", "dns")

	// Status / statusChangedAt are pipeline-owned (UpdateCheck never writes
	// them), so seed them straight onto the rows before insert. `b` is
	// disabled and grouped so the additive-payload test has explicit values.
	statusChangedAt := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	a.Status = models.CheckStatusDown
	a.StatusChangedAt = &statusChangedAt
	b.Status = models.CheckStatusUp
	b.Enabled = false
	group := models.NewCheckGroup(org.UID, "Backend", "backend")
	r.NoError(dbSvc.CreateCheckGroup(ctx, group))
	b.CheckGroupUID = &group.UID
	for _, check := range []*models.Check{a, b, c} {
		r.NoError(dbSvc.CreateCheck(ctx, check))
	}

	r.NoError(dbSvc.CreateCheckDependency(ctx,
		models.NewCheckDependency(org.UID, a.UID, b.UID, models.CheckDependencyKindHard, nil)))

	return org, a, b, c
}

// TestGraph_AdditivePayload pins the additive node contract: the health
// overlay fields arrive with the check row's values while uid/slug/name are
// unchanged, and `enabled` serializes explicitly even when false.
func TestGraph_AdditivePayload(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := graphFixtureDB(t)
	org, a, b, _ := seedGraphOrg(t, dbSvc)
	groupUID := *b.CheckGroupUID

	svc := NewService(dbSvc, DefaultCheckTimeoutFallback)
	graph, err := svc.Graph(ctx, org.Slug, false)
	r.NoError(err)

	r.Len(graph.Nodes, 2)
	byUID := make(map[string]GraphNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		byUID[node.UID] = node
	}

	r.Equal("down", byUID[a.UID].Status)
	statusChangedAt := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	r.True(statusChangedAt.Equal(*byUID[a.UID].StatusChangedAt))
	r.Equal("tcp", byUID[a.UID].Type)
	r.Nil(byUID[a.UID].CheckGroupUID)
	r.True(byUID[a.UID].Enabled)
	r.False(byUID[a.UID].OpenIncident)
	r.False(byUID[a.UID].IncidentRolledUp)

	r.Equal(models.CheckStatusUp.String(), byUID[b.UID].Status)
	r.Nil(byUID[b.UID].StatusChangedAt)
	r.Equal("http", byUID[b.UID].Type)
	r.NotNil(byUID[b.UID].CheckGroupUID)
	r.Equal(groupUID, *byUID[b.UID].CheckGroupUID)
	r.False(byUID[b.UID].Enabled, "explicitly disabled checks must serialize enabled=false")
}

// TestGraph_AdditivePayloadJSON pins the wire shape directly: `enabled` and
// the two incident flags are never omitted, `statusChangedAt`/`checkGroupUid`
// are omitted when unset.
func TestGraph_AdditivePayloadJSON(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	node := GraphNode{UID: "u", Slug: "s", Name: "n", Status: "up", Type: "tcp", Enabled: false}
	raw, err := json.Marshal(node)
	r.NoError(err)

	var wire map[string]any
	r.NoError(json.Unmarshal(raw, &wire))

	for _, key := range []string{"uid", "slug", "name", "status", "type", "enabled", "openIncident", "incidentRolledUp"} {
		r.Contains(wire, key, "%s must always serialize", key)
	}
	r.Equal(false, wire["enabled"], "an explicitly disabled check must serialize enabled=false")
	r.NotContains(wire, "statusChangedAt")
	r.NotContains(wire, "checkGroupUid")
}

// TestGraph_IncludeIsolated pins the toggle: default nodes = checks in ≥1
// edge (isolated check absent); true unions the org's edge-less checks in
// with zero edges.
func TestGraph_IncludeIsolated(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := graphFixtureDB(t)
	org, a, b, isolated := seedGraphOrg(t, dbSvc)
	svc := NewService(dbSvc, DefaultCheckTimeoutFallback)

	without, err := svc.Graph(ctx, org.Slug, false)
	r.NoError(err)
	r.Len(without.Nodes, 2)
	uids := make(map[string]struct{}, len(without.Nodes))
	for _, node := range without.Nodes {
		uids[node.UID] = struct{}{}
	}
	r.NotContains(uids, isolated.UID)
	r.Len(without.Edges, 1)

	with, err := svc.Graph(ctx, org.Slug, true)
	r.NoError(err)
	r.Len(with.Nodes, 3)
	uids = make(map[string]struct{}, len(with.Nodes))
	edgeCount := make(map[string]int)
	for _, node := range with.Nodes {
		uids[node.UID] = struct{}{}
	}
	for _, edge := range with.Edges {
		edgeCount[edge.ParentCheckUID]++
		edgeCount[edge.ChildCheckUID]++
	}
	r.Contains(uids, isolated.UID)
	r.Zero(edgeCount[isolated.UID], "the isolated check must arrive with zero edges")
	r.Contains(uids, a.UID)
	r.Contains(uids, b.UID)
	r.Len(with.Edges, 1)
}

// TestGraph_OpenIncidentFlags seeds the rollup shape from the spec: a child
// incident caused by the parent's own outage. The child reports
// openIncident+incidentRolledUp, the parent openIncident only, and a healthy
// check neither.
func TestGraph_OpenIncidentFlags(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := graphFixtureDB(t)
	org, parent, child, healthy := seedGraphOrg(t, dbSvc)
	svc := NewService(dbSvc, DefaultCheckTimeoutFallback)

	parentIncident := models.NewIncident(org.UID, parent.UID, time.Now(), "parent outage")
	r.NoError(dbSvc.CreateIncident(ctx, parentIncident))

	childIncident := models.NewIncident(org.UID, child.UID, time.Now(), "child outage")
	childIncident.CausedByIncidentUID = &parentIncident.UID
	r.NoError(dbSvc.CreateIncident(ctx, childIncident))

	graph, err := svc.Graph(ctx, org.Slug, true)
	r.NoError(err)

	byUID := make(map[string]GraphNode, len(graph.Nodes))
	for _, node := range graph.Nodes {
		byUID[node.UID] = node
	}

	r.True(byUID[child.UID].OpenIncident)
	r.True(byUID[child.UID].IncidentRolledUp, "a caused_by rollup child must be flagged")

	r.True(byUID[parent.UID].OpenIncident)
	r.False(byUID[parent.UID].IncidentRolledUp, "the parent's own incident is the root cause")

	r.False(byUID[healthy.UID].OpenIncident)
	r.False(byUID[healthy.UID].IncidentRolledUp)
}

// countingService wraps db.Service and counts per-UID GetCheck calls, so the
// batching test can prove the Graph path never degrades into the N+1.
type countingService struct {
	db.Service

	getCheckCalls int
}

func (c *countingService) GetCheck(ctx context.Context, orgUID, checkUID string) (*models.Check, error) {
	c.getCheckCalls++

	return c.Service.GetCheck(ctx, orgUID, checkUID)
}

// TestGraph_BatchedNodeLoad proves the Graph path issues zero per-UID GetCheck
// round trips — the N+1 that loadChecks carried — while the per-check path
// (ListForCheck) is untouched and may still batch-load through whatever it
// needs.
func TestGraph_BatchedNodeLoad(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := graphFixtureDB(t)
	org, _, _, _ := seedGraphOrg(t, dbSvc) //nolint:dogsled // fixture returns all seeds; only the org matters

	counting := &countingService{Service: dbSvc}
	svc := NewService(counting, DefaultCheckTimeoutFallback)

	graph, err := svc.Graph(ctx, org.Slug, true)
	r.NoError(err)
	r.Len(graph.Nodes, 3)
	r.Zero(counting.getCheckCalls,
		"Graph must batch-load nodes (GetChecksByUIDs), never call GetCheck per UID")
}

// TestListForCheck_StillLoadsPerCheck guards the un-scoped paths: ListForCheck
// keeps its behavior (and may use GetCheck) after the Graph rewrite.
func TestListForCheck_StillLoadsPerCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc := graphFixtureDB(t)
	org, a, b, _ := seedGraphOrg(t, dbSvc)
	svc := NewService(dbSvc, DefaultCheckTimeoutFallback)

	deps, err := svc.ListForCheck(ctx, org.Slug, b.UID)
	r.NoError(err)
	r.Len(deps.DependsOn, 1)
	r.Equal(a.UID, deps.DependsOn[0].ParentCheck.UID)
	r.Empty(deps.DependedOnBy)
	r.Empty(deps.Warnings)
}
