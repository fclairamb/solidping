import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";
import { checkRowLocator } from "./locators";

// Split view of the checks list (issue 154, step 3): on wide screens a toggle
// puts a preview of one check below the list (?view=split&preview=<uid>), J/K
// move through the rows. Phones keep the list, then the check page. Seeds a
// throwaway org so only these checks exist.

interface SeededOrg {
  slug: string;
  accessToken: string;
  refreshToken?: string;
  expiresIn?: number;
}

async function seedOrg(page: Page): Promise<SeededOrg> {
  const stamp = uniqueStamp();
  const email = `split-view-${stamp}@unknown.example`;
  const password = "Strong-Pass-123!";
  const created = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Split View User" },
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
    data: { name: `Split View Co ${stamp}`, slug: `sv-${stamp}` },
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

async function createCheck(page: Page, org: SeededOrg, name: string, checkGroupUid?: string): Promise<{ uid: string }> {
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
  return (await r.json()) as { uid: string };
}

const rowName = (page: Page, uid: string) =>
  page.locator(`[data-testid="check-row"][data-check-uid="${uid}"] a[href*="/checks/"]`).first();

test.describe("Checks list split view", () => {
  let org: SeededOrg;
  let checks: { uid: string; name: string }[];

  test.beforeEach(async ({ page }) => {
    org = await seedOrg(page);
    const stamp = uniqueStamp();
    const group = await createGroup(page, org, "Production", "production");
    checks = [];
    for (const name of [`a-first-${stamp}`, `b-second-${stamp}`, `c-third-${stamp}`]) {
      const created = await createCheck(page, org, name, group.uid);
      checks.push({ uid: created.uid, name });
    }
    await seedBrowserSession(page, org);
  });

  test.describe("wide screen", () => {
    test.use({ viewport: { width: 1600, height: 1000 } });

    test("a row click previews, J/K move, the toggle sticks", async ({ page }) => {
      await page.goto(`orgs/${org.slug}/checks`);
      await expect(checkRowLocator(page, checks[0].name)).toBeVisible({ timeout: 15000 });
      await expect(page.getByTestId("check-preview-pane")).toHaveCount(0);

      await page.getByTestId("checks-split-view-toggle").click();
      await expect(page).toHaveURL(/view=split/);
      await expect(page.getByTestId("check-preview-empty")).toBeVisible();
      // The preview sits below the list, which keeps its full width.
      const listBox = await page.getByTestId("check-split-list").boundingBox();
      const paneBox = await page.getByTestId("check-preview-pane").boundingBox();
      expect(paneBox!.y).toBeGreaterThan(listBox!.y + listBox!.height - 1);

      // J/K follow the rows as shown, whatever order the group sorts them in.
      const order = await page
        .locator('[data-testid="check-row"][data-check-uid]')
        .evaluateAll((rows) => rows.map((row) => (row as HTMLElement).dataset.checkUid as string));
      expect(order).toHaveLength(3);
      const nameOf = (uid: string) => checks.find((c) => c.uid === uid)?.name ?? "";

      await rowName(page, order[1]).click();
      await expect(page).toHaveURL(new RegExp(`preview=${order[1]}`));
      await expect(page.getByTestId("check-preview-name")).toHaveText(nameOf(order[1]));
      await expect(page.locator(`[data-testid="check-row"][data-check-uid="${order[1]}"]`)).toHaveAttribute(
        "data-previewed",
        "true",
      );

      await page.keyboard.press("j");
      await expect(page.getByTestId("check-preview-name")).toHaveText(nameOf(order[2]));
      await page.keyboard.press("k");
      await page.keyboard.press("k");
      await expect(page.getByTestId("check-preview-name")).toHaveText(nameOf(order[0]));

      // The choice sticks: a plain visit reopens split view.
      await page.goto(`orgs/${org.slug}/checks`);
      await expect(page).toHaveURL(/view=split/);
      await expect(page.getByTestId("check-preview-pane")).toBeVisible();

      await page.getByTestId("checks-split-view-toggle").click();
      await expect(page).not.toHaveURL(/view=split/);
      await expect(page.getByTestId("check-preview-pane")).toHaveCount(0);
    });

    test("the preview opens the full check page, and closes", async ({ page }) => {
      await page.goto(`orgs/${org.slug}/checks?view=split&preview=${checks[0].uid}`);
      await expect(page.getByTestId("check-preview-name")).toHaveText(checks[0].name, { timeout: 15000 });

      await page.getByTestId("check-preview-close").click();
      await expect(page).not.toHaveURL(/preview=/);
      await expect(page.getByTestId("check-preview-empty")).toBeVisible();

      await rowName(page, checks[2].uid).click();
      await page.getByTestId("check-preview-open").click();
      await expect(page).toHaveURL(new RegExp(`/checks/${checks[2].uid}`));
      await expect(page.getByTestId("check-detail-header")).toBeVisible();
    });
  });

  test.describe("phone", () => {
    test.use({ viewport: { width: 390, height: 844 } });

    test("a split view URL shows the list, and a row opens the check page", async ({ page }) => {
      await page.goto(`orgs/${org.slug}/checks?view=split&preview=${checks[0].uid}`);
      await expect(checkRowLocator(page, checks[1].name)).toBeVisible({ timeout: 15000 });
      await expect(page.getByTestId("check-preview-pane")).toHaveCount(0);
      await expect(page.getByTestId("checks-split-view-toggle")).toBeHidden();
      await rowName(page, checks[1].uid).click();
      await expect(page).toHaveURL(new RegExp(`/checks/${checks[1].uid}`));
    });
  });
});
