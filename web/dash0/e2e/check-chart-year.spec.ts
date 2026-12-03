import { test, expect } from "./fixtures";
import type { Page } from "@playwright/test";

/**
 * The Year range of the response time chart: it goes back 365 days and reads
 * every rollup tier (hourly for the last week, daily for the last two months,
 * monthly before that), so a year of history is drawn.
 */

const DAY = 24 * 3_600_000;

async function createCheck(page: Page): Promise<void> {
  await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
  await page.waitForURL(/\/checks/);
  await page.getByTestId("new-check-button").click();
  await page.waitForURL(/\/checks\/new/);
  await page.getByTestId("check-name-input").fill(`E2E Year ${Date.now()}`);
  await page.getByTestId("check-url-input").fill("https://example.com/year-test");
  await page.getByTestId("check-submit-button").click();
  await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 10000 });
}

test.describe("Response time chart, Year range", () => {
  test("the Year range goes back a year and reads every rollup tier", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await createCheck(page);

    // The window starts 365 days ago. The duration trend also asks for every
    // rollup tier over the previous window (365 to 730 days ago, or 24 to 48 h
    // ago for the day view), so match on the start too.
    const ageOf = (url: URL) =>
      Date.now() - Date.parse(url.searchParams.get("periodStartAfter") ?? "");
    const rollupRequest = page.waitForRequest((request) => {
      const url = new URL(request.url());
      return (
        url.pathname.endsWith("/results") &&
        url.searchParams.get("periodType") === "hour,day,month" &&
        ageOf(url) > 364 * DAY &&
        ageOf(url) < 366 * DAY &&
        !url.searchParams.has("periodEndBefore")
      );
    });

    const year = page.getByTestId("response-time-range-year");
    await expect(year).toBeVisible({ timeout: 10000 });
    await year.click();

    await expect(page).toHaveURL(/graphPeriod=year/);
    await expect(year).toHaveAttribute("aria-pressed", "true");

    await rollupRequest;

    // A reload keeps the range: it lives in the URL.
    await page.reload();
    await expect(page.getByTestId("response-time-range-year")).toHaveAttribute(
      "aria-pressed",
      "true",
      { timeout: 10000 },
    );
  });
});
