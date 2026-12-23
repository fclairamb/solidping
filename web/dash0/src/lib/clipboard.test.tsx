/**
 * @vitest-environment jsdom
 *
 * Issue #1772: over plain HTTP from anything other than localhost,
 * `navigator.clipboard` is undefined. Copying must still work, inside a Radix
 * dialog too, and a failed copy must never be reported as a success.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { toast } from "sonner";
import "@/i18n";
import { RecoveryCodesDialog } from "@/components/security/RecoveryCodesDialog";
import { StatusPageThemeTransfer } from "@/components/shared/status-page-theme-transfer";
import { copyText, copyTextOrToast } from "./clipboard";

let copied: string | null;
let copiedFrom: HTMLElement | null;
// jsdom has no execCommand: this one copies what a browser would, the
// selection of the focused textarea.
const execCommand = vi.fn((command: string) => {
  const el = document.activeElement;
  if (command !== "copy" || !(el instanceof HTMLTextAreaElement)) return false;
  copied = el.value.slice(el.selectionStart, el.selectionEnd);
  copiedFrom = el;
  return true;
});

function setClipboard(value: unknown) {
  Object.defineProperty(navigator, "clipboard", { value, configurable: true });
}

beforeEach(() => {
  copied = null;
  copiedFrom = null;
  setClipboard(undefined);
  Object.defineProperty(document, "execCommand", { value: execCommand, configurable: true });
  vi.spyOn(toast, "success").mockReturnValue(1);
  vi.spyOn(toast, "error").mockReturnValue(1);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  execCommand.mockClear();
  Reflect.deleteProperty(navigator, "clipboard");
  Reflect.deleteProperty(document, "execCommand");
});

describe("copyText", () => {
  it("uses the Clipboard API when there is one", async () => {
    const writeText = vi.fn(async () => {});
    setClipboard({ writeText });
    await copyText("hello");
    expect(writeText).toHaveBeenCalledWith("hello");
    expect(execCommand).not.toHaveBeenCalled();
  });

  it("copies without the Clipboard API, then cleans up and gives the focus back", async () => {
    render(<button data-testid="copy">copy</button>);
    const button = screen.getByTestId("copy");
    button.focus();
    await copyText("line 1\nline 2");
    expect(copied).toBe("line 1\nline 2");
    expect(copiedFrom?.className).toContain("ph-no-capture");
    expect(document.querySelector("textarea")).toBeNull();
    expect(document.activeElement).toBe(button);
  });

  it("falls back when the Clipboard API refuses", async () => {
    setClipboard({ writeText: vi.fn(async () => Promise.reject(new Error("NotAllowedError"))) });
    await copyText("hello");
    expect(copied).toBe("hello");
  });

  it("rejects when nothing was copied", async () => {
    execCommand.mockReturnValueOnce(false);
    await expect(copyText("hello")).rejects.toThrow();
    expect(document.querySelector("textarea")).toBeNull();
  });
});

describe("copyTextOrToast", () => {
  it("shows an error and returns false when nothing was copied", async () => {
    execCommand.mockReturnValueOnce(false);
    expect(await copyTextOrToast("hello")).toBe(false);
    expect(toast.error).toHaveBeenCalledWith("Could not copy to the clipboard");
  });
});

describe("copy buttons without the Clipboard API", () => {
  it("Copy theme copies the JSON", async () => {
    render(
      <StatusPageThemeTransfer theme={{ light: { card: "#ffffff" } }} pageSlug="acme" onImport={() => {}} />,
    );
    fireEvent.click(screen.getByTestId("theme-copy"));
    await waitFor(() => expect(toast.success).toHaveBeenCalled());
    expect(copied).toContain("#ffffff");
    expect(toast.error).not.toHaveBeenCalled();
  });

  function copyRecoveryCodes() {
    render(<RecoveryCodesDialog open codes={["code-1", "code-2"]} onClose={() => {}} />);
    const button = document.querySelector("svg.lucide-copy")!.closest("button")!;
    button.focus();
    fireEvent.click(button);
  }

  it("copies from inside a dialog, whose focus trap keeps the focus in", async () => {
    copyRecoveryCodes();
    await waitFor(() => expect(toast.success).toHaveBeenCalled());
    expect(copied).toBe("code-1\ncode-2");
  });

  it("does not say copied when the copy failed", async () => {
    execCommand.mockReturnValueOnce(false);
    copyRecoveryCodes();
    await waitFor(() => expect(toast.error).toHaveBeenCalled());
    expect(toast.success).not.toHaveBeenCalled();
  });
});
