/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-22: the dashboard's one line about the samples.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import "@/i18n";

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, search, ...rest }: { children: ReactNode; search?: Record<string, string> }) => (
    <a data-search={JSON.stringify(search)} {...rest}>
      {children}
    </a>
  ),
}));

import { SamplesLine } from "./samples-line";

afterEach(cleanup);

describe("SamplesLine", () => {
  it("renders nothing without samples", () => {
    render(<SamplesLine org="acme" count={0} paused={0} />);
    expect(screen.queryByTestId("dashboard-samples-line")).toBeNull();
  });

  it("counts the samples and links to them, with no button", () => {
    render(<SamplesLine org="acme" count={11} paused={0} />);
    const link = screen.getByTestId("dashboard-samples-link");
    expect(link.textContent).toBe("11 sample checks");
    expect(link.getAttribute("data-search")).toBe('{"sample":"true"}');
    expect(screen.queryByTestId("dashboard-samples-paused-link")).toBeNull();
    expect(screen.getByTestId("dashboard-samples-line").querySelector("button")).toBeNull();
  });

  it("names the samples that could not run", () => {
    render(<SamplesLine org="acme" count={1} paused={1} />);
    expect(screen.getByTestId("dashboard-samples-link").textContent).toBe("1 sample check");
    expect(screen.getByTestId("dashboard-samples-paused-link").textContent).toBe("1 could not run here");
  });
});
