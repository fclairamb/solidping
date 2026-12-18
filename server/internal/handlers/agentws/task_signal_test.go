package agentws_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discoverytask"
	"github.com/fclairamb/solidping/server/internal/handlers/agentws"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// taskEnv is an env whose handler forwards the worker-task signals of tasks.
type taskEnv struct {
	*env
	tasks *workertasks.Service
}

func newTaskEnv(t *testing.T) *taskEnv {
	t.Helper()

	var tasks *workertasks.Service

	e := newEnvWrapped(t, nil, func(h *agentws.Handler) { h.SetWorkerTasks(tasks) }, func(d db.Service) db.Service {
		tasks = workertasks.NewService(d.DB())
		tasks.RegisterKind(workertasks.TaskKind{Name: discoverytask.Kind})

		return d
	})

	return &taskEnv{env: e, tasks: tasks}
}

// scan creates one discovery chunk of org in region, as the scan plan does.
func (e *taskEnv) scan(orgUID, region string) *models.WorkerTask {
	e.t.Helper()

	job := models.NewJob(&orgUID, "network_discovery_agent_plan")
	_, err := e.dbSvc.DB().NewInsert().Model(job).Exec(e.t.Context())
	require.NoError(e.t, err)

	task := models.NewWorkerTask(orgUID, discoverytask.Kind, region)
	task.JobUID = &job.UID
	require.NoError(e.t, e.tasks.Create(e.t.Context(), task))

	return task
}

// taskFrames reads the connection and forwards its tasks-available frames.
func taskFrames(t *testing.T, conn *websocket.Conn) <-chan agentcrypto.ServerFrame {
	t.Helper()

	out := make(chan agentcrypto.ServerFrame, 8)

	go func() {
		defer close(out)

		for {
			var frame agentcrypto.ServerFrame
			if err := wsjson.Read(context.Background(), conn, &frame); err != nil {
				return
			}

			if frame.Type == agentcrypto.MsgTypeTasksAvailable {
				out <- frame
			}
		}
	}()

	return out
}

func expectTaskFrame(t *testing.T, frames <-chan agentcrypto.ServerFrame, within time.Duration) agentcrypto.ServerFrame {
	t.Helper()

	select {
	case frame, ok := <-frames:
		require.True(t, ok, "the connection closed")

		return frame
	case <-time.After(within):
		t.Fatal("no tasks-available frame")

		return agentcrypto.ServerFrame{}
	}
}

func expectNoTaskFrame(t *testing.T, frames <-chan agentcrypto.ServerFrame, d time.Duration) {
	t.Helper()

	select {
	case frame, ok := <-frames:
		if ok {
			t.Fatalf("unexpected tasks-available frame %+v", frame)
		}
	case <-time.After(d):
	}
}

// reconnect opens a signed reconnect and returns the connection, its hello
// read.
func (e *env) reconnect(keys *agentcrypto.AgentKeys, agentUID string) (*websocket.Conn, agentcrypto.ServerFrame) {
	e.t.Helper()
	r := require.New(e.t)

	timestamp := time.Now().UTC().Format(time.RFC3339)
	nonce := "nonce-" + uuid.NewString()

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

// A discovery scan created for the agent's org and region reaches it at once:
// the frame, then its claim finds the first chunk, well within a second.
func TestTaskSignalReachesTheAgent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newTaskEnv(t)

	conn, _, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	frames := taskFrames(t, conn)
	expectNoTaskFrame(t, frames, 100*time.Millisecond)

	started := time.Now()
	task := e.scan(e.org.UID, testRegion)

	frame := expectTaskFrame(t, frames, time.Second)
	r.Equal([]string{discoverytask.Kind}, frame.Kinds)

	claim, err := e.tasks.Claim(t.Context(), &workertasks.WorkerIdentity{
		UID: enrolled.AgentUID, Region: testRegion, OrgUID: e.org.UID, IsAgent: true,
		Kinds: frame.Kinds, Slots: 1,
	})
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
	r.Less(time.Since(started), time.Second)
}

// A task of another org, or of another region of the same org, sends no frame.
func TestTaskSignalStaysScoped(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newTaskEnv(t)

	conn, _, _ := e.enroll(e.mintToken(), "dc1-agent")
	frames := taskFrames(t, conn)

	other := models.NewOrganization("globex", "Globex")
	r.NoError(e.dbSvc.CreateOrganization(t.Context(), other))

	e.scan(other.UID, testRegion)
	e.scan(e.org.UID, "@dc2")
	expectNoTaskFrame(t, frames, 300*time.Millisecond)

	// Positive control.
	e.scan(e.org.UID, testRegion)
	expectTaskFrame(t, frames, time.Second)
}

// An agent that reconnects is told about the task created while it was away,
// right after the hello; with nothing claimable it is told nothing.
func TestTaskSignalAfterReconnect(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newTaskEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	idle, hello := e.reconnect(keys, enrolled.AgentUID)
	r.True(hello.SignalsTasks, "the hello announces the signal")
	r.False(hello.NoWorkerTasks)
	expectNoTaskFrame(t, taskFrames(t, idle), 300*time.Millisecond)
	_ = idle.Close(websocket.StatusNormalClosure, "bye")

	// Created while no connection was there to forward it.
	e.scan(e.org.UID, testRegion)

	back, _ := e.reconnect(keys, enrolled.AgentUID)
	frame := expectTaskFrame(t, taskFrames(t, back), time.Second)
	r.Empty(frame.Kinds, "the post-hello signal names no kind")
}

// A server without the worker-task service (and an older one) does not
// announce the signal: the agent keeps its timer.
func TestHelloWithoutTaskSignal(t *testing.T) {
	t.Parallel()

	e := newEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	require.False(t, e.reconnectHello(keys, enrolled.AgentUID).SignalsTasks)
}

// A system agent is refused worker tasks (noWorkerTasks): it never gets a
// tasks-available frame, not even a broadcast one.
func TestSystemAgentGetsNoTaskSignal(t *testing.T) {
	t.Parallel()

	e := newSysEnv(t)

	conn, _, _ := e.enroll(e.mintSystemToken(systemRegion), "fly-machine-1")
	frames := taskFrames(t, conn)

	e.tasks.Publish(workertasks.Signal{All: true})
	e.tasks.Publish(workertasks.Signal{Org: e.org.UID, Region: systemRegion, Kind: "crawl"})
	expectNoTaskFrame(t, frames, 300*time.Millisecond)
}

// When the post-hello lookup fails, the agent is signaled anyway: a spurious
// claim is cheap, a lost signal strands the work.
func TestTaskSignalWhenTheLookupFails(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newTaskEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	_, err := e.dbSvc.DB().ExecContext(t.Context(), "ALTER TABLE worker_tasks RENAME TO worker_tasks_gone")
	r.NoError(err)

	back, _ := e.reconnect(keys, enrolled.AgentUID)
	expectTaskFrame(t, taskFrames(t, back), time.Second)
}
