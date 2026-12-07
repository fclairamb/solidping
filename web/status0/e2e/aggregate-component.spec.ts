import { test, expect, type APIRequestContext } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * An aggregated component (spec 2026-12-06-02, issue #1273) built from a
 * hand-picked list of checks renders as ONE row on the public page: it names
 * none of its members, carries neither checkUid, checkGroupUid nor its rule,
 * and has no response time chart (several checks' latencies are not one
 * series), even on a page that shows response times.
 *
 * Seeds its own page against the real API, like maintenance-badge.spec.ts.
 */

const ORG_LOGINS = [
  { org: "default", email: "admin@solidping.io", password: "solidpass" },
  { org: "test", email: "test@test.com", password: "test" },
];

type Json = Record<string, unknown>;

async function login(
  request: APIRequestContext,
): Promise<{ org: string; token: string }> {
  const wanted = process.env.E2E_ORG;
  const candidates = wanted
    ? ORG_LOGINS.filter((c) => c.org === wanted)
    : ORG_LOGINS;
  for (const { org, email, password } of candidates) {
    const response = await request.post(`${BASE}/api/v1/auth/login`, {
      data: { org, email, password },
    });
    if (response.ok()) {
      const body = (await response.json()) as { accessToken: string };
      return { org, token: body.accessToken };
    }
  }
  throw new Error(`Could not log in to ${BASE} for any known seeded org`);
}

test.describe("Public status page — aggregated component", () => {
  test("renders one row with no response time chart", async ({ page, request }) => {
    const { org, token } = await login(request);
    const auth = { Authorization: `Bearer ${token}` };
    const suffix = Date.now().toString().slice(-9);

    const post = async (path: string, data: Json): Promise<Json> => {
      const response = await request.post(`${BASE}${path}`, { headers: auth, data });
      expect(response.status(), `POST ${path} -> ${await response.text()}`).toBeLessThan(300);
      return (await response.json()) as Json;
    };

    const memberNames = [`e2e-agg-one-${suffix}`, `e2e-agg-two-${suffix}`];
    const checkUids: string[] = [];
    for (const name of memberNames) {
      const check = await post(`/api/v1/orgs/${org}/checks`, {
        type: "http",
        name,
        config: { url: "https://example.com" },
        period: "00:05:00",
      });
      checkUids.push(String(check.uid));
    }

    const slug = `e2e-agg-${suffix}`.slice(0, 40);
    const statusPage = await post(`/api/v1/orgs/${org}/status-pages`, {
      name: `E2E Aggregate ${suffix}`,
      slug,
      visibility: "public",
      autoPublish: false,
      showResponseTime: true,
    });
    const section = await post(
      `/api/v1/orgs/${org}/status-pages/${statusPage.uid}/sections`,
      { name: "Core", slug: `core-${suffix}`.slice(0, 40) },
    );
    const publicName = `Core platform ${suffix}`;
    await post(
      `/api/v1/orgs/${org}/status-pages/${statusPage.uid}/sections/${section.uid}/resources`,
      { selector: { checkUids }, publicName, position: 0 },
    );

    try {
      const publicResp = await request.get(`${BASE}/api/v1/status-pages/${org}/${slug}`);
      expect(publicResp.status(), await publicResp.text()).toBe(200);
      const body = await publicResp.text();
      const payload = JSON.parse(body) as {
        sections?: { slug?: string; resources?: Json[] }[];
      };
      const resources =
        payload.sections?.find((s) => s.slug === section.slug)?.resources ?? [];
      expect(resources).toHaveLength(1);
      expect(resources[0].checkUid).toBeUndefined();
      expect(resources[0].checkGroupUid).toBeUndefined();
      expect(resources[0].selector).toBeUndefined();
      for (const name of memberNames) expect(body).not.toContain(name);

      await page.goto(`${BASE}${STATUS_BASE}/${org}/${slug}`);
      const rows = page.getByTestId("resource-row");
      await expect(rows).toHaveCount(1);
      await expect(rows).toContainText(publicName);
      // Wait for the details stage, then make sure no chart (nor its
      // placeholder) is held for the aggregate.
      await expect(page.getByTestId("response-time-placeholder")).toHaveCount(0);
      await expect(page.getByTestId("response-time-chart")).toHaveCount(0);
      for (const name of memberNames) {
        await expect(page.locator("body")).not.toContainText(name);
      }
    } finally {
      await request
        .delete(`${BASE}/api/v1/orgs/${org}/status-pages/${statusPage.uid}`, { headers: auth })
        .catch(() => {});
      for (const uid of checkUids) {
        await request
          .delete(`${BASE}/api/v1/orgs/${org}/checks/${uid}`, { headers: auth })
          .catch(() => {});
      }
    }
  });
});
