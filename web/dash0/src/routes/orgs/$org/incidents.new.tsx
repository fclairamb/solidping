import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { ArrowLeft, Loader2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError } from "@/api/client";
import { useDeclareIncident } from "@/api/hooks";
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
import { TargetPickers } from "@/components/incidents/target-pickers";
import { TargetChip } from "@/components/incidents/target-chip";
import {
  buildDeclareBody,
  MAX_DECLARED_DESCRIPTION_LENGTH,
  MAX_DECLARED_TITLE_LENGTH,
  MAX_INCIDENT_TARGETS,
  validateDeclareDraft,
  type DeclareDraft,
} from "@/lib/declare-incident";

export const Route = createFileRoute("/orgs/$org/incidents/new")({
  component: DeclareIncidentPage,
});

/** Declares an internal incident by hand (spec 2026-12-05-04). */
function DeclareIncidentPage() {
  const { t } = useTranslation("incidents");
  useDocumentTitle(t("declare.title"));
  const navigate = useNavigate();
  const { org } = Route.useParams();
  const declare = useDeclareIncident(org);

  const [draft, setDraft] = useState<DeclareDraft>({
    title: "",
    severity: "major",
    description: "",
    checkUids: [],
    groupUids: [],
  });
  // Display names of the picked targets, by uid.
  const [labels, setLabels] = useState<Record<string, string>>({});
  const total = draft.checkUids.length + draft.groupUids.length;
  const [error, setError] = useState<string | null>(null);

  const update = (patch: Partial<DeclareDraft>) =>
    setDraft((d) => ({ ...d, ...patch }));

  const addTarget = (kind: "check" | "group", uid: string, name: string) => {
    setLabels((l) => ({ ...l, [uid]: name }));
    const key = kind === "check" ? "checkUids" : "groupUids";
    setDraft((d) => (d[key].includes(uid) ? d : { ...d, [key]: [...d[key], uid] }));
  };

  const removeTarget = (kind: "check" | "group", uid: string) => {
    const key = kind === "check" ? "checkUids" : "groupUids";
    setDraft((d) => ({ ...d, [key]: d[key].filter((u) => u !== uid) }));
  };

  const submit = async () => {
    const invalid = validateDeclareDraft(draft);
    if (invalid) {
      setError(
        t(`declare.${invalid}`, {
          max:
            invalid === "titleTooLong"
              ? MAX_DECLARED_TITLE_LENGTH
              : invalid === "tooManyTargets"
                ? MAX_INCIDENT_TARGETS
                : MAX_DECLARED_DESCRIPTION_LENGTH,
        }),
      );
      return;
    }
    setError(null);
    try {
      const created = await declare.mutateAsync(buildDeclareBody(draft));
      toast.success(t("declare.success"));
      await navigate({
        to: "/orgs/$org/incidents/$incidentUid",
        params: { org, incidentUid: created.uid ?? "" },
      });
    } catch (e) {
      setError(
        e instanceof ApiError ? e.detail || e.message : t("declare.failed"),
      );
    }
  };

  return (
    <div className="space-y-6 max-w-2xl">
      <div className="flex items-center gap-4">
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={t("common:back")}
          onClick={() =>
            navigate({
              to: "/orgs/$org/incidents",
              params: { org },
              search: {
                state: "all" as const,
                showSuppressed: undefined,
                checkUid: undefined,
                kind: undefined,
              },
            })
          }
          data-testid="declare-incident-back"
        >
          <ArrowLeft className="h-4 w-4" />
        </Button>
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">
          {t("declare.title")}
        </h1>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{t("declare.title")}</CardTitle>
          <CardDescription>{t("declare.description")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="declareIncidentTitle">{t("declare.fieldTitle")}</Label>
            <Input
              id="declareIncidentTitle"
              value={draft.title}
              onChange={(e) => update({ title: e.target.value })}
              data-testid="declare-incident-title"
            />
          </div>

          <div className="space-y-2">
            <Label htmlFor="declareIncidentSeverity">
              {t("declare.fieldSeverity")}
            </Label>
            <Select
              value={draft.severity}
              onValueChange={(v) => update({ severity: v as DeclareDraft["severity"] })}
            >
              <SelectTrigger
                id="declareIncidentSeverity"
                data-testid="declare-incident-severity"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="critical">{t("declare.severityCritical")}</SelectItem>
                <SelectItem value="major">{t("declare.severityMajor")}</SelectItem>
                <SelectItem value="minor">{t("declare.severityMinor")}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-2">
            <Label htmlFor="declareIncidentDescription">
              {t("declare.fieldDescription")}
            </Label>
            <Textarea
              id="declareIncidentDescription"
              rows={4}
              value={draft.description}
              onChange={(e) => update({ description: e.target.value })}
              data-testid="declare-incident-description"
            />
          </div>

          <div className="space-y-2" data-testid="declare-incident-targets">
            <Label>{t("declare.fieldTarget")}</Label>
            <TargetPickers
              org={org}
              excludeCheckUids={new Set(draft.checkUids)}
              excludeGroupUids={new Set(draft.groupUids)}
              onAddCheck={(uid, name) => addTarget("check", uid, name)}
              onAddGroup={(uid, name) => addTarget("group", uid, name)}
              testIdPrefix="declare-incident"
            />
            {total === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t("declare.targetNone")}
              </p>
            ) : (
              <ul className="flex flex-wrap gap-2" data-testid="declare-incident-target-list">
                {draft.checkUids.map((uid) => (
                  <TargetChip
                    key={`c-${uid}`}
                    label={labels[uid] ?? uid}
                    onRemove={() => removeTarget("check", uid)}
                    testId="declare-incident-target-chip"
                  />
                ))}
                {draft.groupUids.map((uid) => (
                  <TargetChip
                    key={`g-${uid}`}
                    label={labels[uid] ?? uid}
                    onRemove={() => removeTarget("group", uid)}
                    testId="declare-incident-target-chip"
                  />
                ))}
              </ul>
            )}
          </div>

          {error && (
            <p
              className="text-sm text-destructive"
              role="alert"
              data-testid="declare-incident-error"
            >
              {error}
            </p>
          )}

          <Button
            type="button"
            disabled={declare.isPending}
            data-testid="declare-incident-submit"
            onClick={submit}
          >
            {declare.isPending && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            {t("declare.button")}
          </Button>
        </CardContent>
      </Card>
    </div>
  );
}
