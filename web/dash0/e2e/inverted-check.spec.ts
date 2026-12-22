import { test, expect, mockSloCoverage, uniqueStamp, type Page } from "./fixtures";

// Issue #1732: result inversion — a check whose meaning is flipped (succeeding
// reports down, failing reports up). Covers the dashboard's three badge
// surfaces (checks list, split-view preview, detail header) against a mocked
// API — a real inverted episode needs nothing visual beyond the flag itself,
// so the badge's reading of `check.inverted` is what is under test — plus a
// real create/edit roundtrip proving the form sends `inverted` and it
// persists. Badges are mocked-API tests modeled on degraded-detection.spec.ts;
// the roundtrip follows check-edit-period-persistence.spec.ts.

const ORG = "test";

interface MockCheck {
  uid: string;
  name: string;
  inverted: boolean;
}

interface CheckLike {
  uid: string;
  name: string;
  inverted?: boolean;
}

function checkJson(check: CheckLike) {
  return {
    uid: check.uid,
    name: check.name,
    slug: check.uid,
    type: "http",
    enabled: true,
    status: "up",
    period: "00:01:00",
    config: { url: `https://example.com/${check.uid}` },
    degradedEnabled: true,
    inverted: check.inverted ?? false,
  };
}

/**
 * Mocks the endpoints the checks LIST page reads. Modeled on
 * checks-index-status-type-filters.spec.ts.
 */
async function mockChecksIndex(page: Page, checks: MockCheck[]): Promise<void> {
  await page.route("**/api/v1/orgs/*/check-groups*", (route) => {
    const url = route.request().url();
    if (!url.includes("/check-groups")) return route.continue();
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [] }),
    });
  });

  await page.route("**/api/v1/orgs/*/checks*", (route) => {
    const url = route.request().url();
    if (!url.includes("/checks") || url.includes("/check-groups") || url.includes("/check-types")) {
      return route.continue();
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: checks.map((c) => ({
          ...checkJson(c),
          lastResult: { status: "up", durationMs: 42 },
        })),
        pagination: { total: checks.length },
      }),
    });
  });

  await page.route("**/api/v1/orgs/*/checks/stats*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ total: checks.length, enabled: checks.length, disabled: 0, byStatus: {}, down: 0 }),
    }),
  );

  await page.route("**/api/v1/orgs/*/check-types*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: [{ type: "http", description: "http", labels: [], enabled: true }],
      }),
    }),
  );

  await page.route("**/api/v1/orgs/*/escalation-policies*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [] }),
    }),
  );
}

/**
 * Mocks one check's detail page (edit form initial data, preview pane) plus its
 * (empty) incidents. Modeled on degraded-detection.spec.ts.
 */
async function mockCheckDetail(page: Page, check: MockCheck): Promise<void> {
  await page.route(`**/api/v1/orgs/*/checks/${check.uid}*`, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(checkJson(check)),
    }),
  );

  await page.route("**/api/v1/orgs/*/incidents*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [], pagination: { total: 0 } }),
    }),
  );

  await page.route("**/api/v1/orgs/*/results*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [], pagination: { total: 0 } }),
    }),
  );

  await mockSloCoverage(page);
}

test.describe("Inverted check — badge surfaces (mocked API)", () => {
  test("the checks list shows the Inverted badge on an inverted check and not on a normal one", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    // The normal check is the negative control: a badge rendered
    // unconditionally would fail here instead of passing both ways.
    const checks: MockCheck[] = [
      { uid: "e2e-inverted-on", name: "Inverted On Check", inverted: true },
      { uid: "e2e-inverted-off", name: "Inverted Off Check", inverted: false },
    ];

    await mockChecksIndex(page, checks);
    await page.goto(`orgs/${ORG}/checks`);
    await page.waitForLoadState("networkidle");

    const onRow = page.locator(`[data-testid="check-row"]:has([data-check-name="${checks[0].name}"])`);
    // The row renders one badge per responsive layout (mobile + desktop); only
    // the one matching the viewport is visible.
    await expect(onRow.locator('[data-testid="check-inverted-badge"]:visible')).toBeVisible();

    const offRow = page.locator(`[data-testid="check-row"]:has([data-check-name="${checks[1].name}"])`);
    await expect(offRow.getByTestId("check-inverted-badge")).toHaveCount(0);
  });

  test("the split-view preview shows the Inverted badge", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const check: MockCheck = { uid: "e2e-inverted-split", name: "Inverted Split Check", inverted: true };

    await mockChecksIndex(page, [check]);
    await mockCheckDetail(page, check);
    await page.goto(`orgs/${ORG}/checks?view=split&preview=${check.uid}`);
    await page.waitForLoadState("networkidle");

    await expect(page.getByTestId("check-preview")).toBeVisible();
    await expect(page.getByTestId("check-preview").getByTestId("check-inverted-badge")).toBeVisible();
  });

  test("the detail header shows the Inverted badge", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const check: MockCheck = { uid: "e2e-inverted-detail", name: "Inverted Detail Check", inverted: true };

    await mockChecksIndex(page, [check]);
    await mockCheckDetail(page, check);
    await page.goto(`orgs/${ORG}/checks/${check.uid}`);
    await page.waitForLoadState("networkidle");

    await expect(page.getByTestId("check-detail-header").getByTestId("check-inverted-badge")).toBeVisible();
  });
});

test.describe("Inverted check — create/edit roundtrip (real server)", () => {
  test("create sends inverted:false by default; toggling it in ?section=inverted persists", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    let createBody: Record<string, unknown> | undefined;
    await page.route("**/api/v1/orgs/*/checks", async (route) => {
      if (route.request().method() === "POST") {
        createBody = route.request().postDataJSON() as Record<string, unknown>;
      }
      return route.continue();
    });

    // Open the create form deep-linked to the inverted section. The switch
    // starts off — the form default.
    await page.goto("orgs/test/checks/new?checkType=http&section=inverted");
    await expect(page.getByTestId("section-inverted-trigger")).toHaveAttribute("data-state", "open");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Inverted ${uniqueStamp()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page.getByTestId("check-url-input").fill("https://example.com/inverted-roundtrip");
    await expect(page.getByTestId("inverted-switch")).not.toBeChecked();

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    await expect(page.getByTestId("check-detail-header").getByTestId("check-inverted-badge")).toHaveCount(0);

    // Create default: a boolean has no "unset" spelling, so false is SENT.
    expect(createBody).toBeDefined();
    expect(createBody?.inverted).toBe(false);

    // Edit via the ?section=inverted deep link and flip the switch.
    await page.goto(page.url().replace(/\?.*$/, "") + "/edit?section=inverted");
    await expect(page.getByTestId("section-inverted-trigger")).toHaveAttribute("data-state", "open");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    let patchBody: Record<string, unknown> | undefined;
    await page.route("**/api/v1/orgs/*/checks/*", (route) => {
      if (route.request().method() === "PATCH") {
        patchBody = route.request().postDataJSON() as Record<string, unknown>;
      }
      return route.continue();
    });

    await page.getByTestId("inverted-switch").click();
    await expect(page.getByTestId("inverted-switch")).toBeChecked();
    await page.getByTestId("check-submit-button").click();

    // Save navigates back to the detail page, where the badge now shows.
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(\?.*)?$/, {
      timeout: 10000,
    });
    await expect(page.getByTestId("check-detail-header").getByTestId("check-inverted-badge")).toBeVisible();

    expect(patchBody).toBeDefined();
    expect(patchBody?.inverted).toBe(true);

    // Readback: a fresh edit page loads the persisted flag — the switch starts
    // on and the section auto-opens because the value is non-default.
    await page.goto(page.url().replace(/\?.*$/, "") + "/edit?section=inverted");
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("check-name-input")).toBeVisible();
    await expect(page.getByTestId("inverted-switch")).toBeChecked();
  });
});
