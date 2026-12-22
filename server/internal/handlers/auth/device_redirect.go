package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Redirect mode of the device authorization flow (spec 2026-12-18-01).
//
// A first-party app that can receive a redirect only it can read (the browser
// extension: chrome.identity.launchWebAuthFlow returns on
// https://<extension-id>.chromiumapp.org/) opens the request with a redirect
// URI and a PKCE challenge. Approval then sends a one-time code to that URI,
// and the app exchanges it, with its verifier, for the PAT. Polling is refused
// for such a request, so an attacker who opens one and sends the link to a
// victim gets nothing when the victim approves: the code lands in the victim's
// browser and is useless without the attacker's verifier. That is why the
// consent page needs no "I started this sign-in myself" confirmation here.
//
// Any browser extension may use it, not only the registered ones: Chrome
// delivers https://<id>.chromiumapp.org/ only to the extension with that ID,
// inside the window that extension opened, and Firefox does the same with
// https://<sha1 of the add-on ID>.extensions.allizom.org/, so the redirect
// cannot leak to a website. The registry only decides whose name the consent page may vouch
// for. An unregistered extension (an unpacked build, a fork, the Edge store
// build) shows its self-declared name, flagged as unverified, with its ID.

// Home Assistant is registered too: https://my.home-assistant.io/redirect/oauth
// is the callback every Home Assistant shares. It is a static page that sends
// the browser on to the Home Assistant its user configured there, so the code
// reaches the installation of the person who approved, never the requester's.
// That installation resumes its own setup from the OAuth state, which it signs:
// hence the State of the request. It refuses the state of another one.

// AppClient is an app allowed to use the redirect mode.
type AppClient struct {
	ID           string
	Name         string
	RedirectURIs []string
}

// ChromeExtensionClientID is the client ID of the SolidPing Chrome extension.
const ChromeExtensionClientID = "solidping-chrome"

// FirefoxExtensionClientID is the client ID of the SolidPing Firefox add-on.
const FirefoxExtensionClientID = "solidping-firefox"

// HomeAssistantClientID is the client ID of the Home Assistant integration.
const HomeAssistantClientID = "home-assistant"

const (
	// deviceStateMaxLength bounds the opaque OAuth state of a request.
	deviceStateMaxLength = 1024
	// deviceAuthCodeBytes is the entropy of the one-time code.
	deviceAuthCodeBytes = 32
	// deviceAuthCodeTTL bounds the time between approval and exchange: the
	// app exchanges the code as soon as its window closes.
	deviceAuthCodeTTL = 60 * time.Second
	// deviceCodeChallengeLength is a base64url SHA-256 digest, unpadded.
	deviceCodeChallengeLength = 43
	// deviceVerifierMinLength and deviceVerifierMaxLength are RFC 7636 §4.1.
	deviceVerifierMinLength = 43
	deviceVerifierMaxLength = 128
	// schemeHTTPS is the only scheme a first-party redirect URI may use.
	schemeHTTPS = "https"
	// DeviceAuthorizationCodeGrantType is the grant_type of the code exchange.
	DeviceAuthorizationCodeGrantType = "authorization_code"
)

// firstPartyAppClients is the registry of the redirect mode: the apps whose
// name the consent page vouches for. Adding one (an Edge store build) is a
// code change.
//
//nolint:gochecknoglobals // Effectively a constant table.
var firstPartyAppClients = []AppClient{
	{
		ID:   ChromeExtensionClientID,
		Name: "SolidPing for Chrome",
		// The Chrome Web Store item hcnhhaakdkjagfnbaogeeghgfkibiphn.
		RedirectURIs: []string{"https://hcnhhaakdkjagfnbaogeeghgfkibiphn.chromiumapp.org/"},
	},
	{
		ID:   FirefoxExtensionClientID,
		Name: "SolidPing for Firefox",
		// The add-on browser-extension@solidping.io: its host is the SHA-1 of that ID.
		RedirectURIs: []string{"https://1acbdf4695d52f355c2df10d81e184283e8f8184.extensions.allizom.org/"},
	},
	{
		ID:           HomeAssistantClientID,
		Name:         "Home Assistant",
		RedirectURIs: []string{"https://my.home-assistant.io/redirect/oauth"},
	},
}

// extensionRedirectPatterns match the redirect URI that identity.getRedirectURL()
// returns: in Chrome the extension ID (32 letters a-p), in Firefox the
// lowercase hex SHA-1 of the add-on ID. The submatch is what the consent page
// shows as the extension ID.
//
//nolint:gochecknoglobals // Compiled once.
var extensionRedirectPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^https://([a-p]{32})\.chromiumapp\.org/$`),
	regexp.MustCompile(`^https://([0-9a-f]{40})\.extensions\.allizom\.org/$`),
}

var (
	// ErrDeviceInvalidRedirect rejects a redirect-mode request whose client,
	// redirect URI or challenge is not acceptable.
	ErrDeviceInvalidRedirect = errors.New("invalid_request")
	// ErrDeviceInvalidGrant answers a poll of a redirect-mode request, and a
	// code exchange that does not match.
	ErrDeviceInvalidGrant = errors.New("invalid_grant")
)

// DeviceRedirectRequest is the optional redirect part of a device
// authorization request.
type DeviceRedirectRequest struct {
	ClientID      string
	RedirectURI   string
	CodeChallenge string
	// State is sent back as is on the redirect URI. Empty means the user code.
	State string
}

// storedURI is the redirect URI as stored, with the state of the app: the
// browser is sent there with the outcome added.
func (r *DeviceRedirectRequest) storedURI() string {
	if r.State == "" {
		return r.RedirectURI
	}

	return deviceRedirectTarget(r.RedirectURI, map[string]string{keyState: r.State})
}

// withoutQuery returns the redirect URI that a stored one was built from:
// neither the registered URIs nor those of the extensions have a query.
func withoutQuery(redirectURI string) string {
	uri, _, _ := strings.Cut(redirectURI, "?")

	return uri
}

// appClient returns the first-party app client with this ID, with the extra
// redirect URIs of auth.app_redirect_uris.
func (s *Service) appClient(clientID string) (AppClient, bool) {
	for i := range firstPartyAppClients {
		client := firstPartyAppClients[i]
		if client.ID != clientID {
			continue
		}

		uris := slices.Clone(client.RedirectURIs)

		for _, entry := range s.fullCfg.Auth.AppRedirectURIs {
			id, uri, ok := strings.Cut(strings.TrimSpace(entry), "=")
			if ok && strings.TrimSpace(id) == clientID {
				uris = append(uris, strings.TrimSpace(uri))
			}
		}

		client.RedirectURIs = uris

		return client, true
	}

	return AppClient{}, false
}

// validateDeviceRedirect checks a redirect-mode request. It returns the
// registry name of the app when the redirect URI is a registered one, and
// verified false for any other browser-extension redirect. ClientID is
// informational.
func (s *Service) validateDeviceRedirect(redirect *DeviceRedirectRequest) (string, bool, error) {
	if redirect.RedirectURI == "" || len(redirect.CodeChallenge) != deviceCodeChallengeLength ||
		len(redirect.State) > deviceStateMaxLength {
		return "", false, ErrDeviceInvalidRedirect
	}

	if _, err := base64.RawURLEncoding.DecodeString(redirect.CodeChallenge); err != nil {
		return "", false, ErrDeviceInvalidRedirect
	}

	if client, ok := s.registeredAppClient(redirect.RedirectURI); ok {
		parsed, err := url.Parse(redirect.RedirectURI)
		if err != nil || parsed.Scheme != schemeHTTPS || parsed.Host == "" {
			return "", false, ErrDeviceInvalidRedirect
		}

		return client.Name, true, nil
	}

	if extensionIDFromRedirect(redirect.RedirectURI) != "" {
		return "", false, nil
	}

	return "", false, ErrDeviceInvalidRedirect
}

// registeredAppClient returns the first-party app that registered this
// redirect URI. The URI, not the client ID the request claims, decides: only
// the app behind the URI can receive the code.
func (s *Service) registeredAppClient(redirectURI string) (AppClient, bool) {
	for i := range firstPartyAppClients {
		if client, ok := s.appClient(firstPartyAppClients[i].ID); ok &&
			slices.Contains(client.RedirectURIs, redirectURI) {
			return client, true
		}
	}

	return AppClient{}, false
}

// extensionIDFromRedirect returns the browser-extension ID of a redirect URI,
// or "".
func extensionIDFromRedirect(redirectURI string) string {
	for _, pattern := range extensionRedirectPatterns {
		if m := pattern.FindStringSubmatch(redirectURI); m != nil {
			return m[1]
		}
	}

	return ""
}

// denyDeviceRequest publishes a denial and returns, for a redirect-mode
// request, the access_denied redirect.
func (s *Service) denyDeviceRequest(
	ctx context.Context, claims *Claims, req *models.DeviceAuthRequest,
) (string, error) {
	if err := s.publishDeviceDecision(ctx, req.UID, &models.DeviceAuthResolution{
		Status:  models.DeviceAuthStatusDenied,
		UserUID: claims.UserUID,
	}, nil); err != nil {
		return "", err
	}

	if req.RedirectURI == nil {
		return "", nil
	}

	return deviceRedirectTarget(*req.RedirectURI, map[string]string{
		"error":  "access_denied",
		keyState: FormatDeviceUserCode(req.UserCode),
	}), nil
}

// deviceRedirectTarget builds the URL the consent page sends the browser to
// after the decision: the one-time code (or access_denied), and as state the
// one the app gave, else the user code.
func deviceRedirectTarget(redirectURI string, params map[string]string) string {
	parsed, err := url.Parse(redirectURI)
	if err != nil {
		return ""
	}

	query := parsed.Query()
	for key, value := range params {
		if key == keyState && query.Has(keyState) {
			continue
		}

		query.Set(key, value)
	}

	parsed.RawQuery = query.Encode()

	return parsed.String()
}

// newDeviceAuthCode returns a one-time code and its stored hash.
func newDeviceAuthCode() (string, string, error) {
	buf := make([]byte, deviceAuthCodeBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}

	code := hex.EncodeToString(buf)

	return code, hashDeviceAuthCode(code), nil
}

// hashDeviceAuthCode delegates to the shared model helper (issue 1637).
func hashDeviceAuthCode(code string) string {
	return models.HashDeviceAuthCode(code)
}

// verifyDevicePKCE checks an RFC 7636 S256 verifier in constant time.
func verifyDevicePKCE(verifier, challenge string) bool {
	if len(verifier) < deviceVerifierMinLength || len(verifier) > deviceVerifierMaxLength || challenge == "" {
		return false
	}

	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])

	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

// ExchangeDeviceCode is the code exchange of a redirect-mode request: it
// returns the PAT once, when the code and the verifier match the approved
// request. Any mismatch burns the request and revokes its PAT, so a code
// cannot be tried twice.
//
// The stored token is opened before the row is consumed: a mismatch still
// burns as above, but an unopenable sealed token (lost key) fails loudly as a
// plain error without burning the row and without delivering ciphertext.
func (s *Service) ExchangeDeviceCode(ctx context.Context, deviceCode, code, verifier string) (string, error) {
	if strings.TrimSpace(deviceCode) == "" || code == "" {
		return "", ErrDeviceInvalidGrant
	}

	req, err := s.db.GetDeviceAuthRequestByDeviceCode(ctx, deviceCode)
	if err != nil || req.RedirectURI == nil || req.CodeChallenge == nil {
		return "", ErrDeviceInvalidGrant
	}

	switch req.Status {
	case models.DeviceAuthStatusPending:
		return "", ErrDeviceInvalidGrant
	case models.DeviceAuthStatusDenied:
		s.burnDeviceRequest(ctx, req)

		return "", ErrDeviceAccessDenied
	}

	if !validDeviceCodeExchange(req, code, verifier) {
		s.burnDeviceRequest(ctx, req)

		return "", ErrDeviceInvalidGrant
	}

	// Open before consuming: an unopenable sealed token must not burn the
	// row (the request stays recoverable) and must never be delivered.
	token, openErr := s.openDeviceToken(ctx, *req.TokenValue)
	if openErr != nil {
		return "", openErr
	}

	consumed, err := s.db.ConsumeDeviceAuthRequest(ctx, req.UID)
	if err != nil {
		return "", err
	}

	if !consumed {
		return "", ErrDeviceInvalidGrant
	}

	return token, nil
}

// validDeviceCodeExchange checks the one-time code, PKCE verifier and TTL of
// an approved redirect-mode request before its sealed PAT is opened.
func validDeviceCodeExchange(req *models.DeviceAuthRequest, code, verifier string) bool {
	return req.AuthCodeHash != nil && req.TokenValue != nil &&
		subtle.ConstantTimeCompare([]byte(hashDeviceAuthCode(code)), []byte(*req.AuthCodeHash)) == 1 &&
		verifyDevicePKCE(verifier, *req.CodeChallenge) &&
		time.Since(req.UpdatedAt) <= deviceAuthCodeTTL
}

// burnDeviceRequest deletes a request whose exchange failed and revokes the
// PAT it holds, which nobody can receive any more.
func (s *Service) burnDeviceRequest(ctx context.Context, req *models.DeviceAuthRequest) {
	consumed, err := s.db.ConsumeDeviceAuthRequest(ctx, req.UID)
	if err != nil {
		slog.WarnContext(ctx, "failed to burn device auth request", "error", err)

		return
	}

	if consumed && req.TokenUID != nil {
		if _, delErr := s.db.DeleteUserToken(ctx, *req.TokenUID); delErr != nil {
			slog.ErrorContext(ctx, "failed to revoke the PAT of a burnt device request",
				"error", delErr, "tokenUid", *req.TokenUID)
		}
	}
}
