/**
 * @vitest-environment jsdom
 *
 * The seed-address banner: shown to the user who still has the published
 * address on a self-hosted server, to nobody else.
 */
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";
import { SeedEmailBanner } from "./seed-email-banner";

interface MockUser {
  email: string;
  isDemo: boolean;
  impersonation?: object | null;
}

const mock = vi.hoisted(() => ({
  user: null as MockUser | null,
  mode: undefined as string | undefined,
}));

vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ user: mock.user }) }));
vi.mock("@/api/public-config", () => ({ useDeploymentMode: () => mock.mode }));
vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    params,
    children,
    ...rest
  }: {
    to: string;
    params: { org: string };
    children: ReactNode;
  }) => (
    <a href={to.replace("$org", params.org)} {...rest}>
      {children}
    </a>
  ),
}));

beforeEach(() => {
  mock.user = { email: "admin@solidping.io", isDemo: false };
  mock.mode = "self-hosted";
});

afterEach(cleanup);

describe("SeedEmailBanner", () => {
  it.each(["admin@solidping.io", "Admin@SolidPing.io"])("links %s to the profile page", (email) => {
    mock.user = { email, isDemo: false };
    render(<SeedEmailBanner org="acme" />);
    expect(screen.getByTestId("seed-email-banner").textContent).toContain("admin@solidping.io");
    expect(screen.getByTestId("seed-email-banner-link").getAttribute("href")).toBe(
      "/orgs/acme/account/profile",
    );
  });

  it("disappears as soon as the address changes", () => {
    const { rerender } = render(<SeedEmailBanner org="acme" />);
    expect(screen.queryByTestId("seed-email-banner")).not.toBeNull();
    mock.user = { email: "alice@acme.com", isDemo: false };
    rerender(<SeedEmailBanner org="acme" />);
    expect(screen.queryByTestId("seed-email-banner")).toBeNull();
  });

  it.each<[string, () => void]>([
    ["signed out", () => (mock.user = null)],
    ["another address", () => (mock.user!.email = "support@solidping.io")],
    ["impersonating", () => (mock.user!.impersonation = { impersonatorUid: "x" })],
    ["in the demo", () => (mock.user!.isDemo = true)],
    ["on SaaS", () => (mock.mode = "saas")],
    ["while the mode is loading", () => (mock.mode = undefined)],
  ])("renders nothing %s", (_name, arrange) => {
    arrange();
    render(<SeedEmailBanner org="acme" />);
    expect(screen.queryByTestId("seed-email-banner")).toBeNull();
  });
});
