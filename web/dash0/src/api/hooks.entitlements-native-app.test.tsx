/**
 * @vitest-environment jsdom
 *
 * The app stores restrict links to a payment outside the app: inside a
 * SolidPing app, no screen may get the link to the paid plans.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { PropsWithChildren } from "react";

const entitlements = {
  limits: {},
  source: "default",
  stale: false,
  upgradeUrl: "https://billing.acme.com/up#bt=x",
  contactUrl: "mailto:contact@acme.com",
};

vi.mock("./client", () => ({
  apiFetch: () => Promise.resolve(entitlements),
  getToken: () => "test-token",
}));

const { useEntitlements } = await import("./hooks");

async function load() {
  const client = new QueryClient();
  const wrapper = ({ children }: PropsWithChildren) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const { result } = renderHook(() => useEntitlements("acme"), { wrapper });
  await waitFor(() => expect(result.current.data).toBeDefined());
  return result.current.data;
}

describe("useEntitlements", () => {
  afterEach(() => {
    cleanup();
    delete window.solidpingApp;
  });

  it("gives the upgrade link in a browser", async () => {
    expect((await load())?.upgradeUrl).toBe(entitlements.upgradeUrl);
  });

  it("drops only the upgrade link in a native app", async () => {
    window.solidpingApp = { postMessage: () => {} };
    const data = await load();
    expect(data?.upgradeUrl).toBeUndefined();
    expect(data?.contactUrl).toBe(entitlements.contactUrl);
  });
});
