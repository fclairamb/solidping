package checkworker

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/notifier"

	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
)

// This file covers issue #1410 on the in-process path: an mqtt check that
// names an MQTT integration with connectionUid runs against the integration's
// broker, its stored rows keep the reference, and the resolved password is
// masked wherever it could leak.

// credsBroker is a minimal MQTT 3.1.1 broker that records the credentials of
// each CONNECT, echoes a PUBLISH back (roundtrip), and answers a SUBSCRIBE with
// a retained-like message (subscribe mode).
type credsBroker struct {
	mu        sync.Mutex
	passwords []string
	message   []byte
}

func (b *credsBroker) start(t *testing.T) (string, int) {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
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

func (b *credsBroker) lastPassword() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.passwords) == 0 {
		return ""
	}

	return b.passwords[len(b.passwords)-1]
}

func (b *credsBroker) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	var topic string

	for {
		pkt, err := packets.ReadPacket(conn)
		if err != nil {
			return
		}

		switch p := pkt.(type) {
		case *packets.ConnectPacket:
			b.mu.Lock()
			b.passwords = append(b.passwords, string(p.Password))
			b.mu.Unlock()

			ack, _ := packets.NewControlPacket(packets.Connack).(*packets.ConnackPacket)
			_ = ack.Write(conn)
		case *packets.SubscribePacket:
			topic = p.Topics[0]
			ack, _ := packets.NewControlPacket(packets.Suback).(*packets.SubackPacket)
			ack.MessageID = p.MessageID
			ack.ReturnCodes = []byte{1}
			_ = ack.Write(conn)

			if b.message != nil {
				out, _ := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
				out.TopicName = topic
				out.Payload = b.message
				_ = out.Write(conn)
			}
		case *packets.PublishPacket:
			ack, _ := packets.NewControlPacket(packets.Puback).(*packets.PubackPacket)
			ack.MessageID = p.MessageID
			_ = ack.Write(conn)

			out, _ := packets.NewControlPacket(packets.Publish).(*packets.PublishPacket)
			out.TopicName = topic
			out.Payload = p.Payload
			_ = out.Write(conn)
		case *packets.PingreqPacket:
			_ = packets.NewControlPacket(packets.Pingresp).Write(conn)
		case *packets.DisconnectPacket:
			return
		}
	}
}

type mqttConnFixture struct {
	runner *CheckWorker
	db     *sqlite.Service
	creds  credentials.Service
	org    *models.Organization
	logs   *bytes.Buffer
}

func newMQTTConnFixture(t *testing.T) *mqttConnFixture {
	t.Helper()

	ctx := context.Background()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(make([]byte, 32), credentials.NewParamStore(dbSvc))
	require.NoError(t, err)

	cfg := &config.Config{
		Server: config.ServerConfig{
			CheckWorker: config.CheckWorkerConfig{Nb: 1, FetchMaxAhead: time.Minute},
		},
	}

	svcList := services.NewRegistry()
	checkJobSvc := checkjobsvc.NewService(dbSvc.DB())
	svcList.CheckJobs = checkJobSvc
	svcList.Credentials = creds

	eventNotifier := notifier.NewLocalEventNotifier()
	t.Cleanup(func() { _ = eventNotifier.Close() })
	svcList.EventNotifier = eventNotifier

	runner := NewCheckWorker(dbSvc, cfg, svcList, checkJobSvc)

	worker := models.NewWorker("mqtt-conn-worker", "MQTT Conn Worker")
	_, err = dbSvc.DB().NewInsert().Model(worker).Exec(ctx)
	require.NoError(t, err)
	runner.setWorker(worker)

	org := models.NewOrganization("mqtt-conn", "")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	logs := &bytes.Buffer{}

	return &mqttConnFixture{runner: runner, db: dbSvc, creds: creds, org: org, logs: logs}
}

// integration stores an MQTT integration with its password in the encrypted
// private settings, as the integrations API does.
func (f *mqttConnFixture) integration(t *testing.T, host string, port int, password string) *models.Integration {
	t.Helper()

	conn := models.NewIntegration(f.org.UID, models.ConnectionTypeMQTT, "Acme broker")
	conn.Settings = models.JSONMap{
		"broker_url": "mqtt://" + net.JoinHostPort(host, strconv.Itoa(port)),
		"username":   "acme",
		"client_id":  "solidping-channel",
	}
	f.setPassword(t, conn, password)
	require.NoError(t, f.db.CreateChannel(context.Background(), conn))

	return conn
}

func (f *mqttConnFixture) setPassword(t *testing.T, conn *models.Integration, password string) {
	t.Helper()

	envelope, err := f.creds.EncryptForOrg(context.Background(), f.org.UID, map[string]any{"password": password})
	require.NoError(t, err)

	conn.SettingsPrivate = &envelope
}

// run claims every due job and executes it, logging at debug level into
// f.logs. It returns the number of jobs claimed.
func (f *mqttConnFixture) run(t *testing.T) int {
	t.Helper()

	ctx := context.Background()
	logger := slog.New(slog.NewJSONHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	jobs, _, err := f.runner.backend.ClaimJobs(ctx, f.runner.getWorker().UID, nil, 10, 10, time.Minute)
	require.NoError(t, err)

	for _, job := range jobs {
		require.NoError(t, f.runner.executeJob(ctx, logger, job))
	}

	return len(jobs)
}

func (f *mqttConnFixture) results(t *testing.T, checkUID string) []*models.Result {
	t.Helper()

	var rows []*models.Result
	require.NoError(t, f.db.DB().NewSelect().Model(&rows).
		Where("check_uid = ?", checkUID).Where("period_type = ?", models.PeriodTypeRaw).
		Where("status != ?", int(models.ResultStatusCreated)).
		Order("created_at ASC").Scan(context.Background()))

	return rows
}

func (f *mqttConnFixture) makeDue(t *testing.T, checkUID string) {
	t.Helper()

	due := time.Now().Add(-time.Second)

	_, err := f.db.DB().NewUpdate().Model((*models.CheckJob)(nil)).
		Set("scheduled_at = ?", due).
		Set("effective_scheduled_at = ?", due).
		Set("lease_worker_uid = NULL").
		Set("lease_expires_at = NULL").
		Where("check_uid = ?", checkUID).
		Exec(context.Background())
	require.NoError(t, err)
}

func (f *mqttConnFixture) assertNoPasswordStored(t *testing.T, checkUID, password string) {
	t.Helper()

	check, err := f.db.GetCheck(context.Background(), f.org.UID, checkUID)
	require.NoError(t, err)

	blob, err := json.Marshal(check.Config)
	require.NoError(t, err)
	require.NotContains(t, string(blob), password, "checks.config")

	var jobs []models.CheckJob
	require.NoError(t, f.db.DB().NewSelect().Model(&jobs).Where("check_uid = ?", checkUID).Scan(context.Background()))

	for i := range jobs {
		jobBlob, mErr := json.Marshal(jobs[i].Config)
		require.NoError(t, mErr)
		require.NotContains(t, string(jobBlob), password, "check_jobs.config")
	}

	for _, row := range f.results(t, checkUID) {
		out, mErr := json.Marshal(row.Output)
		require.NoError(t, mErr)
		require.NotContains(t, string(out), password, "results.output")
	}

	require.NotContains(t, f.logs.String(), password, "worker logs")
}

//nolint:paralleltest // shares an in-memory database per test, not across tests
func TestMQTTConnectionRoundtripAndPasswordChange(t *testing.T) {
	r := require.New(t)
	f := newMQTTConnFixture(t)
	broker := &credsBroker{}
	host, port := broker.start(t)

	conn := f.integration(t, host, port, "first-broker-pw")
	check := seedRefCheck(t, context.Background(), f.db, f.org.UID, "mqtt-conn-roundtrip", "mqtt",
		models.JSONMap{"connectionUid": conn.UID, "timeout": "2s"})

	r.Equal(1, f.run(t))

	rows := f.results(t, check.UID)
	r.Len(rows, 1)
	r.Equal(int(models.ResultStatusUp), *rows[0].Status, "output: %v", rows[0].Output)
	r.Equal("first-broker-pw", broker.lastPassword())

	// Changing the integration's password reaches the next run without
	// touching the check.
	f.setPassword(t, conn, "second-broker-pw")
	r.NoError(f.db.UpdateChannel(context.Background(), conn.UID, &models.IntegrationUpdate{
		SettingsPrivate: conn.SettingsPrivate,
	}))
	f.makeDue(t, check.UID)

	r.Equal(1, f.run(t))
	r.Equal("second-broker-pw", broker.lastPassword())

	f.assertNoPasswordStored(t, check.UID, "first-broker-pw")
	f.assertNoPasswordStored(t, check.UID, "second-broker-pw")
	r.Contains(f.logs.String(), "Executing check job")
	r.Contains(f.logs.String(), conn.UID, "the log line shows the reference")
}

//nolint:paralleltest // shares an in-memory database per test, not across tests
func TestMQTTConnectionSubscribeMasksEchoedPassword(t *testing.T) {
	r := require.New(t)
	f := newMQTTConnFixture(t)
	broker := &credsBroker{message: []byte(`{"state":"ok","note":"login acme/echoed-broker-pw"}`)}
	host, port := broker.start(t)

	conn := f.integration(t, host, port, "echoed-broker-pw")
	check := seedRefCheck(t, context.Background(), f.db, f.org.UID, "mqtt-conn-subscribe", "mqtt",
		models.JSONMap{"connectionUid": conn.UID, "mode": "subscribe", "topic": "acme/device/state", "timeout": "2s"})

	r.Equal(1, f.run(t))

	rows := f.results(t, check.UID)
	r.Len(rows, 1)
	r.Equal(int(models.ResultStatusUp), *rows[0].Status, "output: %v", rows[0].Output)
	r.Equal("echoed-broker-pw", broker.lastPassword())

	out, err := json.Marshal(rows[0].Output)
	r.NoError(err)
	r.Contains(string(out), "***", "the echoed password is masked")

	f.assertNoPasswordStored(t, check.UID, "echoed-broker-pw")
}

//nolint:paralleltest // shares an in-memory database per test, not across tests
func TestMQTTConnectionUnresolvableGivesErrorResult(t *testing.T) {
	r := require.New(t)
	f := newMQTTConnFixture(t)
	broker := &credsBroker{}
	host, port := broker.start(t)

	conn := f.integration(t, host, port, "gone-broker-pw")
	check := seedRefCheck(t, context.Background(), f.db, f.org.UID, "mqtt-conn-gone", "mqtt",
		models.JSONMap{"connectionUid": conn.UID})

	r.NoError(f.db.DeleteChannel(context.Background(), conn.UID))

	before := time.Now()

	r.Zero(f.run(t), "the job never reaches a runner")

	rows := f.results(t, check.UID)
	r.Len(rows, 1)
	r.Equal(int(models.ResultStatusError), *rows[0].Status)
	r.Equal("MQTT integration not found", rows[0].Output["error"])
	r.Empty(broker.lastPassword(), "nothing dialed the broker")

	var jobs []models.CheckJob
	r.NoError(f.db.DB().NewSelect().Model(&jobs).Where("check_uid = ?", check.UID).Scan(context.Background()))
	r.Len(jobs, 1)
	r.NotNil(jobs[0].ScheduledAt)
	r.True(jobs[0].ScheduledAt.After(before), "the job is rescheduled")
}
