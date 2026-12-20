import { describe, expect, it } from "vitest";

import { byteLength, joinList, lineDiff, secretWarningLines, splitList } from "./knowledge";

describe("knowledge helpers", () => {
  it("warns on lines that look like secrets, never on prose", () => {
    expect(secretWarningLines("intro\npassword: see the vault\nToken = x\nno secret here")).toEqual([2, 3]);
  });

  it("diffs lines", () => {
    expect(lineDiff("a\nb\nc", "a\nc\nd")).toEqual([
      { kind: "same", text: "a" },
      { kind: "removed", text: "b" },
      { kind: "same", text: "c" },
      { kind: "added", text: "d" },
    ]);
    expect(lineDiff("", "x")).toEqual([
      { kind: "removed", text: "" },
      { kind: "added", text: "x" },
    ]);
  });

  it("counts bytes", () => {
    expect(byteLength("é")).toBe(2);
  });

  it("splits and joins a comma-separated trigger list", () => {
    expect(splitList(" http, tcp ,, env:prod ")).toEqual(["http", "tcp", "env:prod"]);
    expect(splitList("")).toEqual([]);
    expect(joinList(["http", "tcp"])).toBe("http, tcp");
    expect(joinList(undefined)).toBe("");
  });
});
