import { describe, expect, it } from "vitest";

import { rememberEnabled, splitByEnabled } from "@/lib/check-selection-enabled";

const known = rememberEnabled(new Map(), [
  { uid: "on", enabled: true },
  { uid: "off", enabled: false },
  { uid: "absent" },
]);

describe("splitByEnabled", () => {
  it("splits a mixed selection, an absent state reading as enabled", () => {
    expect(splitByEnabled(["off", "on", "absent"], known)).toEqual({ enabled: ["on", "absent"], disabled: ["off"] });
  });

  it("leaves one side empty on a uniform selection", () => {
    expect(splitByEnabled(["on"], known).disabled).toEqual([]);
    expect(splitByEnabled(["off"], known).enabled).toEqual([]);
  });
});

describe("rememberEnabled", () => {
  it("keeps the checks a new filter no longer loads, and refreshes the others", () => {
    const next = rememberEnabled(known, [{ uid: "on", enabled: false }]);
    expect(splitByEnabled(["on", "off", "absent"], next)).toEqual({ enabled: ["absent"], disabled: ["on", "off"] });
    // The previous map is left alone.
    expect(known.get("on")).toBe(true);
  });
});
