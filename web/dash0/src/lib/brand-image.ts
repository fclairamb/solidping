/**
 * Client-side pre-check and downscale for brand images (status page logo and
 * favicon, organization logo). Refusing or shrinking an image before the upload
 * spares the user a full round-trip that ends in a 413.
 */

export interface BrandImageLimits {
  maxBytes: number;
  allowedTypes: string[];
}

export type BrandImageCheck = "ok" | "tooLarge" | "unsupportedType";

const EXTENSION_TYPES: Record<string, string> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  webp: "image/webp",
  gif: "image/gif",
  svg: "image/svg+xml",
  ico: "image/x-icon",
};

const ICO_TYPES = ["image/x-icon", "image/vnd.microsoft.icon"];
const RASTER_TYPES = ["image/png", "image/jpeg", "image/webp"];

/** The file's MIME type, falling back on the extension when the browser gave none. */
export function brandImageType(file: File): string {
  if (file.type) return file.type.toLowerCase();
  const ext = file.name.split(".").pop()?.toLowerCase() ?? "";
  return EXTENSION_TYPES[ext] ?? "";
}

function typeAllowed(type: string, allowed: string[]): boolean {
  if (allowed.includes(type)) return true;
  // The two ICO MIME types are interchangeable.
  return ICO_TYPES.includes(type) && allowed.some((a) => ICO_TYPES.includes(a));
}

export function checkBrandImage(
  file: File,
  { maxBytes, allowedTypes }: BrandImageLimits,
): BrandImageCheck {
  if (!typeAllowed(brandImageType(file), allowedTypes))
    return "unsupportedType";
  if (file.size > maxBytes) return "tooLarge";
  return "ok";
}

export type DownscaleResult =
  | { status: "unchanged"; file: File }
  | { status: "resized"; file: File }
  | { status: "tooLarge" };

function canvasToBlob(
  canvas: HTMLCanvasElement,
  type: string,
): Promise<Blob | null> {
  return new Promise((resolve) => canvas.toBlob(resolve, type, 0.9));
}

function baseName(name: string): string {
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(0, dot) : name;
}

/**
 * Shrinks a raster PNG/JPEG/WebP that is over maxBytes. Everything else (under
 * the cap, SVG, possibly animated GIF, ICO) is returned untouched: an image
 * that already fits is never silently changed.
 */
export async function downscaleBrandImage(
  file: File,
  { maxBytes, maxHeight }: { maxBytes: number; maxHeight: number },
): Promise<DownscaleResult> {
  if (file.size <= maxBytes) return { status: "unchanged", file };
  if (!RASTER_TYPES.includes(brandImageType(file)))
    return { status: "tooLarge" };

  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(file);
  } catch {
    return { status: "tooLarge" };
  }

  const scale = Math.min(1, maxHeight / bitmap.height);
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(bitmap.width * scale));
  canvas.height = Math.max(1, Math.round(bitmap.height * scale));
  // The canvas is transparent by default, so alpha is preserved.
  canvas.getContext("2d")?.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close?.();

  let type = "image/webp";
  let blob = await canvasToBlob(canvas, type);
  // A browser that cannot encode WebP silently hands back a PNG.
  if (!blob || blob.type !== type) {
    type = "image/png";
    blob = await canvasToBlob(canvas, type);
  }
  if (!blob || blob.size > maxBytes) return { status: "tooLarge" };

  const ext = type === "image/webp" ? "webp" : "png";
  return {
    status: "resized",
    file: new File([blob], `${baseName(file.name)}.${ext}`, { type }),
  };
}
