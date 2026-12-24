import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Archive, Pencil, Plus, RotateCcw } from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import {
  useKnowledgeMutations,
  useTriggerMatches,
  type KnowledgeEntry,
  type KnowledgeScope,
  type KnowledgeTrigger,
} from "@/api/knowledge";
import { CommentBody } from "@/components/shared/comment-body";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { byteLength, joinList, splitList } from "@/lib/knowledge";
import { cn } from "@/lib/utils";

// Runbooks (spec 2026-12-11-12): procedures with a trigger. The one whose
// trigger matches an incident is handed to the agent in full; the others by
// title, and the agent reads one with get_knowledge.

const RUNBOOK_LIMIT = 32 * 1024;
const ON_VALUES = ["incident", "degraded", "any"] as const;

function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return err.fields?.map((f) => f.message).join(", ") || err.detail || err.message;
  }
  return err instanceof Error ? err.message : String(err);
}

interface Draft {
  title: string;
  body: string;
  checkTypes: string;
  reasons: string;
  labels: string;
  on: (typeof ON_VALUES)[number];
}

function draftOf(entry?: KnowledgeEntry): Draft {
  return {
    title: entry?.title ?? "",
    body: entry?.body ?? "",
    checkTypes: joinList(entry?.trigger?.checkTypes),
    reasons: joinList(entry?.trigger?.failureReasonContains),
    labels: joinList(entry?.trigger?.labels),
    on: entry?.trigger?.on ?? "incident",
  };
}

function triggerOf(draft: Draft): KnowledgeTrigger {
  return {
    checkTypes: splitList(draft.checkTypes),
    failureReasonContains: splitList(draft.reasons),
    labels: splitList(draft.labels),
    on: draft.on,
  };
}

function TriggerMatchesHint({
  org,
  scope,
  trigger,
}: {
  org: string;
  scope: KnowledgeScope;
  trigger: KnowledgeTrigger;
}) {
  const { t } = useTranslation("checks");
  const { data } = useTriggerMatches(org, scope, trigger);
  if (!data) return null;
  return (
    <div className="text-xs text-muted-foreground" data-testid="knowledge-trigger-matches">
      <p>{t("knowledge.trigger.matches", { count: data.data.length, total: data.total })}</p>
      {data.data.length > 0 && (
        <p className="truncate" data-testid="knowledge-trigger-match-names">
          {data.data
            .slice(0, 10)
            .map((check) => check.name)
            .join(", ")}
          {data.data.length > 10 ? "…" : ""}
        </p>
      )}
    </div>
  );
}

function TriggerSummary({ trigger }: { trigger?: KnowledgeTrigger }) {
  const { t } = useTranslation("checks");
  const parts = [
    ...(trigger?.checkTypes ?? []),
    ...(trigger?.labels ?? []),
    ...(trigger?.failureReasonContains ?? []).map((reason) => `“${reason}”`),
  ];
  if (trigger?.on && trigger.on !== "incident") {
    parts.push(t(`knowledge.trigger.on_${trigger.on}`));
  }
  return (
    <span className="text-xs text-muted-foreground" data-testid="knowledge-runbook-trigger">
      {parts.length > 0 ? parts.join(" · ") : t("knowledge.runbooks.always")}
    </span>
  );
}

export function RunbooksCard({
  org,
  scope,
  runbooks,
  canEdit,
}: {
  org: string;
  scope: KnowledgeScope;
  runbooks: KnowledgeEntry[];
  canEdit: boolean;
}) {
  const { t } = useTranslation("checks");
  const { create, update } = useKnowledgeMutations(org);
  const [editing, setEditing] = useState<string | undefined>();
  const [draft, setDraft] = useState<Draft>(draftOf());

  const set = (patch: Partial<Draft>) => setDraft((prev) => ({ ...prev, ...patch }));

  const startEdit = (entry?: KnowledgeEntry) => {
    setEditing(entry?.uid ?? "new");
    setDraft(draftOf(entry));
  };

  const save = async () => {
    const req = { title: draft.title, body: draft.body, trigger: triggerOf(draft) };
    try {
      if (editing === "new") {
        await create.mutateAsync({ ...scope, kind: "runbook", ...req });
      } else if (editing) {
        await update.mutateAsync({ uid: editing, ...req });
      }
      setEditing(undefined);
      toast.success(t("knowledge.saved"));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const toggleArchive = async (entry: KnowledgeEntry) => {
    try {
      await update.mutateAsync({
        uid: entry.uid,
        status: entry.status === "archived" ? "active" : "archived",
      });
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Card data-testid="knowledge-runbooks-card">
      <CardHeader className="flex flex-row items-start justify-between gap-2 space-y-0">
        <div>
          <h2 className="font-semibold leading-none tracking-tight">{t("knowledge.runbooks.title")}</h2>
          <CardDescription>{t("knowledge.runbooks.description")}</CardDescription>
        </div>
        {canEdit && editing === undefined && (
          <Button size="sm" onClick={() => startEdit()} data-testid="knowledge-runbook-add">
            <Plus className="mr-1 h-4 w-4" />
            {t("knowledge.runbooks.add")}
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-3">
        {editing !== undefined && (
          <div className="space-y-2 rounded-md border p-3" data-testid="knowledge-runbook-form">
            <Input
              value={draft.title}
              placeholder={t("knowledge.runbooks.titlePlaceholder")}
              onChange={(e) => set({ title: e.target.value })}
              data-testid="knowledge-runbook-title"
            />
            <Textarea
              rows={8}
              value={draft.body}
              placeholder={t("knowledge.runbooks.bodyPlaceholder")}
              onChange={(e) => set({ body: e.target.value })}
              data-testid="knowledge-runbook-body"
            />
            <p className="text-right text-xs text-muted-foreground">
              {t("knowledge.bytes", { used: byteLength(draft.body), limit: RUNBOOK_LIMIT })}
            </p>
            <fieldset className="space-y-2 rounded-md border p-3" data-testid="knowledge-trigger-editor">
              <legend className="px-1 text-sm font-medium">{t("knowledge.trigger.title")}</legend>
              <p className="text-xs text-muted-foreground">{t("knowledge.trigger.hint")}</p>
              <div className="grid gap-2 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="trigger-check-types">{t("knowledge.trigger.checkTypes")}</Label>
                  <Input
                    id="trigger-check-types"
                    value={draft.checkTypes}
                    placeholder={t("knowledge.trigger.checkTypesPlaceholder")}
                    onChange={(e) => set({ checkTypes: e.target.value })}
                    data-testid="knowledge-trigger-check-types"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="trigger-labels">{t("knowledge.trigger.labels")}</Label>
                  <Input
                    id="trigger-labels"
                    value={draft.labels}
                    placeholder={t("knowledge.trigger.labelsPlaceholder")}
                    onChange={(e) => set({ labels: e.target.value })}
                    data-testid="knowledge-trigger-labels"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="trigger-reasons">{t("knowledge.trigger.failureReason")}</Label>
                  <Input
                    id="trigger-reasons"
                    value={draft.reasons}
                    placeholder={t("knowledge.trigger.failureReasonPlaceholder")}
                    onChange={(e) => set({ reasons: e.target.value })}
                    data-testid="knowledge-trigger-reasons"
                  />
                </div>
                <div className="space-y-1">
                  <Label>{t("knowledge.trigger.on")}</Label>
                  <Select
                    value={draft.on}
                    onValueChange={(value) => set({ on: value as Draft["on"] })}
                  >
                    <SelectTrigger data-testid="knowledge-trigger-on">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {ON_VALUES.map((value) => (
                        <SelectItem key={value} value={value} data-testid={`knowledge-trigger-on-${value}`}>
                          {t(`knowledge.trigger.on_${value}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <TriggerMatchesHint org={org} scope={scope} trigger={triggerOf(draft)} />
            </fieldset>
            <div className="flex justify-end gap-2">
              <Button
                variant="ghost"
                onClick={() => setEditing(undefined)}
                data-testid="knowledge-runbook-cancel"
              >
                {t("knowledge.cancel")}
              </Button>
              <Button
                onClick={save}
                disabled={create.isPending || update.isPending}
                data-testid="knowledge-runbook-save"
              >
                {t("knowledge.save")}
              </Button>
            </div>
          </div>
        )}
        {runbooks.length === 0 && editing === undefined && (
          <p className="text-sm text-muted-foreground" data-testid="knowledge-runbooks-empty">
            {t("knowledge.runbooks.empty")}
          </p>
        )}
        {runbooks.map((entry) => (
          <div
            key={entry.uid}
            className={cn("rounded-md border p-3", entry.status === "archived" && "opacity-60")}
            data-testid="knowledge-runbook-item"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="space-y-0.5">
                <div className="font-medium">
                  {entry.title}{" "}
                  {entry.status === "archived" && (
                    <Badge variant="secondary">{t("knowledge.notes.archived")}</Badge>
                  )}
                </div>
                <TriggerSummary trigger={entry.trigger} />
              </div>
              {canEdit && (
                <div className="flex items-center gap-1">
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => startEdit(entry)}
                    aria-label={t("knowledge.edit")}
                    data-testid="knowledge-runbook-edit"
                  >
                    <Pencil className="h-4 w-4" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => toggleArchive(entry)}
                    aria-label={
                      entry.status === "archived"
                        ? t("knowledge.notes.restore")
                        : t("knowledge.notes.archive")
                    }
                    data-testid="knowledge-runbook-archive"
                  >
                    {entry.status === "archived" ? (
                      <RotateCcw className="h-4 w-4" />
                    ) : (
                      <Archive className="h-4 w-4" />
                    )}
                  </Button>
                </div>
              )}
            </div>
            <div className="mt-1 max-h-48 overflow-auto text-sm whitespace-pre-wrap">
              <CommentBody text={entry.body} />
            </div>
          </div>
        ))}
      </CardContent>
    </Card>
  );
}
