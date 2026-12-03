import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { X } from "lucide-react";
import {
  useStatusPage,
  type ComponentChange,
  type ComponentImpact,
} from "@/api/hooks";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { cn } from "@/lib/utils";

// Per-component impact levels of a status page incident (spec 2026-12-03-03).

/** The four levels, mildest first. */
export const IMPACT_LEVELS: ComponentImpact[] = [
  "operational",
  "degraded_performance",
  "partial_outage",
  "major_outage",
];

/** The levels an operator can declare (operational removes a component). */
const DECLARABLE: ComponentImpact[] = [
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

/** A colored pill naming an impact level. */
export function ImpactBadge({ impact }: { impact: string }) {
  const { t } = useTranslation("incidents");
  return (
    <Badge
      variant="outline"
      className="gap-1.5"
      data-testid="impact-badge"
      data-impact={impact}
    >
      <span
        className={cn("inline-block h-2 w-2 rounded-full", impactDotClass(impact))}
      />
      {impactLabel(t, impact)}
    </Badge>
  );
}

/** A select of the declarable levels, plus operational ("not affected"). */
export function ImpactSelect({
  value,
  onChange,
  testId,
}: {
  value: ComponentImpact;
  onChange: (impact: ComponentImpact) => void;
  testId: string;
}) {
  const { t } = useTranslation("incidents");
  return (
    <Select
      value={value}
      onValueChange={(v) => onChange(v as ComponentImpact)}
    >
      <SelectTrigger className="w-56" data-testid={testId}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {IMPACT_LEVELS.map((level) => (
          <SelectItem
            key={level}
            value={level}
            data-testid={`impact-option-${level}`}
          >
            {impactLabel(t, level)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * Edits impact levels for some components of a page: one row per component
 * in the draft, and an "Add component" picker listing the others.
 */
export function ComponentImpactsEditor({
  components,
  value,
  onChange,
  testIdPrefix,
  current,
}: {
  components: PageComponent[];
  value: ImpactDraft;
  onChange: (draft: ImpactDraft) => void;
  testIdPrefix: string;
  /** The current levels, shown as "from" beside each row when given. */
  current?: ImpactDraft;
}) {
  const { t } = useTranslation("incidents");
  const listed = components.filter((component) => component.uid in value);
  const addable = components.filter((component) => !(component.uid in value));

  return (
    <div className="space-y-2" data-testid={`${testIdPrefix}-editor`}>
      {listed.map((component) => (
        <div
          key={component.uid}
          className="flex flex-wrap items-center gap-2"
          data-testid={`${testIdPrefix}-row`}
          data-resource-uid={component.uid}
        >
          <span className="min-w-32 text-sm font-medium break-words">
            {component.name}
          </span>
          {current && (
            <span className="text-xs text-muted-foreground">
              {impactLabel(t, current[component.uid] ?? "operational")} →
            </span>
          )}
          <ImpactSelect
            value={value[component.uid]}
            onChange={(impact) => onChange({ ...value, [component.uid]: impact })}
            testId={`${testIdPrefix}-impact`}
          />
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={t("publications.removeComponent")}
            data-testid={`${testIdPrefix}-remove`}
            onClick={() => {
              const next = { ...value };
              delete next[component.uid];
              onChange(next);
            }}
          >
            <X className="h-4 w-4" />
          </Button>
        </div>
      ))}
      {addable.length > 0 && (
        <Select
          value=""
          onValueChange={(uid) =>
            onChange({ ...value, [uid]: current?.[uid] ? current[uid] : DECLARABLE[2] })
          }
        >
          <SelectTrigger className="w-64" data-testid={`${testIdPrefix}-add`}>
            <SelectValue placeholder={t("publications.addComponent")} />
          </SelectTrigger>
          <SelectContent>
            {addable.map((component) => (
              <SelectItem
                key={component.uid}
                value={component.uid}
                data-testid={`${testIdPrefix}-add-option`}
              >
                {component.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      {components.length === 0 && (
        <p className="text-sm text-muted-foreground">
          {t("publications.noComponents")}
        </p>
      )}
    </div>
  );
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

/** "API: Major outage → Degraded performance", one line per change. */
export function ComponentChangesList({
  changes,
  testId = "component-changes",
}: {
  changes: ComponentChange[];
  testId?: string;
}) {
  const { t } = useTranslation("incidents");
  if (changes.length === 0) return null;

  return (
    <ul className="mt-1 space-y-0.5 text-sm" data-testid={testId}>
      {changes.map((change) => (
        <li
          key={`${change.resourceUid}-${change.to}`}
          className="flex flex-wrap items-center gap-1.5"
          data-testid="component-change"
          data-resource-uid={change.resourceUid}
          data-impact-from={change.from}
          data-impact-to={change.to}
        >
          <span className="font-medium">{change.name}</span>
          <span className="text-muted-foreground">
            {impactLabel(t, change.from)} →
          </span>
          <ImpactBadge impact={change.to} />
        </li>
      ))}
    </ul>
  );
}
