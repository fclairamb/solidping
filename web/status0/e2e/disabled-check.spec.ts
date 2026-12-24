import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * A disabled check keeps the status it had when it was switched off (issue
 * #1729). The page shows it gray, with that last status as a label, never as a
 * live outage. The API is mocked, like the sibling specs, so every combination
 * is deterministic.
 */
const ORG = "e2e-disabled-check";
const SLUG = "disabled-check";

function resource(
  name: string,
  check: Record<string, unknown>,
  extra: Record<string, unknown> = {},
) {
  return {
    uid: `res-${name}`,
    checkUid: `check-${name}`,
    publicName: name,
    position: 0,
    check: { type: "http", status: "down", inMaintenance: false, ...check },
    ...extra,
  };
}

function section(
  slug: string,
  status: string,
  counts: Record<string, number>,
  resources: ReturnType<typeof resource>[],
) {
  return {
    uid: `sec-${slug}`,
    name: slug,
    slug,
    position: 0,
    status,
    statusCounts: {
      operational: 0,
      degraded: 0,
      down: 0,
      maintenance: 0,
      unknown: 0,
      ...counts,
    },
    resources,
  };
}

async function mock(page: Page, sections: ReturnType<typeof section>[]) {
  await page.route(`**/api/v1/status-pages/${ORG}/${SLUG}*`, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        uid: "11111111-1111-1111-1111-111111111111",
        name: "Disabled checks",
        slug: SLUG,
        visibility: "public",
        isDefault: false,
        enabled: true,
        showAvailability: false,
        showResponseTime: false,
        historyDays: 0,
        historyPeriod: "24h",
        overallStatus: "operational",
        sections,
        availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
      }),
    }),
  );
  await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
}

const row = (page: Page, name: string) =>
  page.getByTestId("resource-row").filter({ hasText: name });

test.describe("Public status page - disabled checks", () => {
  test("a disabled check is gray and keeps its last status, a live outage stays red", async ({
    page,
  }) => {
    await mock(page, [
      section("core", "down", { down: 2 }, [
        resource("Live", {}),
        resource("Switched off", { disabled: true }),
        resource("Off in maintenance", { disabled: true, inMaintenance: true }),
        resource("Declared", { disabled: true }, { impact: "major_outage" }),
      ]),
    ]);

    // Positive control: the enabled check is a real outage.
    const live = row(page, "Live");
    await expect(live).toHaveAttribute("data-resource-disabled", "false");
    await expect(live.getByTestId("resource-status-dot")).toHaveClass(
      /bg-status-error/,
    );

    for (const name of ["Switched off", "Off in maintenance"]) {
      const off = row(page, name);
      await expect(off).toHaveAttribute("data-resource-disabled", "true");
      await expect(off).toHaveClass(/bg-muted/);
      await expect(off.getByTestId("resource-status-dot")).toHaveClass(
        /bg-status-neutral/,
      );
      const badge = off.getByTestId("resource-status-badge");
      await expect(badge).toHaveText("Outage");
      await expect(badge).not.toHaveClass(/status-error/);
    }

    // An operator's declaration is not a frozen probe result: it stays live.
    const declared = row(page, "Declared");
    await expect(declared).toHaveAttribute("data-resource-disabled", "false");
    await expect(declared.getByTestId("resource-status-dot")).toHaveClass(
      /bg-status-error/,
    );
  });

  test("hovering the status badge says the check is disabled", async ({
    page,
  }) => {
    await mock(page, [
      section("core", "operational", {}, [
        resource("Switched off", { disabled: true }),
      ]),
    ]);

    const off = row(page, "Switched off");
    // The animated dot is decorative; the tooltip lives on the badge.
    await expect(off.getByTestId("resource-status-dot")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    await off.getByTestId("resource-status-badge").hover();
    await expect(page.getByRole("tooltip")).toHaveText(
      "Disabled, last status: Outage",
    );
  });

  test("a section with only disabled checks reads 'No active checks' on a gray dot", async ({
    page,
  }) => {
    await mock(page, [
      section("off", "operational", {}, [
        resource("Switched off", { disabled: true }),
      ]),
      section("mixed", "operational", { operational: 1 }, [
        resource("Up", { status: "up" }),
        resource("Also off", { disabled: true }),
      ]),
    ]);

    const header = (slug: string) =>
      page.locator(
        `[data-testid="status-section-toggle"][data-section-slug="${slug}"]`,
      );
    await expect(
      header("off").getByTestId("status-section-summary-count"),
    ).toHaveText("No active checks");
    await expect(
      header("off").getByTestId("status-section-summary-dot"),
    ).toHaveClass(/bg-status-neutral/);

    // Positive control: one live check is enough for the usual summary.
    await expect(
      header("mixed").getByTestId("status-section-summary-count"),
    ).toHaveText("1/1 operational");
    await expect(
      header("mixed").getByTestId("status-section-summary-dot"),
    ).toHaveClass(/bg-status-ok/);
  });
});
