import { test, expect, API_BASE, uniqueStamp } from "./fixtures";
import type { Page } from "@playwright/test";

// Issue #1751: an optional username, set in Account > Profile and accepted at
// sign-in instead of the email.
//
// Every test seeds throwaway users: a username on the shared test@test.com
// account would leak into the other specs of the suite.
const PASSWORD = "Username-Pass-123!";

interface Session {
  accessToken: string;
  refreshToken?: string;
  expiresIn?: number;
  slug: string;
}

async function seedUserWithOrg(page: Page) {
  const stamp = uniqueStamp();
  const email = `acct-username-${stamp}@acme.example`;

  const createUserResp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password: PASSWORD, name: "Alice" },
  });
  expect(createUserResp.status()).toBe(201);

  const loginResp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { email, password: PASSWORD },
  });
  expect(loginResp.status()).toBe(200);
  const login = (await loginResp.json()) as { accessToken: string };

  const createOrgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${login.accessToken}` },
    data: { name: `Acme ${stamp}`, slug: `au1-${stamp}` },
  });
  expect(createOrgResp.status()).toBe(201);
  const org = (await createOrgResp.json()) as Session;

  return { email, username: `u-${stamp}`, org };
}

async function seedBrowserSession(page: Page, session: Session) {
  await page.addInitScript(
    ({ accessToken, refreshToken, expiresIn, slug }) => {
      // Only seed once: after an explicit logout the test must stay logged out.
      if (sessionStorage.getItem("e2e_seeded")) return;
      sessionStorage.setItem("e2e_seeded", "1");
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
      slug: session.slug,
    },
  );
}

async function setUsername(page: Page, session: Session, username: string) {
  const resp = await page.request.patch(`${API_BASE}/api/v1/auth/me`, {
    headers: { Authorization: `Bearer ${session.accessToken}` },
    data: { username },
  });
  expect(resp.status()).toBe(200);
}

test.describe("Account > Profile > Username", () => {
  test("sets a username, signs in with it, then removes it", async ({ page }) => {
    const { email, username, org } = await seedUserWithOrg(page);
    await seedBrowserSession(page, org);

    await page.goto(`orgs/${org.slug}/account/profile`);

    const field = page.getByTestId("profile-username");
    await expect(field).toHaveValue("");

    // A malformed name is refused without leaving the page.
    await field.fill("no spaces");
    await page.getByTestId("profile-username-save").click();
    await expect(page.getByTestId("profile-username-error")).toContainText("Enter 3 to 32");

    // A reserved one is refused by the server.
    await field.fill("Admin");
    await page.getByTestId("profile-username-save").click();
    await expect(page.getByTestId("profile-username-error")).toHaveText(
      "This username is reserved. Choose another one.",
    );

    // Upper case and spaces are accepted, and stored normalized.
    await field.fill(`  ${username.toUpperCase()} `);
    await page.getByTestId("profile-username-save").click();
    await expect(page.getByTestId("profile-username-saved")).toBeVisible();
    await expect(page.getByTestId("profile-username-error")).toHaveCount(0);
    await expect(field).toHaveValue(username);

    // Saving another card keeps what is being typed here.
    await field.fill("being-typed");
    await page.locator("#name").fill("Alice Renamed");
    const refreshed = page.waitForResponse(
      (resp) => resp.url().endsWith("/api/v1/auth/me") && resp.request().method() === "GET",
    );
    await page.locator("#name").press("Enter");
    await refreshed;
    await expect(field).toHaveValue("being-typed");

    // Sign out, then in with the username, in any case and with spaces.
    await page.evaluate(() => localStorage.clear());
    await page.goto(`orgs/${org.slug}/login`);
    await page.getByTestId("login-email").fill(` ${username.toUpperCase()} `);
    await page.getByTestId("login-password").fill(PASSWORD);
    await page.getByTestId("login-submit").click();
    await page.waitForURL((url) => !url.pathname.includes("login"), { timeout: 10000 });

    // An empty field removes it.
    await page.goto(`orgs/${org.slug}/account/profile`);
    await expect(field).toHaveValue(username);
    await field.fill("");
    await page.getByTestId("profile-username-save").click();
    await expect(page.getByTestId("profile-username-saved")).toContainText("Username removed");

    const byUsername = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email: username, password: PASSWORD },
    });
    expect(byUsername.status()).toBe(401);

    const byEmail = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email, password: PASSWORD },
    });
    expect(byEmail.status()).toBe(200);
  });

  test("a username already taken is refused inline", async ({ page }) => {
    const first = await seedUserWithOrg(page);
    await setUsername(page, first.org, first.username);

    const second = await seedUserWithOrg(page);
    await seedBrowserSession(page, second.org);

    await page.goto(`orgs/${second.org.slug}/account/profile`);
    await page.getByTestId("profile-username").fill(first.username.toUpperCase());
    await page.getByTestId("profile-username-save").click();
    await expect(page.getByTestId("profile-username-error")).toHaveText(
      "This username is already taken.",
    );
    await expect(page.getByTestId("profile-username-saved")).toHaveCount(0);
  });

  test("the forgot-password link carries an email, not a username", async ({ page }) => {
    await page.goto("orgs/test/login");

    const field = page.getByTestId("login-email");
    const link = page.getByTestId("login-forgot-password");

    await expect(page.locator('label[for="email"]')).toHaveText("Email or username");

    await field.fill("someone@acme.example");
    await expect(link).toHaveAttribute("href", /someone(@|%40)acme\.example/);

    await field.fill("someone");
    await expect(link).toHaveAttribute("href", /\/forgot-password/);
    await expect(link).not.toHaveAttribute("href", /someone/);
  });

  test("a super admin finds a user by username", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const { email, username, org } = await seedUserWithOrg(page);
    await setUsername(page, org, username);

    await page.goto("orgs/test/server/users");
    await page.getByTestId("users-search").fill(username);

    const row = page.getByRole("row", { name: new RegExp(email.replace(/[.+]/g, "\\$&")) });
    await expect(row.locator('[data-testid^="users-username-"]')).toHaveText(username);
  });
});
