/**
 * @vitest-environment jsdom
 *
 * The agent system cell (spec 2026-12-09-01): known, partial and unknown.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";
import { AgentSystemCell, agentSystemLabel, agentWrapperLabel } from "./agent-system";

afterEach(cleanup);

describe("agentSystemLabel", () => {
  it("joins os and arch", () => {
    expect(agentSystemLabel({ os: "linux", arch: "arm64" })).toBe("linux/arm64");
  });

  it("copes with a partial or missing report", () => {
    expect(agentSystemLabel({ os: "linux" })).toBe("linux");
    expect(agentSystemLabel(null)).toBe("");
    expect(agentSystemLabel(undefined)).toBe("");
  });
});

describe("agentWrapperLabel", () => {
  const translate = (key: string) => (key === "agentSystem.wrappers.android" ? "Android app" : key);

  it("translates a known wrapper and adds its version", () => {
    expect(agentWrapperLabel({ name: "android", version: "0.2.1" }, translate)).toBe(
      "Android app 0.2.1"
    );
  });

  it("shows an unknown wrapper as reported", () => {
    expect(agentWrapperLabel({ name: "acme-box" }, translate)).toBe("acme-box");
  });

  it("is empty without a wrapper", () => {
    expect(agentWrapperLabel(null, translate)).toBe("");
    expect(agentWrapperLabel(undefined, translate)).toBe("");
  });
});

describe("AgentSystemCell", () => {
  it("adds the wrapping app after os/arch", () => {
    render(
      <AgentSystemCell
        system={{ os: "android", arch: "arm64", wrapper: { name: "android", version: "0.2.1" } }}
        data-testid="sys"
      />
    );
    expect(screen.getByTestId("sys").textContent).toBe("android/arm64 · Android app 0.2.1");
    expect(screen.getByTestId("sys-wrapper").textContent).toBe(" · Android app 0.2.1");
  });

  it("shows os/arch for a full report", () => {
    render(
      <AgentSystemCell
        system={{ os: "linux", arch: "arm64", kernel: "6.1.0", osName: "Debian", cpus: 4 }}
        data-testid="sys"
      />
    );
    expect(screen.getByTestId("sys").textContent).toBe("linux/arm64");
  });

  it("shows a partial report without details", () => {
    render(<AgentSystemCell system={{ os: "darwin", arch: "arm64" }} data-testid="sys" />);
    expect(screen.getByTestId("sys").textContent).toBe("darwin/arm64");
  });

  it("is unknown when never reported", () => {
    render(<AgentSystemCell system={null} data-testid="sys" />);
    expect(screen.getByTestId("sys").textContent).toBe("unknown");
  });
});
