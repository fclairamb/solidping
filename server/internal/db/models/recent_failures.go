package models

import "time"

// RecentFailuresOptions bounds db.Service.ListRecentFailures.
type RecentFailuresOptions struct {
	// Since is the start of the window: older failed runs are ignored.
	Since time.Time
	// ExcludeMaintenance leaves out the runs recorded during a maintenance
	// window (the organization's availability policy).
	ExcludeMaintenance bool
	// Limit is the number of checks returned.
	Limit int
	// PerCheck is the number of failed runs returned for each check.
	PerCheck int
}

// CheckRecentFailures is the failed runs of one check within the window.
type CheckRecentFailures struct {
	CheckUID string
	// FailureCount counts every failed run of the window, not only Failures.
	FailureCount int
	// Failures are the newest failed runs, newest first.
	Failures []*Result
}
