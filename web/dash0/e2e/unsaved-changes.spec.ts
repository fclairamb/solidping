import { test, expect, getAuthToken, API_BASE, DASH_BASE } from "./fixtures";

// Unsaved-changes guard on the long dash0 edit forms (check, status page,
// maintenance window): a dirty form blocks SPA navigation with a confirm
// dialog ("Stay" keeps the form, "Leave" proceeds), a pristine form never
// blocks, and the browser's beforeunload guard fires only while dirty.
//
// Runs against the test org (test@test.com / test) in SP_RUNMODE=test.

test.describe("Unsaved changes guard", () => {
  test("dirty check edit form blocks navigation; Stay keeps, Leave leaves", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const slug = `unsaved-check-${crypto.randomUUID().replace(/-/g, "").slice(0, 10)}`;
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers,
      data: {
        name: slug,
        slug,
        type: "http",
        enabled: false,
        config: { url: "https://acme.com" },
      },
    });
    expect(created.ok(), await created.text()).toBe(true);
    const { uid } = (await created.json()) as { uid: string };

    try {
      await page.goto(`${DASH_BASE}/orgs/test/checks/${uid}/edit`);
      const nameInput = page.getByTestId("check-name-input");
      await expect(nameInput).toBeVisible();
      await expect(nameInput).toHaveValue(slug);

      // Make the form dirty.
      await nameInput.fill(`${slug} renamed`);

      // SPA navigation is intercepted by the confirm dialog.
      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Checks" })
        .click();
      const dialog = page.getByTestId("unsaved-changes-dialog");
      await expect(dialog).toBeVisible();

      // Escape dismisses the dialog without losing the edit (same as Stay).
      await page.keyboard.press("Escape");
      await expect(dialog).toHaveCount(0);
      await expect(page).toHaveURL(new RegExp(`/checks/${uid}/edit`));
      await expect(nameInput).toHaveValue(`${slug} renamed`);

      // Materialise the blocker again, then Stay: still on the form, edit
      // retained.
      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Checks" })
        .click();
      await expect(dialog).toBeVisible();
      await dialog.getByTestId("unsaved-stay").click();
      await expect(dialog).toHaveCount(0);
      await expect(nameInput).toBeVisible();
      await expect(nameInput).toHaveValue(`${slug} renamed`);
      await expect(page).toHaveURL(new RegExp(`/checks/${uid}/edit`));

      // Leave: navigation proceeds.
      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Checks" })
        .click();
      await expect(page.getByTestId("unsaved-changes-dialog")).toBeVisible();
      await page.getByTestId("unsaved-leave").click();
      await expect(page).toHaveURL(/\/orgs\/test\/checks\/?(\?.*)?$/);
      await expect(page.getByTestId("check-name-input")).toHaveCount(0);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers });
    }
  });

  test("pristine check edit form navigates immediately without a dialog", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const slug = `pristine-check-${crypto.randomUUID().replace(/-/g, "").slice(0, 10)}`;
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers,
      data: {
        name: slug,
        slug,
        type: "http",
        enabled: false,
        config: { url: "https://acme.com" },
      },
    });
    expect(created.ok(), await created.text()).toBe(true);
    const { uid } = (await created.json()) as { uid: string };

    try {
      await page.goto(`${DASH_BASE}/orgs/test/checks/${uid}/edit`);
      await expect(page.getByTestId("check-name-input")).toBeVisible();

      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Checks" })
        .click();
      await expect(page).toHaveURL(/\/orgs\/test\/checks\/?(\?.*)?$/);
      await expect(page.getByTestId("unsaved-changes-dialog")).toHaveCount(0);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers });
    }
  });

  test("dirty status page edit form blocks navigation; Stay and Leave work", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const suffix = crypto.randomUUID().replace(/-/g, "").slice(0, 10);
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/status-pages`, {
      headers,
      data: {
        name: `Unsaved page ${suffix}`,
        slug: `unsaved-page-${suffix}`,
        visibility: "public",
        autoPublish: false,
      },
    });
    expect(created.ok(), await created.text()).toBe(true);
    const { uid } = (await created.json()) as { uid: string };

    try {
      await page.goto(`${DASH_BASE}/orgs/test/status-pages/${uid}/edit`);
      const nameInput = page.locator("#name");
      await expect(nameInput).toBeVisible();

      await nameInput.fill(`Unsaved page ${suffix} renamed`);
      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Status Pages" })
        .click();
      const dialog = page.getByTestId("unsaved-changes-dialog");
      await expect(dialog).toBeVisible();

      await dialog.getByTestId("unsaved-stay").click();
      await expect(dialog).toHaveCount(0);
      await expect(nameInput).toHaveValue(`Unsaved page ${suffix} renamed`);

      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Status Pages" })
        .click();
      await expect(page.getByTestId("unsaved-changes-dialog")).toBeVisible();
      await page.getByTestId("unsaved-leave").click();
      await expect(page).toHaveURL(/\/orgs\/test\/status-pages\/?(\?.*)?$/);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/status-pages/${uid}`, { headers });
    }
  });

  test("dirty maintenance window edit form blocks navigation; Leave works", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const created = await page.request.post(
      `${API_BASE}/api/v1/orgs/test/maintenance-windows`,
      {
        headers,
        data: {
          title: `Unsaved window ${Date.now()}`,
          startAt: "2030-01-01T02:00:00Z",
          endAt: "2030-01-01T04:00:00Z",
          recurrence: "none",
        },
      },
    );
    expect(created.ok(), await created.text()).toBe(true);
    const { uid: windowUid } = (await created.json()) as { uid: string };

    try {
      await page.goto(`${DASH_BASE}/orgs/test/maintenance-windows/${windowUid}/edit`);
      const titleInput = page.getByTestId("mw-title-input");
      await expect(titleInput).toBeVisible();

      await titleInput.fill(`Unsaved window renamed ${Date.now()}`);
      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Maintenance" })
        .click();
      const dialog = page.getByTestId("unsaved-changes-dialog");
      await expect(dialog).toBeVisible();

      await dialog.getByTestId("unsaved-stay").click();
      await expect(dialog).toHaveCount(0);
      await expect(titleInput).not.toHaveValue("");

      await page
        .getByTestId("app-sidebar")
        .getByRole("link", { name: "Maintenance" })
        .click();
      await expect(page.getByTestId("unsaved-changes-dialog")).toBeVisible();
      await page.getByTestId("unsaved-leave").click();
      await expect(page).toHaveURL(/\/orgs\/test\/maintenance-windows\/?(\?.*)?$/);
    } finally {
      await page.request.delete(
        `${API_BASE}/api/v1/orgs/test/maintenance-windows/${windowUid}`,
        { headers },
      );
    }
  });

  test("beforeunload is prevented only while the check form is dirty", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const slug = `unload-check-${crypto.randomUUID().replace(/-/g, "").slice(0, 10)}`;
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers,
      data: {
        name: slug,
        slug,
        type: "http",
        enabled: false,
        config: { url: "https://acme.com" },
      },
    });
    expect(created.ok(), await created.text()).toBe(true);
    const { uid } = (await created.json()) as { uid: string };

    // Dispatching a synthetic cancelable beforeunload exercises exactly the
    // window-level guard the router registers (tab close / reload path)
    // without leaving the page.
    const defaultPrevented = () =>
      page.evaluate(
        () =>
          window.dispatchEvent(
            new Event("beforeunload", { cancelable: true }),
          ) === false,
      );

    try {
      await page.goto(`${DASH_BASE}/orgs/test/checks/${uid}/edit`);
      await expect(page.getByTestId("check-name-input")).toBeVisible();

      // Pristine: no beforeunload guard registered.
      expect(await defaultPrevented()).toBe(false);

      await page.getByTestId("check-name-input").fill(`${slug} renamed`);
      // Wait for the guard to re-register once the form is dirty.
      await expect
        .poll(defaultPrevented, { timeout: 5000 })
        .toBe(true);
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers });
    }
  });
});
