/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-19-04: the Discovery section of the check form.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";

import { DiscoverySection } from "./discovery-section";
import type { DiscoveryFormSettings } from "@/lib/discovery-from-checks";

afterEach(cleanup);

function renderSection(value: DiscoveryFormSettings, extra: Partial<Parameters<typeof DiscoverySection>[0]> = {}) {
  const onChange = vi.fn();
  render(
    <DiscoverySection
      checkType="docker"
      value={value}
      onChange={onChange}
      canEdit
      selectedRegions={[]}
      autoPlacement
      {...extra}
    />,
  );
  return onChange;
}

describe("DiscoverySection", () => {
  it("gives the resulting time for 15 minutes and 2 listings", () => {
    renderSection({ enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 });
    expect(screen.getByTestId("check-discovery-gone-hint").textContent).toContain("2 listings in a row, 30m here");
  });

  it("gives the resulting time for 6 hours and 5 listings", () => {
    renderSection({ enabled: true, schedule: "periodic", period: "6h", goneAfter: 5 });
    expect(screen.getByTestId("check-discovery-gone-hint").textContent).toContain("5 listings in a row, 1d 6h here");
  });

  it("hides the fields while off", () => {
    renderSection({ enabled: false, schedule: "periodic", period: "15m", goneAfter: 2 });
    expect(screen.queryByTestId("check-discovery-gone-after")).toBeNull();
    expect(screen.getByTestId("check-discovery-hint").textContent).toContain("containers of this Docker endpoint");
  });

  it("turns discovery on and clamps Gone after", () => {
    const onChange = renderSection({ enabled: false, schedule: "periodic", period: "15m", goneAfter: 2 });
    fireEvent.click(screen.getByTestId("check-discovery-toggle"));
    expect(onChange).toHaveBeenLastCalledWith({ enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 });
    cleanup();
    const onChange2 = renderSection({ enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 });
    fireEvent.change(screen.getByTestId("check-discovery-gone-after"), { target: { value: "45" } });
    expect(onChange2).toHaveBeenLastCalledWith({ enabled: true, schedule: "periodic", period: "15m", goneAfter: 30 });
  });

  it("is read-only below admin", () => {
    renderSection({ enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 }, { canEdit: false, checkType: "sleep" });
    expect(screen.getByTestId("check-discovery-read-only")).toBeTruthy();
    expect((screen.getByTestId("check-discovery-toggle") as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByTestId("check-discovery-gone-after") as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByTestId("check-discovery-hint").textContent).toContain("what its target holds");
  });

  it("warns when no agent of a private location can list", () => {
    renderSection(
      { enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 },
      {
        autoPlacement: false,
        selectedRegions: ["@lab"],
        availableRegions: [
          { slug: "@lab", emoji: "", name: "Lab", private: true, capabilities: { "check-discovery": "no" } },
        ],
      },
    );
    expect(screen.getByTestId("check-discovery-where").textContent).toContain("@lab");
    expect(screen.getByTestId("check-discovery-no-agent").textContent).toContain("@lab");
  });

  it("does not warn when an agent can list (positive control)", () => {
    renderSection(
      { enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 },
      {
        autoPlacement: false,
        selectedRegions: ["@home"],
        availableRegions: [
          { slug: "@home", emoji: "", name: "Home", private: true, capabilities: { "check-discovery": "yes" } },
        ],
      },
    );
    expect(screen.queryByTestId("check-discovery-no-agent")).toBeNull();
  });

  // Spec 2026-12-19-05: "When".
  it("lists on a schedule by default, with the period and Gone after", () => {
    renderSection({ enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 });
    expect(
      screen.getByTestId("check-discovery-schedule-periodic").getAttribute("aria-pressed"),
    ).toBe("true");
    expect(screen.getByTestId("check-discovery-gone-after")).toBeTruthy();
    expect(screen.queryByTestId("check-discovery-manual-hint")).toBeNull();
  });

  it("switches to manual", () => {
    const onChange = renderSection({ enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 });
    fireEvent.click(screen.getByTestId("check-discovery-schedule-manual"));
    expect(onChange).toHaveBeenLastCalledWith({
      enabled: true,
      schedule: "manual",
      period: "15m",
      goneAfter: 2,
    });
  });

  it("hides List every and Gone after when manual, and says nothing is flagged gone", () => {
    renderSection({ enabled: true, schedule: "manual", period: "15m", goneAfter: 2 });
    expect(screen.queryByTestId("check-discovery-period")).toBeNull();
    expect(screen.queryByTestId("check-discovery-gone-after")).toBeNull();
    expect(screen.queryByTestId("check-discovery-gone-hint")).toBeNull();
    expect(screen.getByTestId("check-discovery-manual-hint").textContent).toContain(
      "Nothing it found is ever flagged gone",
    );
  });

  it("does not change the schedule below admin", () => {
    const onChange = renderSection(
      { enabled: true, schedule: "periodic", period: "15m", goneAfter: 2 },
      { canEdit: false },
    );
    fireEvent.click(screen.getByTestId("check-discovery-schedule-manual"));
    expect(onChange).not.toHaveBeenCalled();
  });
});
