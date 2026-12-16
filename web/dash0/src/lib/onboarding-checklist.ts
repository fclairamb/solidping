import type { Integration, OnboardingProgressStep } from "@/api/hooks";

/**
 * Getting-started checklist derivation (spec 2026-08-28-17).
 *
 * Every step is derived from resources that already exist — there is no
 * per-step "done" flag anywhere, on the server or in the browser. That is the
 * whole point: a user who wires up alerting through the API, or who joins an
 * org that is already configured, must see the truth rather than a stale
 * tick-list. The only thing that IS stored is the dismissal, and that lives
 * server-side per user per org (`onboarding.<org>` ui-state).
 *
 * The derivation itself lives on the server since spec 2026-12-16-10
 * (`GET /orgs/:org/onboarding`), so the card and the sidebar read one answer.
 */

export type OnboardingStepId =
  | "check"
  | "alerts"
  | "report"
  | "statusPage"
  | "team";

/** The order the steps are rendered in — first check first, then the things
 *  it unlocks. */
export const ONBOARDING_STEP_IDS: readonly OnboardingStepId[] = [
  "check",
  "alerts",
  "report",
  "statusPage",
  "team",
] as const;

export interface OnboardingStep {
  id: OnboardingStepId;
  done: boolean;
}

/**
 * Picks the integration the "Send me a test alert" button fires at: the
 * default email integration if there is one, else the first enabled email
 * integration. Returns undefined when the org has no email channel at all —
 * the button is then hidden rather than firing a "test alert" at, say, a
 * PagerDuty rotation.
 */
export function pickTestAlertIntegration(
  integrations?: Integration[],
): Integration | undefined {
  const emails = (integrations ?? []).filter(
    (integration) => integration.enabled && integration.type === "email",
  );

  return emails.find((integration) => integration.isDefault) ?? emails[0];
}

/** How long the guide's progress is kept before a refetch: it barely changes
 *  on an onboarding timescale, and the mutations that can flip a step
 *  invalidate it anyway. */
export const ONBOARDING_STALE_MS = 60_000;

const KNOWN_STEP_IDS = new Set<string>(ONBOARDING_STEP_IDS);

/**
 * The steps of the server's answer this card knows how to render (icon,
 * texts, link), in the server's order. The server's list of ids is open: an
 * id this build does not know is dropped, and it is not counted either.
 */
export function knownOnboardingSteps(
  steps?: OnboardingProgressStep[],
): OnboardingStep[] {
  return (steps ?? []).filter((step): step is OnboardingStep =>
    KNOWN_STEP_IDS.has(step.id),
  );
}

export function completedStepCount(steps: OnboardingStep[]): number {
  return steps.filter((step) => step.done).length;
}

export function allStepsComplete(steps: OnboardingStep[]): boolean {
  return steps.length > 0 && steps.every((step) => step.done);
}

export interface ChecklistVisibilityInput {
  totalChecks: number;
  /** The progress has answered at least once (cached data counts). */
  progressLoaded: boolean;
  dismissalLoaded: boolean;
  dismissed: boolean;
  manuallyDismissed: boolean;
  allSet: boolean;
}

/**
 * Whether the getting-started checklist renders. Shared with the GitHub star
 * prompt so the two cards are never on screen together.
 */
export function isChecklistVisible(input: ChecklistVisibilityInput): boolean {
  const {
    totalChecks,
    progressLoaded,
    dismissalLoaded,
    dismissed,
    manuallyDismissed,
    allSet,
  } = input;
  if (totalChecks < 1 || !dismissalLoaded || manuallyDismissed) return false;
  if (!progressLoaded) return false;
  if (dismissed && !allSet) return false;
  return true;
}
