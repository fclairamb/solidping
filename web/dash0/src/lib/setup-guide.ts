import { useCallback, useEffect, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "@tanstack/react-router";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  onboardingUiStateKey,
  uiStateQueryKey,
  useCheckStatsCounts,
  useDeleteUiState,
  useOnboardingProgress,
  useSetUiState,
  useUiState,
  type OnboardingUiState,
} from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { useMediaQuery } from "@/hooks/use-media-query";
import { captureEvent } from "@/lib/analytics";
import {
  allStepsComplete,
  completedStepCount,
  guideSurfaces,
  knownOnboardingSteps,
  ONBOARDING_STALE_MS,
  type GuideSurfaces,
  type OnboardingStep,
} from "@/lib/onboarding-checklist";

/**
 * The getting-started guide, shared by the dashboard card, the sidebar entry
 * and the command menu (spec 2026-12-16-11), so the three read one answer and
 * can never disagree.
 */

/** Anchor of the card on the dashboard: `/orgs/$org#getting-started`. */
export const SETUP_GUIDE_HASH = "getting-started";

/** Fired on `window` to ask a card already on screen to scroll into view and
 *  take the focus. */
export const SETUP_GUIDE_FOCUS_EVENT = "solidping:setup-guide-focus";

/** One completion write per org at a time, however many surfaces observe the
 *  last step being done (the card and the sidebar entry both do). */
const completionWrites = new Set<string>();

export interface SetupGuide {
  steps: OnboardingStep[];
  done: number;
  total: number;
  allSet: boolean;
  state: OnboardingUiState | null;
  surfaces: GuideSurfaces;
}

export function useIsViewer(): boolean {
  const { user } = useAuth();
  return Boolean(user?.roles?.includes("viewer"));
}

/**
 * Reads the guide: the ui-state entry, and the progress only while the guide
 * is not hidden for good (a user who hid it costs no progress request). Also
 * writes `dismissedAt` once every step is done, from whichever page is open.
 */
export function useSetupGuide(
  org: string,
  opts?: { keptForThisVisit?: boolean },
): SetupGuide {
  const viewer = useIsViewer();
  const stateKey = onboardingUiStateKey(org);
  const stateQuery = useUiState<OnboardingUiState>(stateKey, {
    enabled: !viewer && !!org,
    staleTime: ONBOARDING_STALE_MS,
  });
  const setState = useSetUiState<OnboardingUiState>(stateKey);

  const stateLoaded = !viewer && !stateQuery.isPending;
  const state = stateQuery.data ?? null;
  const dismissed = Boolean(state?.dismissedAt);

  // A disabled react-query query keeps returning its cached data: that is
  // what keeps a finished card on screen after the completion write below
  // switches the progress off.
  const progressQuery = useOnboardingProgress(org, {
    enabled: stateLoaded && !dismissed,
  });
  const steps = useMemo(
    () =>
      progressQuery.data ? knownOnboardingSteps(progressQuery.data.steps) : undefined,
    [progressQuery.data],
  );
  const allSet = steps ? allStepsComplete(steps) : false;

  // Spec 2026-12-16-23: the `check` step only counts the org's own checks, so
  // an org holding only its first-boot samples has it open. The guide still
  // shows there (its first row asks for the user's own address): the check
  // stats tell whether any check exists. Asked only while the step is open,
  // and shared with the dashboard's counters (same query key).
  const checkStepDone = steps?.some((step) => step.id === "check" && step.done) ?? false;
  const statsQuery = useCheckStatsCounts(org, {
    enabled: steps !== undefined && steps.length > 0 && !checkStepDone,
  });
  const hasAnyCheck = (statsQuery.data?.total ?? 0) > 0;

  const surfaces = guideSurfaces({
    stateLoaded,
    state,
    steps,
    viewer,
    keptForThisVisit: opts?.keptForThisVisit ?? false,
    hasAnyCheck,
  });

  // A fully configured org must not carry the guide forever: the moment every
  // step is done, the same `dismissedAt` "Don't show this again" writes.
  const shouldComplete = stateLoaded && !dismissed && allSet;
  useEffect(() => {
    if (!shouldComplete || completionWrites.has(org)) return;
    completionWrites.add(org);
    setState.mutate(
      { dismissedAt: new Date().toISOString() },
      { onSettled: () => completionWrites.delete(org) },
    );
    // setState is a stable react-query mutation object; listing it would
    // re-run this effect on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shouldComplete, org]);

  const list = steps ?? [];
  return {
    steps: list,
    done: completedStepCount(list),
    total: list.length,
    allSet,
    state,
    surfaces,
  };
}

export type HideSource = "card" | "toast";
export type ReopenSource = "sidebar" | "command" | "account";

interface Counts {
  done: number;
  total: number;
}

/** Scrolls the card into view and moves the focus to its title. */
export function focusSetupGuideCard(): boolean {
  const card = document.getElementById(SETUP_GUIDE_HASH);
  if (!card) return false;
  const reduceMotion =
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  card.scrollIntoView?.({
    block: "center",
    behavior: reduceMotion ? "auto" : "smooth",
  });
  const title = card.querySelector<HTMLElement>("[data-setup-guide-title]");
  title?.focus({ preventScroll: true });
  return true;
}

/**
 * The guide's writes. Each one updates the query cache first, so the card and
 * the sidebar entry react at once instead of waiting for the request; a
 * failed request puts the previous value back.
 */
export function useSetupGuideActions(org: string) {
  const { t } = useTranslation("dashboard");
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const stateKey = onboardingUiStateKey(org);
  const setState = useSetUiState<OnboardingUiState>(stateKey);
  const deleteState = useDeleteUiState(stateKey);
  const phone = useMediaQuery("(max-width: 768px)");

  const write = useCallback(
    (value: OnboardingUiState | null) => {
      const queryKey = uiStateQueryKey(stateKey);
      const previous = queryClient.getQueryData<OnboardingUiState | null>(queryKey);
      void queryClient.cancelQueries({ queryKey });
      queryClient.setQueryData(queryKey, value);
      const onError = () => {
        queryClient.setQueryData(queryKey, previous ?? null);
        toast.error(t("onboarding.saveFailed"));
      };
      if (value === null) deleteState.mutate(undefined, { onError });
      else setState.mutate(value, { onError });
    },
    // The mutation objects are stable; see useSetupGuide.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [queryClient, stateKey, t],
  );

  const hideForever = useCallback(
    (source: HideSource, counts: Counts) => {
      write({ dismissedAt: new Date().toISOString() });
      captureEvent("onboarding_hidden", { ...counts, source });
      toast(t("onboarding.hiddenToast"), {
        id: "setup-guide",
        action: {
          label: t("onboarding.hiddenToastAction"),
          onClick: () => {
            void navigate({ to: "/orgs/$org/account/profile", params: { org } });
          },
        },
      });
    },
    [write, t, navigate, org],
  );

  const minimize = useCallback(
    (counts: Counts) => {
      write({ minimizedAt: new Date().toISOString() });
      captureEvent("onboarding_minimized", { ...counts });
      toast(t(phone ? "onboarding.minimizedToastMenu" : "onboarding.minimizedToast"), {
        id: "setup-guide",
        action: {
          label: t("onboarding.minimizedToastAction"),
          onClick: () => hideForever("toast", counts),
        },
      });
    },
    [write, t, phone, hideForever],
  );

  /**
   * Brings the guide back on the dashboard and lands on it: clears whatever
   * is stored (minimized, or hidden for good from the command menu), opens
   * `/orgs/$org#getting-started` and asks a card already on screen to take
   * the focus.
   */
  const reopen = useCallback(
    (source: ReopenSource, counts: Counts) => {
      const stored = queryClient.getQueryData<OnboardingUiState | null>(
        uiStateQueryKey(stateKey),
      );
      if (stored) write(null);
      captureEvent("onboarding_reopened", { ...counts, source });
      void navigate({ to: "/orgs/$org", params: { org }, hash: SETUP_GUIDE_HASH }).then(
        () => window.dispatchEvent(new Event(SETUP_GUIDE_FOCUS_EVENT)),
      );
    },
    [queryClient, stateKey, write, navigate, org],
  );

  return { minimize, hideForever, reopen };
}
