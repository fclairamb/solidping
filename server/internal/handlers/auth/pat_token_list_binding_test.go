package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// patTokenListFixture: the PAT binding fixture (a user of orgs A and B with a
// PAT bound to A), plus a session in each org (spec 2026-12-21-02).
type patTokenListFixture struct {
	*patBindingFixture

	handler  *Handler
	ctx      context.Context //nolint:containedctx // test fixture
	patUID   string
	sessionA string
	sessionB string
	refreshB string
}

func newPATTokenListFixture(t *testing.T, suffix string) *patTokenListFixture {
	t.Helper()
	r := require.New(t)

	ctx := t.Context()
	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	cfg := impersonationTestConfig()
	svc := NewService(dbSvc, cfg.Auth, cfg, nil, nil)
	base := newPATBindingFixture(ctx, t, svc, dbSvc, suffix)

	_, err = svc.SwitchOrg(ctx, base.user.UID, base.orgA.Slug, Context{})
	r.NoError(err)
	loginB, err := svc.SwitchOrg(ctx, base.user.UID, base.orgB.Slug, Context{})
	r.NoError(err)

	f := &patTokenListFixture{
		patBindingFixture: base, handler: NewHandler(svc, cfg), ctx: ctx, refreshB: loginB.RefreshToken,
	}

	tokens, err := dbSvc.ListUserTokens(ctx, base.user.UID)
	r.NoError(err)

	for _, tok := range tokens {
		switch {
		case tok.Type == models.TokenTypePAT:
			f.patUID = tok.UID
		case tok.Type == models.TokenTypeRefresh && *tok.OrganizationUID == base.orgA.UID:
			f.sessionA = tok.UID
		case tok.Type == models.TokenTypeRefresh && *tok.OrganizationUID == base.orgB.UID:
			f.sessionB = tok.UID
		}
	}

	r.NotEmpty(f.patUID)
	r.NotEmpty(f.sessionA)
	r.NotEmpty(f.sessionB)

	return f
}

// request builds a request the way RequireAuth would: claims in the context,
// and the PAT marker when the claims come from a PAT.
func (f *patTokenListFixture) request(method string, claims *Claims, tokenUID string) *http.Request {
	ctx := context.WithValue(f.ctx, base.ContextKeyClaims, claims)
	if claims.IsPAT() {
		ctx = WithPATCredential(ctx)
	}

	rctx := chi.NewRouteContext()
	if tokenUID != "" {
		rctx.URLParams.Add("tokenUid", tokenUID)
	}

	ctx = context.WithValue(ctx, chi.RouteCtxKey, rctx)

	return httptest.NewRequestWithContext(ctx, method, "/api/v1/auth/tokens", http.NoBody)
}

func (f *patTokenListFixture) list(t *testing.T, claims *Claims) map[string]string {
	t.Helper()
	r := require.New(t)

	rec := httptest.NewRecorder()
	r.NoError(f.handler.GetAllUserTokens(rec, f.request(http.MethodGet, claims, "")))
	r.Equal(http.StatusOK, rec.Code, rec.Body.String())

	var resp TokenListResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &resp))

	orgByUID := make(map[string]string, len(resp.Data))
	for _, tok := range resp.Data {
		orgByUID[tok.UID] = tok.OrgSlug
	}

	return orgByUID
}

func (f *patTokenListFixture) revoke(t *testing.T, claims *Claims, tokenUID string) int {
	t.Helper()

	rec := httptest.NewRecorder()
	require.NoError(t, f.handler.RevokeToken(rec, f.request(http.MethodDelete, claims, tokenUID)))

	return rec.Code
}

func (f *patTokenListFixture) session() *Claims {
	return &Claims{UserUID: f.user.UID, OrgSlug: f.orgA.Slug}
}

func TestPATTokenListOrgBinding(t *testing.T) {
	t.Parallel()

	var seq atomic.Int64

	newFixture := func(t *testing.T) *patTokenListFixture {
		t.Helper()

		return newPATTokenListFixture(t, "tl"+strconv.FormatInt(seq.Add(1), 10))
	}

	t.Run("a PAT lists no token of another org", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newFixture(t)

		tokens := f.list(t, f.claims)
		r.NotContains(tokens, f.sessionB)

		for uid, slug := range tokens {
			r.Equal(f.orgA.Slug, slug, "token %s", uid)
		}

		// Positive control: the PAT still sees its org, itself included.
		r.Contains(tokens, f.sessionA)
		r.Contains(tokens, f.patUID)
	})

	t.Run("a PAT cannot revoke a session of another org", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newFixture(t)

		r.Equal(http.StatusNotFound, f.revoke(t, f.claims, f.sessionB))

		_, err := f.svc.Refresh(f.ctx, f.refreshB)
		r.NoError(err, "the org B session still refreshes")
	})

	t.Run("a session lists and revokes every org", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newFixture(t)

		tokens := f.list(t, f.session())
		r.Equal(f.orgB.Slug, tokens[f.sessionB])
		r.Equal(f.orgA.Slug, tokens[f.sessionA])

		r.Equal(http.StatusNoContent, f.revoke(t, f.session(), f.sessionB))

		_, err := f.svc.Refresh(f.ctx, f.refreshB)
		r.Error(err, "the org B session is revoked")
	})

	t.Run("a PAT revokes a session of its org, then itself", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newFixture(t)

		r.Equal(http.StatusNoContent, f.revoke(t, f.claims, f.sessionA))
		r.Equal(http.StatusNoContent, f.revoke(t, f.claims, f.patUID))

		tokens := f.list(t, f.session())
		r.NotContains(tokens, f.sessionA)
		r.NotContains(tokens, f.patUID)
		r.Contains(tokens, f.sessionB)
	})

	t.Run("a PAT whose org is gone revokes nothing", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)
		f := newFixture(t)

		orphan := *f.claims
		orphan.OrgSlug = "no-such-org"
		r.Equal(http.StatusNotFound, f.revoke(t, &orphan, f.sessionA))
		r.Empty(f.list(t, &orphan))
	})
}
