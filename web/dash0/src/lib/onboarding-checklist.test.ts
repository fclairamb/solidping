import { describe, expect, it } from "vitest";

import type { Integration } from "@/api/hooks";
import {
  isChecklistVisible,
  allStepsComplete,
  completedStepCount,
  knownOnboardingSteps,
  pickTestAlertIntegration,
  ONBOARDING_STEP_IDS,
} from "@/lib/onboarding-checklist";

// The steps themselves are derived on the server (GET /orgs/:org/onboarding,
// spec 2026-12-16-10, tested in server/internal/handlers/onboarding). What is
// left here is what the browser decides: which steps it can render, the
// count, the test-alert target and the card's visibility.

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

describe("knownOnboardingSteps", () => {
  it("keeps the server's steps in the server's order", () => {
    const steps = knownOnboardingSteps(
      ONBOARDING_STEP_IDS.map((id) => ({ id, done: id === "check" })),
    );
    expect(steps.map((step) => step.id)).toEqual([...ONBOARDING_STEP_IDS]);
    expect(completedStepCount(steps)).toBe(1);
  });

  it("drops an unknown step id and does not count it", () => {
    const steps = knownOnboardingSteps([
      { id: "check", done: true },
      { id: "somethingNew", done: true },
      { id: "team", done: false },
    ]);
    expect(steps.map((step) => step.id)).toEqual(["check", "team"]);
    expect(completedStepCount(steps)).toBe(1);
    expect(steps).toHaveLength(2);
  });

  it("treats a missing answer as no steps", () => {
    expect(knownOnboardingSteps(undefined)).toEqual([]);
  });
});

describe("allStepsComplete", () => {
  it("is true only when every rendered step is done", () => {
    expect(allStepsComplete([])).toBe(false);
    expect(
      allStepsComplete([
        { id: "check", done: true },
        { id: "team", done: false },
      ]),
    ).toBe(false);
    expect(
      allStepsComplete(
        knownOnboardingSteps([
          { id: "check", done: true },
          { id: "unknown", done: false },
        ]),
      ),
    ).toBe(true);
  });
});

describe("pickTestAlertIntegration", () => {
  it("prefers the default email channel", () => {
    const picked = pickTestAlertIntegration([
      integration({ uid: "first", type: "email" }),
      integration({ uid: "default", type: "email", isDefault: true }),
    ]);
    expect(picked?.uid).toBe("default");
  });

  it("falls back to the first enabled email channel", () => {
    const picked = pickTestAlertIntegration([
      integration({ uid: "off", type: "email", enabled: false }),
      integration({ uid: "on", type: "email" }),
    ]);
    expect(picked?.uid).toBe("on");
  });

  it("returns nothing when the org has no email channel at all", () => {
    // Positive control: with an email channel present it does pick one, so
    // the undefined below is about the type and not about the fixture.
    expect(pickTestAlertIntegration([integration({ type: "email" })])).toBeDefined();

    expect(
      pickTestAlertIntegration([integration({ type: "slack" })]),
    ).toBeUndefined();
    expect(pickTestAlertIntegration(undefined)).toBeUndefined();
  });
});

describe("isChecklistVisible", () => {
  const base = {
    totalChecks: 1,
    progressLoaded: true,
    dismissalLoaded: true,
    dismissed: false,
    manuallyDismissed: false,
    allSet: false,
  };

  it("is visible for a loaded, undismissed org with a check", () => {
    expect(isChecklistVisible(base)).toBe(true);
  });

  it.each([
    ["no check yet", { totalChecks: 0 }],
    ["dismissal not loaded", { dismissalLoaded: false }],
    ["progress not loaded", { progressLoaded: false }],
    ["manually dismissed", { manuallyDismissed: true }],
    ["dismissed and incomplete", { dismissed: true }],
  ])("is hidden: %s", (_name, over) => {
    expect(isChecklistVisible({ ...base, ...over })).toBe(false);
  });

  it("stays visible once complete, even if dismissed", () => {
    expect(isChecklistVisible({ ...base, dismissed: true, allSet: true })).toBe(true);
  });
});
