import { test, expect, API_BASE, disableHttpCache } from "./fixtures";
import type { Page } from "@playwright/test";

// Spec 2026-12-03-04 (issue #1220): the "Columns" select of a status page
// section persists and survives a reload; the editor list shows a columns
// badge when it is above 1, and the public payload carries settings.columns.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function post(
  page: Page,
  token: string,
  path: string,
  data: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const resp = await page.request.post(`${API_BASE}${path}`, {
    headers: { Authorization: `Bearer ${token}` },
    data,
  });
  expect(resp.status(), `POST ${path} -> ${await resp.text()}`).toBeLessThan(
    300,
  );
  return resp.json();
}

test("columns select persists across a reload", async ({
  authenticatedPage,
}) => {
  const page = authenticatedPage;
  await disableHttpCache(page);

  const token = await getAuthToken(page);
  const suffix = Date.now().toString().slice(-9);
  const pageSlug = `e2e-columns-${suffix}`;
  const statusPage = await post(page, token, "/api/v1/orgs/test/status-pages", {
    name: `E2E Columns ${suffix}`,
    slug: pageSlug,
    visibility: "public",
  });
  // A new page seeds one default "services" section: edit that one.

  await page.goto(`orgs/test/status-pages/${statusPage.uid}`);
  await page.waitForLoadState("networkidle");
  await expect(page.getByTestId("section-columns-badge")).toHaveCount(0);

  await page.getByTestId("section-edit-button").first().click();
  const select = page.getByTestId("section-columns-select");
  await expect(select).toContainText("1 column");
  await select.click();
  await page.getByTestId("section-columns-option-2").click();
  await page.getByTestId("section-edit-submit").click();
  await expect(page.getByTestId("section-columns-badge")).toBeVisible();

  await page.reload();
  await page.waitForLoadState("networkidle");
  await expect(page.getByTestId("section-columns-badge")).toBeVisible();
  await page.getByTestId("section-edit-button").first().click();
  await expect(page.getByTestId("section-columns-select")).toContainText(
    "2 columns",
  );

  const pub = await page.request.get(
    `${API_BASE}/api/v1/status-pages/test/${pageSlug}`,
  );
  const body = await pub.json();
  const services = body.sections.find(
    (sec: { slug: string }) => sec.slug === "services",
  );
  expect(services.settings.columns).toBe(2);
});
