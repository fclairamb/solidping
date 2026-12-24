import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { BookOpen, Loader2, Megaphone } from "lucide-react";
import { toast } from "sonner";
import {
  useAppendPublicationUpdate,
  useCheck,
  useIncidentPublicationsForIncident,
  useStatusPages,
  useStatusUpdates,
  type IncidentDetail,
  type IncidentPublication,
} from "@/api/hooks";
import { IncidentPublicationsPanel } from "@/components/incidents/incident-publications-panel";
import { ResolvePublicationButton } from "@/components/incidents/resolve-publication-button";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import {
  checkLiveState,
  incidentLiveState,
  nextAction,
} from "@/lib/incident-communication";
import { publicationStateLabel } from "@/lib/publication-labels";
import { STATUS_BASE } from "@/lib/base-path";
import { liveCheckUid } from "@/lib/incident-check";

/** What the public page does when the page has no value (status0's default). */
export const DEFAULT_PUBLIC_REFRESH_SECONDS = 30;

const UPDATE_KINDS = ["investigating", "identified", "monitoring", "resolved"] as const;

function checkVariant(state: string) {
  if (state === "up") return "success" as const;
  if (state === "unknown") return "secondary" as const;
  return "destructive" as const;
}

function incidentVariant(state: string) {
  if (state === "resolved") return "success" as const;
  if (state === "active") return "destructive" as const;
  return "warning" as const;
}

function publicationVariant(state: string) {
  if (state === "resolved") return "success" as const;
  if (state === "monitoring") return "default" as const;
  return "warning" as const;
}

function PostUpdateDialog({
  org,
  publication,
  pageName,
  onClose,
}: {
  org: string;
  publication: IncidentPublication;
  pageName: string;
  onClose: () => void;
}) {
  const { t } = useTranslation("incidents");
  const append = useAppendPublicationUpdate(
    org,
    publication.statusPageUid,
    publication.uid,
  );
  const [kind, setKind] = useState<string>(
    publication.state === "resolved" ? "investigating" : publication.state,
  );
  const [body, setBody] = useState("");

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg" data-testid="communicate-dialog">
        <DialogHeader>
          <DialogTitle>{t("communicate.dialog.title")}</DialogTitle>
          <DialogDescription>
            {t("communicate.dialog.description", { page: pageName })}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="communicateKind">{t("communicate.dialog.kind")}</Label>
            <Select value={kind} onValueChange={setKind}>
              <SelectTrigger id="communicateKind" data-testid="communicate-kind">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {UPDATE_KINDS.map((value) => (
                  <SelectItem key={value} value={value}>
                    {publicationStateLabel(t, value)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-2">
            <Label htmlFor="communicateBody">{t("communicate.dialog.body")}</Label>
            <Textarea
              id="communicateBody"
              rows={5}
              value={body}
              onChange={(e) => setBody(e.target.value)}
              placeholder={t("publications.updateBodyPlaceholder")}
              data-testid="communicate-body"
            />
          </div>
        </div>
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={onClose}
            data-testid="communicate-cancel"
          >
            {t("publications.cancel")}
          </Button>
          <Button
            type="button"
            disabled={append.isPending || !body.trim()}
            data-testid="communicate-submit"
            onClick={async () => {
              try {
                await append.mutateAsync({ kind, bodyMarkdown: body });
                toast.success(t("publications.updatePosted"));
                onClose();
              } catch {
                toast.error(t("communicate.dialog.failed"));
              }
            }}
          >
            {append.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            {t("communicate.dialog.submit")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/**
 * The "Communicate" block of the incident page: the three states that are
 * easy to confuse (the check, the incident, the status-page publication), the
 * one next thing worth doing, and the single place to post an update.
 */
export function IncidentCommunicateBlock({
  org,
  incidentUid,
  incident,
}: {
  org: string;
  incidentUid: string;
  incident: IncidentDetail;
}) {
  const { t } = useTranslation("incidents");
  const { data: publications } = useIncidentPublicationsForIncident(
    org,
    incidentUid,
  );
  const { data: statusPages } = useStatusPages(org);
  const { data: check } = useCheck(org, liveCheckUid(incident) ?? "");
  const { data: updates } = useStatusUpdates(org, {
    incident: incidentUid,
    limit: 50,
  });
  const [pickedUid, setPickedUid] = useState<string>("");
  const [dialogOpen, setDialogOpen] = useState(false);

  const pubs = publications ?? [];
  const pageOf = (uid: string) => (statusPages ?? []).find((p) => p.uid === uid);

  let checkState = checkLiveState(check?.lastResult?.status);
  if (checkState === "up" && incident.kind === "degraded") checkState = "degraded";
  const incidentState = incidentLiveState(incident);
  const action = nextAction(
    checkState,
    incidentState,
    pubs.map((p) => p.state),
  );

  // The thread an update goes to: the picked one, else the first still open.
  const target =
    pubs.find((p) => p.uid === pickedUid) ??
    pubs.find((p) => p.state !== "resolved") ??
    pubs[0];
  const standalone = (updates ?? []).filter((u) => !u.incidentPublicationUid);

  const refreshLine = (statusPageUid: string) => {
    const seconds =
      pageOf(statusPageUid)?.refreshIntervalSeconds ?? DEFAULT_PUBLIC_REFRESH_SECONDS;
    return seconds > 0
      ? t("communicate.refreshEvery", { seconds })
      : t("communicate.refreshOff");
  };

  return (
    <div className="space-y-6" data-testid="incident-communicate">
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Megaphone className="h-4 w-4 text-muted-foreground" />
              <CardTitle>{t("communicate.title")}</CardTitle>
            </div>
            <a
              href="https://docs.solidping.io/features/incidents#communicate"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:underline"
              data-testid="communicate-docs-link"
            >
              <BookOpen className="h-3.5 w-3.5" />
              {t("communicate.docsLink")}
            </a>
          </div>
          <CardDescription>{t("communicate.description")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid gap-3 md:grid-cols-3">
            <div
              className="space-y-1 rounded-md border border-border p-3"
              data-testid="communicate-check"
            >
              <p className="text-xs font-medium text-muted-foreground">
                {t("communicate.check.label")}
              </p>
              <Badge
                variant={checkVariant(checkState)}
                data-testid="communicate-check-badge"
                data-state={checkState}
              >
                {t(`communicate.check.${checkState}`)}
              </Badge>
              <p className="text-xs text-muted-foreground">
                {t("communicate.check.hint")}
              </p>
            </div>
            <div
              className="space-y-1 rounded-md border border-border p-3"
              data-testid="communicate-incident"
            >
              <p className="text-xs font-medium text-muted-foreground">
                {t("communicate.incident.label")}
              </p>
              <Badge
                variant={incidentVariant(incidentState)}
                data-testid="communicate-incident-badge"
                data-state={incidentState}
              >
                {t(`communicate.incident.${incidentState}`)}
              </Badge>
              <p className="text-xs text-muted-foreground">
                {t("communicate.incident.hint")}
              </p>
            </div>
            <div
              className="space-y-1 rounded-md border border-border p-3"
              data-testid="communicate-status-page"
            >
              <p className="text-xs font-medium text-muted-foreground">
                {t("communicate.page.label")}
              </p>
              {pubs.length === 0 ? (
                <Badge
                  variant="secondary"
                  data-testid="communicate-page-badge"
                  data-state="not_published"
                >
                  {t("communicate.page.notPublished")}
                </Badge>
              ) : (
                <ul className="space-y-1">
                  {pubs.map((publication) => {
                    const page = pageOf(publication.statusPageUid);
                    return (
                      <li
                        key={publication.uid}
                        className="space-y-0.5"
                        data-testid="communicate-publication"
                      >
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge
                            variant={publicationVariant(publication.state)}
                            data-testid="communicate-page-badge"
                            data-state={publication.state}
                          >
                            {publicationStateLabel(t, publication.state)}
                          </Badge>
                          {page && (
                            <a
                              href={`${STATUS_BASE}/${org}/${page.slug}`}
                              target="_blank"
                              rel="noreferrer"
                              className="text-xs hover:underline"
                              data-testid="communicate-page-link"
                            >
                              {page.name}
                            </a>
                          )}
                        </div>
                        <p
                          className="text-xs text-muted-foreground"
                          data-testid="communicate-refresh-note"
                        >
                          {refreshLine(publication.statusPageUid)}
                        </p>
                      </li>
                    );
                  })}
                </ul>
              )}
              <p className="text-xs text-muted-foreground">
                {t("communicate.page.hint")}
              </p>
            </div>
          </div>

          <p
            className="rounded-md bg-muted p-3 text-sm"
            data-testid="communicate-next-action"
            data-action={action}
          >
            {t(`communicate.next.${action}`)}
          </p>

          <div className="flex flex-wrap items-center gap-2">
            {pubs.length > 1 && (
              <Select
                value={target?.uid ?? ""}
                onValueChange={setPickedUid}
              >
                <SelectTrigger
                  className="w-56"
                  data-testid="communicate-page-select"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {pubs.map((publication) => (
                    <SelectItem key={publication.uid} value={publication.uid}>
                      {pageOf(publication.statusPageUid)?.name ??
                        publication.statusPageUid}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            {target?.stale && (
              <ResolvePublicationButton
                org={org}
                publication={target}
                pageName={
                  pageOf(target.statusPageUid)?.name ?? target.statusPageUid
                }
              />
            )}
            <Button
              type="button"
              variant={target?.stale ? "outline" : "default"}
              disabled={!target}
              onClick={() => setDialogOpen(true)}
              data-testid="communicate-post-update"
            >
              {t("communicate.postUpdate")}
            </Button>
            {target && (
              <Link
                to="/orgs/$org/status-pages/$statusPageUid/incidents/$uid"
                params={{
                  org,
                  statusPageUid: target.statusPageUid,
                  uid: target.uid,
                }}
                className="text-sm text-muted-foreground hover:underline"
                data-testid="communicate-open-publication"
              >
                {t("communicate.openPublication")}
              </Link>
            )}
            {!target && (
              <span className="text-xs text-muted-foreground">
                {t("communicate.publishFirst")}
              </span>
            )}
          </div>
          {target?.stale && (
            <p className="text-xs text-muted-foreground">
              {t("communicate.resolveOnPage.hint")}
            </p>
          )}
        </CardContent>
      </Card>

      <IncidentPublicationsPanel org={org} incidentUid={incidentUid} />

      {standalone.length > 0 && (
        <Card data-testid="communicate-standalone">
          <CardHeader>
            <CardTitle>{t("communicate.standalone.title")}</CardTitle>
            <CardDescription>
              {t("communicate.standalone.description")}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <ul className="space-y-2">
              {standalone.map((update) => (
                <li
                  key={update.uid}
                  className="flex items-center justify-between gap-2 text-sm"
                  data-testid="communicate-standalone-item"
                >
                  <span className="min-w-0 truncate">{update.title}</span>
                  <Link
                    to="/orgs/$org/status-updates/$updateUid/edit"
                    params={{ org, updateUid: update.uid }}
                    className="shrink-0 text-xs hover:underline"
                    data-testid="communicate-standalone-edit"
                  >
                    {t("communicate.standalone.edit")}
                  </Link>
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
      )}

      {dialogOpen && target && (
        <PostUpdateDialog
          org={org}
          publication={target}
          pageName={pageOf(target.statusPageUid)?.name ?? ""}
          onClose={() => setDialogOpen(false)}
        />
      )}
    </div>
  );
}
