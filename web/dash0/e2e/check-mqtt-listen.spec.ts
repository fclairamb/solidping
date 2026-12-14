import { test, expect, API_BASE, type Page } from "./fixtures";

// Coverage for spec 2026-12-13-07: an `mqtt` check made usable by other
// checks, and `mqtt-listen` checks that listen through it.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function createCheck(
  page: Page,
  token: string,
  body: Record<string, unknown>,
): Promise<{ uid: string; slug: string }> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: body,
  });
  expect(resp.status()).toBe(201);
  const created = await resp.json();
  return { uid: created.uid, slug: created.slug };
}

async function getCheck(page: Page, token: string, uid: string) {
  const resp = await page.request.get(
    `${API_BASE}/api/v1/orgs/test/checks/${uid}`,
    { headers: { Authorization: `Bearer ${token}` } },
  );
  expect(resp.status()).toBe(200);
  return await resp.json();
}

test.describe("MQTT listening checks", () => {
  test("an mqtt check is made usable by other checks from its form", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    const broker = await createCheck(page, token, {
      name: `E2E Broker Switch ${Date.now()}`,
      slug: `e2e-broker-switch-${Date.now()}`,
      type: "mqtt",
      config: { host: "broker.acme.test" },
    });
    expect((await getCheck(page, token, broker.uid)).config.shareConnection).toBeUndefined();

    await page.goto(`orgs/test/checks/${broker.uid}/edit`);
    const toggle = page.getByTestId("check-mqtt-share-connection-switch");
    await expect(toggle).toBeVisible();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await toggle.click();
    await page.getByTestId("check-submit-button").click();

    await expect
      .poll(async () => (await getCheck(page, token, broker.uid)).config.shareConnection)
      .toBe(true);
  });

  test("a listening check is created through a broker check", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    const stamp = Date.now();
    const brokerName = `E2E Broker ${stamp}`;
    const broker = await createCheck(page, token, {
      name: brokerName,
      slug: `e2e-broker-${stamp}`,
      type: "mqtt",
      period: "00:05:00",
      config: { host: "broker.acme.test", shareConnection: true },
    });
    // Not a candidate: it does not share its connection.
    const plainName = `E2E Plain Broker ${stamp}`;
    await createCheck(page, token, {
      name: plainName,
      slug: `e2e-plain-broker-${stamp}`,
      type: "mqtt",
      config: { host: "plain.acme.test" },
    });

    await page.goto("orgs/test/checks/new?checkType=mqtt-listen");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const listenName = `E2E Boiler Temperature ${stamp}`;
    await page.getByTestId("check-name-input").fill(listenName);

    await page.getByTestId("check-mqtt-listen-broker-select").click();
    await expect(
      page.getByRole("option", { name: new RegExp(brokerName) }),
    ).toBeVisible();
    await expect(
      page.getByRole("option", { name: new RegExp(plainName) }),
    ).toHaveCount(0);
    await page.getByRole("option", { name: new RegExp(brokerName) }).click();

    await page.getByTestId("check-topic-input").fill("sensors/boiler/temperature");

    // The default interval is under three periods of the broker check
    // (5 minutes): the form warns, and the warning goes at 15 minutes.
    const warning = page.getByTestId("check-listen-period-warning");
    await expect(warning).toBeVisible({ timeout: 10000 });
    await page.getByTestId("check-period-input").fill("15");
    await expect(warning).toHaveCount(0, { timeout: 10000 });

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    const uid = page.url().match(/\/checks\/([0-9a-f-]{36})/)![1];

    const created = await getCheck(page, token, uid);
    expect(created.type).toBe("mqtt-listen");
    expect(created.config.brokerCheckUid).toBe(broker.uid);
    expect(created.config.topic).toBe("sensors/boiler/temperature");
    expect(created.period).toBe("00:15:00");

    // The listening check names its broker check.
    await expect(page.getByTestId("mqtt-listen-source-card")).toContainText(
      brokerName,
    );

    // The broker check lists the checks that listen through it.
    await page.goto(`orgs/test/checks/${broker.uid}`);
    const shared = page.getByTestId("mqtt-shared-connection-card");
    await expect(shared).toBeVisible();
    await expect(page.getByTestId("mqtt-listener-list")).toContainText(listenName);
    await expect(page.getByTestId("mqtt-listener-list")).toContainText(
      "sensors/boiler/temperature",
    );

    // A broker check in use cannot be deleted, and the dashboard says which
    // check uses it.
    await page.getByTestId("check-more-actions").click();
    await page.getByTestId("check-delete-item").click();
    await expect(page.getByTestId("delete-check-dialog")).toBeVisible();
    await page.getByTestId("delete-check-confirm").click();
    await expect(page.locator("[data-sonner-toaster]")).toContainText(
      "used as a broker check by other checks",
    );
    expect((await getCheck(page, token, broker.uid)).uid).toBe(broker.uid);

    // Editing the listening check keeps its configuration.
    await page.goto(`orgs/test/checks/${uid}/edit`);
    await expect(page.getByTestId("check-topic-input")).toHaveValue(
      "sensors/boiler/temperature",
    );
    await page.getByTestId("check-topic-input").fill("sensors/+/temperature");
    await page.getByTestId("check-submit-button").click();
    await expect
      .poll(async () => (await getCheck(page, token, uid)).config.topic)
      .toBe("sensors/+/temperature");
    expect((await getCheck(page, token, uid)).config.brokerCheckUid).toBe(broker.uid);
  });
});
