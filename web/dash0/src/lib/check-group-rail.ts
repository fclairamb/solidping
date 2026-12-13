import { useCallback, useState } from "react";

import type { CheckGroup } from "@/api/hooks";
import { groupChildren } from "@/lib/check-group-tree";

// Helpers of the checks-page group rail (components/checks/check-group-rail.tsx).

export const RAIL_MIN_WIDTH = 180;
export const RAIL_MAX_WIDTH = 420;
export const RAIL_DEFAULT_WIDTH = 240;
export const RAIL_KEY_STEP = 16;

/** Statuses counted as failing on a rail entry: a check that is down. */
const FAILING_STATUSES = ["down"] as const;

export interface RailCounts {
  /** Enabled checks of the group and its sub-groups. */
  total: number;
  /** Of those, the failing ones. */
  failing: number;
}

/**
 * Counts shown on each rail entry, keyed by group uid. memberStatusCounts
 * already covers the sub-groups; a server that omits it falls back to the
 * direct checkCount summed over the subtree, with no failing count.
 */
export function railCounts(groups: readonly CheckGroup[]): Map<string, RailCounts> {
  const children = groupChildren(groups);
  const out = new Map<string, RailCounts>();
  const subtreeCheckCount = (uid: string, seen: Set<string>): number => {
    if (seen.has(uid)) return 0;
    seen.add(uid);
    const own = groups.find((g) => g.uid === uid)?.checkCount ?? 0;
    return (children.get(uid) ?? []).reduce((sum, child) => sum + subtreeCheckCount(child.uid, seen), own);
  };
  for (const group of groups) {
    const counts = group.memberStatusCounts;
    if (counts) {
      const total = Object.values(counts).reduce((sum, n) => sum + n, 0);
      const failing = FAILING_STATUSES.reduce((sum, s) => sum + (counts[s] ?? 0), 0);
      out.set(group.uid, { total, failing });
    } else {
      out.set(group.uid, { total: subtreeCheckCount(group.uid, new Set()), failing: 0 });
    }
  }
  return out;
}

/** Clamp a stored or dragged width into the allowed range. */
export function clampRailWidth(width: number): number {
  if (!Number.isFinite(width)) return RAIL_DEFAULT_WIDTH;
  return Math.min(RAIL_MAX_WIDTH, Math.max(RAIL_MIN_WIDTH, Math.round(width)));
}

const widthStorageKey = "solidping.checks.groupRail.width";
const hiddenStorageKey = "solidping.checks.groupRail.hidden";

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

/** Hidden/shown state of the rail, persisted per browser. */
export function useGroupRailHidden(): [boolean, (hidden: boolean) => void] {
  const [hidden, setHidden] = useState(() => readStored(hiddenStorageKey) === "1");
  const update = useCallback((next: boolean) => {
    setHidden(next);
    writeStored(hiddenStorageKey, next ? "1" : "0");
  }, []);
  return [hidden, update];
}


/** The stored rail width, or the default. */
export function readRailWidth(): number {
  const stored = readStored(widthStorageKey);
  return stored === null ? RAIL_DEFAULT_WIDTH : clampRailWidth(Number(stored));
}

export function writeRailWidth(width: number) {
  writeStored(widthStorageKey, String(width));
}
