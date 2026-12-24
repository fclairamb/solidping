/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-24-01: the dashboard's "Recent failures" card.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import "@/i18n";
import type { RecentFailureCheck, RecentFailuresResponse } from "@/api/hooks";

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    children,
    to,
    params,
    search,
    ...rest
  }: {
    children: ReactNode;
    to: string;
    params?: Record<string, string>;
    search?: unknown;
  }) => (
    <a data-to={to} data-search={JSON.stringify(search)} data-params={JSON.stringify(params)} {...rest}>
      {children}
    </a>
  ),
}));

import { RecentFailuresCard } from "./recent-failures-card";

afterEach(cleanup);

const NOW = new Date("2026-12-24T18:00:00Z").getTime();

function row(overrides: Partial<RecentFailureCheck> = {}): RecentFailureCheck {
  return {
    checkUid: "c1",
    checkName: "Billing database",
    checkSlug: "billing-db",
    checkType: "postgresql",
    checkStatus: "up",
    checkEnabled: true,
    failureCount: 1,
    incident: null,
    failures: [
      {
        uid: "r1",
        periodStart: "2026-12-24T17:51:08Z",
        status: "down",
        failureReason: "connection refused",
        region: "us-east",
        durationMs: 12.4,
      },
    ],
    ...overrides,
  };
}

function response(data: RecentFailureCheck[], total = data.length): RecentFailuresResponse {
  return { data, total, window: { periodStartAfter: "2026-12-23T18:00:00Z", hours: 24 } };
}

function renderCard(value: RecentFailuresResponse | undefined, isError = false) {
  const onRetry = vi.fn();
  const view = render(
    <RecentFailuresCard
      org="acme"
      response={value}
      isError={isError}
      onRetry={onRetry}
      tickNow={NOW}
    />,
  );
  return { onRetry, view };
}

describe("RecentFailuresCard", () => {
  it("shows one row per check with its reason, count and status", () => {
    renderCard(response([row()]));

    expect(screen.getByTestId("recent-failures-count").textContent).toBe("1");
    expect(screen.getByTestId("recent-failures").textContent).toContain(
      "Last 24 hours, one row per check",
    );
    const line = screen.getByTestId("recent-failure-row");
    expect(line.getAttribute("data-check-name")).toBe("Billing database");
    expect(line.textContent).toContain("connection refused");
    expect(line.textContent).toContain("1 failed run");
    expect(line.textContent).not.toContain("1 failed runs");
    expect(screen.queryByTestId("recent-failure-incident")).toBeNull();
    expect(screen.queryByTestId("recent-failures-more")).toBeNull();
    expect(screen.queryByTestId("recent-failure-run")).toBeNull();
  });

  it("expands a row to its runs, keeping it open through a refresh", () => {
    const { view } = renderCard(response([row()]));
    const toggle = screen.getByTestId("recent-failure-toggle");
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(toggle.querySelector("a")).toBeNull();

    fireEvent.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    const run = screen.getByTestId("recent-failure-run");
    expect(run.getAttribute("data-params")).toContain('"resultUid":"r1"');
    expect(run.textContent).toContain("us-east");
    expect(run.textContent).toContain("12ms");
    // Named by their content: an aria-label would hide the reason and count
    // from screen readers.
    expect(run.getAttribute("aria-label")).toBeNull();
    expect(toggle.getAttribute("aria-label")).toBeNull();
    expect(toggle.textContent).toContain("connection refused");
    expect(toggle.textContent).toContain("1 failed run");
    expect(screen.getByTestId("recent-failure-open-check").textContent).toBe("Open check");

    view.rerender(
      <RecentFailuresCard
        org="acme"
        response={response([row({ failureCount: 41 })])}
        isError={false}
        onRetry={() => {}}
        tickNow={NOW}
      />,
    );
    expect(screen.getByTestId("recent-failure-open-check").textContent).toBe(
      "Open check to see all 41 failed runs",
    );
    expect(screen.getByTestId("recent-failure-row").textContent).toContain("41×");

    fireEvent.click(screen.getByTestId("recent-failure-toggle"));
    expect(screen.queryByTestId("recent-failure-run")).toBeNull();
  });

  it("links the incident and marks a disabled check", () => {
    renderCard(
      response([
        row({
          checkName: "",
          checkEnabled: false,
          incident: { uid: "i1", number: 42, state: "resolved" },
        }),
      ]),
    );

    const link = screen.getByTestId("recent-failure-incident");
    expect(link.textContent).toBe("#42");
    expect(link.getAttribute("data-params")).toContain('"incidentUid":"i1"');
    const line = screen.getByTestId("recent-failure-row");
    expect(line.getAttribute("data-check-name")).toBe("billing-db");
    expect(line.textContent).toContain("Disabled");
  });

  it("says how many checks are shown past the limit", () => {
    const rows = Array.from({ length: 10 }, (_, i) => row({ checkUid: `c${i}` }));
    renderCard(response(rows, 37));

    expect(screen.getByTestId("recent-failures-more").textContent).toBe("10 of 37 checks shown");
  });

  it("shrinks to one line without any failure", () => {
    renderCard(response([]));

    expect(screen.getByTestId("recent-failures-empty").textContent).toBe(
      "No failed run in the last 24 hours",
    );
    expect(screen.queryByTestId("recent-failures-count")).toBeNull();
  });

  it("shows a skeleton while loading, and an error with a retry", () => {
    const { view } = renderCard(undefined);
    expect(screen.getByTestId("recent-failures-skeleton")).toBeTruthy();
    view.unmount();

    const { onRetry } = renderCard(undefined, true);
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(onRetry).toHaveBeenCalledOnce();
  });
});
