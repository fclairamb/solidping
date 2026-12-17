import { describe, expect, it } from "vitest";
import { withoutActiveIncidentUpdates } from "./recent-updates";

const recent = [{ uid: "u1" }, { uid: "u2" }, { uid: "u3" }];

describe("withoutActiveIncidentUpdates", () => {
  it("drops the thread updates of an active publication", () => {
    const active = [{ updates: [{ uid: "u2" }] }];
    expect(withoutActiveIncidentUpdates(recent, active).map((u) => u.uid)).toEqual([
      "u1",
      "u3",
    ]);
  });

  it("keeps the same update once the publication resolved (no longer active)", () => {
    expect(withoutActiveIncidentUpdates(recent, []).map((u) => u.uid)).toEqual([
      "u1",
      "u2",
      "u3",
    ]);
  });

  it("tolerates missing lists", () => {
    expect(withoutActiveIncidentUpdates(undefined, undefined)).toEqual([]);
    expect(withoutActiveIncidentUpdates(recent, [{}])).toHaveLength(3);
  });
});
