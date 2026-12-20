package checkmqtt_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

const (
	reportTopic  = "device/SN1/report"
	requestTopic = "device/SN1/request"
	pushall      = `{"pushing":{"sequence_id":"0","command":"pushall"}}`
	deltaReport  = `{"print":{"command":"push_status","mc_percent":40}}`
	fullOK       = `{"print":{"command":"push_status","gcode_state":"RUNNING","print_error":0,"mc_percent":40}}`
	fullFailed   = `{"print":{"command":"push_status","gcode_state":"FAILED","print_error":0}}`
	fullError    = `{"print":{"command":"push_status","gcode_state":"PAUSE","print_error":117473286}}`

	// bigPayloadSize is over the checker's 1 MiB incoming packet cap.
	bigPayloadSize = 2 * 1024 * 1024
)

// paddedOK is fullOK grown to size bytes with a filler field: valid JSON that
// satisfies printerAssertions.
func paddedOK(size int) string {
	head := `{"pad":"`
	tail := `",` + fullOK[1:]

	return head + strings.Repeat("a", size-len(head)-len(tail)) + tail
}

// deviceBroker plays a device that publishes its state on reportTopic: the
// retained messages right after SUBACK, the reply messages once the request
// payload arrives on requestTopic.
type deviceBroker struct {
	retained []string
	reply    []string
	tls      bool
}

func (b *deviceBroker) start(t *testing.T) (string, int) {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	if b.tls {
		lis = tls.NewListener(lis, &tls.Config{
			Certificates: []tls.Certificate{selfSignedCert(t)},
			MinVersion:   tls.VersionTLS12,
		})
	}

	t.Cleanup(func() { _ = lis.Close() })

	go func() {
		for {
			conn, acceptErr := lis.Accept()
			if acceptErr != nil {
				return
			}

			go b.serve(conn)
		}
	}()

	addr, ok := lis.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return addr.IP.String(), addr.Port
}

func (b *deviceBroker) publish(conn net.Conn, payloads []string) {
	for _, payload := range payloads {
		out, _ := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
		out.TopicName = reportTopic
		out.Payload = []byte(payload)
		_ = out.Write(conn)
	}
}

func (b *deviceBroker) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	for {
		pkt, err := packets.ReadPacket(conn)
		if err != nil {
			return
		}

		switch p := pkt.(type) {
		case *packets.ConnectPacket:
			ack, _ := packets.NewControlPacket(packets.Connack).(*packets.ConnackPacket)
			_ = ack.Write(conn)
		case *packets.SubscribePacket:
			ack, _ := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
			ack.MessageID = p.MessageID
			ack.ReturnCodes = []byte{0}
			_ = ack.Write(conn)

			b.publish(conn, b.retained)
		case *packets.PublishPacket:
			if p.TopicName == requestTopic && string(p.Payload) == pushall {
				b.publish(conn, b.reply)
			}
		case *packets.PingreqPacket:
			_ = packets.NewControlPacket(packets.Pingresp).Write(conn)
		case *packets.DisconnectPacket:
			return
		}
	}
}

func selfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "SN1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)

	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func printerAssertions() map[string]any {
	return map[string]any{
		"type": "and",
		"children": []any{
			map[string]any{"type": "assertion", "path": "$.print.gcode_state", "operator": "neq", "value": "FAILED"},
			map[string]any{"type": "assertion", "path": "$.print.print_error", "operator": "eq", "value": "0"},
		},
	}
}

func printerConfig() map[string]any {
	return map[string]any{
		"mode":               "subscribe",
		"topic":              reportTopic,
		"requestTopic":       requestTopic,
		"requestPayload":     pushall,
		"waitForPath":        "$.print.gcode_state",
		"jsonPathAssertions": printerAssertions(),
	}
}

func TestSubscribeMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		broker     *deviceBroker
		extra      map[string]any
		wantStatus checkerdef.Status
		wantError  string
	}{
		{
			name:       "printer running, delta skipped",
			broker:     &deviceBroker{reply: []string{deltaReport, fullOK}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusUp,
		},
		{
			name:       "print failed",
			broker:     &deviceBroker{reply: []string{fullFailed}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusDown, wantError: "JSON assertion failed",
		},
		{
			name:       "paused on an error",
			broker:     &deviceBroker{reply: []string{fullError}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusDown, wantError: "JSON assertion failed",
		},
		{
			name:       "message over the size limit",
			broker:     &deviceBroker{reply: []string{paddedOK(bigPayloadSize)}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusDown, wantError: "larger than the 1 MiB limit",
		},
		{
			name:       "large message under the limit",
			broker:     &deviceBroker{reply: []string{paddedOK(900 * 1024)}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusUp,
		},
		{
			name:       "only deltas",
			broker:     &deviceBroker{reply: []string{deltaReport}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusTimeout, wantError: "no matching message received on " + reportTopic,
		},
		{
			name:       "no request: retained message is enough",
			broker:     &deviceBroker{retained: []string{"online"}},
			extra:      map[string]any{"mode": "subscribe", "topic": "device/+/report"},
			wantStatus: checkerdef.StatusUp,
		},
		{
			name:   "assertions on a non-JSON message",
			broker: &deviceBroker{retained: []string{"online"}},
			extra: map[string]any{
				"mode": "subscribe", "topic": reportTopic, "jsonPathAssertions": printerAssertions(),
			},
			wantStatus: checkerdef.StatusDown, wantError: "not valid JSON",
		},
		{
			name:       "TLS with a self-signed certificate, verification off",
			broker:     &deviceBroker{tls: true, reply: []string{fullOK}},
			extra:      withTLS(printerConfig(), false),
			wantStatus: checkerdef.StatusUp,
		},
		{
			name:       "TLS with a self-signed certificate, verification on",
			broker:     &deviceBroker{tls: true, reply: []string{fullOK}},
			extra:      withTLS(printerConfig(), true),
			wantStatus: checkerdef.StatusDown, wantError: "connection failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			host, port := tt.broker.start(t)
			result := executeMQTT(t, host, port, tt.extra)

			r.Equal(tt.wantStatus, result.Status, "output: %v", result.Output)

			if tt.wantError != "" {
				r.Contains(result.Output[checkerdef.OutputKeyError], tt.wantError)

				if tt.wantError == "larger than the 1 MiB limit" {
					r.NotContains(result.Output, "message", "the oversized message reached the callback")
				}

				return
			}

			r.Contains(result.Metrics, "message_wait_ms")
			stored, ok := result.Output["message"].(string)
			r.True(ok)
			r.LessOrEqual(len(stored), 8*1024+len("…"))
			r.NotEmpty(result.Output["message"])
		})
	}
}

func withTLS(cfg map[string]any, verify bool) map[string]any {
	cfg["tls"] = true
	if !verify {
		cfg["verifySsl"] = false
	}

	return cfg
}

func TestSubscribeOutputPaths(t *testing.T) {
	t.Parallel()

	paths := []any{"$.print.gcode_state", "$.print.print_error", "$.print.missing"}

	tests := []struct {
		name       string
		broker     *deviceBroker
		extra      map[string]any
		wantStatus checkerdef.Status
		wantValues map[string]any
	}{
		{
			name:       "keeps only the chosen values",
			broker:     &deviceBroker{reply: []string{deltaReport, fullOK}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusUp,
			wantValues: map[string]any{
				"$.print.gcode_state": "RUNNING", "$.print.print_error": float64(0), "$.print.missing": nil,
			},
		},
		{
			name:       "failed assertion keeps the values",
			broker:     &deviceBroker{reply: []string{fullFailed}},
			extra:      printerConfig(),
			wantStatus: checkerdef.StatusDown,
			wantValues: map[string]any{
				"$.print.gcode_state": "FAILED", "$.print.print_error": float64(0), "$.print.missing": nil,
			},
		},
		{
			name:       "non-JSON message without assertions keeps the raw message",
			broker:     &deviceBroker{retained: []string{"online"}},
			extra:      map[string]any{"mode": "subscribe", "topic": reportTopic},
			wantStatus: checkerdef.StatusUp,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			tt.extra["outputPaths"] = paths
			host, port := tt.broker.start(t)
			result := executeMQTT(t, host, port, tt.extra)

			r.Equal(tt.wantStatus, result.Status, "output: %v", result.Output)

			if tt.wantValues == nil {
				r.Equal("online", result.Output["message"])
				r.NotContains(result.Output, "values")

				return
			}

			r.Equal(tt.wantValues, result.Output["values"])
			r.NotContains(result.Output, "message")
		})
	}
}

// wholeDocumentPaths are 32 distinct spellings of paths that each match a
// large part of {"a":{"b":<big>}}.
func wholeDocumentPaths() []any {
	paths := make([]any, 0, 32)

	for _, root := range []string{"$", "@"} {
		for _, rest := range []string{
			"", ".a", "['a']", ".*", "..a", "[*]", ".*[*]", "[*].b",
			".a.b", ".a['b']", "['a'].b", "['a']['b']", ".*.b", ".a.*", ".*.*", "..b",
		} {
			paths = append(paths, root+rest)
		}
	}

	return paths
}

// outputBudgetSlack is what an MQTT output may hold beyond the 8 KiB values
// budget: the path keys, the truncation markers and the other output keys.
const outputBudgetSlack = 3 * 1024

func TestSubscribeOutputPathsBudget(t *testing.T) {
	t.Parallel()

	big := `{"a":{"b":"` + strings.Repeat("x", 900*1024) + `"}}`
	depth := 2000
	deep := strings.Repeat(`{"a":`, depth) + `"` + strings.Repeat("y", 100*1024) + `"` + strings.Repeat(`}`, depth)

	tests := []struct {
		name    string
		message string
		paths   []any
	}{
		{name: "32 paths on a 900 KiB message", message: big, paths: wholeDocumentPaths()},
		{name: "recursive descent on a deep message", message: deep, paths: []any{"$..*"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			host, port := (&deviceBroker{retained: []string{tt.message}}).start(t)

			start := time.Now()
			result := executeMQTT(t, host, port, map[string]any{
				"mode": "subscribe", "topic": reportTopic, "outputPaths": tt.paths,
			})

			r.Less(time.Since(start), 10*time.Second)
			r.Equal(checkerdef.StatusUp, result.Status, "error: %v", result.Output["error"])
			r.Equal(true, result.Output["valuesTruncated"])

			encoded, err := json.Marshal(result.Output)
			r.NoError(err)
			r.LessOrEqual(len(encoded), 8*1024+outputBudgetSlack)
		})
	}
}

func TestSubscribeOutputPathsWithinBudget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		message    string
		paths      []any
		wantValues map[string]any
	}{
		{
			name:       "scalar values",
			message:    `{"temp": 21.5, "hum": 40}`,
			paths:      []any{"$.temp", "$.hum"},
			wantValues: map[string]any{"$.temp": 21.5, "$.hum": float64(40)},
		},
		{
			name:    "several small matches stay a list",
			message: `{"s":[{"v":1},{"v":2},{"v":3}]}`,
			paths:   []any{"$.s[*].v", "$.s[1]"},
			wantValues: map[string]any{
				"$.s[*].v": []any{float64(1), float64(2), float64(3)},
				"$.s[1]":   map[string]any{"v": float64(2)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			host, port := (&deviceBroker{retained: []string{tt.message}}).start(t)
			result := executeMQTT(t, host, port, map[string]any{
				"mode": "subscribe", "topic": reportTopic, "outputPaths": tt.paths,
			})

			r.Equal(checkerdef.StatusUp, result.Status, "error: %v", result.Output["error"])
			r.Equal(tt.wantValues, result.Output["values"])
			r.NotContains(result.Output, "valuesTruncated")
		})
	}
}
