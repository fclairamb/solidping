package knowledge

import (
	"slices"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Limits of a runbook trigger (spec 2026-12-11-12).
const (
	// MaxTriggerValues is how many values one trigger key holds.
	MaxTriggerValues = 20
	// MaxTriggerValueLength is the size limit of one trigger value, in characters.
	MaxTriggerValueLength = 200
)

// Events a runbook trigger is matched against.
const (
	// EventNone is no incident: the context of a check, read outside one.
	EventNone = ""
	// EventIncident is a check incident.
	EventIncident = models.TriggerOnIncident
	// EventDegraded is a degraded incident.
	EventDegraded = models.TriggerOnDegraded
)

// MatchInput is what a runbook trigger is matched against.
type MatchInput struct {
	CheckType string
	// Labels are the check's labels as "key:value".
	Labels []string
	// FailureReason is the reason of the incident, empty outside one.
	FailureReason string
	// Event is EventIncident, EventDegraded or EventNone.
	Event string
}

func triggerOnValues() []string {
	return []string{models.TriggerOnIncident, models.TriggerOnDegraded, models.TriggerOnAny}
}

// NormalizeTrigger checks a trigger and returns it trimmed, or nil when it
// says nothing (always relevant). Only a runbook has one.
func NormalizeTrigger(kind models.KnowledgeKind, trigger *models.KnowledgeTrigger) (*models.KnowledgeTrigger, error) {
	if trigger == nil {
		return nil, nil //nolint:nilnil // No trigger is a valid, empty result.
	}

	out := &models.KnowledgeTrigger{}

	var err error

	if out.CheckTypes, err = normalizeValues("trigger.checkTypes", trigger.CheckTypes, false); err != nil {
		return nil, err
	}

	if out.FailureReasonContains, err = normalizeValues(
		"trigger.failureReasonContains", trigger.FailureReasonContains, false,
	); err != nil {
		return nil, err
	}

	if out.Labels, err = normalizeValues("trigger.labels", trigger.Labels, true); err != nil {
		return nil, err
	}

	out.On = strings.ToLower(strings.TrimSpace(trigger.On))
	if out.On != "" && !slices.Contains(triggerOnValues(), out.On) {
		return nil, invalid("trigger.on", "must be one of %s", strings.Join(triggerOnValues(), ", "))
	}

	if IsEmptyTrigger(out) {
		return nil, nil //nolint:nilnil // An empty trigger is stored as none.
	}

	if kind != models.KnowledgeKindRunbook {
		return nil, invalid("trigger", "only a runbook has a trigger")
	}

	return out, nil
}

func normalizeValues(field string, values []string, label bool) ([]string, error) {
	var out []string

	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || slices.Contains(out, value) {
			continue
		}

		if len([]rune(value)) > MaxTriggerValueLength {
			return nil, invalid(field, "a value is longer than %d characters", MaxTriggerValueLength)
		}

		if label {
			key, val, found := strings.Cut(value, ":")
			if !found || strings.TrimSpace(key) == "" || strings.TrimSpace(val) == "" {
				return nil, invalid(field, "%q is not key:value", value)
			}
		}

		out = append(out, value)
	}

	if len(out) > MaxTriggerValues {
		return nil, invalid(field, "holds more than %d values", MaxTriggerValues)
	}

	return out, nil
}

// IsEmptyTrigger reports whether a trigger sets no key.
func IsEmptyTrigger(trigger *models.KnowledgeTrigger) bool {
	return trigger == nil || (len(trigger.CheckTypes) == 0 && len(trigger.FailureReasonContains) == 0 &&
		len(trigger.Labels) == 0 && trigger.On == "")
}

// TriggerMatchesCheck reports whether the check keys of a trigger (checkTypes,
// labels) match a check. The failure reason and the event are matched at
// incident time.
func TriggerMatchesCheck(trigger *models.KnowledgeTrigger, checkType string, labels []string) bool {
	if trigger == nil {
		return true
	}

	if len(trigger.CheckTypes) > 0 && !slices.Contains(trigger.CheckTypes, checkType) {
		return false
	}

	for _, label := range trigger.Labels {
		if !slices.Contains(labels, label) {
			return false
		}
	}

	return true
}

// TriggerMatches reports whether a runbook applies: every key it sets
// matches. Outside an incident (EventNone), on is not evaluated and a
// failureReasonContains never matches.
func TriggerMatches(trigger *models.KnowledgeTrigger, input *MatchInput) bool {
	if trigger == nil {
		return true
	}

	if !TriggerMatchesCheck(trigger, input.CheckType, input.Labels) {
		return false
	}

	if len(trigger.FailureReasonContains) > 0 && !reasonContains(input.FailureReason, trigger.FailureReasonContains) {
		return false
	}

	if input.Event == EventNone {
		return true
	}

	switch trigger.On {
	case models.TriggerOnAny:
		return true
	case models.TriggerOnDegraded:
		return input.Event == EventDegraded
	default:
		return input.Event == EventIncident
	}
}

func reasonContains(reason string, needles []string) bool {
	reason = strings.ToLower(reason)
	if reason == "" {
		return false
	}

	for _, needle := range needles {
		if strings.Contains(reason, strings.ToLower(needle)) {
			return true
		}
	}

	return false
}

// LabelStrings renders labels as "key:value".
func LabelStrings(labels []*models.Label) []string {
	out := make([]string, 0, len(labels))
	for _, label := range labels {
		out = append(out, label.Key+":"+label.Value)
	}

	return out
}
