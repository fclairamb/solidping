import { test, expect, API_BASE, type Page } from "./fixtures";

// Issue #1410: an mqtt check takes its broker from an MQTT integration
// (`connectionUid`) instead of repeating host, credentials and TLS, and the
// integration cannot be deleted while checks use it.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

test.describe("mqtt check from an MQTT integration", () => {
  test("picks the integration, then the integration's delete names the check", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const stamp = Date.now();

    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/integrations`, {
      headers,
      data: {
        type: "mqtt",
        name: `E2E Acme broker ${stamp}`,
        settings: {
          broker_url: "mqtts://broker.acme.com",
          username: "acme",
          password: "e2e-broker-secret",
        },
      },
    });
    expect(created.status(), await created.text()).toBe(201);
    const integration = await created.json();

    let checkUid = "";
    try {
      await page.goto("orgs/test/checks/new?checkType=mqtt");
      await expect(page.getByTestId("check-name-input")).toBeVisible();

      const checkName = `E2E MQTT from integration ${stamp}`;
      await page.getByTestId("check-name-input").fill(checkName);
      await expect(page.getByTestId("check-host-input")).toBeVisible();

      await page.getByTestId("check-mqtt-broker-integration").click();
      await expect(page.getByTestId("check-host-input")).toHaveCount(0);
      await expect(page.getByTestId("check-password-input")).toHaveCount(0);

      await page.getByTestId("check-mqtt-connection-select").click();
      await page.getByTestId(`check-mqtt-connection-option-${integration.uid}`).click();
      await page.getByTestId("check-topic-input").fill("acme/health");

      await page.getByTestId("check-submit-button").click();
      await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
      checkUid = page.url().match(/\/checks\/([0-9a-f-]{36})/)![1];

      const check = await (
        await page.request.get(`${API_BASE}/api/v1/orgs/test/checks/${checkUid}`, { headers })
      ).json();
      expect(check.config.connectionUid).toBe(integration.uid);
      expect(check.config.topic).toBe("acme/health");
      for (const key of ["host", "port", "username", "password", "tls", "verifySsl"]) {
        expect(check.config).not.toHaveProperty(key);
      }

      // Deleting the integration is refused, and the toast names the check.
      await page.goto(`orgs/test/integrations/${integration.uid}`);
      await page.getByTestId("integration-delete").click();
      const dialog = page.getByRole("alertdialog");
      await expect(dialog).toBeVisible();
      await dialog.getByRole("button", { name: /delete/i }).click();

      await expect(page.locator("[data-sonner-toaster]")).toContainText(checkName, { timeout: 10000 });
      expect(page.url()).toContain(`/integrations/${integration.uid}`);

      const still = await page.request.get(
        `${API_BASE}/api/v1/orgs/test/integrations/${integration.uid}`,
        { headers },
      );
      expect(still.status()).toBe(200);
    } finally {
      if (checkUid) {
        await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${checkUid}`, { headers });
      }
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/integrations/${integration.uid}`, {
        headers,
      });
    }
  });
});
