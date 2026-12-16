import { test, expect, API_BASE, uniqueStamp } from "./fixtures";

// Spec 2026-12-16-32: an owner keeps the organization's audit log longer than
// the server window and sees it on the Audit page; an admin who is not an
// owner sees the setting read-only. Runs in a throwaway org: the server
// defaults apply (365 days, at most 1095).
test.describe("Organization > audit log retention", () => {
  const PASSWORD = "Org-Retention-Pass-123!";

  type Page = import("@playwright/test").Page;

  async function seedUser(page: Page, email: string): Promise<string> {
    const resp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
      data: { email, password: PASSWORD, name: email.split("@")[0] },
    });
    if (resp.status() !== 201) {
      test.skip(true, `test user-seed endpoint unavailable: ${resp.status()}`);
    }

    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email, password: PASSWORD },
    });
    expect(login.status()).toBe(200);

    return ((await login.json()) as { accessToken: string }).accessToken;
  }

  async function signIn(page: Page, slug: string, email: string) {
    await page.goto(`orgs/${slug}/login`);
    await page.getByTestId("login-email").fill(email);
    await page.getByTestId("login-password").fill(PASSWORD);
    await page.getByTestId("login-submit").click();
    await page.waitForURL((url) => url.pathname.includes(`/orgs/${slug}`) && !url.pathname.endsWith("/login"));
  }

  test("an owner raises the retention; an admin only reads it", async ({ page, browser }) => {
    const stamp = uniqueStamp();
    const ownerEmail = `retention-owner-${stamp}@unknown.example`;
    const adminEmail = `retention-admin-${stamp}@unknown.example`;
    const slug = `oret-${stamp}`;

    const ownerToken = await seedUser(page, ownerEmail);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { name: `Org Retention ${stamp}`, slug },
    });
    expect(createOrg.status()).toBe(201);
    const orgSession = (await createOrg.json()) as { accessToken: string };

    await seedUser(page, adminEmail);
    const addAdmin = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/members`, {
      headers: { Authorization: `Bearer ${orgSession.accessToken}` },
      data: { email: adminEmail, role: "admin" },
    });
    expect(addAdmin.status()).toBe(201);

    // The owner keeps two years.
    await signIn(page, slug, ownerEmail);
    await page.goto(`orgs/${slug}/organization/settings`);
    const card = page.getByTestId("audit-retention-card");
    await expect(card).toContainText("365");
    await expect(card).toContainText("1095");
    await expect(page.getByTestId("audit-retention-current")).toContainText("365");
    await page.getByTestId("audit-retention-preset-730").click();
    await expect(page.getByTestId("audit-retention-input")).toHaveValue("730");
    await page.getByTestId("audit-retention-save").click();
    await expect(page.getByTestId("audit-retention-saved")).toBeVisible();
    await expect(page.getByTestId("audit-retention-current")).toContainText("730");

    // Lowering it asks for confirmation first; cancelling changes nothing.
    await page.getByTestId("audit-retention-preset-365").click();
    await page.getByTestId("audit-retention-save").click();
    await expect(page.getByTestId("audit-retention-confirm-dialog")).toBeVisible();
    await page.getByTestId("audit-retention-confirm-cancel").click();
    await expect(page.getByTestId("audit-retention-current")).toContainText("730");

    // The Audit page shows it, with a link to the setting for the owner, and
    // the change itself is in the trail.
    await page.goto(`orgs/${slug}/organization/audit`);
    await expect(page.getByTestId("audit-retention-hint")).toContainText("730");
    await expect(page.getByTestId("audit-retention-hint-link")).toBeVisible();
    await expect(page.getByTestId("audit-page")).toContainText(/Audit Retention Changed/i);

    // The admin sees the value, cannot change it, and the API refuses too.
    const context = await browser.newContext();
    const admin = await context.newPage();
    await signIn(admin, slug, adminEmail);
    await admin.goto(`orgs/${slug}/organization/settings`);
    await expect(admin.getByTestId("audit-retention-current")).toContainText("730");
    await expect(admin.getByTestId("audit-retention-owner-only")).toBeVisible();
    await expect(admin.getByTestId("audit-retention-input")).toHaveCount(0);

    const adminToken = await admin.evaluate(() => localStorage.getItem("solidping_session_token"));
    const refused = await admin.request.patch(`${API_BASE}/api/v1/orgs/${slug}/settings`, {
      headers: { Authorization: `Bearer ${adminToken}` },
      data: { auditRetentionDays: 1095 },
    });
    expect(refused.status()).toBe(403);

    await admin.goto(`orgs/${slug}/organization/audit`);
    await expect(admin.getByTestId("audit-retention-hint")).toContainText("730");
    await expect(admin.getByTestId("audit-retention-hint-link")).toHaveCount(0);

    await context.close();
  });
});
