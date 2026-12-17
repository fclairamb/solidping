import { describe, expect, it } from "vitest";
import {
  checkLiveState,
  incidentLiveState,
  nextAction,
  type CheckLiveState,
  type IncidentLiveState,
} from "./incident-communication";

const CHECKS: CheckLiveState[] = ["up", "down", "degraded", "unknown"];
const INCIDENTS: IncidentLiveState[] = [
  "active",
  "acknowledged",
  "snoozed",
  "resolved",
];

describe("nextAction", () => {
  it("suggests publishing when nothing is public, unless the incident is over", () => {
    for (const check of CHECKS) {
      for (const incident of INCIDENTS) {
        expect(nextAction(check, incident, [])).toBe(
          incident === "resolved" ? "none" : "publish",
        );
      }
    }
  });

  it("suggests an update for an open publication while the check is not up", () => {
    for (const state of ["investigating", "identified", "monitoring"]) {
      for (const check of ["down", "degraded", "unknown"] as const) {
        for (const incident of ["active", "acknowledged", "snoozed"] as const) {
          expect(nextAction(check, incident, [state])).toBe("postUpdate");
        }
      }
    }
  });

  it("suggests resolving the publication once the check is up or the incident closed", () => {
    for (const state of ["investigating", "identified", "monitoring"]) {
      for (const incident of INCIDENTS) {
        expect(nextAction("up", incident, [state])).toBe("resolvePublication");
      }
      for (const check of CHECKS) {
        expect(nextAction(check, "resolved", [state])).toBe(
          "resolvePublication",
        );
      }
    }
  });

  it("suggests resolving the incident when every publication is resolved", () => {
    for (const check of CHECKS) {
      for (const incident of ["active", "acknowledged", "snoozed"] as const) {
        expect(nextAction(check, incident, ["resolved", "resolved"])).toBe(
          "resolveIncident",
        );
      }
      expect(nextAction(check, "resolved", ["resolved"])).toBe("none");
    }
  });

  it("looks at the open publications when there are several", () => {
    expect(nextAction("down", "active", ["resolved", "investigating"])).toBe(
      "postUpdate",
    );
  });
});

describe("live states", () => {
  it("maps check statuses", () => {
    expect(checkLiveState("up")).toBe("up");
    expect(checkLiveState("timeout")).toBe("down");
    expect(checkLiveState("error")).toBe("down");
    expect(checkLiveState("down")).toBe("down");
    expect(checkLiveState("degraded")).toBe("degraded");
    expect(checkLiveState(undefined)).toBe("unknown");
  });

  it("derives the incident state", () => {
    expect(incidentLiveState({ state: "resolved" })).toBe("resolved");
    expect(incidentLiveState({ state: "active" })).toBe("active");
    expect(
      incidentLiveState({ state: "active", acknowledgedAt: "2026-01-01" }),
    ).toBe("acknowledged");
    expect(
      incidentLiveState({
        state: "active",
        acknowledgedAt: "2026-01-01",
        snoozedUntil: new Date(Date.now() + 60000).toISOString(),
      }),
    ).toBe("snoozed");
    expect(
      incidentLiveState({
        state: "active",
        snoozedUntil: new Date(Date.now() - 60000).toISOString(),
      }),
    ).toBe("active");
  });
});
