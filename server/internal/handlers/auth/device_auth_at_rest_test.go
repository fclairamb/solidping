package auth

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// Issue 1637: the device authorization code is stored hashed, and the pending
// PAT of an approved request is sealed at rest, in both the classic (polling)
// and the redirect (code exchange) delivery paths.

// deviceAuthRawRow is the at-rest shape of a device_auth_requests row, read
// straight from the database below the repository layer.
type deviceAuthRawRow struct {
	DeviceCode string  `bun:"device_code"`
	TokenValue *string `bun:"token_value"`
}

// rawDeviceAuthRow reads the raw device_code/token_value columns of the request
// with this user code, bypassing every repository mapping.
func rawDeviceAuthRow(
	ctx context.Context, t *testing.T, dbSvc db.Service, userCode string,
) deviceAuthRawRow {
	t.Helper()

	var row deviceAuthRawRow
	require.NoError(t, dbSvc.DB().NewRaw(
		"SELECT device_code, token_value FROM device_auth_requests WHERE user_code = ?",
		NormalizeDeviceUserCode(userCode),
	).Scan(ctx, &row))

	return row
}

// newSealedKey returns a fresh master key.
func newSealedKey(t *testing.T) []byte {
	t.Helper()

	kek := make([]byte, 32)
	_, err := rand.Read(kek)
	require.NoError(t, err)

	return kek
}

// newDeviceSealedWorld is an auth service whose job secrets seal under a real
// master key, as in production.
func newDeviceSealedWorld(t *testing.T) (*Service, db.Service, context.Context) {
	t.Helper()

	fullCfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "https://ping.example.com"},
		Auth: config.AuthConfig{
			Keys:               signingkeys.Static([]byte("test-jwt-secret")),
			AccessTokenExpiry:  time.Hour,
			RefreshTokenExpiry: 7 * 24 * time.Hour,
		},
	}
	svc, dbSvc, ctx := setupAuthTestServiceWithJobs(t, fullCfg)

	kek := newSealedKey(t)

	org, err := credentials.NewService(kek, credentials.NewParamStore(dbSvc))
	require.NoError(t, err)

	system, err := credentials.NewSystemSealer(kek, dbSvc)
	require.NoError(t, err)

	svc.SetJobSecrets(credentials.NewJobSecrets(org, system))

	return svc, dbSvc, ctx
}

// deviceTestSetup is an org/user/claims triple for the at-rest tests.
func deviceTestSetup(
	ctx context.Context, t *testing.T, dbSvc db.Service, orgSlug string,
) (*models.Organization, *Claims) {
	t.Helper()

	org, _, claims := deviceTestUser(ctx, t, dbSvc, orgSlug, orgSlug+"@acme.com")

	return org, claims
}

// TestDeviceCodeHashedAtRestWithMasterKey: the raw device_code column holds
// the SHA-256 of the code the client received, never the plaintext; approval
// seals the pending PAT under the system DEK; the poll delivers a working PAT
// exactly once and consumes the row.
func TestDeviceCodeHashedAtRestWithMasterKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, dbSvc, ctx := newDeviceSealedWorld(t)
	_, claims := deviceTestSetup(ctx, t, dbSvc, "device-rest-sealed")

	start, err := svc.StartDeviceAuthorization(ctx, "sp CLI", DeviceRequester{})
	r.NoError(err)

	row := rawDeviceAuthRow(ctx, t, dbSvc, start.UserCode)
	r.Equal(models.HashDeviceAuthCode(start.DeviceCode), row.DeviceCode,
		"the stored device code is the hash of the issued one")
	r.NotEqual(start.DeviceCode, row.DeviceCode, "the plaintext device code never reaches the database")

	r.NoError(svc.RespondToDeviceConsent(ctx, claims, start.UserCode, "", true))

	row = rawDeviceAuthRow(ctx, t, dbSvc, start.UserCode)
	r.NotNil(row.TokenValue)
	r.False(credentials.IsPlaintextEnvelope(*row.TokenValue), "a master key seals the pending PAT for real")
	r.NotContains(*row.TokenValue, PATTokenPrefix, "the raw PAT is not at rest")

	clearDevicePollStamp(ctx, t, dbSvc, start.DeviceCode)

	token, err := svc.PollDeviceToken(ctx, start.DeviceCode)
	r.NoError(err)
	r.True(strings.HasPrefix(token, PATTokenPrefix), "the poll hands back a PAT")

	patClaims, err := svc.ValidatePATToken(ctx, token)
	r.NoError(err, "the delivered PAT works")
	r.NotEmpty(patClaims.UserUID)

	// Exactly once: the row is consumed and a replay looks expired.
	_, err = svc.PollDeviceToken(ctx, start.DeviceCode)
	r.ErrorIs(err, ErrDeviceExpiredToken)

	var count int
	err = dbSvc.DB().NewRaw(
		"SELECT count(*) FROM device_auth_requests WHERE user_code = ?",
		NormalizeDeviceUserCode(start.UserCode),
	).Scan(ctx, &count)
	r.NoError(err)
	r.Zero(count, "delivery deletes the row")
}

// TestDeviceRedirectTokenSealedAtRest: in redirect mode the pending PAT is
// sealed too, and the exchange still delivers a working PAT exactly once.
func TestDeviceRedirectTokenSealedAtRest(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, dbSvc, ctx := newDeviceSealedWorld(t)
	org, claims := deviceTestSetup(ctx, t, dbSvc, "device-rest-redirect")

	start, err := svc.StartDeviceAuthorizationWithRedirect(ctx, "", DeviceRequester{}, chromeRedirect())
	r.NoError(err)

	redirectTo, err := svc.RespondToDeviceConsentWithRedirect(ctx, claims, start.UserCode, org.Slug, true)
	r.NoError(err)

	code, _ := codeFrom(t, redirectTo)

	row := rawDeviceAuthRow(ctx, t, dbSvc, start.UserCode)
	r.NotNil(row.TokenValue)
	r.False(credentials.IsPlaintextEnvelope(*row.TokenValue), "a master key seals the pending PAT for real")
	r.NotContains(*row.TokenValue, PATTokenPrefix, "the raw PAT is not at rest")

	token, err := svc.ExchangeDeviceCode(ctx, start.DeviceCode, code, testVerifier)
	r.NoError(err)

	patClaims, err := svc.ValidatePATToken(ctx, token)
	r.NoError(err, "the exchanged PAT works")
	r.Equal(org.Slug, patClaims.OrgSlug)

	_, err = svc.ExchangeDeviceCode(ctx, start.DeviceCode, code, testVerifier)
	r.ErrorIs(err, ErrDeviceInvalidGrant, "the exchange is exactly-once")
}

// TestDeviceTokenPlaintextEnvelopeWithoutMasterKey: without a master key the
// pending PAT goes into a v3 plaintext envelope (the documented fallback —
// not encrypted), and the flow still works end to end.
func TestDeviceTokenPlaintextEnvelopeWithoutMasterKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	_, claims := deviceTestSetup(ctx, t, dbSvc, "device-rest-plain")

	start, err := svc.StartDeviceAuthorization(ctx, "sp CLI", DeviceRequester{})
	r.NoError(err)

	row := rawDeviceAuthRow(ctx, t, dbSvc, start.UserCode)
	r.Equal(models.HashDeviceAuthCode(start.DeviceCode), row.DeviceCode,
		"the device code is hashed even without a master key")

	r.NoError(svc.RespondToDeviceConsent(ctx, claims, start.UserCode, "", true))

	row = rawDeviceAuthRow(ctx, t, dbSvc, start.UserCode)
	r.NotNil(row.TokenValue)
	r.True(credentials.IsPlaintextEnvelope(*row.TokenValue),
		"without a master key the PAT sits in a plaintext envelope")
	r.False(strings.HasPrefix(*row.TokenValue, PATTokenPrefix), "the envelope is not the raw PAT")

	clearDevicePollStamp(ctx, t, dbSvc, start.DeviceCode)

	token, err := svc.PollDeviceToken(ctx, start.DeviceCode)
	r.NoError(err, "the plaintext envelope still delivers")
	r.True(strings.HasPrefix(token, PATTokenPrefix))
}

// TestDeviceAuthLegacyRowsStillWork: rows written before issue 1637 hold a
// plaintext device code and a raw token_value; both must keep working until
// their TTL expires.
func TestDeviceAuthLegacyRowsStillWork(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	org, claims := deviceTestSetup(ctx, t, dbSvc, "device-rest-legacy")

	start, err := svc.StartDeviceAuthorization(ctx, "sp CLI", DeviceRequester{})
	r.NoError(err)

	// Simulate a pre-1637 row: plaintext device code.
	_, err = dbSvc.DB().NewUpdate().Model((*models.DeviceAuthRequest)(nil)).
		Set("device_code = ?", start.DeviceCode).
		Where("user_code = ?", start.UserCode).
		Exec(ctx)
	r.NoError(err)

	req, err := dbSvc.GetDeviceAuthRequestByDeviceCode(ctx, start.DeviceCode)
	r.NoError(err, "the plaintext fallback still finds legacy rows")

	pat, err := svc.CreatePAT(ctx, org.Slug, claims.UserUID, CreateTokenRequest{Name: "legacy"})
	r.NoError(err)

	// Simulate a pre-1637 approval: raw token value, no envelope.
	won, err := dbSvc.ResolveDeviceAuthRequest(ctx, req.UID, &models.DeviceAuthResolution{
		Status: models.DeviceAuthStatusApproved, UserUID: claims.UserUID, OrganizationUID: org.UID,
		TokenUID: pat.UID, TokenValue: pat.Token,
	})
	r.NoError(err)
	r.True(won)

	clearDevicePollStamp(ctx, t, dbSvc, start.DeviceCode)

	token, err := svc.PollDeviceToken(ctx, start.DeviceCode)
	r.NoError(err, "the legacy raw token is delivered through the legacy open path")
	r.Equal(pat.Token, token)
}

// failingSystemSealer is a system scope sealer that claims to be enabled and
// always fails, simulating an unavailable master key at seal time.
type failingSystemSealer struct{}

func (failingSystemSealer) Enabled() bool { return true }

func (failingSystemSealer) Seal(context.Context, map[string]any) (string, error) {
	return "", errSystemParamsDown
}

func (failingSystemSealer) Open(context.Context, string) (map[string]any, error) {
	return nil, errSystemParamsDown
}

// TestDeviceSealingFailureRevokesThePAT: when the pending PAT cannot be
// sealed, the minted PAT is revoked rather than orphaned and the decision is
// not published.
func TestDeviceSealingFailureRevokesThePAT(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, dbSvc, ctx := setupAuthTestServiceWithConfig(t, "https://ping.example.com")
	svc.SetJobSecrets(credentials.NewJobSecrets(nil, failingSystemSealer{}))

	org, claims := deviceTestSetup(ctx, t, dbSvc, "device-rest-sealfail")

	start, err := svc.StartDeviceAuthorization(ctx, "sp CLI", DeviceRequester{})
	r.NoError(err)

	pat, err := svc.CreatePAT(ctx, org.Slug, claims.UserUID, CreateTokenRequest{Name: "sealfail"})
	r.NoError(err)

	stored, err := dbSvc.GetDeviceAuthRequestByDeviceCode(ctx, start.DeviceCode)
	r.NoError(err)

	r.Error(svc.publishDeviceDecision(ctx, stored.UID, &models.DeviceAuthResolution{
		Status: models.DeviceAuthStatusApproved, UserUID: claims.UserUID, OrganizationUID: org.UID,
		TokenUID: pat.UID, TokenValue: pat.Token,
	}, pat), "the sealing failure fails the decision")

	_, err = dbSvc.GetUserToken(ctx, pat.UID)
	r.Error(err, "the minted PAT is revoked, never orphaned")

	// The decision was not published: the row is still pending.
	after, err := dbSvc.GetDeviceAuthRequestByDeviceCode(ctx, start.DeviceCode)
	r.NoError(err)
	r.Equal(models.DeviceAuthStatusPending, after.Status)
}

// TestDeviceUnopenableTokenFailsLoudlyAndKeepsRow: a sealed token whose key is
// gone is never delivered as ciphertext; the poll answers with a plain error
// (not expired_token) and leaves the row unconsumed so a later poll can retry.
func TestDeviceUnopenableTokenFailsLoudlyAndKeepsRow(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	svc, dbSvc, ctx := newDeviceSealedWorld(t)
	_, claims := deviceTestSetup(ctx, t, dbSvc, "device-rest-badkey")

	start, err := svc.StartDeviceAuthorization(ctx, "sp CLI", DeviceRequester{})
	r.NoError(err)

	r.NoError(svc.RespondToDeviceConsent(ctx, claims, start.UserCode, "", true))

	// Re-key the service: the envelope was sealed under another master key.
	original := svc.jobSecrets
	other, err := credentials.NewSystemSealer(newSealedKey(t), dbSvc)
	require.NoError(t, err)
	svc.SetJobSecrets(credentials.NewJobSecrets(nil, other))

	clearDevicePollStamp(ctx, t, dbSvc, start.DeviceCode)

	for range 2 {
		token, pollErr := svc.PollDeviceToken(ctx, start.DeviceCode)
		r.Empty(token)
		r.Error(pollErr)
		r.NotErrorIs(pollErr, ErrDeviceExpiredToken, "an open failure is not an expired_token")
		r.NotContains(pollErr.Error(), "pat_", "the error never quotes the stored value")
	}

	// Positive control: with the right key the very same row delivers, and
	// the open failures above left it unconsumed.
	svc.SetJobSecrets(original)

	clearDevicePollStamp(ctx, t, dbSvc, start.DeviceCode)

	token, err := svc.PollDeviceToken(ctx, start.DeviceCode)
	r.NoError(err)
	r.True(strings.HasPrefix(token, PATTokenPrefix))
}
