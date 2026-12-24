import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// The dashboard's "Recent failures" card (spec 2026-12-24-01, GitHub issue
// #1745): a check that failed and recovered before its confirmation period
// shows with its reason, although no incident opened. Runs against the real
// server, on an org of its own.

interface FailuresOrg {
  slug: string;
  token: string;
}

const BLIP = "Billing database";
// What a heartbeat reporting `down` gives as its reason.
const REASON = "Heartbeat reported failure";

async function seedFailuresOrg(page: Page): Promise<FailuresOrg> {
  const stamp = uniqueStamp();
  const password = "Strong-Pass-123!";
  const email = `dash-failures-${stamp}@unknown.example`;
  const user = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Dashboard Failures" },
  });
  if (user.status() !== 201) test.skip(true, `seed endpoint unavailable: ${user.status()}`);

  const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, { data: { email, password } });
  const loginSession = (await login.json()) as { accessToken: string };
  const slug = `dfa-${stamp}`;
  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${loginSession.accessToken}` },
    data: { name: `Failures Co ${stamp}`, slug },
  });
  expect(orgResp.status()).toBe(201);
  const token = ((await orgResp.json()) as { accessToken: string }).accessToken;
  const headers = { Authorization: `Bearer ${token}` };

  const hbToken = `e2e-failures-${stamp}`;
  const created = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/checks`, {
    headers,
    data: {
      name: BLIP,
      type: "heartbeat",
      config: { token: hbToken },
      period: "01:00:00",
      // Long enough for the failure below to recover before any incident.
      confirmationPeriodSeconds: 600,
      recoveryPeriodSeconds: 0,
    },
  });
  expect(created.status()).toBe(201);
  const check = (await created.json()) as { uid: string };

  for (const query of ["status=down", "status=up"]) {
    const beat = await page.request.get(
      `${API_BASE}/api/v1/heartbeat/${slug}/${check.uid}?token=${hbToken}&${query}`,
    );
    expect(beat.status()).toBe(200);
  }

  // Sign in to the new org.
  const orgLogin = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: slug, email, password },
  });
  const session = (await orgLogin.json()) as { accessToken: string; refreshToken?: string; expiresIn?: number };
  await page.addInitScript(
    ({ accessToken, refreshToken, expiresIn, orgSlug }) => {
      localStorage.setItem("solidping_session_token", accessToken as string);
      if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken as string);
      if (expiresIn) {
        localStorage.setItem("solidping_expires_at", String(Date.now() + Number(expiresIn) * 1000));
        localStorage.setItem("solidping_expires_in", String(expiresIn));
      }
      localStorage.setItem("solidping_org", orgSlug as string);
    },
    {
      accessToken: session.accessToken,
      refreshToken: session.refreshToken ?? "",
      expiresIn: session.expiresIn ?? 0,
      orgSlug: slug,
    },
  );

  return { slug, token };
}

test.describe("Dashboard recent failures", () => {
  test("a recovered blip shows, opens its result and follows the filters", async ({ page }) => {
    const org = await seedFailuresOrg(page);
    await page.goto(`orgs/${org.slug}`);

    const row = page.getByTestId("recent-failure-row");
    await expect(row).toHaveCount(1, { timeout: 15000 });
    await expect(row).toContainText(BLIP);
    await expect(row).toContainText(REASON);
    await expect(page.getByTestId("recent-failure-total")).toContainText("1 failed run");
    await expect(page.getByTestId("recent-failure-status")).toHaveText("Up");
    await expect(page.getByTestId("recent-failure-incident")).toHaveCount(0);

    const incidents = await page.request.get(`${API_BASE}/api/v1/orgs/${org.slug}/incidents`, {
      headers: { Authorization: `Bearer ${org.token}` },
    });
    expect(((await incidents.json()) as { data?: unknown[] }).data ?? []).toHaveLength(0);

    // The whole row toggles, not only the chevron.
    const toggle = page.getByTestId("recent-failure-toggle");
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await page.getByTestId("recent-failure-total").click();
    await expect(toggle).toHaveAttribute("aria-expanded", "true");

    await page.getByTestId("recent-failures").screenshot({ path: "/tmp/rf-desktop.png" });
    await page.getByTestId("recent-failure-run").click();
    await expect(page).toHaveURL(new RegExp(`/orgs/${org.slug}/checks/[^/]+/results/[^/?]+`));

    // A dashboard filter that excludes the check removes the row.
    await page.goto(`orgs/${org.slug}?type=dns`);
    await expect(page.getByTestId("dashboard-no-match")).toBeVisible({ timeout: 15000 });
    await expect(page.getByTestId("recent-failure-row")).toHaveCount(0);
    await page.goto(`orgs/${org.slug}?type=heartbeat`);
    await expect(page.getByTestId("recent-failure-row")).toHaveCount(1, { timeout: 15000 });
  });

  test("does not scroll sideways on a 360px phone", async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 780 });
    const org = await seedFailuresOrg(page);
    await page.goto(`orgs/${org.slug}`);

    const row = page.getByTestId("recent-failure-row");
    await expect(row).toContainText("1×", { timeout: 15000 });
    await page.getByTestId("recent-failure-toggle").click();
    await expect(page.getByTestId("recent-failure-run")).toBeVisible();

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    await page.getByTestId("recent-failures").screenshot({ path: "/tmp/rf-phone.png" });
  });
});
