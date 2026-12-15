// Shift-click range selection on the checks list: every row from the last
// clicked one to the shift-clicked one.

/**
 * The uids from `anchor` to `target` included, in `order` (either direction).
 * Empty when either is not in `order`.
 */
export function uidRange(order: readonly string[], anchor: string, target: string): string[] {
  const from = order.indexOf(anchor);
  const to = order.indexOf(target);
  if (from < 0 || to < 0) return [];
  return order.slice(Math.min(from, to), Math.max(from, to) + 1);
}

/** The uids of the check rows on screen, top to bottom (collapsed sections excluded). */
export function renderedCheckRowUids(root: ParentNode = document): string[] {
  return Array.from(root.querySelectorAll<HTMLElement>('[data-testid="check-row"][data-check-uid]')).map(
    (row) => row.dataset.checkUid ?? "",
  );
}
