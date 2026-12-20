package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/fclairamb/solidping/server/internal/httpclientpool"
	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

const mattermostTimeout = 30 * time.Second

// Mattermost message formats. Attachments is the historical format and stays
// the default so an existing integration keeps its exact rendering. Blocks is
// the v11.10+ card format with layout and interactive controls.
const (
	MattermostFormatAttachments = "attachments"
	MattermostFormatBlocks      = "mm_blocks"
)

// Mattermost Blocks action IDs and the values carried in the signed action
// token. IDs are per post, so the short names are enough.
const (
	MattermostActionAcknowledge = "ack"

	mattermostActionIDAck  = "solidping_ack"
	mattermostActionIDOpen = "solidping_open"
)

// Mattermost attachment colors.
const (
	mattermostColorRed    = "#FF0000"
	mattermostColorGreen  = "#00FF00"
	mattermostColorOrange = "#FFA500"
	mattermostColorYellow = "#FFFF00"
	// Comments are conversation, not alarm — a neutral blue keeps them visually
	// distinct from every severity color above.
	mattermostColorBlue = "#3498DB"
)

// Mattermost field title labels.
const (
	mmFieldCheck        = "Check"
	mmFieldCause        = "Cause"
	mmFieldDuration     = "Duration"
	mmFieldFailureCount = "Failure Count"
)

var (
	// ErrMattermostWebhookURLNotConfigured is returned when the Mattermost webhook URL is missing.
	ErrMattermostWebhookURLNotConfigured = newConfigError("mattermost webhook URL not configured", "webhook URL")
	// ErrMattermostMessageFormatInvalid is returned when message_format is set
	// to anything other than attachments or mm_blocks. Validation at save time
	// catches the normal path; this guards a hand-written row.
	ErrMattermostMessageFormatInvalid = newConfigError("mattermost message format is invalid", "message_format")
	// errMattermostWebhookFailed is returned when the Mattermost webhook request fails.
	errMattermostWebhookFailed = errors.New("mattermost webhook failed")
)

// MattermostSender sends notifications via Mattermost incoming webhooks.
type MattermostSender struct{}

// Send sends a notification to Mattermost.
func (s *MattermostSender) Send(ctx context.Context, jctx *jobdef.JobContext, payload *Payload) error {
	settings, err := s.parseSettings(payload)
	if err != nil {
		return err
	}

	guard := egressGuardFrom(jctx)
	if urlErr := ValidateSenderURL(ctx, guard, settings.WebhookURL); urlErr != nil {
		return urlErr
	}

	msg := s.buildOutgoingMessage(settings, payload, jctx) //nolint:contextcheck // own context

	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshaling mattermost payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, settings.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("creating mattermost request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", productName)

	client := httpclientpool.NewGuardedClient(mattermostTimeout, guard)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("sending mattermost webhook: %w", httpclientpool.RedactURLError(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		respBody, _ := readCappedBody(resp.Body, senderMaxResponseBody)

		return fmt.Errorf("%w: status %d: %s", errMattermostWebhookFailed, resp.StatusCode, bodySnippet(respBody))
	}

	return nil
}

type mattermostSettings struct {
	// WebhookURL uses snake_case to match the dashboard form field
	// (integration-form.tsx's UrlPanel writes "webhook_url") and Discord's
	// DiscordSettings, not the Mattermost incoming-webhook API's own casing.
	WebhookURL string `json:"webhook_url"` //nolint:tagliatelle // matches dashboard form key
	Channel    string `json:"channel"`
	Username   string `json:"username"`
	IconURL    string `json:"icon_url"` //nolint:tagliatelle // aligned with the outgoing Mattermost payload field
	// MessageFormat selects attachments (default) or mm_blocks. Empty is
	// attachments, so every row written before this setting existed keeps
	// its exact legacy behavior without a migration.
	MessageFormat string `json:"message_format,omitempty"` //nolint:tagliatelle // matches dashboard form key
}

func (s *MattermostSender) parseSettings(payload *Payload) (*mattermostSettings, error) {
	data, err := json.Marshal(payload.Integration.Settings)
	if err != nil {
		return nil, fmt.Errorf("parsing mattermost settings: %w", err)
	}

	var settings mattermostSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("parsing mattermost settings: %w", err)
	}

	// Backward compatibility: some rows may still carry the legacy camelCase
	// "webhookUrl" key (e.g. created via raw API calls before the struct tag
	// was aligned to "webhook_url" to match the dashboard form).
	settings.WebhookURL = webhookURLWithLegacyFallback(settings.WebhookURL, payload.Integration.Settings)

	if settings.WebhookURL == "" {
		return nil, ErrMattermostWebhookURLNotConfigured
	}

	if settings.Username == "" {
		settings.Username = productName
	}

	switch settings.MessageFormat {
	case "":
		settings.MessageFormat = MattermostFormatAttachments
	case MattermostFormatAttachments, MattermostFormatBlocks:
	default:
		return nil, ErrMattermostMessageFormatInvalid
	}

	return &settings, nil
}

// buildOutgoingMessage picks the wire shape for one delivery. Attachments stay
// a separate struct so the legacy body is byte-for-byte what it always was;
// only the blocks branch adds props/priority.
func (s *MattermostSender) buildOutgoingMessage(
	settings *mattermostSettings, payload *Payload, jctx *jobdef.JobContext,
) any {
	if settings.MessageFormat == MattermostFormatBlocks {
		return BuildMattermostBlocksPost(payload, s.blocksRenderOptions(context.Background(), settings, payload, jctx))
	}

	return s.buildMessage(settings, payload)
}

// blocksRenderOptions mints the signed action tokens for one post. Actions are
// deliberately absent for the dashboard test message (EventKey is empty): its
// incident UID is synthetic, so a click would land on a 404.
func (s *MattermostSender) blocksRenderOptions(
	ctx context.Context, settings *mattermostSettings, payload *Payload, jctx *jobdef.JobContext,
) *MattermostBlocksRenderOptions {
	opts := &MattermostBlocksRenderOptions{
		Channel:   settings.Channel,
		Username:  settings.Username,
		IconURL:   settings.IconURL,
		ActionURL: MattermostActionURL(payload.AppBaseURL),
	}

	if payload.EventKey == "" || opts.ActionURL == "" ||
		payload.Incident == nil || payload.Integration == nil ||
		payload.Integration.OrganizationUID == "" || jctx == nil || jctx.AppConfig == nil {
		return opts
	}

	exp := jctx.ClockNow().Add(incidentlinks.MattermostActionTTL)

	token, err := incidentlinks.SignMattermostActionLink(
		ctx, jctx.AppConfig.Auth.LinkKeySource(),
		payload.Integration.OrganizationUID, payload.Incident.UID, payload.Integration.UID,
		MattermostActionAcknowledge, exp,
	)
	if err != nil {
		return opts
	}

	opts.EnableActions = true
	opts.AckToken = token

	return opts
}

type mattermostMessage struct {
	Channel     string                 `json:"channel,omitempty"`
	Username    string                 `json:"username,omitempty"`
	IconURL     string                 `json:"icon_url,omitempty"` //nolint:tagliatelle // Mattermost API format
	Attachments []mattermostAttachment `json:"attachments"`
	Priority    *MattermostPriority    `json:"priority,omitempty"`
}

type mattermostAttachment struct {
	Fallback string      `json:"fallback"`
	Color    string      `json:"color"`
	Title    string      `json:"title"`
	Fields   []chatField `json:"fields"`
	Footer   string      `json:"footer"`
	Ts       int64       `json:"ts"`
}

func (s *MattermostSender) buildMessage(settings *mattermostSettings, payload *Payload) *mattermostMessage {
	checkName := getCheckName(payload.Check)
	color, title := eventColorAndTitle(payload, checkName)
	// The title and fields render as markdown, so their user values are
	// escaped; the fallback is the plain-text notification preview and stays
	// raw. The title keeps SolidPing's own emoji shortcodes and tags.
	_, markdownTitle := eventColorAndTitle(payload, escapeMattermostMarkdown(checkName))
	fields := escapeMattermostFields(chatFields(payload, checkName))
	fallback := title + " -- " + getFailureReason(payload.Incident)

	msg := &mattermostMessage{
		Username: settings.Username,
		Attachments: []mattermostAttachment{
			{
				Fallback: fallback,
				Color:    color,
				Title:    markdownTitle,
				Fields:   fields,
				Footer:   productName,
				Ts:       payload.Incident.StartedAt.Unix(),
			},
		},
		Priority: mattermostPriorityFor(payload),
	}

	if settings.Channel != "" {
		msg.Channel = settings.Channel
	}

	if settings.IconURL != "" {
		msg.IconURL = settings.IconURL
	}

	return msg
}

// escapeMattermostFields returns a copy of fields whose values render
// literally as Mattermost markdown. chatFields stays raw because the Zulip
// sender reuses it with its own markup.
func escapeMattermostFields(fields []chatField) []chatField {
	escaped := make([]chatField, len(fields))
	for i := range fields {
		escaped[i] = fields[i]
		escaped[i].Value = escapeMattermostMarkdown(fields[i].Value)
	}

	return escaped
}
