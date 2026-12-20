package checkmqtt

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
	"github.com/ohler55/ojg/jp"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

var (
	errBoom = errors.New("boom")
	errEOF  = errors.New("EOF")
)

func TestClientOptionsCapIncomingPackets(t *testing.T) {
	t.Parallel()

	cfg := &MQTTConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{"host": "broker.acme.test"}))

	lost := make(chan error, 1)
	opts := clientOptions(t.Context(), cfg, time.Second, lost)

	require.Equal(t, uint32(maxIncomingPacket), opts.MaxIncomingPacketSize)
	require.False(t, opts.AutoReconnect)

	// The connection-lost handler forwards the error, and never blocks.
	opts.OnConnectionLost(nil, errBoom)
	opts.OnConnectionLost(nil, errBoom)
	require.ErrorIs(t, <-lost, errBoom)
}

func TestLostResult(t *testing.T) {
	t.Parallel()

	tooLarge := fmt.Errorf("%w: remaining length 2097152 exceeds limit 1048576", packets.ErrPacketTooLarge)

	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "packet too large", err: tooLarge, want: errPacketTooLarge},
		{name: "other error", err: errEOF, want: "connection lost: EOF"},
		{name: "no error", err: nil, want: "connection lost"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			res := lostResult(tt.err)
			require.Equal(t, checkerdef.StatusDown, res.Status)
			require.Equal(t, tt.want, res.Output[checkerdef.OutputKeyError])
		})
	}
}

func TestJudgeMessageSkipsDecodingOversizedPayloads(t *testing.T) {
	t.Parallel()

	huge := []byte(`{"state":"` + strings.Repeat("a", maxIncomingPacket) + `"}`)
	msg := receivedMessage{topic: "device/SN1/report", payload: huge}

	cfg := &MQTTConfig{}
	require.NoError(t, cfg.FromMap(map[string]any{
		"host": "broker.acme.test", "mode": ModeSubscribe, "topic": "device/SN1/report",
		"jsonPathAssertions": map[string]any{
			"type": "assertion", "path": "$.state", "operator": "neq", "value": "x",
		},
	}))

	t.Run("with assertions", func(t *testing.T) {
		t.Parallel()

		res, done := judgeMessage(cfg, nil, msg)
		require.True(t, done)
		require.Equal(t, checkerdef.StatusDown, res.Status)
		require.Equal(t, errPacketTooLarge, res.Output[checkerdef.OutputKeyError])
		stored, ok := res.Output[outputKeyMessage].(string)
		require.True(t, ok)
		require.LessOrEqual(t, len(stored), maxOutputMessage+len("…"))
	})

	t.Run("with waitForPath", func(t *testing.T) {
		t.Parallel()

		_, done := judgeMessage(cfg, jp.MustParseString("$.state"), msg)
		require.False(t, done)
	})
}
