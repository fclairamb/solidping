import { test, expect, API_BASE, DASH_BASE, uniqueStamp } from "./fixtures";

// Cancel and Save replace the edit form in the history: Back goes to the page
// before the form instead of reopening it.
test.describe("Back after leaving the check edit form", () => {
  for (const exit of ["Cancel", "Save"] as const) {
    test(`does not reopen the form after ${exit}`, async ({ authenticatedPage }) => {
      const page = authenticatedPage;
      const slug = `edit-back-${uniqueStamp()}`;
      const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
        data: { org: "test", email: "test@test.com", password: "test" },
      });
      const { accessToken } = (await login.json()) as { accessToken: string };
      const headers = { Authorization: `Bearer ${accessToken}` };
      const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
        headers,
        data: { name: slug, slug, type: "http", enabled: false, config: { url: "https://acme.com" } },
      });
      expect(created.ok(), await created.text()).toBe(true);
      const { uid } = (await created.json()) as { uid: string };

      try {
        await page.goto(`${DASH_BASE}/orgs/test/checks?q=${slug}`);
        const row = page.locator(`[data-testid="check-row"][data-check-uid="${uid}"]`);
        await row.getByTestId("check-row-menu").click();
        await page.getByTestId("check-row-edit-action").click();
        await expect(page.getByTestId("check-name-input")).toHaveValue(slug);

        await page
          .getByTestId(exit === "Cancel" ? "check-cancel-button" : "check-submit-button")
          .click();
        await expect(page).toHaveURL(new RegExp(`/checks/${uid}(\\?.*)?$`));

        await page.goBack();
        await expect(page).toHaveURL(/\/orgs\/test\/checks\/?(\?.*)?$/);
        await expect(page.getByTestId("check-name-input")).toHaveCount(0);
      } finally {
        await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers });
      }
    });
  }
});
