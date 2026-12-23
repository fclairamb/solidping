import { test, expect, API_BASE, type Page } from "./fixtures";

// Accessible-name and focus-restoration contract of the dashboard's most
// common controls (row menus, form back arrows, the ⌘K palette, the status
// page edit form's toggles). Scope is per-element, never global counts.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function createCheck(page: Page, token: string, name: string): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name,
      type: "http",
      config: { url: "https://example.com/a11y-names" },
      regions: ["default"],
    },
  });
  expect(resp.ok()).toBeTruthy();
  return ((await resp.json()) as { uid: string }).uid;
}

test.describe("Accessible names and focus restoration", () => {
  test("row menu button is named after its check; Delete dialog restores focus on Escape", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11yRow ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);

    try {
      await page.goto(`orgs/test/checks?q=${name}`);
      const rowMenu = page.getByTestId("check-row-menu").first();
      await expect(rowMenu).toBeVisible();
      // The row's ⋮ button is named after the check, so speech-input users
      // can say the check name.
      await expect(rowMenu).toHaveAttribute("aria-label", new RegExp(name));

      await rowMenu.click();
      await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
      const dialog = page.getByRole("alertdialog");
      await expect(dialog).toBeVisible();

      // Escape closes the dialog and returns focus to the row's ⋮ button.
      await page.keyboard.press("Escape");
      await expect(dialog).not.toBeVisible();
      await expect(rowMenu).toBeFocused();

      // Let the closed dropdown's exit-animation layer unmount before
      // re-opening it; its DismissableLayer swallows an immediate click.
      await expect(page.locator("[data-radix-popper-content-wrapper]")).toHaveCount(0);

      // Cancel keeps focus on the same trigger.
      await rowMenu.click();
      await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
      await page.getByRole("button", { name: "Cancel" }).click();
      await expect(page.getByRole("alertdialog")).not.toBeVisible();
      await expect(rowMenu).toBeFocused();
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("command palette returns focus to its trigger on Escape", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/checks");
    const trigger = page.getByTestId("command-menu-trigger");
    await trigger.click();
    const paletteInput = page.getByTestId("command-menu-input");
    await expect(paletteInput).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(paletteInput).not.toBeVisible();
    await expect(trigger).toBeFocused();
  });

  test("status page edit form toggles are resolvable by role and visible name", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const suffix = Date.now().toString().slice(-9);
    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/status-pages`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        name: `A11y Switches ${suffix}`,
        slug: `a11y-switches-${suffix}`,
        visibility: "public",
      },
    });
    expect(resp.ok()).toBeTruthy();
    const sp = (await resp.json()) as { uid: string; slug: string };

    try {
      await page.goto(`orgs/test/status-pages/${sp.uid}/edit`);
      for (const label of [
        "Default Status Page",
        "Show Availability",
        "Show Response Time",
        "Show Subscriptions",
        "Show Recent Updates",
        "Show Past Incidents",
        "Auto-publish incidents",
      ]) {
        await expect(
          page.getByRole("switch", { name: label, exact: true }),
          `switch named ${label}`,
        ).toBeVisible();
      }
      await expect(page.getByRole("switch", { name: "Enabled", exact: true })).toBeVisible();
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/status-pages/${sp.uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("icon-only back arrows and the check detail slug edit are named", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const name = `A11ySlug ${Date.now().toString().slice(-9)}`;
    const uid = await createCheck(page, token, name);

    try {
      await page.goto(`orgs/test/checks/${uid}/edit`);
      await expect(page.getByRole("button", { name: "Back", exact: true })).toBeVisible();

      await page.goto(`orgs/test/checks/${uid}`);
      await expect(page.getByTestId("check-slug-edit-button")).toHaveAttribute(
        "aria-label",
        "Edit slug",
      );

      // A dialog opened from the check's ⋮ menu restores focus to that menu
      // trigger (the menu item itself unmounts) when Escape closes it.
      const moreActions = page.getByTestId("check-more-actions");
      await moreActions.click();
      await page.getByTestId("check-delete-item").click();
      const deleteDialog = page.getByTestId("delete-check-dialog");
      await expect(deleteDialog).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(deleteDialog).not.toBeVisible();
      await expect(moreActions).toBeFocused();

      await page.goto("orgs/test/status-pages/new");
      await expect(page.getByRole("button", { name: "Back", exact: true })).toBeVisible();
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });
});
