package auth

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/golang-jwt/jwt/v5"

	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// jwtPurposeKeyLen is the length of every key derived by purposeKey.
const jwtPurposeKeyLen = 32

// jwtPurposeKeyInfoPrefix namespaces the HKDF info string, so a purpose key
// can never collide with a key another package derives from the same secret.
const jwtPurposeKeyInfoPrefix = "solidping-jwt:"

// errEmptyJWTPurpose guards purposeKey against being asked for the bearer key.
var errEmptyJWTPurpose = errors.New("jwt purpose key requires a non-empty purpose")

// keySource is where the signing keys come from: the ring the server
// installed, or a static key made of auth.jwt_secret (tests, tools). It is
// read live from fullCfg because the server installs the ring after NewService.
func (s *Service) keySource() signingkeys.Source {
	return s.fullCfg.Auth.KeySource()
}

// purposeKey derives the signing key of a non-bearer JWT (2FA temp token,
// passkey ceremony sessions, ...) from the ring key that signs it. Each purpose
// gets its own key, so ValidateToken (which verifies with the raw key) cannot
// even check the signature of such a token, and one purpose's token cannot be
// replayed as another's.
func purposeKey(secret []byte, purpose string) ([]byte, error) {
	if purpose == "" {
		return nil, errEmptyJWTPurpose
	}

	key, err := hkdf.Key(sha256.New, secret, nil, jwtPurposeKeyInfoPrefix+purpose, jwtPurposeKeyLen)
	if err != nil {
		return nil, fmt.Errorf("derive jwt purpose key: %w", err)
	}

	return key, nil
}

// jwtKey returns the HS256 key of a ring key for a purpose: the raw secret for
// a bearer token (purpose == ""), a derived key for anything else.
func jwtKey(key signingkeys.Key, purpose string) ([]byte, error) {
	if purpose == "" {
		return key.Secret, nil
	}

	return purposeKey(key.Secret, purpose)
}

// signJWT is the one place this package signs a JWT. purpose == "" means a
// bearer token; any other value signs with that purpose's derived key, so a
// new token type cannot land on the bearer key by accident. The token carries
// the kid of the active ring key.
func (s *Service) signJWT(purpose string, claims jwt.Claims) (string, error) {
	// The ring answers from its cache; only a cold start or a rotation by
	// another instance reads the database, and the signers have no context.
	ringKey, err := s.keySource().Active(context.Background())
	if err != nil {
		return "", fmt.Errorf("signing key: %w", err)
	}

	key, err := jwtKey(ringKey, purpose)
	if err != nil {
		return "", err
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	if ringKey.KID != "" {
		token.Header["kid"] = ringKey.KID
	}

	signed, err := token.SignedString(key)
	if err != nil {
		return "", fmt.Errorf("sign jwt: %w", err)
	}

	return signed, nil
}

// jwtKeyFunc resolves the verification key of a token from its kid header: only
// the key it names is tried, and a token with no kid is a pre-ring token,
// verified with the legacy key.
func (s *Service) jwtKeyFunc(ctx context.Context, purpose string) jwt.Keyfunc {
	return func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)

		ringKey, err := s.keySource().Lookup(ctx, kid)
		if err != nil {
			return nil, err
		}

		return jwtKey(ringKey, purpose)
	}
}

// parsePurposeJWT parses a non-bearer JWT signed by signJWT(purpose, ...).
// It accepts HS256 only.
func (s *Service) parsePurposeJWT(tokenString, purpose string, claims jwt.Claims) (*jwt.Token, error) {
	if purpose == "" {
		return nil, errEmptyJWTPurpose
	}

	return jwt.ParseWithClaims(tokenString, claims, s.jwtKeyFunc(context.Background(), purpose),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
}
