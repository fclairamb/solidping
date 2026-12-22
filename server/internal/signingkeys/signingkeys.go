// Package signingkeys is the contract between the code that signs and verifies
// (session JWTs, ack and unsubscribe links, signed file URLs) and the key ring
// that holds the secrets (package signingring), plus the framing that puts the key
// id (kid) in an HMAC token. It has no dependencies, so the configuration can
// carry a Source.
package signingkeys

import (
	"context"
	"errors"
	"strings"
	"time"
)

// LinkSeparator joins the key id and a link token: `<kid>~<token>`. It is
// neither a base64url nor a hex character, so it cannot appear in a token.
const LinkSeparator = "~"

// Errors returned by a Source.
var (
	// ErrNoKey means there is no key to sign with (an empty static secret).
	ErrNoKey = errors.New("signing key: no signing key")
	// ErrUnknownKey means the key id is not in the ring, or the key is past its
	// verify_until.
	ErrUnknownKey = errors.New("signing key: unknown or expired key id")
)

// Key is one signing key of the ring.
type Key struct {
	// KID is the key id carried by every token it signs. Empty for the legacy
	// key, which signed every token issued before the ring existed.
	KID    string
	Secret []byte
}

// Source gives the key to sign with and the key a token names.
type Source interface {
	// Active returns the key new tokens are signed with.
	Active(ctx context.Context) (Key, error)
	// Lookup returns the key a token was signed with. kid == "" is the
	// pre-ring (legacy) key. A key past its verify_until is ErrUnknownKey.
	Lookup(ctx context.Context, kid string) (Key, error)
}

type staticSource struct {
	secret func() []byte
}

// Static is a Source that holds a single key with an empty kid, so the tokens
// it signs have the pre-ring shape. It is the fallback of a configuration with
// no ring (tests, tools) and the legacy behavior.
func Static(secret []byte) Source {
	return staticSource{secret: func() []byte { return secret }}
}

// StaticFunc is Static with a secret read at each call, for a configuration
// that is still being overlaid when the Source is built.
func StaticFunc(secret func() string) Source {
	return staticSource{secret: func() []byte { return []byte(secret()) }}
}

func (s staticSource) Active(_ context.Context) (Key, error) {
	secret := s.secret()
	if len(secret) == 0 {
		return Key{}, ErrNoKey
	}

	return Key{Secret: secret}, nil
}

func (s staticSource) Lookup(_ context.Context, kid string) (Key, error) {
	secret := s.secret()
	if kid != "" || len(secret) == 0 {
		return Key{}, ErrUnknownKey
	}

	return Key{Secret: secret}, nil
}

// SignLink builds an HMAC link token with the active key: sign gets the secret
// and returns the bare token, which is prefixed with the key id.
func SignLink(ctx context.Context, src Source, sign func(secret []byte) string) (string, error) {
	key, err := src.Active(ctx)
	if err != nil {
		return "", err
	}

	return WrapLink(key.KID, sign(key.Secret)), nil
}

// WrapLink prefixes a bare token with its key id; a legacy (empty) kid leaves
// the token as is.
func WrapLink(kid, token string) string {
	if kid == "" {
		return token
	}

	return kid + LinkSeparator + token
}

// OpenLink splits a link token into its key and the bare token. A token with no
// key id is a pre-ring token: it is verified with the legacy key.
func OpenLink(ctx context.Context, src Source, token string) (Key, string, error) {
	kid, bare := SplitLink(token)

	key, err := src.Lookup(ctx, kid)
	if err != nil {
		return Key{}, "", err
	}

	return key, bare, nil
}

// SplitLink returns the key id of a link token and the bare token.
func SplitLink(token string) (string, string) {
	kid, bare, found := strings.Cut(token, LinkSeparator)
	if !found {
		return "", token
	}

	return kid, bare
}

// Maintainer is a Source that also runs the ring maintenance: the periodic job
// rotates the active key when it is older than the interval and deletes the
// keys past their verify_until.
type Maintainer interface {
	Source
	// Maintain rotates when interval > 0 and the active key is older than it,
	// then deletes the expired keys.
	Maintain(ctx context.Context, interval time.Duration) (rotated bool, deleted int, err error)
}
