package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/files/signedurl"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/jwtring"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/oauth"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/uptimereport"
)

// The JWT signing key ring (spec 2026-12-20-02).

// envJWTSecret is the deprecated variable the ring imports once.
const envJWTSecret = "SP_AUTH_JWT_SECRET"

// jwtSessionKeyRetention is how long a retired session key keeps verifying: the
// longest lifetime of a bearer token (session access, impersonation, MCP access)
// or a purpose token (2FA, passkey ceremonies, TOTP setup), computed from the
// constants of the code that signs. Purpose tokens all live under 30 minutes.
func jwtSessionKeyRetention(cfg *config.Config) time.Duration {
	return max(cfg.Auth.AccessTokenExpiry, auth.ImpersonationTTL, oauth.AccessTokenTTL)
}

// jwtLinkKeyRetention is how long a retired link key keeps verifying: the
// longest lifetime of a link sent in a mail or a message, computed from the
// constants of the code that signs. The signed file URLs and the status-page
// subscriber links are the longest.
func jwtLinkKeyRetention() time.Duration {
	longest := max(
		incidentlinks.AckTokenTTL,
		incidentlinks.MattermostActionTTL,
		incidentlinks.StatusSubscriberTokenTTL,
		notifications.UnsubscribeTokenLifetime,
		uptimereport.UnsubscribeTokenTTL,
		signedurl.MaxSignedURLTTL,
	)

	return longest
}

// NewJWTRing builds the session and link rings over db (the sealing decorator
// in production, so the secrets are sealed under the system data key).
func NewJWTRing(cfg *config.Config, dbSvc db.Service) *jwtring.Set {
	rings := jwtring.NewSet(dbSvc, jwtSessionKeyRetention(cfg), jwtLinkKeyRetention())
	rings.SetLegacySource(func() string { return legacyJWTSecret(cfg) })

	return rings
}

// installJWTRings makes the rings the key sources of the configuration.
func installJWTRings(cfg *config.Config, rings *jwtring.Set) {
	cfg.Auth.Keys = rings.Session
	cfg.Auth.LinkKeys = rings.Link
}

// legacyJWTSecret is the pre-ring secret of the configuration: empty for a
// known public placeholder, which is never imported.
func legacyJWTSecret(cfg *config.Config) string {
	if config.IsPlaceholderJWTSecret(cfg.Auth.JWTSecret) {
		return ""
	}

	return cfg.Auth.JWTSecret
}

// initJWTRing is the startup of the ring, after the system configuration is
// overlaid: it imports SP_AUTH_JWT_SECRET (or the secret older versions stored)
// once as a retired key, creates the active key when there is none, and drops
// the stored auth.jwt_secret parameter. It returns the imported secret, which
// the OVH delivery-receipt token of an upgrading instance is derived from.
func (s *Server) initJWTRing(ctx context.Context, cfg *config.Config) (string, error) {
	legacy := legacyJWTSecret(cfg)

	if legacy != "" && cfg.Auth.JWTSecret == os.Getenv(envJWTSecret) {
		slog.WarnContext(ctx, envJWTSecret+" is deprecated: the server now signs with a key ring in the database "+
			"(rotate it with `solidping jwt-keys rotate`). The value is imported once as a key that only verifies "+
			"what was signed before; remove the variable.")
	}

	if err := s.jwtRing.Bootstrap(ctx, legacy); err != nil {
		return "", fmt.Errorf("init jwt signing keys: %w", err)
	}

	// The stored secret is imported: it must not stay, or a plaintext copy of a
	// retired key would outlive the ring's own sealing.
	if err := s.dbService.DeleteSystemParameter(ctx, string(systemconfig.KeyJWTSecret)); err != nil {
		slog.WarnContext(ctx, "cannot remove the imported auth.jwt_secret parameter", "error", err)
	}

	return legacy, nil
}

// jwtKeyInfo is one key in the API and CLI listing. It never carries the secret.
type jwtKeyInfo = jwtring.Info

// JWTKeysResponse is the body of GET /api/v1/system/jwt-keys.
type JWTKeysResponse struct {
	Keys []jwtKeyInfo `json:"keys"`
}

// JWTKeyRotateResponse is the body of POST /api/v1/system/jwt-keys/rotate.
type JWTKeyRotateResponse struct {
	Rotated []jwtring.Rotated `json:"rotated"`
}

// listJWTKeys is GET /api/v1/system/jwt-keys (super admin).
func (s *Server) listJWTKeys(writer http.ResponseWriter, req *http.Request) error {
	keys, err := s.jwtRing.List(req.Context())
	if err != nil {
		return err
	}

	return writeJSON(writer, http.StatusOK, JWTKeysResponse{Keys: keys})
}

// rotateJWTKey is POST /api/v1/system/jwt-keys/rotate (super admin). The
// optional `type` query parameter (session or link) rotates one ring; without
// it both rotate.
func (s *Server) rotateJWTKey(writer http.ResponseWriter, req *http.Request) error {
	var keyTypes []models.JWTKeyType

	if raw := req.URL.Query().Get("type"); raw != "" {
		keyType := models.JWTKeyType(raw)
		if _, err := s.jwtRing.Ring(keyType); err != nil {
			return writeJSON(writer, http.StatusBadRequest, map[string]string{
				"title": "Unknown key type", "code": "VALIDATION_ERROR",
				"detail": "type must be session or link",
			})
		}

		keyTypes = append(keyTypes, keyType)
	}

	rotated, err := s.jwtRing.Rotate(req.Context(), keyTypes...)
	if err != nil {
		return err
	}

	for i := range rotated {
		s.auditJWTKey(req, models.EventTypeJWTKeyRotated, rotated[i].Type, rotated[i].KID, "api")
	}

	return writeJSON(writer, http.StatusOK, JWTKeyRotateResponse{Rotated: rotated})
}

// revokeJWTKey is DELETE /api/v1/system/jwt-keys/:kid (super admin).
func (s *Server) revokeJWTKey(writer http.ResponseWriter, req *http.Request) error {
	kid := httpx.Param(req, "kid")

	keyType, err := s.jwtRing.Revoke(req.Context(), kid)

	switch {
	case errors.Is(err, jwtring.ErrKeyNotFound):
		return writeJSON(writer, http.StatusNotFound, map[string]string{"error": "key not found"})
	case err != nil:
		return err
	}

	s.auditJWTKey(req, models.EventTypeJWTKeyRevoked, string(keyType), kid, "api")
	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// auditJWTKey records a rotation or revocation in the audit trail of the
// organization the super admin is signed in to, and in the log.
func (s *Server) auditJWTKey(req *http.Request, eventType models.EventType, keyType, kid, trigger string) {
	ctx := req.Context()

	slog.WarnContext(ctx, "jwt signing key "+string(eventType), "type", keyType, "kid", kid, "trigger", trigger)

	claims, ok := middleware.GetClaimsFromContext(ctx)
	if !ok {
		return
	}

	org, err := s.dbService.GetOrganizationBySlug(ctx, claims.OrgSlug)
	if err != nil || org == nil {
		return
	}

	audit.Record(ctx, s.dbService, org.UID, eventType,
		audit.Target{Type: "jwt_key", UID: kid, Name: kid},
		models.JSONMap{"kid": kid, "type": keyType, "trigger": trigger})
}

// AuditJWTKeyCLI records a rotation or revocation made with `solidping
// jwt-keys` (no request, no signed-in organization): the same event the API
// writes, with a system actor and trigger "cli", in every organization's trail
// since the key is shared by all of them.
func AuditJWTKeyCLI(ctx context.Context, dbSvc db.Service, eventType models.EventType, keyType, kid string) {
	slog.WarnContext(ctx, "jwt signing key "+string(eventType), "type", keyType, "kid", kid, "trigger", "cli")

	orgs, err := dbSvc.ListOrganizations(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list organizations to audit a jwt key change", "error", err)

		return
	}

	ctx = audit.WithActor(ctx, audit.Actor{Type: models.ActorTypeSystem})

	for _, org := range orgs {
		audit.Record(ctx, dbSvc, org.UID, eventType,
			audit.Target{Type: "jwt_key", UID: kid, Name: kid},
			models.JSONMap{"kid": kid, "type": keyType, "trigger": "cli"})
	}
}

func writeJSON(writer http.ResponseWriter, status int, body any) error {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)

	return json.NewEncoder(writer).Encode(body)
}

// OpenJWTRing opens the rings for the `solidping jwt-keys` commands: the same
// database, sealed with the same master key as the server.
func OpenJWTRing(cfg *config.Config, dbSvc db.Service) (*jwtring.Set, error) {
	sealed, err := BuildSystemParamSealer(cfg, dbSvc)
	if err != nil {
		return nil, err
	}

	return NewJWTRing(cfg, sealed), nil
}
