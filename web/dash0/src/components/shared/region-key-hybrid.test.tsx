/**
 * @vitest-environment jsdom
 *
 * Post-quantum sealing keys in the dashboard (issue #1177 part C): a region
 * key some active agents do not hold yet comes back as 409
 * REGION_KEY_NOT_DISTRIBUTED; the cell lists them and confirms before
 * sending `force`. A classic shared key is flagged. The agents list shows
 * the agents that need `solidping agent keys rotate`, the out-of-sync ones
 * and the ones waiting for the switch.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

const calls = vi.hoisted(() => ({ bodies: [] as unknown[] }));

vi.mock("@/lib/sealing", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/sealing")>()),
  canSealInBrowser: () => true,
  generateRegionKey: async () => ({
    identity: "AGE-SECRET-KEY-PQ-1QQQ",
    recipient: "age1pq1recipient",
    fingerprint: "fp",
  }),
}));

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    apiFetch: async (_url: string, init?: { body?: string }) => {
      const body = JSON.parse(init?.body ?? "{}");
      calls.bodies.push(body);
      if (!body.force) {
        throw new actual.ApiError("not distributed", "REGION_KEY_NOT_DISTRIBUTED", undefined, 409, undefined, [
          { name: "agent-2", message: "lyon-dc2" },
        ]);
      }
      return { recipient: body.recipient, fingerprint: "fp" };
    },
  };
});

import type { AgentInfo, PrivateRegion } from "@/api/hooks";
import { AgentSealingState } from "./agent-sealing-state";
import { RegionKeyCell } from "./region-key-cell";

afterEach(() => {
  cleanup();
  calls.bodies.length = 0;
});

function renderCell(region: PrivateRegion) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <RegionKeyCell org="acme" region={region} />
    </QueryClientProvider>,
  );
}

const perAgent = { region: "@paris", slug: "paris", keyMode: "perAgent" } as unknown as PrivateRegion;

describe("RegionKeyCell distribution check", () => {
  it("lists the agents missing the key and sends force once confirmed", async () => {
    renderCell(perAgent);
    fireEvent.click(screen.getByTestId("region-key-generate-button"));
    fireEvent.click(await screen.findByTestId("region-key-confirm"));

    const list = await screen.findByTestId("region-key-not-distributed-list");
    expect(list.textContent).toContain("lyon-dc2");
    expect(calls.bodies).toEqual([{ recipient: "age1pq1recipient" }]);

    fireEvent.click(screen.getByTestId("region-key-force-confirm"));
    await waitFor(() =>
      expect(calls.bodies).toEqual([
        { recipient: "age1pq1recipient" },
        { recipient: "age1pq1recipient", force: true },
      ]),
    );
    await waitFor(() => expect(screen.queryByTestId("region-key-not-distributed-list")).toBeNull());
  });

  it("flags a shared key in the old format", () => {
    renderCell({
      ...perAgent,
      keyMode: "shared",
      regionKey: { recipient: "age1classic", fingerprint: "fp", createdAt: "2026-12-01T00:00:00Z" },
      regionKeyClassic: true,
    } as PrivateRegion);
    expect(screen.getByTestId("region-key-classic-warning")).toBeTruthy();
  });
});

const agent: AgentInfo = {
  uid: "agent-1",
  name: "hq-agent",
  region: "@hq",
  fingerprint: "fp",
  status: "active",
  enrolledAt: "2026-12-01T00:00:00Z",
  online: true,
};

function renderState(row: AgentInfo) {
  render(<AgentSealingState agent={row} testId="agent-sealing-agent-1" />);
}

describe("AgentSealingState", () => {
  it("says nothing for an agent with a hybrid key", () => {
    renderState(agent);
    expect(screen.queryByTestId("agent-sealing-agent-1-key-update-needed")).toBeNull();
    expect(screen.queryByTestId("agent-sealing-agent-1-out-of-sync")).toBeNull();
  });

  it("shows the command for a read-only classic agent", () => {
    renderState({ ...agent, sealingKeyUpdateNeeded: true });
    expect(screen.getByTestId("agent-sealing-agent-1-key-update-needed")).toBeTruthy();
    expect(screen.getByTestId("agent-sealing-agent-1-rotate-command").textContent).toBe(
      "solidping agent keys rotate",
    );
  });

  it("shows an out-of-sync agent and a waiting one", () => {
    renderState({
      ...agent,
      sealingOutOfSync: true,
      nextRecipientFingerprint: "next",
      sealingSwitchAt: "2027-01-15T00:00:00Z",
    });
    expect(screen.getByTestId("agent-sealing-agent-1-out-of-sync")).toBeTruthy();
    expect(screen.getByTestId("agent-sealing-agent-1-waiting")).toBeTruthy();
    expect(screen.getByTestId("agent-sealing-agent-1-switch-date")).toBeTruthy();
  });
});
