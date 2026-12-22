package auth

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// ErrPATForbidden is returned when a personal access token asks for something
// it must never do (spec 2026-10-28-01): mint a session, a token for another
// org, or change how the account signs in. Mapped to 403 PAT_FORBIDDEN.
var ErrPATForbidden = errors.New("not allowed with a personal access token")

// ErrPATOutlivesParent is returned when a personal access token asks for a
// new PAT that would outlive it (GHSA-jccr-gw48-wq9m): no expiry, or an
// expiry later than its own. Mapped to 403 PAT_FORBIDDEN.
var ErrPATOutlivesParent = errors.New("a personal access token cannot mint a token that outlives it")

// PATOutlivesParentMessage is the human half of ErrPATOutlivesParent.
const PATOutlivesParentMessage = "A personal access token cannot create a token that outlives it: " +
	"set an expiry no later than this token's own, or sign in to the dashboard, " +
	"or with `sp auth login`, to create a longer-lived token."

// CheckPATChildExpiry refuses a PAT minted by a PAT that would outlive its
// parent: a child with no expiry, or one expiring after the parent. A caller
// that is not a PAT, or a PAT that never expires, is not limited. Minting with
// a PAT stays allowed so automation can rotate its own token.
func CheckPATChildExpiry(ctx context.Context, caller *Claims, requested *time.Time) error {
	if !caller.IsPAT() && !IsPATCredential(ctx) {
		return nil
	}

	if caller == nil || caller.ExpiresAt == nil {
		return nil
	}

	if requested == nil || requested.After(caller.ExpiresAt.Time) {
		return ErrPATOutlivesParent
	}

	return nil
}

// PATForbiddenMessage is the human half of every PAT_FORBIDDEN response.
const PATForbiddenMessage = "A personal access token is bound to one organization. " +
	"It cannot open a session, switch organization, or change how the account signs in: " +
	"sign in to the dashboard, or with `sp auth login`, to do that."

// IsPAT reports whether these claims were produced by ValidatePATToken, i.e.
// the request authenticated with a personal access token. The flag is an
// unexported field, so no signed JWT can claim it, nor shed it.
func (c *Claims) IsPAT() bool {
	return c != nil && c.pat
}

// patForbiddenRoutes is what a personal access token may never reach (spec
// 2026-10-28-01). A PAT is bound to the org it was created in, and the device
// consent page has the user choose that org on purpose; everything on this
// list would let its holder step out of that binding: a session (with a
// refresh token that outlives the PAT) in another org of the owner, a PAT for
// another org, or a sign-in factor that works in every org and survives the
// PAT's revocation.
//
// It starts from impersonationForbiddenRoutes, minus what a PAT may keep:
// minting a PAT or an enrollment key in its own org (same org, same role),
// revoking tokens, and discovery scans. The rows match on chi's resolved
// route pattern, like the demo and impersonation guards.
//
// The denylist is not the only wall: Service.startSession refuses to mint any
// session from a PAT request, whatever the route, and the device consent and
// self-service email change refuse a PAT in the service too.
//
// Listing and revoking the owner's tokens (GET /auth/tokens, DELETE
// /auth/tokens/{tokenUid}) stay allowed, but bound to the PAT's org (spec
// 2026-12-21-02, v0.73.0): Service.GetAllUserTokensAs returns only the tokens
// of that org, and Service.RevokeTokenAs answers ErrTokenNotFound for a token
// of another org, or of none. The other rows would carry where and from what
// the owner signs in to every org, and let the PAT sign them out there.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var patForbiddenRoutes = []demoAllowedRoute{
	// Session minting: a full session, with a refresh token, in any org of
	// the owner.
	{http.MethodPost, ImpersonationPathSwitchOrg},
	{http.MethodPost, ImpersonationPathOrgs},
	{http.MethodPost, ImpersonationPathAcceptInvite},
	// Sign-in factors. Each one signs in to every org of the account.
	{http.MethodPost, ImpersonationPathChangePassword},
	{http.MethodPost, ImpersonationPath2FASetup},
	{http.MethodPost, ImpersonationPath2FAConfirm},
	// Also spends the shared login 2FA budget: a PAT holder could keep the
	// owner's TOTP sign-in at 429, and so keep them from revoking the token.
	{http.MethodDelete, ImpersonationPath2FA},
	{http.MethodPost, ImpersonationPathPasskeyBegin},
	{http.MethodPost, ImpersonationPathPasskeyFinish},
	{http.MethodDelete, ImpersonationPatternPasskey},
	// The passkey step-up mints a session (spec 2026-12-20-02).
	{http.MethodPost, ImpersonationPathPasskeyStepUpBegin},
	{http.MethodPost, ImpersonationPathPasskeyStepUpFinish},
	// A super-admin route that changes another user's sign-in email.
	{http.MethodPatch, ImpersonationPatternSystemUser},
	// A device grant for any org of the owner.
	{http.MethodPost, ImpersonationPathDeviceConsent},
	// External identity binding: a bound Discord identity signs in.
	{http.MethodPost, ImpersonationPatternDiscordLink},
	// Paging redirection to a chat the holder controls.
	{http.MethodPost, ImpersonationPatternDiscordConnect},
	{http.MethodPost, ImpersonationPatternTelegramLink},
	// The same redirection through the generic contact routes (spec
	// 2026-11-19-02): a contact added, a route re-enabled or a code confirmed
	// with a PAT would keep receiving the owner's pages after the PAT is
	// revoked. Removing a contact stays allowed.
	{http.MethodPost, ImpersonationPatternNotificationContacts},
	{http.MethodPatch, ImpersonationPatternNotificationRoute},
	{http.MethodPost, ImpersonationPatternContactVerify},
	{http.MethodPost, ImpersonationPatternContactVerifyConfirm},
	// Impersonation mints a token acting as someone else.
	{http.MethodPost, ImpersonationPatternImpersonate},
	// Deleting the account erases every credential of the owner: a token
	// bound to one organization must not be able to do that.
	{http.MethodDelete, ImpersonationPathMe},
	// The account export spans every organization of the owner: notification
	// contacts, identity-provider ids and attribution of orgs this token is
	// not bound to. A read, but one that steps out of the binding.
	{http.MethodGet, ImpersonationPathMeExport},
}

// IsPATAllowed reports whether a personal access token may perform this
// request. The denylist is checked first, since it names a read that spans
// every org of the owner; any other safe-method request passes.
func IsPATAllowed(method, routePattern string) bool {
	for i := range patForbiddenRoutes {
		if patForbiddenRoutes[i].method == method && patForbiddenRoutes[i].pattern == routePattern {
			return false
		}
	}

	return true
}

// PATForbiddenRoutes returns the denylist as (method, pattern) pairs, for the
// route-table test in internal/app that proves every entry names a real route.
func PATForbiddenRoutes() [][2]string {
	out := make([][2]string, 0, len(patForbiddenRoutes))
	for i := range patForbiddenRoutes {
		out = append(out, [2]string{patForbiddenRoutes[i].method, patForbiddenRoutes[i].pattern})
	}

	return out
}

type patCredentialContextKey struct{}

// WithPATCredential marks the request context as authenticated by a personal
// access token. Called by RequireAuth. Its own key, like the impersonator, so
// no later rewrite of the audit actor can drop it.
func WithPATCredential(ctx context.Context) context.Context {
	return context.WithValue(ctx, patCredentialContextKey{}, true)
}

// IsPATCredential reports whether the request authenticated with a personal
// access token.
func IsPATCredential(ctx context.Context) bool {
	is, _ := ctx.Value(patCredentialContextKey{}).(bool)

	return is
}
