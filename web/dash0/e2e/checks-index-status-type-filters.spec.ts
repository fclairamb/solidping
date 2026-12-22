import { test, expect, type Page } from "./fixtures";
import { checkNameLocator } from "./locators";

// Coverage for spec 2026-08-24-04: the checks-list status filter becomes a
// multi-select FacetedFilter popover (adds validating, multi-status), and a
// new type filter is added alongside it, same component.
//
// Like checks-index-filter-hides-empty-groups.spec.ts, the first three
// scenarios mock /check-groups, /checks, /check-types and
// /escalation-policies directly: a real "down" or "validating" status can
// only be produced by an actual failing probe (or, for validating, a
// disabled fixture — see the last test below), so mocking keeps the
// toggle/URL/negative-control assertions deterministic and fast.

interface MockCheck {
  uid: string;
  name: string;
  status: string;
  type: string;
}

async function mockChecksIndex(
  page: Page,
  opts: { checks: MockCheck[]; checkTypes: string[] },
): Promise<void> {
  const groupUid = "e2e-status-type-group";

  await page.route("**/api/v1/orgs/*/check-groups*", (route) => {
    const url = route.request().url();
    if (!url.includes("/check-groups")) return route.continue();
    const counts: Record<string, number> = {};
    for (const c of opts.checks) counts[c.status] = (counts[c.status] ?? 0) + 1;
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: [
          {
            uid: groupUid,
            name: "E2E Status Type Group",
            slug: groupUid,
            sortOrder: 0,
            checkCount: opts.checks.length,
            status: "down",
            memberStatusCounts: counts,
            escalationPolicyUid: null,
            createdAt: new Date().toISOString(),
            updatedAt: new Date().toISOString(),
          },
        ],
      }),
    });
  });

  // Server-filtered, mirroring the real ?status=/?type= comma-separated IN
  // semantics: both dimensions narrow (AND), each is a union within itself
  // (OR) — e.g. status=down,validating&type=http keeps a check that is
  // (down OR validating) AND http.
  await page.route("**/api/v1/orgs/*/checks*", (route) => {
    const url = route.request().url();
    if (!url.includes("/checks") || url.includes("/check-groups") || url.includes("/check-types")) {
      return route.continue();
    }
    const params = new URL(url).searchParams;
    const statusFilter = params.get("status")?.split(",").filter(Boolean);
    const typeFilter = params.get("type")?.split(",").filter(Boolean);
    const filtered = opts.checks.filter((c) => {
      if (statusFilter && !statusFilter.includes(c.status)) return false;
      if (typeFilter && !typeFilter.includes(c.type)) return false;
      return true;
    });
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: filtered.map((c) => ({
          uid: c.uid,
          name: c.name,
          slug: c.uid,
          type: c.type,
          enabled: true,
          checkGroupUid: groupUid,
          status: c.status,
          lastResult: { status: c.status, durationMs: 42 },
          config: { url: `https://example.com/${c.uid}` },
        })),
        // No cursor: a single page, so filtering resolves immediately.
        pagination: { total: filtered.length },
      }),
    });
  });

  // The result count's org-wide total (GET /checks/stats). Registered after the
  // catch-all /checks route above so it wins for this one path.
  await page.route("**/api/v1/orgs/*/checks/stats*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ total: opts.checks.length, enabled: opts.checks.length, disabled: 0, byStatus: {}, down: 0 }),
    }),
  );

  await page.route("**/api/v1/orgs/*/check-types*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: opts.checkTypes.map((t) => ({
          type: t,
          description: t,
          labels: [],
          enabled: true,
        })),
      }),
    }),
  );

  await page.route("**/api/v1/orgs/*/escalation-policies*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [] }),
    }),
  );
}

test.describe("Checks list — status faceted filter", () => {
  test("toggling two statuses narrows the list, updates the URL, and excludes a third status", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const checks: MockCheck[] = [
      { uid: "e2e-st-up", name: "ST Up Check", status: "up", type: "http" },
      { uid: "e2e-st-down", name: "ST Down Check", status: "down", type: "http" },
      { uid: "e2e-st-validating", name: "ST Validating Check", status: "validating", type: "http" },
    ];
    await mockChecksIndex(page, { checks, checkTypes: ["http"] });
    await page.goto("orgs/test/checks");
    await page.waitForLoadState("networkidle");

    await expect(checkNameLocator(page, "ST Up Check")).toBeVisible();
    await expect(checkNameLocator(page, "ST Down Check")).toBeVisible();
    await expect(checkNameLocator(page, "ST Validating Check")).toBeVisible();
    expect(new URL(page.url()).searchParams.has("status")).toBe(false);

    await page.getByTestId("status-filter").click();
    await page.getByTestId("status-filter-option-down").click();
    await page.getByTestId("status-filter-option-validating").click();
    await page.keyboard.press("Escape");
    await page.waitForLoadState("networkidle");

    await expect
      .poll(() => new URL(page.url()).searchParams.get("status")?.split(",").sort())
      .toEqual(["down", "validating"]);

    await expect(checkNameLocator(page, "ST Down Check")).toBeVisible();
    await expect(checkNameLocator(page, "ST Validating Check")).toBeVisible();
    // Negative control: the up check sits in a third status, absent from the
    // narrowed list — not just "fewer rows".
    await expect(checkNameLocator(page, "ST Up Check")).not.toBeVisible();

    // The trigger reads "Status" plus one badge per selected value.
    await expect(page.getByTestId("status-filter")).toContainText("Status");
    await expect(page.getByTestId("status-filter")).toContainText("Down");
    await expect(page.getByTestId("status-filter")).toContainText("Validating");
  });

  test("cold deep link with two statuses shows both selected on first paint and filters the list", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const checks: MockCheck[] = [
      { uid: "e2e-cold-up", name: "Cold Up Check", status: "up", type: "http" },
      { uid: "e2e-cold-down", name: "Cold Down Check", status: "down", type: "http" },
      { uid: "e2e-cold-validating", name: "Cold Validating Check", status: "validating", type: "http" },
    ];
    await mockChecksIndex(page, { checks, checkTypes: ["http"] });

    // A genuine cold load of the deep-linked URL (not client-side nav): the
    // URL is the only source of the selection, read straight off
    // Route.useSearch() with no local-state mirror.
    await page.goto("orgs/test/checks?status=down,validating");

    await expect(checkNameLocator(page, "Cold Down Check")).toBeVisible();
    await expect(checkNameLocator(page, "Cold Validating Check")).toBeVisible();
    await expect(checkNameLocator(page, "Cold Up Check")).not.toBeVisible();

    await expect(page.getByTestId("status-filter")).toContainText("Down");
    await expect(page.getByTestId("status-filter")).toContainText("Validating");
    await page.getByTestId("status-filter").click();
    await expect(page.getByTestId("status-filter-option-down").getByRole("checkbox")).toBeChecked();
    await expect(page.getByTestId("status-filter-option-validating").getByRole("checkbox")).toBeChecked();
    await expect(page.getByTestId("status-filter-option-up").getByRole("checkbox")).not.toBeChecked();
  });
});

test.describe("Checks list — type faceted filter", () => {
  test("type filter alone, and combined with a status filter, neither clears the other", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const checks: MockCheck[] = [
      { uid: "e2e-ty-http-up", name: "Type HTTP Up", status: "up", type: "http" },
      { uid: "e2e-ty-http-down", name: "Type HTTP Down", status: "down", type: "http" },
      { uid: "e2e-ty-tcp-up", name: "Type TCP Up", status: "up", type: "tcp" },
    ];
    await mockChecksIndex(page, { checks, checkTypes: ["http", "tcp"] });
    await page.goto("orgs/test/checks");

    // Type filter alone narrows to the two http checks, hiding the tcp one.
    await page.getByTestId("type-filter").click();
    await page.getByTestId("type-filter-option-http").click();
    await page.keyboard.press("Escape");
    await page.waitForLoadState("networkidle");

    await expect(checkNameLocator(page, "Type HTTP Up")).toBeVisible();
    await expect(checkNameLocator(page, "Type HTTP Down")).toBeVisible();
    await expect(checkNameLocator(page, "Type TCP Up")).not.toBeVisible();
    expect(new URL(page.url()).searchParams.get("type")).toBe("http");

    // Combine with a status filter — narrows further, without clearing type.
    await page.getByTestId("status-filter").click();
    await page.getByTestId("status-filter-option-down").click();
    await page.keyboard.press("Escape");
    await page.waitForLoadState("networkidle");

    await expect(checkNameLocator(page, "Type HTTP Down")).toBeVisible();
    await expect(checkNameLocator(page, "Type HTTP Up")).not.toBeVisible();
    await expect(checkNameLocator(page, "Type TCP Up")).not.toBeVisible();
    expect(new URL(page.url()).searchParams.get("type")).toBe("http");
    expect(new URL(page.url()).searchParams.get("status")).toBe("down");

    // Clearing the status filter restores the type-only view — type survives
    // the status writer, same functional (prev) => ({...prev, ...}) contract
    // the q/labels/groupBy writers already use.
    await page.getByTestId("status-filter").click();
    await page.getByTestId("status-filter-option-down").click();
    await page.keyboard.press("Escape");
    await page.waitForLoadState("networkidle");

    await expect(checkNameLocator(page, "Type HTTP Up")).toBeVisible();
    await expect(checkNameLocator(page, "Type HTTP Down")).toBeVisible();
    await expect(checkNameLocator(page, "Type TCP Up")).not.toBeVisible();
    expect(new URL(page.url()).searchParams.get("type")).toBe("http");
    expect(new URL(page.url()).searchParams.has("status")).toBe(false);
  });
  test("typing in the type filter narrows the options, and Enter ticks the first match", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const checks: MockCheck[] = [
      { uid: "e2e-tys-http", name: "Search HTTP", status: "up", type: "http" },
      { uid: "e2e-tys-tcp", name: "Search TCP", status: "up", type: "tcp" },
    ];
    await mockChecksIndex(page, { checks, checkTypes: ["http", "tcp", "dns"] });
    await page.goto("orgs/test/checks");

    await page.getByTestId("type-filter").click();
    const search = page.getByTestId("type-filter-search");
    await expect(search).toBeFocused();
    await search.fill("tcp");
    await expect(page.getByTestId("type-filter-option-tcp")).toBeVisible();
    // Positive control above; the non-matching options are gone.
    await expect(page.getByTestId("type-filter-option-http")).toHaveCount(0);
    await expect(page.getByTestId("type-filter-option-dns")).toHaveCount(0);

    await search.press("Enter");
    await page.keyboard.press("Escape");
    await page.waitForLoadState("networkidle");
    expect(new URL(page.url()).searchParams.get("type")).toBe("tcp");
    await expect(checkNameLocator(page, "Search TCP")).toBeVisible();
    await expect(checkNameLocator(page, "Search HTTP")).not.toBeVisible();

    // Reopening starts from the full list again.
    await page.getByTestId("type-filter").click();
    await expect(page.getByTestId("type-filter-search")).toHaveValue("");
    await expect(page.getByTestId("type-filter-option-http")).toBeVisible();
  });
});

test.describe("Checks list — disabled checks against the real backend", () => {
  // Seeded by server/test/testdata/testdata.go's createTestValidatingCheck
  // fixture: a disabled check whose stored status is validating. A paused check
  // keeps its last status, but it must not show under that live status.
  test("a paused check is out of the validating facet and under Disabled", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/checks?status=validating");
    await page.waitForLoadState("networkidle");
    await expect(page.getByTestId("status-filter")).toContainText("Validating");
    await expect(checkNameLocator(page, "Validating Check")).not.toBeVisible();

    await page.goto("orgs/test/checks?status=disabled");
    await expect(checkNameLocator(page, "Validating Check")).toBeVisible();
    await expect(page.getByTestId("status-filter")).toContainText("Disabled");
    await page.getByTestId("status-filter").click();
    await expect(page.getByTestId("status-filter-option-disabled").getByRole("checkbox")).toBeChecked();
  });

  // The seeded "Screenshot Check" is paused with a stored status of down, so
  // before the fix the Down list showed it while the dashboard's Down KPI
  // (enabled checks only) did not: the two counts disagreed.
  test("dashboard Down KPI equals the rows at checks?status=down, with a paused down check seeded", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    // The Down KPI comes from the stats endpoint, cached server-side for up to
    // a minute and not invalidated by status flips, while E2E shards share one
    // backend and other specs flip checks. A single read can therefore lag the
    // list, so compare both until the cache has refreshed: a real disagreement
    // (a paused check counted on one side only) never converges and still fails.
    // Checks left by earlier specs go down in waves for a few minutes (their
    // confirmation period ends), and each wave outdates the cached KPI: the
    // window has to span several refreshes of the cache.
    const readCounts = async () => {
      await page.goto("orgs/test");
      const kpi = page.getByTestId("kpi-tile-down");
      await expect(kpi).toBeVisible();
      const kpiCount = Number.parseInt(
        ((await kpi.locator('[data-slot="kpi-tile-value"]').textContent()) ?? "").trim(),
        10,
      );
      await page.goto("orgs/test/checks?status=down");
      await page.waitForLoadState("networkidle");
      await expect(checkNameLocator(page, "Screenshot Check")).not.toBeVisible();
      return { kpiCount, rows: await page.getByTestId("check-row").count() };
    };

    test.setTimeout(270_000);
    await expect
      .poll(
        async () => {
          const { kpiCount, rows } = await readCounts();
          if (Number.isNaN(kpiCount)) return "KPI is not a number";
          return kpiCount === rows ? "equal" : `KPI ${kpiCount} vs ${rows} rows`;
        },
        { timeout: 240_000, intervals: [2_000, 5_000, 10_000] },
      )
      .toBe("equal");
  });
});

test.describe("Checks list — trigger look, result count and Reset", () => {
  const checks: MockCheck[] = [
    { uid: "e2e-rc-up", name: "RC Up Check", status: "up", type: "http" },
    { uid: "e2e-rc-down", name: "RC Down Check", status: "down", type: "tcp" },
    { uid: "e2e-rc-up2", name: "RC Up Two", status: "up", type: "http" },
  ];

  test("triggers read as bare names with no selection and show value badges once selected", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockChecksIndex(page, { checks, checkTypes: ["http", "tcp"] });
    await page.goto("orgs/test/checks");
    await page.waitForLoadState("networkidle");

    await expect(page.getByTestId("status-filter")).toHaveText("Status");
    await expect(page.getByTestId("type-filter")).toHaveText("Type");
    await expect(page.getByTestId("status-filter")).toHaveAttribute("data-active", "false");

    await page.getByTestId("type-filter").click();
    await page.getByTestId("type-filter-option-http").click();
    await page.getByTestId("type-filter-option-tcp").click();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("type-filter")).toHaveAttribute("data-active", "true");
    await expect(page.getByTestId("type-filter")).toContainText("HTTP");
    await expect(page.getByTestId("type-filter")).toContainText("TCP");
    expect(new URL(page.url()).searchParams.get("type")?.split(",").sort()).toEqual(["http", "tcp"]);
  });

  test("no filter: count reads the total and there is no Reset", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await mockChecksIndex(page, { checks, checkTypes: ["http", "tcp"] });
    await page.goto("orgs/test/checks");

    await expect(page.getByTestId("checks-result-count")).toHaveText("3 checks");
    await expect(page.getByTestId("reset-filters")).toHaveCount(0);
  });

  test("filtering shows 'N of M checks' and Reset clears facets but keeps search and groupBy", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockChecksIndex(page, { checks, checkTypes: ["http", "tcp"] });
    await page.goto("orgs/test/checks?groupBy=host&q=RC");

    await page.getByTestId("status-filter").click();
    await page.getByTestId("status-filter-option-down").click();
    await page.keyboard.press("Escape");
    await page.getByTestId("type-filter").click();
    await page.getByTestId("type-filter-option-tcp").click();
    await page.keyboard.press("Escape");
    await page.waitForLoadState("networkidle");

    await expect(page.getByTestId("checks-result-count")).toHaveText("1 of 3 checks");
    await expect(page.getByTestId("reset-filters")).toBeVisible();

    await page.getByTestId("reset-filters").click();
    await expect(page.getByTestId("reset-filters")).toHaveCount(0);
    await expect
      .poll(() => {
        const u = new URL(page.url());
        return [u.searchParams.get("status"), u.searchParams.get("type"), u.searchParams.get("labels")];
      })
      .toEqual([null, null, null]);
    const u = new URL(page.url());
    expect(u.searchParams.get("q")).toBe("RC");
    expect(u.searchParams.get("groupBy")).toBe("host");
    await expect(page.getByTestId("status-filter")).toHaveText("Status");
    await expect(page.getByTestId("group-by-host")).toHaveAttribute("aria-pressed", "true");
  });

  test("mobile (390px): header actions are icon-only, the page does not scroll sideways, Import is in the menu", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.setViewportSize({ width: 390, height: 812 });
    await mockChecksIndex(page, { checks, checkTypes: ["http", "tcp"] });
    await page.goto("orgs/test/checks");
    await page.waitForLoadState("networkidle");

    for (const testId of ["new-check-button", "new-group-button", "checks-more-actions"]) {
      await expect(page.getByTestId(testId)).toBeVisible();
    }
    // Icon-only: the text label span is hidden (display: none) below sm.
    await expect(page.getByTestId("new-check-button").locator("span")).toBeHidden();
    await expect(page.getByTestId("new-group-button").locator("span")).toBeHidden();

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);

    await page.getByTestId("checks-more-actions").click();
    await expect(page.getByTestId("import-button")).toBeVisible();
    await expect(page.getByTestId("export-button")).toBeVisible();
  });
});
