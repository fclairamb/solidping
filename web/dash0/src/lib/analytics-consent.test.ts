import { describe, expect, it } from "vitest";
import {
  ANALYTICS_CONSENT_KEY,
  CONSENT_MAX_AGE_MS,
  analyticsConsentGiven,
  analyticsNotRefused,
  browserRefusesTracking,
  readAnalyticsConsent,
  shouldAskAnalyticsConsent,
  writeAnalyticsConsent,
} from "./analytics-consent";

function memoryStorage() {
  const data = new Map<string, string>();
  return {
    getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => void data.set(key, value),
    removeItem: (key: string) => void data.delete(key),
  };
}

const plainBrowser = { doNotTrack: null, globalPrivacyControl: false };

describe("analytics consent", () => {
  it("asks when there is no answer and never loads analytics", () => {
    const storage = memoryStorage();
    expect(shouldAskAnalyticsConsent(storage, plainBrowser)).toBe(true);
    expect(analyticsConsentGiven(storage, plainBrowser)).toBe(false);
  });

  it("loads analytics only after an explicit yes", () => {
    const storage = memoryStorage();
    writeAnalyticsConsent("granted", storage);
    expect(analyticsConsentGiven(storage, plainBrowser)).toBe(true);
    expect(shouldAskAnalyticsConsent(storage, plainBrowser)).toBe(false);
  });

  it("remembers a refusal and does not ask again", () => {
    const storage = memoryStorage();
    writeAnalyticsConsent("denied", storage);
    expect(analyticsConsentGiven(storage, plainBrowser)).toBe(false);
    expect(shouldAskAnalyticsConsent(storage, plainBrowser)).toBe(false);
  });

  it("treats Do Not Track and Global Privacy Control as a refusal, even after a yes", () => {
    const storage = memoryStorage();
    writeAnalyticsConsent("granted", storage);
    for (const nav of [{ doNotTrack: "1" }, { globalPrivacyControl: true }]) {
      expect(browserRefusesTracking(nav)).toBe(true);
      expect(analyticsConsentGiven(storage, nav)).toBe(false);
      expect(shouldAskAnalyticsConsent(memoryStorage(), nav)).toBe(false);
    }
    expect(browserRefusesTracking(plainBrowser)).toBe(false);
  });

  it("loads by default when consent is not required, unless opted out or DNT/GPC", () => {
    const storage = memoryStorage();
    expect(analyticsNotRefused(storage, plainBrowser)).toBe(true);
    writeAnalyticsConsent("denied", storage);
    expect(analyticsNotRefused(storage, plainBrowser)).toBe(false);
    expect(analyticsNotRefused(memoryStorage(), { doNotTrack: "1" })).toBe(false);
    expect(analyticsNotRefused(memoryStorage(), { globalPrivacyControl: true })).toBe(false);
  });

  it("expires the answer after six months", () => {
    const storage = memoryStorage();
    const given = new Date("2026-01-01T00:00:00Z");
    writeAnalyticsConsent("granted", storage, given);
    expect(readAnalyticsConsent(storage, given.getTime() + CONSENT_MAX_AGE_MS - 1)).toBe("granted");
    expect(readAnalyticsConsent(storage, given.getTime() + CONSENT_MAX_AGE_MS + 1)).toBeNull();
  });

  it("ignores a malformed stored value", () => {
    const storage = memoryStorage();
    storage.setItem(ANALYTICS_CONSENT_KEY, "yes");
    expect(readAnalyticsConsent(storage)).toBeNull();
    storage.setItem(ANALYTICS_CONSENT_KEY, JSON.stringify({ value: "maybe", at: new Date().toISOString() }));
    expect(readAnalyticsConsent(storage)).toBeNull();
  });
});
