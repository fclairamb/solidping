import { describe, test, expect } from "bun:test";
import { regionDisplay } from "./region-display";

describe("regionDisplay", () => {
  test("name and emoji", () => {
    expect(
      regionDisplay(
        { region: "eu-west", regionName: "Europe West", regionEmoji: "E" },
        "Unknown region",
      ),
    ).toBe("E Europe West");
  });
  test("name only", () => {
    expect(
      regionDisplay({ region: "@dc", regionName: "Paris DC" }, "Unknown region"),
    ).toBe("Paris DC");
  });
  test("slug fallback", () => {
    expect(regionDisplay({ region: "eu-west" }, "Unknown region")).toBe(
      "eu-west",
    );
  });
  test("no region", () => {
    expect(regionDisplay({}, "Unknown region")).toBe("Unknown region");
  });
});
