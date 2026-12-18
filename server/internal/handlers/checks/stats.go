package checks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/uptimebar"
)

// defaultCheckStatsTTL is how long a computed org stats snapshot is served
// before it is recomputed (spec 2026-08-02-06). The counters drive dashboard
// KPI tiles that already poll on a 30s cadence and are informational, so a
// minute of staleness is well within budget — and it means one aggregate
// query per org per minute no matter how many operators have the dashboard
// open.
//
// Membership-changing writes bust the cache explicitly (spec
// 2026-09-01-01): check create and delete — the two chokepoints
// (insertCheckResolvingSlugRace, Service.DeleteCheck) every write path
// (create, upsert, import, apply, clone) funnels through — call
// checkStatsCache.invalidate so the very next fetch recomputes instead of
// riding out the TTL. This closes the "dashboard stuck on the empty-org hero
// for up to a minute after the first check is created" gap. Everything else
// — enabled/disabled toggles, config edits, and status transitions from the
// worker pipeline — deliberately keeps riding the TTL: those never flip
// Total across zero, create/delete are rare and cheap places to bust, and
// wiring every field-level write would trade a minute of counter staleness
// for no real benefit.
const defaultCheckStatsTTL = time.Minute

// defaultAvailabilityStatsTTL is how long the availability half of the stats
// (Availability24h/7d/30d) is served before it is recomputed
// (fclairamb/solidping-business#140). It is cached apart from the counters and
// for longer: the counters are one cheap GROUP BY over `checks`, while the
// availability folds every `results` row of the trailing 30 days. On an org
// with a few hundred checks that query took 3 to 7 s on a cold cache, and a
// percentage over 24h, 7d or 30d barely moves in five minutes. Check creates
// and deletes do not bust it: a new check has no results yet, and a deleted
// check's results still count until they age out.
const defaultAvailabilityStatsTTL = 5 * time.Minute

// availabilityComputeTimeout bounds one shared availability computation,
// which runs detached from the request that started it.
const availabilityComputeTimeout = time.Minute

// The `with` tokens of GET /checks/stats (fclairamb/solidping-business#140).
// Each names one independently computed half of the response, so the
// dashboard can render the cheap counters without waiting for availability.
const (
	CheckStatsWithCounts       = "counts"
	CheckStatsWithAvailability = "availability"
)

// ErrInvalidCheckStatsWith is returned by ParseCheckStatsWith for a token it
// does not know.
var ErrInvalidCheckStatsWith = errors.New("invalid with token")

// CheckStatsParts selects which halves of CheckStatsResponse to compute.
type CheckStatsParts struct {
	// Counts: Total, Enabled, Disabled, ByStatus, Down, HardDown and
	// OldestEnabledCheckCreatedAt.
	Counts bool
	// Availability: Availability24h, Availability7d and Availability30d.
	Availability bool
}

// AllCheckStatsParts is what a request without `with` gets: everything.
func AllCheckStatsParts() CheckStatsParts {
	return CheckStatsParts{Counts: true, Availability: true}
}

// ParseCheckStatsWith parses the comma-separated `with` query parameter. An
// absent or blank value selects every part, so existing clients keep the full
// response.
func ParseCheckStatsWith(raw string) (CheckStatsParts, error) {
	var parts CheckStatsParts

	for _, token := range strings.Split(raw, ",") {
		switch strings.TrimSpace(token) {
		case "":
		case CheckStatsWithCounts:
			parts.Counts = true
		case CheckStatsWithAvailability:
			parts.Availability = true
		default:
			return CheckStatsParts{}, fmt.Errorf("%w: %q", ErrInvalidCheckStatsWith, strings.TrimSpace(token))
		}
	}

	if !parts.Counts && !parts.Availability {
		return AllCheckStatsParts(), nil
	}

	return parts, nil
}

// availabilityStatsKeys lists the JSON keys of the availability part; every
// other key of CheckStatsResponse belongs to the counts part.
func availabilityStatsKeys() []string {
	return []string{"availability24h", "availability7d", "availability30d"}
}

// isAvailabilityStatsKey reports whether a JSON key of CheckStatsResponse
// belongs to the availability part (the rest belongs to the counts part).
func isAvailabilityStatsKey(key string) bool {
	return slices.Contains(availabilityStatsKeys(), key)
}

// The trailing windows the availability fields are computed over: 24h for
// Availability24h (spec 2026-08-26-09), 7d and 30d for the dashboard's window
// selector (spec 2026-11-09-02).
const (
	availability24hWindow = 24 * time.Hour
	availability7dWindow  = 7 * 24 * time.Hour
	availability30dWindow = 30 * 24 * time.Hour
)

// CheckStatsResponse is the org-wide check aggregate served by
// GET /api/v1/orgs/{org}/checks/stats.
//
// Every field is computed by a SQL GROUP BY over the whole checks table, so
// unlike the dashboard's previous client-side counting it is unaffected by the
// list endpoint's 100-row page clamp.
//
// Scope: non-deleted, non-internal checks — the exact set the checks list
// shows by default. Total/ByStatus span enabled AND disabled checks; Enabled
// and Disabled partition the same set by the enabled flag. Down/HardDown count
// enabled checks only: a disabled check keeps the last status it had, and a
// paused check is not an outage (fclairamb/solidping-business#17).
type CheckStatsResponse struct {
	// Total is Enabled + Disabled, i.e. every in-scope check.
	Total int `json:"total"`
	// OldestEnabledCheckCreatedAt is the creation time of the oldest enabled
	// check, nil when there is none. Drives the dashboard's one-time GitHub
	// star prompt.
	OldestEnabledCheckCreatedAt *time.Time `json:"oldestEnabledCheckCreatedAt"`
	// Enabled counts checks with enabled = true.
	Enabled int `json:"enabled"`
	// Disabled counts checks with enabled = false.
	Disabled int `json:"disabled"`
	// ByStatus maps every known wire status name to its count. Every key is
	// always present (0 when empty) so clients can index it without guards.
	// Keys are the same tokens `check.status` carries in the list response.
	ByStatus map[string]int `json:"byStatus"`
	// Down counts checks the dashboard renders as failing. It mirrors the
	// frontend's isDownStatus (down | error | timeout); `error` and `timeout`
	// are result-level statuses a check-level status can never hold, so in
	// practice this equals ByStatus["down"].
	Down int `json:"down"`
	// HardDown counts checks failing hard, mirroring the frontend's
	// isHardDownStatus (down | error). Same reasoning as Down: today
	// HardDown == Down, and the dashboard's "timeouts only" banner variant is
	// therefore never reached. That equality is preserved on purpose — the
	// stats endpoint must report what the UI already reports, not a different
	// (even if arguably better) truth.
	HardDown int `json:"hardDown"`
	// Samples counts the in-scope checks seeded as samples at first boot,
	// whatever their sample state (spec 2026-12-16-21). Same scope as Total.
	Samples int `json:"samples"`
	// Availability24h is 100*success/total over the trailing 24h window,
	// combining rollup and `raw` result rows (spec 2026-08-26-09) —
	// db.Service.GetOrgAvailability does the actual fold, in SQL, mirroring
	// models.RawAvailability's exclusion rules for the raw tier. nil when the
	// window has no countable data (empty or brand-new org): the dashboard
	// must render that as "no data", never as a fabricated 100%.
	Availability24h *float64 `json:"availability24h"`
	// Availability7d is Availability24h over the trailing 7 days, for the
	// dashboard's window selector (spec 2026-11-09-02). Same nil rule.
	Availability7d *float64 `json:"availability7d"`
	// Availability30d is Availability24h over the trailing 30 days. Same nil
	// rule.
	Availability30d *float64 `json:"availability30d"`
}

// checkStatsEntry is one cached org snapshot.
type checkStatsEntry struct {
	stats      CheckStatsResponse
	computedAt time.Time
}

// checkStatsCache is the per-org in-memory stats cache. A plain
// mutex-guarded map: entries are tiny, orgs per process are few, and the
// hit path does no allocation beyond the response copy.
type checkStatsCache struct {
	mu      sync.Mutex
	entries map[string]checkStatsEntry
}

// checkStatusNames lists every wire status a check row can carry — the exact
// key set ByStatus is seeded with. models.CheckStatus.String() maps unknown
// column values to WireStatusUnknown, so this set is exhaustive.
func checkStatusNames() []string {
	return []string{
		models.WireStatusCreated,
		models.WireStatusUp,
		models.WireStatusDown,
		models.WireStatusValidating,
		models.WireStatusDegraded,
		models.WireStatusWarning,
		models.WireStatusStale,
		models.WireStatusUnknown,
	}
}

// isDownWireStatus mirrors the dashboard's isDownStatus helper
// (web/dash0/src/components/dashboard/dashboard-page.tsx).
func isDownWireStatus(status string) bool {
	return status == models.WireStatusDown ||
		status == models.WireStatusError ||
		status == models.WireStatusTimeout
}

// isHardDownWireStatus mirrors the dashboard's isHardDownStatus helper.
func isHardDownWireStatus(status string) bool {
	return status == models.WireStatusDown || status == models.WireStatusError
}

// GetCheckStats returns every part of the org's aggregate check stats. See
// GetCheckStatsParts.
func (s *Service) GetCheckStats(ctx context.Context, orgSlug string) (CheckStatsResponse, error) {
	return s.GetCheckStatsParts(ctx, orgSlug, AllCheckStatsParts(), nil)
}

// GetCheckStatsParts returns the requested parts of the org's aggregate check
// stats; the fields of a part not requested are left zero. Each part has its
// own per-org cache: the counters live defaultCheckStatsTTL and cost one
// GROUP BY on a miss (never a listing of checks), the availability lives
// defaultAvailabilityStatsTTL and costs the two `results` aggregates of
// db.Service.GetOrgAvailability.
//
// A non-nil, non-empty filter narrows both parts to the checks GET /checks returns for
// it (spec 2026-12-18-12). The unfiltered cache entries are then neither read
// nor written: the filtered counters are computed on every call (one GROUP BY
// on checks), the filtered availability has its own bounded cache.
func (s *Service) GetCheckStatsParts(
	ctx context.Context, orgSlug string, parts CheckStatsParts, filter *CheckFilter,
) (CheckStatsResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return CheckStatsResponse{}, ErrOrganizationNotFound
	}

	if filter != nil && filter.IsZero() {
		filter = nil
	}

	var stats CheckStatsResponse

	if parts.Counts {
		if filter == nil {
			stats, err = s.checkStatusStats(ctx, org.UID)
		} else {
			stats, err = s.filteredCheckStatusStats(ctx, org.UID, filter)
		}

		if err != nil {
			return CheckStatsResponse{}, err
		}
	}

	if parts.Availability {
		var (
			avail    [3]*float64
			availErr error
		)

		if filter == nil {
			avail, availErr = s.availabilityStats(ctx, org.UID)
		} else {
			avail, availErr = s.filteredAvailabilityStats(ctx, org.UID, filter)
		}

		if availErr != nil {
			return CheckStatsResponse{}, availErr
		}

		stats.Availability24h = avail[0]
		stats.Availability7d = avail[1]
		stats.Availability30d = avail[2]
	}

	return stats, nil
}

// checkStatusStats returns the counts part, from the cache when fresh.
func (s *Service) checkStatusStats(ctx context.Context, orgUID string) (CheckStatsResponse, error) {
	ttl := s.checkStatsTTL
	if ttl <= 0 {
		ttl = defaultCheckStatsTTL
	}

	if cached, ok := s.checkStats.get(orgUID, ttl); ok {
		return cached, nil
	}

	rows, err := s.db.GetCheckStatusCounts(ctx, orgUID, nil)
	if err != nil {
		return CheckStatsResponse{}, err
	}

	stats := foldCheckStatusCounts(rows)
	s.checkStats.put(orgUID, &stats)

	return stats, nil
}

// filteredCheckStatusStats returns the counts part for the checks matching
// filter, never cached: it is one GROUP BY on checks.
func (s *Service) filteredCheckStatusStats(
	ctx context.Context, orgUID string, filter *CheckFilter,
) (CheckStatsResponse, error) {
	rows, err := s.db.GetCheckStatusCounts(ctx, orgUID, filter.listFilter())
	if err != nil {
		return CheckStatsResponse{}, err
	}

	return foldCheckStatusCounts(rows), nil
}

// filteredAvailabilityStats is availabilityStats for the checks matching
// filter. Its entries live defaultAvailabilityStatsTTL in the bounded
// filteredAvailability cache, keyed by the org, the maintenance policy and
// the canonical filter, and concurrent misses for one key share the
// single-flight of the unfiltered cache.
func (s *Service) filteredAvailabilityStats(
	ctx context.Context, orgUID string, filter *CheckFilter,
) ([3]*float64, error) {
	ttl := s.availabilityStatsTTL
	if ttl <= 0 {
		ttl = defaultAvailabilityStatsTTL
	}

	policy, err := uptimebar.OrgPolicy(ctx, s.db, orgUID)
	if err != nil {
		return [3]*float64{}, err
	}

	cacheKey := orgUID + availabilityCacheSuffix(policy) + "|filter|" + filter.cacheKey()

	if cached, ok := s.filteredAvailability.get(cacheKey, ttl); ok {
		return cached, nil
	}

	res, err, _ := s.availabilityCache.flight.Do(cacheKey, func() (any, error) {
		computeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), availabilityComputeTimeout)
		defer cancel()

		counts, countErr := s.matchingAvailabilityCounts(computeCtx, orgUID, filter)
		if countErr != nil {
			return [3]*float64{}, countErr
		}

		avail := [3]*float64{
			availabilityPct(policy, counts[0]), availabilityPct(policy, counts[1]), availabilityPct(policy, counts[2]),
		}
		s.filteredAvailability.put(orgUID, cacheKey, avail)

		return avail, nil
	})
	if err != nil {
		return [3]*float64{}, err
	}

	avail, _ := res.([3]*float64)

	return avail, nil
}

// matchingAvailabilityCounts is orgAvailabilityCounts for the checks matching
// filter: the samples that never worked are left out of the matching set.
func (s *Service) matchingAvailabilityCounts(
	ctx context.Context, orgUID string, filter *CheckFilter,
) ([]models.AvailabilityCounts, error) {
	samples, err := s.db.ListNeverWorkedSampleUIDs(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	listFilter := filter.listFilter()
	listFilter.ExcludeUIDs = samples

	windows := []time.Duration{availability24hWindow, availability7dWindow, availability30dWindow}

	return s.db.GetMatchingChecksAvailability(ctx, orgUID, listFilter, s.now(), windows)
}

// invalidateCheckStats drops the org's cached counters and every filtered
// availability entry of the org: the set of checks a filter matches just
// changed. See the defaultCheckStatsTTL doc comment for which writes call it.
func (s *Service) invalidateCheckStats(orgUID string) {
	s.checkStats.invalidate(orgUID)
	s.filteredAvailability.invalidate(orgUID)
}

// availabilityStats returns the 24h, 7d and 30d availability percentages,
// from the cache when fresh. Concurrent misses for one org share a single
// computation: on a cold cache every open dashboard of the org asks at once,
// and each would otherwise run the same multi-second scan.
func (s *Service) availabilityStats(ctx context.Context, orgUID string) ([3]*float64, error) {
	ttl := s.availabilityStatsTTL
	if ttl <= 0 {
		ttl = defaultAvailabilityStatsTTL
	}

	// The maintenance switch changes the numbers, so it is part of the cache
	// key: toggling the org parameter never serves the other mode's percentages.
	policy, err := uptimebar.OrgPolicy(ctx, s.db, orgUID)
	if err != nil {
		return [3]*float64{}, err
	}

	cacheKey := orgUID + availabilityCacheSuffix(policy)

	if cached, ok := s.availabilityCache.get(cacheKey, ttl); ok {
		return cached, nil
	}

	res, err, _ := s.availabilityCache.flight.Do(cacheKey, func() (any, error) {
		// Detached from the caller: the result is shared with every waiter
		// and cached, so one client going away must not fail the others.
		// Bounded on its own instead.
		computeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), availabilityComputeTimeout)
		defer cancel()

		counts, countErr := s.orgAvailabilityCounts(computeCtx, orgUID)
		if countErr != nil {
			return [3]*float64{}, countErr
		}

		avail := [3]*float64{
			availabilityPct(policy, counts[0]), availabilityPct(policy, counts[1]), availabilityPct(policy, counts[2]),
		}
		s.availabilityCache.put(cacheKey, avail)

		return avail, nil
	})
	if err != nil {
		return [3]*float64{}, err
	}

	avail, _ := res.([3]*float64)

	return avail, nil
}

// availabilityCacheSuffix distinguishes the two modes of one org's cache entry.
func availabilityCacheSuffix(policy uptimebar.Policy) string {
	if policy.ExcludeMaintenance {
		return "|excl"
	}

	return "|raw"
}

// availabilityPct is the percentage of counts under the org's policy, nil when
// the window had no countable data.
func availabilityPct(policy uptimebar.Policy, counts models.AvailabilityCounts) *float64 {
	pct, ok := policy.Pct(uptimebar.FromCounts(counts))
	if !ok {
		return nil
	}

	return &pct
}

// foldCheckStatusCounts turns the (status, enabled) histogram rows into the
// response shape. Split out from GetCheckStats so the mapping — the
// correctness-sensitive part, since it must agree with the dashboard's status
// helpers — is directly unit-testable without a database.
func foldCheckStatusCounts(rows []models.CheckStatusCount) CheckStatsResponse {
	names := checkStatusNames()

	byStatus := make(map[string]int, len(names))
	for _, name := range names {
		byStatus[name] = 0
	}

	stats := CheckStatsResponse{ByStatus: byStatus}

	for idx := range rows {
		row := &rows[idx]
		name := row.Status.String()
		byStatus[name] += row.Count
		stats.Total += row.Count
		stats.Samples += row.Samples

		if row.Enabled {
			stats.Enabled += row.Count
		} else {
			stats.Disabled += row.Count
		}

		if !row.Enabled {
			continue
		}

		if row.OldestCreatedAt != nil &&
			(stats.OldestEnabledCheckCreatedAt == nil || row.OldestCreatedAt.Before(*stats.OldestEnabledCheckCreatedAt)) {
			oldest := *row.OldestCreatedAt
			stats.OldestEnabledCheckCreatedAt = &oldest
		}

		if isDownWireStatus(name) {
			stats.Down += row.Count
		}

		if isHardDownWireStatus(name) {
			stats.HardDown += row.Count
		}
	}

	return stats
}

// get returns the org's cached stats when the entry is younger than ttl.
func (c *checkStatsCache) get(orgUID string, ttl time.Duration) (CheckStatsResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[orgUID]
	if !ok || time.Since(entry.computedAt) >= ttl {
		return CheckStatsResponse{}, false
	}

	// Hand back a copy of the map: the cached snapshot is shared with every
	// concurrent hit, and a caller mutating it would poison the cache.
	out := entry.stats
	out.ByStatus = make(map[string]int, len(entry.stats.ByStatus))

	for k, v := range entry.stats.ByStatus {
		out.ByStatus[k] = v
	}

	return out, true
}

// put stores a freshly computed snapshot for the org. The ByStatus map is
// copied on the way in as well as on the way out, so the caller that triggered
// the miss cannot mutate the entry it just seeded.
func (c *checkStatsCache) put(orgUID string, stats *CheckStatsResponse) {
	stored := *stats
	stored.ByStatus = make(map[string]int, len(stats.ByStatus))

	for k, v := range stats.ByStatus {
		stored.ByStatus[k] = v
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries == nil {
		c.entries = make(map[string]checkStatsEntry)
	}

	c.entries[orgUID] = checkStatsEntry{stats: stored, computedAt: time.Now()}
}

// invalidate drops the org's cached snapshot, if any, so the next
// GetCheckStats call recomputes instead of serving a stale hit. Called from
// every service path that changes the set of in-scope checks — see the
// defaultCheckStatsTTL doc comment for which writes those are.
func (c *checkStatsCache) invalidate(orgUID string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.entries, orgUID)
}

// availabilityEntry is one cached org availability snapshot.
type availabilityEntry struct {
	avail      [3]*float64
	computedAt time.Time
}

// availabilityStatsCache is the per-org cache of the availability part. The
// pointed-to floats are never mutated once stored, so entries are shared
// as-is.
type availabilityStatsCache struct {
	mu      sync.Mutex
	entries map[string]availabilityEntry
	flight  singleflight.Group
}

// get returns the org's cached availability when younger than ttl.
func (c *availabilityStatsCache) get(orgUID string, ttl time.Duration) ([3]*float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[orgUID]
	if !ok || time.Since(entry.computedAt) >= ttl {
		return [3]*float64{}, false
	}

	return entry.avail, true
}

// put stores a freshly computed availability snapshot for the org.
func (c *availabilityStatsCache) put(orgUID string, avail [3]*float64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries == nil {
		c.entries = make(map[string]availabilityEntry)
	}

	c.entries[orgUID] = availabilityEntry{avail: avail, computedAt: time.Now()}
}

// orgAvailabilityCounts is the org's availability tally over the 24h, 7d and
// 30d windows, minus the results of its samples that never worked here
// (pending or unavailable, deleted ones included; spec 2026-12-16-21). An org
// without such a sample costs one indexed read of checks and no extra query on
// results.
func (s *Service) orgAvailabilityCounts(ctx context.Context, orgUID string) ([]models.AvailabilityCounts, error) {
	now := s.now()
	windows := []time.Duration{availability24hWindow, availability7dWindow, availability30dWindow}

	counts, err := s.db.GetOrgAvailability(ctx, orgUID, now, windows)
	if err != nil {
		return nil, err
	}

	samples, err := s.db.ListNeverWorkedSampleUIDs(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	if len(samples) == 0 {
		return counts, nil
	}

	excluded, err := s.db.GetChecksAvailability(ctx, orgUID, samples, now, windows)
	if err != nil {
		return nil, err
	}

	for idx := range counts {
		counts[idx].Success -= excluded[idx].Success
		counts[idx].Total -= excluded[idx].Total
		counts[idx].MaintSuccess -= excluded[idx].MaintSuccess
		counts[idx].MaintTotal -= excluded[idx].MaintTotal
	}

	return counts, nil
}

// CheckFilter is the set of list filters GET /checks and GET /checks/stats
// share (spec 2026-12-18-12): the search, status, type, group and label
// parameters, parsed by ParseCheckFilter.
type CheckFilter struct {
	// Labels keeps the checks carrying every key:value pair.
	Labels map[string]string
	// CheckGroupUID keeps the checks of a group and its sub-groups; "none"
	// keeps the ungrouped ones.
	CheckGroupUID *string
	// Query is the normalized search (checkfilter.SearchTerms joined by a space).
	Query string
	// Types keeps the checks of these types.
	Types []string
	// Statuses keeps the enabled checks in these statuses.
	Statuses []models.CheckStatus
	// StatusDisabled also keeps the disabled checks.
	StatusDisabled bool
}

// IsZero reports whether the filter keeps every check.
func (f *CheckFilter) IsZero() bool {
	return len(f.Labels) == 0 && f.CheckGroupUID == nil && f.Query == "" &&
		len(f.Types) == 0 && len(f.Statuses) == 0 && !f.StatusDisabled
}

// listFilter is the db filter of f.
func (f *CheckFilter) listFilter() *models.ListChecksFilter {
	return &models.ListChecksFilter{
		Labels:         f.Labels,
		CheckGroupUID:  f.CheckGroupUID,
		Query:          f.Query,
		Types:          f.Types,
		Statuses:       f.Statuses,
		StatusDisabled: f.StatusDisabled,
	}
}

// cacheKey is a canonical form of f: keys and values sorted and quoted, so
// two spellings of one filter share a cache entry and no value can forge
// another filter's key.
func (f *CheckFilter) cacheKey() string {
	labels := make([]string, 0, len(f.Labels))
	for key, value := range f.Labels {
		labels = append(labels, strconv.Quote(key)+":"+strconv.Quote(value))
	}

	slices.Sort(labels)

	types := make([]string, 0, len(f.Types))
	for _, checkType := range f.Types {
		types = append(types, strconv.Quote(checkType))
	}

	slices.Sort(types)
	types = slices.Compact(types)

	statuses := make([]string, 0, len(f.Statuses)+1)
	for _, status := range f.Statuses {
		statuses = append(statuses, strconv.Itoa(int(status)))
	}

	if f.StatusDisabled {
		statuses = append(statuses, "disabled")
	}

	slices.Sort(statuses)
	statuses = slices.Compact(statuses)

	group := ""
	if f.CheckGroupUID != nil {
		group = strconv.Quote(*f.CheckGroupUID)
	}

	return "q=" + strconv.Quote(f.Query) +
		"|group=" + group +
		"|labels=" + strings.Join(labels, ",") +
		"|status=" + strings.Join(statuses, ",") +
		"|type=" + strings.Join(types, ",")
}

// defaultFilteredAvailabilityCacheSize bounds the filtered availability cache:
// filters are made by hand, so their number is not bounded by the orgs.
const defaultFilteredAvailabilityCacheSize = 256

// filteredAvailabilityEntry is one cached filtered availability snapshot.
type filteredAvailabilityEntry struct {
	orgUID     string
	avail      [3]*float64
	computedAt time.Time
}

// filteredAvailabilityCache caches the availability of filtered stats
// requests. It holds at most bound entries (defaultFilteredAvailabilityCacheSize
// when zero): storing one more drops the oldest. Zero value is usable.
type filteredAvailabilityCache struct {
	mu      sync.Mutex
	entries map[string]filteredAvailabilityEntry
	bound   int
}

// get returns the cached availability of key when younger than ttl.
func (c *filteredAvailabilityCache) get(key string, ttl time.Duration) ([3]*float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[key]
	if !ok || time.Since(entry.computedAt) >= ttl {
		return [3]*float64{}, false
	}

	return entry.avail, true
}

// put stores the availability of key, computed for orgUID, dropping the
// oldest entry first when the cache is full.
func (c *filteredAvailabilityCache) put(orgUID, key string, avail [3]*float64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries == nil {
		c.entries = make(map[string]filteredAvailabilityEntry)
	}

	bound := c.bound
	if bound <= 0 {
		bound = defaultFilteredAvailabilityCacheSize
	}

	if _, exists := c.entries[key]; !exists {
		for len(c.entries) >= bound {
			c.dropOldestLocked()
		}
	}

	c.entries[key] = filteredAvailabilityEntry{orgUID: orgUID, avail: avail, computedAt: time.Now()}
}

// dropOldestLocked removes the entry computed first. The caller holds mu.
func (c *filteredAvailabilityCache) dropOldestLocked() {
	oldestKey := ""
	var oldest time.Time

	for key := range c.entries {
		computedAt := c.entries[key].computedAt
		if oldestKey == "" || computedAt.Before(oldest) {
			oldestKey, oldest = key, computedAt
		}
	}

	delete(c.entries, oldestKey)
}

// invalidate drops every entry of the org.
func (c *filteredAvailabilityCache) invalidate(orgUID string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key := range c.entries {
		if c.entries[key].orgUID == orgUID {
			delete(c.entries, key)
		}
	}
}

// len is the number of entries held.
func (c *filteredAvailabilityCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return len(c.entries)
}
