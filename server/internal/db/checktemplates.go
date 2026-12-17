package db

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

// NotTemplateCheckSQL is the predicate keeping a `checks` row that is not a
// template. column is the checks UID column ("uid", "c.uid").
func NotTemplateCheckSQL(column string) string {
	return column + " NOT IN (" + TemplateCheckUIDsSQL + ")"
}
