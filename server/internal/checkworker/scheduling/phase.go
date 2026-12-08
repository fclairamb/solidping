package scheduling

import (
	"hash/fnv"
	"sort"
	"time"
)

// Phase-locked rescheduling (spec 2026-07-05-08 D1): a check job's next
// scheduled_at is derived from a deterministic phase rather than from
// "scheduled_at + period" (which drifts under lateness) or "now + period"
// (which lockstep-herds every late job onto the same claim-batch timestamp
// after a restart). The phase depends only on data every worker already has
// (the job's attached check), so it is reproducible across processes with no
// shared state and no schema change.
//
// jitter = hash(check.UID) mod basePeriod   — spreads different checks across
//
//	the base period instead of all ticking on the wall-clock minute boundary.
//
// phase  = jitter + i × spread                — region i fires i × spread after
//
//	region 0, staggering the regions across the period. Since spec
//	2026-07-20-05 every region runs at the FULL check period (jobPeriod ==
//	basePeriod), so the spread is the inter-region offset, not the whole base
//	period: it defaults to basePeriod / region_count (even coverage) and can be
//	overridden per check (checks.region_spread) down to 0 (all regions fire
//	together). Callers resolve it once via RegionSpread and pass it in, so the
//	reconcile, create, and worker paths all compute the identical phase.
//	(Before that spec, multi-region checks used a split jobPeriod of
//	basePeriod × region_count and a spread of exactly basePeriod.)
//
// next   = now stepped forward 1..jobPeriod whole seconds to the next t with
//
//	t.Unix() ≡ phase (mod jobPeriod). A call already inside the
//	phase-aligned second gets a full period, never the current second —
//	a run that just completed on its tick must not immediately re-fire.
//
// A late or missed run resumes at the next phase-aligned tick: no drift, no
// lockstep, self-healing after any outage length.

// JitterFor returns a deterministic, check-scoped offset in [0, basePeriod)
// derived from checkUID. Different checks get different jitter (spreading
// them across the base period instead of herding on the same tick);  the same
// check always gets the same jitter (stable across processes and restarts).
//
// basePeriod <= 0 returns 0 (no spreading possible).
func JitterFor(checkUID string, basePeriod time.Duration) time.Duration {
	if basePeriod <= 0 {
		return 0
	}

	h := fnv.New64a()
	_, _ = h.Write([]byte(checkUID)) // fnv.Write never errors

	return time.Duration(h.Sum64() % uint64(basePeriod))
}

// RegionIndex returns the index of region within a sorted copy of regions,
// so callers always agree on the same index regardless of the order regions
// was originally supplied in (reconcile and the worker's release path must
// compute the same index for the same region set). Returns 0 when region is
// nil, regions is empty, or region is not found in regions (stale job about
// to be reconciled away, or a no-region job) — these are the edge cases
// called out by spec 2026-07-05-08 D1, and 0 degrades to "jitter-only phase"
// rather than an error.
func RegionIndex(region *string, regions []string) int {
	if region == nil || len(regions) == 0 {
		return 0
	}

	sorted := make([]string, len(regions))
	copy(sorted, regions)
	sort.Strings(sorted)

	for i, r := range sorted {
		if r == *region {
			return i
		}
	}

	return 0
}

// RegionSpread resolves the inter-region offset applied between consecutive
// regions' phases (spec 2026-07-20-05). override is the check's optional
// region_spread column (nil = use the default). The default is
// basePeriod / n — even coverage across the period, so the org gets a global
// detection interval of period/n. n <= 1 or basePeriod <= 0 yields 0 (a single
// region / no-region job needs no spreading). The result is identical on every
// process that passes the same (basePeriod, n, override), which is what keeps
// the phase formula reproducible across the reconcile, create, and worker
// paths. The override is used verbatim — callers validate 0 <= override <
// basePeriod at write time; the modulo in NextAligned tolerates any value.
func RegionSpread(basePeriod time.Duration, n int, override *time.Duration) time.Duration {
	if basePeriod <= 0 || n <= 1 {
		return 0
	}

	if override != nil {
		return *override
	}

	return basePeriod / time.Duration(n)
}

// NextAligned returns now advanced by a whole number of seconds — at least 1,
// at most jobPeriod — to the next instant whose Unix second is congruent to
// this job's phase modulo jobPeriod (now's sub-second component is carried
// over). In particular, when now already sits inside the phase-aligned
// second, the result is a full jobPeriod later: a check that just fired on
// its tick must not re-fire within the same second. Callers comparing the
// result against their own earlier clock sample must allow for the gap
// between the two reads on top of the [1s, jobPeriod] guarantee. basePeriod is
// the check's period (used only to derive the jitter); jobPeriod is the actual
// period this job fires on — since spec 2026-07-20-05 that equals basePeriod
// for every region. spread is the inter-region offset (resolve it once via
// RegionSpread so all processes agree): region i's phase is jitter + i × spread
// modulo jobPeriod.
//
// basePeriod <= 0 or jobPeriod <= 0 falls back to now.Add(jobPeriod) — this
// should not happen in practice (reconcile never produces a zero period) but
// avoids a divide-by-zero / infinite-loop degenerate case.
func NextAligned(
	now time.Time,
	basePeriod time.Duration,
	jobPeriod time.Duration,
	checkUID string,
	region *string,
	regions []string,
	spread time.Duration,
) time.Time {
	return NextAlignedOffset(now, basePeriod, jobPeriod, checkUID, nil, region, regions, spread)
}

// PhaseJitter is the check-scoped base of the phase: the pinned offset the
// daily scheduling review wrote (spec 2026-12-08-01), folded into
// [0, basePeriod), or the hash jitter of checkUID when there is none. Every
// phase computation goes through it, so a moved check is seen at the same
// instant by reconcile, the worker release and the crawl path.
func PhaseJitter(checkUID string, basePeriod time.Duration, offset *time.Duration) time.Duration {
	if basePeriod <= 0 {
		return 0
	}

	if offset != nil {
		o := *offset % basePeriod
		if o < 0 {
			o += basePeriod
		}

		return o
	}

	return JitterFor(checkUID, basePeriod)
}

// NextAlignedOffset is NextAligned with the check's pinned phase offset
// (checks.phase_offset_seconds, nil = the hash jitter). Callers holding the
// check pass check.PhaseOffsetDuration().
func NextAlignedOffset(
	now time.Time,
	basePeriod time.Duration,
	jobPeriod time.Duration,
	checkUID string,
	offset *time.Duration,
	region *string,
	regions []string,
	spread time.Duration,
) time.Time {
	if basePeriod <= 0 || jobPeriod <= 0 {
		return now.Add(jobPeriod)
	}

	jitter := PhaseJitter(checkUID, basePeriod, offset)
	i := RegionIndex(region, regions)
	phase := (jitter + time.Duration(i)*spread) % jobPeriod

	periodSecs := int64(jobPeriod / time.Second)
	if periodSecs <= 0 {
		// Sub-second period: fall back to plain jitter-from-now, phase
		// alignment below the second is not meaningful here.
		return now.Add(jobPeriod)
	}

	phaseSecs := int64(phase / time.Second)
	nowSecs := now.Unix()

	// Smallest t > now with t ≡ phaseSecs (mod periodSecs).
	rem := nowSecs % periodSecs
	if rem < 0 {
		rem += periodSecs
	}

	delta := phaseSecs - rem
	if delta <= 0 {
		delta += periodSecs
	}

	next := now.Add(time.Duration(delta) * time.Second)
	// Guard against the rare boundary case where rounding to whole seconds
	// lands exactly on "now" (or before it, if now itself had a sub-second
	// component pushing nowSecs' remainder equal to phaseSecs): step forward
	// one more full period so callers always get a strictly-future tick.
	if !next.After(now) {
		next = next.Add(time.Duration(periodSecs) * time.Second)
	}

	return next
}
