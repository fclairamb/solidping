/**
 * Playwright E2E: the "Communicate" block of the incident page
 * (spec 2026-12-17-02, issue #1512).
 *
 * A declared incident is published on a status page. The block shows the
 * three states, posting an update lands in the publication thread (not as a
 * standalone update), and resolving the incident with the checkbox on also
 * resolves the publication.
 */
import {
  API_BASE,
  DASH_BASE,
  expect,
  getAuthToken,
  test,
  uniqueStamp,
  type Page,
} from "./fixtures";

async function api<T>(
  page: Page,
  token: string,
  method: "get" | "post",
  path: string,
  data?: unknown,
): Promise<T> {
  const resp = await page.request[method](`${API_BASE}${path}`, {
    headers: { Authorization: `Bearer ${token}` },
    data,
  });
  expect(resp.ok(), `${path}: ${resp.status()}`).toBe(true);
  return (await resp.json()) as T;
}

test.describe("Incident page Communicate block", () => {
  test("shows the three states, posts into the thread, resolves both", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const stamp = uniqueStamp().toLowerCase();

    const statusPage = await api<{ uid: string }>(
      page,
      token,
      "post",
      "/api/v1/orgs/test/status-pages",
      { name: `Comm ${stamp}`, slug: `comm-${stamp}`, autoPublish: false },
    );
    const incident = await api<{ uid: string }>(
      page,
      token,
      "post",
      "/api/v1/orgs/test/incidents",
      { title: `E2E communicate ${stamp}` },
    );

    await page.goto(`${DASH_BASE}/orgs/test/incidents/${incident.uid}`);
    const block = page.getByTestId("incident-communicate");
    await expect(block).toBeVisible();
    await expect(page.getByTestId("communicate-check-badge")).toBeVisible();
    await expect(page.getByTestId("communicate-incident-badge")).toHaveAttribute(
      "data-state",
      "active",
    );
    await expect(page.getByTestId("communicate-page-badge")).toHaveAttribute(
      "data-state",
      "not_published",
    );
    await expect(page.getByTestId("communicate-next-action")).toHaveAttribute(
      "data-action",
      "publish",
    );
    await expect(page.getByTestId("communicate-post-update")).toBeDisabled();
    await expect(page.getByTestId("communicate-docs-link")).toHaveAttribute(
      "href",
      "https://docs.solidping.io/features/incidents#communicate",
    );

    // Publish through the panel inside the block.
    await page.getByTestId("incident-publish-page-select").click();
    await page.getByRole("option", { name: `Comm ${stamp}` }).click();
    await page.getByTestId("incident-publish-button").click();
    await expect(page.getByTestId("communicate-page-badge")).toHaveAttribute(
      "data-state",
      /investigating|identified|monitoring/,
    );
    await expect(page.getByTestId("communicate-next-action")).toHaveAttribute(
      "data-action",
      "postUpdate",
    );
    await expect(page.getByTestId("communicate-refresh-note")).toContainText(
      /refreshes every \d+ s|does not refresh/,
    );

    // Post an update: it lands in the publication thread, not standalone.
    const body = `Thread update ${stamp}`;
    await page.getByTestId("communicate-post-update").click();
    await page.getByTestId("communicate-body").fill(body);
    await page.getByTestId("communicate-submit").click();
    await expect(page.getByTestId("communicate-dialog")).toBeHidden();

    const pubs = await api<{ data: { uid: string; updates?: { bodyMarkdown: string }[] }[] }>(
      page,
      token,
      "get",
      `/api/v1/orgs/test/incidents/${incident.uid}/publications`,
    );
    const publication = pubs.data[0];
    const detail = await api<{ updates?: { bodyMarkdown: string }[] }>(
      page,
      token,
      "get",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/incidents/${publication.uid}`,
    );
    expect(detail.updates?.some((u) => u.bodyMarkdown === body)).toBe(true);
    await expect(page.getByTestId("communicate-standalone")).toHaveCount(0);

    // Resolve with the checkbox on (default): both resolve.
    await page.getByTestId("incident-resolve-button").click();
    await expect(page.getByTestId("resolve-incident-dialog")).toBeVisible();
    await expect(page.getByTestId("resolve-also-publication")).toBeChecked();
    await page.getByTestId("resolve-incident-confirm").click();
    await expect(page.getByTestId("communicate-incident-badge")).toHaveAttribute(
      "data-state",
      "resolved",
    );
    await expect(page.getByTestId("communicate-page-badge")).toHaveAttribute(
      "data-state",
      "resolved",
    );
    await expect(page.getByTestId("communicate-next-action")).toHaveAttribute(
      "data-action",
      "none",
    );
  });

  test("unchecked keeps the publication open, one click resolves it", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const stamp = uniqueStamp().toLowerCase();

    const statusPage = await api<{ uid: string }>(
      page,
      token,
      "post",
      "/api/v1/orgs/test/status-pages",
      { name: `Keep ${stamp}`, slug: `keep-${stamp}`, autoPublish: false },
    );
    const incident = await api<{ uid: string }>(
      page,
      token,
      "post",
      "/api/v1/orgs/test/incidents",
      { title: `E2E keep ${stamp}` },
    );
    await api(
      page,
      token,
      "post",
      `/api/v1/orgs/test/incidents/${incident.uid}/publications`,
      { statusPageUid: statusPage.uid },
    );

    await page.goto(`${DASH_BASE}/orgs/test/incidents/${incident.uid}`);
    await page.getByTestId("incident-resolve-button").click();
    await page.getByTestId("resolve-also-publication").click();
    await page.getByTestId("resolve-incident-confirm").click();
    await expect(page.getByTestId("communicate-incident-badge")).toHaveAttribute(
      "data-state",
      "resolved",
    );
    await expect(page.getByTestId("communicate-page-badge")).not.toHaveAttribute(
      "data-state",
      "resolved",
    );
    await expect(page.getByTestId("communicate-next-action")).toHaveAttribute(
      "data-action",
      "resolvePublication",
    );

    // One click closes it, with the standard message.
    await page.getByTestId("resolve-publication-button").click();
    await expect(page.getByTestId("communicate-page-badge")).toHaveAttribute(
      "data-state",
      "resolved",
    );
    await expect(page.getByTestId("resolve-publication-button")).toHaveCount(0);

    const pubs = await api<{ data: { uid: string }[] }>(
      page,
      token,
      "get",
      `/api/v1/orgs/test/incidents/${incident.uid}/publications`,
    );
    const detail = await api<{ updates?: { kind: string; bodyMarkdown: string }[] }>(
      page,
      token,
      "get",
      `/api/v1/orgs/test/status-pages/${statusPage.uid}/incidents/${pubs.data[0].uid}`,
    );
    expect(
      detail.updates?.filter((u) => u.kind === "resolved").map((u) => u.bodyMarkdown),
    ).toEqual(["This incident is resolved."]);
  });

  test("publication page offers to resolve the incident", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const stamp = uniqueStamp().toLowerCase();

    const statusPage = await api<{ uid: string }>(
      page,
      token,
      "post",
      "/api/v1/orgs/test/status-pages",
      { name: `Back ${stamp}`, slug: `back-${stamp}`, autoPublish: false },
    );
    const incident = await api<{ uid: string }>(
      page,
      token,
      "post",
      "/api/v1/orgs/test/incidents",
      { title: `E2E back ${stamp}` },
    );
    const publication = await api<{ uid: string }>(
      page,
      token,
      "post",
      `/api/v1/orgs/test/incidents/${incident.uid}/publications`,
      { statusPageUid: statusPage.uid },
    );

    await page.goto(
      `${DASH_BASE}/orgs/test/status-pages/${statusPage.uid}/incidents/${publication.uid}`,
    );
    // Not offered while the update is not a resolution.
    await expect(page.getByTestId("publication-also-resolve-incident")).toHaveCount(0);
    await page.getByTestId("publication-update-kind").click();
    await page.getByRole("option", { name: "Resolved", exact: true }).click();
    // No check behind a declared incident: off by default.
    await expect(
      page.getByTestId("publication-also-resolve-incident-checkbox"),
    ).not.toBeChecked();
    await page.getByTestId("publication-also-resolve-incident-checkbox").click();
    await page.getByTestId("publication-update-body").fill(`Fixed ${stamp}`);
    await page.getByTestId("publication-update-submit").click();

    await expect(async () => {
      const detail = await api<{ state: string }>(
        page,
        token,
        "get",
        `/api/v1/orgs/test/incidents/${incident.uid}`,
      );
      expect(detail.state).toBe("resolved");
    }).toPass();
  });
});
