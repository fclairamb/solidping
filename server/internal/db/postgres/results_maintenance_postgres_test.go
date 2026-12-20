package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// Fixture of TestResultsMaintenanceKeepsRecentWindowPlannable_Postgres: every
// check writes one raw row a minute; the table holds historyDays of it when it
// was last vacuumed and analyzed, then one more day arrives.
const (
	maintOrgs         = 3
	maintChecksPerOrg = 3
	maintRowsPerDay   = 24 * 60
	maintHistoryDays  = 12
)

// TestResultsMaintenanceKeepsRecentWindowPlannable_Postgres is the regression
// for fclairamb/solidping-business#193. On dev, the raw tier of the org
// availability windows timed out: the planner estimated 106k rows for a 2-day
// window that held 811k, and its index-only scan made 87k heap fetches. Both
// come from table maintenance, not from the query: no non-partial index leads
// with period_start, so a window past the last ANALYZE is estimated from a
// histogram that stops there, and rows inserted since the last vacuum are not
// all-visible, so an index-only scan reads them from the heap. With the global
// defaults a large `results` is re-analyzed after 10 % of it changed and
// vacuumed after 20 % of it was inserted, i.e. days apart.
//
// The test reproduces that state on purpose (positive control: a stale
// estimate and heap fetches after one day of inserts), shows that the batch
// which caused it stays under the default autovacuum triggers but crosses the
// ones migration 063 sets on `results`, then runs the VACUUM (ANALYZE) those
// settings now trigger and requires an accurate estimate and no heap fetch.
func TestResultsMaintenanceKeepsRecentWindowPlannable_Postgres(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	s := newTier1ServicePG(t, testsupport.FreePort(t))

	// The settings migration 063 put on `results`.
	opts := resultsRelOptions(ctx, t, s)
	for _, key := range []string{
		"autovacuum_analyze_scale_factor", "autovacuum_analyze_threshold",
		"autovacuum_vacuum_insert_scale_factor", "autovacuum_vacuum_insert_threshold",
		"autovacuum_vacuum_scale_factor",
	} {
		r.Contains(opts, key, "migration 063 must set %s on results (reloptions: %v)", key, opts)
	}

	for _, column := range []string{"period_start", "organization_uid"} {
		var target int

		r.NoError(s.db.QueryRowContext(ctx,
			`SELECT coalesce(attstattarget, -1) FROM pg_attribute
			 WHERE attrelid = 'results'::regclass AND attname = ?`, column).Scan(&target))
		r.Equal(500, target, "statistics target of results.%s", column)
	}

	var target *models.Organization

	checks := make([]*models.Check, 0, maintOrgs*maintChecksPerOrg)

	// Rows are seeded relative to now(), the 2-day window is cut later: every
	// minute in between moves one row per check out of the window.
	seeded := time.Now()

	for i := range maintOrgs {
		org := models.NewOrganization(fmt.Sprintf("maint-org-%d", i), fmt.Sprintf("Maint Org %d", i))
		r.NoError(s.CreateOrganization(ctx, org))

		if i == 0 {
			target = org
		}

		for j := range maintChecksPerOrg {
			check := models.NewCheck(org.UID, fmt.Sprintf("maint-check-%d-%d", i, j), "http")
			r.NoError(s.CreateCheck(ctx, check))
			checks = append(checks, check)

			// History: from historyDays+1 days ago up to one day ago.
			seedMinuteRaw(ctx, t, s, org.UID, check.UID, maintRowsPerDay+1, (maintHistoryDays+1)*maintRowsPerDay)
		}
	}

	// The last maintenance pass, then no autovacuum of our own: the test
	// decides when the next one happens.
	_, err := s.db.ExecContext(ctx, "VACUUM (ANALYZE) results")
	r.NoError(err)

	_, err = s.db.ExecContext(ctx, "ALTER TABLE results SET (autovacuum_enabled = false)")
	r.NoError(err)

	var reltuples float64

	r.NoError(s.db.QueryRowContext(ctx,
		"SELECT reltuples FROM pg_class WHERE oid = 'results'::regclass").Scan(&reltuples))

	// One more day arrives for every check.
	for _, check := range checks {
		seedMinuteRaw(ctx, t, s, check.OrganizationUID, check.UID, 1, maintRowsPerDay)
	}

	batch := float64(len(checks) * maintRowsPerDay)

	// That batch is what the defaults let through without any maintenance, and
	// what the settings of migration 063 no longer do.
	defaults := func(name string) float64 {
		var value string

		r.NoError(s.db.QueryRowContext(ctx, "SELECT current_setting(?)", name).Scan(&value))

		f, parseErr := strconv.ParseFloat(value, 64)
		r.NoError(parseErr)

		return f
	}

	tableSetting := func(name string) float64 {
		f, parseErr := strconv.ParseFloat(opts[name], 64)
		r.NoError(parseErr)

		return f
	}

	r.Less(batch, defaults("autovacuum_analyze_threshold")+defaults("autovacuum_analyze_scale_factor")*reltuples,
		"control: the default autoanalyze trigger must not fire on this batch, or the fixture proves nothing")
	r.Less(batch,
		defaults("autovacuum_vacuum_insert_threshold")+defaults("autovacuum_vacuum_insert_scale_factor")*reltuples,
		"control: the default insert-driven autovacuum must not fire on this batch")
	r.GreaterOrEqual(batch,
		tableSetting("autovacuum_analyze_threshold")+tableSetting("autovacuum_analyze_scale_factor")*reltuples,
		"the results autoanalyze trigger must fire within a day of inserts")
	r.GreaterOrEqual(batch,
		tableSetting("autovacuum_vacuum_insert_threshold")+tableSetting("autovacuum_vacuum_insert_scale_factor")*reltuples,
		"the results insert-driven autovacuum must fire within a day of inserts")

	rawTierSQL := orgRawAvailabilitySQL(ctx, t, s, target.UID)

	// Positive control: the dev state. A window past the last ANALYZE is
	// underestimated and the new rows come from the heap.
	stale := explainIndexOnlyScan(ctx, t, s, rawTierSQL)
	wantRows := float64(maintChecksPerOrg * 2 * maintRowsPerDay)

	drift := math.Ceil(time.Since(seeded).Minutes()) + 1
	r.InDelta(wantRows, stale.ActualRows, float64(maintChecksPerOrg)*drift,
		"the raw tier reads the target org's last two days")
	r.Less(stale.PlanRows, 0.7*stale.ActualRows,
		"control: without a fresh ANALYZE the recent window must be underestimated (%+v)", stale)
	r.Positive(stale.HeapFetches,
		"control: without a vacuum the index-only scan must fetch the new rows from the heap (%+v)", stale)

	// What the new settings trigger after that batch.
	_, err = s.db.ExecContext(ctx, "VACUUM (ANALYZE) results")
	r.NoError(err)

	fresh := explainIndexOnlyScan(ctx, t, s, rawTierSQL)
	t.Logf("raw tier, stale: %+v; after VACUUM (ANALYZE): %+v", stale, fresh)
	r.InDelta(stale.ActualRows, fresh.ActualRows, 0)
	r.InDelta(1, fresh.PlanRows/fresh.ActualRows, 0.25,
		"after ANALYZE the estimate must match the window (%+v)", fresh)
	r.Zero(fresh.HeapFetches, "after VACUUM the index-only scan must not touch the heap (%+v)", fresh)
}

// seedMinuteRaw inserts one raw row a minute for a check, from fromMinute to
// toMinute minutes ago (both included).
func seedMinuteRaw(
	ctx context.Context, t *testing.T, s *Service, orgUID, checkUID string, fromMinute, toMinute int,
) {
	t.Helper()

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO results (organization_uid, check_uid, period_type, period_start, region, status, duration)
		 SELECT ?, ?, 'raw', now() - (i * interval '1 minute'), 'eu', 3, 42
		 FROM generate_series(?::int, ?::int) AS i`,
		orgUID, checkUID, fromMinute, toMinute)
	require.NoError(t, err)
}

// resultsRelOptions returns the storage parameters set on `results`.
func resultsRelOptions(ctx context.Context, t *testing.T, s *Service) map[string]string {
	t.Helper()

	var options []string

	require.NoError(t, s.db.NewRaw(
		"SELECT unnest(reloptions) FROM pg_class WHERE oid = 'results'::regclass").Scan(ctx, &options))

	out := make(map[string]string, len(options))

	for _, option := range options {
		key, value, _ := strings.Cut(option, "=")
		out[key] = value
	}

	return out
}

// orgRawAvailabilitySQL captures the raw-tier statement GetOrgAvailability
// runs for a 2-day window, the one that timed out on dev.
func orgRawAvailabilitySQL(ctx context.Context, t *testing.T, s *Service, orgUID string) string {
	t.Helper()

	capture := &sqlCapture{}
	s.db.AddQueryHook(capture)

	_, err := s.GetOrgAvailability(ctx, orgUID, time.Now().UTC(), []time.Duration{48 * time.Hour})
	require.NoError(t, err)

	capture.mu.Lock()
	defer capture.mu.Unlock()

	for _, sql := range capture.sqls {
		if orgAvailabilityIndexFor(sql) == "results_raw_org_period_idx" {
			return sql
		}
	}

	require.Fail(t, "GetOrgAvailability issued no raw-tier statement", "%v", capture.sqls)

	return ""
}

// indexOnlyScanStats is the raw-tier scan node of an EXPLAIN (ANALYZE).
type indexOnlyScanStats struct {
	PlanRows    float64
	ActualRows  float64
	HeapFetches float64
}

// explainIndexOnlyScan runs EXPLAIN (ANALYZE) on one connection with parallel
// workers off (so the row counts are the whole scan, not one worker's) and
// returns the stats of its index-only scan of results_raw_org_period_idx.
func explainIndexOnlyScan(ctx context.Context, t *testing.T, s *Service, sql string) indexOnlyScanStats {
	t.Helper()

	conn, err := s.db.Conn(ctx)
	require.NoError(t, err)

	defer func() { _ = conn.Close() }()

	_, err = conn.ExecContext(ctx, "SET max_parallel_workers_per_gather = 0")
	require.NoError(t, err)

	var raw string

	require.NoError(t, conn.QueryRowContext(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+sql).Scan(&raw))

	var plans []explainRoot

	require.NoError(t, json.Unmarshal([]byte(raw), &plans))
	require.Len(t, plans, 1)

	node := plans[0].Plan.find("Index Only Scan", "results_raw_org_period_idx")
	require.NotNil(t, node, "the raw tier must be an index-only scan of results_raw_org_period_idx (plan: %s)", raw)

	return indexOnlyScanStats{
		PlanRows:    node.PlanRows,
		ActualRows:  node.ActualRows * node.ActualLoops,
		HeapFetches: node.HeapFetches,
	}
}

// explainRoot is one statement of an EXPLAIN (FORMAT JSON) output.
//
//nolint:tagliatelle // PostgreSQL EXPLAIN wire format
type explainRoot struct {
	Plan explainNode `json:"Plan"`
}

// explainNode is the subset of an EXPLAIN (FORMAT JSON) node the test reads.
//
//nolint:tagliatelle // PostgreSQL EXPLAIN wire format
type explainNode struct {
	NodeType    string        `json:"Node Type"`
	IndexName   string        `json:"Index Name"`
	PlanRows    float64       `json:"Plan Rows"`
	ActualRows  float64       `json:"Actual Rows"`
	ActualLoops float64       `json:"Actual Loops"`
	HeapFetches float64       `json:"Heap Fetches"`
	Plans       []explainNode `json:"Plans"`
}

func (n *explainNode) find(nodeType, index string) *explainNode {
	if n.NodeType == nodeType && n.IndexName == index {
		return n
	}

	for i := range n.Plans {
		if found := n.Plans[i].find(nodeType, index); found != nil {
			return found
		}
	}

	return nil
}
