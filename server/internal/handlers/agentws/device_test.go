package agentws_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agentws"
)

const enrollDevicePath = "/api/v1/agent/enroll-device"

// device is a fake board: a key and what it says about itself.
type device struct {
	e    *env
	keys *agentcrypto.AgentKeys
	// description is what the board says it is.
	description models.AgentDescription
	// token is the one of the setup code it was given.
	token string
}

func (e *env) newDevice() *device {
	e.t.Helper()

	keys, err := agentcrypto.GenerateAgentKeys()
	require.NoError(e.t, err)

	return &device{e: e, keys: keys, description: models.AgentDescription{
		Device: "Acme Board", Software: "esp32-agent", CheckTypes: []string{}, Capabilities: []string{models.CapabilityIPv4},
	}}
}

// approve stores the approval the dashboard makes of the device's code.
func (d *device) approve(expiresAt time.Time) {
	d.e.t.Helper()

	hash := agentcrypto.HashDeviceCode(agentcrypto.DeviceCode(d.keys.Ed25519PublicKey))
	row := models.NewAgentEnrollmentToken(d.e.org.UID, testRegion, hash, expiresAt, nil)
	require.NoError(d.e.t, d.e.dbSvc.CreateAgentEnrollmentToken(d.e.t.Context(), row))
}

// signed builds the signed headers of a device call.
func (d *device) signed(method, path string, at time.Time, body []byte) http.Header {
	d.e.t.Helper()

	timestamp, nonce := at.UTC().Format(time.RFC3339), uuid.NewString()
	signature, err := d.keys.SignV2(method, path, timestamp, nonce, body)
	require.NoError(d.e.t, err)

	return http.Header{
		"X-Sp-Timestamp": {timestamp}, "X-Sp-Nonce": {nonce}, "X-Sp-Signature": {signature},
		"X-Sp-Signature-Version": {agentcrypto.SignatureVersionV2},
	}
}

func (d *device) post(headers http.Header, body []byte) (int, agentws.EnrollDeviceResponse) {
	d.e.t.Helper()

	r := require.New(d.e.t)

	req, err := http.NewRequestWithContext(
		d.e.t.Context(), http.MethodPost, d.e.server.URL+enrollDevicePath, bytes.NewReader(body))
	r.NoError(err)

	req.Header = headers

	resp, err := http.DefaultClient.Do(req)
	r.NoError(err)

	defer func() { _ = resp.Body.Close() }()

	var out agentws.EnrollDeviceResponse
	r.NoError(json.NewDecoder(resp.Body).Decode(&out))

	return resp.StatusCode, out
}

func (d *device) body() []byte {
	d.e.t.Helper()

	body, err := json.Marshal(agentws.EnrollDeviceRequest{
		Ed25519PublicKey: d.keys.Ed25519PublicKey, Name: "esp32-7f3a", Version: "0.1.0",
		EnrollmentToken: d.token, AgentDescription: d.description,
	})
	require.NoError(d.e.t, err)

	return body
}

// enroll makes the call a board makes every few seconds.
func (d *device) enroll() (int, agentws.EnrollDeviceResponse) {
	d.e.t.Helper()

	body := d.body()

	return d.post(d.signed(http.MethodPost, enrollDevicePath, time.Now(), body), body)
}

// connect opens the board's socket, with the identity hello read.
func (d *device) connect(agentUID string) *websocket.Conn {
	d.e.t.Helper()

	headers := d.signed(http.MethodGet, "/api/v1/agent/ws", time.Now(), nil)
	headers.Set("X-Sp-Agent-Uid", agentUID)

	conn, _, err := d.e.dial(headers)
	require.NoError(d.e.t, err)

	d.e.t.Cleanup(func() { _ = conn.CloseNow() })

	var hello agentcrypto.ServerFrame
	require.NoError(d.e.t, wsjson.Read(d.e.t.Context(), conn, &hello))
	require.True(d.e.t, hello.AcceptsDescription)

	return conn
}

// claim connects the board, claims once and disconnects.
func (d *device) claim(agentUID string) agentcrypto.ServerFrame {
	d.e.t.Helper()

	conn := d.connect(agentUID)

	defer func() { _ = conn.CloseNow() }()

	return roundTrip(d.e.t, conn, agentcrypto.ClientFrame{
		Type: agentcrypto.MsgTypeClaim, ID: "c1", MaxJobs: 5,
		Capabilities: []string{models.CheckTypeCapability("tcp")},
	})
}

func TestEnrollDevice(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	ctx := t.Context()
	board := e.newDevice()

	status, resp := board.enroll()
	r.Equal(http.StatusAccepted, status)
	r.Equal(agentws.DeviceStatusPending, resp.Status)
	r.Equal(agentcrypto.DeviceCode(board.keys.Ed25519PublicKey), resp.DeviceCode)
	r.Empty(resp.AgentUID)

	rows, err := e.dbSvc.ListAgents(ctx, e.org.UID)
	r.NoError(err)
	r.Empty(rows, "an unapproved device leaves no trace")

	board.approve(time.Now().Add(time.Hour))

	status, _ = e.newDevice().enroll()
	r.Equal(http.StatusAccepted, status, "the approval of one device is no use to another")

	status, resp = board.enroll()
	r.Equal(http.StatusOK, status)
	r.Equal(agentws.DeviceStatusApproved, resp.Status)
	r.Equal(testRegion, resp.Region)
	r.NotEmpty(resp.AgentUID)

	// The answer may be lost on the way: asking again gives the same agent.
	status, again := board.enroll()
	r.Equal(http.StatusOK, status)
	r.Equal(resp, again)

	agent, err := e.dbSvc.GetAgent(ctx, resp.AgentUID)
	r.NoError(err)
	r.Equal(&board.description, agent.Description)
	r.Equal("esp32-7f3a", agent.Name)
	r.Equal(e.org.UID, agent.OrgUID())
	r.Empty(agent.SealingPublicKey)

	// From here on the device is an ordinary returning agent.
	headers := board.signed(http.MethodGet, "/api/v1/agent/ws", time.Now(), nil)
	headers.Set("X-Sp-Agent-Uid", resp.AgentUID)

	conn, _, err := e.dial(headers)
	r.NoError(err)

	defer func() { _ = conn.CloseNow() }()

	var hello agentcrypto.ServerFrame
	r.NoError(wsjson.Read(ctx, conn, &hello))
	r.Equal(resp.AgentUID, hello.AgentUID)

	r.NoError(conn.Close(websocket.StatusNormalClosure, ""))

	// It declared no check type: it gets none, whatever a claim says.
	http1 := e.createCheck("plain", []string{testRegion})
	r.Empty(board.claim(resp.AgentUID).Jobs)

	// A new firmware runs HTTP checks. It gets those of its location, except
	// those with stored credentials.
	board.description.CheckTypes = []string{"http"}
	status, _ = board.enroll()
	r.Equal(http.StatusOK, status)

	sealed, err := credentials.SealForRecipients([]string{board.keys.X25519Recipient}, map[string]any{"password": "x"})
	r.NoError(err)

	secret := models.NewCheck(e.org.UID, "secret", "http")
	secret.Config = models.JSONMap{"url": "https://internal.example.com"}
	secret.Regions = []string{testRegion}
	secret.ConfigSealed = &sealed
	r.NoError(e.dbSvc.CreateCheck(ctx, secret))

	jobs := board.claim(resp.AgentUID)
	r.Len(jobs.Jobs, 1)
	r.Equal(http1.UID, jobs.Jobs[0].CheckUID)

	r.NoError(e.dbSvc.RevokeAgent(ctx, e.org.UID, resp.AgentUID))

	status, _ = board.enroll()
	r.Equal(http.StatusForbidden, status)
}

func TestEnrollDeviceRefusals(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnv(t)
	board := e.newDevice()
	board.approve(time.Now().Add(time.Hour))

	body := board.body()

	// Another key's signature: knowing the public key and the code is not enough.
	thief := e.newDevice()
	status, _ := board.post(thief.signed(http.MethodPost, enrollDevicePath, time.Now(), body), body)
	r.Equal(http.StatusUnauthorized, status)

	status, _ = board.post(board.signed(http.MethodPost, enrollDevicePath, time.Now().Add(-time.Hour), body), body)
	r.Equal(http.StatusUnauthorized, status, "an old signature")

	status, _ = board.post(board.signed(http.MethodPost, enrollDevicePath, time.Now(), []byte("{}")), body)
	r.Equal(http.StatusUnauthorized, status, "a body that was not signed")

	status, _ = board.post(http.Header{}, []byte("not json"))
	r.Equal(http.StatusBadRequest, status)

	board.description.Capabilities = nil
	status, _ = board.enroll()
	r.Equal(http.StatusBadRequest, status, "a device must say what it can do")

	board.description.Capabilities = []string{"Not A Slug"}
	status, _ = board.enroll()
	r.Equal(http.StatusBadRequest, status)

	// Positive control.
	board.description.Capabilities = []string{}
	status, _ = board.enroll()
	r.Equal(http.StatusOK, status)

	late := e.newDevice()
	late.approve(time.Now().Add(-time.Minute))
	status, _ = late.enroll()
	r.Equal(http.StatusAccepted, status, "an expired approval")
}

func TestEnrollDeviceAtAgentCap(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnvWithAgentCap(t, 1)
	first, second := e.newDevice(), e.newDevice()
	first.approve(time.Now().Add(time.Hour))
	second.approve(time.Now().Add(time.Hour))

	status, resp := first.enroll()
	r.Equal(http.StatusOK, status)

	status, _ = second.enroll()
	r.Equal(http.StatusPaymentRequired, status)

	// The refusal did not consume the approval.
	r.NoError(e.dbSvc.RevokeAgent(t.Context(), e.org.UID, resp.AgentUID))

	status, _ = second.enroll()
	r.Equal(http.StatusOK, status)
}

func TestEnrollDeviceWithToken(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	e := newEnvWithAgentCap(t, 1)
	board := e.newDevice()

	mint := func(region string, expiresAt time.Time) string {
		token, hash, err := agentcrypto.GenerateEnrollmentToken()
		r.NoError(err)
		r.NoError(e.dbSvc.CreateAgentEnrollmentToken(
			t.Context(), models.NewAgentEnrollmentToken(e.org.UID, region, hash, expiresAt, nil)))

		return token
	}

	enrolled := func(region string) string {
		status, resp := board.enroll()
		r.Equal(http.StatusOK, status)
		r.Equal(region, resp.Region)

		_, err := e.dbSvc.GetAgentEnrollmentTokenByHash(t.Context(), agentcrypto.HashEnrollmentToken(board.token))
		r.ErrorIs(err, db.ErrEnrollmentTokenInvalid, "the token is used")

		return resp.AgentUID
	}

	board.token = "spe_unknown"
	status, resp := board.enroll()
	r.Equal(http.StatusAccepted, status, "its code can still be approved")
	r.NotEmpty(resp.DeviceCode)

	board.token = mint(testRegion, time.Now().Add(-time.Minute))
	status, _ = board.enroll()
	r.Equal(http.StatusAccepted, status, "an expired token")

	board.token = mint(testRegion, time.Now().Add(time.Hour))
	first := enrolled(testRegion)
	r.Equal(first, enrolled(testRegion), "the answer was lost: the same token gives the same agent")

	thief := e.newDevice()
	thief.token = board.token
	status, _ = thief.enroll()
	r.Equal(http.StatusAccepted, status, "a used token enrolls nobody else")

	board.token = mint(testRegion, time.Now().Add(time.Hour))
	r.Equal(first, enrolled(testRegion), "set up again for the same location")

	const otherRegion = "@attic"

	board.token = mint(otherRegion, time.Now().Add(time.Hour))
	second := enrolled(otherRegion)
	r.NotEqual(first, second, "moved to another location, with a plan of one agent")

	r.NoError(e.dbSvc.RevokeAgent(t.Context(), e.org.UID, second))

	status, _ = board.enroll()
	r.Equal(http.StatusForbidden, status)

	board.token = mint(otherRegion, time.Now().Add(time.Hour))
	third := enrolled(otherRegion)
	r.NotEqual(second, third, "a new token brings a revoked device back")

	rows, err := e.dbSvc.ListAgents(t.Context(), e.org.UID)
	r.NoError(err)
	r.Len(rows, 1)
}
