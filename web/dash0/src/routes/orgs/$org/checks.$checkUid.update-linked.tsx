import { useState } from "react";
import { createFileRoute, Link } from "@tanstack/react-router";
import { ChevronDown, ChevronRight, Loader2, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { toast } from "sonner";

import type { TemplatePropagationEntry, TemplatePropagationResult } from "@/api/hooks";
import { useCheck, usePropagateTemplate, useTemplatePropagationPlan } from "@/api/hooks";
import { templateAddress } from "@/components/checks/templates";
import { QueryErrorView } from "@/components/shared/error-views";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Skeleton } from "@/components/ui/skeleton";

// Update the checks linked to a template (spec 2026-12-17-31): the plan, a
// checkbox per check, then the result per check on the same page.
export const Route = createFileRoute("/orgs/$org/checks/$checkUid/update-linked")({
  component: UpdateLinkedChecksPage,
});

/** The checks a plan entry offers to update. */
function selectable(entry: TemplatePropagationEntry): boolean {
  return entry.action === "update" || entry.action === "needsReview";
}

function UpdateLinkedChecksPage() {
  const { t } = useTranslation(["checks", "common", "nav"]);
  useDocumentTitle(t("templates.updateTitle"));
  const { org, checkUid } = Route.useParams();
  const { data: check, isLoading: checkLoading, error: checkError, refetch } = useCheck(org, checkUid);
  const plan = useTemplatePropagationPlan(org, checkUid);
  const propagate = usePropagateTemplate(org, checkUid);
  // What the reader ticked or unticked. By default `update` checks are
  // ticked and `needsReview` ones are not.
  const [overrides, setOverrides] = useState<Record<string, boolean>>({});
  const [result, setResult] = useState<TemplatePropagationResult | null>(null);

  if (checkLoading || plan.isLoading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-64 rounded-lg" />
      </div>
    );
  }

  const error = checkError ?? plan.error;
  if (error) {
    return (
      <QueryErrorView
        error={error}
        org={org}
        resource={t("common:resources.check")}
        backTo="/orgs/$org/checks"
        backLabel={t("common:backToList", { list: t("nav:checks") })}
        onRetry={() => {
          void refetch();
          void plan.refetch();
        }}
      />
    );
  }

  if (!check || !plan.data) return null;

  const entries = (result ?? plan.data).checks;
  const isSelected = (entry: TemplatePropagationEntry) =>
    selectable(entry) && (overrides[entry.uid] ?? entry.action === "update");
  const selected = plan.data.checks.filter(isSelected).map((entry) => entry.uid);

  const toggle = (uid: string, on: boolean) => setOverrides((current) => ({ ...current, [uid]: on }));

  const apply = async () => {
    try {
      const done = await propagate.mutateAsync(selected);
      setResult(done);
      if (done.failed > 0) toast.error(t("templates.updateSomeFailed", { count: done.failed }));
      else toast.success(t("templates.updateDone", { count: done.updated }));
    } catch {
      toast.error(t("templates.updateFailed"));
    }
  };

  const hiddenCount = (result ?? plan.data).hiddenCount;

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2" data-testid="update-linked-title">
            <RefreshCw className="h-5 w-5" />
            {t("templates.updateTitle")}
          </CardTitle>
          <CardDescription>
            {t("templates.updateDescription", { ref: templateAddress(org, check) })}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {entries.length === 0 && (
            <p className="text-sm text-muted-foreground" data-testid="update-linked-empty">
              {t("templates.linkedNone")}
            </p>
          )}
          {entries.length > 0 && (
            <ul className="divide-y rounded-md border" data-testid="update-linked-list">
              {entries.map((entry) => (
                <PlanEntry
                  key={entry.uid}
                  org={org}
                  entry={entry}
                  checked={result === null ? isSelected(entry) : entry.action === "updated"}
                  disabled={result !== null || !selectable(entry)}
                  onCheckedChange={(on) => toggle(entry.uid, on)}
                />
              ))}
            </ul>
          )}
          {hiddenCount > 0 && (
            <p className="text-sm text-muted-foreground" data-testid="update-linked-hidden">
              {t("templates.linkedHidden", { hidden: hiddenCount })}
            </p>
          )}
          <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
            <Button variant="outline" asChild data-testid="update-linked-back">
              <Link to="/orgs/$org/checks/$checkUid" params={{ org, checkUid }} data-testid="update-linked-back">
                {result ? t("templates.backToTemplate") : t("common:cancel")}
              </Link>
            </Button>
            {!result && (
              <Button
                onClick={() => void apply()}
                disabled={selected.length === 0 || propagate.isPending}
                data-testid="update-linked-apply"
              >
                {propagate.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                {t("templates.updateApply", { count: selected.length })}
              </Button>
            )}
          </div>
        </CardContent>
      </Card>
    </div>
  );
}

function PlanEntry({
  org,
  entry,
  checked,
  disabled,
  onCheckedChange,
}: {
  org: string;
  entry: TemplatePropagationEntry;
  checked: boolean;
  disabled: boolean;
  onCheckedChange: (on: boolean) => void;
}) {
  const { t } = useTranslation("checks");
  const [open, setOpen] = useState(entry.conflicts.length > 0);
  const hasDetails = entry.changes.length > 0 || entry.conflicts.length > 0;
  const variant =
    entry.action === "failed"
      ? "destructive"
      : entry.action === "updated" || entry.action === "none"
        ? "success"
        : entry.action === "update"
          ? "default"
          : "outline";

  return (
    <li className="space-y-2 px-3 py-2 text-sm" data-testid={`update-linked-item-${entry.slug}`}>
      <div className="flex flex-wrap items-center gap-2">
        <Checkbox
          checked={checked}
          disabled={disabled}
          onCheckedChange={(value) => onCheckedChange(value === true)}
          aria-label={entry.name || entry.slug}
          data-testid="update-linked-item-checkbox"
        />
        <button
          type="button"
          className="flex min-w-0 flex-1 items-center gap-1 text-left"
          onClick={() => setOpen((value) => !value)}
          disabled={!hasDetails}
          data-testid="update-linked-item-toggle"
        >
          {hasDetails &&
            (open ? <ChevronDown className="h-4 w-4 shrink-0" /> : <ChevronRight className="h-4 w-4 shrink-0" />)}
          <span className="truncate font-medium">{entry.name || entry.slug}</span>
          {entry.organization !== org && <span className="text-muted-foreground">{entry.organization}</span>}
        </button>
        {entry.conflicts.length > 0 && (
          <Badge variant="outline" className="text-xs" data-testid="update-linked-item-conflicts">
            {t("templates.conflictCount", { count: entry.conflicts.length })}
          </Badge>
        )}
        <Badge variant={variant} className="text-xs" data-testid={`update-linked-item-action-${entry.action}`}>
          {t(`templates.action.${entry.action}`)}
        </Badge>
      </div>
      {entry.reason && (
        <p className="text-xs text-muted-foreground" data-testid="update-linked-item-reason">
          {t(`templates.reason.${entry.reason}`)}
        </p>
      )}
      {entry.error && (
        <p className="text-xs text-destructive" role="alert" data-testid="update-linked-item-error">
          {entry.error}
        </p>
      )}
      {open && hasDetails && (
        <div className="space-y-2 rounded-md bg-muted/50 p-2 font-mono text-xs" data-testid="update-linked-item-details">
          {entry.changes.map((change) => (
            <div key={change.path} className="break-all" data-testid="update-linked-change">
              <span className="font-semibold">{change.path}</span>: {change.from || "∅"} → {change.to || "∅"}
            </div>
          ))}
          {entry.conflicts.length > 0 && (
            <div className="space-y-1" data-testid="update-linked-conflicts">
              <p className="font-sans text-muted-foreground">{t("templates.conflictsTitle")}</p>
              {entry.conflicts.map((conflict) => (
                <div key={conflict.path} className="break-all" data-testid="update-linked-conflict">
                  {t("templates.conflictLine", {
                    path: conflict.path,
                    ours: conflict.ours || "∅",
                    theirs: conflict.theirs || "∅",
                  })}
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </li>
  );
}
