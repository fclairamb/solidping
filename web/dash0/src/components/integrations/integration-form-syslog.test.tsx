/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-06 §4: the syslog audit destination form. The host is
 * required, the client key is a write-only secret (sealed on the server,
 * shown as a pill once stored), plain TCP warns that events travel in clear,
 * and a preview shows the line the receiver gets.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import type { Integration } from "@/api/hooks";
import { IntegrationForm } from "./integration-form";

type Change = { settings: Record<string, unknown>; isValid: boolean; isDefault: boolean };

function renderForm(initial: Integration | null) {
  const onChange = vi.fn();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <IntegrationForm type="syslog" initial={initial} onChange={onChange} />
    </QueryClientProvider>,
  );
  const last = () => onChange.mock.calls.at(-1)?.[0] as Change;
  return { last };
}

describe("IntegrationForm syslog", () => {
  afterEach(() => cleanup());

  it("needs a host, writes the settings and previews the line", async () => {
    const { last } = renderForm(null);

    expect(last().isValid).toBe(false);
    expect(last().isDefault).toBe(false);
    expect(screen.queryByTestId("syslog-cleartext-warning")).toBeNull();
    expect((screen.getByTestId("ch-syslog-port") as HTMLInputElement).placeholder).toBe("6514");

    fireEvent.change(await screen.findByTestId("ch-syslog-host"), { target: { value: "siem.acme.com" } });
    fireEvent.change(screen.getByTestId("ch-syslog-port"), { target: { value: "1514" } });
    fireEvent.change(screen.getByTestId("ch-syslog-app-name"), { target: { value: "acme-audit" } });
    fireEvent.change(screen.getByTestId("ch-syslog-hostname"), { target: { value: "sp1" } });

    expect(last().isValid).toBe(true);
    expect(last().settings).toMatchObject({ host: "siem.acme.com", port: 1514, appName: "acme-audit" });
    expect(screen.getByTestId("syslog-preview").textContent).toContain("<109>1 2026-12-16T09:12:44.512000Z sp1 acme-audit - member.invited - {");

    fireEvent.change(screen.getByTestId("ch-syslog-port"), { target: { value: "" } });
    expect(last().settings).not.toHaveProperty("port");
  });

  it("keeps the client key write-only", async () => {
    const { last } = renderForm(null);

    const key = await screen.findByTestId("ch-syslog-client-key");
    expect(key.tagName).toBe("TEXTAREA");
    expect(screen.queryByTestId("ch-syslog-client-key-stored")).toBeNull();

    fireEvent.change(key, { target: { value: "-----BEGIN PRIVATE KEY-----" } });
    expect(last().settings.clientKey).toBe("-----BEGIN PRIVATE KEY-----");

    fireEvent.change(key, { target: { value: "" } });
    expect(last().settings).not.toHaveProperty("clientKey");
  });

  it("shows a stored key as a pill and warns about plain TCP", async () => {
    const stored = {
      uid: "c1",
      name: "SIEM",
      type: "syslog",
      enabled: true,
      isDefault: false,
      settings: { host: "siem.acme.com", caCertificate: "-----BEGIN CERTIFICATE-----" },
      settingsPrivateKeys: ["clientKey"],
    } as unknown as Integration;
    renderForm(stored);

    expect(await screen.findByTestId("ch-syslog-client-key-stored")).toBeTruthy();
    expect((screen.getByTestId("ch-syslog-client-key") as HTMLTextAreaElement).value).toBe("");
    cleanup();

    renderForm({ ...stored, settings: { host: "siem.acme.com", transport: "tcp" } } as Integration);
    expect(await screen.findByTestId("syslog-cleartext-warning")).toBeTruthy();
    expect(screen.queryByTestId("ch-syslog-client-key")).toBeNull();
    expect((screen.getByTestId("ch-syslog-port") as HTMLInputElement).placeholder).toBe("514");
  });
});
