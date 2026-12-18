import { test, expect, API_BASE, type Page } from "./fixtures";

// Check templates (spec 2026-12-17-30): save a check as a template from the
// checks list, create a check from it, see where the new check comes from.
// The template is absent from the default list and present under Templates,
// each absence with its positive control.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

test.describe("Check templates", () => {
  test("save a check as a template and create a check from it", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const stamp = Date.now();
    const sourceSlug = `tmpl-source-${stamp}`;
    const templateSlug = `tmpl-${stamp}`;
    const createdUids: string[] = [];

    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers,
      data: {
        type: "http",
        name: `Template source ${stamp}`,
        slug: sourceSlug,
        config: { url: `https://example.com/templates-${stamp}` },
        period: "00:05:00",
      },
    });
    expect(resp.status()).toBe(201);
    const source: { uid: string } = await resp.json();
    createdUids.push(source.uid);

    try {
      // Save as template from the row menu.
      await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
      await page.waitForURL(/\/checks/);
      const sourceRow = page.locator(`[data-testid="check-row"][data-check-uid="${source.uid}"]`);
      await expect(sourceRow).toBeVisible({ timeout: 10000 });
      await sourceRow.getByTestId("check-row-menu").click();
      await page.getByTestId("check-row-save-as-template").click();

      await page.waitForURL(/\/save-as-template$/);
      await expect(page.getByTestId("save-as-template-secrets-note")).toBeVisible();
      await page.getByTestId("save-as-template-name").fill(`Template ${stamp}`);
      await page.getByTestId("save-as-template-slug").fill(templateSlug);
      await page.getByTestId("save-as-template-submit").click();

      // The template's page: its address, and no run now.
      await expect(page.getByTestId("check-template-panel")).toBeVisible({ timeout: 10000 });
      await expect(page.getByTestId("check-template-address")).toHaveText(`test/${templateSlug}`);
      const templateUid = page.url().match(/\/checks\/([0-9a-f-]{36})/)?.[1];
      expect(templateUid).toBeTruthy();
      createdUids.push(templateUid!);

      // Create a check from it: the form is prefilled, the type locked.
      await page.getByTestId("check-template-create-from").click();
      await expect(page.getByTestId("check-from-template-inputs")).toBeVisible({ timeout: 10000 });
      await expect(page.getByTestId("check-type-select")).toBeDisabled();
      await expect(page.getByTestId("check-from-template-linked")).toBeVisible();
      await page.getByTestId("check-name-input").fill(`From template ${stamp}`);
      await page.getByTestId("check-submit-button").click();

      // The new check shows where it comes from.
      await page.waitForURL(/\/checks\/[0-9a-f-]{36}(\?.*)?$/, { timeout: 10000 });
      const createdUid = page.url().match(/\/checks\/([0-9a-f-]{36})/)?.[1];
      expect(createdUid).toBeTruthy();
      expect(createdUid).not.toBe(templateUid);
      createdUids.push(createdUid!);
      await expect(page.getByTestId("check-template-source")).toContainText(`test/${templateSlug}`);

      // The default list: the source is there (positive control), the
      // template is not.
      await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
      await page.waitForURL(/\/checks/);
      await expect(sourceRow).toBeVisible({ timeout: 10000 });
      const templateRow = page.locator(`[data-testid="check-row"][data-check-uid="${templateUid}"]`);
      await expect(templateRow).toHaveCount(0);

      // Under Templates: the template is there with its badge, the source is
      // not.
      await page.getByTestId("checks-templates-link").click();
      await expect(page.getByTestId("checks-templates-notice")).toBeVisible();
      await expect(templateRow).toBeVisible({ timeout: 10000 });
      await expect(templateRow.getByTestId("check-template-badge")).toBeVisible();
      await expect(sourceRow).toHaveCount(0);
    } finally {
      for (const uid of createdUids.reverse()) {
        await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers });
      }
    }
  });
});
