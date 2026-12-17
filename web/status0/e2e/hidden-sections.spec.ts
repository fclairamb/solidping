import { test, expect, type APIRequestContext } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Issue #1593: a status page can hide its Recent updates timeline (with the
 * Show older updates control) and its collapsed Show past incidents section.
 * Active content stays; the blocks return when the settings are reset.
 */

const ORG_LOGINS = [
  { org: "default", email: "admin@solidping.io", password: "solidpass" },
  { org: "test", email: "test@test.com", password: "test" },
];

type Json = Record<string, unknown>;

async function login(request: APIRequestContext): Promise<{ org: string; token: string }> {
  const wanted = process.env.E2E_ORG;
  const candidates = wanted ? ORG_LOGINS.filter((c) => c.org === wanted) : ORG_LOGINS;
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

async function seedHiddenPage(request: APIRequestContext): Promise<{
  org: string;
  slug: string;
  uid: string;
  token: string;
  cleanup: () => Promise<void>;
}> {
  const { org, token } = await login(request);
  const auth = { Authorization: `Bearer ${token}` };
  const suffix = Date.now().toString().slice(-8);
  const slug = `e2e-hidden-${suffix}`;
  const posted: string[] = [];

  const post = async (path: string, data: Json): Promise<Json> => {
    const response = await request.post(`${BASE}${path}`, { headers: auth, data });
    expect(response.status(), `POST ${path} -> ${await response.text()}`).toBeLessThan(300);
    return (await response.json()) as Json;
  };

  const page = await post(`/api/v1/orgs/${org}/status-pages`, {
    name: `E2E Hidden ${suffix}`,
    slug,
    visibility: "public",
    settings: {
      recentUpdates: { hidden: true },
      pastIncidents: { hidden: true },
    },
  });
  posted.push(`/api/v1/orgs/${org}/status-pages/${page.uid}`);

  const update = await post(`/api/v1/orgs/${org}/status-updates`, {
    statusPageUid: page.uid,
    kind: "info",
    title: `Hidden timeline update ${suffix}`,
    bodyMarkdown: "This update exists so the timeline has something to render.",
    publishedAt: new Date().toISOString(),
  });
  posted.push(`/api/v1/orgs/${org}/status-updates/${update.uid}`);

  return {
    org,
    slug,
    uid: page.uid as string,
    token,
    cleanup: async () => {
      for (const path of posted.reverse()) {
        await request.delete(`${BASE}${path}`, { headers: auth });
      }
    },
  };
}

test.describe("Status page hidden sections", () => {
  test("hides Recent updates, Show older updates and past incidents; reset brings them back", async ({
    page,
    request,
  }) => {
    const seeded = await seedHiddenPage(request);
    try {
      await page.goto(`${BASE}${STATUS_BASE}/${seeded.org}/${seeded.slug}`);
      await expect(page.getByRole("heading", { name: `E2E Hidden` })).toBeVisible({ timeout: 15_000 });

      await expect(
        page.getByRole("heading", { name: "Recent updates", exact: true }),
      ).toHaveCount(0);
      await expect(page.getByTestId("show-older-updates")).toHaveCount(0);
      await expect(page.getByTestId("incident-history")).toHaveCount(0);
      await expect(page.getByTestId("incident-history-toggle")).toHaveCount(0);

      // The public incidents endpoint keeps answering while the section is
      // hidden (TV boards and API consumers depend on it).
      const incidents = await request.get(
        `${BASE}/api/v1/status-pages/${seeded.org}/${seeded.slug}/incidents`,
      );
      expect(incidents.status()).toBe(200);

      // Reset both sections with explicit null: defaults are shown.
      const patched = await request.patch(
        `${BASE}/api/v1/orgs/${seeded.org}/status-pages/${seeded.uid}`,
        {
          headers: { Authorization: `Bearer ${seeded.token}` },
          data: { settings: { recentUpdates: null, pastIncidents: null } },
        },
      );
      expect(patched.status(), await patched.text()).toBeLessThan(300);

      await page.reload();
      await expect(
        page.getByRole("heading", { name: "Recent updates", exact: true }),
      ).toBeVisible({ timeout: 15_000 });
      await expect(page.getByTestId("show-older-updates")).toBeVisible();
      await expect(page.getByTestId("incident-history")).toBeVisible();
      await expect(page.getByTestId("incident-history-toggle")).toHaveText("Show past incidents");
    } finally {
      await seeded.cleanup();
    }
  });
});
