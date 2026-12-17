import { test, expect, API_BASE, uniqueStamp } from "./fixtures";
import { generateTotp } from "./totp-utils";

// Spec 2026-12-13-10: an owner requires two-factor authentication for the
// whole organization; a member without a second factor still signs in, lands
// on the enrolment page, cannot open the checks, enrols TOTP and goes back.
//
// Everything runs in a throwaway org with throwaway users: turning the
// requirement on in the shared `test` org would lock every other spec out.
test.describe("Organization > require two-factor authentication", () => {
  const PASSWORD = "Org-2fa-Pass-123!";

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

  async function enrolTotpByApi(page: Page, token: string): Promise<void> {
    const auth = { Authorization: `Bearer ${token}` };
    const setup = await page.request.post(`${API_BASE}/api/v1/auth/2fa/setup`, {
      headers: auth,
      data: { currentPassword: PASSWORD },
    });
    expect(setup.status()).toBe(200);
    const { secret, setupToken } = (await setup.json()) as { secret: string; setupToken: string };

    const confirm = await page.request.post(`${API_BASE}/api/v1/auth/2fa/confirm`, {
      headers: auth,
      data: { code: generateTotp(secret), setupToken },
    });
    expect(confirm.status()).toBe(200);
  }

  async function seedBrowserSession(
    page: Page,
    session: { accessToken: string; refreshToken?: string; expiresIn?: number },
    slug: string,
  ) {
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
        accessToken: session.accessToken,
        refreshToken: session.refreshToken ?? "",
        expiresIn: session.expiresIn ?? 0,
        slug,
      },
    );
  }

  test("an owner requires 2FA and a member without it must enrol first", async ({
    page,
    browser,
  }) => {
    const stamp = uniqueStamp();
    const ownerEmail = `org2fa-owner-${stamp}@unknown.example`;
    const memberEmail = `org2fa-member-${stamp}@unknown.example`;
    const slug = `o2fa-${stamp}`;

    // The owner creates the org and adds the member.
    const ownerToken = await seedUser(page, ownerEmail);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { name: `Org 2FA ${stamp}`, slug },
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

    // Turning it on without a second factor of one's own is refused inline.
    await seedBrowserSession(page, orgSession, slug);
    await page.goto(`orgs/${slug}/organization/settings`);
    const toggle = page.getByTestId("require-two-factor-switch");
    await expect(toggle).toBeEnabled();
    await expect(page.getByTestId("require-two-factor-members")).toContainText("2");
    await toggle.click();
    await expect(page.getByTestId("require-two-factor-error")).toContainText(/your own account/i);
    await expect(toggle).not.toBeChecked();

    // With TOTP on the owner's account, it goes through.
    await enrolTotpByApi(page, orgSession.accessToken);
    await page.reload();
    await expect(page.getByTestId("require-two-factor-members")).toContainText("1");
    await page.getByTestId("require-two-factor-switch").click();
    await expect(page.getByTestId("require-two-factor-saved")).toBeVisible();
    await expect(page.getByTestId("require-two-factor-switch")).toBeChecked();

    // The member signs in, in a fresh browser context.
    const context = await browser.newContext();
    const member = await context.newPage();
    await member.goto(`orgs/${slug}/login`);
    await member.getByTestId("login-email").fill(memberEmail);
    await member.getByTestId("login-password").fill(PASSWORD);
    await member.getByTestId("login-submit").click();

    await member.waitForURL(new RegExp(`/orgs/${slug}/account/security\\?.*enroll=required`));
    await expect(member.getByTestId("two-factor-required-banner")).toContainText(`Org 2FA ${stamp}`);

    // The checks are out of reach: the page bounces back to enrolment.
    await member.goto(`orgs/${slug}/checks`);
    await member.waitForURL(new RegExp(`/orgs/${slug}/account/security\\?.*enroll=required`));
    await expect(member.getByTestId("two-factor-required-banner")).toBeVisible();

    // The API agrees.
    const memberToken = await member.evaluate(() => localStorage.getItem("solidping_session_token"));
    const checks = await member.request.get(`${API_BASE}/api/v1/orgs/${slug}/checks`, {
      headers: { Authorization: `Bearer ${memberToken}` },
    });
    expect(checks.status()).toBe(403);
    expect(((await checks.json()) as { code: string }).code).toBe("TWO_FACTOR_REQUIRED");

    // Enrol TOTP from the page.
    await member.getByTestId("2fa-enable-button").click();
    await member.getByTestId("2fa-current-password").fill(PASSWORD);
    await member.getByTestId("2fa-reauth-continue").click();
    const secret = await member.getByTestId("2fa-manual-secret").inputValue();
    await member.getByTestId("2fa-setup-code").fill(generateTotp(secret));
    await member.getByTestId("2fa-setup-confirm").click();
    await member.getByTestId("2fa-recovery-saved-checkbox").click();
    await member.getByTestId("2fa-recovery-done").click();

    // Back where the member was headed: the checks.
    await member.waitForURL(new RegExp(`/orgs/${slug}/checks`));
    await expect(member.getByTestId("two-factor-required-banner")).toHaveCount(0);

    await context.close();
  });

  // Spec 2026-12-17-01: the enrolment page leaves for its returnTo as soon as
  // /auth/me says no enrolment is needed. A "/\\host" value used to pass the
  // guard and the browser turned it into "//host": an open redirect.
  test("the enrolment page never leaves the app for a crafted returnTo", async ({
    page,
    baseURL,
  }) => {
    const stamp = uniqueStamp();
    const slug = `o2fr-${stamp}`;

    const userToken = await seedUser(page, `org2fa-ret-${stamp}@unknown.example`);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${userToken}` },
      data: { name: `Org 2FA Ret ${stamp}`, slug },
    });
    expect(createOrg.status()).toBe(201);
    const orgSession = (await createOrg.json()) as {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };
    await enrolTotpByApi(page, orgSession.accessToken);
    await seedBrowserSession(page, orgSession, slug);

    const appOrigin = new URL(baseURL ?? "http://localhost").origin;
    const security = `orgs/${slug}/account/security?enroll=required&returnTo=`;
    const leftForOrgHome = (url: URL) =>
      url.origin === appOrigin &&
      url.pathname.includes(`/orgs/${slug}`) &&
      !url.pathname.endsWith("/account/security");

    // A backslash host: dropped, the page lands on the org home instead.
    await page.goto(security + encodeURIComponent("/\\evil.example/x"));
    await page.waitForURL(leftForOrgHome);
    expect(new URL(page.url()).origin).toBe(appOrigin);

    // A tab after the slash, which the browser would strip into "//host".
    await page.goto(security + encodeURIComponent("/\t/evil.example/x"));
    await page.waitForURL(leftForOrgHome);
    expect(new URL(page.url()).origin).toBe(appOrigin);

    // Positive control: an in-app org path is followed.
    const checksPath = new URL(`orgs/${slug}/checks`, baseURL).pathname;
    await page.goto(security + encodeURIComponent(checksPath));
    await page.waitForURL((url) => url.origin === appOrigin && url.pathname === checksPath);
  });
});
