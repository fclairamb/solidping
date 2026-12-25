/**
 * @vitest-environment jsdom
 *
 * The year view of a check with no rollup yet: the raw pass must stay under the
 * 31 days the server accepts for an archived raw window, or it answers 400 and
 * the chart stays empty.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { PropsWithChildren } from "react";

const mocks = vi.hoisted(() => ({ apiFetch: vi.fn() }));

vi.mock("./client", () => ({
  apiFetch: mocks.apiFetch,
  getToken: () => "test-token",
}));

const { useChartWindowResults } = await import("./hooks");

const DAY = 24 * 3_600_000;

function wrapper({ children }: PropsWithChildren) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

/** Answers like the server for a check that only has one raw row, just now. */
async function resultsApi(path: string) {
  const params = new URLSearchParams(path.split("?")[1]);
  if (params.get("periodType") !== "raw") return { data: [] };

  const from = Date.parse(params.get("periodStartAfter") ?? "");
  const until = Date.parse(params.get("periodEndBefore") ?? "") || Date.now();
  if (until - from > 31 * DAY) {
    throw new Error("an archived raw window is limited to 31 days");
  }

  const row = {
    uid: "raw-1",
    periodType: "raw",
    periodStart: new Date(Date.now() - 60_000).toISOString(),
  };
  return { data: until > Date.now() - 60_000 ? [row] : [] };
}

describe("useChartWindowResults on a check with no rollup", () => {
  beforeEach(() => {
    mocks.apiFetch.mockReset();
    mocks.apiFetch.mockImplementation(resultsApi);
  });

  afterEach(() => cleanup());

  it("draws the raw rows on the year view", async () => {
    const { result } = renderHook(
      () => useChartWindowResults("acme", "c1", { timeRange: "year", periodMs: 60_000 }),
      { wrapper },
    );

    await waitFor(() => expect(result.current.isEmptyPending).toBe(false));
    expect(result.current.rawError).toBeNull();
    expect(result.current.data.data.map((r) => r.uid)).toEqual(["raw-1"]);
  });

  it("reads the previous year without an error", async () => {
    const to = Date.now() - 365 * DAY;
    const zoom = { from: to - 365 * DAY, to };
    const { result } = renderHook(
      () => useChartWindowResults("acme", "c1", { timeRange: "year", periodMs: 60_000, zoom }),
      { wrapper },
    );

    await waitFor(() => expect(result.current.isEmptyPending).toBe(false));
    expect(mocks.apiFetch).toHaveBeenCalledTimes(2);
    expect(result.current.rawError).toBeNull();
  });
});
