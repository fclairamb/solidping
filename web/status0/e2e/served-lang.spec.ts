import { test, expect } from "@playwright/test";
import { API_BASE as BASE, STATUS_BASE, resolveDefaultStatusPage } from "./fixtures";

/**
 * The served shell's <html lang> follows the status page's own language
 * setting (S-M4). The rewrite happens server-side, before any JavaScript, so
 * the raw response HTML — what crawlers, translation tools and screen readers
 * see first — already carries the right language (WCAG 3.1.1).
 */
test.describe("Served shell language", () => {
  test("the initial HTML has the page's language on <html lang>", async ({
    request,
  }) => {
    const target = await resolveDefaultStatusPage();

    const api = await request.get(`${BASE}/api/v1/status-pages/${target.org}/${target.slug}`);
    expect(api.ok()).toBeTruthy();
    const { language } = (await api.json()) as { language?: string | null };
    const expected = language ? language.replace("_", "-") : "en";

    const res = await request.get(
      `${BASE}${STATUS_BASE}/${target.org}/${target.slug}`,
    );
    expect(res.ok()).toBeTruthy();

    const html = await res.text();
    expect(html).toMatch(new RegExp(`<html[^>]*lang="${expected}"`));
  });

  test("a ?lang=de visitor sees lang=de once the app hydrates", async ({
    page,
  }) => {
    const target = await resolveDefaultStatusPage();

    await page.goto(
      `${BASE}${STATUS_BASE}/${target.org}/${target.slug}?lang=de`,
    );
    await page.waitForLoadState("networkidle");

    // The server-side rewrite follows the page setting; the client-side sync
    // (app.tsx) then applies the visitor's ?lang= pick as the fallback path.
    await expect(page.locator("html")).toHaveAttribute("lang", "de", {
      timeout: 10000,
    });
  });
});
