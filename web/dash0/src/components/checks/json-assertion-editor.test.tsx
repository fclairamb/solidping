/**
 * @vitest-environment jsdom
 *
 * Issue #1694: with one assertion set, the editor offered no way to add a
 * second one. A lone assertion is a leaf with no group around it, and only a
 * group showed the "Add assertion" button, so MQTT (and HTTP) checks could not
 * combine several assertions with AND from the dashboard.
 */
import { useState } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import "@/i18n";
import {
  JsonAssertionEditor,
  type AssertionNode,
} from "./json-assertion-editor";

afterEach(cleanup);

function Harness({
  initial,
  onValue,
}: {
  initial: AssertionNode | null;
  onValue: (value: AssertionNode | null) => void;
}) {
  const [value, setValue] = useState<AssertionNode | null>(initial);
  return (
    <JsonAssertionEditor
      value={value}
      onChange={(next) => {
        setValue(next);
        onValue(next);
      }}
    />
  );
}

describe("JsonAssertionEditor", () => {
  it("adds a second assertion to a lone one by wrapping both in an AND group", () => {
    const leaf: AssertionNode = {
      type: "assertion",
      path: "$.temperature",
      operator: "lt",
      value: "30",
    };
    let latest: AssertionNode | null = leaf;
    render(<Harness initial={leaf} onValue={(v) => (latest = v)} />);

    fireEvent.click(screen.getByTestId("json-assertion-add-another"));

    expect(latest).toEqual({
      type: "and",
      children: [
        leaf,
        { type: "assertion", path: "", operator: "eq", value: "" },
      ],
    });
    expect(screen.getAllByTestId("json-assertion-path")).toHaveLength(2);
    expect(screen.getByTestId("json-assertion-group-hint").textContent).toBe(
      "all of these must pass",
    );
    // The group has its own add button: the top-level one is gone.
    expect(screen.queryByTestId("json-assertion-add-another")).toBeNull();
    expect(screen.getByTestId("json-assertion-add-in-group")).toBeTruthy();
  });

  it("explains an OR group", () => {
    render(
      <Harness
        initial={{
          type: "or",
          children: [{ type: "assertion", path: "$.a", operator: "exists" }],
        }}
        onValue={() => {}}
      />,
    );
    expect(screen.getByTestId("json-assertion-group-hint").textContent).toBe(
      "at least one must pass",
    );
  });
});
