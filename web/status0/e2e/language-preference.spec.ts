import { test, expect, type Page } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE } from "./fixtures";

/**
 * The visitor's language pick and the resolution order (spec 2026-12-23-03).
 *
 * The page API is mocked: the point is the client's choice between `?lang=`,
 * the saved pick, the page's language and the browser's, which needs pages
 * with a chosen default language.
 */
const ORG = "e2e-lang";

async function mockPage(page: Page, slug: string, language?: string) {
  const payload = {
    uid: "33333333-3333-3333-3333-333333333333",
    name: "Language Page",
    slug,
    visibility: "public",
    isDefault: true,
    enabled: true,
    showAvailability: false,
    showResponseTime: false,
    historyDays: 0,
    historyPeriod: "24h",
    overallStatus: "operational",
    sections: [],
    availabilityThresholds: { thresholdUp: 99.9, thresholdDegraded: 99 },
    language,
  };
  // The page by slug, and the organization's default page (same page).
  const match = new RegExp(`/api/v1/status-pages/${ORG}(/${slug})?(\\?.*)?$`);
  await page.route(match, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(payload),
    }),
  );
}

const url = (slug: string, query = "") => `${BASE}${STATUS_BASE}/${ORG}/${slug}${query}`;

const htmlLang = (page: Page) => page.locator("html");

test.describe("Public status page language", () => {
  test.use({ locale: "en-US" });

  test("a pick is remembered, and ?lang= wins without replacing it", async ({ page }) => {
    await mockPage(page, "status");

    await page.goto(url("status"));
    await expect(htmlLang(page)).toHaveAttribute("lang", "en");
    await page.getByTestId("language-switcher").click();
    await page.getByTestId("language-switcher-option-fr").click();
    await expect(htmlLang(page)).toHaveAttribute("lang", "fr");

    await page.goto(url("status"));
    await expect(page.getByTestId("language-switcher-code")).toHaveText("FR");
    await expect(htmlLang(page)).toHaveAttribute("lang", "fr");

    await page.goto(url("status", "?lang=de"));
    await expect(page.getByTestId("language-switcher-code")).toHaveText("DE");
    await expect(htmlLang(page)).toHaveAttribute("lang", "de");

    await page.goto(url("status"));
    await expect(htmlLang(page)).toHaveAttribute("lang", "fr");

    // The default-page address of the same page shares the pick.
    await page.goto(`${BASE}${STATUS_BASE}/${ORG}`);
    await expect(htmlLang(page)).toHaveAttribute("lang", "fr");
  });

  test.describe("with a German browser", () => {
    test.use({ locale: "de-DE" });

    test("the page's language beats the browser's", async ({ page }) => {
      await mockPage(page, "portugues", "pt-BR");
      await page.goto(url("portugues"));
      await expect(page.getByTestId("language-switcher-code")).toHaveText("PT-BR");
      await expect(htmlLang(page)).toHaveAttribute("lang", "pt-BR");
    });

    test("without a page language, the browser's applies", async ({ page }) => {
      await mockPage(page, "neutre");
      await page.goto(url("neutre"));
      await expect(page.getByTestId("language-switcher-code")).toHaveText("DE");
      await expect(htmlLang(page)).toHaveAttribute("lang", "de");
    });
  });

  test("blocked storage neither blanks the page nor stops the switcher", async ({ page }) => {
    await page.addInitScript(() => {
      Object.defineProperty(window, "localStorage", {
        get: () => {
          throw new DOMException("blocked", "SecurityError");
        },
      });
    });
    await mockPage(page, "status");
    await page.goto(url("status"));
    await page.getByTestId("language-switcher").click();
    await page.getByTestId("language-switcher-option-fr").click();
    await expect(htmlLang(page)).toHaveAttribute("lang", "fr");
  });
});
