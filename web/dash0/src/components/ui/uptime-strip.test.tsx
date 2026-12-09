/**
 * @vitest-environment jsdom
 *
 * The dashboard glance strip (spec 2026-12-09-01): a cell the server classified
 * "maintenance" renders blue, while an unclassified one keeps the local rule.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";
import { TooltipProvider } from "@/components/ui/tooltip";
import { UptimeStrip } from "./uptime-strip";

afterEach(cleanup);

describe("UptimeStrip", () => {
  it("renders a server-classified maintenance cell blue", () => {
    render(
      <TooltipProvider>
        <UptimeStrip
          buckets={[
            { periodStart: "2026-12-09T10:00:00Z", availabilityPct: 100, status: "maintenance" },
            { periodStart: "2026-12-09T11:00:00Z", availabilityPct: 100 },
            { periodStart: "2026-12-09T12:00:00Z", availabilityPct: 10, totalChecks: 10, successfulChecks: 1 },
          ]}
        />
      </TooltipProvider>,
    );

    const cells = screen.getAllByTestId("uptime-cell");
    expect(cells[0].getAttribute("data-status")).toBe("maintenance");
    expect(cells[0].className).toContain("bg-primary");
    expect(cells[1].getAttribute("data-status")).toBe("up");
    expect(cells[2].getAttribute("data-status")).toBe("down");
  });
});
