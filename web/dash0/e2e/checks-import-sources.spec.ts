import { test, expect, API_BASE, type Page } from "./fixtures";

// Covers spec 2026-08-01-06: the checks-list Import flow now offers a source
// picker (native SolidPing export + Gatus / Better Stack / Uptime Kuma) and the
// existing dry-run preview dialog additionally lists conversion warnings.
//
// The Gatus path is the E2E happy path: pick the source, paste a config, see
// the preview (counts + warnings), confirm, and find the check in the list.
// Per-source mapping fidelity is covered by the Go golden-file and endpoint
// integration tests — this only proves the UI wiring.

const GATUS_CONFIG = `endpoints:
  - name: e2e gatus api
    group: E2E Gatus
    url: "https://e2e-gatus.example.com/health"
    interval: 5m
    conditions:
      - "[STATUS] == 200"
      - "[RESPONSE_TIME] < 300"
`;

// The native SolidPing source advertises "JSON/YAML"; this is the YAML half,
// which the UI used to claim but not accept (it parsed client-side with
// JSON.parse). The body is now posted raw and parsed server-side.
const SOLIDPING_YAML_EXPORT = `version: 1
organization: test
checks:
  - name: e2e yaml export
    slug: e2e-yaml-export
    type: http
    enabled: true
    period: 5m
    config:
      url: https://e2e-yaml.example.com/health
`;

const RECORDER_FLOW = JSON.stringify({
  title: "e2e recorder flow",
  steps: [
    { type: "navigate", url: "https://e2e-recorder.example.com/login" },
    { type: "change", value: "ops@e2e.example", selectors: [["aria/Email"], ["#email"]] },
    { type: "change", value: "hunter2-e2e", selectors: [["aria/Password"], ["#password"]] },
    { type: "click", selectors: [["aria/Sign in"], ["#submit"]] },
  ],
});

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  return (await resp.json()).accessToken;
}

async function deleteCheckBySlug(page: Page, token: string, slug: string): Promise<void> {
  const headers = { Authorization: `Bearer ${token}` };
  const resp = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks/${slug}`, {
    headers,
  });
  if (!resp.ok()) return;
  const check = await resp.json();
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/checks/${check.uid}`, { headers });
}

test.describe("Checks import sources", () => {
  test("imports a Gatus config through the source picker and preview dialog", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    // Start clean so the preview reports a create, not an update.
    await deleteCheckBySlug(page, token, "e2e-gatus-api");

    await page.goto("orgs/test/checks");

    await page.getByTestId("checks-more-actions").click();
    await page.getByTestId("import-button").click();

    // The source picker offers the native export plus the three converters.
    const sourcePicker = page.getByTestId("import-source");
    await expect(sourcePicker).toBeVisible();
    await sourcePicker.click();
    await expect(page.getByTestId("import-source-gatus")).toBeVisible();
    await expect(page.getByTestId("import-source-betterstack")).toBeVisible();
    await expect(page.getByTestId("import-source-uptime-kuma")).toBeVisible();
    await page.getByTestId("import-source-gatus").click();

    await page.getByTestId("import-payload").fill(GATUS_CONFIG);
    await page.getByTestId("import-preview-button").click();

    // The dry-run preview: one check to create, and the unmappable
    // [RESPONSE_TIME] condition surfaced as a conversion warning.
    const preview = page.getByTestId("import-preview");
    await expect(preview).toBeVisible();
    await expect(page.getByTestId("import-preview-created")).toHaveText("1");
    await expect(page.getByTestId("import-preview-warnings")).toContainText("[RESPONSE_TIME]");

    await page.getByTestId("import-confirm-button").click();

    // The imported check lands in the list.
    await expect(page.locator('[data-testid="check-row-name"][data-check-name="e2e gatus api"]').first()).toBeVisible({ timeout: 10000 });

    await deleteCheckBySlug(page, token, "e2e-gatus-api");
  });

  test("imports a YAML SolidPing export, the format the source picker advertises", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    await deleteCheckBySlug(page, token, "e2e-yaml-export");

    await page.goto("orgs/test/checks");

    await page.getByTestId("checks-more-actions").click();
    await page.getByTestId("import-button").click();

    // "SolidPing export (JSON/YAML)" is the default selection.
    await expect(page.getByTestId("import-source")).toContainText("JSON/YAML");

    await page.getByTestId("import-payload").fill(SOLIDPING_YAML_EXPORT);
    await page.getByTestId("import-preview-button").click();

    await expect(page.getByTestId("import-preview")).toBeVisible();
    await expect(page.getByTestId("import-preview-created")).toHaveText("1");

    await page.getByTestId("import-confirm-button").click();
    await expect(page.locator('[data-testid="check-row-name"][data-check-name="e2e yaml export"]').first()).toBeVisible({ timeout: 10000 });

    await deleteCheckBySlug(page, token, "e2e-yaml-export");
  });

  test("shows the not-stored notice for the Better Stack token field", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;

    await page.goto("orgs/test/checks");

    await page.getByTestId("checks-more-actions").click();
    await page.getByTestId("import-button").click();
    await page.getByTestId("import-source").click();
    await page.getByTestId("import-source-betterstack").click();

    // Better Stack takes a token instead of a file, and says so.
    await expect(page.getByTestId("import-token")).toBeVisible();
    await expect(page.getByTestId("import-payload")).toHaveCount(0);
    await expect(page.getByTestId("import-token-notice")).toContainText("The token is not stored");

    // Preview stays disabled until a token is entered.
    await expect(page.getByTestId("import-preview-button")).toBeDisabled();
    await page.getByTestId("import-token").fill("bstk_not_a_real_token");
    await expect(page.getByTestId("import-preview-button")).toBeEnabled();
  });

  test("Pingdom offers a token field and a paste option, and sends the token", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    let sentBody = "";

    await page.route("**/checks/import/convert*", async (route) => {
      sentBody = route.request().postData() ?? "";
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          source: "pingdom",
          converted: 1,
          manifest: "pingdom",
          dryRun: true,
          created: 1,
          updated: 0,
          unchanged: 0,
          unmanaged: 0,
          plan: [],
          errors: [],
          warnings: [],
        }),
      });
    });

    await page.goto("orgs/test/checks");
    await page.getByTestId("checks-more-actions").click();
    await page.getByTestId("import-button").click();
    await page.getByTestId("import-source").click();
    await page.getByTestId("import-source-pingdom").click();

    await expect(page.getByTestId("import-token")).toBeVisible();
    await expect(page.getByTestId("import-payload")).toBeVisible();
    await expect(page.getByTestId("import-token-notice")).toContainText("The token is not stored");
    await expect(page.getByTestId("import-preview-button")).toBeDisabled();

    await page.getByTestId("import-token").fill("pd_not_a_real_token");
    await expect(page.getByTestId("import-preview-button")).toBeEnabled();
    await page.getByTestId("import-preview-button").click();

    await expect(page.getByTestId("import-preview")).toBeVisible();
    expect(JSON.parse(sentBody)).toEqual({ token: "pd_not_a_real_token" });
  });

  test("Uptime.com offers a token field and a paste option, and sends the token", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    let sentBody = "";
    let sentSource = "";

    await page.route("**/checks/import/convert*", async (route) => {
      sentBody = route.request().postData() ?? "";
      sentSource = new URL(route.request().url()).searchParams.get("source") ?? "";
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          source: "uptime-com",
          converted: 1,
          manifest: "uptime-com",
          dryRun: true,
          created: 1,
          updated: 0,
          unchanged: 0,
          unmanaged: 0,
          plan: [],
          errors: [],
          warnings: [],
        }),
      });
    });

    await page.goto("orgs/test/checks");
    await page.getByTestId("checks-more-actions").click();
    await page.getByTestId("import-button").click();
    await page.getByTestId("import-source").click();
    await page.getByTestId("import-source-uptime-com").click();

    await expect(page.getByTestId("import-token")).toBeVisible();
    await expect(page.getByTestId("import-payload")).toBeVisible();
    await expect(page.getByTestId("import-token-label")).toHaveText("Uptime.com API token");
    await expect(page.getByTestId("import-preview-button")).toBeDisabled();

    await page.getByTestId("import-token").fill("uc_not_a_real_token");
    await page.getByTestId("import-preview-button").click();

    await expect(page.getByTestId("import-preview")).toBeVisible();
    expect(sentSource).toBe("uptime-com");
    expect(JSON.parse(sentBody)).toEqual({ token: "uc_not_a_real_token" });
  });

  test("imports a Chrome Recorder export as a JS browser check", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    await deleteCheckBySlug(page, token, "e2e-recorder-flow");

    await page.goto("orgs/test/checks");
    await page.getByTestId("checks-more-actions").click();
    await page.getByTestId("import-button").click();
    await page.getByTestId("import-source").click();
    await page.getByTestId("import-source-chrome-recorder").click();

    await page.getByTestId("import-payload").fill(RECORDER_FLOW);
    await page.getByTestId("import-preview-button").click();

    await expect(page.getByTestId("import-preview")).toBeVisible();
    await expect(page.getByTestId("import-preview-created")).toHaveText("1");
    // The password is moved to the encrypted secrets, and the user is told.
    await expect(page.getByTestId("import-preview-warnings")).toContainText("RECORDER_SECRET_1");

    await page.getByTestId("import-confirm-button").click();
    await expect(
      page.locator('[data-testid="check-row-name"][data-check-name="e2e recorder flow"]').first(),
    ).toBeVisible({ timeout: 10000 });

    const resp = await page.request.get(`${API_BASE}/api/v1/orgs/test/checks/e2e-recorder-flow`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    expect(JSON.stringify(await resp.json())).not.toContain("hunter2-e2e");

    await deleteCheckBySlug(page, token, "e2e-recorder-flow");
  });
});
