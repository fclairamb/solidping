package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"time"

	"github.com/fclairamb/solidping/server/internal/httpclientpool"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

const googleChatTimeout = 30 * time.Second

var (
	// ErrGoogleChatWebhookURLNotConfigured is returned when the Google Chat webhook URL is missing.
	ErrGoogleChatWebhookURLNotConfigured = newConfigError("google chat webhook URL not configured", "webhook URL")
	// errGoogleChatWebhookFailed is returned when the Google Chat webhook request fails.
	errGoogleChatWebhookFailed = errors.New("google chat webhook failed")
)

// GoogleChatSender sends notifications via Google Chat webhooks.
type GoogleChatSender struct{}

// Send sends a notification to Google Chat.
func (s *GoogleChatSender) Send(ctx context.Context, jctx *jobdef.JobContext, payload *Payload) error {
	settings, err := s.parseSettings(payload)
	if err != nil {
		return err
	}

	guard := egressGuardFrom(jctx)
	if urlErr := ValidateSenderURL(ctx, guard, settings.WebhookURL); urlErr != nil {
		return urlErr
	}

	url := s.buildURL(settings, payload.Incident.UID)
	msg := s.buildMessage(payload)

	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshaling google chat payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("creating google chat request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", productName)

	client := httpclientpool.NewGuardedClient(googleChatTimeout, guard)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("sending google chat webhook: %w", httpclientpool.RedactURLError(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		respBody, _ := readCappedBody(resp.Body, senderMaxResponseBody)

		return fmt.Errorf("%w: status %d: %s", errGoogleChatWebhookFailed, resp.StatusCode, bodySnippet(respBody))
	}

	return nil
}

type googleChatSettings struct {
	// WebhookURL uses snake_case to match the dashboard form field
	// (integration-form.tsx's UrlPanel writes "webhook_url") and Discord's
	// DiscordSettings, not the Google Chat API's own casing.
	WebhookURL       string `json:"webhook_url"` //nolint:tagliatelle // matches dashboard form key
	ThreadKeyEnabled bool   `json:"threadKeyEnabled"`
}

func (s *GoogleChatSender) parseSettings(payload *Payload) (*googleChatSettings, error) {
	data, err := json.Marshal(payload.Integration.Settings)
	if err != nil {
		return nil, fmt.Errorf("parsing google chat settings: %w", err)
	}

	var settings googleChatSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("parsing google chat settings: %w", err)
	}

	// Default threadKeyEnabled to true
	if _, ok := payload.Integration.Settings["threadKeyEnabled"]; !ok {
		settings.ThreadKeyEnabled = true
	}

	// Backward compatibility: some rows may still carry the legacy camelCase
	// "webhookUrl" key (e.g. created via raw API calls before the struct tag
	// was aligned to "webhook_url" to match the dashboard form).
	settings.WebhookURL = webhookURLWithLegacyFallback(settings.WebhookURL, payload.Integration.Settings)

	if settings.WebhookURL == "" {
		return nil, ErrGoogleChatWebhookURLNotConfigured
	}

	return &settings, nil
}

func (s *GoogleChatSender) buildURL(settings *googleChatSettings, incidentUID string) string {
	webhookURL := settings.WebhookURL
	if settings.ThreadKeyEnabled {
		webhookURL += "&threadKey=" + incidentUID +
			"&messageReplyOption=REPLY_MESSAGE_FALLBACK_TO_NEW_THREAD"
	}

	return webhookURL
}

type googleChatMessage struct {
	CardsV2 []googleChatCardV2 `json:"cardsV2"`
}

type googleChatCardV2 struct {
	CardID string         `json:"cardId"`
	Card   googleChatCard `json:"card"`
}

type googleChatCard struct {
	Header   googleChatHeader    `json:"header"`
	Sections []googleChatSection `json:"sections"`
}

type googleChatHeader struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
}

type googleChatSection struct {
	Widgets []googleChatWidget `json:"widgets"`
}

type googleChatWidget struct {
	DecoratedText *googleChatDecoratedText `json:"decoratedText,omitempty"`
}

type googleChatDecoratedText struct {
	TopLabel string `json:"topLabel"`
	Text     string `json:"text"`
}

func (s *GoogleChatSender) buildMessage(payload *Payload) *googleChatMessage {
	checkName := getCheckName(payload.Check)

	var title, subtitle string

	switch payload.EventType {
	case eventTypeIncidentCreated:
		title = openedTag(payload.Incident) + checkName
		subtitle = getFailureReason(payload.Incident)
	case eventTypeIncidentResolved:
		title = resolvedTag(payload.Incident) + checkName
		subtitle = s.resolvedSubtitle(payload)
	case eventTypeIncidentEscalated:
		title = "[ESCALATED] " + degradedMark(payload.Incident) + checkName
		subtitle = fmt.Sprintf("%d consecutive failures", payload.Incident.FailureCount)

		if isDegradedIncident(payload.Incident) {
			subtitle = getFailureReason(payload.Incident)
		}
	case eventTypeIncidentReopened:
		title = fmt.Sprintf("[REOPENED] %s%s (relapse #%d)",
			degradedMark(payload.Incident), checkName, payload.Incident.RelapseCount)
		subtitle = getFailureReason(payload.Incident)
	case eventTypeIncidentComment:
		title = commentTitle(payload)
		subtitle = commentAuthor(payload.Comment)
	case eventTypeIncidentAcknowledged:
		title = ackTitle(payload)
		subtitle = ackSentence(payload)
	case eventTypeIncidentUnacknowledged:
		title = unackTitle(payload)
		subtitle = unackSentence(payload)
	case eventTypeIncidentReminder:
		title = reminderTitle(payload)
		subtitle = reminderSentence(payload)
	default:
		title = "[UPDATE] " + checkName
		subtitle = "An incident update occurred"
	}

	widgets := s.buildWidgets(payload, checkName)

	return &googleChatMessage{
		CardsV2: []googleChatCardV2{
			{
				CardID: "incident-" + payload.Incident.UID,
				Card: googleChatCard{
					Header:   googleChatHeader{Title: title, Subtitle: subtitle},
					Sections: []googleChatSection{{Widgets: widgets}},
				},
			},
		},
	}
}

func (s *GoogleChatSender) buildWidgets(payload *Payload, checkName string) []googleChatWidget {
	widgets := []googleChatWidget{
		{DecoratedText: &googleChatDecoratedText{TopLabel: mmFieldCheck, Text: checkName + " (" + payload.Check.Type + ")"}},
	}

	switch payload.EventType {
	case eventTypeIncidentComment:
		widgets = append(widgets, googleChatWidget{
			DecoratedText: &googleChatDecoratedText{TopLabel: fieldLabelComment, Text: commentText(payload.Comment)},
		})
	case eventTypeIncidentAcknowledged:
		widgets = append(widgets, googleChatWidget{
			DecoratedText: &googleChatDecoratedText{
				TopLabel: fieldLabelAcknowledgedBy, Text: ackActor(payload.Acknowledgment),
			},
		})

		if via := ackViaName(payload.Acknowledgment); via != "" {
			widgets = append(widgets, googleChatWidget{
				DecoratedText: &googleChatDecoratedText{TopLabel: fieldLabelVia, Text: via},
			})
		}
	case eventTypeIncidentUnacknowledged:
		widgets = append(widgets, googleChatWidget{
			DecoratedText: &googleChatDecoratedText{
				TopLabel: fieldLabelUnacknowledgedBy, Text: ackActor(payload.Acknowledgment),
			},
		}, googleChatWidget{
			DecoratedText: &googleChatDecoratedText{TopLabel: fieldLabelStatus, Text: unackCallToAction},
		})

		if via := ackViaName(payload.Acknowledgment); via != "" {
			widgets = append(widgets, googleChatWidget{
				DecoratedText: &googleChatDecoratedText{TopLabel: fieldLabelVia, Text: via},
			})
		}
	case eventTypeIncidentResolved:
		if payload.Incident.ResolvedAt != nil {
			duration := payload.Incident.ResolvedAt.Sub(payload.Incident.StartedAt)
			widgets = append(widgets, googleChatWidget{
				DecoratedText: &googleChatDecoratedText{TopLabel: mmFieldDuration, Text: formatDuration(duration)},
			})
		}
	default:
		if isDegradedIncident(payload.Incident) {
			facts := degradedFacts(payload.Incident)
			for i := range facts {
				widgets = append(widgets, googleChatWidget{
					DecoratedText: &googleChatDecoratedText{TopLabel: facts[i].Label, Text: facts[i].Value},
				})
			}

			break
		}

		widgets = append(widgets, googleChatWidget{
			DecoratedText: &googleChatDecoratedText{TopLabel: "Cause", Text: getFailureReason(payload.Incident)},
		}, googleChatWidget{
			DecoratedText: &googleChatDecoratedText{
				TopLabel: mmFieldFailureCount,
				Text:     strconv.Itoa(payload.Incident.FailureCount),
			},
		})
	}

	if title, text := RegionLabelFor(payload); text != "" {
		widgets = append(widgets, googleChatWidget{
			DecoratedText: &googleChatDecoratedText{TopLabel: title, Text: text},
		})
	}

	// decoratedText renders Google Chat's HTML subset (<a href>, <b>…), and
	// every value above is plain text, some of it user-controlled (check name,
	// comment, actor, failure reason): escape them all so none can add a link.
	for i := range widgets {
		if widgets[i].DecoratedText != nil {
			widgets[i].DecoratedText.Text = html.EscapeString(widgets[i].DecoratedText.Text)
		}
	}

	return widgets
}

func (s *GoogleChatSender) resolvedSubtitle(payload *Payload) string {
	if closedWithoutRecovery(payload.Incident) || degradedTurnedOff(payload.Incident) {
		return resolvedLeadSentence(payload.Incident)
	}

	if payload.Incident.ResolvedAt != nil {
		duration := formatDuration(payload.Incident.ResolvedAt.Sub(payload.Incident.StartedAt))

		// A degraded check was never down, so it did not "recover".
		if isDegradedIncident(payload.Incident) {
			return "Steady again after " + duration
		}

		return "Recovered after " + duration
	}

	return "Incident resolved"
}
