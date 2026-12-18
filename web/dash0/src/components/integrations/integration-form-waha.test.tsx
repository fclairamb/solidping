/**
 * @vitest-environment jsdom
 *
 * Issue #1445: the WAHA (self-hosted WhatsApp) integration form. The four
 * settings fields, the API key as a secret input, the visible ban warning and
 * the client-side required-field guard.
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
      <IntegrationForm type="waha" initial={initial} onChange={onChange} />
    </QueryClientProvider>,
  );
  const last = () => onChange.mock.calls.at(-1)?.[0] as Change;
  return { last };
}

describe("IntegrationForm waha", () => {
  afterEach(() => cleanup());

  it("renders the fields and the ban warning, and blocks save until server and chat are set", async () => {
    const { last } = renderForm(null);

    expect(last().isValid).toBe(false);
    expect(last().isDefault).toBe(true);

    const url = (await screen.findByTestId("ch-url")) as HTMLInputElement;
    const apiKey = screen.getByTestId("ch-waha-api-key") as HTMLInputElement;
    const session = screen.getByTestId("ch-waha-session") as HTMLInputElement;
    const chatId = screen.getByTestId("ch-waha-chat-id") as HTMLInputElement;

    expect(apiKey.type).toBe("password");
    expect(session.placeholder).toBe("default");
    expect(url.placeholder).toBe("https://waha.example.com");

    const warning = screen.getByTestId("waha-ban-warning");
    expect(warning.textContent).toContain("unofficial WhatsApp client");
    expect(warning.textContent).toContain("ban the number");
    expect(warning.textContent).toContain("dedicated number");

    expect(screen.getByText(/GET \/api\/\{session\}\/groups/)).toBeTruthy();

    fireEvent.change(url, { target: { value: "https://waha.example.com" } });
    expect(last().isValid).toBe(false);

    fireEvent.change(chatId, { target: { value: "+33 6 12 34 56 78" } });
    expect(last().isValid).toBe(true);
    expect(last().settings).toMatchObject({
      server_url: "https://waha.example.com",
      chat_id: "+33 6 12 34 56 78",
    });

    fireEvent.change(apiKey, { target: { value: "waha-key" } });
    fireEvent.change(session, { target: { value: "ops" } });
    expect(last().settings).toMatchObject({
      server_url: "https://waha.example.com",
      api_key: "waha-key",
      session: "ops",
      chat_id: "+33 6 12 34 56 78",
    });
  });

  it("shows a stored API key as a pill and keeps it out of the form state", async () => {
    const stored = {
      uid: "c1",
      name: "WhatsApp",
      type: "waha",
      enabled: true,
      isDefault: false,
      settings: {
        server_url: "https://waha.example.com",
        chat_id: "12036316998084335@g.us",
        session: "default",
      },
      settingsPrivateKeys: ["api_key"],
    } as unknown as Integration;

    const { last } = renderForm(stored);

    const apiKey = (await screen.findByTestId("ch-waha-api-key")) as HTMLInputElement;
    expect(apiKey.value).toBe("");
    expect(screen.getByTestId("ch-waha-api-key-stored")).toBeTruthy();
    expect(last().isValid).toBe(true);
    expect(last().settings).not.toHaveProperty("api_key");
  });
});
