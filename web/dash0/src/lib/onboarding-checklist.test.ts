import { describe, expect, it } from "vitest";

import type { Integration } from "@/api/hooks";
import {
  guideSurfaces,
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

describe("guideSurfaces", () => {
  const steps = (doneIds: string[]) =>
    ONBOARDING_STEP_IDS.map((id) => ({ id, done: doneIds.includes(id) }));
  const partial = steps(["check"]);
  const complete = steps([...ONBOARDING_STEP_IDS]);
  const base = {
    stateLoaded: true,
    state: null,
    steps: partial,
    viewer: false,
    keptForThisVisit: false,
  };
  const T = "2026-12-16T10:00:00Z";

  // One row per line of the spec's state table.
  it.each([
    ["nothing stored, incomplete", {}, { card: true, sidebarEntry: true }],
    ["minimized, incomplete", { state: { minimizedAt: T } }, { card: false, sidebarEntry: true }],
    ["hidden, incomplete", { state: { dismissedAt: T } }, { card: false, sidebarEntry: false }],
    [
      "hidden after a minimize, incomplete",
      { state: { minimizedAt: T, dismissedAt: T } },
      { card: false, sidebarEntry: false },
    ],
    ["hidden, complete", { state: { dismissedAt: T }, steps: complete }, { card: false, sidebarEntry: false }],
    [
      "hidden, complete, card on screen when it completed",
      { state: { dismissedAt: T }, steps: complete, keptForThisVisit: true },
      { card: true, sidebarEntry: false },
    ],
    [
      "hidden, incomplete again, card kept",
      { state: { dismissedAt: T }, keptForThisVisit: true },
      { card: false, sidebarEntry: false },
    ],
    ["nothing stored, complete", { steps: complete }, { card: true, sidebarEntry: false }],
    ["minimized, complete", { state: { minimizedAt: T }, steps: complete }, { card: false, sidebarEntry: false }],
    [
      "minimized, complete, card kept",
      { state: { minimizedAt: T }, steps: complete, keptForThisVisit: true },
      { card: true, sidebarEntry: false },
    ],
  ])("%s", (_name, over, expected) => {
    expect(guideSurfaces({ ...base, ...over })).toEqual(expected);
  });

  // Spec 2026-12-16-23: an org holding only its first-boot samples has the
  // check step open, and the guide shows: its first row asks for an address.
  it("shows the card and the entry on an org holding only samples", () => {
    expect(guideSurfaces({ ...base, steps: steps([]), hasAnyCheck: true })).toEqual({
      card: true,
      sidebarEntry: true,
    });
  });

  it.each([
    ["the ui-state answer is not known yet", { stateLoaded: false }],
    ["the progress never answered", { steps: undefined }],
    ["the organization has no check", { steps: steps([]) }],
    ["no step at all", { steps: [] }],
    ["the member is a viewer", { viewer: true }],
    ["a legacy { dismissedAt } value", { state: { dismissedAt: T } }],
    ["only samples and the stats not known", { steps: steps([]), hasAnyCheck: false }],
  ])("shows nothing when %s", (_name, over) => {
    expect(guideSurfaces({ ...base, ...over })).toEqual({
      card: false,
      sidebarEntry: false,
    });
  });
});
