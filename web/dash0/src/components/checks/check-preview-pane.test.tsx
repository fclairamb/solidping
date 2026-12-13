/**
 * @vitest-environment jsdom
 *
 * Split view preview pane (issue 154, step 3): the empty state in every
 * locale against a one-locale i18next instance (a missing key echoes back raw
 * and fails here), and the keyboard resize.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import i18next from "i18next";
import { I18nextProvider, initReactI18next } from "react-i18next";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import checksEn from "@/locales/en/checks.json";
import checksFr from "@/locales/fr/checks.json";
import checksDe from "@/locales/de/checks.json";
import checksEs from "@/locales/es/checks.json";
import checksZh from "@/locales/zh/checks.json";
import { PREVIEW_DEFAULT_WIDTH, PREVIEW_MIN_WIDTH } from "@/lib/check-split-view";
import { CheckPreviewPane } from "./check-preview-pane";

const bundles: Record<string, Record<string, unknown>> = {
  en: checksEn,
  fr: checksFr,
  de: checksDe,
  es: checksEs,
  zh: checksZh,
};

afterEach(() => {
  cleanup();
  window.localStorage.clear();
});

describe.each(Object.keys(bundles))("CheckPreviewPane (%s)", (lng) => {
  const renderPane = () => {
    const i18n = i18next.createInstance();
    void i18n.use(initReactI18next).init({
      lng,
      fallbackLng: false,
      resources: { [lng]: { checks: bundles[lng] } },
      ns: ["checks"],
      defaultNS: "checks",
      interpolation: { escapeValue: false },
    });
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <CheckPreviewPane org="acme" checkUid={undefined} onClose={vi.fn()} />
        </I18nextProvider>
      </QueryClientProvider>,
    );
  };

  it("shows the empty state with no raw keys", () => {
    renderPane();
    expect(screen.getByTestId("check-preview-empty")).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/splitView\./);
    expect(screen.getByTestId("check-preview-pane").getAttribute("aria-label")).not.toMatch(/splitView\./);
  });

  it("resizes with the keyboard and keeps the width", () => {
    renderPane();
    const separator = screen.getByTestId("check-preview-resize");
    fireEvent.keyDown(separator, { key: "ArrowLeft" });
    expect(separator.getAttribute("aria-valuenow")).toBe(String(PREVIEW_DEFAULT_WIDTH + 24));
    fireEvent.keyDown(separator, { key: "End" });
    expect(separator.getAttribute("aria-valuenow")).toBe(String(PREVIEW_MIN_WIDTH));
    expect(window.localStorage.getItem("solidping.checks.splitView.width")).toBe(String(PREVIEW_MIN_WIDTH));
  });
});
