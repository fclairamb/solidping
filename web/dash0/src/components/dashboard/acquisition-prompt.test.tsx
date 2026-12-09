/**
 * @vitest-environment jsdom
 *
 * Issue 1233: who is asked, and what an answer or a dismissal records.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";

const mutate = vi.fn();
const submit = vi.fn();
let uiState: Record<string, unknown> | null = null;
let deploymentMode: "saas" | "self-hosted" = "saas";
let user: { isDemo?: boolean; isAdmin?: boolean; email: string } = { email: "alice@acme.com" };

vi.mock("@/api/public-config", () => ({
  useAcquisitionContactUrl: () => "https://contact.solidping.io",
  useDeploymentMode: () => deploymentMode,
}));
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ user }) }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (k: string) => k }) }));
vi.mock("@/api/hooks", () => ({
  useUiState: () => ({ data: uiState, isPending: false }),
  useSetUiState: () => ({ mutate }),
}));
vi.mock("@/lib/acquisition", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/acquisition")>()),
  submitAcquisition: (...args: unknown[]) => submit(...args),
}));

import { AcquisitionPrompt, AcquisitionPromptCard } from "./acquisition-prompt";

describe("AcquisitionPrompt", () => {
  beforeEach(() => {
    uiState = null;
    deploymentMode = "saas";
    user = { email: "alice@acme.com" };
    mutate.mockClear();
    submit.mockClear();
  });
  afterEach(cleanup);

  it("shows to a SaaS member once the org has a check", () => {
    const onVisible = vi.fn();
    render(<AcquisitionPrompt totalChecks={1} onVisibleChange={onVisible} />);
    expect(screen.getByTestId("acquisition-prompt")).toBeTruthy();
    expect(onVisible).toHaveBeenLastCalledWith(true);
  });

  it("stays hidden for a self-hosted member who is not an admin", () => {
    deploymentMode = "self-hosted";
    render(<AcquisitionPrompt totalChecks={3} />);
    expect(screen.queryByTestId("acquisition-prompt")).toBeNull();
  });

  it("shows to a self-hosted admin", () => {
    deploymentMode = "self-hosted";
    user = { email: "bob@acme.com", isAdmin: true };
    render(<AcquisitionPrompt totalChecks={3} />);
    expect(screen.getByTestId("acquisition-prompt")).toBeTruthy();
  });

  it("records a dismissal and posts nothing", () => {
    render(<AcquisitionPrompt totalChecks={1} />);
    fireEvent.click(screen.getByTestId("acquisition-prompt-close"));
    expect(mutate).toHaveBeenCalledWith(expect.objectContaining({ dismissed: true }));
    expect(submit).not.toHaveBeenCalled();
    expect(screen.queryByTestId("acquisition-prompt")).toBeNull();
  });

  it("never shows again after an answer", () => {
    uiState = { source: "github", at: "2026-12-08T00:00:00Z" };
    render(<AcquisitionPrompt totalChecks={1} />);
    expect(screen.queryByTestId("acquisition-prompt")).toBeNull();
  });
});

describe("AcquisitionPromptCard", () => {
  afterEach(cleanup);

  it("sends the chosen answer with the free text of Other", () => {
    const onSubmit = vi.fn();
    render(<AcquisitionPromptCard initialSource="other" onSubmit={onSubmit} />);
    fireEvent.change(screen.getByTestId("acquisition-prompt-other"), {
      target: { value: "a meetup" },
    });
    fireEvent.click(screen.getByTestId("acquisition-prompt-submit"));
    expect(onSubmit).toHaveBeenCalledWith("other", "a meetup", "");
  });

  it("sends the optional details", () => {
    const onSubmit = vi.fn();
    render(<AcquisitionPromptCard initialSource="github" onSubmit={onSubmit} />);
    fireEvent.change(screen.getByTestId("acquisition-prompt-details"), {
      target: { value: "Looking for a Kuma replacement" },
    });
    fireEvent.click(screen.getByTestId("acquisition-prompt-submit"));
    expect(onSubmit).toHaveBeenCalledWith("github", "", "Looking for a Kuma replacement");
  });

  it("cannot be sent without an answer", () => {
    const onSubmit = vi.fn();
    render(<AcquisitionPromptCard onSubmit={onSubmit} />);
    const button = screen.getByTestId("acquisition-prompt-submit") as HTMLButtonElement;
    expect(button.disabled).toBe(true);
  });
});
