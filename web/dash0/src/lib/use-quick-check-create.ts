// The one-field quick create shared by the zero-check dashboard hero
// (components/dashboard/empty-state-onboarding.tsx) and the first row of the
// getting-started guide (components/dashboard/onboarding-checklist.tsx).
// Spec 2026-12-16-23: both surfaces validate, name, create, measure and land
// the same way, so the logic lives here once.

import { useNavigate } from "@tanstack/react-router";
import { useCreateCheck } from "@/api/hooks";
import { ApiError } from "@/api/client";
import { captureEvent } from "@/lib/analytics";
import {
  planQuickCheck,
  type QuickCheckType,
  type QuickTargetProblem,
} from "@/lib/quick-check-target";

/** Where the quick create was used, sent with the analytics event. */
export type QuickCheckSurface = "hero" | "checklist";

/** Whether the submitted value was the untouched pre-filled suggestion. */
export type QuickTargetSource = "suggested" | "typed";

/** What a submit came to. A created check has already navigated away. */
export type QuickCreateOutcome =
  | { kind: "invalid"; problem: QuickTargetProblem }
  | { kind: "failed"; message: string | null }
  | { kind: "created"; uid: string };

export function useQuickCheckCreate(
  org: string,
  { surface }: { surface: QuickCheckSurface },
) {
  const navigate = useNavigate();
  // useCreateCheck invalidates the checks list, the check stats (the hero's
  // gate) and the guide's progress (the card and the sidebar entry).
  const createCheck = useCreateCheck(org);

  async function create(
    type: QuickCheckType,
    raw: string,
    targetSource: QuickTargetSource,
  ): Promise<QuickCreateOutcome> {
    const plan = planQuickCheck(type, raw);
    if ("problem" in plan) return { kind: "invalid", problem: plan.problem };

    let uid: string;
    try {
      const created = await createCheck.mutateAsync(plan.request);
      uid = created.uid;
    } catch (err) {
      // null: the caller shows its own "unexpected error" text.
      return { kind: "failed", message: err instanceof ApiError ? err.message : null };
    }

    // Spec 2026-09-16-01, extended by 2026-12-16-23 with the surface. Never
    // the target itself: it is a customer hostname.
    captureEvent("quick_check_created", { checkType: type, targetSource, surface });
    // Land on the check's own page: the first result arriving is the moment
    // that matters. The sidebar entry of the guide leads back to the card.
    navigate({ to: "/orgs/$org/checks/$checkUid", params: { org, checkUid: uid } });
    return { kind: "created", uid };
  }

  return { create, isPending: createCheck.isPending };
}
