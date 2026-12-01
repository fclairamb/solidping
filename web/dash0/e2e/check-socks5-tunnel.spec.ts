import { test, expect, API_BASE, type Page } from "./fixtures";
import { expandSection } from "./section-helpers";

// Coverage for spec 2026-12-01-02: the socks5 check type, and "Run through a
// tunnel" listing ssh and socks5 checks with their type badge.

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

test.describe("SOCKS5 check and tunnels", () => {
  test("creates a socks5 check through the form", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    await page.goto("orgs/test/checks/new?checkType=socks5");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const name = `E2E Proxy ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(name);
    await page.getByTestId("check-host-input").fill("proxy.acme.test");
    await page.getByTestId("check-username-input").fill("probe");
    await page.getByTestId("check-password-input").fill("s3cret");
    await page
      .getByTestId("check-socks5-test-target-input")
      .fill("intranet.acme.test:443");

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    const uid = page.url().match(/\/checks\/([0-9a-f-]{36})/)![1];

    const created = await getCheck(page, token, uid);
    expect(created.type).toBe("socks5");
    expect(created.config.host).toBe("proxy.acme.test");
    expect(created.config.testTarget).toBe("intranet.acme.test:443");
    // The password is a secret field: never echoed in the public config.
    expect(created.config.password).toBeUndefined();
  });

  test("a socks5 check is a tunnel candidate, with its type badge", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    const proxyName = `E2E Tunnel Proxy ${Date.now()}`;
    const proxy = await createCheck(page, token, {
      name: proxyName,
      slug: `e2e-tunnel-proxy-${Date.now()}`,
      type: "socks5",
      config: { host: "proxy.acme.test" },
    });

    await page.goto("orgs/test/checks/new?checkType=http");
    await expect(page.getByTestId("check-name-input")).toBeVisible();

    const checkName = `E2E Via Proxy ${Date.now()}`;
    await page.getByTestId("check-name-input").fill(checkName);
    await page
      .getByTestId("check-url-input")
      .fill("http://intranet.acme.test/health");

    await expandSection(page, "section-advanced-trigger");
    await page.getByTestId("check-tunnel-select").click();
    const option = page.getByRole("option", { name: proxyName, exact: true });
    await expect(option).toBeVisible();
    await expect(
      option.getByTestId("check-tunnel-option-type"),
    ).toHaveText("SOCKS5");
    await option.click();

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
    const uid = page.url().match(/\/checks\/([0-9a-f-]{36})/)![1];

    const created = await getCheck(page, token, uid);
    expect(created.config.tunnelCheckUid).toBe(proxy.uid);

    // The proxy's detail page lists the check dialing through it.
    await page.goto(`orgs/test/checks/${proxy.uid}`);
    await expect(page.getByTestId("check-tunnel-dependents")).toContainText(
      checkName,
    );
  });

  test("a route that loops is refused on the tunnel field", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    const stamp = Date.now();
    const first = await createCheck(page, token, {
      name: `E2E Loop A ${stamp}`,
      slug: `e2e-loop-a-${stamp}`,
      type: "socks5",
      config: { host: "a.acme.test" },
    });
    await createCheck(page, token, {
      name: `E2E Loop B ${stamp}`,
      slug: `e2e-loop-b-${stamp}`,
      type: "socks5",
      config: { host: "b.acme.test", tunnelCheckUid: first.uid },
    });

    await page.goto(`orgs/test/checks/${first.uid}/edit`);
    await page.waitForLoadState("networkidle");
    await expandSection(page, "section-advanced-trigger");
    await page.getByTestId("check-tunnel-select").click();
    // The check itself is never offered as its own tunnel.
    await expect(
      page.getByRole("option", { name: `E2E Loop A ${stamp}`, exact: true }),
    ).toHaveCount(0);
    await page
      .getByRole("option", { name: `E2E Loop B ${stamp}`, exact: true })
      .click();

    await page.getByTestId("check-submit-button").click();
    await expect(page.getByTestId("check-tunnel-section")).toContainText(
      "loops back on itself",
    );
  });
});
