import type { TranslateFn } from "@/lib/i18n-types";
import { useState, useEffect } from "react";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import {
  AlertTriangle,
  ArrowLeft,
  Bell,
  BellOff,
  CheckCircle,
  Eye,
  EyeOff,
  ExternalLink,
  Loader2,
  MessageSquare,
  Pencil,
  Plus,
  RefreshCw,
  Terminal,
  Trash2,
} from "lucide-react";
import { toast } from "sonner";
import { PostmortemPanel } from "@/components/incidents/postmortem-panel";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  useIncident,
  useCheck,
  useIncidents,
  useAcknowledgeIncident,
  useUnacknowledgeIncident,
  useSnoozeIncident,
  useUnsnoozeIncident,
  useResolveIncident,
  useEvents,
  useIncidentNotifications,
  useStatusUpdates,
  useStatusPages,
  useCreateStatusUpdate,
  useUpdateStatusUpdate,
  useDeleteStatusUpdate,
  useMembers,
  useAddComment,
  type Event,
  type IncidentDetail,
  type IncidentResultSnapshot,
  type IncidentAttachment,
  type IncidentFailureResponse,
  type StatusUpdate,
  type CreateStatusUpdateRequest,
} from "@/api/hooks";
import {
  EventTypeBadge,
  getCommentSource,
  getCommentText,
  getCommentSlackAuthor,
  getEventActorLabel,
  getEventIcon,
} from "@/components/dashboard/event-display";
import { useLiveSubscription } from "@/contexts/LiveEventsContext";
import { SnoozeDialog } from "@/components/incidents/snooze-dialog";
import { IncidentCovers } from "@/components/incidents/incident-covers";
import { useAuth } from "@/contexts/AuthContext";
import { IncidentPublicationsPanel } from "@/components/incidents/incident-publications-panel";
import { IncidentTracerouteCard } from "@/components/incidents/traceroute-card";
import { ScreenshotImageLink } from "@/components/shared/screenshot-image";
import { Alert, AlertDescription } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { Trans } from "react-i18next";
import { Button } from "@/components/ui/button";
import { buildCurlCommand, curlCommandHasPlaceholders } from "@/lib/curl-command";
import { Badge } from "@/components/ui/badge";
import { FlappingBadge } from "@/components/shared/flapping-badge";
import { Skeleton } from "@/components/ui/skeleton";
import { TimeAgo } from "@/components/ui/time-ago";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { CollapsibleCode } from "@/components/shared/copyable-code";
import { CommentBody } from "@/components/shared/comment-body";
import { QueryErrorView } from "@/components/shared/error-views";
import { notificationStatusVariant, sourceLabel } from "@/lib/notifications";
import { channelTypeLabel } from "@/lib/channel-labels";
import { cn } from "@/lib/utils";
import { statusUpdateKindTone } from "@/lib/status-update-kind";
import { localizeGenerated } from "@/lib/localized-text";
import { toDatetimeLocalValue } from "@/lib/datetime-local-input";

export const Route = createFileRoute("/orgs/$org/incidents/$incidentUid")({
  component: IncidentDetailPage,
});

function formatDuration(ms: number): string {
  const seconds = Math.floor(ms / 1000);
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);

  if (days > 0) return `${days}d ${hours % 24}h`;
  if (hours > 0) return `${hours}h ${minutes % 60}m`;
  if (minutes > 0) return `${minutes}m ${seconds % 60}s`;
  return `${seconds}s`;
}

function TotalDuration({
  startedAt,
  resolvedAt,
}: {
  startedAt?: string;
  resolvedAt?: string;
}) {
  const { t } = useTranslation("incidents");
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (startedAt && !resolvedAt) {
      const interval = setInterval(() => setNow(Date.now()), 1000);
      return () => clearInterval(interval);
    }
  }, [startedAt, resolvedAt]);

  if (!startedAt) return "-";

  if (resolvedAt) {
    return formatDuration(
      new Date(resolvedAt).getTime() - new Date(startedAt).getTime(),
    );
  }
  return (
    formatDuration(now - new Date(startedAt).getTime()) +
    " " +
    t("detail.ongoing")
  );
}

// ACK_CHANNEL_KEYS are the `via` values that have a translated channel label.
// Anything else (including "web", which needs no explanation) renders the
// attribution without a channel clause rather than echoing a raw slug.
const ACK_CHANNEL_KEYS = [
  "slack",
  "discord",
  "mattermost",
  "telegram",
  "email",
  "phone",
] as const;

// ackAttribution renders "by {name} via {channel}" for the acknowledgment
// timeline entry, or undefined when the API resolved no actor (an incident
// acknowledged before this attribution shipped).
function ackAttribution(
  incident: IncidentDetail,
  t: TranslateFn,
): string | undefined {
  const actor = incident.acknowledgedByActor;
  if (!actor?.name) return undefined;

  const via = actor.via?.toLowerCase();
  const known = ACK_CHANNEL_KEYS.find((key) => key === via);

  if (!known) {
    return t("timeline.acknowledgedBy", { name: actor.name });
  }

  return t("timeline.acknowledgedByVia", {
    name: actor.name,
    channel: t(`timeline.ackChannels.${known}`),
  });
}

function targetNames(list: unknown): string {
  if (!Array.isArray(list)) return "";
  return list
    .map((x) => (x as { name?: string })?.name ?? "")
    .filter(Boolean)
    .join(", ");
}

/** "Alice added API, removed Checkout" for an incident.targets_changed event. */
function describeTargetsChange(
  event: Event,
  t: TranslateFn,
): string {
  const added = targetNames(event.payload?.added);
  const removed = targetNames(event.payload?.removed);
  const parts = [
    added ? t("targets.addedPart", { names: added }) : "",
    removed ? t("targets.removedPart", { names: removed }) : "",
  ].filter(Boolean);
  return t("targets.changedBy", {
    actor: getEventActorLabel(event) || t("targets.someone"),
    changes: parts.join(", "),
  });
}

function TimelineItem({
  label,
  timestamp,
  icon,
  detail,
  detailTestId,
}: {
  label: string;
  timestamp?: string;
  icon: React.ReactNode;
  /** Optional second line, e.g. who acknowledged and from where. */
  detail?: string;
  detailTestId?: string;
}) {
  return (
    <div className="flex items-start gap-3">
      {icon}
      <div className="flex-1 min-w-0">
        <div className="font-medium">{label}</div>
        <div className="text-sm text-muted-foreground">
          {timestamp ? (
            <TimeAgo
              date={timestamp}
              variant="inline"
              data-testid="incident-timeline-time"
            />
          ) : (
            "-"
          )}
        </div>
        {detail ? (
          <div
            className="text-sm text-muted-foreground break-words"
            data-testid={detailTestId}
          >
            {detail}
          </div>
        ) : null}
      </div>
    </div>
  );
}

// --- Status Updates Panel ---

// Labels come from statusUpdates:kinds.<value>, as in the status-update form.
const STATUS_UPDATE_KINDS = [
  "investigating",
  "identified",
  "monitoring",
  "resolved",
  "maintenance",
  "info",
];

function KindBadgeInline({ kind }: { kind: string }) {
  const { t } = useTranslation("statusUpdates");
  return (
    <Badge
      variant="outline"
      className={cn("font-medium capitalize", statusUpdateKindTone(kind))}
    >
      {t(`kinds.${kind}`, { defaultValue: kind })}
    </Badge>
  );
}

interface IncidentStatusUpdateDialogProps {
  org: string;
  open: boolean;
  onClose: () => void;
  incidentUid: string;
  editTarget?: StatusUpdate;
}

function IncidentStatusUpdateDialog({
  org,
  open,
  onClose,
  incidentUid,
  editTarget,
}: IncidentStatusUpdateDialogProps) {
  const { t } = useTranslation("incidents");
  const { data: pages } = useStatusPages(org);
  const createMutation = useCreateStatusUpdate(org);
  const updateMutation = useUpdateStatusUpdate(org, editTarget?.uid ?? "");

  const defaultPageUid =
    pages?.find((p) => p.isDefault)?.uid ?? pages?.[0]?.uid ?? "";

  const [form, setForm] = useState<{
    statusPageUid: string;
    kind: string;
    title: string;
    bodyMarkdown: string;
    linkUrl: string;
    publishedAt: string;
  }>({
    statusPageUid: editTarget?.statusPageUid ?? defaultPageUid,
    kind: editTarget?.kind ?? "investigating",
    title: editTarget?.title ?? "",
    bodyMarkdown: editTarget?.bodyMarkdown ?? "",
    linkUrl: editTarget?.linkUrl ?? "",
    publishedAt: editTarget
      ? toDatetimeLocalValue(editTarget.publishedAt)
      : toDatetimeLocalValue(),
  });

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      if (editTarget) {
        await updateMutation.mutateAsync({
          kind: form.kind,
          title: form.title,
          bodyMarkdown: form.bodyMarkdown,
          linkUrl: form.linkUrl || undefined,
          publishedAt: form.publishedAt
            ? new Date(form.publishedAt).toISOString()
            : undefined,
        });
        toast.success(t("statusUpdatesCard.dialog.saved"));
      } else {
        const req: CreateStatusUpdateRequest = {
          statusPageUid: form.statusPageUid,
          incidentUid,
          kind: form.kind,
          title: form.title,
          bodyMarkdown: form.bodyMarkdown,
          linkUrl: form.linkUrl || undefined,
          publishedAt: form.publishedAt
            ? new Date(form.publishedAt).toISOString()
            : undefined,
        };
        await createMutation.mutateAsync(req);
        toast.success(t("statusUpdatesCard.dialog.added"));
      }
      onClose();
    } catch {
      toast.error(t("statusUpdatesCard.dialog.saveFailed"));
    }
  };

  const isLoading = createMutation.isPending || updateMutation.isPending;

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {editTarget
              ? t("statusUpdatesCard.dialog.editTitle")
              : t("statusUpdatesCard.dialog.addTitle")}
          </DialogTitle>
          <DialogDescription>
            {t("statusUpdatesCard.dialog.linkedDescription")}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="space-y-4">
          {!editTarget && (
            <div className="space-y-1">
              <Label htmlFor="su-page">{t("statusUpdatesCard.dialog.statusPageLabel")}</Label>
              <Select
                value={form.statusPageUid}
                onValueChange={(v) =>
                  setForm((f) => ({ ...f, statusPageUid: v }))
                }
              >
                <SelectTrigger id="su-page">
                  <SelectValue placeholder={t("statusUpdatesCard.selectStatusPage")} />
                </SelectTrigger>
                <SelectContent>
                  {(pages ?? []).map((p) => (
                    <SelectItem key={p.uid} value={p.uid}>
                      {p.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="space-y-1">
            <Label htmlFor="su-kind">{t("statusUpdatesCard.dialog.kindLabel")}</Label>
            <Select
              value={form.kind}
              onValueChange={(v) => setForm((f) => ({ ...f, kind: v }))}
            >
              <SelectTrigger id="su-kind">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {STATUS_UPDATE_KINDS.map((kind) => (
                  <SelectItem key={kind} value={kind}>
                    {t(`kinds.${kind}`, { ns: "statusUpdates" })}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="su-title">{t("statusUpdatesCard.dialog.titleLabel")}</Label>
            <Input
              id="su-title"
              value={form.title}
              onChange={(e) =>
                setForm((f) => ({ ...f, title: e.target.value }))
              }
              maxLength={200}
              required
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="su-body">{t("statusUpdatesCard.dialog.bodyLabel")}</Label>
            <Textarea
              id="su-body"
              value={form.bodyMarkdown}
              onChange={(e) =>
                setForm((f) => ({ ...f, bodyMarkdown: e.target.value }))
              }
              required
              rows={3}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="su-link">{t("statusUpdatesCard.dialog.linkUrlLabel")}</Label>
            <Input
              id="su-link"
              type="url"
              value={form.linkUrl}
              onChange={(e) =>
                setForm((f) => ({ ...f, linkUrl: e.target.value }))
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="su-pub">{t("statusUpdatesCard.dialog.publishedAtLabel")}</Label>
            <Input
              id="su-pub"
              type="datetime-local"
              value={form.publishedAt}
              onChange={(e) =>
                setForm((f) => ({ ...f, publishedAt: e.target.value }))
              }
            />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t("statusUpdatesCard.dialog.cancel")}
            </Button>
            <Button type="submit" disabled={isLoading}>
              {isLoading
                ? t("statusUpdatesCard.saving")
                : editTarget
                  ? t("statusUpdatesCard.saveChanges")
                  : t("statusUpdatesCard.addUpdate")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function StatusUpdatesPanel({
  org,
  incidentUid,
}: {
  org: string;
  incidentUid: string;
}) {
  const { t } = useTranslation("incidents");
  const { data: updates, isLoading } = useStatusUpdates(org, {
    incident: incidentUid,
    limit: 50,
  });
  const deleteMutation = useDeleteStatusUpdate(org);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<StatusUpdate | undefined>();
  const [deleteUid, setDeleteUid] = useState<string | null>(null);

  const handleDelete = async () => {
    if (!deleteUid) return;
    try {
      await deleteMutation.mutateAsync(deleteUid);
      toast.success(t("statusUpdatesCard.dialog.deleted"));
    } catch {
      toast.error(t("statusUpdatesCard.dialog.deleteFailed"));
    } finally {
      setDeleteUid(null);
    }
  };

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <MessageSquare className="h-4 w-4 text-muted-foreground" />
            <CardTitle>{t("statusUpdatesCard.title")}</CardTitle>
          </div>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              setEditTarget(undefined);
              setDialogOpen(true);
            }}
          >
            <Plus className="h-3 w-3 mr-1" />
            {t("statusUpdatesCard.addUpdate")}
          </Button>
        </div>
        <CardDescription>
          {t("statusUpdatesCard.description")}
        </CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <div className="space-y-2">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : !updates || updates.length === 0 ? (
          <p className="text-sm text-muted-foreground text-center py-4">
            {t("statusUpdatesCard.empty")}
          </p>
        ) : (
          <div className="space-y-3">
            {updates.map((u) => (
              <div
                key={u.uid}
                className="flex items-start justify-between gap-3 pb-3 border-b last:border-0 last:pb-0"
              >
                <div className="flex items-start gap-2 min-w-0">
                  <KindBadgeInline kind={u.kind} />
                  <div className="min-w-0">
                    <div className="font-medium text-sm truncate">
                      {localizeGenerated(t, u.titleI18n, u.title)}
                    </div>
                    <div className="text-xs text-muted-foreground">
                      <TimeAgo
                        date={u.publishedAt}
                        variant="inline"
                        data-testid="status-update-time"
                      />
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-1 shrink-0">
                  <Button
                    variant="ghost"
                    size="icon"
                    className="h-7 w-7"
                    onClick={() => {
                      setEditTarget(u);
                      setDialogOpen(true);
                    }}
                    aria-label={t("statusUpdatesCard.dialog.editAria")}
                  >
                    <Pencil className="h-3 w-3" />
                  </Button>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="h-7 w-7 text-destructive hover:text-destructive"
                    onClick={() => setDeleteUid(u.uid)}
                    aria-label={t("statusUpdatesCard.dialog.deleteAria")}
                  >
                    <Trash2 className="h-3 w-3" />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
      </CardContent>

      {dialogOpen && (
        <IncidentStatusUpdateDialog
          org={org}
          open={dialogOpen}
          onClose={() => {
            setDialogOpen(false);
            setEditTarget(undefined);
          }}
          incidentUid={incidentUid}
          editTarget={editTarget}
        />
      )}

      <AlertDialog
        open={!!deleteUid}
        onOpenChange={(o) => !o && setDeleteUid(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("statusUpdatesCard.dialog.deleteConfirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("statusUpdatesCard.dialog.deleteConfirmDescription")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("statusUpdatesCard.dialog.cancel")}</AlertDialogCancel>
            <AlertDialogAction
              onClick={handleDelete}
              variant="destructive"
            >
              {t("statusUpdatesCard.dialog.deleteConfirmAction")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}

// --- Comments (discussion) panel ---

function CommentsCard({
  org,
  incidentUid,
}: {
  org: string;
  incidentUid: string;
}) {
  const { t } = useTranslation("incidents");
  const { data: members } = useMembers(org);
  const { data: comments, isLoading } = useEvents(org, {
    incidentUid,
    eventType: "incident.comment",
    size: 100,
  });
  const addComment = useAddComment(org);
  const [text, setText] = useState("");

  const authorName = (event: Event): string => {
    if (getCommentSource(event) === "slack") {
      return getCommentSlackAuthor(event) ?? t("comments.slackUser");
    }
    const authored = event.payload?.authorName;
    if (typeof authored === "string" && authored.length > 0) return authored;
    const member = members?.data?.find((m) => m.userUid === event.actorUid);
    return member?.name || member?.email || t("comments.teamMember");
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = text.trim();
    if (!trimmed) return;
    try {
      await addComment.mutateAsync({ uid: incidentUid, text: trimmed });
      setText("");
    } catch {
      toast.error(t("comments.addFailed"));
    }
  };

  // Oldest-first so the discussion reads top-to-bottom like a chat thread.
  const items = (comments?.data ?? [])
    .slice()
    .sort(
      (a, b) =>
        new Date(a.createdAt ?? 0).getTime() -
        new Date(b.createdAt ?? 0).getTime(),
    );

  return (
    <Card data-testid="comments-card">
      <CardHeader>
        <div className="flex items-center gap-2">
          <MessageSquare className="h-4 w-4 text-muted-foreground" />
          <CardTitle data-testid="comments-title">{t("comments.title")}</CardTitle>
        </div>
        <CardDescription>{t("comments.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {isLoading ? (
          <div className="space-y-2">
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
          </div>
        ) : items.length === 0 ? (
          <p className="text-sm text-muted-foreground text-center py-4">
            {t("comments.empty")}
          </p>
        ) : (
          <ul className="space-y-3">
            {items.map((c) => (
              <li
                key={c.uid}
                className="flex flex-col gap-1 rounded-md border bg-muted p-3"
                data-testid="incident-comment"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{authorName(c)}</span>
                  {getCommentSource(c) === "slack" && (
                    <Badge variant="outline" className="text-xs">
                      {t("comments.viaSlack")}
                    </Badge>
                  )}
                  {getCommentSource(c) === "telegram" && (
                    <Badge variant="outline" className="text-xs">
                      {t("comments.viaTelegram")}
                    </Badge>
                  )}
                  {getCommentSource(c) === "discord" && (
                    <Badge variant="outline" className="text-xs">
                      {t("comments.viaDiscord")}
                    </Badge>
                  )}
                  <span className="text-xs text-muted-foreground">
                    {c.createdAt ? (
                      <TimeAgo
                        date={c.createdAt}
                        variant="inline"
                        data-testid="comment-time"
                      />
                    ) : (
                      ""
                    )}
                  </span>
                </div>
                <CommentBody text={getCommentText(c)} />
              </li>
            ))}
          </ul>
        )}
        <form onSubmit={handleSubmit} className="space-y-2 border-t pt-4">
          <Label htmlFor="incident-comment-input" className="sr-only">
            {t("comments.placeholder")}
          </Label>
          <Textarea
            id="incident-comment-input"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t("comments.placeholder")}
            rows={3}
            maxLength={4096}
            data-testid="comment-input"
          />
          <div className="flex justify-end">
            <Button
              type="submit"
              disabled={!text.trim() || addComment.isPending}
              data-testid="comment-submit"
            >
              {addComment.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
              ) : (
                <MessageSquare className="h-4 w-4 sm:mr-2" />
              )}
              <span>{t("comments.submit")}</span>
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

function IncidentDetailPage() {
  const { t, i18n } = useTranslation("incidents");
  const { t: tEvents } = useTranslation("events");
  const { org, incidentUid } = Route.useParams();
  const navigate = useNavigate();

  const {
    data: incident,
    isLoading,
    error,
    refetch,
    isRefetching,
  } = useIncident(org, incidentUid);

  const { data: events } = useEvents(org, { incidentUid, size: 20 });

  // Stream new timeline events (comments included) live: the backend publishes
  // an `events` hint on comment creation, which invalidates the events queries
  // on this page — covering Slack- and remote-authored comments without a
  // manual refresh. Falls back to plain polling when live updates are off.
  useLiveSubscription({ entity: "events" });

  const { user } = useAuth();
  const canWrite = !user?.roles.includes("viewer");

  const acknowledgeIncident = useAcknowledgeIncident(org);
  const unacknowledgeIncident = useUnacknowledgeIncident(org);
  const snoozeIncident = useSnoozeIncident(org);
  const unsnoozeIncident = useUnsnoozeIncident(org);
  const resolveIncident = useResolveIncident(org);
  const [snoozeOpen, setSnoozeOpen] = useState(false);
  // `?tab=postmortem` is the link `/solidping postmortem` posts in Slack.
  const [tab, setTab] = useState(() =>
    new URLSearchParams(window.location.search).get("tab") === "postmortem"
      ? "postmortem"
      : "overview",
  );

  const handleAcknowledge = async () => {
    try {
      await acknowledgeIncident.mutateAsync({ uid: incidentUid });
      toast.success(t("actions.acknowledged"));
      refetch();
    } catch {
      toast.error(t("actions.acknowledgeFailed"));
    }
  };

  const handleUnacknowledge = async () => {
    try {
      await unacknowledgeIncident.mutateAsync({ uid: incidentUid });
      toast.success(t("actions.unacknowledged"));
      refetch();
    } catch {
      toast.error(t("actions.unacknowledgeFailed"));
    }
  };

  const handleSnooze = async (payload: {
    duration?: string;
    until?: string;
    reason?: string;
  }) => {
    try {
      await snoozeIncident.mutateAsync({ uid: incidentUid, body: payload });
      toast.success(t("actions.snoozed"));
      setSnoozeOpen(false);
      refetch();
    } catch {
      toast.error(t("actions.snoozeFailed"));
    }
  };

  const handleUnsnooze = async () => {
    try {
      await unsnoozeIncident.mutateAsync({ uid: incidentUid });
      toast.success(t("actions.unsnoozed"));
      refetch();
    } catch {
      toast.error(t("actions.unsnoozeFailed"));
    }
  };

  const handleResolve = async () => {
    try {
      await resolveIncident.mutateAsync({ uid: incidentUid });
      toast.success(t("actions.resolved"));
      refetch();
    } catch {
      toast.error(t("actions.resolveFailed"));
    }
  };

  if (isLoading) {
    return (
      <div className="space-y-6">
        <div className="flex items-center gap-4">
          <Skeleton className="h-10 w-10 rounded" />
          <Skeleton className="h-8 w-48" />
        </div>
        <Skeleton className="h-48 rounded-lg" />
      </div>
    );
  }

  if (error) {
    return (
      <QueryErrorView
        error={error}
        org={org}
        resource={t("fallbackTitle")}
        backTo="/orgs/$org/incidents"
        backLabel={t("backToIncidents")}
        onRetry={() => refetch()}
      />
    );
  }

  if (!incident) {
    return (
      <div className="text-center py-12">
        <p className="text-muted-foreground mb-4">{t("incidentNotFound")}</p>
        <Link
          to="/orgs/$org/incidents"
          params={{ org }}
          search={{ state: "all" as const, showSuppressed: undefined, checkUid: undefined }}
        >
          <Button variant="outline">{t("backToIncidents")}</Button>
        </Link>
      </div>
    );
  }

  const isActive = incident.state === "active";
  const isSnoozed =
    !!incident.snoozedUntil &&
    new Date(incident.snoozedUntil).getTime() > Date.now();
  const relapseCount = incident.relapseCount ?? 0;

  return (
    <div className="space-y-6">
      <CausedByBanner org={org} incident={incident} />
      {/*
        Same layout as the check detail header: when the title and the
        actions do not fit on one line, the actions wrap below the title,
        which keeps the full width (instead of being squeezed into a
        one-word column). basis-64 is the width under which the title stops
        sharing the line.
      */}
      <div
        className="flex flex-wrap items-start justify-between gap-3"
        data-testid="incident-detail-header"
      >
        <div className="min-w-0 grow basis-64">
          <div className="flex flex-wrap items-center gap-3">
            {isActive ? (
              <AlertTriangle className="h-6 w-6 text-yellow-500" />
            ) : (
              <CheckCircle className="h-6 w-6 text-green-500" />
            )}
            <h1
              className="min-w-0 break-words text-xl font-semibold tracking-tight sm:text-2xl"
              data-testid="incident-detail-title"
            >

              {incident.number ? (
                <span className="text-muted-foreground tabular-nums mr-2">
                  #{incident.number}
                </span>
              ) : null}
              {(incident.title &&
                localizeGenerated(t, incident.titleI18n, incident.title)) ||
                incident.checkName ||
                incident.checkSlug ||
                t("fallbackTitle")}
            </h1>
            <Badge
              variant={isActive ? "destructive" : "secondary"}
              data-testid="incident-status-badge"
            >
              {isActive ? t("active") : t("resolved")}
            </Badge>
            {isActive && isSnoozed && incident.snoozedUntil && (
              <Badge variant="outline">
                {t("stateBadges.snoozedUntil", {
                  time: new Date(incident.snoozedUntil).toLocaleString(),
                })}
              </Badge>
            )}
            {isActive && !isSnoozed && incident.acknowledgedAt && (
              <Badge variant="outline" data-testid="incident-acked-badge">
                {incident.acknowledgedByActor?.name
                  ? t("stateBadges.ackedBy", {
                      name: incident.acknowledgedByActor.name,
                    })
                  : t("stateBadges.acked")}
              </Badge>
            )}
            {relapseCount > 0 && (
              <Badge variant="outline">
                {t("reopenedTimes", {
                  count: relapseCount,
                  unit:
                    relapseCount === 1
                      ? t("timeUnit.time")
                      : t("timeUnit.times"),
                })}
              </Badge>
            )}
            {incident.escalatedAt && (
              <Badge variant="outline" data-testid="incident-escalated-badge">{t("escalated")}</Badge>
            )}
            {(incident.flapLevel ?? 0) > 0 && (
              <FlappingBadge flapLevel={incident.flapLevel!} t={t} />
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="ghost"
            size="icon"
            data-testid="incident-back-button"
            aria-label={t("actions.back")}
            onClick={() =>
              navigate({
                to: "/orgs/$org/incidents",
                params: { org },
                search: { state: "all" as const, showSuppressed: undefined, checkUid: undefined },
              })
            }
          >
            <ArrowLeft className="h-4 w-4" />
          </Button>
          <Button
            variant="outline"
            data-testid="incident-refresh-button"
            aria-label={t("actions.refresh")}
            onClick={() => refetch()}
            disabled={isRefetching}
          >
            <RefreshCw
              className={`h-4 w-4 sm:mr-2 ${isRefetching ? "animate-spin" : ""}`}
            />
            <span className="hidden sm:inline">{t("actions.refresh")}</span>
          </Button>
          {isActive && !incident.acknowledgedAt && !isSnoozed && (
            <Button
              variant="outline"
              data-testid="incident-acknowledge-button"
              aria-label={t("actions.acknowledge")}
              onClick={handleAcknowledge}
              disabled={acknowledgeIncident.isPending}
            >
              {acknowledgeIncident.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
              ) : (
                <Eye className="h-4 w-4 sm:mr-2" />
              )}
              <span className="hidden sm:inline">
                {t("actions.acknowledge")}
              </span>
            </Button>
          )}
          {isActive && incident.acknowledgedAt && !isSnoozed && (
            <Button
              variant="outline"
              data-testid="incident-unacknowledge-button"
              aria-label={t("actions.unacknowledge")}
              onClick={handleUnacknowledge}
              disabled={unacknowledgeIncident.isPending}
            >
              {unacknowledgeIncident.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
              ) : (
                <EyeOff className="h-4 w-4 sm:mr-2" />
              )}
              <span className="hidden sm:inline">
                {t("actions.unacknowledge")}
              </span>
            </Button>
          )}
          {isActive && !isSnoozed && (
            <Button
              variant="outline"
              data-testid="incident-snooze-button"
              aria-label={t("actions.snooze")}
              onClick={() => setSnoozeOpen(true)}
              disabled={snoozeIncident.isPending}
            >
              {snoozeIncident.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
              ) : (
                <BellOff className="h-4 w-4 sm:mr-2" />
              )}
              <span className="hidden sm:inline">{t("actions.snooze")}</span>
            </Button>
          )}
          {isActive && isSnoozed && (
            <Button
              variant="outline"
              data-testid="incident-wake-up-button"
              aria-label={t("actions.wakeUp")}
              onClick={handleUnsnooze}
              disabled={unsnoozeIncident.isPending}
            >
              {unsnoozeIncident.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
              ) : (
                <Bell className="h-4 w-4 sm:mr-2" />
              )}
              <span className="hidden sm:inline">{t("actions.wakeUp")}</span>
            </Button>
          )}
          {isActive && (
            <Button
              data-testid="incident-resolve-button"
              aria-label={t("actions.resolve")}
              onClick={handleResolve}
              disabled={resolveIncident.isPending}
            >
              {resolveIncident.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin sm:mr-2" />
              ) : (
                <CheckCircle className="h-4 w-4 sm:mr-2" />
              )}
              <span className="hidden sm:inline">{t("actions.resolve")}</span>
            </Button>
          )}
        </div>
      </div>

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="overview" data-testid="incident-tab-overview">
            {t("tabs.overview")}
          </TabsTrigger>
          <TabsTrigger value="postmortem" data-testid="incident-tab-postmortem">
            {t("tabs.postmortem")}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="postmortem">
          <PostmortemPanel
            key={incident.postmortemUpdatedAt ?? "none"}
            org={org}
            incident={incident}
          />
        </TabsContent>
        <TabsContent value="overview" className="space-y-6">
      <div className="grid grid-cols-1 gap-6 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle data-testid="incident-details-title">{t("detail.incidentDetails")}</CardTitle>
            <CardDescription>
              {t("detail.incidentDetailsDescription")}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            {incident.description && (
              <div>
                <div className="text-sm font-medium text-muted-foreground">
                  {t("detail.descriptionLabel")}
                </div>
                <div>{incident.description}</div>
              </div>
            )}
            {incident.source === "declared" && (
              <div data-testid="incident-declared-info">
                <div className="text-sm font-medium text-muted-foreground">
                  {t("detail.sourceLabel")}
                </div>
                <div>
                  {t("detail.declared")}
                  {incident.severity && (
                    <Badge variant="outline" className="ml-2" data-testid="incident-severity-badge">
                      {t(`detail.severity.${incident.severity}`)}
                    </Badge>
                  )}
                </div>
              </div>
            )}
            {incident.source === "declared" && (
              <IncidentCovers org={org} incident={incident} canWrite={canWrite} />
            )}
            {incident.source !== "declared" && incident.checkUid && (
              <div>
                <div className="text-sm font-medium text-muted-foreground">
                  {t("detail.checkLabel")}
                </div>
                <Link
                  to="/orgs/$org/checks/$checkUid"
                  params={{ org, checkUid: incident.checkUid }}
                  search={{
                    graphPeriod: undefined,
                    graphFull: undefined,
                    region: undefined,
                  }}
                  data-testid="incident-check-link"
                  className="text-primary hover:underline inline-flex items-center gap-1"
                >
                  {incident.checkName || incident.checkSlug || incident.checkUid}
                  <ExternalLink className="h-3 w-3" />
                </Link>
              </div>
            )}
            {incident.check?.type && (
              <div>
                <div className="text-sm font-medium text-muted-foreground">
                  {t("detail.checkTypeLabel")}
                </div>
                <div className="capitalize">{incident.check.type}</div>
              </div>
            )}
            <div>
              <div className="text-sm font-medium text-muted-foreground">
                {t("detail.failureCount")}
              </div>
              <div>{incident.failureCount ?? 0}</div>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{t("timeline.title")}</CardTitle>
            <CardDescription>{t("timeline.description")}</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="space-y-3">
              <TimelineItem
                label={t("timeline.started")}
                timestamp={incident.startedAt}
                icon={getEventIcon("incident.created")}
              />
              {incident.acknowledgedAt && (
                <TimelineItem
                  label={t("timeline.acknowledged")}
                  timestamp={incident.acknowledgedAt}
                  icon={getEventIcon("incident.acknowledged")}
                  detail={ackAttribution(incident, t)}
                  detailTestId="incident-timeline-acknowledged-by"
                />
              )}
              {incident.escalatedAt && (
                <TimelineItem
                  label={t("timeline.escalated")}
                  timestamp={incident.escalatedAt}
                  icon={getEventIcon("incident.escalated")}
                />
              )}
              {incident.lastReopenedAt && (
                <TimelineItem
                  label={t("timeline.reopenedRelapse", { count: relapseCount })}
                  timestamp={incident.lastReopenedAt}
                  icon={getEventIcon("incident.reopened")}
                />
              )}
              {/* The check stopped producing results while this incident was
                  open, and came back (spec 2026-09-25-02). The incident stays
                  open through the gap: no data is not a recovery. */}
              {(events?.data ?? [])
                .filter(
                  (e) =>
                    e.eventType === "incident.monitoring_interrupted" ||
                    e.eventType === "incident.monitoring_resumed",
                )
                .slice()
                .sort(
                  (a, b) =>
                    new Date(a.createdAt ?? 0).getTime() -
                    new Date(b.createdAt ?? 0).getTime(),
                )
                .map((e) => (
                  <TimelineItem
                    key={e.uid}
                    label={
                      e.eventType === "incident.monitoring_interrupted" &&
                      typeof e.payload?.since === "string"
                        ? t("timeline.monitoringInterruptedSince", {
                            time: new Date(e.payload.since).toLocaleTimeString(i18n.language, {
                              hour: "2-digit",
                              minute: "2-digit",
                            }),
                          })
                        : e.eventType === "incident.monitoring_interrupted"
                          ? t("timeline.monitoringInterrupted")
                          : t("timeline.monitoringResumed")
                    }
                    timestamp={e.createdAt}
                    icon={getEventIcon(e.eventType)}
                  />
                ))}
              {/* A health check's failing components changed while this
                  incident was open (spec 2026-10-03-05). */}
              {(events?.data ?? [])
                .filter((e) => e.eventType === "incident.components_changed")
                .slice()
                .sort(
                  (a, b) =>
                    new Date(a.createdAt ?? 0).getTime() -
                    new Date(b.createdAt ?? 0).getTime(),
                )
                .map((e) => {
                  const failed = Array.isArray(e.payload?.failed)
                    ? (e.payload.failed as unknown[]).filter(
                        (name): name is string => typeof name === "string",
                      )
                    : [];
                  return (
                    <TimelineItem
                      key={e.uid}
                      label={
                        failed.length > 0
                          ? t("timeline.componentsChanged", { components: failed.join(", ") })
                          : t("timeline.componentsChangedNone")
                      }
                      timestamp={e.createdAt}
                      icon={getEventIcon(e.eventType)}
                    />
                  );
                })}
              {incident.resolvedAt && (
                <TimelineItem
                  label={t("timeline.resolved")}
                  timestamp={incident.resolvedAt}
                  icon={getEventIcon("incident.resolved")}
                  detail={
                    incident.resolutionType === "check_deleted"
                      ? t("timeline.resolvedCheckDeleted")
                      : incident.resolutionType === "check_disabled"
                        ? t("timeline.resolvedCheckDisabled")
                        : undefined
                  }
                  detailTestId="incident-timeline-resolved-reason"
                />
              )}
            </div>
            {incident.startedAt && (
              <div className="pt-4 border-t">
                <div className="text-sm font-medium text-muted-foreground">
                  {t("detail.totalDuration")}
                </div>
                <div className="text-lg font-semibold">
                  <TotalDuration
                    startedAt={incident.startedAt}
                    resolvedAt={incident.resolvedAt}
                  />
                </div>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <FailureDetailsCard org={org} incident={incident} />

      <ProbeResponseCard incident={incident} />

      <IncidentScreenshotCard incident={incident} />
      <IncidentTracerouteCard incident={incident} />

      <StatusUpdatesPanel org={org} incidentUid={incidentUid} />

      <IncidentPublicationsPanel org={org} incidentUid={incidentUid} />

      <CommentsCard org={org} incidentUid={incidentUid} />

      <BlastRadiusCard org={org} incident={incident} />

      {events?.data && (
        <EscalationTimelineCard
          events={events.data.filter(
            (e) =>
              e.eventType === "incident.escalated" ||
              e.eventType === "incident.escalation_failed",
          )}
        />
      )}

      <NotificationsCard org={org} incidentUid={incidentUid} />

      {events?.data &&
        events.data.some((e) => e.eventType !== "incident.comment") && (
          <Card>
            <CardHeader>
              <CardTitle>{t("eventLog.title")}</CardTitle>
              <CardDescription>{t("eventLog.description")}</CardDescription>
            </CardHeader>
            <CardContent>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("eventLog.time")}</TableHead>
                    <TableHead>{t("eventLog.eventType")}</TableHead>
                    <TableHead>{t("eventLog.actor")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {/* Comments render in their own card, not the raw event log. */}
                  {events.data
                    .filter((e) => e.eventType !== "incident.comment")
                    .map((event) => (
                      <TableRow key={event.uid}>
                        <TableCell className="text-sm">
                          {event.createdAt
                            ? new Date(event.createdAt).toLocaleString()
                            : "-"}
                        </TableCell>
                        <TableCell>
                          <EventTypeBadge
                            eventType={event.eventType}
                            t={tEvents}
                          />
                          {event.eventType === "incident.targets_changed" && (
                            <div
                              className="mt-1 text-xs text-muted-foreground"
                              data-testid="incident-targets-changed"
                            >
                              {describeTargetsChange(event, t)}
                            </div>
                          )}
                        </TableCell>
                        <TableCell
                          className="text-sm"
                          data-testid="incident-event-actor"
                        >
                          {getEventActorLabel(event) || "-"}
                        </TableCell>
                      </TableRow>
                    ))}
                </TableBody>
              </Table>
            </CardContent>
          </Card>
        )}

        </TabsContent>
      </Tabs>

      <SnoozeDialog
        open={snoozeOpen}
        onOpenChange={setSnoozeOpen}
        isPending={snoozeIncident.isPending}
        onSubmit={handleSnooze}
      />
    </div>
  );
}

function CausedByBanner({
  org,
  incident,
}: {
  org: string;
  incident: IncidentDetail;
}) {
  const { t } = useTranslation("incidents");
  const { data: parent } = useIncident(org, incident.causedByIncidentUid ?? "");

  if (!incident.causedByIncidentUid) return null;

  const parentName =
    parent?.checkName || parent?.checkSlug || t("rollup.parentLoading");

  if (incident.pagingSuppressed) {
    return (
      <Alert className="border-yellow-500/50 bg-yellow-500/10 text-yellow-900 dark:text-yellow-100">
        <AlertTriangle className="h-4 w-4" />
        <AlertDescription>
          <Trans
            t={t}
            i18nKey="rollup.causedByActive"
            values={{ parent: parentName }}
            components={{
              strong: (
                <Link
                  to="/orgs/$org/incidents/$incidentUid"
                  params={{ org, incidentUid: incident.causedByIncidentUid }}
                  className="font-semibold underline"
                />
              ),
            }}
          />
        </AlertDescription>
      </Alert>
    );
  }

  return (
    <Alert className="border-green-500/50 bg-green-500/10 text-green-900 dark:text-green-100">
      <CheckCircle className="h-4 w-4" />
      <AlertDescription>
        {t("rollup.causedByPast", {
          parent: parentName,
          resolvedAt: parent?.resolvedAt
            ? new Date(parent.resolvedAt).toLocaleString()
            : "",
        })}
      </AlertDescription>
    </Alert>
  );
}

// --- Failure Details Card ---

// isPrimitive reports whether a value can be rendered directly as text
// without a JSON fallback (compact key-value list vs. nested-object dump).
function isPrimitive(value: unknown): value is string | number | boolean {
  return (
    typeof value === "string" ||
    typeof value === "number" ||
    typeof value === "boolean"
  );
}

function FailureSnapshotBlock({
  title,
  snapshot,
}: {
  title: string;
  snapshot: IncidentResultSnapshot;
}) {
  const { t } = useTranslation("incidents");
  const output = snapshot.output ?? {};
  const outputEntries = Object.entries(output).filter(
    ([key]) => key !== "error",
  );
  const errorText = typeof output.error === "string" ? output.error : undefined;

  return (
    <div className="space-y-3 rounded-lg border border-destructive/30 bg-destructive/5 p-4">
      <div className="text-sm font-medium text-muted-foreground">{title}</div>
      {errorText && (
        <div className="break-words font-mono text-sm text-destructive">
          {errorText}
        </div>
      )}
      <div className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-4">
        <div>
          <div className="text-xs text-muted-foreground">
            {t("detail.failureDetails.status")}
          </div>
          <div>
            {snapshot.status
              ? t(`checks:status.${snapshot.status}`, { defaultValue: snapshot.status })
              : "-"}
          </div>
        </div>
        <div>
          <div className="text-xs text-muted-foreground">
            {t("detail.failureDetails.region")}
          </div>
          <div>{snapshot.region || "-"}</div>
        </div>
        <div>
          <div className="text-xs text-muted-foreground">
            {t("detail.failureDetails.duration")}
          </div>
          <div>
            {typeof snapshot.duration === "number"
              ? `${snapshot.duration.toFixed(2)}s`
              : "-"}
          </div>
        </div>
        <div>
          <div className="text-xs text-muted-foreground">
            {t("detail.failureDetails.time")}
          </div>
          <div>
            {snapshot.periodStart
              ? new Date(snapshot.periodStart).toLocaleString()
              : "-"}
          </div>
        </div>
      </div>
      {outputEntries.length > 0 && (
        <div className="space-y-1 border-t pt-3">
          {outputEntries.map(([key, value]) => (
            <div
              key={key}
              className="flex flex-wrap items-baseline gap-2 text-sm"
            >
              <span className="text-muted-foreground">{key}:</span>
              <span className="break-all font-mono">
                {isPrimitive(value) ? String(value) : JSON.stringify(value)}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function CopyCurlButton({ org, checkUid }: { org: string; checkUid: string }) {
  const { t } = useTranslation("incidents");
  // Built from the check endpoint, not incident.check.config: only it returns
  // configPrivateKeys and applies the read-time secret redaction.
  const { data: check } = useCheck(org, checkUid);

  const handleCopy = async () => {
    if (!check) return;
    const config = check.config ?? {};
    const privateKeys = check.configPrivateKeys ?? [];
    try {
      await navigator.clipboard.writeText(buildCurlCommand(config, privateKeys));
      toast.success(
        curlCommandHasPlaceholders(config, privateKeys)
          ? t("detail.failureDetails.copyCurlCopiedPlaceholders")
          : t("detail.failureDetails.copyCurlCopied"),
      );
    } catch {
      toast.error(t("detail.failureDetails.copyCurlFailed"));
    }
  };

  return (
    <Button
      variant="outline"
      size="sm"
      onClick={handleCopy}
      disabled={!check}
      title={t("detail.failureDetails.copyCurlTooltip")}
      data-testid="incident-copy-curl"
    >
      <Terminal className="mr-2 h-4 w-4" />
      {t("detail.failureDetails.copyCurl")}
    </Button>
  );
}

function FailureDetailsCard({
  org,
  incident,
}: {
  org: string;
  incident: IncidentDetail;
}) {
  const { t } = useTranslation("incidents");
  const details = incident.details;
  const firstResult = details?.first_result;

  if (!firstResult) return null;

  return (
    <Card data-testid="failure-details-card">
      <CardHeader className="flex flex-row items-start justify-between gap-2 space-y-0">
        <div className="space-y-1.5">
          <CardTitle>{t("detail.failureDetails.title")}</CardTitle>
          <CardDescription>
            {t("detail.failureDetails.description")}
          </CardDescription>
        </div>
        {incident.check?.type === "http" && incident.checkUid && (
          <CopyCurlButton org={org} checkUid={incident.checkUid} />
        )}
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="text-base font-semibold">
          {details?.failure_reason || t("detail.failureDetails.unknown")}
        </div>
        <FailureSnapshotBlock
          title={t("detail.failureDetails.firstFailure")}
          snapshot={firstResult}
        />
        {details?.last_failure && (
          <FailureSnapshotBlock
            title={t("detail.failureDetails.latestRelapse")}
            snapshot={details.last_failure}
          />
        )}
      </CardContent>
    </Card>
  );
}

// formatCaptureBytes renders a byte count compactly (the capture cap is 16 KB,
// so KB is the largest unit that ever matters).
function formatCaptureBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  return `${(bytes / 1024).toFixed(1)} KB`;
}

// IncidentScreenshotCard renders the browser capture kept for this incident's
// current onset (spec 2026-08-21-01).
//
// It is DELIBERATELY cautious about what it claims. The capture is taken right
// after the check decided the target was unhealthy, not at the failing frame,
// and a page that finished loading half a second later can look perfectly fine.
// Saying so in the caption is the difference between evidence and a red
// herring, so the honesty label is not optional decoration.
function IncidentScreenshotCard({ incident }: { incident: IncidentDetail }) {
  const { t } = useTranslation("incidents");

  const shots: IncidentAttachment[] = (incident.attachments ?? []).filter(
    (a) => a.kind === "screenshot" && a.downloadUrl,
  );

  if (shots.length === 0) return null;

  return (
    <Card data-testid="incident-screenshot-card">
      <CardHeader>
        <CardTitle>{t("detail.screenshot.title")}</CardTitle>
        <CardDescription>{t("detail.screenshot.description")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {shots.map((shot) => (
          <figure key={shot.uid} className="space-y-2">
            <ScreenshotImageLink
              src={shot.downloadUrl}
              alt={t("detail.screenshot.alt")}
              imageTestId="incident-screenshot-image"
            />
            <figcaption
              className="text-xs text-muted-foreground"
              data-testid="incident-screenshot-caption"
            >
              {t("detail.screenshot.caption", {
                capturedAt: shot.capturedAt
                  ? new Date(shot.capturedAt).toLocaleString()
                  : t("detail.screenshot.unknownTime"),
                region: shot.region || t("detail.screenshot.unknownRegion"),
              })}
            </figcaption>
          </figure>
        ))}
      </CardContent>
    </Card>
  );
}

// ProbeResponseCard renders "What the probe saw": the opt-in capture of the
// response that opened (or reopened) this incident.
//
// Deliberately conservative in what it claims: this is what the probe received
// at failure DETECTION, from one region, at one instant — never presented as
// the target's current state. The capture timestamp and probing region sit
// next to the content for exactly that reason.
function ProbeResponseCard({ incident }: { incident: IncidentDetail }) {
  const { t } = useTranslation("incidents");
  const capture: IncidentFailureResponse | undefined =
    incident.details?.failureResponse;

  if (!capture) return null;

  const headerEntries = Object.entries(capture.headers ?? {}).sort(([a], [b]) =>
    a.localeCompare(b),
  );

  return (
    <Card data-testid="probe-response-card">
      <CardHeader>
        <CardTitle>{t("detail.probeResponse.title")}</CardTitle>
        <CardDescription>
          {t("detail.probeResponse.description")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className="rounded-md bg-muted px-2 py-1 font-mono text-sm"
            data-testid="probe-response-status-line"
          >
            {capture.statusLine || capture.statusCode || "-"}
          </span>
          {capture.url && (
            <span className="break-all font-mono text-xs text-muted-foreground">
              {capture.url}
            </span>
          )}
        </div>

        <div
          className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm sm:grid-cols-4"
          data-testid="probe-response-meta"
        >
          <div>
            <div className="text-xs text-muted-foreground">
              {t("detail.probeResponse.capturedAt")}
            </div>
            <div>
              {capture.capturedAt
                ? new Date(capture.capturedAt).toLocaleString()
                : "-"}
            </div>
          </div>
          <div>
            <div className="text-xs text-muted-foreground">
              {t("detail.probeResponse.region")}
            </div>
            <div>{capture.region || "-"}</div>
          </div>
          <div>
            <div className="text-xs text-muted-foreground">
              {t("detail.probeResponse.remoteAddr")}
            </div>
            <div className="break-all font-mono text-xs">
              {capture.remoteAddr || "-"}
            </div>
          </div>
          <div>
            <div className="text-xs text-muted-foreground">
              {t("detail.probeResponse.contentType")}
            </div>
            <div className="break-all text-xs">
              {capture.contentType || "-"}
            </div>
          </div>
        </div>

        {capture.truncated && (
          <Alert data-testid="probe-response-truncated-notice">
            <AlertTriangle className="h-4 w-4" />
            <AlertDescription>
              {t("detail.probeResponse.truncated", {
                shown: formatCaptureBytes(16 * 1024),
                total:
                  typeof capture.contentLength === "number" &&
                  capture.contentLength > 0
                    ? formatCaptureBytes(capture.contentLength)
                    : t("detail.probeResponse.unknownSize"),
              })}
            </AlertDescription>
          </Alert>
        )}

        {capture.binary && (
          <Alert data-testid="probe-response-binary-notice">
            <AlertTriangle className="h-4 w-4" />
            <AlertDescription>
              {t("detail.probeResponse.binary", {
                size:
                  typeof capture.bodyBytes === "number"
                    ? formatCaptureBytes(capture.bodyBytes)
                    : t("detail.probeResponse.unknownSize"),
                hash: capture.bodySha256 ?? "-",
              })}
            </AlertDescription>
          </Alert>
        )}

        {capture.body !== undefined && capture.body !== "" && (
          <CollapsibleCode
            data-testid="probe-response-body"
            label={t("detail.probeResponse.bodyLabel")}
            value={capture.body}
          />
        )}

        {headerEntries.length > 0 && (
          <div className="overflow-x-auto">
            <Table data-testid="probe-response-headers-table">
              <TableHeader>
                <TableRow>
                  <TableHead>{t("detail.probeResponse.headerName")}</TableHead>
                  <TableHead>{t("detail.probeResponse.headerValue")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {headerEntries.map(([name, value]) => (
                  <TableRow key={name}>
                    <TableCell className="whitespace-nowrap font-mono text-xs">
                      {name}
                    </TableCell>
                    <TableCell className="break-all font-mono text-xs">
                      {value}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            <p className="pt-2 text-xs text-muted-foreground">
              {t("detail.probeResponse.redactionNote")}
            </p>
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function BlastRadiusCard({
  org,
  incident,
}: {
  org: string;
  incident: IncidentDetail;
}) {
  const { t } = useTranslation("incidents");
  const { data: children } = useIncidents(org, {
    causedByIncidentUid: incident.uid,
    size: 50,
    with: "check",
    refetchInterval: incident.state === "active" ? 30_000 : undefined,
  });

  const items = children?.data ?? [];
  if (items.length === 0) return null;

  return (
    <Card data-testid="blast-radius-card">
      <CardHeader>
        <CardTitle>
          {t("rollup.blastRadiusTitle", { count: items.length })}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead data-testid="blast-radius-header-check">
                {t("detail.checkLabel")}
              </TableHead>
              <TableHead
                className="whitespace-nowrap"
                data-testid="blast-radius-header-state"
              >
                {t("detail.state")}
              </TableHead>
              <TableHead
                className="hidden whitespace-nowrap sm:table-cell"
                data-testid="blast-radius-header-started"
              >
                {t("detail.startedAt")}
              </TableHead>
              <TableHead
                className="whitespace-nowrap"
                data-testid="blast-radius-header-paging"
              >
                {t("rollup.pagingColumn")}
              </TableHead>
              <TableHead className="whitespace-nowrap px-2">
                <span className="sr-only">{t("rollup.checkLink")}</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((child) => {
              const displayName =
                child.checkName || child.checkSlug || child.checkUid;
              // checkUid alone is NOT "the check still exists" — it is an
              // always-present historical FK on the incident row (backend
              // IncidentResponse.CheckUID is a plain non-omitempty string,
              // never cleared when the check is later hard-deleted). The
              // only signal that hydration (`with=check`) actually found a
              // live check is checkName/checkSlug being populated — the same
              // signal displayName's fallback to the raw UID already relies
              // on. Guarding the check-page link on checkUid alone would
              // link to a check that 404s once it's gone. Bind the narrowed
              // value (not just a boolean) so the Link below gets a `string`,
              // not `string | undefined`.
              const liveCheckUid =
                child.checkUid && (child.checkName || child.checkSlug)
                  ? child.checkUid
                  : undefined;
              return (
                <TableRow key={child.uid} data-testid="blast-radius-row">
                  <TableCell className="max-w-0">
                    {child.uid ? (
                      <Link
                        to="/orgs/$org/incidents/$incidentUid"
                        params={{ org, incidentUid: child.uid }}
                        title={displayName}
                        data-testid="blast-radius-check-link"
                        className="block truncate font-medium text-primary hover:underline"
                      >
                        {displayName}
                      </Link>
                    ) : (
                      <span
                        title={displayName}
                        className="block truncate font-medium"
                      >
                        {displayName}
                      </span>
                    )}
                  </TableCell>
                  <TableCell className="whitespace-nowrap">
                    <Badge
                      variant={
                        child.state === "active" ? "destructive" : "secondary"
                      }
                    >
                      {child.state === "active" ? t("active") : t("resolved")}
                    </Badge>
                  </TableCell>
                  <TableCell className="hidden whitespace-nowrap text-sm sm:table-cell">
                    {child.startedAt ? (
                      <TimeAgo date={child.startedAt} variant="inline" />
                    ) : (
                      "-"
                    )}
                  </TableCell>
                  <TableCell className="whitespace-nowrap">
                    {child.pagingSuppressed && (
                      <Badge variant="outline" data-testid="blast-radius-rolled-up">
                        {t("rollup.rolledUpBadge")}
                      </Badge>
                    )}
                  </TableCell>
                  <TableCell className="whitespace-nowrap px-2 text-right">
                    {liveCheckUid && (
                      <Link
                        to="/orgs/$org/checks/$checkUid"
                        params={{ org, checkUid: liveCheckUid }}
                        search={{
                          graphPeriod: undefined,
                          graphFull: undefined,
                          region: undefined,
                        }}
                        aria-label={t("rollup.checkLink")}
                        data-testid="blast-radius-open-check"
                        className="inline-flex text-muted-foreground hover:text-foreground"
                      >
                        <ExternalLink className="h-3.5 w-3.5" />
                      </Link>
                    )}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
        <p className="mt-3 text-xs text-muted-foreground">
          {t("rollup.blastRadiusFooter")}
        </p>
      </CardContent>
    </Card>
  );
}

// ─── Notifications card ───────────────────────────────────────────────────────

function NotificationsCard({
  org,
  incidentUid,
}: {
  org: string;
  incidentUid: string;
}) {
  const { t } = useTranslation(["common", "incidents"]);
  const { t: tEvents } = useTranslation("events");
  const navigate = useNavigate();
  const { data: rows, isLoading } = useIncidentNotifications(org, incidentUid);

  const hasErrors = rows?.some((r) => r.error);

  const openNotification = (notifUid: string) =>
    navigate({
      to: "/orgs/$org/notifications/$notificationUid",
      params: { org, notificationUid: notifUid },
      search: { from: `incident:${incidentUid}` },
    });

  return (
    <Card data-testid="notifications-card">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {t("incidents:notificationsCard.title")}
          {rows && rows.length > 0 && (
            <Badge variant="outline" className="text-xs">
              {rows.length}
            </Badge>
          )}
        </CardTitle>
        <CardDescription>
          {t("incidents:notificationsCard.description")}
        </CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading && <Skeleton className="h-24 w-full" />}
        {!isLoading && (!rows || rows.length === 0) && (
          <p className="text-sm text-muted-foreground py-4 text-center">
            {t("incidents:notificationsCard.empty")}
          </p>
        )}
        {!isLoading && rows && rows.length > 0 && (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("incidents:notificationsCard.columns.time")}</TableHead>
                <TableHead>{t("incidents:notificationsCard.columns.event")}</TableHead>
                <TableHead>{t("incidents:notificationsCard.columns.status")}</TableHead>
                <TableHead>{t("incidents:notificationsCard.columns.target")}</TableHead>
                <TableHead>{t("incidents:notificationsCard.columns.source")}</TableHead>
                <TableHead>{t("incidents:notificationsCard.columns.channel")}</TableHead>
                {hasErrors && <TableHead>{t("incidents:notificationsCard.columns.error")}</TableHead>}
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow
                  key={row.uid}
                  role="link"
                  tabIndex={0}
                  className="cursor-pointer hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:outline-none"
                  onClick={() => openNotification(row.uid)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      openNotification(row.uid);
                    }
                  }}
                  data-testid="notification-row"
                >
                  <TableCell
                    className="text-sm whitespace-nowrap"
                    title={row.createdAt}
                  >
                    {new Date(row.createdAt).toLocaleString()}
                  </TableCell>
                  <TableCell>
                    <EventTypeBadge eventType={row.eventType} t={tEvents} />
                  </TableCell>
                  <TableCell>
                    <Badge
                      variant={notificationStatusVariant(row.status)}
                      className="text-xs capitalize"
                    >
                      {row.status}
                    </Badge>
                  </TableCell>
                  <TableCell className="text-sm">
                    {row.user ? (
                      <span className="font-medium">
                        {row.user.name || row.user.uid}
                      </span>
                    ) : row.connection ? (
                      <span className="flex items-center gap-1">
                        <span className="capitalize text-muted-foreground text-xs">
                          {row.connection.type}
                        </span>
                        {row.connection.name}
                      </span>
                    ) : (
                      <span className="text-muted-foreground">—</span>
                    )}
                  </TableCell>
                  <TableCell className="text-sm text-muted-foreground">
                    {sourceLabel(t, row.source, row.repeatIndex)}
                  </TableCell>
                  <TableCell className="text-sm">
                    {channelTypeLabel(t, row.channelType)}
                  </TableCell>
                  {hasErrors && (
                    <TableCell
                      className="text-sm text-destructive max-w-[200px] truncate"
                      title={row.error ?? undefined}
                    >
                      {row.error ?? ""}
                    </TableCell>
                  )}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

// ─── Escalation timeline card ─────────────────────────────────────────────────

interface EscalationTimelineCardProps {
  events: Event[];
}

function EscalationTimelineCard({ events }: EscalationTimelineCardProps) {
  const { t } = useTranslation(["escalation"]);

  if (!events || events.length === 0) {
    return null;
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("escalation:timeline.title")}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        {events.map((event) => {
          const failed = event.eventType === "incident.escalation_failed";
          const stepPos = event.payload?.step_position as number | undefined;
          const repeatIdx = event.payload?.repeat_index as number | undefined;
          return (
            <div
              key={event.uid}
              className="flex items-center gap-3 text-sm py-1 border-b last:border-0"
            >
              <span
                className={
                  failed
                    ? "text-red-500 font-medium"
                    : "text-green-600 font-medium"
                }
              >
                {failed
                  ? t("escalation:timeline.failed")
                  : t("escalation:timeline.fired")}
              </span>
              <span className="text-muted-foreground">
                {event.createdAt
                  ? new Date(event.createdAt).toLocaleString()
                  : "-"}
              </span>
              {stepPos !== undefined && <span>{t("escalation:timeline.stepSuffix", { step: stepPos + 1 })}</span>}
              {repeatIdx !== undefined && repeatIdx > 0 && (
                <span>{t("escalation:timeline.cycleSuffix", { cycle: repeatIdx + 1 })}</span>
              )}
              {failed && typeof event.payload?.reason === "string" && (
                <span className="text-red-500">· {event.payload.reason}</span>
              )}
            </div>
          );
        })}
      </CardContent>
    </Card>
  );
}
