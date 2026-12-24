/**
 * @vitest-environment jsdom
 *
 * With several stale entries on one page, each one gets its own link: dash0
 * has no list of a page's entries, so linking to the page itself left the
 * operator with nothing to review.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render as rtlRender, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { PropsWithChildren, ReactElement } from "react";
import "@/i18n";
import type { StalePublication } from "@/api/hooks";

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    children,
    params,
    className,
    "data-testid": testId,
  }: PropsWithChildren<{
    params: Record<string, string>;
    className?: string;
    "data-testid"?: string;
  }>) => (
    <a
      href={`/orgs/${params.org}/status-pages/${params.statusPageUid}/incidents/${params.uid ?? ""}`}
      className={className}
      data-testid={testId}
    >
      {children}
    </a>
  ),
}));

const auth = vi.hoisted(() => ({ roles: ["admin"] }));
vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({ user: { roles: auth.roles } }),
}));

const apiFetch = vi.hoisted(() => vi.fn());
vi.mock("@/api/client", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api/client")>()),
  apiFetch,
}));

const { StalePublicationsBanner } = await import("./stale-publications-banner");

function render(ui: ReactElement) {
  return rtlRender(
    <QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>,
  );
}

function entry(uid: string, title: string): StalePublication {
  return {
    page: { uid: "page-1", name: "Public status" },
    publication: {
      uid,
      statusPageUid: "page-1",
      incidentUid: `inc-${uid}`,
      title,
      state: "investigating",
      autoCreated: true,
      humanTouched: false,
      publishedAt: "2026-10-18T03:09:43Z",
      createdAt: "2026-10-18T03:09:43Z",
      updatedAt: "2026-10-18T03:09:43Z",
      stale: true,
    },
  } as StalePublication;
}

describe("StalePublicationsBanner", () => {
  afterEach(() => {
    cleanup();
    apiFetch.mockReset();
    auth.roles = ["admin"];
  });

  it("links one entry straight to its edit page", () => {
    const { getAllByTestId } = render(
      <StalePublicationsBanner
        org="acme"
        stale={[entry("pub-1", "API down")]}
      />,
    );
    const links = getAllByTestId("stale-publication-link");
    expect(links).toHaveLength(1);
    expect(links[0].getAttribute("href")).toBe(
      "/orgs/acme/status-pages/page-1/incidents/pub-1",
    );
  });

  it("links every entry when there are several", () => {
    const { getAllByTestId } = render(
      <StalePublicationsBanner
        org="acme"
        stale={[entry("pub-1", "API down"), entry("pub-2", "Docs down")]}
      />,
    );
    const links = getAllByTestId("stale-publication-link");
    expect(links.map((link) => link.textContent)).toEqual([
      "API down",
      "Docs down",
    ]);
    expect(links.map((link) => link.getAttribute("href"))).toEqual([
      "/orgs/acme/status-pages/page-1/incidents/pub-1",
      "/orgs/acme/status-pages/page-1/incidents/pub-2",
    ]);
  });

  it("resolves the clicked entry with one request and no message", async () => {
    apiFetch.mockResolvedValue({});
    const { getAllByTestId } = render(
      <StalePublicationsBanner
        org="acme"
        stale={[entry("pub-1", "API down"), entry("pub-2", "Docs down")]}
      />,
    );
    fireEvent.click(getAllByTestId("resolve-publication-button")[1]);
    await waitFor(() => expect(apiFetch).toHaveBeenCalledTimes(1));
    expect(apiFetch).toHaveBeenCalledWith(
      "/api/v1/orgs/acme/status-pages/page-1/incidents/pub-2/updates",
      { method: "POST", body: JSON.stringify({ kind: "resolved" }) },
    );
  });

  it("keeps the link but offers no resolve to a viewer", () => {
    auth.roles = ["viewer"];
    const { getAllByTestId, queryAllByTestId } = render(
      <StalePublicationsBanner
        org="acme"
        stale={[entry("pub-1", "API down")]}
      />,
    );
    expect(getAllByTestId("stale-publication-link")).toHaveLength(1);
    expect(queryAllByTestId("resolve-publication-button")).toHaveLength(0);
  });
});
