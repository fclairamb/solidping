import { test, expect } from "./fixtures";

// Spec 2026-12-12-06: an integration type the operator forbids is hidden from
// the picker, and an existing connection of that type is marked.
test.describe("Integration policy", () => {
  test("hides a forbidden type from the picker and falls back from ?type=", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.route("**/api/v1/config", async (route) => {
      const resp = await route.fetch();
      const body = await resp.json();
      body.integrations = { disabledTypes: ["telegram-bot"] };
      await route.fulfill({ response: resp, json: body });
    });

    await page.goto("orgs/test/integrations/new");
    await expect(page.getByTestId("pick-webhook")).toBeVisible();
    await expect(page.getByTestId("pick-telegram-bot")).toHaveCount(0);

    await page.goto("orgs/test/integrations/new?type=telegram-bot");
    await expect(page.getByTestId("pick-webhook")).toBeVisible();
  });

  test("marks an existing connection of a forbidden type", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.route(/\/api\/v1\/orgs\/test\/integrations(\?.*)?$/, async (route) => {
      await route.fulfill({
        json: {
          data: [
            {
              uid: "22222222-2222-2222-2222-222222222222",
              type: "telegram-bot",
              name: "Ops telegram",
              enabled: true,
              isDefault: false,
              disabledReason: "server",
              createdAt: "2026-12-01T00:00:00Z",
              updatedAt: "2026-12-01T00:00:00Z",
            },
          ],
        },
      });
    });

    await page.goto("orgs/test/integrations");
    await expect(page.getByTestId("integration-disabled-badge").filter({ visible: true }).first()).toBeVisible();
  });
});
