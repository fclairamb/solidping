import { test, expect, mockSloCoverage } from "./fixtures";
import type { Page } from "@playwright/test";

/**
 * Reading archived results back (spec 2026-11-28-02).
 *
 * The server serves the raw rows a compaction deleted from the result archive;
 * the dashboard only sees ordinary API responses, so the API is stubbed here
 * (like check-chart-zoom.spec.ts) and the specs pin the UI contract:
 * - a zoomed past window whose rollup rows are archived offers
 *   `show-archived-results`, which loads the raw list into the results table,
 *   and a result of that table opens with its output;
 * - the chart card offers the same button (`response-time-chart-show-archived`)
 *   and keeps its rollup points drawn while the archived rows load;
 * - a window over 10,000 results shows `archived-results-too-many` and no
 *   button;
 * - a window compacted with archiving off shows `archived-results-none`.
 */

const HOUR = 3_600_000;
const ARCHIVED_UID = "01900000-0000-7000-8000-00000000a001";
const ARCHIVED_ERROR = "connection refused by archived probe";

interface Scenario {
  totalChecks: number;
  archived: boolean;
  /** Archived raw rows the stub holds (default 1), served in pages by `limit`. */
  rawCount?: number;
  /** Window length in hours (default 1). */
  hours?: number;
  /** Delay of each archived raw page, to observe the chart meanwhile. */
  rawDelayMs?: number;
}

// Stubs the results API: rollup tiers answer with one hourly row per hour of
// the past window, the raw tier of a past window answers like the archive.
async function stubArchive(page: Page, windowFrom: number, scenario: Scenario) {
  await mockSloCoverage(page);

  await page.route("**/api/v1/orgs/*/results*", async (route) => {
    const url = new URL(route.request().url());
    const periodType = url.searchParams.get("periodType") ?? "";
    const respond = (data: unknown[]) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data,
          pagination: { size: data.length },
          window: { clamped: false, source: "archive" },
        }),
      });

    if (periodType.includes("hour") || periodType.includes("day")) {
      return respond([
        {
          uid: "hour-1",
          periodType: "hour",
          periodStart: new Date(windowFrom).toISOString(),
          periodEnd: new Date(windowFrom + HOUR - 1).toISOString(),
          status: "down",
          totalChecks: scenario.totalChecks,
          archived: scenario.archived,
        },
      ]);
    }

    const before = url.searchParams.get("periodEndBefore");
    if (periodType === "raw" && before && Date.parse(before) < Date.now() - 24 * HOUR) {
      const count = scenario.archived ? (scenario.rawCount ?? 1) : 0;
      const after = Date.parse(url.searchParams.get("periodStartAfter") ?? "") || 0;
      const limit = Number(url.searchParams.get("limit") ?? "100");
      const offset = Number(url.searchParams.get("cursor") ?? "0");
      const rows = Array.from({ length: count }, (_, i) => ({
        uid: i === 0 ? ARCHIVED_UID : `archived-${i}`,
        periodType: "raw",
        periodStart: new Date(windowFrom + 5 * 60_000 + i * 1000).toISOString(),
        status: "down",
        durationMs: 1234,
        region: "eu-west",
      }))
        .filter((row) => Date.parse(row.periodStart) > after)
        .slice(offset, offset + limit);
      const next = offset + limit < count ? String(offset + limit) : undefined;
      if (scenario.rawDelayMs) {
        await new Promise((resolve) => setTimeout(resolve, scenario.rawDelayMs));
      }

      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: rows,
          pagination: { size: rows.length, cursor: next },
          window: { clamped: false, source: "archive" },
        }),
      });
    }

    return respond([]);
  });

  await page.route(`**/api/v1/orgs/*/checks/*/results/${ARCHIVED_UID}*`, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        uid: ARCHIVED_UID,
        periodType: "raw",
        periodStart: new Date(windowFrom + 5 * 60_000).toISOString(),
        status: "down",
        durationMs: 1234,
        output: { error: ARCHIVED_ERROR },
      }),
    }),
  );

  await page.route("**/api/v1/orgs/*/incidents*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [], pagination: { size: 0 } }),
    }),
  );
}

async function createCheck(page: Page): Promise<string> {
  await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
  await page.waitForURL(/\/checks/);
  await page.getByTestId("new-check-button").click();
  await page.waitForURL(/\/checks\/new/);
  await page.getByTestId("check-name-input").fill(`E2E Archive ${Date.now()}`);
  await page.getByTestId("check-url-input").fill("https://example.com/archive-test");
  await page.getByTestId("check-submit-button").click();
  await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
  await page.waitForLoadState("networkidle");

  return page.url().split("?")[0];
}

async function gotoPastWindow(page: Page, scenario: Scenario): Promise<string> {
  const windowFrom = Date.now() - 5 * 24 * HOUR;
  await stubArchive(page, windowFrom, scenario);

  const base = await createCheck(page);
  const to = windowFrom + (scenario.hours ?? 1) * HOUR;
  await page.goto(`${base}?graphFrom=${windowFrom}&graphTo=${to}`);
  await expect(page.getByTestId("response-time-chart-reset-zoom")).toBeVisible({
    timeout: 15000,
  });

  return base;
}

test.describe("Archived results", () => {
  test("a past window loads its archived results and opens one with its output", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 4000, archived: true });

    const button = page.getByTestId("show-archived-results");
    await expect(button).toBeVisible({ timeout: 10000 });
    await expect(button).toContainText("4000");
    await expect(page.getByTestId("archived-results-too-many")).toHaveCount(0);

    await button.click();

    const row = page.getByTestId(`result-row-${ARCHIVED_UID}`);
    await expect(row).toBeVisible({ timeout: 10000 });
    await row.click();

    await page.waitForURL(new RegExp(`/results/${ARCHIVED_UID}`));
    await expect(page.getByTestId("result-output")).toContainText(ARCHIVED_ERROR, {
      timeout: 10000,
    });
  });

  test("a window over 10,000 results asks to zoom in and offers no button", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 10_001, archived: true });

    await expect(page.getByTestId("archived-results-too-many")).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("archived-results-too-many")).toContainText("10001");
    await expect(page.getByTestId("show-archived-results")).toHaveCount(0);
  });

  test("a window compacted with archiving off says no detail is archived", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 360, archived: false });

    await expect(page.getByTestId("archived-results-none")).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("show-archived-results")).toHaveCount(0);
  });

  const dots = (page: Page) => page.locator(".recharts-wrapper circle:has(title)");

  test("a 2 hour archived window draws every individual point, not the rollups", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 120, archived: true, rawCount: 120, hours: 2 });

    await expect(dots(page)).toHaveCount(120, { timeout: 15000 });
    await expect(page.getByTestId("show-archived-results")).toHaveCount(0);
  });

  test("a window answered in two pages draws the points of both", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 1200, archived: true, rawCount: 1200, hours: 2 });

    await expect(dots(page)).toHaveCount(1200, { timeout: 20000 });
  });

  test("a window over the auto limit draws rollups until the chart button is clicked", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 4000, archived: true, rawCount: 50, hours: 2 });

    const chartButton = page.getByTestId("response-time-chart-show-archived");
    await expect(chartButton).toBeVisible({ timeout: 10000 });
    await expect(chartButton).toContainText("4000");
    await expect(page.getByTestId("show-archived-results")).toBeVisible();
    expect(await dots(page).count()).toBeLessThanOrEqual(2);

    await chartButton.click();
    await expect(dots(page)).toHaveCount(50, { timeout: 15000 });
    await expect(chartButton).toHaveCount(0);
    await expect(page.getByTestId("show-archived-results")).toHaveCount(0);
  });

  test("a window under the auto limit loads without a click, up to 3,000 results", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 2880, archived: true, rawCount: 50, hours: 2 });

    await expect(dots(page)).toHaveCount(50, { timeout: 15000 });
    await expect(page.getByTestId("response-time-chart-show-archived")).toHaveCount(0);
  });

  test("the chart keeps its rollup points while the archived results load", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, {
      totalChecks: 120,
      archived: true,
      rawCount: 120,
      hours: 2,
      rawDelayMs: 4000,
    });

    // The rollup chart is drawn while the archive read is still pending.
    await expect(page.getByTestId("response-time-chart-archived-loading")).toBeVisible({
      timeout: 10000,
    });
    await expect(page.locator(".recharts-wrapper").first()).toBeVisible();
    expect(await dots(page).count()).toBeLessThanOrEqual(2);

    await expect(dots(page)).toHaveCount(120, { timeout: 15000 });
    await expect(page.getByTestId("response-time-chart-archived-loading")).toHaveCount(0);
  });

  test("a window not archived keeps drawing rollups", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await gotoPastWindow(page, { totalChecks: 120, archived: false, rawCount: 120, hours: 2 });

    await expect(page.getByTestId("archived-results-none")).toBeVisible({ timeout: 10000 });
    expect(await dots(page).count()).toBeLessThanOrEqual(2);
  });
});
