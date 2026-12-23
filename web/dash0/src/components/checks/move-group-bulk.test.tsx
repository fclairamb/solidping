/**
 * @vitest-environment jsdom
 *
 * The bulk "Move to group" dialog picks its group with the searchable
 * CheckGroupPicker, like the other group fields of the dashboard
 * (solidping-business#191): typing narrows the list, "No group" stays
 * available, and the move sends the chosen group (or "" to ungroup).
 *
 * It can also create the group (solidping-business#227): from the picker's
 * "New group" entry, or right away when the org has none.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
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
    useCreateCheckGroup: vi.fn(),
  };
});

const createMutate = vi.fn();
const onApplied = vi.fn();
const onOpenChange = vi.fn();

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const group = (uid: string, name: string): CheckGroup =>
  ({ uid, name, slug: name.toLowerCase().replace(/\s+/g, "-"), checkCount: 1 }) as CheckGroup;

const GROUPS = [group("g1", "Databases"), group("g2", "Private locations"), group("g3", "Tooling")];

const listGroups = (groups: CheckGroup[] | null) =>
  vi.mocked(hooks.useCheckGroups).mockReturnValue({ data: groups ?? undefined } as never);

function setup(groups: CheckGroup[] | null = GROUPS) {
  listGroups(groups);
  vi.mocked(hooks.useCreateCheckGroup).mockReturnValue({ mutate: createMutate, isPending: false } as never);
  vi.mocked(hooks.useCheckGroup).mockReturnValue({ data: undefined, isError: false } as never);
  const mutate = vi.fn();
  vi.mocked(hooks.useBulkUpdateChecks).mockReturnValue({ mutate, isPending: false } as never);
  render(
    <MoveGroupBulkDialog
      org="test"
      checkUids={["c1", "c2"]}
      open
      onOpenChange={onOpenChange}
      onApplied={onApplied}
    />,
  );
  return mutate;
}

type Callbacks = { onSuccess: (data: unknown) => void; onError: (err: unknown) => void };

/** Settles the last call of a mocked mutation, as the server's answer would. */
const settle = (mutate: ReturnType<typeof vi.fn>, how: keyof Callbacks, value: unknown) =>
  act(() => (mutate.mock.lastCall![1] as Callbacks)[how](value));

const nameInput = () => screen.getByTestId("move-group-new-name-input") as HTMLInputElement;
const confirmButton = () => screen.getByTestId("move-group-confirm") as HTMLButtonElement;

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

  it("offers to create the searched group when none matches, then creates and moves in one step", () => {
    const mutate = setup();
    openPicker();
    const create = () => screen.getByTestId("check-group-picker-option-create");
    expect(create().textContent).toBe("New Group");

    const search = screen.getByTestId("check-group-picker-search");
    fireEvent.change(search, { target: { value: "tool" } });
    expect(create().textContent).toBe("New Group");
    fireEvent.change(search, { target: { value: " Payments " } });
    expect(create().textContent).toBe("Create “Payments”");

    fireEvent.keyDown(search, { key: "Enter" });
    expect(createMutate).not.toHaveBeenCalled();
    expect(nameInput().value).toBe("Payments");

    fireEvent.click(confirmButton());
    expect(createMutate).toHaveBeenCalledWith({ name: "Payments" }, expect.anything());
    expect(mutate).not.toHaveBeenCalled();

    settle(createMutate, "onSuccess", group("g9", "Payments"));
    expect(mutate).toHaveBeenCalledWith(
      { checkUids: ["c1", "c2"], changes: { checkGroupUid: "g9" } },
      expect.anything(),
    );

    settle(mutate, "onSuccess", { data: [{ uid: "c1" }, { uid: "c2" }] });
    expect(onApplied).toHaveBeenCalledTimes(1);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("keeps Enter on the first match, not on the create entry", () => {
    setup();
    openPicker();
    const search = screen.getByTestId("check-group-picker-search");
    fireEvent.change(search, { target: { value: "tool" } });
    fireEvent.keyDown(search, { key: "Enter" });
    expect(screen.getByTestId("move-group-select").textContent).toContain("Tooling");
  });

  it("opens on the name of the new group when the org has none", () => {
    setup([]);
    expect(screen.queryByTestId("move-group-select")).toBeNull();
    expect(screen.queryByTestId("move-group-pick-existing")).toBeNull();
    expect(document.activeElement).toBe(nameInput());
    expect(confirmButton().disabled).toBe(true);

    fireEvent.change(nameInput(), { target: { value: "   " } });
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    expect(createMutate).not.toHaveBeenCalled();

    fireEvent.change(nameInput(), { target: { value: "Payments" } });
    fireEvent.keyDown(nameInput(), { key: "Enter" });
    expect(createMutate).toHaveBeenCalledWith({ name: "Payments" }, expect.anything());
  });

  it("shows the picker while the groups are unknown", () => {
    setup(null);
    expect(screen.getByTestId("move-group-select")).toBeTruthy();
  });

  it("goes back from the new group to the existing ones", () => {
    setup();
    openPicker();
    fireEvent.click(screen.getByTestId("check-group-picker-option-create"));
    fireEvent.click(screen.getByTestId("move-group-pick-existing"));
    expect(screen.getByTestId("move-group-select")).toBeTruthy();
  });

  it("retries only the move when the group was created but the move failed", () => {
    const mutate = setup([]);
    fireEvent.change(nameInput(), { target: { value: "Payments" } });
    fireEvent.click(confirmButton());

    listGroups([group("g9", "Payments")]);
    settle(createMutate, "onSuccess", group("g9", "Payments"));
    settle(mutate, "onError", new Error("boom"));
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(onApplied).not.toHaveBeenCalled();
    expect(screen.getByTestId("move-group-select").textContent).toContain("Payments");

    fireEvent.click(confirmButton());
    expect(createMutate).toHaveBeenCalledTimes(1);
    expect(mutate).toHaveBeenCalledTimes(2);
    expect(mutate).toHaveBeenLastCalledWith(
      { checkUids: ["c1", "c2"], changes: { checkGroupUid: "g9" } },
      expect.anything(),
    );
  });

  it("keeps the typed name and moves nothing when the group cannot be created", () => {
    const mutate = setup([]);
    fireEvent.change(nameInput(), { target: { value: "Payments" } });
    fireEvent.click(confirmButton());
    settle(createMutate, "onError", new Error("boom"));
    expect(mutate).not.toHaveBeenCalled();
    expect(nameInput().value).toBe("Payments");
    expect(confirmButton().disabled).toBe(false);
  });
});
