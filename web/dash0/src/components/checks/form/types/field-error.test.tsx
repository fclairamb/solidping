/**
 * @vitest-environment jsdom
 *
 * Field-error semantics for check-form and its per-type field modules (the
 * "PR 4" remediation): every field-level validation error must be announced
 * to assistive tech — the control carries `aria-invalid` and an
 * `aria-describedby` that references the visible error paragraph's stable id.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render } from "@testing-library/react";
import "@/i18n";

import { FieldErrorText, fieldErrorId, fieldErrorProps } from "./field-error";
import type { FieldError } from "@/hooks/use-check-validation";

afterEach(cleanup);

describe("fieldErrorProps", () => {
  const errors: FieldError[] = [{ name: "url", message: "URL is required" }];

  it("marks the control invalid and points at the error paragraph", () => {
    expect(fieldErrorProps(errors, "url")).toEqual({
      "aria-invalid": true,
      "aria-describedby": fieldErrorId("url"),
    });
  });

  it("composes the hint id with the error id", () => {
    expect(fieldErrorProps(errors, "url", "check-url-hint")).toEqual({
      "aria-invalid": true,
      "aria-describedby": `check-url-hint ${fieldErrorId("url")}`,
    });
  });

  it("leaves a clean control untouched when the field has no error", () => {
    expect(fieldErrorProps([], "url")).toEqual({});
    expect(fieldErrorProps([], "url", "check-url-hint")).toEqual({
      "aria-describedby": "check-url-hint",
    });
    expect(fieldErrorProps([{ name: "host", message: "x" }], "url")).toEqual({});
  });
});

describe("FieldErrorText", () => {
  it("renders the message with the field's stable error id", () => {
    const { getByTestId } = render(
      <FieldErrorText
        errors={[{ name: "host", message: "Host is required" }]}
        field="host"
        testid="check-host-error"
      />,
    );
    const p = getByTestId("check-host-error");
    expect(p.tagName).toBe("P");
    expect(p.id).toBe(fieldErrorId("host"));
    expect(p.textContent).toBe("Host is required");
    expect(p.className).toContain("text-destructive");
  });

  it("renders nothing when the field has no error", () => {
    const { container } = render(
      <FieldErrorText errors={[]} field="host" />,
    );
    expect(container.querySelector("p")).toBeNull();
  });
});
