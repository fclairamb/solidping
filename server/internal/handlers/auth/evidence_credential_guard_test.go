package auth

import (
	"net/http"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

func TestValidatePATScopes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		scopes []string
		ok     bool
	}{
		{"full access", nil, true},
		{"mcp", []string{"mcp"}, true},
		{"mcp:read", []string{"mcp:read"}, true},
		{"both mcp scopes", []string{"mcp", "mcp:read"}, true},
		{"evidence alone", []string{"evidence:read"}, true},
		{"evidence with mcp", []string{"evidence:read", "mcp"}, false},
		{"evidence twice", []string{"evidence:read", "evidence:read"}, false},
		{"unknown", []string{"nope"}, false},
		{"unknown with mcp", []string{"mcp", "checks:write"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := ValidatePATScopes(tc.scopes)
			if tc.ok {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, ErrInvalidScope)
		})
	}
}

func TestEvidenceCredentialClassification(t *testing.T) {
	t.Parallel()

	evidencePAT := &Claims{Scopes: []string{ScopeEvidenceRead}, pat: true}
	require.True(t, evidencePAT.IsEvidenceCredential())
	require.False(t, evidencePAT.IsMCPCredential(), "an evidence token has its own allowlist")
	require.True(t, evidencePAT.IsNarrowCredential())

	// A signed JWT cannot claim to be one: the PAT flag is unexported.
	jwtEvidence := &Claims{Scopes: []string{ScopeEvidenceRead}}
	require.False(t, jwtEvidence.IsEvidenceCredential())
	require.True(t, jwtEvidence.IsMCPCredential())

	// Nor an OAuth access token that carries the scope.
	oauthEvidence := &Claims{
		Scopes: []string{ScopeEvidenceRead}, pat: true,
		RegisteredClaims: jwt.RegisteredClaims{Audience: jwt.ClaimStrings{"https://acme.example/api/v1/mcp"}},
	}
	require.False(t, oauthEvidence.IsEvidenceCredential())
	require.True(t, oauthEvidence.IsMCPCredential())

	// Any other scoped PAT, an unknown scope included, stays an MCP credential.
	for _, scopes := range [][]string{{"mcp:read"}, {"nope"}, {ScopeEvidenceRead, "mcp"}} {
		claims := &Claims{Scopes: scopes, pat: true}
		require.False(t, claims.IsEvidenceCredential(), scopes)
		require.True(t, claims.IsMCPCredential(), scopes)
		require.True(t, claims.IsNarrowCredential(), scopes)
	}

	plain := &Claims{pat: true}
	require.False(t, plain.IsEvidenceCredential())
	require.False(t, plain.IsNarrowCredential())

	var none *Claims
	require.False(t, none.IsEvidenceCredential())
	require.False(t, none.IsMCPCredential())
}

func TestIsEvidenceRouteAllowed(t *testing.T) {
	t.Parallel()

	require.True(t, IsEvidenceRouteAllowed(http.MethodGet, EvidencePatternInventory))
	require.True(t, IsEvidenceRouteAllowed(http.MethodGet, EvidencePatternPack))
	require.False(t, IsEvidenceRouteAllowed(http.MethodPost, EvidencePatternInventory))
	require.False(t, IsEvidenceRouteAllowed(http.MethodGet, "/api/v1/orgs/{org}/checks"))
	require.False(t, IsEvidenceRouteAllowed(http.MethodGet, "/api/v1/orgs/{org}/evidence/tokens"))
	require.False(t, IsEvidenceRouteAllowed(http.MethodPost, "/api/v1/orgs/{org}/access-review/complete"))
	require.Len(t, EvidenceAllowedRoutes(), 10)
}
