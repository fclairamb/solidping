import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test, expect, API_BASE, type Page } from "./fixtures";

interface KeyFixture {
  recipient: string;
  fingerprint: string;
}

/** A committed test key (src/lib/__fixtures__), shared with the Go tests. */
function keyFixture(name: string): KeyFixture {
  return JSON.parse(readFileSync(join(import.meta.dirname, "../src/lib/__fixtures__", name), "utf8"));
}

const hybrid = keyFixture("browser-sealed-hybrid.json");
const classic = keyFixture("browser-sealed.json");

// E2E for post-quantum (hybrid) sealing keys (issue #1177 part C): the region
// key paste refuses a classic key, a key some agents do not hold yet is
// confirmed before `force` is sent, a classic shared key is flagged, and the
// agents list shows the agents needing `solidping agent keys rotate`, out of
// sync, or waiting for their location's switch. The agents and the 409 are
// mocked: real agents would need running agent processes.

const SLUG = "e2e-hybrid";

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function deleteRegionIfExists(page: Page, token: string): Promise<void> {
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/private-regions/${SLUG}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
}

const base = {
  region: `@${SLUG}`,
  status: "active",
  enrolledAt: new Date(Date.now() - 60 * 60_000).toISOString(),
  lastSeenAt: new Date().toISOString(),
  online: true,
  versionSupported: true,
  minVersion: "0.62.0",
  version: "0.62.0",
  outdated: false,
  fingerprint: "fp",
};

const agents = [
  { ...base, uid: "e2e-hybrid-readonly", name: "read-only-agent", recipientFingerprint: "0011", sealingKeyUpdateNeeded: true },
  { ...base, uid: "e2e-hybrid-outofsync", name: "late-agent", sealingOutOfSync: true },
  {
    ...base,
    uid: "e2e-hybrid-waiting",
    name: "new-agent",
    nextRecipientFingerprint: "2233",
    sealingSwitchAt: new Date(Date.now() + 20 * 24 * 3600_000).toISOString(),
  },
];

test.describe("Hybrid sealing keys", () => {
  test.beforeEach(async ({ authenticatedPage }) => {
    const token = await getAuthToken(authenticatedPage);
    await deleteRegionIfExists(authenticatedPage, token);
    const resp = await authenticatedPage.request.post(`${API_BASE}/api/v1/orgs/test/private-regions`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { slug: SLUG, name: "E2E Hybrid" },
    });
    expect(resp.ok()).toBeTruthy();
  });

  test.afterEach(async ({ authenticatedPage }) => {
    const token = await getAuthToken(authenticatedPage);
    await deleteRegionIfExists(authenticatedPage, token);
  });

  test("the agents list shows each agent's key state", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await page.route("**/api/v1/orgs/test/agents", async (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      await route.fulfill({ json: { data: agents } });
    });

    await page.goto("orgs/test/organization/private-locations");

    const readOnly = page.getByTestId("agent-sealing-e2e-hybrid-readonly-key-update-needed");
    await expect(readOnly).toBeVisible();
    await expect(readOnly).toContainText("solidping agent keys rotate");
    await expect(page.getByTestId("agent-sealing-e2e-hybrid-outofsync-out-of-sync")).toBeVisible();
    await expect(page.getByTestId("agent-sealing-e2e-hybrid-waiting-waiting")).toBeVisible();
    await expect(page.getByTestId("agent-sealing-e2e-hybrid-waiting-switch-date")).toBeVisible();
    await expect(page.getByTestId("agent-sealing-e2e-hybrid-readonly-out-of-sync")).toHaveCount(0);
  });

  test("a classic key is refused, a key not yet distributed is confirmed first", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const bodies: Record<string, unknown>[] = [];

    await page.route(`**/api/v1/orgs/test/private-regions/${SLUG}/region-key`, async (route) => {
      if (route.request().method() !== "PUT") return route.fallback();
      const body = JSON.parse(route.request().postData() ?? "{}");
      bodies.push(body);
      if (!body.force) {
        await route.fulfill({
          status: 409,
          json: {
            title: "Some active agents of the region do not hold the new region key",
            code: "REGION_KEY_NOT_DISTRIBUTED",
            agents: [{ uid: "a-1", name: "lyon-dc2" }],
            fields: [{ name: "a-1", message: "lyon-dc2" }],
          },
        });
        return;
      }
      await route.fallback();
    });

    await page.goto("orgs/test/organization/private-locations");
    const cell = page.getByTestId(`region-key-${SLUG}`);
    await expect(cell).toBeVisible();

    await cell.getByTestId("region-key-paste-button").click();
    await page.getByTestId("region-key-paste-input").fill(classic.recipient);
    await expect(page.getByTestId("region-key-paste-invalid")).toBeVisible();
    await expect(page.getByTestId("region-key-paste-confirm")).toBeDisabled();

    await page.getByTestId("region-key-paste-input").fill(hybrid.recipient);
    await expect(page.getByTestId("region-key-paste-invalid")).toHaveCount(0);
    await page.getByTestId("region-key-paste-confirm").click();

    const list = page.getByTestId("region-key-not-distributed-list");
    await expect(list).toContainText("lyon-dc2");
    expect(bodies).toEqual([{ recipient: hybrid.recipient }]);

    await page.getByTestId("region-key-force-confirm").click();
    await expect(list).toHaveCount(0);
    await expect.poll(() => bodies.length).toBe(2);
    expect(bodies[1]).toEqual({ recipient: hybrid.recipient, force: true });
    await expect(page.getByTestId(`region-key-fingerprint-${SLUG}`)).toHaveText(hybrid.fingerprint);
  });

  test("a classic shared region key is flagged", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await page.route("**/api/v1/orgs/test/private-regions", async (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      const response = await route.fetch();
      const json = await response.json();
      for (const row of json.data ?? []) {
        if (row.slug === SLUG) {
          row.keyMode = "shared";
          row.regionKey = { recipient: classic.recipient, fingerprint: classic.fingerprint, createdAt: new Date().toISOString() };
          row.regionKeyClassic = true;
          row.agentsWithRegionKey = 1;
        }
      }
      await route.fulfill({ response, json });
    });

    await page.goto("orgs/test/organization/private-locations");
    await expect(page.getByTestId(`region-key-${SLUG}`).getByTestId("region-key-classic-warning")).toBeVisible();
  });
});
