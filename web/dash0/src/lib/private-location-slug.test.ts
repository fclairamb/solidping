import { describe, expect, it } from "vitest";
import { isValidPrivateLocationSlug } from "./private-location-slug";

describe("isValidPrivateLocationSlug", () => {
  it.each(["dc1", "on-prem-paris", "a1", "a".repeat(30)])("accepts %s", (slug) => {
    expect(isValidPrivateLocationSlug(slug)).toBe(true);
  });

  it.each(["", "a", "DC1", "1dc", "-dc", "dc_1", "dc 1", "a".repeat(31)])("refuses %j", (slug) => {
    expect(isValidPrivateLocationSlug(slug)).toBe(false);
  });
});
