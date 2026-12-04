package config

import "strings"

// DiscordOAuthConfig contains Discord OAuth configuration.
type DiscordOAuthConfig struct {
	Enabled      bool   `koanf:"enabled"`
	ClientID     string `koanf:"client_id"`
	ClientSecret string `koanf:"client_secret"`
	BotToken     string `koanf:"bot_token"`
	// PublicKey is the application's Ed25519 public key (hex), used to verify
	// every inbound interactions request. Discord DEACTIVATES an interactions
	// endpoint whose signature checks fail its probes, so this is mandatory
	// for the bot's buttons and slash commands — not an optional hardening.
	PublicKey string `koanf:"public_key"`
	// GatewayEnabled toggles the Discord Gateway (outgoing WebSocket)
	// supervisor. It is what makes inbound thread replies and mention commands
	// possible at all: Discord has no HTTP event subscription for plain
	// messages. Default false — it needs the privileged MESSAGE_CONTENT
	// intent, which Discord gates behind review once an app reaches 100 guilds.
	GatewayEnabled bool `koanf:"gateway_enabled"`
}

// Paths Discord redirects back to, appended to SP_BASE_URL. Login and the bot
// install are two flows on one Discord application and each needs its own
// entry under OAuth2 > Redirects. Every place that builds or displays one of
// these goes through the helpers below, so they cannot drift apart.
const (
	DiscordLoginCallbackPath = "/api/v1/auth/discord/callback"
	DiscordInstallOAuthPath  = "/api/v1/integrations/discord/oauth"
	DiscordInteractionsPath  = "/api/v1/integrations/discord/interactions"

	// EnvDiscordRedirectURL was read into a field nothing used. It is gone;
	// setting it only logs a startup warning.
	EnvDiscordRedirectURL = "SP_DISCORD_REDIRECT_URL"

	// DefaultBaseURL is the SP_BASE_URL a fresh install starts with.
	DefaultBaseURL = "http://localhost:4000"

	// DefaultJWTSecret is the public placeholder auth.jwt_secret starts with. It
	// is never a real secret: nothing may be derived from it.
	DefaultJWTSecret = "change-me-in-production"

	// DevJWTSecret is the publicly-known constant the repository's development
	// docker-compose.dev.yml ships. Like DefaultJWTSecret it is never a real secret:
	// an operator who copies the dev compose into production must not end up
	// with a world-readable JWT signing key, so it is treated as a placeholder
	// too (see IsPlaceholderJWTSecret).
	DevJWTSecret = "dev-secret-change-in-production"

	// DocsJWTSecret and DocsJWTSecretLong are the example values the
	// configuration docs used to publish as copy-paste examples. Anyone who
	// reads the docs knows them, so a copy that reached production is treated
	// as a placeholder and replaced at the next boot.
	DocsJWTSecret     = "your-secure-random-secret"
	DocsJWTSecretLong = "your-secure-random-secret-at-least-32-chars"

	// MinJWTSecretLength is the length, in bytes, below which a configured JWT
	// secret is logged as weak at startup. It is not enforced: refusing a short
	// secret an operator relies on would lock them out.
	MinJWTSecretLength = 32
)

// KnownPlaceholderJWTSecrets lists the non-empty publicly-known JWT secret
// values IsPlaceholderJWTSecret refuses. The docs lint test greps the docs for
// them so a new example cannot reintroduce one.
func KnownPlaceholderJWTSecrets() []string {
	return []string{DefaultJWTSecret, DevJWTSecret, DocsJWTSecret, DocsJWTSecretLong}
}

// IsShortJWTSecret reports whether a real (non-placeholder) secret is shorter
// than MinJWTSecretLength bytes.
func IsShortJWTSecret(secret string) bool {
	return !IsPlaceholderJWTSecret(secret) && len(secret) < MinJWTSecretLength
}

// IsPlaceholderJWTSecret reports whether secret is empty or one of the
// publicly-known placeholder values that must never sign tokens or derive
// secrets. Every guard that refuses to trust the JWT secret (startup
// auto-generation, OVH DLR token derivation, ...) uses this one predicate so
// a new known-unsafe constant is refused everywhere at once.
func IsPlaceholderJWTSecret(secret string) bool {
	switch secret {
	case "", DefaultJWTSecret, DevJWTSecret, DocsJWTSecret, DocsJWTSecretLong:
		return true
	default:
		return false
	}
}

// DiscordLoginRedirectURI is the redirect URI for "Sign in with Discord".
func DiscordLoginRedirectURI(baseURL string) string { return baseURL + DiscordLoginCallbackPath }

// DiscordInstallRedirectURI is the redirect URI for the bot install.
func DiscordInstallRedirectURI(baseURL string) string { return baseURL + DiscordInstallOAuthPath }

// DiscordInteractionsURL is the Interactions Endpoint URL.
func DiscordInteractionsURL(baseURL string) string { return baseURL + DiscordInteractionsPath }

// Environment-variable names for the Discord settings, used to name the
// missing ones in the boot warning. Operators read env vars (or the matching
// system parameters), never the koanf keys.
const (
	EnvDiscordClientID     = "SP_DISCORD_CLIENT_ID"
	EnvDiscordClientSecret = "SP_DISCORD_CLIENT_SECRET"
	EnvDiscordBotToken     = "SP_DISCORD_BOT_TOKEN"
	EnvDiscordPublicKey    = "SP_DISCORD_PUBLIC_KEY"
)

// LoginConfigured reports whether "Sign in with Discord" can complete.
//
// This is the OAuth *login* provider only: a client id and secret are all an
// authorization-code exchange needs. It is deliberately a weaker rule than
// BotConfigured — production ran for months with exactly these three values,
// and sign-in worked.
func (c *DiscordOAuthConfig) LoginConfigured() bool {
	return c.Enabled &&
		strings.TrimSpace(c.ClientID) != "" &&
		strings.TrimSpace(c.ClientSecret) != ""
}

// BotConfigured reports whether the Discord *bot* can complete an install and
// serve interactions.
//
// It needs everything login needs plus the two values that only the bot half
// uses: the bot token (every REST call the bot makes) and the application's
// Ed25519 public key (every inbound interaction is signature-verified, and
// Discord deactivates an endpoint whose signature checks fail its probes).
//
// This is the single definition. Nothing that starts an install round trip —
// a mounted route, a minted URL, a rendered button — may gate on anything
// else: a user must never be sent to Discord for an install this deployment
// cannot finish.
func (c *DiscordOAuthConfig) BotConfigured() bool {
	return c.LoginConfigured() &&
		strings.TrimSpace(c.BotToken) != "" &&
		strings.TrimSpace(c.PublicKey) != ""
}

// MissingBotConfigKeys lists the settings the bot needs and does not have, by
// env-var name, in the order an operator would provision them. Empty when
// BotConfigured() is true; empty too when Discord is disabled outright, since
// nothing is missing from a feature nobody asked for.
func (c *DiscordOAuthConfig) MissingBotConfigKeys() []string {
	if !c.Enabled || c.BotConfigured() {
		return nil
	}

	var missing []string

	candidates := [...][2]string{
		{EnvDiscordClientID, c.ClientID},
		{EnvDiscordClientSecret, c.ClientSecret},
		{EnvDiscordBotToken, c.BotToken},
		{EnvDiscordPublicKey, c.PublicKey},
	}

	for i := range candidates {
		if strings.TrimSpace(candidates[i][1]) == "" {
			missing = append(missing, candidates[i][0])
		}
	}

	return missing
}
