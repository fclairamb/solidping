import i18next from "i18next";
import { toast } from "sonner";
import { NO_CAPTURE_CLASS } from "@/lib/no-capture";

/** Layers that trap focus: Radix sends focus back inside when it leaves them. */
const FOCUS_TRAP_SELECTOR = '[role="dialog"], [role="alertdialog"], [role="menu"]';

/**
 * Copies through a hidden textarea and `document.execCommand("copy")`, which
 * also works on an insecure origin. Returns whether the text was copied.
 */
function copyWithTextarea(text: string): boolean {
  const active = document.activeElement;
  // Inside a dialog or a menu, the textarea has to live in that layer: its
  // focus trap would take the focus back from a child of <body>.
  const host = active?.closest(FOCUS_TRAP_SELECTOR) ?? document.body;

  const textarea = document.createElement("textarea");
  // Before the value is set: the text can be a secret, keep it out of replays.
  textarea.className = NO_CAPTURE_CLASS;
  textarea.readOnly = true; // No on-screen keyboard.
  textarea.tabIndex = -1;
  textarea.setAttribute("aria-hidden", "true");
  textarea.style.cssText =
    "position:fixed;top:0;left:0;width:1px;height:1px;padding:0;border:0;opacity:0;font-size:16px;user-select:text;-webkit-user-select:text";
  textarea.value = text;
  host.appendChild(textarea);

  try {
    textarea.focus({ preventScroll: true });
    textarea.select();
    textarea.setSelectionRange(0, text.length);
    // Without the focus, execCommand would copy some other selection.
    return document.activeElement === textarea && document.execCommand("copy");
  } catch {
    return false;
  } finally {
    // Focus goes back first: removing the focused element would move it to <body>.
    if (active instanceof HTMLElement) active.focus({ preventScroll: true });
    textarea.remove();
  }
}

/**
 * Copies `text` to the clipboard, and rejects when it was not copied: show the
 * "copied" feedback only once it resolves.
 *
 * Always use this instead of `navigator.clipboard`, which is undefined when the
 * dashboard is opened over plain HTTP from anything other than localhost.
 */
export async function copyText(text: string): Promise<void> {
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Refused (permission, iframe policy): try the fallback.
    }
  }
  if (!copyWithTextarea(text)) throw new Error("copy to clipboard failed");
}

/** `copyText` for callers without their own error message: a failure shows a toast and returns false. */
export async function copyTextOrToast(text: string): Promise<boolean> {
  try {
    await copyText(text);
    return true;
  } catch {
    toast.error(i18next.t("common:copyFailed"));
    return false;
  }
}
