package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// demoEnv is a fully wired server (real NewServer + real SetupRoutes over
// in-memory SQLite) with one org, one demo user and one ordinary user — the
// minimum needed to drive the write guard through the REAL route table.
type demoEnv struct {
	t          *testing.T
	server     *Server
	ts         *httptest.Server
	org        *models.Organization
	demoToken  string
	plainToken string
}

// newDemoEnv builds the demo-guard test server. hooks are bun query hooks
// installed when the database is opened: one added to the live DB afterwards
// races with the queries in flight.
func newDemoEnv(t *testing.T, hooks ...bun.QueryHook) *demoEnv {
	t.Helper()
	r := require.New(t)
	ctx := context.Background()

	cfg := &config.Config{}
	cfg.Database.Type = dbTypeSQLiteMemory
	cfg.Database.QueryHooks = hooks
	cfg.Auth.AccessTokenExpiry = time.Hour
	cfg.Auth.RefreshTokenExpiry = 24 * time.Hour
	// A fully configured Discord bot, so the route table this test walks is
	// the COMPLETE one. Since spec 2026-09-19-01 the bot's routes — the
	// signature-verified interactions webhook among them — are mounted only
	// when every Discord value is present, and a demo-guard sweep over a
	// half-configured instance would silently stop covering them.
	cfg.Discord = config.DiscordOAuthConfig{
		Enabled:      true,
		ClientID:     "demo-guard-discord-id",
		ClientSecret: "demo-guard-discord-secret",
		BotToken:     "demo-guard-discord-bot-token",
		PublicKey:    "00112233445566778899aabbccddeeff",
	}

	server, err := NewServer(ctx, cfg)
	r.NoError(err)
	t.Cleanup(func() { _ = server.dbService.Close() })

	r.NoError(server.Initialize(ctx))
	r.NoError(server.InitializeSystemConfig(ctx, cfg))
	server.SetupRoutes(ctx)

	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)

	org := models.NewOrganization("demoguard", "Demo Guard")
	r.NoError(server.dbService.CreateOrganization(ctx, org))

	now := time.Now()

	demoUser := models.NewUser("demo@demoguard.example")
	demoUser.Demo = true
	r.NoError(server.dbService.CreateUser(ctx, demoUser))

	demoMember := models.NewOrganizationMember(org.UID, demoUser.UID, models.MemberRoleUser)
	demoMember.JoinedAt = &now
	r.NoError(server.dbService.CreateOrganizationMember(ctx, demoMember))

	plainUser := models.NewUser("owner@demoguard.example")
	r.NoError(server.dbService.CreateUser(ctx, plainUser))

	plainMember := models.NewOrganizationMember(org.UID, plainUser.UID, models.MemberRoleOwner)
	plainMember.JoinedAt = &now
	r.NoError(server.dbService.CreateOrganizationMember(ctx, plainMember))

	return &demoEnv{
		t:      t,
		server: server,
		ts:     ts,
		org:    org,
		demoToken: mintTestToken(t, server, demoUser.UID, org.Slug,
			string(models.MemberRoleUser), true),
		plainToken: mintTestToken(t, server, plainUser.UID, org.Slug,
			string(models.MemberRoleOwner), false),
	}
}

// mintTestToken signs an access token directly with the server's own
// session key, so the test does not depend on a login flow — and, crucially, can
// mint a token whose `demo` claim is deliberately ABSENT for a user whose row
// says otherwise (see TestDemoGuardIgnoresAStaleNonDemoClaim).
func mintTestToken(t *testing.T, server *Server, userUID, orgSlug, role string, demo bool) string {
	t.Helper()

	now := time.Now()
	claims := &auth.Claims{
		UserUID: userUID,
		OrgSlug: orgSlug,
		Role:    role,
		Demo:    demo,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    "solidping",
		},
	}

	key, err := server.config.Auth.KeySource().Active(t.Context())
	require.NoError(t, err)

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = key.KID

	signed, err := token.SignedString(key.Secret)
	require.NoError(t, err)

	return signed
}

// do issues one authenticated request and returns the status and the decoded
// error code (empty when the body is not an error document).
func (e *demoEnv) do(method, path, token string) (int, string) {
	e.t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), method, e.ts.URL+path, strings.NewReader("{}"))
	require.NoError(e.t, err)

	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := e.ts.Client().Do(req)
	require.NoError(e.t, err)

	defer func() { _ = resp.Body.Close() }()

	var body struct {
		Code string `json:"code"`
	}

	_ = json.NewDecoder(resp.Body).Decode(&body)

	return resp.StatusCode, body.Code
}

// demoRoute is one entry of the real route table.
type demoRoute struct{ method, pattern string }

func (r demoRoute) key() string { return r.method + " " + r.pattern }

// demoUnauthenticatedRoutes is the small, NAMED list of non-GET /api/v1 routes
// that are unauthenticated BY DESIGN, and therefore never reach the demo guard.
//
// It exists because the guard proof below must be exhaustive. The first version
// of that proof identified the authenticated route set empirically, by probing
// each route anonymously and keeping the ones that answered 401 NO_TOKEN.
// That fails safe but under-covers: any RequireAuth route whose anonymous probe
// happened to answer something else — a 404 or a 422 raised by a middleware
// running ahead of the auth check — was silently skipped, and a route that
// slipped the guard for that reason would have been reported as a pass.
//
// So every non-GET route now lands in exactly one of three buckets: this list,
// the write allowlist, or a 403 DEMO_READ_ONLY. Adding an entry here is a
// deliberate, reviewable act — the value is why it is safe for an anonymous
// caller, which is the same reason it is safe for a demo one.
//
// The test also asserts in both directions: an entry whose route has become
// authenticated fails (the entry is now hiding a guarded route), and an entry
// whose route no longer exists fails (the list has rotted).
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const maps.
var demoUnauthenticatedRoutes = map[string]string{
	// Credential schemes that are not the user JWT. A demo session presenting
	// its bearer here is rejected as an unknown agent key, exactly as an
	// anonymous caller is.
	"POST /api/v1/agent/enroll-device":         "device key, not a user session",
	"POST /api/v1/agent/attachments":           "deported-agent key, not a user session",
	"POST /api/v1/agent/tasks/claim":           "deported-agent key, not a user session",
	"POST /api/v1/agent/tasks/{uid}/heartbeat": "deported-agent key, not a user session",
	"POST /api/v1/agent/tasks/{uid}/step":      "deported-agent key, not a user session",
	"POST /api/v1/agent/tasks/{uid}/finish":    "deported-agent key, not a user session",
	"POST /api/v1/agent/tasks/{uid}/fail":      "deported-agent key, not a user session",

	// Called by SolidPing servers to reach a phone. The device token in the path
	// is the credential, as in a browser's push endpoint.
	"POST /api/v1/push/apns/{environment}/{token}": "iPhone push relay, unguessable device token",

	// The page of an expired status-page unsubscribe link posts here; it only
	// mails a fresh link to the subscriber's own address.
	"POST /api/v1/public/status-subscribers/unsubscribe/fresh-link": "mails the subscriber their own fresh link",

	// The login funnel. Every one of these is how a caller BECOMES
	// authenticated, so requiring authentication would be circular.
	"POST /api/v1/auth/login":                  "login itself — the demo's front door",
	"POST /api/v1/auth/register":               "self-service registration",
	"POST /api/v1/auth/resend-confirmation":    "anonymous by definition",
	"POST /api/v1/auth/confirm-registration":   "consumes an emailed registration token",
	"POST /api/v1/auth/accept-invite":          "consumes an emailed invitation token",
	"POST /api/v1/auth/refresh":                "presents a refresh token, not an access token",
	"POST /api/v1/auth/request-password-reset": "anonymous by definition",
	"POST /api/v1/auth/reset-password": "consumes an emailed reset token; refuses demo " +
		"users in the handler (TestResetPasswordRefusesTheDemoAccount)",
	"POST /api/v1/auth/handoff/exchange": "redeems a federated login's single-use handoff code",
	"POST /api/v1/auth/app-sign-in/confirm": "user consent to a mobile app sign-in, authenticated by " +
		"the cookie of the pending sign-in",
	"POST /api/v1/auth/app-sign-in/cancel": "refuses a mobile app sign-in, authenticated by " +
		"the cookie of the pending sign-in",
	// Mounted whether or not the provider is configured (spec 2026-11-25-02).
	"POST /api/v1/auth/saml/acs":              "SAML assertion post-back, signed by the IdP",
	"POST /api/v1/auth/slack/exchange":        "redeems a Slack install's single-use code",
	"POST /api/v1/auth/2fa/verify":            "completes a login with a pending-2FA token",
	"POST /api/v1/auth/2fa/recovery":          "completes a login with a recovery code",
	"POST /api/v1/auth/passkeys/login/begin":  "passkey login challenge",
	"POST /api/v1/auth/passkeys/login/finish": "passkey login assertion",
	"POST /api/v1/auth/device":                "RFC 8628 device-code request",
	"POST /api/v1/auth/device/token":          "RFC 8628 device-code polling",
	"POST /api/v1/oauth/authorize":            "OAuth authorization request",
	"POST /api/v1/oauth/token":                "OAuth token exchange",
	"POST /api/v1/oauth/register":             "RFC 7591 dynamic client registration",
	"POST /api/v1/oauth/revoke":               "RFC 7009 revocation, authenticated by the token itself",

	// Inbound webhooks. Authenticated by a provider signature or a secret in
	// the path, never by a session.
	"POST /api/v1/integrations/slack/command":        "Slack webhook (signature-verified)",
	"POST /api/v1/integrations/slack/events":         "Slack webhook (signature-verified)",
	"POST /api/v1/integrations/slack/interaction":    "Slack webhook (signature-verified)",
	"POST /api/v1/integrations/discord/interactions": "Discord webhook (signature-verified)",
	"POST /api/v1/integrations/mattermost/actions":   "Mattermost Blocks action (signed token)",
	"POST /api/v1/integrations/msteams/messages":     "MS Teams webhook",
	"POST /api/v1/integrations/twilio/message":       "Twilio webhook (signature-verified)",
	"POST /api/v1/integrations/twilio/status":        "Twilio webhook (signature-verified)",
	"POST /api/v1/integrations/twilio/voice":         "Twilio webhook (signature-verified)",
	"POST /api/v1/integrations/twilio/voice/gather":  "Twilio webhook (signature-verified)",
	"POST /api/v1/integrations/ovhsms/dlr/{token}":   "OVH delivery receipt, secret in the path",

	// Public product surfaces. Anyone on the internet may already call these,
	// so a demo session gains nothing by being able to.
	"POST /api/v1/heartbeat/{org}/{identifier}":                        "heartbeat ping ingestion, token in the body",
	"POST /api/v1/orgs/{org}/status-pages/{statusPageUid}/subscribers": "public status-page subscribe",
	"POST /api/v1/status-pages/{org}/unlock":                           "public status-page password unlock",
	"POST /api/v1/status-pages/{org}/{slug}/unlock":                    "public status-page password unlock",
	"POST /api/v1/tools/run":                                           "public check tools, writes nothing",
}

// demoHandlerGuardedRoutes is the NAMED list of non-GET routes that are
// authenticated but deliberately skip the ROUTE guard, because the demo
// decision for them is taken inside the handler.
//
// MCP is JSON-RPC over one POST route: the HTTP method and route pattern
// cannot tell a read from a write, so RequireMCPAuth leaves the decision to
// mcp.Handler.handleToolsCall (internal/mcp/demo.go), which refuses every
// mutation tool but the three check tools, and to checks.Service for check
// ownership. TestMCPDemoSessionThroughTheRealRouteTable proves the in-handler
// refusal on this real route table.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const maps.
var demoHandlerGuardedRoutes = map[string]string{
	"POST /api/v1/mcp":   "JSON-RPC; demo decision per tool call in mcp.handleToolsCall",
	"DELETE /api/v1/mcp": "MCP session close, grants nothing (like POST /auth/logout)",
}

// nonGETAPIRoutes walks the REAL route table and returns every registered
// non-GET route under /api/v1. The rest of the tree (static assets, /pub, the
// SPA fallbacks) has its own, unauthenticated story.
func nonGETAPIRoutes(t *testing.T, env *demoEnv) []demoRoute {
	t.Helper()

	var routes []demoRoute

	require.NoError(t, env.server.router.Walk(func(method, pattern string) error {
		switch method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return nil
		}

		if !strings.HasPrefix(pattern, "/api/v1/") {
			return nil
		}

		routes = append(routes, demoRoute{method, pattern})

		return nil
	}))

	return routes
}

// TestEveryNonGETRouteIsClosedToADemoSession is THE structural proof behind the
// spec's "allowlist, never denylist" decision.
//
// It walks the REAL route table — not a hand-maintained list — and sorts every
// registered non-GET API route into exactly one of three buckets:
//
//	(a) demoUnauthenticatedRoutes — public by design, never reaches the guard;
//	(b) the write allowlist — the handful of things a demo session may do;
//	(c) refused with 403 DEMO_READ_ONLY.
//
// Nothing is skipped. That is what turns "we listed four things" into a
// property: a mutating endpoint added next year is covered on the day it is
// registered, with no reviewer having to remember this feature exists, and a
// route that slips the guard FAILS this test instead of being passed over.
func TestEveryNonGETRouteIsClosedToADemoSession(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newDemoEnv(t)

	allowed := map[string]struct{}{}
	for _, entry := range auth.DemoAllowedRoutes() {
		allowed[entry[0]+" "+entry[1]] = struct{}{}
	}

	routes := nonGETAPIRoutes(t, env)

	// The walk must actually find the route table — an empty list would make
	// every assertion below vacuously true.
	r.Greater(len(routes), 50, "the non-GET API route table looks implausibly small")

	guarded, publicSeen, allowedSeen, handlerSeen := 0, 0, 0, 0

	for _, rt := range routes {
		path, ok := concreteURLForPattern(rt.pattern, env.org.Slug)
		r.True(ok, rt.pattern)

		switch {
		case isAllowedDemoRoute(allowed, rt):
			allowedSeen++
		case isPublicDemoRoute(t, env, rt, path):
			publicSeen++
		case isHandlerGuardedDemoRoute(r, env, rt, path):
			handlerSeen++
		default:
			assertRefusedForDemo(r, env, rt, path)

			guarded++
		}
	}

	// Anti-vacuity floors: a server where nothing is authenticated at all, or
	// where the allowlist swallowed the table, would make the loop above
	// meaningless.
	r.Greaterf(guarded, 40,
		"only %d authenticated non-GET routes were refused; is the route table wired?", guarded)
	r.Equal(len(auth.DemoAllowedRoutes()), allowedSeen, "an allowlisted route is not registered any more")
	r.Equalf(len(demoUnauthenticatedRoutes), publicSeen,
		"demoUnauthenticatedRoutes has %d entries but only %d matched a registered route — the list has rotted",
		len(demoUnauthenticatedRoutes), publicSeen)
	r.Equalf(len(demoHandlerGuardedRoutes), handlerSeen,
		"demoHandlerGuardedRoutes has %d entries but only %d matched a registered route — the list has rotted",
		len(demoHandlerGuardedRoutes), handlerSeen)
}

// isHandlerGuardedDemoRoute reports whether the route is on the named
// handler-guarded list, and proves the entry is still accurate: the route is
// authenticated (an anonymous caller is refused) and the route guard does not
// refuse a demo session (the handler decides).
func isHandlerGuardedDemoRoute(r *require.Assertions, env *demoEnv, rt demoRoute, path string) bool {
	reason, listed := demoHandlerGuardedRoutes[rt.key()]
	if !listed {
		return false
	}

	anonStatus, _ := env.do(rt.method, path, "")
	r.Equalf(http.StatusUnauthorized, anonStatus,
		"%s is listed as handler-guarded (%s) but no longer requires authentication", rt.key(), reason)

	status, code := env.do(rt.method, path, env.demoToken)
	r.Falsef(status == http.StatusForbidden && code == string(base.ErrorCodeDemoReadOnly),
		"%s is listed as handler-guarded (%s) but the route guard refused a demo session", rt.key(), reason)

	return true
}

func isAllowedDemoRoute(allowed map[string]struct{}, rt demoRoute) bool {
	_, ok := allowed[rt.key()]

	return ok
}

// isPublicDemoRoute reports whether the route is on the named by-design-public
// list, and proves the entry is still earned: a listed route that has since
// been put behind RequireAuth would be hiding a guarded route, so it fails.
func isPublicDemoRoute(t *testing.T, env *demoEnv, rt demoRoute, path string) bool {
	t.Helper()

	reason, listed := demoUnauthenticatedRoutes[rt.key()]
	if !listed {
		return false
	}

	anonStatus, anonCode := env.do(rt.method, path, "")
	require.Falsef(t, anonStatus == http.StatusUnauthorized && anonCode == string(base.ErrorCodeNoToken),
		"%s is listed as unauthenticated (%s) but now sits behind RequireAuth — drop the entry so the guard covers it",
		rt.key(), reason)

	return true
}

// assertRefusedForDemo is bucket (c): everything not named above must answer
// 403 DEMO_READ_ONLY to a demo session.
func assertRefusedForDemo(r *require.Assertions, env *demoEnv, rt demoRoute, path string) {
	status, code := env.do(rt.method, path, env.demoToken)

	r.Equalf(http.StatusForbidden, status,
		"%s must refuse a demo session (got %d/%s); if it is public by design, name it in demoUnauthenticatedRoutes",
		rt.key(), status, code)
	r.Equalf(string(base.ErrorCodeDemoReadOnly), code,
		"%s must refuse a demo session with DEMO_READ_ONLY (got %s)", rt.key(), code)
}

// TestDemoAllowlistedRoutesAreNotRefusedByTheGuard is the other half: the six
// allowlisted routes must get PAST the guard. They may still fail for their own
// reasons (a missing body, a check that does not exist) — what they must never
// answer is DEMO_READ_ONLY, which would mean the demo cannot do the one thing it
// exists to do.
func TestDemoAllowlistedRoutesAreNotRefusedByTheGuard(t *testing.T) {
	t.Parallel()

	env := newDemoEnv(t)

	for _, entry := range auth.DemoAllowedRoutes() {
		method, pattern := entry[0], entry[1]

		path, ok := concreteURLForPattern(pattern, env.org.Slug)
		require.True(t, ok, pattern)

		_, code := env.do(method, path, env.demoToken)
		require.NotEqualf(t, string(base.ErrorCodeDemoReadOnly), code,
			"%s %s is allowlisted but the guard refused it", method, pattern)
	}
}

// TestDemoSessionCannotBulkAddStatusPageResources pins that the bulk add is a
// write a demo session is refused, and that it is not in the write allowlist.
func TestDemoSessionCannotBulkAddStatusPageResources(t *testing.T) {
	t.Parallel()

	env := newDemoEnv(t)

	const pattern = "/api/v1/orgs/{org}/status-pages/{statusPageUid}/sections/{sectionUid}/resources/bulk"

	for _, entry := range auth.DemoAllowedRoutes() {
		require.NotContains(t, entry[1], "/resources/bulk")
	}

	path := "/api/v1/orgs/" + env.org.Slug + "/status-pages/page/sections/section/resources/bulk"
	status, code := env.do(http.MethodPost, path, env.demoToken)
	require.Equal(t, http.StatusForbidden, status, pattern)
	require.Equal(t, string(base.ErrorCodeDemoReadOnly), code)
}

// TestNonDemoSessionsAreUntouchedByTheGuard pins the first rule: a session that
// is not a demo session never sees DEMO_READ_ONLY, whatever it calls.
func TestNonDemoSessionsAreUntouchedByTheGuard(t *testing.T) {
	t.Parallel()

	env := newDemoEnv(t)

	for _, path := range []string{
		"/api/v1/orgs/" + env.org.Slug + "/tokens",
		"/api/v1/orgs/" + env.org.Slug + "/integrations",
		"/api/v1/orgs/" + env.org.Slug + "/status-pages",
	} {
		_, code := env.do(http.MethodPost, path, env.plainToken)
		require.NotEqualf(t, string(base.ErrorCodeDemoReadOnly), code,
			"%s refused an ordinary session as if it were a demo", path)
	}
}

// TestDemoGuardIgnoresAStaleNonDemoClaim is the belt-and-braces rule: a token
// minted WITHOUT the demo claim for a user whose row says users.demo is still
// guarded, because RequireAuth re-derives the flag from the user row it loads
// on every request.
//
// This is what makes the guard independent of the mint sites being exhaustive —
// a claims site added later and forgotten cannot produce an unguarded demo
// session.
func TestDemoGuardIgnoresAStaleNonDemoClaim(t *testing.T) {
	t.Parallel()

	env := newDemoEnv(t)
	ctx := context.Background()

	user, err := env.server.dbService.GetUserByEmail(ctx, "demo@demoguard.example")
	require.NoError(t, err)

	stale := mintTestToken(t, env.server, user.UID, env.org.Slug, string(models.MemberRoleUser), false)

	status, code := env.do(http.MethodPost, "/api/v1/orgs/"+env.org.Slug+"/status-pages", stale)
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, string(base.ErrorCodeDemoReadOnly), code)
}

// TestDemoSessionCannotDeleteASeededCheckOverHTTP pins the wire shape of the
// ownership refusal. DELETE /checks/:uid is allowlisted (a visitor deletes the
// checks it created), so the route guard lets it through and the refusal comes
// from the checks service (TestDemoSessionOwnsOnlyWhatItCreated). This proves
// the handler maps that refusal to 403 DEMO_READ_ONLY — the code the dashboard
// keys its read-only message on — and that the check survives.
func TestDemoSessionCannotDeleteASeededCheckOverHTTP(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newDemoEnv(t)
	ctx := context.Background()

	// A seeded catalog check: created with no creator, so owned by nobody.
	seeded := models.NewCheck(env.org.UID, "seeded-catalog-check", "http")
	r.NoError(env.server.dbService.CreateCheck(ctx, seeded))
	r.Nil(seeded.CreatedBy)

	path := "/api/v1/orgs/" + env.org.Slug + "/checks/" + seeded.UID

	status, code := env.do(http.MethodDelete, path, env.demoToken)
	r.Equal(http.StatusForbidden, status)
	r.Equal(string(base.ErrorCodeDemoReadOnly), code)

	// Positive control: the check is still there, and an ordinary session
	// reaches the same route and deletes it.
	status, _ = env.do(http.MethodGet, path, env.demoToken)
	r.Equal(http.StatusOK, status, "the refused delete must not have removed the check")

	status, code = env.do(http.MethodDelete, path, env.plainToken)
	r.NotEqual(string(base.ErrorCodeDemoReadOnly), code)
	r.Less(status, http.StatusMultipleChoices, "an ordinary session must be able to delete it")
}

// TestPATDerivedDemoClaimsAreGuardedToo is the test §9 names by that phrase.
//
// A personal access token belonging to the demo user IS a demo session: the
// claims ValidatePATToken mints carry Demo from the user row, so the same
// allowlist applies. That is what would make a PUBLISHED demo API key safe —
// the design allows one, and this is the assertion the design rests on.
//
// The GET half is a positive control, not decoration: without it, a PAT that
// was simply broken (revoked, mistyped, rejected by the credential parser)
// would produce a refusal on the POST and pass a test that asserted only the
// refusal, proving nothing about the guard.
func TestPATDerivedDemoClaimsAreGuardedToo(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newDemoEnv(t)
	ctx := context.Background()

	demoUser, err := env.server.dbService.GetUserByEmail(ctx, "demo@demoguard.example")
	r.NoError(err)
	r.True(demoUser.Demo, "fixture user must carry users.demo")

	pat := auth.PATTokenPrefix + "demoguardpatfixturevalue00000001"
	token := models.NewUserToken(demoUser.UID, &env.org.UID, pat, models.TokenTypePAT)
	token.Properties = models.JSONMap{"name": "demo guard fixture"}
	r.NoError(env.server.dbService.CreateUserToken(ctx, token))

	// Positive control: the PAT is a working credential on a read.
	status, code := env.do(http.MethodGet, "/api/v1/orgs/"+env.org.Slug+"/checks", pat)
	r.Equalf(http.StatusOK, status, "the demo PAT must authenticate a GET (got %d/%s)", status, code)

	// The guard: a write off the same PAT is refused, exactly as it is off a
	// session JWT.
	status, code = env.do(http.MethodPost, "/api/v1/orgs/"+env.org.Slug+"/status-pages", pat)
	r.Equal(http.StatusForbidden, status)
	r.Equal(string(base.ErrorCodeDemoReadOnly), code)

	// And the allowlist still applies to it: a PAT-driven demo session may
	// create a check, which is the whole point of publishing one.
	_, code = env.do(http.MethodPost, "/api/v1/orgs/"+env.org.Slug+"/checks/validate", pat)
	r.NotEqual(string(base.ErrorCodeDemoReadOnly), code)
}

// mcpCall posts one JSON-RPC request to the real /api/v1/mcp route.
func (e *demoEnv) mcpCall(token, method string, params any) (int, map[string]any) {
	e.t.Helper()

	payload := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		payload["params"] = params
	}

	body, err := json.Marshal(payload)
	require.NoError(e.t, err)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost,
		e.ts.URL+"/api/v1/mcp", strings.NewReader(string(body)))
	require.NoError(e.t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := e.ts.Client().Do(req)
	require.NoError(e.t, err)

	defer func() { _ = resp.Body.Close() }()

	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)

	return resp.StatusCode, out
}

// TestMCPDemoSessionThroughTheRealRouteTable drives the whole chain —
// RequireMCPAuth, the MCP handler, the demo gate — on the real route table: a
// demo session completes the handshake and reads, and is refused a non-check
// mutation tool with the REST wording.
func TestMCPDemoSessionThroughTheRealRouteTable(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newDemoEnv(t)

	status, body := env.mcpCall(env.demoToken, "initialize", map[string]any{"protocolVersion": "2025-03-26"})
	r.Equalf(http.StatusOK, status, "a demo session must complete the MCP handshake (got %v)", body)
	r.Nil(body["error"])

	status, body = env.mcpCall(env.demoToken, "tools/list", nil)
	r.Equal(http.StatusOK, status)
	r.Nil(body["error"])

	status, body = env.mcpCall(env.demoToken, "tools/call",
		map[string]any{"name": "list_checks", "arguments": map[string]any{}})
	r.Equal(http.StatusOK, status)
	r.Nil(body["error"], "list_checks must work for a demo session")

	status, body = env.mcpCall(env.demoToken, "tools/call",
		map[string]any{"name": "create_status_page", "arguments": map[string]any{"name": "x", "slug": "x"}})
	r.Equal(http.StatusOK, status)

	rpcErr, ok := body["error"].(map[string]any)
	r.Truef(ok, "create_status_page must be refused for a demo session (got %v)", body)
	r.Equal(auth.DemoWriteMessage, rpcErr["message"])
	r.Equal(map[string]any{"code": string(base.ErrorCodeDemoReadOnly)}, rpcErr["data"])

	// Positive control: the owner's session is not refused by the demo gate.
	_, body = env.mcpCall(env.plainToken, "tools/call",
		map[string]any{"name": "create_status_page", "arguments": map[string]any{"name": "x", "slug": "x"}})
	if rpcErr, isErr := body["error"].(map[string]any); isErr {
		r.NotEqual(auth.DemoWriteMessage, rpcErr["message"])
	}
}
