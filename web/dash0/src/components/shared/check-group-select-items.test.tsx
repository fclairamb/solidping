/**
 * @vitest-environment jsdom
 *
 * Issue #1318: the group <Select> of the check form (and of the bulk "Move to
 * group" dialog) listed groups flat, in API order, so a sub-group sat apart
 * from its parent. CheckGroupSelectItems lays them out as the tree.
 */
import { afterEach, beforeAll, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";

import { Select, SelectContent, SelectTrigger, SelectValue } from "@/components/ui/select";
import { CheckGroupSelectItems } from "./check-group-select-items";

// platform > payments > card ; platform > search ; billing (top level)
const groups = [
  { uid: "card", slug: "card", name: "Card API", sortOrder: 0, parentUid: "payments" },
  { uid: "billing", slug: "billing", name: "Billing", sortOrder: 2 },
  { uid: "search", slug: "search", name: "Search", sortOrder: 1, parentUid: "platform" },
  { uid: "platform", slug: "platform", name: "Platform", sortOrder: 1 },
  { uid: "payments", slug: "payments", name: "Payments", sortOrder: 0, parentUid: "platform" },
];

beforeAll(() => {
  // Radix Select scrolls the selected item into view and probes pointer
  // capture; jsdom implements neither.
  Element.prototype.scrollIntoView ??= () => {};
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.releasePointerCapture ??= () => {};
});

afterEach(cleanup);

describe("CheckGroupSelectItems", () => {
  it("lists each sub-group under its parent, indented by depth", () => {
    render(
      <Select open value="none">
        <SelectTrigger>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <CheckGroupSelectItems groups={groups} testIdPrefix="opt-" />
        </SelectContent>
      </Select>,
    );

    const options = screen.getAllByRole("option");
    expect(options.map((o) => `${o.getAttribute("data-depth")}:${o.textContent}`)).toEqual([
      "0:Platform",
      "1:Payments",
      "2:Card API",
      "1:Search",
      "0:Billing",
    ]);
    expect(screen.getByTestId("opt-platform").style.paddingLeft).toBe("");
    expect(screen.getByTestId("opt-payments").style.paddingLeft).toBe("3rem");
    expect(screen.getByTestId("opt-card").style.paddingLeft).toBe("4rem");
  });
});
