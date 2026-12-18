package credentials

// Connection and provider settings carry secrets in the same shape as
// checker configs (a JSON map at rest), so we reuse SplitConfig/MergeConfig
// for them. The difference is that connections/providers don't go through
// the checker registry — there's no per-type Config interface to hang
// SecretFields() on. So we keep a small registry here, keyed by the
// type-string, listing the secret keys for each.

import "github.com/fclairamb/solidping/server/internal/db/models"

// Common secret-key constants.
const (
	providerKeyClientSecret = "client_secret"
	secretKeyAuthToken      = "auth_token"
	secretKeyToken          = "token"
)

// connectionSecretFields enumerates the secret JSON keys for each
// IntegrationConnection.Settings shape.
//
// URL fields are intentionally NOT secret: webhook `url` and the
// `webhook_url` of Discord / GoogleChat / Mattermost / MSTeams / SlackWebhook stay in the
// public `settings` JSONB so the dashboard can render them on the edit form.
// The threat model (DB-theft only, see server/AGENTS.md) doesn't require
// encrypting endpoint URLs.
//
//nolint:gochecknoglobals // registry of secret-key declarations; treated as a constant lookup table
var connectionSecretFields = map[models.ConnectionType][]string{
	models.ConnectionTypeSlack: {"access_token"},
	// Webhook: secretHeaders is the map of custom headers sealed at rest (a
	// SIEM collector's Authorization, spec 2026-12-16-02); the plain
	// `headers` map stays public.
	models.ConnectionTypeWebhook: {secretKeyAuthToken, "signingSecret", "signingSecretPrevious", "secretHeaders"},
	// OTLP logs: the sealed request headers (the vendor API key). The URL,
	// plain headers, compression and service name stay public.
	models.ConnectionTypeOTLPLogs: {"secretHeaders"},
	// Syslog: the PEM private key of mutual TLS. The certificates, host and
	// message settings stay public.
	models.ConnectionTypeSyslog: {"clientKey"},
	models.ConnectionTypeEmail:  {"smtp_password"},
	// ntfy: auth_token is the canonical key. accessToken is the legacy name
	// the sender read from 2026-03-29 to 2026-10-09 and still reads as a
	// fallback, so it is a live bearer credential too.
	models.ConnectionTypeNtfy: {secretKeyAuthToken, "accessToken"},
	// Gotify: the application token. server_url stays public (self-hosted
	// endpoint URL, same reasoning as the webhook/Discord/GoogleChat/
	// Mattermost/MSTeams URLs above).
	models.ConnectionTypeGotify: {"app_token"},
	// WAHA: the optional WAHA server API key (X-Api-Key). server_url, session
	// and chat_id stay public so the dashboard can render them on the edit form.
	models.ConnectionTypeWaha: {"api_key"},
	// MQTT: the broker password. broker_url, username and topic stay public.
	models.ConnectionTypeMQTT: {"password"},
	// Matrix: the bot/dedicated user's access token. homeserverUrl and roomId
	// stay public so the dashboard can render them on the edit form (same
	// reasoning as the webhook/Discord/GoogleChat/Mattermost/MSTeams URLs
	// above).
	models.ConnectionTypeMatrix: {"accessToken"},
	// Zulip: the bot's API key. site_url, bot_email and stream stay public so
	// the dashboard can render them on the edit form (same reasoning as the
	// webhook/Discord/GoogleChat/Mattermost/MSTeams URLs above).
	models.ConnectionTypeZulip: {"api_key"},
	// Telegram-bot: the org's own @BotFather token. chat_id, thread_id, format
	// and silent stay public so the dashboard can render them on the edit form
	// (same reasoning as the webhook URLs above).
	models.ConnectionTypeTelegramBot: {"bot_token"},
	// PagerDuty: the Events API v2 integration (routing) key. There is no
	// OAuth, REST API v2 or schedule import — see server/AGENTS.md.
	models.ConnectionTypePagerduty: {"routing_key"},
	models.ConnectionTypePushover:  {"user_key", "api_token"},
	models.ConnectionTypeFreebox:   {"appToken"},
	// Kubernetes cluster credentials: a bearer token or a pasted kubeconfig.
	// The API server URL and CA cert stay public (endpoint URLs are not secret
	// under the DB-theft-only threat model — same as webhook URLs above).
	models.ConnectionTypeKubernetes: {secretKeyToken, "kubeconfig"},
	// Twilio: only the account auth token is secret. The account SID, from /
	// messaging-service identifiers and recipient numbers stay public so the
	// dashboard can render them on the edit form.
	models.ConnectionTypeTwilio: {secretKeyAuthToken},
	// SMS Factor: only the API token is secret. The sender and recipient
	// numbers stay public so the dashboard can render them on the edit form.
	models.ConnectionTypeSMSFactor: {secretKeyToken},
	// Microsoft Teams bot: credentials normally live in system config (one
	// Entra app per instance), so a connection's settings hold no secret in
	// the standard flow. `app_secret` is registered anyway so that any future
	// per-connection credential override is encrypted at rest by default
	// rather than silently landing in the public settings JSONB. Tenant id,
	// service URL and conversation references stay public — the dashboard
	// renders them on the setup page.
	models.ConnectionTypeMSTeamsBot: {"app_secret"},
	// A2A (AI agent): the bearer token or the API key value. The Agent Card
	// URL, the auth mode, the API key header name and the instructions stay
	// public so the dashboard can render them on the edit form.
	models.ConnectionTypeA2A: {secretKeyToken, "api_key_value"},
}

// ConnectionSecretFields returns the secret keys for a connection type.
// Returns nil for unknown types — callers should treat that as "no secrets
// declared", which is the safe default (encryption opt-in per type).
func ConnectionSecretFields(connType models.ConnectionType) []string {
	fields, ok := connectionSecretFields[connType]
	if !ok {
		return nil
	}

	out := make([]string, len(fields))
	copy(out, fields)

	return out
}

// providerSecretFields enumerates the secret keys for each
// OrganizationProvider.Metadata shape. OAuth client secrets dominate this
// list — once stored, the dashboard never echoes them back.
//
//nolint:gochecknoglobals // registry of secret-key declarations; treated as a constant lookup table
var providerSecretFields = map[models.ProviderType][]string{
	models.ProviderTypeGoogle:    {providerKeyClientSecret},
	models.ProviderTypeGitHub:    {providerKeyClientSecret},
	models.ProviderTypeGitLab:    {providerKeyClientSecret},
	models.ProviderTypeMicrosoft: {providerKeyClientSecret},
	models.ProviderTypeOIDC:      {providerKeyClientSecret},
}

// ProviderSecretFields returns the secret keys for a provider type. Same
// nil-on-unknown contract as ConnectionSecretFields.
func ProviderSecretFields(providerType models.ProviderType) []string {
	fields, ok := providerSecretFields[providerType]
	if !ok {
		return nil
	}

	out := make([]string, len(fields))
	copy(out, fields)

	return out
}

// connectionURLCredentialFields enumerates, per IntegrationConnection type, the
// public settings keys whose value is a URL that is itself a credential:
// whoever holds a Slack / Discord / Google Chat / Mattermost / Teams webhook
// URL can post into the channel. They stay in plain text at rest (see
// connectionSecretFields), but only an org admin reads them in full over the
// API: everybody else gets the scheme and host (spec 2026-12-18-13).
//
// zulip.site_url, ntfy.server_url and gotify.server_url are server addresses,
// not credentials (their token is a sealed key), so they are not listed.
//
//nolint:gochecknoglobals // registry of credential-key declarations; treated as a constant lookup table
var connectionURLCredentialFields = map[models.ConnectionType][]string{
	models.ConnectionTypeDiscord:      {settingsKeyWebhookURL},
	models.ConnectionTypeGoogleChat:   {settingsKeyWebhookURL},
	models.ConnectionTypeMattermost:   {settingsKeyWebhookURL},
	models.ConnectionTypeMSTeams:      {settingsKeyWebhookURL},
	models.ConnectionTypeSlackWebhook: {settingsKeyWebhookURL},
	// The generic webhook URL can carry a token in its path or query.
	models.ConnectionTypeWebhook: {settingsKeyURL},
}

// connectionCredentialHeaderFields enumerates, per type, the public settings
// keys holding a map of HTTP headers whose values are shown to admins only
// (the names stay readable). The generic webhook's plain `headers` can carry
// an Authorization value set before secretHeaders existed.
//
//nolint:gochecknoglobals // registry of credential-key declarations; treated as a constant lookup table
var connectionCredentialHeaderFields = map[models.ConnectionType][]string{
	models.ConnectionTypeWebhook: {"headers"},
}

// Settings keys of the credential URLs: the chat webhook URL and the generic
// webhook URL.
const (
	settingsKeyWebhookURL = "webhook_url"
	settingsKeyURL        = "url"
)

// ConnectionURLCredentialFields returns the public settings keys of a
// connection type whose URL value is a credential, nil when it has none.
func ConnectionURLCredentialFields(connType models.ConnectionType) []string {
	return cloneFields(connectionURLCredentialFields[connType])
}

// ConnectionCredentialHeaderFields returns the public settings keys of a
// connection type holding a header map whose values are credentials, nil when
// it has none.
func ConnectionCredentialHeaderFields(connType models.ConnectionType) []string {
	return cloneFields(connectionCredentialHeaderFields[connType])
}

func cloneFields(fields []string) []string {
	if len(fields) == 0 {
		return nil
	}

	out := make([]string, len(fields))
	copy(out, fields)

	return out
}
