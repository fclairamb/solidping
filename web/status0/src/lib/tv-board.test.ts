import { describe, test, expect } from "bun:test";
import {
  STALE_AFTER_MS,
  SUMMARY_POLL_MS,
  activeIncidents,
  cycleWindow,
  daysSince,
  durationParts,
  elapsedMs,
  failingResources,
  incidentDrivenCount,
  incidentDrivenKey,
  isStale,
  lastResolvedAt,
  normalizeRollup,
  pollIntervalMs,
  recentResolved,
  resolveTvState,
} from "./tv-board";
import type {
  PublicIncident,
  StatusPage,
  StatusPageResource,
} from "@/api/hooks";

function incident(partial: Partial<PublicIncident>): PublicIncident {
  return {
    uid: partial.uid ?? "uid",
    title: partial.title ?? "Incident",
    state: partial.state ?? "investigating",
    startedAt: partial.startedAt ?? "2026-08-29T10:00:00Z",
    ...partial,
  };
}

describe("resolveTvState", () => {
  test("mirrors the server rollup when nothing is published", () => {
    expect(resolveTvState("operational", [])).toBe("operational");
    expect(resolveTvState("degraded", [])).toBe("degraded");
    expect(resolveTvState("down", [])).toBe("down");
    expect(resolveTvState("maintenance", [])).toBe("maintenance");
  });

  test("an unrecognised rollup is unknown, never green", () => {
    expect(resolveTvState(undefined, [])).toBe("unknown");
    expect(resolveTvState("", [])).toBe("unknown");
    expect(resolveTvState("something-new", [])).toBe("unknown");
  });

  // The single most important behaviour on this board: an operator published
  // an incident precisely because they know something the probes do not.
  test("an active critical publication turns a green board red", () => {
    expect(
      resolveTvState("operational", [incident({ severity: "critical" })]),
    ).toBe("down");
  });

  test("major and minor escalate a green board to at least degraded", () => {
    expect(
      resolveTvState("operational", [incident({ severity: "major" })]),
    ).toBe("degraded");
    expect(
      resolveTvState("operational", [incident({ severity: "minor" })]),
    ).toBe("degraded");
  });

  test("an ungraded publication still shows, without inventing a severity", () => {
    expect(resolveTvState("operational", [incident({})])).toBe("degraded");
  });

  test("publications escalate but never de-escalate", () => {
    expect(resolveTvState("down", [incident({ severity: "minor" })])).toBe(
      "down",
    );
  });

  test("the worst of several publications wins", () => {
    expect(
      resolveTvState("operational", [
        incident({ uid: "a", severity: "minor" }),
        incident({ uid: "b", severity: "critical" }),
        incident({ uid: "c", severity: "major" }),
      ]),
    ).toBe("down");
  });

  // A planned window must never paint the office red at 03:00, or the room
  // learns to ignore the screen.
  test("a maintenance window on its own stays blue", () => {
    expect(resolveTvState("maintenance", [])).toBe("maintenance");
    expect(resolveTvState("maintenance", undefined)).toBe("maintenance");
  });

  test("...but a real incident during maintenance still escalates", () => {
    expect(
      resolveTvState("maintenance", [incident({ severity: "critical" })]),
    ).toBe("down");
  });
});

describe("incidentDrivenCount", () => {
  test("is zero when nothing escalates the rollup", () => {
    expect(incidentDrivenCount("operational", [])).toBe(0);
    expect(incidentDrivenCount("operational", undefined)).toBe(0);
    expect(incidentDrivenCount("down", [])).toBe(0);
  });

  test("counts the publications that took a green page amber", () => {
    // The reported bug exactly: every check up, one open publication, board
    // amber. The subtitle exists so the room is told which of the two it is.
    expect(
      incidentDrivenCount("operational", [incident({ severity: "minor" })]),
    ).toBe(1);
    expect(
      incidentDrivenCount("operational", [
        incident({ uid: "a", severity: "minor" }),
        incident({ uid: "b", severity: "major" }),
      ]),
    ).toBe(2);
  });

  test("stays silent when the checks already explain the state", () => {
    // A red rollup under a minor publication is check-driven: resolveTvState
    // does not escalate, so there is nothing to attribute.
    expect(incidentDrivenCount("down", [incident({ severity: "minor" })])).toBe(
      0,
    );
    expect(
      incidentDrivenCount("degraded", [incident({ severity: "minor" })]),
    ).toBe(0);
  });

  test("counts a critical publication that pushes a degraded page to down", () => {
    // Escalation is not only from green: the attribution has to survive a page
    // that was already amber for its own reasons.
    expect(
      incidentDrivenCount("degraded", [incident({ severity: "critical" })]),
    ).toBe(1);
  });

  test("attributes an unknown rollup that an incident escalated", () => {
    expect(incidentDrivenCount(undefined, [incident({})])).toBe(1);
  });

  test("never attributes a maintenance page an incident did not escalate", () => {
    expect(incidentDrivenCount("maintenance", [])).toBe(0);
  });
});

describe("incidentDrivenKey", () => {
  test("promises everything is passing only when the rollup is green", () => {
    expect(incidentDrivenKey("operational")).toBe("tv.incidentDriven");
  });

  test("drops the reassurance when the rollup is already impaired", () => {
    // A `degraded` page pushed to `down` by a critical publication: the amber
    // IS incident-driven, but "all monitored services are passing" would be a
    // flat lie on a screen a whole room is trusting.
    for (const rollup of ["degraded", "down", "maintenance"]) {
      expect(incidentDrivenKey(rollup)).toBe("tv.incidentDrivenImpaired");
    }
  });

  test("treats an unknown rollup as impaired — it is not a promise we can make", () => {
    expect(incidentDrivenKey(undefined)).toBe("tv.incidentDrivenImpaired");
    expect(incidentDrivenKey("something-new")).toBe(
      "tv.incidentDrivenImpaired",
    );
  });
});

describe("isStale", () => {
  const now = 1_000_000_000_000;

  test("fresh data is not stale", () => {
    expect(isStale(now - 10_000, now)).toBe(false);
  });

  test("three missed polls flip the board", () => {
    expect(isStale(now - STALE_AFTER_MS, now)).toBe(true);
    expect(isStale(now - STALE_AFTER_MS - 1, now)).toBe(true);
    expect(isStale(now - STALE_AFTER_MS + 1, now)).toBe(false);
  });

  // The initial load is not a data outage — the board shows its loading state
  // rather than shouting about data it has not asked for yet.
  test("never having polled is not stale", () => {
    expect(isStale(undefined, now)).toBe(false);
  });

  test("recovers as soon as a poll succeeds", () => {
    expect(isStale(now - STALE_AFTER_MS, now)).toBe(true);
    expect(isStale(now, now)).toBe(false);
  });
});

describe("pollIntervalMs", () => {
  test("30s at rest, 15s once anything is wrong", () => {
    expect(pollIntervalMs("operational")).toBe(30_000);
    expect(pollIntervalMs("degraded")).toBe(15_000);
    expect(pollIntervalMs("down")).toBe(15_000);
    expect(pollIntervalMs("maintenance")).toBe(15_000);
    expect(pollIntervalMs("unknown")).toBe(15_000);
    expect(pollIntervalMs("stale")).toBe(15_000);
  });

  test("the tightened cadence still leaves room for the stale guard", () => {
    expect(pollIntervalMs("down") * 3).toBeLessThanOrEqual(STALE_AFTER_MS);
  });
});

describe("daysSince", () => {
  const now = Date.parse("2026-08-30T12:00:00Z");

  test("counts whole days", () => {
    expect(daysSince("2026-08-30T11:00:00Z", now)).toBe(0);
    expect(daysSince("2026-08-29T11:00:00Z", now)).toBe(1);
    expect(daysSince("2026-07-31T12:00:00Z", now)).toBe(30);
  });

  // A browser clock a few minutes ahead of the server must read 0, not -1.
  test("a future timestamp floors at zero rather than going negative", () => {
    expect(daysSince("2026-08-30T12:05:00Z", now)).toBe(0);
  });

  test("an unparseable timestamp yields nothing rather than NaN", () => {
    expect(daysSince("not-a-date", now)).toBeNull();
  });
});

describe("lastResolvedAt", () => {
  test("finds the newest resolution regardless of list order", () => {
    expect(
      lastResolvedAt([
        incident({ uid: "a", resolvedAt: "2026-08-01T00:00:00Z" }),
        incident({ uid: "b", resolvedAt: "2026-08-20T00:00:00Z" }),
        incident({ uid: "c", resolvedAt: "2026-08-10T00:00:00Z" }),
      ]),
    ).toBe("2026-08-20T00:00:00Z");
  });

  test("ignores incidents that are still open", () => {
    expect(
      lastResolvedAt([
        incident({ uid: "open" }),
        incident({ uid: "done", resolvedAt: "2026-08-02T00:00:00Z" }),
      ]),
    ).toBe("2026-08-02T00:00:00Z");
  });

  test("an empty or all-open history yields null", () => {
    expect(lastResolvedAt([])).toBeNull();
    expect(lastResolvedAt(undefined)).toBeNull();
    expect(lastResolvedAt([incident({})])).toBeNull();
  });
});

describe("activeIncidents", () => {
  test("keeps everything that is not resolved", () => {
    const got = activeIncidents([
      incident({ uid: "a", state: "investigating" }),
      incident({
        uid: "b",
        state: "resolved",
        resolvedAt: "2026-08-01T00:00:00Z",
      }),
      incident({ uid: "c", state: "identified" }),
      incident({ uid: "d", state: "monitoring" }),
    ]);

    expect(got.map((i) => i.uid)).toEqual(["a", "c", "d"]);
  });

  // The order is the API's, and the panel renders it as given. Re-sorting here
  // would silently disagree with the order the ordinary public page shows.
  test("preserves source order rather than re-sorting", () => {
    const got = activeIncidents([
      incident({ uid: "newest", startedAt: "2026-08-30T10:00:00Z" }),
      incident({ uid: "middle", startedAt: "2026-08-20T10:00:00Z" }),
      incident({ uid: "oldest", startedAt: "2026-08-10T10:00:00Z" }),
    ]);

    expect(got.map((i) => i.uid)).toEqual(["newest", "middle", "oldest"]);
  });

  // Erring towards "open" is the right default for a wallboard: a state this
  // client has never heard of must not make an incident vanish from the screen.
  test("treats an unknown state as open", () => {
    expect(
      activeIncidents([incident({ uid: "x", state: "postmortem" })]).map(
        (i) => i.uid,
      ),
    ).toEqual(["x"]);
  });

  // A resolved publication that the server left a resolvedAt off of is still
  // resolved: `state` is the authority, not the timestamp.
  test("filters on state, not on resolvedAt", () => {
    expect(
      activeIncidents([
        incident({ uid: "no-timestamp", state: "resolved" }),
        incident({
          uid: "open-with-timestamp",
          state: "monitoring",
          resolvedAt: "2026-08-01T00:00:00Z",
        }),
      ]).map((i) => i.uid),
    ).toEqual(["open-with-timestamp"]);
  });

  test("an absent or empty history is empty, never undefined", () => {
    expect(activeIncidents(undefined)).toEqual([]);
    expect(activeIncidents([])).toEqual([]);
  });

  // The same list the resolved strip reads, so one response can feed both.
  test("partitions the history with recentResolved, losing nothing", () => {
    const history = [
      incident({ uid: "open", state: "investigating" }),
      incident({
        uid: "closed",
        state: "resolved",
        resolvedAt: "2026-08-01T00:00:00Z",
      }),
    ];

    expect(
      [
        ...activeIncidents(history).map((i) => i.uid),
        ...recentResolved(history, 3).map((i) => i.uid),
      ].sort(),
    ).toEqual(["closed", "open"]);
  });
});

describe("SUMMARY_POLL_MS", () => {
  // Ten times the healthy board poll. The number itself is a 7- or 90-day
  // mean; polling it at the board's cadence would spend the whole availability
  // enrichment the include= narrowing exists to skip.
  test("is five minutes, an order of magnitude slower than the board", () => {
    expect(SUMMARY_POLL_MS).toBe(300_000);
    expect(SUMMARY_POLL_MS).toBe(pollIntervalMs("operational") * 10);
  });
});

describe("recentResolved", () => {
  test("returns the newest N resolved, newest first", () => {
    const got = recentResolved(
      [
        incident({ uid: "a", resolvedAt: "2026-08-01T00:00:00Z" }),
        incident({ uid: "open" }),
        incident({ uid: "b", resolvedAt: "2026-08-20T00:00:00Z" }),
        incident({ uid: "c", resolvedAt: "2026-08-10T00:00:00Z" }),
        incident({ uid: "d", resolvedAt: "2026-08-05T00:00:00Z" }),
      ],
      3,
    );

    expect(got.map((i) => i.uid)).toEqual(["b", "c", "d"]);
  });

  test("copes with fewer than N", () => {
    expect(recentResolved([], 3)).toEqual([]);
    expect(recentResolved(undefined, 3)).toEqual([]);
  });
});

describe("durationParts", () => {
  test("splits into days, hours and minutes", () => {
    expect(durationParts(0)).toEqual({ days: 0, hours: 0, minutes: 0 });
    expect(durationParts(72 * 60_000)).toEqual({
      days: 0,
      hours: 1,
      minutes: 12,
    });
    expect(durationParts(26 * 60 * 60_000)).toEqual({
      days: 1,
      hours: 2,
      minutes: 0,
    });
  });

  test("a negative duration clamps to zero rather than rendering '-1m'", () => {
    expect(durationParts(-5_000)).toEqual({ days: 0, hours: 0, minutes: 0 });
  });

  // Seconds are deliberately not a unit here: a wall panel ticking every
  // second reads as a stopwatch and pulls the eye off the state.
  test("sub-minute durations read as zero minutes, not as seconds", () => {
    expect(durationParts(45_000).minutes).toBe(0);
  });
});

describe("elapsedMs", () => {
  test("measures between two timestamps", () => {
    expect(elapsedMs("2026-08-29T10:00:00Z", "2026-08-29T11:30:00Z")).toBe(
      90 * 60_000,
    );
  });

  test("accepts a numeric 'now'", () => {
    expect(
      elapsedMs("2026-08-29T10:00:00Z", Date.parse("2026-08-29T10:01:00Z")),
    ).toBe(60_000);
  });

  test("clamps a backwards clock to zero", () => {
    expect(elapsedMs("2026-08-29T11:00:00Z", "2026-08-29T10:00:00Z")).toBe(0);
  });

  test("unparseable input yields null rather than NaN on the wall", () => {
    expect(elapsedMs("nope", "2026-08-29T10:00:00Z")).toBeNull();
    expect(elapsedMs("2026-08-29T10:00:00Z", "nope")).toBeNull();
  });
});

describe("cycleWindow", () => {
  test("a list that fits is returned untouched, so no timer is needed", () => {
    expect(cycleWindow([1, 2], 2, 0)).toEqual([1, 2]);
    expect(cycleWindow([1, 2], 2, 7)).toEqual([1, 2]);
  });

  test("a longer list pages instead of shrinking", () => {
    const items = [1, 2, 3, 4, 5];

    expect(cycleWindow(items, 2, 0)).toEqual([1, 2]);
    expect(cycleWindow(items, 2, 1)).toEqual([3, 4]);
    expect(cycleWindow(items, 2, 2)).toEqual([5]);
    expect(cycleWindow(items, 2, 3)).toEqual([1, 2]);
  });

  test("every item is reachable across a full cycle", () => {
    const items = [1, 2, 3, 4, 5];
    const seen = new Set<number>();

    for (let tick = 0; tick < 3; tick += 1) {
      for (const item of cycleWindow(items, 2, tick)) seen.add(item);
    }

    expect([...seen].sort()).toEqual(items);
  });
});

/** Builds a resource with just the fields failingResources() reads. */
function resource(
  uid: string,
  status: string,
  extra: Partial<StatusPageResource> = {},
): StatusPageResource {
  return {
    uid,
    position: 0,
    check: { type: "http", status, ...(extra.check ?? {}) },
    ...extra,
  } as StatusPageResource;
}

/** Builds a page out of `[sectionName, resources]` pairs. */
function pageWith(
  ...sections: Array<[string, StatusPageResource[]]>
): StatusPage {
  return {
    uid: "page",
    name: "Page",
    slug: "page",
    visibility: "public",
    isDefault: true,
    enabled: true,
    showAvailability: true,
    showResponseTime: true,
    historyDays: 90,
    historyPeriod: "90d",
    sections: sections.map(([name, resources], index) => ({
      uid: `sec-${index}`,
      name,
      slug: name,
      position: index,
      resources,
    })),
  } as StatusPage;
}

describe("failingResources", () => {
  // The bug this whole derivation exists for: `overallStatus` goes red the
  // instant a probe fails, but `activeIncidents` only fills in after the page's
  // autoPublishDelaySeconds. For that window the board had a red screen whose
  // only text was "N days since the last incident".
  test("names the check behind an unexplained red board", () => {
    const page = pageWith([
      "Core",
      [resource("a", "up"), resource("b", "down", { publicName: "Checkout" })],
    ]);

    expect(failingResources(page)).toEqual([
      { uid: "b", name: "Checkout", section: "Core", status: "down" },
    ]);
  });

  test("a stale component is named as 'No data', never passed off as fine, below a failure (spec 2026-09-25-02)", () => {
    const page = pageWith([
      "Core",
      [
        resource("quiet", "stale", { publicName: "Quiet" }),
        resource("ok", "up"),
        resource("dead", "down", { publicName: "Dead" }),
      ],
    ]);

    const named = failingResources(page);
    expect(named.map((r) => r.name)).toEqual(["Dead", "Quiet"]);
    expect(named[1].status).toBe("stale");
  });

  test("healthy resources are never named", () => {
    const page = pageWith([
      "Core",
      [resource("a", "up"), resource("b", "ok"), resource("c", "operational")],
    ]);

    expect(failingResources(page)).toEqual([]);
  });

  test("worst first: a hard failure outranks a degradation", () => {
    const page = pageWith([
      "Core",
      [
        resource("warn", "warning", { publicName: "Warn" }),
        resource("unk", "unknown", { publicName: "Unk" }),
        resource("dead", "down", { publicName: "Dead" }),
        resource("deg", "degraded", { publicName: "Deg" }),
      ],
    ]);

    expect(failingResources(page).map((r) => r.name)).toEqual([
      "Dead",
      "Warn",
      "Deg",
      "Unk",
    ]);
  });

  test("ties keep the page's own section and resource order", () => {
    const page = pageWith(
      ["First", [resource("a", "down", { publicName: "A" })]],
      ["Second", [resource("b", "down", { publicName: "B" })]],
    );

    expect(failingResources(page).map((r) => r.name)).toEqual(["A", "B"]);
  });

  // A planned migration must not put "Database — Outage" on the office wall.
  test("a check inside a maintenance window is never named", () => {
    const page = pageWith([
      "Core",
      [
        resource("m", "down", {
          publicName: "Database",
          check: { type: "tcp", status: "down", inMaintenance: true },
        }),
      ],
    ]);

    expect(failingResources(page)).toEqual([]);
  });

  // Its status is frozen at whatever it was when somebody switched it off.
  test("a disabled check is never named, unless an incident declares it (issue #1729)", () => {
    const check = {
      type: "http",
      status: "down",
      inMaintenance: false,
      disabled: true,
    };
    const page = pageWith([
      "Core",
      [
        resource("off", "down", { check }),
        resource("declared", "down", { check, impact: "partial_outage" }),
        resource("live", "down"),
      ],
    ]);

    expect(failingResources(page).map((r) => r.uid)).toEqual([
      "live",
      "declared",
    ]);
  });

  test("falls back through publicName -> check name -> empty", () => {
    const page = pageWith([
      "Core",
      [
        resource("a", "down", { publicName: "Public" }),
        resource("b", "down", {
          check: { type: "http", status: "down", name: "Internal" },
        }),
        resource("c", "down"),
      ],
    ]);

    expect(failingResources(page).map((r) => r.name)).toEqual([
      "Public",
      "Internal",
      "",
    ]);
  });

  test("a resource with no check at all reads as unknown, not as healthy", () => {
    const page = pageWith([
      "Core",
      [{ uid: "x", position: 0 } as StatusPageResource],
    ]);

    expect(failingResources(page)).toEqual([
      { uid: "x", name: "", section: "Core", status: "unknown" },
    ]);
  });

  // The duration the board renders "down for 12m" from.
  test("carries statusChangedAt through as `since`", () => {
    const page = pageWith([
      "Core",
      [
        resource("a", "down", {
          publicName: "Checkout",
          check: {
            type: "http",
            status: "down",
            statusChangedAt: "2026-08-30T09:00:00Z",
          },
        }),
      ],
    ]);

    expect(failingResources(page)[0].since).toBe("2026-08-30T09:00:00Z");
  });

  // A group rolls up from a count map with no timestamps, so the server omits
  // the field; the board must render the row anyway, just without a duration.
  test("a resource with no statusChangedAt yields an undefined `since`", () => {
    const page = pageWith([
      "Core",
      [resource("g", "down", { publicName: "Group" })],
    ]);

    expect(failingResources(page)[0].since).toBeUndefined();
  });

  test("an absent page, absent sections and absent resources are all empty", () => {
    expect(failingResources(undefined)).toEqual([]);
    expect(failingResources({} as StatusPage)).toEqual([]);
    expect(failingResources(pageWith(["Empty", []]))).toEqual([]);
  });
});

describe("declared component impacts (spec 2026-12-03-03)", () => {
  test("a partial rollup is its own board state, between degraded and down", () => {
    expect(normalizeRollup("partial")).toBe("partial");
    expect(resolveTvState("partial", [])).toBe("partial");
  });

  test("a declared impact wins over the live status of a resource", () => {
    const page = {
      sections: [
        {
          uid: "s",
          name: "Core",
          slug: "core",
          position: 0,
          resources: [
            {
              uid: "api",
              position: 0,
              publicName: "API",
              impact: "major_outage",
              check: { type: "http", status: "up", inMaintenance: false },
            },
            {
              uid: "web",
              position: 1,
              publicName: "Website",
              impact: "operational",
              check: { type: "http", status: "up", inMaintenance: false },
            },
          ],
        },
      ],
    } as unknown as StatusPage;

    const failing = failingResources(page);
    expect(failing.map((resource) => resource.uid)).toEqual(["api"]);
    expect(failing[0].status).toBe("down");
  });
});
