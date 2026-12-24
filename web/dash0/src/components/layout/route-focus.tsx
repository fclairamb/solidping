import { useEffect, useRef } from "react";
import { useRouterState } from "@tanstack/react-router";

/**
 * Moves keyboard focus to `<main id="main">` whenever the URL's pathname
 * changes. Without this, a keyboard visitor who activates a sidebar link lands
 * on a document whose focus is still on the link they just left — sometimes a
 * link that no longer exists — and has to re-traverse the whole chrome before
 * reaching the new page's content.
 *
 * Subscribed to the pathname ONLY, never search params: in-page data
 * refreshes, filter changes and query-string toggles must not yank focus.
 * The initial mount is skipped too, so a fresh page load (or a reload, where
 * the browser restores focus itself) is left alone.
 *
 * Renders nothing.
 */
export function RouteFocus() {
  const pathname = useRouterState({ select: (s) => s.location.pathname });
  const skipFirst = useRef(true);

  useEffect(() => {
    if (skipFirst.current) {
      skipFirst.current = false;
      return;
    }
    document.getElementById("main")?.focus({ preventScroll: false });
  }, [pathname]);

  return null;
}
