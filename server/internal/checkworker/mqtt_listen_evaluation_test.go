package checkworker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// listenNow is the fixed "now" of the verdict tests.
func listenNow() time.Time { return time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC) }

const (
	listenPeriod = 15 * time.Minute
	brokerPeriod = time.Minute
)

// brokerRow is a result of the broker check, age ago, in a region.
func brokerRow(region string, status checkerdef.Status, age time.Duration, listeningFor time.Duration) *models.Result {
	code := int(status)
	row := &models.Result{
		PeriodStart: listenNow().Add(-age),
		Region:      &region,
		Status:      &code,
		Output:      models.JSONMap{},
	}

	if listeningFor > 0 {
		since := listenNow().Add(-listeningFor).Format(time.RFC3339Nano)
		row.Output[checkerdef.OutputKeyConnectedSince] = since
		row.Output[checkerdef.OutputKeyListeningSince] = since
	}

	return row
}

func listening(rows ...*models.Result) *backend.BrokerCoverage {
	return &backend.BrokerCoverage{
		Name: "plant-broker", Enabled: true, Shares: true, Period: brokerPeriod, Latest: rows,
	}
}

// signalRow is a signal row whose message was received age ago.
func signalRow(status checkerdef.Status, age time.Duration) *models.Result {
	code := int(status)
	received := listenNow().Add(-age)

	return &models.Result{
		UID: "signal-1",
		// Written when the broker check's run ended, after the message.
		PeriodStart: received.Add(30 * time.Second),
		Status:      &code,
		Output: models.JSONMap{
			checkerdef.OutputKeyReceivedAt: received.Format(time.RFC3339Nano),
		},
	}
}

func TestMQTTListenEvaluation(t *testing.T) {
	t.Parallel()

	lastRun := listenNow().Add(-3 * time.Hour)

	tests := []struct {
		name       string
		signal     *models.Result
		coverage   *backend.BrokerCoverage
		wantStatus checkerdef.Status
		wantMsg    string
		notHeard   bool // the "Not listening" marker
	}{
		{
			name:       "a message within the period",
			signal:     signalRow(checkerdef.StatusUp, 5*time.Minute),
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 20*time.Second, time.Hour)),
			wantStatus: checkerdef.StatusUp,
			wantMsg:    "Message on time",
		},
		{
			name:       "a recent message stands even when nobody listens any more",
			signal:     signalRow(checkerdef.StatusUp, 5*time.Minute),
			coverage:   listening(brokerRow("eu", checkerdef.StatusDown, 20*time.Second, 0)),
			wantStatus: checkerdef.StatusUp,
			wantMsg:    "Message on time",
		},
		{
			name:       "the last message failed its assertions",
			signal:     signalRow(checkerdef.StatusDown, 5*time.Minute),
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 20*time.Second, time.Hour)),
			wantStatus: checkerdef.StatusDown,
			wantMsg:    "Last message failed its assertions",
		},
		{
			name:       "silent for longer than the period while somebody listened",
			signal:     signalRow(checkerdef.StatusUp, 40*time.Minute),
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 20*time.Second, 2*time.Hour)),
			wantStatus: checkerdef.StatusDown,
			wantMsg:    "No message on sensors/a/state for 40m0s",
		},
		{
			name:       "never a message, and listening for longer than the period",
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 20*time.Second, time.Hour)),
			wantStatus: checkerdef.StatusDown,
			wantMsg:    "No message on sensors/a/state for 1h0m0s",
		},
		{
			name:       "a message one broker period late may not be on record yet",
			signal:     signalRow(checkerdef.StatusUp, listenPeriod+30*time.Second),
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 20*time.Second, 2*time.Hour)),
			wantStatus: checkerdef.StatusUp,
			wantMsg:    "Listening on sensors/a/state",
		},
		{
			// The restart during quiet time: the last message is old, but
			// nobody was listening until five minutes ago.
			name:       "silence is counted from when the connection started listening",
			signal:     signalRow(checkerdef.StatusUp, 3*time.Hour),
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 20*time.Second, 5*time.Minute)),
			wantStatus: checkerdef.StatusUp,
			wantMsg:    "Listening on sensors/a/state",
		},
		{
			name:   "with two regions, the one listening the longest counts",
			signal: signalRow(checkerdef.StatusUp, 3*time.Hour),
			coverage: listening(
				brokerRow("eu", checkerdef.StatusUp, 20*time.Second, 5*time.Minute),
				brokerRow("us", checkerdef.StatusUp, 40*time.Second, time.Hour),
			),
			wantStatus: checkerdef.StatusDown,
			wantMsg:    "No message on sensors/a/state for 1h0m0s",
		},
		{
			name:   "a region that is down does not hide the one that listens",
			signal: signalRow(checkerdef.StatusUp, 3*time.Hour),
			coverage: listening(
				brokerRow("eu", checkerdef.StatusDown, 20*time.Second, 0),
				brokerRow("us", checkerdef.StatusUp, 40*time.Second, 5*time.Minute),
			),
			wantStatus: checkerdef.StatusUp,
			wantMsg:    "Listening on sensors/a/state",
		},
		{
			name:       "broker check down: not listening, never down",
			signal:     signalRow(checkerdef.StatusUp, 3*time.Hour),
			coverage:   listening(brokerRow("eu", checkerdef.StatusDown, 20*time.Second, 0)),
			wantStatus: checkerdef.StatusError,
			wantMsg:    "Not listening: broker check plant-broker is down",
			notHeard:   true,
		},
		{
			name:       "the broker check's last up result is too old to stand",
			signal:     signalRow(checkerdef.StatusUp, 3*time.Hour),
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 5*time.Minute, 2*time.Hour)),
			wantStatus: checkerdef.StatusError,
			wantMsg:    "Not listening: broker check plant-broker has not run yet",
			notHeard:   true,
		},
		{
			name:   "broker check stopped running",
			signal: signalRow(checkerdef.StatusUp, 4*time.Hour),
			coverage: &backend.BrokerCoverage{
				Name: "plant-broker", Enabled: true, Shares: true, Period: brokerPeriod, LastResultAt: &lastRun,
			},
			wantStatus: checkerdef.StatusError,
			wantMsg:    "Not listening: broker check plant-broker has not run since 11:00 UTC",
			notHeard:   true,
		},
		{
			name:       "broker check paused",
			coverage:   &backend.BrokerCoverage{Name: "plant-broker", Shares: true, Period: brokerPeriod},
			wantStatus: checkerdef.StatusError,
			wantMsg:    "Not listening: broker check plant-broker is paused",
			notHeard:   true,
		},
		{
			name:       "broker check no longer shares its connection",
			coverage:   &backend.BrokerCoverage{Name: "plant-broker", Enabled: true, Period: brokerPeriod},
			wantStatus: checkerdef.StatusError,
			wantMsg:    "Not listening: broker check plant-broker no longer shares its connection",
			notHeard:   true,
		},
		{
			name:       "broker check deleted",
			wantStatus: checkerdef.StatusError,
			wantMsg:    "Not listening: its broker check no longer exists",
			notHeard:   true,
		},
		{
			// A run on a connection of its own (no kept connection) heard
			// nothing between runs.
			name:       "broker check up without a kept connection",
			coverage:   listening(brokerRow("eu", checkerdef.StatusUp, 20*time.Second, 0)),
			wantStatus: checkerdef.StatusError,
			wantMsg:    "Not listening: broker check plant-broker did not keep its connection on its last run",
			notHeard:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)

			status, output := mqttListenEvaluation(&mqttListenInput{
				topic:          "sensors/a/state",
				brokerCheckUID: "broker-uid",
				period:         listenPeriod,
				lastSignal:     tt.signal,
				coverage:       tt.coverage,
				now:            listenNow(),
			})

			r.Equal(tt.wantStatus, status)
			r.Equal(tt.wantMsg, output[outputKeyMessage])
			r.Equal(true, output[outputKeyEvaluation], "an evaluation row says it is one")
			r.Equal("broker-uid", output[outputKeyBrokerCheckUID])

			if tt.notHeard {
				r.Equal(true, output[checkerdef.OutputKeyBrokerCheckFailed])
			} else {
				r.NotContains(output, checkerdef.OutputKeyBrokerCheckFailed)
			}

			if tt.signal != nil {
				r.Equal("signal-1", output[outputKeyLastSignalResultUID])
			}
		})
	}
}

// The time a signal row was written is not when its message arrived: silence
// is measured from the message.
func TestSignalReceivedAt(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	row := signalRow(checkerdef.StatusUp, 10*time.Minute)
	r.Equal(listenNow().Add(-10*time.Minute), signalReceivedAt(row))

	delete(row.Output, checkerdef.OutputKeyReceivedAt)
	r.Equal(row.PeriodStart, signalReceivedAt(row), "a row without the time falls back to its own")
}

// TestScanBrokerCoverageReadsRawBrokerStatus: an inverted broker check stores
// its kept connection as down (original_status up); coverage must follow the
// raw verdict, not the flipped stored status (issue #1732 review).
func TestScanBrokerCoverageReadsRawBrokerStatus(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	// Inverted broker: raw up stored as down, stamped by resultinvert.
	invertedUp := brokerRow("eu", checkerdef.StatusDown, 20*time.Second, time.Hour)
	invertedUp.Output["inverted"] = true
	invertedUp.Output["original_status"] = "up"

	scan := scanBrokerCoverage(listening(invertedUp), listenNow())
	r.True(scan.ran)
	r.True(scan.wasUp)
	r.True(scan.covering)
	r.Equal(listenNow().Add(-time.Hour), scan.since)

	// Positive control: a plain down broker row is not covering.
	plainDown := brokerRow("eu", checkerdef.StatusDown, 20*time.Second, time.Hour)
	scan = scanBrokerCoverage(listening(plainDown), listenNow())
	r.True(scan.ran)
	r.False(scan.wasUp)
	r.False(scan.covering)

	// Inverted broker whose raw verdict is down (stored up): not covering either.
	invertedDown := brokerRow("eu", checkerdef.StatusUp, 20*time.Second, time.Hour)
	invertedDown.Output["inverted"] = true
	invertedDown.Output["original_status"] = "down"
	scan = scanBrokerCoverage(listening(invertedDown), listenNow())
	r.True(scan.ran)
	r.False(scan.wasUp)
	r.False(scan.covering)
}
