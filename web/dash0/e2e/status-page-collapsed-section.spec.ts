import { test, expect, API_BASE, disableHttpCache } from "./fixtures";
import type { Page } from "@playwright/test";

// Spec 2026-12-03-03 (issue #1212): the "Collapsed by default" switch of a
// status page section persists and survives a reload; the editor list shows a
// "Collapsed" hint, and the public payload carries the flag.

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

test("collapsed-by-default switch persists across a reload", async ({
  authenticatedPage,
}) => {
  const page = authenticatedPage;
  await disableHttpCache(page);

  const token = await getAuthToken(page);
  const suffix = Date.now().toString().slice(-9);
  const pageSlug = `e2e-collapse-${suffix}`;
  const statusPage = await post(page, token, "/api/v1/orgs/test/status-pages", {
    name: `E2E Collapse ${suffix}`,
    slug: pageSlug,
    visibility: "public",
  });
  // A new page seeds one default "services" section: edit that one.

  await page.goto(`orgs/test/status-pages/${statusPage.uid}`);
  await page.waitForLoadState("networkidle");
  await expect(page.getByTestId("section-collapsed-badge")).toHaveCount(0);

  await page.getByTestId("section-edit-button").first().click();
  const toggle = page.getByTestId("section-collapsed-by-default-switch");
  await expect(toggle).not.toBeChecked();
  await toggle.click();
  await page.getByTestId("section-edit-submit").click();
  await expect(page.getByTestId("section-collapsed-badge")).toBeVisible();

  await page.reload();
  await page.waitForLoadState("networkidle");
  await expect(page.getByTestId("section-collapsed-badge")).toBeVisible();
  await page.getByTestId("section-edit-button").first().click();
  await expect(
    page.getByTestId("section-collapsed-by-default-switch"),
  ).toBeChecked();

  const pub = await page.request.get(
    `${API_BASE}/api/v1/status-pages/test/${pageSlug}`,
  );
  const body = await pub.json();
  const services = body.sections.find(
    (sec: { slug: string }) => sec.slug === "services",
  );
  expect(services.settings.collapsedByDefault).toBe(true);
  expect(services.status).toBe("operational");
});

// Spec 2026-12-03-04 (issue #1220): the section "Columns" select persists, the
// editor list shows a badge, and the public payload carries settings.columns.
test("columns select persists across a reload and shows a badge", async ({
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

  await page.goto(`orgs/test/status-pages/${statusPage.uid}`);
  await page.waitForLoadState("networkidle");
  await expect(page.getByTestId("section-columns-badge")).toHaveCount(0);

  await page.getByTestId("section-edit-button").first().click();
  const select = page.getByTestId("section-columns-select");
  await expect(select).toHaveText("1");
  await select.click();
  await page.getByRole("option", { name: "2", exact: true }).click();
  await page.getByTestId("section-edit-submit").click();
  await expect(page.getByTestId("section-columns-badge")).toBeVisible();

  await page.reload();
  await page.waitForLoadState("networkidle");
  await expect(page.getByTestId("section-columns-badge")).toBeVisible();
  await page.getByTestId("section-edit-button").first().click();
  await expect(page.getByTestId("section-columns-select")).toHaveText("2");

  const pub = await page.request.get(
    `${API_BASE}/api/v1/status-pages/test/${pageSlug}`,
  );
  const body = await pub.json();
  const services = body.sections.find(
    (sec: { slug: string }) => sec.slug === "services",
  );
  expect(services.settings.columns).toBe(2);
});
