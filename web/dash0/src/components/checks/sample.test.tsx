/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-22: the sample badge, the "Could not run here" status, the
 * samples notice above the checks list and the alert on a sample's page.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";

import type { Check } from "@/api/hooks";
import { TooltipProvider } from "@/components/ui/tooltip";
import {
  CheckStatusBadge,
  SampleBadge,
  SampleCheckAlert,
  SamplesNotice,
  checkDotTitle,
  isPausedSample,
  liveSampleCount,
} from "./sample";
import type { TranslateFn } from "@/lib/i18n-types";

afterEach(cleanup);

const paused = {
  uid: "c1",
  type: "icmp",
  enabled: false,
  sample: true,
  sampleState: "unavailable",
  status: "down",
  lastResult: { status: "down", output: { error: "ping: socket: operation not permitted" } },
} as Check;

describe("CheckStatusBadge", () => {
  it.each(["up", "down", "validating", undefined])(
    "reads Could not run here for a paused sample whatever the wire status (%s)",
    (status) => {
      render(<CheckStatusBadge check={{ ...paused, status: status as Check["status"] }} />);
      const badge = screen.getByTestId("sample-could-not-run");
      expect(badge.textContent).toBe("Could not run here");
      expect(badge.className).not.toMatch(/destructive|status-error|status-warning/);
      expect(screen.queryByTestId("status-badge")).toBeNull();
    },
  );

  it.each(["pending", "ok"] as const)("keeps the normal badge for a %s sample", (sampleState) => {
    render(<CheckStatusBadge check={{ ...paused, enabled: true, sampleState }} />);
    expect(screen.getByTestId("status-badge").getAttribute("data-status")).toBe("down");
    expect(screen.queryByTestId("sample-could-not-run")).toBeNull();
  });

  it("keeps the normal badge for an ordinary check", () => {
    render(<CheckStatusBadge check={{ uid: "c2", status: "up" } as Check} />);
    expect(screen.getByTestId("status-badge").getAttribute("data-status")).toBe("up");
  });

  it.each(["down", "up", "stale"])("reads Disabled for a disabled check whose last status is %s", (status) => {
    render(<CheckStatusBadge check={{ uid: "c3", enabled: false, status } as Check} />);
    const badge = screen.getByTestId("check-disabled-badge");
    expect(badge.textContent).toBe("Disabled");
    expect(badge.getAttribute("data-last-status")).toBe(status);
    expect(badge.className).not.toMatch(/destructive|status-error|status-warning/);
    expect(screen.queryByTestId("status-badge")).toBeNull();
  });

  it("names the last status in the title of the Disabled badge", () => {
    render(<CheckStatusBadge check={{ uid: "c4", enabled: false, status: "down" } as Check} />);
    expect(screen.getByTestId("check-disabled-badge").getAttribute("title")).toBe(
      "Last status before it was disabled: Down",
    );
  });

  it("titles the dot the same way", () => {
    const t = ((key: string) => key) as unknown as TranslateFn;
    expect(checkDotTitle(paused, t)).toBe("checks:samples.couldNotRun");
    expect(checkDotTitle({ uid: "c", enabled: false } as Check, t)).toBe("checks:detail.disabled");
    expect(checkDotTitle({ uid: "c", enabled: true } as Check, t)).toBeUndefined();
    expect(isPausedSample({ sampleState: "unavailable" })).toBe(false);
  });
});

describe("SampleBadge", () => {
  it("says Sample", () => {
    render(
      <TooltipProvider>
        <SampleBadge />
      </TooltipProvider>,
    );
    expect(screen.getByTestId("sample-badge").textContent).toBe("Sample");
  });
});

function renderNotice(props: Partial<Parameters<typeof SamplesNotice>[0]> = {}) {
  const handlers = { onToggleFilter: vi.fn(), onRemove: vi.fn(), onKeep: vi.fn() };
  render(<SamplesNotice count={3} paused={0} filterActive={false} canManage {...handlers} {...props} />);
  return handlers;
}

describe("SamplesNotice", () => {
  it("is hidden without samples", () => {
    renderNotice({ count: 0 });
    expect(screen.queryByTestId("samples-notice")).toBeNull();
  });

  it("pluralizes the count", () => {
    renderNotice({ count: 1 });
    expect(screen.getByTestId("samples-notice-text").textContent).toContain("1 of these checks is a sample");
    cleanup();
    renderNotice({ count: 11 });
    expect(screen.getByTestId("samples-notice-text").textContent).toContain("11 of these checks are samples");
  });

  it("adds the paused sentence only with a paused sample", () => {
    renderNotice();
    expect(screen.queryByTestId("samples-notice-paused")).toBeNull();
    cleanup();
    renderNotice({ paused: 2 });
    expect(screen.getByTestId("samples-notice-paused").textContent).toContain(
      "2 could not run from this server and were paused",
    );
  });

  it("offers remove and keep, and toggles the filter", () => {
    const handlers = renderNotice();
    expect(screen.getByTestId("samples-notice-filter").textContent).toBe("Show the samples");
    fireEvent.click(screen.getByTestId("samples-notice-filter"));
    fireEvent.click(screen.getByTestId("samples-notice-remove"));
    fireEvent.click(screen.getByTestId("samples-notice-keep"));
    expect(handlers.onToggleFilter).toHaveBeenCalledOnce();
    expect(handlers.onRemove).toHaveBeenCalledOnce();
    expect(handlers.onKeep).toHaveBeenCalledOnce();
    cleanup();
    renderNotice({ filterActive: true });
    expect(screen.getByTestId("samples-notice-filter").textContent).toBe("Show all checks");
  });

  it("hides the buttons from a viewer", () => {
    renderNotice({ canManage: false });
    expect(screen.getByTestId("samples-notice")).toBeTruthy();
    expect(screen.queryByTestId("samples-notice-remove")).toBeNull();
    expect(screen.queryByTestId("samples-notice-keep")).toBeNull();
  });
});

describe("SampleCheckAlert", () => {
  const actions = { onTryAgain: vi.fn(), onDelete: vi.fn() };

  it("shows the last error, the ICMP docs, try again and delete on a paused sample", () => {
    render(<SampleCheckAlert check={paused} canEdit {...actions} />);
    expect(screen.getByTestId("sample-unavailable-alert").textContent).toContain("Could not run here");
    expect(screen.getByTestId("sample-last-error").textContent).toBe("ping: socket: operation not permitted");
    expect(screen.getByTestId("sample-icmp-docs").getAttribute("href")).toContain("check-types#icmp");
    fireEvent.click(screen.getByTestId("sample-try-again"));
    fireEvent.click(screen.getByTestId("sample-delete"));
    expect(actions.onTryAgain).toHaveBeenCalledOnce();
    expect(actions.onDelete).toHaveBeenCalledOnce();
  });

  it("has no buttons without the edit right, and no docs link off icmp", () => {
    render(<SampleCheckAlert check={{ ...paused, type: "http" }} canEdit={false} {...actions} />);
    expect(screen.queryByTestId("sample-try-again")).toBeNull();
    expect(screen.queryByTestId("sample-icmp-docs")).toBeNull();
  });

  it("warns a failing pending sample", () => {
    render(
      <SampleCheckAlert check={{ ...paused, enabled: true, sampleState: "pending" }} canEdit {...actions} />,
    );
    expect(screen.getByTestId("sample-pending-alert").textContent).toContain("10 minutes");
  });

  it("says nothing for an ok sample, a passing pending one or an ordinary check", () => {
    const { container } = render(
      <>
        <SampleCheckAlert check={{ ...paused, enabled: true, sampleState: "ok" }} canEdit {...actions} />
        <SampleCheckAlert
          check={{ ...paused, enabled: true, sampleState: "pending", lastResult: { status: "up" } }}
          canEdit
          {...actions}
        />
        <SampleCheckAlert check={{ uid: "c3", status: "down" } as Check} canEdit {...actions} />
      </>,
    );
    expect(container.innerHTML).toBe("");
  });
});

describe("liveSampleCount", () => {
  it("trusts the stat until the list has loaded, then the list", () => {
    expect(liveSampleCount(3, undefined)).toBe(3);
    expect(liveSampleCount(3, [])).toBe(0);
    expect(liveSampleCount(0, [paused])).toBe(1);
  });
});
