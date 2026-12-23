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
  if (path === `/api/v1/orgs/${ORG}/checks/stats?with=counts`) {
    return Promise.resolve({ total: 11, samples: 11 });
  }
  if (path === `/api/v1/orgs/${ORG}/checks` && init?.method === "POST") {
    return Promise.resolve({ uid: "new-check", ...JSON.parse(init.body ?? "{}") });
  }
  return Promise.reject(new Error(`unexpected ${path}`));
}

function puts() {
  return mocks.apiFetch.mock.calls
    .filter(([p, init]) => p === STATE_URL && (init as { method?: string })?.method === "PUT")
    .map(([, init]) => JSON.parse((init as { body: string }).body));
}

function renderCard(onVisibleChange = vi.fn(), samples = 0) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <OnboardingChecklist org={ORG} samples={samples} onVisibleChange={onVisibleChange} />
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

// Spec 2026-12-16-23: on an org holding only its first-boot samples, the check
// step is open and its row is a one-field form.
describe("OnboardingChecklist first row on an org holding only samples", () => {
  beforeEach(() => {
    stored = null;
    doneIds = [];
    mocks.apiFetch.mockReset().mockImplementation(serve);
    mocks.navigate.mockReset().mockResolvedValue(undefined);
    mocks.captureEvent.mockReset();
    window.location.hash = "";
  });
  afterEach(cleanup);

  function posts() {
    return mocks.apiFetch.mock.calls.filter(
      ([p, init]) => p === `/api/v1/orgs/${ORG}/checks` && (init as { method?: string })?.method === "POST",
    );
  }

  it("shows the form, names the samples, and takes no focus", async () => {
    renderCard(vi.fn(), 11);
    const input = await screen.findByTestId("onboarding-quick-input");
    expect(screen.getByTestId("onboarding-step-check").dataset.next).toBe("true");
    expect(screen.getByTestId("onboarding-step-check-description").textContent).toBe(
      "onboarding.steps.check.descriptionSamples",
    );
    expect(screen.queryByTestId("onboarding-step-check-cta")).toBeNull();
    expect(screen.getByTestId("onboarding-quick-other-types").getAttribute("href")).toContain(
      `/orgs/${ORG}/checks/new`,
    );
    expect(document.activeElement).not.toBe(input);
  });

  it("refuses an empty value with an announced message and the focus in the field", async () => {
    renderCard();
    const input = await screen.findByTestId("onboarding-quick-input");
    fireEvent.click(screen.getByTestId("onboarding-quick-submit"));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("welcome.validation.empty.http");
    expect(document.activeElement).toBe(input);
    expect(input.getAttribute("aria-invalid")).toBe("true");
    expect(posts()).toHaveLength(0);

    // Typing clears the message.
    fireEvent.change(input, { target: { value: "a" } });
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("creates an HTTP check on a bare hostname and opens its page", async () => {
    renderCard();
    const input = await screen.findByTestId("onboarding-quick-input");
    fireEvent.change(input, { target: { value: "acme.com" } });
    fireEvent.submit(screen.getByTestId("onboarding-quick-form"));
    await waitFor(() => expect(mocks.navigate).toHaveBeenCalled());
    expect(JSON.parse((posts()[0][1] as { body: string }).body)).toEqual({
      name: "HTTP — acme.com",
      type: "http",
      config: { url: "https://acme.com" },
    });
    expect(mocks.navigate).toHaveBeenCalledWith({
      to: "/orgs/$org/checks/$checkUid",
      params: { org: ORG, checkUid: "new-check" },
    });
    expect(mocks.captureEvent).toHaveBeenCalledWith("quick_check_created", {
      checkType: "http",
      targetSource: "typed",
      surface: "checklist",
    });
  });

  it("shows the server's refusal", async () => {
    mocks.apiFetch.mockImplementation((path: string, init?: { method?: string; body?: string }) =>
      init?.method === "POST" && path === `/api/v1/orgs/${ORG}/checks`
        ? Promise.reject(new ApiError("quota reached", "QUOTA", undefined, 422))
        : serve(path, init),
    );
    renderCard();
    const input = await screen.findByTestId("onboarding-quick-input");
    fireEvent.change(input, { target: { value: "https://acme.com" } });
    fireEvent.submit(screen.getByTestId("onboarding-quick-form"));
    expect((await screen.findByRole("alert")).textContent).toBe("quota reached");
    expect(mocks.navigate).not.toHaveBeenCalled();
  });

  it("shows nothing while the org has no check at all", async () => {
    mocks.apiFetch.mockImplementation((path: string, init?: { method?: string; body?: string }) =>
      path.startsWith(`/api/v1/orgs/${ORG}/checks/stats`)
        ? Promise.resolve({ total: 0, samples: 0 })
        : serve(path, init),
    );
    const onVisible = renderCard();
    await waitFor(() => expect(onVisible).toHaveBeenCalled());
    await act(async () => {});
    expect(screen.queryByTestId("onboarding-checklist")).toBeNull();
  });

  it("announces step state as text, not an aria-label on a plain span", async () => {
    // A bare <span> cannot carry aria-label; the done/todo text is sr-only
    // next to the decorative glyph so screen readers announce the state.
    renderCard();
    const todo = await screen.findByTestId("onboarding-step-check-status");
    expect(todo.hasAttribute("aria-label")).toBe(false);
    expect(todo.getAttribute("data-done")).toBe("false");
    expect(todo.textContent).toContain("onboarding.todoLabel");

    doneIds = ["check"];
    cleanup();
    renderCard();
    const done = await screen.findByTestId("onboarding-step-check-status");
    expect(done.hasAttribute("aria-label")).toBe(false);
    expect(done.getAttribute("data-done")).toBe("true");
    expect(done.textContent).toContain("onboarding.doneLabel");
  });
});
