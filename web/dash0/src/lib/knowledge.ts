// Helpers of the Knowledge editor (spec 2026-12-11-11).
import type { KnowledgeFields } from "@/api/knowledge";

/** Lines the server would refuse are checked server-side; these only warn. */
const WARNING_PATTERN = /\b(password|token|secret)\s*[:=]/i;

/** 1-based lines that look like they hold a secret ("password: ..."). */
export function secretWarningLines(text: string): number[] {
  return text
    .split("\n")
    .flatMap((line, index) => (WARNING_PATTERN.test(line) ? [index + 1] : []));
}

export type DiffLine = { kind: "same" | "added" | "removed"; text: string };

/** Line diff from `before` to `after` (longest common subsequence). */
export function lineDiff(before: string, after: string): DiffLine[] {
  const a = before.split("\n");
  const b = after.split("\n");
  const lcs: number[][] = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0));

  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      lcs[i][j] = a[i] === b[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    }
  }

  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;

  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      out.push({ kind: "same", text: a[i] });
      i++;
      j++;
    } else if (lcs[i + 1][j] >= lcs[i][j + 1]) {
      out.push({ kind: "removed", text: a[i++] });
    } else {
      out.push({ kind: "added", text: b[j++] });
    }
  }

  while (i < a.length) out.push({ kind: "removed", text: a[i++] });
  while (j < b.length) out.push({ kind: "added", text: b[j++] });

  return out;
}

/** UTF-8 size of a string, as the server counts the budget. */
export function byteLength(text: string): number {
  return new TextEncoder().encode(text).length;
}

/** A comma-separated input as a list of trimmed, non-empty values. */
export function splitList(text: string): string[] {
  return text
    .split(",")
    .map((value) => value.trim())
    .filter((value) => value !== "");
}

/** A list as the text of a comma-separated input. */
export function joinList(values?: string[]): string {
  return (values ?? []).join(", ");
}

/** The properties of a context, in display order. All are optional. */
export const CONTEXT_PROPERTIES = ["owner", "access", "logs", "criticality"] as const;

export type ContextPropertyName = (typeof CONTEXT_PROPERTIES)[number];

/** A missing key is not shown; an empty string is added but not filled yet. */
export type ContextPropertyValues = Partial<Record<ContextPropertyName, string>>;

/** The properties to save: trimmed, without the ones left empty. */
export function filledFields(values: ContextPropertyValues): KnowledgeFields {
  return Object.fromEntries(
    CONTEXT_PROPERTIES.map((name) => [name, values[name]?.trim()]).filter(([, value]) => value),
  );
}
