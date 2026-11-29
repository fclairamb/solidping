/**
 * @vitest-environment jsdom
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { useState } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { ColorField } from "./color-field";

afterEach(cleanup);

function Harness({ initial, onEmit }: { initial?: string; onEmit: (v: string | undefined) => void }) {
  const [value, setValue] = useState<string | undefined>(initial);
  return (
    <ColorField
      name="brand"
      label="Brand"
      value={value}
      inherited="#da1d69"
      resetLabel="Reset"
      invalidLabel="Invalid color"
      onChange={(next) => {
        onEmit(next);
        setValue(next);
      }}
    />
  );
}

const picker = () => screen.getByTestId("color-field-brand-picker") as HTMLInputElement;
const hex = () => screen.getByTestId("color-field-brand-hex") as HTMLInputElement;

describe("ColorField", () => {
  it("typing a valid hex updates the picker and emits it", () => {
    const onEmit = vi.fn();
    render(<Harness onEmit={onEmit} />);
    fireEvent.change(hex(), { target: { value: "#00FF88" } });
    expect(onEmit).toHaveBeenLastCalledWith("#00ff88");
    expect(picker().value).toBe("#00ff88");
  });

  it("flags an invalid hex and does not emit it", () => {
    const onEmit = vi.fn();
    render(<Harness initial="#112233" onEmit={onEmit} />);
    fireEvent.change(hex(), { target: { value: "#12zz" } });
    expect(screen.getByTestId("color-field-brand-invalid").textContent).toBe("Invalid color");
    expect(onEmit).not.toHaveBeenCalled();
    expect(picker().value).toBe("#112233");
  });

  it("picking a color emits it and syncs the text", () => {
    const onEmit = vi.fn();
    render(<Harness onEmit={onEmit} />);
    fireEvent.change(picker(), { target: { value: "#abcdef" } });
    expect(onEmit).toHaveBeenLastCalledWith("#abcdef");
    expect(hex().value).toBe("#abcdef");
  });

  it("reset emits undefined and shows the inherited value as placeholder", () => {
    const onEmit = vi.fn();
    render(<Harness initial="#112233" onEmit={onEmit} />);
    fireEvent.click(screen.getByTestId("color-field-brand-reset"));
    expect(onEmit).toHaveBeenLastCalledWith(undefined);
    expect(hex().value).toBe("");
    expect(hex().placeholder).toBe("#da1d69");
    expect(picker().value).toBe("#da1d69");
  });
});
