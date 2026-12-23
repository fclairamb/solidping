import { useEffect, useSyncExternalStore } from "react";

/**
 * The bridge with the native apps (iPhone, iPad, Android), which show this
 * dashboard in a web view and define `window.solidpingApp` before it loads:
 *
 * - `menu-shown` / `menu-hidden`: the sidebar with its "App settings" entry is
 *   there or not. Without it (login pages, older servers) the app shows its own
 *   settings button. A page load resets it.
 * - `open-settings`: the user chose "App settings".
 */
type NativeAppMessage = "menu-shown" | "menu-hidden" | "open-settings";

declare global {
  interface Window {
    solidpingApp?: { postMessage(message: string): void };
  }
}

const SEEN_KEY = "solidping_app_settings_seen";
const listeners = new Set<() => void>();

export function isInNativeApp(): boolean {
  return window.solidpingApp !== undefined;
}

function post(message: NativeAppMessage) {
  window.solidpingApp?.postMessage(message);
}

/** Draws under the phone's home indicator. `--safe-bottom` keeps controls off it. */
export function installNativeApp() {
  if (!isInNativeApp()) return;
  document.documentElement.classList.add("in-native-app");
  document
    .querySelector('meta[name="viewport"]')
    ?.setAttribute("content", "width=device-width, initial-scale=1.0, viewport-fit=cover");
}

/** Tells the app that the sidebar carries its settings entry. */
export function useNativeAppMenu() {
  useEffect(() => {
    post("menu-shown");
    return () => post("menu-hidden");
  }, []);
}

export function openNativeAppSettings() {
  localStorage.setItem(SEEN_KEY, "1");
  listeners.forEach((listener) => listener());
  post("open-settings");
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** True in an app until its settings were opened once: the entry is highlighted. */
export function useNativeAppSettingsNew(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => isInNativeApp() && localStorage.getItem(SEEN_KEY) === null,
  );
}
