import { createHash, generateKeyPairSync, randomUUID, sign } from "node:crypto";
import { test, expect, API_BASE, type Page } from "./fixtures";

// E2E for the guided "Register an agent" wizard (spec 2026-07-18-02): pick an
// existing private location, mint an enrollment token, verify the run-the-
// agent snippets substitute the minted token and the org-correct server URL,
// and land on the "waiting for connection" step. Driving a real agent
// enrollment over the WS protocol isn't practical from Playwright, so the
// waiting-step test asserts the waiting state per the spec's explicit
// allowance, and the success path is exercised with stubbed list endpoints
// (see the enrolled-before-step-4 race test below).

const REGION_SLUG = "e2e-wizard-dc";

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

async function deleteRegionIfExists(page: Page, token: string, slug: string): Promise<void> {
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/private-regions/${slug}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
}

// A small board (ESP32), played by the same signed HTTP call its firmware makes.
function newBoard(page: Page) {
  const { publicKey, privateKey } = generateKeyPairSync("ed25519");

  return (enrollmentToken = "") => {
    const path = "/api/v1/agent/enroll-device";
    const body = JSON.stringify({
      // The last 32 bytes of the DER form are the raw key.
      ed25519PublicKey: publicKey.export({ type: "spki", format: "der" }).subarray(-32).toString("base64"),
      name: "e2e-board",
      enrollmentToken,
      version: "0.1.0",
      device: "Acme Board",
      software: "esp32-agent",
      checkTypes: [],
      capabilities: ["ipv4"],
    });
    const timestamp = new Date().toISOString();
    const nonce = randomUUID();
    const hash = createHash("sha256").update(body).digest("hex");
    const signature = sign(null, Buffer.from(`v2|POST|${path}|${timestamp}|${nonce}|${hash}`), privateKey);

    return page.request.post(`${API_BASE}${path}`, {
      headers: {
        "Content-Type": "application/json",
        "X-Sp-Timestamp": timestamp,
        "X-Sp-Nonce": nonce,
        "X-Sp-Signature": signature.toString("base64"),
        "X-Sp-Signature-Version": "2",
      },
      data: Buffer.from(body),
    });
  };
}

// The first call revokes the agent, the second one deletes the row, so that
// the location can be deleted.
async function deleteAgent(page: Page, token: string, agentUid: string): Promise<void> {
  for (let i = 0; i < 2; i++) {
    await page.request.delete(`${API_BASE}/api/v1/orgs/test/agents/${agentUid}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
  }
}

// Serial: the empty-state assertion only holds before this file's own region
// exists, and is best-effort even then (another spec file's region in the
// shared "test" org can make the list non-empty regardless — guarded below).
test.describe.serial("Register an agent wizard", () => {
  test.beforeEach(async ({ authenticatedPage }) => {
    const token = await getAuthToken(authenticatedPage);
    await deleteRegionIfExists(authenticatedPage, token, REGION_SLUG);
  });

  test.afterEach(async ({ authenticatedPage }) => {
    const token = await getAuthToken(authenticatedPage);
    await deleteRegionIfExists(authenticatedPage, token, REGION_SLUG);
  });

  test("empty state links into the wizard", async ({ authenticatedPage }) => {
    const page = authenticatedPage;

    await page.goto("orgs/test/organization/private-locations");
    await page.waitForLoadState("networkidle");

    // Only assert the empty-state link when there really are no regions —
    // another spec in the same run may have left one behind momentarily.
    const emptyState = page.getByTestId("no-private-regions");
    if (await emptyState.isVisible().catch(() => false)) {
      await page.getByTestId("empty-state-register-agent").click();
      await page.waitForURL((url) => url.pathname.endsWith("/private-locations/register"));
      await expect(page.getByTestId("wizard-step-pick-location")).toBeVisible();
    }
  });

  test("entry points, pick location, mint token, snippets, waiting step", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    // Create the region via API for speed — step 1's "pick an existing
    // location" path is exercised below; the inline create form is simple
    // enough to leave to component-level review.
    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/private-regions`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { slug: REGION_SLUG, name: "E2E Wizard DC" },
    });
    expect(resp.ok()).toBeTruthy();

    // Entry point: the "Register an agent" button on the private-locations
    // list page.
    await page.goto("orgs/test/organization/private-locations");
    await page.getByTestId("register-agent-button").click();
    await page.waitForURL((url) => url.pathname.endsWith("/private-locations/register"));

    // Step 1: pick the existing location.
    await expect(page.getByTestId("wizard-step-pick-location")).toBeVisible();
    await page.getByTestId(`wizard-region-${REGION_SLUG}`).click();
    await expect(page.getByTestId("wizard-location-banner")).toContainText(`@${REGION_SLUG}`);

    // Step 2: mint the enrollment token — shown exactly once.
    await expect(page.getByTestId("wizard-step-mint-token")).toBeVisible();
    await page.getByTestId("wizard-mint-token").click();
    const mintedEl = page.getByTestId("wizard-minted-token");
    await expect(mintedEl).toBeVisible();
    const mintedToken = (await mintedEl.textContent())?.trim() ?? "";
    expect(mintedToken).toMatch(/^spe_/);

    await page.getByTestId("wizard-continue-to-run").click();

    // Step 3: the run-the-agent snippets substitute the real server URL and
    // the freshly minted token in every format.
    await expect(page.getByTestId("wizard-step-run-agent")).toBeVisible();
    const serverOrigin = new URL(page.url()).origin;

    const dockerRun = page.getByTestId("wizard-snippet-docker-run");
    await expect(dockerRun).toContainText(mintedToken);
    await expect(dockerRun).toContainText(serverOrigin);
    // The agent exits 0 on an upgrade request: without a restart policy the
    // private location stays down after the first server upgrade.
    await expect(dockerRun).toContainText("--restart unless-stopped");

    await page.getByTestId("wizard-tab-docker-compose").click();
    const dockerCompose = page.getByTestId("wizard-snippet-docker-compose");
    await expect(dockerCompose).toContainText(mintedToken);
    await expect(dockerCompose).toContainText(serverOrigin);

    await page.getByTestId("wizard-tab-kubernetes").click();
    const kubernetes = page.getByTestId("wizard-snippet-kubernetes");
    await expect(kubernetes).toContainText(mintedToken);
    await expect(kubernetes).toContainText(serverOrigin);

    // Step 4: waiting for the agent to connect.
    await page.getByTestId("wizard-continue-to-wait").click();
    await expect(page.getByTestId("wizard-step-waiting")).toBeVisible();
  });

  // Spec 2026-11-22-04: the snippets run the image of the server's own
  // version, never `:latest`. The E2E server is an untagged http build, so
  // its version is stubbed: on http the exact upstream tag is pinned (Docker
  // only talks to an HTTPS registry, so `<host>/solidping:current` is for
  // HTTPS servers — covered by the agent-image unit test).
  test("snippets pin the server's version tag, not :latest", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    await page.route("**/api/mgmt/version", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ version: "1.2.3", commit: "abc123" }),
      }),
    );

    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/private-regions`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { slug: REGION_SLUG, name: "E2E Wizard DC" },
    });
    expect(resp.ok()).toBeTruthy();

    await page.goto("orgs/test/organization/private-locations/register");
    await page.getByTestId(`wizard-region-${REGION_SLUG}`).click();
    await page.getByTestId("wizard-mint-token").click();
    await expect(page.getByTestId("wizard-minted-token")).toBeVisible();
    await page.getByTestId("wizard-continue-to-run").click();
    await expect(page.getByTestId("wizard-step-run-agent")).toBeVisible();

    const pinned = "ghcr.io/fclairamb/solidping:1.2.3";

    const dockerRun = page.getByTestId("wizard-snippet-docker-run");
    await expect(dockerRun).toContainText(pinned);
    await expect(dockerRun).not.toContainText(":latest");
    await expect(page.getByTestId("wizard-image-note")).toContainText(pinned);

    await page.getByTestId("wizard-tab-docker-compose").click();
    const dockerCompose = page.getByTestId("wizard-snippet-docker-compose");
    await expect(dockerCompose).toContainText(pinned);
    await expect(dockerCompose).not.toContainText(":latest");

    await page.getByTestId("wizard-tab-kubernetes").click();
    const kubernetes = page.getByTestId("wizard-snippet-kubernetes");
    await expect(kubernetes).toContainText(pinned);
    await expect(kubernetes).not.toContainText(":latest");
  });

  // An agent run with SP_AGENT_IGNORE_VERSION_DRIFT=true stays on its version
  // (spec 2026-11-22-04): the list keeps the Drifted badge and labels it
  // Pinned. The agent list and the server version are stubbed: a real agent
  // only exists over the agent WS protocol.
  test("a pinned drifted agent shows Drifted plus Pinned", async ({ authenticatedPage }) => {
    const page = authenticatedPage;

    await page.route("**/api/mgmt/version", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ version: "1.2.3", commit: "abc123" }),
      }),
    );

    const agent = (uid: string, versionPinned: boolean) => ({
      uid,
      name: uid,
      region: `@${REGION_SLUG}`,
      fingerprint: `fp-${uid}`,
      status: "active",
      enrolledAt: new Date().toISOString(),
      version: "1.2.0",
      versionPinned,
      online: true,
    });

    await page.route("**/api/v1/orgs/test/agents", async (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      await route.fulfill({
        json: { data: [agent("e2e-pinned-agent", true), agent("e2e-drifted-agent", false)] },
      });
    });

    await page.goto("orgs/test/organization/private-locations");

    const pinnedCell = page.getByTestId("agent-version-e2e-pinned-agent");
    await expect(pinnedCell).toHaveAttribute("data-agent-version", "drifted");
    await expect(pinnedCell).toContainText("Drifted");
    await expect(page.getByTestId("agent-version-e2e-pinned-agent-pinned")).toHaveText("Pinned");

    const driftedCell = page.getByTestId("agent-version-e2e-drifted-agent");
    await expect(driftedCell).toContainText("Drifted");
    await expect(page.getByTestId("agent-version-e2e-drifted-agent-pinned")).toHaveCount(0);
  });

  // Regression for the "Token no longer available" bug: when the agent enrolls
  // while the user is still reading step 3 (typical — the docker run connects
  // within seconds), the agent is already inside step 4's new-agent baseline
  // and the consumed token used to vanish from the list, so the wizard wrongly
  // reported "already used or cancelled elsewhere". The fix keeps used tokens
  // listed (view-only) with usedByAgentUid; the wizard must show success. The
  // two list GETs are stubbed to simulate that exact timeline — enrollment
  // itself only exists over the agent WS protocol.
  test("shows success when the agent enrolled before reaching step 4", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/private-regions`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { slug: REGION_SLUG, name: "E2E Wizard DC" },
    });
    expect(resp.ok()).toBeTruthy();

    const fakeAgent = {
      uid: "e2e-race-agent",
      name: "race-agent",
      region: `@${REGION_SLUG}`,
      fingerprint: "fp-race",
      status: "active",
      enrolledAt: new Date().toISOString(),
    };

    // The agent is "already enrolled" from the very first agents fetch, so the
    // step-3→4 baseline snapshot contains it and can never flag it as new.
    await page.route("**/api/v1/orgs/test/agents", async (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      await route.fulfill({ json: { data: [fakeAgent] } });
    });

    // Tokens list: before the mint there's nothing; after the mint the token
    // is immediately "used" by the fake agent (mint POSTs pass through to the
    // real server so the wizard gets a real spe_ secret + uid).
    let mintedUid: string | null = null;
    await page.route("**/api/v1/orgs/test/agent-enrollment-tokens", async (route) => {
      if (route.request().method() !== "GET") return route.fallback();
      const data = mintedUid
        ? [
            {
              uid: mintedUid,
              region: `@${REGION_SLUG}`,
              status: "used",
              expiresAt: new Date(Date.now() + 24 * 3600 * 1000).toISOString(),
              createdAt: new Date().toISOString(),
              usedAt: new Date().toISOString(),
              usedByAgentUid: fakeAgent.uid,
            },
          ]
        : [];
      await route.fulfill({ json: { data } });
    });

    await page.goto("orgs/test/organization/private-locations/register");
    await expect(page.getByTestId("wizard-step-pick-location")).toBeVisible();
    await page.getByTestId(`wizard-region-${REGION_SLUG}`).click();

    const mintResponse = page.waitForResponse(
      (r) =>
        r.url().includes("/agent-enrollment-tokens") && r.request().method() === "POST",
    );
    await page.getByTestId("wizard-mint-token").click();
    mintedUid = (await (await mintResponse).json()).uid;
    expect(mintedUid).toBeTruthy();

    await page.getByTestId("wizard-continue-to-run").click();
    await expect(page.getByTestId("wizard-step-run-agent")).toBeVisible();
    await page.getByTestId("wizard-continue-to-wait").click();

    // The old baseline-only detection dead-ended here in the destructive
    // "Token no longer available" card. The used-token signal must win.
    await expect(page.getByTestId("wizard-step-success")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("wizard-step-success")).toContainText("race-agent");
  });

  // A board that was given no token shows the code of its key, the admin types
  // it, and the board's next call enrolls it.
  test("adds a device by its code", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/private-regions`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { slug: REGION_SLUG, name: "E2E Wizard DC" },
    });
    expect(resp.ok()).toBeTruthy();

    const callHome = newBoard(page);

    const pending = await callHome();
    expect(pending.status()).toBe(202);
    const code: string = (await pending.json()).deviceCode;

    // The link the board shows fills the code in, and offers no token. It
    // approves nothing by itself.
    await page.goto(`agent?code=${code}`);
    await page.getByTestId(`wizard-region-${REGION_SLUG}`).click();
    await expect(page.getByTestId("wizard-device-code-input")).toHaveValue(code);
    await expect(page.getByTestId("wizard-step-mint-token")).toHaveCount(0);
    expect((await callHome()).status()).toBe(202);

    await page.goto(`orgs/test/organization/private-locations/register?regionSlug=${REGION_SLUG}`);
    const input = page.getByTestId("wizard-device-code-input");

    await input.fill("not a code");
    await page.getByTestId("wizard-device-code-add").click();
    await expect(page.getByTestId("wizard-device-code-error")).toBeVisible();

    // Typed the way a person does: lower case, without the dashes.
    await input.fill(code.toLowerCase().replaceAll("-", ""));
    await page.getByTestId("wizard-device-code-add").click();
    await expect(page.getByTestId("wizard-step-waiting")).toBeVisible();

    const approved = await callHome();
    expect(approved.status()).toBe(200);
    const { agentUid } = await approved.json();

    await expect(page.getByTestId("wizard-step-success")).toContainText("e2e-board", { timeout: 15_000 });

    await page.goto("orgs/test/organization/private-locations");
    await expect(page.getByTestId(`agent-device-${agentUid}`)).toHaveText("Acme Board");
    await expect(page.getByTestId(`agent-software-${agentUid}`)).toHaveText("esp32-agent");
    await expect(page.getByTestId(`agent-version-${agentUid}`)).toHaveAttribute("data-agent-version", "match");

    await deleteAgent(page, token, agentUid);
  });

  // The other way: the board is given the token during its setup, on the phone
  // that shows this page, and nobody has to approve it.
  test("sets a device up with a setup code", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const token = await getAuthToken(page);

    const resp = await page.request.post(`${API_BASE}/api/v1/orgs/test/private-regions`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { slug: REGION_SLUG, name: "E2E Wizard DC" },
    });
    expect(resp.ok()).toBeTruthy();

    await page.setViewportSize({ width: 375, height: 760 });
    await page.goto(`orgs/test/organization/private-locations/register?regionSlug=${REGION_SLUG}`);
    await page.getByTestId("wizard-setup-code").click();

    const setupCode = await page.getByTestId("wizard-setup-code-value").innerText();
    expect(setupCode).toMatch(new RegExp(`^${new URL(page.url()).origin}#spe_[0-9a-f]{64}$`));
    await expect(page.getByTestId("wizard-step-waiting")).toBeVisible();

    // A self-hosted server on plain HTTP has no clipboard API.
    await page.evaluate(() => Object.defineProperty(navigator, "clipboard", { value: undefined }));
    await page.evaluate(() =>
      document.addEventListener("copy", () => {
        document.body.dataset.copied = (document.activeElement as HTMLTextAreaElement).value;
      }),
    );
    await page.getByTestId("wizard-setup-code-copy").click();
    await expect(page.getByTestId("wizard-setup-code-copy")).toHaveText("Copied");
    await expect(page.locator("body")).toHaveAttribute("data-copied", setupCode);

    const enrolled = await newBoard(page)(setupCode.split("#")[1]);
    expect(enrolled.status()).toBe(200);
    const { agentUid } = await enrolled.json();

    await expect(page.getByTestId("wizard-step-success")).toContainText("e2e-board", { timeout: 15_000 });
    await expect(page.getByTestId("wizard-setup-device")).toHaveCount(0);

    await deleteAgent(page, token, agentUid);
  });
});
