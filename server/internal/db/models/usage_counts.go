package models

import "time"

// UsageCounts is the raw, anonymous census behind the usage ping. It holds only
// numbers and database-side type keys; the caller decides which type keys may
// be reported by name.
type UsageCounts struct {
	Users              int
	Orgs               int
	StatusPages        int
	Checks             int
	ChecksByType       map[string]int
	Integrations       int
	IntegrationsByType map[string]int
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

	// AgentsByKind and AgentsByStatus count live (not deleted) agents.
	AgentsByKind   map[string]int
	AgentsByStatus map[string]int
	// AgentsSeen24h counts live agents seen in the last day.
	AgentsSeen24h int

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

	// Incidents7d counts incidents started in the last 7 days.
	Incidents7d int
	// NotificationsSent7dByType counts notifications sent in the last 7 days,
	// by channel type.
	NotificationsSent7dByType map[string]int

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
