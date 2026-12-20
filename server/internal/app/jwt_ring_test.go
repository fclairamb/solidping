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
	"github.com/fclairamb/solidping/server/internal/jwtkeys"
	"github.com/fclairamb/solidping/server/internal/notifications"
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

func TestJWTKeyRetentionCoversEveryLifetime(t *testing.T) {
	t.Parallel()

	cfg := &config.Config{}
	cfg.Auth.AccessTokenExpiry = 2000 * time.Hour

	retention := jwtKeyRetention(cfg)

	for name, lifetime := range map[string]time.Duration{
		"access token":           cfg.Auth.AccessTokenExpiry,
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
	_, err := incidentlinks.VerifyAckLink(ctx, cfg.Auth.KeySource(), "inc-1", oldAck)
	r.NoError(err)

	oldUnsub := incidentlinks.SignUnsubscribe([]byte(legacyTestSecret), "acme", "a@acme.test", "chk", exp)
	_, err = incidentlinks.VerifyUnsubscribeLink(ctx, cfg.Auth.KeySource(), oldUnsub)
	r.NoError(err)

	fileUID := uuid.New()
	oldExp, oldSig := signedurl.Sign([]byte(legacyTestSecret), fileUID, time.Hour)
	r.NoError(signedurl.VerifyWith(ctx, cfg.Auth.KeySource(), fileUID, oldExp, oldSig, time.Now()))

	// New links carry the kid of a generated key, not the legacy secret.
	infos, err := server.jwtRing.List(ctx)
	r.NoError(err)
	r.Len(infos, 2)

	newAck, err := incidentlinks.SignAckLink(ctx, cfg.Auth.KeySource(), "inc-1", "a@acme.test", exp)
	r.NoError(err)
	r.Contains(newAck, jwtkeys.LinkSeparator)

	// The stored parameter is gone.
	param, err := server.dbService.GetSystemParameter(ctx, "auth.jwt_secret")
	r.NoError(err)
	r.Nil(param)

	// A second boot imports nothing more.
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	infos, err = server.jwtRing.List(ctx)
	r.NoError(err)
	r.Len(infos, 2)
}

func TestFreshInstallHasOneGeneratedKeyAndNoLegacy(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t, nil)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	infos, err := server.jwtRing.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)
	r.Equal(models.JWTKeySourceGenerated, infos[0].Source)

	_, err = cfg.Auth.KeySource().Lookup(ctx, "")
	r.ErrorIs(err, jwtkeys.ErrUnknownKey)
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

	infos, err := server.jwtRing.List(ctx)
	r.NoError(err)

	imported := 0

	for _, info := range infos {
		if info.Source == models.JWTKeySourceImportedEnv {
			imported++

			r.False(info.Active)
			r.NotNil(info.VerifyUntil)
		}
	}

	r.Equal(1, imported)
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

func TestJWTKeyAPI(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t, nil)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	// List: never a secret.
	req, rec := superAdminRequest(t, server, http.MethodGet, "/api/v1/system/jwt-keys")
	r.NoError(server.listJWTKeys(rec, req))
	r.Equal(http.StatusOK, rec.Code)
	r.NotContains(rec.Body.String(), "secret")

	var listed JWTKeysResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &listed))
	r.Len(listed.Keys, 1)

	first := listed.Keys[0].KID

	// Rotate.
	req, rec = superAdminRequest(t, server, http.MethodPost, "/api/v1/system/jwt-keys/rotate")
	r.NoError(server.rotateJWTKey(rec, req))
	r.Equal(http.StatusOK, rec.Code)

	var rotated JWTKeyRotateResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &rotated))
	r.NotEqual(first, rotated.KID)

	// Revoke the old one, then an unknown one.
	router := httpx.New()
	router.DELETE("/api/v1/system/jwt-keys/:kid", server.revokeJWTKey)

	del := func(kid string) *httptest.ResponseRecorder {
		org, orgErr := server.dbService.GetOrganizationBySlug(ctx, "acme")
		r.NoError(orgErr)
		r.NotNil(org)

		reqCtx := context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{OrgSlug: "acme"})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, httptest.NewRequestWithContext(reqCtx, http.MethodDelete,
			"/api/v1/system/jwt-keys/"+kid, http.NoBody))

		return out
	}

	r.Equal(http.StatusNoContent, del(first).Code)
	r.Equal(http.StatusNotFound, del("ghost").Code)

	// Revoking the active key creates its successor first.
	r.Equal(http.StatusNoContent, del(rotated.KID).Code)

	infos, err := server.jwtRing.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)
	r.NotEqual(rotated.KID, infos[0].KID)

	// Each rotation and revocation is audited in the caller's organization.
	org, err := server.dbService.GetOrganizationBySlug(ctx, "acme")
	r.NoError(err)

	events, err := server.dbService.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID,
		EventTypes:      []models.EventType{models.EventTypeJWTKeyRotated, models.EventTypeJWTKeyRevoked},
		Limit:           50,
	})
	r.NoError(err)

	rotatedCount, revokedCount := 0, 0

	for _, event := range events {
		if event.EventType == models.EventTypeJWTKeyRotated {
			rotatedCount++
		}

		if event.EventType == models.EventTypeJWTKeyRevoked {
			revokedCount++
		}
	}

	r.Equal(1, rotatedCount)
	r.Equal(2, revokedCount)
}

func TestJWTKeyAPIWithoutClaimsOrWithBrokenRing(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t, nil)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	// No claims: the rotation still happens, there is just no org to audit in.
	rec := httptest.NewRecorder()
	r.NoError(server.rotateJWTKey(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/", http.NoBody)))
	r.Equal(http.StatusOK, rec.Code)

	// Claims naming an unknown organization: same.
	unknown := context.WithValue(ctx, base.ContextKeyClaims, &auth.Claims{OrgSlug: "ghost"})
	rec = httptest.NewRecorder()
	r.NoError(server.rotateJWTKey(rec, httptest.NewRequestWithContext(unknown, http.MethodPost, "/", http.NoBody)))

	// A closed database surfaces as an error.
	r.NoError(server.dbService.Close())

	rec = httptest.NewRecorder()
	r.Error(server.listJWTKeys(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", http.NoBody)))
	r.Error(server.rotateJWTKey(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/", http.NoBody)))
	r.Error(server.revokeJWTKey(rec, httptest.NewRequestWithContext(ctx, http.MethodDelete, "/", http.NoBody)))
}

func TestOpenJWTRingSharesTheSealedDatabase(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, cfg := newRingTestServer(t, nil)
	r.NoError(server.InitializeSystemConfig(ctx, cfg))

	ring, err := OpenJWTRing(cfg, server.dbService)
	r.NoError(err)

	infos, err := ring.List(ctx)
	r.NoError(err)
	r.Len(infos, 1)
}

func TestAuditJWTKeyCLIEvents(t *testing.T) { //nolint:paralleltest // shares process-global state
	ctx := t.Context()
	r := require.New(t)

	server, _ := newRingTestServer(t, nil)

	for _, slug := range []string{"acme", "globex"} {
		r.NoError(server.dbService.CreateOrganization(ctx, models.NewOrganization(slug, slug)))
	}

	AuditJWTKeyCLI(ctx, server.dbService, models.EventTypeJWTKeyRotated, "kid-1")
	AuditJWTKeyCLI(ctx, server.dbService, models.EventTypeJWTKeyRevoked, "kid-0")

	for _, slug := range []string{"acme", "globex"} {
		org, err := server.dbService.GetOrganizationBySlug(ctx, slug)
		r.NoError(err)

		events, err := server.dbService.ListEvents(ctx, &models.ListEventsFilter{
			OrganizationUID: org.UID,
			EventTypes:      []models.EventType{models.EventTypeJWTKeyRotated, models.EventTypeJWTKeyRevoked},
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
