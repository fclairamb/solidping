import { test, expect } from "./fixtures";

/** The dashboard inside a native app: its settings sit in the menu, highlighted until first opened. */
test("the menu carries the app's settings", async ({ authenticatedPage: page }) => {
  await page.addInitScript(() => {
    const messages: string[] = [];
    Object.assign(window, {
      appMessages: messages,
      solidpingApp: { postMessage: (message: string) => messages.push(message) },
    });
  });
  const messages = () =>
    page.evaluate(() => (window as unknown as { appMessages: string[] }).appMessages);

  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  const trigger = page.getByTestId("sidebar-trigger");
  await expect(trigger).toBeVisible();
  await expect.poll(messages).toContain("menu-shown");
  await expect(page.getByTestId("app-settings-new")).toHaveCount(1);

  await trigger.click();
  const link = page.getByTestId("app-settings-link");
  await expect(link).toBeInViewport();
  await link.click();
  await expect.poll(messages).toContain("open-settings");
  await expect(link).toBeHidden();
  await expect(page.getByTestId("app-settings-new")).toHaveCount(0);
});
