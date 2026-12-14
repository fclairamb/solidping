import { test, expect } from "@playwright/test";
import {
  API_BASE as BASE,
  STATUS_BASE,
  resolveDefaultStatusPage,
} from "./fixtures";

// The public page in Portuguese. A regional catalog that never renders is
// invisible to a key-parity test: the page just shows English (or the raw key)
// with no error, which is how pt-BR/pt-PT shipped dead the first time —
// `nonExplicitSupportedLngs` made i18next look "pt-BR" up under "pt".
test.describe("Public status page in Portuguese", () => {
  for (const { tag, htmlLang, poweredBy } of [
    { tag: "pt-BR", htmlLang: "pt-BR", poweredBy: "Desenvolvido por SolidPing.io" },
    { tag: "pt-PT", htmlLang: "pt-PT", poweredBy: "Desenvolvido por SolidPing.io" },
    // A bare `pt` is European Portuguese, as the server resolves it.
    { tag: "pt", htmlLang: "pt-PT", poweredBy: "Desenvolvido por SolidPing.io" },
  ]) {
    test(`?lang=${tag} renders Portuguese labels`, async ({ page }) => {
      const target = await resolveDefaultStatusPage();
      const pageErrors: string[] = [];
      page.on("pageerror", (err) => pageErrors.push(err.message));

      await page.goto(
        `${BASE}${STATUS_BASE}/${target.org}/${target.slug}?lang=${encodeURIComponent(tag)}`,
      );
      await page.waitForLoadState("networkidle");

      await expect(page.getByText(target.name).first()).toBeVisible({
        timeout: 10000,
      });
      await expect(page.locator("html")).toHaveAttribute("lang", htmlLang);
      await expect(page.getByText(poweredBy).first()).toBeVisible();
      // No raw key leaked into the page instead of a translation.
      await expect(page.getByText(/^status\./)).toHaveCount(0);
      expect(pageErrors).toEqual([]);
    });
  }

  test("the language switcher offers both Portuguese variants and switches", async ({
    page,
  }) => {
    const target = await resolveDefaultStatusPage();

    await page.goto(
      `${BASE}${STATUS_BASE}/${target.org}/${target.slug}?lang=en`,
    );
    await page.waitForLoadState("networkidle");

    await page.getByTestId("language-switcher").click();
    await expect(
      page.getByTestId("language-switcher-option-pt-BR"),
    ).toBeVisible();
    await expect(
      page.getByTestId("language-switcher-option-pt-PT"),
    ).toBeVisible();

    await page.getByTestId("language-switcher-option-pt-BR").click();

    await expect(page.locator("html")).toHaveAttribute("lang", "pt-BR");
    await expect(
      page.getByTestId("language-switcher-code"),
    ).toHaveText("PT-BR");
    await expect(
      page.getByText("Desenvolvido por SolidPing.io").first(),
    ).toBeVisible();
  });
});
