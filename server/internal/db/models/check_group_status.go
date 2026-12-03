package models

// RollupGroupStatus derives a single, read-time status for a check group from
// the per-status counts of its considered member checks (spec
// 2026-08-01-01). Callers must pre-filter counts to enabled, non-deleted
// members — this function has no opinion on which checks are "in" the group,
// only on how to combine their statuses.
//
// Deliberately Better-Stack-shaped: partial failure reads as "degraded" (not
// a blanket "down"), and a warning-only member doesn't paint the whole group
// red. The worst-of rank is down > validating > warning > stale > up
// (spec 2026-09-25-02). Rules, in priority order:
//
//  1. No considered members (or the map only contains CheckStatusCreated
//     entries) → CheckStatusCreated.
//  2. All considered members down → CheckStatusDown.
//  3. Some but not all down → CheckStatusDegraded.
//  4. No down, at least one validating → CheckStatusValidating (a failure
//     already observed outranks "up, but something to report").
//  5. No down/validating, at least one warning → CheckStatusWarning.
//  6. Otherwise at least one stale → CheckStatusStale: a member we cannot see
//     is not a member we know is up, so an all-stale group reads stale, never
//     created, and one stale member keeps the group from reading green.
//  7. Otherwise, at least one up → CheckStatusUp.
//  8. Falls back to CheckStatusCreated (e.g. members whose status doesn't
//     match any of the above — in practice only CheckStatusCreated, since
//     CheckStatusDegraded is never a live per-check status).
func RollupGroupStatus(counts map[CheckStatus]int) CheckStatus {
	down, total := GroupCounts(counts)
	if total == 0 {
		return CheckStatusCreated
	}

	switch {
	case down == total:
		return CheckStatusDown
	case down > 0:
		return CheckStatusDegraded
	case counts[CheckStatusValidating] > 0:
		return CheckStatusValidating
	case counts[CheckStatusWarning] > 0:
		return CheckStatusWarning
	case counts[CheckStatusStale] > 0:
		return CheckStatusStale
	case counts[CheckStatusUp] > 0:
		return CheckStatusUp
	default:
		return CheckStatusCreated
	}
}

// GroupCounts reads a group's per-status member counts (the enabled,
// non-deleted members GetCheckGroupStatusCounts returns) and returns how many
// are down, then how many there are. The status page's group roll-up and the
// auto-publish group impact level both count through it, so they agree.
func GroupCounts(counts map[CheckStatus]int) (int, int) {
	total := 0
	for _, n := range counts {
		total += n
	}

	return counts[CheckStatusDown], total
}
