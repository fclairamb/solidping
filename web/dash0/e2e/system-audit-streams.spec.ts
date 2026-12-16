import { test, expect, API_BASE, uniqueStamp, getAuthToken, type Page } from "./fixtures";

// Spec 2026-12-16-07 §4: the read-only "Audit streams" tab of the server
// section lists the server-wide audit streams the environment configures. The
// E2E side-car sets SP_AUDIT_SYSLOG_HOST (plain TCP to a port nobody listens
// on), so a syslog stream is configured; it is delivering or failing
// depending on whether it had events to send yet. An org admin who is not a
// super admin reaches neither the tab nor the API.

const password = "Strong-Pass-123!";

async function openTab(page: Page) {
  await page.getByTestId("user-menu-button").click();
  await page.getByTestId("server-settings-link").click();
  await page.waitForURL(/\/server\/web/, { timeout: 10_000 });
  await page.getByRole("link", { name: "Audit streams" }).click();
  await page.waitForURL(/\/server\/audit-streams$/);
}

test.describe("Server-wide audit streams", () => {
  test("a super admin sees the configured syslog stream and its state", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.waitForLoadState("networkidle");

    const token = await getAuthToken(page);
    const resp = await page.request.get(`${API_BASE}/api/v1/system/audit-streams`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    expect(resp.status()).toBe(200);
    const body = (await resp.json()) as { data: { sink: string; status: { state: string } }[] };

    await openTab(page);
    await expect(page.getByTestId("system-audit-streams")).toBeVisible();

    const syslog = body.data.find((s) => s.sink === "syslog");
    test.skip(!syslog, "the server under test has no SP_AUDIT_SYSLOG_HOST");

    const card = page.getByTestId("system-audit-stream-syslog");
    await expect(card).toBeVisible();
    await expect(card.getByTestId("system-audit-stream-title")).toHaveText("Syslog");
    await expect(card.getByTestId("system-audit-stream-categories")).not.toBeEmpty();
    await expect(card.getByTestId("audit-stream-state")).toHaveAttribute(
      "data-state",
      /^(active|failing)$/,
    );
    await expect(card.getByTestId("audit-stream-pending-count")).toBeVisible();
    // No test and no skip on a server-wide stream.
    await expect(card.getByTestId("audit-stream-test")).toHaveCount(0);
    await expect(card.getByTestId("audit-stream-skip")).toHaveCount(0);

    // Retry now shows only while failing, and makes the stream due.
    if ((await card.getByTestId("audit-stream-state").getAttribute("data-state")) === "failing") {
      const retried = page.waitForResponse(
        (r) => r.url().endsWith("/api/v1/system/audit-streams/syslog/retry") && r.request().method() === "POST",
      );
      await card.getByTestId("system-audit-stream-retry").click();
      expect((await retried).status()).toBe(204);
    } else {
      await expect(card.getByTestId("system-audit-stream-retry")).toHaveCount(0);
    }
  });

  test("an org admin who is not a super admin reaches neither the tab nor the API", async ({
    page,
  }) => {
    const stamp = uniqueStamp();
    const email = `audit-streams-${stamp}@unknown.example`;
    const seeded = await page.request.post(`${API_BASE}/api/v1/test/users`, {
      data: { email, password, name: email },
    });
    if (seeded.status() !== 201) {
      test.skip(true, `test user-seed endpoint unavailable: ${seeded.status()}`);
    }

    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email, password },
    });
    expect(login.status()).toBe(200);
    const first = (await login.json()) as { accessToken: string };

    const orgSlug = `streams-${stamp}`;
    const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${first.accessToken}` },
      data: { name: `Streams ${stamp}`, slug: orgSlug },
    });
    expect(orgResp.status()).toBe(201);
    const session = (await orgResp.json()) as {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };

    const api = await page.request.get(`${API_BASE}/api/v1/system/audit-streams`, {
      headers: { Authorization: `Bearer ${session.accessToken}` },
    });
    expect(api.status()).toBe(403);

    const retry = await page.request.post(`${API_BASE}/api/v1/system/audit-streams/syslog/retry`, {
      headers: { Authorization: `Bearer ${session.accessToken}` },
    });
    expect(retry.status()).toBe(403);

    await page.addInitScript(
      ({ accessToken, refreshToken, expiresIn, slug }) => {
        localStorage.setItem("solidping_session_token", accessToken as string);
        if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken as string);
        if (expiresIn) {
          localStorage.setItem("solidping_expires_at", String(Date.now() + Number(expiresIn) * 1000));
          localStorage.setItem("solidping_expires_in", String(expiresIn));
        }
        localStorage.setItem("solidping_org", slug as string);
      },
      {
        accessToken: session.accessToken,
        refreshToken: session.refreshToken ?? "",
        expiresIn: session.expiresIn ?? 0,
        slug: orgSlug,
      },
    );

    await page.goto(`orgs/${orgSlug}/server/audit-streams`);
    await page.waitForURL((url) => !url.pathname.includes("/server/"));
    await expect(page.getByTestId("system-audit-streams")).toHaveCount(0);
  });
});
