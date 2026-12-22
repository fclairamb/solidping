/**
 * @vitest-environment jsdom
 *
 * The context's properties are optional: only the set ones take room, and the
 * "Add property" menu lists the others.
 */
import { useState } from "react";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import "@/i18n";

import type { ContextPropertyValues } from "@/lib/knowledge";

import { ContextProperties } from "./context-properties";

const changed = vi.fn<(value: ContextPropertyValues) => void>();

function Harness({ initial, disabled }: { initial: ContextPropertyValues; disabled?: boolean }) {
  const [value, setValue] = useState(initial);
  return (
    <ContextProperties
      value={value}
      onChange={(next) => {
        changed(next);
        setValue(next);
      }}
      disabled={disabled}
    />
  );
}

const openMenu = () => fireEvent.keyDown(screen.getByTestId("knowledge-property-add"), { key: "Enter" });

beforeAll(() => {
  Element.prototype.scrollIntoView ??= () => {};
});
afterEach(cleanup);

describe("ContextProperties", () => {
  it("shows only the add button when nothing is set", () => {
    render(<Harness initial={{}} />);
    expect(screen.getByTestId("knowledge-properties").textContent).toBe("Add property");
    openMenu();
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual([
      "Owner",
      "Access",
      "Logs",
      "Criticality",
    ]);
  });

  it("shows stored properties and offers only the others", () => {
    render(<Harness initial={{ owner: "team-core", criticality: "high" }} />);
    expect(screen.getByTestId<HTMLInputElement>("knowledge-field-owner").value).toBe("team-core");
    expect(screen.getByTestId("knowledge-field-criticality").textContent).toBe("High");
    openMenu();
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Access", "Logs"]);
  });

  it("adds the last property, focuses it and drops the menu", async () => {
    render(<Harness initial={{ owner: "a", access: "b", criticality: "low" }} />);
    openMenu();
    fireEvent.click(screen.getByTestId("knowledge-property-option-logs"));
    const logs = await screen.findByTestId("knowledge-field-logs");
    await waitFor(() => expect(document.activeElement).toBe(logs));
    expect(screen.queryByTestId("knowledge-property-add")).toBeNull();
    fireEvent.change(logs, { target: { value: "journalctl" } });
    expect(changed).toHaveBeenLastCalledWith({ owner: "a", access: "b", criticality: "low", logs: "journalctl" });
  });

  it("removes a property, keeps the focus in the row and offers it again", () => {
    render(<Harness initial={{ owner: "a", access: "b", logs: "c", criticality: "low" }} />);
    const remove = screen.getByRole("button", { name: "Remove Access" });
    fireEvent.click(remove);
    expect(changed).toHaveBeenLastCalledWith({ owner: "a", access: undefined, logs: "c", criticality: "low" });
    expect(document.activeElement).toBe(screen.getByTestId("knowledge-property-add"));
    openMenu();
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Access"]);
  });

  it("keeps a property being cleared in place", () => {
    render(<Harness initial={{ owner: "a" }} />);
    fireEvent.change(screen.getByTestId("knowledge-field-owner"), { target: { value: "" } });
    expect(screen.getByTestId("knowledge-field-owner")).toBeTruthy();
  });

  it("is plain text when read only, and nothing when empty", () => {
    const { unmount } = render(<Harness initial={{ owner: "team-core", criticality: "high" }} disabled />);
    expect(screen.getByTestId("knowledge-properties").textContent).toBe("Ownerteam-coreCriticalityHigh");
    expect(screen.queryAllByRole("button")).toHaveLength(0);
    unmount();
    render(<Harness initial={{}} disabled />);
    expect(screen.queryByTestId("knowledge-properties")).toBeNull();
  });
});
