package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/files/signedurl"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/oauth"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// legacyTestSecret signed the sessions and links of a version before the key
// ring (SP_AUTH_JWT_SECRET, or the stored auth.jwt_secret).
const legacyTestSecret = "legacy-secret-of-acme-0123456789abcdef"

func newRingTestServer(t *testing.T) (*Server, *config.Config) {
	t.Helper()

	cfg := &config.Config{}
	cfg.Database.Type = config.DatabaseTypeSQLite
	cfg.Database.Dir = t.TempDir()
	cfg.Auth.AccessTokenExpiry = time.Hour
	cfg.Auth.RefreshTokenExpiry = 24 * time.Hour
	cfg.Server.BaseURL = config.DefaultBaseURL

	ctx := t.Context()
	server, err := NewServer(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = server.dbService.Close() })
	require.NoError(t, server.Initialize(ctx))

	return server, cfg
}

func TestSigningKeyRetentionCoversEveryLifetime(t *testing.T) {
	t.Parallel()

	cfg := &config.Config{}
	cfg.Auth.AccessTokenExpiry = 2000 * time.Hour

	session := jwtSessionKeyRetention(cfg)

	for name, lifetime := range map[string]time.Duration{
		"access token":  cfg.Auth.AccessTokenExpiry,
		"impersonation": auth.ImpersonationTTL,
		"mcp access":    oauth.AccessTokenTTL,
	} {
		require.GreaterOrEqual(t, session, lifetime, name)
	}

	cfg.Auth.AccessTokenExpiry = time.Hour
	require.Equal(t, time.Hour, jwtSessionKeyRetention(cfg), "a retired session key goes after an hour")

	retention := jwtLinkKeyRetention()

	for name, lifetime := range map[string]time.Duration{
		"ack link":               incidentlinks.AckTokenTTL,
		"mattermost action":      incidentlinks.MattermostActionTTL,
		"status subscriber link": incidentlinks.StatusSubscriberTokenTTL,
		"notification unsub":     notifications.UnsubscribeTokenLifetime,
		"signed file url":        signedurl.MaxSignedURLTTL,
	} {
		require.GreaterOrEqual(t, retention, lifetime, name)
	}
}

// legacyTokenErrors verifies a session token and links a version before the key
// ring signed with legacyTestSecret, and returns the outcome of each.
func legacyTokenErrors(t *testing.T, server *Server, cfg *config.Config) map[string]error {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)
	now := time.Now()
	exp := now.Add(time.Hour)
	secret := []byte(legacyTestSecret)

	session, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &auth.Claims{
		UserUID: uuid.NewString(), OrgSlug: "acme", Role: string(models.MemberRoleAdmin),
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(exp), IssuedAt: jwt.NewNumericDate(now), Issuer: "solidping",
		},
	}).SignedString(secret)
	r.NoError(err)

	outcomes := map[string]error{}

	_, outcomes["session"] = auth.NewService(server.dbService, cfg.Auth, cfg, nil, nil).ValidateToken(ctx, session)

	links := cfg.Auth.LinkKeySource()
	_, outcomes["ack link"] = incidentlinks.VerifyAckLink(ctx, links, "inc-1",
		incidentlinks.Sign(secret, "inc-1", "a@acme.test", exp))
	_, outcomes["unsubscribe link"] = incidentlinks.VerifyUnsubscribeLink(ctx, links,
		incidentlinks.SignUnsubscribe(secret, "acme", "a@acme.test", "chk", exp))

	fileUID := uuid.New()
	fileExp, fileSig := signedurl.Sign(secret, fileUID, time.Hour)
	outcomes["file url"] = signedurl.VerifyWith(ctx, links, fileUID, fileExp, fileSig, now)

	return outcomes
}

// TestUpgradeSkippingTheRingReleasesRejectsLegacyTokens: an instance that never
// ran v0.73.0 to v0.76.x still has its old secret in the environment and in the
// database. It starts, reads neither, and what the secret signed is refused.
func TestUpgradeSkippingTheRingReleasesRejectsLegacyTokens(t *testing.T) {
	t.Setenv("SP_AUTH_JWT_SECRET", legacyTestSecret)

	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t)
	r.NoError(server.dbService.SetSystemParameter(ctx, storedJWTSecretParam, legacyTestSecret, true))

	for _, boot := range []string{"first boot", "second boot"} {
		r.NoError(server.InitializeSystemConfig(ctx, cfg), boot)

		for name, err := range legacyTokenErrors(t, server, cfg) {
			r.Error(err, "%s: %s", boot, name)
		}

		infos, err := server.signingKeyRing.List(ctx)
		r.NoError(err)
		r.Len(infos, 2, "one generated key per ring")

		for i := range infos {
			r.Nil(infos[i].Source, "nothing is imported")
		}

		param, err := server.dbService.GetSystemParameter(ctx, storedJWTSecretParam)
		r.NoError(err)
		r.Nil(param, "the unused secret does not stay in the database")
	}
}

// TestUpgradeKeepsTheKeysAnEarlierReleaseImported: v0.73.0 to v0.76.x imported
// the old secret in both rings. The keys keep verifying, are listed, and never
// sign.
func TestUpgradeKeepsTheKeysAnEarlierReleaseImported(t *testing.T) { //nolint:paralleltest // process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t)

	now := time.Now()
	until := now.Add(300 * 24 * time.Hour)
	source := models.SigningKeySourceImportedEnv

	for _, keyType := range models.SigningKeyTypes() {
		r.NoError(server.dbService.CreateSigningKey(ctx, &models.SigningKey{
			KID: "imported-" + string(keyType), Type: keyType, Secret: legacyTestSecret,
			CreatedAt: now, RetiredAt: &now, VerifyUntil: &until, Source: &source,
		}))
	}

	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	for name, err := range legacyTokenErrors(t, server, cfg) {
		r.NoError(err, name)
	}

	req, rec := superAdminRequest(t, server, http.MethodGet, "/api/v1/system/signing-keys")
	r.NoError(server.listSigningKeys(rec, req))

	var listed SigningKeysResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &listed))
	r.Len(listed.Keys, 4)

	imported := 0

	for i := range listed.Keys {
		if listed.Keys[i].Source != nil {
			imported++

			r.Equal(models.SigningKeySourceImportedEnv, *listed.Keys[i].Source)
			r.False(listed.Keys[i].Active)
		}
	}

	r.Equal(2, imported)

	// New links are signed by a generated link key, which the session ring does
	// not know.
	newAck, err := incidentlinks.SignAckLink(ctx, cfg.Auth.LinkKeySource(), "inc-1", "a@acme.test", now.Add(time.Hour))
	r.NoError(err)
	r.Contains(newAck, signingkeys.LinkSeparator)
	r.NotContains(newAck, "imported-")

	_, err = incidentlinks.VerifyAckLink(ctx, cfg.Auth.KeySource(), "inc-1", newAck)
	r.Error(err, "a link signed by a link key does not verify with the session keys")
}

func TestFreshInstallHasOneGeneratedKeyAndNoLegacy(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	infos, err := server.signingKeyRing.List(ctx)
	r.NoError(err)
	r.Len(infos, 2)

	for index, keyType := range models.SigningKeyTypes() {
		r.Equal(string(keyType), infos[index].Type)
		r.True(infos[index].Active)
		r.Nil(infos[index].Source, "a generated key has no source")
	}

	_, err = cfg.Auth.KeySource().Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	_, err = cfg.Auth.LinkKeySource().Lookup(ctx, "")
	r.ErrorIs(err, signingkeys.ErrUnknownKey)
}

func superAdminRequest(t *testing.T, server *Server, method, path string) (*http.Request, *httptest.ResponseRecorder) {
	t.Helper()

	if existing, err := server.dbService.GetOrganizationBySlug(t.Context(), "acme"); err != nil || existing == nil {
		require.NoError(t, server.dbService.CreateOrganization(t.Context(), models.NewOrganization("acme", "Acme")))
	}

	ctx := context.WithValue(t.Context(), base.ContextKeyClaims, &auth.Claims{OrgSlug: "acme"})

	return httptest.NewRequestWithContext(ctx, method, path, http.NoBody), httptest.NewRecorder()
}

func TestSigningKeyAPI(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	// List: never a secret.
	req, rec := superAdminRequest(t, server, http.MethodGet, "/api/v1/system/signing-keys")
	r.NoError(server.listSigningKeys(rec, req))
	r.Equal(http.StatusOK, rec.Code)
	r.NotContains(rec.Body.String(), "secret")

	var listed SigningKeysResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &listed))
	r.Len(listed.Keys, 2)
	r.Equal("session", listed.Keys[0].Type)
	r.Equal("link", listed.Keys[1].Type)

	firstSession, firstLink := listed.Keys[0].KID, listed.Keys[1].KID

	// Rotate the session keys only.
	req, rec = superAdminRequest(t, server, http.MethodPost, "/api/v1/system/signing-keys/rotate?type=session")
	r.NoError(server.rotateSigningKey(rec, req))
	r.Equal(http.StatusOK, rec.Code)

	var rotated SigningKeyRotateResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &rotated))
	r.Len(rotated.Rotated, 1)
	r.Equal("session", rotated.Rotated[0].Type)
	r.NotEqual(firstSession, rotated.Rotated[0].KID)

	linkKey, err := cfg.Auth.LinkKeySource().Active(ctx)
	r.NoError(err)
	r.Equal(firstLink, linkKey.KID, "rotating the session keys leaves the link key active")

	// An unknown type is refused.
	req, rec = superAdminRequest(t, server, http.MethodPost, "/api/v1/system/signing-keys/rotate?type=bogus")
	r.NoError(server.rotateSigningKey(rec, req))
	r.Equal(http.StatusBadRequest, rec.Code)

	// Without a type, both rotate.
	req, rec = superAdminRequest(t, server, http.MethodPost, "/api/v1/system/signing-keys/rotate")
	r.NoError(server.rotateSigningKey(rec, req))
	r.Equal(http.StatusOK, rec.Code)

	var both SigningKeyRotateResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &both))
	r.Len(both.Rotated, 2)

	activeSession := both.Rotated[0].KID

	// Revoke an old key, then an unknown one.
	router := httpx.New()
	router.DELETE("/api/v1/system/signing-keys/:kid", server.revokeSigningKey)

	del := func(kid string) *httptest.ResponseRecorder {
		org, orgErr := server.dbService.GetOrganizationBySlug(ctx, "acme")
		r.NoError(orgErr)
		r.NotNil(org)

		reqCtx := context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{OrgSlug: "acme"})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, httptest.NewRequestWithContext(reqCtx, http.MethodDelete,
			"/api/v1/system/signing-keys/"+kid, http.NoBody))

		return out
	}

	r.Equal(http.StatusNoContent, del(firstSession).Code)
	r.Equal(http.StatusNotFound, del("ghost").Code)

	// Revoking the active session key creates its successor first, in the
	// session ring only.
	r.Equal(http.StatusNoContent, del(activeSession).Code)

	infos, err := server.signingKeyRing.Session.List(ctx)
	r.NoError(err)

	for _, info := range infos {
		r.NotEqual(activeSession, info.KID)
		r.NotEqual(firstSession, info.KID)
	}

	r.True(infos[len(infos)-1].Active)

	// Each rotation and revocation is audited in the caller's organization.
	org, err := server.dbService.GetOrganizationBySlug(ctx, "acme")
	r.NoError(err)

	events, err := server.dbService.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID,
		EventTypes:      []models.EventType{models.EventTypeSigningKeyRotated, models.EventTypeSigningKeyRevoked},
		Limit:           50,
	})
	r.NoError(err)

	rotatedCount, revokedCount := 0, 0

	for _, event := range events {
		if event.EventType == models.EventTypeSigningKeyRotated {
			rotatedCount++
		}

		if event.EventType == models.EventTypeSigningKeyRevoked {
			revokedCount++
		}
	}

	r.Equal(3, rotatedCount, "one session rotation, then a session and a link rotation")
	r.Equal(2, revokedCount)
}

func TestSigningKeyAPIWithoutClaimsOrWithBrokenRing(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	// No claims: the rotation still happens, there is just no org to audit in.
	rec := httptest.NewRecorder()
	r.NoError(server.rotateSigningKey(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/", http.NoBody)))
	r.Equal(http.StatusOK, rec.Code)

	// Claims naming an unknown organization: same.
	unknown := context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{OrgSlug: "ghost"})
	rec = httptest.NewRecorder()
	r.NoError(server.rotateSigningKey(rec, httptest.NewRequestWithContext(unknown, http.MethodPost, "/", http.NoBody)))

	// A closed database surfaces as an error.
	r.NoError(server.dbService.Close())

	rec = httptest.NewRecorder()
	r.Error(server.listSigningKeys(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)))
	r.Error(server.rotateSigningKey(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/", http.NoBody)))
	r.Error(server.revokeSigningKey(rec, httptest.NewRequestWithContext(ctx, http.MethodDelete, "/", http.NoBody)))
}

func TestOpenSigningKeyRingSharesTheSealedDatabase(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	ring, err := OpenSigningKeyRing(cfg, server.dbService)
	r.NoError(err)

	infos, err := ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 2)
}

func TestAuditSigningKeyCLIEvents(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, _ := newRingTestServer(t)

	for _, slug := range []string{"acme", "globex"} {
		r.NoError(server.dbService.CreateOrganization(ctx, models.NewOrganization(slug, slug)))
	}

	AuditSigningKeyCLI(ctx, server.dbService, models.EventTypeSigningKeyRotated, "session", "kid-1")
	AuditSigningKeyCLI(ctx, server.dbService, models.EventTypeSigningKeyRevoked, "link", "kid-0")

	for _, slug := range []string{"acme", "globex"} {
		org, err := server.dbService.GetOrganizationBySlug(ctx, slug)
		r.NoError(err)

		events, err := server.dbService.ListEvents(ctx, &models.ListEventsFilter{
			OrganizationUID: org.UID,
			EventTypes:      []models.EventType{models.EventTypeSigningKeyRotated, models.EventTypeSigningKeyRevoked},
			Limit:           10,
		})
		r.NoError(err)
		r.Len(events, 2)

		for _, event := range events {
			r.Equal(models.ActorTypeSystem, event.ActorType)
			r.Equal("cli", event.Payload["trigger"])
		}
	}
}
