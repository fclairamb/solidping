import { describe, expect, it } from "vitest";
import { allowedIntegrationTypes } from "./integration-policy";

describe("allowedIntegrationTypes", () => {
  const all = ["slack", "telegram-bot", "webhook"] as const;

  it("keeps everything when nothing is forbidden", () => {
    expect(allowedIntegrationTypes(all, [])).toEqual([...all]);
  });

  it("hides the forbidden types and ignores unknown ids", () => {
    expect(allowedIntegrationTypes(all, ["telegram-bot", "nope"])).toEqual([
      "slack",
      "webhook",
    ]);
  });
});
