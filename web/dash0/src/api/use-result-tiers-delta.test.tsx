/**
 * @vitest-environment jsdom
 *
 * An open check page refreshes its chart windows on every run of the check. A
 * refresh must ask for the newest rows only, and end up with exactly the rows a
 * full reload would return. The fake server below filters like the real one, so
 * a refresh that asked for too little would show.
 */
import type { PropsWithChildren } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const mocks = vi.hoisted(() => ({ apiFetch: vi.fn() }));

vi.mock("./client", () => ({
  apiFetch: mocks.apiFetch,
  getToken: () => "test-token",
}));

const { useResultTiers } = await import("./hooks");

const NOW = Date.UTC(2026, 7, 22, 12, 0, 0);
const MINUTE = 60_000;
const iso = (ms: number) => new Date(ms).toISOString();

let stored: { uid: string; periodStart: string }[] = [];
let served: { from: string; rows: number }[] = [];

const tierFrom = (start: number) => [
  { checkUid: "check-1", periodType: "raw", periodStartAfter: iso(start), size: 1000 },
];

function setup(start: number) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  const wrapper = ({ children }: PropsWithChildren) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const hook = renderHook(({ from }) => useResultTiers("acme", tierFrom(from)), {
    wrapper,
    initialProps: { from: start },
  });

  return {
    ...hook,
    uids: () => hook.result.current.data.data.map((r) => r.uid),
    refresh: () =>
      act(() => client.invalidateQueries({ queryKey: ["allResults", "acme"] })),
  };
}

const storedSince = (start: number) =>
  stored.filter((r) => Date.parse(r.periodStart) >= start).map((r) => r.uid);

describe("useResultTiers refresh", () => {
  const start = NOW - 60 * MINUTE;

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(NOW);
    served = [];
    stored = Array.from({ length: 90 }, (_, i) => ({
      uid: `r-${i}`,
      periodStart: iso(NOW - i * MINUTE),
    }));
    mocks.apiFetch.mockReset();
    mocks.apiFetch.mockImplementation(async (path: string) => {
      const from = new URL(path, "http://x").searchParams.get("periodStartAfter")!;
      const data = stored.filter((r) => Date.parse(r.periodStart) >= Date.parse(from));
      served.push({ from, rows: data.length });

      return { data, pagination: {} };
    });
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  it("downloads the newest rows only, and shows what a full reload would", async () => {
    const page = setup(start);
    await waitFor(() => expect(page.uids()).toHaveLength(61));
    expect(served).toEqual([{ from: iso(start), rows: 61 }]);

    vi.setSystemTime(NOW + MINUTE);
    stored.unshift({ uid: "r-new", periodStart: iso(NOW + MINUTE) });
    await page.refresh();

    await waitFor(() => expect(page.uids()[0]).toBe("r-new"));
    expect(page.uids()).toEqual(storedSince(start));
    expect(served).toHaveLength(2);
    expect(served[1].rows).toBe(7);
  });

  it("downloads the newest rows only when the window slides", async () => {
    const page = setup(start);
    await waitFor(() => expect(page.uids()).toHaveLength(61));

    page.rerender({ from: start + MINUTE });

    await waitFor(() => expect(page.uids()).toEqual(storedSince(start + MINUTE)));
    expect(served).toHaveLength(2);
    expect(served[1].rows).toBe(6);
  });

  it("reloads the whole window after ten minutes", async () => {
    const page = setup(start);
    await waitFor(() => expect(page.uids()).toHaveLength(61));

    vi.setSystemTime(NOW + 10 * MINUTE);
    await page.refresh();

    expect(served.at(-1)).toEqual({ from: iso(start), rows: 61 });
  });

  it("reloads the whole window at once when the history was reset", async () => {
    const page = setup(start);
    await waitFor(() => expect(page.uids()).toHaveLength(61));

    vi.setSystemTime(NOW + MINUTE);
    stored = [{ uid: "r-after-reset", periodStart: iso(NOW + MINUTE) }];
    await page.refresh();

    await waitFor(() => expect(page.uids()).toEqual(["r-after-reset"]));
  });
});
