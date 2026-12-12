package auth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// patClaimsExpiringIn mints a PAT for the fixture member that expires after
// ttl (never when ttl is 0) and returns the claims a request carrying it gets.
func patClaimsExpiringIn(t *testing.T, f *coverFixture, ttl time.Duration) *Claims {
	t.Helper()
	r := require.New(t)

	req := CreateTokenRequest{Name: "parent"}
	if ttl > 0 {
		exp := time.Now().Add(ttl)
		req.ExpiresAt = &exp
	}

	pat, err := f.svc.CreatePAT(f.ctx, f.org, f.member.UserUID, req)
	r.NoError(err)

	claims, err := f.svc.ValidatePATToken(f.ctx, pat.Token)
	r.NoError(err)
	r.True(claims.IsPAT())

	return claims
}

func childBody(t *testing.T, expiresAt *time.Time) string {
	t.Helper()

	if expiresAt == nil {
		return `{"name":"child"}`
	}

	return fmt.Sprintf(`{"name":"child","expiresAt":%q}`, expiresAt.UTC().Format(time.RFC3339))
}

// TestPATCannotMintLongerLivedPAT covers GHSA-jccr-gw48-wq9m §3: a PAT that
// expires tomorrow must not mint a replacement that outlives it.
func TestPATCannotMintLongerLivedPAT(t *testing.T) {
	t.Parallel()

	f := newCoverFixture(t)
	parent := patClaimsExpiringIn(t, f, 24*time.Hour)
	in30Days := time.Now().Add(30 * 24 * time.Hour)

	for name, expiresAt := range map[string]*time.Time{
		"no expiry":       nil,
		"expires in 30 d": &in30Days,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			rec := f.do(t, coverCall{
				fn: f.h.CreateToken, claims: parent,
				params: map[string]string{"org": f.org}, body: childBody(t, expiresAt),
			})
			r.Equal(http.StatusForbidden, rec.Code, rec.Body.String())

			var body struct {
				Code   string `json:"code"`
			}
			r.NoError(json.Unmarshal(rec.Body.Bytes(), &body))
			r.Equal(string(base.ErrorCodePATForbidden), body.Code)
			r.Contains(rec.Body.String(), "sign in")
		})
	}
}

// TestPATCanMintShorterLivedPAT is the positive control: rotation within the
// parent's lifetime keeps working, and a dashboard session or a PAT that never
// expires keeps today's behaviour.
func TestPATCanMintShorterLivedPAT(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f := newCoverFixture(t)
	parent := patClaimsExpiringIn(t, f, 24*time.Hour)
	inOneHour := time.Now().Add(time.Hour)
	orgP := map[string]string{"org": f.org}

	rec := f.do(t, coverCall{fn: f.h.CreateToken, claims: parent, params: orgP, body: childBody(t, &inOneHour)})
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	// The parent's own expiry is the limit, not past it.
	sameExpiry := parent.ExpiresAt.Time
	rec = f.do(t, coverCall{fn: f.h.CreateToken, claims: parent, params: orgP, body: childBody(t, &sameExpiry)})
	r.Equal(http.StatusCreated, rec.Code, rec.Body.String())

	rec = f.do(t, coverCall{fn: f.h.CreateToken, claims: f.member, params: orgP, body: childBody(t, nil)})
	r.Equal(http.StatusCreated, rec.Code, "a dashboard session can still mint a non-expiring PAT")

	forever := patClaimsExpiringIn(t, f, 0)
	rec = f.do(t, coverCall{fn: f.h.CreateToken, claims: forever, params: orgP, body: childBody(t, nil)})
	r.Equal(http.StatusCreated, rec.Code, "a non-expiring PAT keeps today's behaviour")
}

func TestCheckPATChildExpiryMarkedContext(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	// A request marked as PAT-authenticated by RequireAuth is limited even
	// when the claims object lost its unexported flag.
	ctx := WithPATCredential(t.Context())
	claims := &Claims{}
	r.NoError(CheckPATChildExpiry(ctx, claims, nil), "a non-expiring caller is not limited")

	r.NoError(CheckPATChildExpiry(t.Context(), nil, nil))
}
