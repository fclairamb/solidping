package db

import "context"

// TemplateCheckUIDsSQL is a subquery selecting the UIDs of the checks that
// are templates: the checks carrying the reserved `solidping-template` label
// (spec 2026-12-17-30). Plain SQL that runs unchanged on Postgres and SQLite.
//
// A template never runs, so every place that counts or lists "the checks of
// an organization" for monitoring (default list, counters, quota, status page
// selectors, reports) leaves these UIDs out.
const TemplateCheckUIDsSQL = `SELECT tcl.check_uid FROM check_labels tcl
	JOIN labels tl ON tl.uid = tcl.label_uid
	WHERE tl.key = 'solidping-template' AND tl.deleted_at IS NULL`

// GoneFromSourceCheckUIDsSQL is a subquery selecting the UIDs of the checks
// promoted from a thing gone from the source that listed it (spec
// 2026-12-19-03). Plain SQL that runs unchanged on Postgres and SQLite.
const GoneFromSourceCheckUIDsSQL = `SELECT gdc.promoted_to_check_uid FROM discovered_checks gdc
	WHERE gdc.gone_at IS NOT NULL AND gdc.deleted_at IS NULL AND gdc.promoted_to_check_uid IS NOT NULL`

// NotTemplateCheckSQL is the predicate keeping a `checks` row that is not a
// template. column is the checks UID column ("uid", "c.uid").
func NotTemplateCheckSQL(column string) string {
	return column + " NOT IN (" + TemplateCheckUIDsSQL + ")"
}

// IsTemplateCheck reports whether the check carries the reserved template
// label. A lookup failure answers false: callers use it to refuse a template
// where a running check is expected, and the check itself was just read.
func IsTemplateCheck(ctx context.Context, svc Service, checkUID string) bool {
	labels, err := svc.GetLabelsForCheck(ctx, checkUID)
	if err != nil {
		return false
	}

	for _, label := range labels {
		if label.Key == "solidping-template" {
			return true
		}
	}

	return false
}
