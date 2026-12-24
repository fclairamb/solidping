package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// socketIO is the few lines of Socket.IO v4 (Engine.IO 4, websocket transport)
// needed to drive Uptime Kuma, which has no REST API to create monitors: its
// dashboard uses these same events. One call at a time, not safe for
// concurrent use.
type socketIO struct {
	conn   *websocket.Conn
	nextID int
}

// Engine.IO packet types, and the Socket.IO ones carried by engineMessage.
const (
	enginePing         = "2"
	enginePong         = "3"
	socketConnect      = "40"
	socketConnectError = "44"
	socketEvent        = "42"
	socketAck          = "43"
)

// answerTimeout bounds each exchange. A server that has not registered the
// handler of an event drops it without a word.
const answerTimeout = 30 * time.Second

var errSocketIO = errors.New("socket.io")

func dialSocketIO(ctx context.Context, baseURL string) (*socketIO, error) {
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/socket.io/?EIO=4&transport=websocket"

	// The origin is the one a browser on the dashboard would send.
	conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", wsURL, err)
	}

	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}

	// The monitor list is pushed whole and grows with the number of monitors.
	conn.SetReadLimit(-1)

	client := &socketIO{conn: conn}

	if err := client.write(ctx, socketConnect); err != nil {
		return nil, err
	}

	for {
		packet, err := client.read(ctx)
		if err != nil {
			return nil, err
		}

		switch {
		case strings.HasPrefix(packet, socketConnectError):
			return nil, fmt.Errorf("%w: connection refused: %s", errSocketIO, packet)
		case strings.HasPrefix(packet, socketConnect):
			return client, nil
		}
	}
}

// waitEvent reads until the server emits the event.
func (s *socketIO) waitEvent(ctx context.Context, event string) error {
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()

	for {
		packet, err := s.read(ctx)
		if err != nil {
			return fmt.Errorf("waiting for the event %s: %w", event, err)
		}

		if strings.HasPrefix(packet, socketEvent+`["`+event+`"`) {
			return nil
		}
	}
}

// call emits an event and returns the arguments of its acknowledgment.
func (s *socketIO) call(ctx context.Context, event string, args ...any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()

	payload, err := json.Marshal(append([]any{event}, args...))
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", event, err)
	}

	id := strconv.Itoa(s.nextID)
	s.nextID++

	if err := s.write(ctx, socketEvent+id+string(payload)); err != nil {
		return nil, err
	}

	want := socketAck + id + "["

	for {
		packet, err := s.read(ctx)
		if err != nil {
			return nil, fmt.Errorf("waiting for the answer to %s: %w", event, err)
		}

		if strings.HasPrefix(packet, want) {
			return json.RawMessage(packet[len(want)-1:]), nil
		}
	}
}

// callOK is call for the events that answer {ok, msg}.
func (s *socketIO) callOK(ctx context.Context, event string, args ...any) error {
	raw, err := s.call(ctx, event, args...)
	if err != nil {
		return err
	}

	var answers []struct {
		OK  bool   `json:"ok"`
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &answers); err != nil {
		return fmt.Errorf("decode the answer to %s: %w", event, err)
	}

	if len(answers) == 0 || !answers[0].OK {
		return fmt.Errorf("%w: %s refused: %s", errSocketIO, event, bytes.TrimSpace(raw))
	}

	return nil
}

func (s *socketIO) write(ctx context.Context, packet string) error {
	if err := s.conn.Write(ctx, websocket.MessageText, []byte(packet)); err != nil {
		return fmt.Errorf("socket.io write: %w", err)
	}

	return nil
}

// read returns the next packet, answering the server's pings on the way.
func (s *socketIO) read(ctx context.Context) (string, error) {
	for {
		_, data, err := s.conn.Read(ctx)
		if err != nil {
			return "", fmt.Errorf("socket.io read: %w", err)
		}

		if string(data) != enginePing {
			return string(data), nil
		}

		if err := s.write(ctx, enginePong); err != nil {
			return "", err
		}
	}
}

func (s *socketIO) close() {
	_ = s.conn.Close(websocket.StatusNormalClosure, "")
}
