package review

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func entry(uid string, period time.Duration, costMs float64, base int) *Entry {
	return &Entry{CheckUID: uid, Period: period, CostMs: costMs, Base: base, Movable: true}
}

func TestProfile(t *testing.T) {
	t.Parallel()

	t.Run("mixed periods and costs", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		entries := []*Entry{
			entry("a", time.Minute, 50, 5),       // 1 runner at 5, 65, ...
			entry("b", 5*time.Minute, 50, 5),     // collides with a at 5, 305, ...
			entry("c", time.Minute, 3000, 10),    // 3 s run, 1 runner per second
			entry("d", 30*time.Second, 100, 100), // phase 10 -> 10, 40, ...
		}
		prof := BuildProfile(entries)

		r.InDelta(2, prof[5], 1e-9)
		r.InDelta(1, prof[65], 1e-9)
		r.InDelta(2, prof[305], 1e-9)
		// c runs seconds 10..12, d fires at 10: load 2 at 10, 1 at 11-12.
		r.InDelta(2, prof[10], 1e-9)
		r.InDelta(1, prof[11], 1e-9)
		sec, peak := prof.Peak()
		r.InDelta(2, peak, 1e-9)
		r.GreaterOrEqual(sec, 0)
		r.Greater(prof.PeakRatio(), 1.0)
		r.Positive(prof.SecondsAbove(1.5))
		r.Positive(prof.Mean())
	})

	t.Run("empty profile", func(t *testing.T) {
		t.Parallel()
		prof := BuildProfile(nil)
		require.InDelta(t, 0, prof.PeakRatio(), 1e-9)
	})

	t.Run("weight and run seconds", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		e := entry("x", time.Minute, 8000, 0)
		r.Equal(8, e.RunSeconds())
		r.InDelta(8, e.Weight(), 1e-9)
		fast := entry("y", time.Minute, 10, 0)
		r.Equal(1, fast.RunSeconds())
		r.InDelta(1, fast.Weight(), 1e-9)
	})

	t.Run("phase wraps with shift and negative base", func(t *testing.T) {
		t.Parallel()
		e := &Entry{Period: time.Minute, Base: 50, Shift: 30}
		require.Equal(t, 20, e.Phase())
		bad := &Entry{}
		require.Equal(t, 0, bad.Phase())
		bad.forEachSecond(0, func(int, float64) { t.Fatal("no period, no fire") })
	})
}

func TestWindowAndBudget(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.Equal(6, Window(time.Minute))
	r.Equal(30, Window(10*time.Minute))
	r.Equal(30, Window(time.Hour))
	r.Equal(1, Window(10*time.Second))
	r.Equal(0, Budget(0, 0.02))
	r.Equal(2, Budget(100, 0.02))
	r.Equal(1, Budget(10, 0.02))
}

// herd builds n checks of one period all firing at second 0 plus a spread of
// background checks, so the peak is obvious.
func herd() []*Entry {
	const n = 20
	const period = time.Minute

	entries := make([]*Entry, 0, 50+n)

	for i := range 50 {
		entries = append(entries, entry(fmt.Sprintf("bg-%d", i), period, 50, (i*7)%int(period.Seconds())))
	}

	for i := range n {
		entries = append(entries, entry(fmt.Sprintf("herd-%d", i), period, 50, 0))
	}

	return entries
}

func TestSpreadRegionConverges(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	entries := herd()
	before := BuildProfile(entries)
	_, peakBefore := before.Peak()

	moves := SpreadRegion(MoverConfig{BudgetShare: 1, Now: time.Now()}, entries, nil, map[string]bool{})

	r.NotEmpty(moves)

	after := BuildProfile(entries)
	_, peakAfter := after.Peak()
	r.Less(peakAfter, peakBefore)

	for _, m := range moves {
		r.LessOrEqual(abs(m.Delta), Window(m.Period))
		r.NotZero(m.Delta)
		r.GreaterOrEqual(m.NewBase, 0)
		r.Less(m.NewBase, 60)
	}

	// A second run on the converged layout moves nothing new beyond the
	// cooldown-less budget: peak never grows.
	again := SpreadRegion(MoverConfig{BudgetShare: 1, Now: time.Now()}, entries, nil, map[string]bool{})
	_, peakAgain := BuildProfile(entries).Peak()
	r.LessOrEqual(peakAgain, peakAfter)
	_ = again
}

func abs(v int) int {
	if v < 0 {
		return -v
	}

	return v
}

func TestSpreadRegionRespectsBudgetCooldownAndExclusions(t *testing.T) {
	t.Parallel()

	now := time.Now()

	t.Run("budget", func(t *testing.T) {
		t.Parallel()
		entries := herd() // 70 checks -> budget 2 at 2 %
		moves := SpreadRegion(MoverConfig{Now: now}, entries, nil, map[string]bool{})
		require.LessOrEqual(t, len(moves), 2)
		require.NotEmpty(t, moves)
	})

	t.Run("cooldown", func(t *testing.T) {
		t.Parallel()
		entries := herd()
		recent := now.Add(-time.Hour)

		for _, e := range entries {
			e.MovedAt = &recent
		}

		require.Empty(t, SpreadRegion(MoverConfig{BudgetShare: 1, Now: now}, entries, nil, map[string]bool{}))

		old := now.Add(-8 * 24 * time.Hour)
		for _, e := range entries {
			e.MovedAt = &old
		}

		require.NotEmpty(t, SpreadRegion(MoverConfig{BudgetShare: 1, Now: now}, entries, nil, map[string]bool{}))
	})

	t.Run("excluded and already moved", func(t *testing.T) {
		t.Parallel()
		entries := herd()

		for _, e := range entries {
			e.Movable = false
		}

		require.Empty(t, SpreadRegion(MoverConfig{BudgetShare: 1, Now: now}, entries, nil, map[string]bool{}))

		entries = herd()
		movedAlready := map[string]bool{}

		for _, e := range entries {
			movedAlready[e.CheckUID] = true
		}

		require.Empty(t, SpreadRegion(MoverConfig{BudgetShare: 1, Now: now}, entries, nil, movedAlready))
	})

	t.Run("short period never moves and applies to other regions", func(t *testing.T) {
		t.Parallel()
		entries := []*Entry{entry("a", 10*time.Second, 50, 0)}
		other := &Entry{CheckUID: "herd-0", Period: time.Minute, Base: 0, Movable: true, Region: "eu"}
		all := herd()
		moves := SpreadRegion(MoverConfig{BudgetShare: 1, Now: now}, all, []*Entry{other}, map[string]bool{})
		require.NotEmpty(t, moves)

		for _, m := range moves {
			if m.CheckUID == "herd-0" {
				require.Equal(t, m.NewBase, other.Base)
			}
		}

		require.Empty(t, SpreadRegion(MoverConfig{Now: now}, entries, nil, map[string]bool{}))
		require.Equal(t, 0, Window(0))
	})
}

func TestSpreadRegionNoGainKeepsLayout(t *testing.T) {
	t.Parallel()

	// Two checks with a 1 s period window of 0 (10 s period -> window 1): both
	// at 0 in a 10 s period and nothing better within 1 s of... they can move,
	// but a fully packed layout (every second already busy) must not move.
	entries := make([]*Entry, 0, 10)
	for i := range 10 {
		entries = append(entries, entry(fmt.Sprintf("c%d", i), 10*time.Second, 50, i))
	}

	moves := SpreadRegion(MoverConfig{BudgetShare: 1, TargetFactor: 0.5, Now: time.Now()}, entries, nil, map[string]bool{})
	require.Empty(t, moves)
}

func TestMoverConfigDefaults(t *testing.T) {
	t.Parallel()
	c := MoverConfig{}.withDefaults()
	require.InDelta(t, DefaultTargetFactor, c.TargetFactor, 1e-9)
	require.InDelta(t, DefaultBudgetShare, c.BudgetShare, 1e-9)
	require.Equal(t, DefaultCooldown, c.Cooldown)
}

func TestMovedBefore(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	old, recent := time.Now().Add(-time.Hour), time.Now()
	never := &Entry{}
	a := &Entry{MovedAt: &old}
	b := &Entry{MovedAt: &recent}
	r.True(movedBefore(never, a))
	r.False(movedBefore(a, never))
	r.True(movedBefore(a, b))
	r.False(movedBefore(b, a))
	r.False(movedBefore(never, &Entry{}))
}

func ip(v int) *int { return &v }

func TestSize(t *testing.T) {
	t.Parallel()

	two := []WorkerCapacity{
		{PoolSize: ip(25), FastLaneReserved: ip(5), MaxPoolHint: ip(100)},
		{PoolSize: ip(25), FastLaneReserved: ip(5), MaxPoolHint: ip(100)},
	}

	tests := []struct {
		name    string
		in      SizingInput
		verdict Verdict
		check   func(*require.Assertions, Sizing)
	}{
		{"unknown capacity", SizingInput{Workers: []WorkerCapacity{{PoolSize: ip(25)}, {}}}, VerdictUnknown, nil},
		{"no worker", SizingInput{}, VerdictUnknown, nil},
		{"ok", SizingInput{Workers: two, PeakBusy: 15, DelayP95Ms: 100}, VerdictOK, nil},
		{
			"add by peak, pool can be raised",
			SizingInput{Workers: two, PeakBusy: 40},
			VerdictAdd,
			func(r *require.Assertions, s Sizing) {
				r.Equal(68, s.RecommendedPool) // ceil(40/0.7)=58 + 10
				r.Equal("raise_pool", s.Action)
				r.Equal(34, s.PoolPerWorker)
			},
		},
		{
			"add by delay",
			SizingInput{Workers: two, PeakBusy: 5, DelayP95Ms: 3000},
			VerdictAdd,
			func(r *require.Assertions, s Sizing) { r.Equal(51, s.RecommendedPool) },
		},
		{"add needs a worker when the host has no room", SizingInput{
			Workers:  []WorkerCapacity{{PoolSize: ip(25), FastLaneReserved: ip(5), MaxPoolHint: ip(26)}},
			PeakBusy: 40,
		}, VerdictAdd, func(r *require.Assertions, s Sizing) { r.Equal("add_worker", s.Action) }},
		{"add with no hint needs a worker", SizingInput{
			Workers: []WorkerCapacity{{PoolSize: ip(25), FastLaneReserved: ip(5)}}, PeakBusy: 40,
		}, VerdictAdd, func(r *require.Assertions, s Sizing) { r.Equal("add_worker", s.Action) }},
		{"remove", SizingInput{Workers: []WorkerCapacity{
			{PoolSize: ip(25), FastLaneReserved: ip(5)},
			{PoolSize: ip(25), FastLaneReserved: ip(5)},
			{PoolSize: ip(25), FastLaneReserved: ip(5)},
			{PoolSize: ip(25), FastLaneReserved: ip(5)},
		}, PeakBusy: 3, DelayP95Ms: 10}, VerdictRemove, func(r *require.Assertions, s Sizing) {
			r.Equal(2, s.RecommendedWorkers)
			r.Equal("remove_worker", s.Action)
		}},
		{"N+1 floor keeps two workers", SizingInput{Workers: two, PeakBusy: 2, DelayP95Ms: 10}, VerdictOK, nil},
		{"single worker is never removed", SizingInput{
			Workers: []WorkerCapacity{{PoolSize: ip(25)}}, PeakBusy: 1,
		}, VerdictOK, nil},
		{"low load but high delay is ok", SizingInput{Workers: two, PeakBusy: 1, DelayP95Ms: 1000}, VerdictOK, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Size(&tt.in)
			require.Equal(t, tt.verdict, got.Verdict, got.Reason)

			if tt.check != nil {
				tt.check(require.New(t), got)
			}
		})
	}
}

func TestVerdictGauge(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	for v, want := range map[Verdict]float64{VerdictAdd: 1, VerdictOK: 0, VerdictRemove: -1} {
		got, ok := v.Gauge()
		r.True(ok)
		r.InDelta(want, got, 1e-9)
	}

	_, ok := VerdictUnknown.Gauge()
	r.False(ok)
}

func TestAvgBusyAndPercentile(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.InDelta(1.5, AvgBusy([]*Entry{
		{Period: time.Minute, CostMs: 60000}, {Period: time.Minute, CostMs: 30000}, {},
	}), 1e-9)
	r.InDelta(0, Percentile(nil, 0.95), 1e-9)
	r.InDelta(10, Percentile([]float64{1, 10, 5}, 0.95), 1e-9)
	r.InDelta(1, Percentile([]float64{1, 10, 5}, 0), 1e-9)
}

func TestMaxPoolHint(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.Equal(0, MaxPoolHint(0, false))
	r.Equal(0, MaxPoolHint(-1, true))
	r.Equal(76, MaxPoolHint(2<<30, false))
	r.Equal(9, MaxPoolHint(2<<30, true))
	r.Equal(1, MaxPoolHint(1<<20, true))
}
