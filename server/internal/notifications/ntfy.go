package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/httpclientpool"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

const ntfyTimeout = 30 * time.Second

const ntfyDefaultServerURL = "https://ntfy.sh"

var (
	// ErrNtfyTopicNotConfigured is returned when the ntfy topic is missing.
	ErrNtfyTopicNotConfigured = newConfigError("ntfy topic not configured", "topic")
	// errNtfyRequestFailed is returned when the ntfy request fails.
	errNtfyRequestFailed = errors.New("ntfy request failed")
)

// NtfySender sends notifications via ntfy.
type NtfySender struct{}

// Send sends a notification to ntfy.
func (s *NtfySender) Send(ctx context.Context, jctx *jobdef.JobContext, payload *Payload) error {
	settings, err := s.parseSettings(payload)
	if err != nil {
		return err
	}

	guard := egressGuardFrom(jctx)
	if urlErr := ValidateSenderURL(ctx, guard, settings.ServerURL); urlErr != nil {
		return urlErr
	}

	url := strings.TrimRight(settings.ServerURL, "/") + "/" + settings.Topic
	title, body, priority, tags := s.buildContent(settings, payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("creating ntfy request: %w", err)
	}

	req.Header.Set("Title", title)
	req.Header.Set("Priority", priority)
	req.Header.Set("Tags", tags)
	req.Header.Set("User-Agent", productName)

	// Click opens the incident from the notification. It is also the only
	// place the incident uid travels, for agents that consume the topic.
	if incidentURL := incidentDashURL(payload.AppBaseURL, payload.OrgSlug, payload.Incident); incidentURL != "" {
		req.Header.Set("Click", incidentURL)
	}

	token := settings.AuthToken
	if token == "" {
		token = settings.AccessToken
	}

	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := httpclientpool.NewGuardedClient(ntfyTimeout, guard)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("sending ntfy notification: %w", httpclientpool.RedactURLError(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		respBody, _ := readCappedBody(resp.Body, senderMaxResponseBody)

		return fmt.Errorf("%w: status %d: %s", errNtfyRequestFailed, resp.StatusCode, bodySnippet(respBody))
	}

	return nil
}

// NtfySettingServerURL is the canonical ntfy server URL key, the one the
// dashboard form writes. NtfyLegacySettingServerURL is the name the sender
// read before spec 2026-10-08-03; it is still read as a fallback.
const (
	NtfySettingServerURL       = "server_url"
	NtfyLegacySettingServerURL = "serverUrl"
)

type ntfySettings struct {
	ServerURL string `json:"server_url"` //nolint:tagliatelle // matches dashboard form key
	Topic     string `json:"topic"`
	// AuthToken is the canonical access-token key, the one the credentials
	// registry encrypts (conn_secrets.go). accessToken is the legacy name.
	AuthToken       string            `json:"auth_token"` //nolint:tagliatelle // matches the secret registry key
	AccessToken     string            `json:"accessToken"`
	PriorityMapping map[string]string `json:"priorityMapping"`
	// Priority is the dashboard's single 1-5 priority. When set, it replaces
	// the default priority of every event except resolved (like gotify).
	Priority *int `json:"priority"`
}

func (s *NtfySender) parseSettings(payload *Payload) (*ntfySettings, error) {
	data, err := json.Marshal(payload.Integration.Settings)
	if err != nil {
		return nil, fmt.Errorf("parsing ntfy settings: %w", err)
	}

	var settings ntfySettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, fmt.Errorf("parsing ntfy settings: %w", err)
	}

	if settings.ServerURL == "" {
		settings.ServerURL = firstStringSetting(payload.Integration.Settings, []string{NtfyLegacySettingServerURL})
	}

	if settings.ServerURL == "" {
		settings.ServerURL = ntfyDefaultServerURL
	}

	if settings.Topic == "" {
		return nil, ErrNtfyTopicNotConfigured
	}

	return &settings, nil
}

func ntfyDefaultPriorities() map[string]string {
	return map[string]string{
		"created":   "urgent",
		"escalated": "high",
		"resolved":  "default",
		"reopened":  "high",
	}
}

// ntfyDegradedPriority is the priority of an open degraded incident, whatever
// the outage priorities are: a degradation is notify-only, never a page, and
// an "urgent" (5) one is how a channel gets muted along with real outages.
const ntfyDegradedPriority = "default"

func (s *NtfySender) getPriority(settings *ntfySettings, payload *Payload) string {
	eventType := payload.EventType

	if isDegradedIncident(payload.Incident) && opensIncident(eventType) {
		return ntfyDegradedPriority
	}

	// Strip "incident." prefix for lookup
	shortType := strings.TrimPrefix(eventType, "incident.")

	if settings.PriorityMapping != nil {
		if p, ok := settings.PriorityMapping[shortType]; ok {
			return p
		}
	}

	if settings.Priority != nil && *settings.Priority >= 1 && *settings.Priority <= 5 &&
		eventType != eventTypeIncidentResolved {
		return strconv.Itoa(*settings.Priority)
	}

	defaults := ntfyDefaultPriorities()
	if p, ok := defaults[shortType]; ok {
		return p
	}

	return "default"
}

func (s *NtfySender) buildContent(
	settings *ntfySettings, payload *Payload,
) (string, string, string, string) {
	checkName := getCheckName(payload.Check)
	priority := s.getPriority(settings, payload)

	if payload.EventType == eventTypeIncidentReminder {
		return reminderTitle(payload), reminderPlainBody(payload), priority, "alarm_clock"
	}

	var title, body, tags string

	switch payload.EventType {
	case eventTypeIncidentCreated:
		title = openedTag(payload.Incident) + checkName
		tags = ntfyOpenedTags(payload.Incident)
		body = s.buildDownBody(payload, checkName)
	case eventTypeIncidentResolved:
		title = resolvedTag(payload.Incident) + checkName
		tags = "white_check_mark"
		body = s.buildResolvedBody(payload, checkName)
	case eventTypeIncidentEscalated:
		title = "[ESCALATED] " + degradedMark(payload.Incident) + checkName
		tags = ntfyTagWarning
		body = s.buildEscalatedBody(payload, checkName)
	case eventTypeIncidentReopened:
		title = fmt.Sprintf("[REOPENED] %s%s (relapse #%d)",
			degradedMark(payload.Incident), checkName, payload.Incident.RelapseCount)
		tags = "repeat"
		body = s.buildDownBody(payload, checkName)
	case eventTypeIncidentComment:
		title = commentTitle(payload)
		tags = "speech_balloon"
		body = commentPlainBody(payload)
	case eventTypeIncidentAcknowledged:
		title = ackTitle(payload)
		tags = "white_check_mark"
		body = ackPlainBody(payload)
	case eventTypeIncidentUnacknowledged:
		title = unackTitle(payload)
		tags = ntfyTagWarning
		body = unackPlainBody(payload)
	default:
		title = "[UPDATE] " + checkName
		tags = "bell"
		body = "An incident update occurred for " + checkName
	}

	return title, body, priority, tags
}

// ntfyTagWarning is the ⚠️ tag: escalations, withdrawn acks, degradations.
const ntfyTagWarning = "warning"

// ntfyOpenedTags is the tag of an incident.created: 🚨 for an outage, ⚠️ for a
// degraded incident, whose check is usually up.
func ntfyOpenedTags(incident *models.Incident) string {
	if isDegradedIncident(incident) {
		return ntfyTagWarning
	}

	return "rotating_light"
}

func (s *NtfySender) buildDownBody(payload *Payload, checkName string) string {
	var builder strings.Builder

	fmt.Fprintf(&builder, "Check: %s (%s)\n", checkName, payload.Check.Type)

	if isDegradedIncident(payload.Incident) {
		writeDegradedLines(&builder, payload.Incident)
	} else {
		fmt.Fprintf(&builder, "Cause: %s\n", getFailureReason(payload.Incident))
		fmt.Fprintf(&builder, "Failure count: %s\n", strconv.Itoa(payload.Incident.FailureCount))
	}

	fmt.Fprintf(&builder, "Started: %s", payload.Incident.StartedAt.Format(time.RFC3339))

	writeRegionLine(&builder, payload)

	return builder.String()
}

func (s *NtfySender) buildResolvedBody(payload *Payload, checkName string) string {
	var builder strings.Builder

	if lead := resolvedLeadSentence(payload.Incident); lead != "" {
		builder.WriteString(lead + "\n")
	}

	fmt.Fprintf(&builder, "Check: %s (%s)\n", checkName, payload.Check.Type)

	if payload.Incident.ResolvedAt != nil {
		duration := payload.Incident.ResolvedAt.Sub(payload.Incident.StartedAt)
		fmt.Fprintf(&builder, "Duration: %s", formatDuration(duration))
	}

	writeRegionLine(&builder, payload)

	return builder.String()
}

func (s *NtfySender) buildEscalatedBody(payload *Payload, checkName string) string {
	var builder strings.Builder

	fmt.Fprintf(&builder, "Check: %s (%s)\n", checkName, payload.Check.Type)

	if isDegradedIncident(payload.Incident) {
		writeDegradedLines(&builder, payload.Incident)
	} else {
		fmt.Fprintf(&builder, "Cause: %s\n", getFailureReason(payload.Incident))
		fmt.Fprintf(&builder, "Failures: %d\n", payload.Incident.FailureCount)
	}

	fmt.Fprintf(&builder, "Duration: %s", formatDuration(time.Since(payload.Incident.StartedAt)))

	writeRegionLine(&builder, payload)

	return builder.String()
}
