/**
 * @vitest-environment jsdom
 *
 * Spec 2026-…-…-result-failure-reason: the Recent Results table shows a
 * Failure reason column for failed raw rows, truncating long reasons with a
 * tooltip that reveals the full text on hover/focus, and a muted dash when the
 * server sent no reason (rollup rows, non-failing rows).
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render as rtlRender,
  screen,
  waitFor,
} from "@testing-library/react";
import type { ReactElement } from "react";
import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import { TooltipProvider } from "@/components/ui/tooltip";
import enChecks from "@/locales/en/checks.json";

const mocks = vi.hoisted(() => ({
  navigate: vi.fn(),
}));

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mocks.navigate,
}));

await i18n.use(initReactI18next).init({
  lng: "en",
  fallbackLng: "en",
  ns: ["checks", "common"],
  interpolation: { escapeValue: false },
  resources: {
    en: {
      checks: enChecks,
      common: {},
    },
  },
});

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const { CheckRecentResultsCard } = await import("./check-recent-results-card");

const LONG_REASON =
  "HTTP 503: upstream refused the connection after three retries while reading the health endpoint response headers";

function render(ui: ReactElement) {
  return rtlRender(
    <TooltipProvider delayDuration={0}>{ui}</TooltipProvider>,
  );
}

function renderCard(tableRows: Parameters<typeof CheckRecentResultsCard>[0]["tableRows"]) {
  return render(
    <CheckRecentResultsCard
      org="acme"
      checkUid="c1"
      tableRows={tableRows}
      isPassiveCheck={false}
      resultStatus={undefined}
      onToggleFailuresOnly={() => {}}
      observedRegions={[]}
      effectiveRegion={undefined}
      regions={undefined}
      onRegionChange={() => {}}
      archiveHint={null}
      showArchived={false}
      archivedProbeEmpty={false}
      onShowArchived={() => {}}
    />,
  );
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("CheckRecentResultsCard failure reason column", () => {
  it("renders a long failure reason in a truncated max-width span", () => {
    renderCard([
      {
        uid: "down-1",
        status: "down",
        durationMs: 500,
        region: "us-1",
        periodStart: "2026-07-01T10:00:00Z",
        periodType: "raw",
        failureReason: LONG_REASON,
      },
    ]);

    const cell = screen.getByTestId("result-failure-reason-down-1");
    const trigger = cell.querySelector("span");
    expect(trigger).not.toBeNull();
    expect(trigger?.textContent).toBe(LONG_REASON);
    expect(trigger?.className).toContain("truncate");
    expect(trigger?.className).toContain("max-w-[280px]");
  });

  it("opens the tooltip with the full text when the span receives focus", async () => {
    renderCard([
      {
        uid: "down-1",
        status: "down",
        durationMs: 500,
        region: "us-1",
        periodStart: "2026-07-01T10:00:00Z",
        periodType: "raw",
        failureReason: LONG_REASON,
      },
    ]);

    const trigger = screen
      .getByTestId("result-failure-reason-down-1")
      .querySelector("span");
    expect(trigger).not.toBeNull();
    fireEvent.focus(trigger as HTMLSpanElement);

    await waitFor(() => {
      expect(screen.getByRole("tooltip").textContent).toContain(LONG_REASON);
    });
  });

  it("renders a muted dash for rows without a failureReason", () => {
    renderCard([
      {
        uid: "up-1",
        status: "up",
        durationMs: 42,
        region: "us-1",
        periodStart: "2026-07-01T10:00:00Z",
        periodType: "raw",
      },
    ]);

    const cell = screen.getByTestId("result-failure-reason-up-1");
    const dash = cell.querySelector("span");
    expect(dash?.textContent).toBe("–");
    expect(dash?.className).toContain("text-muted-foreground");
  });

  it("hides the header and cell below the sm breakpoint", () => {
    renderCard([
      {
        uid: "down-1",
        status: "down",
        durationMs: 500,
        region: "us-1",
        periodStart: "2026-07-01T10:00:00Z",
        periodType: "raw",
        failureReason: "HTTP 503",
      },
    ]);

    const header = screen.getByRole("columnheader", { name: "Failure reason" });
    expect(header.className).toContain("hidden");
    expect(header.className).toContain("sm:table-cell");
    const cell = screen.getByTestId("result-failure-reason-down-1");
    expect(cell.className).toContain("hidden");
    expect(cell.className).toContain("sm:table-cell");
  });

  it("does not navigate when the failure reason span is clicked", () => {
    renderCard([
      {
        uid: "down-1",
        status: "down",
        durationMs: 500,
        region: "us-1",
        periodStart: "2026-07-01T10:00:00Z",
        periodType: "raw",
        failureReason: LONG_REASON,
      },
    ]);

    const trigger = screen
      .getByTestId("result-failure-reason-down-1")
      .querySelector("span");
    expect(trigger).not.toBeNull();
    fireEvent.click(trigger as HTMLSpanElement);
    expect(mocks.navigate).not.toHaveBeenCalled();
  });
});
