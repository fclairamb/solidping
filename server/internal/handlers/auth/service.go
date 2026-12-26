// Package auth provides authentication services and handlers.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"

	"github.com/fclairamb/solidping/server/internal/activation"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/orgslug"
	"github.com/fclairamb/solidping/server/internal/sealing"
	"github.com/fclairamb/solidping/server/internal/securityheaders"
	"github.com/fclairamb/solidping/server/internal/support"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// State entry value keys shared between producers and consumers of
// password-reset and counter entries; centralized so a typo can't drift
// the wire format silently.
const (
	stateValueKeyUserUID = "userUid"
	stateValueKeyCount   = models.CounterValueKey
)

// emailJobConfig mirrors the JSON shape of jobtypes.EmailJobConfig. We
// duplicate it here to avoid an import cycle (auth → jobtypes →
// notifications → slack → auth). Keep the JSON tags in sync with the
// receiver struct in jobs/jobtypes/job_email.go.
type emailJobConfig struct {
	To           []string `json:"to"`
	Subject      string   `json:"subject"`
	Template     string   `json:"template,omitempty"`
	TemplateData any      `json:"templateData,omitempty"`
	// SealedTemplateData: see jobtypes.EmailJobConfig.
	SealedTemplateData string `json:"sealedTemplateData,omitempty"`
	// Locale and Timezone: the recipient's, see jobtypes.EmailJobConfig.
	Locale   string `json:"locale,omitempty"`
	Timezone string `json:"timezone,omitempty"`
}

// Internal property/key constants used in JSONMap fields and OAuth flows.
const (
	keyState       = "state"
	keyToken       = "token"
	keyEmail       = "email"
	keyName        = "name"
	keyMethod      = "method"
	keyCreatedWith = "created_with"
	keyScopes      = "scopes"

	// keyTokenHash is the pending-registration state value key holding
	// sha256hex(token) — see hashPendingToken. Registration entries never
	// store the plaintext confirmation token (spec 2026-09-25-30). Password
	// reset and invitations never store it either: they carry the hash as
	// their state-entry KEY suffix instead (spec 2026-09-26-02). keyToken
	// above is now only a request field name, plus the value field of legacy
	// invite rows written before that spec.
	keyTokenHash = "tokenHash"

	tokenTypeBearer = "Bearer"
	jwtIssuer       = "solidping"
	durationLabel24 = "24h"
	appNameDash0    = "dash0"

	// maxActiveSessions caps the number of active `refresh`-type user_tokens
	// rows (dashboard sessions) per user. Enforced at every refresh-token
	// mint site (password/OAuth/passkey/2FA login, registration, invite
	// acceptance, switch-org) — required hygiene now that sliding expiry
	// means an active session never dies on its own.
	maxActiveSessions = 10
)

// Service errors.
var (
	ErrInvalidCredentials      = errors.New("invalid credentials")
	ErrUserNotFound            = errors.New("user not found")
	ErrInvalidToken            = errors.New("invalid token")
	ErrTokenExpired            = errors.New("token expired")
	ErrOrganizationNotFound    = errors.New("organization not found")
	ErrTokenNotFound           = errors.New("token not found")
	ErrUnexpectedSigningMethod = errors.New("unexpected signing method")
	ErrRegistrationDisabled    = errors.New("registration is not enabled")
	ErrEmailNotAllowed         = errors.New("email does not match allowed pattern")
	ErrRegistrationExpired     = errors.New("registration link has expired")
	ErrEmailAlreadyTaken       = errors.New("email is already registered")
	ErrInvitationNotFound      = errors.New("invitation not found")
	// ErrTooManyInvitations is returned when the org already has the maximum
	// number of live invitations (maxLiveInvitationsPerOrg, or its seat cap
	// when lower).
	ErrTooManyInvitations = errors.New("too many pending invitations")
	ErrInvitationExpired  = errors.New("invitation has expired")
	ErrEmailMismatch      = errors.New("email does not match invitation")
	// ErrInviteLoginRequired refuses an anonymous acceptance of an invitation
	// addressed to an existing account: the invite token alone is not proof of
	// being that account, since the inviter holds it (spec 2026-10-16-06).
	ErrInviteLoginRequired = errors.New("invitation is for an existing account: sign in as that account to accept it")
	// ErrInviteEmailMismatch refuses an acceptance by a signed-in caller who is
	// not the invited account.
	ErrInviteEmailMismatch  = errors.New("invitation is addressed to another account")
	ErrOrgSlugTaken         = errors.New("organization slug is already taken")
	ErrInvalidOrgSlug       = errors.New("invalid organization slug")
	ErrPasswordResetExpired = errors.New("password reset link has expired or is invalid")
	// ErrDemoAccountNotResettable refuses a password reset aimed at the shared
	// public-demo account (spec 2026-09-06-02). Its password is published by
	// design; rotating it would lock every visitor out of the live demo, and
	// the reset endpoint is unauthenticated, so the demo write guard cannot
	// see it.
	ErrDemoAccountNotResettable = errors.New("the shared demo account's password cannot be reset")
	// ErrInvalidCurrentPassword is returned by ChangePassword when the caller
	// supplies a currentPassword that does not match the stored hash. Kept
	// distinct from ErrInvalidCredentials so the handler can emit the
	// field-specific INVALID_CURRENT_PASSWORD code.
	ErrInvalidCurrentPassword = errors.New("current password is incorrect")
	ErrInvalid2FACode         = errors.New("invalid 2FA code")
	ErrInvalidRecoveryCode    = errors.New("invalid recovery code")
	ErrTwoFAAlreadyEnabled    = errors.New("2FA is already enabled")
	ErrTwoFANotEnabled        = errors.New("2FA is not enabled")
	// ErrRateLimited is returned when a client exceeds the per-endpoint
	// rate limit. The handler maps this to HTTP 429.
	ErrRateLimited = errors.New("rate limit exceeded")
	// ErrInvalidAutoJoinRegex is returned when an admin tries to set a
	// dangerously broad registration email pattern.
	ErrInvalidAutoJoinRegex = errors.New("invalid auto-join regex pattern")
	// ErrInvalidEscalationPolicy is returned when the default-escalation-policy
	// UID does not reference a policy that exists in this org.
	ErrInvalidEscalationPolicy = errors.New("escalation policy not found in this organization")
	// ErrInvalidReminderInterval is returned when the org default reminder
	// interval is neither 0 (off) nor between 900 and 86400 seconds.
	ErrInvalidReminderInterval = errors.New(
		"reminderIntervalSeconds must be 0 (off) or between 900 and 86400 seconds (15 minutes to 24 hours)")
	// ErrAlreadyAMember is returned when a user tries to request membership
	// in an org they already belong to.
	ErrAlreadyAMember = errors.New("already a member of this organization")
	// ErrRequestPending is returned when a user re-requests membership
	// while a previous request is still pending.
	ErrRequestPending = errors.New("a membership request is already pending")
	// ErrRequestNotFound is returned when a membership request lookup fails.
	ErrRequestNotFound = errors.New("membership request not found")
	// ErrRequestCooldownActive is returned when a user re-requests
	// membership during the rejection cooldown window.
	ErrRequestCooldownActive = errors.New("membership request cooldown active")
	// ErrOrgNotAcceptingRequests is returned when the target org never admits
	// membership requests (the demo org, or the SaaS platform default org).
	ErrOrgNotAcceptingRequests = errors.New("this organization does not accept membership requests")
)

// Service provides authentication business logic.
type Service struct {
	db db.Service
	// pageMemo evicts the org's public status-page views on a profile edit. Optional.
	pageMemo PageMemoInvalidator
	// cfg is a boot-time-FROZEN value copy of config.AuthConfig, taken in
	// NewService BEFORE InitializeSystemConfig applies the system-parameter
	// overlay (see server/main.go boot order). Read it ONLY for fields the
	// overlay never mutates — AccessTokenExpiry and RefreshTokenExpiry. Every
	// field the overlay CAN mutate (RegistrationEmailPattern,
	// SessionMaxDuration), and the signing keys the server installs later, must
	// be read live via fullCfg.Auth instead, or it stays frozen at its
	// pre-overlay (usually empty/default) value forever.
	cfg config.AuthConfig
	// fullCfg is the LIVE shared *config.Config pointer. The systemconfig
	// overlay and the key ring installation mutate fullCfg.Auth after
	// NewService, so reads through it see the post-overlay values.
	fullCfg *config.Config
	// support is the instance support inbox. Only used to detach attribution
	// when an org is deleted; nil-guarded (see SetSupportInbox).
	support      *support.Service
	jobsSvc      jobsvc.Service
	entitlements EntitlementsChecker
	// patCache is keyed by models.HashUserToken of the PAT, the same value
	// stored in user_tokens.token_hash: no plaintext PAT sits in a map key,
	// and RevokeToken can evict an entry from the row it just read.
	patCache map[string]*cachedPATClaims
	cacheMux sync.RWMutex
	// patCacheGen is bumped by every eviction. ValidatePATToken reads it
	// before its database lookup and caches its result only if it is
	// unchanged, so a revocation racing the lookup cannot be re-cached
	// (see pat_cache.go).
	patCacheGen atomic.Uint64
	// patFillHook runs between the database read and the cache insert of
	// ValidatePATToken. Test-only: always nil in production.
	patFillHook func()
	// hashPassword replaces passwords.Hash in spendPasswordHash, so a test can
	// count the calls. Test-only: always nil in production.
	hashPassword func(password string) (string, error)
	// verifyPassword replaces passwords.Verify in the checks of a sign-in, so
	// a test can count the calls. Test-only: always nil in production.
	verifyPassword func(password, hash string) bool
	// resendWG tracks the resends still running after their response (see
	// ResendConfirmation). Tests wait on it.
	resendWG sync.WaitGroup
	// eventNotifier broadcasts PAT revocations to the other replicas. Nil
	// means local-only eviction (unit tests, `solidping mcp --stdio`).
	eventNotifier notifier.EventNotifier
	// credentialsEncrypted is false when no master key is configured, so
	// /auth/me can warn super admins that secrets are stored in plaintext.
	credentialsEncrypted bool
	// jobSecrets seals the one-time tokens of the auth emails in the email
	// job's config (spec 2026-12-18-14). Nil writes a plaintext envelope.
	jobSecrets *credentials.JobSecrets

	// systemSealer seals the TOTP seeds at rest with the system DEK. Wired
	// late, like jobSecrets. Nil or disabled (no master key) stores the seed
	// as the legacy base32 plaintext.
	systemSealer credentials.SystemScopeSealer
}

// SetJobSecrets wires the sealer of the credential-bearing email values.
func (s *Service) SetJobSecrets(secrets *credentials.JobSecrets) {
	s.jobSecrets = secrets
}

// SetCredentialsEncryption records whether a master key encrypts stored
// secrets. Wired late, like SetSupportInbox.
func (s *Service) SetCredentialsEncryption(enabled bool) {
	s.credentialsEncrypted = enabled
}

// runModeTest is the config RunMode of a test-mode server (SP_RUNMODE=test).
const runModeTest = "test"

// CredentialsEncryptionDisabledFor reports whether /auth/me should tell this
// caller that secrets are stored in plaintext: only a super admin can fix it.
// Test mode never warns: its database holds fixtures, not real secrets, and
// the banner would sit on every screen of the E2E suites.
func (s *Service) CredentialsEncryptionDisabledFor(claims *Claims) bool {
	if s.fullCfg != nil && s.fullCfg.RunMode == runModeTest {
		return false
	}

	return !s.credentialsEncrypted && claims.IsSuperAdmin()
}

// EntitlementsChecker is the slice of the entitlements service the auth
// package needs. Defined as an interface so we can stub it in tests
// without dragging the full service in.
type EntitlementsChecker interface {
	// CheckMembership returns a non-nil error (wrapping
	// entitlements.ErrEntitlementExceeded) when adding another member to
	// orgUID would breach the MaxUsers cap.
	CheckMembership(ctx context.Context, orgUID string) error
}

type cachedPATClaims struct {
	claims    *Claims
	expiresAt time.Time
}

// Claims represents the JWT token claims of a bearer token (session access,
// impersonation, MCP access, or a validated PAT).
//
// A JWT carrying a "purpose" claim is never a bearer: non-bearer tokens (2FA
// temp token, passkey sessions) are signed with a purpose-derived key through
// signJWT, and ValidateToken refuses any token with a purpose.
type Claims struct {
	UserUID string `json:"userUid"`
	OrgSlug string `json:"orgSlug"`
	Role    string `json:"role,omitempty"`
	// Scopes lists fine-grained capabilities granted to this credential.
	// Empty means "no scope restrictions" — the credential is treated as a
	// full user session (back-compat for dashboard JWTs that pre-date scopes).
	// Populated values gate access to specific subsystems; see e.g. the
	// "mcp" / "mcp:read" scopes consumed by the MCP handler.
	Scopes []string `json:"scopes,omitempty"`
	// RefreshUID is the user_tokens.uid of the refresh-token row that issued
	// this access token. Set on login and refresh so the sessions listing can
	// flag the caller's own row (isCurrent) and "sign out other sessions" can
	// spare it. Empty for PAT-validated claims and 2FA temp tokens — neither
	// is minted from a refresh-token row.
	RefreshUID string `json:"refreshUid,omitempty"`
	// Demo marks a session belonging to the shared public-demo user
	// (users.demo, spec 2026-09-06-02). It rides in the token so the write
	// guard in RequireAuth needs no extra lookup, and so a PAT issued by the
	// demo user is a demo session too — which is what would make a published
	// demo API key safe.
	//
	// omitempty: the field is only ever meaningful when true, and every
	// ordinary session's token stays byte-identical to what it was before.
	Demo bool `json:"demo,omitempty"`
	// ImpersonatedBy is the UID of the super admin who minted this token to
	// act as UserUID (spec 2026-09-29-03). Set ONLY by Service.Impersonate,
	// which never issues a refresh token, so the field lives exactly as long
	// as the short-lived access token. When set, RequireSuperAdmin denies, the
	// credential-changing surface answers IMPERSONATION_FORBIDDEN, no session
	// can be minted from the request, and every audit row written under it
	// carries the real actor.
	//
	// omitempty keeps every ordinary token byte-identical to before.
	ImpersonatedBy string `json:"impersonatedBy,omitempty"`
	// ClientID is the OAuth client an MCP access token was issued to (spec
	// 2026-10-16-12). Empty on every other token. It lets RequireAuth tell the
	// first-party CLI client from a third-party one; see IsMCPCredential.
	ClientID string `json:"clientId,omitempty"`
	// AuthTime is when (Unix seconds) the primary sign-in that opened this
	// session happened (spec 2026-10-31-02). It survives refreshes and org
	// switches, but never takes the time a refresh minted the token. A
	// passwordless account may only add a sign-in factor while it is recent.
	// 0 when unknown (sessions opened before the claim existed, impersonation,
	// MCP and PAT credentials).
	AuthTime int64 `json:"authTime,omitempty"`
	// MFA is true when the sign-in that opened this session proved a second
	// factor: a passkey sign-in, or a TOTP or recovery code after the first
	// factor (spec 2026-12-20-02). A password, LDAP or federated sign-in
	// completed without a code leaves it false. Like AuthTime it survives
	// refreshes and org switches, which never upgrade it; only the passkey
	// step-up mints a session with it set. The org two-factor requirement
	// reads it.
	MFA bool `json:"mfa,omitempty"`
	// pat marks claims produced by ValidatePATToken (spec 2026-10-28-01).
	// Unexported, so it never appears in a signed JWT: no token can claim to
	// be, or not to be, a PAT. See IsPAT and patForbiddenRoutes.
	pat bool
	jwt.RegisteredClaims
}

// IsImpersonation reports whether these claims come from an impersonation
// token.
func (c *Claims) IsImpersonation() bool {
	return c != nil && c.ImpersonatedBy != ""
}

// RoleSuperAdmin is the role value for super administrators.
const RoleSuperAdmin = "superadmin"

// IsSuperAdmin returns true if the claims indicate a super admin.
func (c *Claims) IsSuperAdmin() bool {
	return c.Role == RoleSuperAdmin
}

// HasOrgRole reports whether the claims carry at least the given org role for
// the org the token is scoped to. Super admins always pass.
//
// Use this instead of `claims.Role == "admin"`: with the owner role above admin
// (spec 2026-08-08-11) an equality check silently locks owners out of every
// admin surface, and enumerating `|| "owner"` at each call site is exactly the
// per-site drift the role hierarchy exists to prevent.
func (c *Claims) HasOrgRole(minRole models.MemberRole) bool {
	if c == nil {
		return false
	}

	if c.IsSuperAdmin() {
		return true
	}

	return models.MemberRole(c.Role).AtLeast(minRole)
}

// Context contains metadata about the authentication request.
type Context struct {
	UserAgent  string `json:"userAgent,omitempty"`
	RemoteAddr string `json:"remoteAddr,omitempty"`
}

// ToMap converts Context to a map for storage, omitting fields with no
// value. A session with no known provenance therefore stores no
// userAgent/remoteAddr keys at all, rather than persisting them as `""` —
// indistinguishable at read time from a pre-feature row.
func (c *Context) ToMap() map[string]any {
	result := map[string]any{}
	if c.UserAgent != "" {
		result["userAgent"] = c.UserAgent
	}

	if c.RemoteAddr != "" {
		result["remoteAddr"] = c.RemoteAddr
	}

	return result
}

// UserInfo represents user information returned in responses.
type UserInfo struct {
	UID   string `json:"uid"`
	Email string `json:"email"`
	// Username is the optional sign-in name (issue #1751). Set by newUserInfo
	// only: the membership-request admin view describes someone else.
	Username  string `json:"username,omitempty"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	Role      string `json:"role"`
	// MustChangePassword is the machine-readable signal that this session may
	// do nothing but rotate its password (spec 2026-08-23-04). It rides on every
	// login-shaped response and on /auth/me, so a client routes to its
	// "set a new password" screen PROACTIVELY instead of discovering the state
	// by tripping a 403 it would otherwise render as a dead "Permission denied".
	//
	// omitempty on purpose: the field is only ever meaningful when true, and
	// UserInfo is also used to describe OTHER people (the membership-request
	// admin view), where a user's pending-rotation state is none of the
	// viewer's business — see newUserInfo's doc.
	MustChangePassword bool `json:"mustChangePassword,omitempty"`
	// Demo marks this session as the shared public-demo principal (spec
	// 2026-09-06-02). Like MustChangePassword it rides on every login-shaped
	// response and on /auth/me, so the dashboard shows the "everything here is
	// shared and expires" banner and hides the actions the guard would refuse,
	// PROACTIVELY, rather than by tripping a 403 it would render as a dead
	// "Permission denied".
	//
	// omitempty for the same reason: it is only meaningful when true, and
	// UserInfo also describes OTHER people (the membership-request admin
	// view), where it would be noise.
	Demo bool `json:"demo,omitempty"`
	// MustChangeEmail asks the forced first-login screen to also collect a
	// real email (spec 2026-10-13-02). It holds only while the account must
	// rotate its password AND still signs in with the published seed address
	// (defaults.Email), so a seed made with SP_ADMIN_EMAIL, an ordinary
	// forced reset, or an account with a real address never sees it.
	// omitempty for the same reason as MustChangePassword.
	MustChangeEmail bool `json:"mustChangeEmail,omitempty"`
	// Preferences is the language and timezone the server writes to this user
	// in (spec 2026-10-21-01). newUserInfo always sets it, {} when nothing is
	// stored, so the dashboard knows to report the browser's values. omitempty
	// keeps it out of the descriptions of OTHER people.
	Preferences *models.UserPreferences `json:"preferences,omitempty"`
	// TwoFactorEnrollmentRequired is true when the org of this session
	// requires two-factor authentication and the user has no second factor
	// yet (spec 2026-12-13-10). Like MustChangePassword it rides on every
	// login-shaped response and on /auth/me, so the dashboard routes to the
	// enrollment page instead of tripping TWO_FACTOR_REQUIRED. omitempty: only
	// meaningful when true.
	TwoFactorEnrollmentRequired bool `json:"twoFactorEnrollmentRequired,omitempty"`
	// TwoFactorStepUpRequired is true when the org of this session requires
	// two-factor authentication, the user's only second factor is a passkey,
	// and the session was opened without it (spec 2026-12-20-02). The
	// dashboard asks for the passkey (POST /auth/passkeys/step-up/begin and
	// /finish) instead of tripping TWO_FACTOR_STEP_UP_REQUIRED. omitempty:
	// only meaningful when true.
	TwoFactorStepUpRequired bool `json:"twoFactorStepUpRequired,omitempty"`
}

// sessionUserInfo is newUserInfo for a session bound to org (nil for an
// org-less one): it adds the org's two-factor requirement. sessionMFA is
// whether the session proved a second factor (or is not an interactive
// session, which the step-up does not apply to).
func (s *Service) sessionUserInfo(
	ctx context.Context, user *models.User, role string, org *models.Organization, sessionMFA bool,
) *UserInfo {
	info := newUserInfo(user, role)
	if info != nil && org != nil {
		switch s.twoFactorGate(ctx, user, org.UID, sessionMFA) {
		case twoFactorGateEnroll:
			info.TwoFactorEnrollmentRequired = true
		case twoFactorGateStepUp:
			info.TwoFactorStepUpRequired = true
		case twoFactorGateOpen:
		}
	}

	return info
}

// newUserInfo builds the user payload every login-shaped response and /auth/me
// carries. Funneling the construction through one function is what keeps a new
// user field (mustChangePassword being the first) from reaching some responses
// and not others — the same reason newOrganizationInfo exists, and the same
// class of bug that let avatarUrl silently miss two of the login paths.
//
// Use it ONLY for the caller describing themselves. UserInfo also appears in
// the membership-request admin view, which describes a DIFFERENT user to an
// org admin; that site deliberately keeps a literal so a third party's
// forced-rotation state is never disclosed.
func newUserInfo(user *models.User, role string) *UserInfo {
	if user == nil {
		return nil
	}

	return &UserInfo{
		UID:                user.UID,
		Email:              user.Email,
		Username:           user.UsernameOrEmpty(),
		Name:               user.Name,
		AvatarURL:          user.AvatarURL,
		Role:               role,
		MustChangePassword: user.MustChangePassword,
		Demo:               user.Demo,
		MustChangeEmail:    mustChangeEmail(user),
		Preferences:        preferencesInfo(user),
	}
}

// OrganizationInfo represents organization information.
type OrganizationInfo struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
	Name string `json:"name,omitempty"`
	// LogoURL is the org's logo (absolute http(s) URL, or /pub/assets/<uid>
	// for an uploaded one). Null means "no logo" and the client falls back to
	// the product default.
	LogoURL *string `json:"logoUrl"`
}

// newOrganizationInfo builds the org payload every login-shaped response
// carries. Funneling the construction through one function is what keeps a new
// org field (like logoUrl) from reaching some responses and not others.
func newOrganizationInfo(org *models.Organization) *OrganizationInfo {
	if org == nil {
		return nil
	}

	return &OrganizationInfo{
		UID:     org.UID,
		Slug:    org.Slug,
		Name:    org.Name,
		LogoURL: org.LogoURL,
	}
}

// OrganizationSummary represents a brief organization entry for listing.
type OrganizationSummary struct {
	Slug    string  `json:"slug"`
	Name    string  `json:"name,omitempty"`
	LogoURL *string `json:"logoUrl"`
	Role    string  `json:"role"`
}

// LoginAction describes how the frontend should handle the login result.
type LoginAction string

const (
	// LoginActionDefault means normal login to the requested or resolved org.
	LoginActionDefault LoginAction = ""
	// LoginActionOrgRedirect means the user was redirected to their only available org.
	LoginActionOrgRedirect LoginAction = "orgRedirect"
	// LoginActionOrgChoice means the user has multiple orgs and must choose.
	LoginActionOrgChoice LoginAction = "orgChoice"
	// LoginActionNoOrg means the user has no organizations.
	LoginActionNoOrg LoginAction = "noOrg"
)

// LoginResponse contains the response data for a successful login.
type LoginResponse struct {
	AccessToken   string                `json:"accessToken,omitempty"`
	RefreshToken  string                `json:"refreshToken,omitempty"`
	ExpiresIn     int                   `json:"expiresIn,omitempty"`
	TokenType     string                `json:"tokenType,omitempty"`
	User          *UserInfo             `json:"user,omitempty"`
	Organization  *OrganizationInfo     `json:"organization,omitempty"`
	Organizations []OrganizationSummary `json:"organizations,omitempty"`
	LoginAction   LoginAction           `json:"loginAction,omitempty"`
	Requires2FA   bool                  `json:"requires2Fa,omitempty"`
	TempToken     string                `json:"tempToken,omitempty"`
}

// TwoFAClaims represents JWT claims for the temporary 2FA token.
type TwoFAClaims struct {
	UserUID string `json:"userUid"`
	OrgSlug string `json:"orgSlug"`
	Role    string `json:"role"`
	Purpose string `json:"purpose"`
	// Method carries the FIRST factor across the 2FA hand-off, so the audit
	// trail can record "password+totp" rather than losing how the user proved
	// themselves before the code prompt. Empty on tokens minted before this
	// field existed; withSecondFactor defaults those to password.
	Method string `json:"method,omitempty"`
	jwt.RegisteredClaims
}

// Setup2FAResponse contains the TOTP setup data.
type Setup2FAResponse struct {
	URI    string `json:"uri"`
	Secret string `json:"secret"`
	// SetupToken binds the confirm step to this secret and to the
	// re-authentication that produced it (spec 2026-10-31-02). It expires
	// after 10 minutes; POST /auth/2fa/confirm requires it.
	SetupToken string `json:"setupToken"`
}

// Setup2FARequest is the body of POST /auth/2fa/setup. CurrentPassword is
// required when the account has a password; an account without one must
// have signed in within the last 10 minutes instead.
type Setup2FARequest struct {
	CurrentPassword *string `json:"currentPassword,omitempty"`
}

// Confirm2FARequest is the body of POST /auth/2fa/confirm.
type Confirm2FARequest struct {
	Code       string `json:"code"`
	SetupToken string `json:"setupToken"`
}

// Confirm2FAResponse contains the recovery codes after enabling 2FA.
type Confirm2FAResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

// Verify2FARequest contains the request data for verifying a 2FA code.
type Verify2FARequest struct {
	Code string `json:"code"`
}

// Recovery2FARequest contains the request data for using a recovery code.
type Recovery2FARequest struct {
	RecoveryCode string `json:"recoveryCode"`
}

// Disable2FARequest contains the request data for disabling 2FA.
type Disable2FARequest struct {
	Code string `json:"code"`
}

// MeResponse contains the current user's information.
type MeResponse struct {
	User                      *UserInfo                  `json:"user"`
	Organization              *OrganizationInfo          `json:"organization,omitempty"`
	Organizations             []OrganizationSummary      `json:"organizations"`
	TOTPEnabled               bool                       `json:"totpEnabled"`
	PasskeyCount              int                        `json:"passkeyCount"`
	HasPassword               bool                       `json:"hasPassword"`
	PendingMembershipRequests []MembershipRequestSummary `json:"pendingMembershipRequests,omitempty"`
	// Impersonation is present only when the caller's token is a super-admin
	// impersonation token (spec 2026-09-29-03), so every tab of the dashboard,
	// including a freshly opened one, shows the "viewing as" banner.
	Impersonation *ImpersonationInfo `json:"impersonation,omitempty"`
	// CredentialsEncryptionDisabled is set for a super admin when no master
	// key is configured: the dashboard shows a banner asking for one.
	CredentialsEncryptionDisabled bool `json:"credentialsEncryptionDisabled,omitempty"`
}

// MembershipRequestSummary is the compact form returned on /auth/me and
// /auth/membership-requests for the requester to render their queue.
type MembershipRequestSummary struct {
	UID            string                         `json:"uid"`
	Organization   OrganizationRef                `json:"organization"`
	Status         models.MembershipRequestStatus `json:"status"`
	Message        string                         `json:"message,omitempty"`
	DecisionReason string                         `json:"decisionReason,omitempty"`
	CreatedAt      time.Time                      `json:"createdAt"`
	DecidedAt      *time.Time                     `json:"decidedAt,omitempty"`
}

// OrganizationRef is a slug+name handle to an org.
type OrganizationRef struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// UpdateProfileRequest contains the fields that can be updated on the user profile.
type UpdateProfileRequest struct {
	Name *string `json:"name"`
	// Email changes the sign-in address (spec 2026-09-30-08). It requires
	// CurrentPassword, and is refused for password-less, demo and
	// impersonation sessions.
	Email           *string `json:"email,omitempty"`
	CurrentPassword *string `json:"currentPassword,omitempty"`
	// Username sets the optional sign-in name (issue #1751): nil leaves it
	// alone, "" clears it. Refused for a PAT, demo and impersonation sessions.
	Username *string `json:"username,omitempty"`
	// Preferences updates the language and timezone of the user's emails,
	// field by field (spec 2026-10-21-01).
	Preferences *PreferencesRequest `json:"preferences,omitempty"`
}

// LogoutResponse contains the response data for a logout operation.
type LogoutResponse struct {
	Success       bool `json:"success"`
	TokensDeleted int  `json:"tokensDeleted"`
}

// TokenInfo represents a user token for listing.
type TokenInfo struct {
	UID       string    `json:"uid"`
	Name      string    `json:"name,omitempty"`
	Type      string    `json:"type"`
	OrgSlug   string    `json:"orgSlug,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// LastUsedAt is kept for back-compat with existing PAT consumers.
	// LastActiveAt duplicates the same value under the name the sessions UI
	// expects; both are populated for every token type.
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	// IsCurrent is set on the row that issued the caller's own access token —
	// its uid matches the caller's Claims.RefreshUID. That covers both a
	// session `refresh` row (the dashboard's "this device") and an
	// `oauth_refresh` grant (an MCP client / CLI identifying the grant it
	// rides on). Always false for `pat` rows, which never back a RefreshUID.
	IsCurrent bool `json:"isCurrent,omitempty"`
	// CreatedWith surfaces the login-method forensics recorded at token
	// creation (properties.created_with) as camelCase fields. Nil when the
	// row predates this metadata or carries none (e.g. PATs).
	CreatedWith *TokenCreatedWith      `json:"createdWith,omitempty"`
	Properties  map[string]interface{} `json:"properties,omitempty"`
	// Scopes are the scopes of a PAT ("mcp", "mcp:read", "evidence:read").
	// Absent on a full-access token.
	Scopes []string `json:"scopes,omitempty"`
}

// TokenCreatedWith is the camelCase projection of a user_tokens row's
// properties.created_with metadata — the login method and request context
// recorded when the token (session or PAT) was minted.
type TokenCreatedWith struct {
	Method     string `json:"method,omitempty"`
	UserAgent  string `json:"userAgent,omitempty"`
	RemoteAddr string `json:"remoteAddr,omitempty"`
}

// TokenListResponse contains a list of tokens.
type TokenListResponse struct {
	Data []TokenInfo `json:"data"`
}

// CreateTokenRequest contains the request data for creating a token.
type CreateTokenRequest struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Scopes restricts the capabilities of the token. Empty means the token
	// inherits the user's full role (back-compat). Accepted values: "mcp",
	// "mcp:read", and "evidence:read" alone (spec 2026-12-16-33).
	Scopes []string `json:"scopes,omitempty"`
}

// CreateTokenResponse contains the response data for a created token.
type CreateTokenResponse struct {
	UID       string     `json:"uid"`
	Token     string     `json:"token"`
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

// NewService creates a new authentication service.
//
// entitlements is optional; pass nil for callers that do not need SSO
// membership-cap enforcement (e.g. unit tests of unrelated paths).
//
//nolint:gocritic // cfg embeds the WebAuthn block (~112 bytes) — value semantics keep call sites simple.
func NewService(
	dbService db.Service, cfg config.AuthConfig, fullCfg *config.Config,
	jobsSvc jobsvc.Service, entitlements EntitlementsChecker,
) *Service {
	return &Service{
		db:           dbService,
		cfg:          cfg,
		fullCfg:      fullCfg,
		jobsSvc:      jobsSvc,
		entitlements: entitlements,
		patCache:     make(map[string]*cachedPATClaims),
	}
}

// CheckMembershipSlot is exposed for OAuth services that already share the
// auth Service. It delegates to the configured entitlements checker;
// nil checker = no-op (passes through).
func (s *Service) CheckMembershipSlot(ctx context.Context, orgUID string) error {
	if s.entitlements == nil {
		return nil
	}

	return s.entitlements.CheckMembership(ctx, orgUID)
}

// enqueueEmail builds an email job and pushes it onto the job queue.
// Errors are logged but never bubbled to the caller — transactional emails
// must not block registration, password reset, or invitation flows.
//
// The subject is left blank: every template defines its own
// {{define "subject"}} block, so duplicating the subject at the call
// site only invites drift.
//
// enqueueSecretEmail returns whether the job was queued. This is NOT proof of
// delivery — actual sending happens later, asynchronously, in the "email"
// job type — only that the job row was created. Callers that need to report
// delivery status to a user (e.g. the invitation create response) must also
// check whether email sending is enabled instance-wide
// (s.fullCfg.Email.Enabled): a queued job for a disabled sender is a no-op
// at send time.
//
// loc is the reader's language and timezone, resolved here at enqueue time
// (spec 2026-10-21-01): the job renders with it as is.
//
// data is stored in clear in the job's config, which the jobs table keeps for
// days. A value that carries a credential (a one-time token in a link, a
// verification code) must never go in it: pass it to enqueueSecretEmail, which
// seals it (spec 2026-12-18-14). Today: the password-reset link
// (RequestPasswordReset), the registration confirmation link
// (sendConfirmationEmail), the invitation link (sendInvitationEmail) and the
// contact verification code (SendContactVerificationCode).
func (s *Service) enqueueEmail(
	ctx context.Context, orgUID, address, template string, loc i18n.Locale, data any,
) {
	s.enqueueSecretEmail(ctx, orgUID, address, template, loc, data, nil)
}

// enqueueSecretEmail is enqueueEmail with credential-bearing template values:
// secrets are sealed (system DEK when orgUID is "", the org DEK otherwise) and
// merged back over data by the email job just before it renders. A sealing
// failure queues nothing: the token never lands in clear.
func (s *Service) enqueueSecretEmail(
	ctx context.Context, orgUID, address, template string, loc i18n.Locale, data any,
	secrets map[string]any,
) bool {
	if s.jobsSvc == nil || address == "" {
		return false
	}

	if !email.CanReceive(ctx, slog.Default(), address, "template", template) {
		return false
	}

	cfg := emailJobConfig{
		To:           []string{address},
		Template:     template,
		TemplateData: data,
		Locale:       loc.Lang(),
		Timezone:     loc.Timezone(),
	}

	if len(secrets) > 0 {
		sealed, err := s.jobSecrets.Seal(ctx, orgUID, secrets)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to seal email job secrets",
				"template", template, "error", err)

			return false
		}

		cfg.SealedTemplateData = sealed
	}

	raw, err := json.Marshal(cfg)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to marshal email job config",
			"template", template, "error", err)

		return false
	}

	if _, err := s.jobsSvc.CreateJob(ctx, orgUID, string(jobdef.JobTypeEmail), raw, nil); err != nil {
		slog.ErrorContext(ctx, "Failed to enqueue email job",
			"template", template, "error", err)

		return false
	}

	return true
}

// Login authenticates a user and returns access and refresh tokens.
// orgSlug is treated as a preference — the system will try to honor it but will
// gracefully fall back to available organizations if the user is not a member.
//
// identifier is an email address or a username (issue #1751), see
// resolveLoginIdentifier.
//
// Credential verification order (spec 2026-07-08-08, part 3 — LDAP bind
// auth): a local password hash, when the user has one, is always tried
// first. For an account matched by email it is the ONLY mechanism attempted
// — LDAP is never consulted, even on a wrong password. This is deliberate on
// two counts: it's what keeps the bootstrap super-admin (and anyone else with
// a local password) able to log in regardless of LDAP being disabled,
// misconfigured, or unreachable, and it avoids bouncing a merely mistyped
// local password off the directory, which can trip an Active Directory
// account-lockout policy on repeated failures. A user with NO local password
// hash — a brand-new identity, or one previously provisioned by
// LDAP/OIDC/SAML — goes to the LDAP bind, when configured.
//
// An account matched by USERNAME is different: its local password is tried
// first, and a mismatch still goes to the directory. A username is chosen by
// its owner, so anyone could take "alice" and stop the directory's Alice from
// signing in with her uid. The accepted cost: a person whose username equals
// their directory uid can have a mistyped local password counted by the
// directory's lockout policy. That is what such an identifier did before
// usernames existed: it matched no email and went to the directory.
//
// A refusal costs the same number of password hashes whoever the identifier
// names, so its duration does not tell a known account from an unknown one.
// The last of them is refusePendingRegistration's, which turns the refusal into
// ErrEmailNotConfirmed for the password of a pending sign-up.
func (s *Service) Login(
	ctx context.Context, orgSlug, identifier, password string, authContext Context,
) (*LoginResponse, error) {
	// Local login off covers LDAP too: it is a password form all the same
	// (spec 2026-11-21-02).
	if err := s.requireLocalLogin(ctx); err != nil {
		return nil, err
	}

	// No match is not fatal here — the LDAP branch may be auto-provisioning a
	// brand-new identity.
	user, byUsername, err := s.resolveLoginIdentifier(ctx, identifier)
	if err != nil {
		return nil, err
	}

	user, authMethod, err := s.checkLoginCredentials(ctx, orgSlug, identifier, password, user, byUsername)
	if err != nil {
		// Every rejection funnels through recordLoginFailed, which folds
		// repeats and enforces the per-org hourly ceiling — see internal/audit.
		// The reason is the same for a pending sign-up: the admins of the org
		// named in the request must not learn that the address has one.
		s.recordLoginFailed(auditActorCtx(ctx, "", authContext), orgSlug, identifier, auditReasonInvalidCredentials)

		return nil, s.refusePendingRegistration(ctx, identifier, password, err)
	}

	// Resolve organization treating orgSlug as a preference
	resolvedOrg, role, loginAction, orgSummaries, err := s.resolveOrgPreference(ctx, orgSlug, user)
	if err != nil {
		return nil, err
	}

	// Check if 2FA is enabled — if so, return a temporary token instead of full login
	if user.TOTPEnabled {
		orgSlugForToken := ""
		if resolvedOrg != nil {
			orgSlugForToken = resolvedOrg.Slug
		}

		tempToken, tokenErr := s.generate2FATempToken(user.UID, orgSlugForToken, role, authMethod) //nolint:contextcheck,lll // own context
		if tokenErr != nil {
			return nil, tokenErr
		}

		return &LoginResponse{
			Requires2FA: true,
			TempToken:   tempToken,
		}, nil
	}

	return s.completeLogin(ctx, user, resolvedOrg, role, loginAction, orgSummaries, authMethod, authContext)
}

// checkLoginCredentials verifies the password against the resolved account
// (nil when the identifier names nobody) and, where Login's order says so, the
// directory. It returns the account that signs in, which is the directory
// entry's when the bind is what succeeded, and the authentication method.
func (s *Service) checkLoginCredentials(
	ctx context.Context, orgSlug, identifier, password string, user *models.User, byUsername bool,
) (*models.User, string, error) {
	if err := refuseAgentAccount(user); err != nil {
		s.spendPasswordHash(ctx, password)

		return nil, "", err
	}

	hasPassword := user != nil && user.PasswordHash != nil && *user.PasswordHash != ""

	if hasPassword {
		err := s.verifyLocalPassword(ctx, user, password)
		if err == nil {
			return user, AuthMethodPassword, nil
		}

		if !byUsername {
			return nil, "", err
		}
	} else {
		s.spendPasswordHash(ctx, password)
	}

	// A passwordless account matched by username is also known to a directory
	// searched by email. Known remainder: that second search takes one more
	// round trip, so it can be told from an unknown name by its duration. It
	// only concerns passwordless accounts with a username, with LDAP enabled.
	fallbackEmail := ""
	if byUsername && !hasPassword {
		fallbackEmail = user.Email
	}

	ldapUser, err := s.authenticateViaLDAP(ctx, orgSlug, identifier, fallbackEmail, password)
	if err != nil {
		return nil, "", err
	}

	return ldapUser, AuthMethodLDAP, nil
}

// maybeRehashPassword transparently upgrades a user's stored password hash when
// it no longer matches the configured hashing policy (algorithm or cost
// parameters changed). It is called with the just-verified plaintext on a
// successful password login.
//
// It is strictly best-effort: the caller is already authenticated, so any error
// (hashing or persistence) is logged and swallowed — never propagated — and the
// upgrade is simply retried on the next login. Concurrent logins for the same
// user are safe (both write a valid current-policy hash; last writer wins).
func (s *Service) maybeRehashPassword(ctx context.Context, user *models.User, password string) {
	if user.PasswordHash == nil || !passwords.ShouldRehash(*user.PasswordHash) {
		return
	}

	newHash, err := passwords.Hash(password)
	if err != nil {
		slog.WarnContext(ctx, "password rehash failed", "userUid", user.UID, "error", err)
		return
	}

	if err := s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{PasswordHash: &newHash}); err != nil {
		slog.WarnContext(ctx, "password rehash persist failed", "userUid", user.UID, "error", err)
	}
}

// completeLogin is the shared post-authentication path used by Login,
// the OAuth callback, and the passkey FinishLogin. It updates last-active,
// issues access + refresh tokens (or just access for the no-org case),
// and writes the refresh-token row tagged with the authentication method
// for forensics. Callers must have already validated the user's identity
// and resolved the organization preference (resolvedOrg may be nil for
// users with no membership).
//
// Token issuance is identical across paths; the only knob is `method`
// (one of "password", "passkey", "oauth") which lands in the token's
// Properties.created_with.method field.
func (s *Service) completeLogin(
	ctx context.Context,
	user *models.User,
	resolvedOrg *models.Organization,
	role string,
	loginAction LoginAction,
	orgSummaries []OrganizationSummary,
	method string,
	authContext Context,
) (*LoginResponse, error) {
	if err := refuseAgentAccount(user); err != nil {
		return nil, err
	}

	now := time.Now()

	// A completed login is a primary sign-in. It proved a second factor only
	// when it was a passkey: the TOTP users of every other method finish in
	// completeLoginAfter2FA. The session minted after an org deletion is not a
	// sign-in: it keeps the caller's.
	signIn := freshSignIn(method == AuthMethodPasskey)
	if method == methodOrgDeleted {
		signIn = callerSignIn(ctx)
	}

	if updateErr := s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{LastActiveAt: &now}); updateErr != nil {
		slog.ErrorContext(ctx, "Failed to update user last_active_at", "error", updateErr, "userUID", user.UID)
	}

	userInfo := s.sessionUserInfo(ctx, user, role, resolvedOrg, signIn.mfa)

	if resolvedOrg == nil {
		accessToken, tokenErr := s.generateAccessToken(user.UID, "", role, "", user.Demo, signIn) //nolint:contextcheck,lll // own context
		if tokenErr != nil {
			return nil, tokenErr
		}

		return &LoginResponse{
			AccessToken:   accessToken,
			ExpiresIn:     int(s.cfg.AccessTokenExpiry.Seconds()),
			TokenType:     tokenTypeBearer,
			User:          userInfo,
			Organizations: orgSummaries,
			LoginAction:   loginAction,
		}, nil
	}

	refreshTokenValue, err := s.generateRefreshToken()
	if err != nil {
		return nil, err
	}

	refreshToken := s.newRefreshTokenRow(ctx, user, resolvedOrg, refreshTokenValue, method, now, authContext)
	stampSignIn(refreshToken, signIn)

	if err = s.startSession(
		ctx, actorFromUser(user), resolvedOrg, refreshToken, role, method, authContext,
	); err != nil {
		return nil, err
	}

	accessToken, err := s.generateAccessToken( //nolint:contextcheck // own context
		user.UID, resolvedOrg.Slug, role, refreshToken.UID, user.Demo, signIn)
	if err != nil {
		return nil, err
	}

	return &LoginResponse{
		AccessToken:   accessToken,
		RefreshToken:  refreshTokenValue,
		ExpiresIn:     int(s.cfg.AccessTokenExpiry.Seconds()),
		TokenType:     tokenTypeBearer,
		User:          userInfo,
		Organization:  newOrganizationInfo(resolvedOrg),
		Organizations: orgSummaries,
		LoginAction:   loginAction,
	}, nil
}

// newRefreshTokenRow builds the refresh-token row a completed login persists,
// tagged with the authentication method and the request provenance for
// forensics (that tag is what the sessions listing shows).
func (s *Service) newRefreshTokenRow(
	ctx context.Context,
	user *models.User,
	resolvedOrg *models.Organization,
	refreshTokenValue, method string,
	now time.Time,
	authContext Context,
) *models.UserToken {
	refreshToken := models.NewUserToken(user.UID, &resolvedOrg.UID, refreshTokenValue, models.TokenTypeRefresh)
	expiresAt := s.refreshTokenExpiry(ctx, resolvedOrg.UID, now, now)
	refreshToken.ExpiresAt = &expiresAt
	refreshToken.LastActiveAt = &now

	createdWith := authContext.ToMap()
	if createdWith == nil {
		createdWith = map[string]any{}
	}

	createdWith[keyMethod] = method
	refreshToken.Properties = models.JSONMap{
		keyCreatedWith: createdWith,
	}

	return refreshToken
}

// startSession persists the refresh-token row that BRINGS A SESSION INTO
// EXISTENCE, enforces the session cap, and records auth.login_succeeded.
//
// Every path that mints a real session must go through this function. It is
// the lowest choke point that all of them share — a session is exactly a
// `refresh`-type user_tokens row — and routing them all through one place is
// what makes "who logged in?" answerable. Emitting per-path instead was the
// first cut of spec 2026-08-21-09 and it silently missed federated logins,
// 2FA logins, org switches, registration confirmations, invitation
// acceptances and org creation.
//
// TestEverySessionMintingPathGoesThroughStartSession enforces this
// structurally, so a NEW session path added later cannot quietly skip the
// trail either.
func (s *Service) startSession(
	ctx context.Context,
	actor sessionActor,
	org *models.Organization,
	refreshToken *models.UserToken,
	role, method string,
	authContext Context,
) error {
	// No session can ever be minted from an impersonated request (spec
	// 2026-09-29-03). Switch-org, org creation and org rename all re-mint a
	// session for the caller; under an impersonation token that would hand the
	// admin a long-lived refresh token AS the target, which is exactly the
	// account takeover impersonation must never allow. Checked here, at the one
	// choke point every session path shares, rather than per route.
	if audit.ImpersonatorFromContext(ctx) != "" {
		return ErrImpersonationForbidden
	}

	// Same rule for a personal access token (spec 2026-10-28-01): it is bound
	// to one org, and a session would carry its holder into every org of the
	// owner, with a refresh token that outlives the PAT's revocation.
	if IsPATCredential(ctx) {
		return ErrPATForbidden
	}

	if err := s.db.CreateUserToken(ctx, refreshToken); err != nil {
		return err
	}

	s.enforceSessionCap(ctx, actor.UID)
	s.recordLoginSucceeded(ctx, actor, org, role, method, authContext)

	return nil
}

// enforceSessionCap prunes the user's active `refresh`-type sessions down to
// maxActiveSessions, soft-deleting the least-recently-active rows beyond the
// cap. Called after a new refresh-token row is created at every login-style
// path (password, OAuth, passkey, 2FA, registration, invite, switch-org).
//
// Best-effort: a listing or delete error is logged and swallowed. The user
// is already authenticated via the row just created, so failing the whole
// login over a cap-enforcement hiccup would be worse than temporarily
// exceeding the cap by one.
func (s *Service) enforceSessionCap(ctx context.Context, userUID string) {
	sessions, err := s.db.ListUserTokensByType(ctx, userUID, models.TokenTypeRefresh)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list sessions for cap enforcement", "error", err, "userUID", userUID)

		return
	}

	if len(sessions) <= maxActiveSessions {
		return
	}

	// Sort ascending by "activity" (LastActiveAt, falling back to CreatedAt
	// for a session that was minted but never refreshed) so the least
	// recently active rows are pruned first.
	activityOf := func(tok *models.UserToken) time.Time {
		if tok.LastActiveAt != nil {
			return *tok.LastActiveAt
		}

		return tok.CreatedAt
	}

	sort.Slice(sessions, func(i, j int) bool {
		return activityOf(sessions[i]).Before(activityOf(sessions[j]))
	})

	excess := len(sessions) - maxActiveSessions
	for _, tok := range sessions[:excess] {
		if _, delErr := s.db.DeleteUserToken(ctx, tok.UID); delErr != nil {
			slog.ErrorContext(ctx, "Failed to prune session over cap", "error", delErr, "tokenUID", tok.UID)
		}
	}
}

// resolveOrgPreference resolves the organization for login, treating orgSlug as a preference.
// Returns the resolved org (may be nil for no-org case), the user's role, the login action,
// and the list of available organizations.
func (s *Service) resolveOrgPreference(
	ctx context.Context, orgSlug string, user *models.User,
) (*models.Organization, string, LoginAction, []OrganizationSummary, error) {
	org, role, action, summaries, err := s.resolveOrgPreferenceFromMemberships(ctx, orgSlug, user)
	if err != nil {
		return nil, "", "", nil, err
	}

	// No org: settle the user (invitation, pattern, personal org) before the
	// login lands on /no-org (spec 2026-10-30-04).
	org, role, action, summaries = s.withPersonalOrg(ctx, user, org, role, action, summaries)

	return org, role, action, summaries, nil
}

// resolveOrgPreferenceFromMemberships is resolveOrgPreference on the user's
// current memberships only.
func (s *Service) resolveOrgPreferenceFromMemberships(
	ctx context.Context, orgSlug string, user *models.User,
) (*models.Organization, string, LoginAction, []OrganizationSummary, error) {
	// Super admins: resolve org normally (they can access any org)
	if user.SuperAdmin {
		return s.resolveOrgForSuperAdmin(ctx, orgSlug, user.UID)
	}

	// List all memberships for this user
	members, err := s.db.ListMembersByUser(ctx, user.UID)
	if err != nil {
		return nil, "", "", nil, err
	}

	orgSummaries := buildOrgSummaries(members)

	// If orgSlug provided, try to use it
	if orgSlug != "" {
		org, role, found := s.findMembershipBySlug(members, orgSlug)
		if found {
			return org, role, LoginActionDefault, orgSummaries, nil
		}

		// Org preference not matched, fall back to membership-based resolution
		return s.resolveFromMemberships(ctx, members, orgSummaries, user.UID)
	}

	// No orgSlug provided, use the default org resolution
	return s.resolveDefaultOrgForLogin(ctx, members, orgSummaries, user.UID)
}

// buildOrgSummaries creates OrganizationSummary entries from memberships.
func buildOrgSummaries(members []*models.OrganizationMember) []OrganizationSummary {
	summaries := make([]OrganizationSummary, 0, len(members))
	for _, member := range members {
		if member.Organization == nil {
			continue
		}

		summaries = append(summaries, OrganizationSummary{
			Slug:    member.Organization.Slug,
			Name:    member.Organization.Name,
			LogoURL: member.Organization.LogoURL,
			Role:    string(member.Role),
		})
	}

	return summaries
}

// resolveDefaultOrgForLogin resolves the default org when no orgSlug was provided.
func (s *Service) resolveDefaultOrgForLogin(
	ctx context.Context, members []*models.OrganizationMember,
	orgSummaries []OrganizationSummary, userUID string,
) (*models.Organization, string, LoginAction, []OrganizationSummary, error) {
	org, resolveErr := s.resolveDefaultOrg(ctx, userUID)
	if resolveErr != nil {
		if len(members) == 0 {
			return nil, "", LoginActionNoOrg, orgSummaries, nil
		}

		return nil, "", "", nil, resolveErr
	}

	role := findRoleInMembers(members, org.UID)

	return org, role, LoginActionDefault, orgSummaries, nil
}

// resolveFromMemberships resolves an org when the preferred org didn't match.
func (s *Service) resolveFromMemberships(
	ctx context.Context, members []*models.OrganizationMember,
	orgSummaries []OrganizationSummary, userUID string,
) (*models.Organization, string, LoginAction, []OrganizationSummary, error) {
	switch len(members) {
	case 0:
		return nil, "", LoginActionNoOrg, orgSummaries, nil
	case 1:
		return members[0].Organization, string(members[0].Role), LoginActionOrgRedirect, orgSummaries, nil
	default:
		org, _ := s.resolveDefaultOrg(ctx, userUID)
		if org == nil {
			org = members[0].Organization
		}

		role := findRoleInMembers(members, org.UID)

		return org, role, LoginActionOrgChoice, orgSummaries, nil
	}
}

// findRoleInMembers looks up the user's role in the given org from their memberships.
func findRoleInMembers(members []*models.OrganizationMember, orgUID string) string {
	for _, member := range members {
		if member.OrganizationUID == orgUID {
			return string(member.Role)
		}
	}

	return ""
}

// resolveOrgForSuperAdmin resolves the org for a super admin user.
func (s *Service) resolveOrgForSuperAdmin(
	ctx context.Context, orgSlug, userUID string,
) (*models.Organization, string, LoginAction, []OrganizationSummary, error) {
	role := RoleSuperAdmin

	// Build org summaries for super admin
	orgSummaries, err := s.getOrganizationsForUser(ctx, userUID)
	if err != nil {
		orgSummaries = nil
	}

	if orgSlug != "" {
		org, orgErr := s.db.GetOrganizationBySlug(ctx, orgSlug)
		if orgErr == nil {
			return org, role, LoginActionDefault, orgSummaries, nil
		}

		// Requested org doesn't exist — fall back with appropriate action
		return s.resolveOrgFallback(ctx, orgSummaries, role, userUID)
	}

	// No orgSlug provided, use default org
	org, _ := s.resolveDefaultOrg(ctx, userUID)
	if org == nil {
		return nil, role, LoginActionNoOrg, orgSummaries, nil
	}

	return org, role, LoginActionDefault, orgSummaries, nil
}

// resolveOrgFallback picks the best org and login action when the preferred org didn't match.
func (s *Service) resolveOrgFallback(
	ctx context.Context, orgSummaries []OrganizationSummary, role, userUID string,
) (*models.Organization, string, LoginAction, []OrganizationSummary, error) {
	switch len(orgSummaries) {
	case 0:
		return nil, role, LoginActionNoOrg, orgSummaries, nil
	case 1:
		org, _ := s.db.GetOrganizationBySlug(ctx, orgSummaries[0].Slug)
		if org == nil {
			return nil, role, LoginActionNoOrg, orgSummaries, nil
		}

		return org, role, LoginActionOrgRedirect, orgSummaries, nil
	default:
		org, _ := s.resolveDefaultOrg(ctx, userUID)
		if org == nil {
			org, _ = s.db.GetOrganizationBySlug(ctx, orgSummaries[0].Slug)
		}

		return org, role, LoginActionOrgChoice, orgSummaries, nil
	}
}

// findMembershipBySlug checks if the user has a membership for the given org slug.
func (s *Service) findMembershipBySlug(
	members []*models.OrganizationMember, orgSlug string,
) (*models.Organization, string, bool) {
	for _, member := range members {
		if member.Organization != nil && member.Organization.Slug == orgSlug {
			return member.Organization, string(member.Role), true
		}
	}

	return nil, "", false
}

// resolveDefaultOrg finds the default organization for a user.
// It checks the most recent refresh token first, then falls back to first membership.
func (s *Service) resolveDefaultOrg(ctx context.Context, userUID string) (*models.Organization, error) {
	// Try most recent refresh token
	tokens, err := s.db.ListUserTokensByType(ctx, userUID, models.TokenTypeRefresh)
	if err == nil && len(tokens) > 0 {
		// Find most recent by created_at
		var mostRecent *models.UserToken
		for _, t := range tokens {
			if t.OrganizationUID != nil && (mostRecent == nil || t.CreatedAt.After(mostRecent.CreatedAt)) {
				mostRecent = t
			}
		}

		if mostRecent != nil && mostRecent.OrganizationUID != nil {
			org, orgErr := s.db.GetOrganization(ctx, *mostRecent.OrganizationUID)
			if orgErr == nil {
				return org, nil
			}
		}
	}

	// Fallback: first membership
	members, err := s.db.ListMembersByUser(ctx, userUID)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if len(members) == 0 {
		return nil, ErrInvalidCredentials
	}

	org, err := s.db.GetOrganization(ctx, members[0].OrganizationUID)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	return org, nil
}

// Logout invalidates a refresh token.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	token, err := s.db.GetUserTokenByToken(ctx, refreshToken)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil // Token already deleted or doesn't exist
		}

		return err
	}

	if _, err = s.db.DeleteUserToken(ctx, token.UID); err != nil {
		return err
	}

	if token.OrganizationUID != nil {
		audit.Record(auditActorCtx(ctx, token.UserUID, Context{}), s.db, *token.OrganizationUID,
			models.EventTypeAuthLogout,
			audit.Target{Type: auditTargetUser, UID: token.UserUID}, nil)
	}

	return nil
}

// LogoutSession invalidates the refresh-token session row named by
// refreshUID, scoped to userUID: a forged or stale RefreshUID can never
// delete another user's row. This backs the default POST /auth/logout path
// (spec 2026-09-25-24) — without it, the cookie is cleared but the
// refresh-token row survives, so anyone holding the refresh token (also
// returned in the login/logout JSON body) keeps a live sliding session after
// "logout".
func (s *Service) LogoutSession(ctx context.Context, userUID, refreshUID string) error {
	token, err := s.db.GetUserToken(ctx, refreshUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil // Already gone — nothing to do.
		}

		return err
	}

	if token.UserUID != userUID || token.Type != models.TokenTypeRefresh {
		// Not this user's refresh-token row — nothing to delete.
		return nil
	}

	if _, err = s.db.DeleteUserToken(ctx, token.UID); err != nil {
		return err
	}

	if token.OrganizationUID != nil {
		audit.Record(auditActorCtx(ctx, token.UserUID, Context{}), s.db, *token.OrganizationUID,
			models.EventTypeAuthLogout,
			audit.Target{Type: auditTargetUser, UID: token.UserUID}, nil)
	}

	return nil
}

// LogoutUser invalidates all refresh tokens for a user across all orgs.
func (s *Service) LogoutUser(ctx context.Context, userUID string) (*LogoutResponse, error) {
	// Verify user exists
	_, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	// Get all refresh tokens for user
	tokens, err := s.db.ListUserTokensByType(ctx, userUID, models.TokenTypeRefresh)
	if err != nil {
		return nil, err
	}

	// Delete all refresh tokens
	deleted := 0

	for _, token := range tokens {
		if _, deleteErr := s.db.DeleteUserToken(ctx, token.UID); deleteErr != nil {
			slog.ErrorContext(ctx, "Failed to delete refresh token", "error", deleteErr, "tokenUID", token.UID)

			continue
		}

		deleted++
	}

	// Tear down any OAuth-issued MCP refresh grants for this user too, so a
	// full logout also invalidates connectors authorized via the OAuth flow.
	s.revokeUserTokensOfType(ctx, userUID, models.TokenTypeOAuthRefresh)

	return &LogoutResponse{
		Success:       true,
		TokensDeleted: deleted,
	}, nil
}

// LogoutOtherSessions deletes every `refresh`-type session row for the user
// EXCEPT the one identified by currentRefreshUID (the caller's own session).
// Unlike LogoutUser, the caller's own session survives — this is a "sign out
// other devices" action, not a logout, and the caller's access token remains
// valid until it naturally expires (its own refresh-token row was never
// touched).
func (s *Service) LogoutOtherSessions(ctx context.Context, userUID, currentRefreshUID string) (*LogoutResponse, error) {
	// Verify user exists
	_, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	tokens, err := s.db.ListUserTokensByType(ctx, userUID, models.TokenTypeRefresh)
	if err != nil {
		return nil, err
	}

	deleted := 0

	for _, token := range tokens {
		if token.UID == currentRefreshUID {
			continue // Spare the caller's own session.
		}

		if _, deleteErr := s.db.DeleteUserToken(ctx, token.UID); deleteErr != nil {
			slog.ErrorContext(ctx, "Failed to delete other session", "error", deleteErr, "tokenUID", token.UID)

			continue
		}

		deleted++
	}

	return &LogoutResponse{
		Success:       true,
		TokensDeleted: deleted,
	}, nil
}

// roleForOrg resolves a user's role within orgUID: super admins bypass
// membership entirely; everyone else must have a membership row, or
// ErrUserNotFound is returned (matches the historical behavior of the
// inline checks this factors out of Refresh/SwitchOrg-style flows).
func (s *Service) roleForOrg(ctx context.Context, user *models.User, orgUID string) (string, error) {
	if user.SuperAdmin {
		return RoleSuperAdmin, nil
	}

	membership, err := s.db.GetMemberByUserAndOrg(ctx, user.UID, orgUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrUserNotFound
		}

		return "", err
	}

	return string(membership.Role), nil
}

// resolveSessionMaxDuration returns the effective hard cap on session
// lifetime for orgUID: an org-scoped auth.session_max_duration parameter
// override (spec B.2), falling back to the system-wide value in
// s.fullCfg.Auth.SessionMaxDuration (systemconfig.KeySessionMaxDuration —
// applied onto the LIVE *config.Config by the startup overlay and editable
// at runtime via PUT /api/v1/system/parameters, effective on restart). It
// MUST be read from fullCfg, not the frozen s.cfg copy: the overlay runs
// after NewService, so s.cfg.SessionMaxDuration is stale (this was the
// original bug — a system-wide cap set via env/DB was silently ignored).
// Falls back to 0 (no cap — today's behavior, only the sliding
// RefreshTokenExpiry idle window applies). orgUID may be empty (no org
// resolved yet) — that's simply "no org override to check."
//
// A per-call DB read for the org override is fine: this is only invoked at
// refresh-token mint/slide time, which is rare compared to request volume.
// Cache like patCacheTTL if that ever shows up in a profile.
func (s *Service) resolveSessionMaxDuration(ctx context.Context, orgUID string) time.Duration {
	if orgUID != "" {
		param, err := s.db.GetOrgParameter(ctx, orgUID, string(systemconfig.KeySessionMaxDuration))
		if err != nil {
			slog.WarnContext(ctx, "failed to read org session_max_duration override; falling back to system default",
				"error", err, "orgUID", orgUID)
		} else if seconds, ok := parseParamSeconds(param); ok && seconds > 0 {
			return time.Duration(seconds) * time.Second
		}
	}

	return s.fullCfg.Auth.SessionMaxDuration
}

// parseParamSeconds extracts an integer seconds value from a parameter row's
// JSON value (stored as {"value": <number>} by Set{Org,System}Parameter).
// Returns false for a nil param (no override set) or an unparseable value.
func parseParamSeconds(param *models.Parameter) (int, bool) {
	if param == nil {
		return 0, false
	}

	switch v := param.Value["value"].(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	default:
		return 0, false
	}
}

// refreshTokenExpiry computes a refresh-token row's expires_at for a mint
// (loginTime == now) or slide (loginTime == the row's original CreatedAt)
// operation: now + cfg.RefreshTokenExpiry (the sliding idle window this
// already was), capped to loginTime + session_max_duration when an org or
// system override sets an absolute maximum session lifetime (spec B.3 —
// "measured from login", so sliding can never extend a session past the
// cap). This is the single replacement for every direct
// s.cfg.RefreshTokenExpiry read at mint/slide sites.
func (s *Service) refreshTokenExpiry(ctx context.Context, orgUID string, loginTime, now time.Time) time.Time {
	slidingExpiry := now.Add(s.cfg.RefreshTokenExpiry)

	maxDuration := s.resolveSessionMaxDuration(ctx, orgUID)
	if maxDuration <= 0 {
		return slidingExpiry
	}

	if hardCap := loginTime.Add(maxDuration); hardCap.Before(slidingExpiry) {
		return hardCap
	}

	return slidingExpiry
}

// slideSessionExpiry extends a refresh-token row's expires_at to
// now + refresh_token_expiry on activity, so an active session never hits
// the idle TTL. Gated by the same hourly write granularity already used for
// last_active_at elsewhere (ValidatePATToken) — no write amplification on
// rapid-fire refreshes (e.g. several tabs refreshing close together).
// Best-effort: a write failure is logged and swallowed, matching the
// existing last_active_at update it replaces.
func (s *Service) slideSessionExpiry(ctx context.Context, token *models.UserToken) {
	now := time.Now()

	if token.LastActiveAt != nil && now.Sub(*token.LastActiveAt) <= time.Hour {
		return
	}

	orgUID := ""
	if token.OrganizationUID != nil {
		orgUID = *token.OrganizationUID
	}

	newExpiresAt := s.refreshTokenExpiry(ctx, orgUID, token.CreatedAt, now)
	update := models.UserTokenUpdate{LastActiveAt: &now, ExpiresAt: &newExpiresAt}

	if updateErr := s.db.UpdateUserToken(ctx, token.UID, update); updateErr != nil {
		slog.ErrorContext(ctx, "Failed to update token last_active_at/expires_at", "error", updateErr, "tokenUID", token.UID)
	}
}

// Refresh generates a new access token using a valid refresh token.
// The org is derived from the refresh token itself.
func (s *Service) Refresh(ctx context.Context, refreshTokenValue string) (*LoginResponse, error) {
	// Get refresh token
	token, err := s.db.GetUserTokenByToken(ctx, refreshTokenValue)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvalidToken
		}

		return nil, err
	}

	// Verify token is a refresh token and not expired
	if token.Type != models.TokenTypeRefresh {
		return nil, ErrInvalidToken
	}

	if token.ExpiresAt != nil && time.Now().After(*token.ExpiresAt) {
		return nil, ErrTokenExpired
	}

	if token.OrganizationUID == nil {
		return nil, ErrInvalidToken
	}

	// Get organization from token
	org, err := s.db.GetOrganization(ctx, *token.OrganizationUID)
	if err != nil {
		return nil, ErrInvalidToken
	}

	// Get user
	user, err := s.db.GetUser(ctx, token.UserUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	// Get role from membership (super admins bypass)
	role, err := s.roleForOrg(ctx, user, org.UID)
	if err != nil {
		return nil, err
	}

	// Generate new access token, bound to the refresh-token row that issued it.
	// It carries the session's sign-in (time and second factor), never the
	// time of this refresh.
	signIn := signInOf(token)

	accessToken, err := s.generateAccessToken(user.UID, org.Slug, role, token.UID, user.Demo, signIn) //nolint:contextcheck,lll // own context
	if err != nil {
		return nil, err
	}

	s.slideSessionExpiry(ctx, token)

	return &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshTokenValue,
		ExpiresIn:    int(s.cfg.AccessTokenExpiry.Seconds()),
		TokenType:    tokenTypeBearer,
		User:         s.sessionUserInfo(ctx, user, role, org, signIn.mfa),
		Organization: newOrganizationInfo(org),
	}, nil
}

// PATTokenPrefix is the literal prefix every personal access token carries. It
// is what distinguishes a PAT from a session JWT without parsing either, both
// for validation routing here and for audit actor classification in
// middleware.actorTypeForToken.
const PATTokenPrefix = "pat_"

// ValidateToken validates a JWT or PAT token and returns its claims.
func (s *Service) ValidateToken(ctx context.Context, tokenString string) (*Claims, error) {
	// Check if it's a PAT token
	if strings.HasPrefix(tokenString, PATTokenPrefix) {
		return s.ValidatePATToken(ctx, tokenString)
	}

	// Validate JWT token. Only bearer tokens are signed with the raw secret;
	// the purpose check still refuses a non-bearer token (2FA temp token,
	// passkey session) an older replica signed with it during a rollout.
	var parsedClaims bearerClaims

	token, err := jwt.ParseWithClaims(tokenString, &parsedClaims, s.jwtKeyFunc(ctx, ""),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(jwtIssuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}

	if parsedClaims.Purpose != "" {
		return nil, ErrInvalidToken
	}

	claims := parsedClaims.Claims

	return &claims, nil
}

// bearerClaims is what ValidateToken parses a JWT into: Claims plus the
// purpose tag every non-bearer token carries, so such a token is refused
// even when it is signed with the bearer key.
type bearerClaims struct {
	Claims
	Purpose string `json:"purpose"`
}

// ValidatePATToken validates a Personal Access Token.
//
//nolint:cyclop,funlen
func (s *Service) ValidatePATToken(ctx context.Context, patToken string) (*Claims, error) {
	// The cache is keyed by the token's hash, never the token itself.
	cacheKey := models.HashUserToken(patToken)

	// Check cache first
	if claims, ok := s.cachedPAT(cacheKey); ok {
		return claims, nil
	}

	// Read the generation before the database: an eviction between here and
	// the insert below makes the insert a no-op.
	gen := s.patCacheGen.Load()

	// Query database for PAT
	token, err := s.db.GetUserTokenByToken(ctx, patToken)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvalidToken
		}

		return nil, err
	}

	// Verify token is a PAT and not expired
	if token.Type != models.TokenTypePAT {
		return nil, ErrInvalidToken
	}

	if token.ExpiresAt != nil && time.Now().After(*token.ExpiresAt) {
		return nil, ErrTokenExpired
	}

	// PATs must be org-scoped
	if token.OrganizationUID == nil {
		return nil, ErrInvalidToken
	}

	// Get user and organization
	user, err := s.db.GetUser(ctx, token.UserUID)
	if err != nil {
		return nil, ErrUserNotFound
	}

	org, err := s.db.GetOrganization(ctx, *token.OrganizationUID)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	// Get role from membership (super admins bypass)
	var role string
	if user.SuperAdmin {
		role = RoleSuperAdmin
	} else {
		membership, memberErr := s.db.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
		if memberErr != nil {
			if errors.Is(memberErr, sql.ErrNoRows) {
				return nil, ErrUserNotFound
			}

			return nil, memberErr
		}

		role = string(membership.Role)
	}

	// Update last used timestamp (with hourly precision to reduce DB writes)
	now := time.Now()
	if token.LastActiveAt == nil || now.Sub(*token.LastActiveAt) > time.Hour {
		if updateErr := s.db.UpdateUserToken(ctx, token.UID, models.UserTokenUpdate{LastActiveAt: &now}); updateErr != nil {
			slog.ErrorContext(ctx, "Failed to update PAT last_active_at", "error", updateErr, "tokenUID", token.UID)
		}
	}

	var expiresAt *jwt.NumericDate
	if token.ExpiresAt != nil {
		expiresAt = jwt.NewNumericDate(*token.ExpiresAt)
	}

	claims := &Claims{
		UserUID: user.UID,
		OrgSlug: org.Slug,
		Role:    role,
		// A personal access token owned by the demo user IS a demo session:
		// the same allowlist applies to it, which is what would make a
		// published demo API key safe (spec 2026-09-06-02).
		Demo:   user.Demo,
		Scopes: scopesFromProperties(token.Properties),
		pat:    true,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: expiresAt,
			IssuedAt:  jwt.NewNumericDate(token.CreatedAt),
			Issuer:    jwtIssuer,
		},
	}

	if s.patFillHook != nil {
		s.patFillHook()
	}

	s.storePAT(cacheKey, claims, token.ExpiresAt, gen)

	return claims, nil
}

// GetUserInfo returns information about the current user.
// orgSlug is extracted from the JWT claims.
func (s *Service) GetUserInfo(ctx context.Context, claims *Claims) (*MeResponse, error) {
	// Zero-org session: the token carries no org slug — the user belongs to no
	// organization yet (a fresh sign-up who hasn't created/joined one, or a
	// user removed from their last org). This is a legitimate state, exactly as
	// completeLogin's resolvedOrg==nil branch treats it, so resolve the user's
	// info WITHOUT an org rather than 401ing on a GetOrganizationBySlug("")
	// miss (which would silently destroy the session on the next page load).
	if claims.OrgSlug == "" {
		return s.getUserInfoNoOrg(ctx, claims)
	}

	org, err := s.db.GetOrganizationBySlug(ctx, claims.OrgSlug)
	if err != nil {
		// The org the token names is gone (deleted while this tab was open, or
		// while a token minted for it was still in a client's hands). That is
		// not an authentication failure: the USER is still perfectly
		// authenticated, they simply no longer have that org context. Falling
		// through to the zero-org response degrades the session instead of
		// destroying it — handleUserInfoError maps ErrOrganizationNotFound to
		// 401, so returning it here would log the user out on a plain reload
		// right after they deleted their own organization (issue #206).
		if errors.Is(err, sql.ErrNoRows) {
			return s.getUserInfoNoOrg(ctx, claims)
		}

		return nil, err
	}

	user, err := s.db.GetUser(ctx, claims.UserUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	// Get role from membership (super admins bypass)
	var role string
	if user.SuperAdmin {
		role = RoleSuperAdmin
	} else {
		membership, memberErr := s.db.GetMemberByUserAndOrg(ctx, claims.UserUID, org.UID)
		if memberErr != nil {
			if errors.Is(memberErr, sql.ErrNoRows) {
				return nil, ErrUserNotFound
			}

			return nil, memberErr
		}

		role = string(membership.Role)
	}

	orgs, err := s.getOrganizationsForUser(ctx, claims.UserUID)
	if err != nil {
		return nil, err
	}

	pending, err := s.listPendingMembershipRequests(ctx, claims.UserUID)
	if err != nil {
		return nil, err
	}

	passkeys, _ := s.db.ListUserPasskeysByUser(ctx, user.UID)
	hasPassword := user.PasswordHash != nil && *user.PasswordHash != ""

	return &MeResponse{
		User:                      s.sessionUserInfo(ctx, user, role, org, claims.sessionProvedSecondFactor()),
		Organization:              newOrganizationInfo(org),
		Organizations:             orgs,
		TOTPEnabled:               user.TOTPEnabled,
		PasskeyCount:              len(passkeys),
		HasPassword:               hasPassword,
		PendingMembershipRequests: pending,
	}, nil
}

// getUserInfoNoOrg builds the /auth/me response for a zero-org session (empty
// OrgSlug claim). It skips the org / membership-role lookups entirely and
// returns a nil Organization. The role is derived from the user alone: a plain
// no-org user has an empty role (mirroring the login response's no-org branch,
// which the dashboard's /no-org page already renders correctly), while a
// superadmin keeps their global role.
func (s *Service) getUserInfoNoOrg(ctx context.Context, claims *Claims) (*MeResponse, error) {
	user, err := s.db.GetUser(ctx, claims.UserUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	role := ""
	if user.SuperAdmin {
		role = RoleSuperAdmin
	}

	orgs, err := s.getOrganizationsForUser(ctx, claims.UserUID)
	if err != nil {
		return nil, err
	}

	pending, err := s.listPendingMembershipRequests(ctx, claims.UserUID)
	if err != nil {
		return nil, err
	}

	passkeys, _ := s.db.ListUserPasskeysByUser(ctx, user.UID)
	hasPassword := user.PasswordHash != nil && *user.PasswordHash != ""

	return &MeResponse{
		User:                      newUserInfo(user, role),
		Organization:              nil,
		Organizations:             orgs,
		TOTPEnabled:               user.TOTPEnabled,
		PasskeyCount:              len(passkeys),
		HasPassword:               hasPassword,
		PendingMembershipRequests: pending,
	}, nil
}

// UpdateProfile updates the current user's profile fields. Every field is
// optional: a preferences-only PATCH is as valid as a name-only one.
func (s *Service) UpdateProfile(ctx context.Context, claims *Claims, req UpdateProfileRequest) (*MeResponse, error) {
	// Preferences and the username are validated before anything is written, so
	// a refused field never leaves a half-applied email change behind.
	var prefs *models.UserPreferences

	if req.Preferences != nil {
		user, err := s.db.GetUser(ctx, claims.UserUID)
		if err != nil || user == nil {
			return nil, ErrUserNotFound
		}

		if prefs, err = mergePreferences(user.Preferences, req.Preferences); err != nil {
			return nil, err
		}
	}

	username, err := s.prepareUsernameChange(ctx, claims, req.Username)
	if err != nil {
		return nil, err
	}

	if req.Email != nil {
		// A changed email is applied together with the name and the username, in
		// one UPDATE.
		changed, err := s.changeOwnEmail(ctx, claims, req, username)
		if err != nil {
			return nil, err
		}

		if changed {
			req.Name = nil
			username = nil
		}
	}

	if req.Name == nil && prefs == nil && username == nil {
		return s.GetUserInfo(ctx, claims)
	}

	update := models.UserUpdate{
		Name:        req.Name,
		Preferences: prefs,
	}

	if err := s.updateProfileFields(ctx, claims.UserUID, &update, username); err != nil {
		return nil, err
	}

	return s.GetUserInfo(ctx, claims)
}

// getOrganizationsForUser returns the list of organizations a user belongs to.
func (s *Service) getOrganizationsForUser(ctx context.Context, userUID string) ([]OrganizationSummary, error) {
	members, err := s.db.ListMembersByUser(ctx, userUID)
	if err != nil {
		return nil, err
	}

	orgs := make([]OrganizationSummary, 0, len(members))

	for _, member := range members {
		if member.Organization == nil {
			continue
		}

		orgs = append(orgs, OrganizationSummary{
			Slug:    member.Organization.Slug,
			Name:    member.Organization.Name,
			LogoURL: member.Organization.LogoURL,
			Role:    string(member.Role),
		})
	}

	return orgs, nil
}

// tokenToInfo projects a models.UserToken into the API's TokenInfo shape.
// callerRefreshUID is the requesting user's own Claims.RefreshUID (empty for
// PAT-authenticated callers) — used to flag isCurrent on the caller's own
// session (refresh) row or OAuth grant (oauth_refresh) row; orgSlug is filled
// in by the caller when known (org-scoped listing already has it in hand; the
// all-orgs listing resolves it per-token).
func tokenToInfo(tok *models.UserToken, orgSlug, callerRefreshUID string) TokenInfo {
	name := ""
	if tok.Properties != nil {
		if n, ok := tok.Properties[keyName].(string); ok {
			name = n
		}
	}

	info := TokenInfo{
		UID:          tok.UID,
		Name:         name,
		Type:         string(tok.Type),
		OrgSlug:      orgSlug,
		CreatedAt:    tok.CreatedAt,
		LastUsedAt:   tok.LastActiveAt,
		LastActiveAt: tok.LastActiveAt,
		ExpiresAt:    tok.ExpiresAt,
		Scopes:       scopesFromProperties(tok.Properties),
		// A refresh (session) or oauth_refresh (grant) row whose uid matches the
		// caller's RefreshUID is the credential the caller is riding on. PATs
		// never back a RefreshUID, so they can never be flagged current.
		IsCurrent: callerRefreshUID != "" && tok.UID == callerRefreshUID &&
			(tok.Type == models.TokenTypeRefresh || tok.Type == models.TokenTypeOAuthRefresh),
	}

	info.CreatedWith = extractCreatedWith(tok.Properties)

	return info
}

// extractCreatedWith projects a user_tokens row's properties.created_with
// map (JSON-decoded to map[string]any) into the camelCase TokenCreatedWith
// struct the API returns. Returns nil when the row has no such metadata
// (predates this field, or is a token type that never recorded it).
func extractCreatedWith(properties map[string]any) *TokenCreatedWith {
	if properties == nil {
		return nil
	}

	raw, ok := properties[keyCreatedWith].(map[string]any)
	if !ok {
		return nil
	}

	createdWith := &TokenCreatedWith{}
	if method, ok := raw[keyMethod].(string); ok {
		createdWith.Method = method
	}

	if userAgent, ok := raw["userAgent"].(string); ok {
		createdWith.UserAgent = userAgent
	}

	if remoteAddr, ok := raw["remoteAddr"].(string); ok {
		createdWith.RemoteAddr = remoteAddr
	}

	if createdWith.Method == "" && createdWith.UserAgent == "" && createdWith.RemoteAddr == "" {
		return nil
	}

	return createdWith
}

// GetUserTokens returns a list of tokens for a user, org-scoped.
// callerRefreshUID is the caller's own Claims.RefreshUID (empty for PATs),
// used to flag isCurrent on the caller's own session row.
func (s *Service) GetUserTokens(
	ctx context.Context, orgSlug, userUID, tokenType, callerRefreshUID string,
) (*TokenListResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	// Check membership (super admins bypass)
	if !user.SuperAdmin {
		_, memberErr := s.db.GetMemberByUserAndOrg(ctx, userUID, org.UID)
		if memberErr != nil {
			if errors.Is(memberErr, sql.ErrNoRows) {
				return nil, ErrUserNotFound
			}

			return nil, memberErr
		}
	}

	var tokens []*models.UserToken
	if tokenType != "" {
		tokens, err = s.db.ListUserTokensByType(ctx, userUID, models.TokenType(tokenType))
	} else {
		tokens, err = s.db.ListUserTokens(ctx, userUID)
	}

	if err != nil {
		return nil, err
	}

	// Filter out expired tokens and convert to response format
	result := make([]TokenInfo, 0, len(tokens))
	now := time.Now()

	for _, tok := range tokens {
		if tok.ExpiresAt != nil && now.After(*tok.ExpiresAt) {
			continue // Skip expired tokens
		}

		result = append(result, tokenToInfo(tok, orgSlug, callerRefreshUID))
	}

	return &TokenListResponse{Data: result}, nil
}

// CreatePAT creates a new Personal Access Token.
func (s *Service) CreatePAT(
	ctx context.Context, orgSlug, userUID string, req CreateTokenRequest,
) (*CreateTokenResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if err = ValidatePATScopes(req.Scopes); err != nil {
		return nil, err
	}

	// Check membership (super admins bypass)
	if !user.SuperAdmin {
		member, memberErr := s.db.GetMemberByUserAndOrg(ctx, userUID, org.UID)
		if memberErr != nil {
			if errors.Is(memberErr, sql.ErrNoRows) {
				return nil, ErrUserNotFound
			}

			return nil, memberErr
		}

		// Every evidence route is admin-only (spec 2026-12-16-33): a token a
		// member creates would answer 403 everywhere.
		if IsEvidenceScopes(req.Scopes) && !member.Role.AtLeast(models.MemberRoleAdmin) {
			return nil, ErrEvidenceTokenForbidden
		}
	}

	// Generate PAT token value
	tokenValue, err := s.generatePATToken()
	if err != nil {
		return nil, err
	}

	token := models.NewUserToken(userUID, &org.UID, tokenValue, models.TokenTypePAT)
	token.Properties = models.JSONMap{keyName: req.Name}

	if len(req.Scopes) > 0 {
		// Stored as []any so json round-trips through JSONMap cleanly.
		scopes := make([]any, len(req.Scopes))
		for i, s := range req.Scopes {
			scopes[i] = s
		}
		token.Properties[keyScopes] = scopes
	}

	token.ExpiresAt = req.ExpiresAt

	if err := s.db.CreateUserToken(ctx, token); err != nil {
		return nil, err
	}

	// Name and prefix only. The token VALUE is the credential; storing it —
	// or any suffix of it — in a table org admins can read would make the
	// audit trail a credential store.
	audit.Record(ctx, s.db, org.UID, models.EventTypeAuthTokenCreated,
		audit.Target{Type: auditTargetToken, UID: token.UID, Name: req.Name},
		models.JSONMap{
			"token_kind":   "pat",
			"token_name":   req.Name,
			"token_prefix": tokenDisplayPrefix(tokenValue),
			"scope_count":  len(req.Scopes),
			"scopes":       auditScopes(req.Scopes),
		})

	return &CreateTokenResponse{
		UID:       token.UID,
		Token:     tokenValue,
		Name:      req.Name,
		ExpiresAt: token.ExpiresAt,
		CreatedAt: token.CreatedAt,
	}, nil
}

// auditScopes is the scope list of a new PAT as the audit payload stores it:
// always a list, empty for a full-access token.
func auditScopes(scopes []string) []any {
	out := make([]any, 0, len(scopes))
	for _, scope := range scopes {
		out = append(out, scope)
	}

	return out
}

// tokenDisplayPrefix returns the leading, non-secret slice of a token value —
// enough for a human to match a trail entry against the token list, far too
// little to authenticate with. The 8 characters after the "pat_" marker are
// well under the entropy needed to guess the rest.
func tokenDisplayPrefix(value string) string {
	const prefixLen = len(PATTokenPrefix) + 8

	if len(value) <= prefixLen {
		return value
	}

	return value[:prefixLen]
}

// RevokeToken revokes (deletes) a user token. User-scoped, no org check: use
// RevokeTokenAs for a request, so a personal access token stays in its org.
func (s *Service) RevokeToken(ctx context.Context, userUID, tokenUID string) error {
	return s.revokeToken(ctx, userUID, tokenUID, "")
}

// RevokeTokenAs revokes a token of the caller. A personal access token is
// bound to one org (spec 2026-12-21-02): it may revoke itself and the other
// tokens of its org, but a token of another org, or of no org, answers
// ErrTokenNotFound, as someone else's token does.
func (s *Service) RevokeTokenAs(ctx context.Context, caller *Claims, tokenUID string) error {
	if !isPATCaller(ctx, caller) {
		return s.revokeToken(ctx, caller.UserUID, tokenUID, "")
	}

	org, err := s.db.GetOrganizationBySlug(ctx, caller.OrgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTokenNotFound
		}

		return err
	}

	return s.revokeToken(ctx, caller.UserUID, tokenUID, org.UID)
}

// isPATCaller reports whether the request authenticated with a personal
// access token, from the claims or from the request context.
func isPATCaller(ctx context.Context, caller *Claims) bool {
	return caller.IsPAT() || IsPATCredential(ctx)
}

// revokeToken deletes the token tokenUID of userUID. A non-empty boundOrgUID
// refuses a token that is not bound to that org.
func (s *Service) revokeToken(ctx context.Context, userUID, tokenUID, boundOrgUID string) error {
	token, err := s.db.GetUserToken(ctx, tokenUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTokenNotFound
		}

		return err
	}

	// Verify token belongs to the user
	if token.UserUID != userUID {
		return ErrTokenNotFound
	}

	if boundOrgUID != "" && (token.OrganizationUID == nil || *token.OrganizationUID != boundOrgUID) {
		return ErrTokenNotFound
	}

	if token.Type == models.TokenTypePAT {
		// A PAT revoke should also tear down OAuth-issued MCP refresh grants for
		// the user, matching the spec's "revocation on logout/PAT-revoke".
		s.revokeUserTokensOfType(ctx, userUID, models.TokenTypeOAuthRefresh)
	}

	if _, err = s.db.DeleteUserToken(ctx, tokenUID); err != nil {
		return err
	}

	// Evict only once the row is gone: a lookup racing this revocation then
	// either reads no row, or is refused the insert by the generation bump.
	// The other replicas evict on the broadcast; this one never waits for it.
	if token.Type == models.TokenTypePAT {
		s.evictPAT(token.TokenHash)
		s.broadcastPATRevoked(ctx, token.TokenHash)
	}

	if token.OrganizationUID != nil {
		audit.Record(ctx, s.db, *token.OrganizationUID, models.EventTypeAuthTokenRevoked,
			audit.Target{Type: auditTargetToken, UID: token.UID, Name: stringFromMap(token.Properties, keyName)},
			models.JSONMap{
				"token_kind": string(token.Type),
				"token_name": stringFromMap(token.Properties, keyName),
			})
	}

	return nil
}

// switchOrgTarget resolves the organization a switch-org request names. A
// renamed organization's previous slug resolves to the organization itself,
// exactly as middleware.OrgSlugRedirect does for every org-scoped route: a tab
// still showing the old URL right after a rename (the owner's own tab, between
// adopting the re-minted session and navigating, or any other open tab) asks
// to switch to the slug it sees. Answering that with ErrOrganizationNotFound
// (a 401 on this endpoint) used to log the owner out of the org they had just
// renamed (solidping-business#81). Membership is still checked by the caller,
// and the alias is already public through the redirect, so nothing leaks.
func (s *Service) switchOrgTarget(ctx context.Context, slug string) (*models.Organization, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, slug)
	if err == nil {
		return org, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	aliased, aliasErr := s.db.GetOrganizationByPreviousSlug(ctx, slug)
	if aliasErr != nil && !errors.Is(aliasErr, sql.ErrNoRows) {
		return nil, aliasErr
	}

	if aliased == nil || aliasErr != nil {
		return nil, ErrOrganizationNotFound
	}

	return aliased, nil
}

// SwitchOrg switches the user's current organization context.
// It verifies membership and mints new tokens scoped to the target org.
func (s *Service) SwitchOrg(
	ctx context.Context, userUID, targetOrgSlug string, authContext Context,
) (*LoginResponse, error) {
	org, err := s.switchOrgTarget(ctx, targetOrgSlug)
	if err != nil {
		return nil, err
	}

	// Get user
	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if err = refuseAgentAccount(user); err != nil {
		return nil, err
	}

	// Check membership (super admins bypass)
	var role string
	if user.SuperAdmin {
		role = RoleSuperAdmin
	} else {
		membership, memberErr := s.db.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
		if memberErr != nil {
			if errors.Is(memberErr, sql.ErrNoRows) {
				return nil, ErrInvalidCredentials
			}

			return nil, memberErr
		}

		role = string(membership.Role)
	}

	// Generate refresh token, scoped to the target org. Minting a fresh
	// refresh-token row (rather than mutating the caller's existing one) is
	// the switch-org fix from the spec: a subsequent background refresh
	// reads whichever refresh token the client is holding, and once the
	// client persists this new one it reproduces the switched-to org rather
	// than silently flipping back to the login-time org.
	now := time.Now()

	refreshTokenValue, err := s.generateRefreshToken()
	if err != nil {
		return nil, err
	}

	// Store refresh token in database
	refreshToken := models.NewUserToken(user.UID, &org.UID, refreshTokenValue, models.TokenTypeRefresh)
	expiresAt := s.refreshTokenExpiry(ctx, org.UID, now, now)
	refreshToken.ExpiresAt = &expiresAt
	refreshToken.LastActiveAt = &now
	refreshToken.Properties = models.JSONMap{
		keyCreatedWith: authContext.ToMap(),
	}

	// An org switch is not a sign-in: the new session keeps the caller's.
	signIn := callerSignIn(ctx)
	stampSignIn(refreshToken, signIn)

	if err = s.startSession(
		ctx, actorFromUser(user), org, refreshToken, role, AuthMethodSwitchOrg, authContext,
	); err != nil {
		return nil, err
	}

	// Generate access token, bound to the new refresh-token row.
	accessToken, err := s.generateAccessToken(user.UID, org.Slug, role, refreshToken.UID, user.Demo, signIn) //nolint:contextcheck,lll // own context
	if err != nil {
		return nil, err
	}

	return &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshTokenValue,
		ExpiresIn:    int(s.cfg.AccessTokenExpiry.Seconds()),
		TokenType:    tokenTypeBearer,
		User:         s.sessionUserInfo(ctx, user, role, org, signIn.mfa),
		Organization: newOrganizationInfo(org),
	}, nil
}

// GetAllUserTokensAs lists the caller's tokens. A session sees every org; a
// personal access token sees only the tokens of the org it is bound to (spec
// 2026-12-21-02), since the others carry where and from what its owner signs
// in to the orgs it cannot reach.
func (s *Service) GetAllUserTokensAs(
	ctx context.Context, caller *Claims, tokenType string,
) (*TokenListResponse, error) {
	resp, err := s.GetAllUserTokens(ctx, caller.UserUID, tokenType, caller.RefreshUID)
	if err != nil || !isPATCaller(ctx, caller) {
		return resp, err
	}

	kept := make([]TokenInfo, 0, len(resp.Data))

	for i := range resp.Data {
		if resp.Data[i].OrgSlug != "" && resp.Data[i].OrgSlug == caller.OrgSlug {
			kept = append(kept, resp.Data[i])
		}
	}

	resp.Data = kept

	return resp, nil
}

// GetAllUserTokens returns all tokens for a user across all orgs (for
// root-level listing). callerRefreshUID is the caller's own
// Claims.RefreshUID (empty for PATs), used to flag isCurrent.
func (s *Service) GetAllUserTokens(
	ctx context.Context, userUID, tokenType, callerRefreshUID string,
) (*TokenListResponse, error) {
	var tokens []*models.UserToken
	var err error

	if tokenType != "" {
		tokens, err = s.db.ListUserTokensByType(ctx, userUID, models.TokenType(tokenType))
	} else {
		tokens, err = s.db.ListUserTokens(ctx, userUID)
	}

	if err != nil {
		return nil, err
	}

	// Build org UID -> slug map for all referenced orgs
	orgSlugs := make(map[string]string)
	for _, tok := range tokens {
		if tok.OrganizationUID != nil {
			if _, exists := orgSlugs[*tok.OrganizationUID]; !exists {
				org, orgErr := s.db.GetOrganization(ctx, *tok.OrganizationUID)
				if orgErr == nil {
					orgSlugs[*tok.OrganizationUID] = org.Slug
				}
			}
		}
	}

	// Filter out expired tokens and convert to response format
	result := make([]TokenInfo, 0, len(tokens))
	now := time.Now()

	for _, tok := range tokens {
		if tok.ExpiresAt != nil && now.After(*tok.ExpiresAt) {
			continue // Skip expired tokens
		}

		orgSlug := ""
		if tok.OrganizationUID != nil {
			orgSlug = orgSlugs[*tok.OrganizationUID]
		}

		result = append(result, tokenToInfo(tok, orgSlug, callerRefreshUID))
	}

	return &TokenListResponse{Data: result}, nil
}

// generateAccessToken mints an access-token JWT. refreshUID is the
// user_tokens.uid of the refresh-token row this access token is bound to —
// pass "" when there is no such row (no-org login, PAT validation, 2FA temp
// tokens). demo is the owning user's users.demo flag, which the write guard
// reads straight off the claims (spec 2026-09-06-02). signIn is the primary
// sign-in of the session (Claims.AuthTime, 0 when unknown, and Claims.MFA).
func (s *Service) generateAccessToken(
	userUID, orgSlug, role, refreshUID string, demo bool, signIn sessionSignIn,
) (string, error) {
	now := time.Now()
	claims := &Claims{
		UserUID:    userUID,
		OrgSlug:    orgSlug,
		Role:       role,
		RefreshUID: refreshUID,
		Demo:       demo,
		AuthTime:   signIn.at,
		MFA:        signIn.mfa,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(s.cfg.AccessTokenExpiry)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    jwtIssuer,
			ID:        uuid.New().String(),
		},
	}

	return s.signJWT("", claims)
}

// GenerateMCPAccessToken mints a short-lived, audience-bound JWT access token
// for the embedded OAuth 2.1 authorization server (MCP resource). It reuses the
// existing HS256 signing key so the token is validated by the same code path as
// session JWTs and PATs, but adds:
//   - aud = the MCP resource (RFC 8707 audience binding), so the token cannot be
//     replayed at other SolidPing surfaces, and
//   - the consented scopes (mcp / mcp:read), which the MCP handler enforces.
//
// refreshUID is the user_tokens.uid of the oauth_refresh grant backing this
// access token — embedded in Claims.RefreshUID so a client authenticated with
// only the access token can identify (isCurrent) and self-revoke the grant it
// rides on. ttl is supplied by the caller so the OAuth service controls the
// access-token lifetime independently of the dashboard's session expiry.
//
// The demo claim is resolved from the user row here rather than left to the
// RequireMCPAuth backstop. The backstop does re-derive it, but §1 of spec
// 2026-09-06-02 says the claim is populated wherever claims are minted, and a
// guard that works only because a second layer repairs the first is exactly the
// fragility the second layer exists to cover.
func (s *Service) GenerateMCPAccessToken(
	ctx context.Context,
	userUID, orgSlug string, scopes []string, audience string, ttl time.Duration, refreshUID, clientID string,
) (string, error) {
	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		return "", fmt.Errorf("failed to load user for MCP access token: %w", err)
	}

	now := time.Now()
	claims := &Claims{
		UserUID:    userUID,
		OrgSlug:    orgSlug,
		Demo:       user.Demo,
		Scopes:     scopes,
		RefreshUID: refreshUID,
		ClientID:   clientID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    jwtIssuer,
			ID:        uuid.New().String(),
		},
	}
	// No audience means no `aud` claim at all, rather than an empty-string
	// one: every OAuth mint passes the MCP resource, and an `aud` makes the
	// token an MCP credential (IsMCPCredential).
	if audience != "" {
		claims.Audience = jwt.ClaimStrings{audience}
	}

	return s.signJWT("", claims) //nolint:contextcheck // own context
}

const refreshTokenSize = 32

func (s *Service) generateRefreshToken() (string, error) {
	randBytes := make([]byte, refreshTokenSize)
	if _, err := rand.Read(randBytes); err != nil {
		return "", err
	}

	// Include timestamp for uniqueness
	timestamp := time.Now().UnixNano()

	return fmt.Sprintf("%x_%x", randBytes, timestamp), nil
}

const patTokenSize = 24

func (s *Service) generatePATToken() (string, error) {
	randBytes := make([]byte, patTokenSize)
	if _, err := rand.Read(randBytes); err != nil {
		return "", err
	}

	return fmt.Sprintf("pat_%x", randBytes), nil
}

// OAuthLoginResponse contains the response for OAuth-based login.
type OAuthLoginResponse struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int    `json:"expiresIn"`
}

// GenerateTokensForOAuth generates access and refresh tokens for OAuth login.
// This is used when a user authenticates via an external OAuth provider (e.g., Slack).
func (s *Service) GenerateTokensForOAuth(
	ctx context.Context,
	user *models.User,
	org *models.Organization,
	role, method string,
	authContext Context,
) (*OAuthLoginResponse, error) {
	if err := refuseAgentAccount(user); err != nil {
		return nil, err
	}

	if method == "" {
		method = AuthMethodOAuth
	}

	// A federated callback is several frames away from the *http.Request and
	// rarely threads an explicit Context; fall back to what the request-meta
	// middleware parked on ctx (spec 2026-08-24-02).
	authContext = contextFromRequestMeta(ctx, authContext)

	// Generate refresh token
	refreshTokenValue, err := s.generateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	// Store refresh token in database
	now := time.Now()
	refreshToken := models.NewUserToken(user.UID, &org.UID, refreshTokenValue, models.TokenTypeRefresh)
	expiresAt := s.refreshTokenExpiry(ctx, org.UID, now, now)
	refreshToken.ExpiresAt = &expiresAt
	refreshToken.LastActiveAt = &now
	createdWith := authContext.ToMap()
	if createdWith == nil {
		createdWith = map[string]any{}
	}

	createdWith[keyMethod] = method
	refreshToken.Properties = models.JSONMap{keyCreatedWith: createdWith}

	// A federated sign-in proves no second factor of SolidPing's own: a TOTP
	// user is challenged before reaching here (spec 2026-12-20-02).
	signIn := sessionSignIn{at: now.Unix()}
	stampSignIn(refreshToken, signIn)

	if err = s.startSession(
		ctx, actorFromUser(user), org, refreshToken, role, method, authContext,
	); err != nil {
		return nil, fmt.Errorf("failed to store refresh token: %w", err)
	}

	// Generate access token, bound to the new refresh-token row.
	accessToken, err := s.generateAccessToken(user.UID, org.Slug, role, refreshToken.UID, user.Demo, signIn) //nolint:contextcheck,lll // own context
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	// Update user last active timestamp
	if updateErr := s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{LastActiveAt: &now}); updateErr != nil {
		slog.ErrorContext(ctx, "Failed to update user last_active_at", "error", updateErr, "userUID", user.UID)
	}

	return &OAuthLoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshTokenValue,
		ExpiresIn:    int(s.cfg.AccessTokenExpiry.Seconds()),
	}, nil
}

// RegisterRequest contains the registration request data.
type RegisterRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	// Attribution is the campaign context the dashboard captured from its
	// landing URL (spec 2026-09-07-03). Optional; normalized and bounded by
	// normalizeSignupAttribution before it is stored, so a client cannot use
	// it to park arbitrary data on a user row.
	Attribution *models.SignupAttribution `json:"attribution,omitempty"`
	// Locale and Timezone are the browser's language and IANA zone, the
	// preferences the account starts with (spec 2026-10-21-01). Optional and
	// lenient: an unsupported value is dropped, never refused.
	Locale   string `json:"locale,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	// ClientIP is the caller's address, set by the HTTP handler with the
	// trusted-proxy rules, never read from the body. It counts the sign-up
	// against auth.registration_max_pending_per_ip; empty skips the per-IP limits.
	ClientIP string `json:"-"`
}

// RegisterResponse contains the response after registration.
type RegisterResponse struct {
	Message string `json:"message"`
}

const (
	registrationKeyPrefix = "email_registration:"
	registrationTTL       = 3 * 24 * time.Hour
	inviteKeyPrefix       = models.InviteStateKeyPrefix
	// inviteEmailKeyPrefix keys the global per-invitee index:
	// invite_email:<sha256(lower(email))>:<orgUID>, value {orgUID, inviteKey}.
	inviteEmailKeyPrefix = "invite_email:"
	keyInviteKey         = "inviteKey"
	// maxLiveInvitationsPerOrg caps the live invitations of one org.
	maxLiveInvitationsPerOrg = 50
	// registrationTokenKeyPrefix keys registration_token:<tokenHash>, value
	// {email}: ConfirmRegistration resolves the pending entry through it. The
	// token of a resent link also carries keyPendingTokenHash.
	registrationTokenKeyPrefix  = "registration_token:"
	keyInviteOrgUID             = "orgUID"
	passwordResetKeyPrefix      = "password_reset:"
	passwordResetCountKeyPrefix = "password_reset_count:"
	// passwordResetUserKeyPrefix indexes a user's outstanding reset entries:
	// password_reset_user:<userUID>:<tokenHash>, same TTL as the entry, so
	// purgePasswordResets can find and delete them all.
	passwordResetUserKeyPrefix = "password_reset_user:"
	// stateValueKeyEmailHash holds sha256 of the address the reset link was
	// sent to; the reset is refused once the account's email differs.
	stateValueKeyEmailHash   = "emailHash"
	passwordResetIPKeyPrefix = "pwd_reset_rl:"
	passwordResetTTL         = 1 * time.Hour
	passwordResetIPWindow    = time.Minute
	passwordResetMaxPerUser  = 3
	passwordResetMaxPerIP    = 5
	minPasswordLength        = 8
	registrationTokenSize    = 32

	// Authenticated change-password rate limit. The endpoint sits behind a
	// valid session, but a stolen-but-unprivileged token must not become an
	// oracle for the current password, so the per-user attempt count is
	// capped over a rolling window.
	changePasswordCountKeyPrefix = "change_password_count:"
	changePasswordMaxPerUser     = 10
	changePasswordWindow         = 15 * time.Minute
)

// hashPendingToken derives the at-rest form of a plaintext single-use
// token: the password-reset and invitation flows use it as the storage KEY
// suffix (password_reset:<hash>, invite:<hash> — spec 2026-09-26-02), and
// pending email-registration entries use it as a stored VALUE (keyTokenHash)
// since those entries are keyed by email, not by token (spec 2026-09-25-30). Inputs are 32 random bytes hex-encoded
// (256 bits), so plain SHA-256 is sufficient — no salt or stretching needed.
func hashPendingToken(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// registerSuccessResponse is the response Register returns on every path
// that isn't a hard rejection (disabled / pattern mismatch / weak password):
// both a genuinely new signup AND a taken email get this exact value, so the
// two are byte-identical over the wire (spec 2026-09-25-30, anti-enumeration).
//
//nolint:gochecknoglobals // immutable response literal, not mutable state
var registerSuccessResponse = &RegisterResponse{Message: "Check your email to confirm your account"}

// Register creates a pending registration entry and sends a confirmation
// email.
//
// An address that already has an account gets the same response and leaves a
// pending entry too, so an anonymous caller can enumerate accounts neither here
// nor by signing in afterwards with the password it chose (specs 2026-09-25-30
// and 2026-12-25-02). That entry has no token, so nothing ever confirms it, and
// the email says that the account exists. ConfirmRegistration keeps its own
// ErrEmailAlreadyTaken path for the race where an account was created by some
// OTHER path between Register and confirmation — that caller already proved
// mailbox ownership by holding the token, so it isn't an enumeration surface.
//
//nolint:gocritic // req is the decoded wire shape, passed by value like every request of this service
func (s *Service) Register(ctx context.Context, req RegisterRequest) (*RegisterResponse, error) {
	address, err := s.admitSignUp(req.Email, req.Password)
	if err != nil {
		return nil, err
	}

	req.Email = address

	// A taken address spends the minute and a slot like a real sign-up: an IP
	// over a limit gets 429 whatever the address, so the limits cannot tell
	// which ones have an account.
	if limitErr := s.checkRegistrationPerIPLimits(ctx, req.ClientIP, req.Email); limitErr != nil {
		return nil, limitErr
	}

	// Counted before the account lookup, so a taken address and a free one
	// spend the same budget.
	mailCapped, err := s.bumpSignUpMailDaily(ctx, req.Email)
	if err != nil {
		return nil, fmt.Errorf("failed to count the sign-ups of the address: %w", err)
	}

	// Check if email is already taken
	existing, err := s.db.GetUserByEmail(ctx, req.Email)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	// Hash password
	hash, err := passwords.Hash(req.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	token := newRegistrationToken()
	if existing != nil {
		// The pending entry of a taken address belongs to no token.
		token = ""
	}

	stateValue := pendingRegistrationValue(&req, hash, token)
	ttl := registrationTTL

	if err := s.db.SetStateEntry(ctx, nil, registrationKey(req.Email), stateValue, &ttl); err != nil {
		return nil, fmt.Errorf("failed to store registration: %w", err)
	}

	if err := s.indexPendingRegistration(ctx, req.Email, req.ClientIP, token, ttl); err != nil {
		return nil, err
	}

	// Only holds back ResendConfirmation, which sends nothing in the next
	// minute. Register ignores the result: its own limit is the daily cap.
	if _, err := s.bumpResendCooldown(ctx, req.Email); err != nil {
		return nil, fmt.Errorf("failed to count the registration email: %w", err)
	}

	switch {
	case mailCapped:
		// No email and the usual answer, whether or not the address has an
		// account: a 429 would tell the caller that someone else signed up
		// with it.
	case existing != nil:
		s.sendAccountExistsEmail(ctx, existing)
	default:
		// No account yet: the mail is written in the language and zone the
		// signup form sent, the ones the account will start with.
		s.sendConfirmationEmail(ctx, req.Email, token, i18n.New(req.Locale, req.Timezone), ttl)
	}

	return registerSuccessResponse, nil
}

// admitSignUp returns the address of a sign-up, trimmed to what the mail sender
// takes, or why the instance refuses the sign-up whoever sends it.
func (s *Service) admitSignUp(rawAddress, password string) (string, error) {
	// Check if registration is enabled. Read the LIVE value: the
	// registration_email_pattern is applied by the systemconfig overlay AFTER
	// this Service was constructed, so the frozen s.cfg copy is stale (it would
	// report "disabled" even when an operator enabled registration via env or
	// the system-parameter API). This mirrors how auth.Handler reads it live.
	pattern := s.fullCfg.Auth.RegistrationEmailPattern
	if pattern == "" {
		return "", ErrRegistrationDisabled
	}

	// Before the pattern and before anything is stored: an address the mail
	// sender cannot parse would get a 200 "check your inbox" while
	// enqueueEmail drops the confirmation mail.
	address, ok := plainSendableAddress(rawAddress)
	if !ok {
		return "", ErrInvalidEmail
	}

	// Validate email against pattern
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("invalid registration email pattern: %w", err)
	}

	if !re.MatchString(address) {
		return "", ErrEmailNotAllowed
	}

	// Validate password
	if len(password) < minPasswordLength {
		return "", fmt.Errorf("%w: password must be at least %d characters", ErrInvalidCredentials, minPasswordLength)
	}

	return address, nil
}

// pendingRegistrationValue builds the state value of a pending registration.
// Only sha256hex(token) is kept — a DB leak during the 3-day TTL window must
// not also hand out a usable confirmation token alongside the pending password
// hash (spec 2026-09-25-30). ConfirmRegistration hashes the presented token and
// compares it against keyTokenHash. An empty token (the address has an account)
// stores no hash: no link can confirm the entry.
func pendingRegistrationValue(req *RegisterRequest, passwordHash, token string) *models.JSONMap {
	stateValue := &models.JSONMap{
		keyEmail:        req.Email,
		keyName:         req.Name,
		keyPasswordHash: passwordHash,
	}

	if token != "" {
		(*stateValue)[keyTokenHash] = hashPendingToken(token)
	}

	// The account does not exist yet, so the attribution rides along in the
	// pending entry and is applied at confirmation. It goes in only when there
	// is something to keep: the common untagged signup stores nothing extra.
	if attribution := normalizeSignupAttribution(req.Attribution); attribution != nil {
		(*stateValue)[keyAttribution] = attribution
	}

	if prefs := signupPreferences(req.Locale, req.Timezone); prefs != nil {
		(*stateValue)[keyPreferences] = prefs
	}

	if req.ClientIP != "" {
		(*stateValue)[keyClientIP] = req.ClientIP
	}

	return stateValue
}

// ConfirmRegistrationRequest contains the confirmation request data.
type ConfirmRegistrationRequest struct {
	Token string `json:"token"`
}

// ConfirmRegistration confirms a registration and creates the user.
//
//nolint:cyclop,funlen // Registration confirmation requires multiple steps
func (s *Service) ConfirmRegistration(ctx context.Context, token string) (*LoginResponse, error) {
	// Registration entries are keyed by email, so a second key,
	// registration_token:<hash>, names the email of a token: one lookup, no
	// scan of the pending registrations of the instance. The plaintext token
	// is never stored (spec 2026-09-25-30). Registrations pending before this
	// key existed have none and must be re-submitted.
	tokenHash := hashPendingToken(token)

	tokenEntry, err := s.db.GetStateEntry(ctx, nil, registrationTokenKeyPrefix+tokenHash)
	if err != nil {
		return nil, fmt.Errorf("failed to look up registration: %w", err)
	}

	if tokenEntry == nil || tokenEntry.Value == nil {
		return nil, ErrRegistrationExpired
	}

	pendingEmail := stringFromMap(*tokenEntry.Value, keyEmail)

	matchedEntry, err := s.pendingRegistrationOfToken(ctx, pendingEmail)
	if err != nil {
		return nil, fmt.Errorf("failed to get registration: %w", err)
	}

	if matchedEntry == nil || matchedEntry.Value == nil {
		return nil, ErrRegistrationExpired
	}

	// A newer sign-up for the same address replaced the token.
	if !confirmsPendingRegistration(*tokenEntry.Value, *matchedEntry.Value, tokenHash) {
		return nil, ErrRegistrationExpired
	}

	// Extract registration data
	val := *matchedEntry.Value
	regEmail, _ := val["email"].(string)
	regName, _ := val[keyName].(string)
	regHash, _ := val[keyPasswordHash].(string)

	if regEmail == "" || regHash == "" {
		return nil, ErrRegistrationExpired
	}

	// Double-check email is not taken
	existing, err := s.db.GetUserByEmail(ctx, regEmail)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	if existing != nil {
		// Delete the state entry
		s.dropPendingRegistration(ctx, matchedEntry, tokenHash)

		return nil, ErrEmailAlreadyTaken
	}

	// Create user
	user := models.NewUser(regEmail)
	user.Name = regName
	user.PasswordHash = &regHash
	user.SignupAttribution = signupAttributionFromState(val[keyAttribution])
	user.Preferences = signupPreferencesFromState(val[keyPreferences])

	now := time.Now()
	user.EmailVerifiedAt = &now

	// Captured here — the moment the account actually exists — rather than at
	// Register, which only stashes a pending confirmation (spec 2026-08-02-08).
	if createErr := createUserAndCapture(ctx, s.db, user, signupMethodPassword); createErr != nil {
		return nil, fmt.Errorf("failed to create user: %w", createErr)
	}

	s.dropPendingRegistration(ctx, matchedEntry, tokenHash)

	// Auto-join matching orgs
	s.autoJoinMatchingOrgs(ctx, user)

	// Try to resolve an org for login response
	members, _ := s.db.ListMembersByUser(ctx, user.UID)
	if len(members) == 0 {
		// No org adopted the account: an invitation or a personal org may
		// still give it one (spec 2026-10-30-04).
		if member := s.ensurePersonalOrg(ctx, user); member != nil {
			members = []*models.OrganizationMember{member}
		}
	}

	if len(members) == 0 {
		// No org to join yet — mint an org-less session (access token only,
		// no refresh token) rather than a bare user payload, mirroring
		// completeLogin's resolvedOrg==nil branch, so the frontend lands on
		// /no-org still authenticated instead of bouncing to login with a
		// stray "undefined" token (spec 2026-08-29-06). Consistent with
		// Login's no-org branch: the access token's lifetime is long enough
		// to create an org.
		authContext := contextFromRequestMeta(ctx, Context{})

		return s.completeLogin(ctx, user, nil, "", LoginActionNoOrg, nil, AuthMethodRegistration, authContext)
	}

	// Get the first org
	org, err := s.db.GetOrganization(ctx, members[0].OrganizationUID)
	if err != nil {
		return nil, fmt.Errorf("failed to get organization: %w", err)
	}

	role := string(members[0].Role)

	// Generate tokens
	refreshTokenValue, err := s.generateRefreshToken()
	if err != nil {
		return nil, err
	}

	refreshToken := models.NewUserToken(user.UID, &org.UID, refreshTokenValue, models.TokenTypeRefresh)
	expiresAt := s.refreshTokenExpiry(ctx, org.UID, now, now)
	refreshToken.ExpiresAt = &expiresAt
	refreshToken.LastActiveAt = &now

	authContext := contextFromRequestMeta(ctx, Context{})
	createdWith := authContext.ToMap()
	createdWith[keyMethod] = AuthMethodRegistration
	refreshToken.Properties = models.JSONMap{keyCreatedWith: createdWith}

	signIn := sessionSignIn{at: now.Unix()}
	stampSignIn(refreshToken, signIn)

	if err = s.startSession(
		ctx, actorFromUser(user), org, refreshToken, role, AuthMethodRegistration, authContext,
	); err != nil {
		return nil, fmt.Errorf("failed to store refresh token: %w", err)
	}

	accessToken, err := s.generateAccessToken(user.UID, org.Slug, role, refreshToken.UID, user.Demo, signIn) //nolint:contextcheck,lll // own context
	if err != nil {
		return nil, err
	}

	return &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshTokenValue,
		ExpiresIn:    int(s.cfg.AccessTokenExpiry.Seconds()),
		TokenType:    tokenTypeBearer,
		User:         s.sessionUserInfo(ctx, user, role, org, signIn.mfa),
		Organization: newOrganizationInfo(org),
	}, nil
}

// autoJoinMatchingOrgs checks org-scoped registration email patterns and auto-joins matching orgs.
// A user whose email is not verified joins nothing (see emailAdmits).
func (s *Service) autoJoinMatchingOrgs(ctx context.Context, user *models.User) {
	if !emailAdmits(user) {
		return
	}

	userUID, userEmail := user.UID, user.Email

	params, err := s.db.ListOrgParametersByKey(ctx, "registration.email_pattern")
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list org email patterns", "error", err)

		return
	}

	for _, param := range params {
		if param.OrganizationUID == nil {
			continue
		}

		patternVal, ok := param.Value["value"].(string)
		if !ok || patternVal == "" {
			continue
		}

		// Defensive: leftover unsafe patterns (set before validation existed)
		// must be skipped so they cannot adopt every signup. Log and move on
		// rather than blowing up the registration confirmation path.
		if err := validateAutoJoinRegex(patternVal); err != nil {
			slog.WarnContext(
				ctx, "skipping unsafe auto-join regex",
				"orgUID", *param.OrganizationUID, "error", err,
			)

			continue
		}

		re, err := regexp.Compile(patternVal)
		if err != nil {
			continue
		}

		if !re.MatchString(userEmail) {
			continue
		}

		// Check if already a member
		_, err = s.db.GetMemberByUserAndOrg(ctx, userUID, *param.OrganizationUID)
		if err == nil {
			continue // Already a member
		}

		// Skip orgs that are at their MaxUsers cap. Logged at INFO so
		// operators can see why an auto-join didn't happen.
		if err := s.CheckMembershipSlot(ctx, *param.OrganizationUID); err != nil {
			slog.InfoContext(ctx, "Skipping SSO auto-join, org at cap",
				"orgUID", *param.OrganizationUID, "userUID", userUID, "error", err)

			continue
		}

		// Create membership
		member := models.NewOrganizationMember(*param.OrganizationUID, userUID, models.MemberRoleUser)
		now := time.Now()
		member.JoinedAt = &now

		if createErr := s.db.CreateOrganizationMember(ctx, member); createErr != nil {
			slog.ErrorContext(ctx, "Failed to auto-join org", "error", createErr, "orgUID", *param.OrganizationUID)

			continue
		}

		s.recordMemberJoined(ctx, *param.OrganizationUID, userUID, userEmail,
			models.MemberRoleUser, joinSourceAutoJoin)
	}
}

// RequestPasswordResetRequest contains the password reset request data.
type RequestPasswordResetRequest struct {
	Email string `json:"email"`
}

// RequestPasswordResetResponse contains the password reset request response.
type RequestPasswordResetResponse struct {
	Message string `json:"message"`
}

// ResetPasswordRequest contains the password reset confirmation data.
type ResetPasswordRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// ResetPasswordResponse contains the password reset confirmation response.
type ResetPasswordResponse struct {
	Message string `json:"message"`
}

// RequestPasswordReset creates a password reset token and sends a reset email.
// Always returns success to the caller (anti-enumeration); the only error
// path the handler must surface is ErrRateLimited so it can map to 429.
//
// remoteAddr is the request's client IP (best-effort — passed through from
// the handler). Used solely for the per-IP rate limit; an empty string
// disables that check.
func (s *Service) RequestPasswordReset(
	ctx context.Context, req RequestPasswordResetRequest, remoteAddr string,
) (*RequestPasswordResetResponse, error) {
	successMsg := &RequestPasswordResetResponse{
		Message: "If an account exists with that email, a reset link has been sent.",
	}

	// Per-IP rate limit. We always check this first so abusers paying no
	// attention to the success-shaped response also can't drive load on
	// the user lookup or state-entry write.
	if remoteAddr != "" {
		exceeded, err := s.bumpResetIPCounter(ctx, remoteAddr)
		if err != nil {
			slog.WarnContext(ctx, "Failed to track password-reset IP counter", "error", err)
		} else if exceeded {
			return nil, ErrRateLimited
		}
	}

	// Look up user by email — return success even if not found (anti-enumeration).
	// An AI agent has no password to recover.
	user, _ := s.db.GetUserByEmail(ctx, req.Email)
	if user == nil || user.IsAgent() {
		return successMsg, nil
	}

	hasPassword := user.PasswordHash != nil && *user.PasswordHash != ""
	loc := recipient.ForUser(user)

	// An SSO-only user (no password hash) still has a recoverable account
	// as long as they have at least one linked provider — the reset link
	// lets them set a password without losing their existing SSO login.
	// A user with neither a password nor a linked provider isn't a real
	// account to recover, so this keeps today's do-nothing behavior.
	var ssoProviderLabel string

	if !hasPassword {
		providers, err := s.db.ListUserProvidersByUser(ctx, user.UID)
		if err != nil {
			slog.WarnContext(ctx, "Failed to list user providers for password reset",
				"error", err, "userUID", user.UID)

			return successMsg, nil
		}

		if len(providers) == 0 {
			return successMsg, nil
		}

		ssoProviderLabel = loc.ListOr(s.providerLabels(providers))
	}

	// Per-user cap: drop silently above the limit. Returning success keeps
	// the response shape uniform with the unknown-email path so abusers
	// can't tell the difference.
	overCap, err := s.bumpResetUserCounter(ctx, user.UID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to track password-reset user counter", "error", err, "userUID", user.UID)
	} else if overCap {
		return successMsg, nil
	}

	token, err := s.storePasswordReset(ctx, user)
	if err != nil {
		return nil, err
	}

	// Send reset email asynchronously via the email job. An SSO-only user
	// gets a dedicated template that names their current sign-in method(s)
	// so they aren't just confused by a bare "reset your password" email —
	// the plain password-reset.html template, and the email a password user
	// receives, are both left untouched.
	resetURL := fmt.Sprintf("%s%s/reset-password/%s",
		s.fullCfg.Server.BaseURL, config.DashboardBasePath, token)

	emailTemplate := "password-reset.html"
	templateData := map[string]any{}

	if !hasPassword {
		emailTemplate = "password-reset-sso.html"
		templateData["Providers"] = ssoProviderLabel
	}

	s.enqueueSecretEmail(ctx, "", req.Email, emailTemplate, loc, templateData,
		map[string]any{"ResetURL": resetURL})

	return successMsg, nil
}

// storePasswordReset mints a reset token for user and stores it at
// password_reset:<sha256(token)>, with its per-user index entry. The
// plaintext token never lands on disk: a leaked DB snapshot has no way to
// mint a valid reset URL. The value carries the user UID and a hash of the
// address the link goes to, never the address itself.
func (s *Service) storePasswordReset(ctx context.Context, user *models.User) (string, error) {
	tokenBytes := make([]byte, registrationTokenSize)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", fmt.Errorf("failed to generate token: %w", err)
	}

	token := hex.EncodeToString(tokenBytes)
	tokenHash := hashPendingToken(token)
	ttl := passwordResetTTL

	stateValue := &models.JSONMap{
		stateValueKeyUserUID:   user.UID,
		stateValueKeyEmailHash: resetEmailHash(user.Email),
	}

	if err := s.db.SetStateEntry(ctx, nil, passwordResetKeyPrefix+tokenHash, stateValue, &ttl); err != nil {
		return "", fmt.Errorf("failed to store password reset: %w", err)
	}

	indexValue := &models.JSONMap{stateValueKeyUserUID: user.UID}
	if err := s.db.SetStateEntry(ctx, nil, passwordResetIndexKey(user.UID, tokenHash), indexValue, &ttl); err != nil {
		return "", fmt.Errorf("failed to index password reset: %w", err)
	}

	return token, nil
}

// passwordResetIndexKey is the per-user index key of one reset entry.
func passwordResetIndexKey(userUID, tokenHash string) string {
	return passwordResetUserKeyPrefix + userUID + ":" + tokenHash
}

// resetEmailHash is the at-rest form of the address a reset link was sent to.
func resetEmailHash(address string) string {
	return hashPendingToken(strings.ToLower(strings.TrimSpace(address)))
}

// purgePasswordResets deletes every outstanding reset link of the user, with
// its index entry. Called whenever the password or the email changes, so a
// link requested before cannot be used after. Best effort: errors are logged,
// the entries age out at their TTL anyway.
func (s *Service) purgePasswordResets(ctx context.Context, userUID string) {
	prefix := passwordResetUserKeyPrefix + userUID + ":"

	entries, err := s.db.ListStateEntries(ctx, nil, prefix)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list password reset entries", "error", err, "userUid", userUID)

		return
	}

	for _, entry := range entries {
		// LIKE treats "_" as a wildcard: keep only exact-prefix keys.
		tokenHash, ok := strings.CutPrefix(entry.Key, prefix)
		if !ok || tokenHash == "" {
			continue
		}

		if _, err := s.db.DeleteStateEntry(ctx, nil, passwordResetKeyPrefix+tokenHash); err != nil {
			slog.ErrorContext(ctx, "Failed to delete password reset entry", "error", err, "userUid", userUID)
		}

		if _, err := s.db.DeleteStateEntry(ctx, nil, entry.Key); err != nil {
			slog.ErrorContext(ctx, "Failed to delete password reset index entry", "error", err, "userUid", userUID)
		}
	}
}

// ssoFallbackLabel is the display name used for a SAML/OIDC provider with no
// configured DisplayName — shared between the login-providers list
// (ListProviders, providers_available.go) and the SSO password-reset email
// (providerLabel below).
const ssoFallbackLabel = config.SSOFallbackLabel

// providerTypeLabels maps a linked-provider type to the human-readable name
// used in the SSO password-reset email (spec 2026-09-23-02). SAML and OIDC
// are deliberately absent here: they use their configured DisplayName, not a
// static label — see providerLabel.
//
//nolint:gochecknoglobals // read-only dispatch table, not mutable state (matches emailpreview's fixtureBuilders).
var providerTypeLabels = map[models.ProviderType]string{
	models.ProviderTypeGoogle:    "Google",
	models.ProviderTypeGitHub:    "GitHub",
	models.ProviderTypeGitLab:    "GitLab",
	models.ProviderTypeMicrosoft: "Microsoft",
	models.ProviderTypeTwitter:   "Twitter",
	models.ProviderTypeSlack:     "Slack",
	models.ProviderTypeDiscord:   "Discord",
	models.ProviderTypeLDAP:      "LDAP",
}

// providerLabel returns the human-readable name for one linked provider.
// SAML and OIDC use their configured DisplayName, falling back to "SSO"
// when it's blank — same fallback ListProviders uses for the login page.
//
//nolint:exhaustive // SAML/OIDC only; everything else falls to providerTypeLabels via default.
func (s *Service) providerLabel(providerType models.ProviderType) string {
	switch providerType {
	case models.ProviderTypeSAML:
		if s.fullCfg.SSO().SAML.DisplayName != "" {
			return s.fullCfg.SSO().SAML.DisplayName
		}

		return ssoFallbackLabel
	case models.ProviderTypeOIDC:
		if s.fullCfg.SSO().OIDC.DisplayName != "" {
			return s.fullCfg.SSO().OIDC.DisplayName
		}

		return ssoFallbackLabel
	default:
		if label, ok := providerTypeLabels[providerType]; ok {
			return label
		}

		return ssoFallbackLabel
	}
}

// providerLabels turns a user's linked providers into the deduplicated
// labels the email joins with i18n.Locale.ListOr ("Google, GitHub or
// Microsoft", "Google, GitHub ou Microsoft"). Labels are sorted
// alphabetically so the email is deterministic regardless of the order
// ListUserProvidersByUser happens to return (created_at DESC, which ties when
// two providers are linked in the same request).
func (s *Service) providerLabels(providers []*models.UserProvider) []string {
	seen := make(map[string]bool, len(providers))
	labels := make([]string, 0, len(providers))

	for _, p := range providers {
		label := s.providerLabel(p.ProviderType)
		if seen[label] {
			continue
		}

		seen[label] = true
		labels = append(labels, label)
	}

	sort.Strings(labels)

	return labels
}

// bumpCounter atomically counts one attempt against the global counter at
// key, on a sliding TTL. Reports whether the count was already at or above
// the limit (in which case no bump happens). Concurrent callers on the same
// key are serialized by the database (spec 2026-10-16-13), so a burst of N
// parallel attempts spends N units of the budget, never one.
func (s *Service) bumpCounter(
	ctx context.Context, key string, limit int, ttl time.Duration,
) (bool, error) {
	return s.db.BumpGlobalCounter(ctx, key, limit, ttl)
}

// bumpResetUserCounter increments (or seeds) the per-user reset counter
// and reports whether the new value exceeds the configured cap. The
// counter shares the reset TTL so it ages out with the entries it bounds.
func (s *Service) bumpResetUserCounter(ctx context.Context, userUID string) (bool, error) {
	return s.bumpCounter(ctx,
		passwordResetCountKeyPrefix+userUID, passwordResetMaxPerUser, passwordResetTTL)
}

// bumpResetIPCounter increments (or seeds) the per-IP reset counter on a
// 1-minute window and reports whether the new value exceeds the cap.
func (s *Service) bumpResetIPCounter(ctx context.Context, remoteAddr string) (bool, error) {
	return s.bumpCounter(ctx,
		passwordResetIPKeyPrefix+remoteAddr, passwordResetMaxPerIP, passwordResetIPWindow)
}

// resolvePasswordReset loads the reset entry of token and its user. Any
// missing, malformed or stale entry is ErrPasswordResetExpired.
func (s *Service) resolvePasswordReset(
	ctx context.Context, token string,
) (*models.StateEntry, *models.User, error) {
	tokenHash := hashPendingToken(token)

	entry, err := s.db.GetStateEntry(ctx, nil, passwordResetKeyPrefix+tokenHash)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load password reset entry: %w", err)
	}

	if entry == nil || entry.Value == nil {
		return nil, nil, ErrPasswordResetExpired
	}

	userUID, ok := (*entry.Value)[stateValueKeyUserUID].(string)
	if !ok || userUID == "" {
		return nil, nil, ErrPasswordResetExpired
	}

	user, err := s.db.GetUser(ctx, userUID)
	if err != nil || user == nil {
		return nil, nil, ErrPasswordResetExpired
	}

	// Defense in depth: the link was mailed to an address the account no
	// longer has. Entries written before the hash existed carry none and age
	// out within the TTL.
	if sent, hasHash := (*entry.Value)[stateValueKeyEmailHash].(string); hasHash && sent != resetEmailHash(user.Email) {
		return nil, nil, ErrPasswordResetExpired
	}

	return entry, user, nil
}

// ResetPassword validates a reset token and sets a new password.
//
// Validation order matters for the regression guarantees in this spec:
// password length is checked *before* the state entry is touched so a
// rejected weak password doesn't burn the user's reset opportunity.
func (s *Service) ResetPassword(ctx context.Context, req ResetPasswordRequest) (*ResetPasswordResponse, error) {
	if len(req.Password) < minPasswordLength {
		return nil, fmt.Errorf("%w: password must be at least %d characters",
			ErrInvalidCredentials, minPasswordLength)
	}

	entry, user, err := s.resolvePasswordReset(ctx, req.Token)
	if err != nil {
		return nil, err
	}

	// The shared demo password is published, not owned (spec 2026-09-06-02).
	// This is one of exactly two paths the demo write guard cannot see, because
	// it is unauthenticated — and it is the one that would let anybody holding
	// the demo mailbox, or a visitor who clicked "forgot password" out of
	// curiosity, silently lock every other visitor out of the live demo. The
	// reset job is refused outright rather than made a no-op, so the caller
	// learns the account cannot be reset instead of believing they changed it.
	if user.Demo {
		return nil, ErrDemoAccountNotResettable
	}

	hash, err := passwords.Hash(req.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	// Clearing must_change_password here is what makes the flag a general
	// capability rather than an admin-seed special case: the emailed reset link
	// is a legitimate way to satisfy a forced rotation (it is the ONLY way, for
	// a user who has forgotten the password they are being forced to change),
	// so it must clear the flag exactly like the authenticated rotation does.
	rotationCleared := false

	if err := s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{
		PasswordHash:       &hash,
		MustChangePassword: &rotationCleared,
	}); err != nil {
		return nil, fmt.Errorf("failed to update password: %w", err)
	}

	// Best-effort cleanup. We log but never fail the reset on these:
	// the password is already rotated and the entry is single-use, so
	// stale state is the worst outcome and it ages out at the TTL.
	if _, err := s.db.DeleteStateEntry(ctx, nil, entry.Key); err != nil {
		slog.ErrorContext(ctx, "Failed to delete password reset entry", "error", err)
	}

	// Every other outstanding link of the user dies with this one.
	s.purgePasswordResets(ctx, user.UID)

	if _, err := s.db.DeleteStateEntry(ctx, nil, passwordResetCountKeyPrefix+user.UID); err != nil {
		slog.DebugContext(ctx, "Failed to delete password reset counter", "error", err)
	}

	// Revoke active refresh tokens so an attacker who triggered the reset
	// from a compromised session can't keep using the old session. PATs
	// (TokenTypePAT) are intentionally preserved — they're separately
	// managed credentials the user controls from the tokens UI.
	s.revokeRefreshTokensForUser(ctx, user.UID)

	// Confirmation email so the legitimate user sees a record of the
	// change even if the attacker controls the password-reset link.
	s.enqueueEmail(ctx, "", user.Email, "password-changed.html", recipient.ForUser(user),
		map[string]any{tmplKeyChangedAt: time.Now().UTC()},
	)

	return &ResetPasswordResponse{
		Message: "Your password has been reset. You can now log in.",
	}, nil
}

// ChangePasswordRequest is the body of POST /api/v1/auth/change-password.
//
// CurrentPassword is required when the account already has a password, and
// ignored when it does not (the SSO-only "set a password" case).
//
// Email is optional. It is accepted only while the caller is in the
// mustChangeEmail state (the seeded admin on the published default address,
// spec 2026-10-13-02), and is then written in the same UPDATE as the new
// password. Every other email change goes through PATCH /auth/me.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
	Email           string `json:"email,omitempty"`
}

// ChangePasswordResponse confirms the rotation.
type ChangePasswordResponse struct {
	Message string `json:"message"`
}

// bumpChangePasswordCounter increments the per-user change-password counter
// and reports whether the cap for the current window is already reached.
func (s *Service) bumpChangePasswordCounter(ctx context.Context, userUID string) (bool, error) {
	return s.bumpCounter(ctx,
		changePasswordCountKeyPrefix+userUID, changePasswordMaxPerUser, changePasswordWindow)
}

// resetChangePasswordCounter clears the per-user change-password counter
// after a successful re-authentication. Best effort.
func (s *Service) resetChangePasswordCounter(ctx context.Context, userUID string) {
	if _, err := s.db.DeleteStateEntry(ctx, nil, changePasswordCountKeyPrefix+userUID); err != nil {
		slog.DebugContext(ctx, "Failed to delete change-password counter", "error", err)
	}
}

// ChangePassword rotates the password of an already-authenticated user.
//
// It is the authenticated twin of ResetPassword: identical post-change side
// effects (other sessions revoked, PATs preserved, password-changed.html
// confirmation email) so it does not matter which path rotated the password.
//
// Two behaviors are deliberate and load-bearing:
//
//   - When the account has no password yet (signed up through an identity
//     provider), currentPassword is ignored and this *sets* the initial
//     password. Without it an SSO user is permanently locked to their IdP.
//     A first password is a new sign-in factor, so the session must come
//     from a sign-in within the last 10 minutes (ErrReauthenticationRequired
//     otherwise, spec 2026-10-31-02).
//   - A forced rotation (MustChangePassword) accepts an empty currentPassword
//     from a sign-in within the same 10 minutes (spec 2026-12-17-01).
//   - currentRefreshUID (the caller's own Claims.RefreshUID) is spared by the
//     revocation sweep. Changing your password from the settings page must not
//     bounce you to the login screen; every *other* session still dies.
func (s *Service) ChangePassword(
	ctx context.Context, userUID, currentRefreshUID string, req ChangePasswordRequest,
) (*ChangePasswordResponse, error) {
	// Rate-limit first: the current-password check below is the brute-force
	// surface, so it must never be reachable an unbounded number of times
	// from a single stolen session token.
	limited, err := s.bumpChangePasswordCounter(ctx, userUID)
	if err != nil {
		return nil, fmt.Errorf("failed to bump change-password counter: %w", err)
	}

	if limited {
		return nil, ErrRateLimited
	}

	user, err := s.db.GetUser(ctx, userUID)
	if err != nil || user == nil {
		return nil, ErrUserNotFound
	}

	if err = checkPasswordChange(ctx, user, req); err != nil {
		return nil, err
	}

	// The optional first-login email runs only after every password rule
	// passed, so a wrong current password never changes the address.
	newEmail, err := s.firstLoginEmail(ctx, user, req.Email)
	if err != nil {
		return nil, err
	}

	oldEmail := user.Email

	if err = s.persistPasswordChange(ctx, user, req.NewPassword, newEmail); err != nil {
		return nil, err
	}

	// Best-effort: the rotation already succeeded, so a stale counter is the
	// worst outcome and it ages out at the window TTL anyway.
	s.resetChangePasswordCounter(ctx, user.UID)

	// Same policy as the reset flow: session refresh tokens die, PATs
	// (TokenTypePAT) survive as separately managed credentials — except the
	// caller's own grant, which must keep working.
	s.revokeRefreshTokensForUserExcept(ctx, user.UID, currentRefreshUID)

	if newEmail != "" {
		// No "email changed" notice: the old address is the published default
		// one, which nobody on this install controls.
		s.recordEmailChanged(ctx, &emailChange{
			user: user, newEmail: newEmail, changedBy: emailChangedBySelf, actorUID: user.UID,
		}, oldEmail)
	}

	// user.Email is already the new address when one was set.
	s.enqueueEmail(ctx, "", user.Email, "password-changed.html", recipient.ForUser(user),
		map[string]any{tmplKeyChangedAt: time.Now().UTC()},
	)

	return &ChangePasswordResponse{
		Message: "Your password has been updated.",
	}, nil
}

// checkPasswordChange applies the password rules of ChangePassword: the
// current password (when the account has one, see checkCurrentPassword), the
// minimum length, and "must differ" (checked against the stored hash, so it
// holds even when a forced rotation skipped the current password).
func checkPasswordChange(ctx context.Context, user *models.User, req ChangePasswordRequest) error {
	hasPassword := userHasPassword(user)

	// Setting a first password adds a sign-in factor: without a password to
	// check, the session must come from a recent sign-in (spec 2026-10-31-02).
	if !hasPassword {
		if err := requireRecentSignIn(ctx); err != nil {
			return err
		}
	}

	if hasPassword {
		if err := checkCurrentPassword(ctx, user, req.CurrentPassword); err != nil {
			return err
		}
	}

	if len(req.NewPassword) < minPasswordLength {
		return fmt.Errorf("%w: password must be at least %d characters",
			ErrInvalidCredentials, minPasswordLength)
	}

	// A no-op rotation that reports success is misleading: the user believes
	// their password changed and the confirmation email says so too.
	if hasPassword && passwords.Verify(req.NewPassword, *user.PasswordHash) {
		return fmt.Errorf("%w: new password must be different from the current one",
			ErrInvalidCredentials)
	}

	return nil
}

// checkCurrentPassword verifies the current password of an account that has
// one. A forced rotation (MustChangePassword) may leave it empty when the
// session comes from a primary sign-in within reauthSignInWindow: the user
// proved the password seconds ago (spec 2026-12-17-01). A stale or unknown
// sign-in answers ErrReauthenticationRequired so the screen can ask for it.
// An impersonation session never qualifies: the admin behind it never proved
// the target's password.
func checkCurrentPassword(ctx context.Context, user *models.User, currentPassword string) error {
	if currentPassword == "" && user.MustChangePassword && !callerIsImpersonation(ctx) {
		return requireRecentSignIn(ctx)
	}

	// Always run the verify — even for an empty currentPassword — so the
	// "field missing" and "field wrong" cases cost the same time.
	if !passwords.Verify(currentPassword, *user.PasswordHash) {
		return ErrInvalidCurrentPassword
	}

	return nil
}

// persistPasswordChange writes the new hash, clears must_change_password and,
// when newEmail is set, the new address, all in ONE update. On success
// user.Email holds the address now on file.
func (s *Service) persistPasswordChange(
	ctx context.Context, user *models.User, newPassword, newEmail string,
) error {
	hash, err := passwords.Hash(newPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// Satisfying a forced rotation is the whole point of the flag: clear it in
	// the same UPDATE as the hash, so a crash between the two can never leave
	// an account with a new password and a stale block on it. The first-login
	// email rides on the same UPDATE for the same reason.
	rotationCleared := false

	update := &models.UserUpdate{
		PasswordHash:       &hash,
		MustChangePassword: &rotationCleared,
	}
	if newEmail != "" {
		update.Email = &newEmail
		update.ClearEmailVerifiedAt = true
	}

	if err := s.db.UpdateUser(ctx, user.UID, update); err != nil {
		// ensureEmailAvailable loses a race against a concurrent signup or
		// change: the unique index is the real guard.
		if newEmail != "" && db.IsUniqueViolation(err) {
			return ErrEmailAlreadyTaken
		}

		return fmt.Errorf("failed to update password: %w", err)
	}

	if newEmail != "" {
		user.Email = newEmail
	}

	// A link requested before the change must not set a password after it.
	s.purgePasswordResets(ctx, user.UID)

	return nil
}

// revokeRefreshTokensForUser deletes every session refresh token attached to
// the user. PATs are deliberately untouched. Errors are logged, never fatal —
// stateless access tokens (JWTs) can't be revoked synchronously anyway,
// so the goal here is best-effort hygiene, not a security boundary.
func (s *Service) revokeRefreshTokensForUser(ctx context.Context, userUID string) {
	s.revokeRefreshTokensForUserExcept(ctx, userUID, "")
}

// revokeRefreshTokensForUserExcept is revokeRefreshTokensForUser with one
// refresh-token row spared (pass "" to spare none). Used by ChangePassword so
// the caller who just rotated their own password keeps their session.
func (s *Service) revokeRefreshTokensForUserExcept(ctx context.Context, userUID, exceptTokenUID string) {
	tokens, err := s.db.ListUserTokensByType(ctx, userUID, models.TokenTypeRefresh)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list tokens for revocation",
			"error", err, "userUID", userUID, "type", models.TokenTypeRefresh)

		return
	}

	for _, token := range tokens {
		if exceptTokenUID != "" && token.UID == exceptTokenUID {
			continue
		}

		if _, delErr := s.db.DeleteUserToken(ctx, token.UID); delErr != nil {
			slog.ErrorContext(ctx, "Failed to delete token",
				"error", delErr, "tokenUID", token.UID, "type", models.TokenTypeRefresh)
		}
	}
}

// revokeUserTokensOfType best-effort soft-deletes every live token of one
// type for a user. Used for session refresh tokens (password reset) and
// OAuth refresh grants (logout, PAT revoke). Errors are logged, never fatal.
func (s *Service) revokeUserTokensOfType(ctx context.Context, userUID string, tokenType models.TokenType) {
	tokens, err := s.db.ListUserTokensByType(ctx, userUID, tokenType)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list tokens for revocation",
			"error", err, "userUID", userUID, "type", tokenType)

		return
	}

	for _, token := range tokens {
		if _, delErr := s.db.DeleteUserToken(ctx, token.UID); delErr != nil {
			slog.ErrorContext(ctx, "Failed to delete token",
				"error", delErr, "tokenUID", token.UID, "type", tokenType)
		}
	}
}

// CreateOrgRequest contains the request data for creating an organization.
type CreateOrgRequest struct {
	Name string `json:"name"`
	// Slug is OPTIONAL. Left empty, the server derives one from Name (or
	// SlugBase, see below) via orgslug.GenerateUnique — a newcomer creating
	// their first organization from /no-org should not have to invent a URL
	// identifier before they can see a single check (spec 2026-09-05-01). A
	// slug that IS supplied keeps the strict contract: invalid -> 422, already
	// taken -> 409. Never silently "fix up" a slug the caller chose, or an API
	// client would end up owning an org at an address it never asked for.
	Slug string `json:"slug"`
	// SlugBase is an OPTIONAL hint, consulted only when Slug is empty — a
	// preferred candidate to derive the slug from instead of Name (spec
	// 2026-09-07-01). /no-org sends the user's first name here: Name is a
	// localized possessive sentence ("L'organisation de Florent") whose
	// boilerplate prefix would otherwise dominate the 20-char slug cap and
	// bury the one part that identifies the person.
	//
	// Unlike Slug, SlugBase is a HINT, not a claim: it goes through the same
	// orgslug.Slugify + GenerateUnique pipeline as Name (normalized, capped,
	// suffixed 2/3/... on collision) and is silently ignored — falling
	// through to Name — when it normalizes to nothing usable. It never
	// answers 422 or 409. When both Slug and SlugBase are sent, Slug wins and
	// keeps its strict contract; SlugBase is ignored entirely.
	SlugBase string `json:"slugBase"`
}

// OrgResponse contains the response for org creation. It carries a fresh
// org-scoped session (accessToken/refreshToken/expiresIn/tokenType)
// alongside the org identity — the caller who creates their first org has no
// other way to obtain a token whose orgSlug claim matches the new org (see
// the 2026-07-08 "create-org missing org-scoped token" spec).
type OrgResponse struct {
	UID          string  `json:"uid"`
	Slug         string  `json:"slug"`
	Name         string  `json:"name"`
	LogoURL      *string `json:"logoUrl"`
	AccessToken  string  `json:"accessToken"`
	RefreshToken string  `json:"refreshToken"`
	ExpiresIn    int     `json:"expiresIn"`
	TokenType    string  `json:"tokenType"`
}

// The org-slug rule itself lives in internal/orgslug — see orgslug.IsValid.
// Do not restate the pattern here: it is also consulted by the Telegram
// org-qualified-reference parser, and a second copy would drift silently.

// CreateOrg creates a new organization, makes the caller its OWNER, and mints a
// session scoped to the new org — mirroring SwitchOrg, since this is
// structurally the same "hand the caller a token for an org other than the
// one in their current claims" problem.
//
// The org is always created for the authenticated caller: userUID comes from
// the validated JWT claims, never from the request body, so there is no way to
// create an org on somebody else's behalf.
//
// Slug availability is decided by GetOrganizationBySlug, which filters
// `deleted_at IS NULL` — so a deleted org's slug is free for reuse, matching
// the partial unique index on organizations(slug). A slug held only as a
// renamed org's previous slug is likewise free, and claiming it releases that
// alias (spec 2026-08-08-12).
func (s *Service) CreateOrg(
	ctx context.Context, userUID string, req CreateOrgRequest, authContext Context,
) (*OrgResponse, error) {
	org, err := s.createOrgForUser(ctx, userUID, req, nil)
	if err != nil {
		return nil, err
	}

	// Mint a session scoped to the new org, exactly like SwitchOrg: a fresh
	// refresh-token row plus an access token whose orgSlug claim is the new
	// org's slug. Without this, the caller's existing token (orgSlug "" for
	// a zero-org user, or their previous org otherwise) 403s on every
	// org-scoped call to the org they just created.
	session, err := s.mintOrgSession(ctx, userUID, org, string(models.MemberRoleOwner), authContext)
	if err != nil {
		return nil, err
	}

	return &OrgResponse{
		UID:          org.UID,
		Slug:         org.Slug,
		Name:         org.Name,
		LogoURL:      org.LogoURL,
		AccessToken:  session.AccessToken,
		RefreshToken: session.RefreshToken,
		ExpiresIn:    session.ExpiresIn,
		TokenType:    session.TokenType,
	}, nil
}

// createOrgForUser is CreateOrg without the session: it creates the org, makes
// userUID its OWNER, records the activation milestone and seeds the default
// alerting. autoPersonalOwner, when set, marks the org as the user's
// auto-created personal org (spec 2026-10-30-04); the partial unique index on
// it makes a concurrent second creation fail instead of yielding two orgs.
func (s *Service) createOrgForUser(
	ctx context.Context, userUID string, req CreateOrgRequest, autoPersonalOwner *string,
) (*models.Organization, error) {
	slug := req.Slug

	if slug == "" {
		// No slug asked for: derive one, preferring SlugBase (a hint — e.g.
		// the first name behind a localized possessive Name) and falling back
		// to Name when SlugBase is empty or normalizes to nothing usable.
		// GenerateUnique already tries candidates in order, normalizes, caps
		// at MaxLen and appends 2, 3, ... on collision, so two people who both
		// end up with "acme" get "acme" and "acme2" instead of the second one
		// meeting a 409 they cannot act on.
		slug = orgslug.GenerateUnique(ctx, s.db, req.SlugBase, req.Name)
	} else {
		// Validate slug
		if !orgslug.IsValid(slug) {
			return nil, ErrInvalidOrgSlug
		}

		// Check slug availability
		existing, err := s.db.GetOrganizationBySlug(ctx, slug)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}

		if existing != nil {
			return nil, ErrOrgSlugTaken
		}
	}

	// Create organization
	org := &models.Organization{
		UID:                  uuid.New().String(),
		Slug:                 slug,
		Name:                 req.Name,
		AutoPersonalOwnerUID: autoPersonalOwner,
	}
	now := time.Now()
	org.CreatedAt = now
	org.UpdatedAt = now

	if createOrgErr := s.db.CreateOrganization(ctx, org); createOrgErr != nil {
		return nil, fmt.Errorf("failed to create organization: %w", createOrgErr)
	}

	// The creator owns the org they just created: owner outranks admin, and
	// only an owner may delete the org or grant/revoke ownership (spec
	// 2026-08-08-11). Without this the creator becomes indistinguishable from
	// any admin they later promote.
	member := models.NewOrganizationMember(org.UID, userUID, models.MemberRoleOwner)
	member.JoinedAt = &now

	if createMemberErr := s.db.CreateOrganizationMember(ctx, member); createMemberErr != nil {
		return nil, fmt.Errorf("failed to create membership: %w", createMemberErr)
	}

	source := activation.SourceRegularForm
	if autoPersonalOwner != nil {
		source = activation.SourceSystem
	}

	activation.Emit(ctx, s.db, org.UID,
		models.EventTypeOrgActivationSignupCompleted,
		source, userUID)

	// Seed default alerting so a brand-new org isn't silent by default (spec
	// 2026-08-28-15). Best-effort: a seed failure must never fail org
	// creation. This only runs for a genuinely self-created org — the
	// bootstrap default org (job_startup.go) and the test-mode fixtures
	// (testdata.go) both create organizations by writing rows directly and
	// never call CreateOrg, so they are excluded structurally rather than by
	// a special case here.
	s.seedOrgDefaults(ctx, org, userUID)

	return org, nil
}

// seedOrgDefaults seeds the convenience rows that make a self-created org
// alert-capable and report-capable from minute one:
//
//   - One enabled, isDefault email integration addressed to the owner. It is
//     an ordinary integration row — the existing isDefault auto-attach
//     (checks/service.go's ListDefaultChannels, consulted from CreateCheck)
//     wires it onto every check the org creates from here on, with no
//     retro-attach logic needed because the org has zero checks yet.
//   - One enabled, org-wide weekly ReportSchedule with the owner as
//     recipient. Both scope slices are left empty (org-wide), so checks
//     added later are covered automatically; the hourly uptime-report job
//     picks it up with no further wiring.
//
// Both rows are written via s.db directly, exactly like the org and
// membership just above, rather than through the integrations/reportschedules
// services — that keeps this seed free of any handler-package dependency
// (no service→service cycle risk) while still recording the same
// integration.created audit event CreateIntegration would, so the seeded
// channel is indistinguishable from a hand-created one in the events feed.
// ReportSchedule creation has no audit event on the hand-made path either, so
// a plain db write already gives full parity there.
//
// Deliberately best-effort: an error here is logged and swallowed. A signup
// that 500s because a convenience row could not be written is strictly worse
// than the org staying silent, which is the bug this closes.
func (s *Service) seedOrgDefaults(ctx context.Context, org *models.Organization, userUID string) {
	owner, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		slog.WarnContext(ctx, "failed to load org creator for default alerting seed",
			"error", err, "orgUID", org.UID)

		return
	}

	// Never log owner.Email below — same PII bar as ReportSchedule.Recipients.
	integration := models.NewIntegration(org.UID, models.ConnectionTypeEmail, "Email alerts")
	integration.IsDefault = true
	integration.Settings["to"] = []string{owner.Email}

	if createIntErr := s.db.CreateChannel(ctx, integration); createIntErr != nil {
		slog.WarnContext(ctx, "failed to seed default email integration",
			"error", createIntErr, "orgUID", org.UID)
	} else {
		audit.Record(ctx, s.db, org.UID, models.EventTypeIntegrationCreated,
			audit.Target{Type: "integration", UID: integration.UID, Name: integration.Name},
			models.JSONMap{
				"integration_type": string(integration.Type),
				"enabled":          integration.Enabled,
			})
	}

	schedule := models.NewReportSchedule(org.UID, "Weekly uptime report", models.ReportFrequencyWeekly)
	schedule.Recipients = []string{owner.Email}

	if createSchedErr := s.db.CreateReportSchedule(ctx, schedule); createSchedErr != nil {
		slog.WarnContext(ctx, "failed to seed default weekly report schedule",
			"error", createSchedErr, "orgUID", org.UID)
	}
}

// InviteRequest contains the request data for creating an invitation.
type InviteRequest struct {
	Email     string `json:"email"`
	Role      string `json:"role"`
	ExpiresIn string `json:"expiresIn"` // "1h", "6h", "12h", "24h", "48h", "1w" (default: "24h")
	// App selects the target application. Both accepted values now resolve to
	// the one remaining dashboard (config.DashboardBasePath); it is kept only
	// so existing API clients keep working.
	App string `json:"app"` // "dash0" or "dash" (default: "dash0")
}

// getAllowedInviteExpirations returns the accepted expiresIn values mapped to durations.
func getAllowedInviteExpirations() map[string]time.Duration {
	return map[string]time.Duration{
		"1h":            time.Hour,
		"6h":            6 * time.Hour,
		"12h":           12 * time.Hour,
		durationLabel24: 24 * time.Hour,
		"48h":           48 * time.Hour,
		"1w":            7 * 24 * time.Hour,
	}
}

// ErrInvalidExpiresIn is returned when an invalid expiresIn value is provided.
var ErrInvalidExpiresIn = errors.New("invalid expiresIn: must be one of 1h, 6h, 12h, 24h, 48h, 1w")

// inviteLifetime is how the invitation email words an expiresIn code: a count
// of account.duration.hours or account.duration.days.
type inviteLifetime struct {
	count int
	unit  string
}

// inviteLifetimes maps each accepted expiresIn code to the phrase shown in
// the invitation email ("This invitation expires in ..."). Kept as a literal
// map (rather than deriving from the time.Duration, which would read "168
// hours" or need a rounding rule) so the email always reads naturally. Keys
// mirror getAllowedInviteExpirations exactly.
func inviteLifetimes() map[string]inviteLifetime {
	const hours, days = "account.duration.hours", "account.duration.days"

	return map[string]inviteLifetime{
		"1h":            {1, hours},
		"6h":            {6, hours},
		"12h":           {12, hours},
		durationLabel24: {24, hours},
		"48h":           {48, hours},
		"1w":            {7, days},
	}
}

// InviteExpiresIn words an expiresIn code (e.g. "24h") in loc for the
// invitation email: "24 hours", "24 heures", "24 Stunden". Falls back to the
// raw code for any value outside getAllowedInviteExpirations (defensive only:
// CreateInvitation validates the code first). Exported for the email preview.
func InviteExpiresIn(loc i18n.Locale, expiresIn string) string {
	if lifetime, ok := inviteLifetimes()[expiresIn]; ok {
		return loc.Tn(lifetime.unit, lifetime.count)
	}

	return expiresIn
}

// ErrInvalidApp is returned when an invalid app value is provided. Since spec
// 2026-09-09-01 the two accepted values are equivalent — both resolve to
// config.DashboardBasePath — so this only guards the accepted-value set, it no
// longer selects a target application.
var ErrInvalidApp = errors.New("invalid app: must be one of dash0, dash")

// InviteResponse contains the response after creating an invitation.
type InviteResponse struct {
	UID       string    `json:"uid"`
	Token     string    `json:"token"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	InviteURL string    `json:"inviteUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
	// EmailSent reports whether the invitation email was queued for
	// delivery — NOT confirmation that it reached an inbox, since delivery
	// itself is async (job type "email"). False when email sending is
	// disabled instance-wide, or when enqueueing the job failed; either way
	// the dashboard must treat InviteURL as the only channel.
	EmailSent bool `json:"emailSent"`
}

// InviteListItem represents an invitation in a list response.
type InviteListItem struct {
	UID       string     `json:"uid"`
	Email     string     `json:"email"`
	Role      string     `json:"role"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

// InviteListResponse contains a list of invitations.
type InviteListResponse struct {
	Data []InviteListItem `json:"data"`
}

// InviteInfoResponse contains public info about an invitation.
type InviteInfoResponse struct {
	OrgName string `json:"orgName"`
	OrgSlug string `json:"orgSlug"`
	Role    string `json:"role"`
	Email   string `json:"email"`
}

// AcceptInviteRequest contains the request data for accepting an invitation.
type AcceptInviteRequest struct {
	Token    string `json:"token"`
	Name     string `json:"name"`
	Password string `json:"password"`
	// Locale and Timezone seed the preferences of an account created by the
	// acceptance (an existing account keeps its own). Optional and lenient,
	// like RegisterRequest's.
	Locale   string `json:"locale,omitempty"`
	Timezone string `json:"timezone,omitempty"`
}

// validateInviteRequest checks the role, the app and the address of an
// invitation, and returns the trimmed address.
func validateInviteRequest(req *InviteRequest) (string, error) {
	// Validate role. `owner` is deliberately NOT invitable: ownership is granted
	// by an owner on the members page, where the caller's owner role is checked
	// live (spec 2026-08-08-11). An invitation is consumed later, by whoever
	// holds the link, long after the inviter's role could have changed.
	if role := models.MemberRole(req.Role); role != models.MemberRoleAdmin &&
		role != models.MemberRoleUser && role != models.MemberRoleViewer {
		return "", fmt.Errorf("%w: invalid role", ErrInvalidCredentials)
	}

	// Validate app
	if req.App != appNameDash0 && req.App != "dash" {
		return "", ErrInvalidApp
	}

	return invitationAddress(req.Email)
}

// invitationAddress trims the invitee address. The invitation mail goes to
// it, so one the mail sender cannot parse is refused instead of stored for an
// invitation nobody receives. No address at all is a link-only invitation.
func invitationAddress(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}

	address, ok := plainSendableAddress(raw)
	if !ok {
		return "", ErrInvalidEmail
	}

	return address, nil
}

// CreateInvitation creates an invitation for a user to join an organization.
//
//nolint:funlen // Validation, storage, indexing and email form one flow
func (s *Service) CreateInvitation(
	ctx context.Context, orgSlug, inviterUID string, req InviteRequest,
) (*InviteResponse, error) {
	address, err := validateInviteRequest(&req)
	if err != nil {
		return nil, err
	}

	req.Email = address

	// Resolve expiration duration
	ttl, ok := getAllowedInviteExpirations()[req.ExpiresIn]
	if !ok {
		return nil, ErrInvalidExpiresIn
	}

	// Get organization
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	if capErr := s.checkInvitationCap(ctx, org.UID); capErr != nil {
		return nil, capErr
	}

	// Generate token
	tokenBytes := make([]byte, registrationTokenSize)

	if _, randErr := rand.Read(tokenBytes); randErr != nil {
		return nil, fmt.Errorf("failed to generate token: %w", randErr)
	}

	token := hex.EncodeToString(tokenBytes)

	// Store in state entries (org-scoped). The entry is keyed by the token's
	// hash and never holds the plaintext token: a reader of state_entries
	// must not be able to rebuild a usable invite link (spec 2026-09-26-02).
	// The plaintext only leaves through the response and the email below.
	stateValue := &models.JSONMap{
		keyEmail:     req.Email,
		"role":       req.Role,
		"inviterUID": inviterUID,
	}

	stateKey := inviteKeyPrefix + hashPendingToken(token)

	if storeErr := s.db.SetStateEntry(ctx, &org.UID, stateKey, stateValue, &ttl); storeErr != nil {
		return nil, fmt.Errorf("failed to store invitation: %w", storeErr)
	}

	// Global index entry, same key, no organization: the public invite
	// routes resolve the token to its org through it in one lookup instead
	// of probing every organization (spec 2026-10-28-03). Same TTL.
	indexValue := &models.JSONMap{keyInviteOrgUID: org.UID}
	if storeErr := s.db.SetStateEntry(ctx, nil, stateKey, indexValue, &ttl); storeErr != nil {
		return nil, fmt.Errorf("failed to index invitation: %w", storeErr)
	}

	// Per-invitee index: lets a sign-in find its pending invitations with one
	// prefix read instead of scanning every invitation of the instance.
	emailValue := &models.JSONMap{keyInviteOrgUID: org.UID, keyInviteKey: stateKey}
	if storeErr := s.db.SetStateEntry(ctx, nil, inviteEmailKey(req.Email, org.UID), emailValue, &ttl); storeErr != nil {
		return nil, fmt.Errorf("failed to index invitation by email: %w", storeErr)
	}

	// Get the state entry to return its UID
	entry, err := s.db.GetStateEntry(ctx, &org.UID, stateKey)
	if err != nil || entry == nil {
		return nil, fmt.Errorf("failed to retrieve invitation: %w", err)
	}

	// The invite link always targets the dashboard base path. `app` is kept in
	// the request shape for backwards compatibility, but the legacy "dash"
	// application it used to be able to select no longer exists (spec
	// 2026-09-09-01), so both accepted values resolve here.
	baseURL := s.fullCfg.Server.BaseURL
	inviteURL := fmt.Sprintf("%s%s/invite/%s", baseURL, config.DashboardBasePath, token)

	expiresAt := time.Now().Add(ttl)

	// Send invitation email
	emailSent := s.sendInvitationEmail(ctx, org, req.Email, inviterUID, req.Role, req.ExpiresIn, inviteURL)

	audit.Record(ctx, s.db, org.UID, models.EventTypeMemberInvited,
		audit.Target{Type: auditTargetMember, Name: req.Email},
		models.JSONMap{
			auditKeyEmail: req.Email,
			auditKeyRole:  req.Role,
		})

	return &InviteResponse{
		UID:       entry.UID,
		Token:     token,
		Email:     req.Email,
		Role:      req.Role,
		InviteURL: inviteURL,
		ExpiresAt: expiresAt,
		EmailSent: emailSent,
	}, nil
}

// inviteEmailKey is the per-invitee index key of an invitation: the email is
// hashed (case-insensitively) so the key holds no address.
func inviteEmailKey(email, orgUID string) string {
	return inviteEmailKeyPrefix + hashPendingToken(strings.ToLower(strings.TrimSpace(email))) + ":" + orgUID
}

// maxInvitationsFor returns the live-invitation cap of an org: the constant,
// or its seat cap when lower.
func (s *Service) maxInvitationsFor(ctx context.Context, orgUID string) int {
	limit := maxLiveInvitationsPerOrg

	seats, ok := s.entitlements.(interface {
		MaxUsers(ctx context.Context, orgUID string) (*int, error)
	})
	if !ok {
		return limit
	}

	maxSeats, err := seats.MaxUsers(ctx, orgUID)
	if err != nil || maxSeats == nil {
		return limit
	}

	return min(limit, *maxSeats)
}

// checkInvitationCap refuses a new invitation once the org has its maximum
// of live ones. Expired entries are not listed, revoked ones are deleted, so
// both free their slot.
func (s *Service) checkInvitationCap(ctx context.Context, orgUID string) error {
	entries, err := s.db.ListStateEntries(ctx, &orgUID, inviteKeyPrefix)
	if err != nil {
		return fmt.Errorf("failed to count invitations: %w", err)
	}

	if len(entries) >= s.maxInvitationsFor(ctx, orgUID) {
		return ErrTooManyInvitations
	}

	return nil
}

// ListInvitations lists pending invitations for an organization.
func (s *Service) ListInvitations(ctx context.Context, orgSlug string) (*InviteListResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	entries, err := s.db.ListStateEntries(ctx, &org.UID, inviteKeyPrefix)
	if err != nil {
		return nil, fmt.Errorf("failed to list invitations: %w", err)
	}

	items := make([]InviteListItem, 0, len(entries))

	for _, entry := range entries {
		if entry.Value == nil {
			continue
		}

		val := *entry.Value

		items = append(items, InviteListItem{
			UID:       entry.UID,
			Email:     stringFromMap(val, "email"),
			Role:      stringFromMap(val, "role"),
			ExpiresAt: entry.ExpiresAt,
			CreatedAt: entry.CreatedAt,
		})
	}

	return &InviteListResponse{Data: items}, nil
}

// RevokeInvitation revokes an invitation by its UID.
func (s *Service) RevokeInvitation(ctx context.Context, orgSlug, invitationUID string) error {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return ErrOrganizationNotFound
	}

	// Find the entry by UID in the list
	entries, err := s.db.ListStateEntries(ctx, &org.UID, inviteKeyPrefix)
	if err != nil {
		return fmt.Errorf("failed to list invitations: %w", err)
	}

	for _, entry := range entries {
		if entry.UID == invitationUID {
			return s.deleteInvite(ctx, org.UID, entry.Key)
		}
	}

	return ErrInvitationNotFound
}

// findInvite locates the live invitation a plaintext token refers to. It
// returns the matching org-scoped entry (whose Key is the one to delete on
// acceptance) and its org, or ErrInvitationNotFound.
//
// The lookup goes through the global index entry CreateInvitation writes
// (invite:<hash>, no organization, value {orgUID}), so it costs a fixed
// number of queries whatever the organization count: the route is public,
// and scanning every organization per request was a DoS (spec 2026-10-28-03).
// Invites created before that spec have no index entry and are not found:
// admins re-send them.
//
// A stored hash presented as the token hashes to another key and misses.
func (s *Service) findInvite(
	ctx context.Context, token string,
) (*models.StateEntry, *models.Organization, error) {
	if token == "" {
		return nil, nil, ErrInvitationNotFound
	}

	key := inviteKeyPrefix + hashPendingToken(token)

	index, err := s.db.GetStateEntry(ctx, nil, key)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to look up invitation: %w", err)
	}

	if index == nil || index.Value == nil {
		return nil, nil, ErrInvitationNotFound
	}

	orgUID := stringFromMap(*index.Value, keyInviteOrgUID)
	if orgUID == "" {
		return nil, nil, ErrInvitationNotFound
	}

	entry, err := s.db.GetStateEntry(ctx, &orgUID, key)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get invitation: %w", err)
	}

	if entry == nil || entry.Value == nil {
		return nil, nil, ErrInvitationNotFound
	}

	org, err := s.db.GetOrganization(ctx, orgUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrInvitationNotFound
		}

		return nil, nil, fmt.Errorf("failed to get organization: %w", err)
	}

	return entry, org, nil
}

// deleteInvite consumes or revokes an invitation: its org-scoped entry and
// the global index entry findInvite resolves it through share the key.
func (s *Service) deleteInvite(ctx context.Context, orgUID, key string) error {
	// The per-invitee index entry goes too, unless a newer invitation of the
	// same org to the same address now owns it.
	if entry, getErr := s.db.GetStateEntry(ctx, &orgUID, key); getErr == nil && entry != nil && entry.Value != nil {
		if email := stringFromMap(*entry.Value, keyEmail); email != "" {
			emailKey := inviteEmailKey(email, orgUID)

			idx, idxErr := s.db.GetStateEntry(ctx, nil, emailKey)
			if idxErr == nil && idx != nil && idx.Value != nil && stringFromMap(*idx.Value, keyInviteKey) == key {
				_, _ = s.db.DeleteStateEntry(ctx, nil, emailKey)
			}
		}
	}

	if _, err := s.db.DeleteStateEntry(ctx, &orgUID, key); err != nil {
		return err
	}

	_, err := s.db.DeleteStateEntry(ctx, nil, key)

	return err
}

// GetInviteInfo returns public information about an invitation.
func (s *Service) GetInviteInfo(ctx context.Context, token string) (*InviteInfoResponse, error) {
	entry, org, err := s.findInvite(ctx, token)
	if err != nil {
		return nil, err
	}

	val := *entry.Value

	return &InviteInfoResponse{
		OrgName: org.Name,
		OrgSlug: org.Slug,
		Role:    stringFromMap(val, "role"),
		Email:   maskEmail(stringFromMap(val, "email")),
	}, nil
}

// AcceptInvite accepts an invitation and creates/authenticates the user.
//
// callerUID is the UID of the authenticated caller, or "" for an anonymous
// request. An invitation addressed to an existing account is accepted only by
// that account, signed in: the invite token alone proves nothing, the inviter
// holds it (spec 2026-10-16-06). Every check runs before any write, so a
// refused attempt creates nothing and leaves the invitation in place.
//
//nolint:cyclop,funlen,gocritic // multiple steps; req is the decoded wire shape, passed by value
func (s *Service) AcceptInvite(ctx context.Context, req AcceptInviteRequest, callerUID string) (*LoginResponse, error) {
	// Find the invitation through its global index entry. matchedEntry.Key
	// is the key the deletes below must use.
	matchedEntry, matchedOrg, err := s.findInvite(ctx, req.Token)
	if err != nil {
		return nil, err
	}

	val := *matchedEntry.Value
	inviteEmail := stringFromMap(val, "email")
	inviteRole := stringFromMap(val, "role")
	inviterUID := stringFromMap(val, "inviterUID")

	// Check if user exists
	user, err := s.db.GetUserByEmail(ctx, inviteEmail)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	if err = checkInviteCaller(user, callerUID); err != nil {
		return nil, err
	}

	if err = refuseAgentAccount(user); err != nil {
		return nil, err
	}

	// A password account (a new invitee, or a password sent along) is local
	// login: refused while it is off. An invitee who signed in through SSO
	// accepts with no password, which keeps working (spec 2026-11-21-02).
	if user == nil || req.Password != "" {
		if err = s.requireLocalLogin(ctx); err != nil {
			return nil, err
		}
	}

	alreadyMember, err := s.checkInviteSeat(ctx, user, matchedOrg.UID)
	if err != nil {
		return nil, err
	}

	now := time.Now()

	if user == nil {
		// Create new user
		if len(req.Password) < minPasswordLength {
			return nil, fmt.Errorf("%w: password must be at least %d characters", ErrInvalidCredentials, minPasswordLength)
		}

		hash, hashErr := passwords.Hash(req.Password)
		if hashErr != nil {
			return nil, fmt.Errorf("failed to hash password: %w", hashErr)
		}

		user = models.NewUser(inviteEmail)
		user.Name = req.Name
		user.PasswordHash = &hash
		user.EmailVerifiedAt = &now
		user.Preferences = signupPreferences(req.Locale, req.Timezone)

		if createErr := createUserAndCapture(ctx, s.db, user, signupMethodInvite); createErr != nil {
			return nil, fmt.Errorf("failed to create user: %w", createErr)
		}
	}

	if alreadyMember {
		// Just clean up and login
		_ = s.deleteInvite(ctx, matchedOrg.UID, matchedEntry.Key)
	} else {
		// Create membership
		role := models.MemberRole(inviteRole)
		member := models.NewOrganizationMember(matchedOrg.UID, user.UID, role)
		member.JoinedAt = &now
		if inviterUID != "" {
			member.InvitedByUID = &inviterUID
			member.InvitedAt = &now
		}

		if createErr := s.db.CreateOrganizationMember(ctx, member); createErr != nil {
			return nil, fmt.Errorf("failed to create membership: %w", createErr)
		}

		audit.Record(auditActorCtx(ctx, user.UID, Context{}), s.db, matchedOrg.UID,
			models.EventTypeMemberJoined,
			audit.Target{Type: auditTargetMember, UID: user.UID, Name: user.Email},
			models.JSONMap{
				auditKeyEmail:  user.Email,
				auditKeyRole:   string(role),
				auditKeySource: "invitation",
			})

		// Delete the invitation
		_ = s.deleteInvite(ctx, matchedOrg.UID, matchedEntry.Key)
	}

	// Auto-join matching orgs for new users
	s.autoJoinMatchingOrgs(ctx, user)

	// Get the actual membership role (might differ if already existed)
	membership, err := s.db.GetMemberByUserAndOrg(ctx, user.UID, matchedOrg.UID)
	if err != nil {
		return nil, fmt.Errorf("failed to get membership: %w", err)
	}

	role := string(membership.Role)

	// Generate tokens
	refreshTokenValue, err := s.generateRefreshToken()
	if err != nil {
		return nil, err
	}

	refreshToken := models.NewUserToken(user.UID, &matchedOrg.UID, refreshTokenValue, models.TokenTypeRefresh)
	expiresAt := s.refreshTokenExpiry(ctx, matchedOrg.UID, now, now)
	refreshToken.ExpiresAt = &expiresAt
	refreshToken.LastActiveAt = &now

	authContext := contextFromRequestMeta(ctx, Context{})
	createdWith := authContext.ToMap()
	createdWith[keyMethod] = AuthMethodInvitation
	refreshToken.Properties = models.JSONMap{keyCreatedWith: createdWith}

	// Accepting from a signed-in session keeps that session's sign-in time;
	// accepting while signed out signs in.
	signIn := sessionSignIn{at: now.Unix()}
	if callerUID != "" {
		signIn = callerSignIn(ctx)
	}

	stampSignIn(refreshToken, signIn)

	if err = s.startSession(
		ctx, actorFromUser(user), matchedOrg, refreshToken, role, AuthMethodInvitation, authContext,
	); err != nil {
		return nil, fmt.Errorf("failed to store refresh token: %w", err)
	}

	accessToken, err := s.generateAccessToken(user.UID, matchedOrg.Slug, role, refreshToken.UID, user.Demo, signIn) //nolint:contextcheck,lll // own context
	if err != nil {
		return nil, err
	}

	orgSummaries, errOrgs := s.getOrganizationsForUser(ctx, user.UID)
	if errOrgs != nil {
		return nil, fmt.Errorf("failed to list user organizations: %w", errOrgs)
	}

	return &LoginResponse{
		AccessToken:   accessToken,
		RefreshToken:  refreshTokenValue,
		ExpiresIn:     int(s.cfg.AccessTokenExpiry.Seconds()),
		TokenType:     tokenTypeBearer,
		User:          s.sessionUserInfo(ctx, user, role, matchedOrg, signIn.mfa),
		Organization:  newOrganizationInfo(matchedOrg),
		Organizations: orgSummaries,
	}, nil
}

// checkInviteSeat enforces the org's MaxUsers cap on an invitation, before
// anything is written. It reports whether invitee (nil when they have no
// account yet) is already a member: a member takes no new seat.
func (s *Service) checkInviteSeat(ctx context.Context, invitee *models.User, orgUID string) (bool, error) {
	if invitee != nil {
		if _, err := s.db.GetMemberByUserAndOrg(ctx, invitee.UID, orgUID); err == nil {
			return true, nil
		}
	}

	return false, s.CheckMembershipSlot(ctx, orgUID)
}

// checkInviteCaller decides who may accept an invitation. invitee is the
// account the invited email belongs to (nil when there is none); callerUID is
// the authenticated caller ("" when anonymous). UIDs are compared, never
// email strings.
func checkInviteCaller(invitee *models.User, callerUID string) error {
	switch {
	case invitee == nil && callerUID != "":
		// Signed in, but the invitee has no account yet: the caller is not them.
		return ErrInviteEmailMismatch
	case invitee == nil:
		return nil
	case callerUID == "":
		return ErrInviteLoginRequired
	case callerUID != invitee.UID:
		return ErrInviteEmailMismatch
	default:
		return nil
	}
}

// OrgSettingsResponse contains org settings.
type OrgSettingsResponse struct {
	RegistrationEmailPattern string `json:"registrationEmailPattern"`
	// SessionMaxDurationSeconds is this org's auth.session_max_duration
	// override, in seconds, or nil when the org has no override and
	// inherits the system-wide value (spec B.2/B.4). The UI shows the
	// effective/inherited value separately via
	// GET /api/v1/system/parameters (super-admin) — this field is only the
	// org-level override itself, so the settings page can distinguish "not
	// set" from "explicitly set to the same number".
	SessionMaxDurationSeconds *int `json:"sessionMaxDurationSeconds,omitempty"`
	// DefaultEscalationPolicyUID is the org-wide fallback escalation policy
	// applied to checks that resolve to no policy of their own (check → group →
	// org default → none). nil/absent = no org default (legacy behavior).
	DefaultEscalationPolicyUID *string `json:"defaultEscalationPolicyUid,omitempty"`
	// InheritingCheckCount is how many of the org's live checks currently
	// resolve to no policy of their own — the blast radius of setting or
	// changing DefaultEscalationPolicyUID. Always present.
	InheritingCheckCount int `json:"inheritingCheckCount"`
	// TracerouteOnFailure is the ORG-LEVEL default for the path capture taken
	// when a check goes down on a network-reachability failure (spec
	// 2026-08-21-10). It applies to every check whose own
	// `tracerouteOnFailure` is `inherit`.
	//
	// ALWAYS PRESENT, and true when the org has never set it — the spec's
	// "org-level default (on)". A nullable field here would make the settings
	// page render an unchecked box for an org that is in fact tracing.
	TracerouteOnFailure bool `json:"tracerouteOnFailure"`
	// AvailabilityExcludeMaintenance is the ORG-LEVEL switch for whether the
	// dash0 availability surfaces (dashboard strips and tiles, check page strip
	// and table) leave probes recorded during maintenance out (spec
	// 2026-12-09-01). ALWAYS PRESENT, true when never set.
	AvailabilityExcludeMaintenance bool `json:"availabilityExcludeMaintenance"`
	// StatusPageAllowedEmbedOrigins lists the scheme+host origins allowed to
	// frame this org's public status pages (spec 2026-09-25-28). They are
	// rendered into the status page's `frame-ancestors`, after 'self'. ALWAYS
	// PRESENT; empty means only the SolidPing origin itself may frame them.
	StatusPageAllowedEmbedOrigins []string `json:"statusPageAllowedEmbedOrigins"`
	// ReminderIntervalSeconds is the org default reminder interval for every
	// check whose own `reminderIntervalSeconds` is null (spec 2026-10-12-16).
	// ALWAYS PRESENT; 0 (off) when the org never set it.
	ReminderIntervalSeconds int `json:"reminderIntervalSeconds"`
	// BrowserSealingMode is `optional` (server or browser encryption, per
	// check) or `required` (plaintext check secrets refused), spec
	// 2026-11-08-01. ALWAYS PRESENT; `optional` when never set.
	BrowserSealingMode string `json:"browserSealingMode"`
	// RequireTwoFactor is whether every member must have a second factor
	// (TOTP or a passkey) to use the org (spec 2026-12-13-10). ALWAYS
	// PRESENT; true when the server switch enforces it.
	RequireTwoFactor bool `json:"requireTwoFactor"`
	// RequireTwoFactorEnforcedByServer is true when auth.require_two_factor
	// is on server-wide: the org setting cannot be turned off.
	RequireTwoFactorEnforcedByServer bool `json:"requireTwoFactorEnforcedByServer"`
	// MembersWithoutTwoFactor counts the members who have no second factor:
	// those the requirement blocks, or would block once turned on.
	MembersWithoutTwoFactor int `json:"membersWithoutTwoFactor"`
	// AuditRetentionSettings is the audit log retention (spec 2026-12-16-32),
	// flattened into the response.
	AuditRetentionSettings
}

// GetOrgSettings returns settings for an organization.
func (s *Service) GetOrgSettings(ctx context.Context, orgSlug string) (*OrgSettingsResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	param, err := s.db.GetOrgParameter(ctx, org.UID, "registration.email_pattern")
	if err != nil {
		return nil, err
	}

	pattern := ""
	if param != nil {
		if v, ok := param.Value["value"].(string); ok {
			pattern = v
		}
	}

	sessionParam, err := s.db.GetOrgParameter(ctx, org.UID, string(systemconfig.KeySessionMaxDuration))
	if err != nil {
		return nil, err
	}

	var sessionMaxDurationSeconds *int
	if seconds, ok := parseParamSeconds(sessionParam); ok {
		sessionMaxDurationSeconds = &seconds
	}

	inheritingCount, err := s.db.CountChecksInheritingOrgDefault(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	traceParam, err := s.db.GetOrgParameter(ctx, org.UID, models.ParamKeyTracerouteEnabled)
	if err != nil {
		return nil, err
	}

	maintParam, err := s.db.GetOrgParameter(ctx, org.UID, models.ParamKeyAvailabilityExcludeMaintenance)
	if err != nil {
		return nil, err
	}

	embedParam, err := s.db.GetOrgParameter(ctx, org.UID, models.ParamKeyStatusPageAllowedEmbedOrigins)
	if err != nil {
		return nil, err
	}

	reminderParam, err := s.db.GetOrgParameter(ctx, org.UID, models.ParamKeyIncidentReminderInterval)
	if err != nil {
		return nil, err
	}

	reminderInterval, _ := parseParamSeconds(reminderParam)

	sealingMode, err := sealing.BrowserSealingMode(ctx, s.db, org.UID)
	if err != nil {
		return nil, err
	}

	twoFactor, err := s.getOrgTwoFactorSettings(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	return &OrgSettingsResponse{
		AuditRetentionSettings:           auditRetentionSettings(audit.EffectiveRetention(ctx, s.db, s.fullCfg, org.UID)),
		RequireTwoFactor:                 twoFactor.required,
		RequireTwoFactorEnforcedByServer: twoFactor.enforcedByServer,
		MembersWithoutTwoFactor:          twoFactor.membersWithoutTwo,
		BrowserSealingMode:               sealingMode,
		ReminderIntervalSeconds:          reminderInterval,
		RegistrationEmailPattern:         pattern,
		SessionMaxDurationSeconds:        sessionMaxDurationSeconds,
		DefaultEscalationPolicyUID:       org.DefaultEscalationPolicyUID,
		InheritingCheckCount:             inheritingCount,
		TracerouteOnFailure:              paramBoolDefaultTrue(traceParam),
		AvailabilityExcludeMaintenance:   models.ExcludeMaintenanceFromParam(maintParam),
		StatusPageAllowedEmbedOrigins:    EmbedOriginsFromParam(embedParam),
	}, nil
}

// EmbedOriginsFromParam reads the statuspage.allowed_embed_origins parameter
// into its validated list. The read path is lenient (an entry that does not
// validate is dropped, see securityheaders.ParseEmbedOrigins), so a row
// written behind the API's back can never inject a CSP directive. Never nil,
// so the JSON field is always an array.
func EmbedOriginsFromParam(param *models.Parameter) []string {
	if param == nil {
		return []string{}
	}

	raw, ok := param.Value[models.ParameterValueKey].(string)
	if !ok {
		return []string{}
	}

	return securityheaders.ParseEmbedOrigins(raw)
}

// paramBoolDefaultTrue reads a boolean org parameter whose ABSENCE means true.
//
// The default has to live somewhere, and it lives here rather than in a row
// written at org creation: a default stamped into every org at signup is a
// default nobody can change later without a backfill, and it would make orgs
// created before the feature behave differently from ones created after.
func paramBoolDefaultTrue(param *models.Parameter) bool {
	if param == nil {
		return true
	}

	value, ok := param.Value[models.ParameterValueKey].(bool)
	if !ok {
		return true
	}

	return value
}

// UpdateOrgSettingsRequest contains the request data for updating org settings.
type UpdateOrgSettingsRequest struct {
	RegistrationEmailPattern *string `json:"registrationEmailPattern"`
	// SessionMaxDurationSeconds, when present: a value <= 0 clears the org
	// override (the org falls back to the system-wide value); a positive
	// value sets/replaces it. Omit the field entirely to leave the
	// override untouched.
	SessionMaxDurationSeconds *int `json:"sessionMaxDurationSeconds"`
	// DefaultEscalationPolicyUID, when present: an empty string clears the org
	// default (checks fall back to no policy); a non-empty UID sets it (the UID
	// must be a policy in this org). Omit the field to leave it untouched.
	DefaultEscalationPolicyUID *string `json:"defaultEscalationPolicyUid"`
	// TracerouteOnFailure sets the org-level path-trace default (spec
	// 2026-08-21-10). Omit to leave it unchanged.
	TracerouteOnFailure *bool `json:"tracerouteOnFailure"`
	// AvailabilityExcludeMaintenance sets whether the dash0 availability
	// surfaces leave maintenance probes out (spec 2026-12-09-01). Omit to leave
	// it unchanged.
	AvailabilityExcludeMaintenance *bool `json:"availabilityExcludeMaintenance"`
	// StatusPageAllowedEmbedOrigins replaces the status-page embed allowlist
	// (spec 2026-09-25-28). Each entry must be a scheme+host origin such as
	// https://intranet.acme.com; an empty array clears it. Omit to leave it
	// unchanged.
	StatusPageAllowedEmbedOrigins *[]string `json:"statusPageAllowedEmbedOrigins"`
	// ReminderIntervalSeconds sets the org default reminder interval (spec
	// 2026-10-12-16): 0 turns reminders off, otherwise 900..86400 seconds.
	// Omit to leave it unchanged.
	ReminderIntervalSeconds *int `json:"reminderIntervalSeconds"`
	// BrowserSealingMode sets `optional` or `required` (spec 2026-11-08-01).
	// Switching never touches stored checks. Omit to leave it unchanged.
	BrowserSealingMode *string `json:"browserSealingMode"`
	// RequireTwoFactor turns the org-wide two-factor requirement on or off
	// (spec 2026-12-13-10). Turning it on needs a second factor on the
	// caller's own account; turning it off is refused while the server
	// switch enforces it. Omit to leave it unchanged.
	RequireTwoFactor *bool `json:"requireTwoFactor"`
	// AuditRetentionDays raises the org's audit retention (spec
	// 2026-12-16-32): 0 removes the org value (back to the server window),
	// otherwise above the server window and at most the server maximum.
	// Owners only (checked by the handler). Omit to leave it unchanged.
	AuditRetentionDays *int `json:"auditRetentionDays"`
}

// UpdateOrgSettings updates settings for an organization.
//
//nolint:gocritic // req by value: value semantics keep the many call sites simple.
func (s *Service) UpdateOrgSettings(
	ctx context.Context, orgSlug string, req UpdateOrgSettingsRequest,
) (*OrgSettingsResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	// Validated BEFORE the first write: a refused embed origin or reminder
	// interval must refuse the whole PATCH, not land a 400 after the fields
	// above it were saved.
	if validErr := s.validateOrgSettings(ctx, &req); validErr != nil {
		return nil, validErr
	}

	var embedOrigins []string
	if req.StatusPageAllowedEmbedOrigins != nil {
		embedOrigins, err = securityheaders.NormalizeEmbedOrigins(*req.StatusPageAllowedEmbedOrigins)
		if err != nil {
			return nil, err
		}
	}

	if req.RegistrationEmailPattern != nil {
		if updateErr := s.updateEmailPattern(ctx, org.UID, *req.RegistrationEmailPattern); updateErr != nil {
			return nil, updateErr
		}
	}

	if req.SessionMaxDurationSeconds != nil {
		if updateErr := s.updateSessionMaxDuration(ctx, org.UID, *req.SessionMaxDurationSeconds); updateErr != nil {
			return nil, updateErr
		}
	}

	if req.DefaultEscalationPolicyUID != nil {
		if updateErr := s.updateDefaultEscalationPolicy(ctx, org.UID, *req.DefaultEscalationPolicyUID); updateErr != nil {
			return nil, updateErr
		}
	}

	if updateErr := s.updateOrgParameters(ctx, org, &req, embedOrigins); updateErr != nil {
		return nil, updateErr
	}

	if req.RequireTwoFactor != nil {
		if updateErr := s.updateRequireTwoFactor(ctx, org, *req.RequireTwoFactor); updateErr != nil {
			return nil, updateErr
		}
	}

	if changed := orgSettingsChangedFields(req); len(changed) > 0 {
		audit.Record(ctx, s.db, org.UID, models.EventTypeOrgSettingsUpdated,
			audit.Target{Type: "organization", UID: org.UID, Name: org.Slug},
			audit.ChangePayload(changed, nil, nil, nil))
	}

	return s.GetOrgSettings(ctx, orgSlug)
}

// validateOrgSettings checks a settings PATCH before anything is written: the
// range and enum fields, then the two-factor requirement.
func (s *Service) validateOrgSettings(ctx context.Context, req *UpdateOrgSettingsRequest) error {
	if err := validateOrgSettingsEnums(req); err != nil {
		return err
	}

	if err := s.validateAuditRetention(ctx, req.AuditRetentionDays); err != nil {
		return err
	}

	return s.validateRequireTwoFactor(ctx, req.RequireTwoFactor)
}

// validateOrgSettingsEnums checks the range and enum fields of a settings
// PATCH before anything is written.
func validateOrgSettingsEnums(req *UpdateOrgSettingsRequest) error {
	if req.ReminderIntervalSeconds != nil && !models.ValidReminderIntervalSeconds(*req.ReminderIntervalSeconds) {
		return ErrInvalidReminderInterval
	}

	if req.BrowserSealingMode != nil && *req.BrowserSealingMode != sealing.ModeOptional &&
		*req.BrowserSealingMode != sealing.ModeRequired {
		return sealing.ErrInvalidMode
	}

	return nil
}

// orgSettingsChangedFields names the settings a request actually carried.
// Field names rather than a value diff: registration_email_pattern is a regex
// that decides who may auto-join the org, and session_max_duration is a
// security control — knowing they were touched, by whom and when is the audit
// fact; reconstructing them is what GetOrgSettings is for.
//
//nolint:gocritic // req by value, like UpdateOrgSettings.
func orgSettingsChangedFields(req UpdateOrgSettingsRequest) []string {
	var changed []string

	if req.RegistrationEmailPattern != nil {
		changed = append(changed, "registration_email_pattern")
	}

	if req.SessionMaxDurationSeconds != nil {
		changed = append(changed, "session_max_duration_seconds")
	}

	if req.DefaultEscalationPolicyUID != nil {
		changed = append(changed, "default_escalation_policy_uid")
	}

	if req.TracerouteOnFailure != nil {
		changed = append(changed, "traceroute_on_failure")
	}

	if req.AvailabilityExcludeMaintenance != nil {
		changed = append(changed, "availability_exclude_maintenance")
	}

	if req.StatusPageAllowedEmbedOrigins != nil {
		changed = append(changed, "status_page_allowed_embed_origins")
	}

	if req.ReminderIntervalSeconds != nil {
		changed = append(changed, "reminder_interval_seconds")
	}

	if req.BrowserSealingMode != nil {
		changed = append(changed, "browser_sealing_mode")
	}

	return changed
}

// updateOrgParameters writes the settings stored as org parameters: the
// traceroute default, the embed allowlist (already normalized) and the
// reminder interval (already range-checked).
func (s *Service) updateOrgParameters(
	ctx context.Context, org *models.Organization, req *UpdateOrgSettingsRequest, embedOrigins []string,
) error {
	orgUID := org.UID

	if req.TracerouteOnFailure != nil {
		if err := s.db.SetOrgParameter(
			ctx, orgUID, models.ParamKeyTracerouteEnabled, *req.TracerouteOnFailure, false,
		); err != nil {
			return fmt.Errorf("set traceroute default: %w", err)
		}
	}

	if req.AvailabilityExcludeMaintenance != nil {
		if err := s.db.SetOrgParameter(
			ctx, orgUID, models.ParamKeyAvailabilityExcludeMaintenance, *req.AvailabilityExcludeMaintenance, false,
		); err != nil {
			return fmt.Errorf("set availability exclude maintenance: %w", err)
		}
	}

	if req.StatusPageAllowedEmbedOrigins != nil {
		if err := s.updateEmbedOrigins(ctx, orgUID, embedOrigins); err != nil {
			return err
		}
	}

	if req.ReminderIntervalSeconds != nil {
		if err := s.updateReminderInterval(ctx, orgUID, *req.ReminderIntervalSeconds); err != nil {
			return err
		}
	}

	if req.BrowserSealingMode != nil {
		if err := sealing.SetBrowserSealingMode(ctx, s.db, orgUID, *req.BrowserSealingMode); err != nil {
			return fmt.Errorf("set browser sealing mode: %w", err)
		}
	}

	if req.AuditRetentionDays != nil {
		return s.updateAuditRetention(ctx, org, *req.AuditRetentionDays)
	}

	return nil
}

// updateReminderInterval stores the org default reminder interval (spec
// 2026-10-12-16). 0 deletes the row: absent already means off.
func (s *Service) updateReminderInterval(ctx context.Context, orgUID string, seconds int) error {
	if seconds == 0 {
		return s.db.DeleteOrgParameter(ctx, orgUID, models.ParamKeyIncidentReminderInterval)
	}

	return s.db.SetOrgParameter(ctx, orgUID, models.ParamKeyIncidentReminderInterval, seconds, false)
}

// updateEmbedOrigins stores the status-page embed allowlist. origins must
// already have gone through securityheaders.NormalizeEmbedOrigins (done up
// front in UpdateOrgSettings): the value ends up inside a response header, so
// a `;` or a stray keyword would be a directive injection. An empty list
// deletes the row.
func (s *Service) updateEmbedOrigins(ctx context.Context, orgUID string, origins []string) error {
	if len(origins) == 0 {
		return s.db.DeleteOrgParameter(ctx, orgUID, models.ParamKeyStatusPageAllowedEmbedOrigins)
	}

	return s.db.SetOrgParameter(
		ctx, orgUID, models.ParamKeyStatusPageAllowedEmbedOrigins,
		securityheaders.FormatEmbedOrigins(origins), false,
	)
}

// updateDefaultEscalationPolicy sets or clears the org's default escalation
// policy. An empty uid clears it; a non-empty uid must reference a policy that
// lives in this org (else ErrInvalidEscalationPolicy). Resolution of in-flight
// incidents is unaffected — the default only applies at future incident-open.
func (s *Service) updateDefaultEscalationPolicy(ctx context.Context, orgUID, policyUID string) error {
	if policyUID == "" {
		return s.db.UpdateOrganization(ctx, orgUID, models.OrganizationUpdate{
			ClearDefaultEscalationPolicyUID: true,
		})
	}

	// Guard against pointing the org default at a policy from another org (or a
	// non-existent/deleted one); GetEscalationPolicy is org-scoped.
	if _, err := s.db.GetEscalationPolicy(ctx, orgUID, policyUID); err != nil {
		return ErrInvalidEscalationPolicy
	}

	return s.db.UpdateOrganization(ctx, orgUID, models.OrganizationUpdate{
		DefaultEscalationPolicyUID: &policyUID,
	})
}

func (s *Service) updateEmailPattern(ctx context.Context, orgUID, pattern string) error {
	if pattern == "" {
		return s.db.DeleteOrgParameter(ctx, orgUID, "registration.email_pattern")
	}

	if err := validateAutoJoinRegex(pattern); err != nil {
		return err
	}

	return s.db.SetOrgParameter(ctx, orgUID, "registration.email_pattern", pattern, false)
}

// updateSessionMaxDuration sets or clears the org's auth.session_max_duration
// override. seconds <= 0 clears it (the org reverts to inheriting the
// system-wide value); a positive value sets/replaces it.
func (s *Service) updateSessionMaxDuration(ctx context.Context, orgUID string, seconds int) error {
	if seconds <= 0 {
		return s.db.DeleteOrgParameter(ctx, orgUID, string(systemconfig.KeySessionMaxDuration))
	}

	return s.db.SetOrgParameter(ctx, orgUID, string(systemconfig.KeySessionMaxDuration), seconds, false)
}

// PATScopes returns the scopes stored on a PAT row (empty for a full-access
// token). The evidence API lists the organization's evidence tokens with it.
func PATScopes(token *models.UserToken) []string {
	return scopesFromProperties(token.Properties)
}

// PATName returns the name a PAT was created with.
func PATName(token *models.UserToken) string {
	name, _ := token.Properties[keyName].(string)

	return name
}

// scopesFromProperties extracts the scopes list previously stored on a
// PAT's Properties JSONMap. JSONMap round-trips through json.Unmarshal,
// so a stored []string comes back as []any of strings; we coerce it
// back. Unknown shapes return nil (= no scope restrictions).
func scopesFromProperties(props models.JSONMap) []string {
	raw, ok := props[keyScopes]
	if !ok {
		return nil
	}

	switch typed := raw.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, v := range typed {
			if s, isStr := v.(string); isStr {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func stringFromMap(m models.JSONMap, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}

	return ""
}

func maskEmail(email string) string {
	if email == "" {
		return ""
	}

	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return email
	}

	local := parts[0]
	if len(local) <= 2 {
		return local[:1] + "***@" + parts[1]
	}

	return local[:2] + "***@" + parts[1]
}

// sendInvitationEmail enqueues the invitation email and reports whether it
// was actually queued for delivery: instance-wide email sending must be
// enabled AND the job must have been created successfully. This is the value
// surfaced to the inviter as InviteResponse.EmailSent, so the dashboard can
// tell them whether the link is a convenience or their only channel.
func (s *Service) sendInvitationEmail(
	ctx context.Context, org *models.Organization,
	recipientEmail, inviterUID, role, expiresIn, inviteURL string,
) bool {
	if recipientEmail == "" {
		return false
	}

	inviter, err := s.db.GetUser(ctx, inviterUID)
	if err != nil {
		inviter = nil
	}

	// An invitee who already has an account reads its own language; a new
	// address reads the inviter's, the best guess at hand.
	loc := recipient.NewResolver(s.db).ForAddress(ctx, "", recipientEmail, recipient.HintFromUser(inviter))

	viewModel := map[string]any{
		"Role":        role,
		"InviterName": inviterName(inviter),
		"ExpiresIn":   InviteExpiresIn(loc, expiresIn),
	}
	email.ApplyOrgBranding(viewModel, org.Name, org.Slug, org.LogoURL)

	queued := s.enqueueSecretEmail(ctx, org.UID, recipientEmail, "invitation.html", loc, viewModel,
		map[string]any{"InviteURL": inviteURL})

	return s.fullCfg.Email.Enabled && queued
}

// inviterName is how the invitation names its sender: the name, else the
// address, else "" (the email then words the invitation without a sender).
func inviterName(inviter *models.User) string {
	if inviter == nil {
		return ""
	}

	if inviter.Name != "" {
		return inviter.Name
	}

	return inviter.Email
}

// --- 2FA Methods ---

const (
	twoFAPurpose         = "2fa"
	twoFATempTokenExpiry = 5 * time.Minute
	recoveryCodeCount    = 10
	// 16 random bytes (128 bits) per code → 32 hex chars. Hashed at rest
	// before storage, so the 128-bit entropy is what stands between an
	// attacker and the account, not the storage format.
	recoveryCodeBytes = 16

	// Authenticated 2FA-verification rate limit. TOTP and recovery-code
	// verification share one per-user budget under this key prefix, on the
	// same pattern as changePasswordCountKeyPrefix: the temp token bounds a
	// single verification attempt to a 5-minute window, but a user can mint
	// as many temp tokens as they want by re-submitting their password, so
	// the failed-attempt budget must span temp tokens rather than reset with
	// each one — otherwise it caps nothing.
	twoFAAttemptCountKeyPrefix = "twofa_attempt_count:"
	twoFAAttemptMaxPerUser     = 5
	twoFAAttemptWindow         = 15 * time.Minute
)

// generate2FATempToken creates a short-lived JWT for the 2FA verification step.
func (s *Service) generate2FATempToken(userUID, orgSlug, role, method string) (string, error) {
	now := time.Now()
	claims := &TwoFAClaims{
		UserUID: userUID,
		OrgSlug: orgSlug,
		Role:    role,
		Purpose: twoFAPurpose,
		Method:  method,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(twoFATempTokenExpiry)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Issuer:    jwtIssuer,
			ID:        uuid.New().String(),
		},
	}

	return s.signJWT(twoFAPurpose, claims)
}

// validate2FATempToken parses and validates a 2FA temporary token.
func (s *Service) validate2FATempToken(tempToken string) (*TwoFAClaims, error) {
	token, err := s.parsePurposeJWT(tempToken, twoFAPurpose, &TwoFAClaims{})
	if err != nil {
		return nil, ErrInvalidToken
	}

	claims, ok := token.Claims.(*TwoFAClaims)
	if !ok || !token.Valid || claims.Purpose != twoFAPurpose {
		return nil, ErrInvalidToken
	}

	return claims, nil
}

// generateRecoveryCodes generates random hex-encoded recovery codes.
func generateRecoveryCodes() ([]string, error) {
	codes := make([]string, recoveryCodeCount)

	for i := range codes {
		randBytes := make([]byte, recoveryCodeBytes)
		if _, err := rand.Read(randBytes); err != nil {
			return nil, err
		}

		codes[i] = hex.EncodeToString(randBytes)
	}

	return codes, nil
}

// Setup2FA generates a TOTP secret for the user and stores it (not yet
// enabled). TOTP is a sign-in factor, so the caller re-authenticates first
// (reauthenticateForFactor): a hijacked session must not be able to enable
// 2FA with its own authenticator and lock the owner out.
func (s *Service) Setup2FA(ctx context.Context, userUID string, req Setup2FARequest) (*Setup2FAResponse, error) {
	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if user.TOTPEnabled {
		return nil, ErrTwoFAAlreadyEnabled
	}

	if err = s.reauthenticateForFactor(ctx, user, req.CurrentPassword); err != nil {
		return nil, err
	}

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "SolidPing",
		AccountName: user.Email,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to generate TOTP key: %w", err)
	}

	secret := key.Secret()

	sealed, err := s.sealTOTPSecret(ctx, secret)
	if err != nil {
		return nil, err
	}

	if updateErr := s.db.UpdateUser(ctx, userUID, &models.UserUpdate{
		TOTPSecret: &sealed,
	}); updateErr != nil {
		return nil, updateErr
	}

	setupToken, err := s.generateTOTPSetupToken(userUID, secret) //nolint:contextcheck // own context
	if err != nil {
		return nil, err
	}

	// A successful re-authentication resets the shared counter, like a
	// successful password change does.
	s.resetChangePasswordCounter(ctx, userUID)

	return &Setup2FAResponse{
		URI:        key.URL(),
		Secret:     secret,
		SetupToken: setupToken,
	}, nil
}

// Confirm2FA validates the TOTP code, enables 2FA, and returns recovery codes.
// setupToken must be the one Setup2FA returned with the pending secret: it is
// what proves the re-authentication.
func (s *Service) Confirm2FA(ctx context.Context, userUID string, req Confirm2FARequest) (*Confirm2FAResponse, error) {
	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if user.TOTPEnabled {
		return nil, ErrTwoFAAlreadyEnabled
	}

	if user.TOTPSecret == nil || *user.TOTPSecret == "" {
		return nil, ErrTwoFANotEnabled
	}

	secret, err := s.openTOTPSecret(ctx, *user.TOTPSecret)
	if err != nil {
		return nil, err
	}

	if err = s.checkTOTPSetupToken(req.SetupToken, userUID, secret); err != nil { //nolint:contextcheck // own context
		return nil, err
	}

	if err = s.consumeTOTPCode(ctx, userUID, req.Code, secret); err != nil {
		return nil, err
	}

	recoveryCodes, err := generateRecoveryCodes()
	if err != nil {
		return nil, fmt.Errorf("failed to generate recovery codes: %w", err)
	}

	// Store only the password-hash digests (Argon2id by default): the
	// plaintext codes exist in the response and nowhere else on the server side.
	hashedCodes := make([]string, len(recoveryCodes))
	for i, code := range recoveryCodes {
		hashedCodes[i], err = passwords.Hash(code)
		if err != nil {
			return nil, fmt.Errorf("failed to hash recovery code: %w", err)
		}
	}

	enabled := true
	if updateErr := s.db.UpdateUser(ctx, userUID, &models.UserUpdate{
		TOTPEnabled:       &enabled,
		TOTPRecoveryCodes: &hashedCodes,
	}); updateErr != nil {
		return nil, updateErr
	}

	s.notifyTOTPEnabled(ctx, user)

	return &Confirm2FAResponse{
		RecoveryCodes: recoveryCodes,
	}, nil
}

// bumpTwoFAAttemptCounter increments the per-user 2FA-verification attempt
// counter (TOTP and recovery-code verification share the same budget) and
// reports whether the cap for the current window is already reached.
func (s *Service) bumpTwoFAAttemptCounter(ctx context.Context, userUID string) (bool, error) {
	return s.bumpCounter(ctx,
		twoFAAttemptCountKeyPrefix+userUID, twoFAAttemptMaxPerUser, twoFAAttemptWindow)
}

// resetTwoFAAttemptCounter clears the per-user 2FA attempt counter after a
// successful verification. Best-effort, like the change-password twin:
// login already succeeded, so a stale counter only costs a legitimate user
// their fresh budget, never a security property.
func (s *Service) resetTwoFAAttemptCounter(ctx context.Context, userUID string) {
	if _, err := s.db.DeleteStateEntry(ctx, nil, twoFAAttemptCountKeyPrefix+userUID); err != nil {
		slog.DebugContext(ctx, "Failed to delete 2FA attempt counter", "error", err)
	}
}

// Verify2FA validates a TOTP code during login and returns full login tokens.
func (s *Service) Verify2FA(
	ctx context.Context, tempToken, code string, authContext Context,
) (*LoginResponse, error) {
	claims, err := s.validate2FATempToken(tempToken) //nolint:contextcheck // own context
	if err != nil {
		return nil, err
	}

	// Rate-limit first, before the code is even looked at: the entire value
	// of 2FA is being hard to guess, so the per-user budget is spent whether
	// this attempt turns out right or wrong (mirrors
	// bumpChangePasswordCounter guarding the current-password oracle).
	limited, err := s.bumpTwoFAAttemptCounter(ctx, claims.UserUID)
	if err != nil {
		return nil, fmt.Errorf("failed to bump 2FA attempt counter: %w", err)
	}

	if limited {
		return nil, ErrRateLimited
	}

	user, err := s.db.GetUser(ctx, claims.UserUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if !user.TOTPEnabled || user.TOTPSecret == nil {
		return nil, ErrTwoFANotEnabled
	}

	secret, err := s.openTOTPSecret(ctx, *user.TOTPSecret)
	if err != nil {
		return nil, err
	}

	// Single use: a replayed code is refused like a wrong one and, the
	// budget being spent above, counts as a failed attempt.
	if err = s.consumeTOTPCode(ctx, claims.UserUID, code, secret); err != nil {
		return nil, err
	}

	s.resetTwoFAAttemptCounter(ctx, claims.UserUID)

	return s.completeLoginAfter2FA(ctx, user, claims.OrgSlug, claims.Role,
		withSecondFactor(claims.Method, SecondFactorTOTP), authContext)
}

// Recovery2FA validates a recovery code during login and returns full login tokens.
func (s *Service) Recovery2FA(
	ctx context.Context, tempToken, recoveryCode string, authContext Context,
) (*LoginResponse, error) {
	claims, err := s.validate2FATempToken(tempToken) //nolint:contextcheck // own context
	if err != nil {
		return nil, err
	}

	// Same per-user budget as Verify2FA — recovery codes are fewer valid
	// values than TOTP, so they must not get a separate allowance.
	limited, err := s.bumpTwoFAAttemptCounter(ctx, claims.UserUID)
	if err != nil {
		return nil, fmt.Errorf("failed to bump 2FA attempt counter: %w", err)
	}

	if limited {
		return nil, ErrRateLimited
	}

	user, err := s.db.GetUser(ctx, claims.UserUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	if !user.TOTPEnabled {
		return nil, ErrTwoFANotEnabled
	}

	// Verify the candidate against every stored entry, never exiting early:
	// the configured password hash is deliberately slow, and skipping it for some
	// entries would let the response time hint at where a matching code sits.
	// Fresh entries are hashes; rows written before hashing store the
	// plaintext code and keep verifying through the constant-time fallback.
	found := false
	remaining := make([]string, 0, len(user.TOTPRecoveryCodes))

	for _, storedCode := range user.TOTPRecoveryCodes {
		matched := verifyRecoveryCode(recoveryCode, storedCode)
		if matched && !found {
			found = true

			continue
		}

		remaining = append(remaining, storedCode)
	}

	if !found {
		return nil, ErrInvalidRecoveryCode
	}

	// Update recovery codes (remove used one)
	if updateErr := s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{
		TOTPRecoveryCodes: &remaining,
	}); updateErr != nil {
		return nil, updateErr
	}

	s.resetTwoFAAttemptCounter(ctx, claims.UserUID)

	return s.completeLoginAfter2FA(ctx, user, claims.OrgSlug, claims.Role,
		withSecondFactor(claims.Method, SecondFactorRecoveryCode), authContext)
}

// Disable2FA disables 2FA for the user after validating the current TOTP code.
//
// It spends the same per-user attempt budget as Verify2FA and Recovery2FA
// before the code is looked at: a stolen session or PAT must not get an
// unthrottled oracle that ends with the second factor removed.
func (s *Service) Disable2FA(ctx context.Context, userUID, code string) error {
	limited, err := s.bumpTwoFAAttemptCounter(ctx, userUID)
	if err != nil {
		return fmt.Errorf("failed to bump 2FA attempt counter: %w", err)
	}

	if limited {
		return ErrRateLimited
	}

	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUserNotFound
		}

		return err
	}

	if !user.TOTPEnabled || user.TOTPSecret == nil {
		return ErrTwoFANotEnabled
	}

	secret, err := s.openTOTPSecret(ctx, *user.TOTPSecret)
	if err != nil {
		return err
	}

	// The code that just signed the user in cannot also remove the factor.
	if err = s.consumeTOTPCode(ctx, userUID, code, secret); err != nil {
		return err
	}

	emptySecret := ""
	disabled := false
	emptyCodes := []string{}

	if err := s.db.UpdateUser(ctx, userUID, &models.UserUpdate{
		TOTPSecret:        &emptySecret,
		TOTPEnabled:       &disabled,
		TOTPRecoveryCodes: &emptyCodes,
	}); err != nil {
		return err
	}

	s.resetTwoFAAttemptCounter(ctx, userUID)
	s.notifyTOTPDisabled(ctx, user)

	return nil
}

// orglessLoginAfter2FA answers a 2FA login that names no organization: an
// access token alone, no refresh token to store.
func (s *Service) orglessLoginAfter2FA(
	user *models.User, role string, userInfo *UserInfo, orgSummaries []OrganizationSummary, now time.Time,
) (*LoginResponse, error) {
	accessToken, err := s.generateAccessToken(user.UID, "", role, "", user.Demo, sessionSignIn{at: now.Unix(), mfa: true})
	if err != nil {
		return nil, err
	}

	return &LoginResponse{
		AccessToken:   accessToken,
		ExpiresIn:     int(s.cfg.AccessTokenExpiry.Seconds()),
		TokenType:     tokenTypeBearer,
		User:          userInfo,
		Organizations: orgSummaries,
	}, nil
}

// completeLoginAfter2FA generates full login tokens after successful 2FA verification.
func (s *Service) completeLoginAfter2FA(
	ctx context.Context,
	user *models.User,
	orgSlug, role, method string,
	authContext Context,
) (*LoginResponse, error) {
	if err := refuseAgentAccount(user); err != nil {
		return nil, err
	}

	// Update last active timestamp
	now := time.Now()

	if updateErr := s.db.UpdateUser(ctx, user.UID, &models.UserUpdate{LastActiveAt: &now}); updateErr != nil {
		slog.ErrorContext(ctx, "Failed to update user last_active_at", "error", updateErr, "userUID", user.UID)
	}

	userInfo := newUserInfo(user, role)

	// Every OTHER login shape carries the caller's full organization list:
	// completeLogin gets it from resolveOrgPreference (password, LDAP, OAuth,
	// passkey) and the invitation accept re-reads it here. 2FA was the one
	// path that returned none, because resolveOrgPreference ran before the
	// challenge and its summaries were dropped along with everything else the
	// temp token does not carry.
	//
	// That asymmetry is load-bearing on the client: the dashboard decides
	// which org a fresh session may land on from this list, and an absent one
	// reads as "this user belongs to no organization at all" until a
	// follow-up /auth/me lands. One shape for every login path.
	orgSummaries, orgsErr := s.getOrganizationsForUser(ctx, user.UID)
	if orgsErr != nil {
		// Decorative, and the client refetches from /auth/me when the payload
		// carries none — never worth failing an otherwise valid login for.
		slog.ErrorContext(ctx, "Failed to list organizations after 2FA login",
			"error", orgsErr, "userUID", user.UID)

		orgSummaries = nil
	}

	if orgSlug == "" {
		return s.orglessLoginAfter2FA(user, role, userInfo, orgSummaries, now) //nolint:contextcheck // own context
	}

	// Resolve org for refresh token storage
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	refreshTokenValue, err := s.generateRefreshToken()
	if err != nil {
		return nil, err
	}

	refreshToken := models.NewUserToken(user.UID, &org.UID, refreshTokenValue, models.TokenTypeRefresh)
	expiresAt := s.refreshTokenExpiry(ctx, org.UID, now, now)
	refreshToken.ExpiresAt = &expiresAt
	refreshToken.LastActiveAt = &now
	refreshToken.Properties = models.JSONMap{
		keyCreatedWith: authContext.ToMap(),
	}
	// The code just checked is the second factor (spec 2026-12-20-02).
	signIn := sessionSignIn{at: now.Unix(), mfa: true}
	stampSignIn(refreshToken, signIn)

	if createErr := s.startSession(
		ctx, actorFromUser(user), org, refreshToken, role, method, authContext,
	); createErr != nil {
		return nil, createErr
	}

	accessToken, err := s.generateAccessToken(user.UID, orgSlug, role, refreshToken.UID, user.Demo, signIn) //nolint:contextcheck,lll // own context
	if err != nil {
		return nil, err
	}

	return &LoginResponse{
		AccessToken:   accessToken,
		RefreshToken:  refreshTokenValue,
		ExpiresIn:     int(s.cfg.AccessTokenExpiry.Seconds()),
		TokenType:     tokenTypeBearer,
		User:          userInfo,
		Organization:  newOrganizationInfo(org),
		Organizations: orgSummaries,
	}, nil
}
