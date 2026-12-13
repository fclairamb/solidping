import { test, expect, API_BASE, uniqueStamp } from "./fixtures";

// Spec 2026-12-13-11: an org admin opens the access review from the members
// page, sees a row per member, exports it as CSV, marks the review done and
// sees "Last review" update. A plain `user` sees Permission Denied.
//
// Runs in a throwaway org with throwaway users.
test.describe("Organization > access review", () => {
  const PASSWORD = "Access-Review-Pass-123!";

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

  test("an admin reviews, exports and completes; a user is denied", async ({ page, browser }) => {
    const stamp = uniqueStamp();
    const ownerEmail = `ar-owner-${stamp}@unknown.example`;
    const memberEmail = `ar-member-${stamp}@unknown.example`;
    const slug = `ar-${stamp}`;

    const ownerToken = await seedUser(page, ownerEmail);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { name: `Access Review ${stamp}`, slug },
    });
    expect(createOrg.status()).toBe(201);
    const orgSession = (await createOrg.json()) as {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };

    await seedUser(page, memberEmail);
    const addMember = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/members`, {
      headers: { Authorization: `Bearer ${orgSession.accessToken}` },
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

    // From the members page to the report.
    await page.goto(`orgs/${slug}/organization/members`);
    await page.getByTestId("access-review-link").click();
    await page.waitForURL(new RegExp(`/orgs/${slug}/organization/access-review`));

    await expect(page.getByTestId("access-review-row")).toHaveCount(2);
    await expect(page.getByTestId("access-review-last")).toContainText(/never reviewed/i);
    await expect(page.getByTestId("access-review-no-2fa-count")).toHaveText("2");
    await expect(page.getByTestId("access-review-2fa-off").first()).toBeVisible();

    // CSV export.
    const [download] = await Promise.all([
      page.waitForEvent("download"),
      page.getByTestId("access-review-export-csv").click(),
    ]);
    expect(download.suggestedFilename()).toMatch(
      new RegExp(`^access-review-${slug}-\\d{4}-\\d{2}-\\d{2}\\.csv$`),
    );

    // Mark the review done.
    await page.getByTestId("access-review-complete").click();
    await page.getByTestId("access-review-note").fill("quarterly review");
    await page.getByTestId("access-review-confirm").click();
    await expect(page.getByTestId("access-review-last")).toContainText(ownerEmail);

    // A plain user is denied, not redirected.
    const context = await browser.newContext();
    const member = await context.newPage();
    await member.goto(`orgs/${slug}/login`);
    await member.getByTestId("login-email").fill(memberEmail);
    await member.getByTestId("login-password").fill(PASSWORD);
    await member.getByTestId("login-submit").click();
    await member.waitForURL((url) => !url.pathname.endsWith("/login"));

    await member.goto(`orgs/${slug}/organization/access-review`);
    await expect(member.getByTestId("permission-denied")).toBeVisible();
    await expect(member).toHaveURL(new RegExp(`/orgs/${slug}/organization/access-review`));

    await context.close();
  });
});
