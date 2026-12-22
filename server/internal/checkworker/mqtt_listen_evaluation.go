package checkworker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/resultinvert"
)

// Output keys of an `mqtt-listen` evaluation row (spec 2026-12-13-07).
const (
	outputKeyListenTopic     = "topic"
	outputKeyBrokerCheckUID  = "brokerCheckUid"
	outputKeyListeningSince  = "listeningSince"
	outputKeySilentFor       = "silentFor"
	listenConfigKeyTopic     = "topic"
	listenMessageOnTime      = "Message on time"
	listenMessageFailed      = "Last message failed its assertions"
	listenNotListeningPrefix = "Not listening: "
)

// errMQTTListenNotEvaluable is returned when an `mqtt-listen` job reaches a
// backend with no database access. Only the jobs node can tell whether the
// broker check was listening.
var errMQTTListenNotEvaluable = errors.New(
	"mqtt-listen checks are evaluated by the jobs node, not by a check worker or agent")

// mqttListenVerdict evaluates a check that listens through a broker check. It
// is dispatched from passiveVerdict by check type, like the private-location
// monitor.
//
// The verdict has one more input than a heartbeat's: whether anybody was
// listening. A device is silent only if a connection was there to hear it, so
// silence is counted from the later of the last message and the moment the
// broker check started listening, and a check nobody listens for is `error`
// ("Not listening"), never `down`.
func mqttListenVerdict(
	ctx context.Context, workerBackend backend.WorkerBackend, checkJob *models.CheckJob, now time.Time,
) (checkerdef.Status, map[string]any, bool, error) {
	reader, ok := workerBackend.(backend.BrokerCoverageReader)
	if !ok {
		return 0, nil, false, errMQTTListenNotEvaluable
	}

	lastSignals, err := workerBackend.LastSignals(ctx, checkJob.OrganizationUID, []string{checkJob.CheckUID})
	if err != nil {
		return 0, nil, false, fmt.Errorf("failed to get last signal: %w", err)
	}

	lastSignal := lastSignals[checkJob.CheckUID]
	period := time.Duration(checkJob.Period)

	// A check that never heard anything gets the grace every passive check
	// gets: its device may be deployed after it.
	if inFirstSignalGrace(checkJob.Check, lastSignal, period, now) {
		return 0, nil, true, nil
	}

	brokerCheckUID := checkerdef.BrokerCheckUIDFromConfig(checkJob.Config)

	coverage, err := reader.BrokerCoverage(ctx, checkJob.OrganizationUID, brokerCheckUID, now)
	if err != nil {
		return 0, nil, false, fmt.Errorf("failed to read the broker check: %w", err)
	}

	topic, _ := checkJob.Config[listenConfigKeyTopic].(string)

	status, output := mqttListenEvaluation(&mqttListenInput{
		topic:          topic,
		brokerCheckUID: brokerCheckUID,
		period:         period,
		lastSignal:     lastSignal,
		coverage:       coverage,
		now:            now,
	})

	return status, output, false, nil
}

type mqttListenInput struct {
	topic          string
	brokerCheckUID string
	period         time.Duration
	lastSignal     *models.Result
	// coverage is nil when the broker check no longer exists.
	coverage *backend.BrokerCoverage
	now      time.Time
}

// mqttListenEvaluation is the verdict table of spec 2026-12-13-07 §7, a pure
// function of the last signal and of the broker check's recent results.
//
//   - an accepted message within the period          -> Up    "Message on time"
//   - the last message, within the period, failed    -> Down  "Last message failed its assertions"
//   - listening, and silent for longer than allowed  -> Down  "No message on <topic> for <duration>"
//   - listening for less than that                   -> Up    "Listening on <topic>"
//   - nobody listening                               -> Error "Not listening: …"
//
// "Allowed" is the check's period plus one period of the broker check: a
// message is recorded when the broker check's next run ends, so one that
// arrived just before this evaluation may not be on record yet.
func mqttListenEvaluation(input *mqttListenInput) (checkerdef.Status, map[string]any) {
	output := map[string]any{
		outputKeyEvaluation:     true,
		outputKeyListenTopic:    input.topic,
		outputKeyBrokerCheckUID: input.brokerCheckUID,
	}

	var signalAt time.Time

	if input.lastSignal != nil && input.lastSignal.Status != nil {
		// Raw verdict of the signal (issue #1732): an inverted listening
		// check's stored row is already flipped; RawStatus undoes that so the
		// evaluation reads the raw signal and its own verdict is inverted only
		// once, at its own save site.
		rawStatus := checkerdef.Status(resultinvert.RawStatus(input.lastSignal))

		signalAt = signalReceivedAt(input.lastSignal)
		output[outputKeyLastSignalAt] = signalAt.UTC().Format(time.RFC3339)
		output[outputKeyLastSignalResultUID] = input.lastSignal.UID

		if input.now.Sub(signalAt) <= input.period {
			if rawStatus == checkerdef.StatusUp {
				output[outputKeyMessage] = listenMessageOnTime

				return checkerdef.StatusUp, output
			}

			output[outputKeyMessage] = listenMessageFailed

			return checkerdef.StatusDown, output
		}
	}

	listeningSince, reason := brokerListeningSince(input.coverage, input.now)
	if reason != "" {
		output[outputKeyMessage] = listenNotListeningPrefix + reason
		output[checkerdef.OutputKeyBrokerCheckFailed] = true

		return checkerdef.StatusError, output
	}

	output[outputKeyListeningSince] = listeningSince.UTC().Format(time.RFC3339)

	silentSince := listeningSince
	if signalAt.After(silentSince) {
		silentSince = signalAt
	}

	silence := input.now.Sub(silentSince)
	if silence <= input.period+input.coverage.Period {
		output[outputKeyMessage] = "Listening on " + input.topic

		return checkerdef.StatusUp, output
	}

	output[outputKeySilentFor] = silence.Round(time.Second).String()
	output[outputKeyMessage] = fmt.Sprintf("No message on %s for %s", input.topic, silence.Round(time.Second))

	return checkerdef.StatusDown, output
}

// signalReceivedAt is when the message behind a signal row was received: the
// row is written when the broker check's run ends, the message came before.
func signalReceivedAt(signal *models.Result) time.Time {
	if raw, ok := signal.Output[checkerdef.OutputKeyReceivedAt].(string); ok {
		if received, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return received
		}
	}

	return signal.PeriodStart
}

// brokerListeningSince returns since when the broker check listens for its
// checks, or why it does not. With several regions the check is covered since
// the earliest of them started: a message sent after that was heard there.
func brokerListeningSince(coverage *backend.BrokerCoverage, now time.Time) (time.Time, string) {
	switch {
	case coverage == nil:
		return time.Time{}, "its broker check no longer exists"
	case !coverage.Enabled:
		return time.Time{}, "broker check " + coverage.Name + " is paused"
	case !coverage.Shares:
		return time.Time{}, "broker check " + coverage.Name + " no longer shares its connection"
	}

	scan := scanBrokerCoverage(coverage, now)

	switch {
	case scan.covering:
		return scan.since, ""
	case scan.wasUp:
		return time.Time{}, "broker check " + coverage.Name + " did not keep its connection on its last run"
	case scan.ran:
		return time.Time{}, "broker check " + coverage.Name + " is down"
	case coverage.LastResultAt != nil:
		return time.Time{}, "broker check " + coverage.Name + " has not run since " +
			formatSeenAt(*coverage.LastResultAt, now)
	default:
		return time.Time{}, "broker check " + coverage.Name + " has not run yet"
	}
}

// brokerCoverageScan is what the recent results of a broker check say, all
// regions together.
type brokerCoverageScan struct {
	// since is the earliest listeningSince among the covering regions.
	since time.Time
	// ran: a region has a result inside the coverage window.
	ran bool
	// wasUp: one of those results is up.
	wasUp bool
	// covering: one of those up results kept its connection.
	covering bool
}

func scanBrokerCoverage(coverage *backend.BrokerCoverage, now time.Time) brokerCoverageScan {
	window := backend.BrokerCoverageWindow(coverage.Period)

	var scan brokerCoverageScan

	for _, row := range coverage.Latest {
		if row.Status == nil || now.Sub(row.PeriodStart) > window {
			continue
		}

		scan.ran = true

		// The broker check may itself be inverted (issue #1732): its stored
		// status is then flipped while the raw verdict says whether the
		// connection was kept. Coverage is about the raw verdict.
		if checkerdef.Status(resultinvert.RawStatus(row)) != checkerdef.StatusUp {
			continue
		}

		scan.wasUp = true

		regionSince, kept := rowListeningSince(row)
		if !kept {
			continue
		}

		if !scan.covering || regionSince.Before(scan.since) {
			scan.since = regionSince
		}

		scan.covering = true
	}

	return scan
}

// rowListeningSince reads, off a result of the broker check, since when its
// kept connection listens. A run that kept no connection reports none.
func rowListeningSince(row *models.Result) (time.Time, bool) {
	for _, key := range []string{checkerdef.OutputKeyListeningSince, checkerdef.OutputKeyConnectedSince} {
		raw, ok := row.Output[key].(string)
		if !ok {
			continue
		}

		if since, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			return since, true
		}
	}

	return time.Time{}, false
}
