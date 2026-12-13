// Package mqtttest provides a small in-process MQTT broker for tests.
package mqtttest

import (
	"context"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/eclipse/paho.mqtt.golang/packets"
	"github.com/stretchr/testify/require"
)

// The package lives outside the test files so that the worker's end-to-end
// test can use the broker the checker's own tests use.

// Broker is a small MQTT 3.1.1 broker for the tests of a kept connection
// (spec 2026-12-13-07): it routes a PUBLISH to the clients whose filters
// match, keeps retained messages, and lets the test publish as a device would.
type Broker struct {
	mu       sync.Mutex
	lis      net.Listener
	clients  map[net.Conn]map[string]bool // subscribed filters per client
	retained map[string][]byte
	connects atomic.Int32
}

// New returns a broker that is not listening yet.
func New() *Broker {
	return &Broker{clients: map[net.Conn]map[string]bool{}, retained: map[string][]byte{}}
}

// Start listens on addr ("127.0.0.1:0" for any port) and returns host and port.
func (b *Broker) Start(t *testing.T, addr string) (string, int) {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	require.NoError(t, err)

	b.mu.Lock()
	b.lis = lis
	b.mu.Unlock()

	t.Cleanup(b.Stop)

	go func() {
		for {
			conn, acceptErr := lis.Accept()
			if acceptErr != nil {
				return
			}

			b.mu.Lock()
			b.clients[conn] = map[string]bool{}
			b.mu.Unlock()

			go b.serve(conn)
		}
	}()

	tcpAddr, ok := lis.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return tcpAddr.IP.String(), tcpAddr.Port
}

// Stop closes the listener and every client connection, as a broker going
// down does.
func (b *Broker) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.lis != nil {
		_ = b.lis.Close()
	}

	for conn := range b.clients {
		_ = conn.Close()
	}

	b.clients = map[net.Conn]map[string]bool{}
}

// Filters returns the filters the clients are subscribed to.
func (b *Broker) Filters() []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	var out []string

	for _, subs := range b.clients {
		for filter := range subs {
			out = append(out, filter)
		}
	}

	return out
}

// Publish delivers a message to every subscribed client, as a device
// publishing on the broker would. It returns once the message is written.
func (b *Broker) Publish(topic, payload string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.routeLocked(topic, []byte(payload), false)
}

// Retain stores a retained message: it is replayed, flagged, to every new
// subscription that matches.
func (b *Broker) Retain(topic, payload string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.retained[topic] = []byte(payload)
}

func (b *Broker) routeLocked(topic string, payload []byte, retained bool) {
	for conn, subs := range b.clients {
		for filter := range subs {
			if topicMatches(filter, topic) {
				writePublish(conn, topic, payload, retained)

				break // one copy per client, as most brokers do
			}
		}
	}
}

func writePublish(conn net.Conn, topic string, payload []byte, retained bool) {
	out, _ := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
	out.TopicName = topic
	out.Payload = payload
	out.Retain = retained
	_ = out.Write(conn)
}

func (b *Broker) serve(conn net.Conn) {
	defer func() {
		_ = conn.Close()

		b.mu.Lock()
		delete(b.clients, conn)
		b.mu.Unlock()
	}()

	for {
		pkt, err := packets.ReadPacket(conn)
		if err != nil {
			return
		}

		switch packet := pkt.(type) {
		case *packets.ConnectPacket:
			b.connects.Add(1)

			ack, _ := packets.NewControlPacket(packets.Connack).(*packets.ConnackPacket)
			_ = ack.Write(conn)
		case *packets.SubscribePacket:
			b.subscribe(conn, packet)
		case *packets.UnsubscribePacket:
			b.mu.Lock()
			for _, filter := range packet.Topics {
				delete(b.clients[conn], filter)
			}
			b.mu.Unlock()

			ack, _ := packets.NewControlPacket(packets.Unsuback).(*packets.UnsubackPacket)
			ack.MessageID = packet.MessageID
			_ = ack.Write(conn)
		case *packets.PublishPacket:
			if packet.Qos > 0 {
				ack, _ := packets.NewControlPacket(packets.Puback).(*packets.PubackPacket)
				ack.MessageID = packet.MessageID
				_ = ack.Write(conn)
			}

			b.mu.Lock()
			b.routeLocked(packet.TopicName, packet.Payload, false)
			b.mu.Unlock()
		case *packets.PingreqPacket:
			_ = packets.NewControlPacket(packets.Pingresp).Write(conn)
		case *packets.DisconnectPacket:
			return
		}
	}
}

func (b *Broker) subscribe(conn net.Conn, sub *packets.SubscribePacket) {
	b.mu.Lock()
	defer b.mu.Unlock()

	ack, _ := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
	ack.MessageID = sub.MessageID

	for _, filter := range sub.Topics {
		if b.clients[conn] != nil {
			b.clients[conn][filter] = true
		}

		ack.ReturnCodes = append(ack.ReturnCodes, 0)
	}

	_ = ack.Write(conn)

	for _, filter := range sub.Topics {
		for topic, payload := range b.retained {
			if topicMatches(filter, topic) {
				writePublish(conn, topic, payload, true)
			}
		}
	}
}

// topicMatches implements MQTT filter matching (`+` one level, `#` the rest).
func topicMatches(filter, topic string) bool {
	filterParts := strings.Split(filter, "/")
	topicParts := strings.Split(topic, "/")

	for i, part := range filterParts {
		if part == "#" {
			return true
		}

		if i >= len(topicParts) || (part != "+" && part != topicParts[i]) {
			return false
		}
	}

	return len(filterParts) == len(topicParts)
}

// Connects returns how many connections the broker accepted.
func (b *Broker) Connects() int {
	return int(b.connects.Load())
}
