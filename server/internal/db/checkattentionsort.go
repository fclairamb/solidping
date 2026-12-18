package db

import (
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// AttentionSortExprs holds the two dialect-specific SQL expressions of the
// sort=attention order (spec 2026-12-18-10). Each store passes its own: the
// rest of the ordering and the keyset predicate are shared here so SQLite and
// PostgreSQL can never disagree on the order.
type AttentionSortExprs struct {
	// Bucket evaluates to 0 for an enabled check whose status is neither up
	// nor created, 1 for any other enabled check, 2 for a disabled check.
	Bucket string
	// NameKey is the row label compared without case: the name, else the slug.
	// It must compare bytewise on both stores (COLLATE "C" on PostgreSQL).
	NameKey string
}

// ApplyAttentionOrdering orders a checks query for sort=attention: bucket
// ascending; in bucket 0, status_changed_at descending with the rows that have
// none last; in buckets 1 and 2, the name key ascending; uid ascending as the
// final tiebreaker. It selects the bucket and the name key so the service can
// encode them into the composite cursor.
func ApplyAttentionOrdering(query *bun.SelectQuery, exprs AttentionSortExprs) *bun.SelectQuery {
	return query.
		ColumnExpr("*").
		ColumnExpr(exprs.Bucket + " AS attention_bucket").
		ColumnExpr(exprs.NameKey + " AS attention_name_key").
		OrderExpr(exprs.Bucket + " ASC").
		OrderExpr("CASE WHEN " + exprs.Bucket + " = 0 THEN status_changed_at END DESC NULLS LAST").
		OrderExpr("CASE WHEN " + exprs.Bucket + " = 0 THEN '' ELSE " + exprs.NameKey + " END ASC").
		Order("uid ASC")
}

// ApplyAttentionCursor adds the keyset predicate of the composite
// sort=attention cursor (bucket, status_changed_at, name key, uid): the rows
// strictly after the cursor row in the ApplyAttentionOrdering order. A filter
// without a complete cursor leaves the query unchanged (first page).
func ApplyAttentionCursor(
	query *bun.SelectQuery, filter *models.ListChecksFilter, exprs AttentionSortExprs,
) *bun.SelectQuery {
	if filter.CursorAttentionBucket == nil || filter.CursorUID == nil {
		return query
	}

	bucket := *filter.CursorAttentionBucket
	uid := *filter.CursorUID

	if bucket == 0 {
		if filter.CursorAttentionChangedAt == nil {
			// The cursor row is among the bucket 0 rows without a status
			// change, which come last in that bucket, ordered by uid.
			return query.Where(
				"("+exprs.Bucket+" > 0 OR ("+exprs.Bucket+" = 0 AND status_changed_at IS NULL AND uid > ?))",
				uid,
			)
		}

		changedAt := *filter.CursorAttentionChangedAt

		return query.Where(
			"("+exprs.Bucket+" > 0 OR ("+exprs.Bucket+" = 0 AND ("+
				"status_changed_at < ? OR status_changed_at IS NULL"+
				" OR (status_changed_at = ? AND uid > ?))))",
			changedAt, changedAt, uid,
		)
	}

	nameKey := ""
	if filter.CursorAttentionNameKey != nil {
		nameKey = *filter.CursorAttentionNameKey
	}

	return query.Where(
		"("+exprs.Bucket+" > ? OR ("+exprs.Bucket+" = ? AND ("+
			exprs.NameKey+" > ? OR ("+exprs.NameKey+" = ? AND uid > ?))))",
		bucket, bucket, nameKey, nameKey, uid,
	)
}
