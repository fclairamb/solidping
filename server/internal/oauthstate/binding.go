package oauthstate

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/fclairamb/solidping/server/internal/httpx"
)

// A browser binding ties an OAuth state to the browser that minted it.
//
// The state nonce alone proves nothing about who opens the authorize URL: a
// member could mint an install URL and send it to someone else, whose consent
// would then be applied on the member's authority (security finding BC5). So
// the mint also drops a random value in an HttpOnly cookie scoped to the
// callback path, the state stores only its SHA-256, and the callback refuses
// the state unless the browser presents the matching cookie.

// bindingLen is the unencoded byte length of a binding value.
const bindingLen = 32

// NewBinding returns a fresh random binding value and the SHA-256 hash to store
// in the state payload. Only the hash is persisted: a leaked state row cannot
// be turned into a cookie.
//
// It returns the value, then the hash.
func NewBinding() (string, string, error) {
	raw := make([]byte, bindingLen)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("oauthstate: generate binding: %w", err)
	}

	value := base64.RawURLEncoding.EncodeToString(raw)

	return value, HashBinding(value), nil
}

// HashBinding is the hex SHA-256 of a binding value.
func HashBinding(value string) string {
	sum := sha256.Sum256([]byte(value))

	return hex.EncodeToString(sum[:])
}

// BindingMatches reports, in constant time, whether value hashes to the stored
// hash. An empty value or hash never matches.
func BindingMatches(storedHash, value string) bool {
	if storedHash == "" || value == "" {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(storedHash), []byte(HashBinding(value))) == 1
}

// BindingCookiePath is the path a binding cookie is scoped to: the path of the
// OAuth callback URL, so the cookie is sent to the callback and nowhere else.
func BindingCookiePath(callbackURL string) string {
	parsed, err := url.Parse(callbackURL)
	if err != nil || parsed.Path == "" {
		return "/"
	}

	return parsed.Path
}

// SetBindingCookie writes the binding cookie. SameSite=Lax: the provider's
// redirect back to the callback is a top-level GET, which Lax lets through.
// Secure follows httpx.IsTLS, like every cookie of the codebase, so a
// plain-HTTP self-hosted instance does not silently drop it.
func SetBindingCookie(
	writer http.ResponseWriter, req *http.Request, name, path, value string, ttl time.Duration,
) {
	http.SetCookie(writer, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   httpx.IsTLS(req),
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearBindingCookie expires the binding cookie.
func ClearBindingCookie(writer http.ResponseWriter, req *http.Request, name, path string) {
	http.SetCookie(writer, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   httpx.IsTLS(req),
		SameSite: http.SameSiteLaxMode,
	})
}

// BindingFromRequest returns the binding cookie's value, or "" when absent.
func BindingFromRequest(req *http.Request, name string) string {
	cookie, err := req.Cookie(name)
	if err != nil {
		return ""
	}

	return cookie.Value
}
