package backend_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
)

// TestFetchReleaseFollowsTheRedirect: the agent signs a GET to the release
// route, follows the server's redirect and never forwards its signed headers
// to the release host (spec 2026-12-01-05).
func TestFetchReleaseFollowsTheRedirect(t *testing.T) {
	t.Parallel()

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	agentUID := uuid.NewString()

	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if req.Header.Get("X-Sp-Signature") != "" || req.Header.Get("X-Sp-Agent-Uid") != "" {
			writer.WriteHeader(http.StatusTeapot)

			return
		}

		_, _ = io.WriteString(writer, "asset:"+req.URL.Path)
	}))
	t.Cleanup(upstream.Close)

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		verifyErr := agents.VerifySignatureV2(keys.Ed25519PublicKey, req.Method, req.URL.RequestURI(),
			req.Header.Get("X-Sp-Timestamp"), req.Header.Get("X-Sp-Nonce"), nil, req.Header.Get("X-Sp-Signature"))
		if verifyErr != nil || req.Header.Get("X-Sp-Agent-Uid") != agentUID {
			writer.WriteHeader(http.StatusUnauthorized)

			return
		}

		if req.URL.Path != "/api/v1/agent/releases/1.2.3/solidping-checksums.txt" {
			writer.WriteHeader(http.StatusNotFound)

			return
		}

		http.Redirect(writer, req, upstream.URL+"/v1.2.3/solidping-checksums.txt", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)

	wsBackend := backend.NewWSBackend(server.URL, "", "agent",
		&backend.Identity{AgentKeys: *keys, AgentUID: agentUID}, nil)

	body, err := wsBackend.FetchRelease(t.Context(), "1.2.3", "solidping-checksums.txt")
	require.NoError(t, err)

	content, err := io.ReadAll(body)
	require.NoError(t, err)
	require.NoError(t, body.Close())
	require.Equal(t, "asset:/v1.2.3/solidping-checksums.txt", string(content))

	_, err = wsBackend.FetchRelease(t.Context(), "1.2.3", "solidping-linux-mips.gz")
	require.ErrorIs(t, err, backend.ErrReleaseDownload)
}

func TestFetchReleaseNeedsAnIdentity(t *testing.T) {
	t.Parallel()

	keys, err := agents.GenerateAgentKeys()
	require.NoError(t, err)

	wsBackend := backend.NewWSBackend("http://127.0.0.1:1", "", "agent", &backend.Identity{AgentKeys: *keys}, nil)

	_, err = wsBackend.FetchRelease(t.Context(), "1.2.3", "solidping-checksums.txt")
	require.ErrorIs(t, err, backend.ErrNotEnrolled)
}
