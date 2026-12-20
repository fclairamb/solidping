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
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/agentws"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

const discoveryKind = "discovery"

// taskEnv is env with a worker-task service wired into the handler.
type taskEnv struct {
	*env

	tasks *workertasks.Service
}

func newTaskEnv(t *testing.T) *taskEnv {
	t.Helper()

	var (
		dbSvc db.Service
		tasks *workertasks.Service
	)

	e := newEnvWrapped(t, nil, func(handler *agentws.Handler) {
		tasks = workertasks.NewService(dbSvc.DB())
		tasks.RegisterKind(workertasks.TaskKind{Name: discoveryKind})
		handler.SetWorkerTasks(tasks)
	}, func(wrapped db.Service) db.Service {
		dbSvc = wrapped

		return wrapped
	})

	return &taskEnv{env: e, tasks: tasks}
}

// scan creates a pending discovery task of org in region.
func (e *taskEnv) scan(orgUID, region string) *models.WorkerTask {
	e.t.Helper()

	job := models.NewJob(&orgUID, "discovery")
	_, err := e.dbSvc.DB().NewInsert().Model(job).Exec(e.t.Context())
	require.NoError(e.t, err)

	task := models.NewWorkerTask(orgUID, discoveryKind, region)
	task.JobUID = &job.UID
	require.NoError(e.t, e.tasks.Create(e.t.Context(), task))

	return task
}

// taskFrames pumps conn's tasks-available frames into a channel for the life
// of the connection (a canceled read would close it).
func taskFrames(t *testing.T, conn *websocket.Conn) <-chan agentcrypto.ServerFrame {
	t.Helper()

	frames := make(chan agentcrypto.ServerFrame, 16)

	go func() {
		for {
			var frame agentcrypto.ServerFrame
			if err := wsjson.Read(context.WithoutCancel(t.Context()), conn, &frame); err != nil {
				return
			}

			if frame.Type == agentcrypto.MsgTypeTasksAvailable {
				frames <- frame
			}
		}
	}()

	return frames
}

func nextTaskFrame(t *testing.T, frames <-chan agentcrypto.ServerFrame, within time.Duration) agentcrypto.ServerFrame {
	t.Helper()

	select {
	case frame := <-frames:
		return frame
	case <-time.After(within):
		t.Fatal("no tasks-available frame")

		return agentcrypto.ServerFrame{}
	}
}

func noTaskFrame(t *testing.T, frames <-chan agentcrypto.ServerFrame, during time.Duration) {
	t.Helper()

	select {
	case frame := <-frames:
		t.Fatalf("unexpected tasks-available %+v", frame)
	case <-time.After(during):
	}
}

// reconnect reconnects an enrolled agent and returns its connection and hello.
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

// A discovery scan created for the agent's org and region reaches the agent
// as a tasks-available frame, and the claim that follows gets its first chunk
// within a second (spec 2026-12-19-01).
func TestTaskSignalReachesTheAgent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newTaskEnv(t)

	conn, _, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	frames := taskFrames(t, conn)

	started := time.Now()
	task := e.scan(e.org.UID, testRegion)

	frame := nextTaskFrame(t, frames, time.Second)
	r.Equal([]string{discoveryKind}, frame.Kinds)

	claim, err := e.tasks.Claim(t.Context(), &workertasks.WorkerIdentity{
		UID: enrolled.WorkerUID, Region: testRegion, OrgUID: e.org.UID, IsAgent: true,
		Kinds: frame.Kinds, Slots: 1,
	})
	r.NoError(err)
	r.Equal(task.UID, claim.UID)
	r.Less(time.Since(started), time.Second)
}

// A task of another org, or of another region, sends the agent nothing.
func TestTaskSignalIsScoped(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newTaskEnv(t)

	conn, _, _ := e.enroll(e.mintToken(), "dc1-agent")
	frames := taskFrames(t, conn)

	other := models.NewOrganization("globex", "Globex")
	r.NoError(e.dbSvc.CreateOrganization(t.Context(), other))

	e.scan(other.UID, testRegion)
	e.scan(e.org.UID, "@dc2")
	noTaskFrame(t, frames, 300*time.Millisecond)

	// Positive control: the agent's own scan does reach it.
	e.scan(e.org.UID, testRegion)
	nextTaskFrame(t, frames, time.Second)
}

// An agent that reconnects is signaled right after the hello when a task was
// created while it was away, and not when nothing is claimable.
func TestTaskSignalAfterReconnect(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newTaskEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	// Nothing claimable: no frame after the hello.
	idle, hello := e.reconnect(keys, enrolled.AgentUID)
	r.True(hello.SignalsTasks, "the hello announces the task signal")
	r.False(hello.NoWorkerTasks)
	noTaskFrame(t, taskFrames(t, idle), 300*time.Millisecond)
	_ = idle.Close(websocket.StatusNormalClosure, "bye")

	// A scan created while the agent is away.
	time.Sleep(100 * time.Millisecond)
	e.scan(e.org.UID, testRegion)

	back, _ := e.reconnect(keys, enrolled.AgentUID)
	frame := nextTaskFrame(t, taskFrames(t, back), time.Second)
	r.Equal([]string{discoveryKind}, frame.Kinds)
}

// Without a worker-task service the handler announces no signal: the agents
// keep polling.
func TestHelloWithoutTaskSignal(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newEnv(t)

	conn, keys, enrolled := e.enroll(e.mintToken(), "dc1-agent")
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	_, hello := e.reconnect(keys, enrolled.AgentUID)
	r.False(hello.SignalsTasks)
}

// A system agent gets no worker tasks: no signalsTasks, no tasks-available.
func TestSystemAgentGetsNoTaskSignal(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	var tasks *workertasks.Service

	e := newSysEnvConfigured(t, func(handler *agentws.Handler, dbSvc *sqlite.Service) {
		tasks = workertasks.NewService(dbSvc.DB())
		tasks.RegisterKind(workertasks.TaskKind{Name: discoveryKind})
		handler.SetWorkerTasks(tasks)
	})

	conn, keys, enrolled := e.enroll(e.mintSystemToken(systemRegion), "fly-machine-1")
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	sysConn, hello := e.reconnect(keys, enrolled.AgentUID)
	r.True(hello.NoWorkerTasks)
	r.False(hello.SignalsTasks)

	frames := taskFrames(t, sysConn)

	job := models.NewJob(&e.org.UID, "discovery")
	_, err := e.dbSvc.DB().NewInsert().Model(job).Exec(t.Context())
	r.NoError(err)

	task := models.NewWorkerTask(e.org.UID, discoveryKind, systemRegion)
	task.JobUID = &job.UID
	r.NoError(tasks.Create(t.Context(), task))

	noTaskFrame(t, frames, 300*time.Millisecond)
}
