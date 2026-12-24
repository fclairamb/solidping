// Shared field-error accessibility helpers for the per-check-type `Fields`
// components (and the shared check-form).
//
// Every field-level validation error must be programmatically associated with
// its control: the error <p> carries a stable DOM id (`check-<field>-error`)
// and the control gets `aria-invalid` plus an `aria-describedby` that includes
// that id (composed with the field's hint id when one exists). This is the
// same pattern status-page-form.tsx and maintenance-window-form.tsx use.
import type { FieldError } from "@/hooks/use-check-validation";
import { getFieldError } from "@/hooks/use-check-validation";

/** Stable DOM id for a check-form field's error message. */
export function fieldErrorId(field: string): string {
  return `check-${field}-error`;
}

/** Stable DOM id for a check-form field's hint/help message. */
export function fieldHintId(field: string): string {
  return `check-${field}-hint`;
}

/**
 * Props to spread onto a field control so assistive tech announces the
 * validation error. When the field has no error, the control is left clean
 * (no aria-invalid) and — when a hintId is given — still points at its hint
 * paragraph. Pass the same errors array the Fields component renders from.
 */
export function fieldErrorProps(
  errors: FieldError[],
  field: string,
  hintId?: string,
): {
  "aria-invalid"?: true;
  "aria-describedby"?: string;
} {
  const errorId = getFieldError(errors, field) ? fieldErrorId(field) : undefined;
  const describedBy = [hintId, errorId].filter(Boolean).join(" ");
  if (!errorId) {
    return hintId ? { "aria-describedby": hintId } : {};
  }
  return {
    "aria-invalid": true,
    "aria-describedby": describedBy || undefined,
  };
}

interface FieldErrorTextProps {
  errors: FieldError[];
  field: string;
  /** Optional data-testid for the error paragraph (id is always fieldErrorId). */
  testid?: string;
}

/**
 * The standard error paragraph for a check-form field: stable id, optional
 * testid, destructive styling. Renders nothing when the field has no error.
 */
export function FieldErrorText({ errors, field, testid }: FieldErrorTextProps) {
  const message = getFieldError(errors, field);
  if (!message) return null;
  return (
    <p id={fieldErrorId(field)} data-testid={testid} className="text-xs text-destructive">
      {message}
    </p>
  );
}
