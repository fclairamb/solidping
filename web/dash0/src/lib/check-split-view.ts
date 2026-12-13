// Split view of the checks page (issue 154, step 3): the list on the left, a
// compact preview of one check on the right. These helpers hold the pane
// width, the per-browser preference, and the J/K order.

export const PREVIEW_MIN_WIDTH = 360;
export const PREVIEW_MAX_WIDTH = 900;
export const PREVIEW_DEFAULT_WIDTH = 480;
export const PREVIEW_KEY_STEP = 24;

const widthStorageKey = "solidping.checks.splitView.width";
const preferenceStorageKey = "solidping.checks.splitView.on";

/** A check uid or slug as `?preview=` accepts it. */
export const previewParamRegex = /^[A-Za-z0-9][A-Za-z0-9-]{0,99}$/;

function readStored(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeStored(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // Storage full or blocked: the setting just doesn't persist.
  }
}

export function clampPreviewWidth(width: number): number {
  if (!Number.isFinite(width)) return PREVIEW_DEFAULT_WIDTH;
  return Math.min(PREVIEW_MAX_WIDTH, Math.max(PREVIEW_MIN_WIDTH, Math.round(width)));
}

export function readPreviewWidth(): number {
  const stored = readStored(widthStorageKey);
  return stored === null ? PREVIEW_DEFAULT_WIDTH : clampPreviewWidth(Number(stored));
}

export function writePreviewWidth(width: number) {
  writeStored(widthStorageKey, String(width));
}

/** Whether this browser last left the checks page in split view. */
export function readSplitPreference(): boolean {
  return readStored(preferenceStorageKey) === "1";
}

export function writeSplitPreference(on: boolean) {
  writeStored(preferenceStorageKey, on ? "1" : "0");
}

/**
 * The check J (+1) or K (-1) moves the preview to, in the order the rows are
 * shown. With nothing previewed yet (or a check no longer shown), J starts at
 * the first row and K at the last. Stays put at either end.
 */
export function stepPreview(uids: readonly string[], current: string | undefined, step: 1 | -1): string | undefined {
  if (uids.length === 0) return undefined;
  const index = current ? uids.indexOf(current) : -1;
  if (index === -1) return step === 1 ? uids[0] : uids[uids.length - 1];
  return uids[Math.min(uids.length - 1, Math.max(0, index + step))];
}
