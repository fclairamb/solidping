package auth

import (
	"encoding/base64"
	"net/url"

	"github.com/fclairamb/solidping/server/internal/config"
)

// Federated sign-in of the mobile apps.
//
// The apps show the dashboard in a web view, where Google refuses to sign
// anyone in. They open the provider login in the system browser instead, with
// a redirect_uri that is this in-app path:
//
//	/d/auth/app?client=android&challenge=<base64url SHA-256 of a verifier>
//
// It rides the OAuth state like any other same-origin redirect_uri. The
// callback then parks the session and asks the user, on a dashboard page,
// whether to sign in to the app (app_sign_in_confirm.go). Only then does the
// handoff code go to the redirect registered for that client, and the app
// trades it, with its verifier, from its own web view.
//
// Two different attacks, two protections:
//
//   - another app intercepts the code of a sign-in our app started: PKCE. It
//     has no verifier, so the code is worthless to it.
//   - another app starts the sign-in itself, with a challenge of its own. PKCE
//     passes, since it only binds the code to whoever started the login, and
//     the client name proves nothing (RFC 8252, section 8.6). The confirmation
//     is what stops this one.

// appSignInPath is the in-app path that asks for the app redirect.
const appSignInPath = config.DashboardBasePath + "/auth/app"

// appSignInRedirects maps a client to where its app receives the code.
//
// Both use the app's custom scheme (RFC 8252, section 7.1), which works whatever
// server signs in and whatever key signed the app. Nobody owns a custom scheme:
// another app can claim it and receive the code. The redirect is never read from
// the request.
//
//nolint:gochecknoglobals // Effectively a constant table.
var appSignInRedirects = map[string]string{
	"android": "io.solidping.app://auth",
	"ios":     "io.solidping.app://auth",
}

// appSignIn is a federated login started by a mobile app.
type appSignIn struct {
	redirectURI string
	challenge   string
}

// parseAppSignIn returns the app sign-in a post-login redirect asks for, or
// false when it is an ordinary dashboard path, names an unknown client, or
// carries no valid S256 challenge.
func parseAppSignIn(returnTo string) (appSignIn, bool) {
	parsed, err := url.Parse(returnTo)
	if err != nil || parsed.Path != appSignInPath {
		return appSignIn{}, false
	}

	query := parsed.Query()
	challenge := query.Get("challenge")

	redirectURI, known := appSignInRedirects[query.Get("client")]
	if !known || len(challenge) != deviceCodeChallengeLength {
		return appSignIn{}, false
	}

	if _, err := base64.RawURLEncoding.DecodeString(challenge); err != nil {
		return appSignIn{}, false
	}

	return appSignIn{redirectURI: redirectURI, challenge: challenge}, true
}
