package config

import (
	"context"
	"time"

	"github.com/fclairamb/solidping/server/internal/jwtkeys"
)

// DefaultJWTRotationInterval is how often the JWT signing key rotates by default
// (30 days). SP_AUTH_JWT_ROTATION_INTERVAL=0 turns it off.
const DefaultJWTRotationInterval = 720 * time.Hour

// KeySource returns where the code that signs and verifies gets its keys: the
// ring the server installed in Keys, or a static key made of JWTSecret (tests,
// tools). The choice is made at each call, so a service built before the server
// installs the ring still uses it. It is the only reader of JWTSecret outside
// the ring and its import.
func (a *AuthConfig) KeySource() jwtkeys.Source {
	return authKeySource{auth: a}
}

type authKeySource struct {
	auth *AuthConfig
}

func (s authKeySource) source() jwtkeys.Source {
	if s.auth.Keys != nil {
		return s.auth.Keys
	}

	return jwtkeys.StaticFunc(func() string { return s.auth.JWTSecret })
}

func (s authKeySource) Active(ctx context.Context) (jwtkeys.Key, error) {
	return s.source().Active(ctx)
}

func (s authKeySource) Lookup(ctx context.Context, kid string) (jwtkeys.Key, error) {
	return s.source().Lookup(ctx, kid)
}
