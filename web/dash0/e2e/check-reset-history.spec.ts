import { test, expect, API_BASE, getAuthToken, uniqueStamp } from "./fixtures";

// Issue #1211: an org admin resets the history of a check before a date from
// the check page. The confirmation shows the effective date and what goes,
// from a dry run; the reset is recorded as a check.history_reset event.
test.describe("Check reset history", () => {
  test("reset the history of a check from its page", async ({ authenticatedPage }) => {
    test.setTimeout(60_000);
    const page = authenticatedPage;
    const token = await getAuthToken(page);
    const headers = { Authorization: `Bearer ${token}` };

    // A new check gets a "Check created" result row: there is history to reset.
    const createResp = await page.request.post(`${API_BASE}/api/v1/orgs/test/checks`, {
      headers,
      data: {
        name: `Reset history ${uniqueStamp()}`,
        type: "http",
        enabled: false,
        config: { url: "https://example.com/reset-history" },
      },
    });
    expect(createResp.status()).toBe(201);
    const uid = (await createResp.json()).uid as string;

    const resultsUrl = `${API_BASE}/api/v1/orgs/test/results?checkUid=${uid}`;
    const before = await page.request.get(resultsUrl, { headers });
    expect((await before.json()).data.length).toBeGreaterThan(0);

    // `before` is required.
    const missing = await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}/results`, {
      headers,
    });
    expect(missing.status()).toBe(422);

    await page.goto(`orgs/test/checks/${uid}`);
    await page.getByTestId("check-more-actions").click();
    await page.getByTestId("check-reset-history-item").click();

    const dialog = page.getByTestId("reset-history-dialog");
    await expect(dialog).toBeVisible();
    await expect(page.getByTestId("reset-history-before-input")).not.toHaveValue("");

    // The created marker row is stamped at the current second, after the
    // minute the picker defaults to: pick the next minute to include it.
    const next = new Date(Date.now() + 60_000);
    const pad = (n: number) => String(n).padStart(2, "0");
    await page
      .getByTestId("reset-history-before-input")
      .fill(
        `${next.getFullYear()}-${pad(next.getMonth() + 1)}-${pad(next.getDate())}` +
          `T${pad(next.getHours())}:${pad(next.getMinutes())}`,
      );

    await expect(page.getByTestId("reset-history-effective-date")).toBeVisible();
    await expect(page.getByTestId("reset-history-counts")).toBeVisible();

    await page.getByTestId("reset-history-confirm").click();
    await expect(dialog).toBeHidden({ timeout: 10_000 });

    const after = await page.request.get(resultsUrl, { headers });
    expect((await after.json()).data).toHaveLength(0);

    const events = await page.request.get(
      `${API_BASE}/api/v1/orgs/test/events?checkUid=${uid}&eventType=check.history_reset`,
      { headers },
    );
    expect(events.status()).toBe(200);
    const types = ((await events.json()).data as { eventType: string }[]).map((e) => e.eventType);
    expect(types).toContain("check.history_reset");
  });
});
