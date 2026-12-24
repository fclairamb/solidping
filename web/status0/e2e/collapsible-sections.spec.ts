import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * Collapsible sections (spec 2026-12-03-03, issue #1212). The server computes
 * each section's status and counts; the API is mocked so every combination is
 * deterministic.
 */
const ORG = "e2e-collapsible";
const SLUG = "collapsible";

function resource(uid: string, name: string, status: string) {
  return {
    uid,
    checkUid: `check-${uid}`,
    publicName: name,
    position: 0,
    check: { status },
  };
}

function section(
  slug: string,
  position: number,
  status: string,
  collapsedByDefault: boolean | undefined,
  resources: ReturnType<typeof resource>[],
) {
  const counts = {
    operational: 0,
    degraded: 0,
    down: 0,
    maintenance: 0,
    unknown: 0,
  };
  for (const r of resources) {
    if (r.check.status === "up") counts.operational++;
    else counts.down++;
  }
  return {
    uid: `sec-${slug}`,
    name: slug,
    slug,
    position,
    ...(collapsedByDefault === undefined
      ? {}
      : { settings: { collapsedByDefault } }),
    status,
    statusCounts: counts,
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
        name: "Collapsible",
        slug: SLUG,
        visibility: "public",
        isDefault: false,
        enabled: true,
        showAvailability: false,
        showResponseTime: false,
        historyDays: 0,
        historyPeriod: "24h",
        overallStatus: "down",
        sections,
        availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
      }),
    }),
  );
  await page.goto(`${BASE}${STATUS_BASE}/${ORG}/${SLUG}`);
}

const toggle = (page: Page, slug: string) =>
  page.locator(
    `[data-testid="status-section-toggle"][data-section-slug="${slug}"]`,
  );

test.describe("Public status page - collapsible sections", () => {
  test("a settings.collapsedByDefault operational section starts closed and opens on click", async ({
    page,
  }) => {
    await mock(page, [
      section("folded", 0, "operational", true, [
        resource("a", "Alpha", "up"),
        resource("b", "Beta", "up"),
      ]),
    ]);

    const header = toggle(page, "folded");
    await expect(header).toHaveAttribute("aria-expanded", "false");
    await expect(
      header.getByTestId("status-section-summary-dot"),
    ).toHaveAttribute("data-status", "operational");
    await expect(header.getByTestId("status-section-summary-count")).toHaveText(
      "2/2 operational",
    );
    await expect(page.getByTestId("resource-status-badge")).toHaveCount(0);

    await header.click();
    await expect(header).toHaveAttribute("aria-expanded", "true");
    await expect(page.getByTestId("resource-status-badge")).toHaveCount(2);
  });

  test("a settings.collapsedByDefault section with a down resource starts open", async ({
    page,
  }) => {
    await mock(page, [
      section("broken", 0, "down", true, [
        resource("a", "Alpha", "up"),
        resource("b", "Beta", "down"),
      ]),
    ]);

    await expect(toggle(page, "broken")).toHaveAttribute(
      "aria-expanded",
      "true",
    );
    await expect(page.getByTestId("resource-status-badge")).toHaveCount(2);
    await expect(
      toggle(page, "broken").getByTestId("status-section-summary-count"),
    ).toHaveText("1/2 operational · 1 down");
  });

  test("a section without the flag starts open and can be closed", async ({
    page,
  }) => {
    await mock(page, [
      section("plain", 0, "operational", undefined, [
        resource("a", "Alpha", "up"),
      ]),
    ]);

    const header = toggle(page, "plain");
    await expect(header).toHaveAttribute("aria-expanded", "true");
    await expect(page.getByTestId("resource-status-badge")).toHaveCount(1);

    await header.click();
    await expect(header).toHaveAttribute("aria-expanded", "false");
    await expect(page.getByTestId("resource-status-badge")).toHaveCount(0);
  });

  test("a closed section header is vertically centred in its card", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await mock(page, [
      section("folded", 0, "operational", true, [resource("a", "Alpha", "up")]),
    ]);

    const header = toggle(page, "folded");
    await expect(header).toHaveAttribute("aria-expanded", "false");
    // The card is the toggle's nearest ancestor with a border.
    const gaps = await header.evaluate((el) => {
      let card = el.parentElement;
      while (card && getComputedStyle(card).borderTopWidth === "0px") {
        card = card.parentElement;
      }
      const c = card!.getBoundingClientRect();
      const b = el.getBoundingClientRect();
      return { top: b.top - c.top, bottom: c.bottom - b.bottom };
    });
    expect(Math.abs(gaps.top - gaps.bottom)).toBeLessThanOrEqual(1);
    // Compact: 12 px (py-3) plus the 1 px border, not the 24 px default card
    // padding.
    expect(gaps.top).toBeLessThanOrEqual(14);

    // Opening the section keeps the header where it was.
    await header.click();
    await expect(header).toHaveAttribute("aria-expanded", "true");
    const openTop = await header.evaluate((el) => {
      let card = el.parentElement;
      while (card && getComputedStyle(card).borderTopWidth === "0px") {
        card = card.parentElement;
      }
      return el.getBoundingClientRect().top - card!.getBoundingClientRect().top;
    });
    expect(Math.abs(openTop - gaps.top)).toBeLessThanOrEqual(1);
  });
});
