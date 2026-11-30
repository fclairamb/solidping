package email

import (
	"log/slog"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

// sendTimes reserves count tokens concurrently at the fake instant now and
// returns when each send would start.
func sendTimes(t *testing.T, p *sendPacer, now time.Time, perSecond, count int) []time.Time {
	t.Helper()

	var (
		mu    sync.Mutex
		times []time.Time
		wg    sync.WaitGroup
	)

	for range count {
		wg.Go(func() {
			delay, _, err := p.reserve(now, perSecond)
			if err != nil {
				return
			}

			mu.Lock()
			times = append(times, now.Add(delay))
			mu.Unlock()
		})
	}

	wg.Wait()
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })

	return times
}

// TestSendPacer_NeverAboveRate: a batch of concurrent sends at a rate of N/s
// never has more than N sends in any one-second window.
func TestSendPacer_NeverAboveRate(t *testing.T) {
	t.Parallel()

	for _, perSecond := range []int{1, 3, 5} {
		p := newSendPacer(time.Hour)
		now := time.Unix(1_700_000_000, 0)

		times := sendTimes(t, p, now, perSecond, 40)
		require.Len(t, times, 40)

		for i := range times {
			inWindow := 0

			for j := i; j < len(times) && times[j].Sub(times[i]) < time.Second; j++ {
				inWindow++
			}

			require.LessOrEqual(t, inWindow, perSecond, "rate %d/s: window starting at send %d", perSecond, i)
		}

		// And the whole batch goes out at the configured pace, not slower.
		span := times[len(times)-1].Sub(times[0])
		want := time.Duration(float64(len(times)-1) / float64(perSecond) * float64(time.Second))
		require.InDelta(t, want.Seconds(), span.Seconds(), 0.01)
	}
}

// TestSendPacer_DefersPastMaxWait: a send that would wait longer than the
// bound is refused with ErrSendDeferred and gives its token back.
func TestSendPacer_DefersPastMaxWait(t *testing.T) {
	t.Parallel()

	p := newSendPacer(5 * time.Second)
	now := time.Unix(1_700_000_000, 0)

	for want := range 6 {
		delay, _, err := p.reserve(now, 1)
		require.NoError(t, err)
		require.Equal(t, time.Duration(want)*time.Second, delay)
	}

	for range 3 {
		_, _, err := p.reserve(now, 1)
		require.ErrorIs(t, err, ErrSendDeferred, "deferred sends must not use tokens")
	}

	delay, _, err := p.reserve(now.Add(time.Second), 1)
	require.NoError(t, err)
	require.Equal(t, 5*time.Second, delay)
}

func TestSendPacer_Unlimited(t *testing.T) {
	t.Parallel()

	p := newSendPacer(0)
	now := time.Unix(1_700_000_000, 0)

	for range 100 {
		delay, _, err := p.reserve(now, 0)
		require.NoError(t, err)
		require.Zero(t, delay)
	}
}

// TestSendPacer_RateChangeApplies: a saved setting changes the pace from the
// next send.
func TestSendPacer_RateChangeApplies(t *testing.T) {
	t.Parallel()

	p := newSendPacer(time.Hour)
	now := time.Unix(1_700_000_000, 0)

	_, _, err := p.reserve(now, 1)
	require.NoError(t, err)

	later := now.Add(time.Second)
	_, _, err = p.reserve(later, 10)
	require.NoError(t, err)

	delay, _, err := p.reserve(later, 10)
	require.NoError(t, err)
	require.Equal(t, 100*time.Millisecond, delay)
}

// TestSend_DeferredBeforeDialing: when the shared pacer has no token in time,
// Send returns ErrSendDeferred without opening a connection.
//
//nolint:paralleltest // swaps the process-wide pacer
func TestSend_DeferredBeforeDialing(t *testing.T) {
	saved := sendRate
	t.Cleanup(func() { sendRate = saved })

	sendRate = newSendPacer(0)
	_, _, err := sendRate.reserve(time.Now(), 1)
	require.NoError(t, err)

	sender := NewSender(&config.EmailConfig{
		Enabled:           true,
		Host:              "127.0.0.1",
		Port:              1, // never dialed
		From:              "noreply@acme.test",
		MaxSendsPerSecond: 1,
	}, slog.New(slog.DiscardHandler))

	_, err = sender.Send(t.Context(), &Message{
		Recipients: Recipients{To: []string{"a@acme.test"}},
		Subject:    "s",
		Text:       "t",
	})
	require.ErrorIs(t, err, ErrSendDeferred)
}
