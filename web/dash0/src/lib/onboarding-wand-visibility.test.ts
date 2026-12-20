import { describe, expect, it } from "vitest";

import type { Integration, ReportSchedule } from "@/api/hooks";
import {
  hasEnabledReportSchedule,
  hasNotifiableIntegration,
} from "@/lib/onboarding-wand";

// When the integrations and report-schedules pages offer their wand. The
// getting-started guide's own steps are derived on the server (spec
// 2026-12-16-10).

function integration(overrides: Partial<Integration> = {}): Integration {
  return {
    uid: overrides.uid ?? "int-1",
    type: overrides.type ?? "email",
    name: overrides.name ?? "Email alerts",
    enabled: overrides.enabled ?? true,
    isDefault: overrides.isDefault ?? false,
    createdAt: "2026-08-28T00:00:00Z",
    updatedAt: "2026-08-28T00:00:00Z",
  };
}

function schedule(enabled: boolean): ReportSchedule {
  return {
    uid: `sched-${enabled}`,
    name: "Weekly uptime",
    frequency: "weekly",
    timezone: "UTC",
    recipients: ["alice@acme.com"],
    checkUids: [],
    checkGroupUids: [],
    includeSlos: false,
    enabled,
    createdAt: "2026-08-28T00:00:00Z",
    updatedAt: "2026-08-28T00:00:00Z",
  } as ReportSchedule;
}

describe("hasNotifiableIntegration", () => {
  it("accepts any notifiable type, so a Slack-only org is not nagged about email", () => {
    expect(
      hasNotifiableIntegration([integration({ type: "slack", uid: "s" })]),
    ).toBe(true);
    expect(hasNotifiableIntegration([integration({ type: "webhook" })])).toBe(
      true,
    );
  });

  it("ignores disabled channels and data-source-only types", () => {
    // Positive control: the same integration enabled does count, so each
    // `false` below is about the attribute under test.
    expect(hasNotifiableIntegration([integration({ type: "slack" })])).toBe(true);

    expect(
      hasNotifiableIntegration([integration({ type: "slack", enabled: false })]),
    ).toBe(false);
    expect(hasNotifiableIntegration([integration({ type: "freebox" })])).toBe(
      false,
    );
    expect(
      hasNotifiableIntegration([integration({ type: "kubernetes" })]),
    ).toBe(false);
  });

  it("treats missing data as not-done rather than crashing", () => {
    expect(hasNotifiableIntegration(undefined)).toBe(false);
    expect(hasNotifiableIntegration([])).toBe(false);
  });
});

describe("hasEnabledReportSchedule", () => {
  it("counts only enabled schedules — a disabled one sends nothing", () => {
    expect(hasEnabledReportSchedule([schedule(true)])).toBe(true);
    expect(hasEnabledReportSchedule([schedule(false)])).toBe(false);
    expect(hasEnabledReportSchedule(undefined)).toBe(false);
  });
});
