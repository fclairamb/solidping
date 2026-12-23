import { afterEach, describe, expect, it } from "bun:test";
import {
  languageStorageKey,
  readSavedLanguage,
  resolveStatusLanguage,
  saveLanguage,
  type LanguageSources,
} from "./language-preference";

const original = Object.getOwnPropertyDescriptor(globalThis, "localStorage");

function useStorage(storage: Partial<Storage>) {
  Object.defineProperty(globalThis, "localStorage", {
    value: storage,
    configurable: true,
  });
}

function useMemoryStorage(): Map<string, string> {
  const map = new Map<string, string>();
  useStorage({
    getItem: (k) => map.get(k) ?? null,
    setItem: (k, v) => void map.set(k, v),
  });
  return map;
}

afterEach(() => {
  if (original) Object.defineProperty(globalThis, "localStorage", original);
  else Reflect.deleteProperty(globalThis, "localStorage");
});

describe("resolveStatusLanguage", () => {
  const all: LanguageSources = {
    query: "de",
    saved: "fr",
    pageLoaded: true,
    pageLanguage: "pt-BR",
    browserLanguage: "es-ES",
  };

  it.each<[string, Partial<LanguageSources>, string]>([
    ["?lang= wins", {}, "de"],
    ["then the saved pick", { query: null }, "fr"],
    ["then the page language", { query: null, saved: null }, "pt-BR"],
    ["then the browser", { query: null, saved: null, pageLanguage: undefined }, "es"],
    [
      "then English",
      { query: null, saved: null, pageLanguage: undefined, browserLanguage: "sv" },
      "en",
    ],
    ["an empty ?lang= is no ?lang=", { query: "" }, "fr"],
  ])("%s", (_name, override, want) => {
    expect(resolveStatusLanguage({ ...all, ...override })).toBe(want);
  });

  it("applies the saved pick before the page has loaded", () => {
    expect(resolveStatusLanguage({ query: null, saved: "fr", pageLoaded: false })).toBe("fr");
  });

  it("waits for the page before the page and browser steps", () => {
    expect(
      resolveStatusLanguage({
        query: null,
        saved: null,
        pageLoaded: false,
        browserLanguage: "es",
      }),
    ).toBeNull();
  });
});

describe("the saved pick", () => {
  it("is not shared between organizations with the same slug", () => {
    useMemoryStorage();
    saveLanguage("acme", "status", "fr");

    expect(readSavedLanguage("acme", "status")).toBe("fr");
    expect(readSavedLanguage("acmetech", "status")).toBeNull();
    expect(languageStorageKey("acme", "status")).toBe("solidping_status_lang:acme/status");
  });

  it("ignores an unsupported stored value instead of reading English", () => {
    const map = useMemoryStorage();
    map.set(languageStorageKey("acme", "status"), "sv");

    expect(readSavedLanguage("acme", "status")).toBeNull();
  });

  it("survives a throwing localStorage", () => {
    const boom = () => {
      throw new Error("blocked");
    };
    useStorage({ getItem: boom, setItem: boom });

    expect(readSavedLanguage("acme", "status")).toBeNull();
    expect(() => saveLanguage("acme", "status", "fr")).not.toThrow();
  });
});
