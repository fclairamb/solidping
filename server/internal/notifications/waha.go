package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/httpclientpool"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

const (
	wahaTimeout        = 30 * time.Second
	wahaDefaultSession = "default"
	// wahaMaxTextRunes caps the outbound message text. WhatsApp's text message
	// limit is 4096 characters; the dashboard link is reserved out of the
	// budget so truncation can never cut the link itself.
	wahaMaxTextRunes = 4096
)

var (
	// ErrWahaServerURLNotConfigured is returned when the WAHA server URL is missing.
	ErrWahaServerURLNotConfigured = newConfigError("waha server url not configured", "server URL")
	// ErrWahaChatIDNotConfigured is returned when the destination chat id is missing.
	ErrWahaChatIDNotConfigured = newConfigError("waha chat id not configured", "chat id")
	// errWahaRequestFailed is a permanent, non-retryable failure for an
	// unexpected non-2xx response (other than a configuration error).
	errWahaRequestFailed = errors.New("waha request failed")
	// ErrWahaServerError is a retryable failure: the WAHA server returned a 5xx.
	ErrWahaServerError = errors.New("waha server returned a server error")

	errWahaChatIDRequired = errors.New("chat_id is required")
	errWahaChatIDType     = errors.New("chat_id must be a string")
	errWahaChatIDFormat   = errors.New(
		"chat_id must be a phone number like +33 6 12 34 56 78, " +
			"or a <number>@c.us / <id>@g.us chat id",
	)
	errWahaChatIDUnsupported = errors.New(
		"chat_id must be a person (<phone>@c.us) or group (<id>@g.us) chat id; " +
			"channels and other chat types are not supported in v1",
	)
	errWahaSessionFormat     = errors.New("session must be 1-64 characters of letters, digits, \"_\" or \"-\"")
	errWahaSessionType       = errors.New("session must be a string")
	errWahaServerURLRequired = errors.New("server_url is required")
	errWahaServerURLType     = errors.New("server_url must be a string")
	errWahaAPIKeyType        = errors.New("api_key must be a string")

	wahaSessionRe     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	wahaPersonChatRe  = regexp.MustCompile(`^\d{6,15}@c\.us$`)
	wahaGroupChatRe   = regexp.MustCompile(`^[0-9-]{8,}@g\.us$`)
	wahaPhoneDigitsRe = regexp.MustCompile(`^\d{6,15}$`)
	// WAHA versions report a disconnected session in the body of a 404, 422
	// and (common in the wild) a 500; these two tight, case-insensitive shapes
	// cover "Session not found"/"not working"/"not connected" and a
	// "status ... not WORKING" phrase, without turning every 5xx into a config
	// error.
	wahaSessionErrorRe = regexp.MustCompile(
		`(?i)(session[^.\n]{0,80}not\s+(found|working|connected)|` +
			`status[^\n]{0,40}not\s*working)`,
	)
)

// WahaSender sends notifications through a self-hosted WAHA (WhatsApp HTTP API)
// server. WAHA drives an unofficial WhatsApp Web client, so the dashboard and
// docs warn that the number it runs on can be banned.
type WahaSender struct{}

// wahaSettings is the per-connection settings shape for a WAHA channel. The
// keys use snake_case to match the dashboard form field names
// (integration-form.tsx writes "server_url" / "api_key" / "session" /
// "chat_id"), not Go's default camelCase convention.
type wahaSettings struct {
	ServerURL string `json:"server_url"` //nolint:tagliatelle // matches dashboard form key
	APIKey    string `json:"api_key"`    //nolint:tagliatelle // matches dashboard form key
	Session   string `json:"session"`
	ChatID    string `json:"chat_id"` //nolint:tagliatelle // matches dashboard form key
}

// wahaSendTextRequest is the JSON body WAHA's POST /api/sendText endpoint
// expects.
type wahaSendTextRequest struct {
	Session string `json:"session"`
	ChatID  string `json:"chatId"`
	Text    string `json:"text"`
}

// NormalizeWahaChatID turns a user-entered destination into WAHA's chatId
// form. A bare international number (with optional +, spaces, dots, hyphens or
// parentheses) becomes <digits>@c.us; anything containing "@" is kept as-is
// when it is a supported person (<phone>@c.us) or group (<id>@g.us) chat id.
// Channels (@newsletter) and other chat types are rejected in v1.
func NormalizeWahaChatID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errWahaChatIDRequired
	}

	if strings.Contains(trimmed, "@") {
		lower := strings.ToLower(trimmed)

		if wahaPersonChatRe.MatchString(lower) || wahaGroupChatRe.MatchString(lower) {
			return lower, nil
		}

		return "", errWahaChatIDUnsupported
	}

	digits := strings.Map(func(char rune) rune {
		switch char {
		case '+', '-', '.', '(', ')':
			return -1
		default:
			if unicode.IsSpace(char) {
				return -1
			}

			return char
		}
	}, trimmed)

	if !wahaPhoneDigitsRe.MatchString(digits) {
		return "", errWahaChatIDFormat
	}

	return digits + "@c.us", nil
}

// normalizeWahaSession defaults an empty session to "default" and validates
// the rest against WAHA's session-name alphabet.
func normalizeWahaSession(raw string) (string, error) {
	session := strings.TrimSpace(raw)
	if session == "" {
		session = wahaDefaultSession
	}

	if !wahaSessionRe.MatchString(session) {
		return "", errWahaSessionFormat
	}

	return session, nil
}

// NormalizeWahaSettings returns a copy of a WAHA connection's settings with
// server_url trimmed, session defaulted/validated and chat_id normalized.
// Used by the integrations service on create and on the merged PATCH result,
// so the stored row is canonical before encryption.
func NormalizeWahaSettings(settings models.JSONMap) (models.JSONMap, error) {
	out := make(models.JSONMap, len(settings)+2)
	for key, value := range settings {
		out[key] = value
	}

	serverURL, err := normalizeWahaServerURLSetting(out)
	if err != nil {
		return nil, err
	}

	out["server_url"] = serverURL

	if apiKeyErr := validateWahaAPIKeySetting(out); apiKeyErr != nil {
		return nil, apiKeyErr
	}

	session, err := normalizeWahaSessionSetting(out)
	if err != nil {
		return nil, err
	}

	out["session"] = session

	chatID, err := normalizeWahaChatIDSetting(out)
	if err != nil {
		return nil, err
	}

	out["chat_id"] = chatID

	return out, nil
}

func normalizeWahaServerURLSetting(settings models.JSONMap) (string, error) {
	raw, present := settings["server_url"]
	if !present || raw == nil {
		return "", errWahaServerURLRequired
	}

	serverURL, ok := raw.(string)
	if !ok {
		return "", errWahaServerURLType
	}

	serverURL = strings.TrimSpace(serverURL)
	if serverURL == "" {
		return "", errWahaServerURLRequired
	}

	return serverURL, nil
}

func validateWahaAPIKeySetting(settings models.JSONMap) error {
	raw, present := settings["api_key"]
	if !present || raw == nil {
		return nil
	}

	if _, ok := raw.(string); !ok {
		return errWahaAPIKeyType
	}

	return nil
}

func normalizeWahaSessionSetting(settings models.JSONMap) (string, error) {
	raw, present := settings["session"]
	if !present || raw == nil {
		return normalizeWahaSession("")
	}

	session, ok := raw.(string)
	if !ok {
		return "", errWahaSessionType
	}

	return normalizeWahaSession(session)
}

func normalizeWahaChatIDSetting(settings models.JSONMap) (string, error) {
	raw, present := settings["chat_id"]
	if !present || raw == nil {
		return "", errWahaChatIDRequired
	}

	rawChat, ok := raw.(string)
	if !ok {
		return "", errWahaChatIDType
	}

	return NormalizeWahaChatID(rawChat)
}

// escapeWahaText makes a user-controlled value render literally in a WhatsApp
// message. WhatsApp has no backslash escape; inserting a zero-width space
// (U+200B) after each formatting marker (*, _, ~, `) breaks the
// marker-to-text adjacency the parser needs for emphasis without changing how
// the text reads. The same "platform has no escape" approach as
// breakLinkSyntax for Teams.
func escapeWahaText(text string) string {
	if !strings.ContainsAny(text, "*_~`") {
		return text
	}

	var builder strings.Builder

	builder.Grow(len(text) + len(text)/8)

	for _, char := range text {
		builder.WriteRune(char)
		if strings.ContainsRune("*_~`", char) {
			builder.WriteRune('\u200b')
		}
	}

	return builder.String()
}

// wahaLinkURL is the dashboard page an alert links to: the incident when there
// is one, else the check. "" when the base URL is not reachable from another
// device (same rule as the Telegram bot link).
func wahaLinkURL(payload *Payload) string {
	baseURL := publicDashboardBaseURL(payload.AppBaseURL)
	if baseURL == "" {
		return ""
	}

	if link := incidentDashURL(baseURL, payload.OrgSlug, payload.Incident); link != "" {
		return link
	}

	return checkDashURL(baseURL, payload.OrgSlug, payload.Check)
}

// buildText renders the plain-text WhatsApp body using the shared chat
// helpers: an emoji + bold title, one labeled line per field, then the
// dashboard link alone on its own line. User-controlled values are escaped so
// they cannot inject WhatsApp formatting.
func (s *WahaSender) buildText(payload *Payload) string {
	checkName := getCheckName(payload.Check)
	_, title := eventColorAndTitle(payload, checkName)
	fields := chatFields(payload, checkName)

	emoji, rest := splitEmojiPrefix(title)
	prefix := chatEmojiPrefix(emoji)

	var builder strings.Builder

	fmt.Fprintf(&builder, "%s*%s*", prefix, escapeWahaText(rest))

	for i := range fields {
		fmt.Fprintf(&builder, "\n%s: %s", fields[i].Title, escapeWahaText(fields[i].Value))
	}

	body := builder.String()
	link := wahaLinkURL(payload)

	if link == "" {
		return truncateRunes(body, wahaMaxTextRunes)
	}

	budget := wahaMaxTextRunes - 2 - utf8.RuneCountInString(link)
	if budget <= 0 {
		body = ""
	} else {
		body = truncateRunes(body, budget)
	}

	return body + "\n\n" + link
}

// Send sends a notification through WAHA.
func (s *WahaSender) Send(ctx context.Context, jctx *jobdef.JobContext, payload *Payload) error {
	settings, err := s.parseSettings(payload)
	if err != nil {
		return err
	}

	body, err := json.Marshal(wahaSendTextRequest{
		Session: settings.Session,
		ChatID:  settings.ChatID,
		Text:    s.buildText(payload),
	})
	if err != nil {
		return fmt.Errorf("marshaling waha message: %w", err)
	}

	guard := egressGuardFrom(jctx)
	if urlErr := ValidateSenderURL(ctx, guard, settings.ServerURL); urlErr != nil {
		return urlErr
	}

	endpoint := strings.TrimRight(settings.ServerURL, "/") + "/api/sendText"

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("creating waha request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", productName)

	// The API key is optional (WAHA can run without one): send the header only
	// when configured, and never in the URL.
	if settings.APIKey != "" {
		req.Header.Set("X-Api-Key", settings.APIKey)
	}

	client := httpclientpool.NewGuardedClient(wahaTimeout, guard)

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return jobdef.NewRetryableError(fmt.Errorf("sending waha notification: %w", err))
		}

		return fmt.Errorf("sending waha notification: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, _ := readCappedBody(resp.Body, senderMaxResponseBody)

	return classifyWahaResponse(resp.StatusCode, respBody, settings.Session, resp.Header.Get("Retry-After"))
}

func (s *WahaSender) parseSettings(payload *Payload) (*wahaSettings, error) {
	data, err := json.Marshal(payload.Integration.Settings)
	if err != nil {
		return nil, fmt.Errorf("parsing waha settings: %w", err)
	}

	var settings wahaSettings
	if err = json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("parsing waha settings: %w", err)
	}

	settings.ServerURL = strings.TrimSpace(settings.ServerURL)
	if settings.ServerURL == "" {
		return nil, ErrWahaServerURLNotConfigured
	}

	if strings.TrimSpace(settings.ChatID) == "" {
		return nil, ErrWahaChatIDNotConfigured
	}

	session, err := normalizeWahaSession(settings.Session)
	if err != nil {
		return nil, newConfigError("waha "+err.Error(), "session")
	}

	settings.Session = session

	chatID, err := NormalizeWahaChatID(settings.ChatID)
	if err != nil {
		return nil, newConfigError(err.Error(), "chat id")
	}

	settings.ChatID = chatID

	return &settings, nil
}

// classifyWahaResponse turns an HTTP status + body into nil (success), a
// configuration error (operator action required), a retryable error, or a
// permanent failure.
func classifyWahaResponse(statusCode int, body []byte, session, retryAfter string) error {
	if statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices {
		return nil
	}

	snippet := bodySnippet(body)

	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return newConfigError(
			fmt.Sprintf("waha rejected the API key (status %d: %s)", statusCode, snippet),
			"API key",
		)
	}

	if statusCode == http.StatusTooManyRequests {
		retryable := jobdef.NewRetryableError(
			fmt.Errorf("%w: rate limited: %s", errWahaRequestFailed, snippet),
		)
		if delay := parseWahaRetryAfter(retryAfter); delay > 0 {
			retryable.After = delay
		}

		return retryable
	}

	if wahaSessionErrorRe.Match(body) {
		return newConfigError(
			fmt.Sprintf(
				"WAHA session `%s` is not connected: scan the QR code again in the WAHA web UI (status %d: %s)",
				session, statusCode, snippet,
			),
			"WhatsApp session",
		)
	}

	if statusCode >= http.StatusInternalServerError {
		return jobdef.NewRetryableError(
			fmt.Errorf("%w: status %d: %s", ErrWahaServerError, statusCode, snippet),
		)
	}

	return fmt.Errorf("%w: status %d: %s", errWahaRequestFailed, statusCode, snippet)
}

// parseWahaRetryAfter reads a Retry-After header expressed as delta-seconds.
// Zero means "no usable hint".
func parseWahaRetryAfter(raw string) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || seconds <= 0 {
		return 0
	}

	return time.Duration(seconds) * time.Second
}
