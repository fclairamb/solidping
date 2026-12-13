import { afterEach, describe, expect, it } from "vitest";

import {
  LIST_DEFAULT_HEIGHT,
  LIST_MAX_HEIGHT,
  LIST_MIN_HEIGHT,
  clampListHeight,
  previewParamRegex,
  readListHeight,
  readSplitPreference,
  stepPreview,
  writeListHeight,
  writeSplitPreference,
} from "./check-split-view";

const store = new Map<string, string>();
Object.defineProperty(globalThis, "window", {
  value: {
    localStorage: {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
    },
  },
  configurable: true,
});

afterEach(() => store.clear());

describe("stepPreview", () => {
  const uids = ["a", "b", "c"];
  it.each([
    [undefined, 1, "a"],
    [undefined, -1, "c"],
    ["a", 1, "b"],
    ["b", -1, "a"],
    ["c", 1, "c"],
    ["a", -1, "a"],
    ["gone", 1, "a"],
  ] as const)("from %s step %s -> %s", (current, step, expected) => {
    expect(stepPreview(uids, current, step)).toBe(expected);
  });

  it("returns undefined with no rows", () => {
    expect(stepPreview([], "a", 1)).toBeUndefined();
  });
});

describe("list height and preference", () => {
  it("clamps", () => {
    expect(clampListHeight(10)).toBe(LIST_MIN_HEIGHT);
    expect(clampListHeight(5000)).toBe(LIST_MAX_HEIGHT);
    expect(clampListHeight(Number.NaN)).toBe(LIST_DEFAULT_HEIGHT);
  });

  it("round-trips through storage", () => {
    expect(readListHeight()).toBe(LIST_DEFAULT_HEIGHT);
    writeListHeight(600);
    expect(readListHeight()).toBe(600);
    expect(readSplitPreference()).toBe(false);
    writeSplitPreference(true);
    expect(readSplitPreference()).toBe(true);
  });

  it("accepts uids and slugs only", () => {
    expect(previewParamRegex.test("0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b")).toBe(true);
    expect(previewParamRegex.test("local-api")).toBe(true);
    expect(previewParamRegex.test("../x")).toBe(false);
    expect(previewParamRegex.test("")).toBe(false);
  });
});
