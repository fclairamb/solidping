import { test, expect } from "./fixtures";

// Spec 2026-12-12-01: the owner picks how often the public page refreshes.
test.describe("Status page refresh interval", () => {
  test("a page created with 1 minute keeps it after reload, and can be changed", async ({
    authenticatedPage: page,
  }) => {
    await page.goto(`orgs/test/status-pages/new`);
    const select = page.getByTestId("status-page-refresh-interval-select");
    await expect(select).toBeVisible({ timeout: 30000 });
    // Default is 30 seconds.
    await expect(select).toContainText("30 seconds");

    const suffix = Date.now().toString().slice(-9);
    await page.locator("#name").fill(`e2e-refresh-${suffix}`);
    await page.locator("#slug").fill(`e2e-refresh-${suffix}`);
    await select.click();
    await page.getByRole("option", { name: "1 minute" }).click();
    await page.getByRole("button", { name: "Create Status Page" }).click();

    await page.waitForURL(/\/status-pages\/(?!new)[^/]+$/, { timeout: 10000 });
    const uid = page.url().split("/").pop()!;

    await page.goto(`orgs/test/status-pages/${uid}/edit`);
    const editSelect = page.getByTestId("status-page-refresh-interval-select");
    await expect(editSelect).toContainText("1 minute", { timeout: 30000 });

    await page.reload();
    await expect(
      page.getByTestId("status-page-refresh-interval-select"),
    ).toContainText("1 minute", { timeout: 30000 });

    // Switch it off and save.
    await page.getByTestId("status-page-refresh-interval-select").click();
    await page.getByRole("option", { name: "Off" }).click();
    await page.getByRole("button", { name: /save/i }).first().click();
    await page.waitForLoadState("networkidle");

    await page.goto(`orgs/test/status-pages/${uid}/edit`);
    await expect(
      page.getByTestId("status-page-refresh-interval-select"),
    ).toContainText("Off", { timeout: 30000 });
  });
});
