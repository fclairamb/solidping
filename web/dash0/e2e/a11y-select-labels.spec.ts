import { test, expect, uniqueStamp, API_BASE } from "./fixtures";
import type { Page } from "@playwright/test";

// Every `role="combobox"` (Radix SelectTrigger) must expose an accessible name
// that identifies its FIELD ("Check period", "Request method"), not just the
// currently selected value. Each assertion below targets one combobox — via
// its load-bearing data-testid with toHaveAccessibleName, or via
// getByRole("combobox", { name }) where the name is unambiguous — never a
// global count. Existing testids are unchanged.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

test.describe("A11y — select triggers have field-identifying accessible names", () => {
  test("check create form: interval, type and method comboboxes are named", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/checks/new");
    await page.waitForURL(/\/checks\/new/);

    // The type picker (a searchable combobox button) is bound to the
    // "Type" label; the interval combobox is bound to the
    // "Check interval"/"Expected interval" label.
    await expect(
      page.getByRole("combobox", { name: /type/i }),
    ).toBeVisible();
    await expect(
      page.getByRole("combobox", { name: /interval|period/i }),
    ).toBeVisible();

    // Pick HTTP so the HTTP request-line fields render, then check the
    // method combobox (named via aria-label next to the shared "Request"
    // label, which cannot label two controls).
    await page.getByTestId("check-type-select").click();
    await page.getByRole("option", { name: /^HTTP/ }).first().click();
    await expect(page.getByTestId("check-method-select")).toBeVisible();
    await expect(page.getByTestId("check-method-select")).toHaveAccessibleName(
      /method|request/i,
    );

    // A passive check type (heartbeat) swaps the interval combobox for a
    // number input + unit combobox; the unit combobox has its own name and
    // must not leak a raw i18n key.
    await page.getByTestId("check-type-select").click();
    await page.getByRole("option", { name: /heartbeat/i }).first().click();
    const unit = page.getByTestId("check-period-unit-select");
    await expect(unit).toBeVisible();
    await expect(unit).toHaveAccessibleName(/unit|interval/i);
    await expect(unit).not.toHaveAccessibleName(/periodUnitLabel/);
  });

  test("check edit form: interval and method comboboxes are named", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const suffix = uniqueStamp().slice(-8);
    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        name: `e2e-a11y-select-labels-${suffix}`,
        type: "http",
        config: { url: "https://example.com/health" },
        regions: ["default"],
      },
    });
    expect(resp.status()).toBe(201);
    const { uid } = await resp.json();

    try {
      await page.goto(`orgs/test/checks/${uid}/edit`);
      await expect(page.getByTestId("check-period-select")).toBeVisible();
      await expect(page.getByTestId("check-period-select")).toHaveAccessibleName(
        /interval|period/i,
      );
      await expect(page.getByTestId("check-method-select")).toBeVisible();
      await expect(page.getByTestId("check-method-select")).toHaveAccessibleName(
        /method|request/i,
      );
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });

  test("incidents list: both filter comboboxes are named", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/incidents");
    await expect(page.getByTestId("incidents-state-filter")).toBeVisible();
    await expect(page.getByTestId("incidents-state-filter")).toHaveAccessibleName(
      /state/i,
    );
    await expect(page.getByTestId("incidents-kind-filter")).toBeVisible();
    await expect(page.getByTestId("incidents-kind-filter")).toHaveAccessibleName(
      /kind/i,
    );
  });

  test("org settings: browser sealing mode combobox is named", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/organization/settings");
    await expect(page.getByTestId("browser-sealing-mode-select")).toBeVisible();
    await expect(page.getByTestId("browser-sealing-mode-select")).toHaveAccessibleName(
      /sealing|mode/i,
    );
  });

  test("members list: the role combobox of the seeded member is named", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/organization/members");
    const roleSelect = page.getByTestId("member-role-test@test.com");
    await expect(roleSelect).toBeVisible();
    await expect(roleSelect).toHaveAccessibleName(/role/i);
  });

  test("status updates list: page and kind filter comboboxes are named", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await page.goto("orgs/test/status-updates");
    await expect(page.getByTestId("status-updates-page-filter")).toBeVisible();
    await expect(page.getByTestId("status-updates-page-filter")).toHaveAccessibleName(
      /page/i,
    );
    await expect(page.getByTestId("status-updates-kind-filter")).toBeVisible();
    await expect(page.getByTestId("status-updates-kind-filter")).toHaveAccessibleName(
      /kind/i,
    );
  });
});
