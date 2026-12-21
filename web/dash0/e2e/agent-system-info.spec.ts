import { test, expect, type Page } from "./fixtures";

// Spec 2026-12-09-01: an agent reports its host (os/arch, OS name, kernel,
// CPUs); the workers page and the org's private locations
// page show it as a compact `os/arch` cell, "unknown" when never reported.

function worker(uid: string, system: unknown) {
  return {
    uid,
    kind: "org-agent",
    org: "test",
    name: `agent-${uid}`,
    slug: `agent-${uid}`,
    region: "@acme-paris",
    lastSeenAt: new Date().toISOString(),
    version: "0.17.0",
    versionPinned: false,
    versionSupported: true,
    outdated: false,
    minVersion: "0.62.0",
    online: true,
    agentUid: uid,
    runtime: "docker",
    system,
  };
}

function agent(uid: string, system: unknown) {
  return {
    uid,
    name: `agent-${uid}`,
    kind: "org",
    org: "test",
    region: "@acme-paris",
    fingerprint: `fp-${uid}`,
    status: "active",
    lastSeenAt: new Date().toISOString(),
    enrolledAt: new Date().toISOString(),
    version: "0.17.0",
    versionSupported: true,
    runtime: "docker",
    system,
  };
}

async function mockAgents(page: Page, url: string, make: typeof agent | typeof worker = agent) {
  await page.route(url, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: [
          make("known", {
            os: "linux",
            arch: "arm64",
            kernel: "6.1.0",
            osName: "Debian GNU/Linux 12",
            cpus: 4,
          }),
          make("never", null),
        ],
      }),
    }),
  );
}

test.describe("Agent system info", () => {
  test("the fleet page shows os/arch with details in a tooltip, unknown when never reported", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockAgents(page, "**/api/v1/system/workers*", worker);

    await page.goto("orgs/test/server/workers");

    const known = page.getByTestId("worker-system-known");
    await expect(known).toHaveText("linux/arm64");
    await expect(page.getByTestId("worker-system-never")).toHaveText("unknown");

    await known.hover();
    const details = page.getByTestId("worker-system-known-details").first();
    await expect(details).toContainText("Debian GNU/Linux 12");
    await expect(details).toContainText("6.1.0");
    await expect(details).toContainText("4 CPUs");
  });

  test("the private locations page shows the same cell", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await mockAgents(page, "**/api/v1/orgs/test/agents*");

    await page.goto("orgs/test/organization/private-locations");

    await expect(page.getByTestId("agent-system-known")).toHaveText("linux/arm64");
    await expect(page.getByTestId("agent-system-never")).toHaveText("unknown");
  });
});
