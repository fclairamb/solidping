import type { Page, Route } from "@playwright/test";

import { test, expect, DASH_BASE, stubSavedPreferences } from "./fixtures";
import { contrastOf } from "./contrast";

/**
 * Contrast fixes: per-element WCAG contrast assertions on the three
 * elements the fix touched, plus a positive control that proves the helper
 * can see a passing ratio in the same run. Each assertion measures exactly
 * one element's computed colors — no page-wide scans, so a low-contrast
 * element added elsewhere can never fail these tests.
 *
 * The math matches src/theme-tokens.test.ts; the e2e layer adds what that
 * file cannot see: the real composited pixel (bg-primary/10 over the actual
 * surface) and the classes the fix removed or kept.
 *
 * Fully mocked, deterministic setup (no seeding, no cleanup).
 */

const json = (body: unknown) => ({
  status: 200,
  contentType: "application/json",
  body: JSON.stringify(body),
});

const english = (page: Page) => stubSavedPreferences(page, () => ({ locale: "en" }));

// --- Resolved incident time ---------------------------------------------------

const CHECK_UID = "66666666-6666-6666-6666-666666666661";
const RESOLVED_UID = "77777777-7777-7777-7777-777777777772";

const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();

async function mockResolvedIncident(page: Page) {
  await page.route("**/api/v1/orgs/*/incidents**", (route: Route) =>
    route.fulfill(
      json({
        data: [
          {
            uid: RESOLVED_UID,
            number: 97,
            kind: "degraded",
            checkUid: CHECK_UID,
            checkSlug: "region-heartbeat",
            checkName: "Region heartbeat",
            state: "resolved",
            title: "region-heartbeat is degraded",
            startedAt: minutesAgo(56),
            resolvedAt: minutesAgo(8),
            resolutionType: "auto",
            failureCount: 7,
          },
        ],
        pagination: { total: 1, size: 50 },
      }),
    ),
  );
  await page.route("**/api/v1/orgs/*/checks**", (route) =>
    route.fulfill(
      json({
        data: [{ uid: CHECK_UID, name: "Region heartbeat", slug: "region-heartbeat", type: "heartbeat" }],
        pagination: { total: 1 },
      }),
    ),
  );
  await page.route("**/api/v1/orgs/*/check-groups**", (route) =>
    route.fulfill(json({ data: [] })),
  );
}

// --- Disabled check on the dashboard glance -----------------------------------

interface GlanceCheck {
  uid: string;
  name: string;
  status: "up" | "down";
  enabled?: boolean;
}

async function mockGlance(page: Page, checks: GlanceCheck[]) {
  const wire = checks.map((c) => ({
    uid: c.uid,
    name: c.name,
    type: "http",
    enabled: c.enabled ?? true,
    status: c.status,
    lastResult: { status: c.status, durationMs: 142 },
  }));
  const byStatus: Record<string, number> = {
    created: 0, up: 0, down: 0, validating: 0, degraded: 0, warning: 0, unknown: 0,
  };
  for (const c of checks) byStatus[c.status] = (byStatus[c.status] ?? 0) + 1;
  await page.route("**/api/v1/orgs/*/checks/stats*", (route) =>
    route.fulfill(
      json({
        total: checks.length,
        enabled: checks.filter((c) => c.enabled !== false).length,
        disabled: checks.filter((c) => c.enabled === false).length,
        byStatus,
        down: byStatus.down,
        hardDown: byStatus.down,
        availability24h: null,
        availability7d: null,
        availability30d: null,
      }),
    ),
  );
  await page.route("**/api/v1/orgs/*/checks*", (route) =>
    route.fulfill(json({ data: wire, pagination: { total: checks.length } })),
  );
  await page.route("**/api/v1/orgs/*/incidents*", (route) =>
    route.fulfill(json({ data: [], pagination: { total: 0 } })),
  );
  await page.route("**/api/v1/orgs/*/availability/buckets*", (route) =>
    route.fulfill(
      json({
        data: {},
        bucketSeconds: 3600,
        windowStart: minutesAgo(24 * 60),
        windowEnd: new Date().toISOString(),
      }),
    ),
  );
}

test.describe("Element contrast", () => {
  test("resolved incident's 'lasted' time clears 4.5:1 (was 3.68 with /80 alpha)", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await english(page);
    await mockResolvedIncident(page);

    await page.goto(`${DASH_BASE}/orgs/test/incidents`);
    await page.waitForLoadState("networkidle");

    const when = page
      .locator('[data-testid="incident-row"][data-incident-uid="77777777-7777-7777-7777-777777777772"]')
      .getByTestId("incident-when");
    await expect(when).toContainText("lasted");

    const result = await contrastOf(when);
    // emerald-700 on the card composite: 5.48:1 by the token math.
    expect(result.ratio).toBeGreaterThanOrEqual(4.5);
  });

  test("disabled glance row keeps full-color badge contrast and no whole-row opacity", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await english(page);
    await mockGlance(page, [
      { uid: "11111111-1111-1111-1111-111111111111", name: "Alpha API", status: "up" },
      {
        uid: "22222222-2222-2222-2222-222222222222",
        name: "Paused Job",
        status: "up",
        enabled: false,
      },
    ]);

    await page.goto(`${DASH_BASE}/orgs/test`);
    const row = page.locator('[data-testid="glance-row"][data-check-name="Paused Job"]');
    await expect(row).toBeVisible();

    // No whole-row opacity dimming (opacity-60 dragged rendered colors to
    // ~3.1:1); the paused look never relies on opacity.
    const rows = await page.getByTestId("glance-row").evaluateAll((els) =>
      els.map((el) => ({
        opacity: getComputedStyle(el).opacity,
        cls: el.className as string,
      })),
    );
    for (const r of rows) {
      expect(r.opacity, "row opacity").toBe("1");
      expect(r.cls).not.toContain("opacity-60");
    }

    // The paused look = desaturated uptime strip + muted text + neutral
    // badge. The badge itself is NOT inside the grayscale subtree, so its
    // computed colors are the rendered ones and genuinely clear 4.5:1.
    const badge = row.getByTestId("status-badge");
    await expect(badge).toBeVisible();
    const badgeContrast = await contrastOf(badge);
    expect(badgeContrast.ratio).toBeGreaterThanOrEqual(4.5);
    // Neutral muted badge: bg-muted/text-muted-foreground override the
    // status variant, and it must not sit under a grayscale filter (which
    // would desaturate it without the computed style knowing).
    await expect(badge).toHaveClass(/bg-muted/);
    await expect(badge).toHaveClass(/text-muted-foreground/);
    expect(
      await badge.evaluate((el) => !!el.closest(".grayscale")),
    ).toBe(false);

    // Exactly one grayscale element per disabled row: the uptime-strip
    // wrapper, so the bars desaturate while the badge keeps its real
    // rendered contrast. The check name reads muted foreground.
    await expect(row.locator(".grayscale")).toHaveCount(1);
    await expect(row.getByTestId("glance-check-name")).toHaveClass(/text-muted-foreground/);
  });

  test("bg-primary/10 badge text clears 4.5:1 with text-primary-strong (was 4.44)", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await english(page);
    await mockGlance(page, [
      { uid: "11111111-1111-1111-1111-111111111111", name: "Alpha API", status: "up" },
    ]);

    await page.goto(`${DASH_BASE}/orgs/test`);
    // The Monitored tile's icon chip is a real bg-primary/10 text-primary-strong
    // element (KpiTile tone="primary"), like every tinted badge the PR switched.
    const chip = page
      .getByTestId("kpi-tile-monitored")
      .locator('[data-slot="kpi-tile-icon"]');
    await expect(chip).toBeVisible();
    const chipContrast = await contrastOf(chip);
    // primary-strong on the tinted-card composite: 5.08:1 by the token math.
    expect(chipContrast.ratio).toBeGreaterThanOrEqual(4.5);
  });

  test("positive control: body text on the card passes the same helper", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await english(page);
    await mockGlance(page, [
      { uid: "11111111-1111-1111-1111-111111111111", name: "Alpha API", status: "up" },
    ]);

    await page.goto(`${DASH_BASE}/orgs/test`);
    // The Monitored tile's value is text-foreground on the card — a known-good
    // element measured by the very same helper in the very same run.
    const value = page
      .getByTestId("kpi-tile-monitored")
      .locator('[data-slot="kpi-tile-value"]');
    await expect(value).toBeVisible();
    const result = await contrastOf(value);
    // foreground on the card: ~13.7:1 in light mode.
    expect(result.ratio).toBeGreaterThanOrEqual(7);
  });
});
