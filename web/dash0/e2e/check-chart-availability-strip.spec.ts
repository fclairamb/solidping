import { test, expect, mockSloCoverage } from "./fixtures";
import type { Page } from "@playwright/test";

/**
 * Spec 2026-08-26-10: the availability strip aligned to the response-time
 * chart. Only the real-browser hover behaviour of the cell tooltips lives
 * here. Cell rendering, the header figure, the 3h floor, and re-bucketing on
 * range / zoom / region changes are covered by vitest:
 * src/components/checks/chart-availability-strip.test.tsx and
 * src/api/hooks.availability-buckets.test.tsx.
 *
 * The buckets endpoint is stubbed so the tooltips show known figures rather
 * than whatever data the dev database happens to hold.
 */

function buildResults() {
  const now = Date.now();
  const points = [];
  const count = 120;
  const intervalMs = 12 * 60_000; // 12 min → ~24h span
  for (let i = 0; i < count; i++) {
    points.push({
      uid: `raw-${i}`,
      durationMs: 40 + (i % 5) * 8,
      status: "up",
      periodStart: new Date(now - (count - i) * intervalMs).toISOString(),
      periodType: "raw",
      region: i % 3 === 0 ? "us-east" : "eu-west",
    });
  }
  return points;
}

/** A deterministic 6-cell response: 4 up, 1 down, 1 no-data. */
function bucketsBody(bucketSeconds: number) {
  const width = bucketSeconds * 1000;
  const now = Date.now();
  const cells = Array.from({ length: 6 }, (_, i) => {
    const start = new Date(now - (6 - i) * width);
    const noData = i === 5;
    const bad = i === 3;
    const total = noData ? 0 : 60;
    const successful = noData ? 0 : bad ? 20 : 60;
    return {
      periodStart: start.toISOString(),
      periodEnd: new Date(start.getTime() + width).toISOString(),
      hasData: !noData,
      availabilityPct: noData ? null : (successful / total) * 100,
      totalChecks: total,
      successfulChecks: successful,
      status: noData ? "noData" : bad ? "down" : "up",
    };
  });
  return {
    data: cells,
    window: {
      periodStart: new Date(now - 6 * width).toISOString(),
      periodEnd: new Date(now).toISOString(),
      hasData: true,
      availabilityPct: 86.67,
      totalChecks: 300,
      successfulChecks: 260,
      status: "down",
    },
    bucketSeconds,
    windowStart: new Date(now - 6 * width).toISOString(),
    windowEnd: new Date(now).toISOString(),
  };
}

async function gotoCheckDetail(page: Page): Promise<void> {
  await mockSloCoverage(page);

  const points = buildResults();

  await page.route("**/api/v1/orgs/*/results*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: points,
        pagination: { total: points.length, size: points.length },
      }),
    }),
  );

  await page.route(
    "**/api/v1/orgs/*/checks/*/availability/buckets*",
    (route) => {
      const url = new URL(route.request().url());
      const bucket = url.searchParams.get("bucket");
      // Mirror the server: an omitted bucket means "you choose".
      const seconds = bucket ? parseInt(bucket, 10) * 3600 : 3600;
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(bucketsBody(seconds)),
      });
    },
  );

  await page.route("**/api/v1/orgs/*/incidents*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [], pagination: { total: 0, size: 0 } }),
    }),
  );

  await page
    .getByTestId("app-sidebar")
    .getByRole("link", { name: "Checks" })
    .click();
  await page.waitForURL(/\/checks/);
  await page.getByTestId("new-check-button").click();
  await page.waitForURL(/\/checks\/new/);

  await page.getByTestId("check-name-input").fill(`E2E Strip ${Date.now()}`);
  await page
    .getByTestId("check-url-input")
    .fill("https://example.com/strip-test");
  await page.getByTestId("check-submit-button").click();

  await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
  await expect(page.locator(".recharts-wrapper")).toBeVisible({
    timeout: 15000,
  });
}

const tooltipFor = (page: Page, probes: string) =>
  page.locator(
    `[data-testid="availability-strip-tooltip"][data-probes="${probes}"]`,
  );

const cells = (page: Page) =>
  page.getByTestId("response-time-chart-availability-strip-cell");

/**
 * Bring the strip to the middle of the viewport before any hover.
 *
 * A hovered cell grows (`hover:scale-y-125`). When the strip sits at the
 * bottom edge of the viewport, the grown cell no longer fits, so the NEXT
 * Playwright hover scrolls the page first. That scroll moves the cell out from
 * under the pointer, and Radix closes an open tooltip on any scroll of its
 * trigger's ancestors: depending on whether that scroll event lands before or
 * after the reopening pointermove, the tooltip ends up open or closed. With
 * the strip centred, no hover ever needs to scroll.
 */
async function centerStrip(page: Page): Promise<void> {
  await expect(cells(page)).toHaveCount(6, { timeout: 10000 });
  await page
    .getByTestId("response-time-chart-availability-strip")
    .evaluate((el) => el.scrollIntoView({ block: "center" }));
}

test.describe("Chart availability strip", () => {
  test("hovering a cell reveals its exact percentage, span and probe counts", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoCheckDetail(page);

    await centerStrip(page);

    // The bad cell: 20 of 60 probes up. Tooltips are matched by CONTENT rather
    // than by position, because Radix leaves the previous tooltip mounted for a
    // moment after the pointer moves on — `.first()` would then read the cell
    // we just left.
    await cells(page).nth(3).hover();

    const tooltip = tooltipFor(page, "20/60");
    await expect(tooltip).toBeVisible({ timeout: 5000 });
    await expect(tooltip).toContainText("33.3%");
    await expect(tooltip).toContainText("Down");

    // The no-data cell must offer no percentage at all — a tooltip claiming a
    // number for a bucket with no probes is the fabricated figure this spec
    // exists to remove.
    // Leave the current cell, then hover the no-data one. A single hover is
    // enough: what used to make this step flaky was a second hover() that
    // scrolled the page (see centerStrip), not the pointermove itself.
    await page.mouse.move(0, 0);
    await cells(page).nth(5).hover();

    const noDataTooltip = page.locator(
      '[data-testid="availability-strip-tooltip"][data-has-data="false"]',
    );
    await expect(noDataTooltip).toBeVisible({ timeout: 5000 });
    expect(await noDataTooltip.textContent()).not.toContain("%");
  });

  test("moving from one cell to the next swaps the tooltip instead of keeping the previous period", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoCheckDetail(page);

    await centerStrip(page);

    // Cell 3 is the bad bucket (20 / 60), cell 4 is a healthy one (60 / 60) —
    // adjacent, so a pointer sweep along the strip crosses straight from one
    // to the other.
    await cells(page).nth(3).hover();
    await expect(tooltipFor(page, "20/60")).toBeVisible({ timeout: 5000 });

    // Move straight onto the neighbour, with no detour off the strip and no
    // second nudge. Radix's hoverable-content grace area used to make this the
    // failing case: leaving an open cell sets a POINTER-IN-TRANSIT flag on the
    // shared TooltipProvider, and while it is set every other trigger's
    // onPointerMove is a no-op — so the pointer would land on cell 4 while the
    // popup still showed cell 3's period. `disableHoverableContent` on the
    // cell tooltip removes that grace area (see components/ui/availability-strip.tsx).
    await cells(page).nth(4).hover();

    await expect(tooltipFor(page, "60/60")).toBeVisible({ timeout: 5000 });
    // ...and the period we left must be gone, not merely covered.
    await expect(tooltipFor(page, "20/60")).toHaveCount(0, { timeout: 5000 });
  });

  test("activating a cell zooms the chart to its window, and Reset zooms back out", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoCheckDetail(page);
    await centerStrip(page);

    const resetZoom = page.getByTestId("response-time-chart-reset-zoom");
    await expect(resetZoom).toHaveCount(0);

    // Hour-wide cells on the default day range.
    const expectHourZoom = async () => {
      await expect(page).toHaveURL(/graphFrom=\d+/);
      const params = new URL(page.url()).searchParams;
      expect(
        Number(params.get("graphTo")) - Number(params.get("graphFrom")),
      ).toBe(3_600_000);
    };

    // A healthy cell: every colour is clickable, not only the bad ones.
    await cells(page).nth(1).click();
    await expectHourZoom();
    await resetZoom.click();
    await expect(page).not.toHaveURL(/graphFrom=/);

    await expect(cells(page)).toHaveCount(6);
    await cells(page).nth(3).focus();
    await page.keyboard.press("Enter");
    await expectHourZoom();
    await expect(resetZoom).toBeVisible();
  });

  // The y-axis labels used to render at 16px in a 65px gutter, more than a
  // fifth of the chart on a phone.
  test("on a phone the y-axis leaves the width to the plot, with the strip still under it", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await gotoCheckDetail(page);
    await page.setViewportSize({ width: 361, height: 740 });
    await centerStrip(page);

    const measure = () =>
      page.getByTestId("response-time-chart-availability-strip").evaluate(() => {
        const chart = document.querySelector(".recharts-wrapper")!;
        const rect = (el: Element) => el.getBoundingClientRect();
        const plot = rect(
          chart.querySelector(".recharts-cartesian-grid-horizontal line")!,
        );
        const cells = document.querySelectorAll(
          '[data-testid="response-time-chart-availability-strip-cell"]',
        );
        const labels = [
          ...chart.querySelectorAll(".recharts-yAxis-tick-labels text"),
        ].map(rect);
        return {
          chartWidth: rect(chart).width,
          plotShare: plot.width / rect(chart).width,
          stripLeftOffset: Math.abs(rect(cells[0]).left - plot.left),
          stripRightOffset: Math.abs(
            rect(cells[cells.length - 1]).right - plot.right,
          ),
          labelCount: labels.length,
          // Negative when a label is cut off by the chart's left edge.
          labelRoom:
            Math.min(...labels.map((label) => label.left)) - rect(chart).left,
        };
      });

    // The chart resizes a moment after the viewport does.
    await expect
      .poll(async () => (await measure()).chartWidth)
      .toBeLessThan(361);
    await expect
      .poll(async () => (await measure()).plotShare)
      .toBeGreaterThan(0.8);

    const layout = await measure();
    expect(layout.stripLeftOffset).toBeLessThanOrEqual(1);
    expect(layout.stripRightOffset).toBeLessThanOrEqual(1);
    expect(layout.labelCount).toBeGreaterThan(1);
    expect(layout.labelRoom).toBeGreaterThanOrEqual(0);
  });
});
