import { test, expect, API_BASE, DASH_BASE, uniqueStamp, type Page } from "./fixtures";

// The dashboard's filter bar (spec 2026-12-18-12, GitHub issue #1556): the
// checks page's bar, in the URL, scoping the checks list, the banner and the
// tiles. Runs against the real server, on an org of its own with two groups,
// so the list and the numbers come from the same filtered queries as in
// production.

interface FiltersOrg {
  slug: string;
  token: string;
}

// Two groups (Production: 2 checks, Staging: 3) and one ungrouped check.
const PRODUCTION = ["Prod API", "Prod Web"];
const STAGING = ["Staging API", "Staging Web", "Staging DB"];
const UNGROUPED = ["Loose DNS"];
const ALL_CHECKS = PRODUCTION.length + STAGING.length + UNGROUPED.length;

async function seedFiltersOrg(page: Page): Promise<FiltersOrg> {
  const stamp = uniqueStamp();
  const password = "Strong-Pass-123!";
  const email = `dash-filters-${stamp}@unknown.example`;
  const user = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Dashboard Filters" },
  });
  if (user.status() !== 201) test.skip(true, `seed endpoint unavailable: ${user.status()}`);

  const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, { data: { email, password } });
  const loginSession = (await login.json()) as { accessToken: string };
  const slug = `dfl-${stamp}`;
  const orgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${loginSession.accessToken}` },
    data: { name: `Filters Co ${stamp}`, slug },
  });
  expect(orgResp.status()).toBe(201);
  const token = ((await orgResp.json()) as { accessToken: string }).accessToken;
  const headers = { Authorization: `Bearer ${token}` };

  const group = async (name: string, groupSlug: string) => {
    const r = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/check-groups`, {
      headers,
      data: { name, slug: groupSlug },
    });
    expect(r.status()).toBe(201);
    return ((await r.json()) as { uid: string }).uid;
  };
  const production = await group("Production", "production");
  const staging = await group("Staging", "staging");

  const check = async (name: string, checkGroupUid?: string) => {
    const r = await page.request.post(`${API_BASE}/api/v1/orgs/${slug}/checks`, {
      headers,
      data: {
        name,
        type: "http",
        config: { url: `https://${name.toLowerCase().replace(/ /g, "-")}.example.com` },
        period: "01:00:00",
        ...(checkGroupUid ? { checkGroupUid } : {}),
      },
    });
    expect(r.status()).toBe(201);
  };
  for (const name of PRODUCTION) await check(name, production);
  for (const name of STAGING) await check(name, staging);
  for (const name of UNGROUPED) await check(name);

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

test.describe("Dashboard filters", () => {
  test("a group narrows the rows and the numbers, survives a reload and resets", async ({ page }) => {
    const org = await seedFiltersOrg(page);
    await page.goto(`orgs/${org.slug}`);

    const rows = page.getByTestId("glance-row");
    await expect(rows).toHaveCount(ALL_CHECKS, { timeout: 15000 });
    await expect(page.getByTestId("dashboard-filtered-badge")).toHaveCount(0);

    await page.getByTestId("group-filter").click();
    await page.getByTestId("group-filter-option-production").click();
    await page.keyboard.press("Escape");

    await expect(page).toHaveURL(/[?&]group=production\b/);
    await expect(rows).toHaveCount(PRODUCTION.length);
    for (const name of PRODUCTION) await expect(page.getByTestId("checks-glance")).toContainText(name);
    await expect(page.getByTestId("checks-glance")).not.toContainText(STAGING[0]);
    // The numbers follow the rows: the card's total and the monitored tile.
    await expect(page.getByTestId("checks-glance-count")).toHaveText(String(PRODUCTION.length));
    await expect(page.getByTestId("kpi-tile-monitored")).toContainText(String(PRODUCTION.length));
    await expect(page.getByTestId("dashboard-filtered-badge")).toBeVisible();
    // Active incidents stay org-wide and say so.
    await expect(page.getByTestId("kpi-tile-incidents")).toContainText("all checks");

    // The tiles carry the filter to the checks page.
    const downHref = await page.getByTestId("kpi-tile-down").getAttribute("href");
    expect(downHref).toContain("status=down");
    expect(downHref).toContain("group=production");

    // A reload keeps it.
    await page.reload();
    await expect(page).toHaveURL(/[?&]group=production\b/);
    await expect(rows).toHaveCount(PRODUCTION.length, { timeout: 15000 });

    // Reset brings every row back.
    await page.getByTestId("reset-filters").click();
    await expect(rows).toHaveCount(ALL_CHECKS);
    await expect(page).not.toHaveURL(/[?&]group=/);
    await expect(page.getByTestId("dashboard-filtered-badge")).toHaveCount(0);
    await expect(page.getByTestId("checks-glance-count")).toHaveText(String(ALL_CHECKS));
  });

  test("the Down tile opens the checks page with the same group filter", async ({ page }) => {
    const org = await seedFiltersOrg(page);
    await page.goto(`orgs/${org.slug}?group=staging`);

    await expect(page.getByTestId("glance-row")).toHaveCount(STAGING.length, { timeout: 15000 });
    await page.getByTestId("kpi-tile-down").click();

    await expect(page).toHaveURL(new RegExp(`${DASH_BASE}/orgs/${org.slug}/checks\\?`));
    const url = new URL(page.url());
    expect(url.searchParams.get("status")).toBe("down");
    expect(url.searchParams.get("group")).toBe("staging");
    await expect(page.getByTestId("group-filter")).toContainText("Staging");
  });

  test("a search matching nothing shows the no-match state, never the onboarding", async ({ page }) => {
    const org = await seedFiltersOrg(page);

    // Positive control: the same org without the search shows its rows.
    await page.goto(`orgs/${org.slug}`);
    await expect(page.getByTestId("glance-row")).toHaveCount(ALL_CHECKS, { timeout: 15000 });
    await expect(page.getByTestId("dashboard-no-match")).toHaveCount(0);

    await page.goto(`orgs/${org.slug}?q=no-such-check-anywhere`);
    await expect(page.getByTestId("dashboard-no-match")).toBeVisible({ timeout: 15000 });
    await expect(page.getByTestId("quick-start-input")).toHaveCount(0);
    await expect(page.getByTestId("glance-row")).toHaveCount(0);
    await expect(page.getByTestId("checks-search-input")).toHaveValue("no-such-check-anywhere");

    // The widgets stay on the page (GitHub issue #1614): the no-match card
    // stands where the banner would, the tiles and the checks card remain on
    // their zero state.
    await expect(page.getByTestId("kpi-tile-monitored")).toBeVisible();
    await expect(page.getByTestId("checks-glance")).toBeVisible();
    await expect(page.getByTestId("checks-glance-empty")).toBeVisible();
    await expect(page.getByTestId("overall-status-banner")).toHaveCount(0);

    await page.getByTestId("dashboard-no-match-reset").click();
    await expect(page.getByTestId("glance-row")).toHaveCount(ALL_CHECKS, { timeout: 15000 });
    await expect(page).not.toHaveURL(/[?&]q=/);
  });

  test("a status filter matching no check keeps the widgets on their zero state", async ({ page }) => {
    const org = await seedFiltersOrg(page);

    // The issue's repro: Status → "No data" (`stale`), which matches nothing
    // in this org — every check has never run here, but none is stale yet.
    await page.goto(`orgs/${org.slug}?status=stale`);
    await expect(page.getByTestId("dashboard-no-match")).toBeVisible({ timeout: 15000 });
    await expect(page.getByTestId("quick-start-input")).toHaveCount(0);

    // The widgets are still on the page, reading the empty filtered set.
    await expect(page.getByTestId("kpi-tile-monitored")).toContainText("0");
    await expect(page.getByTestId("kpi-tile-down")).toContainText("0");
    await expect(page.getByTestId("checks-glance")).toBeVisible();
    await expect(page.getByTestId("checks-glance-empty")).toBeVisible();
    await expect(page.getByTestId("glance-row")).toHaveCount(0);
    await expect(page.getByTestId("overall-status-banner")).toHaveCount(0);
    await expect(page.getByTestId("dashboard-filtered-badge")).toBeVisible();

    // Reset brings the whole dashboard back.
    await page.getByTestId("dashboard-no-match-reset").click();
    await expect(page.getByTestId("glance-row")).toHaveCount(ALL_CHECKS, { timeout: 15000 });
    await expect(page.getByTestId("dashboard-no-match")).toHaveCount(0);
    await expect(page.getByTestId("overall-status-banner")).toBeVisible();
    await expect(page).not.toHaveURL(/[?&]status=/);
  });

  test("on a phone the filters scroll sideways, the page does not", async ({ page }) => {
    const org = await seedFiltersOrg(page);
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto(`orgs/${org.slug}?group=production&status=up,down&type=http`);

    await expect(page.getByTestId("dashboard-filter-bar")).toBeVisible({ timeout: 15000 });
    const strip = page.getByTestId("checks-filter-strip");
    await expect(strip).toHaveCSS("overflow-x", "auto");

    const pageOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(pageOverflow).toBeLessThanOrEqual(0);
  });
});
