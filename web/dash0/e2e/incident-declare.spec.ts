import { test, expect, API_BASE, uniqueStamp, getAuthToken } from "./fixtures";

// Declaring an incident from the incidents page (spec 2026-12-05-04).
test.describe("Declare an incident from the dashboard", () => {
  test("title only, refused empty title, and on a check", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
    const count = async () => {
      const r = await page.request.get(`${API_BASE}/api/v1/orgs/test/incidents?limit=1`, { headers });
      return ((await r.json()) as { pagination: { total: number } }).pagination.total;
    };

    await page.goto("orgs/test/incidents");
    await page.getByTestId("incidents-declare-button").click();
    await expect(page).toHaveURL(/\/incidents\/new/);

    // Empty title: refused, nothing created.
    const before = await count();
    await page.getByTestId("declare-incident-submit").click();
    await expect(page.getByTestId("declare-incident-error")).toBeVisible();
    expect(await count()).toBe(before);

    // Positive control: title only.
    const title = `E2E declared ${uniqueStamp()}`;
    await page.getByTestId("declare-incident-title").fill(title);
    await page.getByTestId("declare-incident-submit").click();
    await expect(page).toHaveURL(/\/incidents\/(?!new)[0-9a-f-]{36}/);
    await expect(page.getByTestId("incident-declared-info")).toContainText("Declared by a person");
    expect(await count()).toBe(before + 1);

    // On a check.
    const slug = `declare-${uniqueStamp()}`.toLowerCase();
    const checkResp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers,
      data: { name: `Declare check ${slug}`, slug, type: "http", config: { url: "https://example.com" }, period: "00:05:00" },
    });
    expect(checkResp.status()).toBe(201);
    await page.goto("orgs/test/incidents/new");
    const title2 = `E2E on check ${uniqueStamp()}`;
    await page.getByTestId("declare-incident-title").fill(title2);
    await page.getByTestId("declare-incident-target").click();
    await page.getByRole("option").nth(1).click();
    await page.getByTestId("declare-incident-check").click();
    await page.getByTestId(`check-picker-option-${slug}`).click();
    await page.getByTestId("declare-incident-submit").click();
    await expect(page).toHaveURL(/\/incidents\/(?!new)[0-9a-f-]{36}/);
    await expect(page.getByTestId("incident-check-link")).toContainText(`Declare check ${slug}`);
  });

  test("a viewer does not see the declare button", async ({ page }) => {
    const stamp = uniqueStamp();
    const password = "Strong-Pass-123!";
    const ownerEmail = `decl-owner-${stamp}@unknown.example`;
    const viewerEmail = `decl-viewer-${stamp}@unknown.example`;
    for (const email of [ownerEmail, viewerEmail]) {
      const resp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
        data: { email, password, name: "Declare Test" },
      });
      if (resp.status() !== 201) test.skip(true, `seed endpoint unavailable: ${resp.status()}`);
    }
    const ownerLogin = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email: ownerEmail, password },
    });
    const ownerSession = (await ownerLogin.json()) as { accessToken: string };
    const orgSlug = `decl-${stamp}`;
    const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerSession.accessToken}` },
      data: { name: `Decl Co ${stamp}`, slug: orgSlug },
    });
    expect(orgResp.status()).toBe(201);
    const ownerToken = ((await orgResp.json()) as { accessToken: string }).accessToken;
    const add = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/members`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { email: viewerEmail, role: "viewer" },
    });
    expect(add.status()).toBe(201);
    const viewerLogin = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: orgSlug, email: viewerEmail, password },
    });
    const session = (await viewerLogin.json()) as { accessToken: string; refreshToken?: string; expiresIn?: number };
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
      { accessToken: session.accessToken, refreshToken: session.refreshToken ?? "", expiresIn: session.expiresIn ?? 0, slug: orgSlug },
    );
    await page.goto(`orgs/${orgSlug}/incidents`);
    await expect(page.getByTestId("incidents-insights-button")).toBeVisible({ timeout: 10000 });
    await expect(page.getByTestId("incidents-declare-button")).toHaveCount(0);
  });
});
