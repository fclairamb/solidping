import { test, expect, API_BASE, uniqueStamp } from "./fixtures";

// Issue #1726: a self-hosted server sends no email to the published
// admin@solidping.io, and the dashboard says so to whoever still has it.
const SEED_EMAIL = "admin@solidping.io";
const PASSWORD = "Seed-Banner-123!";

test("the seed address banner leads to the profile page and goes away with the address", async ({
  page,
}) => {
  const stamp = uniqueStamp();

  // The address is a constant, so a previous attempt that failed half-way may
  // have left the account behind: signing in to it is just as good.
  const created = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email: SEED_EMAIL, password: PASSWORD, name: "Seed Admin" },
  });
  test.skip(created.status() === 404, "test user-seed endpoint unavailable");

  const loginResp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { email: SEED_EMAIL, password: PASSWORD },
  });
  expect(loginResp.status()).toBe(200);
  const login = (await loginResp.json()) as { accessToken: string };

  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${login.accessToken}` },
    data: { name: `Seed Banner ${stamp}`, slug: `sb1-${stamp}` },
  });
  expect(orgResp.status()).toBe(201);
  const org = (await orgResp.json()) as { slug: string; accessToken: string; refreshToken?: string };

  await page.addInitScript(
    ({ accessToken, refreshToken, slug }) => {
      if (sessionStorage.getItem("e2e_seeded")) return;
      sessionStorage.setItem("e2e_seeded", "1");
      localStorage.setItem("solidping_session_token", accessToken);
      if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken);
      localStorage.setItem("solidping_org", slug);
    },
    { accessToken: org.accessToken, refreshToken: org.refreshToken ?? "", slug: org.slug },
  );

  // A phone-sized viewport: the banner must not widen the page.
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto(`orgs/${org.slug}`);
  await expect(page.getByTestId("seed-email-banner")).toBeVisible();
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
  ).toBe(true);

  await page.getByTestId("seed-email-banner-link").click();
  await expect(page).toHaveURL(new RegExp(`/orgs/${org.slug}/account/profile`));
  await expect(page.getByTestId("profile-current-email")).toHaveText(SEED_EMAIL);
  await expect(page.getByTestId("seed-email-banner")).toBeVisible();

  await page.getByTestId("profile-new-email").fill(`seed-banner-${stamp}@unknown.example`);
  await page.getByTestId("profile-email-password").fill(PASSWORD);
  await page.getByTestId("profile-change-email").click();
  await expect(page.getByTestId("profile-email-saved")).toBeVisible();

  // No reload: the banner follows the signed-in user.
  await expect(page.getByTestId("seed-email-banner")).toHaveCount(0);
});
