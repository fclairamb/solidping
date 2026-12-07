import { test, expect, API_BASE } from "./fixtures";
import type { Locator, Page } from "@playwright/test";

// Coverage for spec 2026-12-06-02 (issue #1273): an aggregated component can
// be built from labels or from a hand-picked list of checks, not only from a
// check group.
//
// Through the editor UI: create a Labels aggregate and a Checks aggregate, see
// the member count each one resolves to, then switch the Labels one to a check
// group and back. The public payload must carry one row per aggregate, with
// neither checkUid, checkGroupUid nor the selector.
//
// The selector validation matrix, the reconciler and the roll-up are pinned
// without a browser: server/internal/handlers/statuspages/aggregate_test.go.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

async function api(
  page: Page,
  token: string,
  path: string,
  data: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const resp = await page.request.post(`${API_BASE}${path}`, {
    headers: { Authorization: `Bearer ${token}` },
    data,
  });
  expect(resp.status(), `POST ${path} -> ${await resp.text()}`).toBeLessThan(300);
  return resp.json();
}

function resourceRow(page: Page, name: string): Locator {
  return page
    .getByTestId("resource-row")
    .filter({ has: page.locator(`[data-resource-name="${name}"]`) });
}

async function addLabel(page: Page, key: string, value: string) {
  await page.getByTestId("label-key-input").fill(key);
  await page.getByTestId("label-value-input").fill(value);
  await page.getByTestId("label-value-input").press("Enter");
  await expect(page.getByTestId("label-chips")).toContainText(`${key}: ${value}`);
}

test.describe("Status page aggregated components", () => {
  test("labels and hand-picked aggregates, switched to a group and back", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const suffix = Date.now().toString().slice(-9);
    const tier = `agg-${suffix}`;

    const makeCheck = (name: string, extra: Record<string, unknown> = {}) =>
      api(page, token, "/api/v1/orgs/test/checks", {
        type: "http",
        name,
        config: { url: `https://example.com/${name}` },
        period: "00:05:00",
        ...extra,
      });

    // Two checks carry the label, a third one is only reachable by hand.
    const labelled = [
      await makeCheck(`e2e-agg-a-${suffix}`, { labels: { tier } }),
      await makeCheck(`e2e-agg-b-${suffix}`, { labels: { tier } }),
    ];
    const loose = await makeCheck(`e2e-agg-c-${suffix}`);

    const groupSlug = `e2e-agg-grp-${suffix}`;
    const group = await api(page, token, "/api/v1/orgs/test/check-groups", {
      name: `E2E Agg Group ${suffix}`,
      slug: groupSlug,
    });
    await makeCheck(`e2e-agg-g-${suffix}`, { checkGroupUid: group.uid });

    const pageSlug = `e2e-agg-page-${suffix}`.slice(0, 40);
    const statusPage = await api(page, token, "/api/v1/orgs/test/status-pages", {
      name: `E2E Aggregate Page ${suffix}`,
      slug: pageSlug,
      visibility: "public",
      autoPublish: false,
    });
    await api(
      page,
      token,
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections`,
      { name: "Core", slug: "core" },
    );

    await page.goto(`orgs/test/status-pages/${statusPage.uid}`);

    // --- A Labels aggregate ---
    const labelsName = `Labelled services ${suffix}`;
    await page.getByRole("button", { name: "Add Component" }).last().click();
    await page.getByTestId("resource-kind-aggregate").click();
    await page.getByTestId("resource-aggregate-source-labels").click();
    // A rule alone is not enough: the public name is required.
    await addLabel(page, "tier", tier);
    await expect(page.getByTestId("resource-add-submit")).toBeDisabled();
    await page.getByTestId("resource-aggregate-public-name").fill(labelsName);
    await page.getByTestId("resource-add-submit").click();

    const labelsRow = resourceRow(page, labelsName);
    await expect(labelsRow).toHaveCount(1);
    await expect(labelsRow.getByTestId("resource-row-aggregate-badge")).toBeVisible();
    await expect(labelsRow.getByTestId("resource-member-count")).toHaveAttribute(
      "data-member-count",
      "2",
    );

    // --- A hand-picked Checks aggregate ---
    const checksName = `Hand-picked services ${suffix}`;
    await page.getByRole("button", { name: "Add Component" }).last().click();
    await page.getByTestId("resource-kind-aggregate").click();
    await page.getByTestId("resource-aggregate-source-checks").click();
    const picker = page.getByTestId("resource-aggregate-checks");
    await picker.getByRole("button").first().click();
    await page.getByTestId(`resource-aggregate-checks-option-${labelled[0].uid}`).click();
    await page.getByTestId(`resource-aggregate-checks-option-${loose.uid}`).click();
    await page.keyboard.press("Escape");
    await page.getByTestId("resource-aggregate-public-name").fill(checksName);
    await page.getByTestId("resource-add-submit").click();

    const checksRow = resourceRow(page, checksName);
    await expect(checksRow).toHaveCount(1);
    await expect(checksRow.getByTestId("resource-member-count")).toHaveAttribute(
      "data-member-count",
      "2",
    );

    // --- Switch the Labels aggregate to a check group ---
    await labelsRow.getByTestId("resource-edit-target").click();
    await page.getByTestId("resource-kind-aggregate").click();
    await page.getByTestId("resource-aggregate-source-group").click();
    await page.getByTestId("resource-group-select").click();
    await page.getByTestId(`check-group-picker-option-${groupSlug}`).click();
    await page.getByTestId("resource-edit-submit").click();

    await expect(labelsRow.getByTestId("resource-row-group-badge")).toBeVisible();
    await expect(labelsRow.getByTestId("resource-row-aggregate-badge")).toHaveCount(0);

    // --- And back to labels ---
    await labelsRow.getByTestId("resource-edit-target").click();
    await page.getByTestId("resource-kind-aggregate").click();
    await page.getByTestId("resource-aggregate-source-labels").click();
    await addLabel(page, "tier", tier);
    await expect(page.getByTestId("resource-aggregate-public-name")).toHaveValue(labelsName);
    await page.getByTestId("resource-edit-submit").click();

    await expect(labelsRow.getByTestId("resource-row-aggregate-badge")).toBeVisible();
    await expect(labelsRow.getByTestId("resource-row-group-badge")).toHaveCount(0);
    await expect(labelsRow.getByTestId("resource-member-count")).toHaveAttribute(
      "data-member-count",
      "2",
    );

    // --- The public payload: one row per aggregate, no rule, no member ---
    const publicResp = await page.request.get(
      `${API_BASE}/api/v1/status-pages/test/${pageSlug}`,
    );
    expect(publicResp.status()).toBe(200);
    const publicBody = await publicResp.text();
    const core = (JSON.parse(publicBody).sections ?? []).find(
      (section: { slug?: string }) => section.slug === "core",
    );
    const resources: Record<string, unknown>[] = core?.resources ?? [];
    expect(resources.map((r) => r.publicName).sort()).toEqual(
      [checksName, labelsName].sort(),
    );
    for (const resource of resources) {
      expect(resource.checkUid).toBeUndefined();
      expect(resource.checkGroupUid).toBeUndefined();
      expect(resource.selector).toBeUndefined();
    }
    expect(publicBody).not.toContain(tier);
    expect(publicBody).not.toContain(`e2e-agg-a-${suffix}`);
  });
});
