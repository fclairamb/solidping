/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-19-05: when a check lists.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";

import { ListingSchedule } from "./listing-schedule";

afterEach(cleanup);

describe("ListingSchedule", () => {
  it("says Listed on demand for a manual check", () => {
    render(<ListingSchedule config={{ discovery: { schedule: "manual" } }} data-testid="s" />);
    expect(screen.getByTestId("s").textContent).toBe("Listed on demand");
    expect(screen.getByTestId("s").getAttribute("data-schedule")).toBe("manual");
  });

  it("gives the period of a periodic check", () => {
    render(<ListingSchedule config={{ discovery: { period: "1h" } }} data-testid="s" />);
    expect(screen.getByTestId("s").textContent).toBe("Listed every 1 hour");
  });

  it("shows a period the form does not offer as stored", () => {
    render(<ListingSchedule config={{ discovery: { period: "30m" } }} data-testid="s" />);
    expect(screen.getByTestId("s").textContent).toBe("Listed every 30m");
  });
});
