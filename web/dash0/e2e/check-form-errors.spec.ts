import { test, expect, API_BASE, type Page } from "./fixtures";
import { expandSection } from "./section-helpers";
import { choosePinnedRegions } from "./placement-helpers";

// Field-error semantics and focus-first-invalid on the check form: every
// field-level validation error must be programmatically associated with its
// control (aria-invalid + aria-describedby → stable error id), and a failed
// submit must move focus to the first invalid control — opening the collapsed
// section that holds it. The submit-level alert remains the summary; the
// per-field wiring is the detail. Assertions are per-field, never counts.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function createPrivateRegion(
  page: Page,
  token: string,
  slug: string,
): Promise<void> {
  const resp = await page.request.post(
    `${API_BASE}/api/v1/orgs/test/private-regions`,
    {
      headers: { Authorization: `Bearer ${token}` },
      data: { slug, name: `Form Error Region ${slug}` },
    },
  );
  expect(resp.ok()).toBeTruthy();
}

async function deletePrivateRegion(
  page: Page,
  token: string,
  slug: string,
): Promise<void> {
  await page.request.delete(
    `${API_BASE}/api/v1/orgs/test/private-regions/${slug}`,
    { headers: { Authorization: `Bearer ${token}` } },
  );
}

async function createCheck(
  page: Page,
  token: string,
  body: Record<string, unknown>,
): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: body,
  });
  expect(resp.ok()).toBeTruthy();
  return ((await resp.json()) as { uid: string }).uid;
}

/** data-testid of the currently focused element. */
async function focusedTestId(page: Page): Promise<string | null> {
  return page.evaluate(() => document.activeElement?.getAttribute("data-testid") ?? null);
}

test.describe("Check form field errors", () => {
  test("failed submit focuses the first invalid field and opens collapsed sections", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const regionSlug = `fe-${Date.now().toString(36)}`.slice(0, 20);
    await createPrivateRegion(page, token, regionSlug);

    try {
      await page.goto("orgs/test/checks/new?checkType=http");
      await expect(page.getByTestId("check-name-input")).toBeVisible();
      await page.getByTestId("check-url-input").fill("https://example.com/form-errors");

      // Two regions over a 1-minute period — an out-of-range spread (> 60s)
      // is a reliable client-side field error rendered under the input. New
      // checks default to automatic placement; switch to the pinned picker
      // so the private region checkbox exists.
      await choosePinnedRegions(page);
      await page.getByTestId(`region-option-@${regionSlug}`).click();
      await expect(page.getByTestId("check-region-spread-input")).toBeVisible();
      await page.getByTestId("check-region-spread-input").fill("70");
      await expect(page.getByTestId("region-spread-error")).toBeVisible();

      // A second invalid field in a collapsed section: an invalid slug.
      await expandSection(page, "section-organization-trigger");
      await page.getByTestId("check-slug-input").fill("ab");
      await page.getByTestId("section-organization-trigger").click();
      await expect(page.getByTestId("section-organization-trigger")).toHaveAttribute(
        "data-state",
        "closed",
      );

      await page.getByTestId("check-submit-button").click();

      // Both sections holding invalid fields must open; focus lands on the
      // FIRST invalid control in document order (region spread, not slug).
      await expect(page.getByTestId("section-organization-trigger")).toHaveAttribute(
        "data-state",
        "open",
      );
      await expect
        .poll(() => focusedTestId(page), { timeout: 5_000 })
        .toBe("check-region-spread-input");

      // The focused control carries the error contract: aria-invalid plus an
      // aria-describedby pointing at the visible error paragraph's stable id.
      const spreadInput = page.getByTestId("check-region-spread-input");
      await expect(spreadInput).toHaveAttribute("aria-invalid", "true");
      await expect(spreadInput).toHaveAttribute("aria-describedby", "region-spread-error");
      await expect(page.locator("#region-spread-error")).toBeVisible();

      // The slug field in the re-opened section is wired the same way.
      const slugInput = page.getByTestId("check-slug-input");
      await expect(slugInput).toHaveAttribute("aria-invalid", "true");
      await expect(slugInput).toHaveAttribute("aria-describedby", "check-slug-error");
      await expect(page.locator("#check-slug-error")).not.toBeEmpty();

      // The submit-level alert (role=alert summary) still reports the failure.
      const summary = page.getByTestId("check-form-error");
      await expect(summary).toBeVisible();
      await expect(summary).toContainText(/spread|slug|interval/i);
    } finally {
      await deletePrivateRegion(page, token, regionSlug);
    }
  });

  test("a live slug collision is wired to the slug field", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const slug = `form-errors-${Date.now().toString(36)}`;
    const uid = await createCheck(page, token, {
      name: `Form Errors Existing ${Date.now()}`,
      slug,
      type: "http",
      config: { url: "https://example.com/form-errors-existing" },
      regions: ["default"],
    });

    try {
      await page.goto("orgs/test/checks/new?checkType=http");
      await expect(page.getByTestId("check-name-input")).toBeVisible();
      await page.getByTestId("check-url-input").fill("https://example.com/form-errors-2");

      // Typing the taken slug surfaces the live collision (advisory finding)
      // with the full error contract before any submit.
      await expandSection(page, "section-organization-trigger");
      await page.getByTestId("check-slug-input").fill(slug);
      const takenError = page.getByTestId("check-slug-taken-error");
      await expect(takenError).toBeVisible();
      await expect(page.locator("#check-slug-taken-error")).toBeVisible();

      const slugInput = page.getByTestId("check-slug-input");
      await expect(slugInput).toHaveAttribute("aria-invalid", "true");
      await expect(slugInput).toHaveAttribute("aria-describedby", "check-slug-taken-error");
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });
});
