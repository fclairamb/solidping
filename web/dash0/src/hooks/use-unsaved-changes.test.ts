/**
 * @vitest-environment jsdom
 *
 * The unsaved-changes hook must drive TanStack Router's `useBlocker` with the
 * resolver variant (`withResolver: true`) so the caller can inspect
 * `blocker.status` and call `proceed()`/`reset()`, must forward the caller's
 * dirty flag to `shouldBlockFn`, must not register (or add any manual
 * `beforeunload` listener) while pristine, and must return the blocker the
 * router produced.
 */
import { describe, expect, it, vi, beforeEach } from "vitest";
import { renderHook } from "@testing-library/react";
import { useBlocker } from "@tanstack/react-router";
import { useUnsavedChanges } from "./use-unsaved-changes";

vi.mock("@tanstack/react-router", () => ({
  useBlocker: vi.fn(() => ({
    status: "idle",
    current: undefined,
    next: undefined,
    action: undefined,
    proceed: undefined,
    reset: undefined,
  })),
}));

const idleBlocker = {
  status: "idle" as const,
  current: undefined,
  next: undefined,
  action: undefined,
  proceed: undefined,
  reset: undefined,
};

beforeEach(() => {
  vi.mocked(useBlocker).mockClear();
  vi.mocked(useBlocker).mockImplementation(() => idleBlocker);
});

describe("useUnsavedChanges", () => {
  it("passes the resolver variant to useBlocker and forwards the dirty flag", () => {
    const { rerender } = renderHook(
      ({ dirty }) => useUnsavedChanges(dirty),
      { initialProps: { dirty: true } },
    );

    expect(useBlocker).toHaveBeenCalledTimes(1);
    const opts = vi.mocked(useBlocker).mock.calls[0][0] as {
      shouldBlockFn: () => boolean;
      withResolver?: boolean;
      disabled?: boolean;
    };
    expect(opts.withResolver).toBe(true);
    expect(opts.disabled).toBe(false);
    expect(opts.shouldBlockFn()).toBe(true);

    rerender({ dirty: false });
    const latest = vi.mocked(useBlocker).mock.calls.at(-1)![0] as {
      shouldBlockFn: () => boolean;
      disabled?: boolean;
    };
    expect(latest.disabled).toBe(true);
    expect(latest.shouldBlockFn()).toBe(false);
  });

  it("returns the blocker produced by the router", () => {
    const blocked = {
      status: "blocked" as const,
      current: undefined,
      next: undefined,
      action: undefined,
      proceed: vi.fn(),
      reset: vi.fn(),
    };
    vi.mocked(useBlocker).mockImplementation(() => blocked);

    const { result } = renderHook(() => useUnsavedChanges(true));
    expect(result.current.blocker).toBe(blocked);
    expect(result.current.blocker.status).toBe("blocked");
  });

  it("never registers a manual beforeunload listener", () => {
    const addSpy = vi.spyOn(window, "addEventListener");
    renderHook(({ dirty }) => useUnsavedChanges(dirty), {
      initialProps: { dirty: false },
    });
    renderHook(() => useUnsavedChanges(true));

    const beforeUnloadAdds = addSpy.mock.calls.filter(
      ([type]) => type === "beforeunload",
    );
    expect(beforeUnloadAdds).toHaveLength(0);
    addSpy.mockRestore();
  });
});
