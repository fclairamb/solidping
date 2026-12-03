/**
 * Playwright E2E: per-component impacts on a status page incident
 * (spec 2026-12-03-03).
 *
 * An operator declares a hand-written incident on two components with
 * different impacts from the "Declare incident" page, then changes one of
 * them in an update. The publication page lists both components and the
 * timeline shows the change.
 */
import {
  API_BASE,
  DASH_BASE,
  createHeartbeatCheck,
  expect,
  getAuthToken,
  test,
  uniqueStamp,
  type Page,
} from "./fixtures";

async function post<T>(
  page: Page,
  token: string,
  path: string,
  data: unknown,
): Promise<T> {
  const resp = await page.request.post(`${API_BASE}${path}`, {
    headers: { Authorization: `Bearer ${token}` },
    data,
  });
  expect(resp.ok(), `${path}: ${resp.status()}`).toBe(true);
  return (await resp.json()) as T;
}

/** Adds a component in a component-impact editor and sets its level. */
async function addComponent(
  page: Page,
  prefix: string,
  name: string,
  resourceUid: string,
  impactLabel: string,
): Promise<void> {
  await page.getByTestId(`${prefix}-add`).click();
  await page.getByRole("option", { name, exact: true }).click();
  const row = page.locator(
    `[data-testid="${prefix}-row"][data-resource-uid="${resourceUid}"]`,
  );
  await row.getByTestId(`${prefix}-impact`).click();
  await page.getByRole("option", { name: impactLabel, exact: true }).click();
}

test.describe("Status page incident component impacts", () => {
  test("declare an incident on two components, then change one in an update", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const stamp = uniqueStamp();

    const statusPage = await post<{ uid: string }>(
      page,
      token,
      "/api/v1/orgs/test/status-pages",
      { name: `Impacts ${stamp}`, slug: `impacts-${stamp}`, autoPublish: false },
    );
    const section = await post<{ uid: string }>(
      page,
      token,
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections`,
      { name: "Services", slug: `services-${stamp}` },
    );

    const apiName = `API ${stamp}`;
    const webName = `Website ${stamp}`;
    const uids: Record<string, string> = {};
    for (const name of [apiName, webName]) {
      const check = await createHeartbeatCheck(
        page,
        token,
        `impact-${name}`,
        undefined,
        "01:00:00",
      );
      const resource = await post<{ uid: string }>(
        page,
        token,
        `/api/v1/orgs/test/status-pages/${statusPage.uid}/sections/${section.uid}/resources`,
        { checkUid: check.uid, publicName: name },
      );
      uids[name] = resource.uid;
    }
    const component = (name: string) =>
      page.locator(
        `[data-testid="publication-component"][data-resource-uid="${uids[name]}"]`,
      );

    // Entry point: the status page's "Declare incident" button.
    await page.goto(`${DASH_BASE}/orgs/test/status-pages/${statusPage.uid}`);
    await page.getByTestId("status-page-declare-incident").click();
    await expect(page).toHaveURL(/\/incidents\/new$/);

    await page.getByTestId("new-publication-title").fill(`Errors ${stamp}`);
    await page.getByTestId("new-publication-body").fill("We are investigating.");
    await addComponent(
      page,
      "new-publication-component",
      apiName,
      uids[apiName],
      "Major outage",
    );
    await addComponent(
      page,
      "new-publication-component",
      webName,
      uids[webName],
      "Degraded performance",
    );
    await page.getByTestId("new-publication-submit").click();

    // Lands on the publication page, which lists both components.
    await expect(page).toHaveURL(/\/incidents\/[0-9a-f-]{36}$/);
    const components = page.getByTestId("publication-component");
    await expect(components).toHaveCount(2);
    await expect(component(apiName)).toHaveAttribute(
      "data-impact",
      "major_outage",
    );
    await expect(component(webName)).toHaveAttribute(
      "data-impact",
      "degraded_performance",
    );
    await expect(
      page.getByTestId("publication-component-set-by").first(),
    ).not.toContainText("automation");

    // An update that only changes the API's impact, with a preview.
    await addComponent(
      page,
      "publication-update-component",
      apiName,
      uids[apiName],
      "Partial outage",
    );
    const preview = page.getByTestId("publication-update-preview");
    await expect(preview).toBeVisible();
    await expect(preview.getByTestId("component-change")).toHaveAttribute(
      "data-impact-from",
      "major_outage",
    );
    await page.getByTestId("publication-update-submit").click();

    await expect(component(apiName)).toHaveAttribute(
      "data-impact",
      "partial_outage",
    );
    // Timeline: the first entry opened both, the second moved the API.
    const changes = page
      .getByTestId("publication-timeline")
      .getByTestId("component-change");
    await expect(changes).toHaveCount(3);
    await expect(
      changes.and(page.locator('[data-impact-from="major_outage"]')),
    ).toHaveAttribute("data-impact-to", "partial_outage");
  });
});
