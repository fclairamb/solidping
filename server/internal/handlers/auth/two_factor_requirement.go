package auth

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TwoFactorRequiredMessage is the human half of every TWO_FACTOR_REQUIRED
// response (spec 2026-12-13-10). Like PasswordRotationMessage it names the way
// out, so a CLI user reading only the JSON body knows what to do.
const TwoFactorRequiredMessage = "This organization requires two-factor authentication. " +
	"Set up an authenticator app or a passkey on the dashboard's account security page " +
	"(or POST /api/v1/auth/2fa/setup), then retry."

// PasskeyLister is the slice of db.Service HasSecondFactor needs.
type PasskeyLister interface {
	ListUserPasskeysByUser(ctx context.Context, userUID string) ([]*models.UserPasskey, error)
}

// HasSecondFactor reports whether the user has a second factor: TOTP enabled
// or at least one passkey that was not deleted. It is the one definition of
// "has 2FA" every surface uses (the REST gate, MCP, the realtime handshake,
// the org settings and the login responses).
//
// TOTP is read from the row already loaded, so the common case costs no query.
// A failed passkey read counts as "no second factor": the gate fails closed.
func HasSecondFactor(ctx context.Context, store PasskeyLister, user *models.User) bool {
	if user == nil {
		return false
	}

	if user.TOTPEnabled {
		return true
	}

	passkeys, err := store.ListUserPasskeysByUser(ctx, user.UID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list passkeys for the two-factor check",
			"userUID", user.UID, "error", err)

		return false
	}

	for _, passkey := range passkeys {
		if passkey != nil && passkey.DeletedAt == nil {
			return true
		}
	}

	return false
}

// HasSecondFactor is HasSecondFactor on the service's database.
func (s *Service) HasSecondFactor(ctx context.Context, user *models.User) bool {
	return HasSecondFactor(ctx, s.db, user)
}

// twoFactorMemoKey carries the per-request cache of OrgRequiresTwoFactor.
type twoFactorMemoKey struct{}

// twoFactorMemo caches, for one request, whether each org requires 2FA: the
// middleware and the handler behind it (/auth/me) ask the same question.
type twoFactorMemo struct {
	mu    sync.Mutex
	byOrg map[string]bool
}

// WithTwoFactorMemo returns a context on which OrgRequiresTwoFactor caches its
// answers. RequireAuth installs one per request.
func WithTwoFactorMemo(ctx context.Context) context.Context {
	if _, ok := ctx.Value(twoFactorMemoKey{}).(*twoFactorMemo); ok {
		return ctx
	}

	return context.WithValue(ctx, twoFactorMemoKey{}, &twoFactorMemo{byOrg: map[string]bool{}})
}

// ServerRequiresTwoFactor reports whether the server-wide switch
// (auth.require_two_factor, SP_AUTH_REQUIRE_TWO_FACTOR) forces 2FA everywhere.
func (s *Service) ServerRequiresTwoFactor() bool {
	return s.fullCfg != nil && s.fullCfg.Auth.RequireTwoFactor
}

// OrgRequiresTwoFactor reports whether members of the org must have a second
// factor: the server switch, or the org's auth.require_two_factor parameter.
//
// A failed parameter read answers true: refusing a request on a database
// hiccup is better than letting a member without 2FA in.
func (s *Service) OrgRequiresTwoFactor(ctx context.Context, orgUID string) bool {
	if s.ServerRequiresTwoFactor() {
		return true
	}

	if orgUID == "" {
		return false
	}

	memo, _ := ctx.Value(twoFactorMemoKey{}).(*twoFactorMemo)
	if memo != nil {
		memo.mu.Lock()
		cached, ok := memo.byOrg[orgUID]
		memo.mu.Unlock()

		if ok {
			return cached
		}
	}

	required, err := s.orgParameterRequiresTwoFactor(ctx, orgUID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to read the org two-factor requirement",
			"orgUID", orgUID, "error", err)

		return true
	}

	if memo != nil {
		memo.mu.Lock()
		memo.byOrg[orgUID] = required
		memo.mu.Unlock()
	}

	return required
}

// orgParameterRequiresTwoFactor reads the org's own parameter, ignoring the
// server switch.
func (s *Service) orgParameterRequiresTwoFactor(ctx context.Context, orgUID string) (bool, error) {
	param, err := s.db.GetOrgParameter(ctx, orgUID, models.ParamKeyAuthRequireTwoFactor)
	if err != nil {
		return false, err
	}

	if param == nil {
		return false, nil
	}

	value, _ := param.Value[models.ParameterValueKey].(bool)

	return value, nil
}

// TwoFactorEnrollmentRequired reports whether the user must enroll a second
// factor before using the org: it requires one and the user has none.
func (s *Service) TwoFactorEnrollmentRequired(ctx context.Context, user *models.User, orgUID string) bool {
	if user == nil || user.TOTPEnabled {
		return false
	}

	return s.OrgRequiresTwoFactor(ctx, orgUID) && !s.HasSecondFactor(ctx, user)
}

// TwoFactorEnrollmentRequiredForSlug is TwoFactorEnrollmentRequired for an org
// named by its slug. An unknown slug answers false: the org middleware behind
// the gate answers the 404 / 403 it deserves.
func (s *Service) TwoFactorEnrollmentRequiredForSlug(ctx context.Context, user *models.User, orgSlug string) bool {
	if user == nil || user.TOTPEnabled || orgSlug == "" {
		return false
	}

	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return false
	}

	return s.TwoFactorEnrollmentRequired(ctx, user, org.UID)
}

// Paths a member blocked by the two-factor requirement may still reach,
// besides the ones the password rotation already exempts.
const (
	// PathTOTPSetup starts the TOTP enrollment.
	PathTOTPSetup = "/api/v1/auth/2fa/setup"
	// PathTOTPConfirm finishes it.
	PathTOTPConfirm = "/api/v1/auth/2fa/confirm"
	// PathPasskeyRegisterBegin starts a passkey registration.
	PathPasskeyRegisterBegin = "/api/v1/auth/passkeys/register/begin"
	// PathPasskeyRegisterFinish finishes it.
	PathPasskeyRegisterFinish = "/api/v1/auth/passkeys/register/finish"
	// PathPasskeys lists the caller's passkeys (the security page reads it).
	PathPasskeys = "/api/v1/auth/passkeys"
	// PathSwitchOrg moves the session to another org, which may not require 2FA.
	PathSwitchOrg = "/api/v1/auth/switch-org"
	// PathRevokeCurrentToken signs the current session out.
	PathRevokeCurrentToken = "/api/v1/auth/tokens/current"
)

// twoFactorExemptRoutes is the complete allowlist of the two-factor gate,
// written out like rotationExemptRoutes so widening it shows in a diff:
//
//   - /auth/me, logout and signing the current session out: discovering the
//     state and leaving it.
//   - the TOTP enrollment and passkey registration endpoints, plus the passkey
//     list the security page shows: the way out of the block.
//   - change-password: a user flagged for both must be able to do both.
//   - switch-org: a member of several orgs keeps using the ones that do not
//     require 2FA (listing them is part of /auth/me).
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var twoFactorExemptRoutes = []rotationExemptRoute{
	{http.MethodGet, PathMe},
	{http.MethodPost, PathLogout},
	{http.MethodDelete, PathRevokeCurrentToken},
	{http.MethodPost, PathTOTPSetup},
	{http.MethodPost, PathTOTPConfirm},
	{http.MethodPost, PathPasskeyRegisterBegin},
	{http.MethodPost, PathPasskeyRegisterFinish},
	{http.MethodGet, PathPasskeys},
	{http.MethodPost, PathChangePassword},
	{http.MethodPost, PathSwitchOrg},
}

// IsTwoFactorEnrollmentExempt reports whether the request may proceed although
// the caller is blocked by the org's two-factor requirement. Same matching
// rules as IsPasswordRotationExempt: exact method and path, a trailing slash
// tolerated, OPTIONS always exempt.
func IsTwoFactorEnrollmentExempt(method, path string) bool {
	if method == http.MethodOptions {
		return true
	}

	normalized := path
	if len(normalized) > 1 {
		normalized = strings.TrimSuffix(normalized, "/")
	}

	for i := range twoFactorExemptRoutes {
		if twoFactorExemptRoutes[i].method == method && twoFactorExemptRoutes[i].path == normalized {
			return true
		}
	}

	return false
}
