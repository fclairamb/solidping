// Package agentreleases serves the release download route a self-updating
// agent fetches its new binary through (spec 2026-12-01-05): a signed GET
// answered with a 307 to the GitHub release asset, like the agent registry's
// blob redirects.
//
// The route requires the agent's Ed25519 signed headers, the same as the
// WebSocket handshake, so it is not an open redirector, and only forwards
// the Linux binaries and the checksums file of a strict release version.
package agentreleases

import (
	"net/http"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/agentupdate"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/agentauth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// Path is the route, relative to /api/v1.
const Path = "/agent/releases/:version/:asset"

// Handler serves GET /api/v1/agent/releases/{version}/{asset}.
type Handler struct {
	base.HandlerBase
	auth *agentauth.Authenticator
}

// NewHandler builds the handler over the agent store and replay guard.
func NewHandler(cfg *config.Config, store agentauth.AgentStore, nonces agents.NonceGuard) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		auth:        agentauth.New(store, nonces),
	}
}

// Register mounts the route on the /api/v1 group.
func (h *Handler) Register(api *httpx.Group) {
	api.GET(Path, h.Download)
}

// Download answers 307 to the release asset: 401 without a valid agent
// signature, 400 for a version that is not a strict release or an asset that
// is not forwarded.
func (h *Handler) Download(writer http.ResponseWriter, req *http.Request) error {
	if _, err := h.auth.Authenticate(req); err != nil {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Invalid agent signature")
	}

	version, ok := agentupdate.ReleaseVersion(httpx.Param(req, "version"))
	if !ok {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"version must be a release version (x.y.z)")
	}

	asset := httpx.Param(req, "asset")
	if !agentupdate.ValidAsset(asset) {
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"asset must be solidping-linux-{amd64,arm64,riscv64}.gz or solidping-checksums.txt")
	}

	writer.Header().Set("Location", agentupdate.ReleaseAssetURL(version, asset))
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(http.StatusTemporaryRedirect)

	return nil
}
