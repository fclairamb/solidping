import { test, expect } from "./fixtures";

test.describe("Server > Usage", () => {
  test("the Usage tab shows the disabled state and the exact payload", async ({
    authenticatedPage: page,
  }) => {
    await page.goto("orgs/test/server/web");
    await page.getByRole("link", { name: "Usage", exact: true }).click();
    await page.waitForURL(/\/server\/usage$/);

    await expect(page.getByTestId("usage-status-badge")).toHaveText("Disabled");
    // Test run mode never sends.
    await expect(page.getByTestId("usage-disabled-reason")).toHaveAttribute(
      "data-reason",
      "run_mode",
    );
    await expect(page.getByTestId("usage-endpoint")).not.toBeEmpty();
    await expect(page.getByTestId("usage-docs-link")).toBeVisible();
    await expect(page.getByTestId("usage-source-link")).toBeVisible();
    await expect(page.getByTestId("usage-payload-copy")).toBeVisible();
    await expect(page.getByTestId("usage-optout-code")).toContainText(
      "SP_I_USE_BUT_DONT_WANT_TO_HELP",
    );

    const text = await page.getByTestId("usage-payload").locator("code").innerText();
    const payload = JSON.parse(text);
    expect(payload.schemaVersion).toBeDefined();
    expect(payload.version).toBeDefined();
    expect(payload.metrics.checks).toBeDefined();
    expect(payload.installUid).toBeUndefined();
  });

  test("the enabled state renders the badge, the schedule and the install ID", async ({
    authenticatedPage: page,
  }) => {
    await page.route("**/api/v1/system/usage", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          enabled: true,
          disabledReason: "",
          endpoint: "https://pings.example.com/v1/ping",
          optOutEnvVar: "SP_I_USE_BUT_DONT_WANT_TO_HELP",
          nextPingAt: new Date(Date.now() + 3 * 3600_000).toISOString(),
          lastSentAt: new Date(Date.now() - 3600_000).toISOString(),
          lastStatus: "ok",
          payload: {
            schemaVersion: 1,
            installUid: "11111111-2222-3333-4444-555555555555",
            version: "1.2.3",
            metrics: { checks: 4 },
          },
        }),
      }),
    );
    await page.goto("orgs/test/server/usage");

    await expect(page.getByTestId("usage-status-badge")).toHaveText("Enabled");
    await expect(page.getByTestId("usage-disabled-reason")).toHaveCount(0);
    await expect(page.getByTestId("usage-next-ping")).toHaveText(/^in [23]h$/);
    await expect(page.getByTestId("usage-last-sent")).toContainText("ago");
    await expect(page.getByTestId("usage-payload")).toContainText(
      "11111111-2222-3333-4444-555555555555",
    );
  });

  test("the page does not scroll horizontally on a phone", async ({
    authenticatedPage: page,
  }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto("orgs/test/server/usage");
    await expect(page.getByTestId("usage-payload")).toBeVisible();
    const overflow = await page.evaluate(
      () =>
        document.documentElement.scrollWidth -
        document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  });

  test("a non super admin is redirected away", async ({ page }) => {
    await page.route("**/api/v1/auth/me", (route) =>
      route.fulfill({
        status: 200,
        body: JSON.stringify({
          user: { email: "member@example.com", role: "admin" },
          organization: { slug: "test" },
          organizations: [{ slug: "test", name: "Test" }],
        }),
      }),
    );
    await page.addInitScript(() => {
      window.localStorage.setItem("solidping_token", "stub");
    });
    await page.goto("orgs/test/server/usage");
    await page.waitForURL((url) => !url.pathname.includes("/server"), {
      timeout: 10000,
    });
    await expect(page.getByTestId("usage-page")).toHaveCount(0);
  });
});
