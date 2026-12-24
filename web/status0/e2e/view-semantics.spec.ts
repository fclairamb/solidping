import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Public status page view semantics (accessibility):
 *
 * - every section title is a level-2 heading whose name contains the section
 *   name, reachable via heading navigation (the toggle button sits INSIDE the
 *   heading);
 * - a section with a non-operational resource says so in WORDS in its
 *   summary ("1 down"), not only through the colour dot;
 * - poll-driven changes (overall status, open-incident count) produce exactly
 *   one polite announcement in a screen-reader-only live region — and the
 *   initial load announces nothing;
 * - activating "Show older updates" never drops keyboard focus to <body>:
 *   the button stays mounted (disabled) while the widened fetch runs, and
 *   focus lands on the newly revealed updates (or the "all updates shown"
 *   note when there is nothing older);
 * - the page root is a <main> landmark with a working skip link.
 *
 * The public status-page API is fully route-mocked so every state is
 * deterministic, following overall-status-badge.spec.ts's pattern; ?lang=en
 * pins the locale so the asserted strings are the English catalog.
 */
const ORG = "e2e-view-semantics";
const SLUG = "semantics";
const PAGE_PATTERN = `**/api/v1/status-pages/${ORG}/${SLUG}*`;

function payload(overrides: Record<string, unknown> = {}) {
  return {
    uid: "11111111-1111-1111-1111-111111111111",
    name: "View Semantics",
    slug: SLUG,
    visibility: "public",
    isDefault: false,
    enabled: true,
    showAvailability: false,
    showResponseTime: false,
    historyDays: 0,
    historyPeriod: "24h",
    availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
    overallStatus: "operational",
    statusCounts: { operational: 1, degraded: 0, down: 0, maintenance: 0, unknown: 0 },
    sections: [],
    recentUpdates: [],
    ...overrides,
  };
}

function section(
  slug: string,
  name: string,
  status: string,
  counts: Record<string, number>,
  resources: unknown[] = [],
) {
  return {
    uid: `sec-${slug}`,
    name,
    slug,
    position: 0,
    status,
    statusCounts: counts,
    resources,
  };
}

function resource(uid: string, name: string, status: string) {
  return {
    uid,
    checkUid: `check-${uid}`,
    publicName: name,
    position: 0,
    check: { status },
  };
}

function update(uid: string, minutesAgo: number) {
  return {
    uid,
    kind: "informational",
    title: `Update ${uid}`,
    bodyMarkdown: "Body of the update.",
    publishedAt: new Date(Date.now() - minutesAgo * 60_000).toISOString(),
  };
}

function incident(uid: string) {
  return {
    uid,
    title: "API unreachable",
    state: "investigating",
    severity: "major",
    startedAt: new Date(Date.now() - 10 * 60_000).toISOString(),
    updates: [],
  };
}

async function mockPayload(page: Page, state: { value: unknown }) {
  await page.route(PAGE_PATTERN, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(state.value),
    }),
  );
}

test.describe("Public status page — view semantics", () => {
  test("section titles are level-2 headings named after the section", async ({
    page,
  }) => {
    await mockPayload(page, {
      value: payload({
        sections: [
          section("core", "Core Services", "operational", {
            operational: 2,
            degraded: 0,
            down: 0,
            maintenance: 0,
            unknown: 0,
          }, [
            resource("a", "API", "up"),
            resource("b", "Web", "up"),
          ]),
        ],
      }),
    });
    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}?lang=en`);

    // Heading navigation reaches the section, and the heading wraps the
    // toggle (the button is its child, aria-expanded stays on the button).
    const heading = page.getByRole("heading", { level: 2, name: "Core" });
    await expect(heading).toBeVisible();
    const toggle = heading.getByTestId("status-section-toggle");
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    // The page title stays the only level-1 heading.
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      "View Semantics",
    );
  });

  test("a section with a down resource names the status in words", async ({
    page,
  }) => {
    await mockPayload(page, {
      value: payload({
        overallStatus: "down",
        sections: [
          section("db", "Database", "down", {
            operational: 1,
            degraded: 0,
            down: 1,
            maintenance: 0,
            unknown: 0,
          }, [
            resource("a", "Primary", "up"),
            resource("b", "Replica", "down"),
          ]),
        ],
      }),
    });
    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}?lang=en`);

    const summary = page
      .getByTestId("status-section-toggle")
      .getByTestId("status-section-summary-count");
    await expect(summary).toHaveText(/1 down/);
    // The words come with the ratio, joined with the separator.
    await expect(summary).toHaveText("1/2 operational · 1 down");
  });

  test("poll changes announce exactly one polite message; initial load announces nothing", async ({
    page,
  }) => {
    await page.clock.install();
    const state = { value: payload() };
    await mockPayload(page, state);

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}?lang=en`);
    await expect(page.getByTestId("status-announcer")).toBeAttached();
    // Initial load: nothing has "changed", so the region starts empty.
    await expect(page.getByTestId("status-announcer")).toHaveText("");

    // First poll: overall status degrades. Exactly one message, carrying the
    // localized status word.
    state.value = payload({ overallStatus: "degraded" });
    await page.clock.fastForward(31_000);
    await expect(page.getByTestId("status-announcer")).toHaveText(
      "Status changed to Degraded",
    );

    // Second poll: a new open incident while the overall status stays
    // degraded, so the incident count is the only thing that changed. The
    // message is REPLACED (one message at a time, not a queue) and describes
    // the incident count.
    state.value = payload({
      overallStatus: "degraded",
      activeIncidents: [incident("inc-1")],
    });
    await page.clock.fastForward(31_000);
    await expect(page.getByTestId("status-announcer")).toHaveText(
      "Active incidents: 1",
    );

    // A poll that changes nothing announces nothing new.
    await page.clock.fastForward(31_000);
    await expect(page.getByTestId("status-announcer")).toHaveText(
      "Active incidents: 1",
    );
  });

  test("activating 'Show older updates' keeps focus on the revealed updates", async ({
    page,
  }) => {
    await page.clock.install();
    const state = { value: payload({
      historyDays: 30,
      recentUpdates: [update("u1", 60), update("u2", 120)],
      sections: [section("core", "Core", "operational", {
        operational: 1, degraded: 0, down: 0, maintenance: 0, unknown: 0,
      })],
    }) };
    // Hold the widened fetch until the test releases it, so the disabled
    // in-flight state is observable deterministically.
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(PAGE_PATTERN, async (route) => {
      const url = new URL(route.request().url());
      if (url.searchParams.get("include")?.includes("updates")) {
        const params = url.searchParams.get("updatesDays");
        if (params === "30") await gate;
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(state.value),
      });
    });

    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}?lang=en`);
    await expect(page.getByTestId("updates-list")).toBeVisible();

    const button = page.getByTestId("show-older-updates");
    await button.focus();
    // Keyboard activation, not click(): the point is where focus lands.
    await page.keyboard.press("Enter");

    // While the widened fetch is in flight the button stays mounted and
    // disabled — focus does NOT drop to <body>.
    await expect(button).toBeDisabled();
    await expect(button).toHaveText("Loading...");
    expect(
      await page.evaluate(() => document.activeElement?.textContent),
    ).toContain("Loading");

    release();

    // Settled, nothing older: the button is replaced by the note, and focus
    // moved onto the newly revealed updates container — never <body>.
    await expect(page.getByTestId("all-updates-shown")).toBeVisible();
    await expect(page.getByTestId("all-updates-shown")).toHaveText(
      "All updates shown",
    );
    const focused = await page.evaluate(() => ({
      testid: (document.activeElement as HTMLElement | null)?.dataset.testid,
      tag: document.activeElement?.tagName,
    }));
    expect(focused.testid).toBe("updates-list");
    expect(focused.tag).not.toBe("BODY");

    // A later background poll must NOT re-show the loading button or steal
    // focus back to the updates list.
    const before = state.value;
    void before;
    await page.getByTestId("all-updates-shown").focus();
    await page.clock.fastForward(31_000);
    await expect(page.getByTestId("show-older-updates")).toHaveCount(0);
    await expect(page.getByTestId("all-updates-shown")).toBeVisible();
    expect(
      await page.evaluate(
        () => (document.activeElement as HTMLElement | null)?.dataset.testid,
      ),
    ).toBe("all-updates-shown");
  });

  test("root is a main landmark with a working skip link", async ({ page }) => {
    await mockPayload(page, { value: payload() });
    await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}?lang=en`);

    const main = page.getByRole("main");
    await expect(main).toBeVisible();
    await expect(page.locator("main")).toHaveCount(1);
    await expect(main).toHaveAttribute("id", "main");

    // The skip link is the FIRST focusable element on the page, hidden until
    // focused, and Enter moves focus to the main landmark.
    await page.keyboard.press("Tab");
    const skipLink = page.locator("a", { hasText: "Skip to content" });
    await expect(skipLink).toBeFocused();
    await expect(skipLink).toBeVisible();
    await page.keyboard.press("Enter");
    await expect(main).toBeFocused();
  });
});
