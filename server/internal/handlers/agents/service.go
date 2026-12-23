// Package agents provides the org-scoped admin API for private locations
// (org-private regions) and their deported check agents: creating/deleting
// private regions, minting one-shot enrollment tokens, and listing/revoking
// agents.
package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/uptrace/bun"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/regions"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// auditKeyTokenKind names the audit payload field that says WHICH kind of
// credential an auth.token_* event is about.
const auditKeyTokenKind = "token_kind"

// DefaultEnrollmentTokenTTL is how long a minted enrollment token stays valid.
const DefaultEnrollmentTokenTTL = 24 * time.Hour

// maxEnrollmentTokenTTL bounds an operator-supplied TTL.
const maxEnrollmentTokenTTL = 30 * 24 * time.Hour

// Service errors.
var (
	ErrOrgNotFound      = errors.New("organization not found")
	ErrRegionNotFound   = errors.New("private region not found")
	ErrRegionExists     = errors.New("a private region with this slug already exists")
	ErrRegionHasAgents  = errors.New("private region still has enrolled agents; revoke them first")
	ErrAgentNotFound    = errors.New("agent not found")
	ErrInvalidExpiresIn = errors.New("expiresIn must be a positive duration no greater than 30 days")
	ErrDeviceApproved   = errors.New("this device code is already approved in another organization")
	ErrDeviceEnrolled   = errors.New("this device is already added")
	ErrDeviceRevoked    = errors.New("this device was revoked: delete it from the list, or reset it to get a new code")
)

// Service provides business logic for the private-locations admin API.
type Service struct {
	db      db.Service
	regions *regions.Service
	// creds is the v1 symmetric credential service, used by ResealRegion to
	// decrypt mixed-mode checks so they can be re-sealed to the region's
	// current agent set. Always non-nil; Enabled() reports availability.
	creds credentials.Service
	// ent gates MintEnrollmentToken against MaxDeportedAgents. Optional (nil
	// disables the guard) so tests that don't care about entitlements can
	// omit it, mirroring the optionality of agentws.Handler.entitlements.
	ent *entitlements.Service
	// monitors creates and removes each private location's liveness monitor
	// (spec 2026-09-25-05). Optional: nil (tests that do not care) skips it.
	monitors LivenessMonitors
	// now is the clock the per-agent online flag is computed against.
	now func() time.Time
	// rotation sends a sealing key rotation request to a connected agent
	// (rotate_key.go). Nil: every request answers AGENT_OFFLINE.
	rotation RotationRequester
	// regionSwitch re-evaluates the switch of a per-agent region to hybrid
	// sealing keys when an agent leaves it (issue #1177 part C). Nil skips it.
	regionSwitch RegionSwitchEvaluator
}

// LivenessMonitors is the slice of the checks service this package drives: a
// private location's liveness monitor is created with it, removed with it and
// shown on its page (spec 2026-09-25-05). An interface so this package keeps
// no dependency on the checks handler package.
type LivenessMonitors interface {
	EnsurePrivateLocationMonitor(ctx context.Context, orgUID, slug string) (*models.Check, error)
	RemovePrivateLocationMonitor(ctx context.Context, orgUID, slug string) error
	EnablePrivateLocationMonitor(ctx context.Context, orgUID, slug string) (*models.Check, error)
	PrivateLocationMonitors(ctx context.Context, orgUID string) (map[string]*models.Check, error)
}

// SetLivenessMonitors installs the liveness-monitor lifecycle.
func (s *Service) SetLivenessMonitors(monitors LivenessMonitors) {
	s.monitors = monitors
}

// NewService creates a new agents admin service.
func NewService(dbService db.Service, creds credentials.Service, entSvc *entitlements.Service) *Service {
	return &Service{
		db:      dbService,
		regions: regions.NewService(dbService),
		creds:   creds,
		ent:     entSvc,
		now:     time.Now,
	}
}

// PrivateRegionResponse is a private region as returned by the API. `Region` is
// the namespaced string actually stored on checks/jobs — org-relative
// (`@<slug>`), because the org is already implied by the `/orgs/:org/…` path
// and by every row's organization_uid; `Slug` is the raw slug the operator
// typed.
type PrivateRegionResponse struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
	// Region is the fully-qualified stored region string.
	Region string `json:"region"`
	// AgentCount is how many active agents currently serve this region.
	AgentCount int `json:"agentCount"`
	// OnlineAgentCount is how many of them are online: seen within the
	// liveness window (regions.IsAgentLive, spec 2026-09-25-05).
	OnlineAgentCount int `json:"onlineAgentCount"`
	// State is the location's overall state: `online` (every active agent
	// online), `degraded` (some), `offline` (none) or `empty` (no active
	// agent enrolled).
	State string `json:"state"`
	// LivenessMonitor is the check watching this location, when it has one.
	LivenessMonitor *LivenessMonitorResponse `json:"livenessMonitor,omitempty"`
	// LivenessMonitorOff reports that the org turned the monitor off: deleted
	// it (the opt-out is remembered) or disabled it.
	LivenessMonitorOff bool `json:"livenessMonitorOff"`
	// Capabilities reports what this location's LIVE agents say they can do —
	// today `ipv6`, three-state ("yes" / "no" / "unknown"). This page is where
	// it matters most: a private location is the one case where the user can
	// actually FIX a missing family, by enabling IPv6 on the host they own
	// (spec 2026-08-15-11).
	Capabilities map[string]string `json:"capabilities,omitempty"`
	// KeyMode is how the region's credentials are sealed (spec 2026-11-08-01
	// §2): `perAgent` (every agent's own key) or `shared` (one region key).
	KeyMode string `json:"keyMode"`
	// RegionKey is the region's current shared key (public half only).
	RegionKey *sealing.RegionKey `json:"regionKey,omitempty"`
	// AgentsWithRegionKey counts the active agents advertising the current
	// region key. Zero on a shared region: nothing can open its blobs.
	AgentsWithRegionKey int `json:"agentsWithRegionKey"`
	// ChecksNeedingReseal counts the region's sealed checks not sealed to the
	// current region key (an older key, or agent keys).
	ChecksNeedingReseal int `json:"checksNeedingReseal"`
	// RegionKeyClassic is set when the shared region key is a classic
	// (X25519) key (issue #1177 part C): dash0 asks to replace it.
	RegionKeyClassic bool `json:"regionKeyClassic,omitempty"`
	// SealingKind is the kind of key the region's new blobs are sealed to:
	// `x25519` (classic) or `mlkem768x25519` (hybrid).
	SealingKind string `json:"sealingKind"`
	// SwitchWindowStartedAt and SwitchAt describe the open switch window of
	// a classic per-agent region: the switch to hybrid keys happens at the
	// latest at SwitchAt, once an agent converted.
	SwitchWindowStartedAt *time.Time `json:"switchWindowStartedAt,omitempty"`
	SwitchAt              *time.Time `json:"switchAt,omitempty"`
}

// LivenessMonitorResponse is the part of a location's liveness monitor the
// Private Locations page shows and links to.
type LivenessMonitorResponse struct {
	UID     string `json:"uid"`
	Slug    string `json:"slug"`
	Enabled bool   `json:"enabled"`
	Status  string `json:"status"`
}

// livenessMonitorResponse projects a monitor check onto the page's shape.
func livenessMonitorResponse(check *models.Check) *LivenessMonitorResponse {
	resp := &LivenessMonitorResponse{UID: check.UID, Enabled: check.Enabled, Status: check.Status.String()}
	if check.Slug != nil {
		resp.Slug = *check.Slug
	}

	return resp
}

// Private location states (PrivateRegionResponse.State).
const (
	LocationStateOnline   = "online"
	LocationStateDegraded = "degraded"
	LocationStateOffline  = "offline"
	LocationStateEmpty    = "empty"
)

// locationState folds a location's active and online agent counts into its
// overall state — the same three-way split the liveness monitor reports.
func locationState(active, online int) string {
	switch {
	case active == 0:
		return LocationStateEmpty
	case online == active:
		return LocationStateOnline
	case online > 0:
		return LocationStateDegraded
	default:
		return LocationStateOffline
	}
}

// ListPrivateRegionsResponse wraps the private-region list.
type ListPrivateRegionsResponse struct {
	Data []PrivateRegionResponse `json:"data"`
}

// CreatePrivateRegionRequest is the body for creating a private region.
type CreatePrivateRegionRequest struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
}

// resolveOrg loads an org by slug.
func (s *Service) resolveOrg(ctx context.Context, orgSlug string) (*models.Organization, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrOrgNotFound, orgSlug)
	}

	return org, nil
}

// ListPrivateRegions returns an org's private regions with their active agent counts.
func (s *Service) ListPrivateRegions(ctx context.Context, orgSlug string) (*ListPrivateRegionsResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	defs, err := s.regions.GetOrgCustomRegions(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	if capErr := s.regions.AnnotatePrivateCapabilities(ctx, org.UID, defs); capErr != nil {
		return nil, capErr
	}

	monitors := map[string]*models.Check{}

	if s.monitors != nil {
		found, monErr := s.monitors.PrivateLocationMonitors(ctx, org.UID)
		if monErr != nil {
			return nil, monErr
		}

		monitors = found
	}

	regionKeys, workerCaps, windows, err := s.regionKeyState(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	now := s.now()
	data := make([]PrivateRegionResponse, 0, len(defs))

	for i := range defs {
		full := regions.PrivateRegionSlug(defs[i].Slug)

		active, listErr := s.db.ListActiveAgentsByRegion(ctx, org.UID, full)
		if listErr != nil {
			return nil, listErr
		}

		online := onlineAgents(active, now)

		row := PrivateRegionResponse{
			Slug:               defs[i].Slug,
			Name:               defs[i].Name,
			Emoji:              defs[i].Emoji,
			Region:             full,
			AgentCount:         len(active),
			OnlineAgentCount:   online,
			State:              locationState(len(active), online),
			Capabilities:       defs[i].Capabilities,
			LivenessMonitorOff: defs[i].LivenessMonitorOff,
		}

		if monitor := monitors[defs[i].Slug]; monitor != nil {
			row.LivenessMonitor = livenessMonitorResponse(monitor)
			row.LivenessMonitorOff = row.LivenessMonitorOff || !monitor.Enabled
		}

		var key *sealing.RegionKey
		if found, ok := regionKeys[full]; ok {
			key = &found
		}

		if keyErr := s.regionKeyRow(ctx, org.UID, &row, key, active, capsByAgent(active, workerCaps)); keyErr != nil {
			return nil, keyErr
		}

		sealingKindRow(&row, key, active, windows)

		data = append(data, row)
	}

	return &ListPrivateRegionsResponse{Data: data}, nil
}

// CreatePrivateRegion adds a private region to an org.
func (s *Service) CreatePrivateRegion(
	ctx context.Context, orgSlug string, req *CreatePrivateRegionRequest,
) (*PrivateRegionResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	if slugErr := regions.ValidatePrivateRegionSlug(req.Slug); slugErr != nil {
		return nil, slugErr
	}

	defs, err := s.regions.GetOrgCustomRegions(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	for i := range defs {
		if defs[i].Slug == req.Slug {
			return nil, fmt.Errorf("%w: %s", ErrRegionExists, req.Slug)
		}
	}

	name := req.Name
	if name == "" {
		name = req.Slug
	}

	emoji := req.Emoji
	if emoji == "" {
		emoji = "🏠"
	}

	// Defense in depth: a key left behind by an earlier region of that slug
	// must never become this region's key.
	if _, keyErr := s.removeRegionKey(
		ctx, org.UID, regions.PrivateRegionSlug(req.Slug), req.Slug, "stale_key_on_create",
	); keyErr != nil {
		return nil, keyErr
	}

	defs = append(defs, regions.RegionDefinition{Slug: req.Slug, Name: name, Emoji: emoji})

	if err := s.regions.SetOrgCustomRegions(ctx, org.UID, defs); err != nil {
		return nil, err
	}

	resp := &PrivateRegionResponse{
		Slug:   req.Slug,
		Name:   name,
		Emoji:  emoji,
		Region: regions.PrivateRegionSlug(req.Slug),
		State:  LocationStateEmpty,
	}

	// The location's liveness monitor is created with it (spec 2026-09-25-05).
	// Best effort: the location exists either way, and the startup backfill
	// and the next enrollment both re-ensure the monitor.
	if s.monitors != nil {
		monitor, monErr := s.monitors.EnsurePrivateLocationMonitor(ctx, org.UID, req.Slug)
		if monErr != nil {
			slog.WarnContext(ctx, "failed to create the private location's liveness monitor",
				"region", req.Slug, "error", monErr)
		} else if monitor != nil {
			resp.LivenessMonitor = livenessMonitorResponse(monitor)
		}
	}

	return resp, nil
}

// EnableLivenessMonitor turns a private location's liveness monitor back on:
// clears the opt-out and re-enables or recreates the monitor (spec
// 2026-09-25-05, the page's one-click re-enable).
func (s *Service) EnableLivenessMonitor(
	ctx context.Context, orgSlug, slug string,
) (*LivenessMonitorResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	defs, err := s.regions.GetOrgCustomRegions(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	found := false

	for i := range defs {
		if defs[i].Slug == slug {
			found = true

			break
		}
	}

	if !found || s.monitors == nil {
		return nil, fmt.Errorf("%w: %s", ErrRegionNotFound, slug)
	}

	monitor, err := s.monitors.EnablePrivateLocationMonitor(ctx, org.UID, slug)
	if err != nil {
		return nil, err
	}

	if monitor == nil {
		return nil, fmt.Errorf("%w: %s", ErrRegionNotFound, slug)
	}

	return livenessMonitorResponse(monitor), nil
}

// DeletePrivateRegion removes a private region. Refuses while agents are still
// enrolled in it — deleting the region would orphan them (and any sealed
// credentials addressed to their keys).
func (s *Service) DeletePrivateRegion(ctx context.Context, orgSlug, slug string) error {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return err
	}

	defs, err := s.regions.GetOrgCustomRegions(ctx, org.UID)
	if err != nil {
		return err
	}

	kept := make([]regions.RegionDefinition, 0, len(defs))
	found := false

	for i := range defs {
		if defs[i].Slug == slug {
			found = true

			continue
		}

		kept = append(kept, defs[i])
	}

	if !found {
		return fmt.Errorf("%w: %s", ErrRegionNotFound, slug)
	}

	full := regions.PrivateRegionSlug(slug)

	active, err := s.db.ListActiveAgentsByRegion(ctx, org.UID, full)
	if err != nil {
		return err
	}

	if len(active) > 0 {
		return fmt.Errorf("%w: %d active", ErrRegionHasAgents, len(active))
	}

	if err := s.regions.SetOrgCustomRegions(ctx, org.UID, kept); err != nil {
		return err
	}

	// Its shared region key goes with it, retired like a removed key.
	if _, keyErr := s.removeRegionKey(ctx, org.UID, full, slug, "region_deleted"); keyErr != nil {
		return keyErr
	}

	// The location's liveness monitor goes with it (spec 2026-09-25-05). After
	// the definition is gone, so deleting the monitor records no opt-out.
	// Best effort: the startup backfill removes a monitor left behind.
	if s.monitors != nil {
		if monErr := s.monitors.RemovePrivateLocationMonitor(ctx, org.UID, slug); monErr != nil {
			slog.WarnContext(ctx, "failed to delete the private location's liveness monitor",
				"region", slug, "error", monErr)
		}
	}

	return nil
}

// MintEnrollmentTokenRequest is the body for minting an enrollment token.
type MintEnrollmentTokenRequest struct {
	// RegionSlug is the raw private-region slug the agent will be bound to.
	RegionSlug string `json:"regionSlug"`
	// ExpiresIn is an optional Go duration string (default 24h, max 30d).
	ExpiresIn string `json:"expiresIn,omitempty"`
	// DeviceCode approves the device that shows this code instead of minting
	// a token: nothing has to be copied to the device.
	DeviceCode string `json:"deviceCode,omitempty"`
}

// MintEnrollmentTokenResponse carries the freshly-minted token. The `Token`
// field is the ONLY time the secret is ever readable — the server stores just
// its SHA-256 hash. Empty when a device code was approved.
type MintEnrollmentTokenResponse struct {
	UID       string    `json:"uid"`
	Token     string    `json:"token"`
	Region    string    `json:"region"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// MintEnrollmentToken creates a one-shot enrollment token bound to (org, region).
func (s *Service) MintEnrollmentToken(
	ctx context.Context, orgSlug string, req *MintEnrollmentTokenRequest, createdByUserUID *string,
) (*MintEnrollmentTokenResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	// Enforce the MaxDeportedAgents quota before minting — early UX so the
	// dashboard can surface the upgrade prompt before the operator ever starts
	// a container. This is not the correctness point: a token minted under
	// the cap could still over-enroll if the cap drops or another token is
	// consumed first, which is why agentws' awaitEnroll checks again at
	// enrollment time.
	if s.ent != nil {
		if quotaErr := s.ent.AgentCreateAllowed(ctx, org.UID); quotaErr != nil {
			return nil, quotaErr
		}
	}

	defs, err := s.regions.GetOrgCustomRegions(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	found := false

	for i := range defs {
		if defs[i].Slug == req.RegionSlug {
			found = true

			break
		}
	}

	if !found {
		return nil, fmt.Errorf("%w: %s", ErrRegionNotFound, req.RegionSlug)
	}

	ttl, err := resolveTTL(req.ExpiresIn)
	if err != nil {
		return nil, err
	}

	token, hash, err := s.enrollmentSecret(ctx, org.UID, req.DeviceCode)
	if err != nil {
		return nil, err
	}

	full := regions.PrivateRegionSlug(req.RegionSlug)
	expiresAt := time.Now().Add(ttl)

	row := models.NewAgentEnrollmentToken(org.UID, full, hash, expiresAt, createdByUserUID)
	if err := s.db.CreateAgentEnrollmentToken(ctx, row); err != nil {
		// The hash is unique: another organization approved the code first.
		if req.DeviceCode != "" && db.IsUniqueViolation(err) {
			return nil, ErrDeviceApproved
		}

		return nil, err
	}

	// An enrollment token is a credential that grants a machine the right to
	// run this org's checks, so it belongs in the same trail as a PAT. Region
	// and expiry only — never the token, which is the one thing that would
	// let a reader enroll an agent of their own.
	audit.Record(ctx, s.db, org.UID, models.EventTypeAuthTokenCreated,
		audit.Target{Type: "agent_enrollment_token", UID: row.UID, Name: full},
		models.JSONMap{
			auditKeyTokenKind: "agent_enrollment",
			"region":          full,
			"expires_at":      expiresAt.UTC().Format(time.RFC3339),
		})

	return &MintEnrollmentTokenResponse{
		UID:       row.UID,
		Token:     token,
		Region:    full,
		ExpiresAt: expiresAt,
	}, nil
}

// enrollmentSecret returns a fresh token and its hash or, for a device code,
// no token and the hash the device is looked up by.
func (s *Service) enrollmentSecret(ctx context.Context, orgUID, deviceCode string) (string, string, error) {
	if deviceCode == "" {
		return agentcrypto.GenerateEnrollmentToken()
	}

	code, err := agentcrypto.NormalizeDeviceCode(deviceCode)
	if err != nil {
		return "", "", err
	}

	prefix, err := agentcrypto.DeviceFingerprintPrefix(code)
	if err != nil {
		return "", "", err
	}

	known, err := db.AgentByFingerprintPrefix(ctx, s.db.DB(), prefix)
	if err != nil {
		return "", "", err
	}

	if known != nil {
		if known.Status == models.AgentStatusActive {
			return "", "", ErrDeviceEnrolled
		}

		return "", "", ErrDeviceRevoked
	}

	// Approving again replaces this organization's earlier approval.
	hash := agentcrypto.HashDeviceCode(code)
	if err := db.RetireEnrollmentTokens(ctx, s.db.DB(), hash, orgUID, time.Now()); err != nil {
		return "", "", err
	}

	return "", hash, nil
}

// resolveTTL parses the optional ExpiresIn duration, applying the default and cap.
func resolveTTL(expiresIn string) (time.Duration, error) {
	if expiresIn == "" {
		return DefaultEnrollmentTokenTTL, nil
	}

	ttl, err := time.ParseDuration(expiresIn)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidExpiresIn, err)
	}

	if ttl <= 0 || ttl > maxEnrollmentTokenTTL {
		return 0, ErrInvalidExpiresIn
	}

	return ttl, nil
}

// Enrollment token statuses as reported by the list API.
const (
	// EnrollmentTokenStatusPending is a live token still waiting for an agent.
	EnrollmentTokenStatusPending = "pending"
	// EnrollmentTokenStatusUsed is a consumed token, kept listed for a viewing
	// window (db.UsedEnrollmentTokenListWindow) so the register wizard can
	// report which agent enrolled with it. It can never enroll another agent.
	EnrollmentTokenStatusUsed = "used"
)

// EnrollmentTokenResponse is a token as listed (never includes the secret).
type EnrollmentTokenResponse struct {
	UID       string    `json:"uid"`
	Region    string    `json:"region"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
	// UsedAt/UsedByAgentUID are set once an agent consumed the token.
	UsedAt         *time.Time `json:"usedAt,omitempty"`
	UsedByAgentUID *string    `json:"usedByAgentUid,omitempty"`
}

// ListEnrollmentTokensResponse wraps the token list.
type ListEnrollmentTokensResponse struct {
	Data []EnrollmentTokenResponse `json:"data"`
}

// ListEnrollmentTokens returns an org's live (unused, unexpired) tokens plus
// recently-used ones, so a wizard polling this list can tell "my token was
// consumed by agent X" apart from "my token was canceled".
func (s *Service) ListEnrollmentTokens(ctx context.Context, orgSlug string) (*ListEnrollmentTokensResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.ListAgentEnrollmentTokens(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	data := make([]EnrollmentTokenResponse, 0, len(rows))

	for _, row := range rows {
		status := EnrollmentTokenStatusPending
		if row.UsedAt != nil {
			status = EnrollmentTokenStatusUsed
		}

		data = append(data, EnrollmentTokenResponse{
			UID:            row.UID,
			Region:         row.Region,
			Status:         status,
			ExpiresAt:      row.ExpiresAt,
			CreatedAt:      row.CreatedAt,
			UsedAt:         row.UsedAt,
			UsedByAgentUID: row.UsedByAgentUID,
		})
	}

	return &ListEnrollmentTokensResponse{Data: data}, nil
}

// DeleteEnrollmentToken cancels a pending enrollment token.
func (s *Service) DeleteEnrollmentToken(ctx context.Context, orgSlug, uid string) error {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return err
	}

	if err := s.db.DeleteAgentEnrollmentToken(ctx, org.UID, uid); err != nil {
		return err
	}

	audit.Record(ctx, s.db, org.UID, models.EventTypeAuthTokenRevoked,
		audit.Target{Type: "agent_enrollment_token", UID: uid},
		models.JSONMap{"token_kind": "agent_enrollment"})

	return nil
}

// AgentResponse is an agent as returned by the API. Only public key material is
// exposed, and only as a short fingerprint.
type AgentResponse struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
	// Kind is "org" or "system". Only populated on the fleet-wide view
	// (ListAllAgents); the org-scoped ListAgents response omits it since every
	// row there is implicitly "org".
	Kind string `json:"kind,omitempty"`
	// Org is the owning org slug, populated only on the fleet-wide view. Null
	// for system agents, which have no owning organization.
	Org         *string `json:"org,omitempty"`
	Region      string  `json:"region"`
	Fingerprint string  `json:"fingerprint"`
	// RecipientFingerprint is the fingerprint of the agent's X25519 sealing
	// key (credentials.RecipientFingerprint), the one sealed blobs list and
	// the agent prints at startup. Fingerprint above is its Ed25519 identity.
	RecipientFingerprint string `json:"recipientFingerprint,omitempty"`
	// RegionKeyFingerprints are the shared region keys the agent reports
	// holding (spec 2026-11-08-01 §2). Never the keys themselves.
	RegionKeyFingerprints []string `json:"regionKeyFingerprints,omitempty"`
	// PreviousRecipientFingerprint is the sealing key the agent replaced by a
	// rotation, while sealed blobs still list it (issue #1177 part B).
	PreviousRecipientFingerprint string `json:"previousRecipientFingerprint,omitempty"`
	// CanRotateKey is set when the agent reports the rotate-key capability:
	// an admin can ask it to rotate its sealing key.
	CanRotateKey bool       `json:"canRotateKey"`
	Status       string     `json:"status"`
	LastSeenAt   *time.Time `json:"lastSeenAt,omitempty"`
	EnrolledAt   time.Time  `json:"enrolledAt"`
	RevokedAt    *time.Time `json:"revokedAt,omitempty"`
	// Version is the agent's self-reported build version (spec 2026-08-19-07),
	// resolved from its workers row — the single source of truth, never
	// duplicated onto the agents table. NO omitempty: the dashboard's
	// match/drifted/unknown comparison needs an explicit `null` for "never
	// reported", not an absent key that could be confused with "loading".
	// nil must always render as unknown, never as drifted.
	Version *string `json:"version"`
	// VersionPinned is set when the agent runs with
	// SP_AGENT_IGNORE_VERSION_DRIFT=true (spec 2026-11-22-04): the server
	// never asks it to upgrade, and the dashboard labels its drift "Pinned".
	VersionPinned bool `json:"versionPinned"`
	// VersionSupported is false when the agent reports a version below
	// agents.MinSupportedAgentVersion: the dashboard shows "Unsupported" instead
	// of "Drifted". True when the version is unknown.
	VersionSupported bool `json:"versionSupported"`
	// Outdated is true when the agent is below agents.MinAgentVersion (a
	// version it never reported counts as outdated): the dashboard shows
	// "Outdated" and the org's admins are mailed. MinVersion is that minimum.
	Outdated   bool   `json:"outdated"`
	MinVersion string `json:"minVersion"`
	// Runtime is where the agent runs: kubernetes, docker, podman or binary
	// (spec 2026-12-01-05). Null when the agent never reported it.
	Runtime *string `json:"runtime"`
	// SelfUpdated is set when the agent runs a binary it downloaded on an
	// upgrade request (SP_AGENT_SELF_UPDATE); ImageVersion is then the
	// version of its image, still the old one until the container is
	// recreated.
	SelfUpdated  bool    `json:"selfUpdated"`
	ImageVersion *string `json:"imageVersion,omitempty"`
	// System is the host the agent reports it runs on (spec 2026-12-09-01).
	// Null when it never reported it.
	System *AgentSystem `json:"system"`
	// UpgradeIgnored is set when the server asked the agent to upgrade and it
	// came back on its old version (its candidate row was asked at least once
	// for a version it still does not run): the dashboard shows the
	// runtime-specific fix.
	UpgradeIgnored bool `json:"upgradeIgnored"`
	// SealingKeyUpdateNeeded is set when the agent holds a classic sealing
	// key only and cannot replace it on its own (read-only identity): the
	// operator runs `solidping agent keys rotate` (issue #1177 part C).
	SealingKeyUpdateNeeded bool `json:"sealingKeyUpdateNeeded"`
	// SealingOutOfSync is set when the agent had no hybrid key when its
	// region switched: it gets no new sealed checks until it registers one.
	SealingOutOfSync bool `json:"sealingOutOfSync"`
	// NextRecipientFingerprint is the hybrid key waiting for the region to
	// switch; SealingSwitchAt is the latest date of that switch.
	NextRecipientFingerprint string     `json:"nextRecipientFingerprint,omitempty"`
	SealingSwitchAt          *time.Time `json:"sealingSwitchAt,omitempty"`
	// Online reports whether the agent is connected: active and seen within
	// the liveness window — regions.IsAgentLive, the rule the location's
	// liveness monitor uses (spec 2026-09-25-05). Computed server-side so the
	// page and the monitor can never disagree.
	Online bool `json:"online"`
	// Capabilities is what the agent declared it can do. Null: nothing declared,
	// the usual agent, which can do everything.
	Capabilities []string `json:"capabilities"`
	// MaxIdleSeconds is the idle window the agent set with set_parameter
	// (spec 2026-12-10-02): the longest it lets the link stay silent. Null
	// when it never set one (the server then pings every 30 seconds).
	MaxIdleSeconds *int `json:"maxIdleSeconds"`
	// OfflineAfterSeconds is how long the agent may stay silent before it
	// counts as offline: max(5 minutes, 5 × maxIdleSeconds).
	OfflineAfterSeconds int `json:"offlineAfterSeconds"`
}

// ListAgentsResponse wraps the agent list.
type ListAgentsResponse struct {
	Data []AgentResponse `json:"data"`
}

// ListAgents returns an org's agents.
func (s *Service) ListAgents(ctx context.Context, orgSlug string) (*ListAgentsResponse, error) {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.ListAgents(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	versions, err := s.agentVersions(ctx, rows)
	if err != nil {
		return nil, err
	}

	workerCaps, err := s.workerCapabilities(ctx)
	if err != nil {
		return nil, err
	}

	caps := capsByAgent(rows, workerCaps)
	now := s.now()
	data := make([]AgentResponse, 0, len(rows))

	windows, err := sealing.RegionWindows(ctx, s.db, org.UID)
	if err != nil {
		return nil, err
	}

	for _, row := range rows {
		recipientFP := ""
		if row.SealingPublicKey != "" {
			recipientFP = credentials.RecipientFingerprint(row.SealingPublicKey)
		}

		previousFP := ""
		if row.PreviousSealingPublicKey != nil {
			previousFP = credentials.RecipientFingerprint(*row.PreviousSealingPublicKey)
		}

		followsServer := row.Can(models.CapabilityServerVersion)

		data = append(data, AgentResponse{
			UID:                          row.UID,
			Name:                         row.Name,
			Region:                       row.Region,
			RecipientFingerprint:         recipientFP,
			PreviousRecipientFingerprint: previousFP,
			CanRotateKey:                 slices.Contains(caps[row.UID], agentcrypto.RotateKeyCapability),
			RegionKeyFingerprints:        sealing.RegionKeyFingerprints(caps[row.UID]),
			Fingerprint:                  row.Fingerprint,
			Status:                       row.Status,
			LastSeenAt:                   row.LastSeenAt,
			EnrolledAt:                   row.EnrolledAt,
			RevokedAt:                    row.RevokedAt,
			Version:                      versions[row.UID].version,
			VersionPinned:                versions[row.UID].pinned,
			VersionSupported:             !followsServer || versionSupported(versions[row.UID].version),
			Outdated:                     followsServer && versionOutdated(versions[row.UID].version),
			MinVersion:                   agentcrypto.MinAgentVersion,
			Capabilities:                 row.Capabilities,
			Runtime:                      versions[row.UID].runtime,
			SelfUpdated:                  versions[row.UID].selfUpdated,
			ImageVersion:                 versions[row.UID].imageVersion,
			System:                       versions[row.UID].system,
			UpgradeIgnored:               versions[row.UID].upgradeIgnored,
			Online:                       regions.IsAgentLive(row.Status, row.LastSeenAt, row.MaxIdleSeconds(), now),
			MaxIdleSeconds:               row.MaxIdleSeconds(),
			OfflineAfterSeconds:          offlineAfterSeconds(row.MaxIdleSeconds()),
		})

		hybridKeyState(&data[len(data)-1], row, windows)
	}

	return &ListAgentsResponse{Data: data}, nil
}

// agentVersion is an agent's self-reported version and its pin
// (workers.version_pinned), with its runtime report (spec 2026-12-01-05).
type agentVersion struct {
	version        *string
	pinned         bool
	runtime        *string
	selfUpdated    bool
	imageVersion   *string
	system         *AgentSystem
	upgradeIgnored bool
}

// AgentSystem is an agent's host, as it reported it.
type AgentSystem struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Kernel string `json:"kernel"`
	OSName string `json:"osName"`
	CPUs   int    `json:"cpus"`
	// Wrapper is the app that launched the binary (spec 2026-12-09-02),
	// absent when the binary runs on its own.
	Wrapper *AgentWrapper `json:"wrapper,omitempty"`
}

// AgentWrapper is the app wrapping an agent's binary, and its version.
type AgentWrapper struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// systemOf builds the API view of a worker's system column; nil when the
// agent never reported it.
func systemOf(worker *models.Worker) *AgentSystem {
	if worker.AgentSystem == nil || *worker.AgentSystem == (models.AgentSystem{}) {
		return nil
	}

	stored := worker.AgentSystem

	system := &AgentSystem{
		OS: stored.OS, Arch: stored.Arch, Kernel: stored.Kernel, OSName: stored.OSName, CPUs: stored.CPUs,
	}

	if stored.Wrapper.Name != "" {
		system.Wrapper = &AgentWrapper{Name: stored.Wrapper.Name, Version: stored.Wrapper.Version}
	}

	return system
}

// agentVersions resolves each agent's self-reported build version
// (workers.version) keyed by agent UID, via the deterministic worker slug
// (agentcrypto.WorkerSlug) every enrolled agent's worker row uses — the
// single source of truth (spec 2026-08-19-07 prefers this over a
// denormalized agents.version). Fetches the full worker set ONCE per call
// rather than one lookup per agent, which would turn a fleet-wide listing
// into an N+1 query pattern.
//
// A missing worker row (should not happen — ensureWorkerRow runs at every
// enroll and reconnect) resolves to nil, i.e. unknown, rather than an error:
// version is advisory-only and must never make the agent list itself fail.
func (s *Service) agentVersions(ctx context.Context, rows []*models.Agent) (map[string]agentVersion, error) {
	if len(rows) == 0 {
		return nil, nil //nolint:nilnil // empty input, empty (nil) map is the natural answer
	}

	allWorkers, err := s.db.ListWorkers(ctx)
	if err != nil {
		return nil, err
	}

	bySlug := make(map[string]*models.Worker, len(allWorkers))
	for _, worker := range allWorkers {
		bySlug[worker.Slug] = worker
	}

	asked, err := s.upgradeTargets(ctx)
	if err != nil {
		return nil, err
	}

	versions := make(map[string]agentVersion, len(rows))

	for _, row := range rows {
		if worker, ok := bySlug[agentcrypto.WorkerSlug(row.UID)]; ok {
			target, wasAsked := asked[row.UID]
			versions[row.UID] = agentVersion{
				version:        worker.Version,
				pinned:         worker.VersionPinned,
				runtime:        worker.AgentRuntime,
				selfUpdated:    worker.SelfUpdated,
				imageVersion:   worker.ImageVersion,
				system:         systemOf(worker),
				upgradeIgnored: wasAsked && worker.Version != nil && *worker.Version != target,
			}
		}
	}

	return versions, nil
}

// upgradeCandidate is the part of agent_upgrade_candidates (the rolling
// upgrade, agentws) the listing reads.
type upgradeCandidate struct {
	bun.BaseModel `bun:"table:agent_upgrade_candidates"`

	AgentUID      string `bun:"agent_uid"`
	TargetVersion string `bun:"target_version"`
	Attempts      int    `bun:"attempts"`
}

// upgradeTargets maps each agent the rolling upgrade already asked to the
// version it was asked to run.
func (s *Service) upgradeTargets(ctx context.Context) (map[string]string, error) {
	var candidates []upgradeCandidate
	if err := s.db.DB().NewSelect().Model(&candidates).
		Column("agent_uid", "target_version", "attempts").
		Where("attempts > 0").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list upgrade candidates: %w", err)
	}

	targets := make(map[string]string, len(candidates))
	for i := range candidates {
		targets[candidates[i].AgentUID] = candidates[i].TargetVersion
	}

	return targets, nil
}

// ListAllAgents returns every non-deleted agent across all organizations, both
// org and system kind, for the fleet-wide superadmin view. Org agents carry
// their owning org's slug; system agents carry a nil org.
func (s *Service) ListAllAgents(ctx context.Context) (*ListAgentsResponse, error) {
	rows, err := s.db.ListAllAgents(ctx)
	if err != nil {
		return nil, err
	}

	orgs, err := s.db.ListOrganizations(ctx)
	if err != nil {
		return nil, err
	}

	slugByUID := make(map[string]string, len(orgs))
	for _, org := range orgs {
		slugByUID[org.UID] = org.Slug
	}

	versions, err := s.agentVersions(ctx, rows)
	if err != nil {
		return nil, err
	}

	data := make([]AgentResponse, 0, len(rows))
	for _, row := range rows {
		var orgSlug *string
		if row.OrganizationUID != nil {
			if slug, ok := slugByUID[*row.OrganizationUID]; ok {
				orgSlug = &slug
			}
		}

		data = append(data, AgentResponse{
			UID:                 row.UID,
			Name:                row.Name,
			Kind:                row.Kind,
			Org:                 orgSlug,
			Region:              row.Region,
			Fingerprint:         row.Fingerprint,
			Status:              row.Status,
			LastSeenAt:          row.LastSeenAt,
			EnrolledAt:          row.EnrolledAt,
			RevokedAt:           row.RevokedAt,
			Version:             versions[row.UID].version,
			VersionPinned:       versions[row.UID].pinned,
			VersionSupported:    versionSupported(versions[row.UID].version),
			Outdated:            versionOutdated(versions[row.UID].version),
			MinVersion:          agentcrypto.MinAgentVersion,
			Runtime:             versions[row.UID].runtime,
			SelfUpdated:         versions[row.UID].selfUpdated,
			ImageVersion:        versions[row.UID].imageVersion,
			System:              versions[row.UID].system,
			UpgradeIgnored:      versions[row.UID].upgradeIgnored,
			MaxIdleSeconds:      row.MaxIdleSeconds(),
			OfflineAfterSeconds: offlineAfterSeconds(row.MaxIdleSeconds()),
		})
	}

	return &ListAgentsResponse{Data: data}, nil
}

// Worker kinds reported by ListSystemWorkers.
const (
	WorkerKindBuiltin     = "builtin"
	WorkerKindSystemAgent = "system-agent"
	WorkerKindOrgAgent    = "org-agent"
)

// WorkerResponse is one live worker as returned by GET /api/v1/system/workers:
// a built-in (in-process) check worker of a server node, or the worker row of
// a connected agent. The version fields are judged exactly as for agents.
type WorkerResponse struct {
	UID  string `json:"uid"`
	Kind string `json:"kind"`
	// Org is the owning org slug, org agents only.
	Org    *string `json:"org,omitempty"`
	Name   string  `json:"name"`
	Slug   string  `json:"slug"`
	Region string  `json:"region"`
	// Version is null when the worker never reported one.
	Version          *string    `json:"version"`
	VersionPinned    bool       `json:"versionPinned"`
	ImageVersion     *string    `json:"imageVersion,omitempty"`
	VersionSupported bool       `json:"versionSupported"`
	Outdated         bool       `json:"outdated"`
	MinVersion       string     `json:"minVersion"`
	LastSeenAt       *time.Time `json:"lastSeenAt,omitempty"`
	Online           bool       `json:"online"`
	// AgentUID is the agent behind the row, agent kinds only: the dashboard
	// shows agent-only actions on those rows.
	AgentUID *string `json:"agentUid,omitempty"`
	// Runtime, SelfUpdated and System are what an agent reported about itself
	// (null/false on built-in workers).
	Runtime     *string      `json:"runtime"`
	SelfUpdated bool         `json:"selfUpdated"`
	System      *AgentSystem `json:"system"`
}

// ListWorkersResponse wraps the worker list.
type ListWorkersResponse struct {
	Data []WorkerResponse `json:"data"`
}

// ListSystemWorkers returns every worker seen within the liveness window:
// the built-in workers of each server node and the connected agents' workers.
func (s *Service) ListSystemWorkers(ctx context.Context) (*ListWorkersResponse, error) {
	now := time.Now()

	workers, err := regions.LiveWorkers(ctx, s.db, now)
	if err != nil {
		return nil, err
	}

	agentRows, err := s.db.ListAllAgents(ctx)
	if err != nil {
		return nil, err
	}

	orgs, err := s.db.ListOrganizations(ctx)
	if err != nil {
		return nil, err
	}

	slugByUID := make(map[string]string, len(orgs))
	for _, org := range orgs {
		slugByUID[org.UID] = org.Slug
	}

	agentBySlug := make(map[string]*models.Agent, len(agentRows))
	for _, row := range agentRows {
		agentBySlug[agentcrypto.WorkerSlug(row.UID)] = row
	}

	data := make([]WorkerResponse, 0, len(workers))

	for _, worker := range workers {
		data = append(data, workerRow(worker, agentBySlug[worker.Slug], slugByUID, now))
	}

	slices.SortStableFunc(data, func(left, right WorkerResponse) int {
		return cmp.Or(
			cmp.Compare(left.Kind, right.Kind),
			cmp.Compare(left.Region, right.Region),
			cmp.Compare(left.Name, right.Name),
		)
	})

	return &ListWorkersResponse{Data: data}, nil
}

// workerRow builds a worker's row; agent is the agent behind it, nil for a
// built-in worker.
func workerRow(
	worker *models.Worker, agent *models.Agent, slugByUID map[string]string, now time.Time,
) WorkerResponse {
	item := WorkerResponse{
		UID:              worker.UID,
		Kind:             WorkerKindBuiltin,
		Name:             worker.Name,
		Slug:             worker.Slug,
		Version:          worker.Version,
		VersionPinned:    worker.VersionPinned,
		ImageVersion:     worker.ImageVersion,
		VersionSupported: versionSupported(worker.Version),
		Outdated:         versionOutdated(worker.Version),
		MinVersion:       agentcrypto.MinAgentVersion,
		LastSeenAt:       worker.LastActiveAt,
		Online:           regions.IsWorkerLive(worker, now),
		Runtime:          worker.AgentRuntime,
		SelfUpdated:      worker.SelfUpdated,
		System:           systemOf(worker),
	}

	if worker.Region != nil {
		item.Region = *worker.Region
	}

	if agent != nil {
		agentUID := agent.UID
		item.AgentUID = &agentUID
		item.Name = agent.Name
		item.Region = agent.Region
		item.Kind = WorkerKindOrgAgent

		if agent.Kind == models.AgentKindSystem {
			item.Kind = WorkerKindSystemAgent
		}

		if agent.OrganizationUID != nil {
			if slug, found := slugByUID[*agent.OrganizationUID]; found {
				item.Org = &slug
			}
		}
	}

	return item
}

// RevokeAgent revokes an agent. A revoked agent can no longer authenticate (any
// live connection is closed on its next frame) and is excluded from future
// credential seals. Mixed-mode checks of its region are re-sealed immediately
// (excluding it); sealed-only checks surface as needs-re-seal. Honest caveat
// for the docs: a revoked agent already saw the credentials sealed to it —
// rotate them.
//
// Called on an agent that is already revoked, it purges the row instead of
// re-revoking it (which would just bump revoked_at forever) — this is the
// admin's way to clear a revoked agent from the list immediately, instead of
// waiting for the agent_gc sweep's two-day retention window (spec
// 2026-08-16-03). A purge never touches ResealRegion: a revoked agent is
// already excluded from seals, so there is nothing left to re-seal.
func (s *Service) RevokeAgent(ctx context.Context, orgSlug, uid string) error {
	org, err := s.resolveOrg(ctx, orgSlug)
	if err != nil {
		return err
	}

	// OrgUID() is "" for a platform-operated (system) agent, which therefore
	// never matches: system agents are not org-admin material and are managed
	// only by the platform (seeded tokens + the agent_gc job).
	agent, err := s.db.GetAgent(ctx, uid)
	if err != nil || agent.OrgUID() != org.UID {
		return fmt.Errorf("%w: %s", ErrAgentNotFound, uid)
	}

	if agent.Status == models.AgentStatusRevoked {
		if purgeErr := s.db.PurgeAgent(ctx, uid); purgeErr != nil {
			return purgeErr
		}

		s.recordAgentKeyRevoked(ctx, org.UID, agent, "purged")

		return nil
	}

	if err := s.db.RevokeAgent(ctx, org.UID, uid); err != nil {
		return err
	}

	s.recordAgentKeyRevoked(ctx, org.UID, agent, "revoked")

	s.ResealRegion(ctx, org.UID, agent.Region)

	// The last classic agent leaving may let the region switch.
	if s.regionSwitch != nil {
		if switchErr := s.regionSwitch.EvaluateRegion(ctx, org.UID, agent.Region); switchErr != nil {
			slog.WarnContext(ctx, "Could not evaluate the region's switch to hybrid sealing keys",
				"region", agent.Region, "error", switchErr)
		}
	}

	return nil
}

// recordAgentKeyRevoked writes the auth.token_revoked event for an agent key.
// An enrolled agent holds a long-lived key pair that decrypts this org's check
// credentials, so its revocation is a credential event, not mere inventory.
func (s *Service) recordAgentKeyRevoked(
	ctx context.Context, orgUID string, agent *models.Agent, action string,
) {
	audit.Record(ctx, s.db, orgUID, models.EventTypeAuthTokenRevoked,
		audit.Target{Type: "agent_key", UID: agent.UID, Name: agent.Name},
		models.JSONMap{
			auditKeyTokenKind: "agent_key",
			"region":          agent.Region,
			"action":          action,
		})
}

// ResealRegion re-seals the region's mixed-mode checks (those the server can
// still decrypt via the org DEK) to the region's CURRENT active agent set.
// Called after agent membership changes: a new enrollment (so the fresh agent
// can decrypt existing credentials without re-entry) and a revocation (so the
// revoked key is dropped from future blobs). Sealed-only checks cannot be
// re-sealed server-side — they surface as needs-re-seal until the credentials
// are re-saved. Best-effort by design: a partial failure is logged, never
// blocks the membership change itself.
func (s *Service) ResealRegion(ctx context.Context, orgUID, region string) {
	if !s.creds.Enabled() {
		return // no org DEK — nothing mixed-mode to decrypt
	}

	checks, _, err := s.db.ListChecks(ctx, orgUID, &models.ListChecksFilter{})
	if err != nil {
		slog.WarnContext(ctx, "reseal: failed to list checks", "error", err, "region", region)

		return
	}

	for _, check := range checks {
		if !regionTargeted(check.Regions, region) {
			continue
		}

		// Only mixed-mode rows are re-sealable: the server needs the v1
		// envelope to recover the plaintext.
		if check.ConfigPrivate == nil || *check.ConfigPrivate == "" {
			continue
		}

		s.resealCheck(ctx, check)
	}
}

// resealCheck re-seals one mixed-mode check to the current active agents of
// ALL its private regions, updating the check row and its job rows.
func (s *Service) resealCheck(ctx context.Context, check *models.Check) {
	private, err := s.creds.DecryptForOrg(ctx, check.OrganizationUID, *check.ConfigPrivate)
	if err != nil {
		slog.WarnContext(ctx, "reseal: cannot decrypt check", "checkUid", check.UID, "error", err)

		return
	}

	found, err := sealing.RecipientsForRegions(ctx, s.db, check.OrganizationUID, filterPrivate(check.Regions))
	if err != nil {
		slog.WarnContext(ctx, "reseal: cannot list recipients", "checkUid", check.UID, "error", err)

		return
	}

	recipients := sealing.RecipientKeys(found)

	update := &models.CheckUpdate{}

	if len(recipients) == 0 {
		// No active agents left — drop the sealed blob entirely (nothing can
		// decrypt it, and keeping stale recipients around is pure liability).
		update.ClearConfigSealed = true
	} else {
		sealed, sealErr := credentials.SealForRecipients(recipients, private)
		if sealErr != nil {
			slog.WarnContext(ctx, "reseal: sealing failed", "checkUid", check.UID, "error", sealErr)

			return
		}

		update.ConfigSealed = &sealed
	}

	if err := s.db.UpdateCheck(ctx, check.UID, update); err != nil {
		slog.WarnContext(ctx, "reseal: check update failed", "checkUid", check.UID, "error", err)

		return
	}

	// Keep the dispatch rows in step immediately (reconcile would otherwise
	// only sync them on the next check write).
	if _, err := s.db.DB().NewUpdate().
		Model((*models.CheckJob)(nil)).
		Set("config_sealed = ?", update.ConfigSealed).
		Set("updated_at = ?", time.Now()).
		Where("check_uid = ?", check.UID).
		Exec(ctx); err != nil {
		slog.WarnContext(ctx, "reseal: job sync failed", "checkUid", check.UID, "error", err)
	}
}

// regionTargeted reports whether a region set contains the given region.
func regionTargeted(regionSlugs []string, region string) bool {
	for _, r := range regionSlugs {
		if r == region {
			return true
		}
	}

	return false
}

// filterPrivate returns the private regions of a region list.
func filterPrivate(regionList []string) []string {
	out := make([]string, 0, len(regionList))
	for _, region := range regionList {
		if regions.IsPrivateRegion(region) {
			out = append(out, region)
		}
	}

	return out
}

// versionSupported is agents.VersionSupported for a possibly-unreported version.
func versionSupported(version *string) bool {
	return version == nil || agentcrypto.VersionSupported(*version)
}

// versionOutdated is agents.AgentOutdated for a possibly-unreported version: a
// version never reported counts as outdated.
func versionOutdated(version *string) bool {
	if version == nil {
		return agentcrypto.AgentOutdated("")
	}

	return agentcrypto.AgentOutdated(*version)
}

// sealingKindRow fills the hybrid key fields of a private region row (issue
// #1177 part C).
func sealingKindRow(
	row *PrivateRegionResponse, key *sealing.RegionKey, active []*models.Agent, windows map[string]sealing.RegionWindow,
) {
	if key != nil {
		row.RegionKeyClassic = models.IsClassicSealingKey(key.Recipient)
		row.SealingKind = string(credentials.KindHybrid)

		if row.RegionKeyClassic {
			row.SealingKind = string(credentials.KindClassic)
		}

		return
	}

	row.SealingKind = string(sealing.PerAgentRegionKind(active))

	if window, open := windows[row.Region]; open && row.SealingKind == string(credentials.KindClassic) {
		started := window.StartedAt
		switchAt := started.Add(sealing.SwitchWindow)
		row.SwitchWindowStartedAt = &started
		row.SwitchAt = &switchAt
	}
}

// hybridKeyState fills the hybrid key fields of an agent row.
func hybridKeyState(out *AgentResponse, row *models.Agent, windows map[string]sealing.RegionWindow) {
	if row.Status != models.AgentStatusActive {
		return
	}

	out.SealingKeyUpdateNeeded = row.SealingKeyUpdateNeeded() && !out.CanRotateKey
	out.SealingOutOfSync = row.Can(models.CapabilityStoredCredentials) &&
		row.SealingPublicKey == "" && row.NextSealingKey() == ""

	if next := row.NextSealingKey(); next != "" {
		out.NextRecipientFingerprint = credentials.RecipientFingerprint(next)

		if window, open := windows[row.Region]; open {
			switchAt := window.StartedAt.Add(sealing.SwitchWindow)
			out.SealingSwitchAt = &switchAt
		}
	}
}

// offlineAfterSeconds is the liveness window of an agent with this idle
// window, in seconds.
func offlineAfterSeconds(maxIdleSeconds *int) int {
	return int(regions.LivenessWindow(maxIdleSeconds) / time.Second)
}

// onlineAgents counts the agents seen within their liveness window.
func onlineAgents(active []*models.Agent, now time.Time) int {
	online := 0

	for _, agent := range active {
		if regions.IsAgentLive(agent.Status, agent.LastSeenAt, agent.MaxIdleSeconds(), now) {
			online++
		}
	}

	return online
}
