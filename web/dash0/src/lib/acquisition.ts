import type { DeploymentMode } from "@/lib/marketing-url";

/**
 * The one-time "How did you hear about SolidPing?" prompt (issue 1233).
 *
 * Shown once a user's org has a check. In SaaS mode every user is asked; on a
 * self-hosted instance only organization admins are, since they are the ones
 * who chose to install it. The answer is posted by the browser to the SolidPing
 * contact service, which emails it: no analytics is involved.
 *
 * Only the source, the optional free texts and the email are sent. Never the
 * page URL or the host: on a self-hosted instance they name a private install.
 */

/** User-global ui-state key keeping the answer or the dismissal. */
export const ACQUISITION_UI_STATE_KEY = "acquisition";

/** The choices of the select, in display order. */
export const ACQUISITION_SOURCES = [
  "search",
  "github",
  "article",
  "listing",
  "friend",
  "ai",
  "other",
] as const;

export type AcquisitionSource = (typeof ACQUISITION_SOURCES)[number];

/** Value stored under the `acquisition` ui-state key. */
export interface AcquisitionUiState {
  source?: AcquisitionSource;
  other?: string;
  dismissed?: boolean;
  at?: string;
}

/** Longest free-text answer kept (the contact service accepts far more). */
export const ACQUISITION_OTHER_MAX = 200;

/** Longest optional "more details" text sent (the contact service takes 10 000). */
export const ACQUISITION_DETAILS_MAX = 2000;

export interface AcquisitionPromptInput {
  /** Public config `acquisitionPrompt.enabled`. */
  enabled: boolean;
  deploymentMode: DeploymentMode | undefined;
  isDemo: boolean;
  /** Admin of the current organization. */
  isAdmin: boolean;
  /** Checks in the current organization. */
  totalChecks: number;
  uiState: AcquisitionUiState | null | undefined;
  uiStateLoaded: boolean;
}

/** Whether the prompt may be shown. */
export function shouldShowAcquisitionPrompt(input: AcquisitionPromptInput): boolean {
  const { enabled, deploymentMode, isDemo, isAdmin, totalChecks, uiState, uiStateLoaded } = input;
  if (!enabled || isDemo || !uiStateLoaded || !deploymentMode) return false;
  if (deploymentMode !== "saas" && !isAdmin) return false;
  if (totalChecks < 1) return false;
  if (uiState?.source || uiState?.dismissed) return false;

  return true;
}

/** The contact-service site an answer is filed under. */
export function acquisitionSite(deploymentMode: DeploymentMode): string {
  return deploymentMode === "saas" ? "solidping" : "solidping-selfhosted";
}

export interface AcquisitionSubmission {
  contactUrl: string;
  deploymentMode: DeploymentMode;
  source: AcquisitionSource;
  other: string;
  /** Optional free text for users who want to tell more. */
  details: string;
  email: string;
}

/** The form body the contact service expects (`POST /api/submit`). */
export function acquisitionFormBody(sub: AcquisitionSubmission): URLSearchParams {
  const body = new URLSearchParams();
  body.set("site", acquisitionSite(sub.deploymentMode));
  body.set("form", "acquisition");
  body.set("source", sub.source);
  if (sub.source === "other" && sub.other.trim()) {
    body.set("other", sub.other.trim().slice(0, ACQUISITION_OTHER_MAX));
  }
  const details = sub.details.trim().slice(0, ACQUISITION_DETAILS_MAX);
  if (details) body.set("message", details);
  body.set("email", sub.email);

  return body;
}

/**
 * Posts an answer to the contact service. Resolves to whether it was accepted;
 * never throws, since the answer is a favour and a failure must not surface as
 * an error to the user.
 */
export async function submitAcquisition(
  sub: AcquisitionSubmission,
  fetchImpl: typeof fetch = fetch,
): Promise<boolean> {
  try {
    const response = await fetchImpl(`${sub.contactUrl.replace(/\/+$/, "")}/api/submit`, {
      method: "POST",
      headers: { Accept: "application/json" },
      body: acquisitionFormBody(sub),
      credentials: "omit",
      // The Referer would name the install's host and page.
      referrerPolicy: "no-referrer",
      mode: "cors",
    });

    return response.ok;
  } catch {
    return false;
  }
}
