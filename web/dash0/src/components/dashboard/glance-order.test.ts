import { describe, expect, it } from "vitest";

import type { Check } from "@/api/hooks";
import { orderChecksForGlance } from "@/components/dashboard/glance-order";

function check(slug: string, status: string, enabled = true): Check {
  return { uid: slug, slug, name: slug, status, enabled } as Check;
}

describe("orderChecksForGlance", () => {
  it("does not put a disabled down check in the attention group", () => {
    // solidping-business#17: a disabled check keeps its last status. A paused
    // "down" check used to jump to the top of the glance card as if failing.
    const ordered = orderChecksForGlance([
      check("b-healthy", "up"),
      check("a-paused", "down", false),
      check("c-failing", "down"),
    ]);

    expect(ordered.map((c) => c.slug)).toEqual(["c-failing", "b-healthy", "a-paused"]);
  });
});

describe("orderChecksForGlance limit", () => {
  const many = Array.from({ length: 120 }, (_, i) =>
    check(`c${String(i).padStart(3, "0")}`, i % 20 === 0 ? "down" : "up"),
  );

  it.each([10, 25, 50, 100])("returns %i rows, attention first", (limit) => {
    const rows = orderChecksForGlance(many, limit);
    expect(rows).toHaveLength(limit);
    // 6 down checks (0,20,...,100) come first.
    expect(rows.slice(0, 6).every((c) => c.status === "down")).toBe(true);
    expect(rows[6].status).toBe("up");
  });

  it("defaults to 10 rows", () => {
    expect(orderChecksForGlance(many)).toHaveLength(10);
  });

  it("returns every check when there are fewer than the limit", () => {
    expect(orderChecksForGlance(many.slice(0, 7), 25)).toHaveLength(7);
  });
});
