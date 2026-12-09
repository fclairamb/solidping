import { test, expect, type Page } from "./fixtures";

// Spec 2026-12-09-01: an agent reports its host (os/arch, OS name, kernel,
// CPUs, Go version); the fleet agents page and the org's private locations
// page show it as a compact `os/arch` cell, "unknown" when never reported.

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

async function mockAgents(page: Page, url: string) {
  await page.route(url, (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        data: [
          agent("known", {
            os: "linux",
            arch: "arm64",
            kernel: "6.1.0",
            osName: "Debian GNU/Linux 12",
            cpus: 4,
            goVersion: "go1.27.5",
          }),
          agent("never", null),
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
    await mockAgents(page, "**/api/v1/system/agents*");

    await page.goto("orgs/test/server/agents");

    const known = page.getByTestId("fleet-agent-system-known");
    await expect(known).toHaveText("linux/arm64");
    await expect(page.getByTestId("fleet-agent-system-never")).toHaveText("unknown");

    await known.hover();
    const details = page.getByTestId("fleet-agent-system-known-details").first();
    await expect(details).toContainText("Debian GNU/Linux 12");
    await expect(details).toContainText("6.1.0");
    await expect(details).toContainText("4 CPUs");
    await expect(details).toContainText("go1.27.5");
  });

  test("the private locations page shows the same cell", async ({ authenticatedPage }) => {
    const page = authenticatedPage;
    await mockAgents(page, "**/api/v1/orgs/test/agents*");

    await page.goto("orgs/test/organization/private-locations");

    await expect(page.getByTestId("agent-system-known")).toHaveText("linux/arm64");
    await expect(page.getByTestId("agent-system-never")).toHaveText("unknown");
  });
});
