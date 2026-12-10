package uptimebar

import (
	"context"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Policy says how a surface turns the counters it fetched into the availability
// it shows. It is the ONE place that decides whether probes recorded during an
// active maintenance window count (spec 2026-12-10-01).
//
// Every availability surface reads raw counters (BucketStats, with the
// maintenance subset carried alongside) and applies a Policy: the dashboard,
// the availability API, badges, the uptime report, status pages and SLOs. What
// differs between them is only where the Policy comes from:
//
//   - OrgPolicy: the org's availability.exclude_maintenance (absent = on). The
//     internal surfaces and the badges follow it.
//   - a status page's own settings.availability.excludeMaintenance and an
//     SLO's exclude_maintenance column are explicit per-object settings, and
//     build their Policy from that value instead (they are public or
//     contractual numbers an org may want to keep apart from its dashboard).
//
// The zero value is the raw policy: maintenance counts like any other probe.
type Policy struct {
	// ExcludeMaintenance removes the maintenance-tagged probes from both the
	// numerator and the denominator, and lets a bucket that failed only during
	// maintenance classify as StatusMaintenance.
	ExcludeMaintenance bool
}

// ExcludingMaintenancePolicy is the default policy: planned maintenance is not
// downtime.
func ExcludingMaintenancePolicy() Policy {
	return Policy{ExcludeMaintenance: true}
}

// OrgParameterReader is the slice of db.Service that OrgPolicy reads.
type OrgParameterReader interface {
	GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error)
}

// OrgPolicy resolves the org's availability policy from its
// availability.exclude_maintenance parameter: absent or non-boolean means on.
func OrgPolicy(ctx context.Context, reader OrgParameterReader, orgUID string) (Policy, error) {
	param, err := reader.GetOrgParameter(ctx, orgUID, models.ParamKeyAvailabilityExcludeMaintenance)
	if err != nil {
		return Policy{}, fmt.Errorf("get %s: %w", models.ParamKeyAvailabilityExcludeMaintenance, err)
	}

	return Policy{ExcludeMaintenance: models.ExcludeMaintenanceFromParam(param)}, nil
}

// Apply returns the stats the surface must compute every percentage from. It is
// idempotent: applying it to already applied stats changes nothing.
func (p Policy) Apply(stats BucketStats) BucketStats {
	if !p.ExcludeMaintenance {
		return stats
	}

	return stats.ExcludingMaintenance()
}

// ApplyAll applies the policy to every check of a window fetch
// (WindowAvailability), in place, and returns the map for chaining.
func (p Policy) ApplyAll(byCheck map[string]BucketStats) map[string]BucketStats {
	if !p.ExcludeMaintenance {
		return byCheck
	}

	for uid := range byCheck {
		byCheck[uid] = byCheck[uid].ExcludingMaintenance()
	}

	return byCheck
}

// Pct is the availability percentage under the policy, ok=false when nothing
// countable is left (no data, or measured only during excluded maintenance).
func (p Policy) Pct(stats BucketStats) (float64, bool) {
	return p.Apply(stats).AvailabilityPct()
}

// Classify returns the stats to show and the bucket's status under the policy.
// With maintenance excluded it is ClassifyStatsExcludingMaintenance, so a
// bucket that failed only during maintenance is StatusMaintenance; otherwise it
// is ClassifyStats on the raw counters.
func (p Policy) Classify(stats BucketStats, upThreshold, degradedThreshold float64) (BucketStats, string) {
	if !p.ExcludeMaintenance {
		return stats, ClassifyStats(stats, upThreshold, degradedThreshold)
	}

	return ClassifyStatsExcludingMaintenance(stats, upThreshold, degradedThreshold)
}

// MaintenanceCounts returns how many of the bucket's countable probes were
// recorded during maintenance and how many of those failed (in that order), clamped the same
// way ExcludingMaintenance clamps them. Surfaces that tell the reader what was
// excluded (the availability API's maintenanceChecks / maintenanceFailures)
// read it here rather than re-deriving the clamp.
func (b BucketStats) MaintenanceCounts() (int, int) {
	checks := min(b.MaintTotal, b.Total)

	return checks, checks - min(b.MaintUp, b.Up, checks)
}

// FromCounts lifts the dashboard's SQL tally (db.Service.GetOrgAvailability)
// into BucketStats, so the same Policy applies to it.
func FromCounts(counts models.AvailabilityCounts) BucketStats {
	return BucketStats{
		Up:         int(counts.Success),
		Total:      int(counts.Total),
		MaintUp:    int(counts.MaintSuccess),
		MaintTotal: int(counts.MaintTotal),
	}
}
