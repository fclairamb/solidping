/**
 * @vitest-environment jsdom
 *
 * Spec 2026-12-16-22: "Remove the samples" opens the bulk delete without the
 * typed count, which the dialog still asks for otherwise.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "@/i18n";

const ELEVEN = Array.from({ length: 11 }, (_, i) => `00000000-0000-0000-0000-0000000000${String(i).padStart(2, "0")}`);

vi.mock("@/api/hooks", () => ({
  useDeleteSelectedChecksPreview: () => ({
    data: { dryRun: true, deleted: ELEVEN, skipped: [] },
    isLoading: false,
  }),
  useDeleteSelectedChecks: () => ({ mutate: vi.fn(), isPending: false }),
}));

import { DeleteBulkDialog, needsTypedConfirmation } from "./delete-bulk";

afterEach(cleanup);

function renderDialog(skipTypedConfirmation?: boolean) {
  render(
    <DeleteBulkDialog
      org="acme"
      checkUids={ELEVEN}
      open
      onOpenChange={() => {}}
      onDeleted={() => {}}
      skipTypedConfirmation={skipTypedConfirmation}
    />,
  );
}

describe("DeleteBulkDialog typed confirmation", () => {
  it("asks for the typed count above 10 checks", () => {
    renderDialog();
    expect(screen.getByTestId("checks-bulk-delete-confirm-input")).toBeTruthy();
    expect(screen.getByTestId("checks-bulk-delete-confirm").hasAttribute("disabled")).toBe(true);
  });

  it("asks for none with skipTypedConfirmation, and still lists what goes", () => {
    renderDialog(true);
    expect(screen.queryByTestId("checks-bulk-delete-confirm-input")).toBeNull();
    expect(screen.getByTestId("checks-bulk-delete-summary").textContent).toContain("11");
    expect(screen.getByTestId("checks-bulk-delete-confirm").hasAttribute("disabled")).toBe(false);
  });

  it("decides on the count and the flag", () => {
    expect(needsTypedConfirmation(10)).toBe(false);
    expect(needsTypedConfirmation(11)).toBe(true);
    expect(needsTypedConfirmation(11, true)).toBe(false);
  });
});
