import { test, expect, API_BASE, mockSloCoverage } from "./fixtures";

// Every test in this file lands on the check detail page and immediately waits
// on networkidle, and several mock the rest of that page's traffic to stay
// hermetic. The header's SLO coverage chip fires an unconditional
// GET /slos?checkUid=… (spec 2026-08-20-01), so stub it here once rather than
// leaving one real request for each of those waits to sit through.
test.beforeEach(async ({ authenticatedPage }) => {
  await mockSloCoverage(authenticatedPage);
});

test.describe("Check Detail Page", () => {
  test("should not make excessive API requests", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Create a check so we have a detail page to visit
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Query Count ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/query-test");
    await page.getByTestId("check-submit-button").click();

    // Wait for check detail page
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("heading", { name: checkName })).toBeVisible();

    // Now count API requests over 5 seconds
    const apiRequests: string[] = [];
    page.on("request", (request) => {
      const url = request.url();
      if (url.includes("/api/")) {
        apiRequests.push(url);
      }
    });

    // Wait 5 seconds and count requests
    await page.waitForTimeout(5000);

    // With the check detail page components (summary cards, chart, availability table,
    // recent results, incidents), we expect a bounded number of API requests.
    // The initial load makes ~8-10 requests (check, results x4, incidents x2, etc.).
    // Periodic refetches may add a few more. But it should never be hundreds.
    const requestCount = apiRequests.length;

    // Take screenshot for debugging
    await page.screenshot({
      path: "test-results/screenshots/check-detail-query-count.png",
      fullPage: true,
    });

    // Assert: should be well under 50 requests in 5 seconds
    // A query storm would produce hundreds or thousands
    expect(
      requestCount,
      `Expected fewer than 50 API requests in 5s, got ${requestCount}. URLs: ${apiRequests.slice(0, 10).join("\n")}`
    ).toBeLessThan(50);
  });

  test("should display summary cards", async ({ authenticatedPage }) => {
    const page = authenticatedPage;

    // Create a check
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Summary ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/summary-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");

    // Verify the new dashboard sections are present
    await expect(page.getByTestId("summary-last-checked")).toBeVisible();
    await expect(page.getByTestId("incidents-card")).toBeVisible();
    await expect(page.getByTestId("response-time-chart-title")).toBeVisible();
    await expect(page.getByTestId("availability-card")).toBeVisible();

    // Verify time range buttons for chart
    await expect(page.getByRole("button", { name: "day" })).toBeVisible();
    await expect(page.getByRole("button", { name: "week" })).toBeVisible();
    await expect(page.getByRole("button", { name: "month" })).toBeVisible();

    // Verify availability table headers (may take longer as it depends on multiple API calls)
    await expect(page.getByTestId("availability-head-time-period")).toBeVisible({
      timeout: 15000,
    });
    await expect(page.getByTestId("availability-head-downtime")).toBeVisible();

    await page.screenshot({
      path: "test-results/screenshots/check-detail-dashboard.png",
      fullPage: true,
    });
  });

  test("Recent Results table shows the region a result ran from, not a dash", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Create a check so a first result lands and populates Recent Results.
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Region Column ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/region-column-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("heading", { name: checkName })).toBeVisible();

    // CreateCheck synchronously inserts a "created" placeholder result row
    // (status: created) in the same transaction as the check itself, before
    // any worker ever claims the job. StatusBadge carries the raw status as
    // data-status (its label is localized — "Pending" — since spec
    // 2026-09-25-02), so that attribute is a stable way to exclude the
    // placeholder. That row structurally has no region (it predates
    // execution), so grabbing `.first()` of all result rows can flakily land
    // on it instead of a real, executed result — wait for a row whose status
    // badge is NOT "created" instead. The real result needs job scheduling +
    // worker claim + an actual HTTP request to example.com + save + the
    // page's poll/refetch to land, so this needs the same order of headroom
    // as the 30s fast-poll window documented above, not the default
    // expect() timeout.
    const executedRow = page
      .locator('[data-testid^="result-row-"]')
      .filter({ hasNot: page.locator('[data-status="created"]') })
      .first();
    await expect(executedRow).toBeVisible({ timeout: 30000 });

    // The Region cell must render the actual region the result ran from, not
    // the "-" placeholder used only for legacy rows with no stored region.
    // Single-worker local/e2e setups register under region "default", which
    // has no configured region-definition system parameter, so it renders
    // via the built-in fallback definition (📍 Default) as an outline Badge.
    const regionCell = executedRow.getByTestId("result-region-cell");
    await expect(regionCell).toBeVisible({ timeout: 30000 });
    await expect(regionCell).not.toHaveText("-");
    await expect(regionCell).toContainText(/default/i);
  });

  test("Response Times chart: region chips filter to a single region's points, cross-filter Recent Results, carry a single ?region= param, and never remount the chart", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const now = Date.now();

    // Mock a multi-region results response: a low-latency "us-1" cluster and
    // a high-latency "eu-1" cluster, interleaved in time — the exact shape
    // that renders as a cross-region sawtooth without the filter. The same
    // handler backs both the chart's window fetch and the Recent Results
    // list fetch (which additionally echoes back whichever `region=` it
    // received), and counts each distinct call style separately so the test
    // can prove the chart itself never re-fetches on a region change.
    let chartFetchCount = 0;
    let listFetchCount = 0;
    await page.route("**/api/v1/orgs/*/results*", (route) => {
      const url = new URL(route.request().url());
      if (!url.pathname.includes("/results")) return route.continue();
      const region = url.searchParams.get("region");
      // Recent Results requests `limit=10` (useResults); the chart's own
      // window fetch (useResultTiers — one request per aggregation tier, whose
      // react-query keys the page's chartWindowResults shares) always requests
      // `limit=1000` and never sends `region` at all — region filtering there
      // is client-side. This handler ignores `periodType`, so every tier gets
      // the same rows back; mergeResultTiers dedups them by uid, so the point
      // counts below are the same as they were before the tier split.
      const isListCall = url.searchParams.get("limit") === "10";
      if (isListCall) {
        listFetchCount++;
      } else {
        chartFetchCount++;
      }

      const chartPoints = [];
      for (let i = 0; i < 8; i++) {
        const ts = now - (16 - i * 2) * 60_000;
        chartPoints.push({
          uid: `us1-${i}`,
          durationMs: 55 + (i % 2) * 5,
          status: "up",
          region: "us-1",
          periodStart: new Date(ts).toISOString(),
          periodType: "raw",
        });
        chartPoints.push({
          uid: `eu1-${i}`,
          durationMs: 650 + (i % 2) * 10,
          status: "up",
          region: "eu-1",
          periodStart: new Date(ts + 30_000).toISOString(),
          periodType: "raw",
        });
      }
      // The Recent Results list (size=10) uses its own small fixed dataset —
      // one row per region — so its expected row counts below stay simple
      // regardless of the chart's denser point cloud. It additionally
      // narrows server-side by whichever region= param it received, matching
      // the real API's filtering behavior.
      const listPoints = [chartPoints[0], chartPoints[1]];
      const data = isListCall
        ? region
          ? listPoints.filter((p) => p.region === region)
          : listPoints
        : chartPoints;
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data,
          pagination: { total: data.length, size: data.length },
        }),
      });
    });

    await page.route("**/api/v1/orgs/*/regions*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            { slug: "us-1", emoji: "🇺🇸", name: "US East" },
            { slug: "eu-1", emoji: "🇪🇺", name: "EU West" },
          ],
          defaultRegions: ["us-1"],
        }),
      })
    );

    await page.route("**/api/v1/orgs/*/incidents*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], pagination: { total: 0, size: 0 } }),
      })
    );

    // Create a check and navigate to its detail page.
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");

    const checkName = `E2E Region Filter ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/region-filter-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");

    // Both region chips render (emoji + name), plus "All regions". "All" is
    // selected by default.
    const filterRow = page.getByTestId("response-time-chart-region-filter");
    await expect(filterRow).toBeVisible({ timeout: 15000 });
    const allChip = filterRow.getByRole("button", { name: "All regions" });
    const usChip = filterRow.getByRole("button", { name: /US East/ });
    const euChip = filterRow.getByRole("button", { name: /EU West/ });
    await expect(allChip).toBeVisible();
    await expect(usChip).toBeVisible();
    await expect(euChip).toBeVisible();

    // Recent Results starts with both rows (its own filter row is visible
    // too, since >1 region is observed).
    const resultsFilter = page.getByTestId("results-region-filter");
    await expect(resultsFilter).toBeVisible();
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(2);

    await expect(page.locator(".recharts-wrapper")).toBeVisible();
    // Count only the per-point data dots — each carries a <title> child. The
    // hover/selected activeDot is a childless <circle> whose nondeterministic
    // presence would otherwise make this total odd (17 vs 16) and the /2
    // assertions below fractional (e.g. expected 8.5). See response-time-chart.tsx.
    const dataDots = page.locator(".recharts-wrapper circle:has(title)");
    const allDotCount = await dataDots.count();

    // Mark the chart's own wrapper DOM node directly (bypassing React) so a
    // remount — which would create a brand-new node — is distinguishable
    // from an in-place re-render, which keeps this expando attribute intact.
    const chartWrapper = page.getByTestId("response-time-chart-wrapper");
    await chartWrapper.evaluate((el) => el.setAttribute("data-e2e-no-remount", "still-here"));
    await page.waitForLoadState("networkidle");
    const chartFetchCountBeforeRegionChange = chartFetchCount;

    // Selecting the US chip narrows the chart AND cross-filters Recent
    // Results (spec 2026-08-13-02), and writes a single ?region=us-1 param —
    // no separate graphRegion/resultsRegion keys.
    await usChip.click();
    await page.waitForURL(/[?&]region=us-1(&|$)/);
    expect(page.url()).not.toContain("graphRegion");
    expect(page.url()).not.toContain("resultsRegion");
    await expect(dataDots).toHaveCount(allDotCount / 2);
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(1);

    // No remount: the wrapper DOM node is the same one marked above, and the
    // chart's own results fetch (query key has no region in it — region
    // filtering is client-side) never re-fired, only the Recent Results list
    // call (which does carry region= server-side) did.
    await expect(chartWrapper).toHaveAttribute("data-e2e-no-remount", "still-here");
    expect(chartFetchCount).toBe(chartFetchCountBeforeRegionChange);
    expect(listFetchCount).toBeGreaterThan(0);

    // Switching to the EU chip updates the URL and keeps a single-region
    // point count (same size class as the US selection, different region),
    // still without remounting the chart.
    await euChip.click();
    await page.waitForURL(/[?&]region=eu-1(&|$)/);
    await expect(dataDots).toHaveCount(allDotCount / 2);
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(1);
    await expect(chartWrapper).toHaveAttribute("data-e2e-no-remount", "still-here");
    expect(chartFetchCount).toBe(chartFetchCountBeforeRegionChange);

    // Back to "All regions" restores every point (chart and Recent Results
    // alike) and clears the param.
    await allChip.click();
    await expect(dataDots).toHaveCount(allDotCount);
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(2);
    expect(page.url()).not.toContain("region=");
    await expect(chartWrapper).toHaveAttribute("data-e2e-no-remount", "still-here");
  });

  test("Response Times chart: single-region check shows no region chips", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const now = Date.now();

    // Mock a single-region results response — the chip row must stay hidden,
    // matching today's behavior (no passive subtitle either).
    await page.route("**/api/v1/orgs/*/results*", (route) => {
      const url = route.request().url();
      if (!url.includes("/results")) return route.continue();
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            {
              uid: "single-region-1",
              durationMs: 42,
              status: "up",
              region: "us-1",
              periodStart: new Date(now - 5 * 60_000).toISOString(),
              periodType: "raw",
            },
          ],
          pagination: { total: 1, size: 1 },
        }),
      });
    });

    await page.route("**/api/v1/orgs/*/incidents*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], pagination: { total: 0, size: 0 } }),
      })
    );

    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");

    const checkName = `E2E Single Region ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/single-region-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.locator(".recharts-wrapper")).toBeVisible({ timeout: 15000 });

    await expect(
      page.getByTestId("response-time-chart-region-filter"),
    ).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "All regions" }),
    ).toHaveCount(0);

    // Single-region checks also show no Recent Results filter chips, no
    // swatch legend (spec 2026-07-05-13, criterion 2). The stats strip is
    // not region-gated any more (spec 2026-10-02-01).
    await expect(page.getByTestId("results-region-filter")).toHaveCount(0);
    await expect(
      page.locator('[data-testid^="response-time-chart-region-swatch-"]'),
    ).toHaveCount(0);
  });

  test("Response Times chart: All-regions view renders one distinct-colored line per region", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const now = Date.now();

    // Mock a two-region results response — a near cluster and a far cluster,
    // interleaved in time, exactly the shape spec 2026-07-05-13 requires one
    // line per region for.
    await page.route("**/api/v1/orgs/*/results*", (route) => {
      const url = route.request().url();
      if (!url.includes("/results")) return route.continue();
      const points = [];
      for (let i = 0; i < 8; i++) {
        const ts = now - (16 - i * 2) * 60_000;
        points.push({
          uid: `us1-${i}`,
          durationMs: 55 + (i % 2) * 5,
          status: "up",
          region: "us-1",
          periodStart: new Date(ts).toISOString(),
          periodType: "raw",
        });
        points.push({
          uid: `eu1-${i}`,
          durationMs: 650 + (i % 2) * 10,
          status: "up",
          region: "eu-1",
          periodStart: new Date(ts + 30_000).toISOString(),
          periodType: "raw",
        });
      }
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: points,
          pagination: { total: points.length, size: points.length },
        }),
      });
    });

    await page.route("**/api/v1/orgs/*/regions*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            { slug: "us-1", emoji: "🇺🇸", name: "US East" },
            { slug: "eu-1", emoji: "🇪🇺", name: "EU West" },
          ],
          defaultRegions: ["us-1"],
        }),
      })
    );

    await page.route("**/api/v1/orgs/*/incidents*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], pagination: { total: 0, size: 0 } }),
      })
    );

    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");

    const checkName = `E2E Multi Series ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/multi-series-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");

    // "All regions" is selected by default: both chips carry a color swatch
    // (they double as the legend), the "All regions" chip does not.
    const filterRow = page.getByTestId("response-time-chart-region-filter");
    await expect(filterRow).toBeVisible({ timeout: 15000 });
    await expect(page.locator(".recharts-wrapper")).toBeVisible();

    const usSwatch = page.getByTestId("response-time-chart-region-swatch-us-1");
    const euSwatch = page.getByTestId("response-time-chart-region-swatch-eu-1");
    await expect(usSwatch).toBeVisible();
    await expect(euSwatch).toBeVisible();
    await expect(
      filterRow
        .getByRole("button", { name: "All regions" })
        .locator('[data-testid^="response-time-chart-region-swatch-"]'),
    ).toHaveCount(0);

    // The two chip swatches carry distinct background colors (--chart-1 vs
    // --chart-2), and the actual chart lines (recharts Area path elements)
    // render with two distinct, non-empty stroke colors — proving one visibly
    // distinct line per region rather than a single merged series.
    const usSwatchColor = await usSwatch.evaluate(
      (el) => getComputedStyle(el).backgroundColor,
    );
    const euSwatchColor = await euSwatch.evaluate(
      (el) => getComputedStyle(el).backgroundColor,
    );
    expect(usSwatchColor).toBeTruthy();
    expect(euSwatchColor).toBeTruthy();
    expect(usSwatchColor).not.toBe(euSwatchColor);

    const areaStrokes = await page
      .locator(".recharts-area-curve")
      .evaluateAll((els) => els.map((el) => el.getAttribute("stroke")));
    const distinctStrokes = new Set(areaStrokes.filter(Boolean));
    expect(areaStrokes.length).toBeGreaterThanOrEqual(2);
    expect(distinctStrokes.size).toBeGreaterThanOrEqual(2);

    // Hovering a dot shows the region (emoji+name) in the tooltip.
    const dots = page.locator(".recharts-wrapper circle");
    await expect(dots.first()).toBeVisible();
    await dots.first().hover({ force: true });
    const tooltipRegion = page.getByTestId("response-time-chart-tooltip-region");
    await expect(tooltipRegion).toBeVisible({ timeout: 5000 });
    await expect(tooltipRegion).toContainText(/US East|EU West/);

    // Clicking a dot still pins a result (dot-click resolution works in
    // multi-series mode via the per-region dataKey, not a stale shared index).
    await dots.first().click({ force: true });
    await expect(page.getByTestId("pinned-result-box")).toBeVisible({
      timeout: 5000,
    });
  });

  test("Response Times chart: a down result stays visible via a red gradient stop and an always-on dot above the density threshold", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const now = Date.now();
    const downUid = "eu1-down-result";

    // Mock a dense two-region dataset (90 points/region = 180 total, above
    // the 150-point dots-density threshold) with a single down result buried
    // in the middle of the eu-1 series — the exact "outage invisible in a
    // dense Day view" scenario from the spec.
    const pointsPerRegion = 90;
    const intervalMs = 10 * 60_000;
    const downIndex = 45;
    await page.route("**/api/v1/orgs/*/results*", (route) => {
      const url = route.request().url();
      if (!url.includes("/results")) return route.continue();
      const points: Record<string, unknown>[] = [];
      for (let i = 0; i < pointsPerRegion; i++) {
        const ts = now - (pointsPerRegion - i) * intervalMs;
        points.push({
          uid: `us1-${i}`,
          durationMs: 55 + (i % 3) * 5,
          status: "up",
          region: "us-1",
          periodStart: new Date(ts).toISOString(),
          periodType: "raw",
        });
        const isDown = i === downIndex;
        points.push({
          uid: isDown ? downUid : `eu1-${i}`,
          durationMs: isDown ? 5000 : 650 + (i % 3) * 10,
          status: isDown ? "down" : "up",
          region: "eu-1",
          periodStart: new Date(ts + 30_000).toISOString(),
          periodType: "raw",
        });
      }
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: points,
          pagination: { total: points.length, size: points.length },
        }),
      });
    });

    await page.route("**/api/v1/orgs/*/regions*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            { slug: "us-1", emoji: "🇺🇸", name: "US East" },
            { slug: "eu-1", emoji: "🇪🇺", name: "EU West" },
          ],
          defaultRegions: ["us-1"],
        }),
      })
    );

    await page.route(`**/api/v1/orgs/*/checks/*/results/${downUid}`, (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          uid: downUid,
          durationMs: 5000,
          status: "down",
          region: "eu-1",
          periodStart: new Date(now - (pointsPerRegion - downIndex) * intervalMs).toISOString(),
          periodType: "raw",
        }),
      })
    );

    await page.route("**/api/v1/orgs/*/incidents*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], pagination: { total: 0, size: 0 } }),
      })
    );

    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");

    const checkName = `E2E Dense Down Dot ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/dense-down-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.locator(".recharts-wrapper")).toBeVisible({ timeout: 15000 });

    // (a) The failing region's own gradient def carries a red (COLOR_DOWN)
    // stop; the healthy region's gradient does not.
    const COLOR_DOWN = "hsl(0, 72%, 51%)";
    const euStopColors = await page
      .locator("#rt-region-eu-1 stop")
      .evaluateAll((els) => els.map((el) => el.getAttribute("stop-color")));
    const usStopColors = await page
      .locator("#rt-region-us-1 stop")
      .evaluateAll((els) => els.map((el) => el.getAttribute("stop-color")));
    expect(euStopColors).toContain(COLOR_DOWN);
    expect(usStopColors).not.toContain(COLOR_DOWN);

    // (b) Despite 180 total points (above the 150-point dots-density
    // threshold), exactly the one down result renders a real per-point dot —
    // every other point renders as an invisible <g/>. Scope to
    // `.recharts-area-dots` (the persistent per-point dot layer) rather than
    // every `circle` in the chart: recharts also renders a transient
    // `.recharts-active-dot` wherever the mouse last happened to hover
    // (including leftover pointer position from prior test steps), which is
    // unrelated to the density-threshold behavior under test.
    const persistentDots = page.locator(".recharts-wrapper .recharts-area-dots circle");
    await expect(persistentDots).toHaveCount(1);
    await expect(persistentDots.first()).toHaveAttribute("fill", COLOR_DOWN);

    // (c) The down dot is clickable and pins its result.
    await persistentDots.first().hover({ force: true });
    await persistentDots.first().click({ force: true });
    await expect(page.getByTestId("pinned-result-box")).toBeVisible({
      timeout: 5000,
    });
    // The down result itself, not the healthy region's point next to it.
    await expect(page).toHaveURL(new RegExp(`graphSelected=${downUid}`));
  });

  test("Recent Results: region filter narrows the list server-side, cross-filters the chart, and a row badge click selects that region", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const now = Date.now();
    const requestedRegionParams: (string | null)[] = [];
    const longFailureReason =
      "HTTP 503: upstream refused the connection after three retries while reading the health endpoint response headers";

    // Mock a two-region results response for both the chart window (used to
    // derive the observed-region set) and the Recent Results list itself —
    // the list mock echoes back whatever `region=` it received so the test
    // can assert the param actually reached the API.
    await page.route("**/api/v1/orgs/*/results*", (route) => {
      const url = new URL(route.request().url());
      if (!url.pathname.includes("/results")) return route.continue();
      requestedRegionParams.push(url.searchParams.get("region"));

      const region = url.searchParams.get("region");
      const allPoints = [
        {
          uid: "us1-result",
          durationMs: 55,
          status: "up",
          region: "us-1",
          periodStart: new Date(now - 5 * 60_000).toISOString(),
          periodType: "raw",
        },
        {
          uid: "eu1-result",
          durationMs: 650,
          status: "down",
          region: "eu-1",
          periodStart: new Date(now - 3 * 60_000).toISOString(),
          periodType: "raw",
          failureReason: longFailureReason,
        },
      ];
      const filtered = region
        ? allPoints.filter((p) => p.region === region)
        : allPoints;
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: filtered,
          pagination: { total: filtered.length, size: filtered.length },
        }),
      });
    });

    await page.route("**/api/v1/orgs/*/regions*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            { slug: "us-1", emoji: "🇺🇸", name: "US East" },
            { slug: "eu-1", emoji: "🇪🇺", name: "EU West" },
          ],
          defaultRegions: ["us-1"],
        }),
      })
    );

    await page.route("**/api/v1/orgs/*/incidents*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], pagination: { total: 0, size: 0 } }),
      })
    );

    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");

    const checkName = `E2E Results Filter ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/results-filter-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");

    const resultsFilter = page.getByTestId("results-region-filter");
    await expect(resultsFilter).toBeVisible({ timeout: 15000 });

    // Both rows visible under "All" (no region= param sent).
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(2);

    // The failed row shows the last Failure reason column: the header, a
    // truncated max-width span, and the full text inside the hover tooltip.
    await expect(
      page.getByRole("columnheader", { name: "Failure reason" }),
    ).toBeVisible();
    const failureCell = page.getByTestId("result-failure-reason-eu1-result");
    await expect(failureCell).toContainText(longFailureReason);
    const failureTrigger = failureCell.locator("span[tabindex='0']");
    await expect(failureTrigger).toHaveClass(/max-w-\[280px\]/);
    await expect(failureTrigger).toHaveClass(/truncate/);
    await failureTrigger.hover();
    const failureTooltip = page.getByRole("tooltip");
    await expect(failureTooltip).toBeVisible();
    await expect(failureTooltip).toContainText(longFailureReason);
    // Dismiss the tooltip before continuing to interact with the filters.
    await page.mouse.move(0, 0);

    // The chart observes the same two regions (its own fetch is unfiltered —
    // region isn't part of the chart's query params), so its chip row shows
    // too and starts at 2 points (one per region).
    const chartDataDots = page.locator(".recharts-wrapper circle:has(title)");
    await expect(page.getByTestId("response-time-chart-region-filter")).toBeVisible();
    await expect(chartDataDots).toHaveCount(2);

    // Selecting the US chip narrows the list to one row, cross-filters the
    // chart to that region's single point too, and writes a single
    // ?region=us-1 param (no separate graphRegion/resultsRegion keys).
    //
    // It is an in-page refinement, so it keeps the scroll position: the router
    // used to scroll back to the top on each click.
    await resultsFilter.scrollIntoViewIfNeeded();
    const scrollBefore = await page.evaluate(() => window.scrollY);
    expect(scrollBefore).toBeGreaterThan(100);
    await resultsFilter.getByRole("button", { name: /US East/ }).click();
    await page.waitForURL(/[?&]region=us-1(&|$)/);
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(1);
    await expect(chartDataDots).toHaveCount(1);
    // One result row less may clamp the scroll a little, never back to the top.
    expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(scrollBefore - 100);
    expect(page.url()).not.toContain("graphRegion");
    expect(page.url()).not.toContain("resultsRegion");

    // The narrowed request actually carried region=us-1 to the API.
    expect(requestedRegionParams).toContain("us-1");

    // Back to "All" restores both rows (and the chart's two points) and
    // clears the param.
    await resultsFilter.getByRole("button", { name: "All" }).click();
    await page.waitForURL((url) => !url.search.includes("region="));
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(2);
    await expect(chartDataDots).toHaveCount(2);

    // Clicking a row's own region Badge selects that region too.
    const euRow = page.locator('[data-testid^="result-row-"]').filter({
      has: page.locator('[data-region="eu-1"]'),
    });
    await euRow.getByTestId(/result-region-badge-/).click();
    await page.waitForURL(/[?&]region=eu-1(&|$)/);
    await expect(page.locator('[data-testid^="result-row-"]')).toHaveCount(1);
    // The badge click must not also trigger the row's own navigate-to-detail
    // onClick (stopPropagation) — still on the check detail page, not a
    // result detail page.
    expect(page.url()).not.toContain("/results/");
  });

  test("Recent Results: duration stats strip shows exact values over raw windows and ~-prefixed values when rollup rows are present", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const now = Date.now();

    // Chart-window results (raw only, hour graphPeriod default: "day" tier is
    // raw+hour so use graphPeriod=hour to guarantee an all-raw window) feed
    // both the chart and the shared stats computation.
    await page.route("**/api/v1/orgs/*/results*", (route) => {
      const url = new URL(route.request().url());
      if (!url.pathname.includes("/results")) return route.continue();
      const periodTypeParam = url.searchParams.get("periodType") ?? "";
      const region = url.searchParams.get("region");

      // Raw-only points: durations 40, 60, 80, 100 for us-1 (min 40, max 100,
      // avg 70, p95 = 4th of 4 sorted -> 100 by the same nearest-rank method
      // the aggregator uses: index = floor(4*0.95) = 3 -> last element).
      const rawPoints = [40, 60, 80, 100].map((d, i) => ({
        uid: `us1-raw-${i}`,
        durationMs: d,
        status: "up",
        region: "us-1",
        periodStart: new Date(now - (10 - i) * 60_000).toISOString(),
        periodType: "raw",
      }));

      if (!periodTypeParam.includes("hour") && !periodTypeParam.includes("day")) {
        // Recent Results list call (no periodType filter) — used for the
        // table itself, independent of the stats computation.
        const filtered = region
          ? rawPoints.filter((p) => p.region === region)
          : rawPoints;
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            data: filtered,
            pagination: { total: filtered.length, size: filtered.length },
          }),
        });
      }

      // Chart-window call (periodType includes hour/day): raw points plus one
      // rollup ("hour") row lacking durationAvgMs entirely, to exercise the
      // durationMs fallback path for the weighted avg.
      const rollupRow = {
        uid: "us1-rollup-1",
        durationMs: 200, // plotted value, used as the avg/p95 fallback
        durationMinMs: 150,
        durationMaxMs: 250,
        totalChecks: 5,
        status: "up",
        region: "us-1",
        periodStart: new Date(now - 3600_000).toISOString(),
        periodType: "hour",
      };
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [...rawPoints, rollupRow],
          pagination: { total: rawPoints.length + 1, size: rawPoints.length + 1 },
        }),
      });
    });

    await page.route("**/api/v1/orgs/*/regions*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [{ slug: "us-1", emoji: "🇺🇸", name: "US East" }],
          defaultRegions: ["us-1"],
        }),
      })
    );

    await page.route("**/api/v1/orgs/*/incidents*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [], pagination: { total: 0, size: 0 } }),
      })
    );

    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");

    const checkName = `E2E Stats Strip ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/stats-strip-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");

    // No region observed yet in the mock's single-region set means the
    // Recent Results header shows no filter row (only >1 region shows it) —
    // this test drives the strip via the URL directly instead, since a
    // single-region "select region" affordance isn't the point under test.
    await page.goto(`${page.url().split("?")[0]}?region=us-1&graphPeriod=week`);
    await page.waitForLoadState("networkidle");

    const stats = page.getByTestId("results-duration-stats");
    await expect(stats).toBeVisible({ timeout: 15000 });

    // Rollup row present in the window -> avg, p95 and the median are ~-prefixed
    // estimates; min/max stay exact (min-of-mins/max-of-maxes: raw min 40 vs
    // rollup min 150 -> 40; raw max 100 vs rollup max 250 -> 250).
    await expect(stats).toContainText("40ms");
    await expect(stats).toContainText("250ms");
    for (const key of ["avg", "p95", "p50"]) {
      await expect(page.getByTestId(`results-duration-stat-${key}`)).toContainText("~");
    }
    for (const key of ["min", "max"]) {
      await expect(page.getByTestId(`results-duration-stat-${key}`)).not.toContainText("~");
    }
    // Sample count sums raw rows (1 each) + the rollup's totalChecks: 4 + 5 = 9.
    await expect(stats).toContainText("9");
    // Window label reflects the current graphPeriod (week -> "Last week").
    await expect(stats).toContainText(/last week/i);
    // The mock serves the same data for the previous window, so the average is
    // unchanged: the trend renders "flat", not a signed percentage.
    await expect(page.getByTestId("results-duration-trend")).toHaveAttribute(
      "data-direction",
      "flat",
    );
    await expect(page.getByTestId("results-duration-stats-scope")).toContainText(
      /US East/,
    );

    // "All regions" (no ?region=) shows the strip too, scoped explicitly, and
    // it sits inside the chart card.
    await page.goto(`${page.url().split("?")[0]}?graphPeriod=week`);
    await page.waitForLoadState("networkidle");
    await expect(stats).toBeVisible({ timeout: 15000 });
    await expect(page.getByTestId("results-duration-stats-scope")).toContainText(
      /across 1 region/i,
    );
    await expect(stats).toContainText("40ms");
  });

  for (const { name, previousMs, direction, text, color } of [
    { name: "up", previousMs: 50, direction: "up", text: "+100%", color: "text-red-500" },
    { name: "down", previousMs: 200, direction: "down", text: "-50%", color: "text-green-500" },
  ]) {
    test(`Recent Results: avg trend renders ${name} (sign and colour) when the previous window differs`, async ({
      authenticatedPage,
    }) => {
      const page = authenticatedPage;
      const now = Date.now();

      // Current window (no periodEndBefore): avg 100ms. Previous window (the
      // zoom-shaped query carrying periodEndBefore): avg `previousMs`.
      await page.route("**/api/v1/orgs/*/results*", (route) => {
        const url = new URL(route.request().url());
        const isPrevious = url.searchParams.has("periodEndBefore");
        const periodType = url.searchParams.get("periodType") ?? "";
        const isChartRollup = periodType.includes("hour");
        const duration = isPrevious ? previousMs : 100;
        const rows = isChartRollup
          ? [0, 1, 2, 3].map((i) => ({
              uid: `${isPrevious ? "prev" : "cur"}-${i}`,
              durationMs: duration,
              durationMinMs: duration,
              durationMaxMs: duration,
              totalChecks: 10,
              status: "up",
              region: "us-1",
              periodStart: new Date(now - (isPrevious ? 8 * 86_400_000 : 3600_000) - i * 60_000).toISOString(),
              periodType: "hour",
            }))
          : !isPrevious
            ? // Recent Results list / chart raw seam: a few current raw rows.
              [0, 1].map((i) => ({
                uid: `list-${i}`,
                durationMs: 100,
                status: "up",
                region: "us-1",
                periodStart: new Date(now - (i + 1) * 60_000).toISOString(),
                periodType: "raw",
              }))
            : [];
        return route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            data: rows,
            pagination: { total: rows.length, size: rows.length },
          }),
        });
      });

      await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
      await page.waitForURL(/\/checks/);
      await page.waitForLoadState("networkidle");
      await page.getByTestId("new-check-button").click();
      await page.waitForURL(/\/checks\/new/);
      await page.waitForLoadState("networkidle");
      await page.getByTestId("check-name-input").fill(`E2E Trend ${name} ${Date.now()}`);
      await page.getByTestId("check-url-input").fill("https://example.com/trend-test");
      await page.getByTestId("check-submit-button").click();
      await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
      await page.waitForLoadState("networkidle");

      await page.goto(`${page.url().split("?")[0]}?graphPeriod=week`);
      await page.waitForLoadState("networkidle");

      const trend = page.getByTestId("results-duration-trend");
      await expect(trend).toBeVisible({ timeout: 15000 });
      await expect(trend).toHaveAttribute("data-direction", direction);
      await expect(trend).toContainText(text);
      await expect(trend).toHaveClass(new RegExp(color));
    });
  }

  test("header: Edit and Disable stay inline, everything else lives behind the ⋯ menu (desktop and mobile)", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Create a check so we have a detail page to visit. Use a deliberately long
    // name so we exercise title truncation at narrow widths.
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Overflow ${Date.now()} ${"Very Long Check Name ".repeat(4)}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/overflow-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("heading", { name: checkName })).toBeVisible();

    // ---- Desktop (>= md): Edit and Disable carry their labels, the rest is
    // hidden until the ⋯ menu opens. There is no Refresh anywhere. ----
    await page.setViewportSize({ width: 1280, height: 800 });

    const moreActions = page.getByRole("button", { name: "More actions" });
    await expect(moreActions).toBeVisible();
    await expect(page.getByTestId("check-edit-label")).toBeVisible();
    await expect(page.getByTestId("check-toggle-enabled-label")).toBeVisible();
    await expect(page.getByRole("button", { name: "Clone" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Badges" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Delete" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Refresh" })).toHaveCount(0);

    await moreActions.click();
    await expect(page.getByRole("menuitem", { name: "Clone" })).toBeVisible();
    await expect(
      page.getByRole("menuitem", { name: "Publish on a status page" }),
    ).toBeVisible();
    // Badges is an asChild <Link> pointing at this check's own badge builder
    // (spec 2026-09-16-08) — no search param, the check is in the path.
    await expect(page.getByRole("menuitem", { name: "Badges" })).toHaveAttribute(
      "href",
      /\/orgs\/test\/checks\/[^/]+\/badges$/,
    );
    await expect(page.getByRole("menuitem", { name: "Copy check link" })).toBeVisible();
    await expect(page.getByRole("menuitem", { name: "HTTP check docs" })).toBeVisible();
    const deleteItem = page.getByRole("menuitem", { name: "Delete check" });
    await expect(deleteItem).toBeVisible();
    await expect(deleteItem).toHaveClass(/text-destructive/);
    await page.keyboard.press("Escape");
    await expect(deleteItem).toBeHidden();

    // ---- Mobile (< md): Edit and ⋯ stay visible, icon-only; the breadcrumb
    // link back to the list is the "Back to checks" handle. ----
    await page.setViewportSize({ width: 390, height: 812 });

    await expect(moreActions).toBeVisible();
    await expect(page.getByTestId("check-edit-button")).toBeVisible();
    await expect(page.getByTestId("check-edit-label")).toBeHidden();
    await expect(page.getByTestId("check-toggle-enabled-label")).toBeHidden();

    // The header must not overflow horizontally even with a long check name.
    const hasOverflow = await page.evaluate(
      () =>
        document.documentElement.scrollWidth >
        document.documentElement.clientWidth + 1,
    );
    expect(hasOverflow).toBe(false);

    await page.screenshot({
      path: "test-results/screenshots/check-detail-actions-mobile.png",
      fullPage: true,
    });

    // Delete opens the confirm dialog; cancelling keeps the check.
    await moreActions.click();
    await page.getByRole("menuitem", { name: "Delete check" }).click();
    await expect(page.getByTestId("delete-check-dialog-title")).toHaveText(
      "Delete Check",
    );
    await page.getByRole("alertdialog").getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByRole("alertdialog")).toBeHidden();
    await expect(page.getByRole("heading", { name: checkName })).toBeVisible();

    // The top-bar breadcrumb link navigates back to the checks list.
    const back = page.locator("header").first().getByRole("link", { name: "Checks" });
    await expect(back).toBeVisible();
    await back.click();
    await page.waitForURL(/\/orgs\/test\/checks\/?(\?.*)?$/);
  });

  test("header puts the title and the actions on one row (no horizontal overflow)", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Create a deliberately long-named check — the worst case for header layout.
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Stacked ${Date.now()} ${"Very Long Check Name ".repeat(4)}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/stacked-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("heading", { name: checkName })).toBeVisible();

    await page.setViewportSize({ width: 1280, height: 800 });

    // The top-bar breadcrumb link, the toggle and Edit are all there.
    await expect(
      page.locator("header").first().getByRole("link", { name: "Checks" }),
    ).toBeVisible();
    await expect(page.getByTestId("check-edit-label")).toBeVisible();
    await expect(
      page.getByRole("button", { name: /Disable|Enable/ }),
    ).toBeVisible();

    // The actions sit NEXT to the title, not below it: the Edit button's top
    // edge is above the title's bottom edge.
    const titleBox = await page
      .getByRole("heading", { name: checkName })
      .boundingBox();
    const editBox = await page.getByTestId("check-edit-button").boundingBox();
    expect(titleBox).not.toBeNull();
    expect(editBox).not.toBeNull();
    expect(editBox!.y).toBeLessThan(titleBox!.y + titleBox!.height);

    // The header itself does not overflow horizontally. Scope the check to the
    // header element — unrelated page content must not flake this assertion.
    const headerOverflow = await page
      .getByTestId("check-detail-header")
      .evaluate((el) => el.scrollWidth > el.clientWidth + 1);
    expect(headerOverflow).toBe(false);
  });

  test("header opens with the check type's icon tile, left of the title, desktop and mobile", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.goto("orgs/test/checks/new?checkType=ssh");
    await page.getByTestId("check-name-input").fill(`E2E Icon ${Date.now()}`);
    await page.getByTestId("check-host-input").fill("ssh.example.com");
    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });

    const header = page.getByTestId("check-detail-header");
    const tile = header.getByTestId("check-type-tile");
    const title = header.getByTestId("check-detail-title");

    for (const viewport of [
      { width: 1280, height: 800 },
      { width: 360, height: 740 },
    ]) {
      await page.setViewportSize(viewport);
      await expect(tile).toBeVisible();
      await expect(tile).toHaveAttribute("data-check-type", "ssh");
      // Exactly one glyph for the type: the tile's, not a second in the badge.
      await expect(header.locator("svg.lucide-square-terminal")).toHaveCount(1);

      const tileBox = (await tile.boundingBox())!;
      const titleBox = (await title.boundingBox())!;
      expect(tileBox.x + tileBox.width).toBeLessThanOrEqual(titleBox.x);
      expect(titleBox.y).toBeLessThan(tileBox.y + tileBox.height);
      expect(
        await header.evaluate((el) => el.scrollWidth > el.clientWidth + 1),
      ).toBe(false);
    }
  });

  test("disabling a check shows a Disabled pill in the header and toggling restores the status", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Create an enabled HTTP check and land on its detail page.
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Detail Dot ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/detail-dot");
    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("heading", { name: checkName })).toBeVisible();

    const header = page.getByTestId("check-detail-header");

    // Enabled by default: no "Disabled" pill and no status dot in the header.
    await expect(header.getByTestId("check-disabled-badge")).toHaveCount(0);
    await expect(header.getByTestId("check-status-dot")).toHaveCount(0);

    // Disable from the header toggle: the pill replaces the status badge.
    await page.getByRole("button", { name: /Disable|Enable/ }).click();
    await expect(page.getByRole("button", { name: /Enable/ })).toBeVisible();
    await expect(header.getByTestId("check-disabled-badge")).toBeVisible();

    await page.screenshot({
      path: "test-results/screenshots/check-detail-disabled-dot.png",
      fullPage: true,
    });

    // Re-enable: the pill goes away live, no reload. With the in-page
    // breadcrumb gone the header actions sit under the top-right toast stack,
    // so dispatch the click instead of hitting the toast's pointer area.
    await page.getByRole("button", { name: /Enable/ }).dispatchEvent("click");
    await expect(page.getByRole("button", { name: /Disable/ })).toBeVisible();
    await expect(header.getByTestId("check-disabled-badge")).toHaveCount(0);
  });

  test("header meta line shows target link, interval and last check; a never-run check shows the pending badge and no Checked item", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: "test", email: "test@test.com", password: "test" },
    });
    const token = (await resp.json()).accessToken;
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        type: "http",
        name: `E2E Meta ${Date.now()}`,
        config: { url: "https://example.com/meta" },
        period: "00:01:00",
      },
    });
    expect(created.status()).toBe(201);
    const check = await created.json();

    await page.setViewportSize({ width: 1280, height: 800 });

    // Negative case first: strip lastResult from the check payload so the page
    // is deterministically in the pending-first-run state.
    await page.route(
      new RegExp(`/api/v1/orgs/test/checks/${check.uid}(\\?.*)?$`),
      async (route) => {
        const upstream = await route.fetch();
        const body = await upstream.json();
        delete body.lastResult;
        delete body.lastResultAt;
        await route.fulfill({ response: upstream, json: body });
      },
    );
    await page.goto(`orgs/test/checks/${check.uid}`);
    await page.waitForLoadState("networkidle");
    const meta = page.getByTestId("check-detail-meta");
    await expect(page.getByTestId("check-pending-first-run")).toBeVisible();
    await expect(meta.getByTestId("check-meta-last-check")).toHaveCount(0);
    await expect(meta).not.toContainText(/Checked/);
    await page.unroute(new RegExp(`/api/v1/orgs/test/checks/${check.uid}(\\?.*)?$`));

    // Positive case: the real check gets a result within a few seconds.
    await page.goto(`orgs/test/checks/${check.uid}`);
    const target = meta.getByRole("link", { name: /example\.com\/meta/ });
    await expect(target).toHaveAttribute("href", "https://example.com/meta");
    await expect(meta.getByTestId("check-meta-interval")).toHaveText("Every 1m");
    await expect(meta.getByTestId("check-meta-last-check")).toContainText(
      /Checked/,
      { timeout: 60000 },
    );
    // The slug chip uses a Lucide icon, not the link emoji.
    await expect(page.getByTestId("check-detail-header")).not.toContainText("🔗");
  });

  test("Copy check link writes the check URL to the clipboard and toasts", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
    const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: "test", email: "test@test.com", password: "test" },
    });
    const token = (await resp.json()).accessToken;
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        type: "http",
        name: `E2E CopyLink ${Date.now()}`,
        config: { url: "https://example.com/copy" },
        period: "00:05:00",
      },
    });
    expect(created.status()).toBe(201);
    const check = await created.json();

    await page.goto(`orgs/test/checks/${check.uid}`);
    await page.waitForLoadState("networkidle");
    await page.getByRole("button", { name: "More actions" }).click();
    await page.getByRole("menuitem", { name: "Copy check link" }).click();

    await expect(page.locator("[data-sonner-toaster]")).toContainText(
      "Check link copied",
    );
    const copied = await page.evaluate(() => navigator.clipboard.readText());
    expect(copied).toMatch(
      new RegExp(`/orgs/test/checks/(${check.slug}|${check.uid})$`),
    );
  });

  test("direct URL navigation with graphFull=true activates the chart's full-range toggle", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    // Create a check so we have a detail page to visit.
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.waitForLoadState("networkidle");

    const checkName = `E2E Graph Full ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/graph-full-test");
    await page.getByTestId("check-submit-button").click();

    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await page.waitForLoadState("networkidle");
    await expect(page.getByRole("heading", { name: checkName })).toBeVisible();

    // Regression test for the validateSearch boolean-coercion bug: TanStack
    // Router already parses "?graphFull=true" into a native boolean before
    // validateSearch runs, so a bare `=== "true"` string comparison there
    // always evaluated to false and silently dropped the filter. This only
    // reproduces via a real URL round-trip (in-app clicks build the search
    // object directly), so navigate with page.goto rather than driving the
    // toggle through the UI.
    await page.goto(`${page.url().split("?")[0]}?graphFull=true`);
    await page.waitForLoadState("networkidle");

    await expect(
      page.getByTestId("response-time-chart-full-range-toggle")
    ).toHaveAttribute("data-state", "checked");
  });

  test("renders a single breadcrumb: the top bar one, no in-page duplicate", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await page.waitForLoadState("networkidle");
    await page.getByTestId("new-check-button").click();
    await page.waitForURL(/\/checks\/new/);
    await page.getByTestId("check-name-input").fill(`E2E Breadcrumb ${Date.now()}`);
    await page.getByTestId("check-url-input").fill("https://example.com/breadcrumb");
    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await expect(page.getByTestId("check-detail-header")).toBeVisible();

    // The in-page breadcrumb (a <nav>) and its back link are gone. The top-bar
    // breadcrumb is plain spans, so no breadcrumb <nav> remains in the page.
    await expect(page.getByRole("navigation", { name: /breadcrumb/i })).toHaveCount(0);
    await expect(page.getByTestId("check-detail-back")).toHaveCount(0);

    // Positive control: the top-bar breadcrumb still links back to the list.
    const topBar = page.locator("header").first();
    await topBar.getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/orgs\/[^/]+\/checks$/);
  });
});
