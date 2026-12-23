package opsnotifywire_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	webpushgo "github.com/SherClockHolmes/webpush-go"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
	"github.com/fclairamb/solidping/server/internal/opsnotifywire"
	"github.com/fclairamb/solidping/server/internal/webpush"
)

// TestSendWebPushOpensSealedEnvelope is the security-side regression test: the
// wire closure must open the contact's sealed value_private envelope and push
// against the REAL subscription — contact.Value is only the public hint once
// keys.auth is sealed, and pushing the hint would be a guaranteed 404.
func TestSendWebPushOpensSealedEnvelope(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	// A push service that accepts the push, so a successful send proves the
	// reassembled subscription (endpoint + sealed keys.auth) was used.
	pushes := 0
	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		pushes++
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(pushSrv.Close)

	priv, pub, err := webpushgo.GenerateVAPIDKeys()
	r.NoError(err)

	dbSvc, err := newWebPushDB(ctx)
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("wppush", "WebPush Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	user := models.NewUser("push@acme.com")
	r.NoError(dbSvc.CreateUser(ctx, user))

	subJSON := `{"endpoint":"` + pushSrv.URL + `","keys":{"p256dh":"` + clientP256DH(t) + `","auth":"the-auth-secret"}}`

	// Seed the contact the way the (sealed) write path stores it: public hint
	// in value, plaintext envelope in value_private (keyless mode).
	public, envelope, sealErr := credentials.SealContactValue(
		ctx, nil, models.UserContactTypeWebPush, org.UID, subJSON)
	r.NoError(sealErr)
	r.NotNil(envelope)

	contact := models.NewUserContact(user.UID, org.UID, models.UserContactTypeWebPush, public, "wp")
	contact.ValuePrivate = envelope
	r.NoError(dbSvc.UpsertUserContact(ctx, contact))

	registry := &services.Registry{
		WebPushOptions: webpush.Options{VAPIDPublicKey: pub, VAPIDPrivateKey: priv, Subject: "mailto:test@example.com"},
	}
	deps := opsnotifywire.Build(dbSvc, registry, &config.Config{})
	r.NotNil(deps.SendWebPush)

	r.NoError(deps.SendWebPush(ctx, contact, "title", "body", "https://acme.com/x"))
	r.Equal(1, pushes, "the push went out through the reassembled subscription")
}

// TestSendWebPushPassthroughNULLEnvelope: a pre-sealing row (private NULL,
// full subscription in value) still pushes unchanged.
func TestSendWebPushPassthroughNULLEnvelope(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	pushes := 0
	pushSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		pushes++
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(pushSrv.Close)

	priv, pub, err := webpushgo.GenerateVAPIDKeys()
	r.NoError(err)

	dbSvc, err := newWebPushDB(ctx)
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("wppush", "WebPush Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	user := models.NewUser("push@acme.com")
	r.NoError(dbSvc.CreateUser(ctx, user))

	contact := models.NewUserContact(user.UID, org.UID, models.UserContactTypeWebPush,
		`{"endpoint":"`+pushSrv.URL+`","keys":{"p256dh":"`+clientP256DH(t)+`","auth":"legacy-auth"}}`, "wp")
	r.NoError(dbSvc.UpsertUserContact(ctx, contact))

	registry := &services.Registry{
		WebPushOptions: webpush.Options{VAPIDPublicKey: pub, VAPIDPrivateKey: priv, Subject: "mailto:test@example.com"},
	}
	deps := opsnotifywire.Build(dbSvc, registry, &config.Config{})

	r.NoError(deps.SendWebPush(ctx, contact, "title", "body", ""))
	r.Equal(1, pushes)
}

// TestSendWebPushUnconfiguredIsUnavailable: no VAPID keys means the medium
// reports "unavailable", the opsnotify skip path.
func TestSendWebPushUnconfiguredIsUnavailable(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	dbSvc, err := newWebPushDB(t.Context())
	r.NoError(err)
	r.NoError(dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	deps := opsnotifywire.Build(dbSvc, &services.Registry{}, &config.Config{})

	contact := &models.UserContact{UID: "c-1", Type: models.UserContactTypeWebPush, Value: "{}"}
	r.ErrorIs(deps.SendWebPush(t.Context(), contact, "t", "b", ""), opsnotify.ErrMediumUnavailable)
}

// clientP256DH generates a valid client P-256 public key, base64url-encoded —
// the push library rejects a subscription whose keys.p256dh is not a real
// curve point.
func clientP256DH(t *testing.T) string {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	//nolint:staticcheck // SA1019: elliptic.Marshal matches the browser's
	// uncompressed-point P-256 layout that webpush clients expect.
	return base64.RawURLEncoding.EncodeToString(elliptic.Marshal(key.PublicKey, key.X, key.Y))
}

// newWebPushDB builds an in-memory SQLite service for the webpush wire tests.
func newWebPushDB(ctx context.Context) (*sqlite.Service, error) {
	svc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	if err != nil {
		return nil, err
	}

	return svc, nil
}
