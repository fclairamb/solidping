import { describe, expect, it } from "vitest";

import type { DiscoveredCheck, RegionDefinition } from "@/api/hooks";
import {
  clampGoneAfter,
  createsChecks,
  discoveryConfigValue,
  discoveryRegionStatus,
  discoverySettingsFrom,
  goDurationMinutes,
  goneAfterMinutes,
  isDiscoveryHistoryVersion,
  isDockerSocket,
  labelErrors,
  listingHealth,
  rowState,
  sumCounts,
} from "./discovery-from-checks";

describe("goDurationMinutes", () => {
  it.each([
    ["5m", 5],
    ["15m", 15],
    ["1h", 60],
    ["1h30m", 90],
    ["24h0m0s", 1440],
    ["900s", 15],
  ])("reads %s as %d minutes", (value, minutes) => {
    expect(goDurationMinutes(value)).toBe(minutes);
  });

  it.each(["", "15", "abc", "15m!"])("refuses %j", (value) => {
    expect(goDurationMinutes(value)).toBeNull();
  });
});

describe("discoverySettingsFrom", () => {
  it("is off without the key, with the type's default gone-after", () => {
    expect(discoverySettingsFrom({ host: "x" }, 3)).toEqual({
      enabled: false,
      schedule: "periodic",
      period: "15m",
      goneAfter: 3,
    });
  });

  it("falls back to 2 listings when the type declares none", () => {
    expect(discoverySettingsFrom(undefined).goneAfter).toBe(2);
  });

  it("is on when the key is present, and maps a stored duration to its option", () => {
    expect(discoverySettingsFrom({ discovery: { period: "1h0m0s", goneAfter: 5 } })).toEqual({
      enabled: true,
      schedule: "periodic",
      period: "1h",
      goneAfter: 5,
    });
  });

  it("reads the manual schedule, anything else as periodic", () => {
    expect(discoverySettingsFrom({ discovery: { schedule: "manual" } }).schedule).toBe("manual");
    expect(discoverySettingsFrom({ discovery: { schedule: "weekly" } }).schedule).toBe("periodic");
  });

  it("keeps a period the form does not offer", () => {
    expect(discoverySettingsFrom({ discovery: { period: "30m" } }).period).toBe("30m");
  });

  it("reads enabled: false as off", () => {
    expect(discoverySettingsFrom({ discovery: { enabled: false } }).enabled).toBe(false);
  });

  it("ignores a malformed key", () => {
    expect(discoverySettingsFrom({ discovery: "yes" }).enabled).toBe(false);
    expect(discoverySettingsFrom({ discovery: [1] }).enabled).toBe(false);
  });
});

describe("discoveryConfigValue", () => {
  it("writes the period and gone-after when on", () => {
    expect(discoveryConfigValue({ enabled: true, schedule: "periodic", period: "6h", goneAfter: 4 })).toEqual({
      period: "6h",
      goneAfter: 4,
    });
  });

  it("writes only the schedule when manual: the server refuses a period with it", () => {
    expect(
      discoveryConfigValue({ enabled: true, schedule: "manual", period: "6h", goneAfter: 4 }),
    ).toEqual({ schedule: "manual" });
  });

  it("writes nothing when off", () => {
    expect(
      discoveryConfigValue({ enabled: false, schedule: "manual", period: "6h", goneAfter: 4 }),
    ).toBeUndefined();
  });
});

// Spec 2026-12-22-01: checks created automatically.
describe("automatic creation", () => {
  const on = { enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 } as const;

  it("reads the mode and the address back, anything else as off", () => {
    const stored = { discovery: { period: "15m", goneAfter: 2, autoCreate: "all", address: "docker.acme.com" } };
    expect(discoverySettingsFrom(stored)).toEqual({ ...on, autoCreate: "all", address: "docker.acme.com" });
    expect(discoveryConfigValue(discoverySettingsFrom(stored), true)).toEqual(stored.discovery);
    expect(discoverySettingsFrom({ discovery: { autoCreate: "some", address: 3 } })).toEqual(on);
  });

  it("writes no mode when off, and keeps the address", () => {
    expect(discoveryConfigValue({ ...on, autoCreate: "off", address: " 10.0.0.5 " }, true)).toEqual({
      period: "15m",
      goneAfter: 2,
      address: "10.0.0.5",
    });
    expect(discoveryConfigValue({ ...on, autoCreate: "labeled", address: "  " }, true)).toEqual({
      period: "15m",
      goneAfter: 2,
      autoCreate: "labeled",
    });
  });

  it("writes no mode when manual: the server refuses it", () => {
    const manual = { ...on, schedule: "manual", autoCreate: "all" } as const;
    expect(discoveryConfigValue(manual, true)).toEqual({ schedule: "manual" });
    expect(createsChecks(manual)).toBe(false);
  });

  it("writes neither key for a type without automatic creation", () => {
    expect(discoveryConfigValue({ ...on, autoCreate: "all", address: "a" }, false)).toEqual({
      period: "15m",
      goneAfter: 2,
    });
  });

  it.each([
    ["", true],
    [undefined, true],
    ["unix:///var/run/docker.sock", true],
    ["/var/run/docker.sock", true],
    ["tcp://10.0.0.5:2375", false],
    ["TCP://10.0.0.5:2375", false],
    ["${env:DOCKER}", false],
  ])("tells whether %j is a socket", (host, socket) => {
    expect(isDockerSocket(host)).toBe(socket);
  });
});

describe("labelErrors", () => {
  const withErrors = (errors: unknown) => ({ metadata: { labelErrors: errors } }) as unknown as DiscoveredCheck;

  it("lists the errors of a container once, whatever its number of rows", () => {
    const one = [{ label: "solidping.period", code: "invalid_period" }];
    expect(labelErrors([withErrors(one), withErrors(one)])).toEqual(one);
  });

  it("keeps an error about the labels as a whole", () => {
    expect(labelErrors([withErrors([{ code: "truncated" }])])).toEqual([{ label: undefined, code: "truncated" }]);
  });

  it("ignores rows without errors and malformed ones", () => {
    expect(labelErrors([withErrors(undefined), withErrors([null, { label: 1 }])])).toEqual([]);
  });
});

describe("clampGoneAfter", () => {
  it.each([
    [0, 1],
    [1, 1],
    [12, 12],
    [31, 30],
    [Number.NaN, 1],
    [2.6, 3],
  ])("clamps %d to %d", (value, expected) => {
    expect(clampGoneAfter(value)).toBe(expected);
  });
});

describe("goneAfterMinutes", () => {
  it("multiplies the period by the listings", () => {
    expect(goneAfterMinutes("15m", 2)).toBe(30);
    expect(goneAfterMinutes("6h", 3)).toBe(1080);
  });

  it("is null for a period it cannot read", () => {
    expect(goneAfterMinutes("soon", 2)).toBeNull();
  });
});

describe("discoveryRegionStatus", () => {
  const regions: RegionDefinition[] = [
    { slug: "eu", emoji: "", name: "EU" },
    { slug: "@home", emoji: "", name: "Home", private: true, capabilities: { "check-discovery": "yes" } },
    { slug: "@lab", emoji: "", name: "Lab", private: true, capabilities: { "check-discovery": "no" } },
    { slug: "@new", emoji: "", name: "New", private: true },
  ];

  it("flags the private regions whose agents cannot list", () => {
    expect(discoveryRegionStatus(["eu", "@home", "@lab", "@new"], regions)).toEqual({
      privateRegions: ["@home", "@lab", "@new"],
      incapable: ["@lab"],
    });
  });

  it("flags nothing when every agent can list (positive control of the above)", () => {
    expect(discoveryRegionStatus(["@home"], regions).incapable).toEqual([]);
  });
});

describe("rowState", () => {
  const base = { uid: "r" } as DiscoveredCheck;

  it("reads the state the API sends", () => {
    expect(rowState({ ...base, state: "gone" })).toBe("gone");
  });

  it("derives it from the timestamps otherwise", () => {
    expect(rowState({ ...base, dismissedAt: "t", promotedToCheckUid: "c" })).toBe("dismissed");
    expect(rowState({ ...base, goneAt: "t", promotedToCheckUid: "c" })).toBe("gone");
    expect(rowState({ ...base, promotedToCheckUid: "c" })).toBe("promoted");
    expect(rowState(base)).toBe("new");
  });
});

describe("sumCounts", () => {
  it("adds the counts of every region", () => {
    expect(
      sumCounts([
        { region: "a", counts: { new: 2, gone: 1 } },
        { region: "b", counts: { new: 1, promoted: 3, dismissed: 4 } },
      ]),
    ).toEqual({ new: 3, promoted: 3, gone: 1, dismissed: 4 });
  });
});

describe("listingHealth", () => {
  it("reads the state of a listing", () => {
    expect(listingHealth({ region: "", counts: {}, error: "list_failed", lastSucceededAt: "t" })).toBe("notListing");
    expect(listingHealth({ region: "", counts: {}, error: "check_quota_reached", lastSucceededAt: "t" })).toBe("limited");
    expect(listingHealth({ region: "", counts: {}, error: "agent_outdated", lastSucceededAt: "t" })).toBe("limited");
    expect(listingHealth({ region: "", counts: {} })).toBe("pending");
    expect(listingHealth({ region: "", counts: {}, lastSucceededAt: "t", complete: false })).toBe("incomplete");
    expect(listingHealth({ region: "", counts: {}, lastSucceededAt: "t", complete: true })).toBe("ok");
  });
});

describe("isDiscoveryHistoryVersion", () => {
  it("tells a version written by discovery", () => {
    expect(isDiscoveryHistoryVersion({ origin: "system", reason: "discovery: web changed name" })).toBe(true);
  });

  it("leaves the other system versions alone", () => {
    expect(isDiscoveryHistoryVersion({ origin: "system", reason: "template sync" })).toBe(false);
    expect(isDiscoveryHistoryVersion({ origin: "user", reason: "discovery: by hand" })).toBe(false);
    expect(isDiscoveryHistoryVersion({ origin: "system" })).toBe(false);
  });
});
