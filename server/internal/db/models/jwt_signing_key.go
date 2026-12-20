package models

import (
	"time"

	"github.com/uptrace/bun"
)

// Sources of a JWT signing key (spec 2026-12-20-02).
const (
	// JWTKeySourceGenerated is a key the server made itself.
	JWTKeySourceGenerated = "generated"
	// JWTKeySourceImportedEnv is a key an operator configured as
	// SP_AUTH_JWT_SECRET (or the auth.jwt_secret parameter the server stored
	// before the ring existed). It verifies the tokens and links issued before
	// the ring and never signs.
	JWTKeySourceImportedEnv = "imported_env"
)

// JWTSigningKey is one key of the signing key ring. Exactly one key is active
// (RetiredAt nil); the others only verify, until VerifyUntil.
type JWTSigningKey struct {
	bun.BaseModel `bun:"table:jwt_signing_keys,alias:jwt_signing_key"`

	KID    string `bun:"kid,pk"`
	Secret string `bun:"secret,notnull"`
	// CreatedAt is when the key entered the ring.
	CreatedAt time.Time `bun:"created_at,notnull,default:current_timestamp"`
	// RetiredAt is nil while the key is the active one.
	RetiredAt *time.Time `bun:"retired_at"`
	// VerifyUntil is nil while the key is active: past it, a retired key is
	// rejected and the cleanup job deletes it.
	VerifyUntil *time.Time `bun:"verify_until"`
	Source      string     `bun:"source,notnull"`
}

// Active reports whether the key is the one new tokens are signed with.
func (k *JWTSigningKey) Active() bool {
	return k.RetiredAt == nil
}
