import { describe, expect, it } from "vitest";
import { buildDeclareBody, validateDeclareDraft, type DeclareDraft } from "./declare-incident";

const base: DeclareDraft = {
  title: " Payments slow ",
  severity: "major",
  description: "",
  targetKind: "none",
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
  it("sends the check only", () => {
    const body = buildDeclareBody({
      ...base, description: " d ", targetKind: "check", checkUid: "c1", groupUid: "g1",
    });
    expect(body).toEqual({ title: "Payments slow", severity: "major", description: "d", check: "c1" });
  });
  it("sends the group only", () => {
    const body = buildDeclareBody({ ...base, targetKind: "group", checkUid: "c1", groupUid: "g1" });
    expect(body.checkGroup).toBe("g1");
    expect(body.check).toBeUndefined();
  });
});
