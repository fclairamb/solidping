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
}

// Stubs the results API: rollup tiers answer with one hourly row per hour of
// the past window, the raw tier of a past window answers like the archive.
async function stubArchive(page: Page, windowFrom: number, scenario: Scenario) {
  await mockSloCoverage(page);

  await page.route("**/api/v1/orgs/*/results*", (route) => {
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
          status: "up",
          totalChecks: scenario.totalChecks,
          archived: scenario.archived,
        },
      ]);
    }

    const before = url.searchParams.get("periodEndBefore");
    if (periodType === "raw" && before && Date.parse(before) < Date.now() - 24 * HOUR) {
      return respond([
        {
          uid: ARCHIVED_UID,
          periodType: "raw",
          periodStart: new Date(windowFrom + 5 * 60_000).toISOString(),
          status: "down",
          durationMs: 1234,
          region: "eu-west",
        },
      ]);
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
  await page.goto(`${base}?graphFrom=${windowFrom}&graphTo=${windowFrom + HOUR}`);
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
    await gotoPastWindow(page, { totalChecks: 360, archived: true });

    const button = page.getByTestId("show-archived-results");
    await expect(button).toBeVisible({ timeout: 10000 });
    await expect(button).toContainText("360");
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
});
