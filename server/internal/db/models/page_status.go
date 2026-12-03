package models

// PageStatus is a status page's page-level rollup status (spec
// 2026-08-08-05). It is a distinct vocabulary from CheckStatus: it adds
// "maintenance" (no individual check has this concept) and gives "unknown" a
// real, honest meaning instead of silently collapsing into "operational".
type PageStatus string

// The page-level rollup vocabulary. Kept as string constants (rather than an
// int enum like CheckStatus) because this value is only ever produced at the
// read boundary and serialized straight onto the public wire — there is no
// storage representation to keep compact.
const (
	PageStatusOperational PageStatus = "operational"
	PageStatusDegraded    PageStatus = "degraded"
	// PageStatusPartial is a partial outage, between degraded and down. Only
	// an operator's declared impact (spec 2026-12-03-03) produces it: probes
	// see a component as up or down, never "partly down".
	PageStatusPartial     PageStatus = "partial"
	PageStatusDown        PageStatus = "down"
	PageStatusMaintenance PageStatus = "maintenance"
	PageStatusUnknown     PageStatus = "unknown"
)

// PageResourceStatus is the minimal per-resource input RollupPageStatus
// needs: the resource's live check status (a check's own CheckStatus, or a
// check-group resource's already rolled-up status via RollupGroupStatus) and
// whether it is currently inside an active maintenance window.
//
// Impact is the level an open status page incident declares on the resource
// (spec 2026-12-03-03). When set, it replaces the live status in the rollup:
// the operator's word wins while the incident is open.
type PageResourceStatus struct {
	Status        CheckStatus
	InMaintenance bool
	Impact        *ComponentImpact
}

// PageStatusCounts tallies how many resources landed in each PageStatus
// category. Per-resource classification applies the same maintenance-masking
// rule as the overall rollup: a resource in maintenance is counted as
// Maintenance regardless of its underlying check status.
type PageStatusCounts struct {
	Operational int
	Degraded    int
	Partial     int
	Down        int
	Maintenance int
	Unknown     int
}

// RollupPageStatus computes a status page's overall status from the live
// status of every resource across every section of the page. It is pure and
// exported — no DB access, no request context — so spec 2026-08-08-06 (the
// public summary endpoint) and spec 2026-08-08-07 (the page-level SVG badge)
// can call it directly against the same resource list ViewStatusPage builds,
// without reimplementing the aggregation.
//
// Rules, evaluated in priority order over the whole resource list:
//  1. Resources currently in maintenance are excluded from the outage scan —
//     maintenance masks failures, so a resource that goes down *during* its
//     own maintenance window never taints the page.
//     A resource with a declared impact (an open status page incident) is
//     classified by that impact instead of its live status.
//  2. Else any non-maintenance resource with CheckStatusDown -> PageStatusDown.
//     2b. Else any declared partial_outage -> PageStatusPartial.
//  3. Else any resource with CheckStatusDegraded or CheckStatusWarning ->
//     PageStatusDegraded.
//  4. Else if any resource is in maintenance -> PageStatusMaintenance.
//  5. Else if no resource has a usable status (all CheckStatusCreated or
//     CheckStatusStale / no resources at all) -> PageStatusUnknown. A stale
//     resource is never "operational" (spec 2026-09-25-02): nobody is
//     measuring it, so an all-stale page reads "Status unknown".
//  6. Else -> PageStatusOperational.
func RollupPageStatus(resources []PageResourceStatus) (PageStatus, PageStatusCounts) {
	var counts PageStatusCounts

	for i := range resources {
		switch resourcePageStatus(&resources[i]) {
		case PageStatusMaintenance:
			counts.Maintenance++
		case PageStatusDown:
			counts.Down++
		case PageStatusPartial:
			counts.Partial++
		case PageStatusDegraded:
			counts.Degraded++
		case PageStatusOperational:
			counts.Operational++
		case PageStatusUnknown:
			counts.Unknown++
		}
	}

	switch {
	case counts.Down > 0:
		return PageStatusDown, counts
	case counts.Partial > 0:
		return PageStatusPartial, counts
	case counts.Degraded > 0:
		return PageStatusDegraded, counts
	case counts.Maintenance > 0:
		return PageStatusMaintenance, counts
	case counts.Operational == 0:
		return PageStatusUnknown, counts
	default:
		return PageStatusOperational, counts
	}
}

// resourcePageStatus classifies one resource for the roll-up: maintenance
// first, then its declared impact, then its live status.
func resourcePageStatus(resource *PageResourceStatus) PageStatus {
	switch {
	case resource.InMaintenance:
		return PageStatusMaintenance
	case resource.Impact != nil && resource.Impact.Rank() > 0:
		return resource.Impact.PageStatus()
	case resource.Status == CheckStatusDown:
		return PageStatusDown
	case resource.Status == CheckStatusDegraded || resource.Status == CheckStatusWarning:
		return PageStatusDegraded
	case resource.Status == CheckStatusUp || resource.Status == CheckStatusValidating:
		return PageStatusOperational
	default:
		// CheckStatusCreated (no usable data yet), CheckStatusStale (no
		// recent real result — explicitly unknown, never operational), or
		// any status not otherwise classified.
		return PageStatusUnknown
	}
}
