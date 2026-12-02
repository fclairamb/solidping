import { test, expect, API_BASE, type Page } from "./fixtures";

// E2E for the "Rotate key" action of an agent (issue #1177 part B): the
// confirmation dialog sends the rotation request, and an agent that cannot
// rotate itself shows the action disabled with the reason. The agents list is
// mocked: a real agent would need a running agent process.

const SLUG = "e2e-rotate";

async function getAuthToken(page: Page): Promise<string> {
  const resp = await page.request.post(`${API_BASE}/api/v1/auth/login`, {
    data: { org: "test", email: "test@test.com", password: "test" },
  });
  const body = await resp.json();
  return body.accessToken;
}

async function deleteRegionIfExists(page: Page, token: string): Promise<void> {
  await page.request.delete(`${API_BASE}/api/v1/orgs/test/private-regions/${SLUG}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
}

const base = {
  region: `@${SLUG}`,
  status: "active",
  enrolledAt: new Date(Date.now() - 60 * 60_000).toISOString(),
  lastSeenAt: new Date().toISOString(),
  online: true,
  versionSupported: true,
  minVersion: "0.54.0",
  version: "0.62.0",
  outdated: false,
};

const capableAgent = {
  ...base,
  uid: "e2e-rotate-capable",
  name: "capable-agent",
  fingerprint: "fp-capable",
  recipientFingerprint: "0011223344556677",
  canRotateKey: true,
};

const envAgent = {
  ...base,
  uid: "e2e-rotate-env",
  name: "env-agent",
  fingerprint: "fp-env",
  recipientFingerprint: "8899aabbccddeeff",
  canRotateKey: false,
};

async function mockAgents(page: Page): Promise<{ rotated: string[] }> {
  const calls = { rotated: [] as string[] };

  await page.route("**/api/v1/orgs/test/agents", async (route) => {
    if (route.request().method() !== "GET") return route.fallback();
    await route.fulfill({ json: { data: [capableAgent, envAgent] } });
  });
  await page.route("**/api/v1/orgs/test/agents/*/rotate-sealing-key", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    const uid = route.request().url().split("/agents/")[1].split("/")[0];
    calls.rotated.push(uid);
    await route.fulfill({ status: 202, json: { status: "requested" } });
  });

  return calls;
}

test.describe("Agent sealing key rotation", () => {
  test.beforeEach(async ({ authenticatedPage }) => {
    const token = await getAuthToken(authenticatedPage);
    await deleteRegionIfExists(authenticatedPage, token);
    const resp = await authenticatedPage.request.post(
      `${API_BASE}/api/v1/orgs/test/private-regions`,
      {
        headers: { Authorization: `Bearer ${token}` },
        data: { slug: SLUG, name: "E2E Rotate" },
      },
    );
    expect(resp.ok()).toBeTruthy();
  });

  test.afterEach(async ({ authenticatedPage }) => {
    const token = await getAuthToken(authenticatedPage);
    await deleteRegionIfExists(authenticatedPage, token);
  });

  test("rotate an agent's key from the private locations list", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const calls = await mockAgents(page);

    await page.goto("orgs/test/organization/private-locations");

    const capableRow = page.getByTestId(`agent-row-${capableAgent.uid}`);
    const rotate = capableRow.getByTestId("agent-rotate-key-button");
    await expect(rotate).toBeEnabled();

    // Cancelling sends nothing.
    await rotate.click();
    await expect(page.getByTestId("agent-rotate-key-dialog")).toBeVisible();
    await page.getByTestId("agent-rotate-key-cancel").click();
    await expect(page.getByTestId("agent-rotate-key-dialog")).toHaveCount(0);
    expect(calls.rotated).toEqual([]);

    await rotate.click();
    await expect(page.getByTestId("agent-rotate-key-dialog")).toContainText(
      "change the credentials too",
    );
    await page.getByTestId("agent-rotate-key-confirm").click();

    await expect.poll(() => calls.rotated).toEqual([capableAgent.uid]);

    // The agent pinned with SP_AGENT_KEYS cannot rotate itself.
    const envRotate = page
      .getByTestId(`agent-row-${envAgent.uid}`)
      .getByTestId("agent-rotate-key-button");
    await expect(envRotate).toBeDisabled();
    await expect(envRotate).toHaveAttribute("data-disabled-reason", "cannotRotate");
    await expect(page.getByTestId(`agent-rotate-key-wrapper-${envAgent.uid}`)).toHaveAttribute(
      "title",
      /solidping agent keys rotate/,
    );
  });

  test("rotate an agent's key from its page", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    const calls = await mockAgents(page);

    await page.goto(`orgs/test/organization/private-locations/agents/${envAgent.uid}`);
    await expect(page.getByTestId("agent-edit-form")).toBeVisible();
    await expect(page.getByTestId("agent-rotate-key-button")).toBeDisabled();
    await expect(page.getByTestId("agent-rotate-key-reason")).toContainText(
      "solidping agent keys rotate",
    );

    await page.goto(`orgs/test/organization/private-locations/agents/${capableAgent.uid}`);
    await expect(page.getByTestId("agent-edit-sealing-key")).toContainText(
      capableAgent.recipientFingerprint,
    );
    await page.getByTestId("agent-rotate-key-button").click();
    await page.getByTestId("agent-rotate-key-confirm").click();

    await expect.poll(() => calls.rotated).toEqual([capableAgent.uid]);
  });
});
