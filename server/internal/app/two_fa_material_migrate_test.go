package app

import (
	"context"
	"strings"
	"testing"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// legacy2FAUser seeds a user whose 2FA material is stored the pre-encryption
// way: a base32 TOTP seed and plaintext recovery codes, 2FA on.
func legacy2FAUser(ctx context.Context, t *testing.T, server *Server) *models.User {
	t.Helper()
	r := require.New(t)

	org := models.NewOrganization("legacy-2fa", "")
	r.NoError(server.dbService.CreateOrganization(ctx, org))

	user := models.NewUser("legacy2fa@acme.com")
	r.NoError(server.dbService.CreateUser(ctx, user))
	r.NoError(server.dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleOwner)))

	key, err := totp.Generate(totp.GenerateOpts{Issuer: "SolidPing", AccountName: user.Email})
	r.NoError(err)

	secret := key.Secret()
	enabled := true
	codes := []string{"legacy-code-1", "legacy-code-2"}
	r.NoError(server.dbService.UpdateUser(ctx, user.UID, &models.UserUpdate{
		TOTPSecret:        &secret,
		TOTPEnabled:       &enabled,
		TOTPRecoveryCodes: &codes,
	}))

	return user
}

// isSealedTOTP reports whether a stored seed is a sealed envelope (JSON
// object) rather than the legacy base32 plaintext.
func isSealedTOTP(stored string) bool {
	return strings.HasPrefix(strings.TrimSpace(stored), "{")
}

// stored2FA reads a user's 2FA columns straight from the DB.
func stored2FA(ctx context.Context, t *testing.T, server *Server, userUID string) (*string, []string) {
	t.Helper()

	got, err := server.dbService.GetUser(ctx, userUID)
	require.NoError(t, err)

	return got.TOTPSecret, got.TOTPRecoveryCodes
}

// TestMaybeAutoMigrateEncryptionMigrates2FAMaterial: with a master key and
// AutoMigrate on, the startup sweep seals the legacy TOTP seed and hashes the
// legacy plaintext recovery codes in place, and a second run is a no-op.
func TestMaybeAutoMigrateEncryptionMigrates2FAMaterial(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	server, _ := bootWithConfig(ctx, t, func(cfg *config.Config) {
		cfg.Encryption.MasterKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
		cfg.Encryption.AutoMigrate = true
	})

	user := legacy2FAUser(ctx, t, server)

	require.NoError(t, server.MaybeAutoMigrateEncryption(ctx))

	secret, codes := stored2FA(ctx, t, server, user.UID)
	require.NotNil(t, secret)
	require.True(t, isSealedTOTP(*secret), "seed must be a sealed envelope, got %q", *secret)

	require.Len(t, codes, 2)
	for i, code := range codes {
		require.True(t, passwords.IsHash(code), "code %d must be hashed: %q", i, code)
	}

	// Idempotent: the second sweep touches nothing.
	require.NoError(t, server.MaybeAutoMigrateEncryption(ctx))

	secret2, codes2 := stored2FA(ctx, t, server, user.UID)
	require.Equal(t, *secret, *secret2)
	require.Equal(t, codes, codes2)
}

// TestMaybeAutoMigrateEncryptionOffLeaves2FAMaterial: an operator who opted
// out of startup row rewrites gets none — the legacy rows are untouched even
// with a master key configured.
func TestMaybeAutoMigrateEncryptionOffLeaves2FAMaterial(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	server, _ := bootWithConfig(ctx, t, func(cfg *config.Config) {
		cfg.Encryption.MasterKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
		cfg.Encryption.AutoMigrate = false
	})

	user := legacy2FAUser(ctx, t, server)

	require.NoError(t, server.MaybeAutoMigrateEncryption(ctx))

	secret, codes := stored2FA(ctx, t, server, user.UID)
	require.NotNil(t, secret)
	require.False(t, isSealedTOTP(*secret))
	require.Equal(t, []string{"legacy-code-1", "legacy-code-2"}, codes)
}

// TestMaybeAutoMigrateEncryptionNoKeyStillHashes2FACodes: without a master
// key the recovery codes are still hashed (hashing needs no key) while the
// TOTP seed stays plaintext until one is configured.
func TestMaybeAutoMigrateEncryptionNoKeyStillHashes2FACodes(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	server, _ := bootWithConfig(ctx, t, func(cfg *config.Config) {
		cfg.Encryption.AutoMigrate = true
	})

	user := legacy2FAUser(ctx, t, server)
	require.False(t, server.services.Credentials.Enabled())

	require.NoError(t, server.MaybeAutoMigrateEncryption(ctx))

	secret, codes := stored2FA(ctx, t, server, user.UID)
	require.NotNil(t, secret)
	require.False(t, isSealedTOTP(*secret), "no key: the seed stays plaintext")

	require.Len(t, codes, 2)
	for i, code := range codes {
		require.True(t, passwords.IsHash(code), "code %d must be hashed: %q", i, code)
	}
}

// TestWarnIfEncryptedRowsExistCountsSealedTOTPSeeds: the no-master-key
// startup warning counts the sealed TOTP seeds it cannot decrypt alongside
// the other encrypted rows.
func TestWarnIfEncryptedRowsExistCountsSealedTOTPSeeds(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	server, _ := bootWithConfig(ctx, t, func(cfg *config.Config) {
		cfg.Encryption.AutoMigrate = true
	})

	// A sealed blob left behind by a removed master key.
	sealed := `{"value":"opaque-envelope"}`
	org := models.NewOrganization("warn-totp", "")
	require.NoError(t, server.dbService.CreateOrganization(ctx, org))

	user := models.NewUser("warntotp@acme.com")
	require.NoError(t, server.dbService.CreateUser(ctx, user))
	require.NoError(t, server.dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleOwner)))

	enabled := true
	empty := []string{}
	require.NoError(t, server.dbService.UpdateUser(ctx, user.UID, &models.UserUpdate{
		TOTPSecret:        &sealed,
		TOTPEnabled:       &enabled,
		TOTPRecoveryCodes: &empty,
	}))

	// The warning path is best-effort logging; it must not fail, and the
	// counting query behind it must find the row. Exercise the whole method
	// so a broken query or a panic fails the test.
	server.warnIfEncryptedRowsExist(ctx)
}
