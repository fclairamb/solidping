package oauth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestIssueAuthCodeStoresHashedStateKey pins issue 1641: the state_entries key
// carries the SHA-256 of the code's random suffix, never the suffix itself; the
// code still exchanges exactly once.
func TestIssueAuthCodeStoresHashedStateKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := setupOAuthService(t)

	code, err := f.svc.IssueAuthCode(f.ctx, f.grant(challengeFor(testVerifier), ScopeMCP))
	r.NoError(err)

	orgUID, random, ok := splitAuthCode(code)
	r.True(ok)

	var plainCount int
	r.NoError(f.db.DB().NewRaw(
		"SELECT count(*) FROM state_entries WHERE organization_uid = ? AND key = ?",
		orgUID, authCodeKeyPrefix+random,
	).Scan(f.ctx, &plainCount))
	r.Zero(plainCount, "the plaintext random suffix must not appear in state_entries.key")

	var hashedCount int
	r.NoError(f.db.DB().NewRaw(
		"SELECT count(*) FROM state_entries WHERE organization_uid = ? AND key = ?",
		orgUID, authCodeStateKey(random),
	).Scan(f.ctx, &hashedCount))
	r.Equal(1, hashedCount, "the grant lives under the hashed key")

	res, err := f.svc.ExchangeAuthCode(f.ctx, code, f.client.ClientID, testRedirectURI, testVerifier)
	r.NoError(err)
	r.NotEmpty(res.AccessToken)

	_, err = f.svc.ExchangeAuthCode(f.ctx, code, f.client.ClientID, testRedirectURI, testVerifier)
	r.ErrorIs(err, errInvalidGrant, "a replay must fail")
}

// TestExchangeAuthCodeAcceptsLegacyPlaintextKey: a code issued by an instance
// on the previous version (plaintext state key) still exchanges within its TTL,
// and is consumed from that key.
func TestExchangeAuthCodeAcceptsLegacyPlaintextKey(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := setupOAuthService(t)

	code, err := f.svc.IssueAuthCode(f.ctx, f.grant(challengeFor(testVerifier), ScopeMCP))
	r.NoError(err)

	orgUID, random, ok := splitAuthCode(code)
	r.True(ok)

	hashedKey := authCodeStateKey(random)
	entry, err := f.db.GetStateEntry(f.ctx, &orgUID, hashedKey)
	r.NoError(err)
	r.NotNil(entry)
	r.NotNil(entry.Value)

	consumed, err := f.db.DeleteStateEntry(f.ctx, &orgUID, hashedKey)
	r.NoError(err)
	r.True(consumed)

	ttl := time.Minute
	r.NoError(f.db.SetStateEntry(f.ctx, &orgUID, authCodeKeyPrefix+random, entry.Value, &ttl))

	res, err := f.svc.ExchangeAuthCode(f.ctx, code, f.client.ClientID, testRedirectURI, testVerifier)
	r.NoError(err)
	r.NotEmpty(res.AccessToken)

	_, err = f.svc.ExchangeAuthCode(f.ctx, code, f.client.ClientID, testRedirectURI, testVerifier)
	r.ErrorIs(err, errInvalidGrant, "the legacy row is consumed on first exchange")
}
