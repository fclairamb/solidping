// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import "@/i18n";

import { ResendConfirmation } from "./resend-confirmation";

const fetchMock = vi.fn<typeof fetch>();

function show(justSent: boolean) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ResendConfirmation email="alice@acme.com" justSent={justSent} />
    </QueryClientProvider>,
  );
}

const button = () => screen.getByTestId("resend-confirmation-button") as HTMLButtonElement;
const status = () => screen.getByTestId("resend-confirmation-status").textContent;
const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

describe("ResendConfirmation", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", fetchMock);
  });
  afterEach(() => {
    cleanup();
    fetchMock.mockReset();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("counts down from 60 s after a sign-up, then can be used", async () => {
    show(true);
    expect(button().disabled).toBe(true);
    expect(button().textContent).toContain("60");

    await advance(1000);
    expect(button().textContent).toContain("59");

    await advance(59_000);
    expect(button().disabled).toBe(false);
    expect(button().textContent).toBe("Send it again");
  });

  it("starts enabled at sign-in, sends to the address, then waits", async () => {
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ message: "ok" }), { status: 200 }));
    show(false);
    expect(button().disabled).toBe(false);
    expect(status()).toBe("");

    fireEvent.click(button());
    await advance(0);

    expect(fetchMock.mock.calls[0][0]).toContain("/api/v1/auth/resend-confirmation");
    expect(fetchMock.mock.calls[0][1]?.body).toBe(JSON.stringify({ email: "alice@acme.com" }));
    expect(status()).toContain("alice@acme.com");
    expect(button().disabled).toBe(true);
    expect(button().textContent).toContain("60");
  });

  it("restarts the countdown from Retry-After on a 429", async () => {
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ title: "Server sentence", code: "RATE_LIMITED" }), {
        status: 429,
        headers: { "Retry-After": "30" },
      }),
    );
    show(false);
    fireEvent.click(button());
    await advance(0);

    expect(status()).toBe("Too many attempts. Wait a minute, then try again.");
    expect(button().textContent).toContain("30");
  });

  it("can be used again at once after another failure", async () => {
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ title: "Broken", code: "INTERNAL_ERROR" }), { status: 500 }));
    show(false);
    fireEvent.click(button());
    await advance(0);

    expect(status()).toBe("Broken");
    expect(button().disabled).toBe(false);
  });
});
