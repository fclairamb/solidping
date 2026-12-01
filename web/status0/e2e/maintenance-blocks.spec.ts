import { test, expect, type APIRequestContext } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Specs 2026-11-27-06 and 2026-12-01-03: the public page lists the windows
 * published on it in three blocks (ongoing, upcoming, past), each hidden when
 * empty, and never shows a window nobody published on it.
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

interface Seed {
  org: string;
  url: string;
  name: string;
  token: string;
  statusPageUid: string;
  cleanup: () => Promise<void>;
}

const HOUR = 3600_000;

async function seedPage(request: APIRequestContext): Promise<Seed> {
  const { org, token } = await login(request);
  const auth = { Authorization: `Bearer ${token}` };
  const suffix = Date.now().toString().slice(-8);
  const created: string[] = [];

  const post = async (path: string, data: Json): Promise<Json> => {
    const response = await request.post(`${BASE}${path}`, {
      headers: auth,
      data,
    });
    expect(
      response.status(),
      `POST ${path} -> ${await response.text()}`,
    ).toBeLessThan(300);
    return (await response.json()) as Json;
  };

  const check = await post(`/api/v1/orgs/${org}/checks`, {
    type: "http",
    name: `e2e-mb-${suffix}`,
    config: { url: "https://example.com" },
    period: "00:05:00",
  });
  created.push(`/api/v1/orgs/${org}/checks/${check.uid}`);

  const slug = `e2e-mb-${suffix}`;
  const statusPage = await post(`/api/v1/orgs/${org}/status-pages`, {
    name: `E2E Maintenance ${suffix}`,
    slug,
    visibility: "public",
    autoPublish: false,
  });
  created.push(`/api/v1/orgs/${org}/status-pages/${statusPage.uid}`);

  const section = await post(
    `/api/v1/orgs/${org}/status-pages/${statusPage.uid}/sections`,
    { name: "Core", slug: `core-${suffix}` },
  );
  const name = `Billing component ${suffix}`;
  await post(
    `/api/v1/orgs/${org}/status-pages/${statusPage.uid}/sections/${section.uid}/resources`,
    { checkUid: check.uid, publicName: name, position: 0 },
  );

  const now = Date.now();
  const windows: Array<{ title: string; start: number; end: number; publish: boolean }> = [
    { title: "E2E ongoing", start: now - HOUR, end: now + HOUR, publish: true },
    { title: "E2E upcoming", start: now + 2 * HOUR, end: now + 3 * HOUR, publish: true },
    { title: "E2E past", start: now - 30 * HOUR, end: now - 29 * HOUR, publish: true },
    // Targets the page's check but is never published on it: internal.
    { title: "E2E internal", start: now + 4 * HOUR, end: now + 5 * HOUR, publish: false },
  ];
  for (const w of windows) {
    const created_ = await post(`/api/v1/orgs/${org}/maintenance-windows`, {
      title: `${w.title} ${suffix}`,
      description: `${w.title} description`,
      startAt: new Date(w.start).toISOString(),
      endAt: new Date(w.end).toISOString(),
      recurrence: "none",
      statusPageUids: w.publish ? [statusPage.uid] : [],
    });
    created.push(`/api/v1/orgs/${org}/maintenance-windows/${created_.uid}`);
    const set = await request.put(
      `${BASE}/api/v1/orgs/${org}/maintenance-windows/${created_.uid}/checks`,
      { headers: auth, data: { checkUids: [check.uid] } },
    );
    expect(set.status(), await set.text()).toBeLessThan(300);
  }

  return {
    org,
    url: `${BASE}${STATUS_BASE}/${org}/${slug}`,
    name,
    token,
    statusPageUid: statusPage.uid as string,
    cleanup: async () => {
      for (const path of created.reverse()) {
        await request.delete(`${BASE}${path}`, { headers: auth }).catch(() => {});
      }
    },
  };
}

test.describe("Public status page - maintenance blocks", () => {
  test("shows ongoing, upcoming and past, never an unpublished window", async ({
    page,
    request,
  }) => {
    const fx = await seedPage(request);
    try {
      await page.goto(fx.url);

      const ongoing = page.getByTestId("maintenance-ongoing");
      await expect(ongoing).toBeVisible();
      await expect(page.getByTestId("maintenance-ongoing-item")).toHaveCount(1);
      await expect(ongoing).toContainText("E2E ongoing");
      await expect(ongoing).toContainText(fx.name);
      await expect(page.getByTestId("maintenance-active-badge")).toHaveCount(1);

      const upcoming = page.getByTestId("maintenance-upcoming");
      await expect(upcoming).toContainText("E2E upcoming");
      await expect(upcoming).toContainText("E2E upcoming description");
      await expect(page.getByTestId("maintenance-upcoming-item")).toHaveCount(1);

      const past = page.getByTestId("maintenance-past");
      await expect(past).toContainText("E2E past");
      await expect(page.getByTestId("maintenance-past-item")).toHaveCount(1);

      await expect(page.getByText("E2E internal")).toHaveCount(0);
    } finally {
      await fx.cleanup();
    }
  });

  test("0 days hides the upcoming and past blocks", async ({ page, request }) => {
    const fx = await seedPage(request);
    try {
      const patched = await request.patch(
        `${BASE}/api/v1/orgs/${fx.org}/status-pages/${fx.statusPageUid}`,
        {
          headers: { Authorization: `Bearer ${fx.token}` },
          data: { maintenanceUpcomingDays: 0, maintenancePastDays: 0 },
        },
      );
      expect(patched.status(), await patched.text()).toBeLessThan(300);

      await page.goto(fx.url);
      await expect(page.getByTestId("maintenance-ongoing")).toBeVisible();
      await expect(page.getByTestId("maintenance-upcoming")).toHaveCount(0);
      await expect(page.getByTestId("maintenance-past")).toHaveCount(0);
    } finally {
      await fx.cleanup();
    }
  });

  test("renders nothing when no window is published", async ({ page, request }) => {
    const fx = await seedPage(request);
    try {
      const list = await request.get(
        `${BASE}/api/v1/orgs/${fx.org}/maintenance-windows?limit=100`,
        { headers: { Authorization: `Bearer ${fx.token}` } },
      );
      const windows = ((await list.json()) as { data: Array<{ uid: string; statusPageUids: string[] }> }).data;
      for (const w of windows.filter((x) => x.statusPageUids.includes(fx.statusPageUid))) {
        const res = await request.patch(
          `${BASE}/api/v1/orgs/${fx.org}/maintenance-windows/${w.uid}`,
          {
            headers: { Authorization: `Bearer ${fx.token}` },
            data: { statusPageUids: [] },
          },
        );
        expect(res.status(), await res.text()).toBeLessThan(300);
      }

      await page.goto(fx.url);
      await expect(page.getByTestId("resource-row")).toHaveCount(1);
      await expect(page.getByTestId("maintenance-blocks")).toHaveCount(0);
    } finally {
      await fx.cleanup();
    }
  });
});
