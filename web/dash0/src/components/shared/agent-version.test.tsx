/**
 * @vitest-environment jsdom
 *
 * Component test for the agent build-version comparison (spec
 * 2026-08-19-07). The negative assertion in "unknown, never drifted" is the
 * specific mistake the spec calls out — assert it explicitly, not just the
 * happy path.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";
import {
  AgentVersionCell,
  agentVersionState,
  isAgentOutdated,
  isAgentUnsupported,
  upgradeIgnoredHintKey,
} from "./agent-version";

afterEach(cleanup);

describe("agentVersionState", () => {
  it("is match when both sides report the same version", () => {
    expect(agentVersionState("0.17.0", "0.17.0")).toBe("match");
  });

  it("is drifted when the versions genuinely differ", () => {
    expect(agentVersionState("0.16.2", "0.17.0")).toBe("drifted");
  });

  it("is unknown, NEVER drifted, when the agent has never reported (null)", () => {
    expect(agentVersionState(null, "0.17.0")).toBe("unknown");
    expect(agentVersionState(undefined, "0.17.0")).toBe("unknown");
  });

  it("is unknown when the server's own version has not loaded yet", () => {
    expect(agentVersionState("0.17.0", undefined)).toBe("unknown");
  });

  it("is unknown when neither side is known", () => {
    expect(agentVersionState(null, null)).toBe("unknown");
  });
});

describe("AgentVersionCell", () => {
  it("renders a matching version as plain text, no badge", () => {
    render(<AgentVersionCell agentVersion="0.17.0" serverVersion="0.17.0" data-testid="v" />);

    const cell = screen.getByTestId("v");
    expect(cell.getAttribute("data-agent-version")).toBe("match");
    expect(cell.textContent).toBe("0.17.0");
    expect(screen.queryByText("Drifted")).toBeNull();
  });

  it("renders a genuine mismatch with the Drifted badge", () => {
    render(<AgentVersionCell agentVersion="0.16.2" serverVersion="0.17.0" data-testid="v" />);

    const cell = screen.getByTestId("v");
    expect(cell.getAttribute("data-agent-version")).toBe("drifted");
    expect(cell.textContent).toContain("0.16.2");
    expect(screen.getByText("Drifted")).toBeTruthy();
  });

  it("renders Unsupported instead of Drifted below the minimum (spec 2026-11-26-04)", () => {
    render(
      <AgentVersionCell
        agentVersion="0.1.0"
        serverVersion="0.17.0"
        supported={false}
        data-testid="v"
      />
    );

    expect(screen.getByTestId("v-unsupported").textContent).toBe("Unsupported");
    expect(screen.queryByText("Drifted")).toBeNull();
  });

  it("renders Drifted, not Unsupported, above the minimum", () => {
    render(<AgentVersionCell agentVersion="0.16.2" serverVersion="0.17.0" supported data-testid="v" />);

    expect(screen.getByText("Drifted")).toBeTruthy();
    expect(screen.queryByTestId("v-unsupported")).toBeNull();
  });

  it("renders null as unknown even when flagged unsupported", () => {
    render(<AgentVersionCell agentVersion={null} serverVersion="0.17.0" supported={false} data-testid="v" />);

    expect(screen.getByTestId("v").getAttribute("data-agent-version")).toBe("unknown");
    expect(screen.queryByTestId("v-unsupported")).toBeNull();
  });

  it("renders Outdated, not Drifted, below the minimum agent version (issue #1177)", () => {
    render(
      <AgentVersionCell
        agentVersion="0.50.0"
        serverVersion="0.60.0"
        outdated
        minVersion="0.54.0"
        data-testid="v"
      />
    );

    expect(screen.getByTestId("v-outdated").textContent).toBe("Outdated");
    expect(screen.queryByText("Drifted")).toBeNull();
    expect(screen.getByTestId("v").getAttribute("data-agent-version")).toBe("outdated");
  });

  it("renders Outdated for an agent that never reported a version", () => {
    render(<AgentVersionCell agentVersion={null} serverVersion="0.60.0" outdated data-testid="v" />);

    expect(screen.getByTestId("v-outdated")).toBeTruthy();
  });

  it("lets Unsupported win over Outdated", () => {
    render(
      <AgentVersionCell agentVersion="0.1.0" serverVersion="0.60.0" supported={false} outdated data-testid="v" />
    );

    expect(screen.getByTestId("v-unsupported")).toBeTruthy();
    expect(screen.queryByTestId("v-outdated")).toBeNull();
  });

  it("renders no Outdated badge when the flag is off", () => {
    render(<AgentVersionCell agentVersion="0.60.0" serverVersion="0.60.0" data-testid="v" />);

    expect(screen.queryByTestId("v-outdated")).toBeNull();
  });

  it("renders a pinned drifted agent with Drifted plus Pinned (spec 2026-11-22-04)", () => {
    render(
      <AgentVersionCell agentVersion="0.16.2" serverVersion="0.17.0" pinned data-testid="v" />
    );

    const cell = screen.getByTestId("v");
    expect(cell.getAttribute("data-agent-version")).toBe("drifted");
    expect(screen.getByText("Drifted")).toBeTruthy();
    expect(screen.getByTestId("v-pinned").textContent).toBe("Pinned");
  });

  it("shows no Pinned label on an unpinned drifted agent, nor on a pinned matching one", () => {
    render(<AgentVersionCell agentVersion="0.16.2" serverVersion="0.17.0" data-testid="v" />);
    expect(screen.queryByTestId("v-pinned")).toBeNull();
    cleanup();

    render(
      <AgentVersionCell agentVersion="0.17.0" serverVersion="0.17.0" pinned data-testid="v" />
    );
    expect(screen.queryByTestId("v-pinned")).toBeNull();
  });

  it("renders null as unknown, NEVER as drifted — the regression this spec calls out", () => {
    render(<AgentVersionCell agentVersion={null} serverVersion="0.17.0" data-testid="v" />);

    const cell = screen.getByTestId("v");
    expect(cell.getAttribute("data-agent-version")).toBe("unknown");
    expect(cell.textContent).toBe("unknown");
    expect(screen.queryByText("Drifted")).toBeNull();
  });

  it("never uses destructive red for a drift warning — it is advisory, not an error", () => {
    render(<AgentVersionCell agentVersion="0.16.2" serverVersion="0.17.0" data-testid="v" />);

    const badge = screen.getByText("Drifted");
    expect(badge.className).not.toContain("destructive");
  });
});

describe("AgentVersionCell self-update (spec 2026-12-01-05)", () => {
  it("shows self-updated with the image version next to a matching version", () => {
    render(
      <AgentVersionCell
        agentVersion="0.17.0"
        serverVersion="0.17.0"
        selfUpdated
        imageVersion="0.16.0"
        data-testid="v"
      />
    );

    expect(screen.getByTestId("v").getAttribute("data-agent-version")).toBe("match");
    expect(screen.getByTestId("v-self-updated").textContent).toBe("self-updated, image v0.16.0");
  });

  it("shows no self-update note on the image's own binary", () => {
    render(<AgentVersionCell agentVersion="0.17.0" serverVersion="0.17.0" data-testid="v" />);
    expect(screen.queryByTestId("v-self-updated")).toBeNull();
  });

  it("shows the runtime-specific fix when an upgrade was ignored", () => {
    render(
      <AgentVersionCell
        agentVersion="0.16.2"
        serverVersion="0.17.0"
        runtime="kubernetes"
        upgradeIgnored
        data-testid="v"
      />
    );

    const hint = screen.getByTestId("v-upgrade-ignored");
    expect(hint.getAttribute("data-agent-runtime")).toBe("kubernetes");
    expect(hint.textContent).toContain("imagePullPolicy: Always");
    cleanup();

    render(
      <AgentVersionCell
        agentVersion="0.16.2"
        serverVersion="0.17.0"
        runtime="docker"
        upgradeIgnored
        data-testid="v"
      />
    );
    expect(screen.getByTestId("v-upgrade-ignored").textContent).toContain("SP_AGENT_SELF_UPDATE=true");
  });

  it("shows no fix for a pinned agent, whose drift is deliberate", () => {
    render(
      <AgentVersionCell
        agentVersion="0.16.2"
        serverVersion="0.17.0"
        pinned
        upgradeIgnored
        data-testid="v"
      />
    );
    expect(screen.queryByTestId("v-upgrade-ignored")).toBeNull();
  });

  it("maps each runtime to its fix", () => {
    expect(upgradeIgnoredHintKey("docker")).toBe("agentVersion.upgradeIgnoredContainer");
    expect(upgradeIgnoredHintKey("podman")).toBe("agentVersion.upgradeIgnoredContainer");
    expect(upgradeIgnoredHintKey("kubernetes")).toBe("agentVersion.upgradeIgnoredKubernetes");
    expect(upgradeIgnoredHintKey("binary")).toBe("agentVersion.upgradeIgnoredBinary");
    expect(upgradeIgnoredHintKey(null)).toBe("agentVersion.upgradeIgnoredBinary");
  });
});

describe("isAgentOutdated", () => {
  it("flags an active, drifted, unpinned agent", () => {
    expect(isAgentOutdated({ status: "active", version: "0.49.3" }, "0.55.0")).toBe(true);
    expect(isAgentOutdated({ status: "active", version: "0.49.3", description: null }, "0.55.0")).toBe(true);
    const running = (software: string) => ({ status: "active", version: "0.1.0", description: { software } });
    expect(isAgentOutdated(running("solidping"), "0.55.0")).toBe(true);
    // Another program: its versions are its own.
    expect(isAgentOutdated(running("esp32-agent"), "0.55.0")).toBe(false);
  });

  it("never flags matching, unknown, pinned or revoked agents", () => {
    expect(isAgentOutdated({ status: "active", version: "0.55.0" }, "0.55.0")).toBe(false);
    expect(isAgentOutdated({ status: "active", version: null }, "0.55.0")).toBe(false);
    expect(isAgentOutdated({ status: "active", version: "0.49.3" }, undefined)).toBe(false);
    expect(
      isAgentOutdated({ status: "active", version: "0.49.3", versionPinned: true }, "0.55.0")
    ).toBe(false);
    expect(isAgentOutdated({ status: "revoked", version: "0.49.3" }, "0.55.0")).toBe(false);
  });
});

describe("isAgentUnsupported", () => {
  it("flags an active agent below the supported window", () => {
    expect(isAgentUnsupported({ status: "active", versionSupported: false })).toBe(true);
  });

  it("does not flag supported, unknown or revoked agents", () => {
    expect(isAgentUnsupported({ status: "active", versionSupported: true })).toBe(false);
    expect(isAgentUnsupported({ status: "active" })).toBe(false);
    expect(isAgentUnsupported({ status: "revoked", versionSupported: false })).toBe(false);
  });
});
