/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { SidebarProvider } from "@/components/ui/sidebar";
import { useNativeAppMenu } from "@/lib/native-app";
import { AppSettingsHint, AppSettingsLink } from "./app-settings-link";

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));

function Sidebar() {
  useNativeAppMenu();
  return (
    <SidebarProvider>
      <AppSettingsHint />
      <AppSettingsLink />
    </SidebarProvider>
  );
}

describe("AppSettingsLink", () => {
  const postMessage = vi.fn();

  beforeEach(() => {
    localStorage.clear();
    postMessage.mockClear();
    window.matchMedia ??= vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    });
  });
  afterEach(() => {
    cleanup();
    delete window.solidpingApp;
  });

  it("is absent in a browser", () => {
    render(<Sidebar />);
    expect(screen.queryByTestId("app-settings-link")).toBeNull();
    expect(screen.queryByTestId("app-settings-new")).toBeNull();
  });

  it("tells the app when the menu comes and goes", () => {
    window.solidpingApp = { postMessage };
    const { unmount } = render(<Sidebar />);
    expect(postMessage.mock.calls).toEqual([["menu-shown"]]);
    unmount();
    expect(postMessage).toHaveBeenLastCalledWith("menu-hidden");
  });

  it("is highlighted until it is opened once", () => {
    window.solidpingApp = { postMessage };
    render(<Sidebar />);
    expect(screen.getAllByTestId("app-settings-new")).toHaveLength(2);
    fireEvent.click(screen.getByTestId("app-settings-link"));
    expect(postMessage).toHaveBeenLastCalledWith("open-settings");
    expect(screen.queryByTestId("app-settings-new")).toBeNull();
  });
});
