package agentws_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkmqtt/config"
	"github.com/fclairamb/solidping/server/internal/checkers/configregistry"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Issue #1410 on the agent path: an mqtt check that names an MQTT integration
// with connectionUid ships to an agent with the reference in its wire config
// and the integration's broker settings, password included, in the sealed
// envelope only.

const mqttBrokerPassword = "acme-broker-pw-42"

// createMQTTIntegration stores an MQTT integration whose password sits in its
// private settings, sealed with envelope (an AES-GCM or a plaintext one).
func createMQTTIntegration(
	t *testing.T, e *env, seal func(map[string]any) (string, error),
) *models.Integration {
	t.Helper()

	conn := models.NewIntegration(e.org.UID, models.ConnectionTypeMQTT, "Acme broker")
	conn.Settings = models.JSONMap{"broker_url": "mqtts://broker.acme.com:8884", "username": "acme"}

	envelope, err := seal(map[string]any{"password": mqttBrokerPassword})
	require.NoError(t, err)

	conn.SettingsPrivate = &envelope
	require.NoError(t, e.dbSvc.CreateChannel(t.Context(), conn))

	return conn
}

func createMQTTCheck(t *testing.T, e *env, slug, region, connUID string) *models.Check {
	t.Helper()

	check := models.NewCheck(e.org.UID, slug, "mqtt")
	check.Config = models.JSONMap{"connectionUid": connUID, "topic": "acme/health"}
	check.Regions = []string{region}
	check.ConfirmationPeriodSeconds = 0
	require.NoError(t, e.dbSvc.CreateCheck(t.Context(), check))

	return check
}

// assertConnectionJob checks a dispatched job: the reference in clear, the
// broker settings only in the envelope, and a merged config the agent's mqtt
// checker accepts.
func assertConnectionJob(t *testing.T, job *agentcrypto.AgentJob, connUID string, keys *agentcrypto.AgentKeys) {
	t.Helper()
	r := require.New(t)

	r.Equal(connUID, job.Config["connectionUid"], "the wire config keeps the reference")
	r.NotContains(job.Config, "password")
	r.NotContains(job.Config, "host")
	r.Contains(jsonOf(t, job.Config), "acme/health")
	r.NotContains(jsonOf(t, job.Config), mqttBrokerPassword)

	r.NotNil(job.ConfigSealed, "the integration's settings travel sealed")
	r.NotContains(*job.ConfigSealed, mqttBrokerPassword)

	secrets, err := credentials.UnsealWithIdentity(keys.X25519Identity, *job.ConfigSealed)
	r.NoError(err)
	r.Equal(mqttBrokerPassword, secrets["password"])
	r.Equal("broker.acme.com", secrets["host"])

	// The agent's own claim rules accept the per-claim server blob.
	opened, _, err := credentials.OpenSealedPlaintext(
		*job.ConfigSealed, secrets, configregistry.BindingCheckFor(job.Type, job.Config))
	r.NoError(err)

	merged := credentials.MergeConfig(job.Config, opened)

	cfg := &config.MQTTConfig{}
	r.NoError(cfg.FromMap(merged))
	r.NoError(cfg.Validate(), "the merged config is a plain host-based one")
	r.Empty(cfg.ConnectionUID)
	r.Equal("broker.acme.com", cfg.Host)
	r.Equal(8884, cfg.Port)
	r.True(cfg.TLS)
	r.Equal("acme", cfg.Username)
	r.Equal(mqttBrokerPassword, cfg.Password)
}

func TestMQTTConnectionSealedToASystemAgent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newSysEnv(t)

	conn := createMQTTIntegration(t, e.env, func(secrets map[string]any) (string, error) {
		return e.creds.EncryptForOrg(t.Context(), e.org.UID, secrets)
	})
	createMQTTCheck(t, e.env, "mqtt-conn", systemRegion, conn.UID)

	ws, keys, _ := e.enroll(e.mintSystemToken(systemRegion), "fly-machine-1")

	jobsResp := roundTrip(t, ws, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 5})
	r.Len(jobsResp.Jobs, 1)

	assertConnectionJob(t, &jobsResp.Jobs[0], conn.UID, keys)
}

func TestMQTTConnectionSealedToAnOrgAgent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newEnv(t)

	// The org-agent handler has no master key: the plaintext envelope of a
	// keyless deployment still opens.
	conn := createMQTTIntegration(t, e, credentials.SealPlaintext)
	check := createMQTTCheck(t, e, "mqtt-conn", testRegion, conn.UID)
	plain := e.createConfigCheck("plain", models.JSONMap{"url": "https://acme.com"})

	ws, keys, _ := e.enroll(e.mintToken(), "dc1-agent")

	jobsResp := roundTrip(t, ws, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 5})
	r.Len(jobsResp.Jobs, 2)

	for i := range jobsResp.Jobs {
		job := &jobsResp.Jobs[i]

		switch job.CheckUID {
		case check.UID:
			assertConnectionJob(t, job, conn.UID, keys)
		case plain.UID:
			r.Nil(job.ConfigSealed, "a check without connectionUid keeps the zero-decrypt path")
		}
	}

	// An agent result that echoes the password is stored masked.
	frame := agentcrypto.ClientFrame{
		Type:   agentcrypto.MsgTypeResult,
		ID:     "r1",
		JobUID: jobUID(jobsResp.Jobs, check.UID),
		Status: int(models.ResultStatusDown),
		Output: map[string]any{
			"error":   "not authorized for acme:" + mqttBrokerPassword,
			"message": map[string]any{"echo": mqttBrokerPassword},
		},
		Metrics: map[string]any{"total_ms": 30.0},
	}
	r.Equal(agentcrypto.MsgTypeAck, roundTrip(t, ws, frame).Type)

	got := e.storedResult(check.UID)
	r.NotContains(jsonOf(t, got.Output), mqttBrokerPassword)
	r.Equal("not authorized for acme:***", got.Output["error"])
}

func TestMQTTConnectionUnresolvableIsDroppedWithError(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newEnv(t)

	conn := createMQTTIntegration(t, e, credentials.SealPlaintext)
	check := createMQTTCheck(t, e, "mqtt-conn", testRegion, conn.UID)

	disabled := false
	r.NoError(e.dbSvc.UpdateChannel(t.Context(), conn.UID, &models.IntegrationUpdate{Enabled: &disabled}))

	ws, _, _ := e.enroll(e.mintToken(), "dc1-agent")

	jobsResp := roundTrip(t, ws, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 5})
	r.Empty(jobsResp.Jobs, "a job whose integration does not resolve is never dispatched")

	got := e.storedResult(check.UID)
	r.Equal(int(models.ResultStatusError), *got.Status)
	r.Equal("MQTT integration is disabled", got.Output["error"])
}

// TestMQTTConnectionResultStoredWhenIntegrationIsGone is the failure path of
// the masking: an integration deleted since the claim cannot be recomputed,
// and the result is stored as sent rather than dropped.
func TestMQTTConnectionResultStoredWhenIntegrationIsGone(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newEnv(t)

	conn := createMQTTIntegration(t, e, credentials.SealPlaintext)
	check := createMQTTCheck(t, e, "mqtt-conn", testRegion, conn.UID)

	ws, _, _ := e.enroll(e.mintToken(), "dc1-agent")

	jobsResp := roundTrip(t, ws, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 5})
	r.Len(jobsResp.Jobs, 1)

	r.NoError(e.dbSvc.DeleteChannel(t.Context(), conn.UID))

	frame := agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeResult, ID: "r1", JobUID: jobsResp.Jobs[0].UID,
		Status: int(models.ResultStatusUp), Output: map[string]any{"host": "broker.acme.com"},
	}
	r.Equal(agentcrypto.MsgTypeAck, roundTrip(t, ws, frame).Type)

	got := e.storedResult(check.UID)
	r.JSONEq(jsonOf(t, frame.Output), jsonOf(t, got.Output))
}

func jobUID(jobs []agentcrypto.AgentJob, checkUID string) string {
	for _, job := range jobs {
		if job.CheckUID == checkUID {
			return job.UID
		}
	}

	return ""
}

func TestMQTTConnectionUnresolvableForASystemAgent(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	e := newSysEnv(t)

	conn := createMQTTIntegration(t, e.env, func(secrets map[string]any) (string, error) {
		return e.creds.EncryptForOrg(t.Context(), e.org.UID, secrets)
	})
	check := createMQTTCheck(t, e.env, "mqtt-conn", systemRegion, conn.UID)
	r.NoError(e.dbSvc.DeleteChannel(t.Context(), conn.UID))

	ws, _, _ := e.enroll(e.mintSystemToken(systemRegion), "fly-machine-1")

	jobsResp := roundTrip(t, ws, agentcrypto.ClientFrame{Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 5})
	r.Empty(jobsResp.Jobs)

	got := e.storedResult(check.UID)
	r.Equal(int(models.ResultStatusError), *got.Status)
	r.Equal("MQTT integration not found", got.Output["error"])
}
