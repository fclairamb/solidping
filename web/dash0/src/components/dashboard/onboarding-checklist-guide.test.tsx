/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-11: the card's "X" minimizes it to the sidebar, "Don't show
 * this again" hides it for good, and a finished card stays for the visit.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

const mocks = vi.hoisted(() => ({
  apiFetch: vi.fn(),
  navigate: vi.fn(),
  captureEvent: vi.fn(),
  toast: vi.fn(),
  phone: false,
}));

vi.mock("@/api/client", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/client")>()),
  apiFetch: mocks.apiFetch,
  getToken: () => "test-token",
}));
vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mocks.navigate,
  Link: ({ children, ...props }: { children: ReactNode }) => (
    <a data-testid={(props as { "data-testid"?: string })["data-testid"]}>{children}</a>
  ),
}));
vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({ user: { roles: ["admin"] } }),
}));
vi.mock("@/hooks/use-media-query", () => ({ useMediaQuery: () => mocks.phone }));
vi.mock("@/lib/analytics", () => ({
  captureEvent: (...args: unknown[]) => mocks.captureEvent(...args),
}));
vi.mock("sonner", () => ({
  toast: Object.assign(mocks.toast, { error: vi.fn(), success: vi.fn() }),
}));
vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));

const { ApiError } = await import("@/api/client");
const { OnboardingChecklist } = await import("./onboarding-checklist");

const ORG = "acme";
const STATE_URL = `/api/v1/me/ui-state/onboarding.${ORG}`;
const IDS = ["check", "alerts", "report", "statusPage", "team"];

let stored: Record<string, string> | null;
let doneIds: string[];

function serve(path: string, init?: { method?: string; body?: string }) {
  if (path === STATE_URL) {
    if (init?.method === "PUT") return Promise.resolve({ value: JSON.parse(init.body ?? "{}") });
    if (stored === null) return Promise.reject(new ApiError("nf", "NOT_FOUND", undefined, 404));
    return Promise.resolve({ value: stored });
  }
  if (path === `/api/v1/orgs/${ORG}/onboarding`) {
    return Promise.resolve({
      steps: IDS.map((id) => ({ id, done: doneIds.includes(id) })),
      doneCount: doneIds.length,
      totalCount: IDS.length,
    });
  }
  if (path.startsWith(`/api/v1/orgs/${ORG}/integrations`)) return Promise.resolve({ data: [] });
  return Promise.reject(new Error(`unexpected ${path}`));
}

function puts() {
  return mocks.apiFetch.mock.calls
    .filter(([p, init]) => p === STATE_URL && (init as { method?: string })?.method === "PUT")
    .map(([, init]) => JSON.parse((init as { body: string }).body));
}

function renderCard(onVisibleChange = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <OnboardingChecklist org={ORG} onVisibleChange={onVisibleChange} />
    </QueryClientProvider>,
  );
  return onVisibleChange;
}

/** The action of the last toast shown. */
function lastToastAction() {
  const [, opts] = mocks.toast.mock.calls.at(-1) as [string, { action: { onClick: () => void } }];
  return opts.action;
}

describe("OnboardingChecklist and the sidebar", () => {
  beforeEach(() => {
    stored = null;
    doneIds = ["check"];
    mocks.phone = false;
    mocks.apiFetch.mockReset().mockImplementation(serve);
    mocks.navigate.mockReset().mockResolvedValue(undefined);
    mocks.captureEvent.mockReset();
    mocks.toast.mockReset();
    window.location.hash = "";
  });
  afterEach(cleanup);

  it("minimizes to the sidebar on X, then the toast hides it for good", async () => {
    const onVisible = renderCard();
    fireEvent.click(await screen.findByTestId("onboarding-dismiss"));
    await waitFor(() => expect(screen.queryByTestId("onboarding-checklist")).toBeNull());
    expect(onVisible).toHaveBeenLastCalledWith(false);
    await waitFor(() => expect(puts()).toEqual([{ minimizedAt: expect.any(String) }]));
    expect(mocks.toast.mock.calls[0][0]).toBe("onboarding.minimizedToast");
    expect(mocks.captureEvent).toHaveBeenCalledWith("onboarding_minimized", { done: 1, total: 5 });

    act(() => lastToastAction().onClick());
    await waitFor(() => expect(puts()).toHaveLength(2));
    expect(puts()[1]).toEqual({ dismissedAt: expect.any(String) });
    expect(mocks.captureEvent).toHaveBeenCalledWith("onboarding_hidden", {
      done: 1,
      total: 5,
      source: "toast",
    });
  });

  it("says 'in the menu' on a phone", async () => {
    mocks.phone = true;
    renderCard();
    fireEvent.click(await screen.findByTestId("onboarding-dismiss"));
    expect(mocks.toast.mock.calls[0][0]).toBe("onboarding.minimizedToastMenu");
  });

  it("hides for good from the card, with a way back to the profile", async () => {
    renderCard();
    fireEvent.click(await screen.findByTestId("onboarding-hide-forever"));
    await waitFor(() => expect(screen.queryByTestId("onboarding-checklist")).toBeNull());
    await waitFor(() => expect(puts()).toEqual([{ dismissedAt: expect.any(String) }]));
    expect(mocks.toast.mock.calls[0][0]).toBe("onboarding.hiddenToast");
    expect(mocks.captureEvent).toHaveBeenCalledWith("onboarding_hidden", {
      done: 1,
      total: 5,
      source: "card",
    });
    lastToastAction().onClick();
    expect(mocks.navigate).toHaveBeenCalledWith({
      to: "/orgs/$org/account/profile",
      params: { org: ORG },
    });
  });

  it("stays hidden while minimized", async () => {
    stored = { minimizedAt: "2026-12-16T10:00:00Z" };
    const onVisible = renderCard();
    await waitFor(() => expect(onVisible).toHaveBeenCalled());
    await act(async () => {});
    expect(screen.queryByTestId("onboarding-checklist")).toBeNull();
  });

  it("keeps a finished card for the visit, without the hide-forever button", async () => {
    doneIds = [...IDS];
    renderCard();
    expect(await screen.findByTestId("onboarding-all-set")).toBeTruthy();
    await waitFor(() => expect(puts()).toEqual([{ dismissedAt: expect.any(String) }]));
    // The write landed: the card is still there for this visit.
    expect(screen.getByTestId("onboarding-checklist")).toBeTruthy();
    expect(screen.queryByTestId("onboarding-hide-forever")).toBeNull();

    // Its X just closes it: nothing left to minimize.
    fireEvent.click(screen.getByTestId("onboarding-dismiss"));
    expect(screen.queryByTestId("onboarding-checklist")).toBeNull();
    expect(puts()).toHaveLength(1);
  });

  it("scrolls to and focuses the card opened with #getting-started", async () => {
    window.location.hash = "#getting-started";
    // Reduced motion: no smooth scrolling.
    window.matchMedia = vi.fn().mockReturnValue({ matches: true }) as never;
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    renderCard();
    const title = await screen.findByTestId("onboarding-title");
    await waitFor(() => expect(document.activeElement).toBe(title));
    expect(scrollIntoView).toHaveBeenCalledWith({ block: "center", behavior: "auto" });
    expect(screen.getByTestId("onboarding-checklist").id).toBe("getting-started");

    // Already on screen: the sidebar's event lands on it again.
    title.blur();
    act(() => {
      window.dispatchEvent(new Event("solidping:setup-guide-focus"));
    });
    expect(document.activeElement).toBe(title);
  });
});
