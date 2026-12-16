/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-03 §4: the "Audit event delivery" card.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import type { AuditStreamStatus, Integration } from "@/api/hooks";
import { AuditStreamStatusCard } from "./audit-stream-status-card";

const apiFetch = vi.fn();
vi.mock("@/api/client", async (orig) => ({
  ...(await orig<typeof import("@/api/client")>()),
  apiFetch: (...args: unknown[]) => apiFetch(...args),
}));

function integration(status?: Partial<AuditStreamStatus>, enabled = true): Integration {
  return {
    uid: "int-1",
    type: "webhook",
    name: "acme SIEM",
    enabled: true,
    isDefault: false,
    createdAt: "2026-12-16T09:00:00Z",
    updatedAt: "2026-12-16T09:00:00Z",
    auditStream: {
      enabled,
      categories: ["auth"],
      status: status
        ? { state: "active", consecutiveFailures: 0, nextAttemptAt: new Date().toISOString(), ...status }
        : undefined,
    },
  };
}

function renderCard(i: Integration, canManage = true) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AuditStreamStatusCard org="acme" integration={i} canManage={canManage} />
    </QueryClientProvider>,
  );
}

describe("AuditStreamStatusCard", () => {
  beforeEach(() => apiFetch.mockReset());
  afterEach(() => cleanup());

  it("shows a delivering stream with its backlog, capped at 1000+", () => {
    renderCard(
      integration({
        lastEventAt: new Date().toISOString(),
        pendingCount: 1000,
        oldestPendingAt: new Date().toISOString(),
      }),
    );
    expect(screen.getByTestId("audit-stream-state").getAttribute("data-state")).toBe("active");
    expect(screen.getByTestId("audit-stream-pending-count").textContent).toBe("1000+");
    expect(screen.queryByTestId("audit-stream-retry")).toBeNull();
    expect(screen.queryByTestId("audit-stream-error")).toBeNull();
  });

  it("shows a failing stream's error and the retry and skip actions", async () => {
    apiFetch.mockResolvedValue(undefined);
    renderCard(
      integration({
        state: "failing",
        consecutiveFailures: 7,
        failingSince: new Date().toISOString(),
        pendingCount: 12,
        lastError: {
          at: new Date().toISOString(),
          eventType: "member.invited",
          error: "status 500: boom",
          httpStatusCode: 500,
        },
      }),
    );
    expect(screen.getByTestId("audit-stream-state").getAttribute("data-state")).toBe("failing");
    expect(screen.getByTestId("audit-stream-error-message").textContent).toBe("status 500: boom");
    expect(screen.getByTestId("audit-stream-error").textContent).toContain("500");

    fireEvent.click(screen.getByTestId("audit-stream-retry"));
    await waitFor(() =>
      expect(apiFetch).toHaveBeenCalledWith(
        "/api/v1/orgs/acme/integrations/int-1/audit-stream/retry",
        { method: "POST" },
      ),
    );

    fireEvent.click(screen.getByTestId("audit-stream-skip"));
    fireEvent.click(await screen.findByTestId("audit-stream-skip-confirm"));
    await waitFor(() =>
      expect(apiFetch).toHaveBeenCalledWith(
        "/api/v1/orgs/acme/integrations/int-1/audit-stream/skip",
        { method: "POST" },
      ),
    );
  });

  it("explains a paused stream", () => {
    renderCard(integration({ state: "paused", pausedReason: "type_disabled_on_server" }));
    expect(screen.getByTestId("audit-stream-paused").textContent).toContain("disabled on this server");
  });

  it("sends a test event and shows the result, also before the stream is on", async () => {
    apiFetch.mockResolvedValueOnce({ success: true, statusCode: 204, durationMs: 12 });
    renderCard(integration(undefined, false));
    expect(screen.getByTestId("audit-stream-state").getAttribute("data-state")).toBe("off");
    fireEvent.click(screen.getByTestId("audit-stream-test"));
    expect((await screen.findByTestId("audit-stream-test-result")).textContent).toBe("204 OK · 12 ms");

    apiFetch.mockRejectedValueOnce(new Error("network down"));
    fireEvent.click(screen.getByTestId("audit-stream-test"));
    await waitFor(() =>
      expect(screen.getByTestId("audit-stream-test-result").textContent).toContain("network down"),
    );
  });

  it("hides the actions from a member", () => {
    renderCard(integration({ state: "failing", consecutiveFailures: 1 }), false);
    expect(screen.queryByTestId("audit-stream-test")).toBeNull();
    expect(screen.queryByTestId("audit-stream-retry")).toBeNull();
  });
});
