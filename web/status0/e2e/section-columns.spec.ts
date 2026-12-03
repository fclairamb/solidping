import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Section columns (spec 2026-12-03-04, issue #1220). The API is mocked so each
 * layout is deterministic.
 */
const ORG = "e2e-columns";
const SLUG = "columns";

function isoMinutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

function resource(uid: string, position: number) {
  return {
    uid,
    checkUid: `check-${uid}`,
    publicName: `Service ${uid}`,
    position,
    check: { status: "up" },
    availability: {
      period: "7d",
      bucketUnit: "day",
      responseTimeSeries: [
        {
          points: [1, 0].map((m) => ({
            time: isoMinutesAgo(m * 10),
            durationP95: 42,
            status: "up",
          })),
        },
      ],
    },
  };
}

function section(
  slug: string,
  position: number,
  columns: number | undefined,
  extra: Record<string, unknown> = {},
) {
  return {
    uid: `sec-${slug}`,
    name: slug,
    slug,
    position,
    ...(columns === undefined ? {} : { settings: { columns } }),
    status: "operational",
    statusCounts: {
      operational: 6,
      degraded: 0,
      down: 0,
      maintenance: 0,
      unknown: 0,
    },
    resources: ["a", "b", "c", "d", "e", "f"].map((id, i) =>
      resource(`${slug}-${id}`, i),
    ),
    ...extra,
  };
}

async function open(page: Page, sections: ReturnType<typeof section>[]) {
  await page.route(`**/api/v1/status-pages/${ORG}/${SLUG}*`, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        uid: "11111111-1111-1111-1111-111111111111",
        name: "Columns",
        slug: SLUG,
        visibility: "public",
        isDefault: false,
        enabled: true,
        showAvailability: false,
        showResponseTime: true,
        historyDays: 7,
        historyPeriod: "7d",
        overallStatus: "operational",
        sections,
        availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
      }),
    }),
  );
  await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
  await page.waitForLoadState("networkidle");
}

async function tops(page: Page, columns: number): Promise<number[]> {
  return page
    .locator(`[data-testid="section-rows"][data-columns="${columns}"]`)
    .first()
    .locator(`[data-testid="resource-row"]`)
    .evaluateAll((els) =>
      els.map((el) => Math.round(el.getBoundingClientRect().top)),
    );
}

async function bodyWidth(page: Page): Promise<number> {
  const box = await page.getByTestId("status-page-body").boundingBox();
  return box?.width ?? 0;
}

test.describe("Public status page - section columns", () => {
  test("a 3-column section lays rows side by side on desktop and has no response time chart", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await open(page, [section("wide", 0, 3)]);

    const rowTops = await tops(page, 3);
    expect(rowTops).toHaveLength(6);
    // Three per line: rows 0..2 share a top, rows 3..5 share the next one.
    expect(new Set(rowTops.slice(0, 3)).size).toBe(1);
    expect(new Set(rowTops.slice(3)).size).toBe(1);
    expect(rowTops[3]).toBeGreaterThan(rowTops[0]);

    await expect(page.getByText("Response Time", { exact: true })).toHaveCount(
      0,
    );
    // The page widens beyond the 768px reading column.
    expect(await bodyWidth(page)).toBeGreaterThan(900);
  });

  test("a 2-column section shows two per line at tablet width", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 900, height: 900 });
    await open(page, [section("duo", 0, 2)]);

    const rowTops = await tops(page, 2);
    expect(new Set(rowTops.slice(0, 2)).size).toBe(1);
    expect(rowTops[2]).toBeGreaterThan(rowTops[0]);
  });

  test("a mobile viewport stacks the rows in one column", async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await open(page, [section("wide", 0, 3)]);

    const rowTops = await tops(page, 3);
    expect(new Set(rowTops).size).toBe(6);
  });

  test("a page whose sections all have one column keeps the narrow container and its chart", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await open(page, [section("one", 0, 1), section("unset", 1, undefined)]);

    expect(await bodyWidth(page)).toBeLessThanOrEqual(768);
    await expect(page.getByTestId("section-rows").first()).toHaveAttribute(
      "data-columns",
      "1",
    );
    // Positive control for the chart assertion above: it does render here.
    await expect(
      page.getByText("Response Time", { exact: true }).first(),
    ).toBeVisible({ timeout: 10000 });
  });

  test("a collapsed multi-column section renders no rows", async ({ page }) => {
    await page.setViewportSize({ width: 1400, height: 900 });
    await open(page, [
      section("folded", 0, 3, {
        settings: { columns: 3, collapsedByDefault: true },
      }),
    ]);

    await expect(page.getByTestId("resource-row")).toHaveCount(0);
    await page.getByTestId("status-section-toggle").click();
    await expect(page.getByTestId("resource-row")).toHaveCount(6);
  });
});
