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
}
