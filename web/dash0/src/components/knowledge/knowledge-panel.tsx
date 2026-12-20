import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
  AlertTriangle,
  Archive,
  Eye,
  History,
  Pencil,
  Plus,
  RotateCcw,
  Save,
} from "lucide-react";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import {
  useCheckContext,
  useKnowledge,
  useKnowledgeMutations,
  useKnowledgeVersions,
  type KnowledgeEntry,
  type KnowledgeFields,
  type KnowledgeScope,
} from "@/api/knowledge";
import { AgentNoteActions, AgentNoteBadges, ToValidateCard } from "@/components/knowledge/agent-notes";
import { RunbooksCard } from "@/components/knowledge/runbooks-card";
import { CommentBody } from "@/components/shared/comment-body";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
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
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { TimeAgo } from "@/components/ui/time-ago";
import { byteLength, lineDiff, secretWarningLines } from "@/lib/knowledge";
import { cn } from "@/lib/utils";

// The Knowledge tab of a check group, a check and the organization (spec
// 2026-12-11-11): the context (four fields and Markdown), the notes, and on a
// check what the agent sees.

const CONTEXT_LIMIT = 16 * 1024;
const NOTE_LIMIT = 2 * 1024;
const CRITICALITIES = ["low", "medium", "high", "critical"] as const;
const NO_CRITICALITY = "none";

function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    return (
      err.fields?.map((f) => f.message).join(", ") || err.detail || err.message
    );
  }
  return err instanceof Error ? err.message : String(err);
}

function SecretWarning({ text }: { text: string }) {
  const { t } = useTranslation("checks");
  const lines = secretWarningLines(text);
  if (lines.length === 0) return null;
  return (
    <p
      className="flex items-center gap-1 text-xs text-amber-600"
      data-testid="knowledge-secret-warning"
    >
      <AlertTriangle className="h-3 w-3" />
      {t("knowledge.secretWarning", { lines: lines.join(", ") })}
    </p>
  );
}

export function KnowledgePanel({
  org,
  scope,
  checkUid,
}: {
  org: string;
  scope: KnowledgeScope;
  /** On a check, shows "What the agent sees". */
  checkUid?: string;
}) {
  const { t } = useTranslation("checks");
  const { data, isLoading } = useKnowledge(org, scope);

  if (isLoading || !data) {
    return <Skeleton className="h-64 w-full" />;
  }

  const canEdit = data.canEdit ?? false;
  const active = data.data.filter((entry) => entry.status === "active");
  const context = active.find((entry) => entry.kind === "context");
  const notes = data.data.filter((entry) => entry.kind === "note");
  const runbooks = data.data.filter((entry) => entry.kind === "runbook");

  return (
    <div className="space-y-6" data-testid="knowledge-panel">
      {!canEdit && (
        <Alert data-testid="knowledge-read-only">
          <AlertTitle>{t("knowledge.readOnly")}</AlertTitle>
          {data.readOnlyReason && (
            <AlertDescription>{data.readOnlyReason}</AlertDescription>
          )}
        </Alert>
      )}
      {scope.scopeType === "org" && <ToValidateCard org={org} />}
      <ContextCard
        key={`${context?.uid ?? "new"}-${context?.version ?? 0}`}
        org={org}
        scope={scope}
        entry={context}
        canEdit={canEdit}
      />
      <RunbooksCard org={org} scope={scope} runbooks={runbooks} canEdit={canEdit} />
      <NotesCard org={org} scope={scope} notes={notes} canEdit={canEdit} />
      {checkUid && <AgentViewCard org={org} checkUid={checkUid} />}
    </div>
  );
}

function ContextCard({
  org,
  scope,
  entry,
  canEdit,
}: {
  org: string;
  scope: KnowledgeScope;
  entry?: KnowledgeEntry;
  canEdit: boolean;
}) {
  const { t } = useTranslation("checks");
  const { create, update } = useKnowledgeMutations(org);
  const [fields, setFields] = useState<KnowledgeFields>(entry?.fields ?? {});
  const [body, setBody] = useState(entry?.body ?? "");
  const [preview, setPreview] = useState(false);
  const [historyOpen, setHistoryOpen] = useState(false);

  const save = async () => {
    try {
      if (entry) {
        await update.mutateAsync({ uid: entry.uid, body, fields });
      } else {
        await create.mutateAsync({ ...scope, kind: "context", body, fields });
      }
      toast.success(t("knowledge.saved"));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const setField = (name: keyof KnowledgeFields, value: string) =>
    setFields((prev) => ({ ...prev, [name]: value || undefined }));

  return (
    <Card data-testid="knowledge-context-card">
      <CardHeader className="flex flex-row items-start justify-between gap-2 space-y-0">
        <div>
          <CardTitle>{t("knowledge.context.title")}</CardTitle>
          <CardDescription>
            {t("knowledge.context.description")}
          </CardDescription>
        </div>
        {entry && (
          <Button
            variant="outline"
            size="sm"
            onClick={() => setHistoryOpen(true)}
            data-testid="knowledge-history-button"
          >
            <History className="mr-1 h-4 w-4" />
            {t("knowledge.history.open", { version: entry.version })}
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          {(["owner", "access", "logs"] as const).map((name) => (
            <div key={name} className="space-y-1">
              <Label htmlFor={`knowledge-field-${name}`}>
                {t(`knowledge.fields.${name}`)}
              </Label>
              <Input
                id={`knowledge-field-${name}`}
                value={fields[name] ?? ""}
                placeholder={t(`knowledge.fields.${name}Placeholder`)}
                disabled={!canEdit}
                onChange={(e) => setField(name, e.target.value)}
                data-testid={`knowledge-field-${name}`}
              />
            </div>
          ))}
          <div className="space-y-1">
            <Label>{t("knowledge.fields.criticality")}</Label>
            <Select
              value={fields.criticality ?? NO_CRITICALITY}
              disabled={!canEdit}
              onValueChange={(value) =>
                setField("criticality", value === NO_CRITICALITY ? "" : value)
              }
            >
              <SelectTrigger data-testid="knowledge-field-criticality">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_CRITICALITY}>
                  {t("knowledge.fields.criticalityNone")}
                </SelectItem>
                {CRITICALITIES.map((value) => (
                  <SelectItem key={value} value={value}>
                    {t(`knowledge.criticality.${value}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="space-y-1">
          <div className="flex items-center justify-between">
            <Label htmlFor="knowledge-context-body">
              {t("knowledge.context.body")}
            </Label>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setPreview((p) => !p)}
              data-testid="knowledge-preview-toggle"
            >
              {preview ? (
                <Pencil className="mr-1 h-4 w-4" />
              ) : (
                <Eye className="mr-1 h-4 w-4" />
              )}
              {preview ? t("knowledge.edit") : t("knowledge.preview")}
            </Button>
          </div>
          {preview ? (
            <div
              className="min-h-32 rounded-md border p-3 text-sm whitespace-pre-wrap"
              data-testid="knowledge-preview"
            >
              <CommentBody text={body} />
            </div>
          ) : (
            <Textarea
              id="knowledge-context-body"
              rows={12}
              value={body}
              disabled={!canEdit}
              placeholder={t("knowledge.context.placeholder")}
              onChange={(e) => setBody(e.target.value)}
              data-testid="knowledge-context-body"
            />
          )}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <SecretWarning text={body} />
            <span
              className={cn(
                "ml-auto text-xs text-muted-foreground",
                byteLength(body) > CONTEXT_LIMIT && "text-destructive",
              )}
            >
              {t("knowledge.bytes", {
                used: byteLength(body),
                limit: CONTEXT_LIMIT,
              })}
            </span>
          </div>
        </div>

        {canEdit && (
          <div className="flex justify-end">
            <Button
              onClick={save}
              disabled={create.isPending || update.isPending}
              data-testid="knowledge-context-save"
            >
              <Save className="mr-1 h-4 w-4" />
              {t("knowledge.save")}
            </Button>
          </div>
        )}
      </CardContent>
      {entry && (
        <HistorySheet
          org={org}
          entry={entry}
          canEdit={canEdit}
          open={historyOpen}
          onOpenChange={setHistoryOpen}
        />
      )}
    </Card>
  );
}

function HistorySheet({
  org,
  entry,
  canEdit,
  open,
  onOpenChange,
}: {
  org: string;
  entry: KnowledgeEntry;
  canEdit: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation("checks");
  const { data } = useKnowledgeVersions(org, open ? entry.uid : undefined);
  const { revert } = useKnowledgeMutations(org);
  const [selected, setSelected] = useState<number | undefined>();
  const versions = data?.data ?? [];
  const chosen = versions.find((v) => v.version === selected) ?? versions[1];

  const doRevert = async (version: number) => {
    try {
      await revert.mutateAsync({ uid: entry.uid, version });
      toast.success(t("knowledge.history.reverted", { version }));
      onOpenChange(false);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        className="w-full overflow-y-auto sm:max-w-2xl"
        data-testid="knowledge-history-sheet"
      >
        <SheetHeader>
          <SheetTitle>{t("knowledge.history.title")}</SheetTitle>
          <SheetDescription>
            {t("knowledge.history.description")}
          </SheetDescription>
        </SheetHeader>
        <div className="mt-4 space-y-2">
          {versions.map((version) => (
            <button
              key={version.version}
              type="button"
              onClick={() => setSelected(version.version)}
              className={cn(
                "flex w-full items-center justify-between rounded-md border px-3 py-2 text-left text-sm",
                chosen?.version === version.version && "border-primary",
              )}
              data-testid="knowledge-version-item"
            >
              <span>
                v{version.version}{" "}
                {version.current && (
                  <Badge variant="secondary">
                    {t("knowledge.history.current")}
                  </Badge>
                )}
              </span>
              <span className="text-xs text-muted-foreground">
                {version.authorName} · <TimeAgo date={version.createdAt} />
              </span>
            </button>
          ))}
        </div>
        {chosen && !chosen.current && (
          <div className="mt-4 space-y-2">
            <p className="text-sm font-medium">
              {t("knowledge.history.diff", { version: chosen.version })}
            </p>
            <pre
              className="max-h-96 overflow-auto rounded-md border p-2 text-xs"
              data-testid="knowledge-version-diff"
            >
              {lineDiff(chosen.body, entry.body).map((line, index) => (
                <div
                  key={index}
                  className={cn(
                    line.kind === "added" && "bg-green-500/10 text-green-700",
                    line.kind === "removed" && "bg-red-500/10 text-red-700",
                  )}
                >
                  {line.kind === "added"
                    ? "+ "
                    : line.kind === "removed"
                      ? "- "
                      : "  "}
                  {line.text}
                </div>
              ))}
            </pre>
            {canEdit && (
              <Button
                variant="outline"
                onClick={() => doRevert(chosen.version)}
                disabled={revert.isPending}
                data-testid="knowledge-revert-button"
              >
                <RotateCcw className="mr-1 h-4 w-4" />
                {t("knowledge.history.revert", { version: chosen.version })}
              </Button>
            )}
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}

function NotesCard({
  org,
  scope,
  notes,
  canEdit,
}: {
  org: string;
  scope: KnowledgeScope;
  notes: KnowledgeEntry[];
  canEdit: boolean;
}) {
  const { t } = useTranslation("checks");
  const { create, update } = useKnowledgeMutations(org);
  const [editing, setEditing] = useState<string | undefined>();
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");

  const startEdit = (note?: KnowledgeEntry) => {
    setEditing(note?.uid ?? "new");
    setTitle(note?.title ?? "");
    setBody(note?.body ?? "");
  };

  const save = async () => {
    try {
      if (editing === "new") {
        await create.mutateAsync({ ...scope, kind: "note", title, body });
      } else if (editing) {
        await update.mutateAsync({ uid: editing, title, body });
      }
      setEditing(undefined);
      toast.success(t("knowledge.saved"));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const setStatus = async (
    note: KnowledgeEntry,
    status: "active" | "archived",
  ) => {
    try {
      await update.mutateAsync({ uid: note.uid, status });
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Card data-testid="knowledge-notes-card">
      <CardHeader className="flex flex-row items-start justify-between gap-2 space-y-0">
        <div>
          <CardTitle>{t("knowledge.notes.title")}</CardTitle>
          <CardDescription>{t("knowledge.notes.description")}</CardDescription>
        </div>
        {canEdit && editing === undefined && (
          <Button
            size="sm"
            onClick={() => startEdit()}
            data-testid="knowledge-note-add"
          >
            <Plus className="mr-1 h-4 w-4" />
            {t("knowledge.notes.add")}
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-3">
        {editing !== undefined && (
          <div
            className="space-y-2 rounded-md border p-3"
            data-testid="knowledge-note-form"
          >
            <Input
              value={title}
              placeholder={t("knowledge.notes.titlePlaceholder")}
              onChange={(e) => setTitle(e.target.value)}
              data-testid="knowledge-note-title"
            />
            <Textarea
              rows={4}
              value={body}
              placeholder={t("knowledge.notes.bodyPlaceholder")}
              onChange={(e) => setBody(e.target.value)}
              data-testid="knowledge-note-body"
            />
            <div className="flex flex-wrap items-center justify-between gap-2">
              <SecretWarning text={body} />
              <span className="ml-auto text-xs text-muted-foreground">
                {t("knowledge.bytes", {
                  used: byteLength(body),
                  limit: NOTE_LIMIT,
                })}
              </span>
            </div>
            <div className="flex justify-end gap-2">
              <Button
                variant="ghost"
                onClick={() => setEditing(undefined)}
                data-testid="knowledge-note-cancel"
              >
                {t("knowledge.cancel")}
              </Button>
              <Button
                onClick={save}
                disabled={create.isPending || update.isPending}
                data-testid="knowledge-note-save"
              >
                {t("knowledge.save")}
              </Button>
            </div>
          </div>
        )}
        {notes.length === 0 && editing === undefined && (
          <p
            className="text-sm text-muted-foreground"
            data-testid="knowledge-notes-empty"
          >
            {t("knowledge.notes.empty")}
          </p>
        )}
        {notes.map((note) => (
          <div
            key={note.uid}
            className={cn(
              "rounded-md border p-3",
              note.status === "archived" && "opacity-60",
            )}
            data-testid="knowledge-note-item"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2 font-medium">
                {note.title}
                <AgentNoteBadges entry={note} />
                {note.status === "archived" && (
                  <Badge variant="secondary">
                    {t("knowledge.notes.archived")}
                  </Badge>
                )}
              </div>
              <div className="flex items-center gap-1">
                <span className="text-xs text-muted-foreground">
                  {note.authorName} · <TimeAgo date={note.updatedAt} />
                </span>
                {canEdit && (
                  <>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => startEdit(note)}
                      aria-label={t("knowledge.edit")}
                      data-testid="knowledge-note-edit"
                    >
                      <Pencil className="h-4 w-4" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() =>
                        setStatus(
                          note,
                          note.status === "archived" ? "active" : "archived",
                        )
                      }
                      aria-label={
                        note.status === "archived"
                          ? t("knowledge.notes.restore")
                          : t("knowledge.notes.archive")
                      }
                      data-testid="knowledge-note-archive"
                    >
                      {note.status === "archived" ? (
                        <RotateCcw className="h-4 w-4" />
                      ) : (
                        <Archive className="h-4 w-4" />
                      )}
                    </Button>
                  </>
                )}
              </div>
            </div>
            <div className="mt-1 text-sm whitespace-pre-wrap">
              <CommentBody text={note.body} />
            </div>
            <div className="mt-2 empty:hidden">
              <AgentNoteActions org={org} entry={note} />
            </div>
          </div>
        ))}
      </CardContent>
    </Card>
  );
}

function AgentViewCard({ org, checkUid }: { org: string; checkUid: string }) {
  const { t } = useTranslation("checks");
  const { data, isLoading } = useCheckContext(org, checkUid);

  return (
    <Card data-testid="knowledge-agent-view">
      <CardHeader>
        <CardTitle>{t("knowledge.agent.title")}</CardTitle>
        <CardDescription>{t("knowledge.agent.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        {isLoading || !data ? (
          <Skeleton className="h-32 w-full" />
        ) : (
          <>
            <p
              className="text-xs text-muted-foreground"
              data-testid="knowledge-agent-bytes"
            >
              {t("knowledge.bytes", {
                used: byteLength(data.markdown),
                limit: data.budgetBytes,
              })}
            </p>
            {data.truncated.length > 0 && (
              <Alert data-testid="knowledge-agent-truncated">
                <AlertTitle>{t("knowledge.agent.truncated")}</AlertTitle>
                <AlertDescription>
                  {data.truncated
                    .map((section) => t(`knowledge.agent.sections.${section}`))
                    .join(", ")}
                </AlertDescription>
              </Alert>
            )}
            {data.markdown ? (
              <pre
                className="max-h-[32rem] overflow-auto rounded-md border bg-muted/40 p-3 text-xs whitespace-pre-wrap"
                data-testid="knowledge-agent-markdown"
              >
                {data.markdown}
              </pre>
            ) : (
              <p
                className="text-sm text-muted-foreground"
                data-testid="knowledge-agent-empty"
              >
                {t("knowledge.agent.empty")}
              </p>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
