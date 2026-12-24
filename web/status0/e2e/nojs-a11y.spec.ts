import { test, expect, type APIRequestContext } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

const ORG_LOGINS = [
  { org: "default", email: "admin@solidping.io", password: "solidpass" },
  { org: "test", email: "test@test.com", password: "test" },
];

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

/**
 * Seeds a public status page with one resource whose heartbeat check has a
 * result, so the server-rendered no-JS snapshot actually contains availability
 * bars and the status legend (the shipped seed page has neither).
 */
async function seedNoJsPage(request: APIRequestContext): Promise<{
  org: string;
  slug: string;
  pageUid: string;
  checkUid: string;
  token: string;
}> {
  const { org, token } = await login(request);
  const auth = { Authorization: `Bearer ${token}` };
  const suffix = Date.now().toString().slice(-9);
  const post = async (path: string, data: Record<string, unknown>) => {
    const response = await request.post(`${BASE}${path}`, {
      headers: auth,
      data,
    });
    expect(
      response.status(),
      `POST ${path} -> ${await response.text()}`,
    ).toBeLessThan(300);
    return (await response.json()) as Record<string, unknown>;
  };

  const hbToken = `e2e-nojs-${suffix}`;
  const check = await post(`/api/v1/orgs/${org}/checks`, {
    type: "heartbeat",
    name: `e2e-nojs-hb-${suffix}`,
    config: { token: hbToken },
    period: "01:00:00",
  });
  const ping = await request.get(
    `${BASE}/api/v1/heartbeat/${org}/${check.uid}?token=${hbToken}&status=up`,
  );
  expect(ping.status(), await ping.text()).toBe(200);

  const slug = `e2e-nojs-${suffix}`.slice(0, 40);
  const page = await post(`/api/v1/orgs/${org}/status-pages`, {
    name: `E2E NoJS ${suffix}`,
    slug,
    visibility: "public",
  });
  const section = await post(
    `/api/v1/orgs/${org}/status-pages/${page.uid}/sections`,
    { name: "Core", slug: `core-${suffix}`.slice(0, 40) },
  );
  await post(
    `/api/v1/orgs/${org}/status-pages/${page.uid}/sections/${section.uid}/resources`,
    { checkUid: check.uid, position: 0 },
  );

  return {
    org,
    slug,
    pageUid: page.uid as string,
    checkUid: check.uid as string,
    token,
  };
}

/**
 * The no-JS snapshot: with JavaScript disabled the served
 * <noscript> block must still be a readable document — real <main> landmark,
 * uptime bars whose values are actual text, and a legend naming the status
 * colors. The English status words hold for the seeded pages, which have no
 * language set (the snapshot falls back to English).
 */
test.use({ javaScriptEnabled: false });

test.describe("No-JS snapshot accessibility", () => {
  test("the snapshot is a main landmark with bars as text and a legend", async ({
    page,
    request,
  }) => {
    const seeded = await seedNoJsPage(request);
    const auth = { Authorization: `Bearer ${seeded.token}` };

    try {
      await page.goto(`${BASE}${STATUS_BASE}/${seeded.org}/${seeded.slug}`);
      await expect(page.getByRole("main")).toBeVisible();

      const main = page.locator("main.sp-nojs");
      await expect(main).toBeVisible();

      // Every uptime bar exposes its tooltip as real text (screen-reader span).
      const bars = main.locator(".bars > span");
      await expect(bars.first()).toBeVisible({ timeout: 10_000 });
      const barCount = await bars.count();
      expect(barCount).toBeGreaterThan(0);
      for (let i = 0; i < barCount; i++) {
        const bar = bars.nth(i);
        const title = await bar.getAttribute("title");
        expect(title).toBeTruthy();
        await expect(bar).toContainText(title as string);
      }

      // One page-level legend names the status colors under the bars
      // (never repeated under every check).
      await expect(main.locator(".legend")).toHaveCount(1);
      const legend = main.locator(":scope > .legend");
      await expect(legend).toBeVisible();
      await expect(legend.locator(".sw")).toHaveCount(4);
      await expect(legend).toContainText("Operational");
      await expect(legend).toContainText("Degraded");
      await expect(legend).toContainText("Outage");
      await expect(legend).toContainText("Maintenance");
    } finally {
      await request.delete(
        `${BASE}/api/v1/orgs/${seeded.org}/status-pages/${seeded.pageUid}`,
        { headers: auth },
      );
      await request.delete(
        `${BASE}/api/v1/orgs/${seeded.org}/checks/${seeded.checkUid}`,
        { headers: auth },
      );
    }
  });
});
