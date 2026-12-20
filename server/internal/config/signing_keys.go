package config

import (
	"context"
	"time"

	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// DefaultSigningKeyRotationInterval is how often the signing key rotates by default
// (30 days). SP_AUTH_SIGNING_KEY_ROTATION_INTERVAL=0 turns it off.
const DefaultSigningKeyRotationInterval = 720 * time.Hour

// KeySource returns where session tokens get their keys: the session ring the
// server installed in Keys, or a static key made of JWTSecret (tests, tools).
// The choice is made at each call, so a service built before the server
// installs the ring still uses it. With LinkKeySource it is the only reader of
// JWTSecret outside the ring and its import.
func (a *AuthConfig) KeySource() signingkeys.Source {
	return authKeySource{auth: a, ring: func() signingkeys.Source { return a.Keys }}
}

// LinkKeySource returns where the links sent in mails and messages (ack and
// unsubscribe links, Mattermost actions, signed file URLs) get their keys: the
// link ring the server installed in LinkKeys, or the same static key as
// KeySource.
func (a *AuthConfig) LinkKeySource() signingkeys.Source {
	return authKeySource{auth: a, ring: func() signingkeys.Source { return a.LinkKeys }}
}

type authKeySource struct {
	auth *AuthConfig
	ring func() signingkeys.Source
}

func (s authKeySource) source() signingkeys.Source {
	if ring := s.ring(); ring != nil {
		return ring
	}

	return signingkeys.StaticFunc(func() string { return s.auth.JWTSecret })
}

func (s authKeySource) Active(ctx context.Context) (signingkeys.Key, error) {
	return s.source().Active(ctx)
}

func (s authKeySource) Lookup(ctx context.Context, kid string) (signingkeys.Key, error) {
	return s.source().Lookup(ctx, kid)
}
