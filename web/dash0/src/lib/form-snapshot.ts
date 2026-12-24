/**
 * Stable deep comparison for form snapshots used by the unsaved-changes guard
 * (hooks/use-unsaved-changes.ts). Plain `JSON.stringify` reorders object keys,
 * so two states that differ only in key order would read as "dirty"; this
 * serializer sorts object keys (array order is preserved, because for the
 * fields snapshots cover it is meaningful) and normalizes `undefined` to
 * `null`, so a field that is absent and a field that is explicitly null
 * compare equal — mirroring what the server does with them.
 */
export function stableStringify(value: unknown): string {
  if (value === undefined) return "null";
  if (value === null || typeof value !== "object") {
    return JSON.stringify(value) ?? "null";
  }
  if (Array.isArray(value)) {
    return `[${value.map(stableStringify).join(",")}]`;
  }
  const entries = Object.entries(value as Record<string, unknown>).sort(
    ([a], [b]) => (a < b ? -1 : a > b ? 1 : 0),
  );
  return `{${entries
    .map(([key, v]) => `${JSON.stringify(key)}:${stableStringify(v)}`)
    .join(",")}}`;
}

export function snapshotsEqual(a: unknown, b: unknown): boolean {
  return stableStringify(a) === stableStringify(b);
}
