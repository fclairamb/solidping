// Split view of the checks page (issue 154, step 3): the list on top, a
// compact preview of one check below it. These helpers hold the height of
// the list pane, the per-browser preference, and the J/K order.

export const LIST_MIN_HEIGHT = 160;
export const LIST_MAX_HEIGHT = 1200;
export const LIST_DEFAULT_HEIGHT = 360;
export const LIST_KEY_STEP = 40;

const heightStorageKey = "solidping.checks.splitView.listHeight";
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

export function clampListHeight(height: number): number {
  if (!Number.isFinite(height)) return LIST_DEFAULT_HEIGHT;
  return Math.min(LIST_MAX_HEIGHT, Math.max(LIST_MIN_HEIGHT, Math.round(height)));
}

export function readListHeight(): number {
  const stored = readStored(heightStorageKey);
  return stored === null ? LIST_DEFAULT_HEIGHT : clampListHeight(Number(stored));
}

export function writeListHeight(height: number) {
  writeStored(heightStorageKey, String(height));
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
