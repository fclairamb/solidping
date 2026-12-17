package models

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ConnectionType represents the type of integration connection.
type ConnectionType string

// Connection types.
const (
	ConnectionTypeSlack      ConnectionType = "slack"
	ConnectionTypeDiscord    ConnectionType = "discord"
	ConnectionTypeWebhook    ConnectionType = "webhook"
	ConnectionTypeEmail      ConnectionType = "email"
	ConnectionTypeGoogleChat ConnectionType = "googlechat"
	ConnectionTypeMattermost ConnectionType = "mattermost"
	ConnectionTypeNtfy       ConnectionType = "ntfy"
	// ConnectionTypeGotify is a self-hosted Gotify push server: a stateless
	// HTTP POST to {server_url}/message with the app token in the
	// X-Gotify-Key header, alongside ntfy/Matrix/Mattermost/Pushover in the
	// self-hosted/homelab notification lineup.
	ConnectionTypeGotify ConnectionType = "gotify"
	// ConnectionTypeWaha is a self-hosted WAHA (WhatsApp HTTP API) server:
	// a stateless HTTP POST to {server_url}/api/sendText with the session,
	// chat id and text. The unofficial WhatsApp client carries a number-ban
	// risk the dashboard and docs warn about (issue #1445).
	ConnectionTypeWaha ConnectionType = "waha"
	// ConnectionTypeMQTT publishes incident events and the state of the
	// check they are about to an MQTT broker (issue #1403), for home
	// automation: Home Assistant, Node-RED, n8n.
	ConnectionTypeMQTT       ConnectionType = "mqtt"
	ConnectionTypePagerduty  ConnectionType = "pagerduty"
	ConnectionTypePushover   ConnectionType = "pushover"
	ConnectionTypeFreebox    ConnectionType = "freebox"
	ConnectionTypeWebPush    ConnectionType = "webpush"
	ConnectionTypeKubernetes ConnectionType = "kubernetes"
	ConnectionTypeTwilio     ConnectionType = "twilio"
	ConnectionTypeMSTeams    ConnectionType = "msteams"
	// ConnectionTypeSlackWebhook is the zero-infra, one-way Slack incoming
	// webhook. It is deliberately distinct from ConnectionTypeSlack (the OAuth
	// bot install): the two coexist and an org may use either or both, the
	// same way msteams and msteams-bot do.
	ConnectionTypeSlackWebhook ConnectionType = "slack-webhook"
	// ConnectionTypeMSTeamsBot is the two-way Microsoft Teams bot integration
	// (Azure Bot / Bot Framework). It is deliberately distinct from
	// ConnectionTypeMSTeams, which stays as the zero-infra, one-way Teams
	// Workflow webhook: the two coexist and an org may use either or both.
	ConnectionTypeMSTeamsBot ConnectionType = "msteams-bot"
	// ConnectionTypeSMSFactor is an SMS Factor (smsfactor.com) account: SMS
	// only, no voice. It serves both as a direct notification channel (fan-out
	// to to_numbers) and as the org's bring-your-own SMS provider when the org
	// has no Twilio integration.
	ConnectionTypeSMSFactor ConnectionType = "smsfactor"
	// ConnectionTypeMatrix is the org-level Matrix (matrix.org) integration: a
	// stateless HTTP sender to a Matrix room via the Client-Server API,
	// alongside Slack/Discord/ntfy — not the instance-level direct-channel
	// path used by Telegram.
	ConnectionTypeMatrix ConnectionType = "matrix"
	// ConnectionTypeZulip is the Zulip chat integration: a stateless HTTP POST
	// to {site_url}/api/v1/messages via Zulip's bot API, with every lifecycle
	// event of one incident landing in the same topic (see
	// notifications.zulipTopic) so Zulip threads the incident automatically —
	// the same "one thread per incident" outcome Slack works hard to emulate
	// with reverse threads.
	ConnectionTypeZulip ConnectionType = "zulip"
	// ConnectionTypeTelegramBot is the org-level Telegram channel: the org
	// pastes its own @BotFather token and a destination chat id (group,
	// supergroup, channel or private chat) and the server posts incident
	// messages via the shared Bot API client. Deliberately distinct from the
	// instance-level "telegram" severity token, which pages individual users
	// through the one deployment-wide bot: the literal "telegram" is a fan-out
	// severity token, and a connection type reusing it would fire every
	// member's direct chat on top of the org channel — the same
	// slack/slack-webhook split as ConnectionTypeSlackWebhook.
	ConnectionTypeTelegramBot ConnectionType = "telegram-bot"
	// ConnectionTypeA2A hands incidents to an AI agent over the Agent2Agent
	// protocol: SolidPing is the A2A client and sends one message per incident
	// event to the agent described by an Agent Card. Named "a2a" in code and
	// "AI agent (A2A)" in the UI, never plain "agent": that word already means
	// the deported check agents (internal/agents).
	ConnectionTypeA2A ConnectionType = "a2a"
	// ConnectionTypeOTLPLogs streams the org's audit trail as OpenTelemetry
	// logs over OTLP/HTTP (spec 2026-12-16-05). It is not a notification
	// channel: it exists only to stream. "OpenTelemetry (OTLP logs)" in the UI.
	ConnectionTypeOTLPLogs ConnectionType = "otlp-logs"
	// ConnectionTypeSyslog streams the org's audit trail as RFC 5424 syslog
	// over TCP or TLS (spec 2026-12-16-06). Like otlp-logs it only streams.
	// "Syslog (TCP / TLS)" in the UI.
	ConnectionTypeSyslog ConnectionType = "syslog"
)

// AllConnectionTypes lists every built-in ConnectionType constant. A test fails
// when a constant is missing from it.
func AllConnectionTypes() []ConnectionType {
	return []ConnectionType{
		ConnectionTypeSlack, ConnectionTypeDiscord, ConnectionTypeWebhook, ConnectionTypeEmail,
		ConnectionTypeGoogleChat, ConnectionTypeMattermost, ConnectionTypeNtfy, ConnectionTypeGotify,
		ConnectionTypeWaha,
		ConnectionTypePagerduty, ConnectionTypePushover, ConnectionTypeFreebox, ConnectionTypeWebPush,
		ConnectionTypeKubernetes, ConnectionTypeTwilio, ConnectionTypeMSTeams, ConnectionTypeSlackWebhook,
		ConnectionTypeMSTeamsBot, ConnectionTypeSMSFactor, ConnectionTypeMatrix, ConnectionTypeZulip,
		ConnectionTypeA2A, ConnectionTypeTelegramBot, ConnectionTypeMQTT, ConnectionTypeOTLPLogs,
		ConnectionTypeSyslog,
	}
}

// Capabilities describes what roles an integration type can play. The two
// flags are independent: a single type may be both a notification sink and a
// data source. They replace the former hard-coded "Freebox is a source, not a
// sink" carve-out in notifications.GetSender — capability is now data, not a
// special case.
type Capabilities struct {
	// CanNotify reports whether the integration can receive outbound
	// notifications (i.e. it can act as a "channel" / notification target).
	CanNotify bool
	// CanSource reports whether the integration provides data that checks
	// read from (e.g. the Freebox line-quality source).
	CanSource bool
	// CanSendSMS / CanPlaceCall report the two PHONE capabilities, resolved
	// independently of each other. They are separate because the providers
	// are: OVHcloud sells SMS but has no voice API, so an instance can run OVH
	// for SMS and Twilio for voice at the same time. Binding them would mean
	// giving up escalation calls in exchange for cheaper SMS.
	CanSendSMS   bool
	CanPlaceCall bool
	// CanStreamAudit reports whether the integration can receive the org's
	// audit trail as a stream (spec 2026-12-16-02): webhook, otlp-logs and
	// syslog.
	CanStreamAudit bool
}

// CapabilitiesFor returns the capabilities of an integration connection type.
// Every notification sink (slack, discord, webhook, email, googlechat,
// mattermost, msteams, ntfy, gotify, zulip, pagerduty, pushover) is CanNotify; freebox is a data source
// (CanSource) and cannot receive notifications. Twilio additionally carries
// the two phone capabilities — it is the only connection type that is a
// bring-your-own SMS *and* voice account. SMS Factor carries SMS only. The
// default branch intentionally covers every current notification-sink type,
// so only data sources and the phone types need an explicit case.
//
//nolint:exhaustive // default branch handles all notification-sink types.
func CapabilitiesFor(t ConnectionType) Capabilities {
	switch t {
	case ConnectionTypeFreebox, ConnectionTypeKubernetes:
		return Capabilities{CanSource: true}
	case ConnectionTypeTwilio:
		return Capabilities{CanNotify: true, CanSendSMS: true, CanPlaceCall: true}
	case ConnectionTypeSMSFactor:
		// SMS Factor has no voice API.
		return Capabilities{CanNotify: true, CanSendSMS: true}
	case ConnectionTypeA2A:
		// Listed explicitly (the default would give the same answer) so the
		// capability of the AI-agent channel is a visible decision.
		return Capabilities{CanNotify: true, CanSource: false}
	case ConnectionTypeTelegramBot:
		// Listed explicitly (the default would give the same answer) so the
		// capability of the org-level Telegram channel is a visible decision,
		// and so it is unambiguous that this is NOT the instance-level direct
		// channel (which is a severity token, not a connection type).
		return Capabilities{CanNotify: true, CanSource: false}
	case ConnectionTypeWebhook:
		return Capabilities{CanNotify: true, CanStreamAudit: true}
	case ConnectionTypeOTLPLogs, ConnectionTypeSyslog:
		// An audit log destination only: never an incident channel.
		return Capabilities{CanStreamAudit: true}
	default: // all current notification sinks
		return Capabilities{CanNotify: true}
	}
}

// Integration represents a stored, per-org, credentialed connection to a
// third-party system — Slack, Discord, email, generic webhook, Freebox, etc.
// It is the umbrella entity; when an integration can receive notifications
// (CanNotify) it plays the "channel" role. Backed by the `integrations` table.
type Integration struct {
	bun.BaseModel `bun:"table:integrations,alias:integration"`

	UID             string         `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string         `bun:"organization_uid,notnull"`
	Type            ConnectionType `bun:"type,notnull"`
	Name            string         `bun:"name,notnull"`
	// No `default:true` on the tag even though the column has one — see the
	// StatusPage.AutoPublishDelaySeconds note: it made an integration
	// impossible to CREATE disabled (spec 2026-08-30-04). NewIntegration
	// supplies the enabled-by-default.
	Enabled   bool    `bun:"enabled,notnull"`
	IsDefault bool    `bun:"is_default,notnull"`
	Settings  JSONMap `bun:"settings,type:jsonb,notnull"`
	// SettingsPrivate / SettingsPrivateKeys mirror the credential-encryption
	// shape used on Check.Config. Tokens, webhook URLs, API keys live here
	// as an AES-GCM envelope at rest.
	SettingsPrivate     *string `bun:"settings_private,type:text,nullzero"`
	SettingsPrivateKeys *string `bun:"settings_private_keys,type:text,nullzero"`
	// Slug is the optional per-org-unique manifest key `sp apply` matches on; a
	// channel without one is never touched by apply. ManagedBy is the name of
	// the manifest that owns the row: prune only deletes rows it owns.
	Slug      *string    `bun:"slug"`
	ManagedBy *string    `bun:"managed_by"`
	CreatedAt time.Time  `bun:"created_at,notnull,default:current_timestamp"`
	UpdatedAt time.Time  `bun:"updated_at,notnull,default:current_timestamp"`
	DeletedAt *time.Time `bun:"deleted_at"`

	// Relations
	Organization *Organization `bun:"rel:belongs-to,join:organization_uid=uid"`
}

// NewIntegration creates a new integration with generated UID.
func NewIntegration(orgUID string, connType ConnectionType, name string) *Integration {
	now := time.Now()

	return &Integration{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		Type:            connType,
		Name:            name,
		Enabled:         true,
		IsDefault:       false,
		Settings:        make(JSONMap),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
}

// IntegrationUpdate represents fields that can be updated.
type IntegrationUpdate struct {
	Name                 *string
	Enabled              *bool
	IsDefault            *bool
	Settings             *JSONMap
	SettingsPrivate      *string
	SettingsPrivateKeys  *string
	ClearSettingsPrivate bool
	// Slug and ManagedBy are written by `sp apply` only.
	Slug      *string
	ManagedBy *string
}

// ListIntegrationsFilter represents filter options for listing integrations.
type ListIntegrationsFilter struct {
	OrganizationUID string
	Type            *ConnectionType
	Enabled         *bool
}

// SlackSettings represents Slack-specific settings stored in the Settings JSONB.
//
//nolint:tagliatelle // JSON tags must match Slack API field names
type SlackSettings struct {
	TeamID            string   `json:"team_id"`
	TeamName          string   `json:"team_name"`
	BotUserID         string   `json:"bot_user_id"`
	AccessToken       string   `json:"access_token"`
	ChannelID         string   `json:"channel_id,omitempty"`
	ChannelName       string   `json:"channel_name,omitempty"`
	DestinationType   string   `json:"destination_type,omitempty"` // "channel" | "dm" | ""
	DisplayName       string   `json:"display_name,omitempty"`     // "#alerts" or "@alice"
	InstalledByUserID string   `json:"installed_by_user_id"`
	Scopes            []string `json:"scopes"`
	// MentionOnCall makes channel alerts ping the humans the escalation policy
	// would page first (`<@U123ABC>`), so a channel message tells the
	// responsible person it is theirs.
	//
	// Zero value is deliberately false: every integration stored before this
	// field existed has no such key in its settings JSON, decodes to false, and
	// keeps behaving exactly as before — no backfill, no migration. New Slack
	// integrations get `true` written explicitly by the install flow (see
	// slack.Service.createOrUpdateConnection).
	MentionOnCall bool `json:"mention_on_call"`
	// CommentIngestion selects how inbound Slack thread replies are treated:
	//
	//   - SlackCommentIngestionExplicit (default, and the meaning of an empty
	//     value): only an explicit `/comment` becomes an incident comment.
	//     Triage chatter in the thread — "lunch?", "who's on call?" — stays
	//     chatter instead of becoming permanent incident-timeline content.
	//   - SlackCommentIngestionAll: every human thread reply is ingested, the
	//     historical behavior, kept for teams that want it.
	//
	// Zero value is deliberately the safe one: an integration stored before
	// this field existed decodes to "" and therefore stops over-capturing,
	// which is the whole point of the change.
	CommentIngestion string `json:"comment_ingestion,omitempty"`
}

// SlackScopeIMHistory is the bot scope Slack requires before it will deliver
// `message.im` — a direct message to the bot. Without it a DM is not merely
// ignored, it never arrives.
const SlackScopeIMHistory = "im:history"

// DMCaptureAvailable reports whether this workspace's install granted the scope
// needed to receive direct messages.
//
// Slack DOES NOT GRANT NEW SCOPES TO EXISTING INSTALLS: a workspace that
// connected before im:history was requested keeps its old grant until someone
// re-runs the install. That is a user-visible migration, not a deploy, so the
// state is surfaced (in the integration UI, in the docs, and as a gauge) rather
// than left to look like an empty inbox.
func (s *SlackSettings) DMCaptureAvailable() bool {
	if s == nil {
		return false
	}

	for _, scope := range s.Scopes {
		if strings.TrimSpace(scope) == SlackScopeIMHistory {
			return true
		}
	}

	return false
}

// Slack comment-ingestion modes. See SlackSettings.CommentIngestion.
const (
	// SlackCommentIngestionExplicit ingests only `/comment` invocations.
	SlackCommentIngestionExplicit = "explicit"
	// SlackCommentIngestionAll ingests every human thread reply.
	SlackCommentIngestionAll = "all"
)

// IngestsAllThreadReplies reports whether this Slack integration captures
// every human thread reply as an incident comment. Anything other than an
// explicit "all" — including an absent value on a pre-existing row — means no.
func (s *SlackSettings) IngestsAllThreadReplies() bool {
	return s != nil && s.CommentIngestion == SlackCommentIngestionAll
}

// ToJSONMap converts SlackSettings to JSONMap for storage.
func (s *SlackSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// SlackSettingsFromJSONMap parses SlackSettings from a JSONMap.
func SlackSettingsFromJSONMap(m JSONMap) (*SlackSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var s SlackSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}

	return &s, nil
}

// DiscordSettings represents Discord-specific settings stored in the Settings
// JSONB. It covers BOTH Discord modes, and which one a connection is in is a
// function of the data, never of a separate connection type:
//
//   - Webhook mode: only WebhookURL is set. It needs no Discord application,
//     so it is the transport for every instance without the bot (most
//     self-hosted ones), and every integration created before the bot. The
//     sender posts to the webhook whenever no bot destination resolves.
//   - Bot mode: GuildID + ChannelID are set (written by the bot install flow).
//     Threads, message edits, the Acknowledge button, mentions and inbound
//     comments are only available here.
//
// No credential lives in this blob: the bot token is instance-level system
// config (`auth.discord.bot_token`), exactly like the Teams bot's Entra app
// secret, so a stolen settings blob grants nothing.
//
//nolint:tagliatelle // JSON tags must match Discord webhook field names
type DiscordSettings struct {
	// WebhookURL is the one-way webhook mode: a Discord channel webhook
	// (https://discord.com/api/webhooks/<id>/<token>). Used when no bot
	// destination resolves. Kept first and unchanged so a pre-bot row decodes
	// exactly as it always did.
	WebhookURL string `json:"webhook_url,omitempty"`

	// GuildID / GuildName identify the Discord server the bot was installed
	// into. GuildID is the identity the org mapping is keyed on (see
	// organization_providers, ProviderTypeDiscord).
	GuildID   string `json:"guild_id,omitempty"`
	GuildName string `json:"guild_name,omitempty"`

	// BotUserID is the application's own user id inside the guild, used to
	// recognize "this message is ours" on the Gateway.
	BotUserID string `json:"bot_user_id,omitempty"`

	// ChannelID / ChannelName are the default notification destination — the
	// Discord counterpart of SlackSettings.ChannelID.
	ChannelID   string `json:"channel_id,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`

	// InstalledByUserID records the Discord user who performed the install.
	InstalledByUserID string `json:"installed_by_user_id,omitempty"`

	// MentionOnCall makes channel alerts ping the humans the escalation policy
	// would page first (`<@123>`). Zero value is deliberately false so every
	// integration stored before this field existed keeps behaving exactly as
	// before; the bot install flow writes `true` explicitly for new installs.
	MentionOnCall bool `json:"mention_on_call,omitempty"`

	// CommentIngestion selects how inbound Discord thread replies are treated,
	// with the same explicit/all semantics as SlackSettings.CommentIngestion.
	// Zero value ("") means explicit — the safe direction.
	CommentIngestion string `json:"comment_ingestion,omitempty"`

	// DMUserID names the member this integration DMs instead of posting to a
	// guild channel. When it is set, ChannelID holds the DM CHANNEL id that
	// POST /users/@me/channels returned for that user — so every existing
	// sender path keeps addressing ChannelID and needs no new concept of a
	// destination.
	//
	// It is stored alongside ChannelID rather than instead of it for two
	// reasons: the picker must be able to say WHO the destination is (a DM
	// channel id is an opaque number), and the sender must be able to tell a DM
	// apart from a guild channel, because a DM cannot host threads.
	//
	// Zero value is empty, so every integration stored before this field existed
	// is a channel destination and behaves exactly as before.
	DMUserID string `json:"dm_user_id,omitempty"`
}

// Discord comment-ingestion modes. Deliberately the same string values as the
// Slack ones so an operator reading two settings blobs sees one vocabulary.
const (
	// DiscordCommentIngestionExplicit ingests only `/solidping comment`.
	DiscordCommentIngestionExplicit = "explicit"
	// DiscordCommentIngestionAll ingests every human thread reply.
	DiscordCommentIngestionAll = "all"
)

// UsesBot reports whether this connection is in bot mode. A guild and a target
// channel are both required: a guild with no channel has nowhere to post. When
// it is false the sender delivers through WebhookURL if one is set, and
// otherwise fails with a "no destination" configuration error.
func (ds *DiscordSettings) UsesBot() bool {
	return ds != nil && ds.GuildID != "" && ds.ChannelID != ""
}

// IsDM reports whether this integration's destination is a member's direct
// messages rather than a guild channel.
//
// Load-bearing in the sender: a DM channel (Discord type 1) rejects thread
// creation, so every thread operation must be skipped for one, and follow-ups
// posted as plain messages referencing the original instead. It also suppresses
// mention_on_call — a DM already has exactly one reader, so pinging them inside
// their own private conversation is noise, not signal.
func (ds *DiscordSettings) IsDM() bool {
	return ds != nil && ds.DMUserID != ""
}

// IngestsAllThreadReplies reports whether this Discord integration captures
// every human thread reply as an incident comment. Anything other than an
// explicit "all" — including an absent value on a pre-existing row — means no.
func (ds *DiscordSettings) IngestsAllThreadReplies() bool {
	return ds != nil && ds.CommentIngestion == DiscordCommentIngestionAll
}

// ToJSONMap converts DiscordSettings to JSONMap for storage.
func (ds *DiscordSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(ds)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// DiscordSettingsFromJSONMap parses DiscordSettings from a JSONMap.
func DiscordSettingsFromJSONMap(m JSONMap) (*DiscordSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var ds DiscordSettings
	if err := json.Unmarshal(data, &ds); err != nil {
		return nil, err
	}

	return &ds, nil
}

// MSTeamsSettings represents Microsoft Teams-specific settings stored in the
// Settings JSONB. WebhookURL is the Teams Workflow ("When a Teams webhook
// request is received") URL — the legacy Office 365 Connector format is not
// supported. Uses webhook_url (matching Discord, see DiscordSettings above)
// end-to-end on both the frontend form and this Go struct tag; unlike
// googlechat/mattermost, there is no key mismatch here by design.
//
//nolint:tagliatelle // JSON tag matches Discord's webhook field naming convention
type MSTeamsSettings struct {
	WebhookURL string `json:"webhook_url"`
}

// ToJSONMap converts MSTeamsSettings to JSONMap for storage.
func (ms *MSTeamsSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(ms)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// MSTeamsSettingsFromJSONMap parses MSTeamsSettings from a JSONMap.
func MSTeamsSettingsFromJSONMap(m JSONMap) (*MSTeamsSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var ms MSTeamsSettings
	if err := json.Unmarshal(data, &ms); err != nil {
		return nil, err
	}

	return &ms, nil
}

// MSTeamsDestination is a single captured Bot Framework conversation
// reference — the Teams equivalent of a Slack channel in the destinations
// picker. `ID` is the Bot Framework conversation id (for a channel-scoped
// install this is the channel's thread id), `ServiceURL` is the regional Bot
// Connector base URL that conversation must be addressed through, and
// `TeamID` / `TeamName` carry the owning team so the dashboard can group
// channels per team.
//
//nolint:tagliatelle // snake_case matches the settings JSONB convention (see SlackSettings)
type MSTeamsDestination struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	TeamID     string `json:"team_id,omitempty"`
	TeamName   string `json:"team_name,omitempty"`
	ServiceURL string `json:"service_url,omitempty"`
	// Type is "channel" today. Personal-scope DMs are phase 2 and would add
	// "personal" here without changing the shape.
	Type string `json:"type,omitempty"`
}

// MSTeamsBotSettings represents the settings JSONB of a `msteams-bot`
// connection. It is the Teams analog of SlackSettings: TenantID replaces
// TeamID as the workspace identity, and Destinations holds the conversation
// references captured when the bot was added to a team/channel (Teams has no
// "list all channels" API for a bot, so destinations are accumulated from
// install/conversationUpdate activities rather than fetched on demand).
//
// No credential lives here: the Entra app id/secret are instance-level system
// config (SaaS: SolidPing's multi-tenant app; self-hosted: the operator's own),
// so a stolen settings blob grants nothing. `app_secret` is still registered in
// credentials.ConnectionSecretFields as defense in depth for any future
// per-connection override.
//
//nolint:tagliatelle // snake_case matches the settings JSONB convention (see SlackSettings)
type MSTeamsBotSettings struct {
	TenantID   string `json:"tenant_id"`
	TenantName string `json:"tenant_name,omitempty"`
	// BotID is the bot's own Bot Framework user id inside this tenant
	// (`28:<app-id>`), used to recognize "the member added is us".
	BotID string `json:"bot_id,omitempty"`
	// AppID records which Entra app performed the install, so a credential
	// rotation that changes the app id is visible rather than silent.
	AppID string `json:"app_id,omitempty"`
	// ServiceURL is the tenant's regional Bot Connector base URL, captured at
	// install and refreshed on every inbound activity.
	ServiceURL string `json:"service_url,omitempty"`
	// ChannelID / ChannelName / TeamID are the default notification
	// destination — the Teams counterpart of SlackSettings.ChannelID.
	ChannelID   string `json:"channel_id,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`
	TeamID      string `json:"team_id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`

	InstalledByUserID string `json:"installed_by_user_id,omitempty"`
	// UninstalledAt is set (RFC3339) when the tenant removes the app. The row
	// is kept so the dashboard can render "uninstalled — reinstall to resume"
	// instead of the integration silently vanishing.
	UninstalledAt string `json:"uninstalled_at,omitempty"`

	Destinations []MSTeamsDestination `json:"destinations,omitempty"`
}

// HasDestination reports whether conversationID is one of the conversation
// references this connection actually captured from Bot Framework.
//
// This is the authorization rule for every destination selection, wherever it
// is made: the dashboard PATCH, the per-check override, and the in-band
// `config default-channel` command all funnel through it. A Teams conversation
// id is discoverable (it appears in "Get link to channel" URLs), so treating
// one as usable just because a client named it would let an org post into a
// channel belonging to a different tenant — the same "asserted vs proven
// identifier" mistake that made tenant_id exploitable.
func (s *MSTeamsBotSettings) HasDestination(conversationID string) bool {
	if conversationID == "" {
		return false
	}

	for i := range s.Destinations {
		if s.Destinations[i].ID == conversationID {
			return true
		}
	}

	return false
}

// FindDestination returns the captured conversation reference with this id.
func (s *MSTeamsBotSettings) FindDestination(conversationID string) *MSTeamsDestination {
	for i := range s.Destinations {
		if s.Destinations[i].ID == conversationID {
			return &s.Destinations[i]
		}
	}

	return nil
}

// ToJSONMap converts MSTeamsBotSettings to JSONMap for storage.
func (s *MSTeamsBotSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// MSTeamsBotSettingsFromJSONMap parses MSTeamsBotSettings from a JSONMap.
func MSTeamsBotSettingsFromJSONMap(m JSONMap) (*MSTeamsBotSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var s MSTeamsBotSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}

	return &s, nil
}

// Freebox pairing status values that live in FreeboxSettings.Status. They are
// declared here (rather than in the integrations/freebox package) so model
// callers — channel forms, list responses, audit logs — can branch on them
// without importing the higher-level integration package.
const (
	FreeboxStatusPairing = "pairing"
	FreeboxStatusGranted = "granted"
	FreeboxStatusDenied  = "denied"
	FreeboxStatusTimeout = "timeout"
)

// FreeboxSettings represents the public (queryable) side of a Freebox
// integration connection's Settings JSONB. The matching secret — the
// permanent app_token granted by the Freebox after LCD approval — lives
// encrypted in SettingsPrivate under the "appToken" key.
type FreeboxSettings struct {
	BaseURL    string `json:"baseUrl"`              // e.g. "http://mafreebox.freebox.fr"
	AppID      string `json:"appId"`                // "io.solidping"
	DeviceName string `json:"deviceName,omitempty"` // user-visible label on the Freebox admin
	TrackID    int    `json:"trackId,omitempty"`    // only set while pairing; cleared on grant
	Status     string `json:"status,omitempty"`     // pairing | granted | denied | timeout
}

// ToJSONMap converts FreeboxSettings to JSONMap for storage.
func (fs *FreeboxSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(fs)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// FreeboxSettingsFromJSONMap parses FreeboxSettings from a JSONMap.
func FreeboxSettingsFromJSONMap(m JSONMap) (*FreeboxSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var fs FreeboxSettings
	if err := json.Unmarshal(data, &fs); err != nil {
		return nil, err
	}

	return &fs, nil
}

// FreeboxPrivateSettings carries the encrypted secret half of a Freebox
// connection. The app_token is permanent across Freebox reboots; we only
// ever store it once, on a successful pairing grant.
type FreeboxPrivateSettings struct {
	AppToken string `json:"appToken"`
}

// KubernetesSettings is the public (queryable) side of a Kubernetes cluster
// connection's Settings JSONB. The matching secret — a bearer token or a
// pasted kubeconfig — lives encrypted in SettingsPrivate under the "token" /
// "kubeconfig" keys (see KubernetesPrivateSettings). An in-cluster connection
// (InCluster=true) stores no secret and is resolved via the mounted service
// account at connect time.
//
// Security (spec 2026-10-16-05): a kubeconfig whose user carries an `exec`
// credential plugin or an `auth-provider` block is rejected at save time and
// when a client is built (integrations/kubernetes.ValidateKubeconfigSafe), and
// InCluster is refused unless the deployment sets SP_K8S_ALLOW_IN_CLUSTER.
//
//nolint:tagliatelle // keep the TLS acronym uppercase (matches spec + kubeconfig).
type KubernetesSettings struct {
	// APIServer is the cluster API server URL (e.g. "https://10.0.0.1:6443").
	// Empty when InCluster is true.
	APIServer string `json:"apiServer,omitempty"`
	// CACert is the PEM-encoded cluster CA bundle used to verify the API
	// server certificate. Optional; ignored when InsecureSkipTLSVerify is set.
	CACert string `json:"caCert,omitempty"`
	// InsecureSkipTLSVerify disables API-server certificate verification.
	// Use only for clusters with self-signed certs you cannot pin.
	InsecureSkipTLSVerify bool `json:"insecureSkipTLSVerify,omitempty"`
	// InCluster resolves the connection from the pod's mounted service-account
	// token (rest.InClusterConfig). Only works when solidping runs inside the
	// target cluster; needs no stored secret. Gated by the operator opt-in
	// SP_K8S_ALLOW_IN_CLUSTER (default off).
	InCluster bool `json:"inCluster,omitempty"`
}

// ToJSONMap converts KubernetesSettings to JSONMap for storage.
func (ks *KubernetesSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(ks)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// KubernetesSettingsFromJSONMap parses KubernetesSettings from a JSONMap.
func KubernetesSettingsFromJSONMap(m JSONMap) (*KubernetesSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var ks KubernetesSettings
	if err := json.Unmarshal(data, &ks); err != nil {
		return nil, err
	}

	return &ks, nil
}

// KubernetesPrivateSettings carries the encrypted secret half of a Kubernetes
// cluster connection. Exactly one of Token or Kubeconfig is set for a remote
// connection; both are empty for an in-cluster connection.
type KubernetesPrivateSettings struct {
	// Token is a bearer token (typically a service-account token) presented to
	// the API server.
	Token string `json:"token,omitempty"`
	// Kubeconfig is a full kubeconfig YAML document that resolves to an API
	// server + credentials. Takes precedence over Token when set.
	Kubeconfig string `json:"kubeconfig,omitempty"`
}

// KubernetesPrivateSettingsFromMap parses the decrypted secret half from a
// plaintext map (the shape returned by credentials.DecryptForOrg or the
// plaintext fallback on Settings).
func KubernetesPrivateSettingsFromMap(decrypted map[string]any) *KubernetesPrivateSettings {
	priv := &KubernetesPrivateSettings{}
	if v, ok := decrypted["token"].(string); ok {
		priv.Token = v
	}

	if v, ok := decrypted["kubeconfig"].(string); ok {
		priv.Kubeconfig = v
	}

	return priv
}

// TwilioSettings is the public (queryable) side of a Twilio connection's
// Settings JSONB. The matching secret — the account auth token — lives
// encrypted in SettingsPrivate under the "auth_token" key (see
// connectionSecretFields). Exactly one of FromNumber / MessagingServiceSID is
// set for SMS; VoiceFromNumber (optional) enables voice calls; ToNumbers are
// shared recipients for direct-channel (registry-path) sends. Region is
// public/non-secret: it picks which Twilio API host requests go to (see
// twilio.BaseURLForRegion) but carries no credential material itself.
//
//nolint:tagliatelle // JSON keys match the Twilio settings wire format (snake_case).
type TwilioSettings struct {
	AccountSID          string   `json:"account_sid"`
	AuthToken           string   `json:"auth_token,omitempty"`
	FromNumber          string   `json:"from_number,omitempty"`
	MessagingServiceSID string   `json:"messaging_service_sid,omitempty"`
	VoiceFromNumber     string   `json:"voice_from_number,omitempty"`
	ToNumbers           []string `json:"to_numbers,omitempty"`
	// Region is the Twilio regional edition this account was provisioned in
	// ("" or "us1" = the default global/US1 edge, "ie1" = Ireland, "au1" =
	// Australia, ...). Empty behaves exactly as before this field existed.
	Region string `json:"region,omitempty"`
}

// ToJSONMap converts TwilioSettings to JSONMap for storage.
func (ts *TwilioSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(ts)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// TwilioSettingsFromJSONMap parses TwilioSettings from a JSONMap. The map is
// expected to be the decrypt-and-merged Settings (auth_token present).
func TwilioSettingsFromJSONMap(m JSONMap) (*TwilioSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var ts TwilioSettings
	if err := json.Unmarshal(data, &ts); err != nil {
		return nil, err
	}

	return &ts, nil
}

// SMSFactorSettings is the public (queryable) side of an SMS Factor
// connection's Settings JSONB. The API token lives encrypted in
// SettingsPrivate under the "token" key (see connectionSecretFields). Sender
// is the optional alphanumeric sender registered on the SMS Factor account;
// ToNumbers are the shared E.164 recipients for direct-channel sends.
//
//nolint:tagliatelle // JSON keys match the phone-connection settings wire format (snake_case).
type SMSFactorSettings struct {
	Token     string   `json:"token,omitempty"`
	Sender    string   `json:"sender,omitempty"`
	ToNumbers []string `json:"to_numbers,omitempty"`
}

// ToJSONMap converts SMSFactorSettings to JSONMap for storage.
func (ss *SMSFactorSettings) ToJSONMap() (JSONMap, error) {
	data, err := json.Marshal(ss)
	if err != nil {
		return nil, err
	}

	var m JSONMap
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}

	return m, nil
}

// SMSFactorSettingsFromJSONMap parses SMSFactorSettings from a JSONMap. The
// map is expected to be the decrypt-and-merged Settings (token present).
func SMSFactorSettingsFromJSONMap(m JSONMap) (*SMSFactorSettings, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	var ss SMSFactorSettings
	if err := json.Unmarshal(data, &ss); err != nil {
		return nil, err
	}

	return &ss, nil
}
