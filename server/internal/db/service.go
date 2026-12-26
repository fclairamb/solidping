// Package db provides the database abstraction layer for solidping.
package db

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/migrationguard"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ErrEnrollmentTokenInvalid is returned by EnrollAgent when the presented
// enrollment token hash does not match a live (unused, unexpired, not deleted)
// token — including the single-use race where a concurrent enrollment consumed
// it first.
var ErrEnrollmentTokenInvalid = errors.New("enrollment token is invalid, expired, or already used")

// ErrDuplicateEmailToken is returned by GetCheckByEmailToken when more than one
// live email check carries the token. The unique index
// idx_checks_email_token_unique makes that unreachable, so it means data
// corruption, and the mail must be rejected rather than recorded on whichever
// row the database returns first (spec 2026-11-14-01).
var ErrDuplicateEmailToken = errors.New("email token matches more than one check")

// IncidentFlag is the per-check open-incident overlay returned by
// ListOpenIncidentFlagsByCheckUIDs. A check with no active incident has both
// fields false.
type IncidentFlag struct {
	// Open is true when an active (state=active, not deleted) incident exists
	// for the check.
	Open bool
	// RolledUp is true when that incident is a rollup child
	// (caused_by_incident_uid set) or paging-suppressed.
	RolledUp bool
}

// ErrCheckJobBusy is returned by RequestCheckRun when the job's lease state
// kept changing under it and the request could be neither made due nor
// parked. A caller should never see it in practice.
var ErrCheckJobBusy = errors.New("check job is running")

// ErrAgentNonceReplayed is returned by CheckAndStoreAgentNonce when a reconnect
// nonce was already consumed inside the retention window — a replayed
// signature, rejected cluster-wide rather than per API replica.
var ErrAgentNonceReplayed = errors.New("agent reconnect nonce already used")

// ErrInvalidBaselineKey is returned by CaptureCheckConfigBaseline for an empty
// key or one that cannot be used as a JSON path segment.
var ErrInvalidBaselineKey = errors.New("invalid baseline key")

// ErrUnknownAttachmentEntity is returned by ListOrphanAttachments for an
// entity segment it has no owning table for.
var ErrUnknownAttachmentEntity = errors.New("no orphan sweep for this attachment entity")

// UsedEnrollmentTokenListWindow is how long a consumed enrollment token stays
// visible in ListAgentEnrollmentTokens after use. The register-an-agent wizard
// polls that list to learn its token's fate: without this window a token used
// the moment the agent starts would simply vanish, indistinguishable from an
// admin canceling it. View-only — a used token can never enroll again.
const UsedEnrollmentTokenListWindow = time.Hour

// StatusPageTarget pairs a status page with the resource on it that displays a
// particular check. Returned by ListStatusPageTargetsForCheck, which is the
// entry point of the incident auto-publish policy: given a failing check, which
// public pages are supposed to say something about it?
//
// ResourceAutoPublish is the resource-level override and is deliberately
// three-state: nil means "inherit the page", which is NOT the same as an
// explicit false.
type StatusPageTarget struct {
	PageUID             string
	SectionUID          string
	ResourceUID         string
	ResourceAutoPublish *bool
	ResourcePublicName  *string
	// ViaGroup reports whether the resource targets the check's GROUP rather
	// than the check itself. A group resource renders as one public component,
	// so its members are never named individually.
	ViaGroup bool
	// ViaAggregate reports whether the resource is an aggregate whose members
	// contain the check (spec 2026-12-06-03). Like a group resource it renders
	// as one public component; its public name is always set.
	ViaAggregate bool
}

// PublicStatusUpdate holds a status update row for public status page display.
// This type is used by ListPublicStatusUpdates and is independent of the admin
// models so the DB layer does not need to know about the full status_updates model.
type PublicStatusUpdate struct {
	// PublicationUID threads the update under an incident publication (spec
	// 2026-08-19-08). nil for the loose operator-authored updates that predate
	// publications.
	PublicationUID *string
	UID            string
	SectionUID     *string
	CheckUID       *string
	IncidentUID    *string
	Title          string
	BodyMarkdown   string
	// TitleI18n / BodyI18n are the recipes of a machine-written update.
	TitleI18n *models.LocalizedText
	BodyI18n  *models.LocalizedText
	// Translations is the hand-written text in other languages.
	Translations models.Translations
	LinkURL      *string
	Kind         string
	PublishedAt  time.Time
}

// UserTokenActivity is one user's most recent token/session activity, as
// returned by TokenActivityByUsers. Both fields are nil when nothing exists
// for that user. Kept deliberately separate — SessionAt is dashboard
// presence, TokenAt is a credential (PAT or OAuth grant) being used without
// the person being in the dashboard — so a caller can tell "still around" from
// "an automation is still running under this account".
type UserTokenActivity struct {
	// SessionAt is MAX(last_active_at) over the user's type=refresh rows,
	// soft-deleted rows included.
	SessionAt *time.Time
	// TokenAt is the newer of MAX(last_active_at) over type=pat rows (NULL
	// last_active_at excluded — a minted-but-unused PAT is not an access) and
	// MAX(created_at) over type=oauth_refresh rows, both soft-deleted included.
	TokenAt *time.Time
}

// ListIncidentNotificationsFilter configures what to return from ListIncidentNotifications.
type ListIncidentNotificationsFilter struct {
	IncidentUID   string    // required for the per-incident endpoint; optional for user-scoped queries
	UserUID       string    // optional: restrict to rows where user_uid = UserUID
	ConnectionUID string    // optional: restrict to rows where connection_uid = ConnectionUID
	Status        string    // optional: e.g. "sent", "failed"
	Limit         int       // default 100, max 500
	Before        time.Time // cursor: return rows created before this time (zero means no bound)
}

// Service defines the common interface for database operations.
// Both PostgreSQL and SQLite implementations must satisfy this interface.
//
//nolint:interfacebloat // This interface defines the complete database API
type Service interface {
	// Initialize sets up the database schema (runs migrations)
	Initialize(ctx context.Context) error

	// RepairMigrationChecksums re-records checksums for every applied
	// migration this binary ships, without running any migration. Backs the
	// `solidping migrate repair` CLI command; see internal/db/migrationguard.
	RepairMigrationChecksums(ctx context.Context) ([]migrationguard.RepairResult, error)

	// DB returns the underlying bun.DB instance for direct queries
	DB() *bun.DB

	// Organization operations
	CreateOrganization(ctx context.Context, org *models.Organization) error
	GetOrganization(ctx context.Context, uid string) (*models.Organization, error)
	// ListOrganizationsDeletedBefore returns up to limit organizations soft-deleted before `before`.
	ListOrganizationsDeletedBefore(ctx context.Context, before time.Time, limit int) ([]*models.Organization, error)
	// PurgeOrganization hard-deletes a soft-deleted organization and all it owns; see db.PurgeOrganization.
	PurgeOrganization(ctx context.Context, orgUID string) error
	// ListOrganizationFilesForPurge pages, in uid order, through every `files` row of an org,
	// soft-deleted ones included, so the purge can reap their blobs; see db.ListOrganizationFilesForPurge.
	ListOrganizationFilesForPurge(ctx context.Context, orgUID, afterUID string, limit int) ([]*models.File, error)
	GetOrganizationBySlug(ctx context.Context, slug string) (*models.Organization, error)
	ListOrganizations(ctx context.Context) ([]*models.Organization, error)
	UpdateOrganization(ctx context.Context, uid string, update models.OrganizationUpdate) error
	DeleteOrganization(ctx context.Context, uid string) error

	// GetAutoPersonalOrgByOwner returns the auto-created personal org of the
	// user (spec 2026-10-30-04), nil when none; includeDeleted also returns a
	// soft-deleted one.
	GetAutoPersonalOrgByOwner(ctx context.Context, userUID string, includeDeleted bool) (*models.Organization, error)

	// Organization previous-slug (rename alias) operations. See
	// models.OrganizationPreviousSlug for the semantics; the invariant is that
	// a live organizations.slug always wins over an alias, and that an alias
	// never resolves a soft-deleted organization.
	AddOrganizationPreviousSlug(ctx context.Context, orgUID, slug string) error
	GetOrganizationByPreviousSlug(ctx context.Context, slug string) (*models.Organization, error)
	ReleaseOrganizationPreviousSlug(ctx context.Context, slug string) error
	ReleaseOrganizationPreviousSlugsForOrg(ctx context.Context, orgUID string) error
	ListOrganizationPreviousSlugs(ctx context.Context, orgUID string) ([]*models.OrganizationPreviousSlug, error)

	// OrganizationProvider operations - single source of truth for org↔provider mapping
	CreateOrganizationProvider(ctx context.Context, provider *models.OrganizationProvider) error
	GetOrganizationProvider(ctx context.Context, uid string) (*models.OrganizationProvider, error)
	GetOrganizationProviderByProviderID(
		ctx context.Context, providerType models.ProviderType, providerID string,
	) (*models.OrganizationProvider, error)
	ListOrganizationProviders(ctx context.Context, orgUID string) ([]*models.OrganizationProvider, error)
	// CountDanglingOrganizationProviders counts LIVE organization_providers rows
	// whose organization no longer resolves (soft-deleted, or gone). Each such
	// row bricks SSO and app install for that workspace/guild until it is
	// healed, and is otherwise invisible — see auth.ResolveLinkedOrganization
	// and auth.Service.ReportDanglingProviderLinks.
	CountDanglingOrganizationProviders(ctx context.Context) (int, error)
	UpdateOrganizationProvider(ctx context.Context, uid string, update models.OrganizationProviderUpdate) error
	DeleteOrganizationProvider(ctx context.Context, uid string) error

	// User operations
	CreateUser(ctx context.Context, user *models.User) error
	GetUser(ctx context.Context, uid string) (*models.User, error)
	GetUserByEmail(ctx context.Context, email string) (*models.User, error)
	// GetUserByUsername finds a live user by sign-in name, ignoring case;
	// sql.ErrNoRows when none (issue #1751).
	GetUserByUsername(ctx context.Context, username string) (*models.User, error)
	// GetUserByAgentIntegration returns the service-account user of an AI
	// agent integration (spec 2026-12-11-12), sql.ErrNoRows when none.
	GetUserByAgentIntegration(ctx context.Context, integrationUID string) (*models.User, error)
	ListUsers(ctx context.Context) ([]*models.User, error)
	// CountSuperAdmins counts the live (not soft-deleted) super admins. The
	// OIDC group sync never revokes the last one (spec 2026-11-21-02).
	CountSuperAdmins(ctx context.Context) (int, error)
	// SearchUsers pages the global user directory (super-admin only surface).
	// It always excludes soft-deleted users and returns the total count of
	// matches before Limit/Offset were applied, ordered by created_at DESC
	// then uid for a stable page across calls.
	SearchUsers(ctx context.Context, filter models.UserSearchFilter) ([]*models.User, int, error)
	UpdateUser(ctx context.Context, uid string, update *models.UserUpdate) error
	DeleteUser(ctx context.Context, uid string) error
	// AnonymizeUser erases a deleted account's personal data (GDPR art. 17); see db.AnonymizeUser.
	AnonymizeUser(ctx context.Context, uid string, now time.Time) error

	// UserProvider operations
	CreateUserProvider(ctx context.Context, provider *models.UserProvider) error
	GetUserProvider(ctx context.Context, uid string) (*models.UserProvider, error)
	GetUserProviderByProviderID(
		ctx context.Context, providerType models.ProviderType, providerID string,
	) (*models.UserProvider, error)
	ListUserProvidersByUser(ctx context.Context, userUID string) ([]*models.UserProvider, error)
	DeleteUserProvider(ctx context.Context, uid string) error

	// OrganizationMember operations
	CreateOrganizationMember(ctx context.Context, member *models.OrganizationMember) error
	GetOrganizationMember(ctx context.Context, uid string) (*models.OrganizationMember, error)
	GetMemberByUserAndOrg(ctx context.Context, userUID, orgUID string) (*models.OrganizationMember, error)
	ListMembersByOrg(ctx context.Context, orgUID string) ([]*models.OrganizationMember, error)
	ListMembersByUser(ctx context.Context, userUID string) ([]*models.OrganizationMember, error)
	// ListMembersByUsers batches ListMembersByUser across a page of users:
	// one query with `user_uid IN (...)`, membership deleted_at IS NULL, and
	// the joined organization's deleted_at IS NULL, with Organization eager
	// loaded. An empty userUIDs returns an empty slice without querying.
	ListMembersByUsers(ctx context.Context, userUIDs []string) ([]*models.OrganizationMember, error)
	UpdateOrganizationMember(ctx context.Context, uid string, update models.OrganizationMemberUpdate) error
	// DeleteOrganizationMember soft-deletes a membership. It is
	// RemoveOrganizationMember with the removed-contact count discarded, so
	// every deleter (member removal, org deletion, demo cleanup) also ends the
	// person's contacts and notification routes in that org.
	DeleteOrganizationMember(ctx context.Context, uid string) error
	// RemoveOrganizationMember soft-deletes a membership and, in the SAME
	// transaction, soft-deletes the user's contacts scoped to that org and
	// hard-deletes their notification routes there. Contacts the user holds in
	// other orgs are untouched. Returns how many contacts were removed.
	//
	// A contact that outlives its membership keeps a linked Telegram (or other
	// chat-ops) destination acting in an org the person no longer belongs to.
	RemoveOrganizationMember(ctx context.Context, uid string) (int, error)
	// CountAdminsByOrg counts members holding at least the admin role (owners
	// included — they outrank admins).
	CountAdminsByOrg(ctx context.Context, orgUID string) (int, error)
	// CountOwnersByOrg counts the organization's live owners.
	CountOwnersByOrg(ctx context.Context, orgUID string) (int, error)

	// UserToken operations
	CreateUserToken(ctx context.Context, token *models.UserToken) error
	GetUserToken(ctx context.Context, uid string) (*models.UserToken, error)
	// GetUserTokenByToken finds a live token by its RAW value: the
	// implementation hashes it (models.HashUserToken) and matches token_hash,
	// since the value itself is never stored (spec 2026-09-25-23).
	GetUserTokenByToken(ctx context.Context, token string) (*models.UserToken, error)
	ListUserTokens(ctx context.Context, userUID string) ([]*models.UserToken, error)
	ListUserTokensByType(ctx context.Context, userUID string, tokenType models.TokenType) ([]*models.UserToken, error)
	UpdateUserToken(ctx context.Context, uid string, update models.UserTokenUpdate) error
	// DeleteUserToken soft-deletes a token, returning whether a live row
	// existed to delete (compare-and-set on deleted_at IS NULL). Callers
	// relying on single-use rotation semantics (the OAuth refresh-grant
	// exchange) use the bool to detect a replay racing a concurrent
	// redemption; plain revocation callers may ignore it.
	DeleteUserToken(ctx context.Context, uid string) (bool, error)
	// DeleteUserTokensByOrg soft-deletes every token scoped to an organization
	// and returns the number of rows killed. Used when an organization is
	// deleted so no surviving session keeps org-scoped access.
	DeleteUserTokensByOrg(ctx context.Context, orgUID string) (int, error)
	// TokenActivityByUsers returns, for each of the given user UIDs that has
	// any token row (refresh, pat, or oauth_refresh — soft-deleted included),
	// the most recent session and token activity. One query for the whole
	// batch; a user absent from the map has no token rows at all. Returns
	// nil, nil for an empty input without touching the database.
	TokenActivityByUsers(ctx context.Context, userUIDs []string) (map[string]UserTokenActivity, error)

	// ListOrgTokensByType returns the live tokens of the given types scoped to
	// one organization, across all its users, in one query (access review).
	ListOrgTokensByType(ctx context.Context, orgUID string, tokenTypes []models.TokenType) ([]*models.UserToken, error)
	// ListUserPasskeysByUsers returns the live passkeys of every given user in
	// one query. Nil, nil for an empty input.
	ListUserPasskeysByUsers(ctx context.Context, userUIDs []string) ([]*models.UserPasskey, error)
	// ListUserProvidersByUsers returns the linked providers of every given user
	// in one query. Nil, nil for an empty input.
	ListUserProvidersByUsers(ctx context.Context, userUIDs []string) ([]*models.UserProvider, error)

	// OAuth (MCP authorization server) operations. Only the client registry
	// has dedicated storage: authorization codes are issued/redeemed through
	// the generic State Storage operations below (state_entries, keyed by
	// oauth.authCodeKeyPrefix + a random suffix, scoped to the granting org),
	// and refresh grants are UserToken rows with type oauth_refresh managed
	// via the UserToken operations above.
	CreateOAuthClient(ctx context.Context, client *models.OAuthClient) error
	GetOAuthClientByClientID(ctx context.Context, clientID string) (*models.OAuthClient, error)

	// Device authorization operations (RFC 8628, spec 2026-08-08-02). The two
	// lookups return only live (unexpired) rows, so an expired request is
	// indistinguishable from an unknown one at the storage layer.
	CreateDeviceAuthRequest(ctx context.Context, req *models.DeviceAuthRequest) error
	GetDeviceAuthRequestByUserCode(ctx context.Context, userCode string) (*models.DeviceAuthRequest, error)
	GetDeviceAuthRequestByDeviceCode(ctx context.Context, deviceCode string) (*models.DeviceAuthRequest, error)
	// ResolveDeviceAuthRequest is a compare-and-set from pending to
	// approved/denied on a live row; it reports false when the request was
	// already resolved or has expired, so two concurrent approvals cannot both
	// mint a usable grant.
	ResolveDeviceAuthRequest(ctx context.Context, uid string, res *models.DeviceAuthResolution) (bool, error)
	// TouchDeviceAuthPoll records a poll timestamp so the token endpoint can
	// enforce the advertised interval (RFC 8628 slow_down).
	TouchDeviceAuthPoll(ctx context.Context, uid string, at time.Time) error
	// ConsumeDeviceAuthRequest hard-deletes a request, reporting whether THIS
	// caller won the delete. Exactly-once PAT delivery hangs off that boolean.
	ConsumeDeviceAuthRequest(ctx context.Context, uid string) (bool, error)
	// PurgeExpiredDeviceAuthRequests removes rows whose human never showed up.
	PurgeExpiredDeviceAuthRequests(ctx context.Context, before time.Time) (int64, error)

	// Auth handoff codes (spec 2026-09-25-12): the single-use codes that hand a
	// federated login's session to the dashboard. Keyed by the code's SHA-256,
	// never by the code itself.
	CreateAuthHandoffCode(ctx context.Context, code *models.AuthHandoffCode) error
	// ConsumeAuthHandoffCode deletes the row and returns it in ONE statement,
	// so two concurrent exchanges of the same code cannot both win. It returns
	// sql.ErrNoRows when no row matches. It does NOT check expiry: the caller
	// does, on the row it now owns.
	ConsumeAuthHandoffCode(ctx context.Context, codeHash string) (*models.AuthHandoffCode, error)
	// GetAuthHandoffCode returns the row without consuming it, or sql.ErrNoRows.
	// Like ConsumeAuthHandoffCode, it does not check expiry.
	GetAuthHandoffCode(ctx context.Context, codeHash string) (*models.AuthHandoffCode, error)
	// DeleteExpiredAuthHandoffCodes removes codes that expired before `before`.
	DeleteExpiredAuthHandoffCodes(ctx context.Context, before time.Time) (int64, error)

	// UserPasskey operations
	CreateUserPasskey(ctx context.Context, passkey *models.UserPasskey) error
	GetUserPasskey(ctx context.Context, uid string) (*models.UserPasskey, error)
	GetUserPasskeyByCredentialID(ctx context.Context, credentialID []byte) (*models.UserPasskey, error)
	ListUserPasskeysByUser(ctx context.Context, userUID string) ([]*models.UserPasskey, error)
	UpdateUserPasskey(ctx context.Context, uid string, update models.UserPasskeyUpdate) error
	DeleteUserPasskey(ctx context.Context, uid string) error

	// Worker operations
	CreateWorker(ctx context.Context, worker *models.Worker) error
	GetWorker(ctx context.Context, uid string) (*models.Worker, error)
	GetWorkerBySlug(ctx context.Context, slug string) (*models.Worker, error)
	ListWorkers(ctx context.Context) ([]*models.Worker, error)
	// ListLiveWorkers returns every non-deleted worker whose last_active_at is
	// at or after since. It is the input to region capability aggregation: a
	// region advertises a family only while a LIVE worker there reports it, so
	// a stale worker's answer stops counting on its own (spec 2026-08-15-11).
	ListLiveWorkers(ctx context.Context, since time.Time) ([]*models.Worker, error)
	UpdateWorker(ctx context.Context, uid string, update models.WorkerUpdate) error
	DeleteWorker(ctx context.Context, uid string) error
	// RegisterOrUpdateWorker upserts a worker by slug, atomically: a live row with
	// that slug is updated in place (liveness columns, plus the capability set /
	// version / capacity the registration actually reported — nil leaves the
	// stored value untouched); with no live row — including when a same-slug row
	// is soft-deleted — a new row is inserted. Returns the post-upsert row.
	// Safe under concurrent registration of the same slug.
	// Returns the registered/updated worker.
	RegisterOrUpdateWorker(ctx context.Context, worker *models.Worker) (*models.Worker, error)
	// UpdateWorkerHeartbeat updates the worker's last_active_at and updated_at
	// timestamps, and refreshes its self-reported capability set and build
	// version.
	//
	// THE CAPABILITY SET IS THREE-STATE. A NIL slice means "not reported" and
	// leaves the stored column exactly as it was — an executor that cannot
	// answer never overwrites a known set with a guess. A NON-NIL EMPTY slice
	// is a different statement, "I reported, and I have none of them", and IS
	// written. Anything that collapses the two turns "unknown" into "no".
	//
	// version IS TWO-STATE (spec 2026-08-19-07): an empty string means "not
	// reported" and leaves the stored value untouched, same "do not overwrite
	// a known answer with a guess" rule as capabilities — but unlike
	// capabilities there is no "reported and empty" state to protect, because
	// a real build version is never the empty string.
	UpdateWorkerHeartbeat(ctx context.Context, workerUID string, capabilities []string, version string) error

	// Deported-agent operations (spec 2026-07-16-02).
	// CreateAgentEnrollmentToken persists a one-shot enrollment token.
	CreateAgentEnrollmentToken(ctx context.Context, token *models.AgentEnrollmentToken) error
	// ListAgentEnrollmentTokens lists an org's live (unused, unexpired) enrollment
	// tokens, plus tokens used within UsedEnrollmentTokenListWindow so the UI can
	// report a consumed token's outcome instead of it just vanishing. Used tokens
	// are view-only: the enrollment-side lookups below still require unused.
	ListAgentEnrollmentTokens(ctx context.Context, orgUID string) ([]*models.AgentEnrollmentToken, error)
	// DeleteAgentEnrollmentToken soft-deletes an enrollment token (admin cancel).
	DeleteAgentEnrollmentToken(ctx context.Context, orgUID, uid string) error
	// GetAgentEnrollmentTokenByHash returns the live, still-usable token with the
	// given hash, or ErrEnrollmentTokenInvalid. Kind-aware: an org token must be
	// unused, a system token must have uses left. Non-consuming — used for the
	// pre-upgrade WS handshake check; EnrollAgent does the atomic consume.
	GetAgentEnrollmentTokenByHash(ctx context.Context, tokenHash string) (*models.AgentEnrollmentToken, error)
	// EnrollAgent consumes a valid enrollment token and creates the bound agent
	// row, returning the new agent. Org tokens are single-use under concurrency;
	// system tokens are multi-use within their (optional) max_uses budget, so a
	// whole platform fleet can enroll on boot with per-machine keypairs.
	EnrollAgent(ctx context.Context, tokenHash, name, ed25519Pub, x25519Pub, fingerprint string) (*models.Agent, error)
	// UpsertSystemAgentEnrollmentToken inserts or refreshes a seeded platform
	// enrollment token (SP_SYSTEM_AGENT_ENROLLMENT_TOKENS), idempotently.
	UpsertSystemAgentEnrollmentToken(ctx context.Context, token *models.AgentEnrollmentToken) error
	// ListSystemAgentEnrollmentTokens returns every live platform token. Never
	// exposed through the org-admin API.
	ListSystemAgentEnrollmentTokens(ctx context.Context) ([]*models.AgentEnrollmentToken, error)
	// RevokeSystemAgentEnrollmentTokensExcept soft-deletes live system tokens
	// whose hash is not listed — removing a token from the environment revokes
	// it on the next boot.
	RevokeSystemAgentEnrollmentTokensExcept(ctx context.Context, keepHashes []string) (int64, error)
	// ListStaleSystemAgents returns live system agents last seen before cutoff
	// (never-connected rows are judged on enrolled_at). Org agents are excluded.
	ListStaleSystemAgents(ctx context.Context, cutoff time.Time) ([]*models.Agent, error)
	// RetireSystemAgent revokes and soft-deletes one system agent (agent_gc).
	RetireSystemAgent(ctx context.Context, uid string) error
	// RetireAgentWorkerRow soft-deletes the workers row an agent's connection
	// registered, resolved through the deterministic agents.WorkerSlug(uid).
	// Shared by the agent_gc job and the supersede-on-enroll path — see
	// RetireAgentWorkerRows.
	RetireAgentWorkerRow(ctx context.Context, agentUID string) error
	// CheckAndStoreAgentNonce records a reconnect nonce, returning
	// ErrAgentNonceReplayed when it was already consumed within retain.
	CheckAndStoreAgentNonce(ctx context.Context, agentUID, nonce string, now time.Time, retain time.Duration) error
	// PruneAgentNonces deletes consumed nonces older than cutoff.
	PruneAgentNonces(ctx context.Context, cutoff time.Time) (int64, error)
	// GetAgent returns an agent by UID (any status).
	GetAgent(ctx context.Context, uid string) (*models.Agent, error)
	// ListAgents lists an org's agents (active and revoked, not deleted).
	ListAgents(ctx context.Context, orgUID string) ([]*models.Agent, error)
	// ListAllAgents lists every non-deleted agent across all organizations, both
	// org and system kind, for the fleet-wide operator view.
	ListAllAgents(ctx context.Context) ([]*models.Agent, error)
	// ListActiveAgentsByRegion returns the active agents bound to a fully-qualified
	// private region — the recipients credentials are sealed to.
	ListActiveAgentsByRegion(ctx context.Context, orgUID, region string) ([]*models.Agent, error)
	// SetAgentParameters stores an agent's connection parameters (nil or
	// empty: none, NULL) on its agent row and on its worker row (workerUID;
	// empty skips it).
	SetAgentParameters(ctx context.Context, agentUID, workerUID string, params *models.AgentParameters) error
	// UpdateAgentLastSeen sets an agent's last_seen_at.
	UpdateAgentLastSeen(ctx context.Context, uid string, at time.Time) error
	// RevokeAgent marks an agent revoked (it can no longer authenticate).
	RevokeAgent(ctx context.Context, orgUID, uid string) error
	// RenameAgent sets an org agent's display name (sql.ErrNoRows when absent).
	RenameAgent(ctx context.Context, orgUID, uid, name string) error
	// ListPurgeableRevokedAgents returns live agents (any kind) revoked before
	// cutoff (falling back to updated_at when revoked_at is NULL) — the
	// agent_gc job's purge candidates.
	ListPurgeableRevokedAgents(ctx context.Context, cutoff time.Time) ([]*models.Agent, error)
	// PurgeAgent soft-deletes a revoked agent. Scoped to status='revoked' so it
	// can never touch a live agent.
	PurgeAgent(ctx context.Context, uid string) error

	// Check operations
	CreateCheck(ctx context.Context, check *models.Check) error
	GetCheck(ctx context.Context, orgUID, checkUID string) (*models.Check, error)
	// GetChecksByUIDs returns the requested checks keyed by UID, in a single
	// batched query (absent UIDs simply have no entry) — replaces one GetCheck
	// call per row with a single IN(...) query for a whole response page.
	GetChecksByUIDs(ctx context.Context, orgUID string, checkUIDs []string) (map[string]*models.Check, error)
	// ListOpenIncidentFlagsByCheckUIDs returns, in one batched query, whether
	// each check has an active (state=active, deleted_at IS NULL) incident and
	// whether that incident is a rollup child / paging-suppressed. Absent UIDs
	// simply have no entry (caller treats them as Open=false, RolledUp=false).
	ListOpenIncidentFlagsByCheckUIDs(
		ctx context.Context, orgUID string, checkUIDs []string,
	) (map[string]IncidentFlag, error)
	GetCheckByUidOrSlug(ctx context.Context, orgUID, identifier string) (*models.Check, error)
	// GetCheckByEmailToken finds an email-type check by its config.token across all
	// organizations. The token is server-minted (24 random bytes) and unique among
	// live email checks; more than one match returns ErrDuplicateEmailToken.
	GetCheckByEmailToken(ctx context.Context, token string) (*models.Check, error)
	ListChecks(ctx context.Context, orgUID string, filter *models.ListChecksFilter) ([]*models.Check, int64, error)
	// ListChecksByTunnelCheckUID returns the org's non-deleted checks that dial
	// through the given SSH check (`config.tunnelCheckUid`). Backs the delete
	// guard: removing a bastion that other checks tunnel through would silently
	// break them, so the API answers 409 with the dependents instead.
	ListChecksByTunnelCheckUID(ctx context.Context, orgUID, tunnelCheckUID string) ([]*models.Check, error)
	// ListChecksByConnectionUID returns the org's non-deleted checks of
	// checkType whose config names the integration connectionUID under its
	// `connectionUid` key, ordered by slug (issue #1410).
	ListChecksByConnectionUID(
		ctx context.Context, orgUID, checkType, connectionUID string,
	) ([]*models.Check, error)
	// ListChecksByBrokerCheckUID returns the org's non-deleted checks that
	// listen through the given broker check (config `brokerCheckUid`, spec
	// 2026-12-13-07), enabled or not, ordered by slug.
	ListChecksByBrokerCheckUID(ctx context.Context, orgUID, brokerCheckUID string) ([]*models.Check, error)
	UpdateCheck(ctx context.Context, uid string, update *models.CheckUpdate) error
	// DeleteCheck soft-deletes the check and resolves its active incidents
	// (resolution_type = 'check_deleted') in the same transaction.
	DeleteCheck(ctx context.Context, uid string) error
	// GetCheckIncludingDeleted is GetCheck without the deleted_at filter. Only
	// for readers that must still name a deleted check (the check_deleted
	// resolved notification, the in-flight result guard).
	GetCheckIncludingDeleted(ctx context.Context, orgUID, checkUID string) (*models.Check, error)
	// PurgeCheck HARD-deletes a check row (and, through the on-delete-cascade
	// foreign keys, its check_jobs / check_labels / check_connections /
	// results). DeleteCheck is a soft delete and keeps the slug claimed; this
	// releases it.
	//
	// It exists for exactly one caller: the compensating delete that undoes a
	// check whose creation could not be finished (spec 2026-09-10-01). It is
	// NOT the user-facing delete and must not become one — a soft delete is
	// what makes a real deletion recoverable.
	PurgeCheck(ctx context.Context, uid string) error
	// ListChecksWithStaleJobPeriods returns enabled, non-deleted checks that
	// have at least one check_job whose period no longer matches the check's
	// period — the one-shot startup reconcile target (spec 2026-07-20-05).
	ListChecksWithStaleJobPeriods(ctx context.Context) ([]*models.Check, error)
	// ListChecksWithStaleJobRegions returns enabled, non-deleted checks whose
	// check_jobs no longer line up with `checks.regions` — either a job sits in
	// a region the check no longer declares (the slug it was materialized under
	// was renamed, so no worker's prefix match can ever claim it again), or a
	// declared region has no job at all. The symmetric sibling of
	// ListChecksWithStaleJobPeriods, feeding the same startup reconcile
	// (spec 2026-08-24-08). A passive check (heartbeat, email) is judged
	// against its own layout instead — exactly one NULL-region job — and is
	// returned when it owns a regional job or has no NULL-region job
	// (spec 2026-09-25-04).
	ListChecksWithStaleJobRegions(ctx context.Context) ([]*models.Check, error)
	// ListChecksReferencingRegion returns every non-deleted check that names
	// the region slug in `checks.regions` OR owns a check_jobs row carrying it,
	// across ALL organizations. Both sources matter: a rename can leave the old
	// slug in the check, in its jobs, or (the live 2026-08-24 incident) only in
	// the jobs. Server-operator scope — deliberately not org-filtered.
	ListChecksReferencingRegion(ctx context.Context, region string) ([]*models.Check, error)
	// MigrateCheckRegionSlug rewrites `checks.regions` in ONE transaction,
	// replacing `from` with `to` in every non-deleted check that declares it and
	// de-duplicating when `to` is already present (a check listing both would
	// otherwise want two identical jobs and trip the unique (check_uid, region)
	// index). Returns the checks whose array actually changed, already carrying
	// the new value, so the caller can feed them straight to reconcileCheckJobs.
	// Cross-org by design. Idempotent: a second call matches nothing.
	MigrateCheckRegionSlug(ctx context.Context, from, to string) ([]*models.Check, error)

	// CheckJob operations
	ListCheckJobsByCheckUID(ctx context.Context, checkUID string) ([]*models.CheckJob, error)
	// ListCheckJobsByRegion returns every check_job carrying the given region
	// slug, across ALL organizations. Backs the region-migration report, which
	// must describe the blast radius (reassigned / deleted / overdue) before
	// anything is written.
	ListCheckJobsByRegion(ctx context.Context, region string) ([]*models.CheckJob, error)
	DeleteCheckJob(ctx context.Context, uid string) error
	CreateCheckJob(ctx context.Context, job *models.CheckJob) error
	// GetCheckJobByUID returns one check job by UID.
	GetCheckJobByUID(ctx context.Context, uid string) (*models.CheckJob, error)
	// RequestCheckCapture records a pending "Capture now" request on one job
	// row (spec 2026-09-25-34) and makes it due at requestedAt:
	// capture_requested_at, scheduled_at and effective_scheduled_at are all set
	// to it. The claim
	// that picks the row up consumes the request. sql.ErrNoRows when the job
	// is gone.
	RequestCheckCapture(ctx context.Context, jobUID string, requestedAt time.Time) error
	// RequestCheckRun makes one job row due at requestedAt (spec
	// 2026-10-04-01, "Run now"): scheduled_at and effective_scheduled_at are
	// set to it, capture_requested_at is left alone. A job that is leased or
	// carries a multi-step run cannot take a due time (its release rewrites
	// scheduled_at), so the request is parked in run_requested_at and the
	// release makes the job due at it (spec 2026-10-12-05). Either way the
	// request is honored. sql.ErrNoRows when the job is gone.
	RequestCheckRun(ctx context.Context, jobUID string, requestedAt time.Time) error
	// RecordCheckCaptureFailure records that the "Capture now" request made at
	// requestedAt produced no screenshot, and why (spec 2026-09-27-01):
	// capture_failed_request_at and capture_failure_reason on the job row.
	// Ordering needs no guard: it is written by the submission of the lease
	// that carried the request, before that lease is released, and the next
	// request on the row can only be claimed after the release. A missing job
	// is not an error.
	RecordCheckCaptureFailure(ctx context.Context, jobUID string, requestedAt time.Time, reason string) error
	// CaptureCheckConfigBaseline stores values as config.baseline[key] of a
	// check with config.detect_changes on, and copies the resulting config to
	// the check's jobs (spec 2026-10-03-04, the dns change-detection
	// baseline). It is a single-key update guarded by "key absent or empty",
	// never a rewrite from a stale copy: two regions capturing at the same
	// moment both end up stored, and a stored baseline is never overwritten.
	// Reports whether it wrote anything.
	CaptureCheckConfigBaseline(ctx context.Context, checkUID, key string, values []string) (bool, error)
	// PatchCheckConfig adds the keys of a result's config patch that are still
	// absent from the check's stored config, only when the stored config's url
	// is the patch's "url" (see MergeConfigPatch), and copies the resulting
	// config to the check's jobs so the next run sees it. It is applied under a
	// row lock, so it cannot overwrite a concurrent edit. Reports whether it
	// wrote anything.
	PatchCheckConfig(ctx context.Context, checkUID string, patch map[string]any) (bool, error)

	// Label operations
	GetOrCreateLabel(ctx context.Context, orgUID, key, value string) (*models.Label, error)
	SetCheckLabels(ctx context.Context, checkUID string, labelUIDs []string) error
	GetLabelsForCheck(ctx context.Context, checkUID string) ([]*models.Label, error)
	// RewriteTemplateRefLabels follows a renamed or moved check template: it
	// rewrites the template reference labels that point to oldRef (or, with
	// prefix, start with it) to newRef (spec 2026-12-17-30).
	RewriteTemplateRefLabels(ctx context.Context, oldRef, newRef string, prefix bool) (int, error)
	// ListChecksWithLabel returns the live checks of every organization that
	// carry the label key=value (spec 2026-12-17-31: the checks linked to a
	// template).
	ListChecksWithLabel(ctx context.Context, key, value string) ([]*models.Check, error)

	// Check version history (spec 2026-10-03-06). Versions are recorded by
	// CreateCheck, UpdateCheck and SetCheckLabels themselves.
	ListCheckVersions(ctx context.Context, checkUID string, limit int) ([]*models.CheckVersion, error)
	// GetCheckVersion returns sql.ErrNoRows when the version does not exist.
	GetCheckVersion(ctx context.Context, checkUID string, version int) (*models.CheckVersion, error)
	// GetLatestAppliedCheckVersion returns nil when the check has no version.
	GetLatestAppliedCheckVersion(ctx context.Context, checkUID string) (*models.CheckVersion, error)
	// ListCheckVersionsForPeriod returns, for every check of the org, its last
	// applied version created before from and every applied version created in
	// [from, to), ordered by check UID then version. One query for the whole
	// org: the monitoring coverage report reads the enabled history from it.
	ListCheckVersionsForPeriod(
		ctx context.Context, orgUID string, from, to time.Time,
	) ([]*models.CheckVersion, error)
	CreateCheckVersionProposal(ctx context.Context, row *models.CheckVersion) error
	// DecideCheckVersion returns ErrCheckVersionNotProposed when the row is
	// not a pending proposal.
	DecideCheckVersion(
		ctx context.Context, checkUID string, version int, status models.CheckVersionStatus, userUID string,
	) error
	GetLabelsForChecks(ctx context.Context, checkUIDs []string) (map[string][]*models.Label, error)
	// ListDistinctLabelKeys counts per key; a non-nil filter restricts the counted
	// checks to those matching it (nil = every live check, as before).
	ListDistinctLabelKeys(
		ctx context.Context, orgUID, query string, limit int, filter *models.ListChecksFilter,
	) ([]models.LabelSuggestion, error)
	ListDistinctLabelValues(
		ctx context.Context, orgUID, key, query string, limit int, filter *models.ListChecksFilter,
	) ([]models.LabelSuggestion, error)

	// Result operations
	CreateResult(ctx context.Context, result *models.Result) error
	// CreateResults inserts many raw results in one statement. It exists for
	// bulk writers — today the demo's synthetic backfill (spec 2026-09-06-02),
	// which produces tens of thousands of rows at seed time and took tens of
	// seconds one INSERT at a time. Callers chunk; this does no chunking of its
	// own, because the right chunk size depends on the row shape and the
	// driver's parameter limit, which the caller knows and this does not.
	CreateResults(ctx context.Context, results []*models.Result) error
	// UpsertAggregatedResult writes an aggregated (non-raw) result idempotently:
	// it replaces any existing row for the same bucket key
	// (organization_uid, check_uid, coalesce(region,''), period_type,
	// period_start) inside one transaction, so re-running an aggregation for the
	// same bucket yields exactly one row instead of a duplicate. The NULL-proof
	// results_aggregated_unique_idx is the backstop (spec 2026-07-11-16).
	UpsertAggregatedResult(ctx context.Context, result *models.Result) error
	GetResult(ctx context.Context, uid string) (*models.Result, error)
	ListResults(ctx context.Context, filter *models.ListResultsFilter) (*models.ListResultsResponse, error)
	// RecentResultsPerCheck returns the newest rows PER CHECK, per tier —
	// `filter.LimitFor(checkUID)` rows for each requested check in each of
	// filter.Tiers, newest period_start first — in ONE round trip.
	//
	// It exists because ListResults cannot express this: its Limit is global,
	// so "the last 100 points for each of 20 checks" can only be asked for as
	// one huge global limit that over-fetches and still, on a page mixing fast
	// and slow checks, starves the slow ones (spec 2026-08-22-05: 40 000 rows
	// read to keep ~6 000, sorted to disk, 662 ms per public page view).
	//
	// Every tier branch MUST sit entirely on one side of the raw/rollup split;
	// Validate rejects anything else. This is not a style rule — both useful
	// indexes on `results` are partial on `period_type = 'raw'` / `!= 'raw'`,
	// and a per-check branch without that predicate degrades into one
	// sequential scan of the whole table PER CHECK (measured 12 274 ms for a
	// 20-check page, i.e. 18x WORSE than the query this replaces).
	//
	// The rows carry no metrics/output: this serves the response-time chart,
	// which reads duration/status only.
	//
	// The returned rows are grouped per check and per tier but NOT globally
	// ordered — callers merge and sort them (see statuspages.fetchRecentResults).
	RecentResultsPerCheck(
		ctx context.Context, filter *models.RecentResultsPerCheckFilter,
	) ([]*models.Result, error)
	// AggregateResultBuckets folds result rows into per-(check, bucket)
	// counters SERVER-SIDE: one row per (check_uid, bucket_start), carrying the
	// eleven numbers uptimebar.BucketStats holds. ONE tier side per call (raw
	// XOR rollup), exactly like ListResults' index split — Validate rejects a
	// straddling filter, for the same reason RecentResultsPerCheck does.
	//
	// It exists because the availability engine — behind the status page's bars,
	// the badges, the SLO read path, the availability API and the uptime report
	// — asked ListResults for every matching ROW and folded them in Go. Under
	// the default 24 h raw retention the newest day of every check is always
	// raw, so a 200-check public page shipped 267 449 rows, sorted to disk, to
	// produce 400 buckets: ~3.2 s inside the request, of which ~2.2 s was
	// transfer and bun scan (spec 2026-09-22-05).
	//
	// Rows are binned against the SAME origin Go's time.Truncate uses
	// (0001-01-01, see models.ProlepticEpochOffsetSeconds), not the Unix epoch,
	// so the grid is byte-identical to the Go fold for every bucket width —
	// including widths that do not divide 24 h, which the availability API
	// accepts. uptimebar's accumulateRaw / accumulateAgg remain the reference
	// semantics; a per-dialect parity test folds the same fixture both ways.
	//
	// The returned buckets are NOT ordered: the callers accumulate into a map.
	AggregateResultBuckets(
		ctx context.Context, filter *models.ResultBucketFilter,
	) ([]models.ResultBucket, error)
	// AggregateResponseTimeBins bins RAW probes per (check, region, bin) for the
	// status page's response-time SEAM: one row carrying a probe count, an up
	// count, a nearest-rank p95 / avg / min / max duration and the per-status mix,
	// computed over every probe in the bin.
	//
	// It is the response-time twin of AggregateResultBuckets, and the differences
	// are the reason it is a separate method rather than a flag on that one:
	// region is a GROUP BY key here (each region is its own series on that chart,
	// where the availability bar sums across them), it computes a percentile, and
	// it reads the raw tier only — the chart's rollup half stays a row fetch,
	// because a rollup row already IS one point.
	//
	// Statuses excluded from availability (created/running/abandoned) are dropped
	// BEFORE binning, so Total is the availability denominator. A bin whose probes
	// all lack a duration still comes back, with counts and NULL durations: the
	// point's availability coloring must stay honest even when there is no
	// response time to plot.
	//
	// The p95 is NEAREST-RANK, at exactly the index the aggregation job's
	// duration_p95 uses (models.ResponseTimeBinP95Index) — not an interpolating
	// percentile_cont. A seam point sits on the chart immediately next to the hour
	// rollups that will replace it as raw is compacted away; if the two disagreed,
	// every aggregation run would visibly step the chart.
	//
	// Probes are binned against the SAME origin Go's time.Truncate uses
	// (models.ProlepticEpochOffsetSeconds), reusing the availability aggregate's
	// bin expression, so all three grids coincide.
	//
	// The returned bins are NOT ordered: the caller maps them per (check, region)
	// and sorts the merged series itself. Spec 2026-09-22-06.
	AggregateResponseTimeBins(
		ctx context.Context, filter *models.ResponseTimeBinFilter,
	) ([]models.ResponseTimeBin, error)
	// CountResultsByPeriodType returns the total row count in `results` grouped
	// by period_type, across every organization. Table-wide and uncached —
	// only the aggregation-job-cadence gauge sampler may call this, never a
	// request path (spec 2026-08-17-04 §3).
	CountResultsByPeriodType(ctx context.Context) (map[string]int64, error)
	// GetResultNeighbors returns the UID of the next-older (prevUID) and
	// next-newer (nextUID) row in the same organization+check+periodType
	// series (optionally narrowed to regions), relative to the pivot
	// (pivotStart, pivotUID). Either UID is "" when no such neighbor exists
	// (the pivot is the oldest/newest row in scope). Ties on period_start are
	// broken by uid so same-timestamp rows get a stable total order.
	GetResultNeighbors(
		ctx context.Context, orgUID, checkUID, periodType string, regions []string,
		pivotStart time.Time, pivotUID string,
	) (prevUID, nextUID string, err error)
	// GetLastResultForChecks returns the newest raw result per requested
	// check (absent from the map when the check has no raw row), as one
	// index descent per check — never a scan of the organization's raw
	// history. There is deliberately no GetLastStatusChangeForChecks
	// companion: "when did this check last change status" is answered by
	// checks.status / checks.status_changed_at, which the incident path
	// maintains, not by re-deriving transitions from the raw rows that
	// survived retention (spec 2026-08-09-07).
	GetLastResultForChecks(
		ctx context.Context, orgUID string, checkUIDs []string,
	) (map[string]*models.Result, error)
	// GetLastSignalForChecks returns the newest raw result per requested
	// check that was written by an INBOUND SIGNAL — a heartbeat POST or an
	// incoming email — rather than by a worker (absent from the map when the
	// check has no such row). Same per-check index descent as
	// GetLastResultForChecks, narrowed by `worker_uid IS NULL`.
	//
	// The two must both exist and must not be collapsed (spec 2026-09-02-03).
	// `lastResult` in the API means "the newest row of any origin", which is
	// right for "when was this check last evaluated". The passive evaluator
	// (checkworker.PassiveEvaluator, spec 2026-09-25-04) needs the opposite: it writes a raw row
	// of its own every period, so reading the newest row of any origin makes
	// it re-anchor on its own predecessor — overdue detection then becomes a
	// per-tick coin flip on scheduling jitter, `lastSignalAt` drifts onto the
	// previous evaluation's timestamp, and the stale-run (2×period) branch
	// becomes unreachable because every evaluation refreshes the anchor.
	//
	// `created` stays excluded exactly as in GetLastResultForChecks:
	// CreateCheck's one-time "Check created" marker also has no worker_uid
	// and must never read as a signal. Reaper rows (`abandoned`) are
	// worker-written and drop out via the worker_uid predicate.
	GetLastSignalForChecks(
		ctx context.Context, orgUID string, checkUIDs []string,
	) (map[string]*models.Result, error)
	// ReapAbandonedResults finalizes worker-written raw results (worker_uid
	// set) still sitting in ResultStatusCreated well past any plausible
	// execution window for their check (CreateCheck's "Check created" marker
	// has no worker_uid and is never reaped) — models.AbandonedResultThreshold, "the check's period plus the
	// worker lease timeout, with a generous multiplier" (spec 2026-08-18-03).
	// Each eligible row is atomically flipped to ResultStatusAbandoned — the
	// dedicated terminal status that is excluded from availability everywhere
	// (spec 2026-08-18-10) — with an output explaining the worker never
	// reported, re-asserting the row's current status in the guard so a
	// legitimate finish racing the sweep is a no-op rather than a clobber.
	// ResultStatusRunning is deliberately left alone: heartbeat checks use it
	// as a legitimate long-lived status with no period/lease relationship.
	// Global, not per-org — mirrors ReapStuckJobs.
	ReapAbandonedResults(ctx context.Context) (models.ReapAbandonedResultsOutcome, error)
	DeleteResults(ctx context.Context, orgUID string, resultUIDs []string) (int64, error)
	// ResetCheckHistory deletes the history of a check before a date (issue
	// #1211): its results, raw and aggregated, and its incidents resolved
	// before the effective date with their status page publications. The
	// effective date is `before` moved to the end of the aggregated bucket it
	// falls in. dryRun computes the outcome and rolls everything back. See
	// db.ResetCheckHistory.
	ResetCheckHistory(
		ctx context.Context, orgUID, checkUID string, before time.Time, dryRun bool,
	) (*models.CheckHistoryReset, error)
	// CompactResults atomically compacts one source bucket into a single
	// aggregated row inside one transaction: it fetches the source rows matching
	// filter, computes the rollup via aggregate (pure Go), upserts the rollup
	// idempotently on the bucket key, and deletes exactly the source UIDs
	// aggregate selected. On ANY error the whole transaction rolls back, so the
	// bucket stays fully raw and a later run retries cleanly — never a rollup+raw
	// hybrid (spec 2026-07-22-03). A marker-only bucket (aggregate returns no
	// sourceUIDs) commits without writing and reports Compacted=false.
	CompactResults(
		ctx context.Context, filter *models.ListResultsFilter, aggregate models.AggregateResultsFunc,
	) (models.CompactResultsOutcome, error)
	// SaveResultWithStatusTracking inserts a single new result row. (It formerly
	// also maintained the now-removed last_for_status flag; the name is kept to
	// avoid churn across its callers.)
	SaveResultWithStatusTracking(ctx context.Context, result *models.Result) error
	// SaveHealthyResult is the one-transaction write of the common case: a check
	// that is up, has no open incident and just passed again. It advances
	// last_result_at (never backwards) to resultAt and grows the streak in one
	// UPDATE, inserts the result, then runs finish in the same transaction with
	// the row as written.
	//
	// The UPDATE is guarded on the LIVE row (status up, no failure being
	// confirmed, no pending or paused sample, no active check incident), never on
	// the caller's copy. When the guard does not match, nothing is written and
	// (nil, nil) is returned: the caller then saves the result step by step. An
	// error, finish's included, rolls everything back.
	//
	// finish must only use tx: SQLite runs on one connection, which this
	// transaction holds.
	SaveHealthyResult(
		ctx context.Context, result *models.Result, resultAt time.Time,
		finish func(ctx context.Context, tx bun.IDB, state *models.CheckLiveState) error,
	) (*models.CheckLiveState, error)
	// TryAdvanceHeartbeatCounter atomically stores counter as the last accepted
	// SP2 replay counter of a heartbeat check, but only when it is strictly
	// greater than the stored value (or nothing is stored yet). Returns true
	// when the beat may be accepted.
	//
	// The comparison is part of the write, never a read-then-write in Go: a
	// device retrying the same datagram is the normal case, and two concurrent
	// beats reading the same old value would both be accepted — exactly the
	// replay the counter exists to prevent (spec 2026-09-01-06).
	//
	// The counter lives in the generic state_entries store under
	// `heartbeat_counter/<checkUID>`, org-scoped — hence orgUID.
	TryAdvanceHeartbeatCounter(ctx context.Context, orgUID, checkUID string, counter int64) (bool, error)
	// GetHeartbeatCounter returns the last accepted SP2 counter for a check,
	// with ok=false when the check has never accepted a signed beat.
	GetHeartbeatCounter(ctx context.Context, orgUID, checkUID string) (int64, bool, error)
	// HasRawResultWithMessageID reports whether a raw result already exists for
	// orgUID/checkUID whose output.messageId equals messageID, restricted to
	// rows with period_start >= since.
	//
	// This is the migration-free idempotency backstop for the inbound-email
	// path (spec 2026-08-22-01): one inbound email must mint exactly one raw
	// result no matter how many server replicas raced for it, how a JMAP move
	// failed, or how often a crash-recovery re-scan replays it. There is no
	// unique index to lean on, so the bounding is done entirely by the WHERE
	// clause: orgUID is passed even though checkUID alone identifies the rows,
	// because every usable index on `results` leads with organization_uid —
	// without it neither backend can seek results_raw_idx and the lookup
	// degrades to a full scan of the results table on every inbound email.
	// Callers must also always pass a bounded window (emailcheck uses 7 days).
	HasRawResultWithMessageID(
		ctx context.Context, orgUID, checkUID, messageID string, since time.Time,
	) (bool, error)

	// Incident operations
	CreateIncident(ctx context.Context, incident *models.Incident) error
	// CreateIncidentOnLiveCheck inserts a check incident only if its check is
	// not soft-deleted, in one transaction serialized with DeleteCheck on the
	// check row, so an incident can never be opened on a check that a
	// concurrent delete has just retired (spec 2026-12-03-02). Returns false,
	// and no error, when the check is deleted or gone.
	CreateIncidentOnLiveCheck(ctx context.Context, incident *models.Incident) (bool, error)
	// ReopenIncidentOnLiveCheck applies a reopen update under the same guard
	// as CreateIncidentOnLiveCheck. Returns false when the check is deleted.
	ReopenIncidentOnLiveCheck(
		ctx context.Context, checkUID, incidentUID string, update *models.IncidentUpdate,
	) (bool, error)
	GetIncident(ctx context.Context, orgUID, uid string) (*models.Incident, error)
	// GetIncidentAny looks an incident up by UID with NO org scoping. Its only
	// caller is the attachment topic authorizer (spec 2026-08-21-01), which has
	// no org to scope by BY DESIGN: the incident row is what names the
	// organization, so that a caller cannot pick one by forging a topic.
	GetIncidentAny(ctx context.Context, uid string) (*models.Incident, error)
	// GetCheckAny looks a live check up by UID with NO org scoping. Same single
	// purpose as GetIncidentAny: the `checks/<uid>/…` attachment authorizer
	// (spec 2026-09-25-34) derives the organization FROM the check row.
	GetCheckAny(ctx context.Context, uid string) (*models.Check, error)
	// GetIncidentByNumber resolves the short per-org `#42` reference — the form
	// humans type into Telegram and read in Slack. Returns sql.ErrNoRows if none.
	GetIncidentByNumber(ctx context.Context, orgUID string, number int64) (*models.Incident, error)
	// FindActiveIncidentByCheckUID returns the incident a check is participating in, whether
	// keyed on incidents.check_uid. Returns sql.ErrNoRows if none.
	//
	// It does NOT reach through incident_member_checks any more (spec
	// 2026-08-24-14): that OR-branch is exactly how a check's own failure
	// disappeared into another check's incident.
	FindActiveIncidentByCheckUID(ctx context.Context, checkUID string) (*models.Incident, error)
	FindRecentlyResolvedIncidentByCheckUID(ctx context.Context, checkUID string, since time.Time) (*models.Incident, error)
	// ListIncidents returns incidents matching filter plus the total count of
	// matching rows ignoring Limit/cursor (mirrors ListChecks).
	ListIncidents(ctx context.Context, filter *models.ListIncidentsFilter) ([]*models.Incident, int64, error)
	UpdateIncident(ctx context.Context, uid string, update *models.IncidentUpdate) error
	CountActiveIncidentsByCheckUID(ctx context.Context, checkUID string) (int, error)
	// ListExpiredSnoozedIncidents returns active incidents whose snoozed_until <= now.
	// Used by the auto-unsnooze sweeper.
	ListExpiredSnoozedIncidents(ctx context.Context, now time.Time) ([]*models.Incident, error)
	// ClaimIncidentReminder bumps reminder_count from expectedCount to
	// expectedCount+1 and stamps last_reminder_at, but only while the incident
	// is unresolved, unacknowledged and not snoozed past now (spec
	// 2026-10-12-16). False means another reminder job won the race or the
	// incident was handled: the caller must not send.
	ClaimIncidentReminder(ctx context.Context, incidentUID string, expectedCount int, now time.Time) (bool, error)

	// Org event feeds (spec 2026-11-24-12): private Atom feeds whose URL
	// secret is stored hashed. List/Get/GetBySecretHash skip revoked feeds.
	CreateOrgEventFeed(ctx context.Context, feed *models.OrgEventFeed) error
	ListOrgEventFeeds(ctx context.Context, orgUID string) ([]*models.OrgEventFeed, error)
	GetOrgEventFeed(ctx context.Context, orgUID, uid string) (*models.OrgEventFeed, error)
	GetOrgEventFeedBySecretHash(ctx context.Context, secretHash string) (*models.OrgEventFeed, error)
	// RotateOrgEventFeedSecret replaces the secret hash and stamps rotated_at.
	RotateOrgEventFeedSecret(ctx context.Context, uid, secretHash string, at time.Time) error
	// TouchOrgEventFeed records the time the feed was last read.
	TouchOrgEventFeed(ctx context.Context, uid string, at time.Time) error
	// RevokeOrgEventFeed soft-deletes the feed: its URL stops resolving.
	RevokeOrgEventFeed(ctx context.Context, uid string) error

	// On-call schedule operations
	CreateOnCallSchedule(ctx context.Context, schedule *models.OnCallSchedule) error
	GetOnCallSchedule(ctx context.Context, orgUID, scheduleUID string) (*models.OnCallSchedule, error)
	GetOnCallScheduleByICalSecret(ctx context.Context, secret string) (*models.OnCallSchedule, error)
	ListOnCallSchedules(ctx context.Context, orgUID string) ([]*models.OnCallSchedule, error)
	UpdateOnCallSchedule(ctx context.Context, scheduleUID string, update *models.OnCallScheduleUpdate) error
	DeleteOnCallSchedule(ctx context.Context, scheduleUID string) error

	// On-call schedule users (roster) — replace-all is the typical write path
	ListOnCallScheduleUsers(ctx context.Context, scheduleUID string) ([]*models.OnCallScheduleUser, error)
	ReplaceOnCallScheduleUsers(ctx context.Context, scheduleUID string, userUIDs []string) error

	// On-call schedule overrides
	CreateOnCallScheduleOverride(ctx context.Context, override *models.OnCallScheduleOverride) error
	ListOnCallScheduleOverrides(
		ctx context.Context, scheduleUID string, from, until *time.Time,
	) ([]*models.OnCallScheduleOverride, error)
	GetOnCallScheduleOverride(
		ctx context.Context, scheduleUID, overrideUID string,
	) (*models.OnCallScheduleOverride, error)
	// DeleteOnCallScheduleOverride deletes an override of the given schedule and
	// returns sql.ErrNoRows when the override does not belong to it.
	DeleteOnCallScheduleOverride(ctx context.Context, scheduleUID, overrideUID string) error

	// Escalation policies (header)
	CreateEscalationPolicy(ctx context.Context, policy *models.EscalationPolicy) error
	GetEscalationPolicy(ctx context.Context, orgUID, policyUID string) (*models.EscalationPolicy, error)
	ListEscalationPolicies(ctx context.Context, orgUID string) ([]*models.EscalationPolicy, error)
	UpdateEscalationPolicy(ctx context.Context, policyUID string, update *models.EscalationPolicyUpdate) error
	DeleteEscalationPolicy(ctx context.Context, policyUID string) error

	// CountEscalationPolicyStepsByPolicy returns step counts keyed by policy
	// UID for the given policies (zero-step policies simply have no entry). Used
	// to badge "0 steps — silent" policies without loading every step row.
	CountEscalationPolicyStepsByPolicy(ctx context.Context, policyUIDs []string) (map[string]int, error)
	// CountChecksByEscalationPolicy returns, per policy UID, how many of the
	// org's live checks reference it directly. Used for the delete-guard usage
	// count and any inheritance UI.
	CountChecksByEscalationPolicy(ctx context.Context, orgUID string) (map[string]int, error)
	// CountCheckGroupsByEscalationPolicy returns, per policy UID, how many of the
	// org's live check groups reference it directly.
	CountCheckGroupsByEscalationPolicy(ctx context.Context, orgUID string) (map[string]int, error)
	// CountChecksInheritingOrgDefault returns how many of the org's live checks
	// resolve to no policy of their own (no direct policy, and either no group or
	// a group with no policy) — i.e. the blast radius of setting/changing the
	// org default escalation policy.
	CountChecksInheritingOrgDefault(ctx context.Context, orgUID string) (int, error)

	// Escalation policy steps (replace-all is the typical write path)
	GetEscalationPolicyStep(ctx context.Context, stepUID string) (*models.EscalationPolicyStep, error)
	ListEscalationPolicySteps(ctx context.Context, policyUID string) ([]*models.EscalationPolicyStep, error)
	ReplaceEscalationPolicySteps(
		ctx context.Context, policyUID string, steps []*models.EscalationPolicyStep,
		targetsByStepIdx map[int][]*models.EscalationPolicyTarget,
	) error
	ListEscalationPolicyTargets(ctx context.Context, stepUIDs []string) ([]*models.EscalationPolicyTarget, error)

	// Incident member operations. HISTORICAL: group incidents are no longer
	// created (spec 2026-08-24-14), so the readers below serve old rows and the
	// writers have no production caller left. Do not build on them — a new
	// caller would reintroduce the binding of one check's failure to another
	// check's incident that this table's write path was removed for.
	ListIncidentMemberChecks(ctx context.Context, incidentUID string) ([]*models.IncidentMemberCheck, error)
	// ListIncidentMemberChecksByIncidentUIDs returns member rows for several
	// group incidents at once, grouped by incident UID — one batched query
	// instead of one ListIncidentMemberChecks call per group incident on a
	// response page.
	ListIncidentMemberChecksByIncidentUIDs(
		ctx context.Context, incidentUIDs []string,
	) (map[string][]*models.IncidentMemberCheck, error)
	GetIncidentMemberCheck(ctx context.Context, incidentUID, checkUID string) (*models.IncidentMemberCheck, error)
	UpsertIncidentMemberCheck(ctx context.Context, member *models.IncidentMemberCheck) error
	UpdateIncidentMemberCheck(ctx context.Context, incidentUID, checkUID string, update *models.IncidentMemberUpdate) error
	CountFailingIncidentMembers(ctx context.Context, incidentUID string) (int, error)

	// Check status update
	//
	// UpdateCheckStatusAndClocks writes the check's status, streak,
	// status_changed_at and both incident clocks (first_failure_at /
	// first_success_since_failure_at) in a single atomic UPDATE. statusChangedAt
	// is written only when non-nil. The clock fields use the IncidentClockUpdate
	// tri-state: nil + !clear leaves the column untouched, nil + clear writes
	// NULL, non-nil writes the value. updated_at is written once. See spec
	// 2026-06-05-02-check-result-hot-path-db-roundtrips.md.
	UpdateCheckStatusAndClocks(
		ctx context.Context,
		checkUID string,
		status models.CheckStatus,
		streak int,
		statusChangedAt *time.Time,
		clocks models.IncidentClockUpdate,
	) error

	// UpdateCheckFlapState persists the rolling flap counter and the
	// last-outage timestamp on a check. Called only on the rare incident
	// open/reopen (never on the per-result hot path) — spec 2026-06-30-07.
	UpdateCheckFlapState(
		ctx context.Context,
		checkUID string,
		flapCount int,
		lastOutageAt time.Time,
	) error

	// Check freshness (spec 2026-09-25-02)
	//
	// TouchCheckLastResult advances checks.last_result_at to `at` (never
	// backwards) and returns the row's CURRENT status, streak and clocks, read
	// AFTER the touch. The order is what makes it race-safe against the
	// freshness sweep: once the touch commits, the sweep's guarded update can
	// no longer match the row, so the state returned is the one this result
	// must be decided against. Returns (nil, nil) when the check is gone.
	TouchCheckLastResult(ctx context.Context, checkUID string, at time.Time) (*models.CheckLiveState, error)

	// First-boot samples (spec 2026-12-16-21).
	//
	// PauseUnavailableSample disables a pending, enabled, live sample, marks it
	// unavailable, clears both incident clocks and deletes its check_jobs, in
	// one transaction. Returns false and writes nothing for any other row.
	PauseUnavailableSample(ctx context.Context, checkUID string, now time.Time) (bool, error)
	// MarkSampleOK turns a pending sample into an ok one (guarded on pending).
	MarkSampleOK(ctx context.Context, checkUID string) (bool, error)
	// ListNeverWorkedSampleUIDs returns the UIDs of the org's pending and
	// unavailable samples, soft-deleted ones included.
	ListNeverWorkedSampleUIDs(ctx context.Context, orgUID string) ([]string, error)
	// ListStaleCandidates returns enabled, non-internal, live checks that are
	// not already stale and whose coalesce(last_result_at, created_at) is older
	// than `now - 5 min` — the floor of models.StaleThreshold, which is the
	// indexed half of the predicate. Callers apply the exact per-check
	// threshold themselves (Postgres also applies it in SQL). Oldest first,
	// capped at limit.
	ListStaleCandidates(ctx context.Context, now time.Time, limit int) ([]*models.Check, error)
	// MarkCheckStale is the sweep's ONE write: a compare-and-set that moves
	// the check to CheckStatusStale only if it still carries oldStatus and its
	// freshness reference is still older than cutoff. It stamps
	// status_changed_at and clears BOTH incident clocks, and deliberately
	// leaves status_streak alone. Reports whether the row was changed — false
	// means a result won the race.
	MarkCheckStale(
		ctx context.Context, checkUID string, oldStatus models.CheckStatus, cutoff, now time.Time,
	) (bool, error)
	// ListStaleCheckPlacements returns every stale, enabled, live check joined
	// to each of its check_jobs placement regions.
	ListStaleCheckPlacements(ctx context.Context) ([]models.StaleCheckPlacement, error)
	// ListLastRealResultPerRegion returns, per region, the newest real raw
	// result of one check (raw retention bounds how far back it can see).
	ListLastRealResultPerRegion(ctx context.Context, orgUID, checkUID string) ([]models.RegionLastResult, error)

	// Multi-region quorum (spec 2026-09-25-10)
	//
	// UpsertCheckRegionState records a region's newest real reading. Guarded:
	// a reading older than the stored one never overwrites it (results from
	// different regions can be processed out of order). StatusSince is kept
	// while the region stays on the same side (failing or passing) and moves
	// to the new reading's time when it crosses over.
	UpsertCheckRegionState(ctx context.Context, state *models.CheckRegionState) error
	// ListCheckRegionStates returns every stored per-region reading of one
	// check, including regions the check no longer runs in (callers filter to
	// the current regions; see regionquorum.Evaluate).
	ListCheckRegionStates(ctx context.Context, checkUID string) ([]models.CheckRegionState, error)

	// Event operations
	CreateEvent(ctx context.Context, event *models.Event) error
	ListEvents(ctx context.Context, filter *models.ListEventsFilter) ([]*models.Event, error)
	// ListEventsAcrossOrganizations is ListEvents without the organization
	// predicate (filter.OrganizationUID is ignored): the forward read of a
	// server-wide audit stream (spec 2026-12-16-07).
	ListEventsAcrossOrganizations(ctx context.Context, filter *models.ListEventsFilter) ([]*models.Event, error)
	// UpdateEventPayload is the ONE sanctioned mutation of an audit row —
	// auth.login_failed folding (spec 2026-08-21-09). Everything else about
	// events stays append-only.
	UpdateEventPayload(ctx context.Context, uid string, payload models.JSONMap) error
	// DeleteEventsBefore is the audit-retention sweep (default 365 days),
	// batched; returns how many rows it removed.
	DeleteEventsBefore(ctx context.Context, before time.Time, limit int) (int64, error)
	// DeleteOrgEventsBefore is the sweep of one organization that raised its
	// audit retention (spec 2026-12-16-32), batched like DeleteEventsBefore.
	DeleteOrgEventsBefore(ctx context.Context, orgUID string, before time.Time, limit int) (int64, error)
	// DeleteEventsBeforeExcludingOrgs is the server-window sweep of every other
	// organization. No exclusion is exactly DeleteEventsBefore.
	DeleteEventsBeforeExcludingOrgs(
		ctx context.Context, before time.Time, excludedOrgUIDs []string, limit int,
	) (int64, error)

	// --- IncidentNotifications ---
	CreateIncidentNotification(ctx context.Context, n *models.IncidentNotification) error
	MarkIncidentNotificationSentByUID(ctx context.Context, uid string, sentAt time.Time, messageID string) error
	MarkIncidentNotificationFailedByUID(ctx context.Context, uid string, failedAt time.Time, errMsg string) error
	MarkIncidentNotificationSentByJob(
		ctx context.Context, jobUID string, sentAt time.Time, messageID string, details *models.DeliveryDetails,
	) error
	MarkIncidentNotificationFailedByJob(
		ctx context.Context, jobUID string, failedAt time.Time, errMsg string, retryable bool,
		details *models.DeliveryDetails,
	) error
	CancelIncidentNotificationsForIncident(ctx context.Context, incidentUID string, canceledAt time.Time) (int64, error)
	// CancelIncidentNotificationByUID cancels one audit row if it is still
	// pending, leaving the incident's other rows alone.
	CancelIncidentNotificationByUID(ctx context.Context, uid string, canceledAt time.Time) error
	// UpdateIncidentNotificationDeliveryByMessageID sets delivery_details on the
	// notification row whose message_id matches within the org. No-op (no error)
	// when nothing matches. Used by the Twilio delivery-status callback.
	UpdateIncidentNotificationDeliveryByMessageID(
		ctx context.Context, orgUID, messageID string, details *models.DeliveryDetails,
	) error
	// UpdateIncidentNotificationDeliveryByMessageIDAnyOrg is the org-agnostic
	// variant, for providers whose callbacks carry no organization context.
	// Meta's WhatsApp webhook is instance-level: it authenticates with the
	// app secret, not an org-scoped connection, and its `wamid.…` message ids
	// are globally unique, so matching on the id alone is unambiguous.
	// No-op (no error) when nothing matches.
	UpdateIncidentNotificationDeliveryByMessageIDAnyOrg(
		ctx context.Context, messageID string, details *models.DeliveryDetails,
	) error
	ListIncidentNotifications(
		ctx context.Context, orgUID string, f ListIncidentNotificationsFilter,
	) ([]*models.IncidentNotificationRow, error)
	GetIncidentNotification(
		ctx context.Context, orgUID, incidentUID, notifUID string,
	) (*models.IncidentNotificationRow, error)
	// GetOrgNotification fetches a single notification scoped only by org UID
	// (no incident required). Returns sql.ErrNoRows when the notification does
	// not exist within the given org.
	GetOrgNotification(
		ctx context.Context, orgUID, notifUID string,
	) (*models.IncidentNotificationRow, error)

	// Job operations
	CreateJob(ctx context.Context, job *models.Job) error
	GetJob(ctx context.Context, uid string) (*models.Job, error)
	ListJobs(ctx context.Context, orgUID *string, limit int) ([]*models.Job, error)
	UpdateJob(ctx context.Context, uid string, update models.JobUpdate) error
	DeleteJob(ctx context.Context, uid string) error
	// SoftDeleteFinishedJobs marks up to `limit` terminal jobs
	// (success/retried/failed) still live (deleted_at IS NULL) whose updated_at
	// is before `before` as soft-deleted (deleted_at = now). Stage 1 of the
	// jobs_cleanup retention lifecycle. Returns the number of rows affected;
	// callers loop until a short batch to drain a backlog without a long txn.
	SoftDeleteFinishedJobs(ctx context.Context, before time.Time, limit int) (int64, error)
	// DeleteSoftDeletedJobs physically deletes up to `limit` jobs soft-deleted
	// before `before`, excluding any still referenced by another job's
	// previous_job_uid (the retry-chain FK guard — chains drain tail-first over
	// consecutive runs). Stage 2 of the jobs_cleanup retention lifecycle.
	// Returns the number of rows deleted.
	DeleteSoftDeletedJobs(ctx context.Context, before time.Time, limit int) (int64, error)

	// State Storage operations
	// GetStateEntry retrieves a state entry by organization and key.
	// Returns nil if not found (not an error). orgUID can be nil for global entries.
	GetStateEntry(ctx context.Context, orgUID *string, key string) (*models.StateEntry, error)
	// SetStateEntry creates or updates a state entry. TTL is optional (nil = never expires).
	// orgUID can be nil for global entries.
	SetStateEntry(ctx context.Context, orgUID *string, key string, value *models.JSONMap, ttl *time.Duration) error
	// DeleteStateEntry soft-deletes a state entry, returning whether a live
	// (not already deleted, not expired-out) row existed to delete. This is an
	// atomic compare-and-set: callers relying on single-use semantics (e.g. the
	// OAuth authorization-code consume step) use the returned bool to detect a
	// replay racing a concurrent redemption.
	DeleteStateEntry(ctx context.Context, orgUID *string, key string) (bool, error)
	// ListStateEntries returns all entries matching the key prefix (using SQL LIKE).
	ListStateEntries(ctx context.Context, orgUID *string, keyPrefix string) ([]*models.StateEntry, error)
	// GetOrCreateStateEntry returns existing entry or creates new one.
	// Returns (entry, created, error) where created is true if a new entry was created.
	GetOrCreateStateEntry(
		ctx context.Context, orgUID *string, key string, defaultValue *models.JSONMap, ttl *time.Duration,
	) (*models.StateEntry, bool, error)
	// AdmitFixedWindows ATOMICALLY counts one event against every window (all
	// org-scoped state entries of orgUID), or against none: it returns
	// refused = -1 when admitted, otherwise the index of the first window that
	// refused and how long until that window reopens. The windows are
	// evaluated and written under row locks in one transaction (Postgres:
	// SELECT … FOR UPDATE; SQLite: its single connection serializes the
	// transaction), so concurrent admissions can never exceed a limit.
	AdmitFixedWindows(
		ctx context.Context, orgUID string, windows []models.FixedWindow, now time.Time,
	) (refused int, retryAfter time.Duration, err error)
	// BumpGlobalCounter ATOMICALLY counts one attempt against the global
	// (organization_uid IS NULL) counter at key: limited=true, and no write,
	// when the live count is already >= limit; otherwise count+1 with
	// expires_at = now+ttl (a sliding window). Concurrent callers on the same
	// key are serialized (Postgres: a per-key transaction advisory lock;
	// SQLite: its single connection), so a burst never spends less than one
	// unit per call. Duplicate rows left by older code are tolerated: the
	// largest live count wins and every row is rewritten.
	BumpGlobalCounter(ctx context.Context, key string, limit int, ttl time.Duration) (limited bool, err error)
	// RaiseGlobalCounter ATOMICALLY raises the global (organization_uid IS
	// NULL) counter at key to value: raised=true, with expires_at = now+ttl,
	// when the live value is below value (or there is none); raised=false,
	// and no write, when it is already at or above value. It is the
	// compare-and-set behind single-use TOTP codes (spec 2026-11-03-03): two
	// concurrent callers raising to the same value never both succeed. Same
	// serialization as BumpGlobalCounter.
	RaiseGlobalCounter(ctx context.Context, key string, value int, ttl time.Duration) (raised bool, err error)
	// SetStateEntryIfNotExists creates entry only if key doesn't exist.
	// Returns (created, error) where created is true if entry was created.
	SetStateEntryIfNotExists(
		ctx context.Context, orgUID *string, key string, value *models.JSONMap, ttl *time.Duration,
	) (bool, error)
	// DeleteExpiredStateEntries removes entries past their expires_at.
	// Returns count of deleted entries.
	DeleteExpiredStateEntries(ctx context.Context) (int64, error)

	// User-scoped state storage (state_entries.user_uid IS NOT NULL). The
	// org-scoped accessors above cannot serve these: with orgUID == nil they
	// match on `organization_uid IS NULL` alone, which is every user's row at
	// once. These three filter on user_uid instead, so one user's UI state is
	// invisible to another's.
	//
	// GetUserStateEntry retrieves a user-scoped entry. Returns nil (not an
	// error) when there is none.
	GetUserStateEntry(ctx context.Context, userUID, key string) (*models.StateEntry, error)
	// SetUserStateEntry creates or updates a user-scoped entry, resurrecting a
	// previously soft-deleted row for the same (user, key). TTL is optional
	// (nil = never expires).
	SetUserStateEntry(
		ctx context.Context, userUID, key string, value *models.JSONMap, ttl *time.Duration,
	) error
	// DeleteUserStateEntry soft-deletes a user-scoped entry, returning whether
	// a live row existed to delete.
	DeleteUserStateEntry(ctx context.Context, userUID, key string) (bool, error)

	// Organization Parameter operations (organization_uid IS NOT NULL)
	// ListOrgParametersByKey returns all org-scoped parameters with a specific key.
	ListOrgParametersByKey(ctx context.Context, key string) ([]*models.Parameter, error)
	// ListOrgParameters returns every live parameter owned by one organization,
	// ordered by key. Values come back as stored — masking a secret one is the
	// API layer's job, not the store's.
	ListOrgParameters(ctx context.Context, orgUID string) ([]*models.Parameter, error)
	// GetOrgParameter retrieves an org-scoped parameter by orgUID and key, returns nil if not found.
	GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error)
	// SetOrgParameter creates or updates an org-scoped parameter.
	//
	// NEVER write a key under the `usr.` prefix (paramkeys.OrgKeyPrefix) from
	// platform code. That namespace is owned end-to-end by the org parameters
	// API (spec 2026-09-11-03): org admins can overwrite and delete anything in
	// it, and `${param:KEY}` in any check config reads it. A platform key
	// placed there would be an org's to rewrite — and an org's row would be
	// read as platform configuration. It is the one direction the namespace
	// cannot enforce on its own; paramkeys.TestPlatformKeysAreOutsideTheOrgNamespace
	// is the guard.
	SetOrgParameter(ctx context.Context, orgUID, key string, value any, secret bool) error
	// DeleteOrgParameter soft-deletes an org-scoped parameter.
	DeleteOrgParameter(ctx context.Context, orgUID, key string) error

	// System Parameter operations (organization_uid IS NULL)
	// GetSystemParameter retrieves a system parameter by key, returns nil if not found.
	GetSystemParameter(ctx context.Context, key string) (*models.Parameter, error)
	// SetSystemParameter creates or updates a system parameter.
	SetSystemParameter(ctx context.Context, key string, value any, secret bool) error
	// GetOrCreateSystemParameter returns the existing system parameter for key,
	// or atomically creates it with value. The bool reports whether THIS caller
	// created it.
	//
	// Atomicity is the whole point: several API pods booting together must all
	// end up on the SAME derived value (e.g. the Telegram webhook secret). A
	// read-then-write would let each pod generate its own, the last writer would
	// win, and every loser would then validate inbound requests against a secret
	// the third party no longer holds.
	GetOrCreateSystemParameter(
		ctx context.Context, key string, value any, secret bool,
	) (*models.Parameter, bool, error)
	// DeleteSystemParameter soft-deletes a system parameter.
	DeleteSystemParameter(ctx context.Context, key string) error
	// ListSystemParameters returns all system parameters.
	ListSystemParameters(ctx context.Context) ([]*models.Parameter, error)

	// IntegrationConnection operations
	CreateChannel(ctx context.Context, conn *models.Integration) error
	GetChannel(ctx context.Context, uid string) (*models.Integration, error)
	// GetChannelIncludingDeleted also returns a soft-deleted integration (a
	// stopping audit stream delivers its last word through it).
	GetChannelIncludingDeleted(ctx context.Context, uid string) (*models.Integration, error)

	// Audit stream operations (spec 2026-12-16-02). The Get methods return
	// nil, nil when there is no row.
	CreateAuditStream(ctx context.Context, stream *models.AuditStream) error
	GetAuditStream(ctx context.Context, uid string) (*models.AuditStream, error)
	GetAuditStreamByIntegration(ctx context.Context, integrationUID string) (*models.AuditStream, error)
	ListAuditStreamsByOrganization(ctx context.Context, orgUID string) ([]*models.AuditStream, error)
	// GetAuditStreamBySystemSink and ListSystemAuditStreams read the
	// server-wide streams (spec 2026-12-16-07).
	GetAuditStreamBySystemSink(ctx context.Context, sink string) (*models.AuditStream, error)
	ListSystemAuditStreams(ctx context.Context) ([]*models.AuditStream, error)
	UpdateAuditStreamConfig(ctx context.Context, uid string, update *models.AuditStreamConfigUpdate) error
	DeleteAuditStream(ctx context.Context, uid string) error
	ListDueAuditStreams(ctx context.Context, now time.Time, limit int) ([]*models.AuditStream, error)
	CountFailingAuditStreams(ctx context.Context) (int, error)
	// ListFailingAuditStreams, ClaimAuditStreamNotice and
	// ClearAuditStreamNotice drive the failing notices (spec 2026-12-16-04).
	ListFailingAuditStreams(ctx context.Context, limit int) ([]*models.AuditStream, error)
	ClaimAuditStreamNotice(ctx context.Context, uid string, seenCount int, now time.Time) (bool, error)
	ClearAuditStreamNotice(ctx context.Context, uid string) (bool, error)
	// ClaimAuditStreamLease takes the lease when it is free or expired and
	// reports whether this caller won it.
	ClaimAuditStreamLease(ctx context.Context, uid, owner string, until, now time.Time) (bool, error)
	SaveAuditStreamProgress(ctx context.Context, progress *models.AuditStreamProgress) error
	SaveAuditStreamFailure(ctx context.Context, failure *models.AuditStreamFailure) error
	ReleaseAuditStreamLease(ctx context.Context, uid, owner string, nextAttemptAt time.Time) error
	GetChannelByProperty(
		ctx context.Context, connType, propertyName, propertyValue string,
	) (*models.Integration, error)
	// GetChannelByPropertyForOrg is the org-scoped variant of
	// GetChannelByProperty. Used by the Slack install flow so a workspace
	// (team_id) already connected to another org does not silently update
	// that org's row — each org gets its own connection for the same team.
	GetChannelByPropertyForOrg(
		ctx context.Context, orgUID, connType, propertyName, propertyValue string,
	) (*models.Integration, error)
	// ListChannelsByProperty returns every non-deleted connection matching
	// (connType, propertyName, propertyValue) ACROSS ALL ORGS, ordered
	// created_at ASC (oldest first). Used by the Slack inbound-routing
	// deterministic fallback (oldest connection wins when no home org is
	// recorded) and by app_uninstalled fan-out (every org's connection for a
	// team_id must be cleaned up, since they all share the same revoked bot
	// token). Returns an empty slice, not an error, when nothing matches.
	ListChannelsByProperty(
		ctx context.Context, connType, propertyName, propertyValue string,
	) ([]*models.Integration, error)
	// ListChannels lists connections matching filter. An empty
	// filter.OrganizationUID lists across ALL organizations — every other
	// field (Type, Enabled) still applies. Used with an empty org UID by
	// CountInstalledTeams for its global distinct-team-id count.
	ListChannels(
		ctx context.Context, filter *models.ListIntegrationsFilter,
	) ([]*models.Integration, error)
	UpdateChannel(ctx context.Context, uid string, update *models.IntegrationUpdate) error
	DeleteChannel(ctx context.Context, uid string) error

	// CheckConnection operations
	CreateCheckConnection(ctx context.Context, conn *models.CheckConnection) error
	DeleteCheckConnection(ctx context.Context, checkUID, connectionUID string) error
	ListChannelsForCheck(ctx context.Context, checkUID string) ([]*models.Integration, error)
	// ListCheckChannelLinks returns every check-channel link of the org (live
	// channels only), so a caller can map all checks to their channels at once.
	ListCheckChannelLinks(ctx context.Context, orgUID string) ([]*models.CheckConnection, error)
	SetCheckConnections(ctx context.Context, checkUID string, connectionUIDs []string) error
	ListDefaultChannels(ctx context.Context, orgUID string) ([]*models.Integration, error)
	UpdateCheckConnection(ctx context.Context, checkUID, connectionUID string, update *models.CheckConnectionUpdate) error
	GetCheckConnection(ctx context.Context, checkUID, connectionUID string) (*models.CheckConnection, error)
	ListCheckConnectionsWithSettings(ctx context.Context, checkUID string) ([]*models.CheckConnection, error)

	// Teams (spec 2026-12-08-03): named lists of organization members, linked
	// to entities with a view or edit right that only adds to the org role.
	CreateTeam(ctx context.Context, team *models.Team) error
	// GetTeam returns a live team by UID or slug.
	GetTeam(ctx context.Context, orgUID, identifier string) (*models.Team, error)
	ListTeams(ctx context.Context, orgUID string) ([]*models.Team, error)
	UpdateTeam(ctx context.Context, uid string, update *models.TeamUpdate) error
	// DeleteTeam soft-deletes the team and removes its members and links.
	DeleteTeam(ctx context.Context, uid string) error
	// ListTeamMembers lists the current organization members of a team, or of
	// every team when teamUID is empty.
	ListTeamMembers(ctx context.Context, orgUID, teamUID string) ([]*models.TeamMember, error)
	AddTeamMember(ctx context.Context, member *models.TeamMember) (bool, error)
	RemoveTeamMember(ctx context.Context, teamUID, userUID string) (bool, error)
	ListTeamLinks(ctx context.Context, orgUID string, filter TeamLinkFilter) ([]*models.TeamLink, error)
	// SetTeamLink creates a link or changes the access of the existing one.
	SetTeamLink(ctx context.Context, link *models.TeamLink) error
	RemoveTeamLink(
		ctx context.Context, teamUID string, entityType models.TeamEntityType, entityUID string,
	) (bool, error)
	// ListUserTeamLinks returns the links of the teams a user belongs to.
	ListUserTeamLinks(
		ctx context.Context, orgUID, userUID string, entityType models.TeamEntityType,
	) ([]*models.TeamLink, error)

	// Severity operations (per-org channel-set primitive — spec 2026-05-08-03).
	CreateSeverity(ctx context.Context, severity *models.Severity) error
	GetSeverity(ctx context.Context, orgUID, identifier string) (*models.Severity, error)
	ListSeverities(ctx context.Context, filter *models.ListSeveritiesFilter) ([]*models.Severity, error)
	UpdateSeverity(ctx context.Context, uid string, update *models.SeverityUpdate) error
	DeleteSeverity(ctx context.Context, uid string) error
	// ClearOrgDefaultSeverity unsets the is_default flag on whichever live
	// severity currently carries it for the org. Used right before promoting
	// a different row to default so the partial unique index doesn't trip.
	ClearOrgDefaultSeverity(ctx context.Context, orgUID string) error
	// GetOrgDefaultSeverity returns the org's default severity. The escalation
	// step runner falls back to it when a step has no explicit severity_uid
	// and targets a user / all_admins.
	GetOrgDefaultSeverity(ctx context.Context, orgUID string) (*models.Severity, error)

	// CheckGroup operations
	CreateCheckGroup(ctx context.Context, group *models.CheckGroup) error
	GetCheckGroup(ctx context.Context, orgUID, uid string) (*models.CheckGroup, error)
	// GetCheckGroupsByUIDs returns the requested check groups keyed by UID, in
	// a single batched query (absent UIDs simply have no entry).
	GetCheckGroupsByUIDs(ctx context.Context, orgUID string, groupUIDs []string) (map[string]*models.CheckGroup, error)
	GetCheckGroupBySlug(ctx context.Context, orgUID, slug string) (*models.CheckGroup, error)
	GetCheckGroupByUidOrSlug(ctx context.Context, orgUID, identifier string) (*models.CheckGroup, error)
	ListCheckGroups(ctx context.Context, orgUID string) ([]*models.CheckGroup, error)
	UpdateCheckGroup(ctx context.Context, orgUID, uid string, update *models.CheckGroupUpdate) error
	DeleteCheckGroup(ctx context.Context, uid string) error
	// GetCheckGroupStatusCounts returns, for every group in the org, the
	// per-status count of its enabled, non-deleted member checks (check_group_uid
	// -> status -> count). Ungrouped checks and groups with no enabled members
	// are simply absent from the map. Feeds models.RollupGroupStatus and the
	// memberStatusCounts API field (spec 2026-08-01-01).
	GetCheckGroupStatusCounts(ctx context.Context, orgUID string) (map[string]map[models.CheckStatus]int, error)
	// GetCheckStatusCounts returns the org-wide (status, enabled) histogram of
	// non-deleted, non-internal checks — one GROUP BY, never a
	// load-all-and-count, so the dashboard's KPI counters stay correct past the
	// checks list's 100-row page clamp (spec 2026-08-02-06). The non-internal
	// predicate mirrors the list endpoint's `internal=false` default so the
	// counters describe exactly the checks the operator can see in the list.
	//
	// A non-nil filter narrows the histogram to the checks ListChecks returns
	// for it (same predicate), the internal switch aside: the scope always
	// stays non-internal (spec 2026-12-18-12).
	GetCheckStatusCounts(
		ctx context.Context, orgUID string, filter *models.ListChecksFilter,
	) ([]models.CheckStatusCount, error)
	// GetOrgAvailability returns the combined (success, countable-total)
	// tally for the org over each trailing window [now-window, now), in the
	// order given — the windows behind the dashboard's availability KPI and its
	// 24h / 7d / 30d selector (specs 2026-08-26-09, 2026-11-09-02). Folds two
	// SQL aggregates whatever the number of windows: rollup rows (which already
	// encode CountsAsUp into successful_checks/total_checks) and `raw` rows
	// (folded in SQL with the same ExcludedFromAvailability/CountsAsUp
	// predicate as models.RawAvailability, rather than loaded into Go).
	//
	// The maintenance subset is returned alongside (MaintSuccess / MaintTotal),
	// never subtracted: the caller applies its uptimebar.Policy (spec
	// 2026-12-10-01), so this query stays the same for every policy.
	GetOrgAvailability(
		ctx context.Context, orgUID string, now time.Time, windows []time.Duration,
	) ([]models.AvailabilityCounts, error)
	// GetChecksAvailability is GetOrgAvailability restricted to the given
	// checks of the org (spec 2026-12-16-21). An empty list reads nothing.
	GetChecksAvailability(
		ctx context.Context, orgUID string, checkUIDs []string, now time.Time, windows []time.Duration,
	) ([]models.AvailabilityCounts, error)
	// ListRecentFailures returns, one entry per check, the failed raw runs
	// (down, timeout, error) of the non-deleted, non-internal checks matching
	// filter since opts.Since, and the number of checks with one before
	// opts.Limit (spec 2026-12-24-01).
	ListRecentFailures(
		ctx context.Context, orgUID string, filter *models.ListChecksFilter, opts *models.RecentFailuresOptions,
	) ([]models.CheckRecentFailures, int, error)
	// GetMatchingChecksAvailability is GetOrgAvailability restricted to the
	// non-deleted, non-internal checks matching filter, through a sub-select
	// on checks (spec 2026-12-18-12).
	GetMatchingChecksAvailability(
		ctx context.Context, orgUID string, filter *models.ListChecksFilter, now time.Time, windows []time.Duration,
	) ([]models.AvailabilityCounts, error)
	// ListCheckUIDsByGroup returns the UIDs of the group's enabled, non-deleted
	// member checks — the same member set GetCheckGroupStatusCounts rolls up, so
	// a group's public status and its aggregated availability always describe
	// the same checks (spec 2026-08-01-03).
	ListCheckUIDsByGroup(ctx context.Context, orgUID, groupUID string) ([]string, error)

	// StatusUpdate operations
	ListStatusUpdates(
		ctx context.Context, orgUID string, filter models.StatusUpdatesFilter,
	) ([]*models.StatusUpdate, error)
	CreateStatusUpdate(ctx context.Context, su *models.StatusUpdate) error
	GetStatusUpdateByUID(ctx context.Context, uid string) (*models.StatusUpdate, error)
	UpdateStatusUpdate(ctx context.Context, su *models.StatusUpdate) error
	SoftDeleteStatusUpdate(ctx context.Context, uid string) error

	// StatusPageSubscriber operations (public email/RSS subscriptions)
	CreateSubscriber(ctx context.Context, sub *models.StatusPageSubscriber) error
	GetSubscriber(ctx context.Context, statusPageUID, uid string) (*models.StatusPageSubscriber, error)
	GetSubscriberByConfirmToken(ctx context.Context, token string) (*models.StatusPageSubscriber, error)
	GetSubscriberByUnsubToken(ctx context.Context, token string) (*models.StatusPageSubscriber, error)
	FindLiveSubscriber(
		ctx context.Context, statusPageUID, email string, scope models.SubscriberScope, incidentUID *string,
	) (*models.StatusPageSubscriber, error)
	FindAnySubscriber(
		ctx context.Context, statusPageUID, email string, scope models.SubscriberScope, incidentUID *string,
	) (*models.StatusPageSubscriber, error)
	ConfirmSubscriber(ctx context.Context, uid string, confirmedAt time.Time) error
	ResubscribeSubscriber(ctx context.Context, uid, confirmToken, unsubscribeToken string) error
	// DeleteExpiredUnconfirmedSubscribers hard-deletes never-confirmed rows
	// whose confirm token was issued before `before`; returns the count.
	DeleteExpiredUnconfirmedSubscribers(ctx context.Context, before time.Time) (int64, error)
	SoftDeleteSubscriber(ctx context.Context, uid string) error
	// UpdateSubscriberDelivery records a webhook/Slack delivery outcome: the
	// consecutive-failure counter and the circuit-breaker timestamp (nil
	// clears it).
	UpdateSubscriberDelivery(ctx context.Context, uid string, failureCount int, disabledAt *time.Time) error
	ListConfirmedSubscribers(
		ctx context.Context, statusPageUID string, incidentUID *string,
	) ([]*models.StatusPageSubscriber, error)
	ListSubscribers(ctx context.Context, statusPageUID string) ([]*models.StatusPageSubscriber, error)

	// StatusPage operations
	CreateStatusPage(ctx context.Context, page *models.StatusPage) error
	// CreateStatusPageWithDefaultSection creates a status page together with
	// its seeded default section and any initial resources in ONE
	// transaction: page, section, and every resource land atomically, or
	// none do. Used by statuspages.Service.CreateStatusPage so a rejected
	// checkUids entry never leaves a half-created page behind
	// (spec 2026-08-28-16).
	CreateStatusPageWithDefaultSection(
		ctx context.Context,
		page *models.StatusPage,
		section *models.StatusPageSection,
		resources []*models.StatusPageResource,
	) error
	GetStatusPage(ctx context.Context, orgUID, uid string) (*models.StatusPage, error)
	GetStatusPageBySlug(ctx context.Context, orgUID, slug string) (*models.StatusPage, error)
	GetStatusPageByUidOrSlug(ctx context.Context, orgUID, identifier string) (*models.StatusPage, error)
	// GetStatusPageByCustomDomain resolves the single live page bound to a
	// custom domain (the domain column is globally unique among live rows).
	GetStatusPageByCustomDomain(ctx context.Context, domain string) (*models.StatusPage, error)
	GetDefaultStatusPage(ctx context.Context, orgUID string) (*models.StatusPage, error)
	ListStatusPages(ctx context.Context, orgUID string) ([]*models.StatusPage, error)
	// ListStatusPagesWithCustomDomain lists every live page (across all orgs)
	// that has a custom domain set — the input to the periodic re-verify job.
	ListStatusPagesWithCustomDomain(ctx context.Context) ([]*models.StatusPage, error)
	// CountStatusPagesWithCustomDomain counts an org's live pages with a custom
	// domain set — the usage number enforced against MaxCustomDomains.
	CountStatusPagesWithCustomDomain(ctx context.Context, orgUID string) (int, error)
	UpdateStatusPage(ctx context.Context, uid string, update *models.StatusPageUpdate) error
	// UpdateStatusPageCustomDomain overwrites all custom-domain columns in one
	// write (set/clear/verify/re-verify all go through here).
	UpdateStatusPageCustomDomain(ctx context.Context, uid string, update *models.StatusPageCustomDomainUpdate) error
	// UpdateStatusPageBranding replaces the whole `branding` SECTION of
	// status_pages.settings in one write, so set/replace/clear share a single
	// shape (specs 2026-08-21-07, 2026-08-22-03). The write is a JSON merge in
	// SQL, so a concurrent `availability` change is not clobbered.
	UpdateStatusPageBranding(ctx context.Context, uid string, update *models.StatusPageBrandingUpdate) error
	DeleteStatusPage(ctx context.Context, uid string) error

	// StatusPageSection operations
	CreateStatusPageSection(ctx context.Context, section *models.StatusPageSection) error
	GetStatusPageSection(ctx context.Context, pageUID, uid string) (*models.StatusPageSection, error)
	GetStatusPageSectionBySlug(ctx context.Context, pageUID, slug string) (*models.StatusPageSection, error)
	ListStatusPageSections(ctx context.Context, pageUID string) ([]*models.StatusPageSection, error)
	MaxStatusPageSectionPosition(ctx context.Context, pageUID string) (int, error)
	UpdateStatusPageSection(ctx context.Context, uid string, update *models.StatusPageSectionUpdate) error
	DeleteStatusPageSection(ctx context.Context, uid string) error
	// ListSelectorSectionPageUIDs returns the UIDs of the org's live status
	// pages owning at least one live selector-bearing section (spec
	// 2026-08-29-11) or a live aggregate resource (spec 2026-12-06-02) — the
	// set the reconciler revisits after a check write.
	// An org with no dynamic section gets an empty slice and pays one indexed
	// lookup, which is why reconcile-on-write is affordable.
	ListSelectorSectionPageUIDs(ctx context.Context, orgUID string) ([]string, error)

	// StatusPageResource operations
	CreateStatusPageResource(ctx context.Context, resource *models.StatusPageResource) error
	// CreateStatusPageResources drops the given managed rows and inserts the resources in one transaction.
	CreateStatusPageResources(
		ctx context.Context, sectionUID string, dropUIDs []string, resources []*models.StatusPageResource,
	) error
	GetStatusPageResource(ctx context.Context, sectionUID, uid string) (*models.StatusPageResource, error)
	ListStatusPageResources(ctx context.Context, sectionUID string) ([]*models.StatusPageResource, error)
	MaxStatusPageResourcePosition(ctx context.Context, sectionUID string) (int, error)
	ReorderStatusPageResources(ctx context.Context, sectionUID string, orderedUIDs []string) error
	ReorderStatusPageSections(ctx context.Context, statusPageUID string, orderedUIDs []string) error
	// UpdateStatusPageResource and DeleteStatusPageResource are scoped to the section
	// and return sql.ErrNoRows when the resource does not live in it.
	UpdateStatusPageResource(
		ctx context.Context, sectionUID, uid string, update *models.StatusPageResourceUpdate,
	) error
	DeleteStatusPageResource(ctx context.Context, sectionUID, uid string) error
	// ListStatusPageResourceMembers returns the member check UIDs of each
	// aggregate resource (spec 2026-12-06-02), keyed by resource UID. With
	// enabledOnly, deleted and disabled checks are left out.
	ListStatusPageResourceMembers(
		ctx context.Context, resourceUIDs []string, enabledOnly bool,
	) (map[string][]string, error)
	// GetStatusPageResourceMemberStatusCounts counts, per aggregate resource,
	// its enabled non-deleted members by status (the group roll-up filters).
	GetStatusPageResourceMemberStatusCounts(
		ctx context.Context, orgUID string, resourceUIDs []string,
	) (map[string]map[models.CheckStatus]int, error)
	// UpdateStatusPageResourceMembers adds and removes members of one
	// aggregate resource in one transaction.
	UpdateStatusPageResourceMembers(ctx context.Context, resourceUID string, add, remove []string) error

	// ListPublicStatusUpdates returns recent status updates for a status page within the given
	// history window. Returns an empty slice (not an error) when the status_updates table does
	// not yet exist (graceful degradation before the backend spec migration is applied).
	ListPublicStatusUpdates(ctx context.Context, statusPageUID string, historyDays int) ([]*PublicStatusUpdate, error)

	// Incident publication operations (spec 2026-08-19-08). The publication
	// overlay is what makes an incident visible on a status page; see
	// models.IncidentPublication.
	CreateIncidentPublication(ctx context.Context, pub *models.IncidentPublication) error
	// GetIncidentPublication reads one live publication, scoped to the org.
	GetIncidentPublication(ctx context.Context, orgUID, uid string) (*models.IncidentPublication, error)
	// FindIncidentPublication returns the live publication for an
	// (incident, page) pair, or sql.ErrNoRows. This is the read half of the
	// idempotency guarantee the partial unique index enforces.
	FindIncidentPublication(
		ctx context.Context, incidentUID, statusPageUID string,
	) (*models.IncidentPublication, error)
	ListIncidentPublications(
		ctx context.Context, filter *models.ListIncidentPublicationsFilter,
	) ([]*models.IncidentPublication, error)
	UpdateIncidentPublication(
		ctx context.Context, uid string, update *models.IncidentPublicationUpdate,
	) error
	SoftDeleteIncidentPublication(ctx context.Context, uid string) error
	// CountIncidentPublicationsForIncident is the retention guard: the incident
	// reaper must never delete an incident row a publication still points at,
	// or a public status page would lose the incident it is narrating.
	CountIncidentPublicationsForIncident(ctx context.Context, incidentUID string) (int, error)
	// ListStatusPageTargetsForCheck returns every live status-page resource
	// that displays the given check — directly, through the check's group, or
	// through an aggregate whose members contain it. It is the
	// reverse of the page→resource walk the public renderer does, and the
	// entry point of the auto-publish policy.
	ListStatusPageTargetsForCheck(
		ctx context.Context, checkUID string, checkGroupUID *string,
	) ([]*StatusPageTarget, error)

	// Per-component impact levels of a publication (spec 2026-12-03-03).
	// ListPublicationImpacts returns every row of a publication, oldest first.
	ListPublicationImpacts(ctx context.Context, orgUID, pubUID string) ([]*models.IncidentPublicationImpact, error)
	// ListOpenImpactsForPage returns the current impact rows of the page's
	// live, non-resolved publications.
	ListOpenImpactsForPage(ctx context.Context, orgUID, pageUID string) ([]*models.IncidentPublicationImpact, error)
	// SetPublicationImpacts closes the open row of each changed component and
	// opens the next one, in one transaction (with opts.StatusUpdate inserted
	// in it when set). Returns the transitions actually applied.
	SetPublicationImpacts(
		ctx context.Context, orgUID, pubUID string, changes []models.ImpactChange, opts models.ImpactWriteOptions,
	) ([]models.ImpactTransition, error)

	// MaintenanceWindow operations
	CreateMaintenanceWindow(ctx context.Context, window *models.MaintenanceWindow) error
	GetMaintenanceWindow(ctx context.Context, orgUID, uid string) (*models.MaintenanceWindow, error)
	ListMaintenanceWindows(
		ctx context.Context, orgUID string, filter models.ListMaintenanceWindowsFilter,
	) ([]*models.MaintenanceWindow, error)
	UpdateMaintenanceWindow(ctx context.Context, uid string, update *models.MaintenanceWindowUpdate) error
	DeleteMaintenanceWindow(ctx context.Context, orgUID, uid string) error
	SetMaintenanceWindowChecks(ctx context.Context, windowUID string, checkUIDs, checkGroupUIDs []string) error
	ListMaintenanceWindowChecks(ctx context.Context, windowUID string) ([]*models.MaintenanceWindowCheck, error)
	// ListMaintenanceWindowsForCheck returns every non-deleted maintenance
	// window linked to the check (directly or via its group), without
	// evaluating recurrence or filtering by start time. Callers decide
	// active/inactive via models.IsActiveAt. Returns the raw window rows so an
	// in-process TTL cache can re-evaluate them at the current clock without
	// re-querying. See spec 2026-06-05-02-check-result-hot-path-db-roundtrips.md.
	ListMaintenanceWindowsForCheck(ctx context.Context, checkUID string) ([]*models.MaintenanceWindow, error)
	// ListMaintenanceWindowsForCheckGroup returns every non-deleted maintenance
	// window that puts the GROUP in maintenance: one targeting the group
	// directly, or one targeting any of its member checks. Recurrence is not
	// evaluated — callers decide active/inactive via models.IsActiveAt. Feeds
	// the status page group component (spec 2026-08-01-03).
	ListMaintenanceWindowsForCheckGroup(ctx context.Context, groupUID string) ([]*models.MaintenanceWindow, error)

	// SetMaintenanceWindowStatusPages replaces the status pages a window is
	// published on (spec 2026-12-01-03). Org consistency is the caller's job.
	SetMaintenanceWindowStatusPages(ctx context.Context, windowUID string, statusPageUIDs []string) error
	// ListMaintenanceWindowStatusPageUIDs returns the pages a window is
	// published on (soft-deleted pages excluded), ordered by UID.
	ListMaintenanceWindowStatusPageUIDs(ctx context.Context, windowUID string) ([]string, error)
	// ListMaintenanceWindowsForStatusPage returns every non-deleted window
	// published on the page. Recurrence is not evaluated.
	ListMaintenanceWindowsForStatusPage(ctx context.Context, statusPageUID string) ([]*models.MaintenanceWindow, error)
	// ClaimMaintenanceWindowNotification atomically sets subscribers_notified_at
	// when it is still NULL and reports whether this caller won (so subscribers
	// are mailed once even under concurrent saves).
	ClaimMaintenanceWindowNotification(ctx context.Context, windowUID string, at time.Time) (bool, error)

	// SLO operations (spec 2026-08-20-01)
	CreateSLO(ctx context.Context, slo *models.SLO) error
	GetSLO(ctx context.Context, orgUID, uid string) (*models.SLO, error)
	GetSLOBySlug(ctx context.Context, orgUID, slug string) (*models.SLO, error)
	ListSLOs(ctx context.Context, orgUID string, filter models.ListSLOsFilter) ([]*models.SLO, error)
	UpdateSLO(ctx context.Context, uid string, update models.SLOUpdate) error
	DeleteSLO(ctx context.Context, orgUID, uid string) error
	// CountSLOs counts an org's live SLOs. Feeds the maxSlos entitlement.
	CountSLOs(ctx context.Context, orgUID string) (int, error)
	// ListSLOsForChecks returns the live SLOs scoped directly to any of the
	// given checks. Powers the "covered by an SLO" chip on check detail.
	ListSLOsForChecks(ctx context.Context, orgUID string, checkUIDs []string) ([]*models.SLO, error)

	// SLO burn-rate alert policies (spec 2026-08-21-08)
	CreateSLOAlertPolicy(ctx context.Context, policy *models.SLOAlertPolicy) error
	GetSLOAlertPolicy(ctx context.Context, orgUID, uid string) (*models.SLOAlertPolicy, error)
	ListSLOAlertPolicies(ctx context.Context, sloUID string) ([]*models.SLOAlertPolicy, error)
	UpdateSLOAlertPolicy(ctx context.Context, uid string, update *models.SLOAlertPolicyUpdate) error
	// ListEnabledSLOAlertPolicies is the burn evaluator's work queue: every
	// enabled policy across every live org whose SLO is itself live and enabled,
	// oldest-evaluated first so a large install still makes progress under a
	// bounded per-sweep limit.
	ListEnabledSLOAlertPolicies(ctx context.Context, limit int) ([]*models.SLOAlertPolicy, error)
	// ListChecksForDegradedEval is the degraded evaluator's work queue (spec
	// 2026-09-22-03): every enabled, non-internal, live check that has
	// `degraded_enabled` set, oldest-evaluated first so a bounded per-sweep
	// limit still gives every check a turn. A check with degraded detection
	// off is not evaluated at all.
	ListChecksForDegradedEval(ctx context.Context, limit int) ([]*models.Check, error)
	// ListEnabledChecksByType returns every enabled, live, non-internal check of
	// the given types across every organization (the email delivery watch's
	// input; the caller filters on config).
	ListEnabledChecksByType(ctx context.Context, types []string) ([]*models.Check, error)
	// FindActiveDegradedIncident returns the open degraded incident for a check,
	// if any. sql.ErrNoRows when there is none.
	FindActiveDegradedIncident(ctx context.Context, checkUID string) (*models.Incident, error)
	// FindLastResolvedDegradedIncident returns the latest degraded incident of a
	// check resolved at or after since. sql.ErrNoRows when there is none.
	FindLastResolvedDegradedIncident(ctx context.Context, checkUID string, since time.Time) (*models.Incident, error)
	// FindActiveBurnIncident returns the open burn incident for one
	// (SLO, policy) pair, if any. sql.ErrNoRows when there is none.
	FindActiveBurnIncident(ctx context.Context, sloUID, policyUID string) (*models.Incident, error)
	// ListActiveBurnIncidentsForSLOs powers the "burning" badge on the SLO
	// list: one query for the whole page rather than one per row.
	ListActiveBurnIncidentsForSLOs(ctx context.Context, orgUID string, sloUIDs []string) ([]*models.Incident, error)

	// ReportSchedule operations (spec 2026-08-20-01)
	CreateReportSchedule(ctx context.Context, schedule *models.ReportSchedule) error
	GetReportSchedule(ctx context.Context, orgUID, uid string) (*models.ReportSchedule, error)
	ListReportSchedules(ctx context.Context, orgUID string) ([]*models.ReportSchedule, error)
	// ListEnabledReportSchedules returns every enabled, non-deleted schedule
	// across all orgs — the report job's work list.
	ListEnabledReportSchedules(ctx context.Context) ([]*models.ReportSchedule, error)
	UpdateReportSchedule(ctx context.Context, uid string, update models.ReportScheduleUpdate) error
	DeleteReportSchedule(ctx context.Context, orgUID, uid string) error
	// MarkReportScheduleRun records the period a schedule was last reported
	// for. It is conditional on the stored last_period_start being NULL or
	// strictly older than periodStart, so two replicas racing on the same
	// closed period produce exactly one report: the loser updates 0 rows and
	// skips. Returns whether this caller won.
	MarkReportScheduleRun(ctx context.Context, uid string, periodStart, runAt time.Time) (bool, error)
	// RemoveRecipientFromReportSchedules drops an address from every one of the
	// org's report schedules. It is what makes an unsubscribe stick: leaving
	// the address on the schedule would keep re-suppressing the same send
	// forever, and the operator editing the schedule would silently re-enable
	// mail to someone who asked to stop. Returns how many schedules changed.
	RemoveRecipientFromReportSchedules(ctx context.Context, orgUID, email string) (int, error)

	// File operations
	CreateFile(ctx context.Context, file *models.File) error
	GetFile(ctx context.Context, orgUID, uid string) (*models.File, error)
	GetFileAny(ctx context.Context, uid string) (*models.File, error)
	ListFiles(
		ctx context.Context, orgUID string, filter models.ListFilesFilter,
	) ([]*models.File, int64, error)
	DeleteFile(ctx context.Context, orgUID, uid string) error
	// DeleteFilesByTopicPrefix soft-deletes every live attachment of an org
	// whose topic starts with prefix, and reports how many rows changed. This
	// is the entity-deletion reaper and the replace-on-reopen primitive
	// (spec 2026-08-21-01) — a no-match is NOT an error, unlike DeleteFile.
	DeleteFilesByTopicPrefix(ctx context.Context, orgUID, prefix string) (int, error)
	// ListAttachmentsByTopicPrefix returns live attachment rows across ALL
	// organizations whose topic starts with prefix and which were created
	// before `before`, capped at limit. Cross-org by design: its only caller
	// is the GC sweep, which has no org to scope to.
	ListAttachmentsByTopicPrefix(
		ctx context.Context, prefix string, before time.Time, limit int,
	) ([]*models.File, error)
	// ListCheckScreenshotFiles returns a check's live screenshots, newest
	// first, capped at limit (spec 2026-09-25-34): its incidents' captures
	// (`incidents/<uid>/screenshot`) and its check-scoped ones
	// (`checks/<uid>/screenshot`), both matched on details->>'checkUid' through
	// the files_org_check_uid_idx partial expression index — never a scan of
	// the org's files.
	ListCheckScreenshotFiles(ctx context.Context, orgUID, checkUID string, limit int) ([]*models.File, error)
	// ListOrphanAttachments returns live attachment rows under
	// `<entity>/<uuid>/…` (entity: "incidents" or "checks") created before
	// `before` whose entity row is missing, soft-deleted, or in another org —
	// oldest first, capped at limit. The live-entity filter is an anti-join IN
	// SQL, so attachments of live entities never fill the page and a real
	// orphan behind them is always reached (spec 2026-09-25-34). A topic whose
	// uid segment is not 36 characters is never returned (malformed topics are
	// left alone). Any other entity is an error.
	ListOrphanAttachments(
		ctx context.Context, entity string, before time.Time, limit int,
	) ([]*models.File, error)
	// SumFileSizeByGroup returns the total bytes of live (non-deleted), topic-less
	// files (attachments such as crawl reports carry a topic and are excluded)
	// for orgUID whose storage URI belongs to the given filestorage.GroupType
	// (passed as a plain string — this package does not import filestorage).
	// Matches on the "/<group>/" path segment rather than a URI prefix, since
	// the scheme/bucket portion varies by storage backend (local vs S3). Used
	// by the feedback-report per-org storage quota (spec 2026-09-25-26).
	SumFileSizeByGroup(ctx context.Context, orgUID, group string) (int64, error)
	// ListFilesByGroup returns live, topic-less files (never attachments) across ALL organizations whose
	// storage URI belongs to the given filestorage.GroupType and which were
	// created before `before`, oldest first, capped at limit. Cross-org by
	// design: its only caller is the report-retention sweep (spec 2026-10-29-01).
	ListFilesByGroup(ctx context.Context, group string, before time.Time, limit int) ([]*models.File, error)

	// CheckDependency operations
	CreateCheckDependency(ctx context.Context, dep *models.CheckDependency) error
	GetCheckDependency(ctx context.Context, orgUID, depUID string) (*models.CheckDependency, error)
	ListCheckDependenciesByOrg(ctx context.Context, orgUID string) ([]*models.CheckDependency, error)
	ListCheckDependencyParents(ctx context.Context, childCheckUID string) ([]*models.CheckDependency, error)
	ListCheckDependencyChildren(ctx context.Context, parentCheckUID string) ([]*models.CheckDependency, error)
	FindCheckDependencyEdge(ctx context.Context, parentUID, childUID string) (*models.CheckDependency, error)
	UpdateCheckDependency(ctx context.Context, depUID string, update *models.CheckDependencyUpdate) error
	DeleteCheckDependency(ctx context.Context, depUID string) error
	// DeleteCheckDependenciesForCheck soft-deletes every edge where checkUID is
	// either the parent or the child. Called when a check is deleted so its
	// dependency edges don't linger and resolve to an empty check ref later.
	DeleteCheckDependenciesForCheck(ctx context.Context, checkUID string) error

	// signing key ring (spec 2026-12-20-02). Secrets are sealed by the
	// sysparamseal decorator: Create and Rotate take plaintext, List returns it.
	CreateSigningKey(ctx context.Context, key *models.SigningKey) error
	ListSigningKeys(ctx context.Context) ([]*models.SigningKey, error)
	// RotateSigningKey retires the active key and inserts next as the
	// active one in one transaction.
	RotateSigningKey(ctx context.Context, next *models.SigningKey, now, verifyUntil time.Time) error
	// SetSigningKeySecret stores secret as is (the decorator's sealing sweep).
	SetSigningKeySecret(ctx context.Context, kid, secret string) error
	DeleteSigningKey(ctx context.Context, kid string) (bool, error)
	DeleteExpiredSigningKeys(ctx context.Context, now time.Time) (int, error)

	// Knowledge entries (spec 2026-12-11-11).
	CreateKnowledgeEntry(ctx context.Context, entry *models.KnowledgeEntry) error
	// GetKnowledgeEntry returns sql.ErrNoRows when the entry does not exist or
	// was deleted.
	GetKnowledgeEntry(ctx context.Context, orgUID, uid string) (*models.KnowledgeEntry, error)
	ListKnowledgeEntries(ctx context.Context, filter *models.KnowledgeFilter) ([]*models.KnowledgeEntry, error)
	// UpdateKnowledgeEntry returns ErrKnowledgeVersionConflict when the row is
	// no longer at prev.Version.
	UpdateKnowledgeEntry(ctx context.Context, prev, next *models.KnowledgeEntry) error
	DeleteKnowledgeEntry(ctx context.Context, uid string) error
	ListKnowledgeEntryVersions(ctx context.Context, entryUID string) ([]*models.KnowledgeEntryVersion, error)
	// GetKnowledgeEntryVersion returns sql.ErrNoRows when the version is not kept.
	GetKnowledgeEntryVersion(ctx context.Context, entryUID string, version int) (*models.KnowledgeEntryVersion, error)
	ListSuppressedChildIncidents(ctx context.Context, parentIncidentUID string) ([]*models.Incident, error)
	FindActiveIncidentsForChecksInWindow(
		ctx context.Context, checkUIDs []string, since, until time.Time,
	) ([]*models.Incident, error)
	// AttachIncidentToRollupParent is the compare-and-set that attaches a
	// child incident to a hard-parent incident: it sets
	// caused_by_incident_uid and paging_suppressed = TRUE, but ONLY while the
	// child is still active and NOT already suppressed. That guard is what
	// makes the two rollup evaluations (backward at child-open, forward at
	// parent-open) idempotent against each other — whichever worker loses the
	// race updates zero rows and must not emit a second lifecycle event.
	// Reports whether this call is the one that performed the attachment.
	AttachIncidentToRollupParent(
		ctx context.Context, childIncidentUID, parentIncidentUID string,
	) (bool, error)

	// Declared incident targets (spec 2026-12-07-01, issue #1272): the checks
	// and check groups a declared incident covers.
	//
	// CreateIncidentWithTargets inserts a declared incident and its target
	// rows in one transaction.
	CreateIncidentWithTargets(
		ctx context.Context, incident *models.Incident, targets []*models.IncidentTarget,
	) error
	// ListIncidentTargets returns an incident's targets, oldest first.
	ListIncidentTargets(ctx context.Context, incidentUID string) ([]*models.IncidentTarget, error)
	// ListIncidentTargetsByIncidentUIDs batches ListIncidentTargets for a page.
	ListIncidentTargetsByIncidentUIDs(
		ctx context.Context, incidentUIDs []string,
	) (map[string][]*models.IncidentTarget, error)
	// AddIncidentTargets inserts the targets not there yet and returns those
	// it inserted; an existing one is a no-op. The incident's legacy
	// check_uid follows (the check when it is the only target, else NULL).
	AddIncidentTargets(
		ctx context.Context, incidentUID string, targets []*models.IncidentTarget,
	) ([]*models.IncidentTarget, error)
	// RemoveIncidentTarget deletes one target and returns it; sql.ErrNoRows
	// when the incident has no such target.
	RemoveIncidentTarget(ctx context.Context, incidentUID, targetUID string) (*models.IncidentTarget, error)
	// FindCoveringDeclaredIncident returns the oldest active declared
	// incident with a target on the check or on its group (checkGroupUID may
	// be empty); sql.ErrNoRows when none.
	FindCoveringDeclaredIncident(
		ctx context.Context, orgUID, checkUID, checkGroupUID string,
	) (*models.Incident, error)

	// Org entitlement operations
	GetOrgEntitlements(ctx context.Context, orgUID string) (*models.OrgEntitlements, error)
	UpsertOrgEntitlements(
		ctx context.Context, ent *models.OrgEntitlements, audit *models.OrgEntitlementAudit,
	) error
	ListOrgEntitlementAudits(
		ctx context.Context, filter models.ListOrgEntitlementAuditsFilter,
	) ([]*models.OrgEntitlementAudit, error)
	// CreateOrgEntitlementAudit inserts an audit row on its own, with no
	// accompanying entitlements write. Used when a write was deliberately NOT
	// applied — a billing push onto an admin override — where the whole point
	// of the record is that the stored row did not move.
	CreateOrgEntitlementAudit(ctx context.Context, audit *models.OrgEntitlementAudit) error
	// DeleteOrgEntitlements removes an org's entitlements row and writes the
	// audit in the same transaction. A released org then resolves exactly like
	// an org that was never configured.
	DeleteOrgEntitlements(
		ctx context.Context, orgUID string, audit *models.OrgEntitlementAudit,
	) error
	// CountMembersForOrg counts every organization member, regardless of
	// how they joined. Used by the entitlements service to enforce
	// MaxUsers.
	CountMembersForOrg(ctx context.Context, orgUID string) (int, error)

	// ReserveMonthlyUsage atomically claims one unit of the (orgUID, kind,
	// periodStart) monthly counter provided the current count is below limit.
	// It returns true when a unit was reserved (the counter was incremented),
	// false when the monthly cap is already reached. Callers must gate limit<=0
	// themselves. periodStart is an ISO date string (first day of the month).
	ReserveMonthlyUsage(
		ctx context.Context, orgUID, kind, periodStart string, limit int,
	) (bool, error)

	// IncrementUsageCounter adds one to the (orgUID, kind, periodStart)
	// counter, inserting the row when it does not exist yet. Unlike
	// ReserveMonthlyUsage there is no cap and no reservation semantics: the
	// caller is recording something that already happened, so the write must
	// never be refused. periodStart is an ISO date string whose granularity is
	// the counter kind's business (month for the SMS/voice/WhatsApp quotas,
	// day for models.UsageCounterKindCheckRateLimited).
	IncrementUsageCounter(ctx context.Context, orgUID, kind, periodStart string) error

	// GetMonthlyUsage returns the current count for (orgUID, kind, periodStart),
	// or 0 when no row exists. Despite the name it reads any counter kind —
	// periodStart is opaque, so a daily counter reads back through it too.
	GetMonthlyUsage(ctx context.Context, orgUID, kind, periodStart string) (int, error)
	// ListOrgCheckRates returns (enabled, period) for all non-deleted,
	// non-internal checks of the given org. Used to compute usage stats
	// (count + aggregate checks-per-minute) and to enforce MaxChecks.
	ListOrgCheckRates(ctx context.Context, orgUID string) ([]models.CheckRate, error)

	// Membership-request operations
	CreateMembershipRequest(ctx context.Context, request *models.MembershipRequest) error
	UpdateMembershipRequest(ctx context.Context, request *models.MembershipRequest) error
	GetMembershipRequest(ctx context.Context, uid string) (*models.MembershipRequest, error)
	GetMembershipRequestByOrgAndUser(
		ctx context.Context, orgUID, userUID string,
	) (*models.MembershipRequest, error)
	ListMembershipRequests(
		ctx context.Context, filter models.ListMembershipRequestsFilter,
	) ([]*models.MembershipRequest, error)
	ApproveMembershipRequest(
		ctx context.Context, request *models.MembershipRequest, member *models.OrganizationMember,
	) error

	// --- UserContacts / UserNotificationRoutes ---

	// ListUserContactsWithRoutes returns the ordered notification routes for a user in an org,
	// with the Contact relation eagerly loaded. A route is returned ONLY if its contact
	// joined — soft-deleted and missing contacts are both excluded — so every returned
	// route is guaranteed to carry a non-nil Contact.
	ListUserContactsWithRoutes(ctx context.Context, userUID, orgUID string) ([]*models.UserNotificationRoute, error)

	// EnsureDefaultEmailRoute idempotently creates one email contact and one enabled route
	// for the user in the org. Safe to call concurrently — uses INSERT … ON CONFLICT DO NOTHING.
	//
	// Deliberately a NO-OP when a contact matching (user, org, email) exists but is
	// soft-deleted: the user removed that method on purpose, and this is called on
	// every notification-list load, so re-seeding would make the email method
	// undeletable. Re-adding the address explicitly (UpsertUserContact) still revives it.
	EnsureDefaultEmailRoute(ctx context.Context, userUID, orgUID, email string) error

	// UpsertUserContact creates or restores a contact. On conflict (same user+org+type+value)
	// it undeletes the row and updates the label.
	//
	// Writes the CANONICAL uid back into c: a restore keeps the uid of the row already
	// in the table, so c.UID after this call is the uid that actually exists — not the
	// one the caller generated, which on the restore path was never inserted.
	UpsertUserContact(ctx context.Context, c *models.UserContact) error

	// GetUserContact returns a single non-deleted contact by UID.
	GetUserContact(ctx context.Context, uid string) (*models.UserContact, error)

	// SetUserContactVerifyState writes the in-flight verification columns
	// (code hash, expiry, attempt count). nil codeHash/expiresAt clears the
	// pending code while preserving the attempt count.
	SetUserContactVerifyState(
		ctx context.Context, uid string, codeHash *string, expiresAt *time.Time, attempts int,
	) error

	// MarkUserContactVerified stamps verified_at and clears the pending
	// verification columns.
	MarkUserContactVerified(ctx context.Context, uid string, at time.Time) error

	// ClearUserContactVerified removes the verified_at stamp from a contact,
	// leaving the row in place. Used when a provider tells us a destination is
	// permanently unreachable (a Telegram user blocked the bot): the contact
	// must stop being paged, but deleting it would lose the user's intent and
	// hide the fact that a reconnect is needed.
	ClearUserContactVerified(ctx context.Context, uid string) error

	// SetUserContactDMChannel caches the provider-side 1:1 conversation id a
	// contact is reachable through (a Discord DM channel). An empty channelID
	// clears it, which is how a sender reacts to Discord 404ing a channel it
	// previously handed us: forget it, re-open on the next send.
	SetUserContactDMChannel(ctx context.Context, uid, channelID string) error

	// SetUserContactDeliveryFailure records that a provider rejected the
	// contact as an unreachable recipient (Slack user_not_found, ...). A nil
	// failedAt clears the failure, which the next successful send does.
	SetUserContactDeliveryFailure(ctx context.Context, uid string, failedAt *time.Time, code string) error

	// ListUserContactsByTypeValue returns every live contact with the given
	// type and value, across ALL users and organizations. Inbound provider
	// callbacks (a Telegram /stop, a block notification) identify the contact
	// only by its destination, with no org context — one chat can legitimately
	// be linked in several orgs, and an opt-out must reach all of them.
	ListUserContactsByTypeValue(
		ctx context.Context, contactType, value string,
	) ([]*models.UserContact, error)

	// ListUserContactsByTypes returns every live contact of the given types in
	// ONE organization, oldest first. The startup credential backfill sweeps
	// the sealed contact types (webpush, pushover_user) per org, so its read
	// must be org-scoped — same contract as the other per-org sweeps.
	ListUserContactsByTypes(
		ctx context.Context, orgUID string, types []string,
	) ([]*models.UserContact, error)

	// DeleteUserContact soft-deletes a contact by UID and, in the SAME transaction,
	// hard-deletes the user_notification_routes row pointing at it.
	//
	// Removing the route is part of the contract, not an implementation detail:
	// the FK's `on delete cascade` only fires on a HARD delete, so a soft delete
	// alone would strand the route forever as an undeletable ghost row in the
	// dashboard. user_notification_routes has no deleted_at — hard delete is the
	// design for that table.
	DeleteUserContact(ctx context.Context, uid string) error

	// EnsureUserNotificationRoute idempotently creates an enabled route for an
	// existing contact, appended after the user's current routes. Safe to call
	// repeatedly (INSERT … ON CONFLICT (contact_uid) DO NOTHING), which is what
	// makes re-connecting an already-connected Telegram chat a no-op instead of
	// a duplicate.
	EnsureUserNotificationRoute(ctx context.Context, userUID, orgUID, contactUID string) error

	// SetRouteEnabled toggles the enabled flag on a route.
	SetRouteEnabled(ctx context.Context, routeUID string, enabled bool) error

	// ReorderRoutes sets the position of each route to its index in routeUIDs.
	// Only routes belonging to the given user+org are affected; unknown UIDs are ignored.
	ReorderRoutes(ctx context.Context, userUID, orgUID string, routeUIDs []string) error

	// GetSlackChannelForOrg returns the first enabled Slack channel for the org.
	// Returns nil, nil when no Slack channel is configured.
	GetSlackChannelForOrg(ctx context.Context, orgUID string) (*models.Integration, error)

	// --- UserIntegrationIdentities ---
	//
	// "Who is this member on this integration instance" — used for mentions and
	// attribution only. Deliberately separate from UserContacts, which answer
	// "how to page me" and carry verification state.

	// ListUserIntegrationIdentities returns every identity mapped on one
	// integration, ordered by display name.
	ListUserIntegrationIdentities(
		ctx context.Context, integrationUID string,
	) ([]*models.UserIntegrationIdentity, error)

	// GetUserIntegrationIdentity returns one member's identity on an
	// integration. Returns nil, nil when the member has no identity there —
	// "unmapped" is a normal state, not an error.
	GetUserIntegrationIdentity(
		ctx context.Context, integrationUID, userUID string,
	) (*models.UserIntegrationIdentity, error)

	// UpsertUserIntegrationIdentity writes an identity keyed on
	// (integration_uid, user_uid), so re-syncing never duplicates rows.
	UpsertUserIntegrationIdentity(ctx context.Context, identity *models.UserIntegrationIdentity) error

	// DeleteUserIntegrationIdentity removes a member's identity on an
	// integration. Hard delete — the unique (integration_uid, external_id)
	// index must be freed immediately so the id can be reassigned.
	DeleteUserIntegrationIdentity(ctx context.Context, integrationUID, userUID string) error

	// AppSettings operations

	// GetAppSetting returns the value for the given key.
	// Returns sql.ErrNoRows (wrapped) if the key does not exist.
	GetAppSetting(ctx context.Context, key string) (string, error)

	// SetAppSetting creates or updates a key/value pair (upsert).
	SetAppSetting(ctx context.Context, key, value string) error

	// GetAppSettings reads several keys in one statement, so the values come
	// from one consistent snapshot even while another process writes them.
	// Missing keys are absent from the map; that is not an error.
	GetAppSettings(ctx context.Context, keys []string) (map[string]string, error)

	// CreateAppSettingsIfAbsent inserts every pair in one statement and keeps
	// any key that already exists (ON CONFLICT DO NOTHING). Two processes
	// creating the same keys at once therefore end up with one stored set: the
	// loser's insert is a no-op, and it re-reads the winner's values.
	CreateAppSettingsIfAbsent(ctx context.Context, settings map[string]string) error

	// SetAppSettings upserts every pair in one statement, so a reader never
	// sees some of the new values next to some of the old ones.
	SetAppSettings(ctx context.Context, settings map[string]string) error

	// GetUsageCounts returns the anonymous census behind the usage ping
	// (users, orgs, status pages, checks and integrations by type). Soft-deleted
	// rows are excluded.
	GetUsageCounts(ctx context.Context) (*models.UsageCounts, error)

	// NextPendingGlobalJobAt returns the scheduled_at of the pending job of the
	// type that belongs to no organization, nil when there is none.
	NextPendingGlobalJobAt(ctx context.Context, jobType string) (*time.Time, error)

	// --- TLS asset storage (spec 2026-07-26-01) ---
	//
	// Backing store for the certmagic.Storage implementation in
	// internal/tlsedge: ACME account keys, certificates, PRIVATE KEYS, OCSP
	// staples and distributed-challenge tokens. Keys are certmagic's own
	// path-like namespace (slash-separated, no leading/trailing slash).
	//
	// SECURITY: values contain private keys. Only internal/tlsedge may call
	// these; never surface them through an API, export, or debug endpoint.

	// TLSStorageStore upserts an asset and refreshes its modification time.
	TLSStorageStore(ctx context.Context, key string, value []byte) error

	// TLSStorageLoad returns the stored bytes, or sql.ErrNoRows (wrapped) when
	// the key does not exist.
	TLSStorageLoad(ctx context.Context, key string) ([]byte, error)

	// TLSStorageDelete removes the key and every key nested under it
	// ("<key>/..."). Deleting a missing key is not an error.
	TLSStorageDelete(ctx context.Context, key string) error

	// TLSStorageExists reports whether the key exists as a stored value.
	TLSStorageExists(ctx context.Context, key string) (bool, error)

	// TLSStorageList returns value-free metadata for the key itself and every
	// key nested under it, sorted by key. An empty prefix lists everything.
	TLSStorageList(ctx context.Context, prefix string) ([]models.TLSStorageKeyInfo, error)

	// TLSStorageStat returns metadata for one key, or sql.ErrNoRows (wrapped)
	// when it does not exist.
	TLSStorageStat(ctx context.Context, key string) (models.TLSStorageKeyInfo, error)

	// TLSStorageAcquireLock atomically claims the named lock for owner until
	// expiresAt, succeeding when the lock is free or its current lease has
	// expired. Returns false (not an error) when a live holder owns it.
	TLSStorageAcquireLock(ctx context.Context, key, owner string, expiresAt time.Time) (bool, error)

	// TLSStorageRefreshLock extends the lease of a lock this owner still holds.
	// Returns false when the lock was lost, so the caller stops refreshing.
	TLSStorageRefreshLock(ctx context.Context, key, owner string, expiresAt time.Time) (bool, error)

	// TLSStorageReleaseLock drops a lock this owner holds. A no-op when the
	// lock is already gone or was taken over.
	TLSStorageReleaseLock(ctx context.Context, key, owner string) error

	// --- EmailSuppressions (spec 2026-07-05-10, D4) ---

	// CreateEmailSuppression inserts a new suppression row.
	CreateEmailSuppression(ctx context.Context, sup *models.EmailSuppression) error

	// ListEmailSuppressions returns every suppression row for an org, newest
	// first — backs the dashboard suppression list.
	ListEmailSuppressions(ctx context.Context, orgUID string) ([]*models.EmailSuppression, error)

	// GetEmailSuppression returns a single suppression row scoped to an org.
	// Returns sql.ErrNoRows when it does not exist within the given org.
	GetEmailSuppression(ctx context.Context, orgUID, uid string) (*models.EmailSuppression, error)

	// DeleteEmailSuppression hard-deletes a suppression row by UID (the
	// "re-subscribe" action). Callers scope by org first via
	// GetEmailSuppression.
	DeleteEmailSuppression(ctx context.Context, uid string) error

	// IsEmailSuppressed reports whether (org, email) is currently suppressed
	// for checkUID — checking both the check-specific row and the org-wide
	// (check_uid IS NULL) row. checkUID may be "" to check only the org-wide
	// row.
	IsEmailSuppressed(ctx context.Context, orgUID, email, checkUID string) (bool, error)

	// Close closes the database connection and cleans up resources
	io.Closer
}
