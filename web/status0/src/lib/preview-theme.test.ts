import { describe, expect, test } from "bun:test";
import { acceptPreviewThemeEvent, applyPreviewMode, isPreviewThemeMessage } from "./preview-css";

describe("isPreviewThemeMessage", () => {
  test("accepts a well-formed message", () => {
    expect(isPreviewThemeMessage({ type: "sp:preview-theme", theme: { radius: 4 }, mode: "dark" })).toBe(true);
    expect(isPreviewThemeMessage({ type: "sp:preview-theme", theme: null, mode: null })).toBe(true);
  });

  test("rejects other shapes and message types", () => {
    expect(isPreviewThemeMessage(null)).toBe(false);
    expect(isPreviewThemeMessage("sp:preview-theme")).toBe(false);
    expect(isPreviewThemeMessage({ type: "sp:preview-css", css: "" })).toBe(false);
    expect(isPreviewThemeMessage({ type: "sp:preview-theme", theme: {}, mode: "blue" })).toBe(false);
    expect(isPreviewThemeMessage({ type: "sp:preview-theme", theme: {} })).toBe(false);
    expect(isPreviewThemeMessage({ type: "sp:preview-theme", theme: [], mode: null })).toBe(false);
    expect(isPreviewThemeMessage({ type: "sp:preview-theme", theme: "x", mode: null })).toBe(false);
  });
});

describe("applyPreviewMode", () => {
  const root = () => {
    const calls: boolean[] = [];
    return { calls, classList: { toggle: (_n: string, force: boolean) => calls.push(force) } };
  };

  test("forces dark or light regardless of the stored preference", () => {
    const dark = root();
    applyPreviewMode(dark, "dark", "light", false);
    expect(dark.calls).toEqual([true]);
    const light = root();
    applyPreviewMode(light, "light", "dark", true);
    expect(light.calls).toEqual([false]);
  });

  test("null hands control back to the stored preference, then the system", () => {
    const stored = root();
    applyPreviewMode(stored, null, "dark", false);
    expect(stored.calls).toEqual([true]);
    const system = root();
    applyPreviewMode(system, null, null, true);
    expect(system.calls).toEqual([true]);
    const none = root();
    applyPreviewMode(none, null, "light", true);
    expect(none.calls).toEqual([false]);
  });

  test("never writes the stored preference", () => {
    const store = new Map<string, string>();
    (globalThis as { localStorage?: unknown }).localStorage = {
      setItem: (k: string, v: string) => store.set(k, v),
    };
    applyPreviewMode(root(), "dark", null, false);
    expect(store.size).toBe(0);
  });
});

describe("acceptPreviewThemeEvent", () => {
  const data = { type: "sp:preview-theme", theme: { radius: 2 }, mode: "light" };

  test("accepts a same-origin event only", () => {
    expect(acceptPreviewThemeEvent({ origin: "https://a.test", data }, "https://a.test")).toEqual(data);
    expect(acceptPreviewThemeEvent({ origin: "https://evil.test", data }, "https://a.test")).toBeNull();
  });

  test("rejects a bad shape even from the same origin", () => {
    expect(acceptPreviewThemeEvent({ origin: "https://a.test", data: { type: "sp:preview-theme" } }, "https://a.test")).toBeNull();
  });
});
