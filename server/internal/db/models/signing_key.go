package models

import (
	"time"

	"github.com/uptrace/bun"
)

// SigningKeyType says what a signing key signs (spec 2026-12-20-02). Each type
// is its own ring: one active key, its own rotation and its own retention.
type SigningKeyType string

// Types of a signing key.
const (
	// SigningKeyTypeSession signs the bearer tokens (session access tokens,
	// impersonation, MCP access) and the short-lived purpose tokens (2FA,
	// passkey ceremonies). Everything it signs expires within about an hour, so
	// a retired session key stops verifying soon after its rotation.
	SigningKeyTypeSession SigningKeyType = "session"
	// SigningKeyTypeLink signs the links that leave the server in mails and
	// messages: ack links, unsubscribe links, Mattermost actions, signed file
	// URLs. They live up to a year, and so does a retired link key.
	SigningKeyTypeLink SigningKeyType = "link"
)

// SigningKeyTypes lists every type, in the order listings show them.
func SigningKeyTypes() []SigningKeyType {
	return []SigningKeyType{SigningKeyTypeSession, SigningKeyTypeLink}
}

// SigningKeySourceImportedEnv marks the pre-ring secret a v0.73.0 to v0.76.x
// release imported from SP_AUTH_JWT_SECRET (or from the auth.jwt_secret parameter
// older versions stored). It verifies the tokens and links issued before the
// ring until it expires, and never signs. Nothing imports it any more. A key the
// server generated has no source (NULL).
const SigningKeySourceImportedEnv = "imported_env"

// SigningKey is one key of a signing key ring. Exactly one key per type is
// active (RetiredAt nil); the others only verify, until VerifyUntil.
type SigningKey struct {
	bun.BaseModel `bun:"table:signing_keys,alias:jwt_signing_key"`

	KID    string         `bun:"kid,pk"`
	Type   SigningKeyType `bun:"type,notnull"`
	Secret string         `bun:"secret,notnull"`
	// CreatedAt is when the key entered the ring.
	CreatedAt time.Time `bun:"created_at,notnull,default:current_timestamp"`
	// RetiredAt is nil while the key is the active one.
	RetiredAt *time.Time `bun:"retired_at"`
	// VerifyUntil is nil while the key is active: past it, a retired key is
	// rejected and the cleanup job deletes it.
	VerifyUntil *time.Time `bun:"verify_until"`
	// Source is nil for a key the server generated, SigningKeySourceImportedEnv for
	// the imported pre-ring secret.
	Source *string `bun:"source"`
}

// Active reports whether the key is the one new tokens are signed with.
func (k *SigningKey) Active() bool {
	return k.RetiredAt == nil
}

// Imported reports whether the key is the imported pre-ring secret.
func (k *SigningKey) Imported() bool {
	return k.Source != nil && *k.Source == SigningKeySourceImportedEnv
}
