package checkmqtt

import (
	"encoding/json"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/ohler55/ojg/jp"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

const (
	// maxOutputMessage caps the payload copied into the result output.
	maxOutputMessage = 8 * 1024

	// messageBuffer is how many messages may wait for the verdict loop; more
	// are dropped, the loop only needs one accepted message.
	messageBuffer = 32

	outputKeyMessage      = "message"
	outputKeyValues       = "values"
	outputKeyMessageTopic = "messageTopic"
	outputKeyAssertions   = "json_path_assertions"

	errAssertionFailed = "JSON assertion failed"
	errNotJSON         = "message is not valid JSON for assertion evaluation"
)

type receivedMessage struct {
	topic   string
	payload []byte
}

// subscribe reads the device's own messages on the configured topic (spec
// 2026-12-10-01): subscribe, publish the optional request, then judge the first
// accepted message.
func (c *MQTTChecker) subscribe(
	conn connection,
	cfg *MQTTConfig,
	timeout time.Duration,
) checkerdef.Result {
	client := conn.client
	messages := make(chan receivedMessage, messageBuffer)

	subToken := client.Subscribe(cfg.Topic, 0, func(_ mqtt.Client, msg mqtt.Message) {
		select {
		case messages <- receivedMessage{topic: msg.Topic(), payload: msg.Payload()}:
		default:
		}
	})

	if res, failed := waitToken(subToken, timeout, "subscribe"); failed {
		return res
	}

	waitStart := time.Now()

	if cfg.RequestTopic != "" {
		pubToken := client.Publish(cfg.RequestTopic, 0, false, cfg.RequestPayload)
		if res, failed := waitToken(pubToken, timeout, "publish"); failed {
			return res
		}
	}

	var waitFor jp.Expr

	if cfg.WaitForPath != "" {
		// Validated at save time; a parse error here leaves waitFor nil.
		waitFor, _ = jp.ParseString(cfg.WaitForPath)
	}

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	for {
		select {
		case msg := <-messages:
			if res, done := judgeMessage(cfg, waitFor, msg); done {
				if res.Metrics == nil {
					res.Metrics = map[string]any{}
				}

				res.Metrics["message_wait_ms"] = durationMs(time.Since(waitStart))

				return res
			}
		case err := <-conn.lost:
			return lostResult(err)
		case <-deadline.C:
			return checkerdef.Result{
				Status: checkerdef.StatusTimeout,
				Output: map[string]any{
					checkerdef.OutputKeyError: "no matching message received on " + cfg.Topic,
				},
			}
		}
	}
}

// judgeMessage returns the verdict for one message, or done=false when the
// message is skipped (not JSON or without waitForPath while one is set).
func judgeMessage(cfg *MQTTConfig, waitFor jp.Expr, msg receivedMessage) (checkerdef.Result, bool) {
	output := map[string]any{
		outputKeyMessageTopic: msg.topic,
		outputKeyMessage:      truncate(msg.payload),
	}

	needsJSON := waitFor != nil || cfg.JSONPathAssertions != nil
	if !needsJSON && len(cfg.OutputPaths) == 0 {
		return checkerdef.Result{Status: checkerdef.StatusUp, Output: output}, true
	}

	data, errMsg := decodeJSON(msg.payload)
	if errMsg != "" {
		if waitFor != nil {
			return checkerdef.Result{}, false
		}

		if needsJSON {
			output[checkerdef.OutputKeyError] = errMsg

			return checkerdef.Result{Status: checkerdef.StatusDown, Output: output}, true
		}

		// Only outputPaths wanted JSON: keep the raw message instead.
		return checkerdef.Result{Status: checkerdef.StatusUp, Output: output}, true
	}

	if waitFor != nil && len(waitFor.Get(data)) == 0 {
		return checkerdef.Result{}, false
	}

	if len(cfg.OutputPaths) > 0 {
		delete(output, outputKeyMessage)
		output[outputKeyValues] = extractValues(cfg.OutputPaths, data)
	}

	if cfg.JSONPathAssertions != nil {
		assertion := cfg.JSONPathAssertions.Evaluate(data)
		if !assertion.Pass {
			output[checkerdef.OutputKeyError] = errAssertionFailed
			output[outputKeyAssertions] = assertion

			return checkerdef.Result{Status: checkerdef.StatusDown, Output: output}, true
		}
	}

	return checkerdef.Result{Status: checkerdef.StatusUp, Output: output}, true
}

// decodeJSON parses a message, or returns the error to report.
func decodeJSON(payload []byte) (any, string) {
	// Defense in depth: paho already refuses packets over maxIncomingPacket, but
	// decoding into `any` costs several times the payload size.
	if len(payload) > maxIncomingPacket {
		return nil, errPacketTooLarge
	}

	var data any
	if err := json.Unmarshal(payload, &data); err != nil {
		return nil, errNotJSON
	}

	return data, ""
}

// extractValues maps each output path to its value: the single match, the
// list of matches when there are several, or nil when nothing matches.
func extractValues(paths []string, data any) map[string]any {
	values := make(map[string]any, len(paths))

	for _, path := range paths {
		// Validated at save time; a parse error here records no match.
		expr, err := jp.ParseString(path)
		if err != nil {
			values[path] = nil

			continue
		}

		switch matches := expr.Get(data); len(matches) {
		case 0:
			values[path] = nil
		case 1:
			values[path] = matches[0]
		default:
			values[path] = matches
		}
	}

	return values
}

// waitToken waits for an MQTT token; failed is true with the result to return
// when it timed out or errored.
func waitToken(token mqtt.Token, timeout time.Duration, what string) (checkerdef.Result, bool) {
	if !token.WaitTimeout(timeout) {
		return checkerdef.Result{
			Status: checkerdef.StatusTimeout,
			Output: map[string]any{checkerdef.OutputKeyError: what + " timeout"},
		}, true
	}

	if err := token.Error(); err != nil {
		return checkerdef.Result{
			Status: checkerdef.StatusDown,
			Output: map[string]any{checkerdef.OutputKeyError: what + " failed: " + err.Error()},
		}, true
	}

	return checkerdef.Result{}, false
}

func truncate(payload []byte) string {
	if len(payload) <= maxOutputMessage {
		return string(payload)
	}

	return string(payload[:maxOutputMessage]) + "…"
}
