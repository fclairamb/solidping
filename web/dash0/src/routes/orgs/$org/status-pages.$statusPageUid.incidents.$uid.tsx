import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { ArrowLeft, Loader2, Send } from "lucide-react";
import { toast } from "sonner";
import {
  useIncidentPublication,
  useStatusPage,
  useUpdateIncidentPublication,
  useAppendPublicationUpdate,
  useIncident,
  useCheck,
  useResolveIncident,
  type PublicationSeverity,
} from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { QueryErrorView } from "@/components/shared/error-views";
import {
  publicationSeverityLabel,
  publicationStateLabel,
} from "@/lib/publication-labels";
import { TranslationsEditor } from "@/components/shared/translations-editor";
import {
  ComponentChangesList,
  ComponentImpactsEditor,
  ImpactBadge,
} from "@/components/incidents/publication-components";
import {
  draftChanges,
  usePageComponents,
  type ImpactDraft,
} from "@/lib/publication-impacts";
import {
  cleanTranslations,
  localizeGenerated,
  type Translations,
} from "@/lib/localized-text";

export const Route = createFileRoute(
  "/orgs/$org/status-pages/$statusPageUid/incidents/$uid",
)({
  component: PublicationEditorPage,
});

// Mirrors the panel on the incident page: one list feeds the picker, and the
// same helper labels both it and the badge, so the two can never disagree.
const SEVERITIES: PublicationSeverity[] = ["minor", "major", "critical"];

const UPDATE_KINDS = [
  "investigating",
  "identified",
  "monitoring",
  "resolved",
  "maintenance",
  "info",
] as const;

function stateBadgeVariant(state: string) {
  if (state === "resolved") return "success" as const;
  if (state === "monitoring") return "default" as const;
  return "warning" as const;
}

/**
 * The publication editor. It lives on its own route rather than in a modal,
 * per repo convention — and because posting a public incident update deserves
 * a page you can re-read, not a dialog you dismiss by clicking outside it.
 */
function PublicationEditorPage() {
  const { t } = useTranslation("incidents");
  const navigate = useNavigate();
  const { org, statusPageUid, uid } = Route.useParams();
  const {
    data: publication,
    isLoading,
    error,
    refetch,
  } = useIncidentPublication(org, statusPageUid, uid);
  useDocumentTitle(publication?.title ?? uid.slice(0, 8));
  const updatePublication = useUpdateIncidentPublication(
    org,
    statusPageUid,
    uid,
  );
  const appendUpdate = useAppendPublicationUpdate(org, statusPageUid, uid);

  const [title, setTitle] = useState<string | null>(null);
  const [severity, setSeverity] = useState<string | null>(null);
  // null = untouched: the stored map is shown and nothing changes on save.
  const [translationsDraft, setTranslationsDraft] = useState<Translations | null>(null);
  const { data: statusPage } = useStatusPage(org, statusPageUid);
  const [updateKind, setUpdateKind] = useState<string>("investigating");
  const [updateBody, setUpdateBody] = useState("");
  // null = untouched: the stored components are shown.
  const [componentsDraft, setComponentsDraft] = useState<ImpactDraft | null>(
    null,
  );
  const [updateImpacts, setUpdateImpacts] = useState<ImpactDraft>({});
  const pageComponents = usePageComponents(org, statusPageUid);
  // The linked internal incident: resolving the publication offers to resolve
  // it too, but never does it on its own.
  const { data: linkedIncident } = useIncident(
    org,
    publication?.incidentUid ?? "",
  );
  const { data: linkedCheck } = useCheck(org, linkedIncident?.checkUid ?? "");
  const resolveIncident = useResolveIncident(org);
  // null = untouched: on when the check is up again, off while it still fails.
  const [alsoResolveIncident, setAlsoResolveIncident] = useState<
    boolean | null
  >(null);
  const checkIsUp = linkedCheck?.lastResult?.status === "up";
  const offerResolveIncident =
    updateKind === "resolved" && linkedIncident?.state === "active";
  const alsoResolveIncidentChecked = alsoResolveIncident ?? checkIsUp;

  if (isLoading) {
    return (
      <div className="space-y-4 max-w-2xl">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-48 w-full" />
      </div>
    );
  }

  if (error) {
    return (
      <QueryErrorView
        error={error}
        org={org}
        resource={t("common:resources.incidentPublication")}
        onRetry={() => void refetch()}
      />
    );
  }

  if (!publication) return null;

  const effectiveTitle = title ?? publication.title;
  const effectiveTranslations = translationsDraft ?? publication.translations ?? {};
  const effectiveSeverity = severity ?? publication.severity ?? "none";
  const currentImpacts: ImpactDraft = Object.fromEntries(
    (publication.components ?? []).map((c) => [c.resourceUid, c.impact]),
  );
  const effectiveComponents = componentsDraft ?? currentImpacts;
  const componentChanges = draftChanges(
    currentImpacts,
    effectiveComponents,
    true,
  );
  const updateChanges = draftChanges(currentImpacts, updateImpacts, false);
  const componentName = (resourceUid: string) =>
    pageComponents.find((c) => c.uid === resourceUid)?.name ?? resourceUid;
  const liveStatus = (resourceUid: string) =>
    pageComponents.find((c) => c.uid === resourceUid)?.liveStatus;

  const backToPage = () =>
    navigate({
      to: "/orgs/$org/status-pages/$statusPageUid",
      params: { org, statusPageUid },
    });

  return (
    <div className="space-y-6 max-w-2xl">
      <div className="flex items-center gap-4">
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={t("common:back")}
          onClick={backToPage}
        >
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <div className="min-w-0">
          <h1 className="text-xl font-semibold tracking-tight sm:text-2xl break-words">
            {localizeGenerated(t, publication.titleI18n, publication.title, {
              translations: publication.translations,
              field: "title",
            })}
          </h1>
          <div className="mt-1 flex flex-wrap items-center gap-2">
            <Badge
              variant={stateBadgeVariant(publication.state)}
              data-testid="publication-state-badge"
            >
              {publicationStateLabel(t, publication.state)}
            </Badge>
            {publication.autoCreated && (
              <Badge variant="secondary">
                {t("publications.autoPublished")}
              </Badge>
            )}
            {publication.humanTouched && (
              <Badge variant="outline">{t("publications.edited")}</Badge>
            )}
          </div>
        </div>
      </div>

      {publication.autoCreated && !publication.humanTouched && (
        <Alert>
          <AlertTitle>{t("publications.autopilotTitle")}</AlertTitle>
          <AlertDescription>
            {t("publications.autopilotDescription")}
          </AlertDescription>
        </Alert>
      )}

      <Card>
        <CardHeader>
          <CardTitle>{t("publications.publicDetails")}</CardTitle>
          <CardDescription>
            {t("publications.publicDetailsDescription")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="publicationTitle">{t("statusUpdates:form.title")}</Label>
            <Input
              id="publicationTitle"
              value={effectiveTitle}
              onChange={(e) => setTitle(e.target.value)}
              data-testid="publication-title-input"
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="publicationSeverity">{t("publications.severity")}</Label>
            <Select
              value={effectiveSeverity}
              onValueChange={(v) => setSeverity(v)}
            >
              <SelectTrigger
                id="publicationSeverity"
                data-testid="publication-severity-select"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="none">{t("publications.noBadge")}</SelectItem>
                {SEVERITIES.map((value) => (
                  <SelectItem key={value} value={value}>
                    {publicationSeverityLabel(t, value)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <TranslationsEditor
            value={effectiveTranslations}
            onChange={setTranslationsDraft}
            withBody={false}
            pageLanguage={statusPage?.language}
          />

          <Button
            type="button"
            disabled={updatePublication.isPending}
            data-testid="publication-save"
            onClick={async () => {
              await updatePublication.mutateAsync({
                title: effectiveTitle,
                // The whole map is replaced; {} clears it. Left out when the
                // editor was not touched.
                ...(translationsDraft
                  ? { translations: cleanTranslations(translationsDraft) }
                  : {}),
                severity:
                  effectiveSeverity === "none"
                    ? ""
                    : (effectiveSeverity as PublicationSeverity),
              });
              toast.success(t("publications.updated"));
              setTitle(null);
              setSeverity(null);
              setTranslationsDraft(null);
            }}
          >
            {updatePublication.isPending && (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            )}
            {t("statusUpdates:form.saveChanges")}
          </Button>
        </CardContent>
      </Card>

      <Card data-testid="publication-components-card">
        <CardHeader>
          <CardTitle>{t("publications.affectedComponents")}</CardTitle>
          <CardDescription>
            {t("publications.affectedComponentsDescription")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {(publication.components ?? []).length > 0 && (
            <ul className="space-y-1" data-testid="publication-components">
              {(publication.components ?? []).map((component) => (
                <li
                  key={component.resourceUid}
                  className="flex flex-wrap items-center gap-2 text-sm"
                  data-testid="publication-component"
                  data-resource-uid={component.resourceUid}
                  data-impact={component.impact}
                >
                  <span className="font-medium">{component.name}</span>
                  <ImpactBadge impact={component.impact} />
                  {liveStatus(component.resourceUid) && (
                    <span
                      className="text-xs text-muted-foreground"
                      data-testid="publication-component-live"
                    >
                      {t("publications.liveStatus", {
                        status: liveStatus(component.resourceUid),
                      })}
                    </span>
                  )}
                  <span
                    className="text-xs text-muted-foreground"
                    data-testid="publication-component-set-by"
                  >
                    ·{" "}
                    {component.setBy
                      ? t("publications.setBy", { name: component.setBy })
                      : component.setByKind === "api_token"
                        ? t("publications.setByApiToken")
                        : t("publications.setByAutomation")}
                  </span>
                </li>
              ))}
            </ul>
          )}
          <ComponentImpactsEditor
            components={pageComponents}
            value={effectiveComponents}
            onChange={setComponentsDraft}
            testIdPrefix="publication-component"
          />
          <Button
            type="button"
            disabled={
              updatePublication.isPending || componentChanges.length === 0
            }
            data-testid="publication-components-save"
            onClick={async () => {
              await updatePublication.mutateAsync({
                components: componentChanges,
              });
              toast.success(t("publications.updated"));
              setComponentsDraft(null);
            }}
          >
            {t("publications.saveComponents")}
          </Button>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t("publications.postUpdate")}</CardTitle>
          <CardDescription>
            {t("publications.postUpdateDescription")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="updateKind">{t("statusUpdates:form.kind")}</Label>
            <Select value={updateKind} onValueChange={setUpdateKind}>
              <SelectTrigger
                id="updateKind"
                data-testid="publication-update-kind"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {UPDATE_KINDS.map((kind) => (
                  <SelectItem key={kind} value={kind}>
                    {publicationStateLabel(t, kind)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-2">
            <Label htmlFor="updateBody">{t("publications.updateBody")}</Label>
            <Textarea
              id="updateBody"
              rows={5}
              value={updateBody}
              onChange={(e) => setUpdateBody(e.target.value)}
              placeholder={t("publications.updateBodyPlaceholder")}
              data-testid="publication-update-body"
            />
          </div>

          <div className="space-y-2">
            <Label>{t("publications.updateImpacts")}</Label>
            <ComponentImpactsEditor
              components={pageComponents}
              value={updateImpacts}
              onChange={setUpdateImpacts}
              current={currentImpacts}
              testIdPrefix="publication-update-component"
            />
          </div>

          {updateChanges.length > 0 && (
            <div
              className="rounded-md border border-dashed border-border p-3"
              data-testid="publication-update-preview"
            >
              <p className="text-xs font-medium text-muted-foreground">
                {t("publications.updatePreview")}
              </p>
              <ComponentChangesList
                testId="publication-update-preview-changes"
                changes={updateChanges.map((change) => ({
                  resourceUid: change.resourceUid,
                  name: componentName(change.resourceUid),
                  from: currentImpacts[change.resourceUid] ?? "operational",
                  to: change.impact,
                }))}
              />
            </div>
          )}

          {offerResolveIncident && (
            <div
              className="space-y-1 rounded-md border border-border p-3"
              data-testid="publication-also-resolve-incident"
            >
              <div className="flex items-center gap-2">
                <Checkbox
                  id="alsoResolveIncident"
                  checked={alsoResolveIncidentChecked}
                  onCheckedChange={(value) =>
                    setAlsoResolveIncident(value === true)
                  }
                  data-testid="publication-also-resolve-incident-checkbox"
                />
                <Label htmlFor="alsoResolveIncident">
                  {t("communicate.alsoResolveIncident", {
                    number: linkedIncident?.number ?? "",
                  })}
                </Label>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("communicate.resolve.keepsDown")}
              </p>
            </div>
          )}

          <Button
            type="button"
            disabled={
              appendUpdate.isPending ||
              (!updateBody.trim() && updateChanges.length === 0)
            }
            data-testid="publication-update-submit"
            onClick={async () => {
              await appendUpdate.mutateAsync({
                kind: updateKind,
                bodyMarkdown: updateBody,
                ...(updateChanges.length > 0
                  ? { components: updateChanges }
                  : {}),
              });
              toast.success(t("publications.updatePosted"));
              if (offerResolveIncident && alsoResolveIncidentChecked) {
                try {
                  await resolveIncident.mutateAsync({
                    uid: linkedIncident!.uid ?? "",
                  });
                  toast.success(t("actions.resolved"));
                } catch {
                  toast.error(t("communicate.resolveIncidentFailed"));
                }
              }
              setUpdateBody("");
              setUpdateImpacts({});
            }}
          >
            {appendUpdate.isPending ? (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            ) : (
              <Send className="mr-2 h-4 w-4" />
            )}
            {t("publications.postUpdateSubmit")}
          </Button>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t("publications.timeline")}</CardTitle>
          <CardDescription>
            {publication.affectedResources &&
            publication.affectedResources.length > 0
              ? t("publications.affected", {
                  resources: publication.affectedResources.join(", "),
                })
              : t("publications.noAffected")}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {(publication.updates ?? []).length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t("publications.noUpdates")}
            </p>
          ) : (
            <ul className="space-y-4" data-testid="publication-timeline">
              {(publication.updates ?? []).map((update) => (
                <li key={update.uid} className="border-l-2 border-border pl-4">
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge variant={stateBadgeVariant(update.kind)}>
                      {publicationStateLabel(t, update.kind)}
                    </Badge>
                    <time
                      dateTime={update.publishedAt}
                      className="text-xs text-muted-foreground"
                    >
                      {new Date(update.publishedAt).toLocaleString()}
                    </time>
                    {!update.authorUid && (
                      <span className="text-xs text-muted-foreground">
                        · {t("publications.automated")}
                      </span>
                    )}
                  </div>
                  <p className="mt-1 text-sm whitespace-pre-wrap break-words">
                    {localizeGenerated(t, update.bodyI18n, update.bodyMarkdown, {
                      translations: update.translations,
                      field: "body",
                    })}
                  </p>
                  <ComponentChangesList
                    changes={update.componentChanges ?? []}
                    testId="publication-timeline-changes"
                  />
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
