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
// callback then sends the handoff code to the redirect registered for that
// client instead of the dashboard, and the app trades it, with its verifier,
// from its own web view. The redirect is never read from the request, and a
// code is worthless without the verifier: a link an attacker prepared delivers
// nothing to the attacker.

// appSignInPath is the in-app path that asks for the app redirect.
const appSignInPath = config.DashboardBasePath + "/auth/app"

// appSignInRedirects maps a client to where its app receives the code.
//
// Android uses a verified App Link: only the app signed with the key listed in
// solidping.io's assetlinks.json receives it, whichever server signs in. The
// path is a dashboard page, for a phone where the link opens in the browser.
// iOS hands its custom scheme to the sign-in window that the app opened.
//
//nolint:gochecknoglobals // Effectively a constant table.
var appSignInRedirects = map[string]string{
	"android": "https://solidping.io" + appSignInPath,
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
