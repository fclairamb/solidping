package db

// CheckGroupSubtreeSQL returns a subquery selecting the UID of the live group
// named by root and the UIDs of its live descendants (spec 2026-12-08-02).
//
// It is the one place that expands a check group to its subtree, so every
// consumer (list filters, status page selectors and components, maintenance
// windows, SLOs, report schedules, declared incidents, the status rollup)
// agrees on what "the checks of a group" means.
//
// root is a SQL expression: "?" to bind a group UID, or a column such as
// "t.check_group_uid" for the reverse question, "is this target the check's
// group or one of its ancestors" (`c.check_group_uid IN (subtree of t)`).
//
// A group has at most models.MaxCheckGroupDepth (3) levels, so a group G is in
// the subtree of root exactly when root is G, G's parent or G's grandparent:
// one self-join, plain SQL that runs unchanged on Postgres and SQLite. The
// aliases are suffixed so the fragment can be nested in a query that already
// uses short aliases.
func CheckGroupSubtreeSQL(root string) string {
	return "SELECT sg_sub.uid FROM check_groups AS sg_sub " +
		"LEFT JOIN check_groups AS sg_par ON sg_par.uid = sg_sub.parent_uid " +
		"WHERE sg_sub.deleted_at IS NULL AND " +
		root + " IN (sg_sub.uid, sg_sub.parent_uid, sg_par.parent_uid)"
}
