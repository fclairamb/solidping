/**
 * @vitest-environment jsdom
 *
 * The copy affordance of <TimeAgo> must keep Label-in-Name: the accessible
 * name starts with the visible relative text ("46m ago"), then names the
 * copy action — so a speech-input user who says "click 46m ago" hits the
 * element they see, and the copy hint is still announced.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { TooltipProvider } from "@/components/ui/tooltip";
import "@/i18n";
import { TimeAgo } from "./time-ago";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const minutesAgo = (m: number) => new Date(Date.now() - m * 60_000).toISOString();

describe("TimeAgo accessible name", () => {
  it("starts with the visible relative text, then names the copy action", () => {
    render(
      <TooltipProvider>
        <TimeAgo date={minutesAgo(46)} />
      </TooltipProvider>,
    );
    const el = screen.getByTestId("time-ago");
    const visible = el.textContent ?? "";
    expect(visible).not.toBe("");
    const name = el.getAttribute("aria-label") ?? "";
    expect(name.startsWith(visible)).toBe(true);
    // The copy hint follows the visible text (English catalog).
    expect(name).toContain("Copy timestamp");
    expect(name).not.toContain("Copied");
  });

  it("flips the name to the copied wording while the copied flag is set", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    render(
      <TooltipProvider>
        <TimeAgo date={minutesAgo(46)} />
      </TooltipProvider>,
    );
    const el = screen.getByTestId("time-ago");
    fireEvent.click(el);
    await vi.waitFor(() => {
      const name = el.getAttribute("aria-label") ?? "";
      expect(name.startsWith(el.textContent ?? "")).toBe(true);
      expect(name).toContain("Copied");
    });
    // The copied wording clears again after the reset window.
    await vi.waitFor(
      () => {
        expect(el.getAttribute("aria-label") ?? "").toContain("Copy timestamp");
      },
      { timeout: 3000, interval: 100 },
    );
  });
});
