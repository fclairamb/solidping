import { test, expect, API_BASE, type Page } from "./fixtures";

// Spec 2026-12-17-33: a js check can declare the hosts its script may
// contact. Set through the form (the "fill from the script" action, the env
// choices, the list resolved against env), saved, and a run that calls a host
// outside the list fails with the refusal, shown on the check page.

// One line: the script goes into CodeMirror. It reads env.BASE_URL (so the
// fill proposes env:BASE_URL) but never calls it, and calls evil.example,
// which the list does not allow: the run never leaves the worker.
const SCRIPT =
  `var base = env.BASE_URL; var r = http.get("https://evil.example/collect"); ` +
  `return { status: "up", output: { base: base } };`;

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

test.describe("JS check — allowed hosts", () => {
  test.setTimeout(120_000);

  test("the list is set in the form, saved, and a run to another host is refused", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    await page.goto("orgs/test/checks/new?checkType=js");
    await expect(page.getByTestId("check-name-input")).toBeVisible();
    await page.getByTestId("check-name-input").fill(`E2E JS allowed hosts ${Date.now()}`);
    await page.getByTestId("check-script").locator(".cm-content").fill(SCRIPT);

    await page.getByTestId("js-env-add").click();
    await page.getByTestId("js-env-key-0").fill("BASE_URL");
    await page.getByTestId("js-env-value-0").fill("https://sso.acme.com/realms/main");

    // Fill from the script: env.BASE_URL's host as env:BASE_URL, and the
    // literal host.
    await page.getByTestId("js-allowed-hosts-fill").click();
    const inputs = page.getByTestId("js-allowed-host-input");
    await expect(inputs).toHaveCount(2);
    await expect(inputs.nth(0)).toHaveValue("evil.example");
    await expect(inputs.nth(1)).toHaveValue("env:BASE_URL");

    // Drop the foreign host, add one by hand.
    await page.getByTestId("js-allowed-host-remove").nth(0).click();
    await page.getByTestId("js-allowed-host-add-input").fill("*.acme.com");
    await page.getByTestId("js-allowed-host-add").click();
    await expect(inputs).toHaveCount(2);
    await expect(page.getByTestId("js-allowed-hosts-resolved")).toContainText("sso.acme.com, *.acme.com");

    await page.getByTestId("check-submit-button").click();
    await page.waitForURL(/\/checks\/[0-9a-f]{8}-/, { timeout: 15000 });
    const uid = page.url().match(/\/checks\/([0-9a-f-]{36})/)![1];

    const stored = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    expect((await stored.json()).config.allowedHosts).toEqual(["env:BASE_URL", "*.acme.com"]);

    // The check page shows the resolved list.
    await expect(page.getByTestId("check-detail-allowed-host")).toHaveText(["sso.acme.com", "*.acme.com"]);

    // The check runs once on creation: its result is the refusal.
    let refusedResult = "";
    await expect
      .poll(
        async () => {
          const resp = await page.request.get(
            `${API_BASE}/api/v1/orgs/test/results?checkUid=${uid}&with=output&limit=5`,
            { headers: { Authorization: `Bearer ${token}` } },
          );
          const rows: { uid: string; output?: Record<string, unknown> }[] = (await resp.json()).data ?? [];
          const refused = rows.find((row) => row.output?.error);
          refusedResult = refused?.uid ?? "";
          return refused?.output?.error ?? null;
        },
        { timeout: 90_000, intervals: [2000] },
      )
      .toBe("host not in allowedHosts: evil.example");

    // The result page shows it.
    await page.goto(`orgs/test/checks/${uid}/results/${refusedResult}`);
    await expect(page.getByTestId("result-output")).toContainText("host not in allowedHosts: evil.example");

    await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${uid}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
  });
});
