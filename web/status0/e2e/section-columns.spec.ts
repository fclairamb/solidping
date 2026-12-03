import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Section columns (spec 2026-12-03-04, issue #1220). The API is mocked so each
 * layout is deterministic.
 */
const ORG = "e2e-columns";
const SLUG = "columns";

function resource(uid: string, name: string) {
  return {
    uid,
    checkUid: `check-${uid}`,
    publicName: name,
    position: Number(uid.replace(/\D/g, "")) || 0,
    check: { status: "up" },
  };
}

function section(slug: string, position: number, columns: number | undefined) {
  const resources = ["r1", "r2", "r3", "r4", "r5", "r6"].map((u) =>
    resource(`${slug}-${u}`, `${slug} ${u}`),
  );
  return {
    uid: `sec-${slug}`,
    name: slug,
    slug,
    position,
    settings: columns === undefined ? undefined : { columns },
    status: "operational",
    statusCounts: {
      operational: resources.length,
      degraded: 0,
      down: 0,
      maintenance: 0,
      unknown: 0,
    },
    resources,
  };
}

async function mock(page: Page, sections: ReturnType<typeof section>[]) {
  await page.route(`**/api/v1/status-pages/${ORG}/${SLUG}*`, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        uid: "22222222-2222-2222-2222-222222222222",
        name: "Columns",
        slug: SLUG,
        visibility: "public",
        isDefault: false,
        enabled: true,
        showAvailability: false,
        showResponseTime: true,
        historyDays: 0,
        historyPeriod: "24h",
        overallStatus: "operational",
        sections,
        availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
      }),
    }),
  );
  await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
}

const cells = (page: Page, slug: string) =>
  page
    .locator(`[data-testid="status-section-rows"]`, {
      has: page.getByText(`${slug} r1`),
    })
    .getByTestId("resource-cell");

async function tops(page: Page, slug: string) {
  const boxes = await cells(page, slug).evaluateAll((els) =>
    els.map((el) => Math.round(el.getBoundingClientRect().top)),
  );
  return boxes;
}

test.describe("Public status page - section columns", () => {
  test("a 3-column section lays its rows side by side on desktop", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await mock(page, [section("wide", 0, 3)]);

    await expect(cells(page, "wide")).toHaveCount(6);
    const top = await tops(page, "wide");
    expect(top[0]).toBe(top[1]);
    expect(top[1]).toBe(top[2]);
    expect(top[3]).toBeGreaterThan(top[0]);

    // The container is widened.
    const width = await page
      .getByTestId("status-page-container")
      .evaluate((el) => el.getBoundingClientRect().width);
    expect(width).toBeGreaterThan(900);
  });

  test("a 2-column section shows two rows per line on desktop", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await mock(page, [section("duo", 0, 2)]);

    const top = await tops(page, "duo");
    expect(top[0]).toBe(top[1]);
    expect(top[2]).toBeGreaterThan(top[0]);
    expect(top[2]).toBe(top[3]);
  });

  test("the rows are stacked on a mobile viewport", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await mock(page, [section("wide", 0, 3)]);

    const top = await tops(page, "wide");
    expect(new Set(top).size).toBe(top.length);
  });

  test("a multi-column section has no response time chart, a one-column one keeps it", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await mock(page, [section("wide", 0, 2), section("single", 1, 1)]);

    const wide = page.locator('[data-testid="status-section-rows"][data-columns="2"]');
    const single = page.locator('[data-testid="status-section-rows"][data-columns="1"]');
    await expect(wide.getByTestId("resource-row")).toHaveCount(6);
    await expect(single.getByTestId("resource-row")).toHaveCount(6);
    await expect(wide.locator("svg.recharts-surface")).toHaveCount(0);
    // The one-column section renders the chart (or its placeholder) area.
    expect(
      await single.getByTestId("resource-row").first().innerHTML(),
    ).not.toEqual(await wide.getByTestId("resource-row").first().innerHTML());
  });

  test("a page whose sections all have one column keeps the narrow container", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await mock(page, [section("a", 0, undefined), section("b", 1, 1)]);

    await expect(page.getByTestId("resource-row")).toHaveCount(12);
    await expect(page.getByTestId("resource-cell")).toHaveCount(0);
    const width = await page
      .getByTestId("status-page-container")
      .evaluate((el) => el.getBoundingClientRect().width);
    expect(width).toBeLessThanOrEqual(768);
  });
});
