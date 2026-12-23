import { test, expect, API_BASE, stubSavedPreferences, uniqueStamp, type Page } from "./fixtures";

// Bulk selection bar: a bottom overlay that leaves the rows where they are, a
// checkbox in each table header, and bulk "move to group" / "set period".

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

// English whatever language the shared test account has saved.
const english = (page: Page) => stubSavedPreferences(page, () => ({ locale: "en" }));

async function createGroup(page: Page, token: string, name: string): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/check-groups`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { name },
  });
  expect(resp.ok()).toBeTruthy();
  return ((await resp.json()) as { uid: string }).uid;
}

async function createChecks(
  page: Page,
  token: string,
  marker: string,
  count: number,
  checkGroupUid?: string,
): Promise<string[]> {
  const uids: string[] = [];
  for (let i = 0; i < count; i++) {
    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        name: `${marker} ${String(i).padStart(2, "0")}`,
        type: "http",
        config: { url: "https://example.com/bulk-group" },
        regions: ["default"],
        checkGroupUid,
      },
    });
    expect(resp.ok()).toBeTruthy();
    uids.push(((await resp.json()) as { uid: string }).uid);
  }
  return uids;
}

async function getCheck(page: Page, token: string, uid: string) {
  const resp = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return (await resp.json()) as { checkGroupUid?: string; period: string };
}

async function cleanup(page: Page, token: string, uids: string[], groupUids: string[]) {
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { checkUids: uids },
  });
  for (const uid of groupUids) {
    await page.request.delete(`${API_BASE}/api/v1/orgs/test/check-groups/${uid}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
  }
}

test.describe("Bulk selection: overlay, group checkbox, move, period", () => {
  test("the bar floats at the bottom of the screen and does not move the rows", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const marker = `BulkBar${Date.now()}`;
    // Enough rows to overflow the viewport, so the bar has to float.
    const uids = await createChecks(page, token, marker, 15);

    try {
      await english(page);
      await page.goto(`orgs/test/checks?q=${marker}`);
      await expect(page.getByTestId("check-row")).toHaveCount(15);
      const before = await page.getByTestId("check-row").first().boundingBox();

      await page.getByTestId("check-row-checkbox").first().click();
      const bar = page.getByTestId("checks-bulk-bar");
      await expect(bar).toBeVisible();

      const after = await page.getByTestId("check-row").first().boundingBox();
      expect(after?.y).toBe(before?.y);

      // Glued to the bottom of the screen while the last rows are below it.
      await expect(bar).toBeInViewport();
      await expect(page.getByTestId("check-row").last()).not.toBeInViewport();
      const viewport = page.viewportSize();
      const barBox = await bar.boundingBox();
      expect(barBox!.y + barBox!.height).toBeGreaterThan(viewport!.height - 40);
      // Over the page's column, not over the sidebar. Measured against the
      // sidebar, not the first row: when the org has check groups, the group
      // rail sits between the two and pushes the rows right of the bar.
      const sidebar = await page.getByTestId("app-sidebar").boundingBox();
      expect(barBox!.x).toBeGreaterThanOrEqual(sidebar!.x + sidebar!.width - 1);

      // Automatic placement is an option of the "Set regions" menu.
      await page.getByTestId("checks-bulk-set-regions-button").click();
      await expect(page.getByTestId("checks-bulk-choose-regions-item")).toBeVisible();
      await expect(page.getByTestId("checks-bulk-auto-placement-button")).toBeVisible();
    } finally {
      await cleanup(page, token, uids, []);
    }
  });

  test("the group checkbox selects the group's rows, move to group and set period apply", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const marker = `BulkGrp${Date.now()}`;
    const sourceGroup = await createGroup(page, token, `${marker} source`);
    const targetGroup = await createGroup(page, token, `${marker} target`);
    const grouped = await createChecks(page, token, marker, 2, sourceGroup);
    const loose = await createChecks(page, token, `${marker}x`, 1);

    try {
      await english(page);
      await page.goto(`orgs/test/checks?q=${marker}`);
      await expect(page.getByTestId("check-row")).toHaveCount(3);

      // The header checkbox of the source group's table (groups come first).
      await page.getByTestId("group-select-checkbox").first().click();
      await expect(page.getByTestId("checks-bulk-bar")).toContainText("2 selected");

      await page.getByTestId("checks-bulk-move-group-button").click();
      await page.getByTestId("move-group-select").click();
      // A searchable list, like the other group pickers (solidping-business#191).
      await page.getByTestId("check-group-picker-search").fill(`${marker} target`);
      await expect(page.getByRole("button", { name: `${marker} source` })).toBeHidden();
      await page.getByRole("button", { name: `${marker} target` }).click();
      await page.getByTestId("move-group-confirm").click();
      await expect(page.getByTestId("move-group-dialog")).toBeHidden();

      for (const uid of grouped) {
        await expect.poll(async () => (await getCheck(page, token, uid)).checkGroupUid).toBe(targetGroup);
      }
      expect((await getCheck(page, token, loose[0])).checkGroupUid ?? "").toBe("");

      // The move clears the selection: tick the same two again for the period.
      await expect(page.getByTestId("checks-bulk-bar")).toBeHidden();
      await page.getByTestId("group-select-checkbox").first().click();
      await expect(page.getByTestId("checks-bulk-bar")).toContainText("2 selected");
      await page.getByTestId("checks-bulk-set-period-button").click();
      await page.getByTestId("set-period-input").fill("7");
      await expect(page.getByTestId("set-period-preview")).toContainText("2 checks");
      await page.getByTestId("set-period-confirm").click();
      await expect(page.getByTestId("set-period-dialog")).toBeHidden();

      for (const uid of grouped) {
        await expect.poll(async () => (await getCheck(page, token, uid)).period).toBe("00:07:00");
      }
      expect((await getCheck(page, token, loose[0])).period).not.toBe("00:07:00");
      // Setting the period clears the selection too.
      await expect(page.getByTestId("checks-bulk-bar")).toBeHidden();
    } finally {
      await cleanup(page, token, [...grouped, ...loose], [sourceGroup, targetGroup]);
    }
  });

  test("a second move only takes the newly ticked check, not the ones already moved", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const marker = `BulkTwice${Date.now()}`;
    const groupA = await createGroup(page, token, `${marker} A`);
    const groupB = await createGroup(page, token, `${marker} B`);
    const checks = await createChecks(page, token, marker, 3);

    const moveTo = async (groupName: string) => {
      await page.getByTestId("checks-bulk-move-group-button").click();
      await page.getByTestId("move-group-select").click();
      await page.getByTestId("check-group-picker-search").fill(groupName);
      await page.getByRole("button", { name: groupName }).click();
      await page.getByTestId("move-group-confirm").click();
      await expect(page.getByTestId("move-group-dialog")).toBeHidden();
    };

    try {
      await english(page);
      await page.goto(`orgs/test/checks?q=${marker}`);
      await expect(page.getByTestId("check-row")).toHaveCount(3);

      const row = (uid: string) => page.locator(`[data-testid="check-row"][data-check-uid="${uid}"]`);
      await row(checks[0]).getByTestId("check-row-checkbox").click();
      await row(checks[1]).getByTestId("check-row-checkbox").click();
      await expect(page.getByTestId("checks-bulk-bar")).toContainText("2 selected");
      await moveTo(`${marker} A`);
      for (const uid of checks.slice(0, 2)) {
        await expect.poll(async () => (await getCheck(page, token, uid)).checkGroupUid).toBe(groupA);
      }
      await expect(page.getByTestId("checks-bulk-bar")).toBeHidden();

      await row(checks[2]).getByTestId("check-row-checkbox").click();
      await expect(page.getByTestId("checks-bulk-bar")).toContainText("1 selected");
      await moveTo(`${marker} B`);
      await expect.poll(async () => (await getCheck(page, token, checks[2])).checkGroupUid).toBe(groupB);
      for (const uid of checks.slice(0, 2)) {
        expect((await getCheck(page, token, uid)).checkGroupUid).toBe(groupA);
      }
    } finally {
      await cleanup(page, token, checks, [groupA, groupB]);
    }
  });

  // solidping-business#227: the dialog could only pick an existing group.
  test("the move dialog creates a group and a failed move does not create it twice", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const marker = `BulkNew${uniqueStamp()}`;
    // One group at least, so the dialog opens on the picker. The org without
    // any (the dialog opens on the name) is covered by move-group-bulk.test.tsx.
    const otherGroup = await createGroup(page, token, `Other ${uniqueStamp()}`);
    const checks = await createChecks(page, token, marker, 2);
    const groupsNamed = async (name: string) => {
      const resp = await page.request.get(`${API_BASE}/api/v1/orgs/test/check-groups`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      const { data } = (await resp.json()) as { data: { uid: string; name: string }[] };
      return data.filter((g) => g.name === name).map((g) => g.uid);
    };

    try {
      await english(page);
      await page.goto(`orgs/test/checks?q=${marker}`);
      await expect(page.getByTestId("check-row")).toHaveCount(2);
      for (const uid of checks) {
        await page
          .locator(`[data-testid="check-row"][data-check-uid="${uid}"]`)
          .getByTestId("check-row-checkbox")
          .click();
      }
      await page.getByTestId("checks-bulk-move-group-button").click();

      const name = page.getByTestId("move-group-new-name-input");
      const select = page.getByTestId("move-group-select");
      await select.click();
      await page.getByTestId("check-group-picker-search").fill(marker);
      await expect(page.getByTestId("check-group-picker-option-create")).toHaveText(`Create “${marker}”`);
      await page.keyboard.press("Enter");
      await expect(name).toHaveValue(marker);
      await expect(name).toBeFocused();

      // The first move fails, after the group was created.
      await page.route("**/api/v1/orgs/test/checks", async (route) => {
        if (route.request().method() !== "PATCH") return route.fallback();
        await route.fulfill({ status: 500, json: { title: "Internal error", code: "INTERNAL_ERROR" } });
      });
      await page.getByTestId("move-group-confirm").click();
      await expect(select).toContainText(marker);
      await expect.poll(() => groupsNamed(marker)).toHaveLength(1);

      await page.unroute("**/api/v1/orgs/test/checks");
      await page.getByTestId("move-group-confirm").click();
      await expect(page.getByTestId("move-group-dialog")).toBeHidden();
      await expect(page.getByTestId("checks-bulk-bar")).toBeHidden();

      const created = await groupsNamed(marker);
      expect(created).toHaveLength(1);
      for (const uid of checks) {
        await expect.poll(async () => (await getCheck(page, token, uid)).checkGroupUid).toBe(created[0]);
      }

      // The group list caught up with the move, not only with the creation.
      await page.getByTestId("check-row-checkbox").first().click();
      await page.getByTestId("checks-bulk-move-group-button").click();
      await select.click();
      await page.getByTestId("check-group-picker-search").fill(marker);
      await expect(page.getByTestId("check-group-picker-list")).toContainText("2 checks");
    } finally {
      await cleanup(page, token, checks, [otherGroup, ...(await groupsNamed(marker))]);
    }
  });

  // The move dialog is a modal AlertDialog; before #1702 was fixed, its
  // RemoveScroll only sharded the dialog's own content and blocked wheel
  // events over the portaled popover list, so the group list could not be
  // scrolled with the mouse wheel.
  test("the move dialog's group list scrolls with the wheel and closes before the dialog", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const marker = `BulkScroll${Date.now()}`;
    // Enough groups to overflow the 16rem-tall list; no count assumptions: the
    // org is shared across parallel specs.
    const groupUids = [] as string[];
    for (let i = 0; i < 12; i++) {
      groupUids.push(await createGroup(page, token, `${marker} group ${String(i).padStart(2, "0")}`));
    }
    const checks = await createChecks(page, token, marker, 1);

    const list = page.getByTestId("check-group-picker-list");

    try {
      await english(page);
      await page.goto(`orgs/test/checks?q=${marker}`);
      await expect(page.getByTestId("check-row")).toHaveCount(1);

      await page.getByTestId("check-row-checkbox").click();
      await page.getByTestId("checks-bulk-move-group-button").click();
      await page.getByTestId("move-group-select").click();

      await expect(list).toBeVisible();
      // The seeded groups alone exceed the list height; poll because rows
      // render from a client-side query.
      await expect
        .poll(async () => (await list.evaluate((el) => el.scrollHeight - el.clientHeight)))
        .toBeGreaterThan(0);

      // Regression: wheel over the list must scroll it (blocked before the fix).
      expect(await list.evaluate((el) => el.scrollTop)).toBe(0);
      await list.hover();
      await page.mouse.wheel(0, 500);
      await expect.poll(async () => (await list.evaluate((el) => el.scrollTop))).toBeGreaterThan(0);

      // Escape closes only the popover; the move dialog stays open.
      await page.keyboard.press("Escape");
      await expect(list).toBeHidden();
      await expect(page.getByTestId("move-group-dialog")).toBeVisible();

      // Re-open, then click the dialog chrome outside the popover: again only
      // the popover closes.
      await page.getByTestId("move-group-select").click();
      await expect(list).toBeVisible();
      // While the modal popover is open Radix aria-hides the dialog content
      // and makes it pointer-events: none, so click by real coordinates on the
      // heading rather than through a locator (which waits for hit-testing).
      const title = await page.getByTestId("move-group-dialog").locator("h2").boundingBox();
      expect(title).not.toBeNull();
      await page.mouse.click(title!.x + title!.width / 2, title!.y + title!.height / 2);
      await expect(list).toBeHidden();
      await expect(page.getByTestId("move-group-dialog")).toBeVisible();
    } finally {
      await cleanup(page, token, checks, groupUids);
    }
  });
});
