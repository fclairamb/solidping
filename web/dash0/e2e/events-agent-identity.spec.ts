import { test, expect, type Page } from "./fixtures";

// Spec 2026-09-28-02: `agent.connected` / `agent.disconnected` rows used to
// read "Agent Connected | System | (nothing)" for every agent — a page full
// of them never said WHICH agent, WHICH private location, or WHY it dropped,
// even though the payload already carries target_name / region / reason.
// These tests pin the three answers the row now gives, and the Related chip
// that opens the Private Locations page.

async function mockEvents(page: Page, events: unknown[]) {
  await page.route("**/api/v1/orgs/*/events*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ data: events, pagination: { total: events.length } }),
    }),
  );
}

const AGENT_NAME = "74782dfcd3e5";
const AGENT_REGION = "@acme-paris";

function agentEvent(
  eventType: "agent.connected" | "agent.disconnected",
  payload: Record<string, unknown>,
  uid: string,
) {
  return {
    uid,
    eventType,
    actorType: "system",
    payload: {
      target_type: "agent",
      target_uid: `ag-${uid}`,
      ...payload,
    },
    createdAt: new Date().toISOString(),
  };
}

test.describe("Events page names the agent", () => {
  test("an agent.disconnected row shows name, region and reason, and links to Private locations", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockEvents(page, [
      agentEvent(
        "agent.disconnected",
        {
          target_name: AGENT_NAME,
          region: AGENT_REGION,
          reason: "ping_timeout",
        },
        "evt-agent-disconnected",
      ),
    ]);

    await page.goto("orgs/test/events");

    const row = page.getByRole("row", { name: /Agent Disconnected/ });
    await expect(
      row.getByTestId("event-detail"),
    ).toHaveText(`${AGENT_NAME} · ${AGENT_REGION} · ping timeout`);

    const chip = row.getByRole("link", { name: AGENT_NAME });
    await expect(chip).toBeVisible();
    await expect(chip).toHaveAttribute("href", /private-locations/);
  });

  test("an agent.connected row shows name and region without a reason", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockEvents(page, [
      agentEvent(
        "agent.connected",
        { target_name: AGENT_NAME, region: AGENT_REGION },
        "evt-agent-connected",
      ),
    ]);

    await page.goto("orgs/test/events");

    const row = page.getByRole("row", { name: /Agent Connected/ });
    await expect(
      row.getByTestId("event-detail"),
    ).toHaveText(`${AGENT_NAME} · ${AGENT_REGION}`);
    // The reason only exists on a disconnect: the exact text above has none,
    // so a connect row did not inherit one from anywhere.

    await expect(row.getByRole("link", { name: AGENT_NAME })).toHaveAttribute(
      "href",
      /private-locations/,
    );
  });

  test("connection IDs tell which connection closed when an agent reconnects", async ({
    authenticatedPage,
  }) => {
    // The agent reconnected before the server noticed the old connection
    // was gone: the new connect lands before the old disconnect, and only the
    // connection ID says the disconnect is about the previous connection.
    const page = authenticatedPage;
    await mockEvents(page, [
      agentEvent(
        "agent.disconnected",
        {
          target_name: AGENT_NAME,
          region: AGENT_REGION,
          connection_id: "aaaa1111",
          reason: "ping_timeout",
        },
        "evt-agent-old-disconnected",
      ),
      agentEvent(
        "agent.connected",
        { target_name: AGENT_NAME, region: AGENT_REGION, connection_id: "bbbb2222" },
        "evt-agent-new-connected",
      ),
    ]);

    await page.goto("orgs/test/events");

    await expect(
      page.getByRole("row", { name: /Agent Disconnected/ }).getByTestId("event-detail"),
    ).toHaveText(`${AGENT_NAME} · ${AGENT_REGION} · #aaaa1111 · ping timeout`);
    await expect(
      page.getByRole("row", { name: /Agent Connected/ }).getByTestId("event-detail"),
    ).toHaveText(`${AGENT_NAME} · ${AGENT_REGION} · #bbbb2222`);
  });

  test("a region-only disconnect falls back to the region in the Related chip", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockEvents(page, [
      agentEvent(
        "agent.disconnected",
        { region: AGENT_REGION, reason: "revoked" },
        "evt-agent-region-only",
      ),
    ]);

    await page.goto("orgs/test/events");

    const row = page.getByRole("row", { name: /Agent Disconnected/ });
    await expect(
      row.getByTestId("event-detail"),
    ).toHaveText(`${AGENT_REGION} · revoked`);

    await expect(row.getByRole("link", { name: AGENT_REGION })).toHaveAttribute(
      "href",
      /private-locations/,
    );
  });

  test("an agent row with no payload identity renders no second line and no chip", async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    await mockEvents(page, [
      agentEvent("agent.disconnected", {}, "evt-agent-anonymous"),
    ]);

    await page.goto("orgs/test/events");
    await page.waitForLoadState("networkidle");

    const row = page.getByRole("row", { name: /Agent Disconnected/ });
    await expect(row.getByTestId("event-detail")).toHaveCount(0);
    await expect(
      row.getByRole("link", { name: new RegExp(AGENT_NAME) }),
    ).toHaveCount(0);
  });
});
