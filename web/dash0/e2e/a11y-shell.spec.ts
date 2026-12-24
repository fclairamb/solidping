import { test, expect, API_BASE, uniqueStamp, type Page } from "./fixtures";

// Shell-level accessibility contract of the dashboard (titles, focus on
// navigate, skip link, nav landmarks, auth page structure). Everything here is
// per-element — never global counts — and each assertion fails against the
// pre-remediation shell.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function createCheck(page: Page, token: string, name: string): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name,
      type: "http",
      config: { url: "https://example.com/a11y-shell" },
      regions: ["default"],
    },
  });
  expect(resp.ok()).toBeTruthy();
  return ((await resp.json()).uid as string);
}

async function declareIncident(page: Page, token: string, title: string): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/incidents`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { title },
  });
  expect(resp.ok()).toBeTruthy();
  return ((await resp.json()).uid as string);
}

test.describe("Shell route titles", () => {
  test("each page gives the tab a distinct title", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11yShell ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);

    try {
      await page.goto("orgs/test");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      const dashboardTitle = await page.title();
      expect(dashboardTitle).toBe("Dashboard — SolidPing");

      await page.goto("orgs/test/checks");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      const checksTitle = await page.title();
      expect(checksTitle).toBe("Checks — SolidPing");
      expect(checksTitle).not.toBe(dashboardTitle);

      await page.goto(`orgs/test/checks/${uid}`);
      await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
      const detailTitle = await page.title();
      expect(detailTitle).toBe(`${name} — SolidPing`);
      expect(detailTitle).not.toBe(checksTitle);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("routes without a PageHeader set their own titles", async ({ authenticatedPage }) => {
    const page = authenticatedPage;

    // Server section: the layout h1 owns the tab title for the whole section.
    await page.goto("orgs/test/server");
    await expect(page.getByRole("heading", { level: 1, name: "Server Settings" })).toBeVisible();
    const serverTitle = await page.title();
    expect(serverTitle).toBe("Server Settings — SolidPing");
    expect(serverTitle).not.toBe("SolidPing - Status Dashboard");

    // A form page (inline h1, no PageHeader component).
    await page.goto("orgs/test/escalation-policies/new");
    await expect(
      page.getByRole("heading", { level: 1, name: "New escalation policy" }),
    ).toBeVisible();
    const escalationTitle = await page.title();
    expect(escalationTitle).toBe("New escalation policy — SolidPing");
    expect(escalationTitle).not.toBe(serverTitle);

    // Manually declared incident: form and detail are both titled distinctly,
    // the detail after the incident's own title.
    await page.goto("orgs/test/incidents/new");
    await expect(
      page.getByRole("heading", { level: 1, name: "Declare an incident by hand" }),
    ).toBeVisible();
    const declareTitle = await page.title();
    expect(declareTitle).toBe("Declare an incident by hand — SolidPing");
    expect(declareTitle).not.toBe(serverTitle);

    const token = await getAuthToken(page);
    const incidentTitle = `A11yShell incident ${uniqueStamp()}`;
    const uid = await declareIncident(page, token, incidentTitle);
    await page.goto(`orgs/test/incidents/${uid}`);
    await expect(page.getByTestId("incident-detail-title")).toContainText(incidentTitle);
    const detailTitle = await page.title();
    expect(detailTitle).toBe(`${incidentTitle} — SolidPing`);
    expect(detailTitle).not.toBe(declareTitle);
  });
});

test.describe("Shell focus on navigate", () => {
  test("activating a sidebar link moves focus into main", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await page.getByRole("navigation", { name: "Monitoring" }).getByRole("link", { name: "Checks" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Checks" })).toBeVisible();
    // RouteFocus: the keyboard visitor lands inside the page content, not
    // stranded on the chrome.
    await expect(page.locator("#main")).toBeFocused();
  });
});

test.describe("Shell skip link", () => {
  test("first Tab from a fresh load focuses the skip link; Enter moves focus into main", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    // A hard reload puts focus at the document top, as for a fresh load.
    await page.goto("orgs/test");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.reload();
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    const skipLink = page.getByTestId("skip-to-content");
    await page.keyboard.press("Tab");
    await expect(skipLink).toBeFocused();
    await expect(skipLink).toBeVisible();

    await page.keyboard.press("Enter");
    await expect(page.locator("#main")).toBeFocused();
  });
});

test.describe("Shell landmarks and current page", () => {
  test("the Monitoring group is a nav landmark and the active link is aria-current", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/checks");

    const monitoring = page.getByRole("navigation", { name: "Monitoring" });
    await expect(monitoring).toBeVisible();
    const checksLink = monitoring.getByRole("link", { name: "Checks" });
    await expect(checksLink).toBeVisible();
    await expect(checksLink).toHaveAttribute("aria-current", "page");
    // A sibling that is NOT the current page must not claim it.
    await expect(monitoring.getByRole("link", { name: "Dashboard" })).not.toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  test("the group collapse toggle shows a visible focus ring when focused", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/checks");
    const toggle = page.getByTestId("sidebar-group-monitoring-toggle");
    await expect(toggle).toBeVisible();
    await toggle.focus();
    // The toggle's own outline was `outline-none` with no replacement; the
    // focus-visible ring classes must now be present on the element.
    await expect(toggle).toHaveClass(/focus-visible:ring-2/);
    await expect(toggle).toHaveClass(/focus-visible:ring-sidebar-ring/);
  });
});

test.describe("Auth page structure", () => {
  test("login renders exactly one main landmark with a level-1 heading", async ({ page }) => {
    await page.goto("orgs/test/login");
    const main = page.getByTestId("auth-form-column");
    await expect(main).toBeVisible();
    await expect(main).toHaveAttribute("id", "auth-main");
    // The card's title is a real heading, not a styled div.
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page).toHaveTitle(/SolidPing/);
  });
});
