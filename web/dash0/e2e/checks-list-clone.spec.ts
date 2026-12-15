import { test, expect, API_BASE, type Page } from "./fixtures";

// Issue #1482: the checks list offers Clone in each row's menu, and the copy
// opens in its edit form, as the detail page's Clone does.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

test.describe("Checks list — Clone from the row menu", () => {
  test("clones the check and opens the copy's edit form", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `ListClone-${Date.now()}`;
    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        type: "http",
        name,
        config: { url: `https://example.com/list-clone-${Date.now()}` },
        period: "00:05:00",
      },
    });
    expect(resp.status()).toBe(201);
    const source: { uid: string } = await resp.json();
    let cloneUid: string | undefined;

    try {
      await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
      await page.waitForURL(/\/checks/);

      const row = page.locator(`[data-testid="check-row"][data-check-uid="${source.uid}"]`);
      await expect(row).toBeVisible({ timeout: 10000 });
      await row.getByTestId("check-row-menu").click();
      await page.getByTestId("check-row-clone-action").click();

      await page.waitForURL(/\/checks\/[0-9a-f-]{36}\/edit$/, { timeout: 10000 });
      cloneUid = page.url().match(/\/checks\/([0-9a-f-]{36})\/edit$/)?.[1];
      expect(cloneUid).toBeTruthy();
      expect(cloneUid).not.toBe(source.uid);
      await expect(page.getByTestId("check-name-input")).toHaveValue(`${name} (copy)`);
    } finally {
      const headers = { Authorization: `Bearer ${token}` };
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${source.uid}`, { headers });
      if (cloneUid) {
        await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${cloneUid}`, { headers });
      }
    }
  });
});
