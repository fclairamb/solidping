/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  brandImageType,
  checkBrandImage,
  downscaleBrandImage,
} from "./brand-image";

const ALLOWED = ["image/png", "image/svg+xml", "image/x-icon", "image/gif"];
const file = (name: string, type: string, size: number) =>
  new File([new Uint8Array(size)], name, { type });

afterEach(() => vi.unstubAllGlobals());

describe("checkBrandImage", () => {
  const limits = { maxBytes: 100, allowedTypes: ALLOWED };

  it("accepts a small allowed file", () => {
    expect(checkBrandImage(file("a.png", "image/png", 10), limits)).toBe("ok");
  });
  it("accepts a file exactly at the cap", () => {
    expect(checkBrandImage(file("a.png", "image/png", 100), limits)).toBe("ok");
  });
  it("flags an oversized file", () => {
    expect(checkBrandImage(file("a.png", "image/png", 101), limits)).toBe(
      "tooLarge",
    );
  });
  it("flags an unsupported type", () => {
    expect(checkBrandImage(file("a.pdf", "application/pdf", 1), limits)).toBe(
      "unsupportedType",
    );
  });
  it("falls back on the extension when the type is empty", () => {
    expect(brandImageType(file("logo.SVG", "", 1))).toBe("image/svg+xml");
    expect(checkBrandImage(file("logo.svg", "", 1), limits)).toBe("ok");
    expect(checkBrandImage(file("logo.xyz", "", 1), limits)).toBe(
      "unsupportedType",
    );
    expect(checkBrandImage(file("noext", "", 1), limits)).toBe(
      "unsupportedType",
    );
  });
  it("treats both ICO MIME types as the same", () => {
    expect(
      checkBrandImage(file("f.ico", "image/vnd.microsoft.icon", 1), limits),
    ).toBe("ok");
  });
});

describe("downscaleBrandImage", () => {
  const limits = { maxBytes: 100, maxHeight: 50 };

  function stubCanvas(blobFor: (type: string) => Blob | null) {
    const drawImage = vi.fn();
    const canvas = {
      width: 0,
      height: 0,
      getContext: () => ({ drawImage }),
      toBlob: (cb: (b: Blob | null) => void, type: string) => cb(blobFor(type)),
    };
    vi.spyOn(document, "createElement").mockReturnValue(
      canvas as unknown as HTMLElement,
    );
    return canvas;
  }
  const bitmap = (w: number, h: number) => ({
    width: w,
    height: h,
    close: vi.fn(),
  });

  it("leaves a file under the cap untouched", async () => {
    const f = file("a.png", "image/png", 10);
    expect(await downscaleBrandImage(f, limits)).toEqual({
      status: "unchanged",
      file: f,
    });
  });

  it.each([
    ["a.svg", "image/svg+xml"],
    ["a.gif", "image/gif"],
    ["a.ico", "image/x-icon"],
  ])("never re-encodes %s", async (name, type) => {
    const create = vi.fn();
    vi.stubGlobal("createImageBitmap", create);
    expect(await downscaleBrandImage(file(name, type, 500), limits)).toEqual({
      status: "tooLarge",
    });
    expect(create).not.toHaveBeenCalled();
  });

  it("resizes to WebP keeping the aspect ratio and base name", async () => {
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn().mockResolvedValue(bitmap(400, 200)),
    );
    const canvas = stubCanvas(
      (t) => new Blob([new Uint8Array(20)], { type: t }),
    );
    const res = await downscaleBrandImage(
      file("my.logo.png", "image/png", 500),
      limits,
    );
    expect(res.status).toBe("resized");
    if (res.status !== "resized") return;
    expect(canvas.height).toBe(50);
    expect(canvas.width).toBe(100);
    expect(res.file.name).toBe("my.logo.webp");
    expect(res.file.type).toBe("image/webp");
  });

  it("does not upscale a small-dimension image", async () => {
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn().mockResolvedValue(bitmap(10, 20)),
    );
    const canvas = stubCanvas(
      (t) => new Blob([new Uint8Array(20)], { type: t }),
    );
    await downscaleBrandImage(file("a.jpg", "image/jpeg", 500), limits);
    expect(canvas.height).toBe(20);
  });

  it("falls back to PNG when WebP cannot be encoded", async () => {
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn().mockResolvedValue(bitmap(100, 100)),
    );
    stubCanvas(
      (t) =>
        new Blob([new Uint8Array(20)], {
          type: t === "image/webp" ? "image/png" : t,
        }),
    );
    const res = await downscaleBrandImage(
      file("a.png", "image/png", 500),
      limits,
    );
    expect(res.status === "resized" && res.file.name).toBe("a.png");
  });

  it("reports tooLarge when the result is still over the cap", async () => {
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn().mockResolvedValue(bitmap(100, 100)),
    );
    stubCanvas((t) => new Blob([new Uint8Array(500)], { type: t }));
    expect(
      await downscaleBrandImage(file("a.png", "image/png", 900), limits),
    ).toEqual({
      status: "tooLarge",
    });
  });

  it("reports tooLarge when encoding yields nothing", async () => {
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn().mockResolvedValue(bitmap(100, 100)),
    );
    stubCanvas(() => null);
    expect(
      await downscaleBrandImage(file("a.png", "image/png", 900), limits),
    ).toEqual({
      status: "tooLarge",
    });
  });

  it("reports tooLarge when the image cannot be decoded", async () => {
    vi.stubGlobal(
      "createImageBitmap",
      vi.fn().mockRejectedValue(new Error("bad")),
    );
    expect(
      await downscaleBrandImage(file("a.png", "image/png", 900), limits),
    ).toEqual({
      status: "tooLarge",
    });
  });
});
