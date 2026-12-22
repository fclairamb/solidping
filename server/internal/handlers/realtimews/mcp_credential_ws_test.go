package realtimews_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/auth"
)

// TestServe_MCPCredentialRejectedWith401: an MCP OAuth access token is valid on
// the MCP endpoint only (spec 2026-10-16-12), so the live socket refuses it
// before the upgrade, exactly as RequireAuth does on REST.
func TestServe_MCPCredentialRejectedWith401(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	fx := newWSFixture(t, wsFixtureOpts{})
	fx.seedOrgAndUser(t)

	member, err := fx.dbSvc.GetUserByEmail(ctx, "member@example.com")
	r.NoError(err)

	mcpToken, err := fx.authService.GenerateMCPAccessToken(ctx, member.UID, "test", []string{"mcp:read"},
		"https://solidping.test/api/v1/mcp", time.Hour, "", "dyn-123")
	r.NoError(err)

	fx.dialExpect401(t, &websocket.DialOptions{Subprotocols: []string{"bearer." + mcpToken, "solidping.v2"}})

	// Positive control: a dashboard session opens the socket.
	conn, err := fx.dialOrg(t, "test", fx.token(t))
	r.NoError(err)
	t.Cleanup(func() { _ = conn.CloseNow() })
	r.Equal("hello", readJSON[helloFrame](t, conn).Type)
}

// TestServe_EvidenceTokenRejectedWith403: an evidence token reads the evidence
// API only (spec 2026-12-16-33), so the live socket refuses it before the
// upgrade with the code RequireAuth uses on REST.
func TestServe_EvidenceTokenRejectedWith403(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	fx := newWSFixture(t, wsFixtureOpts{})
	fx.seedOrgAndUser(t)

	member, err := fx.dbSvc.GetUserByEmail(ctx, "member@example.com")
	r.NoError(err)

	evidence, err := fx.authService.CreatePAT(ctx, "test", member.UID,
		auth.CreateTokenRequest{Name: "evidence", Scopes: []string{auth.ScopeEvidenceRead}})
	r.NoError(err)

	conn, resp, err := websocket.Dial(ctx, fx.wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + evidence.Token}},
	})
	if conn != nil {
		_ = conn.CloseNow()
	}

	r.Error(err)
	r.NotNil(resp)

	if resp.Body != nil {
		t.Cleanup(func() { _ = resp.Body.Close() })
	}

	r.Equal(http.StatusForbidden, resp.StatusCode)
}

// TestServe_PersonalAccessTokenOpensSocket: long-lived clients such as the Home
// Assistant integration authenticate with an API token, not a session, and
// receive the same hints.
func TestServe_PersonalAccessTokenOpensSocket(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	fx := newWSFixture(t, wsFixtureOpts{})
	fx.seedOrgAndUser(t)

	member, err := fx.dbSvc.GetUserByEmail(ctx, "member@example.com")
	r.NoError(err)

	pat, err := fx.authService.CreatePAT(ctx, "test", member.UID, auth.CreateTokenRequest{Name: "home-assistant"})
	r.NoError(err)

	conn, resp, err := websocket.Dial(ctx, fx.wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + pat.Token}},
	})
	r.NoError(err)
	t.Cleanup(func() { _ = conn.CloseNow() })

	if resp.Body != nil {
		t.Cleanup(func() { _ = resp.Body.Close() })
	}

	r.Equal("hello", readJSON[helloFrame](t, conn).Type)

	r.NoError(conn.Write(ctx, websocket.MessageText, []byte(`{"type":"subscribe","entity":"checks"}`)))
	r.Equal("subscribed", readJSON[helloFrame](t, conn).Type)
}
