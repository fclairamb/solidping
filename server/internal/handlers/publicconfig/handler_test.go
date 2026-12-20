package publicconfig_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/handlers/publicconfig"
)

// serve runs the handler and returns the raw response body. Assertions are made
// on the RAW JSON, not on a decoded struct: the whole point of the disabled
// case is that certain keys are ABSENT, which a struct decode would silently
// paper over by zero-valuing them.
func serve(t *testing.T, cfg *config.Config) map[string]any {
	t.Helper()

	handler := publicconfig.NewHandler(cfg)
	recorder := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/config", nil)

	require.NoError(t, handler.GetConfig(recorder, req))
	require.Equal(t, http.StatusOK, recorder.Code)

	var body map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))

	return body
}

func posthogBlock(t *testing.T, body map[string]any) map[string]any {
	t.Helper()

	block, ok := body["posthog"].(map[string]any)
	require.True(t, ok, "posthog block must be present")

	return block
}

// TestGetConfigOmitsEverythingWhenDisabled is the core negative test: on any
// deployment that has not configured PostHog, the endpoint must report
// disabled AND omit the key/host entirely — not return them as empty strings.
func TestGetConfigOmitsEverythingWhenDisabled(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		config config.PostHogConfig
	}{
		{
			name:   "zero value",
			config: config.PostHogConfig{},
		},
		{
			name: "enabled but no key (the self-hosted default)",
			config: config.PostHogConfig{
				Enabled: true,
				Host:    config.DefaultPostHogHost,
			},
		},
		{
			name: "key present but kill switch off",
			config: config.PostHogConfig{
				Enabled:       false,
				Host:          "https://ph.example.com",
				ProjectAPIKey: "phc_secret_key",
			},
		},
		{
			name: "whitespace-only key",
			config: config.PostHogConfig{
				Enabled:       true,
				ProjectAPIKey: "   ",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			body := serve(t, &config.Config{PostHog: tc.config})
			block := posthogBlock(t, body)

			r.Equal(false, block["enabled"])

			// The core guarantee: ABSENT, not empty.
			_, hasKey := block["projectApiKey"]
			r.False(hasKey, "projectApiKey must be absent when analytics is off")
			_, hasHost := block["host"]
			r.False(hasHost, "host must be absent when analytics is off")

			// And exactly one key in the block.
			r.Len(block, 1)
		})
	}
}

// TestGetConfigNeverLeaksThePersonalAPIKey checks the secret never appears in
// the serialized response under ANY configuration, enabled or not.
func TestGetConfigNeverLeaksThePersonalAPIKey(t *testing.T) {
	t.Parallel()

	const personal = "phx_super_secret_personal_key"

	for _, enabled := range []bool{true, false} {
		cfg := &config.Config{PostHog: config.PostHogConfig{
			Enabled:        enabled,
			Host:           config.DefaultPostHogHost,
			ProjectAPIKey:  "phc_public_key",
			PersonalAPIKey: personal,
		}}

		handler := publicconfig.NewHandler(cfg)
		recorder := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/config", nil)
		require.NoError(t, handler.GetConfig(recorder, req))

		require.NotContains(t, recorder.Body.String(), personal)
		require.NotContains(t, recorder.Body.String(), "personal")
	}
}

// TestGetConfigPositiveControl is the positive control for the negative test
// above: once a key is configured, the very same fields DO appear.
func TestGetConfigPositiveControl(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	body := serve(t, &config.Config{PostHog: config.PostHogConfig{
		Enabled:       true,
		Host:          "https://ph.example.com",
		ProjectAPIKey: "phc_public_key",
	}})
	block := posthogBlock(t, body)

	r.Equal(true, block["enabled"])
	r.Equal("phc_public_key", block["projectApiKey"])
	r.Equal("https://ph.example.com", block["host"])
	// An explicit host bypasses the proxy, so no ui_host override is emitted.
	_, hasUIHost := block["uiHost"]
	r.False(hasUIHost, "uiHost must be absent when an explicit host is set")
}

// TestGetConfigDefaultsToFirstPartyProxy proves an operator who sets only a key
// gets the first-party proxy path as api_host — so ad blockers do not drop
// events — plus the PostHog app host as ui_host so in-app links still resolve.
func TestGetConfigDefaultsToFirstPartyProxy(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	block := posthogBlock(t, serve(t, &config.Config{PostHog: config.PostHogConfig{
		Enabled:       true,
		ProjectAPIKey: "phc_public_key",
	}}))

	r.Equal(config.PostHogProxyPath, block["host"])
	r.Equal(config.DefaultPostHogUIHost, block["uiHost"])
}

// TestGetConfigExposesRequireConsent checks posthog.require_consent reaches
// the dashboard both ways, so it can skip the consent banner when it is off.
func TestGetConfigExposesRequireConsent(t *testing.T) {
	t.Parallel()

	for _, required := range []bool{true, false} {
		block := posthogBlock(t, serve(t, &config.Config{PostHog: config.PostHogConfig{
			Enabled:        true,
			ProjectAPIKey:  "phc_public_key",
			RequireConsent: required,
		}}))

		require.Equal(t, required, block["requireConsent"])
	}
}

// TestBuildIsNilSafe guards the handler against a nil config (defensive: the
// endpoint is public and must never panic).
func TestBuildIsNilSafe(t *testing.T) {
	t.Parallel()

	resp := publicconfig.Build(nil)
	require.False(t, resp.PostHog.Enabled)
	require.Empty(t, resp.PostHog.ProjectAPIKey)
}

// TestBuild_WhatsAppFlag proves the public document reports the *resolved*
// capability and never leaks a credential. The flag is what the dashboard uses
// to decide whether to offer the WhatsApp contact type at all.
func TestBuild_WhatsAppFlag(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// Off by default.
	r.False(publicconfig.Build(&config.Config{}).WhatsApp.Enabled)

	// Kill switch on but no credentials → still off.
	cfg := &config.Config{}
	cfg.WhatsApp = config.WhatsAppConfig{Enabled: true}
	r.False(publicconfig.Build(cfg).WhatsApp.Enabled)

	cfg.WhatsApp = config.WhatsAppConfig{Enabled: true, AccessToken: "tok"}
	r.False(publicconfig.Build(cfg).WhatsApp.Enabled)

	// Fully configured → on.
	cfg.WhatsApp = config.WhatsAppConfig{
		Enabled:            true,
		AccessToken:        "super-secret-token",
		PhoneNumberID:      "555000111",
		WABAID:             "waba-1",
		AppSecret:          "super-secret-app-secret",
		WebhookVerifyToken: "verify-me",
		AlertTemplate:      "solidping_alert",
	}
	resp := publicconfig.Build(cfg)
	r.True(resp.WhatsApp.Enabled)

	// The serialized document must contain the boolean and nothing else about
	// WhatsApp — no token, secret, ids or template names.
	encoded, err := json.Marshal(resp)
	r.NoError(err)

	body := string(encoded)
	r.Contains(body, `"whatsapp":{"enabled":true}`)
	for _, secret := range []string{
		"super-secret-token", "super-secret-app-secret", "555000111",
		"waba-1", "verify-me", "solidping_alert",
	} {
		r.NotContains(body, secret)
	}
}

// TestBuild_TelegramFlag proves the public document reports the *resolved*
// Telegram enablement rule (kill switch AND token AND username), and that the
// bot username — which the browser genuinely needs to build a connect link — is
// the ONLY Telegram value that ever leaves the server.
func TestBuild_TelegramFlag(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// Nothing configured at all.
	r.False(publicconfig.Build(&config.Config{}).Telegram.Enabled)

	cfg := &config.Config{}

	// Kill switch on, but no credentials: still off.
	cfg.Telegram = config.TelegramConfig{Enabled: config.BoolPtr(true)}
	r.False(publicconfig.Build(cfg).Telegram.Enabled)

	// Token without a username is half-configured — the dashboard could not
	// build a connect link, so the feature must report itself off.
	cfg.Telegram = config.TelegramConfig{Enabled: config.BoolPtr(true), BotToken: "123:AAsuper-secret-bot-token"}
	r.False(publicconfig.Build(cfg).Telegram.Enabled)

	// Username without a token cannot send.
	cfg.Telegram = config.TelegramConfig{Enabled: config.BoolPtr(true), BotUsername: "solidping_bot"}
	r.False(publicconfig.Build(cfg).Telegram.Enabled)

	cfg.Telegram = config.TelegramConfig{
		Enabled:       config.BoolPtr(true),
		BotToken:      "123:AAsuper-secret-bot-token",
		BotUsername:   "@solidping_bot",
		WebhookSecret: "super-secret-webhook-secret",
	}

	resp := publicconfig.Build(cfg)
	r.True(resp.Telegram.Enabled)
	// Normalized for the t.me link: no leading '@'.
	r.Equal("solidping_bot", resp.Telegram.BotUsername)

	encoded, err := json.Marshal(resp)
	r.NoError(err)

	body := string(encoded)
	r.Contains(body, `"telegram":{"enabled":true,"botUsername":"solidping_bot"}`)

	for _, secret := range []string{"super-secret-bot-token", "super-secret-webhook-secret"} {
		r.NotContains(body, secret)
	}
}

// TestBuild_TelegramUsernameOmittedWhenDisabled proves an unconfigured instance
// emits nothing at all beyond the false flag — an operator must be able to see
// at a glance that the feature is wholly unwired.
func TestBuild_TelegramUsernameOmittedWhenDisabled(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	cfg := &config.Config{}
	cfg.Telegram = config.TelegramConfig{Enabled: config.BoolPtr(false), BotUsername: "solidping_bot"}

	encoded, err := json.Marshal(publicconfig.Build(cfg))
	r.NoError(err)

	r.Contains(string(encoded), `"telegram":{"enabled":false}`)
	r.NotContains(string(encoded), "solidping_bot")
}

// TestBuildSMS pins the browser-safe SMS view: the resolved Active() rule, the
// public sender identity, and — the part that matters — the total absence of
// any credential.
func TestBuildSMS(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// Nothing configured: both capabilities dark.
	empty := publicconfig.Build(&config.Config{})
	r.False(empty.SMS.Enabled)
	r.False(empty.SMS.VoiceEnabled)
	r.Empty(empty.SMS.Sender)
	r.Empty(empty.SMS.Provider)

	// Kill switch on but no credentials is still off.
	switchOnly := &config.Config{}
	switchOnly.SMS.Enabled = true
	switchOnly.SMS.Sender = "SolidPing"
	r.False(publicconfig.Build(switchOnly).SMS.Enabled)

	full := &config.Config{}
	full.SMS = config.SMSConfig{
		Enabled: true, Provider: config.SMSProviderOVH, Sender: "SolidPing",
		OVH: config.SMSOVHConfig{
			ApplicationKey: "ak", ApplicationSecret: "super-secret",
			ConsumerKey: "consumer-secret", ServiceName: "sms-ab12345-1",
			DLRToken: "dlr-secret",
		},
	}
	full.Voice = config.VoiceConfig{
		Enabled: true, FromNumber: "+15550002222",
		Twilio: config.SMSTwilioConfig{AccountSID: "AC1", AuthToken: "voice-secret"},
	}

	built := publicconfig.Build(full)
	r.True(built.SMS.Enabled)
	r.True(built.SMS.VoiceEnabled)
	r.Equal("SolidPing", built.SMS.Sender)
	r.Equal("ovh", built.SMS.Provider)

	encoded, err := json.Marshal(built)
	r.NoError(err)

	for _, secret := range []string{
		"super-secret", "consumer-secret", "dlr-secret", "voice-secret", "sms-ab12345-1", "ak", "AC1",
	} {
		r.NotContains(string(encoded), secret,
			"a credential must never reach the browser through /api/v1/config")
	}
}

// TestBuildSMSVoiceIsIndependent proves the two capabilities are resolved
// separately — the configuration we expect to ship is OVH for SMS and Twilio
// for voice, and an instance may equally have one without the other.
func TestBuildSMSVoiceIsIndependent(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	smsOnly := &config.Config{}
	smsOnly.SMS = config.SMSConfig{
		Enabled: true, Provider: config.SMSProviderOVH, Sender: "SolidPing",
		OVH: config.SMSOVHConfig{
			ApplicationKey: "ak", ApplicationSecret: "as",
			ConsumerKey: "ck", ServiceName: "sms-1",
		},
	}
	built := publicconfig.Build(smsOnly)
	r.True(built.SMS.Enabled)
	r.False(built.SMS.VoiceEnabled)

	voiceOnly := &config.Config{}
	voiceOnly.Voice = config.VoiceConfig{
		Enabled: true, FromNumber: "+15550002222",
		Twilio: config.SMSTwilioConfig{AccountSID: "AC1", AuthToken: "tok"},
	}
	built = publicconfig.Build(voiceOnly)
	r.False(built.SMS.Enabled)
	r.True(built.SMS.VoiceEnabled)
}

// TestBuildDiscordBotEnabled pins the flag the dashboard renders the install
// button on. The production state — Discord on, client id and secret set, no
// bot token, no public key — must report false: that is exactly the
// configuration that advertised an install nobody could complete
// (spec 2026-09-19-01). And no credential may leak into this document: the
// browser gets one boolean.
func TestBuildDiscordBotEnabled(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	production := &config.Config{}
	production.Discord = config.DiscordOAuthConfig{
		Enabled: true, ClientID: "id", ClientSecret: "secret",
	}
	r.False(publicconfig.Build(production).Discord.BotEnabled)

	full := &config.Config{}
	full.Discord = config.DiscordOAuthConfig{
		Enabled: true, ClientID: "id", ClientSecret: "secret",
		BotToken: "bot-token", PublicKey: "pubkey",
	}
	built := publicconfig.Build(full)
	r.True(built.Discord.BotEnabled)

	raw, err := json.Marshal(built)
	r.NoError(err)
	r.NotContains(string(raw), "bot-token")
	r.NotContains(string(raw), "secret")
	r.Contains(string(raw), `"discord":{"botEnabled":true}`)

	r.False(publicconfig.Build(&config.Config{}).Discord.BotEnabled)
}

func nestedBlock(t *testing.T, body map[string]any, key string) map[string]any {
	t.Helper()

	block, ok := body[key].(map[string]any)
	require.True(t, ok, "%s block must be present", key)

	return block
}

// TestGetConfigBugReport: off on the default config, on once a GitHub issues
// token and repo are configured (spec 2026-09-29-02 rule).
func TestGetConfigBugReport(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.Equal(false, nestedBlock(t, serve(t, &config.Config{}), "bugReport")["enabled"])

	cfg := &config.Config{}
	cfg.App.EnableBugReport = config.ComputeBugReportEnabled(&config.AppGitHubConfig{
		IssuesToken: "tok", Repo: "acme/reports",
	})
	r.Equal(true, nestedBlock(t, serve(t, cfg), "bugReport")["enabled"])
}

// TestGetConfigHeartbeatOff is the default: do not advertise a transport
// nobody can reach.
func TestGetConfigHeartbeatOff(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	hb := nestedBlock(t, serve(t, &config.Config{}), "heartbeat")
	r.Equal(false, hb["tcpEnabled"])
	r.Equal(false, hb["udpEnabled"])
	r.InDelta(0, hb["tcpPort"], 0)
	r.InDelta(0, hb["udpPort"], 0)
}

// TestGetConfigHeartbeatOn pins that the HTTP port is NOT carried over from
// the base URL.
func TestGetConfigHeartbeatOn(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	cfg := &config.Config{}
	cfg.Server.BaseURL = "https://solidping.example.com:8443"
	cfg.Heartbeat.TCPListen = ":4001"
	cfg.Heartbeat.UDPListen = "4002"

	hb := nestedBlock(t, serve(t, cfg), "heartbeat")
	r.Equal(true, hb["tcpEnabled"])
	r.Equal(true, hb["udpEnabled"])
	r.Equal("solidping.example.com", hb["host"])
	r.InDelta(4001, hb["tcpPort"], 0)
	r.InDelta(4002, hb["udpPort"], 0)
}

// TestGetConfigHeartbeatOneTransport covers an operator who only opened UDP.
func TestGetConfigHeartbeatOneTransport(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	cfg := &config.Config{}
	cfg.Heartbeat.UDPListen = "true"

	hb := nestedBlock(t, serve(t, cfg), "heartbeat")
	r.Equal(false, hb["tcpEnabled"])
	r.Equal(true, hb["udpEnabled"])
	r.InDelta(0, hb["tcpPort"], 0)
	r.InDelta(config.DefaultHeartbeatPushPort, hb["udpPort"], 0)
}

// TestGetConfigRunAndDeploymentMode: both echo the config.
func TestGetConfigRunAndDeploymentMode(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	cfg := &config.Config{RunMode: "test"}
	cfg.Deployment.Mode = config.DeploymentModeSaaS

	body := serve(t, cfg)
	r.Equal("test", body["runMode"])
	r.Equal("saas", body["deploymentMode"])

	cfg = &config.Config{RunMode: "demo"}
	cfg.Deployment.Mode = config.DeploymentModeSelfHosted

	body = serve(t, cfg)
	r.Equal("demo", body["runMode"])
	r.Equal("self-hosted", body["deploymentMode"])
}

// TestGetConfigAutoPersonalOrg: autoPersonalOrg follows the deployment mode
// default, and an explicit auth.auto_personal_org wins (spec 2026-10-30-04).
func TestGetConfigAutoPersonalOrg(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	cfg := &config.Config{}
	cfg.Deployment.Mode = config.DeploymentModeSaaS
	r.Equal(true, serve(t, cfg)["autoPersonalOrg"])

	cfg.Auth.AutoPersonalOrg = config.BoolPtr(false)
	r.Equal(false, serve(t, cfg)["autoPersonalOrg"])

	cfg = &config.Config{}
	cfg.Deployment.Mode = config.DeploymentModeSelfHosted
	r.Equal(false, serve(t, cfg)["autoPersonalOrg"])

	cfg.Auth.AutoPersonalOrg = config.BoolPtr(true)
	r.Equal(true, serve(t, cfg)["autoPersonalOrg"])
}

// TestBuildAIFlag: ai.enabled follows SP_AI_PROVIDER, and nothing about the
// provider leaks (spec 2026-10-03-07).
func TestBuildAIFlag(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.False(publicconfig.Build(&config.Config{}).AI.Enabled)

	on := publicconfig.Build(&config.Config{AI: config.AIConfig{
		Provider: config.AIProviderOpenAI, Model: "m", APIKey: "sk-should-not-leak",
	}})
	r.True(on.AI.Enabled)

	raw, err := json.Marshal(on)
	r.NoError(err)
	r.NotContains(string(raw), "sk-should-not-leak")
	r.Contains(string(raw), `"ai":{"enabled":true}`)
}

func TestGetConfigGitHubStar(t *testing.T) {
	t.Parallel()

	star := func(body map[string]any) bool {
		block, ok := body["githubStar"].(map[string]any)
		require.True(t, ok)
		enabled, _ := block["enabled"].(bool)

		return enabled
	}

	on := &config.Config{App: config.AppConfig{StarPrompt: true}}
	require.True(t, star(serve(t, on)))

	off := &config.Config{App: config.AppConfig{StarPrompt: false}}
	require.False(t, star(serve(t, off)))
}

// TestBuild_AcquisitionPrompt: on, the dashboard learns where the answers go;
// off, it gets no URL to post to.
func TestBuild_AcquisitionPrompt(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	on := publicconfig.Build(&config.Config{App: config.AppConfig{AcquisitionPrompt: true}})
	r.True(on.AcquisitionPrompt.Enabled)
	r.Equal("https://contact.solidping.io", on.AcquisitionPrompt.ContactURL)

	off := publicconfig.Build(&config.Config{App: config.AppConfig{AcquisitionPrompt: false}})
	r.False(off.AcquisitionPrompt.Enabled)
	r.Empty(off.AcquisitionPrompt.ContactURL)
}

// TestBuild_TelegramLoginEnabled: the dashboard learns that Sign in with
// Telegram is on, so it asks for the password before connecting a chat
// (spec 2026-11-13-03). Off, the key is not emitted at all.
func TestBuild_TelegramLoginEnabled(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	cfg := &config.Config{}
	cfg.Telegram = config.TelegramConfig{
		Enabled: config.BoolPtr(true), BotToken: "123456789:AAsecret", BotUsername: "solidping_bot",
	}

	encoded, err := json.Marshal(publicconfig.Build(cfg))
	r.NoError(err)
	r.NotContains(string(encoded), "loginEnabled")

	cfg.Telegram.LoginEnabled = true
	resp := publicconfig.Build(cfg)
	r.True(resp.Telegram.LoginEnabled)
}
