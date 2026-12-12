// Package publicconfig serves GET /api/v1/config: the unauthenticated,
// browser-safe configuration blob the dashboard reads at boot, before any
// login has happened.
//
// It is deliberately a *general-purpose* document rather than a
// PostHog-specific endpoint — future public feature flags join the same JSON
// object instead of minting an endpoint each.
//
// Hard rule: nothing marked Secret in the system-parameter registry may ever
// appear here, and nothing that is off may leak its configuration. In
// particular posthog.personal_api_key is never read by this package, and when
// PostHog is inactive the projectApiKey/host fields are OMITTED entirely
// (json omitempty on pointer/empty values), not emitted as empty strings — a
// self-hosted operator must be able to see at a glance that the feature is
// wholly unconfigured.
package publicconfig

import (
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// PostHogPublicConfig is the browser-safe view of the PostHog settings.
//
// Enabled is the resolved enablement rule (config.PostHogConfig.Active), NOT
// the raw posthog.enabled kill switch: a deployment with the switch on but no
// project key reports enabled=false, because nothing will in fact be captured.
// ProjectAPIKey and Host are present if and only if Enabled is true.
type PostHogPublicConfig struct {
	Enabled bool `json:"enabled"`
	// ProjectAPIKey is the public phc_… browser key. Absent when disabled.
	ProjectAPIKey string `json:"projectApiKey,omitempty"`
	// Host is the api_host the dashboard posts events to. It defaults to the
	// first-party proxy path (see config.PostHogProxyPath). Absent when disabled.
	Host string `json:"host,omitempty"`
	// UIHost is posthog-js ui_host, present only when Host is the first-party
	// proxy path so toolbar and "view in PostHog" links still resolve to the
	// PostHog app. Absent when disabled or when an operator set an explicit host.
	UIHost string `json:"uiHost,omitempty"`
	// RequireConsent tells the dashboard to ask the visitor before loading
	// posthog-js (posthog.require_consent). Absent when disabled.
	RequireConsent *bool `json:"requireConsent,omitempty"`
}

// WhatsAppPublicConfig is the browser-safe view of the instance's WhatsApp
// capability. It is a single boolean by design: the dashboard only needs to
// know whether to offer the WhatsApp contact type and severity channel. No
// credential, phone-number id, WABA id or template name is ever exposed —
// those are operator-side facts a browser has no business learning.
//
// Enabled is the resolved config.WhatsAppConfig.Active() rule, NOT the raw
// whatsapp.enabled kill switch: an instance with the switch on but no access
// token reports enabled=false, because nothing would in fact be delivered.
type WhatsAppPublicConfig struct {
	Enabled bool `json:"enabled"`
}

// TelegramPublicConfig is the browser-safe view of the instance's Telegram
// capability.
//
// Enabled is the resolved config.TelegramConfig.Active() rule, NOT the raw
// telegram.enabled kill switch. BotUsername is emitted ONLY when enabled
// (omitempty): it is not a secret — anyone can find the bot in Telegram — but
// an operator must be able to see at a glance that an unconfigured instance
// emits nothing at all. The bot *token* and the webhook secret never appear
// here under any circumstance.
type TelegramPublicConfig struct {
	Enabled bool `json:"enabled"`
	// BotUsername is the bot's @username without the '@', which the dashboard
	// needs to build the `https://t.me/<botUsername>?start=<token>` deep link.
	BotUsername string `json:"botUsername,omitempty"`
	// LoginEnabled reports that Sign in with Telegram is on, which makes a
	// connected chat a sign-in method: the dashboard then asks for the
	// current password before minting a connect link (spec 2026-11-13-03).
	LoginEnabled bool `json:"loginEnabled,omitempty"`
}

// SMSPublicConfig is the browser-safe view of the instance's SERVER-PROVIDED
// SMS and voice capability — the mode an org gets when it has not brought its
// own provider account.
//
// Enabled / VoiceEnabled are the resolved config.SMSConfig.Active() /
// config.VoiceConfig.Active() rules, NOT the raw kill switches: an instance
// with the switch on but no credentials reports false, because nothing would
// in fact be delivered.
//
// Sender and Provider are emitted only when enabled. Neither is a secret:
// the sender is the string every recipient's handset displays, and the
// provider name is an operator-side fact the dashboard needs to explain what
// "server-provided" means on this deployment. No key, token, consumer key or
// service name ever appears here under any circumstance.
type SMSPublicConfig struct {
	Enabled bool `json:"enabled"`
	// Sender is the instance-wide sender identity (E.164 or an alphanumeric
	// sender). There is deliberately no per-org override on this path.
	Sender string `json:"sender,omitempty"`
	// Provider is "twilio" or "ovh".
	Provider string `json:"provider,omitempty"`
	// VoiceEnabled reports the instance-level voice capability, resolved
	// INDEPENDENTLY of SMS: OVH has no voice API, so an instance can perfectly
	// well offer OVH SMS and Twilio voice at the same time — or SMS and no
	// voice at all.
	VoiceEnabled bool `json:"voiceEnabled"`
}

// DemoPublicConfig advertises the shared public live demo (spec 2026-09-06-02)
// so the login page can offer a one-click entry.
//
// The PASSWORD IS DELIBERATELY IN HERE. That looks alarming and is not: the
// demo credential is public by design — the whole feature is "anyone can log
// in and look around" — and the alternative is hardcoding the same string into
// the JavaScript bundle, where it would be just as public but would also drift
// from the server's own configuration the moment an operator changed
// SP_DEMO_PASSWORD. Serving it explicitly keeps one source of truth.
//
// Nothing is emitted at all when the demo is off, so a self-hosted install
// that never turns it on advertises nothing.
type DemoPublicConfig struct {
	Enabled  bool   `json:"enabled"`
	OrgSlug  string `json:"orgSlug,omitempty"`
	Email    string `json:"email,omitempty"`
	Password string `json:"password,omitempty"`
}

// DiscordPublicConfig is the browser-safe view of the instance's Discord BOT
// capability. It is deliberately one boolean and it is deliberately NOT about
// Discord login — the two halves have different requirements and, in
// production, different answers: the login provider works on a client id and
// secret alone, while the bot also needs a bot token and the application's
// public key. The login page learns about Discord from
// GET /api/v1/auth/providers; this field exists so the integration settings
// panel can stop offering an install the deployment cannot complete.
//
// BotEnabled is the resolved config.DiscordOAuthConfig.BotConfigured() rule —
// the same predicate the install routes are mounted on, so the button and the
// route it calls can never disagree. No client id, token or public key is
// exposed: the browser only needs to know whether to render the button.
type DiscordPublicConfig struct {
	BotEnabled bool `json:"botEnabled"`
}

// BugReportPublicConfig tells the dashboard whether to render the bug-report
// button. It is true only when the operator wired a GitHub issues token and
// repository (config.ComputeBugReportEnabled).
type BugReportPublicConfig struct {
	Enabled bool `json:"enabled"`
}

// GitHubStarPublicConfig tells the dashboard whether to render the "star on
// GitHub" sidebar link and one-time prompt (app.starprompt).
type GitHubStarPublicConfig struct {
	Enabled bool `json:"enabled"`
}

// AcquisitionPromptPublicConfig tells the dashboard whether to ask, once,
// "How did you hear about SolidPing?" (app.acquisitionprompt) and where the
// answer goes. The dashboard decides who is asked: every user in SaaS mode,
// organization admins on a self-hosted instance.
type AcquisitionPromptPublicConfig struct {
	Enabled    bool   `json:"enabled"`
	ContactURL string `json:"contactUrl"`
}

// HeartbeatPublicConfig describes the embedded TCP/UDP heartbeat transports to
// the dashboard (spec 2026-09-01-06).
//
// The dashboard renders the netcat / firmware examples only when a listener is
// actually enabled, so it needs to learn both which transports are up and what
// host:port a device should send to. Host and ports are derived from the
// server's own configuration; they are advertising, not authorization.
type HeartbeatPublicConfig struct {
	TCPEnabled bool `json:"tcpEnabled"`
	UDPEnabled bool `json:"udpEnabled"`
	// Host is the hostname a device should send beats to, derived from the
	// configured base URL. Empty when it cannot be derived, in which case the
	// dashboard tells the reader to substitute their own host.
	Host string `json:"host"`
	// TCPPort / UDPPort are 0 when the matching transport is disabled.
	TCPPort int `json:"tcpPort"`
	UDPPort int `json:"udpPort"`
}

// AIPublicConfig tells the dashboard whether to offer AI-authored js checks
// (spec 2026-10-03-07): true when an AI provider is configured. Nothing about
// the provider itself is exposed.
type AIPublicConfig struct {
	Enabled bool `json:"enabled"`
}

// Response is the public config document. Fields are added here as new public
// flags appear; every one of them must be non-secret and browser-safe.
type Response struct {
	PostHog  PostHogPublicConfig  `json:"posthog"`
	WhatsApp WhatsAppPublicConfig `json:"whatsapp"`
	Telegram TelegramPublicConfig `json:"telegram"`
	SMS      SMSPublicConfig      `json:"sms"`
	Demo     DemoPublicConfig     `json:"demo"`
	Discord  DiscordPublicConfig  `json:"discord"`
	// BugReport and Heartbeat used to live on the authenticated
	// GET /api/v1/features; none of it is secret.
	BugReport         BugReportPublicConfig         `json:"bugReport"`
	GitHubStar        GitHubStarPublicConfig        `json:"githubStar"`
	AcquisitionPrompt AcquisitionPromptPublicConfig `json:"acquisitionPrompt"`
	Heartbeat         HeartbeatPublicConfig         `json:"heartbeat"`
	AI                AIPublicConfig                `json:"ai"`
	// RunMode ("normal", "demo" or "test") and DeploymentMode ("saas" or
	// "self-hosted") used to ride on GET /api/mgmt/version.
	RunMode        string `json:"runMode"`
	DeploymentMode string `json:"deploymentMode"`
	// AutoPersonalOrg tells /no-org whether sign-ins create a personal org
	// (auth.auto_personal_org, spec 2026-10-30-04). When they do, its join
	// card is only offered through a join path.
	AutoPersonalOrg bool `json:"autoPersonalOrg"`
	// Integrations carries the operator's integration policy (spec
	// 2026-12-12-06) so the dashboard can hide forbidden types.
	Integrations IntegrationsPublicConfig `json:"integrations"`
}

// IntegrationsPublicConfig is the resolved integration policy: the connection
// types this instance forbids (allowlist and denylist already applied).
type IntegrationsPublicConfig struct {
	DisabledTypes []string `json:"disabledTypes"`
}

// Handler serves the public config document.
type Handler struct {
	base.HandlerBase
	cfg *config.Config
}

// NewHandler creates a new public config handler.
func NewHandler(cfg *config.Config) *Handler {
	return &Handler{
		HandlerBase: base.NewHandlerBase(cfg),
		cfg:         cfg,
	}
}

// Build assembles the public config document from the (already overlaid)
// server config. Exported so tests can assert the shape without an HTTP round
// trip, and so future callers can embed the same document elsewhere.
func Build(cfg *config.Config) Response {
	resp := Response{GitHubStar: GitHubStarPublicConfig{Enabled: true}}

	if cfg != nil && cfg.PostHog.Active() {
		requireConsent := cfg.PostHog.RequireConsent
		resp.PostHog = PostHogPublicConfig{
			Enabled:        true,
			ProjectAPIKey:  cfg.PostHog.ProjectAPIKey,
			Host:           cfg.PostHog.BrowserAPIHost(),
			UIHost:         cfg.PostHog.BrowserUIHost(),
			RequireConsent: &requireConsent,
		}
	}

	if cfg != nil && cfg.WhatsApp.Active() {
		resp.WhatsApp = WhatsAppPublicConfig{Enabled: true}
	}

	if cfg != nil && cfg.Telegram.Active() {
		resp.Telegram = TelegramPublicConfig{
			Enabled:      true,
			BotUsername:  cfg.Telegram.ResolvedBotUsername(),
			LoginEnabled: cfg.Telegram.LoginActive(),
		}
	}

	if cfg != nil && cfg.Discord.BotConfigured() {
		resp.Discord = DiscordPublicConfig{BotEnabled: true}
	}

	if cfg != nil && cfg.Demo.Enabled {
		resp.Demo = DemoPublicConfig{
			Enabled:  true,
			OrgSlug:  cfg.Demo.ResolvedOrgSlug(),
			Email:    cfg.Demo.ResolvedEmail(),
			Password: cfg.Demo.ResolvedPassword(),
		}
	}

	if cfg != nil {
		resp.BugReport = BugReportPublicConfig{Enabled: cfg.App.EnableBugReport}
		resp.GitHubStar = GitHubStarPublicConfig{Enabled: cfg.App.StarPrompt}
		if cfg.App.AcquisitionPrompt {
			resp.AcquisitionPrompt = AcquisitionPromptPublicConfig{
				Enabled:    true,
				ContactURL: config.ContactServiceURL,
			}
		}
		resp.Heartbeat = heartbeatConfig(cfg)
		resp.AI = AIPublicConfig{Enabled: cfg.AI.Enabled()}
		resp.RunMode = cfg.RunMode
		resp.DeploymentMode = cfg.Deployment.Mode
		resp.AutoPersonalOrg = cfg.AutoPersonalOrgEnabled()
	}

	resp.Integrations = integrationsPublicConfig(cfg)

	if cfg != nil {
		resp.SMS.VoiceEnabled = cfg.Voice.Active()

		if cfg.SMS.Active() {
			resp.SMS.Enabled = true
			resp.SMS.Sender = cfg.SMS.Sender
			resp.SMS.Provider = cfg.SMS.ResolvedProvider()
		}
	}

	return resp
}

// integrationsPublicConfig resolves the forbidden integration types.
func integrationsPublicConfig(cfg *config.Config) IntegrationsPublicConfig {
	if cfg == nil {
		return IntegrationsPublicConfig{DisabledTypes: []string{}}
	}

	known := models.AllConnectionTypes()
	names := make([]string, 0, len(known))

	for _, t := range known {
		names = append(names, string(t))
	}

	return IntegrationsPublicConfig{DisabledTypes: cfg.Policy().DisabledIntegrationTypes(names)}
}

// GetConfig handles GET /api/v1/config (public, no authentication).
func (h *Handler) GetConfig(writer http.ResponseWriter, _ *http.Request) error {
	return h.WriteJSON(writer, http.StatusOK, Build(h.cfg))
}

// heartbeatConfig summarizes the push-transport configuration.
func heartbeatConfig(cfg *config.Config) HeartbeatPublicConfig {
	return HeartbeatPublicConfig{
		TCPEnabled: cfg.Heartbeat.TCPEnabled(),
		UDPEnabled: cfg.Heartbeat.UDPEnabled(),
		Host:       baseURLHost(cfg.Server.BaseURL),
		TCPPort:    listenPort(cfg.Heartbeat.TCPListen),
		UDPPort:    listenPort(cfg.Heartbeat.UDPListen),
	}
}

// listenPort extracts the port from a configured listen address, returning 0
// when the listener is off or the address carries no usable port.
func listenPort(value string) int {
	normalized := config.NormalizeHeartbeatListen(value)
	if normalized == "" {
		return 0
	}

	_, portStr, err := net.SplitHostPort(normalized)
	if err != nil {
		return 0
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return 0
	}

	return port
}

// baseURLHost returns the hostname of the configured public base URL, without
// its port: the beat listeners live on their own port, so carrying the HTTP
// one over would print a wrong example.
func baseURLHost(baseURL string) string {
	if baseURL == "" {
		return ""
	}

	parsed, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}

	return parsed.Hostname()
}
