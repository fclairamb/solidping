/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-11: the "Getting started 2/5" entry of the sidebar footer.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
  apiFetch: vi.fn(),
  navigate: vi.fn(),
  captureEvent: vi.fn(),
  toastError: vi.fn(),
  roles: ["admin"] as string[],
}));

vi.mock("@/api/client", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/client")>()),
  apiFetch: mocks.apiFetch,
  getToken: () => "test-token",
}));
vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mocks.navigate,
}));
vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({ user: { roles: mocks.roles } }),
}));
vi.mock("@/lib/analytics", () => ({
  captureEvent: (...args: unknown[]) => mocks.captureEvent(...args),
}));
vi.mock("sonner", () => ({
  toast: Object.assign(vi.fn(), { error: mocks.toastError, success: vi.fn() }),
}));
vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({
    t: (key: string, opts?: Record<string, unknown>) => {
      if (key === "onboarding.title") return "Getting started";
      if (key === "onboarding.progress") return `${opts?.done} of ${opts?.total} done`;
      if (key === "onboarding.sidebarLabel") return `${opts?.title}: ${opts?.progress}`;
      return key;
    },
  }),
}));

const { ApiError } = await import("@/api/client");
const { SidebarProvider } = await import("@/components/ui/sidebar");
const { SetupGuideLink } = await import("./setup-guide-link");

const ORG = "acme";
const STATE_URL = `/api/v1/me/ui-state/onboarding.${ORG}`;
const PROGRESS_URL = `/api/v1/orgs/${ORG}/onboarding`;

function progress(doneIds: string[]) {
  const ids = ["check", "alerts", "report", "statusPage", "team"];
  const steps = ids.map((id) => ({ id, done: doneIds.includes(id) }));
  return { steps, doneCount: doneIds.length, totalCount: ids.length };
}

let stored: Record<string, string> | null;
let answer: ReturnType<typeof progress>;

function serve(path: string, init?: { method?: string; body?: string }) {
  if (path === STATE_URL) {
    if (init?.method === "PUT") return Promise.resolve({ value: JSON.parse(init.body ?? "{}") });
    if (init?.method === "DELETE") return Promise.resolve(undefined);
    if (stored === null) return Promise.reject(new ApiError("not found", "NOT_FOUND", undefined, 404));
    return Promise.resolve({ value: stored });
  }
  if (path === PROGRESS_URL) return Promise.resolve(answer);
  return Promise.reject(new Error(`unexpected ${path}`));
}

function renderEntry() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <SidebarProvider>{children}</SidebarProvider>
    </QueryClientProvider>
  );
  render(<SetupGuideLink org={ORG} />, { wrapper });
  return client;
}

function calls(path: string, method?: string) {
  return mocks.apiFetch.mock.calls.filter(
    ([p, init]) => p === path && (init as { method?: string } | undefined)?.method === method,
  );
}

describe("SetupGuideLink", () => {
  beforeEach(() => {
    stored = null;
    answer = progress(["check", "alerts"]);
    mocks.roles = ["admin"];
    mocks.apiFetch.mockReset().mockImplementation(serve);
    mocks.navigate.mockReset().mockResolvedValue(undefined);
    mocks.captureEvent.mockReset();
    mocks.toastError.mockReset();
    window.matchMedia = vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }) as never;
  });
  afterEach(cleanup);

  it("shows the label, the progress badge and an accessible name", async () => {
    renderEntry();
    const entry = await screen.findByTestId("sidebar-setup-guide");
    expect(entry.textContent).toContain("Getting started");
    expect(entry.getAttribute("aria-label")).toBe("Getting started: 2 of 5 done");
    expect(screen.getByTestId("sidebar-setup-guide-progress").textContent).toBe("2/5");
    // Positive control for the test below: the progress is read here.
    expect(calls(PROGRESS_URL)).toHaveLength(1);
  });

  it("is shown while minimized", async () => {
    stored = { minimizedAt: "2026-12-16T10:00:00Z" };
    renderEntry();
    expect(await screen.findByTestId("sidebar-setup-guide")).toBeTruthy();
  });

  it("renders nothing and reads no progress once hidden for good", async () => {
    stored = { dismissedAt: "2026-12-16T10:00:00Z" };
    renderEntry();
    await waitFor(() => expect(calls(STATE_URL)).toHaveLength(1));
    await act(async () => {});
    expect(screen.queryByTestId("sidebar-setup-guide")).toBeNull();
    expect(calls(PROGRESS_URL)).toHaveLength(0);
  });

  it("renders nothing to a viewer, and makes no request", async () => {
    mocks.roles = ["viewer"];
    renderEntry();
    await act(async () => {});
    expect(screen.queryByTestId("sidebar-setup-guide")).toBeNull();
    expect(mocks.apiFetch).not.toHaveBeenCalled();
  });

  it("renders nothing before the first check", async () => {
    answer = progress([]);
    renderEntry();
    await waitFor(() => expect(calls(PROGRESS_URL)).toHaveLength(1));
    await act(async () => {});
    expect(screen.queryByTestId("sidebar-setup-guide")).toBeNull();
  });

  it("clears a minimized state and opens the card on click", async () => {
    stored = { minimizedAt: "2026-12-16T10:00:00Z" };
    const client = renderEntry();
    fireEvent.click(await screen.findByTestId("sidebar-setup-guide"));
    // The cache is updated before the request lands, so the card shows at once.
    expect(client.getQueryData(["uiState", `onboarding.${ORG}`])).toBeNull();
    await waitFor(() => expect(calls(STATE_URL, "DELETE")).toHaveLength(1));
    expect(mocks.navigate).toHaveBeenCalledWith({
      to: "/orgs/$org",
      params: { org: ORG },
      hash: "getting-started",
    });
    expect(mocks.captureEvent).toHaveBeenCalledWith("onboarding_reopened", {
      done: 2,
      total: 5,
      source: "sidebar",
    });
  });

  it("only navigates when nothing is stored", async () => {
    renderEntry();
    fireEvent.click(await screen.findByTestId("sidebar-setup-guide"));
    expect(mocks.navigate).toHaveBeenCalledTimes(1);
    expect(calls(STATE_URL, "DELETE")).toHaveLength(0);
  });

  it("puts the previous state back when clearing it fails", async () => {
    stored = { minimizedAt: "2026-12-16T10:00:00Z" };
    const client = renderEntry();
    const entry = await screen.findByTestId("sidebar-setup-guide");
    mocks.apiFetch.mockImplementation((path: string, init?: { method?: string }) =>
      init?.method === "DELETE" ? Promise.reject(new Error("boom")) : serve(path, init),
    );
    fireEvent.click(entry);
    await waitFor(() => expect(mocks.toastError).toHaveBeenCalledWith("onboarding.saveFailed"));
    expect(client.getQueryData(["uiState", `onboarding.${ORG}`])).toEqual(stored);
  });

  it("hides itself and writes dismissedAt once every step is done", async () => {
    answer = progress(["check", "alerts", "report", "statusPage", "team"]);
    renderEntry();
    await waitFor(() => expect(calls(STATE_URL, "PUT")).toHaveLength(1));
    const [, init] = calls(STATE_URL, "PUT")[0] as [string, { body: string }];
    expect(JSON.parse(init.body)).toEqual({ dismissedAt: expect.any(String) });
    expect(screen.queryByTestId("sidebar-setup-guide")).toBeNull();
  });
});
