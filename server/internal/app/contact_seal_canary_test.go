package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

const (
	canaryWebpushAuth = "canary-webpush-auth-secret-1234"
	canaryPushoverKey = "canarypushoveruserkey-9876543210"
)

// writeCanaryContacts creates a webpush and a pushover contact through the
// real write path (SealContactValue) in the given mode and returns the rows.
func writeCanaryContacts(
	ctx context.Context, t *testing.T, dbSvc *sqlite.Service,
	creds credentials.Service, org *models.Organization,
) (*models.UserContact, *models.UserContact) {
	t.Helper()

	user := models.NewUser("canary@acme.com")
	require.NoError(t, dbSvc.CreateUser(ctx, user))

	webpushJSON := `{"endpoint":"https://fcm.googleapis.com/canary","keys":{"p256dh":"p256dh-canary","auth":"` + canaryWebpushAuth + `"}}`

	public, envelope, err := credentials.SealContactValue(ctx, creds, models.UserContactTypeWebPush, org.UID, webpushJSON)
	require.NoError(t, err)

	webpush := models.NewUserContact(user.UID, org.UID, models.UserContactTypeWebPush, public, "wp")
	webpush.ValuePrivate = envelope
	require.NoError(t, dbSvc.UpsertUserContact(ctx, webpush))

	public, envelope, err = credentials.SealContactValue(ctx, creds, models.UserContactTypePushover, org.UID, canaryPushoverKey)
	require.NoError(t, err)

	pushover := models.NewUserContact(user.UID, org.UID, models.UserContactTypePushover, public, "po")
	pushover.ValuePrivate = envelope
	require.NoError(t, dbSvc.UpsertUserContact(ctx, pushover))

	return webpush, pushover
}

// rawDBBytes reads the database file plus its WAL sidecars.
func rawDBBytes(t *testing.T, dir string) string {
	t.Helper()

	var raw string
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(filepath.Join(dir, "solidping-test.db"+suffix))
		if err == nil {
			raw += string(data)
		}
	}

	return raw
}

func newCanaryDB(ctx context.Context, t *testing.T) (*sqlite.Service, string) {
	t.Helper()

	dir := t.TempDir()

	svc, err := sqlite.New(ctx, sqlite.Config{DataDir: dir, RunMode: "test"})
	require.NoError(t, err)
	require.NoError(t, svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	return svc, dir
}

// TestContactSecretsNotInRawDBFile is the raw-DB canary: the credential part
// of a webpush subscription (keys.auth) and of a pushover_user key must never
// appear in the at-rest database bytes once sealed.
func TestContactSecretsNotInRawDBFile(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	svc, dir := newCanaryDB(ctx, t)
	org := models.NewOrganization("canary-org", "Canary Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	creds, err := credentials.NewService([]byte("0123456789abcdef0123456789abcdef"), credentials.NewParamStore(svc))
	r.NoError(err)

	writeCanaryContacts(ctx, t, svc, creds, org)

	r.NoError(svc.Close())

	raw := rawDBBytes(t, dir)
	r.NotEmpty(raw)

	r.NotContains(raw, canaryWebpushAuth, "keys.auth must not appear in the raw DB bytes")
	r.NotContains(raw, canaryPushoverKey, "the pushover user key must not appear in the raw DB bytes")
}

// TestContactSecretsPlaintextControlIsPresent is the positive control for the
// canary above: with NO master key the write path writes a plaintext envelope,
// whose secret bytes ARE visible at rest. This proves the absence assertions
// in TestContactSecretsNotInRawDBFile are meaningful, not vacuous.
func TestContactSecretsPlaintextControlIsPresent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	r := require.New(t)

	svc, dir := newCanaryDB(ctx, t)
	org := models.NewOrganization("canary-org", "Canary Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	writeCanaryContacts(ctx, t, svc, nil, org)

	r.NoError(svc.Close())

	raw := rawDBBytes(t, dir)

	r.Contains(raw, canaryPushoverKey, "positive control: the keyless envelope carries the secret at rest")
	r.Contains(raw, `"alg":"plaintext"`, "positive control: the plaintext-envelope marker is present")
}
