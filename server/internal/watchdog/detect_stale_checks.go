package watchdog

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// SubjectStaleChecks is the stable subject of the stale-checks anomaly: one
// anomaly per run carrying a count, never one per check.
const SubjectStaleChecks = "unexplained"

// staleChecksReported is how many of the longest-silent checks the digest names.
const staleChecksReported = 3

// staleCheck is one stale check the dark-region detector does not explain.
type staleCheck struct {
	ref      string
	orgUID   string
	orgSlug  string
	regions  []string
	silentAt time.Time
	silence  time.Duration
}

// detectStaleChecks reports checks in the `stale` ("No data") status whose
// placement regions are NOT all dark or asleep (spec 2026-09-25-02 §6, issue
// #1395: a region whose only agents sleep within their declared idle window
// explains its stale checks too).
//
// A stale check in a dark region is already reported — by the dark-region
// detector, and to the org by the region notice — so counting it here would
// report the same outage twice. What is left is the platform bug class: a
// check whose region is alive but which still produced nothing (a stuck
// scheduler, a lease leak, rate limiting, a claim bug). Only the operator can
// fix those, and nothing else surfaces them.
//
// It reads the SAME RegionHealth report the dark-region detector evaluated, so
// "dark" has one definition per run. Without that report it cannot tell a
// region outage from a platform bug, and fails rather than guess.
func (s *Service) detectStaleChecks(
	ctx context.Context, cfg *Config, report *checks.RegionHealthReport,
) ([]Anomaly, error) {
	if report == nil {
		// Deliberately a failure, not an empty result: reporting every stale
		// check would double-report a region outage, reporting none would read
		// as "healthy". Only this detector's DEPENDENTS go down with region
		// health — fleet-collapse and stale-incidents are unaffected.
		return nil, fmt.Errorf("%w: cannot tell dark regions from platform bugs", ErrRegionHealthUnavailable)
	}

	placements, err := s.db.ListStaleCheckPlacements(ctx)
	if err != nil {
		return nil, fmt.Errorf("list stale checks: %w", err)
	}

	unexplained := unexplainedStaleChecks(placements, report, s.now())
	if len(unexplained) == 0 {
		return nil, nil
	}

	anomaly := staleChecksAnomaly(unexplained, cfg)
	if limited := s.rateLimitedOrgs(ctx, unexplained); len(limited) > 0 {
		anomaly.Detail += "\n" + strings.Join(limited, "\n")
	}

	return []Anomaly{anomaly}, nil
}

// rateLimitedOrgs has one line per org of the stale checks whose runs the
// per-org rate cap skipped today: a likely reason for the silence. It covers
// the first staleChecksReported such orgs, longest-silent check first, like the
// checks the digest names. Best-effort: a failed read only loses the reason.
func (s *Service) rateLimitedOrgs(ctx context.Context, stale []staleCheck) []string {
	if s.checkRates == nil {
		return nil
	}

	seen := make(map[string]struct{}, len(stale))
	lines := make([]string, 0, staleChecksReported)

	for i := range stale {
		check := &stale[i]
		if _, ok := seen[check.orgUID]; ok {
			continue
		}

		seen[check.orgUID] = struct{}{}

		rate, err := s.checkRates.ChecksPerMinuteStatus(ctx, check.orgUID)
		if err != nil {
			slog.WarnContext(ctx, "Failed to read the check rate of an org with stale checks",
				"org_uid", check.orgUID, "error", err)

			continue
		}

		if rate.SkippedToday == 0 || rate.Limit == nil {
			continue
		}

		lines = append(lines, fmt.Sprintf(
			"- org %s is rate limited: %d runs skipped today (UTC), %.1f checks/min scheduled for a cap of %d",
			check.orgSlug, rate.SkippedToday, rate.Demand, *rate.Limit))

		if len(lines) == staleChecksReported {
			break
		}
	}

	return lines
}

// awakeRegions indexes a RegionHealth report: for every region with an awake
// worker (cloud: slug; private: `<org slug>/<slug>`), how long a check may have
// been silent there without it being a platform bug
// (RegionHealthRow.AwakeIdleAllowance, 0 for a region without idle windows). A
// region missing from the map is unserved: nothing is running it right now, and
// its stale checks are explained however long they have been silent. The key ""
// stands for any-region jobs: claimable by every cloud worker, they are
// unserved only when all the cloud regions are, and get the shortest allowance.
//
// "Nothing running" is wider than the dark-region detector's "dark": it also
// covers a region whose live workers are all asleep within the idle window
// they declared (LiveWorkers > 0, AwakeWorkers == 0), such as a dozing phone
// agent. Its checks going stale is the agent sleeping as announced, not a
// platform bug (issue #1395). Past that window the region is dark and the
// dark-region detector reports it.
//
// The allowance covers the same agent once it is back: it counts as awake from
// its first frame, before it had a chance to run the checks it slept through.
func awakeRegions(report *checks.RegionHealthReport) map[string]time.Duration {
	awake := make(map[string]time.Duration, len(report.Regions))

	for i := range report.Regions {
		row := &report.Regions[i]
		if row.AwakeWorkers == 0 {
			continue
		}

		awake[darkRegionSubject(row)] = row.AwakeIdleAllowance

		if row.Organization == "" {
			if shortest, ok := awake[""]; !ok || row.AwakeIdleAllowance < shortest {
				awake[""] = row.AwakeIdleAllowance
			}
		}
	}

	return awake
}

// placementKey is how a check_jobs region is keyed against the report.
func placementKey(placement *models.StaleCheckPlacement) string {
	if regions.IsPrivateRegion(placement.Region) {
		return placement.OrganizationSlug + "/" + placement.Region
	}

	return placement.Region
}

// unexplainedStaleChecks keeps the stale checks with at least one placement
// region that is awake (neither dark nor asleep) and that they have been silent
// in for longer than its idle windows allow, longest-silent first.
func unexplainedStaleChecks(
	placements []models.StaleCheckPlacement, report *checks.RegionHealthReport, now time.Time,
) []staleCheck {
	awake := awakeRegions(report)

	type entry struct {
		check     staleCheck
		explained bool
	}

	byCheck := make(map[string]*entry, len(placements))
	order := make([]string, 0, len(placements))

	for i := range placements {
		placement := &placements[i]

		current, ok := byCheck[placement.CheckUID]
		if !ok {
			silentAt := placement.CreatedAt
			if placement.LastResultAt != nil {
				silentAt = *placement.LastResultAt
			}

			current = &entry{
				check: staleCheck{
					ref:      placementReference(placement),
					orgUID:   placement.OrganizationUID,
					orgSlug:  placement.OrganizationSlug,
					silentAt: silentAt,
					silence:  now.Sub(silentAt),
				},
				explained: true,
			}
			byCheck[placement.CheckUID] = current
			order = append(order, placement.CheckUID)
		}

		label := placement.Region

		switch {
		case label == "":
			label = "any region"
		case regions.IsPrivateRegion(label):
			label = fmt.Sprintf("%s (private, served by org %s's agent)", label, placement.OrganizationSlug)
		}

		current.check.regions = append(current.check.regions, label)

		// Judged at the report's own instant: that is when the region was awake.
		silence := report.GeneratedAt.Sub(current.check.silentAt)

		if allowance, ok := awake[placementKey(placement)]; ok && (allowance == 0 || silence > allowance) {
			current.explained = false
		}
	}

	out := make([]staleCheck, 0, len(order))

	for _, uid := range order {
		if current := byCheck[uid]; !current.explained {
			out = append(out, current.check)
		}
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].silence > out[j].silence })

	return out
}

// placementReference names a stale check the way a human refers to it:
// `<org>/<slug>`, falling back to the name.
func placementReference(placement *models.StaleCheckPlacement) string {
	name := "(unnamed check)"

	switch {
	case placement.CheckSlug != nil && *placement.CheckSlug != "":
		name = *placement.CheckSlug
	case placement.CheckName != nil && *placement.CheckName != "":
		name = *placement.CheckName
	}

	return placement.OrganizationSlug + "/" + name
}

// staleChecksAnomaly folds every unexplained stale check into ONE anomaly.
func staleChecksAnomaly(stale []staleCheck, cfg *Config) Anomaly {
	severity := SeverityWarning
	if len(stale) >= cfg.StaleChecksCriticalCount {
		severity = SeverityCritical
	}

	shown := stale
	if len(shown) > staleChecksReported {
		shown = shown[:staleChecksReported]
	}

	details := make([]string, 0, len(shown)+1)

	for i := range shown {
		details = append(details, fmt.Sprintf("- %s, in %s: last result %s, %s ago",
			shown[i].ref, strings.Join(shown[i].regions, ", "),
			shown[i].silentAt.UTC().Format("15:04 UTC"), roundDuration(shown[i].silence)))
	}

	if hidden := len(stale) - len(shown); hidden > 0 {
		details = append(details, fmt.Sprintf("- and %d more", hidden))
	}

	return Anomaly{
		Detector: DetectorStaleChecks,
		Subject:  SubjectStaleChecks,
		Severity: severity,
		Headline: staleChecksHeadline(len(stale)),
		Detail:   strings.Join(details, "\n"),
		Remediation: "find why the scheduler skips the check: its check_jobs row (scheduled_at, lease_expires_at), " +
			"rate limiting, and the logs of the worker or agent serving the region.",
		Count: len(stale),
	}
}

// staleChecksHeadline says what happened in plain words, singular or plural.
func staleChecksHeadline(count int) string {
	if count == 1 {
		return "This check stopped producing results (\"No data\"), yet its region is up: a worker or agent " +
			"there is awake. Not a region outage, so SolidPing itself stopped running it."
	}

	return "These checks stopped producing results (\"No data\"), yet their region is up: a worker or agent " +
		"there is awake. Not a region outage, so SolidPing itself stopped running them."
}
