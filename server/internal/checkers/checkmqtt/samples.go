package checkmqtt

import (
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	httpconfig "github.com/fclairamb/solidping/server/internal/checkers/checkhttp/config"
)

const (
	// bambuSamplePeriod is longer than usual: a `pushall` makes a P1 printer
	// send its whole state, which Bambu advises against doing often.
	bambuSamplePeriod = 5 * time.Minute
	bambuMQTTPort     = 8883
	bambuGcodeState   = "$.print.gcode_state"
)

// GetSampleConfigs returns sample MQTT check configurations.
func (c *MQTTChecker) GetSampleConfigs(opts *checkerdef.ListSampleOptions) []checkerdef.CheckSpec {
	samples := []checkerdef.CheckSpec{
		{
			Name:   "Local MQTT Broker",
			Slug:   "mqtt-localhost",
			Period: 5 * time.Minute,
			Config: (&MQTTConfig{
				Host: "localhost",
				Port: defaultPort,
			}).GetConfig(),
		},
	}

	// LAN devices only make sense in the picker: test and demo seed every
	// sample they get, and nobody has this printer there.
	if opts == nil || opts.Type == checkerdef.Default {
		samples = append(samples, bambuSample())
	}

	return samples
}

// bambuSample reads a Bambu Lab printer's state in LAN mode (spec
// 2026-12-10-01). The serial number and access code are placeholders.
func bambuSample() checkerdef.CheckSpec {
	verify := false

	return checkerdef.CheckSpec{
		Name:   "Bambu Lab 3D printer",
		Slug:   "mqtt-bambu-printer",
		Period: bambuSamplePeriod,
		Config: (&MQTTConfig{
			Host:           "192.168.1.50",
			Port:           bambuMQTTPort,
			TLS:            true,
			VerifySsl:      &verify,
			Username:       "bblp",
			Password:       "ACCESS_CODE",
			Mode:           ModeSubscribe,
			Topic:          "device/SERIAL_NUMBER/report",
			RequestTopic:   "device/SERIAL_NUMBER/request",
			RequestPayload: `{"pushing":{"sequence_id":"0","command":"pushall"}}`,
			WaitForPath:    bambuGcodeState,
			// The full report is about 5 KB, mostly AMS spool details: keep
			// what says how the print is going.
			OutputPaths: []string{
				bambuGcodeState,
				"$.print.print_error",
				"$.print.mc_percent",
				"$.print.mc_remaining_time",
				"$.print.layer_num",
				"$.print.total_layer_num",
				"$.print.subtask_name",
				"$.print.hms",
			},
			JSONPathAssertions: &httpconfig.AssertionNode{
				Type: httpconfig.NodeTypeAnd,
				Children: []httpconfig.AssertionNode{
					{
						Type:     httpconfig.NodeTypeAssertion,
						Path:     bambuGcodeState,
						Operator: httpconfig.OpNeq,
						Value:    "FAILED",
					},
					{
						Type:     httpconfig.NodeTypeAssertion,
						Path:     "$.print.print_error",
						Operator: httpconfig.OpEq,
						Value:    "0",
					},
				},
			},
		}).GetConfig(),
	}
}
