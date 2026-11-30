import { API_BASE, getAuthToken, test, expect, uniqueStamp, type Page } from "./fixtures";

// Exercises the faceted label filter in the checks-list toolbar
// (web/dash0/src/components/shared/label-filter.tsx). Uses the typed-key /
// typed-value path so the tests are independent of seeded label data, plus a
// deep-link assertion that the URL contract renders chips on load.

test.describe("Checks label filter", () => {
  async function gotoChecks(page: Page) {
    await page.getByTestId("app-sidebar").getByRole("link", { name: "Checks" }).click();
    await page.waitForURL(/\/checks/);
    await expect(page.getByTestId("label-filter-trigger")).toBeVisible();
  }

  // addFilter drives the two-step popover with typed values, which always shows
  // a "Use …" item regardless of whether suggestions exist.
  async function addFilter(page: Page, key: string, value: string) {
    await page.getByTestId("label-filter-trigger").click();

    const keyInput = page.getByTestId("label-filter-key-input");
    await keyInput.waitFor({ state: "visible" });
    await keyInput.fill(key);
    await page.getByTestId("label-filter-key-use-typed").click();

    const valueInput = page.getByTestId("label-filter-value-input");
    await valueInput.waitFor({ state: "visible" });
    await valueInput.fill(value);
    await page.getByTestId("label-filter-value-use-typed").click();
  }

  test("pick a key and value adds a chip and updates the URL", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await gotoChecks(page);

    await addFilter(page, "env", "prod");

    // Close the popover so it does not overlay assertions.
    await page.keyboard.press("Escape");

    await expect(page.getByTestId("label-chips")).toContainText("env: prod");
    await expect.poll(() => new URL(page.url()).searchParams.get("labels")).toBe("env:prod");
  });

  test("stacking a second filter comma-separates the URL param", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await gotoChecks(page);

    await addFilter(page, "env", "prod");
    // The popover resets to step 1 and stays open — add the second filter.
    const keyInput = page.getByTestId("label-filter-key-input");
    await keyInput.waitFor({ state: "visible" });
    await keyInput.fill("team");
    await page.getByTestId("label-filter-key-use-typed").click();
    const valueInput = page.getByTestId("label-filter-value-input");
    await valueInput.waitFor({ state: "visible" });
    await valueInput.fill("ops");
    await page.getByTestId("label-filter-value-use-typed").click();

    await page.keyboard.press("Escape");

    await expect(page.getByTestId("label-chips")).toContainText("env: prod");
    await expect(page.getByTestId("label-chips")).toContainText("team: ops");
    // serializeLabelsParam sorts keys alphabetically: env before team.
    await expect.poll(() => new URL(page.url()).searchParams.get("labels")).toBe(
      "env:prod,team:ops",
    );
  });

  test("removing a chip updates the URL", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await gotoChecks(page);

    await addFilter(page, "env", "prod");
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("label-chips")).toContainText("env: prod");

    await page.getByTestId("label-chip-remove-env").click();
    await expect(page.getByTestId("label-chips")).toHaveCount(0);
    await expect.poll(() => new URL(page.url()).searchParams.get("labels")).toBeNull();
  });

  test("the trigger shows a count badge once a label is picked", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await gotoChecks(page);

    const trigger = page.getByTestId("label-filter-trigger");
    // Inactive: dashed "Labels" with no badge (negative control).
    await expect(trigger).toHaveText("Labels");
    await expect(trigger).toHaveAttribute("data-active", "false");

    await addFilter(page, "env", "prod");
    await page.keyboard.press("Escape");
    await expect(trigger).toHaveAttribute("data-active", "true");
    await expect(trigger).toContainText("Labels");
    await expect(trigger).toContainText("1");
  });

  test("reset clears labels and removes chips", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await gotoChecks(page);

    await addFilter(page, "env", "prod");
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("label-chips")).toContainText("env: prod");

    await page.getByTestId("reset-filters").click();
    await expect(page.getByTestId("label-chips")).toHaveCount(0);
    await expect.poll(() => new URL(page.url()).searchParams.get("labels")).toBeNull();
  });

  test("deep-linking ?labels renders the chip on load", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await gotoChecks(page);

    // Navigate directly with the labels param set.
    const target = new URL(page.url());
    target.searchParams.set("labels", "env:prod");
    await page.goto(target.toString());

    await expect(page.getByTestId("label-chips")).toContainText("env: prod");
    await expect(page.getByTestId("reset-filters")).toBeVisible();
    // The old labels-only button is gone.
    await expect(page.getByTestId("clear-label-filters")).toHaveCount(0);
  });

  test("counts are scoped to the current selection, not the whole org", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const stamp = uniqueStamp();
    const teamKey = `tm${stamp}`;
    const envValue = `prod${stamp}`;

    // Three checks carry the team label "core"; only two are in the env
    // selection. The org-wide count is 3, the in-selection count must be 2.
    const fixtures = [
      { env: envValue, team: "core" },
      { env: envValue, team: "core" },
      { env: `other${stamp}`, team: "core" },
    ];
    for (const [i, labels] of fixtures.entries()) {
      const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
        headers: { Authorization: `Bearer ${token}` },
        data: {
          name: `Scoped ${stamp} ${i}`,
          type: "heartbeat",
          config: { token: `e2e-scoped-${stamp}-${i}` },
          period: "01:00:00",
          labels: { env: labels.env, [teamKey]: labels.team },
        },
      });
      expect(resp.status()).toBe(201);
    }

    await gotoChecks(page);
    const target = new URL(page.url());
    target.searchParams.set("labels", `env:${envValue}`);
    await page.goto(target.toString());
    await expect(page.getByTestId("label-chips")).toContainText(`env: ${envValue}`);

    await page.getByTestId("label-filter-trigger").click();
    await page.getByTestId("label-filter-key-input").fill(teamKey);
    await page.getByTestId(`label-filter-key-${teamKey}`).click();

    await expect(page.getByTestId("label-filter-value-count-core")).toHaveText("2");
  });
});
