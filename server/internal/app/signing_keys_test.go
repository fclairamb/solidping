package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/files/signedurl"
	"github.com/fclairamb/solidping/server/internal/handlers/ovhsmscb"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/oauth"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// legacyTestSecret is what an upgrading instance has in SP_AUTH_JWT_SECRET.
const legacyTestSecret = "legacy-secret-of-acme-0123456789abcdef"

func newRingTestServer(t *testing.T, mutate func(*config.Config)) (*Server, *config.Config) {
	t.Helper()

	cfg := &config.Config{}
	cfg.Database.Type = config.DatabaseTypeSQLite
	cfg.Database.Dir = t.TempDir()
	cfg.Auth.JWTSecret = config.DefaultJWTSecret
	cfg.Auth.AccessTokenExpiry = time.Hour
	cfg.Auth.RefreshTokenExpiry = 24 * time.Hour
	cfg.Server.BaseURL = config.DefaultBaseURL

	if mutate != nil {
		mutate(cfg)
	}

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

// TestUpgradeImportsTheStoredSecret is the upgrade path (spec 2026-12-20-02): the
// auth.jwt_secret an older version stored becomes a retired key that still
// verifies pre-ring tokens and links, the parameter is removed, and a generated
// key signs.
func TestUpgradeImportsTheStoredSecret(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t, nil)

	r.NoError(server.dbService.SetSystemParameter(ctx, "auth.jwt_secret", legacyTestSecret, true))
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	// A link and a URL minted before the upgrade still verify.
	exp := time.Now().Add(time.Hour)
	oldAck := incidentlinks.Sign([]byte(legacyTestSecret), "inc-1", "a@acme.test", exp)
	_, err := incidentlinks.VerifyAckLink(ctx, cfg.Auth.LinkKeySource(), "inc-1", oldAck)
	r.NoError(err)

	oldUnsub := incidentlinks.SignUnsubscribe([]byte(legacyTestSecret), "acme", "a@acme.test", "chk", exp)
	_, err = incidentlinks.VerifyUnsubscribeLink(ctx, cfg.Auth.LinkKeySource(), oldUnsub)
	r.NoError(err)

	fileUID := uuid.New()
	oldExp, oldSig := signedurl.Sign([]byte(legacyTestSecret), fileUID, time.Hour)
	r.NoError(signedurl.VerifyWith(ctx, cfg.Auth.LinkKeySource(), fileUID, oldExp, oldSig, time.Now()))

	// Each ring holds the imported secret and a generated active key.
	infos, err := server.signingKeyRing.List(ctx)
	r.NoError(err)
	r.Len(infos, 4)

	// New links carry the kid of a generated link key, not the legacy secret,
	// and the session ring cannot verify them.
	newAck, err := incidentlinks.SignAckLink(ctx, cfg.Auth.LinkKeySource(), "inc-1", "a@acme.test", exp)
	r.NoError(err)
	r.Contains(newAck, signingkeys.LinkSeparator)

	_, err = incidentlinks.VerifyAckLink(ctx, cfg.Auth.KeySource(), "inc-1", newAck)
	r.Error(err, "a link signed by a link key does not verify with the session keys")

	// The stored parameter is gone.
	param, err := server.dbService.GetSystemParameter(ctx, "auth.jwt_secret")
	r.NoError(err)
	r.Nil(param)

	// A second boot imports nothing more.
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	infos, err = server.signingKeyRing.List(ctx)
	r.NoError(err)
	r.Len(infos, 4)
}

func TestFreshInstallHasOneGeneratedKeyAndNoLegacy(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t, nil)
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

func TestEnvSecretIsImportedWithADeprecationWarning(t *testing.T) {
	t.Setenv("SP_AUTH_JWT_SECRET", legacyTestSecret)

	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t, func(c *config.Config) { c.Auth.JWTSecret = legacyTestSecret })
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	key, err := cfg.Auth.KeySource().Lookup(ctx, "")
	r.NoError(err)
	r.Equal([]byte(legacyTestSecret), key.Secret)

	infos, err := server.signingKeyRing.List(ctx)
	r.NoError(err)

	imported := 0

	for _, info := range infos {
		if info.Source != nil && *info.Source == models.SigningKeySourceImportedEnv {
			imported++

			r.False(info.Active)
			r.NotNil(info.VerifyUntil)
		}
	}

	r.Equal(2, imported, "the secret signed sessions and links: both rings import it")
}

// TestOVHTokenKeepsItsValueAcrossTheUpgrade: the URL registered at OVH derived
// from the JWT secret; after the upgrade the same value is stored on its own and
// no longer follows the secret.
func TestOVHTokenKeepsItsValueAcrossTheUpgrade(t *testing.T) {
	t.Setenv("SP_BASE_URL", "https://status.acme.com")

	fake := newFakeOVH(t)
	dir := t.TempDir()

	cfg := newOVHDLRConfig(fake, dir)
	cfg.Auth.JWTSecret = legacyTestSecret
	bootOVHServer(t, cfg, fake)

	puts := fake.puts()
	require.Len(t, puts, 1)
	require.True(t, strings.HasSuffix(puts[0], "/"+ovhsmscb.DerivedTokenFromSecret(legacyTestSecret)), puts[0])

	// Later boots, with another (or no) JWT secret, keep registering the same URL.
	next := newOVHDLRConfig(fake, dir)
	next.Auth.JWTSecret = "a-different-secret-0123456789abcdefgh"
	bootOVHServer(t, next, fake)

	puts = fake.puts()
	require.Len(t, puts, 2)
	require.Equal(t, puts[0], puts[1])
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

	server, cfg := newRingTestServer(t, nil)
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

	server, cfg := newRingTestServer(t, nil)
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

	server, cfg := newRingTestServer(t, nil)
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

	server, _ := newRingTestServer(t, nil)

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
