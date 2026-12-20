import { test, expect, API_BASE, uniqueStamp } from "./fixtures";

// Spec 2026-12-16-33: an admin creates a read-only evidence token, sees it on
// the Compliance card, and the token reads the evidence API and nothing else.
// A plain member is not offered the token type.
//
// Runs in a throwaway org with throwaway users.
test.describe("Evidence token and API", () => {
  const PASSWORD = "Evidence-Api-Pass-123!";

  type Page = import("@playwright/test").Page;

  async function seedUser(page: Page, email: string): Promise<string> {
    const resp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
      data: { email, password: PASSWORD, name: email.split("@")[0] },
    });
    if (resp.status() !== 201) {
      test.skip(true, `test user-seed endpoint unavailable: ${resp.status()}`);
    }

    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email, password: PASSWORD },
    });
    expect(login.status()).toBe(200);

    return ((await login.json()) as { accessToken: string }).accessToken;
  }

  test("an admin creates an evidence token; a member is not offered it", async ({ page, browser }) => {
    const stamp = uniqueStamp();
    const ownerEmail = `evi-owner-${stamp}@unknown.example`;
    const memberEmail = `evi-member-${stamp}@unknown.example`;
    const slug = `evi-${stamp}`;

    const ownerToken = await seedUser(page, ownerEmail);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { name: `Evidence ${stamp}`, slug },
    });
    expect(createOrg.status()).toBe(201);
    const orgSession = (await createOrg.json()) as {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };
    const auth = { headers: { Authorization: `Bearer ${orgSession.accessToken}` } };

    await seedUser(page, memberEmail);
    const addMember = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/members`, {
      ...auth,
      data: { email: memberEmail, role: "user" },
    });
    expect(addMember.status()).toBe(201);

    await page.addInitScript(
      ({ accessToken, refreshToken, expiresIn, slug }) => {
        localStorage.setItem("solidping_session_token", accessToken);
        if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken);
        if (expiresIn) {
          localStorage.setItem("solidping_expires_at", String(Date.now() + expiresIn * 1000));
          localStorage.setItem("solidping_expires_in", String(expiresIn));
        }
        localStorage.setItem("solidping_org", slug);
      },
      {
        accessToken: orgSession.accessToken,
        refreshToken: orgSession.refreshToken ?? "",
        expiresIn: orgSession.expiresIn ?? 0,
        slug,
      },
    );

    // No evidence token yet on the Compliance card.
    await page.goto(`orgs/${slug}/organization/compliance`);
    await expect(page.getByTestId("evidence-api-card")).toBeVisible();
    await expect(page.getByTestId("evidence-tokens-empty")).toBeVisible();

    // The card leads to the token page.
    await page.getByTestId("evidence-api-tokens-link").click();
    await expect(page).toHaveURL(new RegExp(`/orgs/${slug}/account/tokens`));

    // Create an evidence token: one year is preselected.
    const tokenName = `collector-${stamp}`;
    await page.getByTestId("new-token-button").click();
    await page.getByTestId("token-name-input").fill(tokenName);
    await page.getByTestId("token-type-select").click();
    await page.getByTestId("token-type-evidence").click();
    await expect(page.getByTestId("token-type-evidence-hint")).toBeVisible();
    await expect(page.getByTestId("token-expiry-select")).toContainText("1 year");
    await page.getByTestId("token-create-button").click();

    const value = page.getByTestId("token-created-value");
    await expect(value).toBeVisible();
    const secret = (await value.textContent())?.trim() ?? "";
    await page.getByTestId("token-created-done").click();

    const row = page.locator(`[data-testid="token-row"][data-token-name=${JSON.stringify(tokenName)}]`);
    await expect(row.getByTestId("token-scope")).toHaveAttribute("data-scope", "evidence");

    // The token reads the evidence API, and nothing else.
    expect(secret).toMatch(/^pat_/);
    const bearer = { headers: { Authorization: `Bearer ${secret}` } };
    const index = await page.request.get(`${API_BASE}/api/v1/orgs/${slug}/evidence`, bearer);
    expect(index.status()).toBe(200);
    const checks = await page.request.get(`${API_BASE}/api/v1/orgs/${slug}/checks`, bearer);
    expect(checks.status()).toBe(403);
    expect(((await checks.json()) as { code: string }).code).toBe("EVIDENCE_TOKEN_FORBIDDEN");

    // The Compliance card lists it.
    await page.goto(`orgs/${slug}/organization/compliance`);
    const listed = page.locator(
      `[data-testid="evidence-token-row"][data-token-name=${JSON.stringify(tokenName)}]`,
    );
    await expect(listed).toBeVisible();
    await expect(listed).toContainText(ownerEmail);

    // A member is not offered the evidence type.
    const context = await browser.newContext();
    const member = await context.newPage();
    await member.goto(`orgs/${slug}/login`);
    await member.getByTestId("login-email").fill(memberEmail);
    await member.getByTestId("login-password").fill(PASSWORD);
    await member.getByTestId("login-submit").click();
    await member.waitForURL((url) => !url.pathname.endsWith("/login"));

    await member.goto(`orgs/${slug}/account/tokens`);
    await member.getByTestId("new-token-button").click();
    await expect(member.getByTestId("token-name-input")).toBeVisible();
    await expect(member.getByTestId("token-type-select")).toHaveCount(0);

    await context.close();
  });
});
