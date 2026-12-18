import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";
import { checkRowLocator } from "./locators";

// Group rail of the checks list (issue 154, step 2): on wide screens the group
// tree sits beside the list and drives the same ?group=<slug|none> filter. On a
// phone it is not rendered. Seeds a throwaway org so only these checks exist.

interface SeededOrg {
  slug: string;
  accessToken: string;
  refreshToken?: string;
  expiresIn?: number;
}

async function seedOrg(page: Page): Promise<SeededOrg> {
  const stamp = uniqueStamp();
  const email = `grp-rail-${stamp}@unknown.example`;
  const password = "Strong-Pass-123!";
  const created = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Group Rail User" },
  });
  if (created.status() !== 201) {
    test.skip(true, `test user-seed endpoint unavailable: ${created.status()}`);
  }
  const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { email, password },
  });
  expect(login.status()).toBe(200);
  const { accessToken } = (await login.json()) as { accessToken: string };
  const org = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${accessToken}` },
    data: { name: `Group Rail Co ${stamp}`, slug: `gr-${stamp}` },
  });
  expect(org.status()).toBe(201);
  return (await org.json()) as SeededOrg;
}

async function seedBrowserSession(page: Page, s: SeededOrg) {
  await page.addInitScript(
    ({ accessToken, refreshToken, expiresIn, slug }) => {
      localStorage.setItem("solidping_session_token", accessToken as string);
      if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken as string);
      if (expiresIn) {
        localStorage.setItem("solidping_expires_at", String(Date.now() + Number(expiresIn) * 1000));
        localStorage.setItem("solidping_expires_in", String(expiresIn));
      }
      localStorage.setItem("solidping_org", slug as string);
    },
    {
      accessToken: s.accessToken,
      refreshToken: s.refreshToken ?? "",
      expiresIn: s.expiresIn ?? 0,
      slug: s.slug,
    },
  );
}

async function createGroup(page: Page, org: SeededOrg, name: string, slug: string, parentUid?: string) {
  const r = await page.request.post(`${API_BASE}/api/v1/orgs/${org.slug}/check-groups`, {
    headers: { Authorization: `Bearer ${org.accessToken}` },
    data: { name, slug, ...(parentUid ? { parentUid } : {}) },
  });
  expect(r.status()).toBe(201);
  return (await r.json()) as { uid: string };
}

async function createCheck(page: Page, org: SeededOrg, name: string, checkGroupUid?: string) {
  const r = await page.request.post(`${API_BASE}/api/v1/orgs/${org.slug}/checks`, {
    headers: { Authorization: `Bearer ${org.accessToken}` },
    data: {
      type: "http",
      name,
      config: { url: `https://acme.com/${uniqueStamp()}` },
      period: "00:05:00",
      ...(checkGroupUid ? { checkGroupUid } : {}),
    },
  });
  expect(r.status()).toBe(201);
}

const railItem = (page: Page, slug: string) =>
  page.locator(`[data-testid="check-group-rail-item"][data-group-slug="${slug}"]`);

test.describe("Checks list group rail", () => {
  let org: SeededOrg;
  let names: { api: string; web: string; loose: string };

  test.beforeEach(async ({ page }) => {
    org = await seedOrg(page);
    const stamp = uniqueStamp();
    names = { api: `api-check-${stamp}`, web: `web-check-${stamp}`, loose: `loose-check-${stamp}` };
    const prod = await createGroup(page, org, "Production", "production");
    const api = await createGroup(page, org, "API", "production-api", prod.uid);
    const web = await createGroup(page, org, "Web", "web-group");
    await createCheck(page, org, names.api, api.uid);
    await createCheck(page, org, names.web, web.uid);
    await createCheck(page, org, names.loose);
    await seedBrowserSession(page, org);
  });

  test.describe("wide screen", () => {
    test.use({ viewport: { width: 1440, height: 900 } });

    test("the rail lists the tree and filters on a click", async ({ page }) => {
      await page.goto(`orgs/${org.slug}/checks`);
      for (const n of Object.values(names)) {
        await expect(checkRowLocator(page, n)).toBeVisible({ timeout: 15000 });
      }
      await expect(page.getByTestId("check-group-rail")).toBeVisible();
      await expect(page.getByTestId("check-group-rail-item")).toHaveCount(5);
      await expect(railItem(page, "")).toHaveAttribute("aria-current", "true");

      // The built-in entries carry counts too (issue 1617): the org's total on
      // All checks, the ungrouped count on Ungrouped — 3 checks here, 1 loose.
      const railCount = (slug: string) =>
        railItem(page, slug).locator(`[data-testid="check-group-rail-total"]`);
      await expect(railCount("")).toHaveText("3");
      await expect(railCount("none")).toHaveText("1");
      // Same style as the group counters, which the same data feeds.
      await expect(railCount("production")).toHaveText("1");
      await expect(railCount("web-group")).toHaveText("1");

      // A parent covers its sub-groups.
      await railItem(page, "production").click();
      await expect(page).toHaveURL(/group=production(&|$)/);
      await expect(railItem(page, "production")).toHaveAttribute("aria-current", "true");
      await expect(checkRowLocator(page, names.api)).toBeVisible();
      await expect(checkRowLocator(page, names.web)).toHaveCount(0);
      await expect(checkRowLocator(page, names.loose)).toHaveCount(0);

      await railItem(page, "none").click();
      await expect(page).toHaveURL(/group=none/);
      await expect(checkRowLocator(page, names.loose)).toBeVisible();
      await expect(checkRowLocator(page, names.api)).toHaveCount(0);

      await railItem(page, "").click();
      await expect(page).not.toHaveURL(/group=/);
      await expect(checkRowLocator(page, names.web)).toBeVisible();
    });

    test("a deep link selects its group, and hiding the rail sticks", async ({ page }) => {
      await page.goto(`orgs/${org.slug}/checks?group=production-api`);
      await expect(checkRowLocator(page, names.api)).toBeVisible({ timeout: 15000 });
      await expect(railItem(page, "production-api")).toHaveAttribute("aria-current", "true");

      await page.getByTestId("check-group-rail-hide").click();
      await expect(page.getByTestId("check-group-rail")).toHaveCount(0);
      await page.reload();
      await expect(checkRowLocator(page, names.api)).toBeVisible({ timeout: 15000 });
      await expect(page.getByTestId("check-group-rail")).toHaveCount(0);

      await page.getByTestId("check-group-rail-show").click();
      await expect(page.getByTestId("check-group-rail")).toBeVisible();
    });
  });

  test.describe("phone", () => {
    test.use({ viewport: { width: 390, height: 844 } });

    test("the rail is not shown, the group filter chip stays", async ({ page }) => {
      await page.goto(`orgs/${org.slug}/checks`);
      await expect(checkRowLocator(page, names.loose)).toBeVisible({ timeout: 15000 });
      await expect(page.getByTestId("group-filter")).toBeVisible();
      await expect(page.getByTestId("check-group-rail")).toBeHidden();
    });
  });
});
