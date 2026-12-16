import { test, expect, API_BASE, type Page, uniqueStamp } from "./fixtures";

// Spec 2026-08-28-17: after the first check exists, the dashboard shows a
// getting-started checklist. Two properties are what make it worth shipping,
// and both are asserted here rather than inferred:
//
//   - completion is DERIVED from real resources — creating an integration
//     flips the row with nothing stored anywhere, and
//   - minimizing and hiding are SERVER-SIDE per user per org: they survive a
//     full reload (which a localStorage flag would too), follow the user to
//     another browser context, and are undone from the account page.
//
// Every test works from a throwaway org created through the real POST
// /api/v1/orgs by a freshly seeded zero-org user, so nothing here can disturb
// the shared `test` fixture org. Note that such an org is NOT blank: spec
// 2026-08-28-15 seeds a default email integration and a weekly report
// schedule for every self-created org, so it starts at 3/5 once a check
// exists. The alerting-step test deletes the seeded integration first, so it
// observes a real false → true transition instead of passing by accident.
//
// Seeding a user + org + check is the expensive part, so each test seeds once
// and asserts everything that seed can show: the read-only properties of a
// fresh card together, the in-card interactions together, and the sidebar
// entry with its minimize / hide flows (spec 2026-12-16-11) on their own.
test.describe("Getting-started checklist", () => {
  async function seedBrowserSession(
    page: Page,
    session: {
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
      slug?: string;
    },
  ) {
    await page.addInitScript(
      ({ accessToken, refreshToken, expiresIn, slug }) => {
        localStorage.setItem("solidping_session_token", accessToken as string);
        if (refreshToken) {
          localStorage.setItem(
            "solidping_refresh_token",
            refreshToken as string,
          );
        }
        if (expiresIn) {
          localStorage.setItem(
            "solidping_expires_at",
            String(Date.now() + Number(expiresIn) * 1000),
          );
          localStorage.setItem("solidping_expires_in", String(expiresIn));
        }
        if (slug) {
          localStorage.setItem("solidping_org", slug as string);
        }
      },
      {
        accessToken: session.accessToken,
        refreshToken: session.refreshToken ?? "",
        expiresIn: session.expiresIn ?? 0,
        slug: session.slug ?? "",
      },
    );
  }

  /** Creates a zero-org user, an org they own, and one (disabled) check. */
  async function seedOrgWithCheck(page: Page) {
    const stamp = uniqueStamp();
    const email = `onboard-${stamp}@unknown.example`;
    const password = "Strong-Pass-123!";

    const createUserResp = await page.request.post(
      `${API_BASE}/api/v1/test/users`,
      { data: { email, password, name: "Onboarding Owner" } },
    );
    if (createUserResp.status() !== 201) {
      test.skip(
        true,
        `test user-seed endpoint unavailable (server not in SP_RUNMODE=test?): ${createUserResp.status()}`,
      );
    }

    const loginResp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
      data: { email, password },
    });
    expect(loginResp.status()).toBe(200);
    const session = (await loginResp.json()) as { accessToken: string };

    const slug = `onb-${stamp}`;
    const createOrgResp = await page.request.post(`${API_BASE}/api/v1/orgs`, {
      headers: { Authorization: `Bearer ${session.accessToken}` },
      data: { name: `Acme Onboarding ${stamp}`, slug },
    });
    expect(createOrgResp.status()).toBe(201);

    const org = (await createOrgResp.json()) as {
      slug: string;
      accessToken: string;
      refreshToken?: string;
      expiresIn?: number;
    };
    const auth = { Authorization: `Bearer ${org.accessToken}` };

    // Disabled so the check never actually leaves the box — the checklist
    // only cares that the org HAS one, and an enabled HTTP check would make
    // this suite depend on outbound network.
    const checkResp = await page.request.post(
      `${API_BASE}/api/v1/orgs/${org.slug}/checks`,
      {
        headers: auth,
        data: {
          name: "Acme site",
          slug: "acme-site",
          type: "http",
          enabled: false,
          config: { url: "https://acme.com" },
        },
      },
    );
    expect(checkResp.status()).toBe(201);

    await seedBrowserSession(page, { ...org, slug: org.slug });

    return { orgSlug: org.slug, auth, session: org };
  }

  async function listIntegrations(
    page: Page,
    orgSlug: string,
    auth: Record<string, string>,
  ) {
    const resp = await page.request.get(
      `${API_BASE}/api/v1/orgs/${orgSlug}/integrations`,
      { headers: auth },
    );
    expect(resp.status()).toBe(200);
    return ((await resp.json()) as { data?: { uid: string }[] }).data ?? [];
  }

  async function openDashboard(page: Page, orgSlug: string) {
    await page.goto(`orgs/${orgSlug}`);
    await page.waitForLoadState("networkidle");
  }

  test("a fresh org's card: appears with the check step ticked, a real progress bar with one 'next up' row, muted done steps, usable at mobile width", async ({
    page,
  }) => {
    const { orgSlug } = await seedOrgWithCheck(page);

    await openDashboard(page, orgSlug);

    const card = page.getByTestId("onboarding-checklist");
    await expect(card).toBeVisible();

    // Step 1 opens completed on purpose — that is the "this thing works"
    // signal, not a bug.
    await expect(page.getByTestId("onboarding-step-check")).toHaveAttribute(
      "data-done",
      "true",
    );

    // Nothing has been published or shared yet, so these are genuinely open.
    // Their `false` is the control for the `true` above.
    await expect(page.getByTestId("onboarding-step-statusPage")).toHaveAttribute(
      "data-done",
      "false",
    );
    await expect(page.getByTestId("onboarding-step-team")).toHaveAttribute(
      "data-done",
      "false",
    );

    // Every step links somewhere; the status-page one lands on the list, not
    // the blank create form (spec 2026-08-30-10) — the list carries its own
    // "create a page for me" wand, so dropping the user into an empty form
    // skips the better entry point.
    await expect(
      page.getByTestId("onboarding-step-statusPage-cta"),
    ).toHaveAttribute("href", /\/status-pages$/);

    // --- The header carries a real progress bar and the first open step is
    // the only "next up" row.

    // `data-next` is carried by the step ROWS only (the status wells inside
    // them carry data-done but not data-next), so this is the row set.
    const rows = card.locator("[data-next]");
    const states = await rows.evaluateAll((nodes) =>
      nodes.map((node) => ({
        done: node.getAttribute("data-done"),
        next: node.getAttribute("data-next"),
      })),
    );
    const total = states.length;
    const doneCount = states.filter((row) => row.done === "true").length;

    // A self-created org starts at 3/5 (spec 2026-08-28-15 seeds an email
    // channel and a report schedule), so there is genuinely both a done row
    // and an open row here — these two bounds are the positive control that
    // the assertions below are not passing on a degenerate list.
    expect(total).toBeGreaterThan(0);
    expect(doneCount).toBeGreaterThan(0);
    expect(doneCount).toBeLessThan(total);

    // Spec 2026-09-03-01 replaced "N of M done" as the ONLY progress signal
    // with a real bar; its value has to agree with the rows rather than be
    // decorative.
    const bar = card.getByRole("progressbar");
    await expect(bar).toBeVisible();
    await expect(bar).toHaveAttribute("aria-valuemax", String(total));
    await expect(bar).toHaveAttribute("aria-valuenow", String(doneCount));

    // Exactly one focal row, and it is the FIRST step still open — that is
    // the whole point of the "next up" treatment.
    const firstOpenIndex = states.findIndex((row) => row.done === "false");
    expect(firstOpenIndex).toBeGreaterThanOrEqual(0);
    expect(states.map((row) => row.next)).toEqual(
      states.map((_, i) => (i === firstOpenIndex ? "true" : "false")),
    );

    // --- A done step is muted, not struck through.

    // The check step is done the moment the card appears, so this is a real
    // done row rather than a hypothetical one. Five struck-through titles
    // read as a wall of deletions instead of a finished setup, which is why
    // spec 2026-09-03-01 removed the strikethrough outright.
    const doneRow = page.getByTestId("onboarding-step-check");
    await expect(doneRow).toHaveAttribute("data-done", "true");
    const doneDecoration = await doneRow
      .locator("p")
      .first()
      .evaluate((el) => getComputedStyle(el).textDecorationLine);
    expect(doneDecoration).toBe("none");

    // Positive control: a pending title is measured the same way and is also
    // undecorated, so the assertion above really is reading text-decoration.
    const pendingRow = page.getByTestId("onboarding-step-team");
    await expect(pendingRow).toHaveAttribute("data-done", "false");
    const pendingDecoration = await pendingRow
      .locator("p")
      .first()
      .evaluate((el) => getComputedStyle(el).textDecorationLine);
    expect(pendingDecoration).toBe("none");

    // --- Stays usable at mobile width.

    await page.setViewportSize({ width: 375, height: 812 });
    await openDashboard(page, orgSlug);

    await expect(page.getByTestId("onboarding-checklist")).toBeVisible();
    await expect(page.getByTestId("onboarding-dismiss")).toBeVisible();
    await expect(page.getByTestId("onboarding-step-check-cta")).toBeVisible();

    // No fixed-width element may force the page wider than the viewport.
    const hasHorizontalOverflow = await page.evaluate(
      () =>
        document.documentElement.scrollWidth >
        document.documentElement.clientWidth,
    );
    expect(hasHorizontalOverflow).toBe(false);
  });

  test("in-card interactions: the test alert reports what the server said without navigating away, the alerting step is derived from real channels, and a row's body navigates to its step", async ({
    page,
  }) => {
    const { orgSlug, auth } = await seedOrgWithCheck(page);

    // --- The test-alert button reports what the server actually said, and
    // fires without navigating away.

    // The endpoint answers 200 either way, so both outcomes are stubbed and
    // both are asserted: a failure must render the server's message, never a
    // silent success.
    let succeed = true;
    await page.route("**/api/v1/orgs/*/integrations/*/test", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(
          succeed
            ? {
                success: true,
                statusCode: 0,
                durationMs: 12,
                detail: "Delivered to alice@acme.com",
              }
            : {
                success: false,
                statusCode: 0,
                durationMs: 3,
                error: "SMTP is not configured on this server",
              },
        ),
      }),
    );

    // The seeded default email channel is what gives the card its button.
    await openDashboard(page, orgSlug);
    const dashboardUrl = page.url();

    // The alerts row nests a second interactive element (the test-alert
    // button) inside the row's stretched navigation target. Clicking it must
    // fire the test alert and must NOT trigger the row's own navigation to
    // the integrations page — this is the load-bearing assertion that the
    // nested-interactive handling (stopPropagation / z-index layering)
    // actually works, not just that the button is clickable in isolation.
    await page.getByTestId("onboarding-test-alert").click();
    await expect(
      page.locator("[data-sonner-toaster]"),
    ).toContainText("Delivered to alice@acme.com");
    expect(page.url()).toBe(dashboardUrl);
    await expect(page.getByTestId("onboarding-checklist")).toBeVisible();

    succeed = false;
    await page.getByTestId("onboarding-test-alert").click();
    await expect(
      page.locator("[data-sonner-toaster]"),
    ).toContainText("SMTP is not configured on this server");

    // --- The alerting step is derived: it flips when a channel appears, with
    // nothing stored.

    // A self-created org is seeded with a default email channel, so start by
    // removing it — otherwise "creating an integration flips the step" would
    // pass without the step ever having been false.
    for (const integration of await listIntegrations(page, orgSlug, auth)) {
      const del = await page.request.delete(
        `${API_BASE}/api/v1/orgs/${orgSlug}/integrations/${integration.uid}`,
        { headers: auth },
      );
      expect(del.status()).toBeLessThan(300);
    }
    expect(await listIntegrations(page, orgSlug, auth)).toHaveLength(0);

    await openDashboard(page, orgSlug);
    await expect(page.getByTestId("onboarding-step-alerts")).toHaveAttribute(
      "data-done",
      "false",
    );
    // With no email channel there is nothing to send a test alert through.
    await expect(page.getByTestId("onboarding-test-alert")).toHaveCount(0);

    const created = await page.request.post(
      `${API_BASE}/api/v1/orgs/${orgSlug}/integrations`,
      {
        headers: auth,
        data: {
          type: "email",
          name: "Ops mailbox",
          enabled: true,
          isDefault: true,
          settings: { to: ["alice@acme.com"] },
        },
      },
    );
    expect(created.status()).toBe(201);

    await openDashboard(page, orgSlug);
    await expect(page.getByTestId("onboarding-step-alerts")).toHaveAttribute(
      "data-done",
      "true",
    );
    await expect(page.getByTestId("onboarding-test-alert")).toBeVisible();

    // --- Clicking a step row's body (not the CTA button) navigates to the
    // step's route. Last, because it leaves the dashboard.

    // The "team" step's own CTA links to the members page; clicking the
    // row's status icon (well away from the CTA button) must navigate the
    // same way the CTA itself would, proving the whole row is one stretched
    // click target rather than just the small button on the right. `force`
    // is required and is itself part of the proof: Playwright's
    // actionability check reports that the CTA link's stretched overlay is
    // exactly what receives the hit-test at this point (not the status
    // icon) — that is the click-through mechanism working as designed, not
    // an accidental cover-up.
    await page.getByTestId("onboarding-step-team-status").click({ force: true });
    await expect(page).toHaveURL(/\/organization\/members$/);
  });

  // Spec 2026-12-16-11: the card's "X" minimizes the guide to a sidebar
  // entry, "Don't show this again" hides both for good.

  /** Deletes every channel, so the alerts step is open (the org then reads
   *  2/5: the check and the seeded report schedule). */
  async function deleteIntegrations(
    page: Page,
    orgSlug: string,
    auth: Record<string, string>,
  ) {
    for (const integration of await listIntegrations(page, orgSlug, auth)) {
      const del = await page.request.delete(
        `${API_BASE}/api/v1/orgs/${orgSlug}/integrations/${integration.uid}`,
        { headers: auth },
      );
      expect(del.status()).toBeLessThan(300);
    }
  }

  function uiStateWrite(page: Page, method: "PUT" | "DELETE") {
    return page.waitForResponse(
      (r) =>
        r.url().includes("/api/v1/me/ui-state/onboarding.") &&
        r.request().method() === method &&
        r.ok(),
    );
  }

  test("minimizing keeps the guide in the sidebar on every page and device, the entry reopens it and tracks progress, and 'Don't show this again' hides both until the account page brings them back", async ({
    page,
    browser,
  }) => {
    const { orgSlug, auth, session } = await seedOrgWithCheck(page);
    await deleteIntegrations(page, orgSlug, auth);

    const card = page.getByTestId("onboarding-checklist");
    const entry = page.getByTestId("sidebar-setup-guide");
    const badge = page.getByTestId("sidebar-setup-guide-progress");

    // 1. Both the card and the entry, with the same progress.
    await openDashboard(page, orgSlug);
    await expect(card).toBeVisible();
    await expect(entry).toBeVisible();
    await expect(badge).toHaveText("2/5");
    await expect(entry).toHaveAccessibleName("Getting started: 2 of 5 done");

    // 2. Another page: the entry is still there.
    await page.goto(`orgs/${orgSlug}/checks`);
    await expect(entry).toBeVisible();
    await expect(card).toHaveCount(0);

    // 3. The "X" minimizes: the card goes, the toast names the sidebar, the
    // entry stays.
    await openDashboard(page, orgSlug);
    const minimized = uiStateWrite(page, "PUT");
    await page.getByTestId("onboarding-dismiss").click();
    await expect(card).toHaveCount(0);
    await expect(page.locator("[data-sonner-toaster]")).toContainText(
      "Getting started is now in the sidebar.",
    );
    await expect(entry).toBeVisible();
    await minimized;

    await openDashboard(page, orgSlug);
    await expect(entry).toBeVisible();
    await expect(card).toHaveCount(0);

    const other = await browser.newContext();
    try {
      const otherPage = await other.newPage();
      await seedBrowserSession(otherPage, { ...session, slug: orgSlug });
      await otherPage.goto(`orgs/${orgSlug}`);
      // Positive control: the dashboard really did render for this context.
      await expect(otherPage.getByTestId("kpi-tile-monitored")).toBeVisible();
      await expect(otherPage.getByTestId("sidebar-setup-guide")).toBeVisible();
      await expect(otherPage.getByTestId("onboarding-checklist")).toHaveCount(0);
    } finally {
      await other.close();
    }

    // 4. The entry, clicked from another page, lands on the card.
    await page.goto(`orgs/${orgSlug}/checks`);
    const reopened = uiStateWrite(page, "DELETE");
    await entry.click();
    await expect(page).toHaveURL(new RegExp(`/orgs/${orgSlug}#getting-started$`));
    await expect(card).toBeVisible();
    await expect(page.getByTestId("onboarding-title")).toBeFocused();
    await reopened;

    // 5. A channel created through the API ticks the step: the entry follows
    // without a reload, as soon as the user comes back to the tab (the API
    // write publishes no live event; the progress refetches on focus).
    const progressRefetch = page.waitForResponse(
      (r) =>
        r.url().endsWith(`/api/v1/orgs/${orgSlug}/onboarding`) &&
        r.request().method() === "GET",
    );
    const created = await page.request.post(
      `${API_BASE}/api/v1/orgs/${orgSlug}/integrations`,
      {
        headers: auth,
        data: {
          type: "email",
          name: `E2E setup guide channel ${Date.now()}`,
          settings: { to: ["ops@acme.com"] },
        },
      },
    );
    expect(created.status()).toBeLessThan(300);
    await expect(badge).toHaveText("2/5");
    // The user switches back to this tab.
    await page.evaluate(() => {
      document.dispatchEvent(new Event("visibilitychange"));
      window.dispatchEvent(new Event("visibilitychange"));
    });
    await progressRefetch;
    await expect(badge).toHaveText("3/5");
    await expect(page).toHaveURL(new RegExp(`/orgs/${orgSlug}#getting-started$`));

    // 6. "Don't show this again" hides both, for good.
    await entry.click();
    await expect(card).toBeVisible();
    const hidden = uiStateWrite(page, "PUT");
    await page.getByTestId("onboarding-hide-forever").click();
    await expect(card).toHaveCount(0);
    await expect(entry).toHaveCount(0);
    await expect(page.locator("[data-sonner-toaster]")).toContainText(
      "Getting started is hidden.",
    );
    await hidden;
    await openDashboard(page, orgSlug);
    await expect(page.getByTestId("kpi-tile-monitored")).toBeVisible();
    await expect(card).toHaveCount(0);
    await expect(entry).toHaveCount(0);

    // 7. The account page brings both back.
    await page.goto(`orgs/${orgSlug}/account/profile`);
    await page.getByTestId("restore-onboarding-checklist").click();
    await expect(page.locator("[data-sonner-toaster]")).toContainText(
      /getting-started checklist is back/i,
    );
    await openDashboard(page, orgSlug);
    await expect(card).toBeVisible();
    await expect(entry).toBeVisible();
  });

  test("the toast hides the guide for good, the command menu reopens a hidden guide, and a legacy dismissal shows neither", async ({
    page,
  }) => {
    const { orgSlug, session } = await seedOrgWithCheck(page);
    const card = page.getByTestId("onboarding-checklist");
    const entry = page.getByTestId("sidebar-setup-guide");

    // A value stored before this release: { dismissedAt } only.
    const legacy = await page.request.put(
      `${API_BASE}/api/v1/me/ui-state/onboarding.${orgSlug}`,
      {
        headers: { Authorization: `Bearer ${session.accessToken}` },
        data: { dismissedAt: "2026-01-01T00:00:00Z" },
      },
    );
    expect(legacy.ok()).toBe(true);
    await openDashboard(page, orgSlug);
    await expect(page.getByTestId("kpi-tile-monitored")).toBeVisible();
    await expect(card).toHaveCount(0);
    await expect(entry).toHaveCount(0);

    // The command menu offers the guide even once hidden, and brings it back.
    await page.getByTestId("command-menu-trigger").click();
    await page.keyboard.type("setup guide");
    const reopened = uiStateWrite(page, "DELETE");
    await page.getByTestId("command-menu-getting-started").click();
    await expect(card).toBeVisible();
    await expect(entry).toBeVisible();
    await reopened;

    // The minimize toast's action hides both for good.
    await page.getByTestId("onboarding-dismiss").click();
    await expect(entry).toBeVisible();
    const hidden = uiStateWrite(page, "PUT");
    await page
      .locator("[data-sonner-toaster]")
      .getByRole("button", { name: "Don't show it again" })
      .click();
    await expect(entry).toHaveCount(0);
    await hidden;
    await openDashboard(page, orgSlug);
    await expect(page.getByTestId("kpi-tile-monitored")).toBeVisible();
    await expect(card).toHaveCount(0);
    await expect(entry).toHaveCount(0);
  });

  test("on a phone, the entry is in the sidebar sheet, tapping it closes the sheet and shows the card, and nothing overflows", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const { orgSlug } = await seedOrgWithCheck(page);
    const card = page.getByTestId("onboarding-checklist");

    await openDashboard(page, orgSlug);
    await expect(card).toBeVisible();
    await expect(page.getByTestId("onboarding-hide-forever")).toBeVisible();

    await page.getByTestId("onboarding-dismiss").click();
    await expect(card).toHaveCount(0);
    const toaster = page.locator("[data-sonner-toaster]");
    await expect(toaster).toContainText("Getting started is now in the menu.");

    const overflows = () =>
      page.evaluate(
        () => document.documentElement.scrollWidth > document.documentElement.clientWidth,
      );
    expect(await overflows()).toBe(false);
    const toastBox = await toaster.locator("[data-sonner-toast]").first().boundingBox();
    expect(toastBox).not.toBeNull();
    expect(toastBox!.x).toBeGreaterThanOrEqual(0);
    expect(toastBox!.x + toastBox!.width).toBeLessThanOrEqual(390);

    await page.getByTestId("sidebar-trigger").click();
    const entry = page.getByTestId("sidebar-setup-guide");
    await expect(entry).toBeVisible();
    await entry.click();
    await expect(entry).toBeHidden();
    await expect(card).toBeVisible();

    const hideForever = await page.getByTestId("onboarding-hide-forever").boundingBox();
    expect(hideForever).not.toBeNull();
    expect(hideForever!.x + hideForever!.width).toBeLessThanOrEqual(390);
    expect(await overflows()).toBe(false);
  });
});
