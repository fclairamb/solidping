/**
 * @vitest-environment jsdom
 *
 * solidping-business#122: the Timing view offers the same "Full range" switch
 * as the response time chart, and pins its x-axis to the window when it is on.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { TooltipProvider } from "@/components/ui/tooltip";
import "@/i18n";

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const mocks = vi.hoisted(() => ({
  useChartWindowResults: vi.fn(),
}));

vi.mock("@/api/hooks", () => ({
  useChartWindowResults: mocks.useChartWindowResults,
}));

const { TimingChartCard } = await import("./timing-chart");

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function mockData() {
  mocks.useChartWindowResults.mockReturnValue({
    data: {
      data: [
        {
          periodStart: new Date(Date.now() - 600_000).toISOString(),
          metrics: { dns_time_ms: 3, connect_time_ms: 10, ttfb_time_ms: 50 },
        },
        {
          periodStart: new Date(Date.now() - 300_000).toISOString(),
          metrics: { dns_time_ms: 4, connect_time_ms: 12, ttfb_time_ms: 40 },
        },
      ],
    },
    isLoading: false,
    isEmptyPending: false,
  });
}

function renderCard(fullRange: boolean, onFullRangeChange = vi.fn()) {
  render(
    <TooltipProvider>
      <TimingChartCard
        org="acme"
        checkUid="c1"
        timeRange="day"
        fullRange={fullRange}
        onFullRangeChange={onFullRangeChange}
        onTimeRangeChange={vi.fn()}
      />
    </TooltipProvider>,
  );
  return onFullRangeChange;
}

describe("TimingChartCard full range", () => {
  it("shows a labeled Full range switch that reports its new value", () => {
    mockData();
    const onChange = renderCard(false);
    const sw = screen.getByTestId("timing-chart-full-range-toggle");
    expect(sw.getAttribute("aria-label")).toBeTruthy();
    expect(sw.getAttribute("data-state")).toBe("unchecked");
    fireEvent.click(sw);
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("pins the x-axis to the window only when full range is on", () => {
    mockData();
    renderCard(false);
    expect(
      screen.getByTestId("timing-chart").getAttribute("data-full-range"),
    ).toBe("false");
    cleanup();
    renderCard(true);
    expect(
      screen.getByTestId("timing-chart-full-range-toggle").getAttribute("data-state"),
    ).toBe("checked");
    expect(
      screen.getByTestId("timing-chart").getAttribute("data-full-range"),
    ).toBe("true");
  });
});
