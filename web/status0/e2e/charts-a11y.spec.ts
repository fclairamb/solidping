import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Public status page charts accessibility (PR 9a).
 *
 * The availability bar used to be a bare SVG — no name, no alternative — and
 * each resource row carried a Radix tooltip trigger around its status dot,
 * which put a focusable unnamed button in the tab order on every row of the
 * page. The bar now exposes `role="img"` with a summarized name plus an
 * always-rendered, visually hidden data table as the non-hover equivalent of
 * the tooltip; the dot is decorative (`aria-hidden`, not focusable) because
 * the row's badge already carries the status word.
 *
 * The page API is route-mocked (same pattern as availability-bar.spec.ts), so
 * these tests need no seeded server data and clean up nothing.
 */
const ORG = "e2e-charts-a11y";
const SLUG = "a11y";
const DAYS = 30;

function dailyAvailability() {
  return Array.from({ length: DAYS }, (_, i) => {
    const date = new Date(Date.UTC(2026, 6, 1 + i));
    return {
      date: date.toISOString().slice(0, 10),
      time: date.toISOString(),
      availabilityPct: i === 5 ? 98.5 : 100,
      status: i === 5 ? "degraded" : "up",
    };
  });
}

interface MockOptions {
  dailyAvailability?: ReturnType<typeof dailyAvailability>;
  overallAvailabilityPct?: number;
  bucketUnit?: string;
}

async function mockStatusPage(page: Page, options: MockOptions = {}) {
  const {
    dailyAvailability: points = dailyAvailability(),
    overallAvailabilityPct = 99.85,
    bucketUnit = "day",
  } = options;
  await page.route(`**/api/v1/status-pages/${ORG}/${SLUG}*`, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        uid: "aaaa1111-1111-4111-8111-111111111111",
        name: "Charts A11y Demo Page",
        slug: SLUG,
        visibility: "public",
        isDefault: false,
        enabled: true,
        showAvailability: true,
        showResponseTime: false,
        historyDays: DAYS,
        historyPeriod: "30d",
        availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
        overallStatus: "operational",
        language: "en",
        sections: [
          {
            uid: "bbbb2222-2222-4222-8222-222222222222",
            name: "Core",
            slug: "core",
            position: 0,
            resources: [
              {
                uid: "cccc3333-3333-4333-8333-333333333333",
                checkUid: "dddd4444-4444-4444-8444-444444444444",
                position: 0,
                check: {
                  name: "API",
                  type: "http",
                  status: "up",
                  inMaintenance: false,
                },
                availability: {
                  dailyAvailability: points,
                  overallAvailabilityPct,
                  period: "30d",
                  bucketUnit,
                  responseTimeSeries: [],
                },
              },
            ],
          },
        ],
      }),
    }),
  );
}

// ?lang=en pins the locale so the status-word and caption assertions do not
// depend on the runner's browser language (see language-preference.spec.ts).
function pageUrl() {
  return `${BASE}${STATUS_BASE}/${ORG}/${SLUG}?lang=en`;
}

test.describe("availability bar accessible alternative", () => {
  test("the svg exposes role=img with a non-empty accessible name", async ({
    page,
  }) => {
    await mockStatusPage(page);
    await page.goto(pageUrl());

    const svg = page
      .getByTestId("availability-bar")
      .locator("svg")
      .first();
    await expect(svg).toHaveAttribute("role", "img");
    const label = await svg.getAttribute("aria-label");
    expect(label).toBeTruthy();
    expect(label!.trim().length).toBeGreaterThan(0);
    // The summary names the window and the overall uptime the axis shows.
    expect(label).toContain("99.85");
  });

  test("the sr-only data table has a caption and one row per day", async ({
    page,
  }) => {
    await mockStatusPage(page);
    await page.goto(pageUrl());

    const table = page.getByTestId("availability-data-table");
    await expect(table).toBeAttached();
    await expect(table.locator("caption")).toHaveText("Availability history");

    const rows = page.getByTestId("availability-data-row");
    await expect(rows).toHaveCount(DAYS);

    // Status words, not bare percentages: the degraded day reads "Degraded",
    // the up days "Operational" — the same vocabulary the badges use.
    await expect(rows.nth(5)).toContainText("Degraded");
    await expect(rows.first()).toContainText("Operational");
    // Availability values present.
    await expect(rows.nth(5)).toContainText("98.50%");
    await expect(rows.first()).toContainText("100.00%");
  });

  test("hourly buckets aggregate to daily table rows", async ({ page }) => {
    // 48 hourly buckets across two days: the table must stay at day
    // resolution (2 rows), not 48 — hourly detail remains tooltip-only.
    const hours: ReturnType<typeof dailyAvailability> = [];
    for (let i = 0; i < 48; i++) {
      const time = new Date(Date.UTC(2026, 6, 1, i));
      hours.push({
        date: time.toISOString().slice(0, 10),
        time: time.toISOString(),
        availabilityPct: 100,
        status: "up",
      });
    }
    await mockStatusPage(page, {
      dailyAvailability: hours,
      bucketUnit: "hour",
    });
    await page.goto(pageUrl());

    const table = page.getByTestId("availability-data-table");
    await expect(table).toBeAttached();
    await expect(page.getByTestId("availability-data-row")).toHaveCount(2);
    await expect(table.locator("caption")).toHaveText("Availability history");
  });

  test("maintenance buckets are excluded from table percentages", async ({
    page,
  }) => {
    const mixed = [
      {
        date: "2026-07-01",
        time: "2026-07-01T00:00:00Z",
        availabilityPct: 100,
        status: "up",
      },
      {
        date: "2026-07-02",
        time: "2026-07-02T00:00:00Z",
        availabilityPct: 0,
        status: "maintenance",
      },
      {
        date: "2026-07-03",
        time: "2026-07-03T00:00:00Z",
        availabilityPct: 0,
        status: "noData",
      },
    ];
    await mockStatusPage(page, { dailyAvailability: mixed as ReturnType<typeof dailyAvailability>, overallAvailabilityPct: 100 });
    await page.goto(pageUrl());

    const rows = page.getByTestId("availability-data-row");
    await expect(rows).toHaveCount(3);
    // A maintenance-only day reads "Under maintenance" with no percentage —
    // never "0.00%" (which would claim a total outage).
    await expect(rows.nth(1)).toContainText(/Under Maintenance/i);
    await expect(rows.nth(1)).toContainText("No data");
    await expect(rows.nth(1)).not.toContainText("0.00%");
    await expect(rows.nth(2)).toContainText("No data");
    // Healthy day unchanged.
    await expect(rows.first()).toContainText("100.00%");
  });

  test("an empty bar still renders a named svg and a no-data table row", async ({
    page,
  }) => {
    await mockStatusPage(page, {
      dailyAvailability: [],
      overallAvailabilityPct: undefined,
    });
    await page.goto(pageUrl());

    const svg = page.getByTestId("availability-bar").locator("svg").first();
    await expect(svg).toHaveAttribute("role", "img");
    const label = await svg.getAttribute("aria-label");
    expect(label).toBeTruthy();
    expect(label!.trim().length).toBeGreaterThan(0);

    const table = page.getByTestId("availability-data-table");
    await expect(table.locator("caption")).toHaveText("Availability history");
    const rows = page.getByTestId("availability-data-row");
    await expect(rows).toHaveCount(1);
    await expect(rows.first()).toContainText("No data");
  });
});

test.describe("resource row status dot", () => {
  test("the status dot is decorative: not focusable, no tooltip button", async ({
    page,
  }) => {
    await mockStatusPage(page);
    await page.goto(pageUrl());

    const row = page.getByTestId("resource-row").first();
    await expect(row).toBeVisible();
    const dot = row.getByTestId("resource-status-dot");
    await expect(dot).toBeVisible();
    await expect(dot).toHaveAttribute("aria-hidden", "true");

    // A span with aria-hidden and no tabindex is not reachable by keyboard:
    // neither focusable itself nor a button (the old Radix trigger rendered a
    // <button> per row).
    const focusable = await dot.evaluate(
      (el) =>
        el.tabIndex >= 0 ||
        el.tagName === "BUTTON" ||
        el.hasAttribute("tabindex"),
    );
    expect(focusable).toBe(false);

    // No unnamed buttons anywhere in the row: whatever is focusable must have
    // a name (this page's row has no buttons at all now).
    const buttons = row.locator("button");
    const count = await buttons.count();
    for (let i = 0; i < count; i++) {
      await expect(buttons.nth(i)).not.toHaveAccessibleName("");
    }
  });

  test("tabbing through the resource section never lands on a dot", async ({
    page,
  }) => {
    await mockStatusPage(page);
    await page.goto(pageUrl());

    await page.keyboard.press("Tab");
    for (let i = 0; i < 25; i++) {
      const active = await page.evaluate(() =>
        document.activeElement?.getAttribute("data-testid") ?? null,
      );
      expect(active).not.toBe("resource-status-dot");
      if (active === null || !active.startsWith("resource")) break;
      await page.keyboard.press("Tab");
    }
  });
});
