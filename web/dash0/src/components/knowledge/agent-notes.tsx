import { useTranslation } from "react-i18next";
import { Archive, Bot, CheckCheck } from "lucide-react";
import { toast } from "sonner";

import {
  useIncidentAgentNotes,
  useKnowledgeMutations,
  useToValidate,
  type KnowledgeEntry,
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
import { TimeAgo } from "@/components/ui/time-ago";

// The notes AI agents write (spec 2026-12-11-12): active at once, read by the
// next incident as hints, until a person who can edit the scope validates,
// edits or archives them.

/** Badges of a note an AI agent wrote. */
export function AgentNoteBadges({ entry }: { entry: KnowledgeEntry }) {
  const { t } = useTranslation("checks");
  if (entry.authorType !== "agent") return null;
  return (
    <>
      <Badge variant="outline" className="gap-1" data-testid="knowledge-note-agent">
        <Bot className="h-3 w-3" />
        {t("knowledge.notes.agent")}
      </Badge>
      {entry.unverified && (
        <Badge variant="secondary" data-testid="knowledge-note-unverified">
          {t("knowledge.notes.unverified")}
        </Badge>
      )}
    </>
  );
}

/** Validate and Archive buttons of an unverified agent note. */
export function AgentNoteActions({
  org,
  entry,
}: {
  org: string;
  entry: KnowledgeEntry;
}) {
  const { t } = useTranslation("checks");
  const { update, validate } = useKnowledgeMutations(org);

  const run = async (action: () => Promise<unknown>, done: string) => {
    try {
      await action();
      toast.success(done);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  if (!entry.canEdit || !entry.unverified || entry.status !== "active") {
    return null;
  }

  return (
    <div className="flex gap-1">
      <Button
        variant="outline"
        size="sm"
        onClick={() =>
          run(() => validate.mutateAsync(entry.uid), t("knowledge.notes.validated"))
        }
        disabled={validate.isPending}
        data-testid="knowledge-note-validate"
      >
        <CheckCheck className="mr-1 h-4 w-4" />
        {t("knowledge.notes.validate")}
      </Button>
      <Button
        variant="ghost"
        size="sm"
        onClick={() =>
          run(
            () => update.mutateAsync({ uid: entry.uid, status: "archived" }),
            t("knowledge.notes.archive"),
          )
        }
        disabled={update.isPending}
        data-testid="knowledge-note-reject"
      >
        <Archive className="mr-1 h-4 w-4" />
        {t("knowledge.notes.archive")}
      </Button>
    </div>
  );
}

function AgentNoteItem({ org, entry }: { org: string; entry: KnowledgeEntry }) {
  return (
    <li className="rounded-md border p-3" data-testid={`knowledge-review-item-${entry.uid}`}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 font-medium">
          {entry.title}
          <AgentNoteBadges entry={entry} />
        </div>
        <span className="text-xs text-muted-foreground">
          {entry.authorName} · <TimeAgo date={entry.createdAt} />
        </span>
      </div>
      <div className="mt-1 text-sm whitespace-pre-wrap">
        <CommentBody text={entry.body} />
      </div>
      <div className="mt-2">
        <AgentNoteActions org={org} entry={entry} />
      </div>
    </li>
  );
}

/** The review queue of the organization's Knowledge page. */
export function ToValidateCard({ org }: { org: string }) {
  const { t } = useTranslation("checks");
  const { data } = useToValidate(org);
  const notes = data?.data ?? [];

  return (
    <Card data-testid="knowledge-to-validate">
      <CardHeader>
        <h2 className="font-semibold leading-none tracking-tight">
          {t("knowledge.review.title")}{" "}
          {notes.length > 0 && (
            <Badge variant="secondary" data-testid="knowledge-to-validate-count">
              {notes.length}
            </Badge>
          )}
        </h2>
        <CardDescription>{t("knowledge.review.description")}</CardDescription>
      </CardHeader>
      <CardContent>
        {notes.length === 0 ? (
          <p
            className="text-sm text-muted-foreground"
            data-testid="knowledge-to-validate-empty"
          >
            {t("knowledge.review.empty")}
          </p>
        ) : (
          <ul className="space-y-3">
            {notes.map((entry) => (
              <AgentNoteItem key={entry.uid} org={org} entry={entry} />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

/** The notes AI agents wrote while an incident was open, on its page. */
export function IncidentAgentNotes({
  org,
  incidentUid,
}: {
  org: string;
  incidentUid: string;
}) {
  const { t } = useTranslation("checks");
  const { data } = useIncidentAgentNotes(org, incidentUid);
  const notes = data?.data ?? [];

  if (notes.length === 0) return null;

  return (
    <Card data-testid="incident-agent-notes">
      <CardHeader>
        <h2 className="font-semibold leading-none tracking-tight">{t("knowledge.incidentNotes.title")}</h2>
        <CardDescription>{t("knowledge.review.description")}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="space-y-3">
          {notes.map((entry) => (
            <AgentNoteItem key={entry.uid} org={org} entry={entry} />
          ))}
        </ul>
      </CardContent>
    </Card>
  );
}
