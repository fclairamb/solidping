package models

import (
	"slices"
	"strings"
)

// EventCategory returns the family of an event type: the part before the
// first dot ("member" for "member.role_changed").
func EventCategory(eventType string) string {
	family, _, _ := strings.Cut(eventType, ".")

	return family
}

// EventCategories returns every event family, sorted. A test parses the
// EventType constants and fails when one's family is missing here.
func EventCategories() []string {
	out := slices.Concat(DefaultAuditStreamCategories(), OptInAuditStreamCategories())
	slices.Sort(out)

	return out
}

// DefaultAuditStreamCategories is the selection of a new stream when the
// admin names none: the security and configuration families.
func DefaultAuditStreamCategories() []string {
	return []string{
		"auth", "member", "integration", "escalation_policy", "oncall_schedule", "status_page",
		"maintenance_window", "team", "knowledge", "config", "org", "agent", "private_region",
	}
}

// OptInAuditStreamCategories are the operational families a stream carries
// only when the admin selects them.
func OptInAuditStreamCategories() []string {
	return []string{"check", "incident", "statuspage", "status_update", "region", "discovery"}
}

// IsEventCategory reports whether name is a known event family.
func IsEventCategory(name string) bool {
	return slices.Contains(EventCategories(), name)
}

// AuditStreamExcludedPrefixes are the families never streamed, whatever the
// selection: onboarding milestones are not audit facts.
func AuditStreamExcludedPrefixes() []string {
	return []string{"org.activation"}
}

// AuditStreamExcludedTypes are the event types never streamed, whatever the
// selection: one row per LLM call is usage accounting, not an audit fact.
func AuditStreamExcludedTypes() []EventType {
	return []EventType{EventTypeAIUsage}
}

// AuditStreamSelfTypes are the events about an integration that its own
// stream always carries, whatever the selection.
func AuditStreamSelfTypes() []EventType {
	return []EventType{
		EventTypeIntegrationAuditStreamEnabled, EventTypeIntegrationAuditStreamUpdated,
		EventTypeIntegrationAuditStreamDisabled, EventTypeIntegrationAuditStreamSkipped,
		EventTypeIntegrationAuditStreamFailing, EventTypeIntegrationAuditStreamRecovered,
		EventTypeIntegrationUpdated, EventTypeIntegrationDeleted,
	}
}
