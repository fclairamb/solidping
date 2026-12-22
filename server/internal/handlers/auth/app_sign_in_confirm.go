package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/fclairamb/solidping/server/internal/authhandoff"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// Confirmation of a sign-in started by a mobile app (spec 2026-12-22-01).
//
// The provider callback parks the session and sends the browser to a dashboard
// page. The handoff code is only issued when the user taps Continue there. The
// entry is opened by a cookie, so only the browser that signed in can answer;
// the page names the entry it shows, so an answer given on one page can never
// apply to a sign-in another app started in the meantime.

const (
	// appSignInConfirmPath is the dashboard's confirmation page.
	appSignInConfirmPath = config.DashboardBasePath + "/auth/app/confirm"

	// appSignInCookie holds the secret of the pending sign-in. It is not a
	// session: only the endpoints under appSignInCookiePath receive or read it.
	appSignInCookie     = "app_sign_in"
	appSignInCookiePath = "/api/v1/auth/app-sign-in"

	// appSignInRequestParam names the pending sign-in (authhandoff.PendingID).
	appSignInRequestParam = "requestId"

	appSignInInvalidTitle = "Sign-in request invalid, expired or already answered"
)

// AppSignInResponse is what the confirmation page shows.
type AppSignInResponse struct {
	// Email of the account being signed in; empty for an account without one.
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

// AppSignInDecisionRequest is the body of the confirm and cancel endpoints.
type AppSignInDecisionRequest struct {
	RequestID string `json:"requestId"`
}

// AppSignInDecisionResponse says where the page sends the browser: the app.
type AppSignInDecisionResponse struct {
	RedirectURL string `json:"redirectUrl"`
}

// parkAppSignIn stores session until the user confirms it and redirects the
// browser to the confirmation page.
//
// The refresh token already exists: its lifetime is cut to the entry's, so an
// abandoned sign-in leaves nothing usable behind. Continue gives it back.
func parkAppSignIn(
	writer http.ResponseWriter, req *http.Request, dbService db.Service,
	baseURL, redirectURI string, session *authhandoff.Session,
) error {
	ctx := req.Context()
	expiresAt := time.Now().Add(authhandoff.PendingTTL)
	pending := &authhandoff.Pending{Session: session, RedirectURI: redirectURI}

	if session.RefreshToken != "" {
		token, err := dbService.GetUserTokenByToken(ctx, session.RefreshToken)
		if err != nil {
			return fmt.Errorf("load the session of an app sign-in: %w", err)
		}

		pending.RefreshExpiresAt = token.ExpiresAt

		if err := dbService.UpdateUserToken(ctx, token.UID, models.UserTokenUpdate{ExpiresAt: &expiresAt}); err != nil {
			return fmt.Errorf("shorten the session of an app sign-in: %w", err)
		}
	}

	secret, err := authhandoff.IssuePending(ctx, dbService, pending, expiresAt)
	if err != nil {
		return fmt.Errorf("store app sign-in: %w", err)
	}

	setAppSignInCookie(writer, req, secret, int(authhandoff.PendingTTL.Seconds()))

	query := url.Values{appSignInRequestParam: {authhandoff.PendingID(secret)}}
	http.Redirect(writer, req, baseURL+appSignInConfirmPath+"?"+query.Encode(), http.StatusFound)

	return nil
}

// setAppSignInCookie sets the pending sign-in cookie; a negative maxAge
// clears it. Secure is dynamic for the reason given on httpx.IsTLS.
func setAppSignInCookie(writer http.ResponseWriter, req *http.Request, secret string, maxAge int) {
	http.SetCookie(writer, &http.Cookie{
		Name:     appSignInCookie,
		Value:    secret,
		Path:     appSignInCookiePath,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   httpx.IsTLS(req),
		SameSite: http.SameSiteLaxMode,
	})
}

// opensAppSignIn reports whether secret opens the entry the page shows. A
// mismatch touches nothing: the cookie belongs to another pending sign-in.
func opensAppSignIn(secret, requestID string) bool {
	return subtle.ConstantTimeCompare([]byte(authhandoff.PendingID(secret)), []byte(requestID)) == 1
}

// AppSignIn describes the pending sign-in for the confirmation page. Every
// unusable one yields authhandoff.ErrInvalidCode.
func (s *Service) AppSignIn(ctx context.Context, secret, requestID string) (*AppSignInResponse, error) {
	if !opensAppSignIn(secret, requestID) {
		return nil, authhandoff.ErrInvalidCode
	}

	pending, err := authhandoff.PeekPending(ctx, s.db, secret)
	if err != nil {
		return nil, err
	}

	user, err := s.db.GetUser(ctx, pending.Session.UserUID)
	if err != nil {
		return nil, invalidIfNoRows(err)
	}

	return &AppSignInResponse{Email: user.Email, Name: user.Name}, nil
}

// ConfirmAppSignIn consumes the pending sign-in, issues its handoff code and
// returns the app redirect that carries it.
func (s *Service) ConfirmAppSignIn(ctx context.Context, secret, requestID string) (string, error) {
	pending, err := s.redeemAppSignIn(ctx, secret, requestID)
	if err != nil {
		return "", err
	}

	session := pending.Session

	// The code comes before the refresh token's real lifetime: if anything fails
	// on the way, what is left still expires on its own.
	code, err := authhandoff.Issue(ctx, s.db, session)
	if err != nil {
		return "", fmt.Errorf("issue handoff code: %w", err)
	}

	if session.RefreshToken != "" {
		// Signed out everywhere in the meantime: there is no session to hand over.
		token, err := s.db.GetUserTokenByToken(ctx, session.RefreshToken)
		if err != nil {
			return "", invalidIfNoRows(err)
		}

		update := models.UserTokenUpdate{ExpiresAt: pending.RefreshExpiresAt}
		if err := s.db.UpdateUserToken(ctx, token.UID, update); err != nil {
			return "", fmt.Errorf("restore the session of an app sign-in: %w", err)
		}
	}

	params := map[string]string{"code": code}
	if session.MembershipPending != "" {
		params[pendingMembershipParam] = session.MembershipPending
	}

	return deviceRedirectTarget(pending.RedirectURI, params), nil
}

// CancelAppSignIn consumes the pending sign-in, revokes the session it held
// and returns the app redirect that reports the refusal.
func (s *Service) CancelAppSignIn(ctx context.Context, secret, requestID string) (string, error) {
	pending, err := s.redeemAppSignIn(ctx, secret, requestID)
	if err != nil {
		return "", err
	}

	if pending.Session.RefreshToken != "" {
		if err := s.Logout(ctx, pending.Session.RefreshToken); err != nil {
			return "", fmt.Errorf("revoke the session of an app sign-in: %w", err)
		}
	}

	return deviceRedirectTarget(pending.RedirectURI, map[string]string{"error": "access_denied"}), nil
}

func (s *Service) redeemAppSignIn(ctx context.Context, secret, requestID string) (*authhandoff.Pending, error) {
	if !opensAppSignIn(secret, requestID) {
		return nil, authhandoff.ErrInvalidCode
	}

	return authhandoff.RedeemPending(ctx, s.db, secret)
}

// invalidIfNoRows turns a vanished row into the one answer of an unusable
// sign-in.
func invalidIfNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return authhandoff.ErrInvalidCode
	}

	return err
}

// appSignInSecret is the pending sign-in secret of this browser, or "".
func appSignInSecret(req *http.Request) string {
	cookie, err := req.Cookie(appSignInCookie)
	if err != nil {
		return ""
	}

	return cookie.Value
}

// GetAppSignIn describes the sign-in waiting for this browser's confirmation.
//
// GET /api/v1/auth/app-sign-in?requestId=...
func (h *Handler) GetAppSignIn(writer http.ResponseWriter, req *http.Request) error {
	resp, err := h.svc.AppSignIn(req.Context(), appSignInSecret(req), req.URL.Query().Get(appSignInRequestParam))
	if err != nil {
		return h.writeAppSignInError(writer, req, err)
	}

	writer.Header().Set("Cache-Control", "no-store")

	return h.WriteJSON(writer, http.StatusOK, resp)
}

// ConfirmAppSignIn is the user's Continue.
//
// POST /api/v1/auth/app-sign-in/confirm  body: {"requestId": "..."}.
func (h *Handler) ConfirmAppSignIn(writer http.ResponseWriter, req *http.Request) error {
	return h.decideAppSignIn(writer, req, h.svc.ConfirmAppSignIn)
}

// CancelAppSignIn is the user's Cancel.
//
// POST /api/v1/auth/app-sign-in/cancel  body: {"requestId": "..."}.
func (h *Handler) CancelAppSignIn(writer http.ResponseWriter, req *http.Request) error {
	return h.decideAppSignIn(writer, req, h.svc.CancelAppSignIn)
}

func (h *Handler) decideAppSignIn(
	writer http.ResponseWriter, req *http.Request,
	decide func(ctx context.Context, secret, requestID string) (string, error),
) error {
	var body AppSignInDecisionRequest

	if err := json.NewDecoder(io.LimitReader(req.Body, maxHandoffExchangeBody)).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: fieldBody, Message: msgInvalidJSON},
		})
	}

	redirectURL, err := decide(req.Context(), appSignInSecret(req), body.RequestID)
	if err != nil {
		return h.writeAppSignInError(writer, req, err)
	}

	setAppSignInCookie(writer, req, "", -1)
	// The redirect carries a live code: never let an intermediary keep it.
	writer.Header().Set("Cache-Control", "no-store")

	return h.WriteJSON(writer, http.StatusOK, AppSignInDecisionResponse{RedirectURL: redirectURL})
}

// writeAppSignInError gives every unusable sign-in the same answer.
func (h *Handler) writeAppSignInError(writer http.ResponseWriter, req *http.Request, err error) error {
	if errors.Is(err, authhandoff.ErrInvalidCode) {
		return h.WriteError(writer, http.StatusUnauthorized, base.ErrorCodeUnauthorized, appSignInInvalidTitle)
	}

	return h.WriteInternalError(writer, req, err)
}
