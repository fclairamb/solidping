import { test, expect, API_BASE, type Page } from "./fixtures";
import { elementContrast } from "./contrast";

// Touch targets, truncation, scrollable regions, heading order and
// empty-table-header polish. Per-element assertions (no global counts):
// - checkbox/switch had no after: hit-area pseudo-element;
// - the sidebar toggle measured 16x28 on mobile (h-7 w-7, no min-h/min-w);
// - check names were `truncate` (clipped) with no `title` below sm;
// - the availability table's scroll wrapper was not focusable (no tabindex,
//   no role, no label);
// - card titles rendered as <h3> (heading-order skip under the page h1);
// - the checks table's select/actions <th>s were empty (empty-table-header);
// - design-reference rendered a native <details> with a copy <button> nested
//   inside its <summary> (nested-interactive).

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function createCheck(
  page: Page,
  token: string,
  name: string,
): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name,
      type: "http",
      config: { url: "https://example.com/mobile-a11y-polish" },
      regions: ["default"],
    },
  });
  expect(resp.ok()).toBeTruthy();
  return ((await resp.json()) as { uid: string }).uid;
}

test.describe("Mobile a11y polish", () => {
  test("row checkboxes carry the >=24px hit-area pseudo-element", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11yHit ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);
    try {
      await page.goto(`orgs/test/checks?q=${name}`);
      const checkbox = page.getByTestId("check-row-checkbox").first();
      // The 16px visual box is unchanged; the ::after pseudo-element
      // (after:-inset-2) is CSS-guaranteed to pad the hit area to >= 24x24.
      await expect(checkbox).toHaveClass(/after:-inset-2/);
      const box = await checkbox.boundingBox();
      expect(box).not.toBeNull();
      expect(box!.height).toBeGreaterThanOrEqual(16);
      expect(box!.width).toBeGreaterThanOrEqual(16);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("switches carry the >=24px hit-area pseudo-element", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/checks/new");
    // The check form's Enabled switch renders the shared Switch primitive;
    // it is the first role="switch" on the new-check form.
    const switchEl = page.locator("button[role='switch']").first();
    await expect(switchEl).toBeVisible();
    await expect(switchEl).toHaveClass(/after:-inset-1\.5/);
  });

  test("mobile sidebar toggle is >=44px at 390px; compact on desktop", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const trigger = page.getByTestId("sidebar-trigger");

    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto("orgs/test/checks");
    const mobileBox = await trigger.boundingBox();
    expect(mobileBox).not.toBeNull();
    expect(mobileBox!.height).toBeGreaterThanOrEqual(44);
    expect(mobileBox!.width).toBeGreaterThanOrEqual(44);

    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("orgs/test/checks");
    const desktopBox = await trigger.boundingBox();
    expect(desktopBox).not.toBeNull();
    expect(desktopBox!.height).toBeLessThanOrEqual(32);
    expect(desktopBox!.width).toBeLessThanOrEqual(32);
  });

  test("row menu button carries the 44px hit-area pseudo-element", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11yMenu ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);
    try {
      await page.goto(`orgs/test/checks?q=${name}`);
      const menu = page.getByTestId("check-row-menu").first();
      await expect(menu).toBeVisible();
      await expect(menu).toHaveClass(/after:-inset-1\.5/);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("check names wrap on mobile and carry a title for sm+ hover", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const longName = `A11y long name that never fits one column ${Date.now().toString().slice(-9)} trailing words to force wrapping on a 390px phone`;
    const token = await getAuthToken(page);
    const uid = await createCheck(page, token, longName);
    try {
      for (const width of [390, 320]) {
        await page.setViewportSize({ width, height: 844 });
        await page.goto(`orgs/test/checks?q=A11y long name that never fits`);
        const nameSpan = page.getByTestId("check-row-name").first();
        await expect(nameSpan).toBeVisible();
        // Below sm the name wraps (break-words) instead of clipping
        // (truncate); from sm up it truncates with a title reveal.
        await expect(nameSpan).toHaveClass(/break-words/);
        const title = await nameSpan.getAttribute("title");
        expect(title).toBe(longName);
      }
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("availability table is a labelled, keyboard-focusable scroll region", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11yAvail ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);
    try {
      await page.goto(`orgs/test/checks/${uid}`);
      const card = page.getByTestId("availability-card");
      await expect(card).toBeVisible();
      const region = card.locator("[role='region']").first();
      await expect(region).toBeVisible();
      await expect(region).toHaveAttribute("tabindex", "0");
      const label = await region.getAttribute("aria-label");
      expect(label).toBeTruthy();
      await expect(region).toHaveClass(/focus-visible:ring-2/);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("check detail card titles are h2 (no h1 -> h3 skip)", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11yHead ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);
    try {
      await page.goto(`orgs/test/checks/${uid}`);
      await expect(
        page.getByRole("heading", { level: 2, name: /response times/i }),
      ).toBeVisible();
      await expect(
        page.getByRole("heading", { level: 2, name: /availability/i }),
      ).toBeVisible();
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("checks table select/actions column headers are named", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11yCols ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);
    try {
      await page.goto(`orgs/test/checks?q=${name}`);
      // The empty <th>s now carry sr-only text. Wait for the row so the
      // table is not a loading skeleton, then read the header cells.
      await expect(page.getByTestId("check-row-name").first()).toBeVisible();
      const headers = page.locator("table:visible").first().locator("thead th");
      await expect
        .poll(async () => (await headers.allTextContents()).map((t) => t.trim()))
        .toEqual(expect.arrayContaining(["Select", "Actions"]));
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("design-reference has no nested-interactive details and labels its inputs", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/design-reference");

    // The collapsible code demo unwrapped the copy button out of the
    // <summary>; the disclosure is an explicit aria-expanded button, and no
    // summary contains a nested interactive control.
    await expect(
      page.locator("details summary button, details summary a, details summary input"),
    ).toHaveCount(0);
    const toggle = page
      .getByRole("button", { name: /request payload/i })
      .first();
    await expect(toggle).toBeVisible();
    await expect(toggle).toHaveAttribute("aria-expanded", "false");
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-expanded", "true");

    // The demo search inputs are named.
    const search = page.getByRole("textbox", { name: "Search" }).first();
    await expect(search).toBeVisible();
  });

  test("resolved incident timestamp keeps >=4.5:1 contrast", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const minutesAgo = (m: number) =>
      new Date(Date.now() - m * 60_000).toISOString();
    const json = (body: unknown) => ({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(body),
    });
    const checkUid = "66666666-6666-6666-6666-666666666661";
    const incident = {
      uid: "77777777-7777-7777-7777-777777777772",
      number: 97,
      kind: "degraded",
      checkUid,
      checkSlug: "contrast-check",
      checkName: "Contrast Check",
      state: "resolved",
      title: "Contrast Check is degraded",
      startedAt: minutesAgo(56),
      resolvedAt: minutesAgo(8),
      resolutionType: "auto",
      failureCount: 2,
    };
    await page.route("**/api/v1/orgs/*/incidents**", (route) =>
      route.fulfill(json({ data: [incident], pagination: { total: 1, size: 50 } })),
    );
    await page.route("**/api/v1/orgs/*/checks**", (route) =>
      route.fulfill(
        json({
          data: [{ uid: checkUid, name: "Contrast Check", slug: "contrast-check", type: "http" }],
          pagination: { total: 1 },
        }),
      ),
    );
    await page.route("**/api/v1/orgs/*/check-groups**", (route) =>
      route.fulfill(json({ data: [] })),
    );

    await page.goto("orgs/test/incidents");
    await page.waitForLoadState("networkidle");

    const when = page.getByTestId("incident-when").first();
    await expect(when).toBeVisible();
    expect((await elementContrast(when)).ratio).toBeGreaterThanOrEqual(4.5);

    // Positive control: the helper reads a known-good heading as >=4.5 in
    // the same run, so a broken colour parser cannot pass this test.
    const heading = page.getByRole("heading", { level: 1 }).first();
    expect((await elementContrast(heading)).ratio).toBeGreaterThanOrEqual(4.5);
  });

  test("disabled dashboard row drops opacity dimming and keeps badge contrast", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const json = (body: unknown) => ({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(body),
    });
    const disabledCheck = {
      uid: "55555555-5555-5555-5555-555555555555",
      name: "Disabled Row",
      type: "http",
      enabled: false,
      status: "down",
      lastResult: { status: "down", durationMs: 142 },
    };
    const stats = {
      total: 1,
      enabled: 0,
      disabled: 1,
      byStatus: { down: 1 },
      down: 1,
      hardDown: 1,
      availability24h: null,
      availability7d: null,
      availability30d: null,
    };
    await page.route("**/api/v1/orgs/*/checks/stats*", (route) =>
      route.fulfill(json(stats)),
    );
    await page.route("**/api/v1/orgs/*/checks*", (route) => {
      const url = route.request().url();
      if (url.includes("/checks/stats")) return route.continue();
      return route.fulfill(
        json({ data: [disabledCheck], pagination: { total: 1, limit: 20 } }),
      );
    });
    await page.route("**/api/v1/orgs/*/incidents*", (route) =>
      route.fulfill(json({ data: [], pagination: { total: 0 } })),
    );
    await page.route("**/api/v1/orgs/*/availability/buckets*", (route) =>
      route.fulfill(
        json({
          data: {},
          bucketSeconds: 3600,
          windowStart: new Date(Date.now() - 24 * 3600_000).toISOString(),
          windowEnd: new Date().toISOString(),
        }),
      ),
    );

    await page.goto("orgs/test");
    const row = page.locator(
      '[data-testid="glance-row"][data-check-name="Disabled Row"]',
    );
    await expect(row).toBeVisible();
    await expect(row.locator(".opacity-60")).toHaveCount(0);
    const badge = row.getByTestId("status-badge");
    await expect(badge).toBeVisible();
    expect((await elementContrast(badge)).ratio).toBeGreaterThanOrEqual(4.5);

    const title = page.getByTestId("checks-glance-title");
    expect((await elementContrast(title)).ratio).toBeGreaterThanOrEqual(4.5);
  });
});
