import { describe, expect, it } from "vitest";
import { buildDeclareBody, validateDeclareDraft, type DeclareDraft } from "./declare-incident";

const base: DeclareDraft = {
  title: " Payments slow ",
  severity: "major",
  description: "",
  checkUids: [],
  groupUids: [],
};

describe("validateDeclareDraft", () => {
  it("accepts a title only", () => {
    expect(validateDeclareDraft(base)).toBeNull();
  });
  it("refuses an empty or too long title and description", () => {
    expect(validateDeclareDraft({ ...base, title: "  " })).toBe("titleRequired");
    expect(validateDeclareDraft({ ...base, title: "x".repeat(151) })).toBe("titleTooLong");
    expect(validateDeclareDraft({ ...base, description: "x".repeat(3001) })).toBe(
      "descriptionTooLong",
    );
  });
});

describe("buildDeclareBody", () => {
  it("sends no target by default", () => {
    expect(buildDeclareBody(base)).toEqual({ title: "Payments slow", severity: "major" });
  });
  it("sends the lists and none of the legacy fields", () => {
    const body = buildDeclareBody({
      ...base, description: " d ", checkUids: ["c1", "c2"], groupUids: ["g1"],
    });
    expect(body).toEqual({
      title: "Payments slow", severity: "major", description: "d",
      checks: ["c1", "c2"], checkGroups: ["g1"],
    });
    expect(body).not.toHaveProperty("check");
    expect(body).not.toHaveProperty("checkGroup");
  });
  it("omits an empty list", () => {
    const body = buildDeclareBody({ ...base, groupUids: ["g1"] });
    expect(body).not.toHaveProperty("checks");
    expect(body.checkGroups).toEqual(["g1"]);
  });
});

describe("target limit", () => {
  it("refuses more than 50 targets in total", () => {
    const many = (n: number) => Array.from({ length: n }, (_, i) => `u${i}`);
    expect(validateDeclareDraft({ ...base, checkUids: many(30), groupUids: many(20) })).toBeNull();
    expect(validateDeclareDraft({ ...base, checkUids: many(30), groupUids: many(21) })).toBe(
      "tooManyTargets",
    );
  });
});
