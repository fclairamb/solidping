import { useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { LayoutTemplate } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import {
  parseTemplateRef,
  useCheckGroups,
  useCheckTemplate,
  useCheckTemplates,
  useCreateCheckFromTemplate,
  useRegions,
  type Check,
} from "@/api/hooks";
import { CheckForm } from "@/components/shared/check-form";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { useAuth } from "@/contexts/AuthContext";
import { toCreateCheckRequest } from "@/lib/check-request";
import { newCheckFromTemplateSearch } from "@/lib/new-check-search";
import { splitReservedLabels, templateInputs, withTemplateSecrets } from "@/lib/check-templates";

// Create a check from a template (spec 2026-12-17-30): the normal new-check
// form, prefilled from the template, with what the reader has to fill marked.

/** The new-check page's "From a template" entry: the templates of every
 * organization the user belongs to. */
export function TemplatePickerCard({ org }: { org: string }) {
  const { t } = useTranslation("checks");
  const { organizations } = useAuth();
  const slugs = organizations.map((membership) => membership.slug);
  const { data: templates, isLoading } = useCheckTemplates(slugs);

  return (
    <Card data-testid="check-template-picker">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-base">
          <LayoutTemplate className="h-4 w-4" />
          {t("templates.fromATemplate")}
        </CardTitle>
        <CardDescription>{t("templates.pickTemplate")}</CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <Skeleton className="h-10" />
        ) : !templates || templates.length === 0 ? (
          <p className="text-sm text-muted-foreground" data-testid="check-template-picker-empty">
            {t("templates.noTemplates")}
          </p>
        ) : (
          <ul className="divide-y rounded-md border">
            {templates.map(({ org: templateOrg, check }) => {
              const ref = `${templateOrg}/${check.slug || check.uid}`;
              return (
                <li key={ref}>
                  <Link
                    to="/orgs/$org/checks/new"
                    params={{ org }}
                    search={newCheckFromTemplateSearch(ref)}
                    className="flex min-w-0 flex-col gap-0.5 px-3 py-2 hover:bg-accent sm:flex-row sm:items-center sm:justify-between"
                    data-testid="check-template-picker-item"
                  >
                    <span className="truncate font-medium">{check.name || check.slug}</span>
                    <code className="truncate text-xs text-muted-foreground">{ref}</code>
                  </Link>
                </li>
              );
            })}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

/** The new-check page in template mode: `/checks/new?template=acme/x`. */
export function CheckFromTemplate({ org, templateRef }: { org: string; templateRef: string }) {
  const { t } = useTranslation("checks");
  const navigate = useNavigate();
  const { data: template, isLoading, error } = useCheckTemplate(templateRef);
  const { data: checkGroups } = useCheckGroups(org);
  const { data: regionsData } = useRegions(org);
  const createFromTemplate = useCreateCheckFromTemplate(org);
  const sameOrg = parseTemplateRef(templateRef)?.org === org;
  const [linked, setLinked] = useState(true);
  const [secrets, setSecrets] = useState<Record<string, string>>({});

  if (isLoading) {
    return <Skeleton className="h-96 rounded-lg" />;
  }

  if (error || !template || !template.template) {
    return (
      <Alert variant="destructive" data-testid="check-from-template-not-found">
        <LayoutTemplate />
        <AlertDescription>{t("templates.templateNotFound", { ref: templateRef })}</AlertDescription>
      </Alert>
    );
  }

  const expectedSecrets = template.template.expectedSecrets ?? [];
  const inputs = templateInputs(template.type, template.config);
  const initialData: Partial<Check> = {
    type: template.type,
    period: template.period,
    description: template.description,
    config: template.config,
    regions: sameOrg ? template.regions : undefined,
    checkGroupUid: sameOrg ? template.checkGroupUid : undefined,
    labels: splitReservedLabels(template.labels).editable,
  };

  return (
    <div className="space-y-6">
      <Card data-testid="check-from-template-inputs">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <LayoutTemplate className="h-4 w-4" />
            {t("templates.creatingFrom", { ref: templateRef })}
          </CardTitle>
          {template.description && <CardDescription>{template.description}</CardDescription>}
        </CardHeader>
        <CardContent className="space-y-4">
          {expectedSecrets.map((path) => (
            <div className="space-y-1" key={path}>
              <Label htmlFor={`template-secret-${path}`}>
                {path} <span className="text-destructive">*</span>
              </Label>
              <PasswordInput
                id={`template-secret-${path}`}
                value={secrets[path] ?? ""}
                required
                onChange={(event) => setSecrets((prev) => ({ ...prev, [path]: event.target.value }))}
                data-testid="check-from-template-secret"
              />
              <p className="text-xs text-muted-foreground">{t("templates.fillSecret")}</p>
            </div>
          ))}
          {(inputs.target || inputs.env.length > 0) && (
            <ul className="list-disc space-y-1 pl-5 text-sm text-muted-foreground" data-testid="check-from-template-fields">
              {inputs.target && <li>{t("templates.fillTarget", { field: inputs.target })}</li>}
              {inputs.env.length > 0 && <li>{t("templates.fillEnv", { names: inputs.env.join(", ") })}</li>}
            </ul>
          )}
          {sameOrg && (
            <label className="flex items-start gap-3 text-sm" htmlFor="check-from-template-linked">
              <Switch
                id="check-from-template-linked"
                checked={linked}
                onCheckedChange={setLinked}
                data-testid="check-from-template-linked"
              />
              <span>
                <span className="font-medium">{t("templates.keepInSync")}</span>
                <span className="block text-xs text-muted-foreground">{t("templates.keepInSyncHint")}</span>
              </span>
            </label>
          )}
        </CardContent>
      </Card>
      <CheckForm
        org={org}
        mode="create"
        lockType
        initialData={initialData as Check}
        checkGroups={checkGroups}
        availableRegions={regionsData?.regions}
        defaultRegions={regionsData?.defaultRegions}
        isPending={createFromTemplate.isPending}
        onCancel={() => navigate({ to: "/orgs/$org/checks", params: { org } })}
        onSubmit={async (data) => {
          const missing = expectedSecrets.filter((path) => !secrets[path]);
          if (missing.length > 0) {
            throw new Error(t("templates.secretRequired", { names: missing.join(", ") }));
          }
          const request = toCreateCheckRequest(data);
          const check = await createFromTemplate.mutateAsync({
            ...request,
            config: withTemplateSecrets(request.config, secrets),
            template: templateRef,
            ...(sameOrg ? { linked } : {}),
          });
          toast.success(t("toast.created"));
          void navigate({
            to: "/orgs/$org/checks/$checkUid",
            params: { org, checkUid: check.uid },
          });
        }}
      />
    </div>
  );
}
