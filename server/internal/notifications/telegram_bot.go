package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/integrations/telegram"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// TelegramBotSender sends org-level notifications through the org's own
// Telegram bot: the connection settings carry the @BotFather token and the
// destination chat id, and delivery rides the shared Bot API client
// (internal/integrations/telegram) — the same client the instance-level
// direct-channel path uses, but with per-org credentials instead of the
// deployment-wide bot identity.
//
// The destination is fixed api.telegram.org (or the instance's
// SP_TELEGRAM_BASE_URL proxy override) and is never user-supplied, so there is
// deliberately NO URL egress check on this sender, and no create-time Bot API
// probe either: getMe would validate the token but not the chat id, and a
// sendMessage probe spams the destination chat. Bad credentials surface at
// send time through the client's typed errors (ErrUnauthorized,
// ErrChatNotFound, ErrRateLimited + RetryAfter) into the audit row and the
// retry chain.
type TelegramBotSender struct {
	// newClient builds the Bot API client for one (token, base URL) pair, in the
	// same order as telegram.NewClientWithBaseURL. Nil means the real
	// constructor; tests inject a seam here instead of touching any
	// package-level mutable global (gochecknoglobals).
	newClient func(botToken, baseURL string) (*telegram.Client, error)
}

// telegramBotSettings is the per-connection settings shape for a telegram-bot
// channel. snake_case keys match the future dashboard form field names.
//
//nolint:tagliatelle // snake_case keys match the future dashboard form fields, not Go's camelCase convention.
type telegramBotSettings struct {
	BotToken string `json:"bot_token"`
	ChatID   string `json:"chat_id"`
	ThreadID int    `json:"thread_id"`
	Format   string `json:"format"`
	Silent   bool   `json:"silent"`
}

// telegramBotFormats — the only body formats the sender renders.
const (
	telegramBotFormatHTML  = "html"  // default: parse_mode=HTML, escaped interpolation
	telegramBotFormatPlain = "plain" // no tags, no parse_mode on the wire
)

// telegramEmojiPrefix translates the Slack-style shortcode the Mattermost
// title helper prefixes (":red_circle: ") into the emoji Telegram renders.
// Telegram shows the shortcode literally — there is no emoji substitution — so
// an unknown shortcode is dropped rather than leaked into the alert. Returns
// the prefix ready to concatenate ("" or "🔴 ").
func telegramEmojiPrefix(shortcode string) string {
	// splitEmojiPrefix keeps the trailing space (":red_circle: "), so trim it.
	switch strings.TrimSpace(shortcode) {
	case ":red_circle:":
		return "🔴 "
	case ":warning:":
		return "⚠️ "
	case ":white_check_mark:":
		return "✅ "
	case ":repeat:":
		return "🔁 "
	case ":speech_balloon:":
		return "💬 "
	case ":alarm_clock:":
		return "⏰ "
	default:
		return ""
	}
}

var (
	// ErrTelegramBotTokenNotConfigured is returned when the bot token is missing or blank.
	ErrTelegramBotTokenNotConfigured = newConfigError("telegram bot token not configured", "bot token")
	// ErrTelegramBotChatIDNotConfigured is returned when the destination chat id is missing or blank.
	ErrTelegramBotChatIDNotConfigured = newConfigError("telegram chat id not configured", "chat id")
)

// Send sends a notification to the connection's Telegram chat.
func (s *TelegramBotSender) Send(ctx context.Context, jctx *jobdef.JobContext, payload *Payload) error {
	settings, err := s.parseSettings(payload)
	if err != nil {
		return err
	}

	client, err := s.client(jctx, settings.BotToken)
	if err != nil {
		return fmt.Errorf("building telegram client: %w", err)
	}

	body := s.buildBody(payload, settings.Format != telegramBotFormatPlain)

	msg := &telegram.Message{
		ChatID:              settings.ChatID,
		HTML:                body,
		MessageThreadID:     int64(settings.ThreadID), // 0 = no forum topic; the client omits it.
		DisableNotification: settings.Silent,
		PlainText:           settings.Format == telegramBotFormatPlain,
	}

	if _, err := client.SendMessage(ctx, msg); err != nil {
		return fmt.Errorf("sending telegram message: %w", err)
	}

	return nil
}

// client builds the Bot API client. The base URL is the instance's Telegram
// proxy override when the job context carries config, else the real
// api.telegram.org — never a user-supplied URL (no egress check needed).
func (s *TelegramBotSender) client(jctx *jobdef.JobContext, botToken string) (*telegram.Client, error) {
	baseURL := config.DefaultTelegramBaseURL
	if jctx != nil && jctx.AppConfig != nil {
		baseURL = jctx.AppConfig.Telegram.ResolvedBaseURL()
	}

	newClient := s.newClient
	if newClient == nil {
		newClient = telegram.NewClientWithBaseURL
	}

	return newClient(botToken, baseURL)
}

func (s *TelegramBotSender) parseSettings(payload *Payload) (*telegramBotSettings, error) {
	data, err := json.Marshal(payload.Integration.Settings)
	if err != nil {
		return nil, fmt.Errorf("parsing telegram-bot settings: %w", err)
	}

	var settings telegramBotSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("parsing telegram-bot settings: %w", err)
	}

	if strings.TrimSpace(settings.BotToken) == "" {
		return nil, ErrTelegramBotTokenNotConfigured
	}

	if strings.TrimSpace(settings.ChatID) == "" {
		return nil, ErrTelegramBotChatIDNotConfigured
	}

	return &settings, nil
}

// buildBody renders the message body. HTML mode wraps the Mattermost/Zulip
// title/field helpers and escapes EVERY interpolated value with
// telegram.EscapeHTML — Telegram rejects the ENTIRE message when the entities
// do not parse, so a check named "A & B" must not kill alerting. Plain mode
// sends the same text without tags and without parse_mode.
func (s *TelegramBotSender) buildBody(payload *Payload, html bool) string {
	checkName := getCheckName(payload.Check)
	mm := &MattermostSender{}
	_, title := mm.eventColorAndTitle(payload, checkName)
	fields := mm.buildFields(payload, checkName)

	// The emoji shortcode and the field titles are SolidPing's; the rest of
	// the title (check name) and the field values are user values, escaped
	// where interpolated. The Slack-style shortcode Mattermost relies on is
	// literal text in Telegram, so it is translated to the emoji itself (and
	// dropped when unknown).
	emoji, rest := splitEmojiPrefix(title)
	prefix := telegramEmojiPrefix(emoji)

	var builder strings.Builder

	if html {
		fmt.Fprintf(&builder, "%s<b>%s</b>\n", prefix, telegram.EscapeHTML(rest))
		for i := range fields {
			fmt.Fprintf(&builder, "<b>%s:</b> %s\n", telegram.EscapeHTML(fields[i].Title), telegram.EscapeHTML(fields[i].Value))
		}
	} else {
		fmt.Fprintf(&builder, "%s%s\n", prefix, rest)
		for i := range fields {
			fmt.Fprintf(&builder, "%s: %s\n", fields[i].Title, fields[i].Value)
		}
	}

	if url := incidentDashURL(payload.AppBaseURL, payload.OrgSlug, payload.Incident); url != "" {
		if html {
			fmt.Fprintf(&builder, "<a href=\"%s\">view in SolidPing</a>", telegram.EscapeHTML(url))
		} else {
			builder.WriteString(url)
		}
	}

	return builder.String()
}
