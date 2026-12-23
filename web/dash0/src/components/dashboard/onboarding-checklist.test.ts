import { describe, expect, it } from "vitest";

import accountEn from "@/locales/en/account.json";
import accountFr from "@/locales/fr/account.json";
import accountDe from "@/locales/de/account.json";
import accountEs from "@/locales/es/account.json";
import accountZh from "@/locales/zh/account.json";
import accountPtBR from "@/locales/pt-BR/account.json";
import accountPtPT from "@/locales/pt-PT/account.json";
import accountRu from "@/locales/ru/account.json";
import accountPl from "@/locales/pl/account.json";
import accountJa from "@/locales/ja/account.json";
import accountKo from "@/locales/ko/account.json";
import accountIt from "@/locales/it/account.json";
import accountUk from "@/locales/uk/account.json";
import dashboardEn from "@/locales/en/dashboard.json";
import dashboardFr from "@/locales/fr/dashboard.json";
import dashboardDe from "@/locales/de/dashboard.json";
import dashboardEs from "@/locales/es/dashboard.json";
import dashboardZh from "@/locales/zh/dashboard.json";
import dashboardPtBR from "@/locales/pt-BR/dashboard.json";
import dashboardPtPT from "@/locales/pt-PT/dashboard.json";
import dashboardRu from "@/locales/ru/dashboard.json";
import dashboardPl from "@/locales/pl/dashboard.json";
import dashboardJa from "@/locales/ja/dashboard.json";
import dashboardKo from "@/locales/ko/dashboard.json";
import dashboardIt from "@/locales/it/dashboard.json";
import dashboardUk from "@/locales/uk/dashboard.json";
import { ONBOARDING_STEP_IDS } from "@/lib/onboarding-checklist";

// The getting-started checklist (spec 2026-08-28-17) renders entirely from
// locale keys, and every one of them must exist in every language — a
// missing key does not fall back gracefully here, it renders the raw dotted
// key path at the user. `t()` is called with a computed path per step
// (`onboarding.steps.<id>.title`), which no static analysis catches, so this
// test walks the step ids the component actually iterates over.

const DASHBOARD_LOCALES = [
  ["en", dashboardEn],
  ["fr", dashboardFr],
  ["de", dashboardDe],
  ["es", dashboardEs],
  ["zh", dashboardZh],
  ["pt-BR", dashboardPtBR],
  ["pt-PT", dashboardPtPT],
  ["ru", dashboardRu],
  ["pl", dashboardPl],
  ["ja", dashboardJa],
  ["ko", dashboardKo],
  ["it", dashboardIt],
  ["uk", dashboardUk],
] as const;

const ACCOUNT_LOCALES = [
  ["en", accountEn],
  ["fr", accountFr],
  ["de", accountDe],
  ["es", accountEs],
  ["zh", accountZh],
  ["pt-BR", accountPtBR],
  ["pt-PT", accountPtPT],
  ["ru", accountRu],
  ["pl", accountPl],
  ["ja", accountJa],
  ["ko", accountKo],
  ["it", accountIt],
  ["uk", accountUk],
] as const;

/** Reads a dotted path out of a locale bundle, or undefined. */
function lookup(bundle: unknown, path: string): unknown {
  return path
    .split(".")
    .reduce<unknown>(
      (node, segment) =>
        node && typeof node === "object"
          ? (node as Record<string, unknown>)[segment]
          : undefined,
      bundle,
    );
}

const DASHBOARD_KEYS = [
  "onboarding.title",
  "onboarding.progress",
  // Spec 2026-12-16-11: the "X" minimizes to the sidebar entry.
  "onboarding.minimize",
  "onboarding.doneLabel",
  "onboarding.todoLabel",
  // The "Next" pill on the first still-open step (spec 2026-09-03-01).
  "onboarding.nextUp",
  "onboarding.hideForever",
  "onboarding.sidebarLabel",
  "onboarding.minimizedToast",
  "onboarding.minimizedToastMenu",
  "onboarding.minimizedToastAction",
  "onboarding.hiddenToast",
  "onboarding.hiddenToastAction",
  "onboarding.saveFailed",
  "onboarding.allSet.title",
  "onboarding.allSet.body",
  "onboarding.testAlert.cta",
  "onboarding.testAlert.sent",
  "onboarding.testAlert.sentDetail",
  "onboarding.testAlert.failed",
  "onboarding.testAlert.failedFallback",
  ...ONBOARDING_STEP_IDS.flatMap((id) => [
    `onboarding.steps.${id}.title`,
    `onboarding.steps.${id}.description`,
    `onboarding.steps.${id}.cta`,
  ]),
];

const ACCOUNT_KEYS = [
  "onboardingChecklist.title",
  "onboardingChecklist.subtitle",
  "onboardingChecklist.body",
  "onboardingChecklist.cta",
  "onboardingChecklist.restored",
  "onboardingChecklist.failed",
];

describe("onboarding checklist locale parity", () => {
  it.each(DASHBOARD_LOCALES)(
    "%s carries every dashboard onboarding key",
    (_locale, bundle) => {
      for (const key of DASHBOARD_KEYS) {
        const value = lookup(bundle, key);
        expect(value, `${key} is missing`).toBeTypeOf("string");
        expect(String(value).trim(), `${key} is empty`).not.toBe("");
      }
    },
  );

  it.each(ACCOUNT_LOCALES)(
    "%s carries every account re-enable key",
    (_locale, bundle) => {
      for (const key of ACCOUNT_KEYS) {
        const value = lookup(bundle, key);
        expect(value, `${key} is missing`).toBeTypeOf("string");
        expect(String(value).trim(), `${key} is empty`).not.toBe("");
      }
    },
  );

  it.each(DASHBOARD_LOCALES)(
    "%s keeps the interpolation placeholders the component passes",
    (_locale, bundle) => {
      expect(String(lookup(bundle, "onboarding.progress"))).toContain("{{done}}");
      expect(String(lookup(bundle, "onboarding.progress"))).toContain(
        "{{total}}",
      );
    },
  );

  it.each(ACCOUNT_LOCALES)(
    "%s keeps the org placeholder in the re-enable copy",
    (_locale, bundle) => {
      for (const key of [
        "onboardingChecklist.body",
        "onboardingChecklist.restored",
      ]) {
        expect(String(lookup(bundle, key)), key).toContain("{{org}}");
      }
    },
  );

  it.each(DASHBOARD_LOCALES)(
    "%s keeps the placeholders of the sidebar entry's accessible name",
    (_locale, bundle) => {
      const value = String(lookup(bundle, "onboarding.sidebarLabel"));
      expect(value).toContain("{{title}}");
      expect(value).toContain("{{progress}}");
    },
  );

  // The keys the "hide" era of the card used are gone (spec 2026-12-16-11).
  it.each(DASHBOARD_LOCALES)(
    "%s no longer carries onboarding.dismiss nor onboarding.reenableHint",
    (_locale, bundle) => {
      expect(lookup(bundle, "onboarding.dismiss")).toBeUndefined();
      expect(lookup(bundle, "onboarding.reenableHint")).toBeUndefined();
    },
  );

  // The checklist REPLACES the old FirstResultCelebration banner outright —
  // two competing nudges is worse than either. Leaving its strings behind
  // would invite the banner back, so their absence is pinned here.
  it.each(DASHBOARD_LOCALES)(
    "%s no longer carries the retired celebration.* keys",
    (_locale, bundle) => {
      expect(lookup(bundle, "celebration")).toBeUndefined();
    },
  );
});
