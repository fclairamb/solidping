package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// seal2FAPassword is the password of the accounts the 2FA seal fixtures seed.
const seal2FAPassword = "seal2fa-pass-1234"

// seal2FAPasswordHash derives the hash once for the whole run: a derivation
// is the most expensive step of these fixtures.
//
//nolint:gochecknoglobals // test fixture, computed once
var seal2FAPasswordHash = sync.OnceValues(func() (string, error) { return passwords.Hash(seal2FAPassword) })

// seal2FAWorld is an auth service optionally wired to a real system sealer
// (a master key), plus one member with a password who can enroll in 2FA.
type seal2FAWorld struct {
	svc    *Service
	dbSvc  db.Service
	ctx    context.Context //nolint:containedctx // test fixture
	user   *models.User
	slug   string
	secret string // plaintext base32 seed, set once Setup2FA ran
}

// newSeal2FAWorld builds the world. withKey wires a system sealer over a
// random master key, exactly like a production server with
// SP_ENCRYPTION_MASTER_KEY set.
func newSeal2FAWorld(t *testing.T, withKey bool) *seal2FAWorld {
	t.Helper()

	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://127.0.0.1:4000"},
		Auth: config.AuthConfig{
			Keys:                     signingkeys.Static([]byte("test-jwt-secret")),
			AccessTokenExpiry:        time.Hour,
			RefreshTokenExpiry:       7 * 24 * time.Hour,
			RegistrationEmailPattern: ".*",
		},
	}
	svc, dbSvc, ctx := setupAuthTestServiceWithJobs(t, cfg)

	if withKey {
		kek := make([]byte, 32)
		_, err := rand.Read(kek)
		require.NoError(t, err)

		system, err := credentials.NewSystemSealer(kek, dbSvc)
		require.NoError(t, err)

		svc.SetSystemSealer(system)
	}

	slug := "seal-2fa"
	org := models.NewOrganization(slug, "Seal 2FA")
	require.NoError(t, dbSvc.CreateOrganization(ctx, org))

	user := models.NewUser("seal2fa@acme.com")
	require.NoError(t, dbSvc.CreateUser(ctx, user))
	require.NoError(t, dbSvc.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleOwner)))

	hash, err := seal2FAPasswordHash()
	require.NoError(t, err)
	require.NoError(t, dbSvc.UpdateUser(ctx, user.UID, &models.UserUpdate{PasswordHash: &hash}))

	return &seal2FAWorld{svc: svc, dbSvc: dbSvc, ctx: ctx, user: user, slug: slug}
}

// storedSecret reads the user's stored TOTP secret straight from the DB.
func (w *seal2FAWorld) storedSecret(t *testing.T) string {
	t.Helper()

	got, err := w.dbSvc.GetUser(w.ctx, w.user.UID)
	require.NoError(t, err)
	require.NotNil(t, got.TOTPSecret)

	return *got.TOTPSecret
}

// setup2FA runs Setup2FA with the fixture password and remembers the
// plaintext secret the response returned.
func (w *seal2FAWorld) setup2FA(t *testing.T) Setup2FAResponse {
	t.Helper()

	password := seal2FAPassword
	resp, err := w.svc.Setup2FA(w.ctx, w.user.UID, Setup2FARequest{CurrentPassword: &password})
	require.NoError(t, err)

	w.secret = resp.Secret

	return *resp
}

// confirm2FA confirms the pending enrollment with a fresh TOTP code and
// returns the response with the recovery codes.
func (w *seal2FAWorld) confirm2FA(t *testing.T, setupToken string) *Confirm2FAResponse {
	t.Helper()

	code, err := totp.GenerateCode(w.secret, time.Now())
	require.NoError(t, err)

	resp, err := w.svc.Confirm2FA(w.ctx, w.user.UID, Confirm2FARequest{Code: code, SetupToken: setupToken})
	require.NoError(t, err)

	return resp
}

// tempFor mints the 2FA challenge token the password step hands out.
func (w *seal2FAWorld) tempFor(t *testing.T) string {
	t.Helper()

	temp, err := w.svc.generate2FATempToken(w.user.UID, w.slug, string(models.MemberRoleOwner), AuthMethodPassword)
	require.NoError(t, err)

	return temp
}

// codeFor derives a fresh TOTP code from the plaintext secret.
func (w *seal2FAWorld) codeFor(t *testing.T) string {
	t.Helper()

	return w.codeForOffset(t, 0)
}

// codeForOffset derives a code periodsAhead 30-second steps into the future.
// Codes are single use per user and secret, so consecutive consumptions in a
// test must use successive steps (within the ±1 step skew each validation
// accepts).
func (w *seal2FAWorld) codeForOffset(t *testing.T, periodsAhead int) string {
	t.Helper()

	code, err := totp.GenerateCode(w.secret, time.Now().Add(time.Duration(periodsAhead)*30*time.Second))
	require.NoError(t, err)

	return code
}

// TestSetup2FASealsSecretAtRest: with a master key, Setup2FA stores the TOTP
// seed as a sealed envelope (not the base32 plaintext), while the response
// still carries the plaintext secret and URI the user scans.
func TestSetup2FASealsSecretAtRest(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, true)
	resp := w.setup2FA(t)

	require.NotEmpty(t, resp.Secret)
	require.NotEmpty(t, resp.URI)
	require.Equal(t, w.secret, resp.Secret, "the QR code needs the plaintext seed")

	stored := w.storedSecret(t)
	require.NotEqual(t, w.secret, stored, "the seed must not sit in the column as base32")
	require.NotContains(t, stored, w.secret, "an encrypted envelope never carries the plaintext seed")
	require.True(t, isTOTPSecretSealed(stored), "sealed envelope is a JSON object: %q", stored)

	// The pending secret still proves itself: Confirm2FA with the setup token
	// the response returned and a code from the plaintext seed works.
	confirm := w.confirm2FA(t, resp.SetupToken)
	require.Len(t, confirm.RecoveryCodes, recoveryCodeCount)

	// And sign-in with the sealed seed on file verifies codes (one step later:
	// the confirm code was already spent).
	temp := w.tempFor(t)
	login, err := w.svc.Verify2FA(w.ctx, temp, w.codeForOffset(t, 1), edgeAuthContext)
	require.NoError(t, err)
	require.NotNil(t, login)
}

// TestSealed2FAFlowFullLifecycle runs setup → confirm → verify → disable
// against sealed storage, proving every reader opens the envelope.
func TestSealed2FAFlowFullLifecycle(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, true)
	resp := w.setup2FA(t)
	w.confirm2FA(t, resp.SetupToken)

	// Disable2FA opens the sealed seed too (one step past the confirm code's
	// step 0; codes are single use per user and secret).
	require.NoError(t, w.svc.Disable2FA(w.ctx, w.user.UID, w.codeForOffset(t, 1)))

	got, err := w.dbSvc.GetUser(w.ctx, w.user.UID)
	require.NoError(t, err)
	require.False(t, got.TOTPEnabled)
}

// TestSealed2FAWithoutKeyFailsLoudly: a sealed seed reached a process with no
// sealer (master key removed). Every reader fails with
// ErrTOTPSecretUnreadable — never a wrong-code error, never a silent pass.
// The rows are the same: only the sealer is taken away, like a restart
// without SP_ENCRYPTION_MASTER_KEY.
func TestSealed2FAWithoutKeyFailsLoudly(t *testing.T) {
	t.Parallel()

	// Enroll under a real key.
	w := newSeal2FAWorld(t, true)
	setup := w.setup2FA(t)
	w.confirm2FA(t, setup.SetupToken)

	// Verify2FA without the key.
	w.svc.systemSealer = nil
	temp := w.tempFor(t)
	_, err := w.svc.Verify2FA(w.ctx, temp, "123456", edgeAuthContext)
	require.ErrorIs(t, err, ErrTOTPSecretUnreadable)

	// Disable2FA without the key.
	require.ErrorIs(t, w.svc.Disable2FA(w.ctx, w.user.UID, "123456"), ErrTOTPSecretUnreadable)

	// Confirm2FA on a pending sealed secret, read without the key.
	pending := newSeal2FAWorld(t, true)
	setupToken := pending.setup2FA(t).SetupToken
	pending.svc.systemSealer = nil

	code, err := totp.GenerateCode(pending.secret, time.Now())
	require.NoError(t, err)

	_, err = pending.svc.Confirm2FA(pending.ctx, pending.user.UID,
		Confirm2FARequest{Code: code, SetupToken: setupToken})
	require.ErrorIs(t, err, ErrTOTPSecretUnreadable)
}

// TestHandle2FAErrorUnreadableSecretMapsTo500: an undecryptable seed is a
// server fault, answered 500 INTERNAL_ERROR — never 401 INVALID_2FA_CODE,
// which would send users hunting for a typo in their authenticator.
func TestHandle2FAErrorUnreadableSecretMapsTo500(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	handler := NewHandler(newSeal2FAWorld(t, false).svc, &config.Config{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(
		context.WithValue(context.Background(), base.ContextKeyClaims, &Claims{}),
		http.MethodPost, "/api/v1/auth/2fa/verify", nil)

	r.NoError(handler.handle2FAError(rec, req,
		&seal2FAWrappedError{err: ErrTOTPSecretUnreadable}))
	r.Equal(http.StatusInternalServerError, rec.Code)
	r.Equal(string(base.ErrorCodeInternalError), decodeErrorCode(t, rec))
}

// seal2FAWrappedError wraps ErrTOTPSecretUnreadable the way openTOTPSecret's
// callers do, so the errors.Is chain the handler relies on is exercised.
type seal2FAWrappedError struct{ err error }

func (e *seal2FAWrappedError) Error() string { return "open: " + e.err.Error() }
func (e *seal2FAWrappedError) Unwrap() error { return e.err }

// hex32Pattern matches the 32-hex-character (128-bit) recovery codes.
var hex32Pattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// TestRecoveryCodesHashedAtRest: Confirm2FA hands back 10 plaintext 128-bit
// codes once; the database keeps only their Argon2id digests; Recovery2FA
// burns a code exactly once.
func TestRecoveryCodesHashedAtRest(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, true)
	resp := w.setup2FA(t)
	confirm := w.confirm2FA(t, resp.SetupToken)

	r := require.New(t)
	r.Len(confirm.RecoveryCodes, recoveryCodeCount)

	for _, code := range confirm.RecoveryCodes {
		r.Regexp(hex32Pattern, code, "recovery codes are 128-bit (32 hex chars)")
	}

	got, err := w.dbSvc.GetUser(w.ctx, w.user.UID)
	r.NoError(err)
	r.Len(got.TOTPRecoveryCodes, recoveryCodeCount)

	for i, stored := range got.TOTPRecoveryCodes {
		r.True(passwords.IsHash(stored), "entry %d must be a hash: %q", i, stored)
		r.NotContains(confirm.RecoveryCodes, stored, "no plaintext code may leak into storage")
	}

	// A valid code signs in once.
	temp := w.tempFor(t)
	valid := confirm.RecoveryCodes[0]
	login, err := w.svc.Recovery2FA(w.ctx, temp, valid, edgeAuthContext)
	r.NoError(err)
	r.NotNil(login)

	// The same code is spent: a fresh temp token, same code, refused.
	temp2 := w.tempFor(t)
	_, err = w.svc.Recovery2FA(w.ctx, temp2, valid, edgeAuthContext)
	r.ErrorIs(err, ErrInvalidRecoveryCode)

	// A wrong code is refused on the remaining budget of codes.
	temp3 := w.tempFor(t)
	_, err = w.svc.Recovery2FA(w.ctx, temp3, strings.Repeat("f", 32), edgeAuthContext)
	r.ErrorIs(err, ErrInvalidRecoveryCode)

	// Exactly one code was removed.
	got, err = w.dbSvc.GetUser(w.ctx, w.user.UID)
	r.NoError(err)
	r.Len(got.TOTPRecoveryCodes, recoveryCodeCount-1)
}

// TestRecoveryCodesHashedWithoutKey: hashing needs no master key — the codes
// are hashed at rest even when encryption is disabled.
func TestRecoveryCodesHashedWithoutKey(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, false)
	resp := w.setup2FA(t)
	confirm := w.confirm2FA(t, resp.SetupToken)

	require.Len(t, confirm.RecoveryCodes, recoveryCodeCount)

	got, err := w.dbSvc.GetUser(w.ctx, w.user.UID)
	require.NoError(t, err)

	for i, stored := range got.TOTPRecoveryCodes {
		require.True(t, passwords.IsHash(stored), "entry %d must be a hash: %q", i, stored)
	}

	// The TOTP seed stays plaintext without a master key, and codes verify.
	require.False(t, isTOTPSecretSealed(w.storedSecret(t)))
}

// TestLegacyPlaintextRecoveryCodesStillVerify: rows written before hashing
// store plaintext codes; Recovery2FA verifies them through the constant-time
// fallback and burns them as before.
func TestLegacyPlaintextRecoveryCodesStillVerify(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, false)

	// Legacy enrollment: plaintext seed, plaintext codes, straight to the DB.
	secret := enableTestTOTP(w.ctx, t, w.dbSvc, w.user)
	w.secret = secret

	temp := w.tempFor(t)
	login, err := w.svc.Recovery2FA(w.ctx, temp, "recovery-one", edgeAuthContext)
	require.NoError(t, err)
	require.NotNil(t, login)

	// The other legacy code still works, on a fresh challenge.
	temp2 := w.tempFor(t)
	login2, err := w.svc.Recovery2FA(w.ctx, temp2, "recovery-two", edgeAuthContext)
	require.NoError(t, err)
	require.NotNil(t, login2)

	// A spent code no longer matches.
	temp3 := w.tempFor(t)
	_, err = w.svc.Recovery2FA(w.ctx, temp3, "recovery-one", edgeAuthContext)
	require.ErrorIs(t, err, ErrInvalidRecoveryCode)
}

// TestLegacyPlaintextTOTPSecretStillVerifies: a seed stored as base32 before
// encryption at rest keeps verifying without any migration.
func TestLegacyPlaintextTOTPSecretStillVerifies(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, true) // sealer present, as in production

	secret := enableTestTOTP(w.ctx, t, w.dbSvc, w.user)
	w.secret = secret

	plaintext, err := w.svc.openTOTPSecret(w.ctx, w.storedSecret(t))
	require.NoError(t, err)
	require.Equal(t, secret, plaintext, "legacy base32 passes through untouched")

	temp := w.tempFor(t)
	login, err := w.svc.Verify2FA(w.ctx, temp, w.codeFor(t), edgeAuthContext)
	require.NoError(t, err)
	require.NotNil(t, login)
}

// TestMigrate2FAMaterialSealsAndHashes: the startup migration seals legacy
// plaintext seeds and hashes legacy plaintext recovery codes in place,
// idempotently, and the old credentials keep working afterwards.
func TestMigrate2FAMaterialSealsAndHashes(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, true)

	// Legacy rows: plaintext seed, plaintext codes, 2FA on.
	secret := enableTestTOTP(w.ctx, t, w.dbSvc, w.user)
	w.secret = secret

	// Pass 1 migrates.
	stats, err := w.svc.Migrate2FAMaterial(w.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, stats.UsersScanned)
	require.Equal(t, 1, stats.SecretsSealed)
	require.Equal(t, 1, stats.RecoverySetsHashed)
	require.Equal(t, 2, stats.RecoveryCodesHashed)

	stored := w.storedSecret(t)
	require.True(t, isTOTPSecretSealed(stored))
	require.NotEqual(t, secret, stored)

	got, err := w.dbSvc.GetUser(w.ctx, w.user.UID)
	require.NoError(t, err)

	for _, code := range got.TOTPRecoveryCodes {
		require.True(t, passwords.IsHash(code))
	}

	// Pass 2 is a no-op: nothing is re-sealed or re-hashed.
	stats2, err := w.svc.Migrate2FAMaterial(w.ctx)
	require.NoError(t, err)
	require.False(t, stats2.Migrated())
	require.Equal(t, stored, w.storedSecret(t), "already sealed is left alone")

	// The legacy TOTP seed still verifies after the migration (one step past
	// the confirm code's step 0).
	temp := w.tempFor(t)
	login, err := w.svc.Verify2FA(w.ctx, temp, w.codeForOffset(t, 1), edgeAuthContext)
	require.NoError(t, err)
	require.NotNil(t, login)

	// And the legacy recovery codes still work, now behind their hashes.
	temp2 := w.tempFor(t)
	login2, err := w.svc.Recovery2FA(w.ctx, temp2, "recovery-one", edgeAuthContext)
	require.NoError(t, err)
	require.NotNil(t, login2)
}

// TestMigrate2FAMaterialWithoutKey: no master key — recovery codes are still
// hashed, the seeds stay plaintext until one is configured.
func TestMigrate2FAMaterialWithoutKey(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, false)

	secret := enableTestTOTP(w.ctx, t, w.dbSvc, w.user)
	w.secret = secret

	stats, err := w.svc.Migrate2FAMaterial(w.ctx)
	require.NoError(t, err)
	require.Equal(t, 0, stats.SecretsSealed)
	require.Equal(t, 1, stats.RecoverySetsHashed)
	require.False(t, isTOTPSecretSealed(w.storedSecret(t)))

	got, err := w.dbSvc.GetUser(w.ctx, w.user.UID)
	require.NoError(t, err)

	for _, code := range got.TOTPRecoveryCodes {
		require.True(t, passwords.IsHash(code))
	}
}

// TestMigrate2FAMaterialWrongKeyFails: a sealed seed the configured key
// cannot open stops the migration with ErrTOTPSecretUnreadable and leaves the
// row untouched, for the next boot with the right key.
func TestMigrate2FAMaterialWrongKeyFails(t *testing.T) {
	t.Parallel()

	// Enroll under key A.
	w := newSeal2FAWorld(t, true)
	setup := w.setup2FA(t)
	w.confirm2FA(t, setup.SetupToken)
	require.True(t, isTOTPSecretSealed(w.storedSecret(t)))
	sealedBefore := w.storedSecret(t)

	// A different key cannot open it: swap the sealer for one over another
	// key, on the same database.
	kek := make([]byte, 32)
	_, err := rand.Read(kek)
	require.NoError(t, err)

	otherKey, err := credentials.NewSystemSealer(kek, w.dbSvc)
	require.NoError(t, err)
	w.svc.systemSealer = otherKey

	_, err = w.svc.Migrate2FAMaterial(w.ctx)
	require.ErrorIs(t, err, ErrTOTPSecretUnreadable)

	// The row was not touched.
	require.Equal(t, sealedBefore, w.storedSecret(t))
}

// TestOpenTOTPSecretRejectsCorruptEnvelope: a value that looks sealed but
// does not open to a "value" string is an error, never silently empty.
func TestOpenTOTPSecretRejectsCorruptEnvelope(t *testing.T) {
	t.Parallel()

	w := newSeal2FAWorld(t, true)

	for _, tc := range []struct {
		name   string
		stored string
	}{
		{"empty json object", "{}"},
		{"missing value key", `{"other":"x"}`},
		{"value not a string", `{"value":42}`},
		{"not json at all", "{not-json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := w.svc.openTOTPSecret(w.ctx, tc.stored)
			require.ErrorIs(t, err, ErrTOTPSecretUnreadable)
		})
	}

	// Empty stays empty; plaintext passes through.
	plaintext, err := w.svc.openTOTPSecret(w.ctx, "")
	require.NoError(t, err)
	require.Empty(t, plaintext)

	plaintext, err = w.svc.openTOTPSecret(w.ctx, "JBSWY3DPEHPK3PXP")
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", plaintext)

	// And the happy path round-trips through the real sealer.
	sealed, err := w.svc.sealTOTPSecret(w.ctx, "JBSWY3DPEHPK3PXP")
	require.NoError(t, err)
	require.NotEqual(t, "JBSWY3DPEHPK3PXP", sealed)
	require.True(t, isTOTPSecretSealed(sealed))

	plaintext, err = w.svc.openTOTPSecret(w.ctx, sealed)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", plaintext)
}

// TestGenerateRecoveryCodesEntropy: the generator now mints 128-bit codes.
func TestGenerateRecoveryCodesEntropy(t *testing.T) {
	t.Parallel()

	codes, err := generateRecoveryCodes()
	require.NoError(t, err)
	require.Len(t, codes, recoveryCodeCount)

	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		require.Regexp(t, hex32Pattern, code)

		raw, err := hex.DecodeString(code)
		require.NoError(t, err)
		require.Len(t, raw, recoveryCodeBytes)
		require.NotContains(t, seen, code)
		seen[code] = true
	}
}
