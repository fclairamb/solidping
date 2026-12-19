import { test, expect } from "./fixtures";

// Spec 2026-12-05-01: a server with no headless Chrome says so on the check
// form, before the first save, and links to how to fix it. The E2E server has
// no Chrome (no CDP URL, no Chrome path), like a default Docker install.

test.describe("browser check on a server without Chrome", () => {
  test("shows the no-Chrome warning with the docs link before saving", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.goto("orgs/test/checks/new?checkType=browser");
    await expect(page.getByTestId("check-name-input")).toBeVisible();
    await page.getByTestId("check-url-input").fill("https://example.com");

    const warning = page.getByTestId("check-browser-warning");
    await expect(warning).toBeVisible({ timeout: 15_000 });
    await expect(warning).toContainText("headless Chrome");

    const link = page.getByTestId("check-browser-warning-link");
    await expect(link).toHaveAttribute("href", /^https:\/\/docs\.solidping\.io\/features\/check-types#browser$/);
  });
});
