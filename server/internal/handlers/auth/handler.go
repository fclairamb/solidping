package auth

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/fclairamb/solidping/server/internal/analytics"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/sealing"
	"github.com/fclairamb/solidping/server/internal/securityheaders"
)

// CookieAuthToken is the name of the cookie used for storing the access token.
const CookieAuthToken = "access_token"

const (
	roleUser            = "user"
	fieldOrg            = "org"
	fieldBody           = "body"
	fieldPassword       = "password"
	fieldCode           = "code"
	msgInvalidJSON      = "Invalid JSON format"
	msgEmailRequired    = "Email is required"
	msgInvalidEmail     = "Must be a valid email address"
	msgPasswordRequired = "Password is required"
	msgTokenRequired    = "Token is required"
	msgCodeRequired     = "Code is required"
)

// OAuth error codes shared across all OAuth handlers.
const (
	OAuthCodeInvalidState     = "INVALID_STATE"
	OAuthCodeEmailNotVerified = "EMAIL_NOT_VERIFIED"
	OAuthCodeTokenExchange    = "TOKEN_EXCHANGE_FAILED"
	OAuthCodeFailed           = "OAUTH_FAILED"
	// OAuthCodeAccountExistsSignInFirst refuses a first provider sign-in whose
	// email matches an existing account: it is never linked silently.
	OAuthCodeAccountExistsSignInFirst = "ACCOUNT_EXISTS_SIGN_IN_FIRST"
	OAuthDescAccountExistsSignInFirst = "An account already uses this email. " +
		"Sign in with the method you already use for it"
	OAuthDescInvalidState  = "Invalid or expired state parameter"
	OAuthDescTokenExchange = "Failed to exchange authorization code"
	// OAuthDescGenericFailure is what an UNEXPECTED provider-callback failure
	// tells the user. The details never travel with the redirect: the browser
	// lands on the SPA with these params in the URL bar, so anything specific
	// put here leaks internals to anyone looking over the user's shoulder (the
	// production incident behind spec 2026-08-25-01 put a raw
	// "sql: no rows in result set" there). The real error goes to the server
	// log instead — see logOAuthFailure.
	OAuthDescGenericFailure = "Sign-in failed, please try again"
)

// logOAuthFailure records an unexpected provider-callback failure server-side
// and returns the generic, user-safe description to put in the redirect. Every
// provider handler's handleOAuthError default arm funnels through it, so the
// "detail stays in the logs" rule holds in exactly one place.
func logOAuthFailure(req *http.Request, provider string, err error) string {
	slog.ErrorContext(req.Context(), "OAuth callback failed",
		"provider", provider, "error", err)

	return OAuthDescGenericFailure
}

// logOAuthTokenExchangeFailure records why a provider refused to exchange the
// authorization code (code already used, expired, redirect_uri mismatch, bad
// client secret…) and returns the user-safe description for the redirect.
// The user only ever sees OAuthDescTokenExchange; without this log the
// provider's answer was lost and the failure could not be diagnosed.
func logOAuthTokenExchangeFailure(req *http.Request, provider string, err error) string {
	slog.WarnContext(req.Context(), "OAuth token exchange failed",
		"provider", provider, "error", err)

	return OAuthDescTokenExchange
}

// Handler provides HTTP handlers for authentication endpoints.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// LoginRequest represents a login request body.
type LoginRequest struct {
	Org      string `json:"org"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// SwitchOrgRequest represents a switch-org request body.
type SwitchOrgRequest struct {
	Org string `json:"org"`
}

// RefreshRequest represents a token refresh request body.
type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

// LogoutRequest represents a logout request body. DeleteAllTokens and
// SignOutOthers are mutually exclusive: the former ends every session
// (including the caller's own — a full logout), the latter spares the
// caller's own session (a "sign out other devices" action, not a logout).
type LogoutRequest struct {
	DeleteAllTokens bool `json:"deleteAllTokens"`
	SignOutOthers   bool `json:"signOutOthers"`
}

// NewHandler creates a new authentication handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		svc:         service,
	}
}

// setAccessTokenCookie sets the SPA session cookie so cookie-authenticated
// surfaces (the embedded MCP OAuth authorize/consent flow) work without a
// refresh bounce. Every login-shaped response — password login, SSO
// callbacks, refresh, org switch, 2FA — must set it through this helper so
// the cookie shape stays defined in one place.
//
// The cookie is HttpOnly: it is read only server-side (the auth middleware
// and the realtimews handshake), the SPA never touches document.cookie for
// it, so script access buys nothing and costs one XSS-to-session-theft path.
// SameSite=Lax keeps it off cross-site POSTs while still surviving the
// top-level navigations the OAuth consent flow relies on. Secure is dynamic —
// see httpx.IsTLS for why it is not hard-coded to true.
func setAccessTokenCookie(writer http.ResponseWriter, req *http.Request, accessToken string, expiresIn int) {
	http.SetCookie(writer, &http.Cookie{
		Name:     CookieAuthToken,
		Value:    accessToken,
		Path:     "/",
		MaxAge:   expiresIn,
		HttpOnly: true,
		Secure:   httpx.IsTLS(req),
		SameSite: http.SameSiteLaxMode,
	})
}

// Login handles user login with email and password.
// Org is read from the request body (optional).
func (h *Handler) Login(writer http.ResponseWriter, req *http.Request) error {
	if done, err := h.writeLocalLoginDisabled(writer, req); done {
		return err
	}

	var loginReq LoginRequest
	if err := json.NewDecoder(req.Body).Decode(&loginReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if loginReq.Email == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyEmail, Message: "Email or username is required"},
		})
	}

	if loginReq.Password == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldPassword, Message: msgPasswordRequired},
		})
	}

	authContext := Context{
		UserAgent:  req.Header.Get("User-Agent"),
		RemoteAddr: base.ExtractRemoteAddr(req),
	}

	resp, err := h.svc.Login(req.Context(), loginReq.Org, loginReq.Email, loginReq.Password, authContext)
	if err != nil {
		return h.handleAuthError(writer, req, err)
	}

	setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// Logout handles user logout. Uses claims from middleware context.
func (h *Handler) Logout(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	// Parse optional logout request
	var logoutReq LogoutRequest
	if req.Body != nil {
		_ = json.NewDecoder(req.Body).Decode(&logoutReq) // Ignore errors, optional body
	}

	if logoutReq.DeleteAllTokens && logoutReq.SignOutOthers {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "signOutOthers", Message: "deleteAllTokens and signOutOthers are mutually exclusive"},
		})
	}

	// Signing the target out of their other sessions is not something an
	// impersonation may do (spec 2026-09-29-03). A plain logout is harmless:
	// the impersonation token backs no session row.
	if claims.IsImpersonation() && (logoutReq.DeleteAllTokens || logoutReq.SignOutOthers) {
		return h.WriteError(writer, http.StatusForbidden,
			base.ErrorCodeImpersonationForbidden, ImpersonationForbiddenMessage)
	}

	if logoutReq.DeleteAllTokens {
		resp, logoutErr := h.svc.LogoutUser(req.Context(), claims.UserUID)
		if logoutErr != nil {
			return h.handleLogoutError(writer, req, logoutErr)
		}

		// Clear cookie
		h.clearAuthCookie(writer, req)

		return h.WriteJSON(writer, http.StatusOK, resp)
	}

	if logoutReq.SignOutOthers {
		if claims.RefreshUID == "" {
			// No current session row to spare (e.g. a PAT hitting /logout) —
			// "sign out others" is meaningless without one.
			return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
				{Name: "signOutOthers", Message: "no current session to keep — this credential is not a session"},
			})
		}

		resp, logoutErr := h.svc.LogoutOtherSessions(req.Context(), claims.UserUID, claims.RefreshUID)
		if logoutErr != nil {
			return h.handleLogoutError(writer, req, logoutErr)
		}

		// The caller's own session (and cookie) survive — this is not a logout.
		return h.WriteJSON(writer, http.StatusOK, resp)
	}

	// Default logout: revoke the caller's own session row before clearing the
	// cookie, so a captured refresh token (also returned in the login/logout
	// JSON body) cannot keep a live session after "logout" (spec
	// 2026-09-25-24). A PAT hitting this endpoint has no RefreshUID and no
	// session row to delete — behave as before for it.
	if claims.RefreshUID != "" {
		if logoutErr := h.svc.LogoutSession(req.Context(), claims.UserUID, claims.RefreshUID); logoutErr != nil {
			// A failed DB delete must not trap the user in a logged-in UI —
			// still clear the cookie and return 200; just log it loudly.
			slog.ErrorContext(req.Context(), "Failed to delete session on logout",
				"error", logoutErr, "userUID", claims.UserUID, "refreshUID", claims.RefreshUID)
		}
	}

	// Clear cookie
	h.clearAuthCookie(writer, req)

	return h.WriteJSON(writer, http.StatusOK, map[string]string{"message": "Successfully logged out"})
}

// Refresh handles token refresh. No org parameter needed — derived from refresh token.
func (h *Handler) Refresh(writer http.ResponseWriter, req *http.Request) error {
	var refreshReq RefreshRequest
	if err := json.NewDecoder(req.Body).Decode(&refreshReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if refreshReq.RefreshToken == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "refreshToken", Message: "Refresh token is required"},
		})
	}

	resp, err := h.svc.Refresh(req.Context(), refreshReq.RefreshToken)
	if err != nil {
		return h.handleRefreshError(writer, req, err)
	}

	// Re-set the access token cookie exactly like Login does — without this,
	// cookie-authenticated surfaces silently lapse after the first hour even
	// though the bearer-token session keeps refreshing.
	setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)

	return h.WriteJSON(writer, http.StatusOK, map[string]interface{}{
		"accessToken": resp.AccessToken,
		"expiresIn":   resp.ExpiresIn,
	})
}

// Me returns information about the current authenticated user. Uses claims from middleware context.
func (h *Handler) Me(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	resp, err := h.svc.GetUserInfo(req.Context(), claims)
	if err != nil {
		return h.handleUserInfoError(writer, req, err)
	}

	resp.Impersonation = h.svc.ImpersonationInfoFor(req.Context(), claims)
	resp.CredentialsEncryptionDisabled = h.svc.CredentialsEncryptionDisabledFor(claims)

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// UpdateMe updates the current user's profile. Uses claims from middleware context.
func (h *Handler) UpdateMe(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	var updateReq UpdateProfileRequest
	if err := json.NewDecoder(req.Body).Decode(&updateReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	resp, err := h.svc.UpdateProfile(req.Context(), claims, updateReq)
	if err != nil {
		if errors.Is(err, ErrUnsupportedLocale) || errors.Is(err, ErrInvalidTimezone) ||
			errors.Is(err, ErrInvalidWindow) ||
			errors.Is(err, ErrInvalidGlanceRows) {
			return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		}

		if handled, writeErr := h.handleUsernameError(writer, req, err); handled {
			return writeErr
		}

		if handled, writeErr := h.handleEmailChangeError(writer, req, err); handled {
			return writeErr
		}

		return h.handleUserInfoError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// AdminUpdateUser handles PATCH /api/v1/system/users/:uid (super admin only).
func (h *Handler) AdminUpdateUser(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	var body AdminUpdateUserRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	resp, err := h.svc.AdminUpdateUser(req.Context(), claims, httpx.Param(req, "uid"), body)
	if err != nil {
		if handled, writeErr := h.handleEmailChangeError(writer, req, err); handled {
			return writeErr
		}

		if errors.Is(err, ErrUserNotFound) {
			return h.WriteErrorErr(writer, req, http.StatusNotFound, base.ErrorCodeUserNotFound, "User not found", err)
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// handleEmailChangeError maps the email-change refusals (spec 2026-09-30-08).
// handled is false for any other error.
func (h *Handler) handleEmailChangeError(
	writer http.ResponseWriter, req *http.Request, err error,
) (bool, error) {
	switch {
	case errors.Is(err, ErrInvalidEmail):
		return true, h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Must be a valid email address", err)
	case errors.Is(err, ErrInvalidCurrentPassword):
		// 403, not 401: the session is valid, and a 401 would send the
		// dashboard back to the login page.
		return true, h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeInvalidCurrentPassword,
			"Current password is incorrect", err)
	case errors.Is(err, ErrEmailAlreadyTaken):
		return true, h.WriteErrorErr(writer, req, http.StatusConflict, base.ErrorCodeConflict,
			"This email address is already used by another account", err)
	case errors.Is(err, ErrEmailChangeNoPassword):
		return true, h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeForbidden, err.Error(), err)
	case errors.Is(err, ErrEmailChangeDemo):
		return true, h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeDemoReadOnly, err.Error(), err)
	case errors.Is(err, ErrImpersonationForbidden):
		return true, h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeImpersonationForbidden,
			ImpersonationForbiddenMessage, err)
	case errors.Is(err, ErrPATForbidden):
		return true, h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodePATForbidden,
			PATForbiddenMessage, err)
	case errors.Is(err, ErrEmailChangeNotSuperAdmin):
		return true, h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeForbidden, err.Error(), err)
	case errors.Is(err, ErrRateLimited):
		return true, h.WriteErrorErr(writer, req, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
			"Too many attempts, please try again later", err)
	default:
		return false, nil
	}
}

// GetAllUserTokens returns all tokens for the authenticated user across all
// orgs; a personal access token sees only its own org.
func (h *Handler) GetAllUserTokens(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	// Get optional token type filter
	tokenType := req.URL.Query().Get("type")

	resp, err := h.svc.GetAllUserTokensAs(req.Context(), claims, tokenType)
	if err != nil {
		return h.handleTokenError(writer, req, err, http.StatusNotFound)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// GetOrgTokens returns the list of tokens for the authenticated user scoped to an org.
func (h *Handler) GetOrgTokens(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	orgSlug := httpx.Param(req, "org")

	// Get optional token type filter
	tokenType := req.URL.Query().Get("type")

	resp, err := h.svc.GetUserTokens(req.Context(), orgSlug, claims.UserUID, tokenType, claims.RefreshUID)
	if err != nil {
		return h.handleTokenError(writer, req, err, http.StatusNotFound)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// CreateToken creates a new Personal Access Token. Org-scoped via URL param.
func (h *Handler) CreateToken(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	orgSlug := httpx.Param(req, "org")

	var createReq CreateTokenRequest

	if decodeErr := json.NewDecoder(req.Body).Decode(&createReq); decodeErr != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if createReq.Name == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyName, Message: "Token name is required"},
		})
	}

	// A PAT may mint a PAT (CI rotates its own token), but never one that
	// outlives it: otherwise revoking or letting it expire changes nothing.
	if err := CheckPATChildExpiry(req.Context(), claims, createReq.ExpiresAt); err != nil {
		return h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodePATForbidden,
			PATOutlivesParentMessage, err)
	}

	resp, err := h.svc.CreatePAT(req.Context(), orgSlug, claims.UserUID, createReq)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidScope):
			return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
		case errors.Is(err, ErrEvidenceTokenForbidden):
			return h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeForbidden,
				ErrEvidenceTokenForbidden.Error(), err)
		}

		return h.handleTokenError(writer, req, err, http.StatusNotFound)
	}

	return h.WriteJSON(writer, http.StatusCreated, resp)
}

// RevokeToken revokes (deletes) a user token. User-scoped via middleware context.
func (h *Handler) RevokeToken(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	tokenUID := httpx.Param(req, "tokenUid")
	if tokenUID == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "tokenUid", Message: "Token UID is required"},
		})
	}

	err := h.svc.RevokeTokenAs(req.Context(), claims, tokenUID)
	if err != nil {
		return h.handleRevokeError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// RevokeCurrentToken revokes the grant backing the caller's own credential —
// the "I'm done, drop my access" call. It targets the row named by
// Claims.RefreshUID, so it works for a session principal and, crucially, for an
// MCP/OAuth client authenticated with only its short-lived access token (which
// no longer holds the refresh token itself). Scoped-down tokens (mcp:read) may
// self-revoke too: dropping your own credential is never a privilege
// escalation. A credential with no backing grant row (PAT, 2FA temp token) has
// nothing to revoke here and gets a 422 validation error.
func (h *Handler) RevokeCurrentToken(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	if claims.RefreshUID == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "token", Message: "this credential is not backed by a revocable grant"},
		})
	}

	// RevokeToken verifies the row belongs to the caller before deleting, so a
	// forged RefreshUID pointing at someone else's row cannot revoke it.
	if err := h.svc.RevokeToken(req.Context(), claims.UserUID, claims.RefreshUID); err != nil {
		return h.handleRevokeError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// SwitchOrg switches the user's current organization context.
func (h *Handler) SwitchOrg(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	var switchReq SwitchOrgRequest
	if err := json.NewDecoder(req.Body).Decode(&switchReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if switchReq.Org == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldOrg, Message: "Organization is required"},
		})
	}

	authContext := Context{
		UserAgent:  req.Header.Get("User-Agent"),
		RemoteAddr: base.ExtractRemoteAddr(req),
	}

	resp, err := h.svc.SwitchOrg(req.Context(), claims.UserUID, switchReq.Org, authContext)
	if err != nil {
		return h.handleAuthError(writer, req, err)
	}

	setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// handleAuthError handles errors from Login/SwitchOrg.
// Anti-enumeration: both org-not-found and invalid-credentials return the same error code.
func (h *Handler) handleAuthError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	// 403 and not 401: the credentials are right, the account is not usable yet.
	case errors.Is(err, ErrEmailNotConfirmed):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeEmailNotConfirmed,
			"Confirm your email address first", err)
	// ErrUserNotFound is folded in here too: SwitchOrg can return it when the
	// caller's own user row is gone (e.g. deleted between token issuance and
	// this call), and the same anti-enumeration reasoning applies — don't
	// distinguish it from any other credential failure.
	case errors.Is(err, ErrInvalidCredentials), errors.Is(err, ErrOrganizationNotFound), errors.Is(err, ErrUserNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeInvalidCredentials, "Invalid credentials", err)
	case errors.Is(err, ErrPATForbidden):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodePATForbidden, PATForbiddenMessage, err)
	case errors.Is(err, ErrLocalLoginDisabled):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeLocalLoginDisabled,
			localLoginDisabledMessage, err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleLogoutError handles errors from LogoutUser.
func (h *Handler) handleLogoutError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrUserNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeUserNotFound, "User not found", err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleRefreshError handles errors from Refresh.
func (h *Handler) handleRefreshError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrInvalidToken), errors.Is(err, ErrTokenExpired):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Invalid or expired refresh token", err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	case errors.Is(err, ErrUserNotFound):
		// The refresh token is otherwise valid but the user behind it is gone
		// (deleted between issuance and this call) — treat it as an invalid
		// token rather than a server fault.
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Invalid or expired refresh token", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleUserInfoError handles errors from GetUserInfo.
func (h *Handler) handleUserInfoError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrUserNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeUserNotFound, "User not found", err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleTokenError handles common token-related errors.
func (h *Handler) handleTokenError(writer http.ResponseWriter, request *http.Request, err error, status int) error {
	switch {
	case errors.Is(err, ErrUserNotFound):
		return h.WriteErrorErr(writer, request, status, base.ErrorCodeUserNotFound, "User not found", err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(writer, request, status, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleRevokeError handles errors from RevokeToken.
func (h *Handler) handleRevokeError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrTokenNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeTokenNotFound, "Token not found", err)
	case errors.Is(err, ErrUserNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeUserNotFound, "User not found", err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(
			writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// clearAuthCookie clears the authentication cookie. The attributes must match
// setAccessTokenCookie's, or the browser treats this as a different cookie and
// the session one lingers.
func (h *Handler) clearAuthCookie(writer http.ResponseWriter, req *http.Request) {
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

// getClaimsFromContext retrieves the JWT claims set by the auth middleware.
func getClaimsFromContext(req *http.Request) (*Claims, bool) {
	claims, ok := req.Context().Value(base.ContextKeyClaims).(*Claims)

	return claims, ok
}

// Register handles user self-registration.
func (h *Handler) Register(writer http.ResponseWriter, req *http.Request) error {
	if done, err := h.writeLocalLoginDisabled(writer, req); done {
		return err
	}

	var regReq RegisterRequest
	if err := json.NewDecoder(req.Body).Decode(&regReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if regReq.Email == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyEmail, Message: msgEmailRequired},
		})
	}

	if regReq.Password == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldPassword, Message: msgPasswordRequired},
		})
	}

	regReq.ClientIP = h.trustedClientIP(req)

	resp, err := h.svc.Register(req.Context(), regReq)
	if err != nil {
		return h.handleRegistrationError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ResendConfirmation sends the confirmation email of a pending sign-up again.
// The answer is the same whatever the address: only the caller's IP can be
// refused.
func (h *Handler) ResendConfirmation(writer http.ResponseWriter, req *http.Request) error {
	if done, err := h.writeLocalLoginDisabled(writer, req); done {
		return err
	}

	var resendReq ResendConfirmationRequest
	if err := json.NewDecoder(req.Body).Decode(&resendReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if resendReq.Email == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyEmail, Message: msgEmailRequired},
		})
	}

	resp, err := h.svc.ResendConfirmation(req.Context(), resendReq.Email, h.trustedClientIP(req))
	if err != nil {
		if errors.Is(err, ErrRateLimited) {
			writer.Header().Set("Retry-After", strconv.Itoa(int(resendIPWindow.Seconds())))

			return h.WriteError(writer, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
				"Too many requests from your network. Wait a minute, then try again.")
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ConfirmRegistration handles email confirmation for registration.
func (h *Handler) ConfirmRegistration(writer http.ResponseWriter, req *http.Request) error {
	if done, err := h.writeLocalLoginDisabled(writer, req); done {
		return err
	}

	var confirmReq ConfirmRegistrationRequest
	if err := json.NewDecoder(req.Body).Decode(&confirmReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if confirmReq.Token == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyToken, Message: msgTokenRequired},
		})
	}

	resp, err := h.svc.ConfirmRegistration(req.Context(), confirmReq.Token)
	if err != nil {
		return h.handleRegistrationError(writer, req, err)
	}

	if resp.AccessToken != "" {
		setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// RequestPasswordReset handles password reset requests.
func (h *Handler) RequestPasswordReset(writer http.ResponseWriter, req *http.Request) error {
	if done, err := h.writeLocalLoginDisabled(writer, req); done {
		return err
	}

	var resetReq RequestPasswordResetRequest
	if err := json.NewDecoder(req.Body).Decode(&resetReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if resetReq.Email == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyEmail, Message: msgEmailRequired},
		})
	}

	resp, err := h.svc.RequestPasswordReset(req.Context(), resetReq, base.ExtractRemoteAddr(req))
	if err != nil {
		if errors.Is(err, ErrRateLimited) {
			return h.WriteError(writer, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
				"Too many password reset requests, please try again later")
		}

		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ResetPassword handles setting a new password with a reset token.
func (h *Handler) ResetPassword(writer http.ResponseWriter, req *http.Request) error {
	if done, err := h.writeLocalLoginDisabled(writer, req); done {
		return err
	}

	var resetReq ResetPasswordRequest
	if err := json.NewDecoder(req.Body).Decode(&resetReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if resetReq.Token == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyToken, Message: msgTokenRequired},
		})
	}

	if resetReq.Password == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldPassword, Message: msgPasswordRequired},
		})
	}

	resp, err := h.svc.ResetPassword(req.Context(), resetReq)
	if err != nil {
		return h.handlePasswordResetError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ChangePassword rotates the authenticated caller's password (or sets an
// initial one for an SSO-only account). Unlike ResetPassword it needs no
// emailed token — the session is the proof of identity, plus the current
// password when the account has one.
func (h *Handler) ChangePassword(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	if done, err := h.writeLocalLoginDisabled(writer, req); done {
		return err
	}

	var changeReq ChangePasswordRequest
	if err := json.NewDecoder(req.Body).Decode(&changeReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if changeReq.NewPassword == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "newPassword", Message: msgPasswordRequired},
		})
	}

	resp, err := h.svc.ChangePassword(req.Context(), claims.UserUID, claims.RefreshUID, changeReq)
	if err != nil {
		return h.handleChangePasswordError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

func (h *Handler) handleChangePasswordError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrReauthenticationRequired):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeReauthenticationRequired,
			"Sign in again to change your password", err)
	case errors.Is(err, ErrInvalidCurrentPassword):
		return h.WriteErrorErr(writer, request, http.StatusUnauthorized, base.ErrorCodeInvalidCurrentPassword,
			"Current password is incorrect", err)
	case errors.Is(err, ErrRateLimited):
		return h.WriteErrorErr(writer, request, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
			"Too many password change attempts, please try again later", err)
	case errors.Is(err, ErrUserNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeUserNotFound, "User not found", err)
	case errors.Is(err, ErrInvalidCredentials):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	case errors.Is(err, ErrInvalidEmail):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			"Must be a valid email address", err)
	case errors.Is(err, ErrFirstLoginEmailNotAllowed), errors.Is(err, ErrDefaultEmailRefused):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	case errors.Is(err, ErrEmailAlreadyTaken):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict,
			"This email address is already used by another account", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

func (h *Handler) handlePasswordResetError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrPasswordResetExpired):
		return h.WriteErrorErr(writer, request, http.StatusGone, base.ErrorCodePasswordResetExpired,
			"Reset link has expired or is invalid", err)
	case errors.Is(err, ErrDemoAccountNotResettable):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeDemoReadOnly,
			demoResetRefusedTitle, err)
	case errors.Is(err, ErrInvalidCredentials):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// demoResetRefusedTitle is the human message for a refused demo password reset.
const demoResetRefusedTitle = "The shared demo account's password cannot be reset"

// CreateOrg handles organization creation.
func (h *Handler) CreateOrg(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	var createReq CreateOrgRequest
	if err := json.NewDecoder(req.Body).Decode(&createReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	// Name is the only required field. `slug` is optional: omitted, CreateOrg
	// derives one from `slugBase` (a hint, e.g. a first name) or else the name
	// (spec 2026-09-05-01, spec 2026-09-07-01). A slug that IS supplied
	// still has to be valid and free — see the error switch below.
	if createReq.Name == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "name", Message: "Name is required"},
		})
	}

	authContext := Context{
		UserAgent:  req.Header.Get("User-Agent"),
		RemoteAddr: base.ExtractRemoteAddr(req),
	}

	resp, err := h.svc.CreateOrg(req.Context(), claims.UserUID, createReq, authContext)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidOrgSlug):
			return h.WriteErrorErr(writer, req, http.StatusUnprocessableEntity, base.ErrorCodeValidationError,
				"Slug must be 3-20 characters, lowercase alphanumeric with hyphens", err)
		case errors.Is(err, ErrOrgSlugTaken):
			return h.WriteErrorErr(writer, req, http.StatusConflict, base.ErrorCodeConflict,
				"Organization slug is already taken", err)
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	// Set access token cookie, matching every other login-shaped response
	// (Login, SwitchOrg, Verify2FA, …) — CreateOrg now mints a fresh session
	// too.
	setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)

	// Product analytics (spec 2026-08-02-08). No-op unless PostHog is
	// configured. Only the UUIDs travel — never the org name or slug.
	analytics.Capture(req.Context(), analytics.Event{
		Name:    analytics.EventOrgCreated,
		OrgUID:  resp.UID,
		UserUID: claims.UserUID,
	})

	return h.WriteJSON(writer, http.StatusCreated, resp)
}

// DeleteOrg handles DELETE /api/v1/orgs/:org. The route is owner-gated by
// middleware.RequireOrgOwner, so reaching this handler already proves the
// caller owns the org (or is a super admin); the body must additionally repeat
// the org slug as an explicit confirmation.
//
// It answers 200 with a login-shaped session payload rather than a bare 204:
// the caller's old token names an org that no longer resolves, so the response
// carries the replacement session (scoped to a remaining org, or org-less when
// there is none) and refreshes the access-token cookie with it. This mirrors
// the org-rename path below, which re-issues tokens for the same reason.
func (h *Handler) DeleteOrg(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	orgSlug := httpx.Param(req, fieldOrg)

	var delReq DeleteOrgRequest
	if err := json.NewDecoder(req.Body).Decode(&delReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	authContext := Context{
		UserAgent:  req.Header.Get("User-Agent"),
		RemoteAddr: base.ExtractRemoteAddr(req),
	}

	resp, err := h.svc.DeleteOrg(req.Context(), orgSlug, claims.UserUID, delReq, authContext)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrgSlugConfirmationMismatch):
			return h.WriteValidationError(writer, "Organization slug confirmation does not match",
				[]base.ValidationErrorField{
					{Name: "slug", Message: "Type the organization slug exactly to confirm deletion"},
				})
		case errors.Is(err, ErrOrganizationNotFound):
			return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound,
				"Organization not found")
		default:
			return h.WriteInternalError(writer, req, err)
		}
	}

	if resp == nil || resp.AccessToken == "" {
		// No replacement session could be minted. The deletion still happened,
		// so drop the cookie rather than leaving a token that now 404s.
		h.clearAuthCookie(writer, req)

		return h.WriteJSON(writer, http.StatusOK, &LoginResponse{})
	}

	setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// UpdateOrgProfile handles PATCH /api/v1/orgs/:org. The route is owner-gated by
// middleware.RequireOrgOwner (an admin gets the standard 403, not a hidden
// button), so this handler only validates and translates errors.
//
// On a slug rename the response carries a fresh org-scoped session, and the
// access-token cookie is refreshed with it — exactly like CreateOrg/SwitchOrg.
// Without that the dashboard's very next request, now addressed to the new
// slug, would 403 on the token-scope check.
func (h *Handler) UpdateOrgProfile(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	orgSlug := httpx.Param(req, fieldOrg)

	var profileReq UpdateOrgProfileRequest
	if err := json.NewDecoder(req.Body).Decode(&profileReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	authContext := Context{
		UserAgent:  req.Header.Get("User-Agent"),
		RemoteAddr: base.ExtractRemoteAddr(req),
	}

	resp, err := h.svc.UpdateOrgProfile(req.Context(), orgSlug, claims.UserUID, profileReq, authContext)
	if err != nil {
		return h.writeOrgProfileError(writer, req, err)
	}

	if resp.AccessToken != "" {
		setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// writeOrgProfileError maps the profile-update domain errors onto the standard
// error shape, reusing exactly the messages CreateOrg emits for the shared slug
// errors so the dashboard can render one validation string per field.
func (h *Handler) writeOrgProfileError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrInvalidOrgSlug):
		return h.WriteErrorErr(writer, request, http.StatusUnprocessableEntity, base.ErrorCodeValidationError,
			"Slug must be 3-20 characters, lowercase alphanumeric with hyphens", err)
	case errors.Is(err, ErrOrgSlugTaken):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict,
			"Organization slug is already taken", err)
	case errors.Is(err, ErrInvalidOrgName):
		return h.WriteErrorErr(writer, request, http.StatusUnprocessableEntity, base.ErrorCodeValidationError,
			"Name must be between 1 and 100 characters", err)
	case errors.Is(err, ErrInvalidLogoURL):
		return h.WriteErrorErr(writer, request, http.StatusUnprocessableEntity, base.ErrorCodeValidationError,
			"Logo URL must be an absolute http(s) URL", err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound,
			"Organization not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// CreateInvitation handles invitation creation.
func (h *Handler) CreateInvitation(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	// Admin check
	if !claims.HasOrgRole(models.MemberRoleAdmin) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Admin access required")
	}

	orgSlug := httpx.Param(req, "org")

	var inviteReq InviteRequest
	if err := json.NewDecoder(req.Body).Decode(&inviteReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if inviteReq.Email == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyEmail, Message: msgEmailRequired},
		})
	}

	if inviteReq.Role == "" {
		inviteReq.Role = roleUser
	}

	if inviteReq.ExpiresIn == "" {
		inviteReq.ExpiresIn = durationLabel24
	}

	if inviteReq.App == "" {
		inviteReq.App = appNameDash0
	}

	resp, err := h.svc.CreateInvitation(req.Context(), orgSlug, claims.UserUID, inviteReq)
	if err != nil {
		return h.handleInvitationError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusCreated, resp)
}

// ListInvitations lists pending invitations for an organization.
func (h *Handler) ListInvitations(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	if !claims.HasOrgRole(models.MemberRoleAdmin) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Admin access required")
	}

	orgSlug := httpx.Param(req, "org")

	resp, err := h.svc.ListInvitations(req.Context(), orgSlug)
	if err != nil {
		return h.handleInvitationError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// RevokeInvitation revokes a pending invitation.
func (h *Handler) RevokeInvitation(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	if !claims.HasOrgRole(models.MemberRoleAdmin) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Admin access required")
	}

	orgSlug := httpx.Param(req, "org")
	invitationUID := httpx.Param(req, "uid")

	err := h.svc.RevokeInvitation(req.Context(), orgSlug, invitationUID)
	if err != nil {
		return h.handleInvitationError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// GetInviteInfo returns public info about an invitation (no auth required).
func (h *Handler) GetInviteInfo(writer http.ResponseWriter, req *http.Request) error {
	token := httpx.Param(req, "token")
	if token == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyToken, Message: msgTokenRequired},
		})
	}

	resp, err := h.svc.GetInviteInfo(req.Context(), token)
	if err != nil {
		return h.handleInvitationError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// AcceptInvite accepts an invitation. Anonymous for a new invitee; an existing
// account must be signed in as itself (spec 2026-10-16-06).
func (h *Handler) AcceptInvite(writer http.ResponseWriter, req *http.Request) error {
	var acceptReq AcceptInviteRequest
	if err := json.NewDecoder(req.Body).Decode(&acceptReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if acceptReq.Token == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyToken, Message: msgTokenRequired},
		})
	}

	// The route is optionally authenticated (AuthIfPresented): claims are
	// present only when the caller presented a valid credential.
	callerUID := ""
	if claims, ok := getClaimsFromContext(req); ok {
		callerUID = claims.UserUID
	}

	resp, err := h.svc.AcceptInvite(req.Context(), acceptReq, callerUID)
	if err != nil {
		return h.handleInvitationError(writer, req, err)
	}

	if resp.AccessToken != "" {
		setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// GetOrgSettings returns organization settings.
func (h *Handler) GetOrgSettings(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	if !claims.HasOrgRole(models.MemberRoleAdmin) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Admin access required")
	}

	orgSlug := httpx.Param(req, "org")

	resp, err := h.svc.GetOrgSettings(req.Context(), orgSlug)
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// UpdateOrgSettings updates organization settings.
func (h *Handler) UpdateOrgSettings(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	if !claims.HasOrgRole(models.MemberRoleAdmin) {
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeForbidden, "Admin access required")
	}

	orgSlug := httpx.Param(req, "org")

	var updateReq UpdateOrgSettingsRequest
	if err := json.NewDecoder(req.Body).Decode(&updateReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	// The audit retention is the one owner-only field (spec 2026-12-16-32):
	// the length of the trail that records the admins sits one level up. A
	// request carrying it from a non-owner changes nothing at all.
	if updateReq.AuditRetentionDays != nil && !claims.HasOrgRole(models.MemberRoleOwner) {
		return h.WriteErrorErr(writer, req, http.StatusForbidden, base.ErrorCodeForbidden,
			ErrAuditRetentionOwnerOnly.Error(), ErrAuditRetentionOwnerOnly)
	}

	resp, err := h.svc.UpdateOrgSettings(req.Context(), orgSlug, updateReq)
	if err != nil {
		return h.writeUpdateOrgSettingsError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// writeUpdateOrgSettingsError maps an UpdateOrgSettings failure to its
// response.
func (h *Handler) writeUpdateOrgSettingsError(writer http.ResponseWriter, req *http.Request, err error) error {
	if errors.Is(err, ErrInvalidAutoJoinRegex) {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest,
			base.ErrorCodeInvalidAutoJoinRegex,
			err.Error(), err,
		)
	}

	if errors.Is(err, ErrOrganizationNotFound) {
		return h.WriteErrorErr(
			writer, req, http.StatusNotFound,
			base.ErrorCodeOrganizationNotFound,
			"Organization not found", err,
		)
	}

	if errors.Is(err, ErrTwoFactorRequiredForActor) {
		return h.WriteErrorErr(writer, req, http.StatusConflict,
			base.ErrorCodeTwoFactorRequiredForActor, err.Error(), err)
	}

	if errors.Is(err, ErrTwoFactorEnforcedByServer) {
		return h.WriteErrorErr(writer, req, http.StatusConflict,
			base.ErrorCodeTwoFactorEnforcedByServer, err.Error(), err)
	}

	if errors.Is(err, ErrInvalidEscalationPolicy) {
		return h.WriteErrorErr(
			writer, req, http.StatusBadRequest,
			base.ErrorCodeValidationError,
			"Escalation policy not found in this organization", err,
		)
	}

	if errors.Is(err, sealing.ErrInvalidMode) {
		return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
			Title: "Invalid browser sealing mode",
			Code:  string(base.ErrorCodeValidationError),
			Fields: []base.ValidationErrorField{
				{Name: "browserSealingMode", Message: err.Error()},
			},
		})
	}

	if errors.Is(err, ErrInvalidAuditRetention) {
		return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
			Title: "Invalid audit log retention",
			Code:  string(base.ErrorCodeValidationError),
			Fields: []base.ValidationErrorField{
				{Name: "auditRetentionDays", Message: err.Error()},
			},
		})
	}

	if errors.Is(err, ErrInvalidReminderInterval) {
		return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
			Title: "Invalid reminder interval",
			Code:  string(base.ErrorCodeValidationError),
			Fields: []base.ValidationErrorField{
				{Name: "reminderIntervalSeconds", Message: err.Error()},
			},
		})
	}

	if errors.Is(err, securityheaders.ErrInvalidEmbedOrigin) ||
		errors.Is(err, securityheaders.ErrTooManyEmbedOrigins) {
		// 400, like this endpoint's other refusals and its OpenAPI
		// contract, with the field-level shape of a validation error so
		// the dashboard can show the reason next to the field.
		return h.WriteJSON(writer, http.StatusBadRequest, base.ValidationError{
			Title: "Invalid status page embed origins",
			Code:  string(base.ErrorCodeValidationError),
			Fields: []base.ValidationErrorField{
				{Name: "statusPageAllowedEmbedOrigins", Message: err.Error()},
			},
		})
	}

	return h.WriteInternalError(writer, req, err)
}

// handleRegistrationError handles errors from registration endpoints.
func (h *Handler) handleRegistrationError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrInvalidEmail):
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyEmail, Message: msgInvalidEmail},
		})
	case errors.Is(err, ErrRegistrationDisabled):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeRegistrationDisabled,
			"Registration is not enabled", err)
	case errors.Is(err, ErrEmailNotAllowed):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeEmailNotAllowed,
			"Email does not match the allowed pattern", err)
	case errors.Is(err, ErrEmailAlreadyTaken):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict,
			"Email is already registered", err)
	case errors.Is(err, ErrRegistrationExpired):
		return h.WriteErrorErr(writer, request, http.StatusGone, base.ErrorCodeRegistrationExpired,
			"Registration link has expired or is invalid", err)
	case errors.Is(err, ErrInvalidCredentials):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	case errors.Is(err, ErrRegistrationTooSoon):
		writer.Header().Set("Retry-After", strconv.Itoa(int(registrationIPRateWindow.Seconds())))

		return h.WriteErrorErr(writer, request, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
			"A sign-up from your network was sent less than a minute ago. Wait a minute, then try again.", err)
	case errors.Is(err, ErrTooManyPendingRegistrations):
		return h.WriteErrorErr(writer, request, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
			"Too many sign-ups from your network are waiting for email confirmation. "+
				"Confirm one of them, or try again tomorrow.", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// handleInvitationError handles errors from invitation endpoints.
func (h *Handler) handleInvitationError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrLocalLoginDisabled):
		return h.WriteError(writer, http.StatusForbidden, base.ErrorCodeLocalLoginDisabled, localLoginDisabledMessage)
	case errors.Is(err, ErrInvalidEmail):
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: keyEmail, Message: msgInvalidEmail},
		})
	case errors.Is(err, ErrInvitationNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeInvitationNotFound,
			"Invitation not found", err)
	case errors.Is(err, ErrInvitationExpired):
		return h.WriteErrorErr(writer, request, http.StatusGone, base.ErrorCodeInvitationExpired,
			"Invitation has expired", err)
	case errors.Is(err, ErrOrganizationNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeOrganizationNotFound,
			"Organization not found", err)
	case errors.Is(err, ErrInvalidExpiresIn):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	case errors.Is(err, ErrTooManyInvitations):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeTooManyInvitations,
			"This organization has too many pending invitations. Revoke some, or wait for them to expire.", err)
	case errors.Is(err, ErrInvalidApp):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	case errors.Is(err, entitlements.ErrEntitlementExceeded):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeEntitlementExceeded,
			"This organization has reached its user limit", err)
	case errors.Is(err, ErrInvalidCredentials):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeValidationError,
			err.Error(), err)
	case errors.Is(err, ErrInviteLoginRequired):
		return h.WriteErrorErr(writer, request, http.StatusUnauthorized, base.ErrorCodeInviteLoginRequired,
			"An account already exists for this email. Sign in to accept the invitation.", err)
	case errors.Is(err, ErrInviteEmailMismatch):
		return h.WriteErrorErr(writer, request, http.StatusForbidden, base.ErrorCodeInviteEmailMismatch,
			"This invitation is addressed to another account", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// Setup2FA initiates TOTP 2FA setup for the authenticated user.
func (h *Handler) Setup2FA(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	// The body is optional: an account without a password sends none.
	var setupReq Setup2FARequest
	if err := json.NewDecoder(req.Body).Decode(&setupReq); err != nil && !errors.Is(err, io.EOF) {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	resp, err := h.svc.Setup2FA(req.Context(), claims.UserUID, setupReq)
	if err != nil {
		if handled, writeErr := WriteReauthError(&h.HandlerBase, writer, req, err); handled {
			return writeErr
		}

		return h.handle2FAError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// Confirm2FA validates the TOTP code and enables 2FA, returning recovery codes.
func (h *Handler) Confirm2FA(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	var confirmReq Confirm2FARequest
	if err := json.NewDecoder(req.Body).Decode(&confirmReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if confirmReq.Code == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldCode, Message: msgCodeRequired},
		})
	}

	resp, err := h.svc.Confirm2FA(req.Context(), claims.UserUID, confirmReq)
	if err != nil {
		return h.handle2FAError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// Verify2FA validates a TOTP code during login using a temporary token.
func (h *Handler) Verify2FA(writer http.ResponseWriter, req *http.Request) error {
	tempToken := extractBearerToken(req)
	if tempToken == "" {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Temporary token required")
	}

	var verifyReq Verify2FARequest
	if err := json.NewDecoder(req.Body).Decode(&verifyReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if verifyReq.Code == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldCode, Message: msgCodeRequired},
		})
	}

	authContext := Context{
		UserAgent:  req.Header.Get("User-Agent"),
		RemoteAddr: base.ExtractRemoteAddr(req),
	}

	resp, err := h.svc.Verify2FA(req.Context(), tempToken, verifyReq.Code, authContext)
	if err != nil {
		return h.handle2FAError(writer, req, err)
	}

	setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// Recovery2FA uses a recovery code during login to complete authentication.
func (h *Handler) Recovery2FA(writer http.ResponseWriter, req *http.Request) error {
	tempToken := extractBearerToken(req)
	if tempToken == "" {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Temporary token required")
	}

	var recoveryReq Recovery2FARequest
	if err := json.NewDecoder(req.Body).Decode(&recoveryReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if recoveryReq.RecoveryCode == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: "recoveryCode", Message: "Recovery code is required"},
		})
	}

	authContext := Context{
		UserAgent:  req.Header.Get("User-Agent"),
		RemoteAddr: base.ExtractRemoteAddr(req),
	}

	resp, err := h.svc.Recovery2FA(req.Context(), tempToken, recoveryReq.RecoveryCode, authContext)
	if err != nil {
		return h.handle2FAError(writer, req, err)
	}

	setAccessTokenCookie(writer, req, resp.AccessToken, resp.ExpiresIn)

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// Disable2FA disables 2FA for the authenticated user.
func (h *Handler) Disable2FA(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	var disableReq Disable2FARequest
	if err := json.NewDecoder(req.Body).Decode(&disableReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	if disableReq.Code == "" {
		return h.WriteValidationError(writer, "Validation error", []base.ValidationErrorField{
			{Name: fieldCode, Message: msgCodeRequired},
		})
	}

	if err := h.svc.Disable2FA(req.Context(), claims.UserUID, disableReq.Code); err != nil {
		return h.handle2FAError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]string{"message": "2FA disabled successfully"})
}

// handle2FAError handles errors from 2FA endpoints.
func (h *Handler) handle2FAError(writer http.ResponseWriter, request *http.Request, err error) error {
	switch {
	case errors.Is(err, ErrTOTPSecretUnreadable):
		// A sealed seed the server cannot open: a server-side fault (missing
		// or wrong master key, corrupt envelope), not a wrong code — never
		// answer 401 for it.
		return h.WriteErrorErr(writer, request, http.StatusInternalServerError, base.ErrorCodeInternalError,
			"Stored 2FA secret cannot be decrypted; check the server's master key configuration", err)
	case errors.Is(err, ErrRateLimited):
		return h.WriteErrorErr(writer, request, http.StatusTooManyRequests, base.ErrorCodeRateLimited,
			"Too many verification attempts, please try again later", err)
	case errors.Is(err, ErrInvalid2FACode):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeInvalid2FACode, "Invalid 2FA code", err)
	case errors.Is(err, ErrInvalidRecoveryCode):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeInvalidRecoveryCode, "Invalid recovery code", err)
	case errors.Is(err, ErrTwoFAAlreadyEnabled):
		return h.WriteErrorErr(writer, request, http.StatusConflict, base.ErrorCodeConflict, "2FA is already enabled", err)
	case errors.Is(err, ErrInvalidSetupToken):
		return h.WriteErrorErr(writer, request, http.StatusBadRequest, base.ErrorCodeInvalidSetupToken,
			"2FA setup expired, start it again", err)
	case errors.Is(err, ErrTwoFANotEnabled):
		return h.WriteErrorErr(
			writer, request, http.StatusBadRequest, base.ErrorCodeValidationError, "2FA is not enabled", err)
	case errors.Is(err, ErrInvalidToken), errors.Is(err, ErrTokenExpired):
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeInvalidToken, "Invalid or expired token", err)
	case errors.Is(err, ErrUserNotFound):
		return h.WriteErrorErr(writer, request, http.StatusNotFound, base.ErrorCodeUserNotFound, "User not found", err)
	case errors.Is(err, ErrOrganizationNotFound):
		// completeLoginAfter2FA can hit this when the temp token's org no
		// longer resolves (deleted/renamed between the 2FA challenge and its
		// completion) — a real client-facing condition, not a server fault.
		return h.WriteErrorErr(
			writer, request, http.StatusUnauthorized, base.ErrorCodeOrganizationNotFound, "Organization not found", err)
	default:
		return h.WriteInternalError(writer, request, err)
	}
}

// extractBearerToken extracts the Bearer token from the Authorization header.
func extractBearerToken(req *http.Request) string {
	authHeader := req.Header.Get("Authorization")

	const prefix = "Bearer "
	if len(authHeader) > len(prefix) && strings.EqualFold(authHeader[:len(prefix)], prefix) {
		return authHeader[len(prefix):]
	}

	return ""
}

// DeleteMe handles DELETE /api/v1/auth/me: the caller deletes their own
// account (GDPR art. 17). The body re-types the account's email to confirm.
func (h *Handler) DeleteMe(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	var delReq DeleteAccountRequest
	if err := json.NewDecoder(req.Body).Decode(&delReq); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	err := h.svc.DeleteAccount(req.Context(), claims.UserUID, delReq)
	if err != nil {
		var soleOwner *SoleOwnerError

		switch {
		case errors.Is(err, ErrAccountEmailConfirmationMismatch):
			return h.WriteValidationError(writer, "Email confirmation does not match",
				[]base.ValidationErrorField{
					{Name: "email", Message: "Type the account's email exactly to confirm deletion"},
				})
		case errors.As(err, &soleOwner):
			return h.WriteErrorErr(writer, req, http.StatusConflict, base.ErrorCodeConflict,
				"You are the only owner of: "+strings.Join(soleOwner.OrgSlugs, ", ")+
					". Delete these organizations or make someone else owner first.", err)
		default:
			return h.handleUserInfoError(writer, req, err)
		}
	}

	h.clearAuthCookie(writer, req)
	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// ExportMe handles GET /api/v1/auth/me/export: the caller's personal data as
// JSON (GDPR art. 15 and 20), served as a file download.
func (h *Handler) ExportMe(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := getClaimsFromContext(req)
	if !ok {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, "Authentication required")
	}

	export, err := h.svc.ExportAccount(req.Context(), claims.UserUID)
	if err != nil {
		return h.handleUserInfoError(writer, req, err)
	}

	writer.Header().Set("Content-Disposition", `attachment; filename="solidping-account.json"`)
	writer.Header().Set("Cache-Control", "no-store")

	return h.WriteJSON(writer, http.StatusOK, export)
}
