/**
 * @vitest-environment jsdom
 *
 * The dashboard glance strip (spec 2026-12-09-01): a cell the server classified
 * "maintenance" renders blue, while an unclassified one keeps the local rule.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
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

  // Cells are only a few pixels wide and packed edge-to-edge, so one tab stop
  // and hit target per cell would fail target-size and flood the tab order.
  // Instead the strip is a single-focus composite "slider": the container is
  // the only tabbable element and pointer target; cells are non-interactive
  // named images (role="img").
  describe("accessibility", () => {
    const buckets = [
      { periodStart: "2026-12-09T10:00:00Z", availabilityPct: 100 },
      { periodStart: "2026-12-09T11:00:00Z", availabilityPct: 50, durationMs: 142 },
      { periodStart: "2026-12-09T12:00:00Z", availabilityPct: 10, totalChecks: 10, successfulChecks: 1 },
    ];

    function renderStrip(onCellClick?: (bucket: (typeof buckets)[number]) => void) {
      return render(
        <TooltipProvider>
          <UptimeStrip buckets={buckets} onCellClick={onCellClick} />
        </TooltipProvider>,
      );
    }

    it("renders a composite slider with named, non-interactive image cells", () => {
      renderStrip(vi.fn());

      // Exactly one interactive element: the slider container.
      const slider = screen.getByRole("slider");
      expect(slider.getAttribute("tabindex")).toBe("0");
      expect(slider.getAttribute("aria-valuemin")).toBe("0");
      expect(slider.getAttribute("aria-valuemax")).toBe("2");
      expect(slider.getAttribute("aria-valuenow")).toBe("0");
      // aria-valuetext carries the same time + availability + duration as the
      // cell's accessible name, not just the hour.
      expect(slider.getAttribute("aria-valuetext")?.trim()).not.toBe("");
      expect(slider.getAttribute("aria-valuetext")).toContain("100%");
      expect(slider.getAttribute("aria-orientation")).toBe("horizontal");
      expect(slider.className).toContain("cursor-pointer");

      // aria-describedby points to a non-empty instruction element SIBLING to
      // the slider (slider descendants are presentational).
      const describedBy = slider.getAttribute("aria-describedby");
      expect(describedBy).toBeTruthy();
      const instructions = document.getElementById(describedBy!);
      expect(instructions?.textContent?.trim()).not.toBe("");
      expect(slider.contains(instructions!)).toBe(false);

      // Cells are named images, never buttons: no tabindex, no pointer cursor.
      const cells = screen.getAllByTestId("uptime-cell");
      expect(cells).toHaveLength(3);
      for (const cell of cells) {
        expect(cell.tagName).toBe("DIV");
        expect(cell.getAttribute("role")).toBe("img");
        expect(cell.getAttribute("aria-label")?.trim()).not.toBe("");
        expect(cell.getAttribute("tabindex")).toBeNull();
        expect(cell.className).not.toContain("cursor-pointer");
        expect(cell.getAttribute("data-bucket-index")).not.toBeNull();
      }
      // Names carry the availability (tooltip order), duration included.
      expect(cells[0].getAttribute("aria-label")).toContain("100%");
      expect(cells[1].getAttribute("aria-label")).toContain("142ms");
      // The whole strip exposes exactly one tab stop.
      expect(
        document.querySelectorAll("[tabindex]:not([tabindex='-1'])"),
      ).toHaveLength(1);

      // The selected bucket is flagged for focus-visible styling.
      expect(cells[0].getAttribute("data-active")).toBe("true");
      expect(cells[1].getAttribute("data-active")).toBeNull();
      expect(cells[0].className).toContain("group-focus-visible:ring-2");
    });

    it("moves the selection with the keyboard and activates with Enter/Space", () => {
      const onCellClick = vi.fn();
      renderStrip(onCellClick);
      const slider = screen.getByRole("slider");
      const valuenow = () => slider.getAttribute("aria-valuenow");
      const valuetext = () => slider.getAttribute("aria-valuetext");
      const initialText = valuetext();

      fireEvent.keyDown(slider, { key: "ArrowRight" });
      expect(valuenow()).toBe("1");
      expect(valuetext()).not.toBe(initialText);
      expect(valuetext()).toMatch(/50(?:\.0)?%/);
      expect(valuetext()).toContain("142ms");

      fireEvent.keyDown(slider, { key: "ArrowRight" });
      expect(valuenow()).toBe("2");
      // ArrowDown also steps forward and clamps at the last bucket.
      fireEvent.keyDown(slider, { key: "ArrowDown" });
      expect(valuenow()).toBe("2");
      fireEvent.keyDown(slider, { key: "ArrowLeft" });
      expect(valuenow()).toBe("1");

      fireEvent.keyDown(slider, { key: "End" });
      expect(valuenow()).toBe("2");
      fireEvent.keyDown(slider, { key: "Home" });
      expect(valuenow()).toBe("0");

      // Enter and Space activate the currently selected bucket.
      fireEvent.keyDown(slider, { key: "ArrowRight" });
      fireEvent.keyDown(slider, { key: "Enter" });
      expect(onCellClick).toHaveBeenCalledOnce();
      expect(onCellClick).toHaveBeenLastCalledWith(buckets[1]);
      fireEvent.keyDown(slider, { key: " " });
      expect(onCellClick).toHaveBeenCalledTimes(2);
      expect(onCellClick).toHaveBeenLastCalledWith(buckets[1]);
    });

    it("delegates pointer clicks from the cells to the container", () => {
      const onCellClick = vi.fn();
      renderStrip(onCellClick);
      const slider = screen.getByRole("slider");

      // A click on a cell bubbles to the slider, which resolves the bucket
      // from data-bucket-index.
      fireEvent.click(screen.getAllByTestId("uptime-cell")[2]);
      expect(onCellClick).toHaveBeenCalledOnce();
      expect(onCellClick).toHaveBeenCalledWith(buckets[2]);
      expect(slider.getAttribute("aria-valuenow")).toBe("2");

      // A click on the container itself (gap/padding) maps proportionally.
      onCellClick.mockClear();
      fireEvent.click(slider); // jsdom rect is empty → falls back to index 0
      expect(onCellClick).toHaveBeenCalledWith(buckets[0]);
    });

    it("renders a plain container with named image cells without a click handler", () => {
      const { container } = renderStrip();

      expect(screen.queryByRole("slider")).toBeNull();
      const strip = container.firstElementChild as HTMLElement;
      expect(strip.tagName).toBe("DIV");
      expect(strip.getAttribute("role")).toBeNull();
      expect(strip.getAttribute("tabindex")).toBeNull();
      expect(strip.className).not.toContain("cursor-pointer");

      for (const cell of screen.getAllByTestId("uptime-cell")) {
        expect(cell.getAttribute("role")).toBe("img");
        expect(cell.getAttribute("aria-label")?.trim()).not.toBe("");
        expect(cell.className).not.toContain("cursor-pointer");
      }
    });

    it("gates the hover scale behind motion-safe", () => {
      renderStrip(() => {});
      for (const cell of screen.getAllByTestId("uptime-cell")) {
        expect(cell.className).toContain("motion-safe:hover:scale-y-125");
        expect(cell.className).not.toMatch(/(^| )hover:scale-y-125/);
      }
    });
  });
});
