import type {
  Integration,
  OnboardingProgressStep,
  OnboardingUiState,
} from "@/api/hooks";

/**
 * Getting-started checklist derivation (spec 2026-08-28-17).
 *
 * Every step is derived from resources that already exist — there is no
 * per-step "done" flag anywhere, on the server or in the browser. That is the
 * whole point: a user who wires up alerting through the API, or who joins an
 * org that is already configured, must see the truth rather than a stale
 * tick-list. The only thing that IS stored is whether the user minimized or
 * hid the guide, and that lives server-side per user per org
 * (`onboarding.<org>` ui-state).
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

/** Where the getting-started guide shows up (spec 2026-12-16-11). */
export interface GuideSurfaces {
  /** The card on the dashboard home. */
  card: boolean;
  /** The "Getting started 2/5" entry in the sidebar footer. */
  sidebarEntry: boolean;
}

export interface GuideSurfacesInput {
  /** The ui-state answer is known (a missing entry counts as known). */
  stateLoaded: boolean;
  state: OnboardingUiState | null | undefined;
  /** The known steps, or undefined while the progress has never answered. */
  steps: OnboardingStep[] | undefined;
  /** Members with the `viewer` role can do none of the steps. */
  viewer: boolean;
  /** The card was on screen when the last step got done: it stays until the
   *  user leaves the dashboard, showing "You're all set". */
  keptForThisVisit: boolean;
  /** The organization holds at least one check, first-boot samples included
   *  (the `total` of the check stats). Since spec 2026-12-16-23 the `check`
   *  step only counts the organization's own checks, so an install holding
   *  only its samples has the step open, and the guide still shows: its
   *  first row is where the user types their own address. */
  hasAnyCheck?: boolean;
}

const NO_SURFACE: GuideSurfaces = { card: false, sidebarEntry: false };

/**
 * The guide's whole state table, shared by the card and the sidebar entry so
 * the two never disagree:
 *
 * | stored value           | complete | card              | sidebar |
 * |------------------------|----------|-------------------|---------|
 * | nothing                | no       | shown             | shown   |
 * | minimizedAt            | no       | hidden            | shown   |
 * | dismissedAt (any)      | either   | hidden (*)        | hidden  |
 * | nothing / minimizedAt  | yes      | shown if expanded | hidden  |
 *
 * (*) unless the card was on screen when the guide completed this visit.
 * Nothing shows before the ui-state answer and the progress are known (no
 * flash), nor before the organization has a check (its own, or a first-boot
 * sample): the empty-state hero owns that moment.
 */
export function guideSurfaces(input: GuideSurfacesInput): GuideSurfaces {
  const { stateLoaded, state, steps, viewer, keptForThisVisit, hasAnyCheck } = input;
  if (viewer || !stateLoaded || steps === undefined) return NO_SURFACE;
  const hasCheck = hasAnyCheck || steps.some((step) => step.id === "check" && step.done);
  if (!hasCheck) return NO_SURFACE;
  const complete = allStepsComplete(steps);
  if (state?.dismissedAt) {
    return { card: keptForThisVisit && complete, sidebarEntry: false };
  }
  const minimized = Boolean(state?.minimizedAt);
  if (complete) return { card: !minimized || keptForThisVisit, sidebarEntry: false };
  return { card: !minimized, sidebarEntry: true };
}
