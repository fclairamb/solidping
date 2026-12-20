import { test, expect, API_BASE, uniqueStamp } from "./fixtures";
import { generateTotp } from "./totp-utils";

// Spec 2026-12-20-02: on an organization that requires two-factor
// authentication, a member whose only second factor is a passkey and who signs
// in with the password is asked for the passkey before reaching the org. The
// passkey comes from a Chromium virtual authenticator (CDP WebAuthn domain).
test.describe("Organization > require two-factor authentication > passkey step-up", () => {
  const PASSWORD = "Org-2fa-Pk-Pass-123!";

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

  type CDPSession = import("@playwright/test").CDPSession;

  async function addVirtualAuthenticator(
    page: Page,
  ): Promise<{ cdp: CDPSession; authenticatorId: string }> {
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("WebAuthn.enable");
    const { authenticatorId } = await cdp.send("WebAuthn.addVirtualAuthenticator", {
      options: {
        protocol: "ctap2",
        transport: "internal",
        hasResidentKey: true,
        hasUserVerification: true,
        isUserVerified: true,
        automaticPresenceSimulation: true,
      },
    });
    return { cdp, authenticatorId };
  }

  async function passwordSignIn(page: Page, slug: string, email: string): Promise<void> {
    await page.goto(`orgs/${slug}/login`);
    await page.getByTestId("login-email").fill(email);
    await page.getByTestId("login-password").fill(PASSWORD);
    await page.getByTestId("login-submit").click();
  }

  test("a passkey-only member who signs in with the password confirms the passkey", async ({
    page,
    browser,
  }) => {
    const stamp = uniqueStamp();
    const ownerEmail = `org2fapk-owner-${stamp}@unknown.example`;
    const memberEmail = `org2fapk-member-${stamp}@unknown.example`;
    const slug = `o2pk-${stamp}`;

    // The owner creates the org, adds the member, enrols TOTP and turns the
    // requirement on.
    const ownerToken = await seedUser(page, ownerEmail);
    const createOrg = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { name: `Org 2FA PK ${stamp}`, slug },
    });
    expect(createOrg.status()).toBe(201);
    const orgToken = ((await createOrg.json()) as { accessToken: string }).accessToken;
    const owner = { Authorization: `Bearer ${orgToken}` };

    await seedUser(page, memberEmail);
    const addMember = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/members`, {
      headers: owner,
      data: { email: memberEmail, role: "user" },
    });
    expect(addMember.status()).toBe(201);

    const setup = await page.request.post(`${API_BASE}/api/v1/auth/2fa/setup`, {
      headers: owner,
      data: { currentPassword: PASSWORD },
    });
    expect(setup.status()).toBe(200);
    const { secret, setupToken } = (await setup.json()) as { secret: string; setupToken: string };
    const confirm = await page.request.post(`${API_BASE}/api/v1/auth/2fa/confirm`, {
      headers: owner,
      data: { code: generateTotp(secret), setupToken },
    });
    expect(confirm.status()).toBe(200);

    const requireIt = await page.request.patch(`${API_BASE}/api/v1/orgs/${slug}/settings`, {
      headers: owner,
      data: { requireTwoFactor: true },
    });
    expect(requireIt.status()).toBe(200);

    // The member signs in with the password, has no factor yet, and adds a
    // passkey from the enrolment page.
    const context = await browser.newContext();
    const member = await context.newPage();
    const device = await addVirtualAuthenticator(member);
    await passwordSignIn(member, slug, memberEmail);
    await member.waitForURL(new RegExp(`/orgs/${slug}/account/security\\?.*enroll=required`));

    await member.getByTestId("passkey-add-button").click();
    await member.getByTestId("passkey-current-password").fill(PASSWORD);
    await member.getByTestId("passkey-reauth-continue").click();

    // The passkey exists, but this session was opened by the password: the
    // page asks for the passkey, and confirming it goes on to the org.
    const banner = member.getByTestId("two-factor-step-up-banner");
    await expect(banner).toContainText(`Org 2FA PK ${stamp}`);
    await member.getByTestId("two-factor-step-up-button").click();
    await member.waitForURL((url) => url.pathname.includes(`/orgs/${slug}`) && !url.pathname.endsWith("/account/security"));

    // A later password sign-in, in a fresh browser holding the same passkey,
    // is asked for the passkey again.
    const { credentials } = await device.cdp.send("WebAuthn.getCredentials", {
      authenticatorId: device.authenticatorId,
    });
    expect(credentials.length).toBeGreaterThan(0);
    await context.close();

    const laterContext = await browser.newContext();
    const later = await laterContext.newPage();
    const laterDevice = await addVirtualAuthenticator(later);

    // The passkey joins the authenticator after the password sign-in: the
    // login page's autofill ceremony would otherwise sign in with it.
    await passwordSignIn(later, slug, memberEmail);
    await later.waitForURL(new RegExp(`/orgs/${slug}/account/security\\?.*enroll=step-up`));
    const laterBanner = later.getByTestId("two-factor-step-up-banner");
    await expect(laterBanner).toBeVisible();
    for (const credential of credentials) {
      await laterDevice.cdp.send("WebAuthn.addCredential", {
        authenticatorId: laterDevice.authenticatorId,
        credential,
      });
    }

    const passwordToken = await later.evaluate(() => localStorage.getItem("solidping_session_token"));
    const refused = await later.request.get(`${API_BASE}/api/v1/orgs/${slug}/checks`, {
      headers: { Authorization: `Bearer ${passwordToken}` },
    });
    expect(refused.status()).toBe(403);
    expect(((await refused.json()) as { code: string }).code).toBe("TWO_FACTOR_STEP_UP_REQUIRED");

    // The checks bounce to the prompt, which leads back to them.
    await later.goto(`orgs/${slug}/checks`);
    await later.waitForURL(new RegExp(`/orgs/${slug}/account/security\\?.*enroll=step-up`));
    await later.getByTestId("two-factor-step-up-button").click();
    await later.waitForURL(new RegExp(`/orgs/${slug}/checks`));
    await expect(laterBanner).toHaveCount(0);

    const steppedToken = await later.evaluate(() => localStorage.getItem("solidping_session_token"));
    const allowed = await later.request.get(`${API_BASE}/api/v1/orgs/${slug}/checks`, {
      headers: { Authorization: `Bearer ${steppedToken}` },
    });
    expect(allowed.status()).toBe(200);

    await laterContext.close();
  });
});
