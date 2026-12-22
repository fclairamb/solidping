import type { APIRequestContext, Page } from "@playwright/test";
import { API_BASE, expect, getAuthToken, test, uniqueStamp } from "./fixtures";

// Discovery from a check in the dashboard (spec 2026-12-19-04, #1588). The
// source is the synthetic `sleep` check with `discoverCount`: it lists
// thing-0001…thing-N without Docker. A listing starts on its own after the
// first up result of the check, and "Discover now" asks for another one.
//
// Serial: the promoted checks of every test are named thing-000N, and the
// "From checks" empty state needs an org without any source. Each test
// deletes what it created, so a retry starts clean.
// A listing takes about 15 s on the test server: a test waits for one or more.
test.describe.configure({ mode: "serial", timeout: 180_000 });

const ORG = "test";
const LISTING_TIMEOUT = 60_000;

type Api = { request: APIRequestContext; token: string };

interface SourceRegion {
  region: string;
  lastSucceededAt?: string;
  itemCount?: number;
  counts: Record<string, number>;
}

interface DiscoveredRow {
  uid: string;
  name: string;
  state: string;
  promotedToCheckUid?: string;
}

const created: string[] = [];

async function api(page: Page): Promise<Api> {
  return { request: page.request, token: await getAuthToken(page) };
}

function headers(a: Api) {
  return { Authorization: `Bearer ${a.token}` };
}

async function createCheck(a: Api, data: Record<string, unknown>): Promise<{ uid: string; slug: string }> {
  const resp = await a.request.post(`${API_BASE}/api/v1/orgs/${ORG}/checks`, { headers: headers(a), data });
  expect(resp.status(), await resp.text()).toBe(201);
  const body = await resp.json();
  created.push(body.uid);
  return { uid: body.uid, slug: body.slug };
}

async function patchCheck(a: Api, uid: string, data: Record<string, unknown>) {
  const resp = await a.request.patch(`${API_BASE}/api/v1/orgs/${ORG}/checks/${uid}`, { headers: headers(a), data });
  expect(resp.status(), await resp.text()).toBe(200);
  return resp.json();
}

async function getCheck(a: Api, uid: string) {
  const resp = await a.request.get(`${API_BASE}/api/v1/orgs/${ORG}/checks/${uid}`, { headers: headers(a) });
  expect(resp.status()).toBe(200);
  return resp.json();
}

/** sourceConfig is the config of a sleep source listing `count` things. */
function sourceConfig(count: number, goneAfter: number, suffix: string, discovery = true) {
  return {
    sleep_ms: 1,
    discoverCount: count,
    discoverLabelSuffix: suffix,
    ...(discovery ? { discovery: { period: "15m", goneAfter } } : {}),
  };
}

async function createSource(a: Api, count = 3, goneAfter = 2) {
  const suffix = `-${uniqueStamp()}`;
  const check = await createCheck(a, {
    name: `Disco source ${suffix}`,
    type: "sleep",
    period: "00:00:10",
    config: sourceConfig(count, goneAfter, suffix),
  });
  return { ...check, suffix };
}

async function sourceRegion(a: Api, uid: string): Promise<SourceRegion | undefined> {
  const resp = await a.request.get(`${API_BASE}/api/v1/orgs/${ORG}/discovery/sources?checkUid=${uid}`, {
    headers: headers(a),
  });
  expect(resp.status()).toBe(200);
  const body = await resp.json();
  return body.data?.[0]?.regions?.[0];
}

/** waitForListing waits until a listing of the source ends after `after`. */
async function waitForListing(a: Api, uid: string, after?: string): Promise<SourceRegion> {
  let region: SourceRegion | undefined;
  await expect
    .poll(
      async () => {
        region = await sourceRegion(a, uid);
        const done = region?.lastSucceededAt;
        return !!done && done !== after;
      },
      { timeout: LISTING_TIMEOUT, intervals: [1000] },
    )
    .toBe(true);
  return region!;
}

async function rows(a: Api, sourceUid: string, state = "new,promoted,gone,dismissed"): Promise<DiscoveredRow[]> {
  const resp = await a.request.get(
    `${API_BASE}/api/v1/orgs/${ORG}/discovery/checks?sourceCheckUid=${sourceUid}&state=${state}`,
    { headers: headers(a) },
  );
  expect(resp.status()).toBe(200);
  return (await resp.json()).data;
}

async function promote(a: Api, uids: string[], relations?: Record<string, string>): Promise<string[]> {
  const resp = await a.request.post(`${API_BASE}/api/v1/orgs/${ORG}/discovery/checks/promote`, {
    headers: headers(a),
    data: { uids, ...(relations ? { relations } : {}) },
  });
  expect(resp.status(), await resp.text()).toBe(201);
  const uidsCreated: string[] = (await resp.json()).data.map((c: { uid: string }) => c.uid);
  created.push(...uidsCreated);
  return uidsCreated;
}

async function discoverNowApi(a: Api, uid: string) {
  const resp = await a.request.post(`${API_BASE}/api/v1/orgs/${ORG}/checks/${uid}/discovery/run`, {
    headers: headers(a),
  });
  expect(resp.status()).toBe(202);
}

/** listedRow finds the row of thing N of a source. */
function thing(list: DiscoveredRow[], n: number, suffix: string): DiscoveredRow {
  const name = `thing-${String(n).padStart(4, "0")}${suffix}`;
  const row = list.find((r) => r.name === name);
  expect(row, `row ${name}`).toBeTruthy();
  return row!;
}

async function noHorizontalScroll(page: Page) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(overflow).toBeLessThanOrEqual(0);
}

test.afterEach(async ({ page }) => {
  if (created.length === 0) return;
  const a = await api(page);
  // Promoted checks first, then their sources.
  for (const uid of created.reverse()) {
    await a.request.delete(`${API_BASE}/api/v1/orgs/${ORG}/checks/${uid}`, { headers: headers(a) });
  }
  created.length = 0;
});

test.describe("Discovery from checks", () => {
  test("the From checks list explains how to turn discovery on when no check lists", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    const resp = await a.request.get(`${API_BASE}/api/v1/orgs/${ORG}/discovery/sources`, { headers: headers(a) });
    expect((await resp.json()).data).toEqual([]);

    await page.goto(`orgs/${ORG}/organization/discovery`);
    await expect(page.getByTestId("discovery-from-checks-empty")).toBeVisible();
    await expect(page.getByTestId("discovery-from-checks-docs")).toHaveAttribute(
      "href",
      "https://docs.solidping.io/features/discovery#from-a-check",
    );
    await expect(page.getByTestId("discovery-source-line")).toHaveCount(0);
  });

  test("an admin turns discovery on in the check form, and the setting is saved", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    const check = await createCheck(a, {
      name: `Disco form ${uniqueStamp()}`,
      type: "sleep",
      config: { sleep_ms: 1, discoverCount: 1 },
    });

    await page.goto(`orgs/${ORG}/checks/${check.uid}/edit`);
    const section = page.getByTestId("check-discovery-section");
    await expect(section).toBeVisible();
    await expect(page.getByTestId("check-discovery-admins-only")).toBeVisible();
    await expect(page.getByTestId("check-discovery-gone-after")).toHaveCount(0);

    await page.getByTestId("check-discovery-toggle").click();
    // The default: 15 minutes, gone after 2 listings.
    await expect(page.getByTestId("check-discovery-gone-hint")).toContainText("2 listings in a row, 30m here");

    await page.getByTestId("check-discovery-period").click();
    await page.getByTestId("check-discovery-period-1h").click();
    await page.getByTestId("check-discovery-gone-after").fill("3");
    await expect(page.getByTestId("check-discovery-gone-hint")).toContainText("3 listings in a row, 3h here");

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(new RegExp(`/checks/${check.uid}(\\?.*)?$`));

    expect((await getCheck(a, check.uid)).config.discovery).toEqual({ period: "1h", goneAfter: 3 });

    await page.goto(`orgs/${ORG}/checks/${check.uid}/edit`);
    await expect(page.getByTestId("check-discovery-toggle")).toHaveAttribute("aria-checked", "true");
    await expect(page.getByTestId("check-discovery-gone-after")).toHaveValue("3");
    await expect(page.getByTestId("check-discovery-period")).toContainText("1 hour");
  });

  // Spec 2026-12-22-01: checks created automatically from containers.
  test("an admin makes a docker check create checks, on a phone, and the setting is saved", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    // Paused: nothing has to answer on this endpoint.
    const check = await createCheck(a, {
      name: `Disco auto ${uniqueStamp()}`,
      type: "docker",
      enabled: false,
      config: { host: "unix:///var/run/docker.sock", containerName: "web", discovery: { period: "15m", goneAfter: 2 } },
    });

    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto(`orgs/${ORG}/checks/${check.uid}/edit`);
    const mode = page.getByTestId("check-discovery-auto-create");
    await expect(mode).toContainText("Never, only suggest");
    await expect(page.getByTestId("check-discovery-address")).toHaveCount(0);

    await mode.click();
    await page.getByTestId("check-discovery-auto-create-all").click();
    await expect(page.getByTestId("check-discovery-auto-create-note")).toContainText("solidping.enable=false");
    // The endpoint is a socket: the address of the published ports is unknown.
    await expect(page.getByTestId("check-discovery-address-missing")).toBeVisible();
    await page.getByTestId("check-discovery-address").fill("docker.acme.com");
    await noHorizontalScroll(page);

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(new RegExp(`/checks/${check.uid}(\\?.*)?$`));
    expect((await getCheck(a, check.uid)).config.discovery).toEqual({
      period: "15m",
      goneAfter: 2,
      autoCreate: "all",
      address: "docker.acme.com",
    });

    await page.goto(`orgs/${ORG}/checks/${check.uid}/edit`);
    await expect(mode).toContainText("For all containers");
    await expect(page.getByTestId("check-discovery-address")).toHaveValue("docker.acme.com");

    // Back to suggestions only.
    await mode.click();
    await page.getByTestId("check-discovery-auto-create-off").click();
    await expect(page.getByTestId("check-discovery-address")).toHaveCount(0);
    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(new RegExp(`/checks/${check.uid}(\\?.*)?$`));
    expect((await getCheck(a, check.uid)).config.discovery.autoCreate).toBeUndefined();
  });

  test("the Discovery section shows only for a type that lists", async ({ authenticatedPage: page }) => {
    const a = await api(page);
    const http = await createCheck(a, {
      name: `Disco http ${uniqueStamp()}`,
      type: "http",
      config: { url: "https://example.com/disco" },
    });
    const docker = await createCheck(a, {
      name: `Disco docker ${uniqueStamp()}`,
      type: "docker",
      config: { host: "tcp://127.0.0.1:2375", containerName: "web" },
    });

    // Positive control first: Docker lists, so the section is there.
    await page.goto(`orgs/${ORG}/checks/${docker.uid}/edit`);
    await expect(page.getByTestId("check-discovery-section")).toBeVisible();
    await expect(page.getByTestId("check-discovery-hint")).toContainText("Docker");

    await page.goto(`orgs/${ORG}/checks/${http.uid}/edit`);
    await expect(page.getByTestId("check-name-input")).toBeVisible();
    await expect(page.getByTestId("check-discovery-section")).toHaveCount(0);
  });

  test("a member sees the setting read-only and saves another field without changing it", async ({
    page,
  }) => {
    const admin = await api(page);
    const source = await createSource(admin);

    const stamp = uniqueStamp();
    const email = `disco-member-${stamp}@unknown.example`;
    const password = "Strong-Pass-123!";
    const userResp = await page.request.post(`${API_BASE}/api/v1/test/users`, {
      data: { email, password, name: "Disco Member" },
    });
    expect(userResp.status()).toBe(201);
    const memberResp = await page.request.post(`${API_BASE}/api/v1/orgs/${ORG}/members`, {
      headers: headers(admin),
      data: { email, role: "user" },
    });
    expect(memberResp.status()).toBe(201);
    const login = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { org: ORG, email, password },
    });
    expect(login.status()).toBe(200);
    const session = await login.json();

    await page.addInitScript(
      ({ accessToken, refreshToken, expiresIn }) => {
        localStorage.setItem("solidping_session_token", accessToken as string);
        if (refreshToken) localStorage.setItem("solidping_refresh_token", refreshToken as string);
        if (expiresIn) {
          localStorage.setItem("solidping_expires_at", String(Date.now() + Number(expiresIn) * 1000));
          localStorage.setItem("solidping_expires_in", String(expiresIn));
        }
      },
      { accessToken: session.accessToken, refreshToken: session.refreshToken, expiresIn: session.expiresIn },
    );

    await page.goto(`orgs/${ORG}/checks/${source.uid}/edit`);
    await expect(page.getByTestId("check-discovery-read-only")).toBeVisible();
    await expect(page.getByTestId("check-discovery-toggle")).toBeDisabled();
    await expect(page.getByTestId("check-discovery-gone-after")).toBeDisabled();

    const name = `Renamed by a member ${stamp}`;
    await page.getByTestId("check-name-input").fill(name);
    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(new RegExp(`/checks/${source.uid}(\\?.*)?$`));

    const saved = await getCheck(admin, source.uid);
    expect(saved.name).toBe(name);
    expect(saved.config.discovery).toEqual({ period: "15m", goneAfter: 2 });
  });

  test("Discover now lists the check, which the From checks list shows with its counts", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    const source = await createSource(a);

    await page.goto(`orgs/${ORG}/organization/discovery/checks/${source.uid}`);
    await expect(page.getByTestId("discovery-source-title")).toContainText("Disco source");
    await page.getByTestId("discovery-discover-now").click();
    // Started, or the first listing of the check is still running.
    await expect(page.locator("[data-sonner-toaster]")).toContainText(/Listing started|already running/);
    await expect(page.getByTestId("discovery-tab-new-count")).toHaveText("3", { timeout: LISTING_TIMEOUT });
    await expect(page.getByTestId("discovery-check-row")).toHaveCount(3);

    await page.goto(`orgs/${ORG}/organization/discovery`);
    const line = page.locator(`[data-testid="discovery-source-line"][data-check-uid="${source.uid}"]`);
    await expect(line).toBeVisible();
    await expect(line.getByTestId("discovery-source-count-new-value")).toHaveText("3");
    await expect(line.getByTestId("discovery-source-count-promoted-value")).toHaveText("0");
    await expect(line.getByTestId("discovery-item-count")).toContainText("3 items");
    await expect(page.getByTestId("discovery-from-checks-empty")).toHaveCount(0);

    await line.getByTestId("discovery-source-name").click();
    await page.waitForURL(new RegExp(`/organization/discovery/checks/${source.uid}$`));
  });

  test("promote with a relation, dismiss, and restore the suggestions of a check", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    const source = await createSource(a);
    await waitForListing(a, source.uid);

    await page.goto(`orgs/${ORG}/organization/discovery/checks/${source.uid}`);
    await expect(page.getByTestId("discovery-tab-new-count")).toHaveText("3");
    const row = (n: number) =>
      page.locator(
        `[data-testid="discovery-check-row"][data-check-name="thing-${String(n).padStart(4, "0")}${source.suffix}"]`,
      );

    // thing-0001 with the default relation, thing-0002 as autonomous.
    await expect(row(1).getByTestId("discovery-relation-select")).toContainText("Depends on the source");
    await row(1).getByTestId("discovery-check-select").click();
    await row(2).getByTestId("discovery-relation-select").click();
    await page.getByTestId("discovery-relation-autonomous").click();
    await row(2).getByTestId("discovery-check-select").click();
    await page.getByTestId("discovery-promote-selected").click();
    await expect(page.locator("[data-sonner-toaster]")).toContainText("Checks created");
    await expect(page.getByTestId("discovery-tab-promoted-count")).toHaveText("2");

    const listed = await rows(a, source.uid);
    const dependsUid = thing(listed, 1, source.suffix).promotedToCheckUid!;
    const autonomousUid = thing(listed, 2, source.suffix).promotedToCheckUid!;
    created.push(dependsUid, autonomousUid);
    const deps = await a.request.get(`${API_BASE}/api/v1/orgs/${ORG}/checks/${source.uid}/dependencies`, {
      headers: headers(a),
    });
    const children = ((await deps.json()).data.dependedOnBy as { childCheck: { uid: string } }[]).map(
      (e) => e.childCheck.uid,
    );
    expect(children).toContain(dependsUid);
    expect(children).not.toContain(autonomousUid);

    // Dismiss thing-0003: it moves to Dismissed and stays there after another listing.
    await row(3).getByTestId("discovery-check-dismiss").click();
    await page.getByTestId("discovery-dismiss-confirm").click();
    await expect(page.getByTestId("discovery-tab-dismissed-count")).toHaveText("1");
    await expect(page.getByTestId("discovery-tab-new-count")).toHaveText("0");

    const before = (await sourceRegion(a, source.uid))?.lastSucceededAt;
    await page.getByTestId("discovery-discover-now").click();
    await waitForListing(a, source.uid, before);
    await page.reload();
    await expect(page.getByTestId("discovery-tab-dismissed-count")).toHaveText("1");
    await page.getByTestId("discovery-tab-dismissed").click();
    await expect(row(3)).toHaveAttribute("data-state", "dismissed");

    await row(3).getByTestId("discovery-check-restore").click();
    await expect(page.getByTestId("discovery-tab-new-count")).toHaveText("1");
    await page.getByTestId("discovery-tab-new").click();
    await expect(row(3)).toHaveAttribute("data-state", "new");
  });

  test("the page of a source check shows its counts and the checks that depend on it", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    const source = await createSource(a);
    await waitForListing(a, source.uid);
    const [promoted] = await promote(a, [thing(await rows(a, source.uid), 1, source.suffix).uid]);

    await page.goto(`orgs/${ORG}/checks/${source.uid}`);
    const card = page.getByTestId("check-discovery-source-card");
    await expect(card).toBeVisible();
    await expect(card.getByTestId("check-discovery-count-listed-value")).toHaveText("3");
    await expect(card.getByTestId("check-discovery-count-new-value")).toHaveText("2");
    await expect(card.getByTestId("check-discovery-count-promoted-value")).toHaveText("1");
    const dependent = card.locator(`[data-testid="check-discovery-dependent"][data-check-uid="${promoted}"]`);
    await expect(dependent).toBeVisible();

    await card.getByTestId("check-discovery-suggestions-link").click();
    await page.waitForURL(new RegExp(`/organization/discovery/checks/${source.uid}$`));
  });

  test("a promoted check says where it comes from, and flags it gone from its source", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    const source = await createSource(a, 3, 1);
    await waitForListing(a, source.uid);
    const [promoted] = await promote(a, [thing(await rows(a, source.uid), 3, source.suffix).uid]);

    await page.goto(`orgs/${ORG}/checks/${promoted}`);
    const card = page.getByTestId("check-discovery-promoted-card");
    await expect(card.getByTestId("check-discovery-found-by")).toHaveAttribute(
      "href",
      new RegExp(`/checks/${source.uid}$`),
    );
    await expect(card.getByTestId("check-discovery-relation")).toHaveAttribute("data-relation", "depends");
    await expect(card.getByTestId("check-discovery-in-step")).toContainText("updates this check");
    await expect(page.getByTestId("check-gone-from-source")).toHaveCount(0);

    // The source stops listing thing-0003. A listing asked with Discover now
    // counts no miss: turning discovery off and on again makes the next
    // listing a scheduled one.
    const before = (await sourceRegion(a, source.uid))?.lastSucceededAt;
    await patchCheck(a, source.uid, { config: sourceConfig(2, 1, source.suffix, false) });
    await patchCheck(a, source.uid, { config: sourceConfig(2, 1, source.suffix) });
    await waitForListing(a, source.uid, before);
    await expect.poll(async () => (await getCheck(a, promoted)).discovery?.goneAt ?? null).not.toBeNull();

    await page.reload();
    await expect(page.getByTestId("check-gone-from-source")).toBeVisible();
    await expect(page.getByTestId("check-gone-source-link")).toHaveAttribute("href", new RegExp(`/checks/${source.uid}$`));
    await expect(page.getByTestId("check-gone-pause")).toBeVisible();
    await expect(page.getByTestId("check-gone-delete")).toBeVisible();

    // The checks list: the badge, and the filter that sends goneFromSource=true.
    await page.goto(`orgs/${ORG}/checks`);
    const sent = page.waitForRequest((req) => req.url().includes("goneFromSource=true"));
    await page.getByTestId("checks-gone-filter").click();
    await sent;
    await expect(page.getByTestId("checks-gone-notice")).toBeVisible();
    await expect(page.locator('[data-testid="check-gone-badge"]:visible')).toHaveCount(1);

    // The thing comes back: no banner any more.
    const again = (await sourceRegion(a, source.uid))?.lastSucceededAt;
    await patchCheck(a, source.uid, { config: sourceConfig(3, 1, source.suffix) });
    await discoverNowApi(a, source.uid);
    await waitForListing(a, source.uid, again);
    await expect.poll(async () => (await getCheck(a, promoted)).discovery?.goneAt ?? null).toBeNull();
    await page.goto(`orgs/${ORG}/checks/${promoted}`);
    await expect(page.getByTestId("check-discovery-promoted-card")).toBeVisible();
    await expect(page.getByTestId("check-gone-from-source")).toHaveCount(0);
  });

  test("discovery renames a promoted check in its history, and leaves a name changed by hand", async ({
    authenticatedPage: page,
  }) => {
    const a = await api(page);
    const source = await createSource(a);
    await waitForListing(a, source.uid);
    const [promoted] = await promote(a, [thing(await rows(a, source.uid), 1, source.suffix).uid]);

    // A rename at the source: discovery follows it, as a version of its own.
    let before = (await sourceRegion(a, source.uid))?.lastSucceededAt;
    await patchCheck(a, source.uid, { config: sourceConfig(3, 2, `${source.suffix}-v2`) });
    await discoverNowApi(a, source.uid);
    await waitForListing(a, source.uid, before);
    await expect.poll(async () => (await getCheck(a, promoted)).name).toBe(`thing-0001${source.suffix}-v2`);
    await page.goto(`orgs/${ORG}/checks/${promoted}/history`);
    await expect(page.locator('[data-testid="check-version-origin"][data-origin="discovery"]').first()).toContainText(
      "Discovery",
    );

    // A rename by hand, then another at the source: the name stays.
    await patchCheck(a, promoted, { name: "Renamed by hand" });
    before = (await sourceRegion(a, source.uid))?.lastSucceededAt;
    await patchCheck(a, source.uid, { config: sourceConfig(3, 2, `${source.suffix}-v3`) });
    await discoverNowApi(a, source.uid);
    await waitForListing(a, source.uid, before);

    await page.goto(`orgs/${ORG}/checks/${promoted}`);
    const inStep = page.getByTestId("check-discovery-in-step");
    await expect(inStep).toHaveAttribute("data-hand-edited", "name");
    await expect(inStep).toContainText("Not updated by discovery: name changed by hand");
    expect((await getCheck(a, promoted)).name).toBe("Renamed by hand");
  });

  test("the From checks list and the suggestions fit a phone", async ({ authenticatedPage: page }) => {
    const a = await api(page);
    const source = await createSource(a);
    await waitForListing(a, source.uid);
    await page.setViewportSize({ width: 375, height: 800 });

    await page.goto(`orgs/${ORG}/organization/discovery`);
    const line = page.locator(`[data-testid="discovery-source-line"][data-check-uid="${source.uid}"]`);
    await expect(line).toBeVisible();
    await noHorizontalScroll(page);

    await page.goto(`orgs/${ORG}/organization/discovery/checks/${source.uid}`);
    await expect(page.getByTestId("discovery-check-row")).toHaveCount(3);
    await noHorizontalScroll(page);
    await expect(page.getByTestId("discovery-discover-now")).toBeInViewport();
    await page.getByTestId("discovery-check-select").first().click();
    await page.getByTestId("discovery-promote-selected").scrollIntoViewIfNeeded();
    await expect(page.getByTestId("discovery-promote-selected")).toBeEnabled();
    await page.getByTestId("discovery-relation-select").first().scrollIntoViewIfNeeded();
    await expect(page.getByTestId("discovery-relation-select").first()).toBeInViewport();
  });

  test("the new pages run without a CSP violation", async ({ authenticatedPage: page }) => {
    await page.addInitScript(() => {
      const store: string[] = [];
      (window as unknown as { __cspViolations: string[] }).__cspViolations = store;
      document.addEventListener("securitypolicyviolation", (event) => {
        store.push(`${event.effectiveDirective} ${event.blockedURI}`);
      });
    });
    const a = await api(page);
    const source = await createSource(a);
    await waitForListing(a, source.uid);
    const [promoted] = await promote(a, [thing(await rows(a, source.uid), 1, source.suffix).uid]);

    const violations = () =>
      page.evaluate(() => (window as unknown as { __cspViolations?: string[] }).__cspViolations ?? []);

    await page.goto(`orgs/${ORG}/organization/discovery`);
    await expect(page.getByTestId("discovery-from-checks")).toBeVisible();
    expect(await violations()).toEqual([]);

    await page.goto(`orgs/${ORG}/organization/discovery/checks/${source.uid}`);
    await expect(page.getByTestId("discovery-check-row").first()).toBeVisible();
    expect(await violations()).toEqual([]);

    await page.goto(`orgs/${ORG}/checks/${source.uid}`);
    await expect(page.getByTestId("check-discovery-source-card")).toBeVisible();
    expect(await violations()).toEqual([]);

    await page.goto(`orgs/${ORG}/checks/${promoted}`);
    await expect(page.getByTestId("check-discovery-promoted-card")).toBeVisible();
    expect(await violations()).toEqual([]);

    await page.goto(`orgs/${ORG}/checks/${source.uid}/edit`);
    await expect(page.getByTestId("check-discovery-section")).toBeVisible();
    expect(await violations()).toEqual([]);
  });
});
