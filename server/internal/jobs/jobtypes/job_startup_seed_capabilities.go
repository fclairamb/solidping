package jobtypes

import (
	"context"
	"slices"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkicmp"
	"github.com/fclairamb/solidping/server/internal/checkworker/egressreport"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// seedCapabilities is what this process can run, read once before the
// Default samples are seeded (#1513). nil means "unknown", and an unknown
// report seeds every sample, as before:
//   - a process that does not run checks (a `jobs` or `api` node of a split
//     deployment) knows nothing of the workers that will;
//   - egressreport.Current returns nil when its probe answered nothing, which
//     egressreport.From documents as never meaning "none".
func (r *StartupJobRun) seedCapabilities(
	ctx context.Context, jctx *jobdef.JobContext, sampleType checkerdef.ListSampleOptionType,
) []string {
	if sampleType != checkerdef.Default || jctx.AppConfig == nil ||
		!jctx.AppConfig.NodeRoles().Runs(config.NodeRoleChecks) {
		return nil
	}

	report := r.capabilityReport
	if report == nil {
		report = egressreport.Current
	}

	return report(ctx)
}

// missingSeedCapability returns the first capability the sample requires and
// the report lacks, "" when the sample can run here or the report is unknown.
// The rule is the one API placement applies: regions.RequiredCapabilities.
func missingSeedCapability(checkType checkerdef.CheckType, sample *checkerdef.CheckSpec, available []string) string {
	if available == nil {
		return ""
	}

	for _, capability := range regions.RequiredCapabilities(string(checkType), sample.Config) {
		if !slices.Contains(available, capability) {
			return capability
		}
	}

	return ""
}

// logSkippedSeed says which sample was not created, and how to get it back.
func logSkippedSeed(ctx context.Context, jctx *jobdef.JobContext, sample *checkerdef.CheckSpec, capability string) {
	attrs := []any{"slug", sample.Slug, "missing_capability", capability}

	if capability == regions.CapabilityICMP {
		attrs = append(attrs, "fix", checkicmp.Fix, "docs", checkicmp.DocsURL)
	}

	jctx.Logger.InfoContext(ctx,
		"Sample check not created: this server cannot run it; create it from the sample picker once fixed",
		attrs...)
}
