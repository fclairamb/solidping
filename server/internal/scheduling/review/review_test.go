package review_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

func ptr[T any](v T) *T { return &v }

// pings builds n 60 s single-region checks, all on the given jitter.
func pings(n, jitter int, region string) []review.CheckInput {
	out := make([]review.CheckInput, 0, n)
	for i := range n {
		out = append(out, review.CheckInput{
			UID:           fmt.Sprintf("c%03d", i),
			PeriodSeconds: 60,
			Jitter:        jitter,
			Movable:       true,
			Jobs:          []review.JobInput{{Region: region, CostMs: 50}},
		})
	}

	return out
}

func TestProfile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		period int
		phase  int
		cost   float64
		want   map[int]float64
		sum    float64
	}{
		{
			name: "ping every minute", period: 60, phase: 5, cost: 50,
			want: map[int]float64{5: 1, 65: 1, 3545: 1}, sum: 60,
		},
		{
			name: "slow check spans seconds", period: 60, phase: 0, cost: 2500,
			want: map[int]float64{0: 1, 1: 1, 2: 0.5, 3: 0}, sum: 150,
		},
		{
			name: "daily check weighs its share", period: 86400, phase: 7205, cost: 100,
			want: map[int]float64{5: 3600.0 / 86400}, sum: 3600.0 / 86400,
		},
		{
			name: "wraps around the window", period: 3600, phase: 3599, cost: 2000,
			want: map[int]float64{3599: 1, 0: 1}, sum: 2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			p := review.NewProfile()
			p.AddJob(tc.period, tc.phase, tc.cost, 1)

			for s, v := range tc.want {
				r.InDelta(v, p[s], 1e-9, "second %d", s)
			}

			sum := 0.0
			for _, v := range p {
				sum += v
			}

			r.InDelta(tc.sum, sum, 1e-9)

			p.AddJob(tc.period, tc.phase, tc.cost, -1)

			for _, v := range p {
				r.InDelta(0, v, 1e-9)
			}
		})
	}
}

func TestSpreadMovesCrowdedChecksWithinTheirWindow(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// 120 pings: 60 spread one per second, 60 more all on second 10.
	checks := pings(60, 10, "eu")
	for i := range 60 {
		checks = append(checks, review.CheckInput{
			UID: fmt.Sprintf("s%03d", i), PeriodSeconds: 60, Jitter: i, Movable: true,
			Jobs: []review.JobInput{{Region: "eu", CostMs: 50}},
		})
	}

	plan := review.Spread(checks, review.Params{PeakRatio: 1.5, MaxMoves: 100})

	r.False(plan.Dropped)
	r.NotEmpty(plan.Moves)
	r.Less(plan.After["eu"].Peak, plan.Before["eu"].Peak)
	r.Less(plan.After["eu"].Excess, plan.Before["eu"].Excess)

	seen := map[string]bool{}

	for _, m := range plan.Moves {
		r.False(seen[m.CheckUID], "a check moves at most once")
		seen[m.CheckUID] = true
		r.LessOrEqual(abs(m.Delta), review.MaxShift(60))
		r.Equal(((m.From+m.Delta)%60+60)%60, m.To)
	}
}

func TestSpreadRespectsTheBudget(t *testing.T) {
	t.Parallel()

	plan := review.Spread(pings(50, 0, "eu"), review.Params{PeakRatio: 1.5, MaxMoves: 3})
	require.Len(t, plan.Moves, 3)
}

func TestSpreadNeverMovesUnmovableChecks(t *testing.T) {
	t.Parallel()

	checks := pings(30, 0, "eu")
	for i := range checks {
		checks[i].Movable = false
	}

	plan := review.Spread(checks, review.Params{PeakRatio: 1.5, MaxMoves: 10})
	require.Empty(t, plan.Moves)
}

func TestSpreadLeavesAnEvenLayoutAlone(t *testing.T) {
	t.Parallel()

	checks := make([]review.CheckInput, 0, 120)
	for i := range 120 {
		checks = append(checks, review.CheckInput{
			UID: fmt.Sprintf("c%03d", i), PeriodSeconds: 60, Jitter: i % 60, Movable: true,
			Jobs: []review.JobInput{{Region: "eu", CostMs: 50}},
		})
	}

	plan := review.Spread(checks, review.Params{PeakRatio: 1.5, MaxMoves: 10})
	require.Empty(t, plan.Moves)
	require.NotNil(t, plan.Moves)
}

func TestSpreadMovesEveryRegionOfACheckTogether(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// Two-region checks with a 30 s spread, all on jitter 0: both regions
	// are crowded at 0 and 30.
	checks := make([]review.CheckInput, 0, 20)
	for i := range 20 {
		checks = append(checks, review.CheckInput{
			UID: fmt.Sprintf("c%03d", i), PeriodSeconds: 60, Movable: true,
			Jobs: []review.JobInput{{Region: "eu", CostMs: 50}, {Region: "us", Shift: 30, CostMs: 50}},
		})
	}

	plan := review.Spread(checks, review.Params{PeakRatio: 1.5, MaxMoves: 20})
	r.NotEmpty(plan.Moves)
	r.Less(plan.After["eu"].Peak, plan.Before["eu"].Peak)
	r.Less(plan.After["us"].Peak, plan.Before["us"].Peak)

	// Applying the moves to the inputs gives the After profile for both
	// regions: the shift was applied to every job of each moved check.
	moved := map[string]int{}
	for _, m := range plan.Moves {
		moved[m.CheckUID] = m.To
	}

	for i := range checks {
		if to, ok := moved[checks[i].UID]; ok {
			checks[i].Jitter = to
		}
	}

	profiles := review.BuildProfiles(checks)
	r.InDelta(plan.After["eu"].Peak, profiles["eu"].Stats(1.5).Peak, 1e-9)
	r.InDelta(plan.After["us"].Peak, profiles["us"].Stats(1.5).Peak, 1e-9)
}

func TestSpreadIsDeterministic(t *testing.T) {
	t.Parallel()

	a := review.Spread(pings(40, 7, "eu"), review.Params{PeakRatio: 1.5, MaxMoves: 10})
	b := review.Spread(pings(40, 7, "eu"), review.Params{PeakRatio: 1.5, MaxMoves: 10})
	require.Equal(t, a.Moves, b.Moves)
}

func TestMaxShiftAndBudget(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal(0, review.MaxShift(5))
	r.Equal(1, review.MaxShift(10))
	r.Equal(6, review.MaxShift(60))
	r.Equal(30, review.MaxShift(300))
	r.Equal(30, review.MaxShift(86400))

	r.Equal(0, review.MaxMovesFor(0, 2))
	r.Equal(1, review.MaxMovesFor(10, 2))
	r.Equal(20, review.MaxMovesFor(1000, 2))
	r.Equal(20, review.MaxMovesFor(1000, 0))
}

func TestMaxPoolHint(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Nil(review.MaxPoolHint(0, false))
	r.Nil(review.MaxPoolHint(1<<30, false))
	r.Equal(96, *review.MaxPoolHint(1<<30, true))
	r.Equal(1, *review.MaxPoolHint(128<<20, true))
	r.Equal(1000, *review.MaxPoolHint(64<<30, true))
}

func sizingFor(peakPings int, delayMs float64, workers ...review.WorkerCapacity) review.RegionSizing {
	checks := pings(peakPings, 0, "eu")
	for i := range checks {
		checks[i].Jobs[0].DelayMs = delayMs
	}

	out := review.Size(checks, review.BuildProfiles(checks), workers)

	return out[0]
}

func TestSize(t *testing.T) {
	t.Parallel()

	eu := func(pool int, hint *int) review.WorkerCapacity {
		return review.WorkerCapacity{Region: "eu", PoolSize: &pool, FastLaneReserved: ptr(5), MaxPoolHint: hint}
	}

	tests := []struct {
		name    string
		peak    int
		delayMs float64
		workers []review.WorkerCapacity
		verdict review.Verdict
		advice  string
		code    review.AdviceCode
	}{
		{name: "no worker", code: review.AdviceNoWorker, peak: 10, verdict: review.VerdictUnknown},
		{
			name: "unreported pool", code: review.AdvicePoolUnreported, peak: 10,
			workers: []review.WorkerCapacity{eu(25, nil), {Region: "eu"}}, verdict: review.VerdictUnknown,
		},
		{
			name: "fits, pool over twice the need", code: review.AdviceLowerPool, peak: 1,
			workers: []review.WorkerCapacity{eu(25, nil)}, verdict: review.VerdictOK,
		},
		{
			name: "fits", code: review.AdviceOK, peak: 10,
			workers: []review.WorkerCapacity{eu(25, nil)}, verdict: review.VerdictOK,
		},
		{
			name: "peak over 70 % of the usable runners, memory to spare", code: review.AdviceRaisePool, peak: 20,
			workers: []review.WorkerCapacity{eu(25, ptr(100))}, verdict: review.VerdictAdd,
			advice: "raise SP_SERVER_CHECK_WORKER_NB",
		},
		{
			name: "peak over 70 %, no memory to spare", code: review.AdviceAddWorker, peak: 20,
			workers: []review.WorkerCapacity{eu(25, ptr(25))}, verdict: review.VerdictAdd, advice: "add a worker",
		},
		{
			// A high start delay with a pool far below 70 % is not a reason
			// to add runners: only the peak is.
			name: "start delay high, peak low", code: review.AdviceOK, peak: 5, delayMs: 3000,
			workers: []review.WorkerCapacity{eu(25, nil)}, verdict: review.VerdictOK,
		},
		{
			name: "oversized, N+1 holds", code: review.AdviceRemoveWorker, peak: 3,
			workers: []review.WorkerCapacity{eu(25, nil), eu(25, nil)}, verdict: review.VerdictRemove,
		},
		{
			name: "oversized but a single worker", code: review.AdviceLowerPool, peak: 1,
			workers: []review.WorkerCapacity{eu(100, nil)}, verdict: review.VerdictOK,
		},
		{
			name: "low use but losing a worker breaks N+1", code: review.AdviceOK, peak: 3,
			workers: []review.WorkerCapacity{eu(8, nil), eu(8, nil)}, verdict: review.VerdictOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			rs := sizingFor(tc.peak, tc.delayMs, tc.workers...)
			r.Equal(tc.verdict, rs.Verdict, rs.Advice)
			r.Contains(rs.Advice, tc.advice)
			r.Equal(tc.code, rs.AdviceCode)

			switch rs.AdviceCode {
			case review.AdviceRaisePool:
				r.Positive(rs.PoolPerWorker)
			case review.AdviceLowerPool:
				r.Less(rs.PoolPerWorker, rs.Capacity)
				r.Greater(rs.PoolPerWorker, rs.FastLaneReserved)
			case review.AdviceRemoveWorker:
				r.Equal(25, rs.CapacityWithoutLargest)
				r.Positive(rs.NeededWithoutLargest)
			case review.AdviceNoWorker, review.AdvicePoolUnreported, review.AdviceAddWorker, review.AdviceOK:
				r.Zero(rs.PoolPerWorker)
				r.Zero(rs.CapacityWithoutLargest)
			}
		})
	}
}

func TestSizeServesRegionsByPrefixAndKeepsPrivateApart(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	checks := append(pings(5, 0, "eu"), pings(5, 0, "@lab")...)
	workers := []review.WorkerCapacity{
		{Region: "eu-fr-paris", PoolSize: ptr(25), FastLaneReserved: ptr(5)},
		{Region: "@lab"},
	}

	out := review.Size(checks, review.BuildProfiles(checks), workers)
	r.Len(out, 2)
	r.Equal("@lab", out[0].Region)
	r.Equal(review.VerdictUnknown, out[0].Verdict)
	r.Equal("eu", out[1].Region)
	r.Equal(1, out[1].Workers)
	r.Equal(25, out[1].Capacity)
	r.Equal(review.VerdictOK, out[1].Verdict)
}

func TestSizeAverageIsLittlesLaw(t *testing.T) {
	t.Parallel()

	checks := []review.CheckInput{{
		UID: "a", PeriodSeconds: 60, Jobs: []review.JobInput{{Region: "eu", CostMs: 6000}},
	}}
	out := review.Size(checks, review.BuildProfiles(checks), nil)
	require.InDelta(t, 0.1, out[0].AvgBusy, 1e-9)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}

	return v
}

func TestProfileBusiestAndMinutePeaks(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	p := review.NewProfile()
	p[10] = 3
	p[70] = 5
	p[71] = 3
	p[3599] = 1.234

	r.Equal([]review.SecondLoad{{Second: 70, Load: 5}, {Second: 10, Load: 3}}, p.Busiest(2))
	r.Equal([]review.SecondLoad{
		{Second: 70, Load: 5}, {Second: 10, Load: 3}, {Second: 71, Load: 3}, {Second: 3599, Load: 1.23},
	}, p.Busiest(10), "ties keep the earliest second first, empty seconds are left out")
	r.Empty(review.NewProfile().Busiest(5))

	peaks := p.MinutePeaks()
	r.Len(peaks, 60)
	r.InDelta(3.0, peaks[0], 1e-9)
	r.InDelta(5.0, peaks[1], 1e-9)
	r.InDelta(1.23, peaks[59], 1e-9)
	r.Zero(peaks[2])
}

func TestSizeReportsTheLoadShape(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	rs := sizingFor(10, 0)
	r.Len(rs.MinutePeaks, 60)
	r.NotEmpty(rs.BusiestSeconds)
	r.LessOrEqual(len(rs.BusiestSeconds), review.BusiestSecondsCount)
	r.InDelta(rs.PeakBusy, rs.BusiestSeconds[0].Load, 0.01)
}
