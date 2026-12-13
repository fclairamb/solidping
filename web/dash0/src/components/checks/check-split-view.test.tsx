/**
 * @vitest-environment jsdom
 *
 * Split view (issue 154, step 3): the list pane and the empty preview in
 * every locale against a one-locale i18next instance (a missing key echoes
 * back raw and fails here), the keyboard resize, and the inactive pass-through.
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
import { LIST_DEFAULT_HEIGHT, LIST_MIN_HEIGHT } from "@/lib/check-split-view";
import { CheckSplitView } from "./check-split-view";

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

describe.each(Object.keys(bundles))("CheckSplitView (%s)", (lng) => {
  const renderPane = (active = true) => {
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
          <CheckSplitView active={active} org="acme" checkUid={undefined} onClose={vi.fn()}>
            <p data-testid="the-list">list</p>
          </CheckSplitView>
        </I18nextProvider>
      </QueryClientProvider>,
    );
  };

  it("shows the list on top and the empty preview, with no raw keys", () => {
    renderPane();
    expect(screen.getByTestId("check-split-list").contains(screen.getByTestId("the-list"))).toBe(true);
    expect(screen.getByTestId("check-preview-empty")).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/splitView\./);
    expect(screen.getByTestId("check-preview-pane").getAttribute("aria-label")).not.toMatch(/splitView\./);
  });

  it("resizes with the keyboard and keeps the width", () => {
    renderPane();
    const separator = screen.getByTestId("check-preview-resize");
    fireEvent.keyDown(separator, { key: "ArrowDown" });
    expect(separator.getAttribute("aria-valuenow")).toBe(String(LIST_DEFAULT_HEIGHT + 40));
    fireEvent.keyDown(separator, { key: "Home" });
    expect(separator.getAttribute("aria-valuenow")).toBe(String(LIST_MIN_HEIGHT));
    expect(window.localStorage.getItem("solidping.checks.splitView.listHeight")).toBe(String(LIST_MIN_HEIGHT));
  });

  it("renders the list alone when inactive", () => {
    renderPane(false);
    expect(screen.getByTestId("the-list")).toBeTruthy();
    expect(screen.queryByTestId("check-split-view")).toBeNull();
  });
});
