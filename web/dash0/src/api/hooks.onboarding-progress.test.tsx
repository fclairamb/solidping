/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-10: the getting-started guide reads one server answer,
 * ["onboarding-progress", org]. Every mutation that can flip a step must
 * invalidate it, or the step would wait for the 60 s stale time instead of
 * ticking as soon as the user does the thing.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { focusManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { PropsWithChildren } from "react";

const mocks = vi.hoisted(() => ({ apiFetch: vi.fn() }));

vi.mock("./client", () => ({
  apiFetch: mocks.apiFetch,
  getToken: () => "test-token",
}));

const hooks = await import("./hooks");

const ORG = "acme";

function makeWrapper(client: QueryClient) {
  return function Wrapper({ children }: PropsWithChildren) {
    return (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
  };
}

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

interface Mutating {
  mutate: (variables: never) => void;
  isSuccess: boolean;
}

// Each entry builds the mutation hook and the variables it is called with.
const MUTATIONS: [string, () => Mutating, unknown][] = [
  ["useCreateCheck", () => hooks.useCreateCheck(ORG), { type: "http", config: {} }],
  ["useDeleteCheck", () => hooks.useDeleteCheck(ORG), "chk_1"],
  ["useCreateIntegration", () => hooks.useCreateIntegration(ORG), { type: "email", name: "Email" }],
  ["useUpdateIntegration", () => hooks.useUpdateIntegration(ORG, "int_1"), { enabled: false }],
  ["useDeleteIntegration", () => hooks.useDeleteIntegration(ORG), "int_1"],
  ["useCreateReportSchedule", () => hooks.useCreateReportSchedule(ORG), { name: "Weekly" }],
  ["useUpdateReportSchedule", () => hooks.useUpdateReportSchedule(ORG, "rs_1"), { enabled: false }],
  ["useDeleteReportSchedule", () => hooks.useDeleteReportSchedule(ORG), "rs_1"],
  ["useCreateStatusPage", () => hooks.useCreateStatusPage(ORG), { name: "Status", slug: "status" }],
  ["useDeleteStatusPage", () => hooks.useDeleteStatusPage(ORG), "sp_1"],
  ["useCreateInvitation", () => hooks.useCreateInvitation(ORG), { email: "bob@acme.com", role: "user" }],
  ["useRevokeInvitation", () => hooks.useRevokeInvitation(ORG), "inv_1"],
  ["useRemoveMember", () => hooks.useRemoveMember(ORG), "usr_1"],
];

describe("onboarding progress", () => {
  beforeEach(() => {
    mocks.apiFetch.mockReset();
  });

  afterEach(() => {
    cleanup();
  });

  it.each(MUTATIONS)("%s invalidates the progress", async (_name, useHook, variables) => {
    mocks.apiFetch.mockResolvedValue({ uid: "x" });

    const client = newClient();
    const invalidateSpy = vi.spyOn(client, "invalidateQueries");

    const { result } = renderHook(useHook, { wrapper: makeWrapper(client) });

    await act(async () => {
      result.current.mutate(variables as never);
    });

    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    const invalidatedKeys = invalidateSpy.mock.calls.map((call) => call[0]?.queryKey);
    expect(invalidatedKeys).toContainEqual(["onboarding-progress", ORG]);
  });

  it("useOnboardingProgress reads GET /orgs/:org/onboarding", async () => {
    const progress = { steps: [{ id: "check", done: true }], doneCount: 1, totalCount: 1 };
    mocks.apiFetch.mockResolvedValue(progress);

    const { result } = renderHook(() => hooks.useOnboardingProgress(ORG), {
      wrapper: makeWrapper(newClient()),
    });

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(mocks.apiFetch).toHaveBeenCalledWith(`/api/v1/orgs/${ORG}/onboarding`);
    expect(result.current.data).toEqual(progress);
  });

  it("useOnboardingProgress refetches on a return to the tab, even while fresh", async () => {
    // A channel created through the API publishes no live event: coming
    // back to the tab is what brings the guide up to date.
    mocks.apiFetch
      .mockResolvedValueOnce({ steps: [{ id: "alerts", done: false }], doneCount: 0, totalCount: 1 })
      .mockResolvedValueOnce({ steps: [{ id: "alerts", done: true }], doneCount: 1, totalCount: 1 });

    const { result } = renderHook(() => hooks.useOnboardingProgress(ORG), {
      wrapper: makeWrapper(newClient()),
    });
    await waitFor(() => expect(result.current.data?.doneCount).toBe(0));

    act(() => {
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });

    await waitFor(() => expect(result.current.data?.doneCount).toBe(1));
    expect(mocks.apiFetch).toHaveBeenCalledTimes(2);
    focusManager.setFocused(undefined);
  });

  it("useOnboardingProgress costs nothing while disabled", () => {
    const { result } = renderHook(
      () => hooks.useOnboardingProgress(ORG, { enabled: false }),
      { wrapper: makeWrapper(newClient()) },
    );

    expect(result.current.fetchStatus).toBe("idle");
    expect(mocks.apiFetch).not.toHaveBeenCalled();
  });
});
