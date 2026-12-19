package models

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Device authorization request statuses (RFC 8628 §3.3-3.5). A request starts
// pending and moves exactly once to approved or denied; the row is then
// consumed (hard-deleted) by the client's next poll.
const (
	DeviceAuthStatusPending  = "pending"
	DeviceAuthStatusApproved = "approved"
	DeviceAuthStatusDenied   = "denied"
)

// DeviceAuthRequest is a pending OAuth 2.0 Device Authorization Grant request
// (RFC 8628) opened by a CLI and approved by a human in the dashboard.
//
// DeviceCode is the requesting client's secret and the real capability (32
// random bytes); UserCode is the short, human-typed code and therefore the
// brute-forceable surface — the consent lookup is rate limited on top of the
// global limiter.
//
// OrganizationUID is the org the approving user SELECTED on the consent page,
// not implicitly their session org: solidping is multi-tenant and the minted
// PAT is scoped to that choice.
//
// DeviceCode is stored hashed (models.HashDeviceAuthCode): the plaintext code
// lives only in the start response and the polling client. TokenValue holds
// the PAT minted at consent time, sealed by the auth service, until the
// client's next poll picks it up, at which point the whole row is deleted so
// the token can only ever be delivered once.
type DeviceAuthRequest struct {
	bun.BaseModel `bun:"table:device_auth_requests,alias:device_auth_request"`

	UID string `bun:"uid,pk,type:varchar(36)"`
	// DeviceCode carries only a SHA-256 hex digest of the client's device
	// code (issue 1637): the plaintext code is the real capability and lives
	// only in the start response and on the polling client. Rows written
	// before the change may still hold the plaintext until their TTL expires;
	// lookups accept both.
	DeviceCode string `bun:"device_code,notnull"`
	UserCode   string `bun:"user_code,notnull"`
	ClientName string `bun:"client_name,notnull"`
	// RequesterIP and RequesterUserAgent describe the client that opened the
	// request, shown on the consent page (spec 2026-10-27-01). Nil on rows
	// opened before they were recorded.
	RequesterIP        *string    `bun:"requester_ip"`
	RequesterUserAgent *string    `bun:"requester_user_agent"`
	Status             string     `bun:"status,notnull"`
	OrganizationUID    *string    `bun:"organization_uid"`
	UserUID            *string    `bun:"user_uid"`
	TokenUID           *string    `bun:"token_uid"`
	TokenValue         *string    `bun:"token_value"`
	LastPolledAt       *time.Time `bun:"last_polled_at"`
	// RedirectURI and CodeChallenge put the request in redirect mode (spec
	// 2026-12-18-01): a first-party app (the browser extension) gets the
	// token by exchanging a one-time code sent to RedirectURI, with the PKCE
	// verifier of CodeChallenge, never by polling. Nil on a classic request.
	RedirectURI   *string `bun:"redirect_uri"`
	CodeChallenge *string `bun:"code_challenge"`
	// AuthCodeHash is the SHA-256 (hex) of the one-time code issued at
	// approval of a redirect-mode request. Nil until then.
	AuthCodeHash *string   `bun:"auth_code_hash"`
	ExpiresAt    time.Time `bun:"expires_at,notnull"`
	CreatedAt    time.Time `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt    time.Time `bun:"updated_at,notnull,default:current_timestamp"`
}

// HashDeviceAuthCode returns the SHA-256 hex digest of a device-authorization
// device code, the only form stored at rest (issue 1637): the plaintext code
// is the client's capability and must not sit in the database. The one-time
// auth code of redirect mode is hashed the same way.
func HashDeviceAuthCode(code string) string {
	sum := sha256.Sum256([]byte(code))

	return hex.EncodeToString(sum[:])
}

// NewDeviceAuthRequest builds a pending request with a generated UID.
// deviceCode and userCode are caller-generated; userCode must already be in
// canonical (uppercase, dashless) form.
func NewDeviceAuthRequest(clientName, deviceCode, userCode string, expiresAt time.Time) *DeviceAuthRequest {
	now := time.Now()

	return &DeviceAuthRequest{
		UID:        uuid.New().String(),
		DeviceCode: deviceCode,
		UserCode:   userCode,
		ClientName: clientName,
		Status:     DeviceAuthStatusPending,
		ExpiresAt:  expiresAt,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// DeviceAuthResolution carries the outcome of a consent decision. Status is
// DeviceAuthStatusApproved or DeviceAuthStatusDenied; the token fields are set
// only on approval.
type DeviceAuthResolution struct {
	Status          string
	UserUID         string
	OrganizationUID string
	TokenUID        string
	TokenValue      string
	// AuthCodeHash is set on the approval of a redirect-mode request.
	AuthCodeHash string
}
