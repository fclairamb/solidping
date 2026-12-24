import { test, expect, type Page } from "./fixtures";

// --- Helpers for the "Checks at a glance" tests -------------------------------
// These tests mock the dashboard's data endpoints so the glance card is
// deterministic regardless of seeded data or background polling. The 24h
// availability KPI comes from GET /checks/stats (availability24h), not from a
// /results query (spec 2026-08-26-09). The glance-card uptime strips ride
// GET /availability/buckets (spec 2026-11-09-02), mocked below.

interface MockCheck {
  uid: string;
  name: string;
  status: "up" | "down" | "warning";
  enabled?: boolean;
  lastStatusChangeTime?: string;
}

// Plays the server's part for GET /checks: the order of the `checks` array is
// the creation order (oldest first). Without `sort`, the newest come first
// (created_at DESC); with sort=attention, the dashboard order of spec
// 2026-12-18-10 (enabled checks needing attention by latest change, then the
// healthy enabled ones by name without case, then the disabled ones by name).
// `limit` defaults to 20 and is clamped to 100, `cursor` is an offset.
function orderMockChecks<T extends MockCheck>(checks: T[], sort: string | null): T[] {
  if (sort !== "attention") return [...checks].reverse();
  const bucket = (c: MockCheck) =>
    c.enabled === false ? 2 : c.status === "up" ? 1 : 0;
  const changed = (c: MockCheck) =>
    c.lastStatusChangeTime ? new Date(c.lastStatusChangeTime).getTime() : -Infinity;
  const nameKey = (c: MockCheck) => c.name.toLowerCase();
  return [...checks].sort((a, b) => {
    if (bucket(a) !== bucket(b)) return bucket(a) - bucket(b);
    if (bucket(a) === 0 && changed(a) !== changed(b)) return changed(b) - changed(a);
    if (bucket(a) !== 0 && nameKey(a) !== nameKey(b)) return nameKey(a) < nameKey(b) ? -1 : 1;
    return a.uid < b.uid ? -1 : 1;
  });
}

function pageOfMockChecks<T extends MockCheck>(checks: T[], url: URL) {
  const ordered = orderMockChecks(checks, url.searchParams.get("sort"));
  const limit = Math.min(Number(url.searchParams.get("limit") ?? 20), 100);
  const offset = Number(url.searchParams.get("cursor") ?? 0);
  const next = offset + limit;
  return {
    data: ordered.slice(offset, next),
    pagination: {
      total: checks.length,
      limit,
      ...(next < ordered.length ? { cursor: String(next) } : {}),
    },
  };
}

function bucketsFor(checkUid: string, availabilityPct: number) {
  // 24 hourly cells ending now, all with the same availability + latency.
  const cells = Array.from({ length: 24 }, (_, i) => {
    const start = new Date(Date.now() - (23 - i) * 3600_000);
    return {
      periodStart: start.toISOString(),
      periodEnd: new Date(start.getTime() + 3600_000).toISOString(),
      hasData: true,
      availabilityPct,
      totalChecks: 60,
      successfulChecks: Math.round((availabilityPct / 100) * 60),
      status: availabilityPct >= 100 ? "up" : "down",
      avgDurationMs: 142,
    };
  });
  return { [checkUid]: { buckets: cells, latestDurationMs: 142 } };
}

interface MockCheckStats {
  total: number;
  enabled: number;
  disabled: number;
  byStatus: Record<string, number>;
  down: number;
  hardDown: number;
  availability24h: number | null;
  availability7d: number | null;
  availability30d: number | null;
}

// Aggregate the mocked checks the same way the backend's GROUP BY would, so a
// test that doesn't care about the stats endpoint keeps the counters it always
// had. Tests that DO care pass an explicit `stats` override.
//
// availability24h defaults to null (never a fabricated number) — it comes
// from a server-side aggregate the mocked `checks` list has no bearing on;
// tests that care about the KPI/badge pass an explicit override.
function statsFromChecks(checks: MockCheck[]): MockCheckStats {
  const byStatus: Record<string, number> = {
    created: 0,
    up: 0,
    down: 0,
    validating: 0,
    degraded: 0,
    warning: 0,
    unknown: 0,
  };
  for (const c of checks) byStatus[c.status] = (byStatus[c.status] ?? 0) + 1;
  const enabled = checks.filter((c) => c.enabled !== false).length;
  return {
    total: checks.length,
    enabled,
    disabled: checks.length - enabled,
    byStatus,
    down: byStatus.down,
    hardDown: byStatus.down,
    availability24h: null,
    availability7d: null,
    availability30d: null,
  };
}

async function mockDashboard(
  page: Page,
  opts: {
    checks: MockCheck[];
    incidents?: unknown[];
    /**
     * Overrides for GET /checks/stats. Deliberately independent of `checks`:
     * the dashboard's counters must come from this endpoint, never from the
     * (page-clamped) checks list.
     */
    stats?: Partial<MockCheckStats>;
    /**
     * Overrides `pagination.total` on GET /incidents independently of
     * `incidents.length` — the dashboard requests only `size: 5`, so a real
     * org with more active incidents than that returns a truncated `data`
     * array alongside the untruncated total. Defaults to `incidents.length`
     * when omitted, matching a page that fits within one request.
     */
    incidentsTotal?: number;
  },
) {
  const toWire = (c: MockCheck) => ({
    uid: c.uid,
    name: c.name,
    type: "http",
    enabled: c.enabled ?? true,
    status: c.status,
    lastResult: { status: c.status, durationMs: 142 },
    lastStatusChange: c.lastStatusChangeTime
      ? { status: c.status, time: c.lastStatusChangeTime }
      : undefined,
  });

  const stats: MockCheckStats = { ...statsFromChecks(opts.checks), ...opts.stats };

  // Needs its own pattern: in Playwright URL globs a single `*` does not match
  // `/`, so `**/checks*` matches `/checks?limit=…` but never `/checks/stats`.
  // Without this route the dashboard's counters would come from the real
  // server and the mocked list below would silently disagree with them.
  await page.route("**/api/v1/orgs/*/checks/stats*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(stats),
    }),
  );

  await page.route("**/api/v1/orgs/*/checks*", (route) => {
    const url = route.request().url();
    if (!url.includes("/checks")) return route.continue();
    const { data, pagination } = pageOfMockChecks(opts.checks, new URL(url));
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: data.map(toWire), pagination }),
    });
  });

  await page.route("**/api/v1/orgs/*/incidents*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: opts.incidents ?? [],
        pagination: { total: opts.incidentsTotal ?? (opts.incidents ?? []).length },
      }),
    }),
  );

  // The current-issues card also lists what the public pages still announce:
  // the entries other specs leave open must not show up here.
  await page.route("**/api/v1/orgs/*/status-pages", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [] }),
    }),
  );

  // Answers for the requested checks only, as the server does, so a row
  // only gets its strip once its page's own request went out.
  await page.route("**/api/v1/orgs/*/availability/buckets*", (route) => {
    const requested = new Set(
      (new URL(route.request().url()).searchParams.get("checks") ?? "").split(","),
    );
    const data = Object.assign(
      {},
      ...opts.checks
        .filter((c) => requested.has(c.uid))
        .map((c) => bucketsFor(c.uid, c.status === "up" ? 100 : 0)),
    );
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data,
        bucketSeconds: 3600,
        windowStart: new Date(Date.now() - 24 * 3600_000).toISOString(),
        windowEnd: new Date().toISOString(),
      }),
    });
  });
}

test.describe("Dashboard", () => {
  test("KPI tiles navigate to the right list pages", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Monitored tile → checks list
    await page.getByTestId("kpi-tile-monitored").click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toMatch(/\/orgs\/test\/checks\/?$/);

    await page.goBack();

    // Down tile → checks list filtered to failing statuses
    await page.getByTestId("kpi-tile-down").click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toContain("/orgs/test/checks");
    expect(page.url()).toContain("status=down");

    await page.goBack();

    // Active incidents tile → incidents list with state=active
    await page.getByTestId("kpi-tile-incidents").click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toContain("/orgs/test/incidents");
    expect(page.url()).toContain("state=active");
  });

  test("healthy org: checks card lists checks with strips, no incidents card, links to /checks", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "11111111-1111-1111-1111-111111111111", name: "Alpha API", status: "up" },
        { uid: "22222222-2222-2222-2222-222222222222", name: "Beta Web", status: "up" },
        { uid: "33333333-3333-3333-3333-333333333333", name: "Gamma Job", status: "up" },
      ],
      incidents: [],
    });

    await page.goto("orgs/test");

    // Glance card is present and lists the seeded checks.
    const glance = page.getByTestId("checks-glance");
    await expect(glance).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("checks-glance-title")).toBeVisible();

    const rows = page.getByTestId("glance-row");
    await expect(rows).toHaveCount(3);
    await expect(glance.locator('[data-testid="glance-row"][data-check-name="Alpha API"]')).toBeVisible();
    await expect(glance.locator('[data-testid="glance-row"][data-check-name="Beta Web"]')).toBeVisible();
    await expect(glance.locator('[data-testid="glance-row"][data-check-name="Gamma Job"]')).toBeVisible();

    // No active-incidents card in the healthy state (the KPI tile of the same
    // name still exists; the card is gated on incidentsCount > 0).
    await expect(page.getByTestId("active-incidents")).toHaveCount(0);

    // The last line says every check is shown; the header link opens the
    // checks page, where checks are managed.
    await expect(page.getByTestId("checks-glance-end")).toHaveText("All 3 checks shown");
    await expect(page.getByTestId("checks-glance-count")).toHaveText("3");
    const manage = page.getByTestId("checks-glance-manage");
    await expect(manage).toContainText("Manage checks");
    await manage.click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toMatch(/\/orgs\/test\/checks\/?$/);
  });

  test("glance strips are filled from the org-level buckets endpoint (non-noData cells)", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const requests: string[] = [];
    page.on("request", (r) => {
      if (r.url().includes("/availability/buckets")) requests.push(r.url());
    });
    await mockDashboard(page, {
      checks: [{ uid: "chk-alpha", name: "Alpha API", status: "up" }],
    });
    await page.goto("orgs/test");

    const row = page.locator(
      '[data-testid="glance-row"][data-check-name="Alpha API"]',
    );
    await expect(row).toBeVisible({ timeout: 10000 });
    const cells = row.getByTestId("uptime-cell");
    await expect(cells).toHaveCount(24);
    await expect(row.locator('[data-testid="uptime-cell"]:not([data-status="noData"])').first()).toBeVisible();
    expect(requests.some((u) => u.includes("checks=chk-alpha"))).toBe(true);
  });

  test("clicking a glance cell opens the check chart zoomed on that cell", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [{ uid: "chk-alpha", name: "Alpha API", status: "up" }],
    });
    await page.goto("orgs/test");

    const row = page.locator('[data-testid="glance-row"][data-check-name="Alpha API"]');
    const firstCell = row.getByTestId("uptime-cell").first();
    await expect(firstCell).toBeVisible({ timeout: 10000 });
    await firstCell.click();

    await expect(page).toHaveURL(/\/orgs\/test\/checks\/chk-alpha\b.*graphFrom=/);
    const url = new URL(page.url());
    const from = Number(url.searchParams.get("graphFrom"));
    const to = Number(url.searchParams.get("graphTo"));
    expect(url.searchParams.get("graphPeriod")).toBe("day");
    // The oldest of the 24 hourly cells: one hour wide, about 23 hours ago.
    expect(to - from).toBe(3600_000);
    expect(Date.now() - from).toBeGreaterThan(22 * 3600_000);
  });

  test("counters render before the slower availability request lands", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // fclairamb/solidping-business#140: the availability part of the stats
    // is the slow one, so it rides its own `?with=availability` request and
    // must not hold back the counters.
    await mockDashboard(page, {
      checks: [
        { uid: "61111111-1111-1111-1111-111111111111", name: "Stage A", status: "up" },
      ],
      incidents: [],
      stats: { availability24h: 99.5, availability7d: 99.5, availability30d: 99.5 },
    });

    let releaseAvailability: () => void = () => undefined;
    const availabilityGate = new Promise<void>((resolve) => {
      releaseAvailability = resolve;
    });
    // Registered after mockDashboard, so it takes precedence for this URL.
    await page.route("**/api/v1/orgs/*/checks/stats?with=availability", async (route) => {
      await availabilityGate;
      await route
        .fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            availability24h: 99.5,
            availability7d: 99.5,
            availability30d: 99.5,
          }),
        })
        .catch(() => undefined);
    });

    await page.goto("orgs/test");

    await expect(page.getByTestId("kpi-tile-monitored")).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("kpi-tile-availability-skeleton")).toBeVisible();
    await expect(page.getByTestId("kpi-tile-availability")).toHaveCount(0);

    releaseAvailability();

    const availability = page.getByTestId("kpi-tile-availability");
    await expect(availability).toContainText("99.50%");
    await expect(page.getByTestId("kpi-tile-availability-skeleton")).toHaveCount(0);
  });

  test("KPI counters come from /checks/stats, not from the clamped checks page", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // The scenario from GitHub issue #172: an org far larger than one page.
    // The checks list serves 3 rows (a real one would serve at most 100);
    // the stats endpoint reports the true fleet. Every counter on the page
    // must read the latter — if any is still derived from the list, it shows
    // 3 / 2 / 1 instead.
    await mockDashboard(page, {
      checks: [
        { uid: "51111111-1111-1111-1111-111111111111", name: "Sample A", status: "up" },
        { uid: "52222222-2222-2222-2222-222222222222", name: "Sample B", status: "up" },
        { uid: "53333333-3333-3333-3333-333333333333", name: "Sample C", status: "down" },
      ],
      incidents: [],
      stats: {
        total: 262,
        enabled: 250,
        disabled: 12,
        byStatus: {
          created: 0,
          up: 214,
          down: 42,
          validating: 0,
          degraded: 6,
          warning: 0,
          unknown: 0,
        },
        down: 42,
        hardDown: 42,
      },
    });

    await page.goto("orgs/test");

    // "Monitored" tile shows the org-wide enabled count and the disabled sub.
    const monitored = page.getByTestId("kpi-tile-monitored");
    await expect(monitored).toBeVisible({ timeout: 10000 });
    await expect(monitored).toContainText("250");
    await expect(monitored).toContainText("12");

    // "Down" tile shows the org-wide down count, not the 1 down row on screen.
    const down = page.getByTestId("kpi-tile-down");
    await expect(down).toContainText("42");

    // The card's count is the fleet size, not the number of loaded rows.
    await expect(page.getByTestId("checks-glance-count")).toHaveText("262");

    // The card itself still renders only the rows the list returned.
    await expect(page.getByTestId("glance-row")).toHaveCount(3);
  });

  test("the all-green banner counts the enabled checks, like the Monitored tile, not the disabled ones", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // fclairamb/solidping-business#182: the banner said "513 checks monitored"
    // right above a "497 Monitored checks / 16 disabled" tile.
    await mockDashboard(page, {
      checks: [
        { uid: "54444444-4444-4444-4444-444444444444", name: "Sample A", status: "up" },
      ],
      incidents: [],
      stats: { total: 513, enabled: 497, disabled: 16, down: 0, hardDown: 0, availability24h: 99.99 },
    });

    await page.goto("orgs/test");

    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toContainText("497 checks monitored", { timeout: 10000 });
    await expect(banner).not.toContainText("513");

    const monitored = page.getByTestId("kpi-tile-monitored");
    await expect(monitored).toContainText("497");
    await expect(monitored).toContainText("16 disabled");
  });

  // --- 24h availability KPI (spec 2026-08-26-09) -----------------------------
  // The tile used to be fabricated theater: a structurally-dead /results
  // query always returned zero rows, and the null case rendered the literal
  // fallback "100%"/"Operational" — for every org, all the time. These tests
  // pin the fix: the tile and banner read stats.availability24h and are
  // honest about having no data.

  test("24h availability tile shows an em dash and 'No data' when availability24h is null, never a fabricated 100%", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await mockDashboard(page, {
      checks: [
        { uid: "61111111-1111-1111-1111-111111111111", name: "Fresh Check", status: "up" },
      ],
      incidents: [],
      stats: { availability24h: null },
    });

    await page.goto("orgs/test");

    const tile = page.getByTestId("kpi-tile-availability");
    await expect(tile).toBeVisible({ timeout: 10000 });
    await expect(tile).toContainText("—");
    await expect(tile).toContainText("No data");
    await expect(tile).not.toContainText("100%");
    await expect(tile).not.toContainText("Operational");

    // The all-green banner must not claim an SLA figure it doesn't have —
    // the "24h SLA Operational" pill is suppressed entirely when there is no
    // data (down=0, incidents=0 puts this scenario on the all-green branch).
    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toBeVisible();
    await expect(banner).not.toContainText("100%");
    await expect(banner).not.toContainText("SLA Operational");
  });

  test("24h availability badge tiers follow the real percentage: Operational / Degraded / Down", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    const cases: { pct: number; label: string }[] = [
      { pct: 99.95, label: "Operational" },
      { pct: 99.5, label: "Below 99.9%" },
      { pct: 92, label: "Below 99%" },
    ];

    for (const { pct, label } of cases) {
      await mockDashboard(page, {
        checks: [
          { uid: "62222222-2222-2222-2222-222222222222", name: "Tiered Check", status: "up" },
        ],
        incidents: [],
        stats: { availability24h: pct },
      });

      await page.goto("orgs/test");

      const tile = page.getByTestId("kpi-tile-availability");
      await expect(tile).toBeVisible({ timeout: 10000 });
      await expect(tile).toContainText(pct.toFixed(2));
      await expect(tile).toContainText(label);
    }
  });

  test("a 99.88% 24h figure with no incidents does not read Degraded, hides the SLA pill and links to incidents", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "63333333-3333-3333-3333-333333333333", name: "Dip Check", status: "up" },
      ],
      incidents: [],
      stats: { availability24h: 99.88 },
    });

    await page.goto("orgs/test");

    const tile = page.getByTestId("kpi-tile-availability");
    await expect(tile).toBeVisible({ timeout: 10000 });
    await expect(tile).toContainText("99.88");
    await expect(tile).not.toContainText("Degraded");
    await expect(tile).toContainText("Below 99.9%");
    await expect(page.getByTestId("overall-status-banner")).not.toContainText(
      "SLA Operational",
    );

    await tile.click();
    await expect(page).toHaveURL(/\/orgs\/test\/incidents/);
  });

  test("the all-green banner shows the real availability figure and SLA pill when data exists", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await mockDashboard(page, {
      checks: [
        { uid: "63333333-3333-3333-3333-333333333333", name: "Healthy Check", status: "up" },
      ],
      incidents: [],
      stats: { availability24h: 99.97 },
    });

    await page.goto("orgs/test");

    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toBeVisible({ timeout: 10000 });
    await expect(banner).toContainText("99.97");
    await expect(banner).toContainText("SLA Operational");

    const tile = page.getByTestId("kpi-tile-availability");
    await expect(tile).toContainText("99.97%");
    await expect(tile).toContainText("Operational");
  });

  // --- Availability window selector (spec 2026-11-09-02) --------------------
  test("the window selector switches the tile and banner to 7 and 30 days and saves the choice", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "64444444-4444-4444-4444-444444444444", name: "Window Check", status: "up" },
      ],
      incidents: [],
      stats: { availability24h: 99.97, availability7d: 99.42, availability30d: 98.76 },
    });

    // The saved choice goes to PATCH /auth/me. Answered here so the shared
    // test account never keeps a window another test does not expect.
    const savedWindows: string[] = [];
    await page.route("**/api/v1/auth/me", (route) => {
      if (route.request().method() !== "PATCH") return route.continue();
      const body = route.request().postDataJSON() as {
        preferences?: { dashboardWindow?: string };
      };
      savedWindows.push(body.preferences?.dashboardWindow ?? "");
      return route.fulfill({ status: 200, contentType: "application/json", body: "{}" });
    });

    await page.goto("orgs/test");

    const tile = page.getByTestId("kpi-tile-availability");
    const banner = page.getByTestId("overall-status-banner");
    await expect(tile).toContainText("24h Availability", { timeout: 10000 });
    await expect(tile).toContainText("99.97%");
    await expect(page.getByTestId("dashboard-window-24h")).toHaveAttribute(
      "aria-pressed",
      "true",
    );

    await page.getByTestId("dashboard-window-7d").click();
    await expect(tile).toContainText("7d Availability");
    await expect(tile).toContainText("99.42%");
    await expect(tile).toContainText("Last 7 days, all checks");
    await expect(banner).toContainText("99.42% uptime over 7 days");
    await expect(page.getByTestId("dashboard-window-7d")).toHaveAttribute(
      "aria-pressed",
      "true",
    );

    await page.getByTestId("dashboard-window-30d").click();
    await expect(tile).toContainText("30d Availability");
    await expect(tile).toContainText("98.76%");
    await expect(banner).toContainText("98.76% uptime over 30 days");

    await expect.poll(() => savedWindows).toEqual(["7d", "30d"]);
  });

  // --- Every check, server-ordered (spec 2026-12-18-10) ----------------------
  // 120 checks, created oldest first, and the oldest one is down. The page
  // used to load the 100 newest (no sort) and order them in the browser, so
  // the down check never reached the card: it must now be the first row.
  function fleetOf120(prefix: string): MockCheck[] {
    return Array.from({ length: 120 }, (_, i) => ({
      uid: `${prefix}${String(i).padStart(6, "0")}-4444-4444-4444-444444444444`,
      name: i === 0 ? "Oldest Broken" : `Fleet Check ${String(i).padStart(3, "0")}`,
      status: i === 0 ? ("down" as const) : ("up" as const),
      lastStatusChangeTime:
        i === 0 ? new Date(Date.now() - 3 * 3600_000).toISOString() : undefined,
    }));
  }

  test("the oldest down check of 120 is the first row, and scrolling loads all 120 with their strips", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    // The fixture leaves the page on the real dashboard, which may still be
    // loading: leave it, or its own strip request (real checks of the shared
    // org) is counted with the ones below.
    await page.goto("about:blank");
    await mockDashboard(page, { checks: fleetOf120("71"), incidents: [] });
    const stripRequests: string[][] = [];
    page.on("request", (req) => {
      if (req.url().includes("/availability/buckets")) {
        stripRequests.push(
          (new URL(req.url()).searchParams.get("checks") ?? "").split(","),
        );
      }
    });

    await page.goto("orgs/test");

    // Positive control for the absent selector below: the card is rendered.
    await expect(page.getByTestId("checks-glance-title")).toContainText("Checks", {
      timeout: 10000,
    });
    await expect(page.getByTestId("glance-rows-select")).toHaveCount(0);

    const rows = page.getByTestId("glance-row");
    await expect(rows.first()).toHaveAttribute("data-check-name", "Oldest Broken");
    await expect(rows.first().getByTestId("status-badge")).toHaveText("Down");

    // Scroll to the end: the sentinel loads the next pages.
    const end = page.getByTestId("checks-glance-end");
    await expect(async () => {
      await page.mouse.wheel(0, 4000);
      await expect(end).toBeVisible({ timeout: 1000 });
    }).toPass({ timeout: 20000 });
    await expect(end).toHaveText("All 120 checks shown");
    await expect(rows).toHaveCount(120);

    // Each row has its strip, from one request per page of checks.
    await expect(
      page.locator('[data-testid="glance-row"]:not(:has([data-testid="uptime-cell"]))'),
    ).toHaveCount(0);
    expect(stripRequests.length).toBeGreaterThanOrEqual(3);
    for (const uids of stripRequests) expect(uids.length).toBeLessThanOrEqual(50);
    expect(new Set(stripRequests.flat()).size).toBe(120);
  });

  test("on a phone the full list scrolls with the page, without horizontal scroll, to its last line", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.setViewportSize({ width: 375, height: 667 });
    await mockDashboard(page, { checks: fleetOf120("72"), incidents: [] });

    await page.goto("orgs/test");
    const rows = page.getByTestId("glance-row");
    await expect(rows.first()).toBeVisible({ timeout: 10000 });

    const end = page.getByTestId("checks-glance-end");
    await expect(async () => {
      await page.mouse.wheel(0, 4000);
      await expect(end).toBeVisible({ timeout: 1000 });
    }).toPass({ timeout: 20000 });
    await end.scrollIntoViewIfNeeded();
    await expect(end).toBeInViewport();
    await expect(rows).toHaveCount(120);

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);

    // The header link stays inside the card.
    const manage = (await page.getByTestId("checks-glance-manage").boundingBox())!;
    const card = (await page.getByTestId("checks-glance").boundingBox())!;
    expect(manage.x + manage.width).toBeLessThanOrEqual(card.x + card.width);
  });

  test("a down check sorts first with a destructive badge and a since timestamp", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", name: "Healthy One", status: "up" },
        {
          uid: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb",
          name: "Broken Service",
          status: "down",
          lastStatusChangeTime: new Date(Date.now() - 12 * 60 * 1000).toISOString(),
        },
      ],
      incidents: [],
    });

    await page.goto("orgs/test");

    const glance = page.getByTestId("checks-glance");
    await expect(glance).toBeVisible({ timeout: 10000 });

    const rows = page.getByTestId("glance-row");
    await expect(rows).toHaveCount(2);

    // Down check sorts first.
    await expect(rows.first()).toContainText("Broken Service");

    // It carries a destructive status badge (down) and a "since" timestamp.
    // StatusBadge renders the localized label ("Down"), not the raw token.
    await expect(rows.first().getByTestId("status-badge")).toHaveText("Down");
    await expect(rows.first()).toContainText("since");
  });

  test("glance list badges render the shared StatusBadge colors, not plain gray chips", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "d1111111-1111-1111-1111-111111111111", name: "Up Service", status: "up" },
        { uid: "d2222222-2222-2222-2222-222222222222", name: "Warning Service", status: "warning" },
        { uid: "d3333333-3333-3333-3333-333333333333", name: "Down Service", status: "down" },
      ],
      incidents: [],
    });

    await page.goto("orgs/test");

    const rows = page.getByTestId("glance-row");
    await expect(rows).toHaveCount(3);

    // "up" renders the success (green) badge variant with the localized label.
    const upRow = page.locator('[data-testid="glance-row"][data-check-name="Up Service"]');
    await expect(upRow.getByTestId("status-badge")).toHaveClass(
      /bg-status-ok\/15/,
    );

    // "warning" renders the warning (amber) badge variant — previously a plain
    // gray "outline" chip indistinguishable from a healthy check.
    const warningRow = page.locator('[data-testid="glance-row"][data-check-name="Warning Service"]');
    await expect(warningRow.getByTestId("status-badge")).toHaveClass(
      /bg-status-warning\/15/,
    );

    // "down" renders the destructive (red) badge variant.
    const downRow = page.locator('[data-testid="glance-row"][data-check-name="Down Service"]');
    await expect(downRow.getByTestId("status-badge")).toHaveClass(
      /bg-status-error\/15/,
    );
  });

  test("with an active incident, the incidents card renders above the glance card", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "cccccccc-cccc-cccc-cccc-cccccccccccc", name: "Watched Service", status: "up" },
      ],
      incidents: [
        {
          uid: "dddddddd-dddd-dddd-dddd-dddddddddddd",
          title: "Database latency spike",
          state: "active",
          startedAt: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
        },
      ],
    });

    await page.goto("orgs/test");
    await page.waitForLoadState("networkidle");

    const glance = page.getByTestId("checks-glance");
    await expect(glance).toBeVisible({ timeout: 10000 });

    // Incidents card is present and shows the incident.
    const incidentsCard = page.getByTestId("active-incidents");
    await expect(incidentsCard).toBeVisible();
    await expect(incidentsCard.getByTestId("active-incident-title")).toHaveText("Database latency spike");

    // Incidents card sits above the glance card in document order (higher = lower y).
    const incidentBox = await incidentsCard.boundingBox();
    const glanceBox = await glance.boundingBox();
    expect(incidentBox).not.toBeNull();
    expect(glanceBox).not.toBeNull();
    expect(incidentBox!.y).toBeLessThan(glanceBox!.y);
  });

  test("the current-issues card shows the public state of incidents and resolves the entries left open", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const statusPageUid = "11111111-1111-1111-1111-111111111111";
    const incidentUid = "dddddddd-dddd-dddd-dddd-dddddddddddd";
    const staleUid = "22222222-2222-2222-2222-222222222222";
    const declaredUid = "33333333-3333-3333-3333-333333333333";
    const publishedAt = new Date(Date.now() - 60 * 60 * 1000).toISOString();

    await mockDashboard(page, {
      checks: [
        { uid: "cccccccc-cccc-cccc-cccc-cccccccccccc", name: "Watched Service", status: "up" },
      ],
      incidents: [
        { uid: incidentUid, title: "Database latency spike", state: "active", startedAt: publishedAt },
      ],
    });

    let open = [
      { uid: "44444444-4444-4444-4444-444444444444", title: "Slow pages", state: "identified", incidentUid },
      { uid: staleUid, title: "Checkout is slow", state: "monitoring", incidentUid: "55555555-5555-5555-5555-555555555555", stale: true },
      { uid: declaredUid, title: "Provider outage", state: "investigating" },
    ].map((p) => ({ statusPageUid, publishedAt, ...p }));
    await page.route("**/api/v1/orgs/*/status-pages", (route) =>
      route.fulfill({
        json: { data: [{ uid: statusPageUid, name: "Acme status", slug: "acme" }] },
      }),
    );
    await page.route(`**/api/v1/orgs/*/status-pages/${statusPageUid}/incidents?*`, (route) =>
      route.fulfill({
        json: {
          data: route.request().url().includes("stale=true")
            ? open.filter((p) => "stale" in p)
            : open,
        },
      }),
    );
    const posted: unknown[] = [];
    await page.route(`**/status-pages/${statusPageUid}/incidents/*/updates`, (route) => {
      const uid = new URL(route.request().url()).pathname.split("/").at(-2);
      posted.push({ uid, body: route.request().postDataJSON() });
      open = open.filter((p) => p.uid !== uid);
      return route.fulfill({ json: { uid, statusPageUid, state: "resolved" } });
    });

    await page.goto("orgs/test");
    const card = page.getByTestId("active-incidents");
    await expect(card.getByTestId("active-incident-public-state")).toHaveAttribute(
      "data-state",
      "identified",
    );

    // Only the entries with no active incident get a row of their own.
    const rows = card.getByTestId("public-only-issue");
    await expect(rows).toHaveCount(2);
    await expect(rows.nth(0)).toContainText("Checkout is slow");
    await expect(rows.nth(1)).toContainText("Provider outage");

    // Its incident is over: one click.
    await rows.nth(0).getByTestId("resolve-publication-button").click();
    await expect(rows).toHaveCount(1);

    // Declared on the page, it may still be going on: asks first.
    await rows.nth(0).getByTestId("resolve-publication-button").click();
    await page.getByTestId("resolve-publication-cancel").click();
    await expect(rows).toHaveCount(1);
    await rows.nth(0).getByTestId("resolve-publication-button").click();
    await page.getByTestId("resolve-publication-confirm").click();
    await expect(rows).toHaveCount(0);
    expect(posted).toEqual([
      { uid: staleUid, body: { kind: "resolved" } },
      { uid: declaredUid, body: { kind: "resolved" } },
    ]);
  });

  test("active-incidents KPI shows the server-side total, not the truncated page", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // The dashboard requests the incidents list with `size: 5` — mock 5 rows
    // (the page) but an org-wide active total of 9, mirroring the "GitHub
    // issue #172" checks-stats scenario above. Before this fix, the KPI tile
    // and banner both derived the count from `data.length` and would show 5.
    const incidents = Array.from({ length: 5 }, (_, i) => ({
      uid: `99999999-9999-9999-9999-99999999999${i}`,
      title: `Incident ${i}`,
      state: "active",
      startedAt: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
    }));

    await mockDashboard(page, {
      checks: [
        { uid: "61111111-1111-1111-1111-111111111111", name: "Sample A", status: "down" },
      ],
      incidents,
      incidentsTotal: 9,
    });

    await page.goto("orgs/test");

    const incidentsTile = page.getByTestId("kpi-tile-incidents");
    await expect(incidentsTile).toBeVisible({ timeout: 10000 });
    await expect(incidentsTile).toContainText("9");
    await expect(incidentsTile).not.toContainText("5");

    // The card below the tile still renders only the 5 rows the list
    // returned — only the tile number and banner copy read the total.
    const incidentsCard = page.getByTestId("active-incidents");
    await expect(incidentsCard).toBeVisible();
    await expect(incidentsCard.locator('[data-testid="active-incident-title"][data-incident-title="Incident 0"]')).toBeVisible();
  });

  // --- Clickable status banner (spec 2026-08-28-10) --------------------------
  // The banner used to be a dead end: an operator who saw "Issues detected"
  // had to hunt through the sidebar for the incidents page or the checks
  // list. It is now a real <Link>, with incidents taking priority over a
  // bare down check (an active incident carries the ack/snooze/resolve
  // workflow; a down check without one is just a state).

  test("with an active incident, the red banner links to the incidents list filtered to active", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await mockDashboard(page, {
      checks: [
        { uid: "a1111111-1111-1111-1111-111111111111", name: "Payments API", status: "down" },
      ],
      incidents: [
        {
          uid: "a2222222-2222-2222-2222-222222222222",
          title: "Payments API is down",
          state: "active",
          startedAt: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
        },
      ],
      stats: { down: 1, hardDown: 1 },
    });

    await page.goto("orgs/test");

    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toBeVisible({ timeout: 10000 });
    await expect(banner).toContainText("Issues detected");

    await banner.click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toMatch(/\/orgs\/test\/incidents\?state=active/);
  });

  test("with only a down check (no active incident), the red banner links to the checks list filtered to down", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await mockDashboard(page, {
      checks: [
        { uid: "a3333333-3333-3333-3333-333333333333", name: "Payments API", status: "down" },
      ],
      incidents: [],
      stats: { down: 1, hardDown: 1 },
    });

    await page.goto("orgs/test");

    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toBeVisible({ timeout: 10000 });

    await banner.click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toMatch(/\/orgs\/test\/checks\?status=down/);
  });

  test("the amber degraded banner links to the checks list filtered to warning", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Timeouts only: down > 0 but hardDown = 0 keeps the banner on the amber
    // "Degraded Performance" branch (dashboard-page.tsx's
    // timeoutOnlyCount = downCount - hardDownCount).
    await mockDashboard(page, {
      checks: [
        { uid: "a4444444-4444-4444-4444-444444444444", name: "Slow API", status: "warning" },
      ],
      incidents: [],
      stats: { down: 1, hardDown: 0 },
    });

    await page.goto("orgs/test");

    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toBeVisible({ timeout: 10000 });
    await expect(banner).toContainText("Some checks degraded");

    await banner.click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toMatch(/\/orgs\/test\/checks\?status=warning/);
  });

  test("recovered check but open incident: subtitle names the incident and never claims 'No active incidents'", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // The exact regression from the spec: hardDownCount = 0 (the check
    // recovered) but incidentsCount > 0 (the incident is still open) --
    // exactly the state that keeps the RED branch alive via
    // `hardDownCount > 0 || incidentsCount > 0`. Before the fix, a single
    // `count: hardDownCount` selector picked `issuesSub_zero`, "No active
    // incidents", flatly contradicting the banner firing because of that
    // incident.
    await mockDashboard(page, {
      checks: [
        { uid: "a5555555-5555-5555-5555-555555555555", name: "Payments API", status: "up" },
      ],
      incidents: [
        {
          uid: "a6666666-6666-6666-6666-666666666666",
          title: "Payments API had an outage",
          state: "active",
          startedAt: new Date(Date.now() - 30 * 60 * 1000).toISOString(),
        },
      ],
      stats: { down: 0, hardDown: 0 },
    });

    await page.goto("orgs/test");

    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toBeVisible({ timeout: 10000 });
    await expect(banner).toContainText("Issues detected");
    await expect(banner).toContainText("1 active incident");
    await expect(banner).not.toContainText("No active incident");
    await expect(banner).not.toContainText("check down");

    // Still links to the incidents list, since incidentsCount > 0.
    await banner.click();
    await page.waitForLoadState("networkidle");
    expect(page.url()).toMatch(/\/orgs\/test\/incidents\?state=active/);
  });

  test("with both a down check and an active incident, each subtitle fragment pluralizes on its own count", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    const incidents = Array.from({ length: 1 }, (_, i) => ({
      uid: `a777777${i}-7777-7777-7777-777777777777`,
      title: `Incident ${i}`,
      state: "active",
      startedAt: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
    }));

    await mockDashboard(page, {
      checks: [
        { uid: "a8888888-8888-8888-8888-888888888881", name: "API One", status: "down" },
        { uid: "a8888888-8888-8888-8888-888888888882", name: "API Two", status: "down" },
      ],
      incidents,
      stats: { down: 2, hardDown: 2 },
    });

    await page.goto("orgs/test");

    const banner = page.getByTestId("overall-status-banner");
    await expect(banner).toBeVisible({ timeout: 10000 });
    // "2 checks down" (plural) AND "1 active incident" (singular) -- each
    // fragment reflects its OWN count, not a single shared selector.
    await expect(banner).toContainText("2 checks down");
    await expect(banner).toContainText("1 active incident");
    await expect(banner).not.toContainText("1 active incidents");
  });

  test("KPIs render while the checks list is still loading", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "a9999999-9999-9999-9999-999999999991", name: "Slow API", status: "up" },
      ],
      incidents: [],
    });

    // Hold the slowest section (fclairamb/solidping-business#131): the
    // KPIs and the banner must not wait for them. Registered after
    // mockDashboard, so these routes win; released at the end of the test.
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    const hold = async (route: import("@playwright/test").Route) => {
      await gate;
      await route.fallback();
    };
    await page.route((url) => /\/api\/v1\/orgs\/[^/]+\/checks$/.test(url.pathname), hold);

    await page.goto("orgs/test");

    // Before the fix the whole page sat on one skeleton until every query had
    // landed, so none of these were visible while the two requests hung.
    await expect(page.getByTestId("kpi-tile-monitored")).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("overall-status-banner")).toBeVisible();
    await expect(page.getByTestId("dashboard-glance-skeleton")).toBeVisible();
    await expect(page.getByTestId("checks-glance")).toHaveCount(0);

    release();

    await expect(page.getByTestId("checks-glance")).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("dashboard-glance-skeleton")).toHaveCount(0);
  });

  test("the dashboard has no recent activity card and never asks for the events", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "b1111111-1111-1111-1111-111111111111", name: "Only check", status: "up" },
      ],
      incidents: [],
    });
    const eventRequests: string[] = [];
    page.on("request", (req) => {
      if (/\/api\/v1\/orgs\/[^/]+\/events/.test(new URL(req.url()).pathname)) {
        eventRequests.push(req.url());
      }
    });

    await page.goto("orgs/test");
    // Positive control: the checks card is rendered.
    await expect(page.getByTestId("checks-glance")).toBeVisible({ timeout: 10000 });
    await page.waitForLoadState("networkidle");

    await expect(page.getByTestId("recent-activity-footer")).toHaveCount(0);
    await expect(page.getByTestId("dashboard-activity-skeleton")).toHaveCount(0);
    expect(eventRequests).toEqual([]);
  });

  async function mockOnCall(page: Page, userUids: string[]) {
    await page.route("**/api/v1/orgs/*/members*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            { uid: "m1", userUid: "u1", email: "test@test.com", name: "Test", role: "admin" },
          ],
        }),
      }),
    );
    await page.route("**/api/v1/orgs/*/on-call-schedules*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            { uid: "s1", name: "Primary rotation", userUids, currentlyOnCall: null },
          ],
        }),
      }),
    );
  }

  test("a user on call sees the widget above the checks card", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "b2222222-2222-2222-2222-222222222222", name: "Only check", status: "up" },
      ],
      incidents: [],
    });
    await mockOnCall(page, ["u1"]);

    await page.goto("orgs/test");
    const widget = page.getByTestId("my-on-call");
    const checks = page.getByTestId("checks-glance");
    await expect(widget).toBeVisible({ timeout: 10000 });
    await expect(checks).toBeVisible();

    const w = await widget.boundingBox();
    const c = await checks.boundingBox();
    expect(w!.y + w!.height).toBeLessThanOrEqual(c!.y);
  });

  test("a user who is not on call sees no widget", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [
        { uid: "b3333333-3333-3333-3333-333333333333", name: "Only check", status: "up" },
      ],
      incidents: [],
    });
    await mockOnCall(page, ["someone-else"]);

    await page.goto("orgs/test");
    await expect(page.getByTestId("checks-glance")).toBeVisible({ timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("my-on-call")).toHaveCount(0);
  });
});
