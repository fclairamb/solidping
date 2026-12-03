import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { useStatusPage, type ComponentImpact } from "@/api/hooks";

// Per-component impact levels of a status page incident (spec 2026-12-03-03):
// the helpers the impact editors and badges share.

/** The four levels, mildest first. */
export const IMPACT_LEVELS: ComponentImpact[] = [
  "operational",
  "degraded_performance",
  "partial_outage",
  "major_outage",
];

/** The levels an operator can declare (operational removes a component). */
export const DECLARABLE: ComponentImpact[] = [
  "degraded_performance",
  "partial_outage",
  "major_outage",
];

/** A draft of impact levels, by status page resource UID. */
export type ImpactDraft = Record<string, ComponentImpact>;

/** One component of a status page, as the impact editors list it. */
export interface PageComponent {
  uid: string;
  name: string;
  /** Live check / group status, shown beside the declared impact. */
  liveStatus?: string;
}

export function impactLabel(t: TFunction, impact: string): string {
  return t(`incidents:publications.impact.${impact}`, { defaultValue: impact });
}

/** Tailwind classes of the dot of an impact level. */
export function impactDotClass(impact: string): string {
  switch (impact) {
    case "degraded_performance":
      return "bg-status-warning";
    case "partial_outage":
      return "bg-status-partial";
    case "major_outage":
      return "bg-status-error";
    default:
      return "bg-status-ok";
  }
}

/** The components of a status page, in page order. */
export function usePageComponents(
  org: string,
  statusPageUid: string,
): PageComponent[] {
  const { t } = useTranslation("incidents");
  const { data: statusPage } = useStatusPage(org, statusPageUid, {
    with: "sections",
  });

  return useMemo(() => {
    const out: PageComponent[] = [];
    const sections = [...(statusPage?.sections ?? [])].sort(
      (a, b) => a.position - b.position,
    );
    for (const section of sections) {
      const resources = [...(section.resources ?? [])].sort(
        (a, b) => a.position - b.position,
      );
      for (const resource of resources) {
        out.push({
          uid: resource.uid,
          name:
            resource.publicName ||
            resource.check?.name ||
            t("publications.unnamedComponent"),
          liveStatus: resource.check?.status,
        });
      }
    }
    return out;
  }, [statusPage, t]);
}

/** The changes a draft makes over the current levels, as the API wants them. */
export function draftChanges(
  current: ImpactDraft,
  draft: ImpactDraft,
  removeMissing: boolean,
): { resourceUid: string; impact: ComponentImpact }[] {
  const out: { resourceUid: string; impact: ComponentImpact }[] = [];
  for (const [resourceUid, impact] of Object.entries(draft)) {
    if ((current[resourceUid] ?? "operational") !== impact) {
      out.push({ resourceUid, impact });
    }
  }
  if (removeMissing) {
    for (const resourceUid of Object.keys(current)) {
      if (!(resourceUid in draft)) {
        out.push({ resourceUid, impact: "operational" });
      }
    }
  }
  return out;
}
