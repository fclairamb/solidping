// Package integrations provides HTTP handlers for integration management
// (Slack, Discord, webhook, email, etc.). The legacy `integration_connections`
// table backs this domain — see spec 2026-05-07-03 for the rename rationale.
package integrations

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/activation"
	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/integrations/discord"
	"github.com/fclairamb/solidping/server/internal/integrations/freebox"
	integrationk8s "github.com/fclairamb/solidping/server/internal/integrations/kubernetes"
	"github.com/fclairamb/solidping/server/internal/integrations/smsfactor"
	"github.com/fclairamb/solidping/server/internal/integrations/twilio"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/webpush"
)

var (
	// ErrOrganizationNotFound is returned when an organization is not found.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrConnectionNotFound is returned when a connection is not found.
	ErrConnectionNotFound = errors.New("connection not found")
	// ErrIntegrationInUse is returned when deleting an MQTT integration that
	// mqtt checks take their broker from (issue #1410): they would all fail
	// on their next run, so the API answers 409 and names them.
	ErrIntegrationInUse = errors.New("integration is used by checks")
	// ErrIntegrationTypeDisabled is returned when the integrations.enabled /
	// integrations.disabled policy forbids the connection type.
	ErrIntegrationTypeDisabled = errors.New("integration type is disabled on this deployment")

	// ErrInvalidConnectionType is returned when an invalid connection type is provided.
	ErrInvalidConnectionType = errors.New("invalid connection type")
	// ErrFreeboxPairingFailed is returned when the Freebox pairing flow
	// fails (transport error, denial, timeout). The wrapped error keeps
	// the underlying cause so the handler can surface a useful message.
	ErrFreeboxPairingFailed = errors.New("freebox pairing failed")
	// ErrFreeboxNotPairing is returned when a status-poll is requested
	// against a channel that isn't currently in the pairing state.
	ErrFreeboxNotPairing = errors.New("freebox channel is not in pairing state")
	// ErrFreeboxTypeMismatch is returned when a pairing endpoint targets
	// a non-Freebox channel.
	ErrFreeboxTypeMismatch = errors.New("channel is not a freebox connection")
	// ErrSlackManualCreate is returned when a Slack channel is created via the
	// manual create endpoint. Slack channels can only originate from the OAuth
	// install flow (which writes the bot token); a manually-created stub has no
	// token and is permanently broken.
	ErrSlackManualCreate = errors.New("slack channels are added by installing the Slack app")
	// ErrMSTeamsBotManualCreate is returned when a msteams-bot channel is
	// created through the generic API. Like Slack, this type carries a
	// provider-side identity that must be PROVEN, not asserted: its tenant_id
	// decides whose Teams conversations the connection receives, so allowing
	// a caller to supply one would let any org claim any Microsoft 365
	// tenant. Creation goes through
	// POST /orgs/:org/integrations/msteams/link-code, which issues a
	// one-time code that must be redeemed from inside the tenant itself.
	ErrMSTeamsBotManualCreate = errors.New(
		"microsoft teams bot channels are added with a link code, not created directly")
	// ErrMSTeamsBotUnknownDestination is returned when a destination
	// selection names a conversation the bot was never added to. The
	// conversation id is not proof of access — see
	// models.MSTeamsBotSettings.HasDestination.
	ErrMSTeamsBotUnknownDestination = errors.New(
		"the selected Microsoft Teams channel is not one this bot has been added to")
	// ErrNotWebhookChannel is returned when a webhook-only operation
	// (rotate-secret) targets a channel of a different type.
	ErrNotWebhookChannel = errors.New("channel is not a webhook connection")
	// ErrIntegrationNotNotifiable is returned when a test-notification is
	// requested for an integration whose type cannot send notifications
	// (e.g. a data source like Freebox).
	ErrIntegrationNotNotifiable = errors.New("integration type cannot send notifications")
	// ErrInvalidSettings is returned when a connection's type-specific settings
	// fail validation (e.g. a malformed Twilio account SID or phone number).
	ErrInvalidSettings = errors.New("invalid connection settings")
)

// Signing-secret lifecycle constants (Standard Webhooks). The secret format
// itself (`whsec_` + standard padded base64) lives in the notifications
// package (GenerateWebhookSecret / DecodeWebhookSecret). Keys mirror the
// names used by the WebhookSender so the public/private split stays consistent.
const (
	webhookRotationGrace             = 24 * time.Hour
	settingsKeySigningSecret         = "signingSecret"
	settingsKeySigningSecretPrevious = "signingSecretPrevious"
	settingsKeySigningSecretExpiry   = "signingSecretPreviousExpiry"

	// A user-supplied signing secret must carry between 24 and 64 key bytes,
	// the size range the Standard Webhooks specification recommends. Enforced
	// on input only: a stored legacy value of any length keeps signing.
	minSuppliedWebhookSecretBytes = 24
	maxSuppliedWebhookSecretBytes = 64
)

// ensureWebhookCreateSecret returns a settings map guaranteed to contain a
// signing secret, generating one when absent. A supplied secret is validated
// and stored in canonical (standard base64) form. Extracted from
// CreateIntegration to keep that function below the cyclomatic-complexity
// threshold.
func ensureWebhookCreateSecret(settings map[string]any) (map[string]any, error) {
	if settings == nil {
		settings = map[string]any{}
	}

	if err := canonicalizeSuppliedWebhookSecrets(settings, nil); err != nil {
		return nil, err
	}

	if existing, ok := settings[settingsKeySigningSecret].(string); ok && existing != "" {
		return settings, nil
	}

	secret, err := notifications.GenerateWebhookSecret()
	if err != nil {
		return nil, err
	}

	settings[settingsKeySigningSecret] = secret

	return settings, nil
}

// canonicalizeSuppliedWebhookSecrets validates every non-empty signing secret
// carried by a create or PATCH request and rewrites it, in place, to its
// canonical `whsec_` + standard padded base64 spelling. A nil or empty value is
// left alone (on PATCH it means "clear"). Undecodable or out-of-range input
// returns ErrInvalidSettings rather than a channel that fails at first delivery.
//
// stored holds the channel's current (decrypted) settings on PATCH, nil on
// create. A value that is the stored key echoed back (the dashboard sends the
// whole settings map it was shown) is not re-validated: a legacy secret of any
// length must survive an unrelated save.
func canonicalizeSuppliedWebhookSecrets(settings, stored map[string]any) error {
	for _, key := range []string{settingsKeySigningSecret, settingsKeySigningSecretPrevious} {
		raw, present := settings[key]
		if !present || raw == nil {
			continue
		}

		value, isString := raw.(string)
		if !isString {
			return fmt.Errorf("%w: %s must be a string", ErrInvalidSettings, key)
		}

		if value == "" {
			continue
		}

		storedValue, _ := stored[key].(string)
		if storedValue != "" && value == storedValue {
			continue
		}

		keyBytes, err := notifications.DecodeWebhookSecret(value)
		if err != nil {
			return fmt.Errorf("%w: %s is not a valid whsec_ base64 secret", ErrInvalidSettings, key)
		}

		if !sameWebhookKey(storedValue, keyBytes) &&
			(len(keyBytes) < minSuppliedWebhookSecretBytes || len(keyBytes) > maxSuppliedWebhookSecretBytes) {
			return fmt.Errorf("%w: %s must decode to %d to %d bytes", ErrInvalidSettings, key,
				minSuppliedWebhookSecretBytes, maxSuppliedWebhookSecretBytes)
		}

		canonical, err := notifications.CanonicalWebhookSecret(value)
		if err != nil {
			return fmt.Errorf("%w: %s is not a valid whsec_ base64 secret", ErrInvalidSettings, key)
		}

		settings[key] = canonical
	}

	return nil
}

// sameWebhookKey reports whether stored decodes to exactly keyBytes.
func sameWebhookKey(stored string, keyBytes []byte) bool {
	if stored == "" {
		return false
	}

	storedBytes, err := notifications.DecodeWebhookSecret(stored)

	return err == nil && bytes.Equal(storedBytes, keyBytes)
}

// Service provides business logic for connection management.
type Service struct {
	db db.Service
	// agentRemover deletes the agent user and tokens of a deleted AI agent
	// (A2A) integration (spec 2026-12-11-12). Nil in unit tests.
	agentRemover AgentRemover
	// creds is always non-nil — its .Enabled() reports whether a master
	// key is configured. Used to encrypt secret fields in Settings.
	creds credentials.Service
	// registry and appConfig are used by TestIntegration to build the same
	// JobContext the notification job runner uses, so senders that depend on
	// shared services (email, web push) work from the test path too. They may
	// be nil in unit tests that only exercise sender types which ignore the
	// JobContext (webhook, discord, …).
	registry  *services.Registry
	appConfig *config.Config
	// slackIdentityClient builds the Slack lookup client used by the member
	// identity auto-match. Per-instance seam (see SetSlackIdentityClient) so
	// parallel tests never race on a shared package-level override.
	slackIdentityClient SlackIdentityClientFactory
	// freeboxAllowedTestBaseURLs is a Go-level construction seam — see
	// AllowFreeboxTestBaseURL — never reachable from an HTTP request body. A
	// baseUrl exactly matching an entry here skips freebox.ValidateBaseURL
	// (which would otherwise correctly reject it: an httptest.Server binds a
	// loopback address, and no real Freebox lives there); every other value
	// is still held to the real contract. Production traffic never populates
	// this map.
	freeboxAllowedTestBaseURLs map[string]bool
}

// NewService creates a new connections service. registry and cfg may be nil
// when test-notification dispatch is not required (e.g. unit tests).
func NewService(
	dbService db.Service,
	creds credentials.Service,
	registry *services.Registry,
	cfg *config.Config,
) *Service {
	return &Service{
		db:        dbService,
		creds:     creds,
		registry:  registry,
		appConfig: cfg,
	}
}

// IntegrationResponse represents a connection in API responses.
type IntegrationResponse struct {
	UID  string `json:"uid"`
	Type string `json:"type"`
	Name string `json:"name"`
	// Slug is the optional per-org-unique manifest key set by `sp apply`;
	// ManagedBy names the manifest that owns the channel.
	Slug      *string        `json:"slug,omitempty"`
	ManagedBy *string        `json:"managedBy,omitempty"`
	Enabled   bool           `json:"enabled"`
	IsDefault bool           `json:"isDefault"`
	Settings  map[string]any `json:"settings,omitempty"`
	// SettingsPrivateKeys lists which top-level Settings keys are stored
	// encrypted (and therefore stripped from the Settings map in the
	// response). Lets the dashboard render placeholder pills like
	// "•••• access_token" without echoing the secret value.
	SettingsPrivateKeys []string  `json:"settingsPrivateKeys,omitempty"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
	// LastDeliveryError is set when the most recent finished notification
	// delivery through this integration failed (cleared by a later success).
	LastDeliveryError *LastDeliveryError `json:"lastDeliveryError,omitempty"`
	// DisabledReason is "server" when the operator's integration policy
	// forbids this connection's type: it stays listed but does not send.
	DisabledReason string `json:"disabledReason,omitempty"`
	// AuditStream is the audit delivery of the integration, when it has one
	// (spec 2026-12-16-02).
	AuditStream *AuditStreamResponse `json:"auditStream,omitempty"`
	// SecretHeaderNames lists the sealed webhook headers by name, sorted;
	// their values are never returned.
	SecretHeaderNames []string `json:"secretHeaderNames,omitempty"`
	// Masked is true when credential settings (a webhook URL, header values,
	// a signing secret) were hidden because the caller is not an org admin:
	// the dashboard then shows them as read-only text (spec 2026-12-18-13).
	Masked bool `json:"masked,omitempty"`
}

// LastDeliveryError describes the latest failed notification delivery of an
// integration, so a channel that silently fails is visible to its owner.
type LastDeliveryError struct {
	At             time.Time `json:"at"`
	EventType      string    `json:"eventType"`
	Error          string    `json:"error"`
	HTTPStatusCode int       `json:"httpStatusCode,omitempty"`
	// Source is what failed: "notification" (an incident notification) or
	// "audit_stream" (the audit stream of the integration).
	Source string `json:"source"`
}

// ListConnectionsResponse represents the response for listing connections.
type ListConnectionsResponse struct {
	Data []*IntegrationResponse `json:"data"`
}

// CreateIntegrationRequest represents the request to create a connection.
type CreateIntegrationRequest struct {
	// Slug is optional; ManagedBy is set by `sp apply` only (never decoded).
	Slug      *string        `json:"slug,omitempty"`
	ManagedBy *string        `json:"-"`
	Type      string         `json:"type"`
	Name      string         `json:"name"`
	Enabled   *bool          `json:"enabled,omitempty"`
	IsDefault *bool          `json:"isDefault,omitempty"`
	Settings  map[string]any `json:"settings,omitempty"`
	// AuditStream enables the audit stream of the integration.
	AuditStream *AuditStreamRequest `json:"auditStream,omitempty"`
}

// UpdateIntegrationRequest represents the request to update a connection.
type UpdateIntegrationRequest struct {
	Slug      *string        `json:"slug,omitempty"`
	ManagedBy *string        `json:"-"`
	Name      *string        `json:"name,omitempty"`
	Enabled   *bool          `json:"enabled,omitempty"`
	IsDefault *bool          `json:"isDefault,omitempty"`
	Settings  map[string]any `json:"settings,omitempty"`
	// AuditStream changes the audit stream; omitted leaves it untouched.
	AuditStream *AuditStreamRequest `json:"auditStream,omitempty"`
}

// toResponse converts a model to a response. The Settings map is the
// already-public side: secret keys live in SettingsPrivate (encrypted) and
// are exposed only as names via SettingsPrivateKeys so the dashboard can
// show placeholder pills.
func toResponse(conn *models.Integration, includeSettings bool) *IntegrationResponse {
	resp := &IntegrationResponse{
		UID:       conn.UID,
		Type:      string(conn.Type),
		Name:      conn.Name,
		Slug:      conn.Slug,
		ManagedBy: conn.ManagedBy,
		Enabled:   conn.Enabled,
		IsDefault: conn.IsDefault,
		CreatedAt: conn.CreatedAt,
		UpdatedAt: conn.UpdatedAt,
	}

	secretSet := map[string]struct{}{}
	for _, k := range credentials.ConnectionSecretFields(conn.Type) {
		secretSet[k] = struct{}{}
	}

	// Defense-in-depth: track any declared-secret key that was (wrongly) found
	// in the public settings so it is redacted AND advertised, even for a
	// not-yet-migrated row whose storage split never ran.
	advertised := map[string]struct{}{}

	if includeSettings && conn.Settings != nil {
		settings := make(map[string]any, len(conn.Settings))
		for key, value := range conn.Settings {
			if _, isSecret := secretSet[key]; isSecret {
				advertised[key] = struct{}{}

				continue
			}
			settings[key] = value
		}
		resp.Settings = settings
	}

	if conn.SettingsPrivateKeys != nil && *conn.SettingsPrivateKeys != "" {
		var keys []string
		if err := json.Unmarshal([]byte(*conn.SettingsPrivateKeys), &keys); err == nil {
			for _, k := range keys {
				advertised[k] = struct{}{}
			}
		}
	}

	if len(advertised) > 0 {
		resp.SettingsPrivateKeys = credentials.SortedKeys(mapKeysToAny(advertised))
	}

	return resp
}

// mapKeysToAny adapts a set to the map[string]any that credentials.SortedKeys
// expects — a tiny bridge so the private-key list stays sorted/stable.
func mapKeysToAny(set map[string]struct{}) map[string]any {
	out := make(map[string]any, len(set))
	for k := range set {
		out[k] = struct{}{}
	}

	return out
}

// ListIntegrations returns all connections for an organization.
func (s *Service) ListIntegrations(
	ctx context.Context, orgSlug string, connType *string,
) (*ListConnectionsResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	filter := &models.ListIntegrationsFilter{
		OrganizationUID: org.UID,
	}

	if connType != nil {
		ct := models.ConnectionType(*connType)
		filter.Type = &ct
	}

	connections, err := s.db.ListChannels(ctx, filter)
	if err != nil {
		return nil, err
	}

	streams, err := s.db.ListAuditStreamsByOrganization(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	byIntegration := make(map[string]*models.AuditStream, len(streams))
	for _, stream := range streams {
		if stream.IntegrationUID != nil {
			byIntegration[*stream.IntegrationUID] = stream
		}
	}

	response := &ListConnectionsResponse{
		Data: make([]*IntegrationResponse, 0, len(connections)),
	}

	for _, conn := range connections {
		item := toResponse(conn, false)
		s.decorate(ctx, item, conn, byIntegration[conn.UID], false)
		if !s.appConfig.IntegrationTypeAllowed(string(conn.Type)) {
			item.DisabledReason = "server"
		}

		response.Data = append(response.Data, item)
	}

	return response, nil
}

// GetIntegration returns a connection by UID.
func (s *Service) GetIntegration(
	ctx context.Context, orgSlug, connectionUID string,
) (*IntegrationResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	conn, err := s.db.GetChannel(ctx, connectionUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrConnectionNotFound
		}

		return nil, err
	}

	// Verify the connection belongs to the organization
	if conn.OrganizationUID != org.UID {
		return nil, ErrConnectionNotFound
	}

	resp := toResponse(conn, true)

	stream, err := s.db.GetAuditStreamByIntegration(ctx, conn.UID)
	if err != nil {
		return nil, err
	}

	s.decorate(ctx, resp, conn, stream, true)

	if !s.appConfig.IntegrationTypeAllowed(string(conn.Type)) {
		resp.DisabledReason = "server"
	}

	// Webhook signing secrets are intentionally retrievable (not one-time
	// reveals) so the dashboard can show them. Decrypt and surface them on the
	// response settings for webhook channels.
	if err := s.decorateSecrets(ctx, conn, resp); err != nil {
		return nil, err
	}

	return resp, nil
}

// decorateSecrets surfaces the webhook signing secrets, and the sealed header
// names of the types that have some, on a response.
func (s *Service) decorateSecrets(ctx context.Context, conn *models.Integration, resp *IntegrationResponse) error {
	switch {
	case conn.Type == models.ConnectionTypeWebhook:
		return s.injectSigningSecrets(ctx, conn, resp)
	case hasSecretHeaders(conn.Type):
		return s.attachSecretHeaderNames(ctx, conn, resp)
	default:
		return nil
	}
}

// injectSigningSecrets decrypts a webhook channel's signing secrets and adds
// them to the response Settings, removing them from SettingsPrivateKeys so the
// dashboard renders the actual value rather than a placeholder pill.
func (s *Service) injectSigningSecrets(
	ctx context.Context, conn *models.Integration, resp *IntegrationResponse,
) error {
	effective, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return err
	}

	if resp.Settings == nil {
		resp.Settings = map[string]any{}
	}

	resp.SecretHeaderNames = secretHeaderNames(effective)

	// Re-encode at read time: the same key bytes in the standard spelling the
	// official Standard Webhooks libraries accept. Storage is not rewritten.
	for _, key := range []string{settingsKeySigningSecret, settingsKeySigningSecretPrevious} {
		storedSecret, ok := effective[key].(string)
		if !ok || storedSecret == "" {
			continue
		}

		canonical, cErr := notifications.CanonicalWebhookSecret(storedSecret)
		if cErr != nil {
			slog.WarnContext(ctx, "webhook signing secret does not decode; returning it unchanged",
				"channel_uid", conn.UID, "key", key)

			canonical = storedSecret
		}

		resp.Settings[key] = canonical
	}

	if len(resp.SettingsPrivateKeys) > 0 {
		filtered := make([]string, 0, len(resp.SettingsPrivateKeys))
		for _, k := range resp.SettingsPrivateKeys {
			if k == settingsKeySigningSecret || k == settingsKeySigningSecretPrevious {
				continue
			}

			filtered = append(filtered, k)
		}

		resp.SettingsPrivateKeys = filtered
	}

	return nil
}

// CreateIntegration creates a new connection.
//
//nolint:gocritic // the request is taken by value by every caller
func (s *Service) CreateIntegration(
	ctx context.Context, orgSlug string, req CreateIntegrationRequest,
) (*IntegrationResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	connType := models.ConnectionType(req.Type)
	if err := s.validateCreate(ctx, connType, &req); err != nil {
		return nil, err
	}

	conn := models.NewIntegration(org.UID, connType, req.Name)
	conn.Slug = req.Slug
	conn.ManagedBy = req.ManagedBy

	if req.Enabled != nil {
		conn.Enabled = *req.Enabled
	}

	if req.IsDefault != nil {
		conn.IsDefault = *req.IsDefault
	}

	settings, prepErr := prepareCreateSettings(connType, req.Settings)
	if prepErr != nil {
		return nil, prepErr
	}

	req.Settings = settings
	req.AuditStream = defaultAuditStream(connType, req.AuditStream)

	if err := s.applySettingsEncryption(ctx, conn, req.Settings); err != nil {
		return nil, err
	}

	if err := s.db.CreateChannel(ctx, conn); err != nil {
		return nil, err
	}

	activation.Emit(ctx, s.db, org.UID,
		models.EventTypeOrgActivationFirstNotificationConfigured,
		activation.SourceAPI, "", models.JSONMap{
			"channel_uid":  conn.UID,
			"channel_name": conn.Name,
			"channel_type": string(conn.Type),
		})

	// Record what KIND of integration was wired up, never its settings — a
	// connection's settings are exactly where the bot tokens, webhook URLs and
	// Twilio auth tokens live.
	audit.Record(ctx, s.db, org.UID, models.EventTypeIntegrationCreated,
		auditTarget(conn), models.JSONMap{
			auditKeyIntegrationType: string(conn.Type),
			"enabled":               conn.Enabled,
		})

	if err := s.applyAuditStream(ctx, conn, req.AuditStream); err != nil {
		return nil, err
	}

	resp := toResponse(conn, true)

	if err := s.attachAuditStream(ctx, conn, resp); err != nil {
		return nil, err
	}

	if err := s.decorateSecrets(ctx, conn, resp); err != nil {
		return nil, err
	}

	return resp, nil
}

// prepareCreateSettings readies the settings of a new integration: a webhook
// always gets a signing secret, so the first delivery is signed without an
// auto-generation round-trip; webhook and otlp-logs secret headers are
// checked; a legacy ntfy accessToken is stored under the canonical
// auth_token key.
func prepareCreateSettings(connType models.ConnectionType, settings models.JSONMap) (models.JSONMap, error) {
	var err error

	switch connType { //nolint:exhaustive // only these types prepare their settings.
	case models.ConnectionTypeWebhook:
		settings, err = prepareWebhookCreateSettings(settings)
	case models.ConnectionTypeOTLPLogs:
		settings, err = prepareOTLPCreateSettings(settings)
	case models.ConnectionTypeWaha:
		normalized, wErr := notifications.NormalizeWahaSettings(settings)
		if wErr != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidSettings, wErr)
		}

		settings = normalized
	default:
	}

	if err != nil {
		return nil, err
	}

	return canonicalizeNtfyToken(connType, settings), nil
}

// validateCreate checks the connection type, its per-type settings, the
// operator policy and the audit stream of a new integration.
func (s *Service) validateCreate(
	ctx context.Context, connType models.ConnectionType, req *CreateIntegrationRequest,
) error {
	if err := validateConnectionType(connType, req.Settings); err != nil {
		return err
	}

	if err := s.checkTypePolicy(connType); err != nil {
		return err
	}

	if err := s.checkCreateTypeConstraints(ctx, connType, req.Settings); err != nil {
		return err
	}

	if err := checkDefaultAllowed(connType, req.IsDefault); err != nil {
		return err
	}

	return validateAuditStreamRequest(connType, req.AuditStream)
}

// prepareWebhookCreateSettings gives a new webhook its signing secret and
// seals its secret headers, rejecting a header named twice.
func prepareWebhookCreateSettings(settings models.JSONMap) (models.JSONMap, error) {
	settings, err := ensureWebhookCreateSecret(settings)
	if err != nil {
		return nil, err
	}

	settings, err = prepareSecretHeaders(settings, nil)
	if err != nil {
		return nil, err
	}

	if settings[notifications.SettingsKeySecretHeaders] == nil {
		delete(settings, notifications.SettingsKeySecretHeaders)
	}

	if err := validateSecretHeaders(models.ConnectionTypeWebhook, settings); err != nil {
		return nil, err
	}

	return settings, nil
}

// attachAuditStream adds the audit stream of a written integration to its
// response, when it has one.
func (s *Service) attachAuditStream(ctx context.Context, conn *models.Integration, resp *IntegrationResponse) error {
	stream, err := s.db.GetAuditStreamByIntegration(ctx, conn.UID)
	if err != nil {
		return err
	}

	if stream != nil {
		resp.AuditStream = s.auditStreamResponse(ctx, conn, stream, false)
	}

	return nil
}

// checkTypePolicy refuses a connection type the operator's integration policy
// forbids (create, update and test; delete and list stay open).
func (s *Service) checkTypePolicy(connType models.ConnectionType) error {
	if s.appConfig.IntegrationTypeAllowed(string(connType)) {
		return nil
	}

	return fmt.Errorf("%w: %s", ErrIntegrationTypeDisabled, connType)
}

// validConnectionTypes is the set of accepted connection types.
//
//nolint:gochecknoglobals // constant lookup set.
var validConnectionTypes = map[models.ConnectionType]bool{
	models.ConnectionTypeSlack:        true,
	models.ConnectionTypeDiscord:      true,
	models.ConnectionTypeWebhook:      true,
	models.ConnectionTypeEmail:        true,
	models.ConnectionTypeGoogleChat:   true,
	models.ConnectionTypeMattermost:   true,
	models.ConnectionTypeMSTeams:      true,
	models.ConnectionTypeMSTeamsBot:   true,
	models.ConnectionTypeSlackWebhook: true,
	models.ConnectionTypeNtfy:         true,
	models.ConnectionTypeGotify:       true,
	models.ConnectionTypeWaha:         true,
	models.ConnectionTypeMQTT:         true,
	models.ConnectionTypeMatrix:       true,
	models.ConnectionTypeZulip:        true,
	models.ConnectionTypePagerduty:    true,
	models.ConnectionTypePushover:     true,
	models.ConnectionTypeFreebox:      true,
	models.ConnectionTypeWebPush:      true,
	models.ConnectionTypeKubernetes:   true,
	models.ConnectionTypeTwilio:       true,
	models.ConnectionTypeSMSFactor:    true,
	models.ConnectionTypeA2A:          true,
	models.ConnectionTypeTelegramBot:  true,
	models.ConnectionTypeOTLPLogs:     true,
	models.ConnectionTypeSyslog:       true,
}

// validateConnectionType checks the type is known and, for types with per-type
// settings invariants (Email, Twilio, SMS Factor, Mattermost), validates those
// too.
func validateConnectionType(connType models.ConnectionType, settings models.JSONMap) error {
	if !validConnectionTypes[connType] {
		return ErrInvalidConnectionType
	}

	if connType == models.ConnectionTypeEmail {
		return validateEmailSettings(settings)
	}

	if connType == models.ConnectionTypeTwilio {
		// A bad SID or non-E.164 number silently no-ops at send time otherwise.
		return validateTwilioSettings(settings)
	}

	if connType == models.ConnectionTypeSMSFactor {
		return validateSMSFactorSettings(settings)
	}

	if connType == models.ConnectionTypeMattermost {
		return validateMattermostSettings(settings)
	}

	if connType == models.ConnectionTypeWaha {
		return validateWahaSettings(settings)
	}

	if connType == models.ConnectionTypeTelegramBot {
		return validateTelegramBotSettings(settings)
	}

	if connType == models.ConnectionTypeOTLPLogs {
		return validateOTLPLogsSettings(settings)
	}

	return nil
}

// checkCreateTypeConstraints enforces the per-type rules that gate whether a
// POST is even allowed to proceed for connType: Slack and Teams-bot channels
// can only originate from their respective provider-driven install flows, and
// a Twilio or SMS Factor connection must have its credentials verified
// against the provider before it is ever persisted.
func (s *Service) checkCreateTypeConstraints(
	ctx context.Context, connType models.ConnectionType, settings models.JSONMap,
) error {
	// A bad or non-public sender URL (webhook/gotify/ntfy/matrix/googlechat/
	// mattermost) must never reach storage — see validateSenderURLSettings.
	// Runs for every type; it is a no-op for types outside
	// senderURLSettingsKey (Slack/Teams-bot bot delivery, Twilio, SMS Factor,
	// PagerDuty, Pushover, …, which POST to a fixed vendor host, never a URL the caller
	// supplies).
	if connType == models.ConnectionTypeWebhook {
		rawURL, _ := settings["url"].(string)
		if err := rejectChatWebhookURL(connType, rawURL); err != nil {
			return err
		}
	}

	if err := s.validateSenderURLSettings(ctx, connType, settings); err != nil {
		return err
	}

	// A Freebox connection created directly through this generic CRUD (rather
	// than via the dedicated pairing flow, e.g. an operator seeding a channel
	// by hand) is subject to the same baseUrl contract as pairing itself —
	// see validateFreeboxSettings.
	if err := s.validateFreeboxSettings(connType, settings); err != nil {
		return err
	}

	// A kubeconfig that would make the server run a command or read a local
	// file, or an in-cluster connection the deployment has not opted into,
	// never reaches storage — see validateKubernetesSettings.
	if err := validateKubernetesSettings(connType, settings); err != nil {
		return err
	}

	switch connType { //nolint:exhaustive // only Slack/Teams-bot/Twilio/SMS Factor have creation-time constraints.
	case models.ConnectionTypeSlack:
		// Slack channels can only be created by the OAuth install flow (which
		// calls s.db.CreateChannel directly and writes the bot token). A
		// manually-created Slack channel has no token and is permanently
		// broken, so reject it here.
		return ErrSlackManualCreate
	case models.ConnectionTypeMSTeamsBot:
		return ErrMSTeamsBotManualCreate
	case models.ConnectionTypeTwilio:
		// A POST always sets the account SID / auth token (both required by
		// validateTwilioSettings above), so creation always verifies them
		// against Twilio before the connection is persisted.
		return s.verifyTwilioOnCreate(ctx, settings)
	case models.ConnectionTypeSMSFactor:
		// The token is required by validateSMSFactorSettings, so creation
		// always verifies it against SMS Factor before persisting.
		return s.verifySMSFactorOnCreate(ctx, settings)
	default:
		return nil
	}
}

// validateKubernetesSettings rejects, for a kubernetes cluster connection, a
// kubeconfig carrying an exec / auth-provider plugin or a local file reference
// (spec 2026-10-16-05: client-go would run the command or read the file on the
// server), and inCluster=true unless the deployment opted in with
// SP_K8S_ALLOW_IN_CLUSTER. BuildRestConfig enforces the same rules again when
// a client is built. A no-op for every other type.
func validateKubernetesSettings(connType models.ConnectionType, settings models.JSONMap) error {
	if connType != models.ConnectionTypeKubernetes {
		return nil
	}

	public, err := models.KubernetesSettingsFromJSONMap(settings)
	if err != nil {
		return fmt.Errorf("%w: invalid kubernetes settings", ErrInvalidSettings)
	}

	if public.InCluster && !integrationk8s.InClusterAllowed() {
		return fmt.Errorf("%w: %w", ErrInvalidSettings, integrationk8s.ErrInClusterDisabled)
	}

	priv := models.KubernetesPrivateSettingsFromMap(settings)
	if priv.Kubeconfig == "" {
		return nil
	}

	if err := integrationk8s.ValidateKubeconfigSafe(priv.Kubeconfig); err != nil {
		if errors.Is(err, integrationk8s.ErrUnsafeKubeconfig) {
			return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
		}

		// Never echo the parser error: it can quote the (secret) kubeconfig.
		return fmt.Errorf("%w: kubeconfig is not valid YAML", ErrInvalidSettings)
	}

	return nil
}

// senderURLSettingsKey names, for each connection type whose sender POSTs to
// a URL the org member configures, which Settings key holds it (spec
// 2026-09-25-20). Slack bot delivery, Telegram, PagerDuty, Pushover,
// Twilio and SMS Factor all POST to a fixed vendor host and are deliberately absent —
// there is no caller-supplied URL to validate.
//
// senderKeyWebhookURL is the settings key shared by the incoming-webhook senders.
const senderKeyWebhookURL = "webhook_url"

//nolint:gochecknoglobals // constant lookup table
var senderURLSettingsKey = map[models.ConnectionType]string{
	models.ConnectionTypeWebhook:      "url",
	models.ConnectionTypeOTLPLogs:     "url",
	models.ConnectionTypeGotify:       "server_url",
	models.ConnectionTypeWaha:         "server_url",
	models.ConnectionTypeNtfy:         notifications.NtfySettingServerURL,
	models.ConnectionTypeMatrix:       "homeserverUrl",
	models.ConnectionTypeGoogleChat:   senderKeyWebhookURL,
	models.ConnectionTypeMattermost:   senderKeyWebhookURL,
	models.ConnectionTypeSlackWebhook: senderKeyWebhookURL,
	// Discord's bot mode posts to a fixed host, but its webhook mode POSTs to
	// the stored webhook_url, which must also be a Discord webhook URL.
	models.ConnectionTypeDiscord: senderKeyWebhookURL,
	// The AI agent's Agent Card URL. The interface URL the card advertises is
	// untrusted and validated again by the sender on every send.
	models.ConnectionTypeA2A: notifications.A2ASettingAgentCardURL,
}

// slackIncomingWebhookHost is the only host a slack-webhook connection may
// post to. It stops the type being used as a generic webhook and catches a
// pasted Workflow-builder or otherwise wrong URL at save time.
const slackIncomingWebhookHost = "hooks.slack.com"

// validateSlackWebhookURL requires a present https://hooks.slack.com/ URL.
// Unlike the other sender types, an empty URL is rejected here: the type has
// no other setting, so a connection without it can never deliver.
func validateSlackWebhookURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%w: webhook_url is required", ErrInvalidSettings)
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Hostname(), slackIncomingWebhookHost) {
		return fmt.Errorf("%w: webhook_url must be a https://%s/ incoming-webhook URL",
			ErrInvalidSettings, slackIncomingWebhookHost)
	}

	return nil
}

// validateSenderURLSettings validates the target URL of a notification sender
// connection at create/update time (spec 2026-09-25-20), so a bad or
// non-public URL never reaches storage — the same check
// notifications.ValidateSenderURL runs again, defensively, inside the sender
// itself right before delivery.
//
// A no-op for any type outside senderURLSettingsKey. ntfy defaults its server
// URL to https://ntfy.sh when the key is absent — that absence is valid, not
// a validation failure — and every listed sender already errors on an empty
// URL at send time, so an empty/missing value here is left for the sender to
// reject, not duplicated as a second error path here.
func (s *Service) validateSenderURLSettings(
	ctx context.Context, connType models.ConnectionType, settings models.JSONMap,
) error {
	// The MQTT broker URL is not an http(s) URL, so it has its own
	// validator (scheme, topic prefix, QoS), under the same egress policy.
	if connType == models.ConnectionTypeMQTT {
		if err := notifications.ValidateMQTTSettings(ctx, s.egressGuard(), settings); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
		}

		return nil
	}

	// Syslog targets a host and a port, not a URL (spec 2026-12-16-06 §1).
	if connType == models.ConnectionTypeSyslog {
		if err := notifications.ValidateSyslogSettings(ctx, s.egressGuard(), settings, time.Now()); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
		}

		return nil
	}

	key, ok := senderURLSettingsKey[connType]
	if !ok {
		return nil
	}

	raw, _ := settings[key].(string)

	// ntfy still reads its pre-2026-10-08-03 key as a fallback, so a URL
	// written there must pass the same egress policy.
	if connType == models.ConnectionTypeNtfy && raw == "" {
		raw, _ = settings[notifications.NtfyLegacySettingServerURL].(string)
	}

	if connType == models.ConnectionTypeSlackWebhook {
		if err := validateSlackWebhookURL(raw); err != nil {
			return err
		}
	}

	// Discord: the webhook URL is optional (a bot-mode integration has none),
	// but a present one must be a Discord channel webhook.
	if connType == models.ConnectionTypeDiscord && strings.TrimSpace(raw) != "" {
		if err := discord.ValidateWebhookURL(raw); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
		}
	}

	if raw == "" {
		return nil
	}

	if err := notifications.ValidateSenderURL(ctx, s.egressGuard(), raw); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
	}

	return nil
}

// egressGuard returns the process's outbound-connection policy for
// notification sender URLs (services.Registry.EgressGuard), or nil — "no
// policy", every syntactically valid http(s) URL passes — when this Service
// was built without a registry, the construction unit tests use
// (NewService(db, creds, nil, nil)).
// baseURL is the configured server.base_url, empty without a config.
func (s *Service) baseURL() string {
	if s.appConfig == nil {
		return ""
	}

	return s.appConfig.Server.BaseURL
}

func (s *Service) egressGuard() *egress.Guard {
	if s.registry == nil {
		return nil
	}

	return s.registry.EgressGuard
}

// validateWahaSettings rejects a WAHA connection whose chat_id or session is
// invalid (the same normalization the sender applies defensively); an empty
// server_url is rejected here too, and its egress policy is checked by
// validateSenderURLSettings.
func validateWahaSettings(settings models.JSONMap) error {
	if _, err := notifications.NormalizeWahaSettings(settings); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
	}

	return nil
}

// validateMattermostSettings rejects a message_format the sender does not
// understand. Without this, a typo saved through the API would only surface as
// a delivery-time config error.
func validateMattermostSettings(settings models.JSONMap) error {
	raw, ok := settings["message_format"]
	if !ok {
		return nil
	}

	format, isString := raw.(string)
	if !isString {
		return fmt.Errorf("%w: message_format must be a string", ErrInvalidSettings)
	}

	switch format {
	case "", notifications.MattermostFormatAttachments, notifications.MattermostFormatBlocks:
		return nil
	default:
		return fmt.Errorf("%w: message_format must be %q or %q",
			ErrInvalidSettings, notifications.MattermostFormatAttachments, notifications.MattermostFormatBlocks)
	}
}

// telegramBotTokenRe matches the @BotFather token shape (<bot-id>:<35ish
// secret chars>). Deliberately permissive on length (≥30) rather than pinning
// the exact current length: Telegram has padded the secret part before, and
// the token is verified for real on the first send.
var telegramBotTokenRe = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]{30,}$`)

// telegramBotChatIDRe matches a destination chat id: a numeric id (negative
// for a group or supergroup), or "@username" of a public channel or group
// (Telegram usernames: 5-32 characters, letters, digits and underscores,
// starting with a letter).
var telegramBotChatIDRe = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)

// validateTelegramBotSettings rejects a telegram-bot connection whose settings
// would only surface as a delivery-time config error otherwise. bot_token is
// the secret (connectionSecretFields encrypts it); chat_id/thread_id/format/
// silent stay public. No create-time Bot API probe: getMe would validate the
// token but not the chat id, and a sendMessage probe spams the destination
// chat — bad credentials surface at send time through the client's typed
// errors. No URL egress check either: the destination is fixed
// api.telegram.org (or the instance proxy override), never user-supplied.
func validateTelegramBotSettings(settings models.JSONMap) error {
	if err := validateTelegramBotCoreSettings(settings); err != nil {
		return err
	}

	if err := validateTelegramBotOptionalSettings(settings); err != nil {
		return err
	}

	return nil
}

// validateTelegramBotCoreSettings checks bot_token and chat_id, the two
// settings the sender cannot run without.
func validateTelegramBotCoreSettings(settings models.JSONMap) error {
	if raw, ok := settings["bot_token"]; ok {
		token, isString := raw.(string)
		if !isString {
			return fmt.Errorf("%w: bot_token must be a string", ErrInvalidSettings)
		}

		if token != "" && !telegramBotTokenRe.MatchString(token) {
			return fmt.Errorf("%w: bot_token must be a Telegram bot token (123456789:AA…)", ErrInvalidSettings)
		}
	}

	if raw, ok := settings["chat_id"]; ok {
		chatID, isString := raw.(string)
		if !isString {
			return fmt.Errorf("%w: chat_id must be a string", ErrInvalidSettings)
		}

		if chatID != "" && !telegramBotChatIDRe.MatchString(chatID) {
			return fmt.Errorf("%w: chat_id must be a numeric chat id, a negative group id, or @channelname", ErrInvalidSettings)
		}
	}

	return nil
}

// validateTelegramBotOptionalSettings checks the optional knobs: thread_id,
// format, silent and show_context. Same convention as validateMattermostSettings: only keys
// that are present are validated — required keys are enforced by the sender at
// send time so a partially-merged update cannot brick an existing connection.
func validateTelegramBotOptionalSettings(settings models.JSONMap) error {
	if raw, ok := settings["thread_id"]; ok {
		threadID, ok := raw.(float64)
		if !ok {
			return fmt.Errorf("%w: thread_id must be a number", ErrInvalidSettings)
		}

		if threadID < 0 || threadID != math.Trunc(threadID) {
			return fmt.Errorf("%w: thread_id must be a non-negative integer", ErrInvalidSettings)
		}
	}

	if raw, ok := settings["format"]; ok {
		format, isString := raw.(string)
		if !isString || (format != "html" && format != "plain" && format != "") {
			return fmt.Errorf("%w: format must be %q or %q", ErrInvalidSettings, "html", "plain")
		}
	}

	for _, key := range []string{"silent", "show_context"} {
		if raw, ok := settings[key]; ok {
			if _, isBool := raw.(bool); !isBool {
				return fmt.Errorf("%w: %s must be a boolean", ErrInvalidSettings, key)
			}
		}
	}

	return nil
}

// validateFreeboxSettings enforces the Freebox baseUrl contract (spec
// 2026-09-25-31) on the effective (post-merge, for updates) settings of a
// Freebox connection. A no-op for every other type, and a no-op when the
// settings carry no baseUrl override — a Freebox connection's zero value
// defaults to freebox.DefaultBaseURL, which is always valid.
func (s *Service) validateFreeboxSettings(connType models.ConnectionType, settings models.JSONMap) error {
	if connType != models.ConnectionTypeFreebox {
		return nil
	}

	raw, _ := settings["baseUrl"].(string)

	return s.validateFreeboxBaseURL(raw)
}

// validateFreeboxBaseURL is the single gate a Freebox baseUrl override passes
// through on every path that can set it — pairing start
// (StartFreeboxPairing) and the generic create/update settings merge
// (validateFreeboxSettings): the URL-contract rules (freebox.ValidateBaseURL)
// always, plus a SaaS-mode restriction that disables the override entirely.
// Reaching the member's own box — and every authenticated call that follows
// pairing — is meant to happen from their own network or a private-location
// agent, never a shared SaaS worker (same reasoning as spec 2026-09-25-22's
// docker gate). appConfig may be nil (unit tests that build the Service
// without one, NewService(db, creds, nil, nil)), in which case the
// deployment-mode restriction is skipped — only the URL contract applies.
func (s *Service) validateFreeboxBaseURL(raw string) error {
	trimmed := strings.TrimSpace(raw)

	if !s.freeboxAllowedTestBaseURLs[trimmed] {
		if err := freebox.ValidateBaseURL(trimmed); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidSettings, err)
		}
	}

	overridden := trimmed != "" && trimmed != freebox.DefaultBaseURL
	if overridden && s.appConfig != nil && s.appConfig.Deployment.Mode == config.DeploymentModeSaaS {
		return fmt.Errorf("%w: the baseUrl override is not available on this deployment", ErrInvalidSettings)
	}

	return nil
}

// AllowFreeboxTestBaseURL registers rawURL as an EXACT baseUrl value this
// Service accepts without going through freebox.ValidateBaseURL's
// private-IP/port contract. It is a Go-level construction seam, never
// reachable from an HTTP request body — the same shape as
// importers.Handler.WithBetterStackBaseURL — that exists only so a test can
// stand up a fresh httptest.Server (a loopback host on a random port, which
// is never where a real Freebox lives and the real contract correctly
// rejects) and let pairing reach it. Every OTHER value — including any other
// loopback or special-range address — is still held to the full contract, so
// this seam cannot be used to smuggle a general bypass. It mutates s in
// place (unlike the Service's other With* constructors) because tests must
// register the URL only after starting the fake server, by which point the
// fixture has already wired this *Service into a Handler/router by pointer.
func (s *Service) AllowFreeboxTestBaseURL(rawURL string) {
	if s.freeboxAllowedTestBaseURLs == nil {
		s.freeboxAllowedTestBaseURLs = map[string]bool{}
	}

	s.freeboxAllowedTestBaseURLs[strings.TrimSpace(rawURL)] = true
}

// validateEmailSettings refuses a recipient list holding an address the mail
// sender cannot parse; it would fail at every send otherwise.
func validateEmailSettings(settings models.JSONMap) error {
	var recipients []string

	switch list := settings["to"].(type) {
	case []any:
		for _, item := range list {
			addr, ok := item.(string)
			if !ok {
				return fmt.Errorf("%w: to entries must be email addresses", ErrInvalidSettings)
			}

			recipients = append(recipients, addr)
		}
	case []string:
		recipients = list
	}

	if _, invalid := email.ValidRecipients(recipients); len(invalid) > 0 {
		return fmt.Errorf("%w: to contains an invalid email address", ErrInvalidSettings)
	}

	return nil
}

// validateTwilioSettings enforces the Twilio connection's settings invariants:
// an AC… account SID, a non-empty auth token, exactly one of from_number /
// messaging_service_sid, and E.164 for every configured number. Called against
// the effective (post-PATCH-merge) settings so a partial update is validated
// as a whole.
func validateTwilioSettings(settings models.JSONMap) error {
	parsed, err := models.TwilioSettingsFromJSONMap(settings)
	if err != nil {
		return fmt.Errorf("%w: malformed twilio settings", ErrInvalidSettings)
	}

	if !twilio.ValidAccountSID(parsed.AccountSID) {
		return fmt.Errorf("%w: account_sid must be a Twilio Account SID (AC…)", ErrInvalidSettings)
	}

	if strings.TrimSpace(parsed.AuthToken) == "" {
		return fmt.Errorf("%w: auth_token is required", ErrInvalidSettings)
	}

	hasFrom := parsed.FromNumber != ""
	hasMSS := parsed.MessagingServiceSID != ""
	if hasFrom == hasMSS {
		return fmt.Errorf("%w: exactly one of from_number or messaging_service_sid is required", ErrInvalidSettings)
	}

	if hasFrom && !twilio.ValidE164(parsed.FromNumber) {
		return fmt.Errorf("%w: from_number must be E.164 (e.g. +15551234567)", ErrInvalidSettings)
	}

	if parsed.VoiceFromNumber != "" && !twilio.ValidE164(parsed.VoiceFromNumber) {
		return fmt.Errorf("%w: voice_from_number must be E.164", ErrInvalidSettings)
	}

	for _, n := range parsed.ToNumbers {
		if !twilio.ValidE164(n) {
			return fmt.Errorf("%w: to_numbers entry %q must be E.164", ErrInvalidSettings, n)
		}
	}

	if !twilio.ValidRegion(parsed.Region) {
		return fmt.Errorf(
			"%w: region must be empty or match ^[a-z]{2}[0-9]+$ (e.g. us1, ie1, au1)", ErrInvalidSettings)
	}

	return nil
}

// verifyTwilioCredentials is the credential-verification seam used before a
// Twilio connection write that sets or changes the account SID, auth token,
// or region. Overridden in tests to avoid a live Twilio call.
//
//nolint:gochecknoglobals // test seam for the outbound Twilio credential check.
var verifyTwilioCredentials = twilio.VerifyCredentials

// verifyTwilioWrite makes one live authenticated call to Twilio, against the
// region resolved from parsed.Region, to confirm the account SID / auth token
// pair actually works before the caller persists the connection. Twilio
// rejecting the credentials and Twilio being unreachable are reported as
// distinct errors so the operator knows which situation they are in — both
// refuse the write.
//
// Skipped entirely in test-run mode (SP_RUNMODE=test): dev-test and the
// Playwright E2E suite create Twilio connections with placeholder
// credentials and no real Twilio account to verify against, and there is no
// way to intercept this server-side HTTP call from a browser-driven test.
// Production (RunMode == "") always verifies.
func (s *Service) verifyTwilioWrite(ctx context.Context, parsed *models.TwilioSettings) error {
	if s.appConfig != nil && s.appConfig.RunMode == "test" {
		return nil
	}

	region := parsed.Region
	if region == "" {
		region = "us1"
	}

	baseURL := twilio.BaseURLForRegion(parsed.Region)

	err := verifyTwilioCredentials(ctx, parsed.AccountSID, parsed.AuthToken, baseURL)
	if err == nil {
		return nil
	}

	if errors.Is(err, twilio.ErrCredentialsRejected) {
		return fmt.Errorf(
			"%w: Twilio rejected these credentials for region %s — "+
				"account SID and auth token are region-scoped, check you copied them from the %s account",
			ErrInvalidSettings, region, region)
	}

	return fmt.Errorf(
		"%w: could not verify Twilio credentials for region %s "+
			"(Twilio was unreachable, timed out, or returned an error) — the connection was not saved",
		ErrInvalidSettings, region)
}

// verifyTwilioOnCreate parses the create-request settings and verifies them
// against Twilio before the caller persists the new connection.
func (s *Service) verifyTwilioOnCreate(ctx context.Context, settings models.JSONMap) error {
	parsed, err := models.TwilioSettingsFromJSONMap(settings)
	if err != nil {
		return fmt.Errorf("%w: malformed twilio settings", ErrInvalidSettings)
	}

	return s.verifyTwilioWrite(ctx, parsed)
}

// verifyTwilioOnUpdate validates the merged (post-PATCH) Twilio settings and,
// only when the merge actually changes the account SID, auth token, or
// region relative to what's currently stored, re-verifies them against
// Twilio before the caller persists the update.
//
// Comparing resolved *values* (not raw request key presence) is deliberate:
// non-secret settings fields use PATCH's wholesale-replace semantics (see
// credentials.MergePatch) — a caller resending the same account_sid
// alongside a changed from_number would otherwise look like it "touched"
// account_sid even though nothing about the credentials changed.
func (s *Service) verifyTwilioOnUpdate(ctx context.Context, existing, merged map[string]any) error {
	if vErr := validateTwilioSettings(models.JSONMap(merged)); vErr != nil {
		return vErr
	}

	before, err := models.TwilioSettingsFromJSONMap(models.JSONMap(existing))
	if err != nil {
		return fmt.Errorf("%w: malformed twilio settings", ErrInvalidSettings)
	}

	after, err := models.TwilioSettingsFromJSONMap(models.JSONMap(merged))
	if err != nil {
		return fmt.Errorf("%w: malformed twilio settings", ErrInvalidSettings)
	}

	if before.AccountSID == after.AccountSID && before.AuthToken == after.AuthToken && before.Region == after.Region {
		return nil
	}

	return s.verifyTwilioWrite(ctx, after)
}

// validateSMSFactorSettings enforces the SMS Factor connection's settings
// invariants: a non-empty API token, an optional sender of 1-11 letters,
// digits or spaces, and E.164 for every shared recipient. Called against the
// effective (post-PATCH-merge) settings on update.
func validateSMSFactorSettings(settings models.JSONMap) error {
	parsed, err := models.SMSFactorSettingsFromJSONMap(settings)
	if err != nil {
		return fmt.Errorf("%w: malformed smsfactor settings", ErrInvalidSettings)
	}

	if strings.TrimSpace(parsed.Token) == "" {
		return fmt.Errorf("%w: token is required", ErrInvalidSettings)
	}

	if sender := strings.TrimSpace(parsed.Sender); sender != "" && !smsfactor.ValidSender(sender) {
		return fmt.Errorf("%w: sender must be 1-%d letters, digits or spaces",
			ErrInvalidSettings, smsfactor.MaxSenderLength)
	}

	for _, n := range parsed.ToNumbers {
		if !twilio.ValidE164(n) {
			return fmt.Errorf("%w: to_numbers entry %q must be E.164", ErrInvalidSettings, n)
		}
	}

	return nil
}

// verifySMSFactorCredentials is the token-verification seam used before an
// SMS Factor connection write that sets or changes the API token. Overridden
// in tests to avoid a live SMS Factor call.
//
//nolint:gochecknoglobals // test seam for the outbound SMS Factor token check.
var verifySMSFactorCredentials = func(ctx context.Context, token string) error {
	return smsfactor.NewClient(token).VerifyToken(ctx)
}

// verifySMSFactorWrite makes one live authenticated call to SMS Factor
// (GET /credits) to confirm the token works before the caller persists the
// connection. Skipped in test-run mode for the same reason as
// verifyTwilioWrite: dev-test and the Playwright suite use placeholder tokens.
func (s *Service) verifySMSFactorWrite(ctx context.Context, parsed *models.SMSFactorSettings) error {
	if s.appConfig != nil && s.appConfig.RunMode == "test" {
		return nil
	}

	err := verifySMSFactorCredentials(ctx, parsed.Token)
	if err == nil {
		return nil
	}

	if errors.Is(err, smsfactor.ErrTokenRejected) {
		return fmt.Errorf("%w: SMS Factor rejected this API token", ErrInvalidSettings)
	}

	return fmt.Errorf(
		"%w: could not verify the SMS Factor API token "+
			"(SMS Factor was unreachable, timed out, or returned an error) — the connection was not saved",
		ErrInvalidSettings)
}

// verifySMSFactorOnCreate parses the create-request settings and verifies the
// token against SMS Factor before the caller persists the new connection.
func (s *Service) verifySMSFactorOnCreate(ctx context.Context, settings models.JSONMap) error {
	parsed, err := models.SMSFactorSettingsFromJSONMap(settings)
	if err != nil {
		return fmt.Errorf("%w: malformed smsfactor settings", ErrInvalidSettings)
	}

	return s.verifySMSFactorWrite(ctx, parsed)
}

// verifySMSFactorOnUpdate validates the merged (post-PATCH) settings and
// re-verifies the token only when the merge changes it.
func (s *Service) verifySMSFactorOnUpdate(ctx context.Context, existing, merged map[string]any) error {
	if vErr := validateSMSFactorSettings(models.JSONMap(merged)); vErr != nil {
		return vErr
	}

	before, err := models.SMSFactorSettingsFromJSONMap(models.JSONMap(existing))
	if err != nil {
		return fmt.Errorf("%w: malformed smsfactor settings", ErrInvalidSettings)
	}

	after, err := models.SMSFactorSettingsFromJSONMap(models.JSONMap(merged))
	if err != nil {
		return fmt.Errorf("%w: malformed smsfactor settings", ErrInvalidSettings)
	}

	if before.Token == after.Token {
		return nil
	}

	return s.verifySMSFactorWrite(ctx, after)
}

// UpdateIntegration updates a connection.
func (s *Service) UpdateIntegration(
	ctx context.Context, orgSlug, connectionUID string, req UpdateIntegrationRequest,
) (*IntegrationResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	conn, err := s.db.GetChannel(ctx, connectionUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrConnectionNotFound
		}

		return nil, err
	}

	// Verify the connection belongs to the organization
	if conn.OrganizationUID != org.UID {
		return nil, ErrConnectionNotFound
	}

	if policyErr := s.checkTypePolicy(conn.Type); policyErr != nil {
		return nil, policyErr
	}

	if streamErr := validateAuditStreamRequest(conn.Type, req.AuditStream); streamErr != nil {
		return nil, streamErr
	}

	if defaultErr := checkDefaultAllowed(conn.Type, req.IsDefault); defaultErr != nil {
		return nil, defaultErr
	}

	update := &models.IntegrationUpdate{
		Name:      req.Name,
		Enabled:   req.Enabled,
		IsDefault: req.IsDefault,
		Slug:      req.Slug,
		ManagedBy: req.ManagedBy,
	}

	if req.Settings != nil {
		if setErr := s.applyUpdateSettings(ctx, conn, req.Settings, update); setErr != nil {
			return nil, setErr
		}
	}

	if updateErr := s.db.UpdateChannel(ctx, connectionUID, update); updateErr != nil {
		return nil, updateErr
	}

	// Fetch updated connection
	updated, err := s.db.GetChannel(ctx, connectionUID)
	if err != nil {
		return nil, err
	}

	return s.afterUpdate(ctx, org.UID, conn, updated, &req)
}

// afterUpdate records an integration edit, follows it with the audit stream
// and builds the response.
func (s *Service) afterUpdate(
	ctx context.Context, orgUID string, before, updated *models.Integration, req *UpdateIntegrationRequest,
) (*IntegrationResponse, error) {
	changed, safe := audit.Changes(auditSnapshot(before), auditSnapshot(updated))

	var extraFields []string
	if req.Settings != nil {
		// The settings map is the connection's credential store. The audit
		// trail records THAT it was rewritten and which top-level keys the
		// request named — never any value, and never the merged result.
		extraFields = append(extraFields, "settings")
	}

	var eventAt time.Time

	if len(changed) > 0 || len(extraFields) > 0 {
		evt := audit.Record(ctx, s.db, orgUID, models.EventTypeIntegrationUpdated,
			auditTarget(updated), audit.ChangePayload(changed, safe, extraFields, models.JSONMap{
				auditKeyIntegrationType: string(updated.Type),
				"settings_keys_touched": settingsKeyNames(req.Settings),
			}))
		if evt != nil {
			eventAt = evt.CreatedAt
		}
	}

	if err := s.onIntegrationUpdated(ctx, before, updated, eventAt); err != nil {
		return nil, err
	}

	if err := s.applyAuditStream(ctx, updated, req.AuditStream); err != nil {
		return nil, err
	}

	resp := toResponse(updated, true)

	if err := s.attachAuditStream(ctx, updated, resp); err != nil {
		return nil, err
	}

	if hasSecretHeaders(updated.Type) {
		if effective, decErr := s.loadDecryptedSettings(ctx, updated); decErr == nil {
			resp.SecretHeaderNames = secretHeaderNames(effective)
		}
	}

	return resp, nil
}

// auditKeyIntegrationType names the audit payload field carrying the
// connection's type.
const auditKeyIntegrationType = "integration_type"

// auditTarget names an integration connection for the audit trail.
func auditTarget(conn *models.Integration) audit.Target {
	return audit.Target{Type: "integration", UID: conn.UID, Name: conn.Name}
}

// auditSnapshot is the scalar shape the audit trail diffs an update against.
// Settings are deliberately absent: the whole point of the redaction rule is
// that a connection's settings never reach the trail, not even as a diff.
func auditSnapshot(conn *models.Integration) map[string]any {
	return map[string]any{
		"name":       conn.Name,
		"enabled":    conn.Enabled,
		"is_default": conn.IsDefault,
	}
}

// settingsKeyNames returns the sorted top-level KEY NAMES a settings PATCH
// carried. Names only — "the auth_token was rewritten" is an audit fact worth
// having, and is exactly as much as may be stored about it.
func settingsKeyNames(settings models.JSONMap) []string {
	if len(settings) == 0 {
		return nil
	}

	names := make([]string, 0, len(settings))
	for key := range settings {
		names = append(names, key)
	}

	sort.Strings(names)

	return names
}

// verifyPhoneOnUpdate validates the merged (post-PATCH) settings of a phone
// connection so a partial update can't leave it in an unsendable state, and
// re-verifies the credentials with the provider only when the merge actually
// changes a credential-shaped field (renaming the connection or changing a
// number must not trigger a live call). A no-op for every other type.
func (s *Service) verifyPhoneOnUpdate(
	ctx context.Context, connType models.ConnectionType, existing, merged map[string]any,
) error {
	switch connType { //nolint:exhaustive // only the phone types verify credentials on update.
	case models.ConnectionTypeTwilio:
		return s.verifyTwilioOnUpdate(ctx, existing, merged)
	case models.ConnectionTypeSMSFactor:
		return s.verifySMSFactorOnUpdate(ctx, existing, merged)
	default:
		return nil
	}
}

// prepareWebhookPatch canonicalizes the signing secrets a webhook PATCH
// carries and seals its secret headers (and those of an otlp-logs PATCH).
func prepareWebhookPatch(
	connType models.ConnectionType, reqSettings, existing models.JSONMap,
) (models.JSONMap, error) {
	if connType == models.ConnectionTypeOTLPLogs {
		return prepareSecretHeaders(reqSettings, existing)
	}

	if connType != models.ConnectionTypeWebhook {
		return reqSettings, nil
	}

	reqSettings = maps.Clone(reqSettings)
	if err := canonicalizeSuppliedWebhookSecrets(reqSettings, existing); err != nil {
		return nil, err
	}

	return prepareSecretHeaders(reqSettings, existing)
}

// validateWebhookMerged checks the merged secret headers of a webhook, and
// the merged settings of an otlp-logs integration.
func validateWebhookMerged(connType models.ConnectionType, merged map[string]any) error {
	if connType == models.ConnectionTypeOTLPLogs {
		if err := validateOTLPLogsSettings(merged); err != nil {
			return err
		}
	} else if connType != models.ConnectionTypeWebhook {
		return nil
	}

	return validateSecretHeaders(connType, merged)
}

// applyUpdateSettings PATCH-merges the incoming settings over the existing
// (decrypted) settings, validates per-type invariants, re-encrypts, and writes
// the resulting public/private split onto update. Secret keys absent from the
// incoming map are preserved; explicit null/empty clears them.
func (s *Service) applyUpdateSettings(
	ctx context.Context, conn *models.Integration, reqSettings models.JSONMap, update *models.IntegrationUpdate,
) error {
	existing, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return err
	}

	// A webhook signing secret carried by the PATCH is validated and stored
	// canonical. Only the request's own values are checked: a stored legacy
	// value the request did not touch is never re-validated here.
	reqSettings, err = prepareWebhookPatch(conn.Type, reqSettings, existing)
	if err != nil {
		return err
	}

	// A legacy ntfy accessToken carried by the PATCH is stored under the
	// canonical auth_token key, like on creation.
	reqSettings = canonicalizeNtfyToken(conn.Type, reqSettings)

	secrets := credentials.ConnectionSecretFields(conn.Type)
	merged := credentials.MergePatch(existing, reqSettings, secrets)

	if vErr := validateWebhookMerged(conn.Type, merged); vErr != nil {
		return vErr
	}

	if vErr := restoreServerOwnedSettings(conn.Type, existing, merged); vErr != nil {
		return vErr
	}

	merged, vErr := validateMergedConnectionSettings(conn.Type, merged)
	if vErr != nil {
		return vErr
	}

	if vErr := s.verifyPhoneOnUpdate(ctx, conn.Type, existing, merged); vErr != nil {
		return vErr
	}

	// Same rule as creation: a PATCH that leaves (or newly sets) a non-public
	// sender URL on the merged settings is rejected before it is persisted.
	if vErr := rejectChatWebhookURLOnUpdate(conn.Type, existing, merged); vErr != nil {
		return vErr
	}

	if vErr := s.validateSenderURLSettings(ctx, conn.Type, models.JSONMap(merged)); vErr != nil {
		return vErr
	}

	// Same rule as creation: a PATCH that leaves (or newly sets) a Freebox
	// baseUrl outside the allowed contract is rejected before it is
	// persisted — otherwise an already-granted connection's stored app_token
	// could be redirected at an arbitrary host by simply PATCHing settings.
	if vErr := s.validateFreeboxSettings(conn.Type, models.JSONMap(merged)); vErr != nil {
		return vErr
	}

	// Same rule as creation, on the merged settings: a create-clean-then-PATCH
	// sequence cannot smuggle an exec kubeconfig or inCluster past creation.
	if vErr := validateKubernetesSettings(conn.Type, models.JSONMap(merged)); vErr != nil {
		return vErr
	}

	if encErr := s.applySettingsEncryption(ctx, conn, merged); encErr != nil {
		return encErr
	}

	settings := conn.Settings
	update.Settings = &settings
	update.SettingsPrivate = conn.SettingsPrivate
	update.SettingsPrivateKeys = conn.SettingsPrivateKeys
	update.ClearSettingsPrivate = conn.SettingsPrivate == nil

	return nil
}

// validateMergedConnectionSettings applies the per-type validation (and the
// WAHA normalization) that must run on the merged PATCH settings. Returns the
// possibly normalized map.
func validateMergedConnectionSettings(
	connType models.ConnectionType, merged map[string]any,
) (map[string]any, error) {
	switch connType { //nolint:exhaustive // only these types add merged-settings rules.
	case models.ConnectionTypeEmail:
		if err := validateEmailSettings(models.JSONMap(merged)); err != nil {
			return nil, err
		}
	case models.ConnectionTypeMattermost:
		if err := validateMattermostSettings(models.JSONMap(merged)); err != nil {
			return nil, err
		}
	case models.ConnectionTypeWaha:
		// Same rule as creation, on the merged settings: a WAHA chat_id or
		// session is normalized and validated before the row is written.
		normalized, err := notifications.NormalizeWahaSettings(models.JSONMap(merged))
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidSettings, err)
		}

		return normalized, nil
	default:
	}

	return merged, nil
}

// msTeamsBotServerOwnedKeys are the msteams-bot settings keys that only the
// inbound Bot Framework path may write. Everything else on the connection
// (the selected default destination) stays client-settable so the dashboard
// picker keeps working.
//
//nolint:gochecknoglobals // constant key list
var msTeamsBotServerOwnedKeys = []string{
	"tenant_id",
	"tenant_name",
	"bot_id",
	"app_id",
	"service_url",
	"destinations",
	"installed_by_user_id",
	"uninstalled_at",
}

// validateMSTeamsBotDestination rejects a default-destination selection that
// does not name one of the connection's captured conversation references.
//
// The destination keys stay client-writable (the dashboard picker writes
// them), so this is what stops a caller from simply typing in another
// tenant's conversation id and having the shared bot credential post there.
// The in-band `config default-channel` command enforces the same rule via
// Service.SetDefaultDestination.
func validateMSTeamsBotDestination(merged map[string]any) error {
	selected, _ := merged["channel_id"].(string)
	if selected == "" {
		return nil
	}

	settings, err := models.MSTeamsBotSettingsFromJSONMap(models.JSONMap(merged))
	if err != nil {
		return fmt.Errorf("parsing microsoft teams bot settings: %w", err)
	}

	if !settings.HasDestination(selected) {
		return ErrMSTeamsBotUnknownDestination
	}

	return nil
}

// restoreServerOwnedSettings puts back, from the stored settings, the keys of
// a connection only the server writes, and validates what depends on them.
//
// The Teams bot's provider-side identity is written only from
// signature-verified Bot Framework activities; restoring it makes it
// immutable through this API, so the creation guard cannot be side-stepped by
// PATCHing a tenant_id (or a forged destination) onto an existing connection.
//
// A Slack connection's workspace identity and bot credentials are written
// only by the OAuth exchange. Inbound routing and install-time org reuse key
// on team_id, so it must not be settable through this API either.
func restoreServerOwnedSettings(connType models.ConnectionType, existing, merged map[string]any) error {
	switch connType { //nolint:exhaustive // only these types have server-owned keys.
	case models.ConnectionTypeMSTeamsBot:
		restoreMSTeamsBotServerFields(existing, merged)

		return validateMSTeamsBotDestination(merged)
	case models.ConnectionTypeSlack:
		restoreServerOwnedFields(slackServerOwnedKeys, existing, merged)

		return nil
	default:
		return nil
	}
}

// slackServerOwnedKeys are the slack settings keys that only the OAuth
// exchange (slack.Service.createOrUpdateConnection) may write: the workspace
// identity, the bot identity and token, and the granted scopes. Operator
// choices (default destination, mention_on_call, comment_ingestion) stay
// client-settable.
//
//nolint:gochecknoglobals // constant key list
var slackServerOwnedKeys = []string{
	"team_id",
	"team_name",
	"bot_user_id",
	"installed_by_user_id",
	"scopes",
	"access_token",
}

// restoreMSTeamsBotServerFields overwrites the server-owned keys in merged
// with their stored values (deleting them when unset), discarding whatever
// the client sent.
func restoreMSTeamsBotServerFields(existing, merged map[string]any) {
	restoreServerOwnedFields(msTeamsBotServerOwnedKeys, existing, merged)
}

// restoreServerOwnedFields overwrites keys in merged with their stored values
// in existing, deleting those absent from storage, so a PATCH can neither
// change nor add them.
func restoreServerOwnedFields(keys []string, existing, merged map[string]any) {
	for _, key := range keys {
		if stored, ok := existing[key]; ok {
			merged[key] = stored

			continue
		}

		delete(merged, key)
	}
}

// applySettingsEncryption splits Settings into public/private using the
// connection-type's declared secret keys and writes Settings + SettingsPrivate
// + SettingsPrivateKeys onto the connection. Secrets are ALWAYS split out of
// the public Settings column (spec 2026-07-18-06): an AES-GCM envelope when a
// master key is configured, a plaintext envelope (no-key self-hosted fallback)
// otherwise. The public Settings column never carries a secret value.
func (s *Service) applySettingsEncryption(
	ctx context.Context, conn *models.Integration, effective map[string]any,
) error {
	sealed, err := credentials.SealConnectionSettings(
		ctx, s.creds, conn.Type, conn.OrganizationUID, effective,
	)
	if err != nil {
		return err
	}

	conn.Settings = models.JSONMap(sealed.Public)
	conn.SettingsPrivate = sealed.Private
	conn.SettingsPrivateKeys = sealed.PrivateKeys

	return nil
}

// loadDecryptedSettings returns the merged plaintext effective Settings
// of a connection. Used by the PATCH path so secret-preservation has the
// existing values to merge into.
func (s *Service) loadDecryptedSettings(
	ctx context.Context, conn *models.Integration,
) (map[string]any, error) {
	return credentials.OpenConnectionSettings(ctx, s.creds, conn)
}

// StartFreeboxPairingRequest is the body for the start-pairing endpoint.
type StartFreeboxPairingRequest struct {
	// Name is used for the IntegrationConnection row and for the
	// device_name shown on the Freebox LCD prompt. Optional — defaults
	// to "SolidPing" if absent.
	Name string `json:"name,omitempty"`
	// BaseURL of the Freebox API. Defaults to
	// "http://mafreebox.freebox.fr" when empty.
	BaseURL string `json:"baseUrl,omitempty"`
}

// FreeboxPairingResponse is the body returned by the start-pairing
// endpoint.
type FreeboxPairingResponse struct {
	ConnectionUID string `json:"connectionUid"`
	TrackID       int    `json:"trackId"`
	Status        string `json:"status"`
}

// FreeboxPairingStatusResponse is the body returned by the
// poll-status endpoint.
type FreeboxPairingStatusResponse struct {
	Status string `json:"status"`
}

// StartFreeboxPairing kicks off a Freebox pairing flow and persists the
// resulting permanent app_token (encrypted) onto a new IntegrationConnection
// row. The connection starts in `Status = "pairing"` until the operator
// approves the prompt on the Freebox LCD.
func (s *Service) StartFreeboxPairing(
	ctx context.Context, orgSlug string, req StartFreeboxPairingRequest,
) (*FreeboxPairingResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	if vErr := s.validateFreeboxBaseURL(req.BaseURL); vErr != nil {
		return nil, vErr
	}

	settings := &models.FreeboxSettings{
		BaseURL:    req.BaseURL,
		AppID:      freebox.DefaultAppID,
		DeviceName: req.Name,
		Status:     models.FreeboxStatusPairing,
	}
	if settings.BaseURL == "" {
		settings.BaseURL = freebox.DefaultBaseURL
	}
	if settings.DeviceName == "" {
		settings.DeviceName = freebox.DefaultDeviceName
	}

	authResult, err := freebox.StartPairing(ctx, settings)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFreeboxPairingFailed, err)
	}

	settings.TrackID = authResult.TrackID

	channelName := req.Name
	if channelName == "" {
		channelName = "Freebox"
	}

	conn := models.NewIntegration(org.UID, models.ConnectionTypeFreebox, channelName)

	effective, err := mergeFreeboxSettings(settings, &models.FreeboxPrivateSettings{
		AppToken: authResult.AppToken,
	})
	if err != nil {
		return nil, err
	}

	if err := s.applySettingsEncryption(ctx, conn, effective); err != nil {
		return nil, err
	}

	if err := s.db.CreateChannel(ctx, conn); err != nil {
		return nil, err
	}

	activation.Emit(ctx, s.db, org.UID,
		models.EventTypeOrgActivationFirstNotificationConfigured,
		activation.SourceAPI, "", models.JSONMap{
			"channel_uid":  conn.UID,
			"channel_name": conn.Name,
			"channel_type": string(conn.Type),
		})

	return &FreeboxPairingResponse{
		ConnectionUID: conn.UID,
		TrackID:       authResult.TrackID,
		Status:        models.FreeboxStatusPairing,
	}, nil
}

// CheckFreeboxPairingStatus polls the Freebox once for the current
// pairing status and reconciles the IntegrationConnection record:
//
//   - granted → clears TrackID, sets Status = granted
//   - denied / timeout → sets Status accordingly, leaves the row in
//     place so the operator can see the failure (and re-pair from the UI)
//   - pending / unknown → unchanged
func (s *Service) CheckFreeboxPairingStatus(
	ctx context.Context, orgSlug, connectionUID string,
) (*FreeboxPairingStatusResponse, error) {
	conn, settings, err := s.loadPairingChannel(ctx, orgSlug, connectionUID)
	if err != nil {
		return nil, err
	}

	// A row can predate this validator (spec 2026-09-25-31), or be paired
	// while the policy was different (e.g. a since-tightened SaaS gate) —
	// re-check the stored baseUrl before ever dialing it, so a URL that would
	// be rejected today surfaces as the same clean VALIDATION_ERROR a fresh
	// pairing attempt gets, never a raw fetch error/timeout from actually
	// connecting to it.
	if err := s.validateFreeboxBaseURL(settings.BaseURL); err != nil {
		return nil, err
	}

	if err := reconcilePairingStatus(ctx, settings); err != nil {
		return nil, err
	}

	if err := s.persistFreeboxSettings(ctx, conn, settings); err != nil {
		return nil, err
	}

	return &FreeboxPairingStatusResponse{Status: settings.Status}, nil
}

// loadPairingChannel resolves the org + connection and validates that
// the channel is a Freebox row currently in the pairing state. Pulled
// out of CheckFreeboxPairingStatus to keep that function below the
// cyclomatic-complexity threshold.
func (s *Service) loadPairingChannel(
	ctx context.Context, orgSlug, connectionUID string,
) (*models.Integration, *models.FreeboxSettings, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrOrganizationNotFound
		}

		return nil, nil, err
	}

	conn, err := s.db.GetChannel(ctx, connectionUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrConnectionNotFound
		}

		return nil, nil, err
	}

	if conn.OrganizationUID != org.UID {
		return nil, nil, ErrConnectionNotFound
	}

	if conn.Type != models.ConnectionTypeFreebox {
		return nil, nil, ErrFreeboxTypeMismatch
	}

	settings, err := models.FreeboxSettingsFromJSONMap(conn.Settings)
	if err != nil {
		return nil, nil, fmt.Errorf("parse freebox settings: %w", err)
	}

	if settings.TrackID == 0 || settings.Status != models.FreeboxStatusPairing {
		return nil, nil, ErrFreeboxNotPairing
	}

	return conn, settings, nil
}

// reconcilePairingStatus polls the Freebox once and mutates `settings`
// in place to reflect the new state. The caller is responsible for
// persisting `settings` back to the channel row.
func reconcilePairingStatus(ctx context.Context, settings *models.FreeboxSettings) error {
	status, pollErr := freebox.CheckPairingStatus(ctx, settings, settings.TrackID)
	switch {
	case errors.Is(pollErr, freebox.ErrPairingDenied):
		settings.Status = models.FreeboxStatusDenied
	case errors.Is(pollErr, freebox.ErrPairingTimeout):
		settings.Status = models.FreeboxStatusTimeout
	case pollErr != nil:
		return fmt.Errorf("%w: %w", ErrFreeboxPairingFailed, pollErr)
	case status == freebox.StatusGranted:
		settings.Status = models.FreeboxStatusGranted
		settings.TrackID = 0
	}

	return nil
}

// mergeFreeboxSettings flattens the public/private structs into one
// effective map that applySettingsEncryption can split again. Keeping
// this in one place avoids leaking the freebox secret-key names into
// the channel handler.
func mergeFreeboxSettings(
	pub *models.FreeboxSettings, priv *models.FreeboxPrivateSettings,
) (map[string]any, error) {
	asMap, err := pub.ToJSONMap()
	if err != nil {
		return nil, fmt.Errorf("marshal freebox settings: %w", err)
	}

	out := make(map[string]any, len(asMap))
	for k, v := range asMap {
		out[k] = v
	}

	if priv != nil && priv.AppToken != "" {
		out["appToken"] = priv.AppToken
	}

	return out, nil
}

// persistFreeboxSettings writes the freebox-specific Settings struct
// back to the channel without disturbing the encrypted app_token. It
// loads the existing decrypted secrets, replaces the public side, and
// goes back through the standard split-and-encrypt pipeline.
func (s *Service) persistFreeboxSettings(
	ctx context.Context, conn *models.Integration, settings *models.FreeboxSettings,
) error {
	existing, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return err
	}

	pubMap, err := settings.ToJSONMap()
	if err != nil {
		return fmt.Errorf("marshal freebox settings: %w", err)
	}

	merged := make(map[string]any, len(pubMap))
	for k, v := range pubMap {
		merged[k] = v
	}
	// Preserve the encrypted secret if present.
	if v, ok := existing["appToken"]; ok {
		merged["appToken"] = v
	}

	if err := s.applySettingsEncryption(ctx, conn, merged); err != nil {
		return err
	}

	update := &models.IntegrationUpdate{
		Settings:             &conn.Settings,
		SettingsPrivate:      conn.SettingsPrivate,
		SettingsPrivateKeys:  conn.SettingsPrivateKeys,
		ClearSettingsPrivate: conn.SettingsPrivate == nil,
	}

	return s.db.UpdateChannel(ctx, conn.UID, update)
}

// AgentRemover deletes the agent identity of an AI agent integration.
type AgentRemover interface {
	RemoveForIntegration(ctx context.Context, conn *models.Integration) error
}

// SetAgentRemover wires the removal of an AI agent's identity with its
// integration.
func (s *Service) SetAgentRemover(remover AgentRemover) {
	s.agentRemover = remover
}

// DeleteIntegration deletes a connection.
func (s *Service) DeleteIntegration(ctx context.Context, orgSlug, connectionUID string) error {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrOrganizationNotFound
		}

		return err
	}

	conn, err := s.db.GetChannel(ctx, connectionUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConnectionNotFound
		}

		return err
	}

	// Verify the connection belongs to the organization
	if conn.OrganizationUID != org.UID {
		return ErrConnectionNotFound
	}

	if err := s.assertIntegrationNotUsed(ctx, conn); err != nil {
		return err
	}

	if err := s.db.DeleteChannel(ctx, connectionUID); err != nil {
		return err
	}

	if conn.Type == models.ConnectionTypeA2A && s.agentRemover != nil {
		if err := s.agentRemover.RemoveForIntegration(ctx, conn); err != nil {
			return fmt.Errorf("remove the agent of the integration: %w", err)
		}
	}

	eventAt := time.Now()

	if evt := audit.Record(ctx, s.db, org.UID, models.EventTypeIntegrationDeleted,
		auditTarget(conn), models.JSONMap{"integration_type": string(conn.Type)}); evt != nil {
		eventAt = evt.CreatedAt
	}

	return s.onIntegrationDeleted(ctx, conn, eventAt)
}

// assertIntegrationNotUsed refuses to delete an MQTT integration that mqtt
// checks name as their broker (issue #1410), naming them. Disabling it is not
// refused: the checks then report the error at each run.
func (s *Service) assertIntegrationNotUsed(ctx context.Context, conn *models.Integration) error {
	if conn.Type != models.ConnectionTypeMQTT {
		return nil
	}

	dependents, err := s.db.ListChecksByConnectionUID(
		ctx, conn.OrganizationUID, string(checkerdef.CheckTypeMQTT), conn.UID)
	if err != nil {
		return fmt.Errorf("failed to list the checks using the integration: %w", err)
	}

	if len(dependents) == 0 {
		return nil
	}

	labels := make([]string, 0, len(dependents))
	for _, check := range dependents {
		label := check.UID
		if check.Name != nil && *check.Name != "" {
			label = *check.Name
		} else if check.Slug != nil && *check.Slug != "" {
			label = *check.Slug
		}

		labels = append(labels, label)
	}

	return fmt.Errorf("%w: %s", ErrIntegrationInUse, strings.Join(labels, ", "))
}

// TestResultCodeMisconfigured is IntegrationTestResult.Code when the sender
// sent nothing because a required setting is missing (spec 2026-10-08-03).
// The endpoint still answers 200: it is a result, not an HTTP error.
const TestResultCodeMisconfigured = "INTEGRATION_MISCONFIGURED"

// IntegrationTestResult is returned by TestIntegration. Success reports whether
// the integration delivered the sample notification. StatusCode carries the HTTP
// status for HTTP-based integrations (e.g. webhooks); it is 0 for senders with
// no such concept. The handler always returns HTTP 200; the caller inspects
// Success.
type IntegrationTestResult struct {
	Success    bool   `json:"success"`
	StatusCode int    `json:"statusCode"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
	// Detail carries an optional human-readable success note (e.g. the
	// Kubernetes cluster's reported server version). Empty for notification
	// tests, which have nothing extra to report on success.
	Detail string `json:"detail,omitempty"`
	// Code is INTEGRATION_MISCONFIGURED when the sender refused to send
	// because a required setting is missing: a configuration error, not a
	// delivery failure. A telegram-bot delivery failure of a known class gets
	// one of the TELEGRAM_* values. Empty otherwise.
	Code string `json:"code,omitempty"`
	// MissingSetting names what is missing ("API token") when Code is
	// INTEGRATION_MISCONFIGURED.
	MissingSetting string `json:"missingSetting,omitempty"`
}

// loadChannel resolves the org + connection and verifies the connection belongs
// to the org. Shared by the operations that act on a single connection.
func (s *Service) loadChannel(
	ctx context.Context, orgSlug, connectionUID string,
) (*models.Integration, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	conn, err := s.db.GetChannel(ctx, connectionUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrConnectionNotFound
		}

		return nil, err
	}

	if conn.OrganizationUID != org.UID {
		return nil, ErrConnectionNotFound
	}

	return conn, nil
}

// loadWebhookChannel resolves the org + connection and asserts the channel is
// a webhook. Used by RotateWebhookSecret.
func (s *Service) loadWebhookChannel(
	ctx context.Context, orgSlug, connectionUID string,
) (*models.Integration, error) {
	conn, err := s.loadChannel(ctx, orgSlug, connectionUID)
	if err != nil {
		return nil, err
	}

	if conn.Type != models.ConnectionTypeWebhook {
		return nil, ErrNotWebhookChannel
	}

	return conn, nil
}

// persistChannelSettings re-splits/encrypts the given effective (decrypted)
// settings onto the channel and writes them. Mirrors the UpdateIntegration PATCH
// persistence path but for an already-merged settings map.
func (s *Service) persistChannelSettings(
	ctx context.Context, conn *models.Integration, effective map[string]any,
) error {
	if err := s.applySettingsEncryption(ctx, conn, effective); err != nil {
		return err
	}

	settings := conn.Settings
	update := &models.IntegrationUpdate{
		Settings:             &settings,
		SettingsPrivate:      conn.SettingsPrivate,
		SettingsPrivateKeys:  conn.SettingsPrivateKeys,
		ClearSettingsPrivate: conn.SettingsPrivate == nil,
	}

	return s.db.UpdateChannel(ctx, conn.UID, update)
}

// RotateWebhookSecret cycles a webhook channel's signing secret: the current
// secret becomes the previous one (valid for a 24 h grace window) and a fresh
// secret is generated. Receivers can verify against either during the window.
func (s *Service) RotateWebhookSecret(
	ctx context.Context, orgSlug, connectionUID string,
) (*IntegrationResponse, error) {
	conn, err := s.loadWebhookChannel(ctx, orgSlug, connectionUID)
	if err != nil {
		return nil, err
	}

	effective, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return nil, err
	}

	newSecret, err := notifications.GenerateWebhookSecret()
	if err != nil {
		return nil, err
	}

	// Move current → previous (only if a current secret actually exists).
	if current, ok := effective[settingsKeySigningSecret].(string); ok && current != "" {
		effective[settingsKeySigningSecretPrevious] = current
		effective[settingsKeySigningSecretExpiry] = time.Now().Add(webhookRotationGrace).
			UTC().Format(time.RFC3339)
	}

	effective[settingsKeySigningSecret] = newSecret

	if err = s.persistChannelSettings(ctx, conn, effective); err != nil {
		return nil, err
	}

	updated, err := s.db.GetChannel(ctx, connectionUID)
	if err != nil {
		return nil, err
	}

	resp := toResponse(updated, true)
	if err = s.injectSigningSecrets(ctx, updated, resp); err != nil {
		return nil, err
	}

	return resp, nil
}

// TestIntegration sends a sample notification through the integration's real
// sender — the same delivery path a live incident takes — and reports the
// outcome. Works for every notification type; data-source-only types (e.g.
// Freebox) are rejected with ErrIntegrationNotNotifiable.
func (s *Service) TestIntegration(
	ctx context.Context, orgSlug, connectionUID string,
) (*IntegrationTestResult, error) {
	conn, err := s.loadChannel(ctx, orgSlug, connectionUID)
	if err != nil {
		return nil, err
	}

	if policyErr := s.checkTypePolicy(conn.Type); policyErr != nil {
		return nil, policyErr
	}

	// Kubernetes cluster connections are data sources, not notification sinks,
	// so they can't go through the notification "send a test alert" path. Their
	// "test connection" instead probes the cluster API (/version) to surface
	// credential/RBAC failures at registration time.
	if conn.Type == models.ConnectionTypeKubernetes {
		return s.testKubernetesConnection(ctx, conn)
	}

	if !models.CapabilitiesFor(conn.Type).CanNotify {
		return nil, ErrIntegrationNotNotifiable
	}

	// Merge decrypted secrets into Settings so the sender has its tokens /
	// signing secret, exactly like the notification job runner does before
	// dispatch.
	effective, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return nil, err
	}

	conn.Settings = models.JSONMap(effective)

	// An AI agent (A2A) is tested by resolving its Agent Card, not by sending
	// a fake incident: the agent would start investigating an incident that
	// does not exist, and could not record its findings on it.
	if conn.Type == models.ConnectionTypeA2A {
		return s.testA2AConnection(ctx, conn.Settings), nil
	}

	// Web Push is special: WebPushSender.Send swallows per-subscription errors
	// as non-fatal (production behavior — keep trying remaining subs). For a
	// manual test we want strict feedback: fail loudly on the first error so the
	// user knows something is wrong.
	if conn.Type == models.ConnectionTypeWebPush {
		return s.testWebPushDelivery(ctx, conn, orgSlug)
	}

	sender, ok := notifications.GetSender(conn.Type)
	if !ok {
		return nil, ErrIntegrationNotNotifiable
	}

	// Senders that mutate their settings on delivery (webhook signing-secret
	// auto-generation/rotation, web push dead-subscription pruning) need a
	// persistence callback so the change is written back to the channel row.
	s.injectChannelUpdater(sender)

	// The org name is what a chat alert prints as "Organization"; without it the
	// sender falls back to the slug, which reads like a database key.
	orgName := ""
	if org, orgErr := s.db.GetOrganizationBySlug(ctx, orgSlug); orgErr == nil && org != nil {
		orgName = org.Name
	}

	payload := buildTestPayload(conn, orgSlug, orgName)
	jctx := s.testJobContext(conn)

	start := time.Now()
	sendErr := sender.Send(ctx, jctx, payload)
	durationMs := time.Since(start).Milliseconds()

	result := &IntegrationTestResult{
		Success:    sendErr == nil,
		DurationMs: durationMs,
	}

	if sendErr != nil {
		result.Error = sendErr.Error()
		result.StatusCode = statusCodeFromErr(sendErr)

		if setting, ok := notifications.MissingSetting(sendErr); ok {
			result.Code = TestResultCodeMisconfigured
			result.MissingSetting = setting
		} else if conn.Type == models.ConnectionTypeTelegramBot {
			result.Code = telegramErrorCode(sendErr)
		}

		return result, nil
	}

	result.StatusCode = 200

	return result, nil
}

// kubernetesTestTimeout bounds the cluster "test connection" probe so a
// stuck/unreachable API server can't hang the request indefinitely.
const kubernetesTestTimeout = 15 * time.Second

// testKubernetesConnection probes a Kubernetes cluster connection by resolving
// its (decrypted) credentials to a clientset and calling the cluster's
// /version endpoint. Always returns HTTP-200-style IntegrationTestResult: a
// failed probe is reported as Success=false with the error, matching how
// notification tests report delivery failures.
func (s *Service) testKubernetesConnection(
	ctx context.Context, conn *models.Integration,
) (*IntegrationTestResult, error) {
	ctx, cancel := context.WithTimeout(ctx, kubernetesTestTimeout)
	defer cancel()

	// The API server is a user-chosen target dialed from the API process: it
	// goes through the process egress guard (spec 2026-10-16-10), so under an
	// enforcing policy a private API server is refused before any connection.
	if guard := s.egressGuard(); guard != nil {
		ctx = egress.WithGuard(ctx, guard)
	}

	start := time.Now()

	clientset, err := integrationk8s.ResolveClientset(ctx, s.db, s.creds, conn.OrganizationUID, conn.UID)
	if err != nil {
		return &IntegrationTestResult{
			Success:    false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      err.Error(),
		}, nil
	}

	version, err := integrationk8s.ValidateConnection(ctx, clientset)
	if err != nil {
		return &IntegrationTestResult{
			Success:    false,
			DurationMs: time.Since(start).Milliseconds(),
			Error:      err.Error(),
		}, nil
	}

	return &IntegrationTestResult{
		Success:    true,
		DurationMs: time.Since(start).Milliseconds(),
		Detail:     "Connected to cluster " + version.GitVersion,
	}, nil
}

// webPushTestSub mirrors the per-subscription shape stored in
// Settings["subscriptions"] — minimal fields needed for webpush.Send.
type webPushTestSub struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// webPushSubsFromSettings extracts the subscriptions slice from the
// integration's Settings map.
func webPushSubsFromSettings(settings models.JSONMap) ([]webPushTestSub, error) {
	raw, ok := settings["subscriptions"]
	if !ok {
		return nil, nil
	}

	data, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("marshal webpush subscriptions: %w", err)
	}

	var subs []webPushTestSub
	if err := json.Unmarshal(data, &subs); err != nil {
		return nil, fmt.Errorf("unmarshal webpush subscriptions: %w", err)
	}

	return subs, nil
}

// testWebPushDelivery sends a test push to every subscription and fails on the
// first error, giving the user immediate, accurate feedback. This is stricter
// than WebPushSender.Send (which swallows per-sub errors for production use).
func (s *Service) testWebPushDelivery(
	ctx context.Context, conn *models.Integration, orgSlug string,
) (*IntegrationTestResult, error) {
	if s.registry == nil || s.registry.WebPushOptions.VAPIDPublicKey == "" {
		return nil, notifications.ErrWebPushNotConfigured
	}

	subs, err := webPushSubsFromSettings(conn.Settings)
	if err != nil {
		return nil, err
	}

	if len(subs) == 0 {
		return &IntegrationTestResult{
			Success: false,
			Error:   "no subscriptions — subscribe a browser on the integration page first",
		}, nil
	}

	opts := s.registry.WebPushOptions

	msg := &webpush.Message{
		Title:  "[TEST] SolidPing",
		Body:   "Test push notification from SolidPing. If you see this, push delivery is working.",
		URL:    config.DashboardBasePath + "/orgs/" + orgSlug,
		Event:  webpush.EventTest,
		Urgent: true,
	}

	start := time.Now()

	var successCount, failCount int
	var firstErrMsg string

	for i := range subs {
		subJSON, marshalErr := json.Marshal(subs[i])
		if marshalErr != nil {
			slog.WarnContext(ctx, "webpush test: failed to marshal subscription; skipping",
				"endpoint", subs[i].Endpoint, "error", marshalErr)

			continue
		}

		if errMsg := webPushSendErrMsg(webpush.Send(ctx, opts, string(subJSON), msg)); errMsg != "" {
			failCount++

			if firstErrMsg == "" {
				firstErrMsg = errMsg
			}
		} else {
			successCount++
		}
	}

	durationMs := time.Since(start).Milliseconds()

	if successCount == 0 {
		// Every subscription failed.
		return &IntegrationTestResult{
			Success:    false,
			DurationMs: durationMs,
			Error:      firstErrMsg,
		}, nil
	}

	result := &IntegrationTestResult{
		Success:    true,
		StatusCode: 201,
		DurationMs: durationMs,
	}

	if failCount > 0 {
		// Partial success: at least one browser received the push, others failed.
		// Surface the failure so the user can re-subscribe the affected browser.
		result.Error = fmt.Sprintf("%d/%d delivered; %d failed — %s",
			successCount, successCount+failCount, failCount, firstErrMsg)
	}

	return result, nil
}

// webPushSendErrMsg converts a webpush send error to a string, returning ""
// when err is nil. Extracted to avoid nilerr false-positives on the return path.
func webPushSendErrMsg(err error) string {
	if err == nil {
		return ""
	}

	return err.Error()
}

// injectChannelUpdater wires a persistence callback into senders that mutate
// their channel settings during delivery. Other sender types are left untouched.
func (s *Service) injectChannelUpdater(sender notifications.Sender) {
	updater := func(ctx context.Context, channel *models.Integration) error {
		merged := make(map[string]any, len(channel.Settings))
		for k, v := range channel.Settings {
			merged[k] = v
		}

		return s.persistChannelSettings(ctx, channel, merged)
	}

	switch sn := sender.(type) {
	case *notifications.WebhookSender:
		sn.UpdateChannel = updater
	case *notifications.WebPushSender:
		sn.UpdateChannel = updater
	}
}

// testJobContext builds the JobContext senders receive during a test send. It
// mirrors the notification job runner's context so service-backed senders
// (email, web push, Slack threading) work from the test path. registry and
// appConfig may be nil in unit tests that only exercise context-free senders.
func (s *Service) testJobContext(conn *models.Integration) *jobdef.JobContext {
	orgUID := conn.OrganizationUID

	var bunDB *bun.DB
	if s.db != nil {
		bunDB = s.db.DB()
	}

	return &jobdef.JobContext{
		OrganizationUID: &orgUID,
		DB:              bunDB,
		DBService:       s.db,
		Services:        s.registry,
		AppConfig:       s.appConfig,
		Logger: slog.Default().With(
			"op", "integration-test", "integrationType", string(conn.Type)),
	}
}

// buildTestPayload returns a sample "incident created" payload describing a
// fake check, used by TestIntegration. The check is named so recipients can
// tell at a glance it's a manual test rather than a real outage.
func buildTestPayload(conn *models.Integration, orgSlug, orgName string) *notifications.Payload {
	now := time.Now()
	checkName := "SolidPing test"
	title := "Test notification from SolidPing"

	return &notifications.Payload{
		EventType: "incident.created",
		Incident: &models.Incident{
			UID:             uuid.NewString(),
			OrganizationUID: conn.OrganizationUID,
			State:           models.IncidentStateActive,
			StartedAt:       now,
			FailureCount:    1,
			Title:           &title,
		},
		Check: &models.Check{
			UID:  uuid.NewString(),
			Name: &checkName,
			Type: "http",
		},
		Integration: conn,
		OrgSlug:     orgSlug,
		OrgName:     orgName,
	}
}

// statusCodeFromErr extracts the HTTP status from a typed webhook failure,
// defaulting to 0 for transport-level failures (DNS, refused, timeout).
func statusCodeFromErr(err error) int {
	return jobdef.HTTPStatusCodeOf(err)
}

// EffectiveSettings returns the plaintext effective settings of a channel
// (public and private merged). It exists for `sp apply`, which diffs a
// manifest against the stored channel; the result must never be logged or
// echoed.
func (s *Service) EffectiveSettings(ctx context.Context, conn *models.Integration) (map[string]any, error) {
	return s.loadDecryptedSettings(ctx, conn)
}
