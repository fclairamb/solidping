import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";
import { checkRowLocator } from "./locators";

// Creating a group from a filtered checks list (?group=<slug>): the displayed
// group is proposed as the parent, and the new, empty group stays reachable.
// Shift-click on row checkboxes selects a range. Seeds a throwaway org.

interface SeededOrg {
  slug: string;
  accessToken: string;
  refreshToken?: string;
  expiresIn?: number;
}

async function seedOrg(page: Page): Promise<SeededOrg> {
  const stamp = uniqueStamp();
  const email = `grp-create-${stamp}@unknown.example`;
  const password = "Strong-Pass-123!";
  const created = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Group Create User" },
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
    data: { name: `Group Create Co ${stamp}`, slug: `gc-${stamp}` },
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

async function createGroup(page: Page, org: SeededOrg, name: string, slug: string) {
  const r = await page.request.post(`${API_BASE}/api/v1/orgs/${org.slug}/check-groups`, {
    headers: { Authorization: `Bearer ${org.accessToken}` },
    data: { name, slug },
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

async function groupBySlug(page: Page, org: SeededOrg, slug: string) {
  const r = await page.request.get(`${API_BASE}/api/v1/orgs/${org.slug}/check-groups`, {
    headers: { Authorization: `Bearer ${org.accessToken}` },
  });
  expect(r.status()).toBe(200);
  const { data } = (await r.json()) as { data: { uid: string; slug: string; parentUid?: string | null }[] };
  return data.find((g) => g.slug === slug);
}

test.describe("Checks list: group creation and range selection", () => {
  let org: SeededOrg;

  test.beforeEach(async ({ page }) => {
    org = await seedOrg(page);
    await seedBrowserSession(page, org);
  });

  test("an empty group stays visible when filtered on", async ({ page }) => {
    const stamp = uniqueStamp();
    const full = await createGroup(page, org, "Full Group", "full-group");
    await createGroup(page, org, "Empty Group", "empty-group");
    await createCheck(page, org, `full-check-${stamp}`, full.uid);

    await page.goto(`orgs/${org.slug}/checks?group=empty-group`);
    const section = page
      .getByTestId("group-section")
      .filter({ has: page.locator('[data-testid="group-name"][data-group-name="Empty Group"]') });
    await expect(section).toBeVisible({ timeout: 15000 });
    await expect(section.getByTestId("group-empty")).toBeVisible();
    await expect(checkRowLocator(page, `full-check-${stamp}`)).toHaveCount(0);
  });

  test("new group under a group filter: parent preselected, then shown", async ({ page }) => {
    const stamp = uniqueStamp();
    const parent = await createGroup(page, org, "Databases", "databases");
    await createCheck(page, org, `db-check-${stamp}`, parent.uid);

    await page.goto(`orgs/${org.slug}/checks?group=databases`);
    await expect(checkRowLocator(page, `db-check-${stamp}`)).toBeVisible({ timeout: 15000 });

    await page.getByTestId("new-group-button").click();
    await expect(page.getByTestId("group-parent-picker")).toContainText("Databases");
    await page.getByTestId("new-group-name-input").fill("Oracle");
    await page.getByTestId("new-group-submit").click();

    await expect(page).toHaveURL(/group=oracle/);
    // The innermost section: a parent's section also contains its sub-groups.
    const section = page
      .getByTestId("group-section")
      .filter({ has: page.locator('[data-testid="group-name"][data-group-name="Oracle"]') })
      .last();
    await expect(section).toBeVisible();
    await expect(section.getByTestId("group-edit-button")).toBeVisible();
    expect((await groupBySlug(page, org, "oracle"))?.parentUid).toBe(parent.uid);
  });

  test("new group without a filter defaults to the top level", async ({ page }) => {
    await createGroup(page, org, "Databases", "databases");
    await page.goto(`orgs/${org.slug}/checks`);
    await page.getByTestId("new-group-button").click();
    await expect(page.getByTestId("group-parent-picker")).not.toContainText("Databases");
  });

  test("shift-click selects the range from the last clicked row", async ({ page }) => {
    const stamp = uniqueStamp();
    for (let i = 0; i < 5; i++) await createCheck(page, org, `range-${i}-${stamp}`);
    await page.goto(`orgs/${org.slug}/checks`);
    const boxes = page.getByTestId("check-row-checkbox");
    await expect(boxes).toHaveCount(5, { timeout: 15000 });

    await boxes.nth(0).click();
    await boxes.nth(3).click({ modifiers: ["Shift"] });
    for (const i of [0, 1, 2, 3]) await expect(boxes.nth(i)).toHaveAttribute("data-state", "checked");
    await expect(boxes.nth(4)).toHaveAttribute("data-state", "unchecked");

    // Unticking a row, then shift-clicking, unticks the range.
    await boxes.nth(1).click();
    await boxes.nth(3).click({ modifiers: ["Shift"] });
    for (const i of [1, 2, 3]) await expect(boxes.nth(i)).toHaveAttribute("data-state", "unchecked");
    await expect(boxes.nth(0)).toHaveAttribute("data-state", "checked");
  });
});
