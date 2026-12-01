import { test, expect, API_BASE } from "./fixtures";

/**
 * Spec 2026-12-01-07: a generic webhook pointed at a chat webhook URL is
 * steered to the native integration, and a failed last delivery is shown on
 * the integration. The error banner is injected by stubbing the channel GET
 * (the derivation itself is covered by Go tests).
 */
test.describe("Generic webhook to a chat endpoint", () => {
  test("the create form hints at the native integration", async ({
    authenticatedPage: page,
  }) => {
    await page.goto("orgs/test/integrations/new?type=webhook");
    await page.getByTestId("ch-url").fill(
      "https://discord.com/api/webhooks/123/acme-token",
    );
    await expect(
      page.getByTestId("webhook-native-integration-hint"),
    ).toBeVisible();

    await page.getByTestId("ch-url").fill("https://example.com/hook");
    await expect(
      page.getByTestId("webhook-native-integration-hint"),
    ).toHaveCount(0);
  });

  test("the API refuses a generic webhook on a Discord URL", async ({
    authenticatedPage: page,
  }) => {
    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: "test", email: "test@test.com", password: "test" },
    });
    const { accessToken } = await login.json();

    const resp = await page.request.post(
      `${API_BASE}/api/v1/orgs/test/channels`,
      {
        headers: { Authorization: `Bearer ${accessToken}` },
        data: {
          type: "webhook",
          name: "acme chat",
          settings: { url: "https://discord.com/api/webhooks/123/acme-token" },
        },
      },
    );
    expect(resp.status()).toBe(400);
  });

  test("a failed last delivery shows a banner", async ({
    authenticatedPage: page,
  }) => {
    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: "test", email: "test@test.com", password: "test" },
    });
    const { accessToken } = await login.json();
    const created = await page.request.post(
      `${API_BASE}/api/v1/orgs/test/channels`,
      {
        headers: { Authorization: `Bearer ${accessToken}` },
        data: {
          type: "webhook",
          name: `acme failing ${Date.now()}`,
          settings: { url: "https://example.com/hook" },
        },
      },
    );
    const { uid } = await created.json();

    await page.route(`**/api/v1/orgs/test/integrations/${uid}`, async (route) => {
      if (route.request().method() !== "GET") {
        await route.continue();

        return;
      }
      const response = await route.fetch();
      const body = await response.json();
      body.lastDeliveryError = {
        at: new Date().toISOString(),
        eventType: "incident.escalated",
        error: "Cannot send an empty message",
        httpStatusCode: 400,
      };
      await route.fulfill({ response, json: body });
    });

    await page.goto(`orgs/test/integrations/${uid}`);
    await expect(page.getByTestId("integration-last-error")).toBeVisible();
    await expect(page.getByTestId("integration-last-error")).toContainText(
      "Cannot send an empty message",
    );
  });
});
