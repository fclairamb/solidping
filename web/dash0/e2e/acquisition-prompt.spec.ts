import { test, expect, API_BASE, getAuthToken } from "./fixtures";

/**
 * Issue 1233: the one-time "How did you hear about SolidPing?" question. Who
 * is asked is unit-tested (src/lib/acquisition.test.ts); this file asserts the
 * wiring: the answer is posted to the contact service in the form it expects,
 * and the outcome is persisted server-side so the card never comes back.
 */

const CONTACT = "https://contact.solidping.io";

test.describe("Acquisition prompt", () => {
  // They share the one test user's `acquisition` entry.
  test.describe.configure({ mode: "serial" });

  test.beforeEach(async ({ authenticatedPage: page }) => {
    const token = await getAuthToken(page);
    await page.request.delete(`${API_BASE}/api/v1/me/ui-state/acquisition`, {
      headers: { Authorization: `Bearer ${token}` },
    });
  });

  test.afterAll(async ({ browser, authWorkerStorageState }) => {
    // Leave the card answered, so other dashboard specs never meet it.
    const context = await browser.newContext({ storageState: authWorkerStorageState });
    const page = await context.newPage();
    await page.goto("orgs/test");
    const token = await getAuthToken(page);
    await page.request.put(`${API_BASE}/api/v1/me/ui-state/acquisition`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { dismissed: true, at: new Date().toISOString() },
    });
    await context.close();
  });

  test("an answer goes to the contact service and is final", async ({
    authenticatedPage: page,
  }) => {
    const posted: string[] = [];
    await page.route(`${CONTACT}/**`, async (route) => {
      posted.push(route.request().postData() ?? "");
      await route.fulfill({
        status: 200,
        headers: { "access-control-allow-origin": "*" },
        json: { ok: true },
      });
    });

    await page.goto("orgs/test");
    await expect(page.getByTestId("acquisition-prompt")).toBeVisible();

    await page.getByTestId("acquisition-prompt-source").click();
    await page.getByTestId("acquisition-source-other").click();
    await page.getByTestId("acquisition-prompt-other").fill("a meetup");

    const saved = page.waitForResponse(
      (r) =>
        r.url().includes("/api/v1/me/ui-state/acquisition") &&
        r.request().method() === "PUT" &&
        r.ok(),
    );
    await page.getByTestId("acquisition-prompt-submit").click();
    await expect(page.getByTestId("acquisition-prompt")).toHaveCount(0);
    await saved;

    await expect.poll(() => posted.length).toBe(1);
    const body = new URLSearchParams(posted[0]);
    expect(body.get("form")).toBe("acquisition");
    expect(body.get("source")).toBe("other");
    expect(body.get("other")).toBe("a meetup");
    expect(body.get("email")).toBe("test@test.com");
    expect(body.get("site")).toMatch(/^solidping(-selfhosted)?$/);

    const reloaded = page.waitForResponse((r) =>
      r.url().includes("/api/v1/me/ui-state/acquisition"),
    );
    await page.reload();
    await reloaded;
    await expect(page.getByTestId("acquisition-prompt")).toHaveCount(0);
  });

  test("a dismissal posts nothing and is final", async ({ authenticatedPage: page }) => {
    let posts = 0;
    await page.route(`${CONTACT}/**`, async (route) => {
      posts++;
      await route.fulfill({ status: 200, json: { ok: true } });
    });

    await page.goto("orgs/test");
    await expect(page.getByTestId("acquisition-prompt")).toBeVisible();
    const saved = page.waitForResponse(
      (r) =>
        r.url().includes("/api/v1/me/ui-state/acquisition") &&
        (r.request().postData() ?? "").includes('"dismissed"') &&
        r.ok(),
    );
    await page.getByTestId("acquisition-prompt-close").click();
    await saved;

    const reloaded = page.waitForResponse((r) =>
      r.url().includes("/api/v1/me/ui-state/acquisition"),
    );
    await page.reload();
    await reloaded;
    await expect(page.getByTestId("acquisition-prompt")).toHaveCount(0);
    expect(posts).toBe(0);
  });
});
