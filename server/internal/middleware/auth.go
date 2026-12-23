// Package middleware provides HTTP middleware for authentication and authorization.
package middleware

import (
	"bytes"
	"context"
	"crypto/subtle"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/errorreport"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/oauth"
	"github.com/fclairamb/solidping/server/internal/servicesig"
)

// Use context keys from base package to avoid import cycles.

// CookieAuthToken is the name of the cookie used for storing the access token.
const CookieAuthToken = "access_token"

// Number of parts expected in "Bearer token" header.
const bearerTokenParts = 2

// AuthMiddleware provides authentication middleware functions.
type AuthMiddleware struct {
	base.HandlerBase
	authService *auth.Service
	dbService   db.Service
	cfg         *config.Config
}

// NewAuthMiddleware creates a new authentication middleware.
func NewAuthMiddleware(authService *auth.Service, dbService db.Service, cfg *config.Config) *AuthMiddleware {
	return &AuthMiddleware{
		HandlerBase: base.NewHandlerBase(cfg),
		authService: authService,
		dbService:   dbService,
		cfg:         cfg,
	}
}

// RequireAuth is a middleware that requires a valid authentication token.
func (m *AuthMiddleware) RequireAuth(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		slog.DebugContext(req.Context(), "RequireAuth middleware called", "path", req.URL.Path)

		// A request already authorized by ServiceTokenBypass carries no user
		// JWT — let it through for the handler to attribute.
		if isServiceAuthorized(req.Context()) {
			return next(writer, req)
		}

		authed, failure := m.authenticate(req)
		if failure != nil {
			if failure.err != nil {
				return m.WriteErrorErr(writer, req, failure.status, failure.code, failure.message, failure.err)
			}

			return m.WriteError(writer, failure.status, failure.code, failure.message)
		}

		return next(writer, authed)
	}
}

// SoftAuth authenticates a request when it can and NEVER refuses it.
//
// It serves the public status-page reads (spec 2026-11-27-01), which an
// anonymous visitor must keep reaching whatever cookie their browser holds:
// a request with no credential, or with one RequireAuth would refuse (stale or
// garbage cookie, expired bearer, forced rotation, an MCP-only credential,
// ...), goes to the handler unchanged, as anonymous. Only a credential that
// passes every RequireAuth gate puts the user and claims on the context.
//
// This is deliberately NOT AuthIfPresented: its 401 on a stale cookie would
// lock anonymous visitors of a public page out because they once signed in on
// the same host. Only the access_token cookie and the Authorization header
// count, exactly as for RequireAuth.
func (m *AuthMiddleware) SoftAuth(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		if !PresentsCredentials(req) {
			return next(writer, req)
		}

		authed, failure := m.authenticate(req)
		if failure != nil {
			return next(writer, req)
		}

		return next(writer, authed)
	}
}

// authFailure is why authenticate refused a request: the status, code and
// message RequireAuth answers with, plus the underlying error when there is one.
type authFailure struct {
	status  int
	code    base.ErrorCode
	message string
	err     error
}

// authenticate validates the request's credential and runs every gate
// RequireAuth enforces. On success it returns the request whose context carries
// the claims, the user and the audit actor; on failure, what to answer.
func (m *AuthMiddleware) authenticate(req *http.Request) (*http.Request, *authFailure) {
	token := extractToken(req)
	if token == "" {
		return nil, &authFailure{
			status: http.StatusUnauthorized, code: base.ErrorCodeNoToken,
			message: "Authorization token is required",
		}
	}

	claims, err := m.authService.ValidateToken(req.Context(), token)
	if err != nil {
		return nil, &authFailure{
			status: http.StatusUnauthorized, code: base.ErrorCodeInvalidToken,
			message: "Invalid or expired token", err: err,
		}
	}

	// An MCP credential (OAuth access token, scoped PAT) only works on
	// the MCP resource server (spec 2026-10-16-12): its consent is
	// narrower than the user's REST role, and it must not mint a PAT or
	// a session. 401 like RequireMCPAuth's wrong-audience answer: the
	// credential is not valid here, whoever holds it.
	if claims.IsMCPCredential() &&
		!auth.IsMCPCredentialRouteAllowed(claims, req.Method, httpx.RoutePattern(req)) {
		return nil, &authFailure{
			status: http.StatusUnauthorized, code: base.ErrorCodeInvalidToken,
			message: auth.MCPCredentialRESTMessage,
		}
	}

	// Load user
	user, err := m.dbService.GetUser(req.Context(), claims.UserUID)
	if err != nil {
		return nil, &authFailure{
			status: http.StatusUnauthorized, code: base.ErrorCodeUserNotFound,
			message: "User not found", err: err,
		}
	}

	// The user of an AI agent holds scoped tokens only (spec 2026-12-11-12),
	// and those never reach REST: any other credential naming it is refused.
	if user.IsAgent() {
		return nil, &authFailure{
			status: http.StatusUnauthorized, code: base.ErrorCodeInvalidToken,
			message: auth.MCPCredentialRESTMessage,
		}
	}

	// An evidence token reads the evidence API and nothing else, while its
	// creator is an admin of its organization (spec 2026-12-16-33).
	if failure := m.evidenceGate(req, claims, user); failure != nil {
		return nil, failure
	}

	// Forced password rotation (spec 2026-08-23-04). This is THE choke
	// point: every authenticated REST surface — the dashboard, the CLI,
	// PAT creation, every org route — runs through RequireAuth, so one
	// check here covers them all rather than each login form growing its
	// own. The credential is valid; what is denied is using it for
	// anything but the rotation.
	if auth.PasswordRotationRequired(user) &&
		!auth.IsPasswordRotationExempt(req.Method, req.URL.Path) {
		return nil, &authFailure{
			status: http.StatusForbidden, code: base.ErrorCodePasswordChangeRequired,
			message: auth.PasswordRotationMessage,
		}
	}

	// Org-wide two-factor requirement (spec 2026-12-13-10). Same choke point
	// as the rotation gate, but org-scoped: a member without a second factor
	// keeps full access to the orgs that do not require one. The org is the
	// :org path param, else the one the credential is bound to. A session
	// opened without the member's passkey (their only factor) is asked for it
	// (spec 2026-12-20-02).
	ctx := auth.WithTwoFactorMemo(req.Context())
	if !auth.IsTwoFactorEnrollmentExempt(req.Method, req.URL.Path) {
		if refusal := m.authService.TwoFactorGateForSlug(ctx, user, claims, requestOrgSlug(req, claims)); refusal != nil {
			return nil, &authFailure{
				status: http.StatusForbidden, code: refusal.Code, message: refusal.Message,
			}
		}
	}

	// The shared public demo (spec 2026-09-06-02). Same reasoning as the
	// rotation gate above: RequireAuth is THE choke point every
	// authenticated route passes through — the orgGroup helper, the
	// admin/owner groups that spell their chain out by hand, and the
	// user-level rootAuthProtected routes — so one rule here covers a
	// route table nobody could enumerate reliably. Putting it anywhere
	// narrower reintroduces the "forgot one group" failure the orgGroup
	// comment describes.
	if applyDemoClaim(claims, user) &&
		!auth.IsDemoWriteAllowed(req.Method, httpx.RoutePattern(req)) {
		return nil, &authFailure{
			status: http.StatusForbidden, code: base.ErrorCodeDemoReadOnly,
			message: auth.DemoWriteMessage,
		}
	}

	// Super-admin impersonation (spec 2026-09-29-03). Same choke-point
	// reasoning as the demo guard, reusing its route-pattern mechanism:
	// the token acts as the target everywhere except the
	// credential-changing surface.
	//
	// A personal access token is bound to the org it was created in
	// (spec 2026-10-28-01). Same choke point and same route-pattern
	// mechanism: it may do anything in its org but open a session,
	// approve a device grant or change how the account signs in.
	if code, denied := credentialDenial(claims, user, httpx.RoutePattern(req), req.Method); denied != "" {
		return nil, &authFailure{status: http.StatusForbidden, code: code, message: denied}
	}

	// Add claims and user to context (ctx already carries the two-factor memo)
	ctx = context.WithValue(ctx, base.ContextKeyClaims, claims)
	ctx = context.WithValue(ctx, base.ContextKeyUser, user)
	// Name the audit actor now that the credential is known. A personal
	// access token is a materially different principal from an interactive
	// session — "a token acting as alice" and "alice at a keyboard" must
	// not read the same in a security trail — so the token form is
	// recorded as such while ActorUID still names the owning user.
	ctx = audit.WithUser(ctx, user.UID, actorTypeForToken(token))
	ctx = withCredentialMarkers(ctx, claims)

	setSentryIdentity(ctx, claims)

	return req.WithContext(ctx), nil
}

// requestOrgSlug names the org a request targets: the :org path param when
// the route has one, else the org the credential is bound to (empty for an
// org-less session).
func requestOrgSlug(req *http.Request, claims *auth.Claims) string {
	if slug := httpx.Param(req, "org"); slug != "" {
		return slug
	}

	return claims.OrgSlug
}

// credentialDenial returns the error code and refusal message for a request the
// credential's kind forbids (an impersonation token, a personal access token),
// or an empty message when it may proceed.
func credentialDenial(claims *auth.Claims, user *models.User, routePattern, method string) (base.ErrorCode, string) {
	if denied := impersonationDenial(claims, user, routePattern, method); denied != "" {
		return base.ErrorCodeImpersonationForbidden, denied
	}

	if claims.IsPAT() && !auth.IsPATAllowed(method, routePattern) {
		return base.ErrorCodePATForbidden, auth.PATForbiddenMessage
	}

	return "", ""
}

// withCredentialMarkers records on the context what the services must know
// about the credential beyond the user.
func withCredentialMarkers(ctx context.Context, claims *auth.Claims) context.Context {
	// Under an impersonation token the audit actor is the TARGET (every
	// permission check runs as them), and every row written must still
	// name the admin behind it.
	if claims.IsImpersonation() {
		ctx = audit.WithImpersonator(ctx, claims.ImpersonatedBy)
	}

	// Lets Service.startSession refuse to mint a session from a PAT request,
	// whatever the route (spec 2026-10-28-01).
	if claims.IsPAT() {
		ctx = auth.WithPATCredential(ctx)
	}

	return ctx
}

// impersonationDenial returns the refusal message for a request an
// impersonation token may not make, or "" when it may proceed (including every
// request that is not an impersonation at all).
func impersonationDenial(claims *auth.Claims, user *models.User, routePattern, method string) string {
	if !claims.IsImpersonation() {
		return ""
	}

	// The target was promoted to super admin after the token was minted:
	// Service.Impersonate would refuse them today, so the token must not
	// become a way to borrow those rights either.
	if user != nil && user.SuperAdmin {
		return "This impersonation token targets a super admin and can no longer be used."
	}

	if !auth.IsImpersonationAllowed(method, routePattern) {
		return auth.ImpersonationForbiddenMessage
	}

	return ""
}

// GetImpersonatorFromContext returns the UID of the super admin behind the
// request's impersonation token, and whether the request is an impersonation
// at all (spec 2026-09-29-03). The authenticated user on the context is the
// TARGET in that case.
func GetImpersonatorFromContext(ctx context.Context) (string, bool) {
	claims, ok := GetClaimsFromContext(ctx)
	if !ok || !claims.IsImpersonation() {
		return "", false
	}

	return claims.ImpersonatedBy, true
}

// applyDemoClaim reconciles the demo flag on a set of claims with the user row
// the request just loaded, and reports the result.
//
// The flag is minted into the token at every claims site, so this is normally a
// no-op. It exists because the guard must not depend on that being exhaustive:
// a mint site added later and forgotten, a token issued before the field
// existed, or a user promoted to the demo principal after their token was
// signed would all otherwise produce an UNGUARDED demo session. The user row is
// the authority and is read on every authenticated request anyway.
//
// It only ever turns the flag ON. A token that claims demo for a user whose row
// says otherwise stays guarded — a stale claim should not be a way to widen
// access, and it costs a demo user nothing.
func applyDemoClaim(claims *auth.Claims, user *models.User) bool {
	if claims == nil {
		return user != nil && user.Demo
	}

	if user != nil && user.Demo {
		claims.Demo = true
	}

	return claims.Demo
}

// actorTypeForToken classifies the credential a request authenticated with, for
// the audit trail's actor_type column. PATs are recognized by their `pat_`
// prefix — the same test auth.Service.ValidateToken uses to route validation.
func actorTypeForToken(token string) models.ActorType {
	if strings.HasPrefix(token, auth.PATTokenPrefix) {
		return models.ActorTypeAPIToken
	}

	return models.ActorTypeUser
}

// setSentryIdentity attaches the authenticated principal to the request-scoped
// Sentry hub. It lives here, not in SentryMiddleware, because SentryMiddleware
// runs before any authentication: the claims only exist from this point on.
//
// The hub was installed by SentryMiddleware and is the same object the whole
// request reports on, so mutating its scope here is what makes every later
// event — a 500 from a handler, a panic caught by Recoverer — carry the user
// and organization.
func setSentryIdentity(ctx context.Context, claims *auth.Claims) {
	if claims == nil {
		return
	}

	orgUID := ""
	if org, ok := GetOrganizationFromContext(ctx); ok && org != nil {
		orgUID = org.UID
	}

	errorreport.SetIdentity(ctx, orgUID, claims.UserUID)

	hub := sentry.GetHubFromContext(ctx)
	if hub == nil {
		return
	}

	hub.Scope().SetUser(sentry.User{ID: claims.UserUID})

	if claims.OrgSlug != "" {
		hub.Scope().SetTag("organization", claims.OrgSlug)
	}
}

// RequireMCPAuth is RequireAuth specialized for the MCP resource server. It
// behaves like RequireAuth for valid credentials but, on any authentication
// failure, emits the OAuth 2.1 discovery hook required by the MCP authorization
// spec: HTTP 401 with a `WWW-Authenticate: Bearer resource_metadata="…"` header
// pointing at the protected-resource metadata, so a standard MCP client can
// discover the authorization server and start the OAuth flow.
//
// It also enforces RFC 8707 audience binding: an access token carrying an `aud`
// claim is accepted only if that audience includes the MCP resource. Tokens with
// no audience (PATs, legacy session JWTs) pass the audience gate for
// back-compat — the MCP handler's scope check still governs them.
func (m *AuthMiddleware) RequireMCPAuth(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		meta := oauth.NewMetadata(m.cfg.Server.BaseURL)

		token := extractToken(req)
		if token == "" {
			return m.writeMCPChallenge(writer, meta, base.ErrorCodeNoToken, "Authorization token is required")
		}

		claims, err := m.authService.ValidateToken(req.Context(), token)
		if err != nil {
			return m.writeMCPChallenge(writer, meta, base.ErrorCodeInvalidToken, "Invalid or expired token")
		}

		// Audience binding (RFC 8707): reject a token minted for another resource.
		if !oauth.TokenHasResourceAudience(claims, meta.ResourceURL()) {
			return m.writeMCPChallenge(writer, meta, base.ErrorCodeInvalidToken,
				"Token audience does not include the MCP resource")
		}

		user, err := m.dbService.GetUser(req.Context(), claims.UserUID)
		if err != nil {
			return m.writeMCPChallenge(writer, meta, base.ErrorCodeUserNotFound, "User not found")
		}

		// The user of an AI agent works with the scoped PATs minted from its
		// integration only (spec 2026-12-11-12), never a session.
		if user.IsAgent() && !claims.IsPAT() {
			return m.writeMCPChallenge(writer, meta, base.ErrorCodeInvalidToken, "Invalid or expired token")
		}

		// A pending rotation blocks the MCP resource server too. No route
		// under /mcp is on the allowlist, so this is an unconditional deny —
		// but it is written through the same predicate as RequireAuth so the
		// two can never disagree about what "flagged" means. 403, not the 401
		// challenge: re-authenticating changes nothing, only rotating does.
		if auth.PasswordRotationRequired(user) &&
			!auth.IsPasswordRotationExempt(req.Method, req.URL.Path) {
			return m.WriteError(writer, http.StatusForbidden,
				base.ErrorCodePasswordChangeRequired, auth.PasswordRotationMessage)
		}

		// The org-wide two-factor requirement (spec 2026-12-13-10), through
		// the same predicates as RequireAuth. MCP has no :org in its path: the
		// org is the one the credential is bound to. An MCP credential is not an
		// interactive sign-in, so only the enrollment half applies to it.
		if refusal := m.authService.TwoFactorGateForSlug(req.Context(), user, claims, claims.OrgSlug); refusal != nil {
			return m.WriteError(writer, http.StatusForbidden, refusal.Code, refusal.Message)
		}

		// Impersonation is a dashboard feature (spec 2026-09-29-03). MCP is a
		// programmatic client surface whose writes the route denylist cannot
		// see (one POST route), so an impersonation token never reaches it.
		if claims.IsImpersonation() {
			return m.WriteError(writer, http.StatusForbidden,
				base.ErrorCodeImpersonationForbidden, auth.ImpersonationForbiddenMessage)
		}

		// The demo flag is re-derived from the user row exactly as in
		// RequireAuth, but the ROUTE guard is deliberately not applied here.
		// MCP is JSON-RPC over one POST route, so the HTTP method and route
		// pattern cannot tell a read from a write — that lives in the
		// JSON-RPC method and tool name. The demo decision is therefore taken
		// per tool call in mcp.Handler.handleToolsCall (demoToolRefused), with
		// check ownership enforced by checks.Service off these same claims.
		// DELETE /mcp (session close) passes for the reason POST /auth/logout
		// is on the REST allowlist.
		return next(writer, req.WithContext(WithMCPPrincipal(req.Context(), claims, user)))
	}
}

// WithMCPPrincipal puts an authenticated MCP principal on ctx: the demo flag
// re-derived from the user row, then the claims and the user under the keys
// every service reads (checks.Service stamps created_by and enforces demo
// ownership off them), then the Sentry identity.
//
// RequireMCPAuth ends with it, and `solidping mcp --stdio` (spec 2026-09-26-05)
// calls it for the principal it resolved from the local database, so the two
// transports cannot drift apart on what "authenticated" puts on a context.
// It mutates claims (the demo flag) and returns the derived context.
func WithMCPPrincipal(ctx context.Context, claims *auth.Claims, user *models.User) context.Context {
	applyDemoClaim(claims, user)

	ctx = context.WithValue(ctx, base.ContextKeyClaims, claims)
	ctx = context.WithValue(ctx, base.ContextKeyUser, user)
	setSentryIdentity(ctx, claims)

	return ctx
}

// writeMCPChallenge writes a 401 carrying the RFC 9728 resource_metadata pointer
// so MCP clients can discover the authorization server.
func (m *AuthMiddleware) writeMCPChallenge(
	writer http.ResponseWriter, meta oauth.Metadata, code base.ErrorCode, message string,
) error {
	writer.Header().Set("WWW-Authenticate",
		`Bearer resource_metadata="`+meta.ProtectedResourceMetadataURL()+`"`)

	return m.WriteError(writer, http.StatusUnauthorized, code, message)
}

// RequireOrgAccess is a middleware that verifies the user has access to the organization.
// It also refreshes the role on the claims of the context from the membership
// row, so the handlers behind it never see the role of a stale token.
// Must be used after RequireAuth.
func (m *AuthMiddleware) RequireOrgAccess(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		slog.DebugContext(req.Context(), "RequireOrgAccess middleware called", "path", req.URL.Path)

		// Trusted service requests are cross-org by design; skip membership.
		if isServiceAuthorized(req.Context()) {
			return next(writer, req)
		}

		orgSlug := httpx.Param(req, "org")
		if orgSlug == "" {
			return m.WriteError(
				writer, http.StatusBadRequest, base.ErrorCodeValidationError, "Organization is required")
		}

		// Get authenticated user and claims from context
		user, userOK := GetUserFromContext(req.Context())
		if !userOK {
			return m.WriteError(
				writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
		}

		claims, claimsOK := GetClaimsFromContext(req.Context())
		if !claimsOK {
			return m.WriteError(
				writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
		}

		// Delegate the actual rule to the shared authorizer so REST and the
		// realtime WS handshake can never diverge (spec 2026-07-15-01).
		org, member, denial := auth.AuthorizeOrgMember(req.Context(), m.dbService, claims, user, orgSlug)
		switch denial {
		case auth.OrgAccessGranted:
			// fall through
		case auth.OrgAccessOrgNotFound:
			return m.WriteError(
				writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
		case auth.OrgAccessDenied:
			return m.WriteError(
				writer, http.StatusForbidden, base.ErrorCodeForbidden, "Access to this organization is denied")
		default:
			return m.WriteError(
				writer, http.StatusForbidden, base.ErrorCodeForbidden, "Access to this organization is denied")
		}

		// Add organization to context
		ctx := context.WithValue(req.Context(), base.ContextKeyOrganization, org)

		// The role in the token is the one it was minted with. Handlers gate on
		// it (Claims.HasOrgRole), so give them the live one: a demotion or a
		// promotion applies on the next request. On a copy, never in place. A
		// super admin has no membership here and keeps their claims.
		if member != nil {
			live := *claims
			live.Role = string(member.Role)
			ctx = context.WithValue(ctx, base.ContextKeyClaims, &live)
		}

		slog.DebugContext(req.Context(), "RequireOrgAccess: Access granted", "orgSlug", org.Slug, "userUID", user.UID)

		return next(writer, req.WithContext(ctx))
	}
}

// serviceAuthContextKey marks a request authorized via a shared service token
// (see ServiceTokenBypass). RequireAuth and RequireOrgAccess treat such
// requests as already trusted and skip their user-centric checks.
type serviceAuthContextKey struct{}

// ServiceSignature authorizes a request as a trusted internal service when it
// carries a valid X-SP-Signature / X-SP-Timestamp / X-SP-Key-Id triple signed
// with one of the keys held in the named system parameter (see
// internal/servicesig for the scheme).
//
// It is the replacement for ServiceTokenBypass's static bearer: a signature is
// bound to the timestamp, method, path and exact body bytes, so a captured
// request can neither be replayed outside the skew window nor resent with a
// different payload.
//
// Behavior:
//
//   - No signature header at all → pass through untouched, so the legacy
//     bearer path and ordinary user authentication still apply. This is what
//     makes the migration a parameter flip rather than a coordinated restart.
//   - Valid signature → set the same serviceAuthContextKey ServiceTokenBypass
//     sets, so the downstream RequireAuth + RequireOrgAccess become no-ops
//     (billing writes cross-org by design) and the handler attributes the call.
//   - Signature present but invalid → one generic 401. The reason (unknown key
//     id, skew, mismatch) is logged, never returned.
//
// Verifying the body hash means the raw bytes must be read here and handed
// back to the handler, so the body is buffered and restored. The buffer is
// capped (maxServiceSignedBodyBytes): this read happens BEFORE the signature
// is verified, so an uncapped read would let any caller presenting a signature
// header make the server allocate an arbitrarily large body in memory.
//
// Place this before ServiceTokenBypass and RequireAuth on the group.
func (m *AuthMiddleware) ServiceSignature(
	keysParamKey string,
) func(httpx.HandlerFunc) httpx.HandlerFunc {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(writer http.ResponseWriter, req *http.Request) error {
			if !servicesig.HasSignature(req) {
				return next(writer, req)
			}

			keys, err := servicesig.LoadKeySet(req.Context(), m.dbService, keysParamKey)
			if err != nil {
				slog.ErrorContext(req.Context(), "service signature: cannot load signing keys",
					"param", keysParamKey, "error", err)

				return m.writeServiceAuthDenied(writer)
			}

			body, err := readAndRestoreBody(writer, req)
			if err != nil {
				slog.WarnContext(req.Context(), "service signature: cannot read request body",
					"path", req.URL.Path, "error", err)

				return m.writeServiceAuthDenied(writer)
			}

			key, err := servicesig.VerifyRequest(req, keys, body, time.Now())
			if err != nil {
				slog.WarnContext(req.Context(), "service signature rejected",
					"path", req.URL.Path, "keyId", req.Header.Get(servicesig.HeaderKeyID),
					"reason", err.Error())

				return m.writeServiceAuthDenied(writer)
			}

			slog.DebugContext(req.Context(), "service signature accepted",
				"path", req.URL.Path, "keyId", key.ID)

			ctx := context.WithValue(req.Context(), serviceAuthContextKey{}, true)

			return next(writer, req.WithContext(ctx))
		}
	}
}

// writeServiceAuthDenied is the single generic 401 every signature rejection
// collapses into — the specific reason only ever reaches the log.
func (m *AuthMiddleware) writeServiceAuthDenied(writer http.ResponseWriter) error {
	return m.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
}

// maxServiceSignedBodyBytes caps the body ServiceSignature buffers before the
// signature has been verified. Entitlements writes are small JSON documents;
// 4 MiB is generous. The cap matters because the read is pre-authentication:
// HasSignature only checks that the header is present, so without it any
// anonymous caller could force an arbitrarily large allocation (memory
// exhaustion). A body over the cap fails the read and collapses into the same
// generic 401 as every other signature rejection.
const maxServiceSignedBodyBytes = 4 << 20

// readAndRestoreBody consumes the request body so it can be hashed, then puts
// it back for the handler to decode. The read is bounded by
// maxServiceSignedBodyBytes: it runs before authentication, so it must not
// trust the caller's announced (or unannounced) body size.
func readAndRestoreBody(writer http.ResponseWriter, req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}

	body, err := io.ReadAll(http.MaxBytesReader(writer, req.Body, maxServiceSignedBodyBytes))
	_ = req.Body.Close()

	if err != nil {
		return nil, err
	}

	req.Body = io.NopCloser(bytes.NewReader(body))

	return body, nil
}

// ServiceTokenBypass authorizes a request as a trusted internal service when
// its bearer token matches the secret stored in the named system parameter
// (e.g. the billing service's entitlements.service_token). It records that on
// the request context so a following RequireAuth + RequireOrgAccess become
// no-ops, then the downstream handler attributes the call and applies any
// finer-grained gating. Every other request passes through untouched and is
// authenticated normally. Place this before RequireAuth on the group.
//
// This is the LEGACY path, superseded by ServiceSignature. It is gated by the
// boolean system parameter named by allowLegacyParamKey (default true when
// unset, so nothing breaks before the billing service starts signing) and logs
// a deprecation warning on every use, so operators can watch the legacy channel
// go quiet before flipping the parameter to false. Once it is off everywhere,
// this middleware and its parameter can be deleted.
//
// The parameter keys are passed in rather than imported to avoid an import
// cycle with the handler package that owns them.
func (m *AuthMiddleware) ServiceTokenBypass(
	paramKey, allowLegacyParamKey string,
) func(httpx.HandlerFunc) httpx.HandlerFunc {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(writer http.ResponseWriter, req *http.Request) error {
			// A signature already authorized this request; nothing to do.
			if isServiceAuthorized(req.Context()) {
				return next(writer, req)
			}

			if token := extractToken(req); token != "" {
				expected := m.systemParamString(req.Context(), paramKey)
				if expected != "" && subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1 {
					if !m.systemParamBool(req.Context(), allowLegacyParamKey, true) {
						slog.WarnContext(req.Context(),
							"legacy service token presented but disabled; falling through to normal auth",
							"path", req.URL.Path, "param", allowLegacyParamKey)

						return next(writer, req)
					}

					slog.WarnContext(req.Context(),
						"DEPRECATED: request authorized by the static service token; "+
							"the caller should sign it instead (X-SP-Signature)",
						"path", req.URL.Path, "method", req.Method,
						"remoteAddr", req.RemoteAddr, "userAgent", req.UserAgent())

					ctx := context.WithValue(req.Context(), serviceAuthContextKey{}, true)

					return next(writer, req.WithContext(ctx))
				}
			}

			return next(writer, req)
		}
	}
}

// isServiceAuthorized reports whether ServiceSignature or ServiceTokenBypass
// already authorized this request as a trusted internal service.
func isServiceAuthorized(ctx context.Context) bool {
	v, _ := ctx.Value(serviceAuthContextKey{}).(bool)

	return v
}

// IsServiceAuthorized is the exported form of isServiceAuthorized, for handlers
// that need to attribute a call to the trusted service principal.
func IsServiceAuthorized(ctx context.Context) bool {
	return isServiceAuthorized(ctx)
}

// systemParamString reads a string-valued system parameter, returning "" when
// absent or on error (callers then fall back to user authentication).
func (m *AuthMiddleware) systemParamString(ctx context.Context, key string) string {
	param, err := m.dbService.GetSystemParameter(ctx, key)
	if err != nil || param == nil {
		return ""
	}

	if v, ok := param.Value["value"].(string); ok {
		return v
	}

	return ""
}

// systemParamBool reads a boolean-valued system parameter, returning def when
// absent, unreadable or unparsable. Both a JSON bool and a stringly-typed
// "true"/"false" are accepted, matching how these parameters get seeded.
func (m *AuthMiddleware) systemParamBool(ctx context.Context, key string, def bool) bool {
	param, err := m.dbService.GetSystemParameter(ctx, key)
	if err != nil || param == nil {
		return def
	}

	switch v := param.Value["value"].(type) {
	case bool:
		return v
	case string:
		parsed, parseErr := strconv.ParseBool(v)
		if parseErr != nil {
			return def
		}

		return parsed
	default:
		return def
	}
}

// extractToken extracts the authentication token from the request.
func extractToken(request *http.Request) string {
	authHeader := request.Header.Get("Authorization")
	if authHeader == "" {
		// Try cookie as fallback
		if cookie, err := request.Cookie(CookieAuthToken); err == nil {
			return cookie.Value
		}

		return ""
	}

	parts := strings.SplitN(authHeader, " ", bearerTokenParts)
	if len(parts) != bearerTokenParts || !strings.EqualFold(parts[0], "bearer") {
		return ""
	}

	return parts[1]
}

// PresentsCredentials reports whether the request carries anything that looks
// like a credential — an `Authorization` header of any shape, or the auth
// cookie. It is deliberately broader than extractToken: a malformed or
// unsupported Authorization header still counts as "this caller is trying to
// authenticate", so a gate that offers an anonymous path (see
// mcp.AllowAnonymousHandshake) hands such a request to the real
// authentication middleware and lets it answer 401, instead of quietly
// serving it as anonymous.
func PresentsCredentials(request *http.Request) bool {
	if request.Header.Get("Authorization") != "" {
		return true
	}

	_, err := request.Cookie(CookieAuthToken)

	return err == nil
}

// AuthIfPresented authenticates a request only when it presents a credential.
//
// A request with no credential at all (no Authorization header, no auth
// cookie) goes straight to the handler, which must treat it as anonymous. A
// request that presents ANY credential goes through RequireAuth, so a stale,
// garbage or malformed one gets RequireAuth's 401 rather than an anonymous
// fallback, and every RequireAuth gate (forced rotation, the demo guard,
// impersonation) applies. Same shape as mcp.AllowAnonymousHandshake. An
// invalid cookie presented alone is also expired in that 401, so the
// caller's anonymous retry is anonymous.
func (m *AuthMiddleware) AuthIfPresented(next httpx.HandlerFunc) httpx.HandlerFunc {
	authed := m.RequireAuth(next)

	return func(writer http.ResponseWriter, req *http.Request) error {
		if !PresentsCredentials(req) {
			return next(writer, req)
		}

		m.clearInvalidCookieOnly(writer, req)

		return authed(writer, req)
	}
}

// clearInvalidCookieOnly expires the auth cookie when it is the request's only
// credential and does not validate. The cookie is HttpOnly, so a dashboard
// that believes it is signed out cannot see or drop it; without this, a stale
// cookie would make every anonymous retry of an AuthIfPresented route answer
// 401 again. The request itself is still refused by RequireAuth.
func (m *AuthMiddleware) clearInvalidCookieOnly(writer http.ResponseWriter, req *http.Request) {
	if req.Header.Get("Authorization") != "" {
		return
	}

	cookie, err := req.Cookie(CookieAuthToken)
	if err != nil {
		return
	}

	if _, err = m.authService.ValidateToken(req.Context(), cookie.Value); err == nil {
		return
	}

	http.SetCookie(writer, &http.Cookie{
		Name:     CookieAuthToken,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   httpx.IsTLS(req),
		SameSite: http.SameSiteLaxMode,
	})
}

// GetUserFromContext retrieves the authenticated user from the context.
func GetUserFromContext(ctx context.Context) (*models.User, bool) {
	user, userOK := ctx.Value(base.ContextKeyUser).(*models.User)

	return user, userOK
}

// GetOrganizationFromContext retrieves the organization from the context.
func GetOrganizationFromContext(ctx context.Context) (*models.Organization, bool) {
	org, orgOK := ctx.Value(base.ContextKeyOrganization).(*models.Organization)

	return org, orgOK
}

// GetClaimsFromContext retrieves the JWT claims from the context.
func GetClaimsFromContext(ctx context.Context) (*auth.Claims, bool) {
	claims, claimsOK := ctx.Value(base.ContextKeyClaims).(*auth.Claims)

	return claims, claimsOK
}

// ViewerWriteMessage is the human half of every role-floor denial. It says what
// the role IS rather than what the caller lacks, and names the two things a
// viewer may still write, so a curl user or a CLI reading only the JSON body
// understands why a perfectly valid credential was refused (a bare "Forbidden"
// would read as a permission bug).
//
// It is also the assertion target of the route-table proof in internal/app: the
// walk asserts on this exact string, not merely on the 403, so an unrelated
// forbidden answer cannot masquerade as the gate working.
const ViewerWriteMessage = "Write access requires at least the user role in this organization. " +
	"The viewer role is read-only: read everything, change nothing, " +
	"except your own notification settings and your own API tokens."

// RequireOrgWrite is the read-only floor under every state-changing org route:
// the caller's membership must be at least models.MemberRoleUser, so the
// `viewer` role stops meaning "read-only in the members UI" and starts meaning
// read-only in the request path.
//
// Three things pass through untouched:
//
//   - GET / HEAD / OPTIONS. Reading is what a viewer is for, and OPTIONS is a
//     CORS preflight that carries no credentials and mutates nothing.
//   - Trusted service requests (ServiceSignature / ServiceTokenBypass), exactly
//     as RequireOrgAccess skips membership for them: they are cross-org by
//     design and have no membership row to read.
//   - Super admins, via requireOrgRole.
//
// The role is read from the MEMBERSHIP ROW, never from claims.Role: a demotion
// to viewer must take effect on the next request rather than at the next token
// refresh, and a PAT minted while its owner was a `user` must stop writing the
// moment they are demoted.
//
// Must be used after RequireAuth and RequireOrgAccess (it relies on the user
// and the organization being resolved into the context). It is applied
// structurally by the orgGroup helper in internal/app rather than group by
// group — see orgGroupSelf there for the two deliberate exemptions.
func (m *AuthMiddleware) RequireOrgWrite(next httpx.HandlerFunc) httpx.HandlerFunc {
	roleGate := m.requireOrgRole(models.MemberRoleUser, ViewerWriteMessage)(next)

	return func(writer http.ResponseWriter, req *http.Request) error {
		// Safe methods are the whole point of the viewer role. The comparison
		// is case-exact on purpose: net/http normalizes nothing here, and a
		// lowercase "get" is not a method chi ever routes.
		switch req.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return next(writer, req)
		}

		// Trusted service requests are cross-org by design; they carry no
		// membership row, so the role gate below would deny them outright.
		if isServiceAuthorized(req.Context()) {
			return next(writer, req)
		}

		return roleGate(writer, req)
	}
}

// RequireOrgAdmin is a middleware that requires the authenticated user to hold
// at least the admin role in the organization (so an owner passes too) or to be
// a super admin. Must be used after RequireAuth and RequireOrgAccess (it relies
// on the organization being resolved into the context).
func (m *AuthMiddleware) RequireOrgAdmin(next httpx.HandlerFunc) httpx.HandlerFunc {
	return m.requireOrgRole(models.MemberRoleAdmin, "Admin access required")(next)
}

// RequireOrgOwner is a middleware that requires the authenticated user to be an
// owner of the organization (or a super admin). It guards the irreversible
// org-lifecycle operations — today, deleting the organization.
// Must be used after RequireAuth and RequireOrgAccess.
func (m *AuthMiddleware) RequireOrgOwner(next httpx.HandlerFunc) httpx.HandlerFunc {
	return m.requireOrgRole(models.MemberRoleOwner, "Owner access required")(next)
}

// requireOrgRole builds a middleware enforcing a minimum org role. The check is
// hierarchical (models.MemberRole.AtLeast), never an equality test: with owner
// sitting above admin, an equality test would lock owners out of every admin
// surface.
func (m *AuthMiddleware) requireOrgRole(
	minRole models.MemberRole, denyMessage string,
) func(httpx.HandlerFunc) httpx.HandlerFunc {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(writer http.ResponseWriter, req *http.Request) error {
			user, userOK := GetUserFromContext(req.Context())
			if !userOK {
				return m.WriteError(
					writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
			}

			// Super admins are always allowed.
			if user.SuperAdmin {
				return next(writer, req)
			}

			org, orgOK := GetOrganizationFromContext(req.Context())
			if !orgOK {
				return m.WriteError(
					writer, http.StatusForbidden, base.ErrorCodeForbidden, "Organization context missing")
			}

			member, err := m.dbService.GetMemberByUserAndOrg(req.Context(), user.UID, org.UID)
			if err != nil {
				return m.WriteError(
					writer, http.StatusForbidden, base.ErrorCodeForbidden, denyMessage)
			}

			if !member.Role.AtLeast(minRole) {
				return m.WriteError(
					writer, http.StatusForbidden, base.ErrorCodeForbidden, denyMessage)
			}

			return next(writer, req)
		}
	}
}

// RequireSuperAdmin is a middleware that requires the user to be a super admin.
// Must be used after RequireAuth.
func (m *AuthMiddleware) RequireSuperAdmin(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) error {
		user, ok := GetUserFromContext(req.Context())
		if !ok {
			return m.WriteError(
				writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
		}

		if !user.SuperAdmin {
			return m.WriteError(
				writer, http.StatusForbidden, base.ErrorCodeForbidden, "Super admin access required")
		}

		// An impersonation token never carries super-admin rights, even if
		// the user row it points at somehow does (spec 2026-09-29-03). The
		// user on the context is the target, not the admin who minted it.
		if _, impersonating := GetImpersonatorFromContext(req.Context()); impersonating {
			return m.WriteError(writer, http.StatusForbidden,
				base.ErrorCodeImpersonationForbidden, "Super admin access is not available while impersonating a user")
		}

		return next(writer, req)
	}
}

// evidenceGate refuses an evidence token outside its allowlist of GET routes
// (403 EVIDENCE_TOKEN_FORBIDDEN: the token is valid, the route is not for it),
// then once its creator is no longer an admin (403 FORBIDDEN). The audit log is
// open to members, so the role is checked here, on the live membership rather
// than the role cached with the PAT. Nil for any other credential.
func (m *AuthMiddleware) evidenceGate(req *http.Request, claims *auth.Claims, user *models.User) *authFailure {
	if !claims.IsEvidenceCredential() {
		return nil
	}

	if !auth.IsEvidenceRouteAllowed(req.Method, httpx.RoutePattern(req)) {
		return &authFailure{
			status: http.StatusForbidden, code: base.ErrorCodeEvidenceTokenForbidden,
			message: auth.EvidenceTokenForbiddenMessage,
		}
	}

	if !m.evidenceOwnerIsAdmin(req.Context(), user, claims.OrgSlug) {
		return &authFailure{
			status: http.StatusForbidden, code: base.ErrorCodeForbidden,
			message: auth.EvidenceTokenOwnerMessage,
		}
	}

	return nil
}

// evidenceOwnerIsAdmin reports whether the owner of an evidence token is, now,
// an admin or owner of the organization the token is bound to.
func (m *AuthMiddleware) evidenceOwnerIsAdmin(ctx context.Context, user *models.User, orgSlug string) bool {
	if user.SuperAdmin {
		return true
	}

	org, err := m.dbService.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return false
	}

	member, err := m.dbService.GetMemberByUserAndOrg(ctx, user.UID, org.UID)

	return err == nil && member != nil && member.Role.AtLeast(models.MemberRoleAdmin)
}
