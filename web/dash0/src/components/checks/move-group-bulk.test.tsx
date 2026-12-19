/**
 * @vitest-environment jsdom
 *
 * The bulk "Move to group" dialog picks its group with the searchable
 * CheckGroupPicker, like the other group fields of the dashboard
 * (solidping-business#191): typing narrows the list, "No group" stays
 * available, and the move sends the chosen group (or "" to ungroup).
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";
import * as hooks from "@/api/hooks";
import type { CheckGroup } from "@/api/hooks";
import { MoveGroupBulkDialog } from "./move-group-bulk";

vi.mock("@/api/hooks", async () => {
  const actual = await vi.importActual<typeof import("@/api/hooks")>("@/api/hooks");
  return {
    ...actual,
    useCheckGroups: vi.fn(),
    useCheckGroup: vi.fn(),
    useBulkUpdateChecks: vi.fn(),
  };
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const group = (uid: string, name: string): CheckGroup =>
  ({ uid, name, slug: name.toLowerCase().replace(/\s+/g, "-"), checkCount: 1 }) as CheckGroup;

function setup() {
  vi.mocked(hooks.useCheckGroups).mockReturnValue({
    data: [group("g1", "Databases"), group("g2", "Private locations"), group("g3", "Tooling")],
  } as never);
  vi.mocked(hooks.useCheckGroup).mockReturnValue({ data: undefined, isError: false } as never);
  const mutate = vi.fn();
  vi.mocked(hooks.useBulkUpdateChecks).mockReturnValue({ mutate, isPending: false } as never);
  render(
    <MoveGroupBulkDialog
      org="test"
      checkUids={["c1", "c2"]}
      open
      onOpenChange={() => {}}
      onApplied={() => {}}
    />,
  );
  return mutate;
}

const openPicker = () => fireEvent.click(screen.getByTestId("move-group-select"));

describe("MoveGroupBulkDialog", () => {
  it("filters the groups with a search box", () => {
    setup();
    openPicker();
    const search = screen.getByTestId("check-group-picker-search");
    expect(screen.getByTestId("check-group-picker-option-tooling")).toBeTruthy();

    fireEvent.change(search, { target: { value: "priv" } });
    expect(screen.getByTestId("check-group-picker-option-private-locations")).toBeTruthy();
    expect(screen.queryByTestId("check-group-picker-option-tooling")).toBeNull();
    expect(screen.queryByTestId("check-group-picker-option-databases")).toBeNull();
  });

  it("moves the checks into the picked group", () => {
    const mutate = setup();
    openPicker();
    fireEvent.click(screen.getByTestId("check-group-picker-option-tooling"));
    expect(screen.getByTestId("move-group-select").textContent).toContain("Tooling");

    fireEvent.click(screen.getByTestId("move-group-confirm"));
    expect(mutate).toHaveBeenCalledWith(
      { checkUids: ["c1", "c2"], changes: { checkGroupUid: "g3" } },
      expect.anything(),
    );
  });

  it("keeps a 'No group' entry that takes the checks out of their group", () => {
    const mutate = setup();
    openPicker();
    fireEvent.click(screen.getByTestId("check-group-picker-option-none"));
    expect(screen.getByTestId("move-group-select").textContent).toContain("No group");

    fireEvent.click(screen.getByTestId("move-group-confirm"));
    expect(mutate).toHaveBeenCalledWith(
      { checkUids: ["c1", "c2"], changes: { checkGroupUid: "" } },
      expect.anything(),
    );
  });
});
