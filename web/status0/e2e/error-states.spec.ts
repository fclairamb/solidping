import { test, expect, type Page, type Route } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Public failure states for the status page (PR: not-found vs transient with
 * retry). Everything runs against intercepted routes — the server is never
 * asked to fail, and nothing is mutated:
 *
 * - a 404 is a statement ("this page does not exist") and keeps the not-found
 *   screen;
 * - any other failure (500, network) is transient and must render the
 *   unavailable state with a working Retry button — never "Not Found", never
 *   "No past incidents".
 */
const ORG = "e2e-errors";
const SLUG = "errors";
const PAGE_PATTERN = `**/api/v1/status-pages/${ORG}/${SLUG}*`;
const SUBSCRIBERS_PATTERN = `**/api/v1/orgs/${ORG}/status-pages/*/subscribers`;

function payload() {
  return {
    uid: "12121212-1212-1212-1212-121212121212",
    name: "Error States Demo Page",
    slug: SLUG,
    visibility: "public",
    isDefault: false,
    enabled: true,
    showAvailability: true,
    showResponseTime: false,
    historyDays: 30,
    historyPeriod: "30d",
    availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
    overallStatus: "operational",
    sections: [
      {
        uid: "13131313-1313-1313-1313-131313131313",
        name: "Core",
        slug: "core",
        position: 0,
        resources: [
          {
            uid: "14141414-1414-1414-1414-141414141414",
            checkUid: "15151515-1515-1515-1515-151515151515",
            position: 0,
            check: { name: "API", type: "http", status: "up", inMaintenance: false },
            availability: {
              dailyAvailability: [
                {
                  date: "2026-07-01",
                  time: "2026-07-01T00:00:00Z",
                  availabilityPct: 100,
                  status: "up",
                },
              ],
              overallAvailabilityPct: 100,
              period: "30d",
              bucketUnit: "day",
              responseTimeSeries: [],
            },
          },
        ],
      },
    ],
    recentUpdates: [],
  };
}

function json(route: Route, status: number, body: unknown) {
  return route.fulfill({
    status,
    contentType: "application/json",
    body: JSON.stringify(body),
  });
}

const serverError = { title: "Internal Server Error", code: "INTERNAL_ERROR" };

/** Mocks the staged page reads; page requests fail until `healthy` flips. */
async function mockPageRead(page: Page, healthy: { value: boolean }) {
  await page.route(PAGE_PATTERN, (route) => {
    if (!healthy.value) return json(route, 500, serverError);
    return json(route, 200, payload());
  });
  await page.route(
    `**/api/v1/status-pages/${ORG}/${SLUG}/incidents*`,
    (route) => json(route, 200, { data: [] }),
  );
}

test.describe("Public status page error states", () => {
  test("a 500 renders the transient unavailable state and Retry recovers", async ({
    page,
  }) => {
    const healthy = { value: false };
    await mockPageRead(page, healthy);

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);

    const unavailable = page.getByTestId("status-page-unavailable");
    await expect(unavailable).toBeVisible();
    const retry = page.getByTestId("status-page-retry");
    await expect(retry).toBeVisible();

    // Transient failure must not be reported as a missing page.
    await expect(page.getByTestId("status-page-not-found")).toHaveCount(0);

    // The API heals; Retry refetches and the page renders.
    healthy.value = true;
    await retry.click();
    await expect(page.getByText("Core")).toBeVisible();
    await expect(page.getByTestId("status-page-unavailable")).toHaveCount(0);
    await expect(page.getByTestId("status-page-not-found")).toHaveCount(0);
  });

  test("a 404 keeps the not-found screen (no retry)", async ({ page }) => {
    await page.route(PAGE_PATTERN, (route) =>
      json(route, 404, { title: "Not Found", code: "NOT_FOUND" }),
    );

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);

    await expect(page.getByTestId("status-page-not-found")).toBeVisible();
    await expect(page.getByTestId("status-page-unavailable")).toHaveCount(0);
    await expect(page.getByTestId("status-page-retry")).toHaveCount(0);
  });

  test("a 500 on the incident history shows an alert and retry, never the empty state", async ({
    page,
  }) => {
    const healthy = { value: true };
    await mockPageRead(page, healthy);
    let historyHealthy = false;
    await page.route(
      `**/api/v1/status-pages/${ORG}/${SLUG}/incidents*`,
      (route) =>
        historyHealthy
          ? json(route, 200, { data: [] })
          : json(route, 500, serverError),
    );

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
    await expect(page.getByText("Core")).toBeVisible();

    await page.getByTestId("incident-history-toggle").click();
    await expect(
      page.getByRole("alert").filter({ hasText: /incident history/i }),
    ).toBeVisible();
    await expect(page.getByTestId("incident-history-retry")).toBeVisible();

    // A failed load must never read as "no past incidents".
    await expect(page.getByText(/No past incidents/i)).toHaveCount(0);

    // Retry recovers once the API answers again.
    historyHealthy = true;
    await page.getByTestId("incident-history-retry").click();
    await expect(page.getByText(/No past incidents/i)).toBeVisible();
    await expect(
      page.getByRole("alert").filter({ hasText: /incident history/i }),
    ).toHaveCount(0);
  });

  test("a transient failure of a background poll keeps the rendered page", async ({
    page,
  }) => {
    await page.clock.install();
    const healthy = { value: true };
    await mockPageRead(page, healthy);
    let pageCalls = 0;
    page.on("request", (req) => {
      if (req.url().includes(`/api/v1/status-pages/${ORG}/${SLUG}`)) pageCalls++;
    });

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
    await expect(page.getByText("Core")).toBeVisible();
    const callsAfterLoad = pageCalls;

    // The next background poll fails with a 500. React Query keeps the last
    // successful data; the page must stay rendered instead of collapsing to
    // the unavailable screen.
    healthy.value = false;
    await page.clock.fastForward(31_000);
    await expect.poll(() => pageCalls).toBeGreaterThan(callsAfterLoad);
    await page.waitForTimeout(100);
    await expect(page.getByText("Core")).toBeVisible();
    await expect(page.getByTestId("status-page-unavailable")).toHaveCount(0);
    await expect(page.getByTestId("status-page-not-found")).toHaveCount(0);
  });

  test("the history toggle's aria-controls matches the panel id", async ({
    page,
  }) => {
    const healthy = { value: true };
    await mockPageRead(page, healthy);

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
    await expect(page.getByText("Core")).toBeVisible();

    const toggle = page.getByTestId("incident-history-toggle");
    const controls = await toggle.getAttribute("aria-controls");
    expect(controls, "toggle must point at its panel").toBeTruthy();
    await expect(page.locator(`#${controls}`)).toHaveCount(1);
  });

  test("a failed subscribe request is announced and linked to the input", async ({
    page,
  }) => {
    const healthy = { value: true };
    await mockPageRead(page, healthy);
    await page.route(SUBSCRIBERS_PATTERN, (route) =>
      json(route, 500, serverError),
    );

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
    await expect(page.getByText("Core")).toBeVisible();

    const input = page.locator("#subscribe-email");
    await input.fill(`e2e-${Date.now()}@example.com`);
    await page.getByTestId("subscribe-submit").click();

    const error = page.locator("#subscribe-error");
    await expect(error).toBeVisible();
    await expect(error).toHaveAttribute("role", "alert");
    // Server trouble (5xx) keeps the generic message, not the email-shaming one.
    await expect(error).toHaveText(/something went wrong/i);

    await expect(input).toHaveAttribute("aria-invalid", "true");
    await expect(input).toHaveAttribute("aria-describedby", "subscribe-error");
  });

  test("a rejected address (4xx) names the email as the problem", async ({
    page,
  }) => {
    const healthy = { value: true };
    await mockPageRead(page, healthy);
    await page.route(SUBSCRIBERS_PATTERN, (route) =>
      json(route, 400, {
        title: "Invalid email",
        code: "VALIDATION_ERROR",
      }),
    );

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
    await expect(page.getByText("Core")).toBeVisible();

    const input = page.locator("#subscribe-email");
    await input.fill(`e2e-${Date.now()}@example.com`);
    await page.getByTestId("subscribe-submit").click();

    const error = page.locator("#subscribe-error");
    await expect(error).toBeVisible();
    await expect(error).toHaveText(/doesn't look right/i);
    await expect(input).toHaveAttribute("aria-invalid", "true");
  });
});
