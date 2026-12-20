import {
  test,
  expect,
  API_BASE,
  getAuthToken,
  createHeartbeatCheck,
  uniqueStamp,
} from "./fixtures";

// Knowledge, phase 1 (spec 2026-12-11-11): an operator writes the context of
// a check group, then opens a check of that group and finds the group's
// context in "What the agent sees", the text an agent receives on handoff.
test.describe("Knowledge", () => {
  test("a group context shows in the check's agent view", async ({ authenticatedPage: page }) => {
    const token = await getAuthToken(page);
    const stamp = uniqueStamp();
    const groupResp = await page.request.post(
      `${API_BASE}/api/v1/orgs/test/check-groups`,
      {
        headers: { Authorization: `Bearer ${token}` },
        data: { name: `Knowledge ${stamp}` },
      },
    );
    expect(groupResp.status()).toBe(201);
    const group = await groupResp.json();
    const check = await createHeartbeatCheck(
      page,
      token,
      `knowledge-${stamp}`,
      group.uid,
      "01:00:00",
    );

    await test.step("write the group context", async () => {
      // Knowledge is a tab of the group page, visible without a menu.
      await page.goto(`orgs/test/check-groups/${group.uid}/edit`);
      await expect(page.getByTestId("group-tab-details")).toHaveAttribute("aria-selected", "true");
      await page.getByTestId("group-tab-knowledge").click();
      await expect(page).toHaveURL(new RegExp(`check-groups/${group.uid}/knowledge`));
      await expect(page.getByTestId("group-tab-knowledge")).toHaveAttribute("aria-selected", "true");
      await expect(page.getByTestId("knowledge-panel")).toBeVisible();
      await page.getByTestId("knowledge-field-owner").fill("team-core");
      await page
        .getByTestId("knowledge-context-body")
        .fill(`Restart the core workers first ${stamp}`);
      await page.getByTestId("knowledge-context-save").click();
      await expect(page.getByTestId("knowledge-history-button")).toBeVisible();
    });

    await test.step("a pasted token is refused with its line", async () => {
      await page
        .getByTestId("knowledge-context-body")
        .fill("line one\nkey ghp_abcdefghijklmnopqrstuvwxyz0123456789");
      await page.getByTestId("knowledge-context-save").click();
      await expect(page.locator("[data-sonner-toaster]")).toContainText(/line 2/);
    });

    await test.step("the check's agent view carries it", async () => {
      // Knowledge is a tab of the check page, next to its overview.
      await page.goto(`orgs/test/checks/${check.uid}`);
      await expect(page.getByTestId("check-tab-overview")).toHaveAttribute("aria-selected", "true");
      await page.getByTestId("check-tab-knowledge").click();
      await expect(page).toHaveURL(new RegExp(`checks/${check.uid}/knowledge`));
      const view = page.getByTestId("knowledge-agent-markdown");
      await expect(view).toContainText(`Restart the core workers first ${stamp}`);
      await expect(view).toContainText("team-core");
      await expect(page.getByTestId("knowledge-agent-bytes")).toBeVisible();
    });
  });
});
