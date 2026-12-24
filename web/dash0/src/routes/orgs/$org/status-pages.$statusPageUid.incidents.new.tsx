import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { ArrowLeft, Loader2 } from "lucide-react";
import { toast } from "sonner";
import {
  useCreateIncidentPublication,
  type PublicationSeverity,
} from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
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
import { publicationSeverityLabel } from "@/lib/publication-labels";
import { ComponentImpactsEditor } from "@/components/incidents/publication-components";
import {
  draftChanges,
  usePageComponents,
  type ImpactDraft,
} from "@/lib/publication-impacts";

export const Route = createFileRoute(
  "/orgs/$org/status-pages/$statusPageUid/incidents/new",
)({
  component: NewPublicationPage,
});

const SEVERITIES: PublicationSeverity[] = ["minor", "major", "critical"];

/**
 * Declares a hand-written incident on a status page (spec 2026-12-03-03): a
 * title, an optional first message, and the affected components with their
 * impact. It needs no internal incident.
 */
function NewPublicationPage() {
  const { t } = useTranslation("incidents");
  useDocumentTitle(t("publications.declareIncident"));
  const navigate = useNavigate();
  const { org, statusPageUid } = Route.useParams();
  const createPublication = useCreateIncidentPublication(org, statusPageUid);
  const pageComponents = usePageComponents(org, statusPageUid);

  const [title, setTitle] = useState("");
  const [severity, setSeverity] = useState("none");
  const [body, setBody] = useState("");
  const [impacts, setImpacts] = useState<ImpactDraft>({});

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
          data-testid="new-publication-back"
        >
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">
          {t("publications.declareIncident")}
        </h1>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{t("publications.publicDetails")}</CardTitle>
          <CardDescription>
            {t("publications.publicDetailsDescription")}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="newPublicationTitle">
              {t("statusUpdates:form.title")}
            </Label>
            <Input
              id="newPublicationTitle"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              data-testid="new-publication-title"
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="newPublicationSeverity">
              {t("publications.severity")}
            </Label>
            <Select value={severity} onValueChange={setSeverity}>
              <SelectTrigger
                id="newPublicationSeverity"
                data-testid="new-publication-severity"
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

          <div className="space-y-2">
            <Label htmlFor="newPublicationBody">
              {t("publications.updateBody")}
            </Label>
            <Textarea
              id="newPublicationBody"
              rows={4}
              value={body}
              onChange={(e) => setBody(e.target.value)}
              placeholder={t("publications.updateBodyPlaceholder")}
              data-testid="new-publication-body"
            />
          </div>

          <div className="space-y-2">
            <Label>{t("publications.affectedComponents")}</Label>
            <ComponentImpactsEditor
              components={pageComponents}
              value={impacts}
              onChange={setImpacts}
              testIdPrefix="new-publication-component"
            />
          </div>

          <Button
            type="button"
            disabled={createPublication.isPending || !title.trim()}
            data-testid="new-publication-submit"
            onClick={async () => {
              const created = await createPublication.mutateAsync({
                title: title.trim(),
                ...(severity !== "none"
                  ? { severity: severity as PublicationSeverity }
                  : {}),
                ...(body.trim() ? { bodyMarkdown: body } : {}),
                components: draftChanges({}, impacts, false),
              });
              toast.success(t("publications.published"));
              await navigate({
                to: "/orgs/$org/status-pages/$statusPageUid/incidents/$uid",
                params: { org, statusPageUid, uid: created.uid },
              });
            }}
          >
            {createPublication.isPending && (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            )}
            {t("publications.publish")}
          </Button>
        </CardContent>
      </Card>
    </div>
  );
}
