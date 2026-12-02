/**
 * @vitest-environment jsdom
 *
 * The "Rotate key" action of an agent (issue #1177 part B): disabled, with
 * its reason, whenever the API would answer 409.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";
import type { AgentInfo } from "@/api/hooks";
import { AgentRotateKeyAction } from "./agent-rotate-key";
import { rotateKeyDisabledReason } from "./agent-rotate-key-reason";

afterEach(cleanup);

const agent: AgentInfo = {
  uid: "agent-1",
  name: "hq-agent",
  region: "@hq",
  fingerprint: "fp",
  recipientFingerprint: "abcd",
  status: "active",
  enrolledAt: "2026-12-01T00:00:00Z",
  online: true,
  canRotateKey: true,
};

describe("rotateKeyDisabledReason", () => {
  it("is available for a connected agent that can rotate", () => {
    expect(rotateKeyDisabledReason(agent)).toBeNull();
  });

  it("names why it is not", () => {
    expect(rotateKeyDisabledReason({ ...agent, status: "revoked" })).toBe("revoked");
    expect(rotateKeyDisabledReason({ ...agent, online: false })).toBe("offline");
    expect(rotateKeyDisabledReason({ ...agent, canRotateKey: false })).toBe("cannotRotate");
    expect(rotateKeyDisabledReason({ ...agent, canRotateKey: undefined })).toBe("cannotRotate");
    expect(rotateKeyDisabledReason({ ...agent, previousRecipientFingerprint: "old" })).toBe(
      "inProgress",
    );
  });
});

function renderAction(row: AgentInfo, variant?: "icon" | "button") {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AgentRotateKeyAction org="acme" agent={row} variant={variant} />
    </QueryClientProvider>,
  );

  return screen.getByTestId("agent-rotate-key-button") as HTMLButtonElement;
}

describe("AgentRotateKeyAction", () => {
  it("is enabled for an agent that can rotate", () => {
    expect(renderAction(agent).disabled).toBe(false);
  });

  it("is disabled with the CLI hint for an agent without rotate-key", () => {
    const button = renderAction({ ...agent, canRotateKey: false }, "button");

    expect(button.disabled).toBe(true);
    expect(button.getAttribute("data-disabled-reason")).toBe("cannotRotate");
    expect(screen.getByTestId("agent-rotate-key-reason").textContent).toContain(
      "solidping agent keys rotate",
    );
    expect(screen.getByTestId("agent-rotate-key-wrapper-agent-1").getAttribute("title")).toContain(
      "solidping agent keys rotate",
    );
  });

  it("is disabled for an offline agent", () => {
    expect(renderAction({ ...agent, online: false }).disabled).toBe(true);
  });
});
