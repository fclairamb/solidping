import { test, expect, getAuthToken, API_BASE, type Page } from "./fixtures";

// Spec 2026-12-01-03: a maintenance window is published on chosen status pages
// ("Publish on status pages" multi-select + "Notify subscribers" switch), and
// each page has two maintenance horizons (days ahead / days back).
//
// Runs against the test org (test@test.com / test) in SP_RUNMODE=test.

const token = (page: Page) => getAuthToken(page);

async function seedStatusPage(
  page: Page,
  suffix: string,
): Promise<{ uid: string; slug: string }> {
  const res = await page.request.post(`${API_BASE}/api/v1/orgs/test/status-pages`, {
    headers: { Authorization: `Bearer ${await token(page)}` },
    data: {
      name: `E2E publish ${suffix}`,
      slug: `e2e-publish-${suffix}`,
      visibility: "public",
      autoPublish: false,
    },
  });
  expect(res.ok(), await res.text()).toBeTruthy();
  const body = await res.json();
  return { uid: body.uid, slug: body.slug };
}

test.describe("Maintenance windows published on status pages", () => {
  test("picks a page and the detail page lists it", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const suffix = Date.now().toString().slice(-9);
    await page.goto("orgs/test/maintenance-windows");
    await page.waitForLoadState("networkidle");
    const statusPage = await seedStatusPage(page, suffix);

    await page.goto("orgs/test/maintenance-windows/new");
    await page.waitForLoadState("networkidle");

    // Notify is disabled until a page is picked.
    const notify = page.getByTestId("maintenance-notify-subscribers");
    await expect(notify).toBeDisabled();

    const title = `e2e published ${suffix}`;
    await page.getByTestId("mw-title-input").fill(title);
    await page.getByTestId("mw-start-input").fill("2030-01-01T02:00");
    await page.getByTestId("mw-end-input").fill("2030-01-01T04:00");

    await expect(page.getByTestId("maintenance-status-pages")).toBeVisible();
    await page
      .getByTestId(`maintenance-status-page-${statusPage.slug}`)
      .click();
    await expect(notify).toBeEnabled();

    await page.getByTestId("mw-submit-button").click();
    await page.waitForURL(/\/maintenance-windows\/[^/]+$/, { timeout: 10000 });

    const published = page.getByTestId("mw-detail-published-pages");
    await expect(published).toBeVisible();
    await expect(
      page.getByTestId(`mw-detail-page-${statusPage.slug}`),
    ).toContainText(`E2E publish ${suffix}`);

    // The public payload now carries the window in its "upcoming" block's
    // sibling data only when inside the horizon; here we only assert the link
    // round-trips through the API.
    const uid = page.url().split("/").pop()!;
    const res = await page.request.get(
      `${API_BASE}/api/v1/orgs/test/maintenance-windows/${uid}`,
      { headers: { Authorization: `Bearer ${await token(page)}` } },
    );
    const body = await res.json();
    expect(body.statusPageUids).toEqual([statusPage.uid]);
  });

  test("sets the page's maintenance horizons", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const suffix = Date.now().toString().slice(-9);
    await page.goto("orgs/test/maintenance-windows");
    await page.waitForLoadState("networkidle");
    const statusPage = await seedStatusPage(page, `h${suffix}`);

    await page.goto(`orgs/test/status-pages/${statusPage.uid}/edit`);
    await page.waitForLoadState("networkidle");

    const upcoming = page.getByTestId("status-page-maintenance-upcoming-days");
    const past = page.getByTestId("status-page-maintenance-past-days");
    await expect(upcoming).toHaveValue("7");
    await expect(past).toHaveValue("7");

    await upcoming.fill("0");
    await past.fill("30");
    await page.getByTestId("status-page-form-submit").click();
    await page.waitForURL(/\/status-pages\/[^/]+$/, { timeout: 10000 });

    const res = await page.request.get(
      `${API_BASE}/api/v1/orgs/test/status-pages/${statusPage.uid}`,
      { headers: { Authorization: `Bearer ${await token(page)}` } },
    );
    const body = await res.json();
    expect(body.maintenanceUpcomingDays).toBe(0);
    expect(body.maintenancePastDays).toBe(30);
  });
});
