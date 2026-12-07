package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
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
	// ShowContext adds the Organization / Group / Labels lines. Nil (an
	// existing channel, or a form that never sent it) means on.
	ShowContext *bool `json:"show_context"`
}

// showContext reports whether the alert carries the organization, group and
// labels lines. On unless the channel explicitly turned it off.
func (s *telegramBotSettings) showContext() bool {
	return s.ShowContext == nil || *s.ShowContext
}

// telegramBotThreadTTL bounds how long later alerts of one incident reply to
// its first message: the instance-level Telegram path uses the same window.
const telegramBotThreadTTL = 7 * 24 * time.Hour

// telegramBotThreadMessageIDField is the state-entry field holding the anchor.
const telegramBotThreadMessageIDField = "messageId"

// telegramBotLinkText is the label of the dashboard link at the end of an alert.
const telegramBotLinkText = "View in SolidPing"

// Field labels for the context lines this sender adds ahead of the
// event-specific fields (organization, check group, check labels).
const (
	fieldLabelOrganization = "Organization"
	fieldLabelGroup        = "Group"
	fieldLabelLabels       = "Labels"
)

// telegramBotFormats — the only body formats the sender renders.
const (
	telegramBotFormatHTML  = "html"  // default: parse_mode=HTML, escaped interpolation
	telegramBotFormatPlain = "plain" // no tags, no parse_mode on the wire
)

// contextFields renders what the Mattermost/Zulip field set leaves out: the
// organization the check lives in, the group it belongs to, and the check's
// labels. Empty values are omitted rather than rendered blank, so an ungrouped
// or unlabelled check looks the same as it always did.
func contextFields(payload *Payload) []chatField {
	out := make([]chatField, 0, 3)

	org := payload.OrgName
	if org == "" {
		org = payload.OrgSlug
	}

	if org != "" {
		out = append(out, chatField{Title: fieldLabelOrganization, Value: org})
	}

	if payload.CheckGroupName != "" {
		out = append(out, chatField{Title: fieldLabelGroup, Value: payload.CheckGroupName})
	}

	if labels := formatCheckLabels(payload.CheckLabels); labels != "" {
		out = append(out, chatField{Title: fieldLabelLabels, Value: labels})
	}

	return out
}

// formatCheckLabels renders key/value labels as "k=v, k2=v2" in sorted key
// order, so a retried delivery produces byte-identical text.
func formatCheckLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}

	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+labels[key])
	}

	return strings.Join(parts, ", ")
}

// telegramEmojiPrefix translates the Slack-style shortcode the shared chat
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

	body := s.buildBody(payload, settings.Format != telegramBotFormatPlain, settings.showContext())

	anchorKey := telegramBotThreadKey(payload)
	replyTo := telegramBotThreadAnchor(ctx, jctx, payload, anchorKey)

	msg := &telegram.Message{
		ChatID:              settings.ChatID,
		HTML:                body,
		MessageThreadID:     int64(settings.ThreadID), // 0 = no forum topic; the client omits it.
		ReplyToMessageID:    replyTo,                  // 0 = first alert of the incident in this chat.
		DisableNotification: settings.Silent,
		PlainText:           settings.Format == telegramBotFormatPlain,
	}

	messageID, err := client.SendMessage(ctx, msg)
	if err != nil && replyTo != 0 && errors.Is(err, telegram.ErrReplyTargetMissing) {
		// The first message was deleted from the chat: drop the stale anchor
		// and post standalone, so a deleted message never blocks an alert.
		telegramBotClearThreadAnchor(ctx, jctx, payload, anchorKey)

		msg.ReplyToMessageID = 0
		messageID, err = client.SendMessage(ctx, msg)
		replyTo = 0
	}

	if err != nil {
		return fmt.Errorf("sending telegram message: %w", err)
	}

	if replyTo == 0 && payload.EventType != eventTypeIncidentResolved {
		telegramBotRecordThreadAnchor(ctx, jctx, payload, anchorKey, messageID)
	}

	return nil
}

// WantsCheckContext implements CheckContextSender: the group and labels are
// resolved only for channels that print them.
func (s *TelegramBotSender) WantsCheckContext(conn *models.Integration) bool {
	if conn == nil {
		return false
	}

	settings, err := s.parseSettings(&Payload{Integration: conn})
	if err != nil {
		// The send fails on the same settings anyway; the lookup is wasted.
		return false
	}

	return settings.showContext()
}

// telegramBotThreadKey is the state key holding the id of an incident's first
// message through one connection, or "" when the delivery cannot be threaded
// (no incident, or a connection without a UID). Keyed per connection, not per
// chat: two channels posting to the same chat each keep their own thread.
func telegramBotThreadKey(payload *Payload) string {
	if payload.Incident == nil || payload.Incident.UID == "" ||
		payload.Integration == nil || payload.Integration.UID == "" {
		return ""
	}

	return "incidents/" + payload.Incident.UID + "/telegram-bot/" + payload.Integration.UID + "/thread"
}

// telegramBotThreadAnchor returns the message to reply to, or 0. Threading is
// cosmetic: a failed lookup only means the alert is posted standalone.
func telegramBotThreadAnchor(ctx context.Context, jctx *jobdef.JobContext, payload *Payload, key string) int64 {
	if key == "" || jctx == nil || jctx.DBService == nil {
		return 0
	}

	entry, err := jctx.DBService.GetStateEntry(ctx, &payload.Incident.OrganizationUID, key)
	if err != nil {
		telegramBotLogger(jctx).InfoContext(ctx, "could not read telegram-bot thread anchor; sending standalone",
			"incidentUid", payload.Incident.UID, "error", err)

		return 0
	}

	if entry == nil || entry.Value == nil {
		return 0
	}

	// JSONMap round-trips numbers as float64.
	switch id := (*entry.Value)[telegramBotThreadMessageIDField].(type) {
	case float64:
		return int64(id)
	case int64:
		return id
	case int:
		return int64(id)
	default:
		return 0
	}
}

// telegramBotRecordThreadAnchor stores the first message of an incident so
// the later alerts (escalation, acknowledgment, resolution...) reply to it.
// Only called when the message was not itself a reply, so the anchor stays
// the first message instead of walking forward one reply at a time. A
// resolution never becomes an anchor: the incident is over.
func telegramBotRecordThreadAnchor(
	ctx context.Context, jctx *jobdef.JobContext, payload *Payload, key string, messageID int64,
) {
	if key == "" || messageID == 0 || jctx == nil || jctx.DBService == nil {
		return
	}

	ttl := telegramBotThreadTTL
	value := &models.JSONMap{telegramBotThreadMessageIDField: messageID}

	if err := jctx.DBService.SetStateEntry(ctx, &payload.Incident.OrganizationUID, key, value, &ttl); err != nil {
		telegramBotLogger(jctx).InfoContext(ctx, "could not store telegram-bot thread anchor",
			"incidentUid", payload.Incident.UID, "error", err)
	}
}

// telegramBotClearThreadAnchor drops an anchor Telegram no longer accepts.
func telegramBotClearThreadAnchor(ctx context.Context, jctx *jobdef.JobContext, payload *Payload, key string) {
	if key == "" || jctx == nil || jctx.DBService == nil {
		return
	}

	if _, err := jctx.DBService.DeleteStateEntry(ctx, &payload.Incident.OrganizationUID, key); err != nil {
		telegramBotLogger(jctx).InfoContext(ctx, "could not clear stale telegram-bot thread anchor",
			"incidentUid", payload.Incident.UID, "error", err)
	}
}

func telegramBotLogger(jctx *jobdef.JobContext) *slog.Logger {
	if jctx != nil && jctx.Logger != nil {
		return jctx.Logger
	}

	return slog.Default()
}

// publicDashboardBaseURL returns baseURL when a link built from it can open
// from another device, or "" when it is empty or points at the server host
// itself (localhost, a loopback or unspecified address): SP_SERVER_BASE_URL
// defaults to http://localhost:4000, and that link is dead on a phone.
func publicDashboardBaseURL(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" {
		return ""
	}

	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Hostname() == "" {
		return ""
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return ""
	}

	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		return ""
	}

	return baseURL
}

// telegramBotLinkURL is the dashboard page an alert links to: the incident
// when there is one, else the check. "" when the base URL is not reachable
// from another device (publicDashboardBaseURL).
func telegramBotLinkURL(payload *Payload) string {
	baseURL := publicDashboardBaseURL(payload.AppBaseURL)
	if baseURL == "" {
		return ""
	}

	if link := incidentDashURL(baseURL, payload.OrgSlug, payload.Incident); link != "" {
		return link
	}

	return checkDashURL(baseURL, payload.OrgSlug, payload.Check)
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

// buildBody renders the message body. HTML mode wraps the shared chat
// title/field helpers and escapes EVERY interpolated value with
// telegram.EscapeHTML — Telegram rejects the ENTIRE message when the entities
// do not parse, so a check named "A & B" must not kill alerting. Plain mode
// sends the same text without tags and without parse_mode.
//
// The body ends with a "View in SolidPing" link to the incident (or the check)
// when the instance's base URL can open from another device: the default
// SP_SERVER_BASE_URL (http://localhost:4000) gets no link rather than a dead one.
// showContext adds the organization, group and labels lines.
func (s *TelegramBotSender) buildBody(payload *Payload, html, showContext bool) string {
	checkName := getCheckName(payload.Check)
	_, title := eventColorAndTitle(payload, checkName)
	fields := chatFields(payload, checkName)
	// Chat alerts are read out of context far more than any other channel: say
	// which organization and group the failure belongs to, and the check's
	// labels, before the event-specific fields.
	if showContext {
		fields = append(contextFields(payload), fields...)
	}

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

	if link := telegramBotLinkURL(payload); link != "" {
		if html {
			fmt.Fprintf(&builder, "<a href=\"%s\">%s</a>\n",
				strings.ReplaceAll(telegram.EscapeHTML(link), `"`, "&quot;"), telegramBotLinkText)
		} else {
			fmt.Fprintf(&builder, "%s: %s\n", telegramBotLinkText, link)
		}
	}

	return strings.TrimRight(builder.String(), "\n")
}
