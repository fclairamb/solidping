import type { Check } from "@/api/hooks";

// The dashboard's checks card lists every check, in the order the server
// returns for `GET /checks?sort=attention` (spec 2026-12-18-10): enabled
// checks that need attention first (latest status change first), then the
// healthy enabled checks by name, then the disabled checks. The order is
// computed over the whole org server-side, never on one page in the browser.

/** Checks loaded per page by the dashboard's checks card. */
export const GLANCE_PAGE_SIZE = 50;

export function effectiveStatus(check: Check): string | undefined {
  return check.status ?? check.lastResult?.status;
}

// The down / hard-down predicates that used to live here moved server-side to
// server/internal/handlers/checks/stats.go (isDownWireStatus /
// isHardDownWireStatus), where they are applied to the whole fleet instead of
// one page. Keeping a second copy here would let the two drift apart, which is
// exactly the failure mode the stats endpoint exists to prevent.

// Mirrors the server's bucket 0 of sort=attention: any status but up and
// created. The row uses it for the "since" timestamp.
export function isAttentionStatus(status?: string): boolean {
  return !!status && status !== "up" && status !== "created";
}

/** The loaded checks, flattened, and the UIDs each page brought. */
export interface LoadedCheckPages {
  checks: Check[];
  /** One entry per page that brought at least one new check. */
  uidPages: string[][];
}

/**
 * Flattens the pages of the sort=attention list and drops the checks already
 * seen: the order moves while the client pages (a check that changes status
 * changes bucket), so a later page can repeat a row. The first occurrence
 * wins. `uidPages` keeps the page boundaries for the strips requests, so a
 * new page never changes the UIDs of the previous ones.
 */
export function flattenCheckPages(
  pages: ReadonlyArray<{ data?: Check[] }> | undefined,
): LoadedCheckPages {
  const seen = new Set<string>();
  const checks: Check[] = [];
  const uidPages: string[][] = [];

  for (const page of pages ?? []) {
    const uids: string[] = [];
    for (const check of page.data ?? []) {
      if (seen.has(check.uid)) continue;
      seen.add(check.uid);
      checks.push(check);
      uids.push(check.uid);
    }
    if (uids.length > 0) uidPages.push(uids);
  }

  return { checks, uidPages };
}
