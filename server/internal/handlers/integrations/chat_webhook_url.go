package integrations

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/integrations/discord"
)

// detectChatWebhookURL reports the native integration type a chat webhook URL
// belongs to ("discord", "slack-webhook" or "msteams"), or "" when the URL is
// not a known chat webhook. The generic webhook body (the SolidPing event
// envelope) is refused by these endpoints, so a generic webhook pointing at
// one can never deliver.
func detectChatWebhookURL(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}

	if discord.ValidateWebhookURL(trimmed) == nil {
		return string(models.ConnectionTypeDiscord), "Discord"
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", ""
	}

	host := strings.ToLower(parsed.Hostname())

	switch {
	case host == slackIncomingWebhookHost:
		return string(models.ConnectionTypeSlackWebhook), "Slack"
	case strings.HasSuffix(host, ".webhook.office.com"),
		strings.HasSuffix(host, ".logic.azure.com"),
		strings.HasSuffix(host, ".powerplatform.com"):
		return string(models.ConnectionTypeMSTeams), "Microsoft Teams"
	}

	return "", ""
}

// rejectChatWebhookURL fails with ErrInvalidSettings, naming the native
// integration, when a generic webhook URL is a known chat webhook.
func rejectChatWebhookURL(connType models.ConnectionType, raw string) error {
	if connType != models.ConnectionTypeWebhook {
		return nil
	}

	native, label := detectChatWebhookURL(raw)
	if native == "" {
		return nil
	}

	return fmt.Errorf("%w: this is a %s webhook URL: use the %s integration (type %q) instead of a generic webhook",
		ErrInvalidSettings, label, label, native)
}

// lastDeliveryLookback bounds how many recent notification rows are scanned
// to find the latest finished (sent or failed) delivery.
const lastDeliveryLookback = 20

// lastDeliveryError returns the latest failed delivery of a connection when
// it is more recent than the latest successful one, nil otherwise. A lookup
// error is non-fatal: the field is informational.
func (s *Service) lastDeliveryError(ctx context.Context, orgUID, connectionUID string) *LastDeliveryError {
	rows, err := s.db.ListIncidentNotifications(ctx, orgUID, db.ListIncidentNotificationsFilter{
		ConnectionUID: connectionUID,
		Limit:         lastDeliveryLookback,
	})
	if err != nil {
		return nil
	}

	for _, row := range rows {
		switch row.Status {
		case models.IncidentNotificationStatusSent:
			return nil
		case models.IncidentNotificationStatusFailed:
			out := &LastDeliveryError{At: row.CreatedAt, EventType: row.EventType}
			if row.FailedAt != nil {
				out.At = *row.FailedAt
			}

			if row.Error != nil {
				out.Error = *row.Error
			}

			if row.DeliveryDetails != nil {
				out.HTTPStatusCode = row.DeliveryDetails.HTTPStatusCode
			}

			return out
		}
	}

	return nil
}

// rejectChatWebhookURLOnUpdate applies rejectChatWebhookURL only when the
// PATCH changes the URL, so an existing integration stays editable.
func rejectChatWebhookURLOnUpdate(connType models.ConnectionType, existing, merged map[string]any) error {
	newURL, _ := merged["url"].(string)
	oldURL, _ := existing["url"].(string)

	if newURL == oldURL {
		return nil
	}

	return rejectChatWebhookURL(connType, newURL)
}
