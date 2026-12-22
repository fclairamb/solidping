package app

import (
	"context"
	"database/sql"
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
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/oauth"
	"github.com/fclairamb/solidping/server/internal/signingring"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/uptimereport"
)

// The signing key ring (spec 2026-12-20-02).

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

// NewSigningKeyRing builds the session and link rings over db (the sealing decorator
// in production, so the secrets are sealed under the system data key).
func NewSigningKeyRing(cfg *config.Config, dbSvc db.Service) *signingring.Set {
	rings := signingring.NewSet(dbSvc, jwtSessionKeyRetention(cfg), jwtLinkKeyRetention())
	rings.SetLegacySource(func() string { return legacyJWTSecret(cfg) })

	return rings
}

// installSigningKeyRings makes the rings the key sources of the configuration.
func installSigningKeyRings(cfg *config.Config, rings *signingring.Set) {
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

// initSigningKeyRing is the startup of the ring, after the system configuration is
// overlaid: it imports SP_AUTH_JWT_SECRET (or the secret older versions stored)
// once as a retired key, creates the active key when there is none, and drops
// the stored auth.jwt_secret parameter. It returns the imported secret, which
// the OVH delivery-receipt token of an upgrading instance is derived from.
func (s *Server) initSigningKeyRing(ctx context.Context, cfg *config.Config) (string, error) {
	legacy := legacyJWTSecret(cfg)

	if legacy != "" && cfg.Auth.JWTSecret == os.Getenv(envJWTSecret) {
		slog.WarnContext(ctx, envJWTSecret+" is deprecated: the server now signs with a key ring in the database "+
			"(rotate it with `solidping signing-keys rotate`). The value is imported once as a key that only verifies "+
			"what was signed before; remove the variable.")
	}

	if err := s.signingKeyRing.Bootstrap(ctx, legacy); err != nil {
		return "", fmt.Errorf("init signing keys: %w", err)
	}

	// The stored secret is imported: it must not stay, or a plaintext copy of a
	// retired key would outlive the ring's own sealing. Most starts have none:
	// ErrNoRows is the normal case, not a failure.
	err := s.dbService.DeleteSystemParameter(ctx, string(systemconfig.KeyJWTSecret))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		slog.WarnContext(ctx, "cannot remove the imported auth.jwt_secret parameter", "error", err)
	}

	return legacy, nil
}

// signingKeyInfo is one key in the API and CLI listing. It never carries the secret.
type signingKeyInfo = signingring.Info

// SigningKeysResponse is the body of GET /api/v1/system/signing-keys.
type SigningKeysResponse struct {
	Keys []signingKeyInfo `json:"keys"`
}

// SigningKeyRotateResponse is the body of POST /api/v1/system/signing-keys/rotate.
type SigningKeyRotateResponse struct {
	Rotated []signingring.Rotated `json:"rotated"`
}

// listSigningKeys is GET /api/v1/system/signing-keys (super admin).
func (s *Server) listSigningKeys(writer http.ResponseWriter, req *http.Request) error {
	keys, err := s.signingKeyRing.List(req.Context())
	if err != nil {
		return err
	}

	return writeJSON(writer, http.StatusOK, SigningKeysResponse{Keys: keys})
}

// rotateSigningKey is POST /api/v1/system/signing-keys/rotate (super admin). The
// optional `type` query parameter (session or link) rotates one ring; without
// it both rotate.
func (s *Server) rotateSigningKey(writer http.ResponseWriter, req *http.Request) error {
	var keyTypes []models.SigningKeyType

	if raw := req.URL.Query().Get("type"); raw != "" {
		keyType := models.SigningKeyType(raw)
		if _, err := s.signingKeyRing.Ring(keyType); err != nil {
			return writeJSON(writer, http.StatusBadRequest, map[string]string{
				"title": "Unknown key type", "code": "VALIDATION_ERROR",
				"detail": "type must be session or link",
			})
		}

		keyTypes = append(keyTypes, keyType)
	}

	rotated, err := s.signingKeyRing.Rotate(req.Context(), keyTypes...)
	if err != nil {
		return err
	}

	for i := range rotated {
		s.auditSigningKey(req, models.EventTypeSigningKeyRotated, rotated[i].Type, rotated[i].KID, "api")
	}

	return writeJSON(writer, http.StatusOK, SigningKeyRotateResponse{Rotated: rotated})
}

// revokeSigningKey is DELETE /api/v1/system/signing-keys/:kid (super admin).
func (s *Server) revokeSigningKey(writer http.ResponseWriter, req *http.Request) error {
	kid := httpx.Param(req, "kid")

	keyType, err := s.signingKeyRing.Revoke(req.Context(), kid)

	switch {
	case errors.Is(err, signingring.ErrKeyNotFound):
		return writeJSON(writer, http.StatusNotFound, map[string]string{"error": "key not found"})
	case err != nil:
		return err
	}

	s.auditSigningKey(req, models.EventTypeSigningKeyRevoked, string(keyType), kid, "api")
	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// auditSigningKey records a rotation or revocation in the audit trail of the
// organization the super admin is signed in to, and in the log.
func (s *Server) auditSigningKey(req *http.Request, eventType models.EventType, keyType, kid, trigger string) {
	ctx := req.Context()

	slog.WarnContext(ctx, "signing key "+string(eventType), "type", keyType, "kid", kid, "trigger", trigger)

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

// AuditSigningKeyCLI records a rotation or revocation made with `solidping
// signing-keys` (no request, no signed-in organization): the same event the API
// writes, with a system actor and trigger "cli", in every organization's trail
// since the key is shared by all of them.
func AuditSigningKeyCLI(ctx context.Context, dbSvc db.Service, eventType models.EventType, keyType, kid string) {
	slog.WarnContext(ctx, "signing key "+string(eventType), "type", keyType, "kid", kid, "trigger", "cli")

	orgs, err := dbSvc.ListOrganizations(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list organizations to audit a signing key change", "error", err)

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

// OpenSigningKeyRing opens the rings for the `solidping signing-keys` commands: the same
// database, sealed with the same master key as the server.
func OpenSigningKeyRing(cfg *config.Config, dbSvc db.Service) (*signingring.Set, error) {
	sealed, err := BuildSystemParamSealer(cfg, dbSvc)
	if err != nil {
		return nil, err
	}

	return NewSigningKeyRing(cfg, sealed), nil
}
