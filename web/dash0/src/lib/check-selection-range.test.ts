/**
 * @vitest-environment jsdom
 */
import { describe, expect, it } from "vitest";

import { renderedCheckRowUids, uidRange } from "@/lib/check-selection-range";

describe("uidRange", () => {
  const order = ["a", "b", "c", "d", "e"];

  it("returns the rows between anchor and target, both included", () => {
    expect(uidRange(order, "b", "d")).toEqual(["b", "c", "d"]);
  });

  it("works upwards", () => {
    expect(uidRange(order, "e", "c")).toEqual(["c", "d", "e"]);
  });

  it("is empty when the anchor is no longer on screen", () => {
    expect(uidRange(order, "z", "c")).toEqual([]);
    expect(uidRange(order, "a", "z")).toEqual([]);
  });
});

describe("renderedCheckRowUids", () => {
  it("lists check rows in document order", () => {
    document.body.innerHTML = `
      <table><tbody>
        <tr data-testid="check-row" data-check-uid="u1"></tr>
        <tr data-testid="other-row" data-check-uid="x"></tr>
      </tbody></table>
      <table><tbody>
        <tr data-testid="check-row" data-check-uid="u2"></tr>
      </tbody></table>`;
    expect(renderedCheckRowUids()).toEqual(["u1", "u2"]);
  });
});
