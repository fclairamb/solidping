import { test, expect, type Page } from "@playwright/test";
import { API_BASE, DASH_BASE, uniqueStamp } from "./fixtures";

// Discovery after the scans were removed (spec 2026-12-19-05): a listing is a
// check (lan-scan, docker, kubernetes, freebox_line), the Discovery page is
// "From checks" plus the rows of the scans of earlier versions, and a check
// can list only when an admin asks ("Only when I ask").

// Deterministic seed from server/test/testdata/testdata.go (SP_RUNMODE=test):
// a past network-discovery scan (jobs row …0007) carrying one unpromoted
// 127.0.0.1 group with a TCP/8080 and an ICMP suggested check.
const PAST_SCAN_GROUP = "127.0.0.1";

async function loginAsTestAdmin(page: Page) {
  await page.goto(`${DASH_BASE}/orgs/test/login`);
  await page.getByTestId("login-email").fill("test@test.com");
  await page.getByTestId("login-password").fill("test");
  await page.getByTestId("login-submit").click();
  await page.waitForURL((url) => !url.pathname.includes("login"));
}

// seedOwnedOrg creates a user and an org they own through the real API, so a
// test that creates listing checks never shows up in the "From checks" list of
// the shared test org (discovery-from-checks.spec.ts expects it empty).
async function seedOwnedOrg(page: Page) {
  const stamp = uniqueStamp();
  const email = `disco-owner-${stamp}@unknown.example`;
  const password = "Strong-Pass-123!";

  const createUserResp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
    data: { email, password, name: "Disco Owner" },
  });
  if (createUserResp.status() !== 201) {
    test.skip(
      true,
      `test user-seed endpoint unavailable (server not in SP_RUNMODE=test?): ${createUserResp.status()}`,
    );
  }

  const loginResp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { email, password },
  });
  expect(loginResp.status()).toBe(200);
  const session = (await loginResp.json()) as { accessToken: string };

  const orgSlug = `disco-${stamp}`;
  const createOrgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
    headers: { Authorization: `Bearer ${session.accessToken}` },
    data: { name: `Disco Co ${stamp}`, slug: orgSlug },
  });
  expect(createOrgResp.status()).toBe(201);
  const org = (await createOrgResp.json()) as { accessToken: string };

  return { orgSlug, email, password, ownerToken: org.accessToken };
}

async function loginAs(page: Page, orgSlug: string, email: string, password: string) {
  await page.goto(`${DASH_BASE}/orgs/${orgSlug}/login`);
  await page.getByTestId("login-email").fill(email);
  await page.getByTestId("login-password").fill(password);
  await page.getByTestId("login-submit").click();
  await page.waitForURL((url) => !url.pathname.includes("login"));
}

test.describe("Discovery page", () => {
  test.beforeEach(async ({ page }) => {
    await loginAsTestAdmin(page);
  });

  test("discovery tab is visible under Organization for admin", async ({ page }) => {
    await page.goto(`${DASH_BASE}/orgs/test/organization`);
    const tabNav = page.getByTestId("tab-nav");
    await expect(tabNav).toBeVisible();
    await expect(tabNav.getByRole("link", { name: /discovery/i })).toBeVisible();
  });

  test("New listing check offers the types that list and opens the check form", async ({
    page,
  }) => {
    await page.goto(`${DASH_BASE}/orgs/test/organization/discovery`);
    await expect(page.getByRole("heading", { name: /network discovery/i })).toBeVisible();
    // No scan any more: neither the old button nor its route.
    await expect(page.getByTestId("discovery-new-scan-label")).toHaveCount(0);

    await page.getByTestId("discovery-new-listing-check").click();
    for (const type of ["lan-scan", "docker", "kubernetes", "freebox_line"]) {
      await expect(page.getByTestId(`discovery-new-listing-check-${type}`)).toBeVisible();
    }
    await page.getByTestId("discovery-new-listing-check-lan-scan").click();
    await page.waitForURL(/\/checks\/new\?.*checkType=lan-scan/);
    await expect(page.getByTestId("check-lan-scan-cidrs-input")).toBeVisible();
    // A lan-scan check exists for its listing: discovery starts on.
    await expect(page.getByTestId("check-discovery-toggle")).toHaveAttribute("aria-checked", "true");
  });

  test("the rows of a past scan stay listed and can be promoted", async ({ page }) => {
    await page.goto(`${DASH_BASE}/orgs/test/organization/discovery`);
    const past = page.getByTestId("discovery-past-scans");
    await expect(past).toBeVisible();

    const group = past.locator(
      `[data-testid="discovery-group"][data-group-label="${PAST_SCAN_GROUP}"]`,
    );
    await expect(group).toBeVisible();
    const tcpRow = group.locator('[data-testid="discovery-check-row"][data-check-type="tcp"]');
    await expect(tcpRow).toBeVisible();

    // The seed is one-shot per database: a retry finds the row promoted.
    if (await tcpRow.getByTestId("discovery-check-promoted").isVisible()) {
      await expect(tcpRow.getByRole("checkbox")).toBeDisabled();
      return;
    }

    await tcpRow.getByRole("checkbox").check();
    const promoteButton = page.getByRole("button", { name: /promote selected \(1\)/i });
    await expect(promoteButton).toBeEnabled();
    await promoteButton.click();

    await expect(page.locator("[data-sonner-toaster]")).toContainText("Checks created");
    await expect(tcpRow.getByTestId("discovery-check-promoted")).toBeVisible();

    // The sibling ICMP suggestion is untouched.
    const icmpRow = group.locator('[data-testid="discovery-check-row"][data-check-type="ping"]');
    await expect(icmpRow.getByTestId("discovery-check-promoted")).toBeHidden();
  });

  test("the scan pages are gone", async ({ page }) => {
    await page.goto(`${DASH_BASE}/orgs/test/organization/discovery/new`);
    await expect(page.getByTestId("check-lan-scan-cidrs-input")).toHaveCount(0);
    await expect(page.getByRole("button", { name: /start scan/i })).toHaveCount(0);
  });
});

test.describe("A lan-scan check that lists only when asked", () => {
  test("is created from the form, saved as manual and shown as Listed on demand", async ({
    page,
  }) => {
    const { orgSlug, email, password, ownerToken } = await seedOwnedOrg(page);
    await loginAs(page, orgSlug, email, password);

    await page.goto(`${DASH_BASE}/orgs/${orgSlug}/checks/new?checkType=lan-scan`);
    const name = `LAN ${uniqueStamp()}`;
    await page.getByTestId("check-name-input").fill(name);
    await page.getByTestId("check-lan-scan-cidrs-input").fill("127.0.0.1/32");

    // Positive control: on a schedule, the period and Gone after show.
    await expect(page.getByTestId("check-discovery-gone-after")).toBeVisible();
    await page.getByTestId("check-discovery-schedule-manual").click();
    await expect(page.getByTestId("check-discovery-gone-after")).toHaveCount(0);
    await expect(page.getByTestId("check-discovery-period")).toHaveCount(0);
    await expect(page.getByTestId("check-discovery-manual-hint")).toContainText(
      "Nothing it found is ever flagged gone",
    );

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f-]{36}(\?.*)?$/);
    const checkUid = new URL(page.url()).pathname.split("/").pop()!;

    const resp = await page.request.get(`${API_BASE}/api/v1/orgs/${orgSlug}/checks/${checkUid}`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
    });
    expect(resp.status()).toBe(200);
    const check = (await resp.json()) as { type: string; config: Record<string, unknown> };
    expect(check.type).toBe("lan-scan");
    expect(check.config.cidrs).toEqual(["127.0.0.1/32"]);
    expect(check.config.discovery).toEqual({ schedule: "manual" });

    await expect(page.getByTestId("check-discovery-schedule-label")).toHaveText("Listed on demand");

    await page.goto(`${DASH_BASE}/orgs/${orgSlug}/organization/discovery/checks/${checkUid}`);
    await expect(page.getByTestId("discovery-source-schedule")).toHaveText("Listed on demand");
  });

  test("the server refuses a period with the manual schedule", async ({ page }) => {
    const { orgSlug, ownerToken } = await seedOwnedOrg(page);
    const auth = { Authorization: `Bearer ${ownerToken}` };
    const base = {
      name: `LAN ${uniqueStamp()}`,
      type: "lan-scan",
      config: { cidrs: ["127.0.0.1/32"], discovery: { schedule: "manual", period: "1h" } },
    };

    const refused = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/checks`, {
      headers: auth,
      data: base,
    });
    expect(refused.status()).toBe(422);
    expect(await refused.text()).toContain("schedule");

    // Positive control: the same check without the period is created.
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/checks`, {
      headers: auth,
      data: { ...base, config: { cidrs: ["127.0.0.1/32"], discovery: { schedule: "manual" } } },
    });
    expect(created.status(), await created.text()).toBe(201);
  });
});

test.describe("A non-admin member cannot reach organization/discovery", () => {
  // seedNonAdmin adds a plain "user" role member (NOT admin/owner, and NOT a
  // viewer either — the point of this spec is that discovery is closed to
  // every non-admin, not merely locked to writes) and returns their session.
  async function seedNonAdmin(page: Page, orgSlug: string, ownerToken: string) {
    const stamp = uniqueStamp();
    const email = `disco-user-${stamp}@unknown.example`;
    const password = "Strong-Pass-123!";

    const createResp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
      data: { email, password, name: "Disco User" },
    });
    if (createResp.status() !== 201) {
      test.skip(true, "test user-seed endpoint unavailable");
    }

    const addResp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/members`, {
      headers: { Authorization: `Bearer ${ownerToken}` },
      data: { email, role: "user" },
    });
    expect(addResp.status()).toBe(201);

    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: orgSlug, email, password },
    });
    expect(login.status()).toBe(200);
    return (await login.json()) as {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };
  }

  test("a non-admin member hitting /organization/discovery directly is redirected to the org home", async ({
    page,
  }) => {
    const { orgSlug, ownerToken } = await seedOwnedOrg(page);
    const session = await seedNonAdmin(page, orgSlug, ownerToken);

    await page.addInitScript(
      ({ accessToken, refreshToken, expiresIn, slug }) => {
        localStorage.setItem("solidping_session_token", accessToken as string);
        if (refreshToken) {
          localStorage.setItem("solidping_refresh_token", refreshToken as string);
        }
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

    await page.goto(`orgs/${orgSlug}/organization/discovery`);

    await expect(page).toHaveURL(new RegExp(`/orgs/${orgSlug}(?!/organization)(/)?$`));
    await expect(page.getByRole("heading", { name: /network discovery/i })).toHaveCount(0);
    // Positive control: the redirect is about the role, not a broken page.
    await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  });
});
