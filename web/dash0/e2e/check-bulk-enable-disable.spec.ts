import {
  test,
  expect,
  API_BASE,
  createHeartbeatCheck,
  getAuthToken,
  stubSavedPreferences,
  type HeartbeatCheck,
  type Page,
} from "./fixtures";

// Issue 1750: disable and enable the selected checks from the selection bar.

const headers = (token: string) => ({ Authorization: `Bearer ${token}` });
// English whatever language the shared test account has saved.
const english = (page: Page) => stubSavedPreferences(page, () => ({ locale: "en" }));
const row = (page: Page, uid: string) => page.locator(`[data-testid="check-row"][data-check-uid="${uid}"]`);

async function createCheck(page: Page, token: string, name: string, enabled: boolean): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: headers(token),
    data: {
      name,
      type: "http",
      config: { url: "https://example.com/bulk-enabled" },
      regions: ["default"],
      enabled,
    },
  });
  expect(resp.ok()).toBeTruthy();
  return ((await resp.json()) as { uid: string }).uid;
}

async function isEnabled(page: Page, token: string, uid: string): Promise<boolean> {
  const resp = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers: headers(token) });
  return ((await resp.json()) as { enabled: boolean }).enabled;
}

async function incidentsOf(page: Page, token: string, uid: string) {
  const resp = await page.request.get(`${API_BASE}/api/v1/orgs/test/incidents?checkUid=${uid}`, {
    headers: headers(token),
  });
  return ((await resp.json()) as { data: { state: string; resolutionType?: string }[] }).data;
}

/** Reports `down` until the check has an open incident. */
async function openIncident(page: Page, token: string, check: HeartbeatCheck) {
  await expect
    .poll(
      async () => {
        await page.request.get(
          `${API_BASE}/api/v1/heartbeat/test/${check.uid}?token=${check.hbToken}&status=down`,
        );
        return (await incidentsOf(page, token, check.uid)).map((incident) => incident.state);
      },
      { timeout: 30_000 },
    )
    .toEqual(["active"]);
}

async function cleanup(page: Page, token: string, uids: string[]) {
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: headers(token),
    data: { checkUids: uids },
  });
}

test.describe("Bulk disable and enable", () => {
  test("shows only the buttons that change something, disables then enables", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const marker = `BulkOnOff${Date.now()}`;
    const on = await createCheck(page, token, `${marker} 00`, true);
    const off = await createCheck(page, token, `${marker} 01`, false);

    const disable = page.getByTestId("checks-bulk-disable-button");
    const enable = page.getByTestId("checks-bulk-enable-button");

    try {
      await english(page);
      await page.goto(`orgs/test/checks?q=${marker}`);
      await expect(page.getByTestId("check-row")).toHaveCount(2);

      await row(page, on).getByTestId("check-row-checkbox").click();
      await expect(disable).toBeVisible();
      await expect(enable).toBeHidden();

      await row(page, off).getByTestId("check-row-checkbox").click();
      await expect(disable).toBeVisible();
      await expect(enable).toBeVisible();

      await row(page, on).getByTestId("check-row-checkbox").click();
      await expect(enable).toBeVisible();
      await expect(disable).toBeHidden();

      // Mixed selection: only the enabled one is concerned.
      await row(page, on).getByTestId("check-row-checkbox").click();
      await disable.click();
      await expect(page.getByTestId("checks-bulk-disable-summary")).toHaveText(
        "1 check will be disabled. 1 is already disabled.",
      );
      await expect(page.getByTestId("checks-bulk-disable-incidents")).toBeHidden();
      await page.getByTestId("checks-bulk-disable-confirm").click();
      await expect(page.getByTestId("checks-bulk-disable-dialog")).toBeHidden();
      await expect(page.getByTestId("checks-bulk-bar")).toBeHidden();
      await expect.poll(() => isEnabled(page, token, on)).toBe(false);

      // The same two, now both disabled, turned back on. The list has to have
      // reloaded for the bar to know the first one changed.
      await page.getByTestId("checks-select-all").click();
      await expect(page.getByTestId("checks-bulk-bar")).toContainText("2 selected");
      await expect(disable).toBeHidden();
      await enable.click();
      await expect(page.getByTestId("checks-bulk-enable-summary")).toHaveText("2 checks will be enabled.");
      await page.getByTestId("checks-bulk-enable-confirm").click();
      await expect(page.getByTestId("checks-bulk-enable-dialog")).toBeHidden();
      await expect.poll(() => isEnabled(page, token, on)).toBe(true);
      await expect.poll(() => isEnabled(page, token, off)).toBe(true);
    } finally {
      await cleanup(page, token, [on, off]);
    }
  });

  test("offers to resolve the open incidents of the checks it disables", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const marker = `BulkInc${Date.now()}`;
    const down = await createHeartbeatCheck(page, token, `${marker} 00`);
    const other = await createCheck(page, token, `${marker} 01`, true);

    try {
      await openIncident(page, token, down);
      await english(page);
      await page.goto(`orgs/test/checks?q=${marker}`);
      await expect(page.getByTestId("check-row")).toHaveCount(2);

      await page.getByTestId("checks-select-all").click();
      await page.getByTestId("checks-bulk-disable-button").click();
      await expect(page.getByTestId("checks-bulk-disable-incidents")).toContainText("1 incident is open");
      await expect(page.getByTestId("checks-bulk-disable-resolve-checkbox")).toBeChecked();
      await page.getByTestId("checks-bulk-disable-confirm").click();
      await expect(page.getByTestId("checks-bulk-disable-dialog")).toBeHidden();

      await expect.poll(() => isEnabled(page, token, down.uid)).toBe(false);
      await expect.poll(() => isEnabled(page, token, other)).toBe(false);
      const incidents = await incidentsOf(page, token, down.uid);
      expect(incidents.map((incident) => [incident.state, incident.resolutionType])).toEqual([
        ["resolved", "check_disabled"],
      ]);
    } finally {
      await cleanup(page, token, [down.uid, other]);
    }
  });
});
