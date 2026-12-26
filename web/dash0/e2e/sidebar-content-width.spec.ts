import { test, expect } from "./fixtures";

/** An iPad in portrait: the sidebar stays open beside the page, which has to fit in what is left. */
test("wide content never pushes the page past the screen", async ({ authenticatedPage: page }) => {
  await page.setViewportSize({ width: 834, height: 1178 });
  const main = page.locator("#main");
  await expect(main).toBeVisible();

  await main.evaluate((element) => {
    const wide = document.createElement("div");
    wide.style.width = "2000px";
    wide.textContent = "wide";
    element.lastElementChild?.append(wide);
  });

  const overflow = () =>
    page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  await expect.poll(overflow).toBeLessThanOrEqual(0);
  await expect(page.getByTestId("command-menu-trigger")).toBeInViewport({ ratio: 1 });
});
