package models

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
)

// OrganizationProvider links an organization to an external provider identity.
// This is the single source of truth for org↔provider mapping (e.g., Slack team, Google Workspace).
type OrganizationProvider struct {
	UID             string       `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string       `bun:"organization_uid,notnull"`
	ProviderType    ProviderType `bun:"provider_type,notnull"`
	ProviderID      string       `bun:"provider_id,notnull"` // e.g., Slack Team ID T0123456789
	ProviderName    string       `bun:"provider_name"`       // e.g., "Acme Corp Slack Workspace"
	Metadata        JSONMap      `bun:"metadata,type:jsonb,nullzero"`
	// MetadataPrivate / MetadataPrivateKeys mirror the credential-encryption
	// shape used on Check.Config — OAuth client secrets and similar live
	// here as an AES-GCM envelope at rest.
	MetadataPrivate     *string    `bun:"metadata_private,type:text,nullzero"`
	MetadataPrivateKeys *string    `bun:"metadata_private_keys,type:text,nullzero"`
	CreatedAt           time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt           time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt           *time.Time `bun:"deleted_at"`

	// Relations (for eager loading)
	Organization *Organization `bun:"rel:belongs-to,join:organization_uid=uid"`
}

// NewOrganizationProvider creates a new organization provider with generated UID.
func NewOrganizationProvider(orgUID string, providerType ProviderType, providerID string) *OrganizationProvider {
	now := time.Now()

	return &OrganizationProvider{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		ProviderType:    providerType,
		ProviderID:      providerID,
		Metadata:        make(JSONMap),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// OrganizationProviderUpdate represents fields that can be updated.
type OrganizationProviderUpdate struct {
	ProviderName         *string
	Metadata             *JSONMap
	MetadataPrivate      *string
	MetadataPrivateKeys  *string
	ClearMetadataPrivate bool
}

// SuperAdminSourceOIDC marks a super admin granted by the OIDC super-admin
// group claim (users.super_admin_source).
const SuperAdminSourceOIDC = "oidc"

// User represents a global user account.
type User struct {
	UID   string `bun:"uid,pk,type:varchar(36)"`
	Email string `bun:"email,notnull"`
	// Username is an optional handle accepted at password sign-in next to the
	// email (issue #1751), stored lowercase and unique among live users. Nil
	// means the user has none. Never an address: it cannot contain "@".
	Username        *string    `bun:"username"`
	Name            string     `bun:"name"`
	AvatarURL       string     `bun:"avatar_url"`
	PasswordHash    *string    `bun:"password_hash"`
	EmailVerifiedAt *time.Time `bun:"email_verified_at"`
	SuperAdmin      bool       `bun:"super_admin"`
	// SuperAdminSource records who granted SuperAdmin (spec 2026-11-21-02):
	// nil for a local grant (seeded, or set by a super admin), which an IdP
	// claim never touches, and SuperAdminSourceOIDC for a grant by the OIDC
	// super-admin group claim, revoked by the next login without the group.
	SuperAdminSource *string `bun:"super_admin_source"`
	// TOTPSecret holds the user's TOTP seed for 2FA. With a master key
	// configured it is a sealed envelope (JSON, encrypted with the system
	// DEK); without one it stays the legacy base32 plaintext. Sealed at
	// write time and by the startup 2FA-material migration.
	TOTPSecret  *string `bun:"totp_secret"`
	TOTPEnabled bool    `bun:"totp_enabled,notnull"`
	// TOTPRecoveryCodes holds only password-hash digests (Argon2id by default) of the one-time recovery
	// codes; the plaintext codes are returned once at 2FA confirmation and
	// never stored. Legacy rows may still hold plaintext codes, which verify
	// through a constant-time fallback until migrated.
	TOTPRecoveryCodes []string `bun:"totp_recovery_codes,type:jsonb"`
	// MustChangePassword forces a password rotation before the account can do
	// anything else. It is a GENERAL user-level capability, not a property of
	// the seeded bootstrap admin: an operator-initiated reset, an invited user
	// or a compromised-credential response all set the same flag, and every
	// consumer reads this field rather than keying on who the user is.
	//
	// While it is true, a session authenticated as this user reaches only the
	// rotation endpoint, /auth/me and /auth/logout — enforced centrally in the
	// auth layer (see internal/handlers/auth/password_rotation.go), so the API,
	// the dashboard, the CLI, PAT creation and the realtime socket are all
	// covered by one rule.
	//
	// Defaults to false, which is what keeps OAuth/SSO/LDAP users — who may
	// carry a nil PasswordHash and could not satisfy a rotation — unaffected.
	MustChangePassword bool `bun:"must_change_password,notnull"`
	// Demo marks the shared public-demo principal (spec 2026-09-06-02). Like
	// MustChangePassword it is a GENERAL user-level capability, not a property
	// of one seeded email: the JWT/PAT claims minted for such a user carry it,
	// the write guard in RequireAuth keys off it, and the demo cleanup job
	// reconciles whatever it names. Nothing anywhere matches on the address.
	//
	// On the REST API a demo session may write only what the route allowlist
	// in handlers/auth/demo_guard.go names; everything else answers 403
	// DEMO_READ_ONLY. On MCP the same decision is taken per tool call
	// (mcp/demo.go: create_check, update_check, delete_check only), because a
	// JSON-RPC route cannot tell a read from a write. Check ownership is
	// enforced in checks.Service for both.
	Demo bool `bun:"demo,notnull"`
	// SignupAttribution records where the signup came from — the campaign tags
	// and ad click identifier the marketing site forwarded on the link that
	// led here (spec 2026-09-07-03). Set once, at account creation, and never
	// updated: it is a historical fact about the signup, not a live property
	// of the user. Nil for every account that did not arrive from a tagged
	// link, which is most of them. Stored as JSON so the shape can grow
	// (another ad network's click id) without a migration.
	SignupAttribution *SignupAttribution `bun:"signup_attribution,type:jsonb"`
	// Preferences holds what the user picked: the language and timezone the
	// server writes their emails in (spec 2026-10-21-01), and dashboard
	// settings that should follow them across browsers, like the availability
	// window (spec 2026-11-09-02). Nil until the dashboard first reports them.
	// Stored as JSON so a new preference does not need a migration. Validated
	// in Go (internal/handlers/auth), never by the database.
	Preferences *UserPreferences `bun:"preferences,type:jsonb"`
	// AgentIntegrationUID is set when this user is the service account of an
	// AI agent (A2A) integration (spec 2026-12-11-12): no password, refused
	// at every login path, viewer of the integration's org, hidden from the
	// members list. Its tokens are scoped PATs created from the integration.
	AgentIntegrationUID *string    `bun:"agent_integration_uid"`
	LastActiveAt        *time.Time `bun:"last_active_at"`
	CreatedAt           time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt           time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt           *time.Time `bun:"deleted_at"`
}

// IsAgent reports whether the user is the service account of an AI agent.
func (u *User) IsAgent() bool {
	return u != nil && u.AgentIntegrationUID != nil
}

// UsernameOrEmpty returns the sign-in username, "" when the user has none.
func (u *User) UsernameOrEmpty() string {
	if u == nil || u.Username == nil {
		return ""
	}

	return *u.Username
}

// SignupAttribution is the campaign context of a signup, as forwarded by the
// marketing site (www.solidping.io appends it to every link into the
// dashboard). Every field is optional and every value is an opaque string
// chosen by whoever wrote the ad campaign — none of it identifies the person.
//
// The click identifier is the one field with a purpose beyond reporting: an
// offline conversion upload to the ad network needs the click id and the
// time the account was created, and nothing else. That is the whole reason
// this is persisted rather than only counted in analytics.
type SignupAttribution struct {
	Source   string `json:"utmSource,omitempty"`
	Medium   string `json:"utmMedium,omitempty"`
	Campaign string `json:"utmCampaign,omitempty"`
	Term     string `json:"utmTerm,omitempty"`
	Content  string `json:"utmContent,omitempty"`
	// ClickIDKind names the query parameter the click id arrived in — gclid,
	// gbraid, wbraid (Google) or msclkid (Microsoft) — so the upload goes to
	// the right network.
	ClickIDKind string `json:"clickIdKind,omitempty"`
	ClickID     string `json:"clickId,omitempty"`
	// LandingPath is the dashboard path the tagged link opened, without its
	// query string. Useful for telling an ad landing from a docs deep link.
	LandingPath string `json:"landingPath,omitempty"`
	// CapturedAt is when the dashboard first saw the tags, which can be days
	// before the account exists (the confirmation email is not always opened
	// at once).
	CapturedAt *time.Time `json:"capturedAt,omitempty"`
}

// UserPreferences is the users.preferences column. Every field is optional;
// an empty one means "not set", and the reader falls back (see
// internal/i18n/recipient).
type UserPreferences struct {
	// Locale is a supported language code: en, fr, de, es, zh, ru, pl, ja, ko, it, uk, pt-BR or pt-PT.
	Locale string `json:"locale,omitempty"`
	// Timezone is an IANA zone name, e.g. Europe/Paris.
	Timezone string `json:"timezone,omitempty"`
	// DashboardWindow is the trailing window of the dashboard's availability
	// figures: one of the DashboardWindow* values. Empty means the default,
	// DashboardWindow24h.
	DashboardWindow string `json:"dashboardWindow,omitempty"`
	// GlanceRows is how many checks the dashboard's "Checks at a glance" card
	// shows: one of 10, 25, 50 or 100. Zero means the default, 10.
	GlanceRows int `json:"glanceRows,omitempty"`
}

// The windows the dashboard's availability selector offers (spec
// 2026-11-09-02). They match the availability24h / availability7d /
// availability30d fields of GET /checks/stats.
const (
	DashboardWindow24h = "24h"
	DashboardWindow7d  = "7d"
	DashboardWindow30d = "30d"
)

// IsDashboardWindow reports whether value is a window the dashboard offers.
func IsDashboardWindow(value string) bool {
	switch value {
	case DashboardWindow24h, DashboardWindow7d, DashboardWindow30d:
		return true
	default:
		return false
	}
}

// IsGlanceRows reports whether value is a row count the glance card's selector
// offers (10, 25, 50 or 100).
func IsGlanceRows(value int) bool {
	switch value {
	case 10, 25, 50, 100:
		return true
	default:
		return false
	}
}

// IsEmpty reports whether no preference is set, so callers store NULL rather
// than an empty object.
func (p *UserPreferences) IsEmpty() bool {
	return p == nil || (p.Locale == "" && p.Timezone == "" && p.DashboardWindow == "" && p.GlanceRows == 0)
}

// IsEmpty reports whether nothing at all was captured, so callers can store a
// nil pointer instead of an empty object.
func (a *SignupAttribution) IsEmpty() bool {
	return a == nil || (a.Source == "" && a.Medium == "" && a.Campaign == "" &&
		a.Term == "" && a.Content == "" && a.ClickID == "")
}

// NewUser creates a new user with generated UID.
func NewUser(email string) *User {
	now := time.Now()

	return &User{
		UID:       uuid.New().String(),
		Email:     email,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// UserUpdate represents fields that can be updated.
type UserUpdate struct {
	Email *string
	// Username sets the sign-in name; ClearUsername sets it to NULL and wins
	// over Username.
	Username        *string
	ClearUsername   bool
	Name            *string
	AvatarURL       *string
	PasswordHash    *string
	EmailVerifiedAt *time.Time
	// ClearEmailVerifiedAt sets email_verified_at to NULL (an email change
	// un-verifies the account). It wins over EmailVerifiedAt.
	ClearEmailVerifiedAt bool
	SuperAdmin           *bool
	// SuperAdminSource sets super_admin_source; ClearSuperAdminSource sets it
	// to NULL and wins over SuperAdminSource.
	SuperAdminSource      *string
	ClearSuperAdminSource bool
	TOTPSecret            *string
	TOTPEnabled           *bool
	TOTPRecoveryCodes     *[]string
	// MustChangePassword sets or clears the forced-rotation flag. Nil leaves it
	// alone — so an unrelated profile update can never silently un-force a
	// pending rotation.
	MustChangePassword *bool
	// Demo sets or clears the shared-demo-principal flag. Nil leaves it alone.
	Demo *bool
	// Preferences replaces the whole preferences object. Nil leaves it alone;
	// an empty one stores NULL. Callers merge with the current value first.
	Preferences  *UserPreferences
	LastActiveAt *time.Time
}

// UserSearchFilter narrows SearchUsers to a page of the global user
// directory. Query, when non-empty, matches a case-insensitive substring on
// email, username or name; a literal `%` or `_` in Query is matched literally,
// never as a wildcard. Limit/Offset page the (already-filtered) result set;
// a zero Limit means "no limit" at the DB layer — callers (the HTTP handler)
// are expected to clamp it before calling in.
type UserSearchFilter struct {
	Query  string
	Limit  int
	Offset int
}

// ProviderType represents an external auth provider type.
type ProviderType string

// Provider types.
const (
	ProviderTypeGoogle    ProviderType = "google"
	ProviderTypeGitHub    ProviderType = "github"
	ProviderTypeGitLab    ProviderType = "gitlab"
	ProviderTypeMicrosoft ProviderType = "microsoft"
	ProviderTypeTwitter   ProviderType = "twitter"
	ProviderTypeSlack     ProviderType = "slack"
	ProviderTypeDiscord   ProviderType = "discord"
	ProviderTypeSAML      ProviderType = "saml"
	ProviderTypeOIDC      ProviderType = "oidc"
	// ProviderTypeLDAP identifies a user auto-provisioned or linked via an
	// LDAP/Active Directory bind (spec 2026-07-08-08, part 3). Users linked
	// this way always have a nil User.PasswordHash — see
	// Service.findOrCreateLDAPUser in internal/handlers/auth/ldap_service.go.
	ProviderTypeLDAP ProviderType = "ldap"
)

// UserProvider links a user to an external auth provider.
type UserProvider struct {
	UID          string       `bun:"uid,pk,type:varchar(36)"`
	UserUID      string       `bun:"user_uid,notnull"`
	ProviderType ProviderType `bun:"provider_type,notnull"`
	ProviderID   string       `bun:"provider_id,notnull"`
	Metadata     JSONMap      `bun:"metadata,type:jsonb,nullzero"`
	CreatedAt    time.Time    `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt    time.Time    `bun:"updated_at,notnull,default:current_timestamp"`

	// Relations (for eager loading)
	User *User `bun:"rel:belongs-to,join:user_uid=uid"`
}

// NewUserProvider creates a new user provider with generated UID.
func NewUserProvider(userUID string, providerType ProviderType, providerID string) *UserProvider {
	now := time.Now()

	return &UserProvider{
		UID:          uuid.New().String(),
		UserUID:      userUID,
		ProviderType: providerType,
		ProviderID:   providerID,
		Metadata:     make(JSONMap),
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

// InviteStateKeyPrefix prefixes the state entry of every pending invitation of
// an organization (key "invite:<hash of the token>"). The auth service writes
// them; the onboarding progress reads them to know whether an invitation is
// waiting. Listing with this prefix never matches the "invite_email:" index:
// the prefix ends with a colon.
const InviteStateKeyPrefix = "invite:"

// MemberRole represents a user's role in an organization.
type MemberRole string

// Member roles, from most to least privileged. The ordering is meaningful:
// owner > admin > user > viewer. Use MemberRole.AtLeast rather than equality
// whenever a call site gates on "at least this much privilege" — an owner must
// pass every admin gate.
const (
	MemberRoleOwner  MemberRole = "owner"
	MemberRoleAdmin  MemberRole = "admin"
	MemberRoleUser   MemberRole = "user"
	MemberRoleViewer MemberRole = "viewer"
)

// Privilege ranks for the member roles. Higher is more privileged; an unknown
// role ranks 0, below every real role, so a garbage value can never satisfy a
// gate.
const (
	memberRoleRankUnknown = 0
	memberRoleRankViewer  = 1
	memberRoleRankUser    = 2
	memberRoleRankAdmin   = 3
	memberRoleRankOwner   = 4
)

// Rank returns the role's privilege rank. Unknown roles rank below every valid
// role.
func (r MemberRole) Rank() int {
	switch r {
	case MemberRoleOwner:
		return memberRoleRankOwner
	case MemberRoleAdmin:
		return memberRoleRankAdmin
	case MemberRoleUser:
		return memberRoleRankUser
	case MemberRoleViewer:
		return memberRoleRankViewer
	default:
		return memberRoleRankUnknown
	}
}

// AtLeast reports whether the role carries at least the privilege of min. An
// unknown role never satisfies any gate; an unknown min is never satisfied
// either (it ranks 0 but a role must still be valid to pass).
func (r MemberRole) AtLeast(minRole MemberRole) bool {
	if !r.IsValid() || !minRole.IsValid() {
		return false
	}

	return r.Rank() >= minRole.Rank()
}

// IsValid reports whether the role is one of the known member roles.
func (r MemberRole) IsValid() bool {
	return r.Rank() != memberRoleRankUnknown
}

// OrganizationMember links a user to an organization with a role.
type OrganizationMember struct {
	UID             string     `bun:"uid,pk,type:varchar(36)"`
	UserUID         string     `bun:"user_uid,notnull"`
	OrganizationUID string     `bun:"organization_uid,notnull"`
	Role            MemberRole `bun:"role,notnull"`
	// RoleSource records who granted Role (spec 2026-11-21-02): nil for a
	// local grant (invite, autojoin, an admin's role change), which an IdP
	// claim never touches, and MemberRoleSourceOIDCGroup for the admin role
	// granted by the OIDC org-admin group claim, revoked by the next login
	// to the org without the group.
	RoleSource   *string    `bun:"role_source"`
	InvitedByUID *string    `bun:"invited_by_uid"`
	InvitedAt    *time.Time `bun:"invited_at"`
	JoinedAt     *time.Time `bun:"joined_at"`
	CreatedAt    time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt    time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt    *time.Time `bun:"deleted_at"`

	// Relations (for eager loading)
	User         *User         `bun:"rel:belongs-to,join:user_uid=uid"`
	Organization *Organization `bun:"rel:belongs-to,join:organization_uid=uid"`
	InvitedBy    *User         `bun:"rel:belongs-to,join:invited_by_uid=uid"`
}

// NewOrganizationMember creates a new membership with generated UID.
func NewOrganizationMember(orgUID, userUID string, role MemberRole) *OrganizationMember {
	now := time.Now()

	return &OrganizationMember{
		UID:             uuid.New().String(),
		UserUID:         userUID,
		OrganizationUID: orgUID,
		Role:            role,
		JoinedAt:        &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// OrganizationMemberUpdate represents fields that can be updated.
type OrganizationMemberUpdate struct {
	// Role, when set to a different value than the current one, also
	// overwrites role_source with RoleSource: a role change that names no
	// source is a local grant (role_source = NULL). Setting the role it
	// already has keeps role_source.
	Role       *MemberRole
	RoleSource *string
	JoinedAt   *time.Time
}

// MemberRoleSourceOIDCGroup marks a membership role granted by the OIDC
// org-admin group claim (organization_members.role_source).
const MemberRoleSourceOIDCGroup = "oidc_group"

// TokenType represents the type of user token.
type TokenType string

const (
	// TokenTypePAT represents a Personal Access Token.
	TokenTypePAT TokenType = "pat"
	// TokenTypeRefresh represents a refresh token for session management.
	TokenTypeRefresh TokenType = "refresh"
	// TokenTypeOAuthRefresh represents a rotating OAuth 2.1 refresh grant for
	// the MCP resource (spec 2026-06-20-03). The grant's client_id, scope, and
	// resource bindings ride in Properties; revocation is the row's soft
	// delete. Each redemption endpoint validates its own type, so the three
	// types can never be exchanged for one another.
	TokenTypeOAuthRefresh TokenType = "oauth_refresh"
)

// UserToken represents an authentication token (PAT, session refresh token,
// or OAuth refresh grant).
//
// The token value itself is never stored: TokenHash is HashUserToken of it
// (spec 2026-09-25-23), so a database dump yields no usable credential.
// Lookups hash the presented value and compare hashes (GetUserTokenByToken).
type UserToken struct {
	UID             string  `bun:"uid,pk,type:varchar(36)"`
	UserUID         string  `bun:"user_uid,notnull"`
	OrganizationUID *string `bun:"organization_uid"`
	// TokenHash is the lowercase hex SHA-256 of the token value.
	TokenHash    string     `bun:"token_hash,notnull"`
	Type         TokenType  `bun:"type,notnull"`
	Properties   JSONMap    `bun:"properties,type:jsonb,nullzero"`
	ExpiresAt    *time.Time `bun:"expires_at"`
	LastActiveAt *time.Time `bun:"last_active_at"`
	CreatedAt    time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt    time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt    *time.Time `bun:"deleted_at"`

	// Relations (for eager loading)
	User         *User         `bun:"rel:belongs-to,join:user_uid=uid"`
	Organization *Organization `bun:"rel:belongs-to,join:organization_uid=uid"`
}

// HashUserToken returns the at-rest form of a user token value: the lowercase
// hex SHA-256 of it.
//
// Plain SHA-256, not argon2id, on purpose (the same call statuspagekiosk and
// password-reset tokens make): every value hashed here is CSPRNG output of at
// least 192 bits (refresh tokens and OAuth grants 32 bytes, PATs "pat_" + 24
// bytes), so there is no dictionary to attack, and a PAT or refresh token is
// verified on hot paths where a memory-hard hash would cost a great deal and
// buy nothing.
func HashUserToken(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// NewUserToken creates a new user token with generated UID. token is the raw
// value handed to the client; only its hash (HashUserToken) is kept on the
// row. orgUID can be nil for global refresh tokens.
func NewUserToken(userUID string, orgUID *string, token string, tokenType TokenType) *UserToken {
	now := time.Now()

	return &UserToken{
		UID:             uuid.New().String(),
		UserUID:         userUID,
		OrganizationUID: orgUID,
		TokenHash:       HashUserToken(token),
		Type:            tokenType,
		Properties:      make(JSONMap),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// UserTokenUpdate represents fields that can be updated.
type UserTokenUpdate struct {
	Properties   *JSONMap
	ExpiresAt    *time.Time
	LastActiveAt *time.Time
}

// UserPasskey is a registered WebAuthn credential. The public key is not
// a secret, so no encryption-at-rest envelope is needed. SignCount is a
// monotonically-increasing replay guard reported by the authenticator;
// regressions indicate a cloned credential and should reject the assertion.
type UserPasskey struct {
	UID               string     `bun:"uid,pk,type:varchar(36)"`
	UserUID           string     `bun:"user_uid,notnull"`
	Name              string     `bun:"name,notnull"`
	CredentialID      []byte     `bun:"credential_id,notnull"`
	PublicKey         []byte     `bun:"public_key,notnull"`
	AAGUID            *string    `bun:"aaguid"`
	SignCount         uint32     `bun:"sign_count,notnull"`
	Transports        []string   `bun:"transports,type:jsonb,nullzero"`
	BackupEligible    bool       `bun:"backup_eligible,notnull"`
	BackupState       bool       `bun:"backup_state,notnull"`
	UserVerified      bool       `bun:"user_verified,notnull"`
	AttestationFormat *string    `bun:"attestation_format"`
	LastUsedAt        *time.Time `bun:"last_used_at"`
	CreatedAt         time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt         time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt         *time.Time `bun:"deleted_at"`

	User *User `bun:"rel:belongs-to,join:user_uid=uid"`
}

// NewUserPasskey builds a new passkey row with a generated UID.
func NewUserPasskey(userUID, name string, credentialID, publicKey []byte) *UserPasskey {
	now := time.Now()

	return &UserPasskey{
		UID:          uuid.New().String(),
		UserUID:      userUID,
		Name:         name,
		CredentialID: credentialID,
		PublicKey:    publicKey,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

// UserPasskeyUpdate carries the mutable subset of UserPasskey. SignCount
// and LastUsedAt update on every successful assertion; Name updates via
// the rename endpoint.
type UserPasskeyUpdate struct {
	Name        *string
	SignCount   *uint32
	LastUsedAt  *time.Time
	BackupState *bool
}
