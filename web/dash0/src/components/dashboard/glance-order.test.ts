import { describe, expect, it } from "vitest";

import type { Check } from "@/api/hooks";
import {
  flattenCheckPages,
  isAttentionStatus,
} from "@/components/dashboard/glance-order";

function check(uid: string): Check {
  return { uid, slug: uid, name: uid, status: "up", enabled: true } as Check;
}

describe("flattenCheckPages", () => {
  it("returns nothing before the first page", () => {
    expect(flattenCheckPages(undefined)).toEqual({ checks: [], uidPages: [] });
  });

  it("keeps the server order and the page boundaries", () => {
    const { checks, uidPages } = flattenCheckPages([
      { data: [check("a"), check("b")] },
      { data: [check("c")] },
    ]);

    expect(checks.map((c) => c.uid)).toEqual(["a", "b", "c"]);
    expect(uidPages).toEqual([["a", "b"], ["c"]]);
  });

  it("drops a check a later page repeats, and a page left empty", () => {
    // The order moves while the client pages: a check that changed status
    // between two requests can come back on the next page.
    const { checks, uidPages } = flattenCheckPages([
      { data: [check("a"), check("b")] },
      { data: [check("b"), check("c")] },
      { data: [check("a")] },
      {},
    ]);

    expect(checks.map((c) => c.uid)).toEqual(["a", "b", "c"]);
    expect(uidPages).toEqual([["a", "b"], ["c"]]);
  });
});

describe("isAttentionStatus", () => {
  it("is every status but up and created", () => {
    expect(isAttentionStatus("down")).toBe(true);
    expect(isAttentionStatus("warning")).toBe(true);
    expect(isAttentionStatus("up")).toBe(false);
    expect(isAttentionStatus("created")).toBe(false);
    expect(isAttentionStatus(undefined)).toBe(false);
  });
});
