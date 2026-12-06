import { useState } from "react";
import { useTranslation } from "react-i18next";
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
import { CheckPicker } from "@/components/shared/check-picker";
import { CheckGroupPicker } from "@/components/shared/check-group-picker";
import {
  buildDeclareBody,
  MAX_DECLARED_DESCRIPTION_LENGTH,
  MAX_DECLARED_TITLE_LENGTH,
  validateDeclareDraft,
  type DeclareDraft,
  type DeclareTargetKind,
} from "@/lib/declare-incident";

export const Route = createFileRoute("/orgs/$org/incidents/new")({
  component: DeclareIncidentPage,
});

/** Declares an internal incident by hand (spec 2026-12-05-04). */
function DeclareIncidentPage() {
  const { t } = useTranslation("incidents");
  const navigate = useNavigate();
  const { org } = Route.useParams();
  const declare = useDeclareIncident(org);

  const [draft, setDraft] = useState<DeclareDraft>({
    title: "",
    severity: "major",
    description: "",
    targetKind: "none",
  });
  const [error, setError] = useState<string | null>(null);

  const update = (patch: Partial<DeclareDraft>) =>
    setDraft((d) => ({ ...d, ...patch }));

  const submit = async () => {
    const invalid = validateDeclareDraft(draft);
    if (invalid) {
      setError(
        t(`declare.${invalid}`, {
          max:
            invalid === "titleTooLong"
              ? MAX_DECLARED_TITLE_LENGTH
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

          <div className="space-y-2">
            <Label htmlFor="declareIncidentTarget">{t("declare.fieldTarget")}</Label>
            <Select
              value={draft.targetKind}
              onValueChange={(v) => update({ targetKind: v as DeclareTargetKind })}
            >
              <SelectTrigger
                id="declareIncidentTarget"
                data-testid="declare-incident-target"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="none">{t("declare.targetNone")}</SelectItem>
                <SelectItem value="check">{t("declare.targetCheck")}</SelectItem>
                <SelectItem value="group">{t("declare.targetGroup")}</SelectItem>
              </SelectContent>
            </Select>
            {draft.targetKind === "check" && (
              <CheckPicker
                org={org}
                value={draft.checkUid}
                onChange={(uid) => update({ checkUid: uid })}
                placeholder={t("declare.pickCheck")}
                triggerTestId="declare-incident-check"
              />
            )}
            {draft.targetKind === "group" && (
              <CheckGroupPicker
                org={org}
                value={draft.groupUid}
                onChange={(uid) => update({ groupUid: uid })}
                placeholder={t("declare.pickGroup")}
                triggerTestId="declare-incident-group"
              />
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
