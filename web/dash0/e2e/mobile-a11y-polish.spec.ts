import { test, expect, API_BASE, type Page } from "./fixtures";

// Touch targets, truncation, scrollable regions, heading order and
// empty-table-header polish. Per-element assertions (no global counts):
// - checkbox/switch had no after: hit-area pseudo-element;
// - the sidebar toggle measured 16x28 on mobile (h-7 w-7, no min-h/min-w);
// - check names truncate with the full name revealed in a tooltip on hover
//   and keyboard focus (no native title on the name span);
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

  test("long check names truncate and the full name shows in a tooltip", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const longName = `A11y long name that never fits one column ${Date.now().toString().slice(-9)} trailing words to force truncation on a 390px phone`;
    const token = await getAuthToken(page);
    const uid = await createCheck(page, token, longName);
    try {
      for (const width of [390, 320]) {
        await page.setViewportSize({ width, height: 844 });
        await page.goto(`orgs/test/checks?q=A11y long name that never fits`);
        const nameSpan = page.getByTestId("check-row-name").first();
        await expect(nameSpan).toBeVisible();
        // The name truncates (never break-words) and carries no native
        // title; the full name is revealed by the tooltip instead.
        await expect(nameSpan).toHaveClass(/(^|\s)truncate(\s|$)/);
        await expect(nameSpan).not.toHaveClass(/break-words/);
        await expect(nameSpan).not.toHaveAttribute("title");

        // Hovering opens the tooltip with the full, untruncated name.
        await nameSpan.hover();
        const tooltip = page.getByTestId("check-row-name-tooltip");
        await expect(tooltip).toBeVisible();
        // Radix renders the visible text plus a visually-hidden role=tooltip
        // span with the same name, so assert containment rather than exact text.
        await expect(tooltip).toContainText(longName);

        // Keyboard focus on the link also opens the tooltip. Reload first:
        // the Radix tooltip lingers after the pointer leaves (close delay /
        // focus state), so hover and focus checks must be independent.
        await page.reload();
        await expect(
          page.getByTestId("check-row-name").first(),
        ).toBeVisible();
        await page.getByTestId("check-row-name-link").first().focus();
        await expect(tooltip).toBeVisible();
        await expect(tooltip).toContainText(longName);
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

});
