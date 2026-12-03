package models

import "time"

// CheckHistoryResetBucket is one aggregated result row a history reset
// deleted, by tier and start. The archive files of these buckets go with them.
type CheckHistoryResetBucket struct {
	PeriodType string
	Start      time.Time
}

// CheckHistoryReset is the outcome of resetting the history of a check before
// a date (issue #1211).
type CheckHistoryReset struct {
	// EffectiveBefore is the date the history was actually reset before. It is
	// the requested date, moved forward to the end of the aggregated bucket
	// the requested date falls in: a bucket cannot be split.
	EffectiveBefore time.Time
	// DeletedResults counts the result rows deleted, raw and aggregated.
	DeletedResults int64
	// DeletedIncidents counts the resolved incidents deleted.
	DeletedIncidents int
	// DeletedPublications counts the status page publications withdrawn with
	// them.
	DeletedPublications int
	// Buckets lists the aggregated rows deleted (hour, day, month), deduplicated
	// across regions: their archive files are deleted after the commit.
	Buckets []CheckHistoryResetBucket
	// StatusPageUIDs lists the status pages whose publications were withdrawn.
	StatusPageUIDs []string
}
