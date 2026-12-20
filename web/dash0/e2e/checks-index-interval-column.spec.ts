import { test, expect, type Page } from "./fixtures";
import { checkRowLocator } from "./locators";

// Issue #1575: the checks table shows each check's interval, so a user with
// different intervals per check can see which is set to what. The list API
// already returns `period` (HH:MM:SS); the dashboard renders it in the same
// localized words the check form / scheduling page use, and keeps it visible
// under the name on phones.

interface MockCheck {
  uid: string;
  name: string;
  type: string;
  status: string;
  period?: string;
}

function intervalFixture(): MockCheck[] {
  return [
    { uid: "e2e-interval-10s", name: "Ten seconds check", type: "http", status: "up", period: "00:00:10" },
    { uid: "e2e-interval-5m", name: "Five minutes check", type: "http", status: "up", period: "00:05:00" },
    { uid: "e2e-interval-1h", name: "Hourly check", type: "http", status: "up", period: "01:00:00" },
    { uid: "e2e-interval-30d", name: "Thirty days check", type: "http", status: "up", period: "720:00:00" },
    { uid: "e2e-interval-90s", name: "Custom ninety seconds check", type: "http", status: "up", period: "00:01:30" },
    { uid: "e2e-interval-none", name: "No period check", type: "http", status: "up" },
  ];
}

async function mockChecksIndex(page: Page, checks: MockCheck[]): Promise<void> {
  await page.route("**/api/v1/orgs/*/check-groups*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [] }),
    }),
  );

  await page.route("**/api/v1/orgs/*/checks*", (route) => {
    const url = route.request().url();
    if (!url.includes("/checks") || url.includes("/check-groups")) {
      return route.continue();
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: checks.map((c) => ({
          uid: c.uid,
          name: c.name,
          slug: c.uid,
          type: c.type,
          enabled: true,
          checkGroupUid: null,
          targetHost: "shared.example.com",
          status: c.status,
          ...(c.period ? { period: c.period } : {}),
          lastResult: { status: c.status, durationMs: 12 },
          config: { url: "https://shared.example.com/" },
        })),
        pagination: { total: checks.length },
      }),
    });
  });

  await page.route("**/api/v1/orgs/*/escalation-policies*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: [] }),
    }),
  );
}

test.describe("Checks index interval column", () => {
  test("shows each check's interval in words between Status and Response", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockChecksIndex(page, intervalFixture());

    await page.goto("orgs/test/checks");

    await expect(
      page.getByRole("columnheader", { name: "Interval", exact: true }),
    ).toBeVisible();

    // Column order: Name, Type, Target, Status, Interval, Response.
    const headers = (await page.locator("thead th").allTextContents())
      .map((text) => text.trim())
      .filter(Boolean);
    expect(headers).toEqual(["Name", "Type", "Target", "Status", "Interval", "Response"]);

    const expected: Array<[string, string]> = [
      ["Ten seconds check", "10 seconds"],
      ["Five minutes check", "5 minutes"],
      ["Hourly check", "1 hour"],
      ["Thirty days check", "30 days"],
      ["Custom ninety seconds check", "90 seconds"],
      ["No period check", "—"],
    ];
    for (const [name, label] of expected) {
      await expect(
        checkRowLocator(page, name).getByTestId("check-period"),
      ).toHaveText(label);
    }
  });

  test("stays visible at the md breakpoint without overflowing the page", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.setViewportSize({ width: 768, height: 900 });
    await mockChecksIndex(page, intervalFixture());

    await page.goto("orgs/test/checks");

    await expect(
      page.getByRole("columnheader", { name: "Interval", exact: true }),
    ).toBeVisible();
    await expect(
      checkRowLocator(page, "Five minutes check").getByTestId("check-period"),
    ).toHaveText("5 minutes");

    const overflows = await page.evaluate(
      () => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
    );
    expect(overflows).toBe(false);
  });
});
