package notifications

// Channel-agnostic pieces of a chat alert: the title and the titled fields.
// Mattermost, Zulip and Telegram render the same content with their own markup,
// so it lives here rather than on one sender a formatting change there would
// silently leak into the others.

import (
	"fmt"
	"strconv"
)

// chatField is one titled line of a chat alert. The JSON tags are Mattermost's
// attachment field shape, the only sender that marshals it as is.
type chatField struct {
	Short bool   `json:"short"`
	Title string `json:"title"`
	Value string `json:"value"`
}

// eventColorAndTitle returns the accent color and the title of an alert,
// the title prefixed with a Slack-style emoji shortcode (":red_circle: ").
// Shared by the chat senders; the ones without colors ignore the first value,
// and the ones without shortcodes translate or drop it (splitEmojiPrefix).
func eventColorAndTitle(payload *Payload, checkName string) (string, string) {
	mark := degradedMark(payload.Incident)

	switch payload.EventType {
	case eventTypeIncidentCreated:
		// Amber, not red: a degraded check is usually up right now.
		if isDegradedIncident(payload.Incident) {
			return mattermostColorOrange, ":warning: " + degradedTag + checkName
		}

		return mattermostColorRed, ":red_circle: " + downTag + checkName
	case eventTypeIncidentResolved:
		return mattermostColorGreen, ":white_check_mark: " + resolvedTag(payload.Incident) + checkName
	case eventTypeIncidentEscalated:
		return mattermostColorOrange, ":warning: [ESCALATED] " + mark + checkName
	case eventTypeIncidentReopened:
		return mattermostColorYellow, ":repeat: [REOPENED] " + mark + checkName
	case eventTypeIncidentComment:
		return mattermostColorBlue, ":speech_balloon: [COMMENT] " + checkName
	case eventTypeIncidentAcknowledged:
		return mattermostColorBlue, ":white_check_mark: [ACKNOWLEDGED] " + checkName
	case eventTypeIncidentUnacknowledged:
		return mattermostColorOrange, ":warning: [UNACKNOWLEDGED] " + checkName
	case eventTypeIncidentReminder:
		return mattermostColorOrange, ":alarm_clock: [STILL DOWN] " + checkName
	default:
		return mattermostColorOrange, "[UPDATE] " + checkName
	}
}

// chatFields is the event's fields plus the region line, shared by every
// chat sender that renders title + "Label: value" lines (Mattermost, Zulip,
// Telegram). Values are raw: each sender escapes them for its own markup.
func chatFields(payload *Payload, checkName string) []chatField {
	fields := chatEventFields(payload, checkName)

	if title, text := RegionLabelFor(payload); text != "" {
		fields = append(fields, chatField{Short: false, Title: title, Value: text})
	}

	return fields
}

func chatEventFields(payload *Payload, checkName string) []chatField {
	if payload.EventType == eventTypeIncidentResolved {
		return chatResolvedFields(payload, checkName)
	}

	if payload.EventType == eventTypeIncidentComment {
		return []chatField{
			{Short: true, Title: mmFieldCheck, Value: checkName},
			{Short: true, Title: fieldLabelAuthor, Value: commentAuthor(payload.Comment)},
			{Short: false, Title: fieldLabelComment, Value: commentText(payload.Comment)},
		}
	}

	if payload.EventType == eventTypeIncidentAcknowledged ||
		payload.EventType == eventTypeIncidentUnacknowledged {
		label := fieldLabelAcknowledgedBy
		if payload.EventType == eventTypeIncidentUnacknowledged {
			label = fieldLabelUnacknowledgedBy
		}

		fields := []chatField{
			{Short: true, Title: mmFieldCheck, Value: checkName},
			{Short: true, Title: label, Value: ackActor(payload.Acknowledgment)},
		}

		if via := ackViaName(payload.Acknowledgment); via != "" {
			fields = append(fields, chatField{Short: true, Title: fieldLabelVia, Value: via})
		}

		if payload.EventType == eventTypeIncidentUnacknowledged {
			fields = append(fields, chatField{Short: false, Title: fieldLabelStatus, Value: unackCallToAction})
		}

		return fields
	}

	fields := []chatField{
		{Short: true, Title: mmFieldCheck, Value: checkName},
		{Short: true, Title: "Type", Value: payload.Check.Type},
	}

	if isDegradedIncident(payload.Incident) {
		facts := degradedFacts(payload.Incident)
		for i := range facts {
			fields = append(fields, chatField{
				Short: facts[i].Label != mmFieldCause, Title: facts[i].Label, Value: facts[i].Value,
			})
		}
	} else {
		fields = append(fields,
			chatField{Short: false, Title: mmFieldCause, Value: getFailureReason(payload.Incident)},
			chatField{Short: true, Title: mmFieldFailureCount, Value: strconv.Itoa(payload.Incident.FailureCount)},
		)
	}

	if payload.EventType == eventTypeIncidentReminder {
		fields = append(fields, chatField{Short: false, Title: fieldLabelStatus, Value: reminderSentence(payload)})
	}

	if payload.EventType == eventTypeIncidentReopened {
		fields = append(fields, chatField{
			Short: true,
			Title: "Relapse",
			Value: fmt.Sprintf("#%d", payload.Incident.RelapseCount),
		})
	}

	return fields
}

func chatResolvedFields(payload *Payload, checkName string) []chatField {
	fields := []chatField{
		{Short: true, Title: mmFieldCheck, Value: checkName},
	}

	if lead := resolvedLeadSentence(payload.Incident); lead != "" {
		fields = append(fields, chatField{Short: false, Title: "Reason", Value: lead})
	}

	if payload.Incident.ResolvedAt != nil {
		duration := payload.Incident.ResolvedAt.Sub(payload.Incident.StartedAt)
		fields = append(fields, chatField{
			Short: true,
			Title: mmFieldDuration,
			Value: formatDuration(duration),
		})
	}

	return fields
}
