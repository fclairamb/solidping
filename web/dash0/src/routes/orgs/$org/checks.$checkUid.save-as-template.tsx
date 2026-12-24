import { useState } from "react";
import { createFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { LayoutTemplate, ShieldOff } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { toast } from "sonner";

import { ApiError } from "@/api/client";
import { useCheck, useSaveAsTemplate } from "@/api/hooks";
import { AllowedHostsTemplateNotice, needsAllowedHostsNotice } from "@/components/checks/allowed-hosts-notice";
import { QueryErrorView } from "@/components/shared/error-views";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";

// Save a check as a template (spec 2026-12-17-30): a page of its own, not a
// modal (the editing rule of AGENTS.md).
export const Route = createFileRoute("/orgs/$org/checks/$checkUid/save-as-template")({
  component: SaveAsTemplatePage,
});

function SaveAsTemplatePage() {
  const { t } = useTranslation(["checks", "common", "nav"]);
  useDocumentTitle(t("templates.saveTitle"));
  const { org, checkUid } = Route.useParams();
  const navigate = useNavigate();
  const { data: check, isLoading, error, refetch } = useCheck(org, checkUid);
  const saveAsTemplate = useSaveAsTemplate(org);
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [description, setDescription] = useState("");
  const [formError, setFormError] = useState<string | null>(null);

  if (isLoading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-8 w-64" />
        <Skeleton className="h-64 rounded-lg" />
      </div>
    );
  }

  if (error) {
    return (
      <QueryErrorView
        error={error}
        org={org}
        resource={t("common:resources.check")}
        backTo="/orgs/$org/checks"
        backLabel={t("common:backToList", { list: t("nav:checks") })}
        onRetry={() => refetch()}
      />
    );
  }

  if (!check) return null;

  const defaultName = t("templates.defaultName", { name: check.name || check.slug || "" });
  const defaultSlug = `${check.slug || check.type}-template`;

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault();
    setFormError(null);
    try {
      const template = await saveAsTemplate.mutateAsync({
        checkUid: check.uid,
        body: {
          ...(name.trim() ? { name: name.trim() } : {}),
          ...(slug.trim() ? { slug: slug.trim() } : {}),
          ...(description.trim() ? { description: description.trim() } : {}),
        },
      });
      toast.success(t("templates.saved"));
      void navigate({
        to: "/orgs/$org/checks/$checkUid",
        params: { org, checkUid: template.uid },
      });
    } catch (err) {
      const message =
        err instanceof ApiError && err.fields?.[0]?.message ? err.fields[0].message : t("templates.saveFailed");
      setFormError(message);
    }
  };

  return (
    <div className="mx-auto max-w-2xl space-y-6">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2" data-testid="save-as-template-title">
            <LayoutTemplate className="h-5 w-5" />
            {t("templates.saveTitle")}
          </CardTitle>
          <CardDescription>{t("templates.saveDescription", { name: check.name || check.slug })}</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="space-y-4" onSubmit={(event) => void handleSubmit(event)} data-testid="save-as-template-form">
            <Alert data-testid="save-as-template-secrets-note">
              <ShieldOff />
              <AlertDescription>{t("templates.secretsNotCopied")}</AlertDescription>
            </Alert>
            {needsAllowedHostsNotice(check) && <AllowedHostsTemplateNotice org={org} check={check} />}
            <div className="space-y-2">
              <Label htmlFor="template-name">{t("templates.name")}</Label>
              <Input
                id="template-name"
                value={name}
                placeholder={defaultName}
                onChange={(event) => setName(event.target.value)}
                data-testid="save-as-template-name"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="template-slug">{t("templates.slug")}</Label>
              <Input
                id="template-slug"
                value={slug}
                placeholder={defaultSlug}
                onChange={(event) => setSlug(event.target.value)}
                data-testid="save-as-template-slug"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="template-description">{t("templates.description")}</Label>
              <Textarea
                id="template-description"
                value={description}
                placeholder={t("templates.descriptionHint")}
                onChange={(event) => setDescription(event.target.value)}
                data-testid="save-as-template-description"
              />
            </div>
            {formError && (
              <p className="text-sm text-destructive" role="alert" data-testid="save-as-template-error">
                {formError}
              </p>
            )}
            <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
              <Button variant="outline" asChild data-testid="save-as-template-cancel">
                <Link
                  to="/orgs/$org/checks/$checkUid"
                  params={{ org, checkUid }}
                  data-testid="save-as-template-cancel"
                >
                  {t("common:cancel")}
                </Link>
              </Button>
              <Button type="submit" disabled={saveAsTemplate.isPending} data-testid="save-as-template-submit">
                {saveAsTemplate.isPending ? t("templates.saving") : t("templates.save")}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
