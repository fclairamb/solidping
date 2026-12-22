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
      await page.getByTestId("knowledge-property-add").click();
      await page.getByTestId("knowledge-property-option-owner").click();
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

  // The context's properties are optional: only the set ones show, the menu
  // adds the others, and removing one clears it once saved.
  test("context properties are added and removed one at a time", async ({ authenticatedPage: page }) => {
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };
    const stamp = uniqueStamp();
    const check = await createHeartbeatCheck(page, token, `properties-${stamp}`, undefined, "01:00:00");
    const storedFields = async () => {
      const resp = await page.request.get(
        `${API_BASE}/api/v1/orgs/test/knowledge?scopeType=check&scopeUid=${check.uid}`,
        { headers },
      );
      expect(resp.status()).toBe(200);
      const list = await resp.json();
      return list.data.find((entry: { kind: string }) => entry.kind === "context")?.fields ?? {};
    };
    const add = page.getByTestId("knowledge-property-add");
    const owner = page.getByTestId("knowledge-field-owner");
    const criticality = page.getByTestId("knowledge-field-criticality");

    await test.step("add properties with the keyboard", async () => {
      await page.goto(`orgs/test/checks/${check.uid}/knowledge`);
      await expect(add).toBeVisible();
      await expect(owner).toHaveCount(0);
      await expect(criticality).toHaveCount(0);

      await add.focus();
      await page.keyboard.press("Enter");
      await expect(page.getByTestId("knowledge-property-option-owner")).toBeFocused();
      await page.keyboard.press("Enter");
      await expect(owner).toBeFocused();
      await page.keyboard.type("team-core");

      await add.focus();
      await page.keyboard.press("Enter");
      // Owner is set: the menu offers only the three others.
      await expect(page.getByTestId("knowledge-property-menu").getByRole("menuitem")).toHaveCount(3);
      await expect(page.getByTestId("knowledge-property-option-access")).toBeFocused();
      await page.keyboard.press("End");
      await expect(page.getByTestId("knowledge-property-option-criticality")).toBeFocused();
      await page.keyboard.press("Enter");
      await expect(criticality).toBeFocused();
      await page.keyboard.press("Enter");
      await page.getByRole("option", { name: "High" }).press("Enter");
      await expect(criticality).toContainText("High");
    });

    await test.step("an added property left empty is not saved", async () => {
      await add.click();
      await page.getByTestId("knowledge-property-option-logs").click();
      await expect(page.getByTestId("knowledge-field-logs")).toBeFocused();
      await page.getByTestId("knowledge-context-save").click();
      await expect(page.getByTestId("knowledge-history-button")).toBeVisible();
      await expect(page.getByTestId("knowledge-field-logs")).toHaveCount(0);
      expect(await storedFields()).toEqual({ owner: "team-core", criticality: "high" });
    });

    await test.step("stored properties show again, and fit a phone", async () => {
      await page.setViewportSize({ width: 375, height: 800 });
      await page.reload();
      await expect(owner).toHaveValue("team-core");
      await expect(criticality).toContainText("High");
      const overflow = await page
        .getByTestId("knowledge-properties")
        .evaluate((el) => el.scrollWidth - el.clientWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    });

    await test.step("remove one, clear the other", async () => {
      await page.getByTestId("knowledge-property-remove-criticality").click();
      await expect(criticality).toHaveCount(0);
      await expect(add).toBeFocused();
      await owner.fill("");
      await page.getByTestId("knowledge-context-save").click();
      await expect(owner).toHaveCount(0);
      await expect.poll(storedFields).toEqual({});
      await page.reload();
      await expect(add).toBeVisible();
      await expect(owner).toHaveCount(0);
      await expect(criticality).toHaveCount(0);
    });
  });

  // Knowledge, phase 2 (spec 2026-12-11-12): a runbook's trigger lists the
  // checks it matches, and the agent view of a matched check carries it.
  test("a runbook trigger matches the group's check", async ({ authenticatedPage: page }) => {
    const token = await getAuthToken(page);
    const stamp = uniqueStamp();
    const groupResp = await page.request.post(`${API_BASE}/api/v1/orgs/test/check-groups`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { name: `Runbooks ${stamp}` },
    });
    expect(groupResp.status()).toBe(201);
    const group = await groupResp.json();
    const check = await createHeartbeatCheck(page, token, `runbook-${stamp}`, group.uid, "01:00:00");

    await page.goto(`orgs/test/check-groups/${group.uid}/knowledge`);
    await expect(page.getByTestId("knowledge-runbooks-card")).toBeVisible();
    await page.getByTestId("knowledge-runbook-add").click();
    await page.getByTestId("knowledge-runbook-title").fill(`Restart the heartbeat relay ${stamp}`);
    await page.getByTestId("knowledge-runbook-body").fill("1. Restart the relay\n2. Watch the queue");
    await page.getByTestId("knowledge-trigger-check-types").fill("heartbeat");
    await expect(page.getByTestId("knowledge-trigger-match-names")).toContainText(check.name);
    await page.getByTestId("knowledge-runbook-save").click();
    await expect(page.getByTestId("knowledge-runbook-item")).toContainText(`Restart the heartbeat relay ${stamp}`);

    await page.goto(`orgs/test/checks/${check.uid}/knowledge`);
    const view = page.getByTestId("knowledge-agent-markdown");
    await expect(view).toContainText("Runbooks that apply");
    await expect(view).toContainText(`Restart the heartbeat relay ${stamp}`);
  });

  // An admin creates an agent token on an A2A integration. The token is
  // refused on the REST API, writes a note over MCP, and the note waits in the
  // org's "To validate" queue until a member validates it.
  test("an agent note waits for validation", async ({ authenticatedPage: page }) => {
    const token = await getAuthToken(page);
    const stamp = uniqueStamp();
    const created = await page.request.post(`${API_BASE}/api/v1/orgs/test/integrations`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        type: "a2a",
        name: `E2E agent ${stamp}`,
        settings: { agent_card_url: "https://agent.acme.com" },
      },
    });
    expect(created.status(), await created.text()).toBe(201);
    const integration = await created.json();
    const check = await createHeartbeatCheck(page, token, `agent-note-${stamp}`, undefined, "01:00:00");

    try {
      let agentToken = "";
      let noteUid = "";
      await test.step("create the agent token", async () => {
        await page.goto(`orgs/test/integrations/${integration.uid}`);
        await page.getByTestId("a2a-agent-token-create").click();
        await expect(page.getByTestId("a2a-agent-token-created")).toBeVisible();
        await expect(page.getByTestId("a2a-agent-token-mcp-url")).toContainText("/api/v1/mcp");
        agentToken = await page.getByTestId("a2a-agent-token-value").inputValue();
        expect(agentToken).not.toBe("");
        await expect(page.getByTestId("a2a-agent-token-item")).toHaveCount(1);
      });

      await test.step("the token is refused on REST, the admin's is not", async () => {
        const refused = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks`, {
          headers: { Authorization: `Bearer ${agentToken}` },
        });
        expect(refused.status()).toBe(401);
        const allowed = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks`, {
          headers: { Authorization: `Bearer ${token}` },
        });
        expect(allowed.status()).toBe(200);
      });

      await test.step("the agent writes a note over MCP", async () => {
        const resp = await page.request.post(`${API_BASE}/api/v1/mcp`, {
          headers: { Authorization: `Bearer ${agentToken}` },
          data: {
            jsonrpc: "2.0",
            id: 1,
            method: "tools/call",
            params: {
              name: "write_knowledge",
              arguments: {
                scopeType: "check",
                scopeUid: check.uid,
                kind: "note",
                title: `Relay restarted ${stamp}`,
                body: "The relay queue was full; a restart cleared it.",
              },
            },
          },
        });
        expect(resp.status()).toBe(200);
        const body = await resp.json();
        expect(body.result?.isError ?? false, JSON.stringify(body)).toBe(false);
        noteUid = JSON.parse(body.result.content[0].text).uid;
        expect(noteUid).toBeTruthy();
      });

      await test.step("a member validates it from the queue", async () => {
        await page.goto(`orgs/test/checks/${check.uid}`);
        await expect(page.getByTestId("check-tab-knowledge-badge")).toBeVisible();
        await page.goto("orgs/test/organization/knowledge");
        const item = page.getByTestId(`knowledge-review-item-${noteUid}`);
        await expect(item).toContainText(`Relay restarted ${stamp}`);
        await item.getByTestId("knowledge-note-validate").click();
        await expect(item).toHaveCount(0);
      });
    } finally {
      await page.request.delete(`${API_BASE}/api/v1/orgs/test/integrations/${integration.uid}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
    }
  });
});
