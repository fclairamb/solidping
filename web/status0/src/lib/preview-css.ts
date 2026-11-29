import { useEffect, useState } from "react";
import type { ThemeSettings } from "@/lib/theme-css";

/*
 * Preview protocol, for the dash0 editors. Both messages are only listened to
 * with `?preview=1`, from the same origin, and only with a valid shape:
 *
 *   {type: "sp:preview-css",   css: string}
 *   {type: "sp:preview-theme", theme: ThemeSettings | null,
 *                              mode: "light" | "dark" | null}
 *
 * `theme` is the draft `settings.theme` (null = no theme). `mode` forces the
 * preview to light or dark by toggling `html.dark`, WITHOUT writing the
 * visitor's stored preference; `null` hands control back to that preference.
 * Each message replaces the previous draft wholesale.
 */
export const PREVIEW_THEME_MESSAGE_TYPE = "sp:preview-theme";

export type PreviewMode = "light" | "dark" | null;

export interface PreviewThemeMessage {
  type: typeof PREVIEW_THEME_MESSAGE_TYPE;
  theme: ThemeSettings | null;
  mode: PreviewMode;
}

/** Narrows an untrusted `MessageEvent.data` to a PreviewThemeMessage. */
export function isPreviewThemeMessage(data: unknown): data is PreviewThemeMessage {
  if (typeof data !== "object" || data === null) return false;
  const candidate = data as Record<string, unknown>;
  if (candidate.type !== PREVIEW_THEME_MESSAGE_TYPE) return false;
  if (candidate.mode !== null && candidate.mode !== "light" && candidate.mode !== "dark") return false;
  return candidate.theme === null || (typeof candidate.theme === "object" && !Array.isArray(candidate.theme));
}

/** The message of a same-origin event, or null for anything else. */
export function acceptPreviewThemeEvent(
  event: { origin: string; data: unknown },
  ownOrigin: string,
): PreviewThemeMessage | null {
  if (event.origin !== ownOrigin) return null;
  return isPreviewThemeMessage(event.data) ? event.data : null;
}

/**
 * Applies a preview mode to the root element. `null` restores what the
 * visitor's stored preference (or the system) says, never touching storage.
 */
export function applyPreviewMode(
  root: { classList: { toggle(name: string, force: boolean): unknown } },
  mode: PreviewMode,
  stored: string | null,
  prefersDark: boolean,
): void {
  const dark = mode !== null ? mode === "dark" : stored === "dark" || (!stored && prefersDark);
  root.classList.toggle("dark", dark);
}

/**
 * Message the dash0 appearance editor posts into the preview iframe.
 *
 * Kept intentionally boring: a literal discriminator plus a string payload, so
 * the receiving side can validate it exhaustively without a schema library.
 */
export const PREVIEW_CSS_MESSAGE_TYPE = "sp:preview-css";

export interface PreviewCssMessage {
  type: typeof PREVIEW_CSS_MESSAGE_TYPE;
  css: string;
}

/**
 * Returns true when the current URL asks for preview mode (`?preview=1`).
 *
 * Preview mode is the ONLY state in which this page listens for postMessage.
 * A normal public visit installs no listener at all, so there is no message
 * surface to attack on the real status page.
 */
export function isPreviewMode(): boolean {
  if (typeof window === "undefined") return false;
  return new URLSearchParams(window.location.search).get("preview") === "1";
}

/**
 * Narrows an untrusted `MessageEvent.data` to a PreviewCssMessage.
 *
 * Anything that is not an object with exactly the expected discriminator and a
 * string `css` is rejected — including the framework noise other tools post
 * into iframes (React DevTools, Vite HMR, webpack, extensions).
 */
function isPreviewCssMessage(data: unknown): data is PreviewCssMessage {
  if (typeof data !== "object" || data === null) return false;
  const candidate = data as Record<string, unknown>;
  return (
    candidate.type === PREVIEW_CSS_MESSAGE_TYPE &&
    typeof candidate.css === "string"
  );
}

/**
 * Resolves the stylesheet the page should render.
 *
 * Outside preview mode this is simply the value fetched from the API. Inside
 * preview mode (`?preview=1`) the page also accepts live drafts from its
 * embedder, but only when BOTH hold:
 *
 *   1. `event.origin === window.location.origin` — dash0 and status0 are served
 *      from the same origin, so a cross-origin frame can never drive the
 *      preview; and
 *   2. the payload matches the `{type: 'sp:preview-css', css: string}` shape.
 *
 * A draft (including the empty string, which is how the editor shows "no
 * custom CSS") wins over the fetched value until the next message.
 */
export function usePreviewCss(fetched: string | undefined): string | undefined {
  const [draft, setDraft] = useState<string | undefined>(undefined);

  useEffect(() => {
    if (!isPreviewMode()) return;

    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return;
      if (!isPreviewCssMessage(event.data)) return;
      setDraft(event.data.css);
    };

    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  return draft ?? fetched;
}

/**
 * Resolves the structured theme the page should render, same rules as
 * usePreviewCss: the fetched value outside preview mode; in preview mode a
 * same-origin, well-formed `sp:preview-theme` draft (null = "no theme") wins,
 * and its `mode` forces light/dark on `html.dark`.
 */
export function usePreviewTheme(fetched: ThemeSettings | undefined): ThemeSettings | undefined {
  const [draft, setDraft] = useState<{ theme: ThemeSettings | null } | undefined>(undefined);
  const [mode, setMode] = useState<PreviewMode | undefined>(undefined);

  useEffect(() => {
    if (!isPreviewMode()) return;

    const onMessage = (event: MessageEvent) => {
      const message = acceptPreviewThemeEvent(event, window.location.origin);
      if (!message) return;
      setDraft({ theme: message.theme });
      setMode(message.mode);
    };

    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  useEffect(() => {
    if (mode === undefined) return;
    applyPreviewMode(
      document.documentElement,
      mode,
      localStorage.getItem("theme"),
      window.matchMedia("(prefers-color-scheme: dark)").matches,
    );
  }, [mode]);

  if (draft) return draft.theme ?? undefined;
  return fetched;
}
