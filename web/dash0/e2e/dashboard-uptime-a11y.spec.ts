import { test, expect, type Page } from "./fixtures";

// The dashboard glance strip's uptime cells must be operable and named for
// keyboard and screen-reader users without turning every few-pixel cell into a
// separate pointer target.
//
// The strip (components/ui/uptime-strip.tsx) is a single-focus composite
// "slider": with an `onCellClick` handler the container is the ONLY focusable
// widget (role="slider") and the only pointer target; cells are non-interactive
// role="img" elements with names, and pointer clicks are delegated via
// data-bucket-index. Arrow keys move the selected bucket and Enter/Space zoom
// into it. Without a handler the strip is a plain div. The hover scale is gated
// behind motion-safe.
//
// The dashboard mocks below are the same fixtures dashboard.spec.ts uses; they
// are duplicated here (they are spec-local there) so this spec is
// self-contained against the built server.

interface MockCheck {
  uid: string;
  name: string;
  status: "up" | "down" | "warning";
  enabled?: boolean;
  lastStatusChangeTime?: string;
}

function pageOfMockChecks<T extends MockCheck>(checks: T[], url: URL) {
  const limit = Math.min(Number(url.searchParams.get("limit") ?? 20), 100);
  const offset = Number(url.searchParams.get("cursor") ?? 0);
  const next = offset + limit;
  return {
    data: [...checks].slice(offset, next),
    pagination: {
      total: checks.length,
      limit,
      ...(next < checks.length ? { cursor: String(next) } : {}),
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

async function mockDashboard(page: Page, opts: { checks: MockCheck[] }) {
  const toWire = (c: MockCheck) => ({
    uid: c.uid,
    name: c.name,
    type: "http",
    enabled: c.enabled ?? true,
    status: c.status,
    lastResult: { status: c.status, durationMs: 142 },
  });

  const byStatus: Record<string, number> = { created: 0, up: 0, down: 0, validating: 0, degraded: 0, warning: 0, unknown: 0 };
  for (const c of opts.checks) byStatus[c.status] = (byStatus[c.status] ?? 0) + 1;
  const enabled = opts.checks.filter((c) => c.enabled !== false).length;
  const stats = {
    total: opts.checks.length,
    enabled,
    disabled: opts.checks.length - enabled,
    byStatus,
    down: byStatus.down,
    hardDown: byStatus.down,
    availability24h: null,
    availability7d: null,
    availability30d: null,
  };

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
      body: JSON.stringify({ data: [], pagination: { total: 0 } }),
    }),
  );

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

test.describe("Dashboard uptime strip accessibility", () => {
  test("each glance strip is one slider of named, non-interactive image cells", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [{ uid: "chk-alpha", name: "Alpha API", status: "up" }],
    });
    await page.goto("orgs/test");

    const row = page.locator('[data-testid="glance-row"][data-check-name="Alpha API"]');
    const cells = row.getByTestId("uptime-cell");
    await expect(cells.first()).toBeVisible({ timeout: 10000 });
    await expect(cells).toHaveCount(24);

    // Exactly one role="slider" per strip, zero buttons anywhere in the row.
    const slider = row.getByRole("slider");
    await expect(slider).toHaveCount(1);
    await expect(row.locator("button, [role='button']")).toHaveCount(0);
    await expect(slider).toHaveAttribute("aria-valuemin", "0");
    await expect(slider).toHaveAttribute("aria-valuemax", "23");
    await expect(slider).toHaveAttribute("aria-valuenow", "0");
    // The slider references a non-empty instruction element outside itself.
    const describedBy = await slider.getAttribute("aria-describedby");
    expect(describedBy).toBeTruthy();
    const instructionSel = `[id="${describedBy}"]`;
    const instructions = page.locator(instructionSel);
    await expect(instructions).not.toBeEmpty();
    expect(await slider.locator(instructionSel).count()).toBe(0);

    // Cells are named images: no tabindex, no button semantics.
    expect(await row.locator("[data-testid='uptime-cell'][role='img']").count()).toBe(24);
    for (let i = 0; i < (await cells.count()); i++) {
      const cell = cells.nth(i);
      expect((await cell.getAttribute("aria-label"))?.trim()).not.toBe("");
      expect(await cell.getAttribute("tabindex")).toBeNull();
      expect(await cell.getAttribute("data-bucket-index")).toBe(String(i));
    }
  });

  test("the slider is the strip's single tab stop and keyboard navigation updates it", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [{ uid: "chk-alpha", name: "Alpha API", status: "up" }],
    });
    await page.goto("orgs/test");

    const row = page.locator('[data-testid="glance-row"][data-check-name="Alpha API"]');
    const slider = row.getByRole("slider");
    await expect(row.getByTestId("uptime-cell").first()).toBeVisible({ timeout: 10000 });

    // Tab from the row link lands on the slider — the strip's only tab stop;
    // the next Tab leaves the strip entirely (no focusable cells inside).
    const rowLink = row.locator("a").first();
    await rowLink.focus();
    await expect(rowLink).toBeFocused();
    await page.keyboard.press("Tab");
    await expect(slider).toBeFocused();
    await page.keyboard.press("Tab");
    await expect(slider).not.toBeFocused();
    expect(
      await page.evaluate(() => document.activeElement?.getAttribute("data-testid")),
    ).not.toBe("uptime-cell");

    // Keyboard: ArrowRight moves the selection; aria-valuenow and
    // aria-valuetext follow.
    await slider.focus();
    await expect(slider).toBeFocused();
    const textBefore = await slider.getAttribute("aria-valuetext");
    await page.keyboard.press("ArrowRight");
    await expect(slider).toHaveAttribute("aria-valuenow", "1");
    const textAfter = await slider.getAttribute("aria-valuetext");
    expect(textAfter).toBeTruthy();
    expect(textAfter).not.toBe(textBefore);
    // The value text names the bucket's availability, not just the hour.
    expect(textBefore).toMatch(/100%/);
    expect(textAfter).toMatch(/100%/);
  });

  test("Enter zooms into the selected bucket's hour window", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [{ uid: "chk-alpha", name: "Alpha API", status: "up" }],
    });
    await page.goto("orgs/test");

    const row = page.locator('[data-testid="glance-row"][data-check-name="Alpha API"]');
    const slider = row.getByRole("slider");
    await expect(row.getByTestId("uptime-cell").first()).toBeVisible({ timeout: 10000 });

    // Select the second bucket (oldest + 1h, ~22h ago) and activate it.
    await slider.focus();
    await page.keyboard.press("ArrowRight");
    await expect(slider).toHaveAttribute("aria-valuenow", "1");
    await page.keyboard.press("Enter");

    await expect(page).toHaveURL(/\/orgs\/test\/checks\/chk-alpha\b.*graphFrom=/);
    const url = new URL(page.url());
    const from = Number(url.searchParams.get("graphFrom"));
    const to = Number(url.searchParams.get("graphTo"));
    expect(url.searchParams.get("graphPeriod")).toBe("day");
    // One hour wide, starting about 22 hours ago (bucket index 1 of 24).
    expect(to - from).toBe(3600_000);
    const hoursAgo = (Date.now() - from) / 3600_000;
    expect(hoursAgo).toBeGreaterThan(21);
    expect(hoursAgo).toBeLessThan(23);
  });

  test("clicking a cell zooms into that bucket via pointer delegation", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [{ uid: "chk-alpha", name: "Alpha API", status: "up" }],
    });
    await page.goto("orgs/test");

    const row = page.locator('[data-testid="glance-row"][data-check-name="Alpha API"]');
    const cells = row.getByTestId("uptime-cell");
    await expect(cells.first()).toBeVisible({ timeout: 10000 });

    // Cells are not interactive themselves; the click bubbles to the slider,
    // which resolves the bucket from data-bucket-index.
    await cells.nth(2).click();

    await expect(page).toHaveURL(/\/orgs\/test\/checks\/chk-alpha\b.*graphFrom=/);
    const url = new URL(page.url());
    const from = Number(url.searchParams.get("graphFrom"));
    const to = Number(url.searchParams.get("graphTo"));
    expect(url.searchParams.get("graphPeriod")).toBe("day");
    // One hour wide, starting about 21 hours ago (bucket index 2 of 24).
    expect(to - from).toBe(3600_000);
    const hoursAgo = (Date.now() - from) / 3600_000;
    expect(hoursAgo).toBeGreaterThan(20);
    expect(hoursAgo).toBeLessThan(22);
  });

  test("glance row link is not nested around the strip and navigates by name", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockDashboard(page, {
      checks: [{ uid: "chk-alpha", name: "Alpha API", status: "up" }],
    });
    await page.goto("orgs/test");

    const row = page.locator('[data-testid="glance-row"][data-check-name="Alpha API"]');
    await expect(row.getByTestId("uptime-cell").first()).toBeVisible({ timeout: 10000 });

    // No interactive content nested inside interactive content: the row's
    // stretched link must not contain the slider or any of the uptime cells.
    expect(await row.locator("a button").count()).toBe(0);
    expect(await row.locator("a a").count()).toBe(0);
    expect(await row.locator("a [data-testid='uptime-cell']").count()).toBe(0);
    expect(await row.locator("a [role='slider']").count()).toBe(0);

    // The row link carries the check name as its accessible name (text
    // inside the link).
    const rowLink = row.locator("a").first();
    await expect(rowLink).toHaveAccessibleName(/Alpha API/);

    // Clicking the row name follows the link (no zoom params).
    await rowLink.click();
    await expect(page).toHaveURL(/\/orgs\/test\/checks\/chk-alpha\b/);
    expect(new URL(page.url()).searchParams.get("graphFrom")).toBeNull();
  });
});
