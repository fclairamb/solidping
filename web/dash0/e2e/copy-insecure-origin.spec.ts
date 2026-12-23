import { test, expect, API_BASE, mockSloCoverage } from "./fixtures";

// Issue #1772: over plain HTTP from anything other than localhost, the browser
// has no `navigator.clipboard`. The suite runs on localhost, so it is removed
// here, and the clipboard is read back with a real paste.
test.describe("Copy without the Clipboard API", () => {
  test.beforeEach(async ({ authenticatedPage }) => {
    await mockSloCoverage(authenticatedPage);
    await authenticatedPage.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", { value: undefined, configurable: true });
    });
  });

  test("copies from a dialog and from a menu", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const name = page.getByTestId("token-name-input");

    // Dialog: its focus trap must not get in the way.
    await page.goto("orgs/test/account/tokens");
    expect(await page.evaluate(() => typeof navigator.clipboard)).toBe("undefined");
    await page.getByTestId("new-token-button").click();
    await name.fill(`copy-insecure-${Date.now()}`);
    await page.getByTestId("token-create-button").click();
    const token = await page.getByTestId("token-created-value").innerText();
    await page.getByTestId("token-created-copy").click();
    await page.getByTestId("token-created-done").click();
    await page.getByTestId("new-token-button").click();
    await name.press("ControlOrMeta+v");
    await expect(name).toHaveValue(token.trim());

    // Menu: it traps the focus too, and closes on the click.
    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: "test", email: "test@test.com", password: "test" },
    });
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers: { Authorization: `Bearer ${(await login.json()).accessToken}` },
      data: {
        type: "http",
        name: `E2E Copy insecure ${Date.now()}`,
        period: "00:05:00",
        config: { url: "https://example.com/copy-insecure" },
      },
    });
    expect(created.status()).toBe(201);
    await page.goto(`orgs/test/checks/${(await created.json()).uid}`);
    await page.getByTestId("check-more-actions").click();
    await page.getByTestId("check-copy-curl").click();
    await expect(page.locator("[data-sonner-toaster]")).toContainText(/Request copied as cURL/);
    await page.goto("orgs/test/account/tokens");
    await page.getByTestId("new-token-button").click();
    await name.press("ControlOrMeta+v");
    await expect(name).toHaveValue(/https:\/\/example\.com\/copy-insecure/);
  });
});
