import type { DeclareIncidentInput } from "@/api/hooks";

export const MAX_DECLARED_TITLE_LENGTH = 150;
export const MAX_DECLARED_DESCRIPTION_LENGTH = 3000;

/** The API's limit on checks and groups together. */
export const MAX_INCIDENT_TARGETS = 50;

export interface DeclareDraft {
  title: string;
  severity: "critical" | "major" | "minor";
  description: string;
  checkUids: string[];
  groupUids: string[];
}

export type DeclareDraftError =
  | "titleRequired"
  | "titleTooLong"
  | "descriptionTooLong"
  | "tooManyTargets";

/** Validates the form the way the API does, so a bad draft never leaves the page. */
export function validateDeclareDraft(draft: DeclareDraft): DeclareDraftError | null {
  const title = draft.title.trim();
  if (!title) return "titleRequired";
  if (title.length > MAX_DECLARED_TITLE_LENGTH) return "titleTooLong";
  if (draft.description.length > MAX_DECLARED_DESCRIPTION_LENGTH) {
    return "descriptionTooLong";
  }
  if (draft.checkUids.length + draft.groupUids.length > MAX_INCIDENT_TARGETS) {
    return "tooManyTargets";
  }
  return null;
}

/** Builds the request body. Empty target lists are left out. */
export function buildDeclareBody(draft: DeclareDraft): DeclareIncidentInput {
  const body: DeclareIncidentInput = {
    title: draft.title.trim(),
    severity: draft.severity,
  };
  if (draft.description.trim()) body.description = draft.description.trim();
  if (draft.checkUids.length > 0) body.checks = draft.checkUids;
  if (draft.groupUids.length > 0) body.checkGroups = draft.groupUids;
  return body;
}
