/**
 * @vitest-environment jsdom
 *
 * The tab-title hook: every page sets a distinct, locale-reactive
 * document.title (PageHeader calls it with its translated title, so a
 * language switch must update the tab too), and it must only touch
 * document.title when the value actually changes.
 */
import { afterEach, describe, expect, it } from "vitest";
import { fireEvent, render } from "@testing-library/react";
import { useState } from "react";
import { useDocumentTitle } from "./use-document-title";

afterEach(() => {
  document.title = "";
});

function Probe({ title }: { title?: string | null }) {
  useDocumentTitle(title);
  return null;
}

describe("useDocumentTitle", () => {
  it("suffices the given title with the product name", () => {
    render(<Probe title="Checks" />);
    expect(document.title).toBe("Checks — SolidPing");
  });

  it("falls back to the bare product name without a title", () => {
    render(<Probe />);
    expect(document.title).toBe("SolidPing");
  });

  it("updates reactively when the title changes (e.g. a language switch)", () => {
    function Switchable() {
      const [title, setTitle] = useState("Checks");
      return (
        <>
          <button onClick={() => setTitle("Prüfungen")}>switch</button>
          <Probe title={title} />
        </>
      );
    }
    const { getByRole } = render(<Switchable />);
    expect(document.title).toBe("Checks — SolidPing");
    fireEvent.click(getByRole("button"));
    expect(document.title).toBe("Prüfungen — SolidPing");
  });

  it("only writes document.title when the value differs", () => {
    const { rerender } = render(<Probe title="Checks" />);
    expect(document.title).toBe("Checks — SolidPing");
    // Simulate another writer having set a different value: as long as the
    // title prop itself does not change, the hook must not reassign and must
    // not clobber the foreign title.
    document.title = "Something Else";
    rerender(<Probe title="Checks" />);
    expect(document.title).toBe("Something Else");
    // A changed prop does write.
    rerender(<Probe title="Incidents" />);
    expect(document.title).toBe("Incidents — SolidPing");
  });

  it("unmount leaves the last title in place (no reset needed)", () => {
    const { unmount } = render(<Probe title="Checks" />);
    unmount();
    expect(document.title).toBe("Checks — SolidPing");
  });
});
