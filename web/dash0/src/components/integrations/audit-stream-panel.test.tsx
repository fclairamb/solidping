/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-03: the "Audit events" panel and the request headers of the
 * webhook form.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import type { Integration } from "@/api/hooks";
import { DEFAULT_AUDIT_STREAM_CATEGORIES } from "@/lib/audit-stream";
import { AuditStreamPanel } from "./audit-stream-panel";
import { IntegrationForm, type IntegrationFormState } from "./integration-form";

// The form's chat-URL hint reads the route params; no router in a unit test.
vi.mock("@tanstack/react-router", () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useParams: () => ({}),
}));

function renderForm(props: Partial<Parameters<typeof IntegrationForm>[0]> = {}) {
  const onChange = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <IntegrationForm type="webhook" initial={null} onChange={onChange} canManage {...props} />
    </QueryClientProvider>,
  );
  const last = () => onChange.mock.calls.at(-1)?.[0] as IntegrationFormState;
  return { onChange, last };
}

const savedWebhook: Integration = {
  uid: "0b0c6f8e-0000-0000-0000-000000000001",
  type: "webhook",
  name: "acme SIEM",
  enabled: true,
  isDefault: false,
  settings: { url: "https://siem.acme.example/hook", headers: { "X-Tenant": "acme" } },
  secretHeaderNames: ["Authorization"],
  auditStream: { enabled: true, categories: ["auth"] },
  createdAt: "2026-12-16T09:00:00Z",
  updatedAt: "2026-12-16T09:00:00Z",
};

describe("Audit events panel", () => {
  afterEach(() => cleanup());

  it("is off by default and pre-checks the default categories on first enable", () => {
    const { last } = renderForm();
    expect(last().auditStream).toEqual({ enabled: false, categories: [] });
    expect(screen.queryByTestId("audit-stream-category-auth")).toBeNull();

    fireEvent.click(screen.getByTestId("audit-stream-enabled"));

    expect(last().auditStream?.enabled).toBe(true);
    expect(last().auditStream?.categories).toEqual([...DEFAULT_AUDIT_STREAM_CATEGORIES]);
    expect(screen.getByTestId("audit-stream-category-auth").getAttribute("data-state")).toBe("checked");
    expect(screen.getByTestId("audit-stream-category-check").getAttribute("data-state")).toBe("unchecked");
    expect(screen.getByTestId("audit-stream-both-note")).toBeTruthy();
    expect(last().isValid).toBe(true);
  });

  it("refuses to save with no category checked", () => {
    const { last } = renderForm();
    fireEvent.click(screen.getByTestId("audit-stream-enabled"));
    fireEvent.click(screen.getByTestId("audit-stream-group-security-none"));

    expect(last().auditStream?.categories).toEqual([]);
    expect(last().isValid).toBe(false);
    expect(screen.getByTestId("audit-stream-categories-error")).toBeTruthy();

    fireEvent.click(screen.getByTestId("audit-stream-group-operations-all"));
    fireEvent.click(screen.getByTestId("audit-stream-category-region"));
    expect(last().auditStream?.categories).toEqual([
      "check",
      "incident",
      "statuspage",
      "status_update",
      "discovery",
    ]);
    expect(last().isValid).toBe(true);
  });

  it("is not shown to a member who cannot manage the integration", () => {
    renderForm({ canManage: false });
    expect(screen.queryByTestId("audit-stream-panel")).toBeNull();
  });

  it("asks in the page before turning a saved stream off", () => {
    const { last } = renderForm({ initial: savedWebhook });
    fireEvent.click(screen.getByTestId("audit-stream-enabled"));
    expect(screen.getByTestId("audit-stream-disable-confirm")).toBeTruthy();
    expect(last().auditStream?.enabled).toBe(true);

    fireEvent.click(screen.getByTestId("audit-stream-disable-confirm-no"));
    expect(screen.queryByTestId("audit-stream-disable-confirm")).toBeNull();
    expect(last().auditStream?.enabled).toBe(true);

    fireEvent.click(screen.getByTestId("audit-stream-enabled"));
    fireEvent.click(screen.getByTestId("audit-stream-disable-confirm-yes"));
    expect(last().auditStream).toEqual({ enabled: false, categories: ["auth"] });

    // Turning it back on asks nothing and keeps the selection.
    fireEvent.click(screen.getByTestId("audit-stream-enabled"));
    expect(last().auditStream).toEqual({ enabled: true, categories: ["auth"] });
  });

  it("renders nothing for a type that cannot stream", () => {
    const { container } = render(
      <AuditStreamPanel type="slack" value={{ enabled: false, categories: [] }} onChange={() => {}} />,
    );
    expect(container.innerHTML).toBe("");
  });
});

describe("Webhook request headers", () => {
  afterEach(() => cleanup());

  it("splits rows between headers and secretHeaders", () => {
    const { last } = renderForm();
    fireEvent.click(screen.getByTestId("webhook-header-add"));
    fireEvent.change(screen.getByTestId("webhook-header-name-0"), { target: { value: "X-Tenant" } });
    fireEvent.change(screen.getByTestId("webhook-header-value-0"), { target: { value: "acme" } });
    fireEvent.click(screen.getByTestId("webhook-header-add"));
    fireEvent.change(screen.getByTestId("webhook-header-name-1"), { target: { value: "Authorization" } });
    // A credential-looking name pre-checks "Secret".
    expect(screen.getByTestId("webhook-header-secret-1").getAttribute("data-state")).toBe("checked");
    expect(screen.getByTestId("webhook-header-value-1")).toHaveProperty("type", "password");
    fireEvent.change(screen.getByTestId("webhook-header-value-1"), { target: { value: "Splunk t0k" } });

    expect(last().settings.headers).toEqual({ "X-Tenant": "acme" });
    expect(last().settings.secretHeaders).toEqual({ Authorization: "Splunk t0k" });
    expect(last().isValid).toBe(true);

    // Unchecking "Secret" moves the row to the plain headers.
    fireEvent.click(screen.getByTestId("webhook-header-secret-1"));
    expect(last().settings.headers).toEqual({ "X-Tenant": "acme", Authorization: "Splunk t0k" });
    expect(last().settings.secretHeaders).toBeUndefined();
  });

  it("refuses the signing headers inline", () => {
    const { last } = renderForm();
    fireEvent.click(screen.getByTestId("webhook-header-add"));
    fireEvent.change(screen.getByTestId("webhook-header-name-0"), { target: { value: "Webhook-Signature" } });
    expect(screen.getByTestId("webhook-header-error-0")).toBeTruthy();
    expect(last().isValid).toBe(false);
  });

  it("shows a stored secret by name and keeps it untouched", () => {
    const { last } = renderForm({ initial: savedWebhook, channelUid: undefined });
    expect((screen.getByTestId("webhook-header-name-1") as HTMLInputElement).value).toBe("Authorization");
    expect((screen.getByTestId("webhook-header-value-1") as HTMLInputElement).value).toBe("");
    expect(screen.getByTestId("webhook-header-stored-1")).toBeTruthy();
    expect(last().settings).not.toHaveProperty("secretHeaders");

    // Adding a header sends the stored one with an empty value (kept).
    fireEvent.click(screen.getByTestId("webhook-header-add"));
    fireEvent.change(screen.getByTestId("webhook-header-name-2"), { target: { value: "X-Api-Key" } });
    fireEvent.change(screen.getByTestId("webhook-header-value-2"), { target: { value: "k" } });
    expect(last().settings.secretHeaders).toEqual({ Authorization: "", "X-Api-Key": "k" });

    // Removing the stored one leaves it out.
    fireEvent.click(screen.getByTestId("webhook-header-remove-1"));
    expect(last().settings.secretHeaders).toEqual({ "X-Api-Key": "k" });
  });
});
