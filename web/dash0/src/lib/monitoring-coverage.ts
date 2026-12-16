// Pure helpers of the "Monitoring coverage" section of the Compliance page
// (spec 2026-12-16-31): which rows each list shows, in which order, and the
// translation key of each finding.
import type {
  CoverageCheckRouting,
  CoverageGap,
  CoveragePolicy,
  MonitoringCoverageReport,
} from "@/api/hooks";

/** A list longer than this shows its first rows and a "Show all" button. */
export const ROW_LIMIT = 50;

/** The rows a list renders: all of them, or the first ROW_LIMIT. */
export function visibleRows<T>(rows: T[], showAll: boolean, limit = ROW_LIMIT): T[] {
  return showAll || rows.length <= limit ? rows : rows.slice(0, limit);
}

/** The translation key (under compliance.coverage) of why a check is not paged. */
export function reasonKey(check: CoverageCheckRouting): string {
  return `reason.${check.reason ?? "no_policy"}`;
}

/** The translation key (under compliance.coverage) of one policy gap. */
export function gapKey(gap: CoverageGap): string {
  return `gaps.${gap.kind}`;
}

export interface CoverageLists {
  unrouted: CoverageCheckRouting[];
  channelOnly: CoverageCheckRouting[];
  /** Policies with gaps first, then the unused ones without gaps (muted). */
  policies: CoveragePolicy[];
  unusedPolicies: CoveragePolicy[];
  members: MonitoringCoverageReport["members"];
  disabled: MonitoringCoverageReport["disabledChecks"];
}

/** Splits the report into the four lists of the section. */
export function coverageLists(report: MonitoringCoverageReport): CoverageLists {
  const withGaps = report.policies.filter((policy) => policy.gaps.length > 0);
  // An unused policy with gaps is listed once, with its gaps, at the end.
  const unused = report.policies.filter((policy) => policy.unused);
  return {
    unrouted: report.checks.filter((check) => check.routing === "none"),
    channelOnly: report.checks.filter((check) => check.routing === "channel_only"),
    policies: withGaps.filter((policy) => !policy.unused),
    unusedPolicies: unused,
    members: report.members.filter((member) => member.unreached),
    disabled: report.disabledChecks,
  };
}

/** True when nothing needs a look: the "all clear" sentence. */
export function isAllClear(report: MonitoringCoverageReport): boolean {
  const { summary } = report;
  return (
    summary.checksUnrouted === 0 &&
    summary.policiesWithGaps === 0 &&
    summary.membersUnreached === 0 &&
    summary.checksDisabledInPeriod === 0
  );
}
