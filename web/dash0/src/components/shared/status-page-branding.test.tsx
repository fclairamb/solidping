/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import "@/i18n";

const mutateAsync = vi.hoisted(() => vi.fn());
vi.mock("@/api/hooks", () => ({
  useUploadStatusPageAsset: () => ({ isPending: false, mutateAsync }),
  useClearStatusPageAsset: () => ({ isPending: false, mutateAsync: vi.fn() }),
}));
vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

const { AssetSlot } = await import("./status-page-branding");

afterEach(() => {
  cleanup();
  mutateAsync.mockReset();
});

function renderSlot() {
  render(
    <AssetSlot
      org="acme"
      page={{ uid: "p1" } as never}
      kind="logo"
      label="Logo"
      hint="hint"
      accept="image/png,image/svg+xml"
      limits={{ maxBytes: 100, maxHeight: 50 }}
      previewSize={64}
    />,
  );
  return screen.getByTestId("status-page-asset-input-logo");
}

describe("AssetSlot pre-check", () => {
  it("refuses an oversized SVG without calling the upload", async () => {
    const input = renderSlot();
    const svg = new File([new Uint8Array(500)], "big.svg", {
      type: "image/svg+xml",
    });
    fireEvent.change(input, { target: { files: [svg] } });
    const error = await screen.findByTestId("status-page-asset-error-logo");
    expect(error.textContent).toContain("larger than");
    expect(mutateAsync).not.toHaveBeenCalled();
  });

  it("refuses an unsupported type without calling the upload", async () => {
    const input = renderSlot();
    const pdf = new File(["x"], "a.pdf", { type: "application/pdf" });
    fireEvent.change(input, { target: { files: [pdf] } });
    await screen.findByTestId("status-page-asset-error-logo");
    expect(mutateAsync).not.toHaveBeenCalled();
  });

  it("uploads a valid file", async () => {
    mutateAsync.mockResolvedValue({});
    const input = renderSlot();
    const png = new File(["x"], "a.png", { type: "image/png" });
    fireEvent.change(input, { target: { files: [png] } });
    await waitFor(() => expect(mutateAsync).toHaveBeenCalledWith(png));
  });
});
