package models

import "time"

// UsageCounts is the raw, anonymous census behind the usage ping. It holds only
// numbers and database-side type keys; the caller decides which type keys may
// be reported by name.
type UsageCounts struct {
	Users       int
	Orgs        int
	StatusPages int
	// Checks and ChecksByType count the live checks users see. The internal
	// checks each worker process creates for its own stats are left out: they
	// are counted in InternalChecksByType.
	Checks               int
	ChecksByType         map[string]int
	InternalChecksByType map[string]int
	Integrations         int
	IntegrationsByType   map[string]int
	// OldestOrgCreatedAt is nil when no live organization exists.
	OldestOrgCreatedAt *time.Time

	// UsersByLocale counts live users by the locale of their preferences; the
	// empty key is a user who never picked one.
	UsersByLocale map[string]int
	// ActiveUsers7d and ActiveUsers30d count live users whose last_active_at
	// falls within the window.
	ActiveUsers7d  int
	ActiveUsers30d int
	// UsersWithPassword counts live users that have a local password.
	UsersWithPassword int
	// IdentitiesByProvider counts the external identities of live users, by
	// provider type.
	IdentitiesByProvider map[string]int

	// Workers counts live workers; WorkersActive24h those seen in the last
	// day; WorkerRegions the distinct non-empty regions among live workers.
	Workers          int
	WorkersActive24h int
	WorkerRegions    int
	// WorkersByKind counts live workers by WorkerKind* key.
	WorkersByKind map[string]int
	// WorkersStale7d counts live workers not seen in the last 7 days (or
	// never seen): the rows a recreated container leaves behind.
	WorkersStale7d int
	// WorkerCapabilities24h counts, among the workers seen in the last day,
	// those reporting each capability. Only the Capability* names of the
	// worker model are keys; per-check-type capabilities are not counted.
	WorkerCapabilities24h map[string]int

	// AgentsByKind and AgentsByStatus count live (not deleted) agents.
	AgentsByKind   map[string]int
	AgentsByStatus map[string]int
	// AgentsSeen24h counts live agents seen in the last day.
	AgentsSeen24h int
	// The agents seen in the last day, read from their workers row, by the raw
	// value they reported: runtime, name of the app wrapping their binary and
	// version ("" when not reported). The caller buckets them before they
	// leave the instance.
	AgentsByRuntime24h map[string]int
	AgentsByWrapper24h map[string]int
	AgentsByVersion24h map[string]int

	// ChecksEnabled counts live checks that are enabled.
	ChecksEnabled int
	// ChecksByPeriod counts live checks by period bucket (see the
	// CheckPeriodBucket* keys).
	ChecksByPeriod map[string]int
	// MultiRegionChecks counts live checks that run from more than one region.
	MultiRegionChecks int
	// CheckRunsPerDay is the expected number of check executions per day:
	// every enabled check, once per period, in each of its regions.
	CheckRunsPerDay int
	// ChecksByStatus counts live checks by CheckStatus.String().
	ChecksByStatus map[string]int
	// ChecksByPlacement counts live checks by placement intent (pinned, auto).
	ChecksByPlacement map[string]int
	// ChecksByOrigin counts live checks by CheckOrigin* key.
	ChecksByOrigin map[string]int
	// ChecksWithoutNotification counts enabled checks that would notify
	// nobody: no live, enabled integration attached and no escalation policy
	// on the check or its group.
	ChecksWithoutNotification int

	// Incidents7d counts incidents started in the last 7 days.
	Incidents7d int
	// NotificationsSent7dByType counts notifications sent in the last 7 days,
	// by channel type.
	NotificationsSent7dByType map[string]int
	// NotificationsFailed7dByType counts notifications that failed in the
	// last 7 days, by channel type.
	NotificationsFailed7dByType map[string]int

	// Features counts the live rows behind optional features (see the
	// UsageFeature* keys).
	Features map[string]int

	// OverdueJobs counts pending jobs scheduled more than 5 minutes ago.
	OverdueJobs int
}

// Check period buckets of UsageCounts.ChecksByPeriod.
const (
	CheckPeriodBucket30s    = "le30s"
	CheckPeriodBucket1m     = "le1m"
	CheckPeriodBucket5m     = "le5m"
	CheckPeriodBucketLonger = "gt5m"
)

// Worker kinds of UsageCounts.WorkersByKind.
const (
	// WorkerKindServer is a worker running inside a server process.
	WorkerKindServer = "server"
	// WorkerKindAgent is the workers row of a deported agent.
	WorkerKindAgent = "agent"
)

// Check origins of UsageCounts.ChecksByOrigin.
const (
	// CheckOriginUser is a check a user created (CreatedBy is set).
	CheckOriginUser = "user"
	// CheckOriginSeeded is a check nobody created: a seeded sample, or a
	// check older than the created_by column.
	CheckOriginSeeded = "seeded"
)

// Feature keys of UsageCounts.Features.
const (
	UsageFeatureCheckGroups           = "checkGroups"
	UsageFeatureLabels                = "labels"
	UsageFeatureMaintenanceWindows    = "maintenanceWindows"
	UsageFeatureEscalationPolicies    = "escalationPolicies"
	UsageFeatureOnCallSchedules       = "onCallSchedules"
	UsageFeatureSLOs                  = "slos"
	UsageFeatureCheckDependencies     = "checkDependencies"
	UsageFeatureStatusPageSubscribers = "statusPageSubscribers"
	UsageFeatureCustomDomains         = "customDomains"
	UsageFeatureAPITokens             = "apiTokens"
)
