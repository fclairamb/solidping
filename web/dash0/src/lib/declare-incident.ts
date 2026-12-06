import type { DeclareIncidentInput } from "@/api/hooks";

export const MAX_DECLARED_TITLE_LENGTH = 150;
export const MAX_DECLARED_DESCRIPTION_LENGTH = 3000;

export type DeclareTargetKind = "none" | "check" | "group";

export interface DeclareDraft {
  title: string;
  severity: "critical" | "major" | "minor";
  description: string;
  targetKind: DeclareTargetKind;
  checkUid?: string;
  groupUid?: string;
}

export type DeclareDraftError =
  | "titleRequired"
  | "titleTooLong"
  | "descriptionTooLong";

/** Validates the form the way the API does, so a bad draft never leaves the page. */
export function validateDeclareDraft(draft: DeclareDraft): DeclareDraftError | null {
  const title = draft.title.trim();
  if (!title) return "titleRequired";
  if (title.length > MAX_DECLARED_TITLE_LENGTH) return "titleTooLong";
  if (draft.description.length > MAX_DECLARED_DESCRIPTION_LENGTH) {
    return "descriptionTooLong";
  }
  return null;
}

/** Builds the request body. The target is a check or a group, never both. */
export function buildDeclareBody(draft: DeclareDraft): DeclareIncidentInput {
  const body: DeclareIncidentInput = {
    title: draft.title.trim(),
    severity: draft.severity,
  };
  if (draft.description.trim()) body.description = draft.description.trim();
  if (draft.targetKind === "check" && draft.checkUid) body.check = draft.checkUid;
  if (draft.targetKind === "group" && draft.groupUid) {
    body.checkGroup = draft.groupUid;
  }
  return body;
}
