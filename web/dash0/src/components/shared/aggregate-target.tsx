import { AlertTriangle } from "lucide-react";
import { useTranslation } from "react-i18next";

import type { StatusPageResource } from "@/api/hooks";
import {
  aggregateNeedsPublicName,
  type AggregateDraft,
  type AggregateSource,
} from "@/components/shared/aggregate-draft";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";
import { CheckMultiPicker } from "@/components/shared/check-multi-picker";
import { LabelInput } from "@/components/shared/label-input";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  SegmentedControl,
  type SegmentedControlOption,
} from "@/components/ui/segmented-control";

export function AggregateTargetEditor({
  org,
  value,
  onChange,
  excludeGroupUids,
  missingCheckUids,
}: {
  org: string;
  value: AggregateDraft;
  onChange: (next: AggregateDraft) => void;
  excludeGroupUids?: Set<string>;
  /** Hand-picked checks of the stored rule that were deleted. */
  missingCheckUids?: string[];
}) {
  const { t } = useTranslation("statusPages");

  const options: SegmentedControlOption<AggregateSource>[] = [
    {
      value: "group",
      label: t("resources.aggregate.sourceGroup"),
      testId: "resource-aggregate-source-group",
    },
    {
      value: "labels",
      label: t("resources.aggregate.sourceLabels"),
      testId: "resource-aggregate-source-labels",
    },
    {
      value: "checks",
      label: t("resources.aggregate.sourceChecks"),
      testId: "resource-aggregate-source-checks",
    },
  ];

  const needsName = aggregateNeedsPublicName(value);

  return (
    <div className="space-y-3" data-testid="resource-aggregate-editor">
      <SegmentedControl
        value={value.source}
        onValueChange={(source) => onChange({ ...value, source })}
        options={options}
        aria-label={t("resources.aggregate.source")}
        className="w-full"
      />

      {value.source === "group" && (
        <div className="space-y-2">
          <CheckGroupPicker
            org={org}
            value={value.groupUid}
            selectedLabel={value.groupLabel}
            excludeUids={excludeGroupUids}
            placeholder={t("resources.selectGroup")}
            triggerTestId="resource-group-select"
            onChange={(uid, group) =>
              onChange({ ...value, groupUid: uid, groupLabel: group?.name })
            }
          />
          <p className="text-xs text-muted-foreground">
            {t("resources.groupHelp")}
          </p>
        </div>
      )}

      {value.source === "labels" && (
        <div className="space-y-2" data-testid="resource-aggregate-labels">
          <LabelInput
            org={org}
            value={value.labels}
            onChange={(labels) => onChange({ ...value, labels })}
          />
          <p className="text-xs text-muted-foreground">
            {t("resources.aggregate.labelsHelp")}
          </p>
        </div>
      )}

      {value.source === "checks" && (
        <div className="space-y-2">
          <CheckMultiPicker
            org={org}
            kind="checks"
            value={value.checkUids}
            onChange={(checkUids) => onChange({ ...value, checkUids })}
            placeholder={t("resources.selectChecks")}
            data-testid="resource-aggregate-checks"
          />
          {(missingCheckUids ?? []).length > 0 && (
            <div
              className="flex flex-wrap items-center gap-1"
              data-testid="resource-aggregate-deleted-checks"
            >
              {(missingCheckUids ?? []).map((uid) => (
                <Badge
                  key={uid}
                  variant="outline"
                  className="text-xs line-through"
                  data-testid="resource-aggregate-deleted-check"
                >
                  {t("resources.aggregate.deletedCheck", {
                    uid: uid.slice(0, 8),
                  })}
                </Badge>
              ))}
              <span className="text-xs text-muted-foreground">
                {t("resources.aggregate.deletedDropped")}
              </span>
            </div>
          )}
          <p className="text-xs text-muted-foreground">
            {t("resources.aggregate.checksHelp")}
          </p>
        </div>
      )}

      {needsName && (
        <div className="space-y-2">
          <Label htmlFor="resource-aggregate-public-name">
            {t("resources.aggregate.publicName")}
          </Label>
          <Input
            id="resource-aggregate-public-name"
            value={value.publicName}
            onChange={(event) =>
              onChange({ ...value, publicName: event.target.value })
            }
            data-testid="resource-aggregate-public-name"
          />
          <p className="text-xs text-muted-foreground">
            {t("resources.aggregate.publicNameRequired")}
          </p>
        </div>
      )}
    </div>
  );
}

/**
 * The row-side diagnostics of an aggregate: a selector matching nothing, or
 * one capped at 200 members. Renders nothing otherwise.
 */
export function AggregateMembershipAlert({
  resource,
}: {
  resource: StatusPageResource;
}) {
  const { t } = useTranslation("statusPages");

  if (!resource.selector) return null;

  if (resource.memberCount === 0) {
    return (
      <Alert variant="warning" data-testid="resource-aggregate-empty">
        <AlertTriangle />
        <AlertDescription>{t("resources.aggregate.empty")}</AlertDescription>
      </Alert>
    );
  }

  if (resource.selectorTruncated) {
    return (
      <Alert variant="warning" data-testid="resource-aggregate-truncated">
        <AlertTriangle />
        <AlertDescription>
          {t("resources.aggregate.truncated", {
            shown: resource.memberCount ?? 0,
            total: resource.selectorMatchTotal ?? 0,
          })}
        </AlertDescription>
      </Alert>
    );
  }

  return null;
}
