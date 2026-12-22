package auth

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
)

// dashboardLoginPath is the login page without an org: the dashboard picks the
// org the browser visited last.
const dashboardLoginPath = config.DashboardBasePath + "/login"

// Outcomes of a provider callback that carries no authorization code. The
// dashboard translates these codes (web/dash0 lib/oauth-error.ts).
const (
	// oauthCodeAccessDenied is RFC 6749's code for a user who refused.
	oauthCodeAccessDenied = "access_denied"
	oauthDescAccessDenied = "Sign-in was canceled"
	// oauthCodeProviderError covers every other error a provider reports. The
	// provider's own code goes to the log.
	oauthCodeProviderError = "PROVIDER_ERROR"
	oauthDescProviderError = "The sign-in provider reported an error, please try again"
	// oauthCodeInvalidRequest is a callback without its parameters.
	oauthCodeInvalidRequest = "INVALID_REQUEST"
	oauthDescInvalidRequest = "Missing code or state parameter"
)

// isUnusableCallback reports whether an OAuth callback cannot be processed:
// the provider reports an error, or a parameter is missing.
func isUnusableCallback(req *http.Request) bool {
	query := req.URL.Query()

	return query.Get("error") != "" || query.Get(fieldCode) == "" || query.Get(keyState) == ""
}

// redirectUnusableCallback answers a callback isUnusableCallback refused: back
// to the login page the sign-in started from, with the reason.
//
// The org and the return path are read from the state, only once validate (the
// provider's ValidateOAuthState) has accepted and consumed it. Without a valid
// state the login page carries the error alone.
func redirectUnusableCallback(
	writer http.ResponseWriter, req *http.Request, provider string,
	validate func(ctx context.Context, stateParam string) (*OAuthState, error),
) error {
	query := req.URL.Query()

	code, description := oauthCodeInvalidRequest, oauthDescInvalidRequest

	if providerError := query.Get("error"); providerError != "" {
		code, description = oauthCodeProviderError, oauthDescProviderError
		if providerError == oauthCodeAccessDenied {
			code, description = oauthCodeAccessDenied, oauthDescAccessDenied
		}

		slog.InfoContext(req.Context(), "Sign-in refused at the provider", "provider", provider,
			"error", truncateForLog(providerError),
			"error_description", truncateForLog(query.Get("error_description")))
	}

	stateParam := query.Get(keyState)
	if stateParam == "" {
		return redirectLoginError(writer, req, code, description)
	}

	state, err := validate(req.Context(), stateParam)
	if err != nil {
		// Expected for an expired state: the refusal is still worth showing.
		return redirectLoginError(writer, req, code, description)
	}

	returnTo := sanitizePostLoginRedirect(req.Context(), state.RedirectURI, state.OrgSlug)

	return redirectToSignIn(writer, req, returnTo, state.OrgSlug, code, description)
}

// redirectToSignIn sends the browser back to where the sign-in started, with
// the reason it did not complete. returnTo must already have gone through
// sanitizePostLoginRedirect.
func redirectToSignIn(
	writer http.ResponseWriter, req *http.Request, returnTo, orgSlug, code, description string,
) error {
	redirectWithOAuthError(writer, req, signInPage(returnTo, orgSlug), code, description)

	return nil
}

// signInPage is the page a sign-in that would have landed on returnTo is
// retried from: the login page of orgSlug, keeping returnTo. Three
// destinations show the error themselves and are returned as they are: the
// mobile apps' redirect, the invitation page, and a login page (the MCP
// consent flow wraps its own returnTo in one).
func signInPage(returnTo, orgSlug string) string {
	path := returnTo
	if end := strings.IndexAny(returnTo, "?#"); end != -1 {
		path = returnTo[:end]
	}

	_, isApp := parseAppSignIn(returnTo)
	if isApp || strings.HasPrefix(path, config.DashboardBasePath+"/invite/") || isLoginPage(path) {
		return returnTo
	}

	loginPage := dashboardLoginPath
	if orgSlug != "" {
		loginPage = defaultPostLoginRedirect(orgSlug) + "/login"
	}

	// The default destination is where a login without returnTo lands anyway.
	if returnTo == "/" || returnTo == defaultPostLoginRedirect(orgSlug) {
		return loginPage
	}

	return loginPage + "?" + url.Values{"returnTo": {returnTo}}.Encode()
}

// isLoginPage reports whether path is the dashboard's login page, with or
// without an org.
func isLoginPage(path string) bool {
	if path == dashboardLoginPath {
		return true
	}

	rest, inOrg := strings.CutPrefix(path, config.DashboardBasePath+"/orgs/")
	org, page, _ := strings.Cut(rest, "/")

	return inOrg && org != "" && page == "login"
}

// existingLoginOrg is the org named by the login link of an org-less provider
// (Discord, Slack), or "" when it names none that exists. It only picks the
// login page a canceled sign-in returns to: the callback resolves the org to
// sign in to by itself.
func existingLoginOrg(req *http.Request, dbService db.Service) string {
	orgSlug := req.URL.Query().Get(fieldOrg)
	if orgSlug == "" {
		return ""
	}

	if _, err := dbService.GetOrganizationBySlug(req.Context(), orgSlug); err != nil {
		return ""
	}

	return orgSlug
}

// truncateForLog bounds a value taken from a public URL before it is logged.
func truncateForLog(value string) string {
	if len(value) > rejectedRedirectLogLen {
		return value[:rejectedRedirectLogLen] + "…"
	}

	return value
}
