import { useEffect, useState } from "react";

/**
 * How often subscribers re-render to keep relative timestamps ("5 minutes
 * ago") fresh. Relative labels computed from Date.now() go stale when the
 * page's own API polling is off (`refreshIntervalSeconds: 0`) — this tick is
 * what keeps them honest without any network traffic.
 */
const DEFAULT_INTERVAL_MS = 30_000;

type TickListener = () => void;

// One interval shared by every mounted subscriber, started lazily and torn
// down when the last one unmounts — N cards must not mean N timers.
const listeners = new Set<TickListener>();
let timer: ReturnType<typeof setInterval> | undefined;

function refChanged() {
  const needed = listeners.size > 0 && timer === undefined;
  const unneeded = listeners.size === 0 && timer !== undefined;
  if (needed) {
    timer = setInterval(() => {
      for (const listener of listeners) listener();
    }, DEFAULT_INTERVAL_MS);
  } else if (unneeded) {
    clearInterval(timer);
    timer = undefined;
  }
}

/**
 * A wall-clock timestamp that re-renders the component at least every 30
 * seconds, even when nothing else re-renders. Purely a re-render trigger:
 * read Date.now() at render time, never store this value.
 */
export function useNow(): number {
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const listener: TickListener = () => setNow(Date.now());
    listeners.add(listener);
    refChanged();
    return () => {
      listeners.delete(listener);
      refChanged();
    };
  }, []);

  return now;
}
