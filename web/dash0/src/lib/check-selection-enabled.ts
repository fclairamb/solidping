// Which checks of the list's selection are enabled, and which are disabled:
// decides the bulk "Disable" and "Enable" buttons (issue 1750).

interface CheckState {
  uid: string;
  enabled?: boolean;
}

/** `known` plus the state of every given check, the given ones winning. */
export function rememberEnabled(
  known: ReadonlyMap<string, boolean>,
  checks: readonly CheckState[],
): ReadonlyMap<string, boolean> {
  const next = new Map(known);
  // The API always sends `enabled`; an absent one reads as enabled, as in the rows.
  checks.forEach((check) => next.set(check.uid, check.enabled !== false));
  return next;
}

/** Splits the selected uids by state, in selection order. */
export function splitByEnabled(
  uids: readonly string[],
  known: ReadonlyMap<string, boolean>,
): { enabled: string[]; disabled: string[] } {
  return {
    enabled: uids.filter((uid) => known.get(uid) !== false),
    disabled: uids.filter((uid) => known.get(uid) === false),
  };
}
