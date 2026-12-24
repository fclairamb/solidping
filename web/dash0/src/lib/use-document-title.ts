import { useEffect } from "react";

/**
 * Sets the browser tab title for the current page, reactively: the effect
 * re-runs whenever `title` changes (including a language switch, since the
 * caller passes an already-translated string), and restores the bare product
 * name when no title is given.
 *
 * TanStack Router's static `head()` is set at route definition time and cannot
 * react to the active locale, so pages set their titles here instead —
 * PageHeader calls this hook with its translated `title` prop, covering every
 * org route in one place; routes without a PageHeader call it directly.
 *
 * The write is idempotent: assigning `document.title` triggers layout work in
 * some browsers, so the value is only written when it actually differs.
 */
export function useDocumentTitle(title?: string | null) {
  useEffect(() => {
    const next = title ? `${title} — SolidPing` : "SolidPing";
    if (document.title !== next) {
      document.title = next;
    }
  }, [title]);
}
