package agentws_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
)

// reconnectWithHello dials a signed reconnect and returns the connection and its
// identity hello.
func (e *env) reconnectWithHello(
	keys *agentcrypto.AgentKeys, agentUID, nonce string,
) (*websocket.Conn, agentcrypto.ServerFrame) {
	e.t.Helper()
	r := require.New(e.t)

	timestamp := time.Now().UTC().Format(time.RFC3339)
	signature, err := keys.Sign(http.MethodGet, "/api/v1/agent/ws", timestamp, nonce)
	r.NoError(err)

	headers := http.Header{}
	headers.Set("X-Sp-Agent-Uid", agentUID)
	headers.Set("X-Sp-Timestamp", timestamp)
	headers.Set("X-Sp-Nonce", nonce)
	headers.Set("X-Sp-Signature", signature)

	conn, _, err := e.dial(headers)
	r.NoError(err)
	e.t.Cleanup(func() { _ = conn.CloseNow() })

	var hello agentcrypto.ServerFrame
	r.NoError(wsjson.Read(e.t.Context(), conn, &hello))
	r.Equal(agentcrypto.MsgTypeHello, hello.Type)

	return conn, hello
}

// setParameter sends one set-parameter frame and returns the answer.
func setParameter(t *testing.T, conn *websocket.Conn, id, name, value string) agentcrypto.ServerFrame {
	t.Helper()
	r := require.New(t)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	r.NoError(wsjson.Write(ctx, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeSetParameter, ID: id, Name: name, Value: json.RawMessage(value),
	}))

	for {
		var answer agentcrypto.ServerFrame
		r.NoError(wsjson.Read(ctx, conn, &answer))

		if answer.ID == id {
			return answer
		}
	}
}

// TestSetParameterStoresTheIdleWindow: set-parameter validates and clamps the
// idle window, answers with the value applied, stores it on the agent and its
// worker row, and the next connection's hello carries it. A refused frame gets
// an error frame and the connection stays open.
func TestSetParameterStoresTheIdleWindow(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)

	enrollConn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	_ = enrollConn.Close(websocket.StatusNormalClosure, "bye")

	conn, hello := e.reconnectWithHello(keys, enrolled.AgentUID, "nonce-a")
	r.Equal(map[string]int{agentcrypto.ParamMaxIdleSeconds: 0}, hello.Parameters,
		"the hello lists the parameter, nothing stored yet")

	for i, tc := range []struct {
		value string
		want  int
	}{
		{value: `90`, want: 90},
		{value: `5`, want: int(agentcrypto.MinMaxIdle / time.Second)},
		{value: `86400`, want: int(agentcrypto.MaxMaxIdle / time.Second)},
		{value: `0`, want: 0},
		{value: `180`, want: 180},
	} {
		answer := setParameter(t, conn, string(rune('a'+i)), agentcrypto.ParamMaxIdleSeconds, tc.value)
		r.Equal(agentcrypto.MsgTypeParameter, answer.Type, tc.value)
		r.Equal(agentcrypto.ParamMaxIdleSeconds, answer.ParameterName)
		r.NotNil(answer.ParameterValue)
		r.Equal(tc.want, *answer.ParameterValue, tc.value)
	}

	for _, tc := range []struct {
		name, value, code string
	}{
		{name: "nope", value: `1`, code: agentcrypto.UnknownParameterCode},
		{name: agentcrypto.ParamMaxIdleSeconds, value: `-1`, code: agentcrypto.InvalidParameterCode},
		{name: agentcrypto.ParamMaxIdleSeconds, value: `"90"`, code: agentcrypto.InvalidParameterCode},
	} {
		answer := setParameter(t, conn, "err-"+tc.name+tc.value, tc.name, tc.value)
		r.Equal(agentcrypto.MsgTypeError, answer.Type, tc.value)
		r.Equal(tc.code, answer.Code, tc.value)
	}

	// Still open after the refusals, and the refusals changed nothing.
	answer := setParameter(t, conn, "last", agentcrypto.ParamMaxIdleSeconds, `180`)
	r.Equal(180, *answer.ParameterValue)

	agent, err := e.dbSvc.GetAgent(t.Context(), enrolled.AgentUID)
	r.NoError(err)
	r.NotNil(agent.MaxIdleSeconds())
	r.Equal(180, *agent.MaxIdleSeconds())

	worker, err := e.dbSvc.GetWorkerBySlug(t.Context(), agentcrypto.WorkerSlug(enrolled.AgentUID))
	r.NoError(err)
	r.NotNil(worker.MaxIdleSeconds())
	r.Equal(180, *worker.MaxIdleSeconds())

	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	_, hello = e.reconnectWithHello(keys, enrolled.AgentUID, "nonce-b")
	r.Equal(map[string]int{agentcrypto.ParamMaxIdleSeconds: 180}, hello.Parameters,
		"the next connection starts with the stored window")
}

// TestWSBackendSetsTheIdleWindow: an agent built WithMaxIdle sets it after the
// hello, learns the window the server applied, and stretches its fallback
// claim and its task poll to it. Without the option (positive control of the
// legacy path) nothing changes.
func TestWSBackendSetsTheIdleWindow(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		opts         []backend.Option
		wantWindow   time.Duration
		wantFallback time.Duration
	}{
		{name: "legacy"},
		{
			name: "window", opts: []backend.Option{backend.WithMaxIdle(4 * time.Minute)},
			wantWindow: 4 * time.Minute, wantFallback: 4*time.Minute - 24*time.Second,
		},
		{
			name: "short window keeps the minute claim", opts: []backend.Option{backend.WithMaxIdle(30 * time.Second)},
			wantWindow: 30 * time.Second, wantFallback: time.Minute,
		},
		{
			name: "clamped", opts: []backend.Option{backend.WithMaxIdle(time.Hour)},
			wantWindow: agentcrypto.MaxMaxIdle, wantFallback: agentcrypto.MaxMaxIdle - agentcrypto.MaxMaxIdle/10,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			e := newEnv(t)

			keys, err := agentcrypto.GenerateAgentKeys()
			r.NoError(err)

			wsBackend := backend.NewWSBackend(
				e.server.URL, e.mintToken(), "idle-agent", &backend.Identity{AgentKeys: *keys},
				func(*backend.Identity) {}, tc.opts...,
			)

			_, err = wsBackend.Register(t.Context(), nil)
			r.NoError(err)

			r.Eventually(func() bool { return wsBackend.IdleWindow() == tc.wantWindow },
				10*time.Second, 10*time.Millisecond)
			r.Equal(tc.wantFallback, wsBackend.FallbackPollInterval())
			r.Equal(tc.wantWindow, wsBackend.TaskClient().IdleDelay())

			// Changed on the live connection, as the Android app will do.
			applied, err := wsBackend.SetMaxIdle(t.Context(), 120)
			r.NoError(err)
			r.Equal(2*time.Minute, applied)
			r.Equal(2*time.Minute, wsBackend.IdleWindow())
		})
	}
}

// TestSkippedProbeLeavesLastSeenAlone: a wake of the idle-aware pinger that
// finds the agent heard from within the window sends no ping and says nothing
// new about when the agent was last seen, so it must not move last_seen_at to
// now (a dozing agent would look awake). The answered probe that follows, once
// the agent sends nothing more, does move it (positive control).
func TestSkippedProbeLeavesLastSeenAlone(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	const window = 2 * time.Second

	e := newEnv(t)
	e.handler.SetMaxIdleBounds(window, window)

	conn, _, enrolled := e.enroll(e.mintToken(), "phone")

	answer := setParameter(t, conn, "window", agentcrypto.ParamMaxIdleSeconds, `60`)
	r.Equal(agentcrypto.MsgTypeParameter, answer.Type)

	seen := e.agentLastSeen(enrolled.AgentUID)

	// Refused frames: heard from, but neither a claim nor a result, and the
	// ping schedule stays as it is. Every wake over two windows is a skip.
	for until := time.Now().Add(2*window + window/2); time.Now().Before(until); {
		setParameter(t, conn, "refused", "nope", `1`)
		time.Sleep(window / 8)
	}

	r.Equal(seen, e.agentLastSeen(enrolled.AgentUID), "a skipped probe must not refresh last_seen_at")

	_ = conn.CloseRead(t.Context()) // answers the pings

	r.Eventually(func() bool { return e.agentLastSeen(enrolled.AgentUID).After(seen) },
		10*time.Second, 20*time.Millisecond, "an answered probe refreshes last_seen_at")
}
