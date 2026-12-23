package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/integrations/telegram"
)

// The values of IntegrationTestResult.Code and TelegramChatsResult.Code for a
// telegram-bot integration: the dashboard turns them into a sentence.
const (
	TestResultCodeTelegramChatIsBot     = "TELEGRAM_CHAT_IS_BOT"
	TestResultCodeTelegramChatNotFound  = "TELEGRAM_CHAT_NOT_FOUND"
	TestResultCodeTelegramBotBlocked    = "TELEGRAM_BOT_BLOCKED"
	TestResultCodeTelegramUnauthorized  = "TELEGRAM_UNAUTHORIZED"
	TestResultCodeTelegramRateLimited   = "TELEGRAM_RATE_LIMITED"
	TestResultCodeTelegramUnreachable   = "TELEGRAM_UNREACHABLE"
	TestResultCodeTelegramWebhookActive = "TELEGRAM_WEBHOOK_ACTIVE"
)

// settingsKeyTelegramBotToken is the telegram-bot setting holding the token.
const settingsKeyTelegramBotToken = "bot_token"

// telegramErrorCode names the class of a Bot API failure, or "" when it has no
// sentence of its own.
func telegramErrorCode(err error) string {
	var apiErr *telegram.APIError

	switch {
	case errors.Is(err, telegram.ErrChatIsBot):
		return TestResultCodeTelegramChatIsBot
	case errors.Is(err, telegram.ErrChatNotFound):
		return TestResultCodeTelegramChatNotFound
	case errors.Is(err, telegram.ErrBotBlocked):
		return TestResultCodeTelegramBotBlocked
	case errors.Is(err, telegram.ErrUnauthorized):
		return TestResultCodeTelegramUnauthorized
	case errors.Is(err, telegram.ErrRateLimited):
		return TestResultCodeTelegramRateLimited
	case errors.Is(err, telegram.ErrTransport):
		return TestResultCodeTelegramUnreachable
	case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict:
		// getUpdates is refused while a webhook is set or another program
		// polls the bot.
		return TestResultCodeTelegramWebhookActive
	default:
		return ""
	}
}

// TelegramChatsRequest asks for the chats a bot recently heard from, before
// or after the integration is saved.
type TelegramChatsRequest struct {
	// Settings are the form's current values; only bot_token is read. An
	// empty one means the stored token when IntegrationUID is set.
	Settings map[string]any `json:"settings"`
	// IntegrationUID names a saved telegram-bot integration. Optional.
	IntegrationUID string `json:"integrationUid,omitempty"`
}

// TelegramChatsResult is the outcome. Always HTTP 200: the caller reads
// Success, like IntegrationTestResult.
type TelegramChatsResult struct {
	Success     bool                  `json:"success"`
	BotUsername string                `json:"botUsername,omitempty"`
	Chats       []telegram.RecentChat `json:"chats,omitzero"`
	Code        string                `json:"code,omitempty"`
	Error       string                `json:"error,omitempty"`
}

// FindTelegramChats lists the chats the bot recently heard from, so the form
// can fill chat_id. It reads pending updates without consuming them and never
// touches the bot's webhook.
func (s *Service) FindTelegramChats(
	ctx context.Context, orgSlug string, req *TelegramChatsRequest,
) (*TelegramChatsResult, error) {
	if err := s.checkTypePolicy(models.ConnectionTypeTelegramBot); err != nil {
		return nil, err
	}

	token, err := s.telegramBotToken(ctx, orgSlug, req)
	if err != nil {
		return nil, err
	}

	// A token of another shape cannot be a Telegram one, and it goes into the
	// request path: never send it.
	if !telegramBotTokenRe.MatchString(token) {
		return &TelegramChatsResult{
			Code:  TestResultCodeTelegramUnauthorized,
			Error: "bot_token is not a Telegram bot token",
		}, nil
	}

	baseURL := config.DefaultTelegramBaseURL
	if s.appConfig != nil {
		baseURL = s.appConfig.Telegram.ResolvedBaseURL()
	}

	client, err := telegram.NewClientWithBaseURL(token, baseURL)
	if err != nil {
		return nil, fmt.Errorf("building telegram client: %w", err)
	}

	bot, err := client.GetMe(ctx)
	if err != nil {
		return telegramChatsFailure(err), nil
	}

	chats, err := client.RecentChats(ctx)
	if err != nil {
		return telegramChatsFailure(err), nil
	}

	return &TelegramChatsResult{Success: true, BotUsername: bot.Username, Chats: chats}, nil
}

func telegramChatsFailure(err error) *TelegramChatsResult {
	// The client never puts the token in an error.
	return &TelegramChatsResult{Code: telegramErrorCode(err), Error: err.Error()}
}

// telegramBotToken is the typed token, else the stored one of the named
// integration, which must be a telegram-bot one of this organization.
func (s *Service) telegramBotToken(ctx context.Context, orgSlug string, req *TelegramChatsRequest) (string, error) {
	typed, _ := req.Settings[settingsKeyTelegramBotToken].(string)
	typed = strings.TrimSpace(typed)

	stored, err := s.storedTelegramBotToken(ctx, orgSlug, req.IntegrationUID, typed == "")
	if err != nil {
		return "", err
	}

	token := typed
	if token == "" {
		token = strings.TrimSpace(stored)
	}

	if token == "" {
		return "", fmt.Errorf("%w: bot_token is required", ErrInvalidSettings)
	}

	return token, nil
}

// storedTelegramBotToken checks that the organization, and the integration
// when one is named, are the right ones, and returns the integration's token
// when it is wanted.
func (s *Service) storedTelegramBotToken(
	ctx context.Context, orgSlug, integrationUID string, wanted bool,
) (string, error) {
	if integrationUID == "" {
		_, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrOrganizationNotFound
		}

		return "", err
	}

	conn, err := s.loadChannel(ctx, orgSlug, integrationUID)
	if err != nil {
		return "", err
	}

	if conn.Type != models.ConnectionTypeTelegramBot {
		return "", ErrInvalidConnectionType
	}

	if !wanted {
		return "", nil
	}

	settings, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return "", err
	}

	stored, _ := settings[settingsKeyTelegramBotToken].(string)

	return stored, nil
}

// FindTelegramChats handles POST /orgs/:org/integrations/telegram-bot/find-chats.
func (h *Handler) FindTelegramChats(writer http.ResponseWriter, req *http.Request) error {
	var body TelegramChatsRequest
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		return h.WriteValidationError(writer, "Invalid JSON", []base.ValidationErrorField{
			{Name: invalidJSONField, Message: invalidJSONMessage},
		})
	}

	result, err := h.svc.FindTelegramChats(req.Context(), httpx.Param(req, "org"), &body)
	if err != nil {
		return h.handleError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, result)
}
