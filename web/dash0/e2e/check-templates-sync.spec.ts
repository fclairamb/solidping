import { test, expect, API_BASE, type Page } from "./fixtures";

// Keep checks in sync with their template (spec 2026-12-17-31): edit a
// template, see "1 behind", run the update from the plan, see "up to date";
// the linked check that set its own URL keeps it. Then detach it.

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

test.describe("Check templates: linked checks", () => {
  test("update a linked check from its template, then detach it", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const stamp = Date.now();
    const templateSlug = `tsync-${stamp}`;
    const templateUrl = `https://example.com/template-${stamp}`;
    const ownUrl = `https://example.com/own-${stamp}`;
    const createdUids: string[] = [];

    try {
      const sourceResp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
        headers,
        data: {
          type: "http",
          name: `Sync source ${stamp}`,
          slug: `tsync-source-${stamp}`,
          config: { url: templateUrl, method: "GET" },
          period: "00:05:00",
        },
      });
      expect(sourceResp.status()).toBe(201);
      const source: { uid: string } = await sourceResp.json();
      createdUids.push(source.uid);

      const templateResp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks/${source.uid}/template`, {
        headers,
        data: { name: `Sync template ${stamp}`, slug: templateSlug },
      });
      expect(templateResp.status()).toBe(201);
      const template: { uid: string } = await templateResp.json();
      createdUids.push(template.uid);

      // A linked check that sets its own URL.
      const linkedResp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks/from-template`, {
        headers,
        data: {
          template: `test/${templateSlug}`,
          name: `Linked ${stamp}`,
          slug: `tsync-linked-${stamp}`,
          config: { url: ownUrl },
        },
      });
      expect(linkedResp.status()).toBe(201);
      const linked: { uid: string } = await linkedResp.json();
      createdUids.push(linked.uid);

      // Up to date at first.
      await page.goto(`orgs/test/checks/${template.uid}`);
      await expect(page.getByTestId("template-linked-summary")).toHaveText("1 linked, 0 behind", { timeout: 10000 });
      const item = page.getByTestId(`template-linked-item-tsync-linked-${stamp}`);
      await expect(item.getByTestId("template-link-state-upToDate")).toBeVisible();

      // Edit the template: the linked check is behind.
      const patchResp = await page.request.patch(`${API_BASE}/api/v1/orgs/test/checks/${template.uid}`, {
        headers,
        data: { config: { url: templateUrl, method: "HEAD" } },
      });
      expect(patchResp.status()).toBe(200);

      await page.reload();
      await expect(page.getByTestId("template-linked-summary")).toHaveText("1 linked, 1 behind", { timeout: 10000 });
      await expect(item.getByTestId("template-link-state-behind")).toBeVisible();

      // The plan: one check to update, its method changes, its URL does not.
      await page.getByTestId("template-update-linked").click();
      await page.waitForURL(/\/update-linked$/);
      const planItem = page.getByTestId(`update-linked-item-tsync-linked-${stamp}`);
      await expect(planItem.getByTestId("update-linked-item-action-update")).toBeVisible({ timeout: 10000 });
      await planItem.getByTestId("update-linked-item-toggle").click();
      const details = planItem.getByTestId("update-linked-item-details");
      await expect(details).toContainText("config.method");
      await expect(details).not.toContainText("config.url");

      await page.getByTestId("update-linked-apply").click();
      await expect(planItem.getByTestId("update-linked-item-action-updated")).toBeVisible({ timeout: 10000 });

      // Back on the template: up to date.
      await page.getByTestId("update-linked-back").click();
      await expect(page.getByTestId("template-linked-summary")).toHaveText("1 linked, 0 behind", { timeout: 10000 });
      await expect(item.getByTestId("template-link-state-upToDate")).toBeVisible();

      // The check took the template's method and kept its own URL.
      const checkResp = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks/${linked.uid}`, { headers });
      const updated: { config: { url: string; method: string } } = await checkResp.json();
      expect(updated.config.url).toBe(ownUrl);
      expect(updated.config.method).toBe("HEAD");

      // Its edit form says which fields the template owns.
      await page.goto(`orgs/test/checks/${linked.uid}/edit`);
      await expect(page.getByTestId("check-form-template-owned-note")).toContainText(`test/${templateSlug}`, {
        timeout: 10000,
      });

      // The linked check's page: its state, then detach.
      await page.goto(`orgs/test/checks/${linked.uid}`);
      const sourceNote = page.getByTestId("check-template-source");
      await expect(sourceNote).toContainText(`test/${templateSlug}`, { timeout: 10000 });
      await expect(sourceNote.getByTestId("template-link-state-upToDate")).toBeVisible();
      await sourceNote.getByTestId("check-template-detach").click();
      await expect(page.getByTestId("check-template-detach-dialog")).toBeVisible();
      await page.getByTestId("check-template-detach-confirm").click();
      await expect(sourceNote.getByTestId("check-template-detach")).toHaveCount(0, { timeout: 10000 });
      await expect(sourceNote).toContainText(`test/${templateSlug}`);

      // Detached: the template has no linked check left.
      await page.goto(`orgs/test/checks/${template.uid}`);
      await expect(page.getByTestId("template-linked-empty")).toBeVisible({ timeout: 10000 });
    } finally {
      for (const uid of createdUids.reverse()) {
        await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, { headers });
      }
    }
  });
});
