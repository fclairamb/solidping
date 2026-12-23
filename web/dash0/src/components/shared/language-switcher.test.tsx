/**
 * @vitest-environment jsdom
 *
 * Accessible-name and selection-semantics contract of the language switcher:
 *
 * - The trigger's accessible name must contain the visible language code
 *   ("EN") as well as the word "Language", so a speech-input user who says
 *   "click EN" hits the button they see.
 * - The options are radio items (role="menuitemradio" with aria-checked), so
 *   the current selection is conveyed by semantics rather than by a bare ✓
 *   character.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";
import { LanguageSwitcher } from "./language-switcher";

const changeLanguage = vi.hoisted(() => vi.fn().mockResolvedValue(undefined));

vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({ changeLanguage }),
}));

afterEach(() => {
  cleanup();
  changeLanguage.mockClear();
});

function renderSwitcher() {
  return render(<LanguageSwitcher />);
}

describe("LanguageSwitcher", () => {
  it("names the trigger with the visible code and the word Language", () => {
    renderSwitcher();
    const trigger = screen.getByTestId("language-switcher");
    const name = trigger.getAttribute("aria-label") ?? "";
    expect(name).toContain("EN");
    expect(name.toLowerCase()).toContain("language");
    expect(screen.getByTestId("language-switcher-code").textContent).toBe("EN");
  });

  it("exposes options as menuitemradio and marks the current one checked", async () => {
    renderSwitcher();
    fireEvent.pointerDown(screen.getByTestId("language-switcher"), { button: 0 });

    const option = await screen.findByTestId("language-switcher-option-en");
    expect(option.getAttribute("role")).toBe("menuitemradio");
    expect(option.getAttribute("aria-checked")).toBe("true");
    // The selected check mark is drawn by the radio item's indicator, not
    // read out as text.
    expect(option.textContent).not.toContain("✓");

    const other = screen.getByTestId("language-switcher-option-de");
    expect(other.getAttribute("role")).toBe("menuitemradio");
    expect(other.getAttribute("aria-checked")).toBe("false");
  });

  it("keeps the click behavior: picking a language calls changeLanguage", async () => {
    renderSwitcher();
    fireEvent.pointerDown(screen.getByTestId("language-switcher"), { button: 0 });
    fireEvent.click(await screen.findByTestId("language-switcher-option-de"));
    await vi.waitFor(() => {
      expect(changeLanguage).toHaveBeenCalledWith("de");
    });
  });
});
