import type { Page } from "@playwright/test";
import { test, expect } from "./fixtures";

type Rgb = [number, number, number];

/** Resolve a CSS colour (or var) on <html> to 8-bit RGB through a canvas. */
async function rgbOf(page: Page, css: string): Promise<Rgb> {
  return page.evaluate((value) => {
    const probe = document.createElement("span");
    probe.style.color = value;
    document.body.appendChild(probe);
    const resolved = getComputedStyle(probe).color;
    probe.remove();
    const ctx = document.createElement("canvas").getContext("2d");
    if (!ctx) throw new Error("no canvas");
    ctx.clearRect(0, 0, 1, 1);
    ctx.fillStyle = resolved;
    ctx.fillRect(0, 0, 1, 1);
    const d = ctx.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2]] as [number, number, number];
  }, css);
}

async function bodyBackground(page: Page): Promise<Rgb> {
  const color = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  return rgbOf(page, color);
}

function luminance([r, g, b]: Rgb): number {
  const f = (v: number) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}

function contrast(a: Rgb, b: Rgb): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

async function pick(page: Page, option: "light" | "dark" | "dark-gray" | "system") {
  await page.getByTestId("theme-toggle").click();
  await page.getByTestId(`theme-option-${option}`).click();
  // Let the menu finish closing so the next pick can reopen it.
  await expect(page.getByTestId(`theme-option-${option}`)).toHaveCount(0);
}

const htmlClasses = (page: Page) => page.evaluate(() => document.documentElement.className);

test.describe("Theme switch", () => {
  test.beforeEach(async ({ authenticatedPage }) => {
    await authenticatedPage.waitForLoadState("networkidle");
  });

  test("Dark gray is neutral, Dark stays navy", async ({ authenticatedPage: page }) => {
    await pick(page, "dark");
    await expect.poll(() => htmlClasses(page)).toMatch(/\bdark\b/);
    expect(await htmlClasses(page)).not.toContain("dark-gray");
    const navy = await bodyBackground(page);
    expect(navy[2]).toBeGreaterThan(navy[0]);

    await pick(page, "dark-gray");
    await expect.poll(() => htmlClasses(page)).toContain("dark-gray");
    expect(await htmlClasses(page)).toMatch(/\bdark\b/);
    const [r, g, b] = await bodyBackground(page);
    expect(r).toBe(g);
    expect(g).toBe(b);
    expect(await page.evaluate(() => localStorage.getItem("theme"))).toBe("dark");
    expect(await page.evaluate(() => localStorage.getItem("themeDarkVariant"))).toBe("gray");
  });

  test("the gray theme is applied before the app mounts after a reload", async ({
    authenticatedPage: page,
  }) => {
    await pick(page, "dark-gray");
    await page.addInitScript(() => {
      document.addEventListener("DOMContentLoaded", () => {
        (window as unknown as { __early: string }).__early = document.documentElement.className;
      });
    });
    await page.reload({ waitUntil: "domcontentloaded" });
    const early = await page.evaluate(() => (window as unknown as { __early: string }).__early);
    expect(early).toContain("dark-gray");
    expect(early).toMatch(/\bdark\b/);
  });

  test("Light after Dark gray leaves no dark class and keeps the navy sidebar", async ({
    authenticatedPage: page,
  }) => {
    await pick(page, "dark-gray");
    await pick(page, "light");
    await expect.poll(() => htmlClasses(page)).not.toMatch(/dark/);
    expect(await page.evaluate(() => localStorage.getItem("theme"))).toBe("light");
    const [r, , b] = await rgbOf(page, "var(--sidebar)");
    expect(b).toBeGreaterThan(r);
    const sidebar = await page
      .getByTestId("app-sidebar")
      .evaluate((el) => getComputedStyle(el.querySelector("[data-sidebar='sidebar']") ?? el).backgroundColor);
    const [sr, , sb] = await rgbOf(page, sidebar);
    expect(sb).toBeGreaterThanOrEqual(sr);
  });

  test("System removes the stored theme and follows the OS preference live", async ({
    authenticatedPage: page,
  }) => {
    await pick(page, "dark-gray");
    await pick(page, "system");
    expect(await page.evaluate(() => localStorage.getItem("theme"))).toBeNull();
    // The variant key is kept: a system-dark user who picked gray stays gray.
    expect(await page.evaluate(() => localStorage.getItem("themeDarkVariant"))).toBe("gray");

    await page.emulateMedia({ colorScheme: "dark" });
    await expect.poll(() => htmlClasses(page)).toMatch(/\bdark\b/);
    await expect.poll(() => htmlClasses(page)).toContain("dark-gray");
    await page.emulateMedia({ colorScheme: "light" });
    await expect.poll(() => htmlClasses(page)).not.toMatch(/dark/);
    await page.emulateMedia({ colorScheme: "dark" });
    await expect.poll(() => htmlClasses(page)).toMatch(/\bdark\b/);
  });

  test("--status-ok and --primary are shared by Dark and Dark gray", async ({
    authenticatedPage: page,
  }) => {
    await pick(page, "dark");
    const dark = [await rgbOf(page, "var(--status-ok)"), await rgbOf(page, "var(--primary)")];
    await pick(page, "dark-gray");
    await expect.poll(() => htmlClasses(page)).toContain("dark-gray");
    const gray = [await rgbOf(page, "var(--status-ok)"), await rgbOf(page, "var(--primary)")];
    expect(gray).toEqual(dark);
  });

  test("Dark gray text contrast stays at or above 4.5:1", async ({ authenticatedPage: page }) => {
    await pick(page, "dark-gray");
    await expect.poll(() => htmlClasses(page)).toContain("dark-gray");
    const bg = await rgbOf(page, "var(--background)");
    const fg = await rgbOf(page, "var(--foreground)");
    const card = await rgbOf(page, "var(--card)");
    const muted = await rgbOf(page, "var(--muted-foreground)");
    expect(contrast(fg, bg)).toBeGreaterThanOrEqual(4.5);
    expect(contrast(muted, card)).toBeGreaterThanOrEqual(4.5);
  });

  test("loads with the gray theme stored without CSP violations", async ({
    authenticatedPage: page,
  }) => {
    await page.evaluate(() => {
      localStorage.setItem("theme", "dark");
      localStorage.setItem("themeDarkVariant", "gray");
    });
    await page.addInitScript(() => {
      const store: string[] = [];
      (window as unknown as { __csp: string[] }).__csp = store;
      document.addEventListener("securitypolicyviolation", (event) => {
        store.push(`${event.effectiveDirective} ${event.blockedURI}`);
      });
    });
    await page.reload();
    await page.waitForLoadState("networkidle");
    expect(await htmlClasses(page)).toContain("dark-gray");
    expect(await page.evaluate(() => (window as unknown as { __csp: string[] }).__csp)).toEqual([]);
  });
});
