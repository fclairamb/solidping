import { useEffect, useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { toast } from "sonner";
import {
  Bell,
  Check,
  Globe,
  ListChecks,
  Loader2,
  Mail,
  Rocket,
  Send,
  Sparkles,
  Users,
  X,
} from "lucide-react";
import { useIntegrations, useTestIntegration } from "@/api/hooks";
import { ApiError } from "@/api/client";
import { integrationErrorMessage } from "@/lib/integration-test-message";
import {
  completedStepCount,
  ONBOARDING_STALE_MS,
  pickTestAlertIntegration,
  type OnboardingStep,
  type OnboardingStepId,
} from "@/lib/onboarding-checklist";
import {
  focusSetupGuideCard,
  SETUP_GUIDE_FOCUS_EVENT,
  SETUP_GUIDE_HASH,
  useSetupGuide,
  useSetupGuideActions,
} from "@/lib/setup-guide";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useAuth } from "@/contexts/AuthContext";
import { DASH_BASE } from "@/lib/base-path";
import { suggestQuickTarget } from "@/lib/quick-target-suggestion";
import { useQuickCheckCreate } from "@/lib/use-quick-check-create";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";

const STEP_ICONS: Record<OnboardingStepId, typeof ListChecks> = {
  check: ListChecks,
  alerts: Bell,
  report: Mail,
  statusPage: Globe,
  team: Users,
};

interface OnboardingChecklistProps {
  org: string;
  /** First-boot samples in the org (the check stats' `samples`), named in the
   *  first row's description. */
  samples?: number;
  /** Told whenever the card's visibility is (re)decided. */
  onVisibleChange?: (visible: boolean) => void;
}

/**
 * Getting-started checklist (spec 2026-08-28-17).
 *
 * Every step is derived from real resources on the server (spec
 * 2026-12-16-10), so it is correct for a user who joins an already-configured
 * org. Since spec 2026-12-16-11 the "X" minimizes the card to the sidebar
 * entry, and "Don't show this again" hides both for good; the state lives
 * server-side per user per org and is read through `useSetupGuide`, the same
 * hook the sidebar entry uses.
 *
 * It only renders once the org has at least one check, its own or a first-boot
 * sample: the empty-state hero owns the moment before that. While the `check`
 * step is open (only samples, spec 2026-12-16-23), its row is a one-field
 * form for the user's own address.
 */
export function OnboardingChecklist({
  org,
  samples = 0,
  onVisibleChange,
}: OnboardingChecklistProps) {
  const { t } = useTranslation("dashboard");
  // Set once the card was on screen with every step done: the guide writes
  // `dismissedAt` by itself, and the card stays with "You're all set" until
  // the user leaves the dashboard.
  const [kept, setKept] = useState(false);
  // The "X" of a finished card: nothing left to minimize, it just goes.
  const [closed, setClosed] = useState(false);
  const guide = useSetupGuide(org, { keptForThisVisit: kept });
  const actions = useSetupGuideActions(org);
  const { steps, allSet, done, total } = guide;
  const visible = guide.surfaces.card && !closed;

  // Adjusted during render (React's documented pattern), not in an effect:
  // the card must not blink out between the completion write and this flag.
  if (visible && allSet && !kept) setKept(true);

  useEffect(() => {
    onVisibleChange?.(visible);
  }, [visible, onVisibleChange]);

  // Opened from the sidebar entry or the command menu: land on the card.
  useEffect(() => {
    if (!visible) return;
    if (window.location.hash === `#${SETUP_GUIDE_HASH}`) focusSetupGuideCard();
    const onFocus = () => focusSetupGuideCard();
    window.addEventListener(SETUP_GUIDE_FOCUS_EVENT, onFocus);
    return () => window.removeEventListener(SETUP_GUIDE_FOCUS_EVENT, onFocus);
  }, [visible]);

  const integrationsQuery = useIntegrations(org, {
    enabled: visible,
    staleTime: ONBOARDING_STALE_MS,
  });

  const testAlertIntegration = pickTestAlertIntegration(integrationsQuery.data);
  const testIntegration = useTestIntegration(org);

  const handleTestAlert = () => {
    if (!testAlertIntegration) return;

    testIntegration.mutate(testAlertIntegration.uid, {
      onSuccess: (result) => {
        // The endpoint answers 200 whether or not delivery worked, so the
        // `success` field is the only truth. A failure (SMTP unconfigured on
        // a self-hosted install, most often) must show what the server said,
        // not a generic shrug and not a fake success.
        if (result.success) {
          toast.success(t("onboarding.testAlert.sent"), {
            description: result.detail || t("onboarding.testAlert.sentDetail"),
          });
        } else {
          toast.error(t("onboarding.testAlert.failed"), {
            description:
              integrationErrorMessage(result.code, t) ||
              result.error ||
              t("onboarding.testAlert.failedFallback"),
          });
        }
      },
      onError: (err) => {
        toast.error(t("onboarding.testAlert.failed"), {
          description:
            err instanceof ApiError
              ? err.message
              : t("onboarding.testAlert.failedFallback"),
        });
      },
    });
  };

  const handleDismiss = () => {
    if (allSet) {
      setClosed(true);
      return;
    }
    actions.minimize({ done, total });
  };

  const handleHideForever = () => {
    actions.hideForever("card", { done, total });
  };

  // Never before the first check, and never while we still do not know
  // whether the user minimized or hid it: rendering first and retracting
  // would flash the card on every page load.
  if (!visible) return null;

  return (
    <OnboardingChecklistCard
      org={org}
      samples={samples}
      steps={steps}
      allSet={allSet}
      onDismiss={handleDismiss}
      onHideForever={allSet ? undefined : handleHideForever}
      onTestAlert={testAlertIntegration ? handleTestAlert : undefined}
      testAlertPending={testIntegration.isPending}
    />
  );
}

export interface OnboardingChecklistCardProps {
  org: string;
  /** First-boot samples in the org, named in the first row's description. */
  samples?: number;
  steps: OnboardingStep[];
  allSet: boolean;
  /** The "X": minimizes the card to the sidebar entry. */
  onDismiss?: () => void;
  /** "Don't show this again": hides the card and the sidebar entry for good.
   *  Omitted once every step is done (the guide hides itself). */
  onHideForever?: () => void;
  /** Omitted when the org has no email channel to send a test alert through. */
  onTestAlert?: () => void;
  testAlertPending?: boolean;
}

/**
 * The card's presentation, free of data fetching so the design reference can
 * render it with fixture props.
 *
 * Spec 2026-09-03-01 reworked the *look* only: gradient chrome with blurred
 * accent blobs, a real progress bar, a "next up" focal row, a filled emerald
 * tick instead of a strikethrough, a celebratory all-set strip, and a short
 * staggered reveal. Every animation is behind Tailwind's `motion-safe:`
 * variant — this card is the surface that sets that convention for dash0.
 */
export function OnboardingChecklistCard({
  org,
  samples = 0,
  steps,
  allSet,
  onDismiss,
  onHideForever,
  onTestAlert,
  testAlertPending = false,
}: OnboardingChecklistCardProps) {
  const { t } = useTranslation("dashboard");
  const done = completedStepCount(steps);
  // The first still-open step is the card's focal point: it is the one thing
  // the user is being asked to do next, so it gets the border, the wash and the
  // only `default`-variant CTA. -1 (nothing pending) simply matches no row.
  const nextUpIndex = steps.findIndex((step) => !step.done);
  const progressLabel = t("onboarding.progress", { done, total: steps.length });

  return (
    <Card
      id={SETUP_GUIDE_HASH}
      data-testid="onboarding-checklist"
      className="relative scroll-mt-4 overflow-hidden"
    >
      {/* Decoration only: a 2px primary line along the top edge, fading out
          to the right. No blobs, no glow. */}
      <span
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 top-0 h-0.5 bg-linear-to-r from-primary via-primary/40 to-transparent"
      />
      <CardHeader className="relative flex flex-row flex-wrap items-start justify-between gap-3 space-y-0">
        <div className="flex min-w-0 flex-1 items-start gap-3">
          <span
            aria-hidden="true"
            className="hidden h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-primary-fill bg-primary-gradient text-primary-fill-foreground shadow-xs sm:flex"
          >
            <Rocket className="h-4 w-4" />
          </span>
          <div className="min-w-0 flex-1 space-y-1.5">
            <CardTitle
              className="text-base outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
              tabIndex={-1}
              data-setup-guide-title=""
              data-testid="onboarding-title"
            >
              {t("onboarding.title")}
            </CardTitle>
            <CardDescription data-testid="onboarding-progress">
              {progressLabel}
            </CardDescription>
            {/* Progress defaults to `destructiveWhenFull`, which would paint a
                finished checklist RED — the one colour that means "down" on
                this dashboard. Finishing is an achievement: the "up" green. */}
            <Progress
              value={done}
              max={steps.length}
              destructiveWhenFull={false}
              aria-label={progressLabel}
              className="h-1.5 max-w-xs"
              indicatorClassName={allSet ? "bg-status-ok" : undefined}
            />
          </div>
        </div>
        {onDismiss ? (
          <Button
            variant="ghost"
            size="icon"
            className="-mr-2 -mt-1 shrink-0"
            onClick={onDismiss}
            aria-label={t("onboarding.minimize")}
            title={t("onboarding.minimize")}
            data-testid="onboarding-dismiss"
          >
            <X className="h-4 w-4" />
          </Button>
        ) : null}
      </CardHeader>
      <CardContent className="relative space-y-3">
        {allSet ? (
          <div
            className="rounded-lg border border-status-ok/25 bg-status-ok/10 p-3 motion-safe:animate-in motion-safe:fade-in motion-safe:zoom-in-95 motion-safe:duration-300"
            data-testid="onboarding-all-set"
          >
            <div className="flex items-start gap-3">
              <span
                aria-hidden="true"
                className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-status-ok/15 text-status-ok-foreground"
              >
                <Sparkles className="h-4 w-4" />
              </span>
              <div className="min-w-0">
                <p className="text-sm font-semibold text-status-ok-foreground">
                  {t("onboarding.allSet.title")}
                </p>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  {t("onboarding.allSet.body")}
                </p>
              </div>
            </div>
          </div>
        ) : null}

        <ul className="space-y-2">
          {steps.map((step, index) => (
            <li key={step.id}>
              <OnboardingStepRow
                org={org}
                samples={samples}
                step={step}
                index={index}
                isNext={index === nextUpIndex}
                onTestAlert={onTestAlert}
                testAlertPending={testAlertPending}
              />
            </li>
          ))}
        </ul>

        {onHideForever ? (
          <div className="flex justify-end">
            <Button
              variant="link"
              size="sm"
              className="h-auto px-0 py-0 text-xs font-normal text-muted-foreground hover:text-foreground"
              onClick={onHideForever}
              data-testid="onboarding-hide-forever"
            >
              {t("onboarding.hideForever")}
            </Button>
          </div>
        ) : null}
      </CardContent>
    </Card>
  );
}

function OnboardingStepRow({
  org,
  samples,
  step,
  index,
  isNext,
  onTestAlert,
  testAlertPending,
}: {
  org: string;
  samples: number;
  step: OnboardingStep;
  /** 0-based position in the list — drives the badge number and the stagger. */
  index: number;
  /** True for the first still-open step: the card's single focal point. */
  isNext: boolean;
  onTestAlert?: () => void;
  testAlertPending: boolean;
}) {
  const { t } = useTranslation("dashboard");
  const Icon = STEP_ICONS[step.id];
  // Spec 2026-12-16-23: while the check step is open, its row is a form, not
  // a link to a list. It cannot be one big link either: a form inside a
  // stretched link target is not operable.
  const quickCreate = step.id === "check" && !step.done;

  // Three tones, not two: done rows recede onto the muted surface, the
  // next-up row carries a primary border and a wash fading from its left edge
  // so the eye lands on it first, and the remaining pending rows sit quietly
  // in between. Hover only changes the surface.
  const rowTone = step.done
    ? "border-border/70 bg-muted/40 hover:bg-muted/60"
    : isNext
      ? "border-primary/40 bg-card bg-linear-to-r from-primary/10 to-transparent to-60% hover:border-primary/60"
      : "border-border bg-card hover:bg-muted/40";

  return (
    <div
      className={`relative flex ${quickCreate ? "" : "cursor-pointer "}flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border p-3 transition-colors duration-200 motion-safe:animate-in motion-safe:fade-in motion-safe:slide-in-from-bottom-2 motion-safe:fill-mode-both ${rowTone}`}
      // Short, one-shot stagger on mount (≤240ms of delay, 200ms each) so the
      // list assembles instead of appearing. The delay is inert without an
      // animation, which is exactly what `prefers-reduced-motion` produces:
      // the `motion-safe:` classes above simply do not apply.
      style={{ animationDelay: `${index * 60}ms` }}
      data-testid={`onboarding-step-${step.id}`}
      data-done={step.done ? "true" : "false"}
      // Exposed so the e2e suite can pin the focal row rather than guessing
      // it from a class name: exactly one row carries data-next="true", and
      // it is always the first step still open.
      data-next={isNext ? "true" : "false"}
    >
      <span
        className="shrink-0"
        data-testid={`onboarding-step-${step.id}-status`}
        data-done={step.done ? "true" : "false"}
      >
        {/* Keyed on the state so React remounts the well when a step flips —
            that is what replays the tick's zoom-in, making the transition
            something the user sees rather than something that just happened.
            The state text is screen-reader text next to a decorative glyph —
            a bare span cannot carry an aria-label, and the visible mark alone
            (tick / number) does not say whether the step is done. */}
        {step.done ? (
          <span
            key="done"
            className="flex h-6 w-6 items-center justify-center rounded-full bg-status-ok text-white motion-safe:animate-in motion-safe:zoom-in-50 motion-safe:duration-300"
          >
            <Check className="h-3.5 w-3.5" strokeWidth={3} aria-hidden="true" />
            <span className="sr-only">{t("onboarding.doneLabel")}</span>
          </span>
        ) : (
          <span
            key="todo"
            className={`flex h-6 w-6 items-center justify-center rounded-full border text-[11px] font-semibold tabular-nums transition-colors ${
              isNext
                ? "border-primary/50 bg-primary/10 text-primary-strong"
                : "border-border bg-muted/60 text-muted-foreground"
            }`}
          >
            <span aria-hidden="true">{index + 1}</span>
            <span className="sr-only">{t("onboarding.todoLabel")}</span>
          </span>
        )}
      </span>

      {/* On a phone a done row (title only) keeps its button on the same
          line; a pending row's description (basis-48) pushes the button to a
          line of its own instead of squeezing the text. */}
      <div className={`min-w-0 flex-1 ${step.done ? "basis-0" : "basis-48"}`}>
        <p
          className={`flex items-center gap-1.5 text-sm font-medium ${
            step.done ? "text-muted-foreground" : ""
          }`}
        >
          <Icon
            className={`h-3.5 w-3.5 shrink-0 ${
              step.done
                ? "text-muted-foreground"
                : isNext
                  ? "text-primary"
                  : "text-muted-foreground"
            }`}
            aria-hidden="true"
          />
          <span className="min-w-0 break-words">
            {t(`onboarding.steps.${step.id}.title`)}
          </span>
          {isNext ? (
            <span className="shrink-0 rounded-md border border-primary/25 bg-primary/10 px-1.5 py-px text-[10px] font-semibold uppercase leading-4 tracking-wide text-primary-strong">
              {t("onboarding.nextUp")}
            </span>
          ) : null}
        </p>
        {step.done ? null : (
          <p
            className="mt-0.5 text-xs text-muted-foreground"
            data-testid={`onboarding-step-${step.id}-description`}
          >
            {step.id === "check" && samples > 0
              ? t("onboarding.steps.check.descriptionSamples", { count: samples })
              : t(`onboarding.steps.${step.id}.description`)}
          </p>
        )}
      </div>

      {quickCreate ? (
        <OnboardingQuickCheckForm org={org} isNext={isNext} />
      ) : (
        <div className="ml-auto flex shrink-0 flex-wrap gap-2">
          {step.id === "alerts" && onTestAlert ? (
            <Button
              size="sm"
              className="relative z-10"
              onClick={onTestAlert}
              disabled={testAlertPending}
              data-testid="onboarding-test-alert"
            >
              {testAlertPending ? (
                <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />
              ) : (
                <Send className="mr-1.5 h-3.5 w-3.5" />
              )}
              {t("onboarding.testAlert.cta")}
            </Button>
          ) : null}
          <OnboardingStepLink
            org={org}
            step={step}
            isNext={isNext}
            sharesRowWithTestAlert={step.id === "alerts" && Boolean(onTestAlert)}
          />
        </div>
      )}
    </div>
  );
}

/**
 * The open check step's form (spec 2026-12-16-23): one field that creates an
 * HTTP check on the user's own address, then opens its page. Same rules as
 * the zero-check hero's HTTP tab, through the same hook. No type chips: the
 * other types sit behind "Other check types".
 */
function OnboardingQuickCheckForm({ org, isNext }: { org: string; isNext: boolean }) {
  const { t } = useTranslation("dashboard");
  const { user } = useAuth();
  const quickCreate = useQuickCheckCreate(org, { surface: "checklist" });
  const inputId = useId();
  const errorId = `${inputId}-error`;
  const inputRef = useRef<HTMLInputElement>(null);
  // Derived once from the signed-in user's email, never re-applied: a user
  // who clears the field keeps it cleared (as the hero does).
  const [suggestion] = useState(() => suggestQuickTarget(user?.email));
  const [value, setValue] = useState(() => suggestion ?? "");
  const [error, setError] = useState<string | null>(null);
  const untouched = suggestion !== null && value === suggestion;

  // No focus on mount: the card sits under the status tiles, and taking the
  // focus would scroll a dashboard the user came to read.
  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError(null);

    const outcome = await quickCreate.create("http", value, untouched ? "suggested" : "typed");
    if (outcome.kind === "invalid") {
      setError(t(`welcome.validation.${outcome.problem}.http`));
      inputRef.current?.focus();
      return;
    }
    if (outcome.kind === "failed") {
      setError(outcome.message ?? t("welcome.unexpectedError"));
      inputRef.current?.focus();
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      noValidate
      className="w-full basis-full space-y-2 sm:pl-9"
      data-testid="onboarding-quick-form"
    >
      <label htmlFor={inputId} className="sr-only">
        {t("onboarding.steps.check.inputLabel")}
      </label>
      <div className="flex gap-2">
        <Input
          id={inputId}
          ref={inputRef}
          // Not type="url": native validation shows an unlocalized bubble and
          // blocks the submit handler; validateTarget does that job and lets
          // a bare hostname through.
          type="text"
          inputMode="url"
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          placeholder={t("onboarding.steps.check.placeholder")}
          value={value}
          onChange={(e) => {
            setValue(e.target.value);
            setError(null);
          }}
          onFocus={(e) => {
            if (untouched) e.currentTarget.select();
          }}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? errorId : undefined}
          disabled={quickCreate.isPending}
          className="h-10 min-w-0 flex-1 bg-background"
          data-testid="onboarding-quick-input"
        />
        <Button
          type="submit"
          // The card's single filled button while this step is the next one.
          variant={isNext ? "default" : "outline"}
          className="h-10 shrink-0"
          disabled={quickCreate.isPending}
          data-testid="onboarding-quick-submit"
        >
          {quickCreate.isPending ? (
            <>
              <Loader2 className="mr-1.5 h-4 w-4 animate-spin" aria-hidden="true" />
              {t("onboarding.steps.check.submitting")}
            </>
          ) : (
            t("onboarding.steps.check.submit")
          )}
        </Button>
      </div>
      {error ? (
        <p
          id={errorId}
          role="alert"
          className="text-xs text-destructive"
          data-testid="onboarding-quick-error"
        >
          {error}
        </p>
      ) : null}
      {/* A plain link, as the hero's "full check editor" one: the editor's
          route carries a long typed search. */}
      <a
        href={`${DASH_BASE}/orgs/${org}/checks/new`}
        className="inline-block text-xs text-muted-foreground underline underline-offset-2 hover:text-foreground"
        data-testid="onboarding-quick-other-types"
      >
        {t("onboarding.steps.check.otherTypes")}
      </a>
    </form>
  );
}

function OnboardingStepLink({
  org,
  step,
  isNext,
  sharesRowWithTestAlert,
}: {
  org: string;
  step: OnboardingStep;
  /** True for the first still-open step. */
  isNext: boolean;
  /** True only for the alerts row when the test-alert button is also shown. */
  sharesRowWithTestAlert: boolean;
}) {
  const { t } = useTranslation("dashboard");
  // The statusPage step is the one CTA whose pending label ("Create a status
  // page") stops making sense once done — reusing it there reads as an
  // instruction to redo a finished step. Every other step already has a
  // state-neutral label (e.g. "check" says "View checks" throughout).
  const label =
    step.done && step.id === "statusPage"
      ? t("onboarding.steps.statusPage.ctaDone")
      : t(`onboarding.steps.${step.id}.cta`);
  const testId = `onboarding-step-${step.id}-cta`;
  // Exactly one filled step CTA per card: the next-up step's own. A done
  // step, a pending step further down the list, and the alerts row that
  // already has the test-alert button leading it all fall back to `outline`,
  // so the eye lands on one obvious next action. (The test-alert button is
  // its own affordance, not a step CTA, and keeps its own weight.)
  const variant =
    isNext && !step.done && !sharesRowWithTestAlert ? "default" : "outline";

  // The statusPage step used to land on the blank create form (pre-attaching
  // the org's first check via ?checkUid=, spec 2026-08-28-16). It now lands
  // on the list instead (spec 2026-08-30-10): once the list carries its own
  // "create a page for me" wand, dropping the user into a blank form skips
  // the better entry point — the list is where they choose between the wand
  // and the manual form. The ?checkUid= prefill on the new-page route itself
  // stays; other callers (e.g. a check's "Publish on a status page" link)
  // still use it.
  const to = {
    check: "/orgs/$org/checks",
    alerts: "/orgs/$org/integrations",
    report: "/orgs/$org/organization/report-schedules",
    statusPage: "/orgs/$org/status-pages",
    team: "/orgs/$org/organization/members",
  }[step.id];

  return (
    <Button asChild size="sm" variant={variant}>
      <Link
        to={to}
        params={{ org }}
        // Stretches over the whole row via the `after` pseudo-element
        // (positioned against the row's `relative` ancestor), so the entire
        // step row is one click/keyboard target instead of only this small
        // CTA — without nesting a second interactive element. The card's
        // decorative blob layer is `pointer-events-none` precisely so it
        // cannot steal this hit target.
        className="after:absolute after:inset-0"
        data-testid={testId}
      >
        {label}
      </Link>
    </Button>
  );
}
