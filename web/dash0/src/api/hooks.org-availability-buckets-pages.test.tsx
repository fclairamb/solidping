/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-18-10: the dashboard's strips ride one request per page of
 * checks (GET /availability/buckets takes at most 100 UIDs), and loading a new
 * page must not refetch, nor re-key, the strips of the pages before it.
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

const { orgAvailabilityBucketsKey, useOrgAvailabilityBucketsPages } =
  await import("./hooks");

const WINDOW = {
  from: "2026-10-01T00:00:00.000Z",
  to: "2026-10-02T00:00:00.000Z",
  bucketSeconds: 3600,
};

function bucketsFor(uids: string[]) {
  return {
    data: Object.fromEntries(
      uids.map((uid) => [uid, { buckets: [], latestDurationMs: 10 }]),
    ),
    bucketSeconds: 3600,
    windowStart: WINDOW.from,
    windowEnd: WINDOW.to,
  };
}

function requestedChecks(): string[] {
  return mocks.apiFetch.mock.calls.map((call) => {
    const url = call[0] as string;
    expect(url.startsWith("/api/v1/orgs/acme/availability/buckets?")).toBe(
      true,
    );
    return new URLSearchParams(url.split("?")[1]).get("checks") ?? "";
  });
}

describe("useOrgAvailabilityBucketsPages", () => {
  let client: QueryClient;
  function wrapper({ children }: PropsWithChildren) {
    return (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
  }

  beforeEach(() => {
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    mocks.apiFetch.mockReset();
    mocks.apiFetch.mockImplementation(async (url: string) =>
      bucketsFor(
        (new URLSearchParams(url.split("?")[1]).get("checks") ?? "").split(","),
      ),
    );
  });

  afterEach(() => {
    cleanup();
    client.clear();
  });

  it("sends one request per page and only requests the new page when one loads", async () => {
    const { result, rerender } = renderHook(
      ({ pages }: { pages: string[][] }) =>
        useOrgAvailabilityBucketsPages("acme", pages, WINDOW),
      { wrapper, initialProps: { pages: [["a", "b"]] } },
    );

    await waitFor(() =>
      expect(Object.keys(result.current.data)).toEqual(["a", "b"]),
    );
    expect(requestedChecks()).toEqual(["a,b"]);

    rerender({ pages: [["a", "b"], ["c"]] });

    await waitFor(() =>
      expect(Object.keys(result.current.data).sort()).toEqual(["a", "b", "c"]),
    );
    // Page 1 was not requested again: only the new page went out.
    expect(requestedChecks()).toEqual(["a,b", "c"]);
    expect(result.current.dataUpdatedAt).toBeGreaterThan(0);
  });

  it("keys each page on its own UIDs, so a new page leaves the previous keys as they were", () => {
    const before = [["a", "b"]].map((uids) =>
      orgAvailabilityBucketsKey("acme", uids, WINDOW),
    );
    const after = [["a", "b"], ["c"]].map((uids) =>
      orgAvailabilityBucketsKey("acme", uids, WINDOW),
    );

    expect(after[0]).toEqual(before[0]);
    expect(after[1]).not.toEqual(after[0]);
  });

  it("sends nothing without a page, and refetches every page on refetch", async () => {
    const { result, rerender } = renderHook(
      ({ pages }: { pages: string[][] }) =>
        useOrgAvailabilityBucketsPages("acme", pages, WINDOW),
      { wrapper, initialProps: { pages: [] as string[][] } },
    );
    expect(result.current.data).toEqual({});
    expect(mocks.apiFetch).not.toHaveBeenCalled();

    rerender({ pages: [["a"], ["b"]] });
    await waitFor(() => expect(mocks.apiFetch).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(result.current.isRefetching).toBe(false));

    result.current.refetch();
    await waitFor(() => expect(mocks.apiFetch).toHaveBeenCalledTimes(4));
  });
});
