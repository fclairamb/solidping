/**
 * @vitest-environment jsdom
 *
 * The secret encryption choice of the check form (spec 2026-11-08-01).
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render as rtlRender, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import "@/i18n";
import { TooltipProvider } from "@/components/ui/tooltip";
import { SecretEncryptionPanel } from "./secret-encryption";

// The info tooltip needs the app's TooltipProvider (set in main.tsx).
const render = (ui: ReactElement) => {
  const result = rtlRender(<TooltipProvider>{ui}</TooltipProvider>);
  return { ...result, rerender: (next: ReactElement) => result.rerender(<TooltipProvider>{next}</TooltipProvider>) };
};

afterEach(cleanup);

const base = {
  onModeChange: () => undefined,
  required: false,
  blocker: null,
  recipients: [],
  regions: ["@dc1"],
  storedSealed: false,
  switchedNotice: false,
  replacing: false,
  onReplace: () => undefined,
} as const;

describe("SecretEncryptionPanel", () => {
  it("shows the lock badge with the agent count in browser mode", () => {
    render(
      <SecretEncryptionPanel
        {...base}
        mode="browser"
        recipients={[
          { kind: "agent", region: "@dc1", agentName: "a", recipient: "age1a", fingerprint: "aa" },
          { kind: "agent", region: "@dc1", agentName: "b", recipient: "age1b", fingerprint: "bb" },
        ]}
      />,
    );
    expect(screen.getByTestId("sealed-secret-badge").textContent).toContain("@dc1 (2 agents)");
    expect(screen.getAllByTestId("sealed-secret-recipient")).toHaveLength(2);
  });

  it("says region key when the region uses a shared key", () => {
    render(
      <SecretEncryptionPanel
        {...base}
        mode="browser"
        recipients={[{ kind: "region", region: "@dc1", recipient: "age1r", fingerprint: "rr" }]}
      />,
    );
    expect(screen.getByTestId("sealed-secret-badge").textContent).toContain("region key");
  });

  it("blocks saving without recipients", () => {
    render(<SecretEncryptionPanel {...base} mode="browser" />);
    expect(screen.getByTestId("sealed-secret-no-recipient").textContent).toContain("@dc1");
  });

  it("is a compact signature-and-lock toggle with an info icon, not a two-button choice", () => {
    const modes: string[] = [];
    const { rerender } = render(
      <SecretEncryptionPanel {...base} mode="server" onModeChange={(m) => modes.push(m)} />,
    );
    // The old full-width choice and its label are gone.
    expect(screen.queryByTestId("secret-encryption-mode-server")).toBeNull();
    expect(screen.queryByTestId("secret-encryption-mode-browser")).toBeNull();
    expect(screen.queryByText("Secret encryption")).toBeNull();
    expect(screen.getByTestId("secret-encryption-info").getAttribute("aria-label")).toBe(
      "What is secret encryption?",
    );
    const toggle = screen.getByTestId("secret-encryption-toggle") as HTMLButtonElement;
    expect(toggle.getAttribute("aria-pressed")).toBe("false");
    expect(toggle.querySelectorAll("svg")).toHaveLength(2);
    toggle.click();
    rerender(<SecretEncryptionPanel {...base} mode="browser" onModeChange={(m) => modes.push(m)} />);
    expect(screen.getByTestId("secret-encryption-toggle").getAttribute("aria-pressed")).toBe("true");
    screen.getByTestId("secret-encryption-toggle").click();
    expect(modes).toEqual(["browser", "server"]);
  });

  it("disables turning browser encryption on, with its reason, on a shared region", () => {
    render(<SecretEncryptionPanel {...base} mode="server" blocker="sharedRegion" />);
    const toggle = screen.getByTestId("secret-encryption-toggle") as HTMLButtonElement;
    expect(toggle.disabled).toBe(true);
    expect(toggle.title).toContain("private locations");
  });

  it("offers Replace on a stored blob, and hides it while replacing", () => {
    let replaced = 0;
    const recipients = [{ kind: "region" as const, region: "@dc1", recipient: "age1r", fingerprint: "rr" }];
    const { rerender } = render(
      <SecretEncryptionPanel
        {...base}
        mode="browser"
        recipients={recipients}
        storedSealed
        onReplace={() => (replaced += 1)}
      />,
    );
    screen.getByTestId("sealed-secret-replace-button").click();
    expect(replaced).toBe(1);
    rerender(<SecretEncryptionPanel {...base} mode="browser" recipients={recipients} storedSealed replacing />);
    expect(screen.queryByTestId("sealed-secret-replace-button")).toBeNull();
  });

  it("locks the toggle on in a required org", () => {
    render(<SecretEncryptionPanel {...base} mode="browser" required />);
    const toggle = screen.getByTestId("secret-encryption-toggle") as HTMLButtonElement;
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    expect(toggle.disabled).toBe(true);
  });
});
