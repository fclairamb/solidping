import { test, expect, API_BASE, uniqueStamp, getAuthToken, type Page } from "./fixtures";

// Picks a check in one of the declare / add pickers by searching its slug.
async function pickCheck(page: Page, triggerTestId: string, slug: string) {
  await page.getByTestId(triggerTestId).click();
  await page.getByTestId("check-picker-search").fill(slug);
  await page.getByTestId(`check-picker-option-${slug}`).click();
}

// Declaring an incident from the incidents page (spec 2026-12-05-04).
test.describe("Declare an incident from the dashboard", () => {
  test("title only, refused empty title, and on a check", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
    // Declared incidents only: the org's checks open their own in the
    // background, so the total can move between two reads.
    const count = async () => {
      const r = await page.request.get(`${API_BASE}/api/v1/orgs/test/incidents?limit=100`, { headers });
      const body = (await r.json()) as { data: { source: string }[]; pagination: { total: number } };
      expect(body.pagination.total).toBeLessThanOrEqual(body.data.length);
      return body.data.filter((incident) => incident.source === "declared").length;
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
    await pickCheck(page, "declare-incident-check", slug);
    await expect(page.getByTestId("declare-incident-target-chip")).toHaveCount(1);
    await page.getByTestId("declare-incident-submit").click();
    await expect(page).toHaveURL(/\/incidents\/(?!new)[0-9a-f-]{36}/);
    await expect(page.getByTestId("incident-target-link")).toContainText(`Declare check ${slug}`);
  });

  test("several targets: declare, change, resolve, and the check page", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
    const stamp = uniqueStamp().toLowerCase();
    const mk = async (suffix: string) => {
      const slug = `multi-${suffix}-${stamp}`;
      const r = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
        headers,
        data: { name: `Multi ${suffix} ${stamp}`, slug, type: "http", config: { url: "https://example.com" }, period: "00:05:00" },
      });
      expect(r.status()).toBe(201);
      return { slug, name: `Multi ${suffix} ${stamp}` };
    };
    const a = await mk("a");
    const b = await mk("b");
    const c = await mk("c");
    const groupName = `Multi group ${stamp}`;
    const groupSlug = `multi-group-${stamp}`;
    const g = await page.request.post(`${API_BASE}/api/v1/orgs/test/check-groups`, {
      headers,
      data: { name: groupName, slug: groupSlug },
    });
    expect(g.ok()).toBeTruthy();

    await page.goto("orgs/test/incidents/new");
    await page.getByTestId("declare-incident-title").fill(`E2E multi ${stamp}`);
    await pickCheck(page, "declare-incident-check", a.slug);
    await pickCheck(page, "declare-incident-check", b.slug);
    await page.getByTestId("declare-incident-group").click();
    await page.getByTestId(`check-group-picker-option-${groupSlug}`).click();
    await expect(page.getByTestId("declare-incident-target-chip")).toHaveCount(3);
    await page.getByTestId("declare-incident-submit").click();
    await expect(page).toHaveURL(/\/incidents\/(?!new)[0-9a-f-]{36}/);

    const targets = page.getByTestId("incident-target");
    await expect(targets).toHaveCount(3);
    await expect(page.getByTestId("incident-covers")).toContainText(a.name);
    await expect(page.getByTestId("incident-covers")).toContainText(groupName);
    // Open incident: the controls are there.
    await expect(page.getByTestId("incident-target-remove")).toHaveCount(3);
    await expect(page.getByTestId("incident-target-add")).toBeVisible();

    // Remove one, add another.
    await targets.and(page.locator(`[data-target-slug="${a.slug}"]`)).getByTestId("incident-target-remove").click();
    await expect(targets).toHaveCount(2);
    await expect(page.getByTestId("incident-covers")).not.toContainText(a.name);
    await pickCheck(page, "incident-target-add-check", c.slug);
    await expect(targets).toHaveCount(3);
    await expect(page.getByTestId("incident-covers")).toContainText(c.name);
    await expect(page.getByTestId("incident-targets-changed").first()).toContainText(/added|removed/);
    await expect(page.getByTestId("incident-targets-changed")).toHaveCount(2);

    // The list shows the first target and "+N".
    const incidentUrl = page.url();
    await page.goto("orgs/test/incidents");
    await expect(page.getByTestId("incident-targets-more").first()).toContainText("+2");

    // A covered check's page lists the declared incident.
    await page.goto("orgs/test/checks/" + b.slug);
    await expect(page.getByTestId("incident-declared-badge").first()).toBeVisible();

    // Resolved: read-only.
    await page.goto(incidentUrl);
    const uid = incidentUrl.split("/").pop()!;
    const resolve = await page.request.post(`${API_BASE}/api/v1/orgs/test/incidents/${uid}/resolve`, { headers });
    expect(resolve.ok()).toBeTruthy();
    await page.reload();
    await expect(page.getByTestId("incident-target")).toHaveCount(3);
    await expect(page.getByTestId("incident-target-remove")).toHaveCount(0);
    await expect(page.getByTestId("incident-target-add")).toHaveCount(0);
  });

  test("the declared incident's page lists the covered checks' automatic incidents", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}`, "Content-Type": "application/json" };
    const slug = `attached-${uniqueStamp()}`.toLowerCase();
    const name = `Attached check ${slug}`;
    const checkResp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers,
      data: { name, slug, type: "http", config: { url: "https://example.com" }, period: "00:05:00" },
    });
    expect(checkResp.status()).toBe(201);
    const checkUid = ((await checkResp.json()) as { uid: string }).uid;
    const declared = await page.request.post(`${API_BASE}/api/v1/orgs/test/incidents`, {
      headers,
      data: { title: `E2E attached ${slug}`, checks: [slug] },
    });
    expect(declared.status()).toBe(201);
    const declaredUid = ((await declared.json()) as { uid: string }).uid;

    // A failing check cannot be produced deterministically in the side-car:
    // the automatic incident the server attaches to the declared one is
    // mocked on the list call only; everything else hits the real API.
    const autoUid = "bbbbbbbb-0000-4000-8000-0000000000aa";
    await page.route("**/api/v1/orgs/*/incidents?*", async (route) => {
      const url = new URL(route.request().url());
      if (url.searchParams.get("causedByIncidentUid") !== declaredUid) return route.fallback();
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          data: [
            {
              uid: autoUid,
              number: 4242,
              checkUid,
              checkName: name,
              checkSlug: slug,
              state: "active",
              startedAt: new Date().toISOString(),
              failureCount: 3,
              relapseCount: 0,
              pagingSuppressed: true,
            },
          ],
          pagination: { total: 1, size: 1 },
        }),
      });
    });

    await page.goto(`orgs/test/incidents/${declaredUid}`);
    const card = page.getByTestId("blast-radius-card");
    await expect(card).toBeVisible();
    const rows = page.getByTestId("blast-radius-row");
    await expect(rows).toHaveCount(1);
    await expect(rows.first().getByTestId("blast-radius-check-link")).toHaveText(name);
    await expect(rows.first()).toContainText("Active");
    await expect(page.getByTestId("blast-radius-header-started")).toBeVisible();
    await expect(rows.first().locator("td").nth(2)).not.toHaveText("-");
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

    // A viewer sees the targets of an open declared incident, and no control.
    const ownerHeaders = { Authorization: `Bearer ${ownerToken}`, "Content-Type": "application/json" };
    const checkResp = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/checks`, {
      headers: ownerHeaders,
      data: { name: "Viewer covered", slug: "viewer-covered", type: "http", config: { url: "https://example.com" }, period: "00:05:00" },
    });
    expect(checkResp.status()).toBe(201);
    const declared = await page.request.post(`${API_BASE}/api/v1/orgs/${orgSlug}/incidents`, {
      headers: ownerHeaders,
      data: { title: "Viewer incident", checks: ["viewer-covered"] },
    });
    expect(declared.status()).toBe(201);
    const incidentUid = ((await declared.json()) as { uid: string }).uid;
    await page.goto(`orgs/${orgSlug}/incidents/${incidentUid}`);
    await expect(page.getByTestId("incident-target")).toHaveCount(1);
    await expect(page.getByTestId("incident-covers")).toContainText("Viewer covered");
    await expect(page.getByTestId("incident-target-remove")).toHaveCount(0);
    await expect(page.getByTestId("incident-target-add")).toHaveCount(0);
  });
});
