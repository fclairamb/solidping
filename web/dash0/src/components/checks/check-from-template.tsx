import { useCallback, useMemo, useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { Link2, LayoutTemplate, ShieldAlert, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import {
  parseTemplateRef,
  useResolvedTemplate,
  useCheckGroups,
  useCheckTemplate,
  useCheckTemplates,
  useCreateCheckFromTemplate,
  useRegions,
  type Check,
} from "@/api/hooks";
import { CheckForm } from "@/components/shared/check-form";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Card, CardContent, CardDescription, CardHeader } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { PasswordInput } from "@/components/ui/password-input";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { useAuth } from "@/contexts/AuthContext";
import { allowedHostsOf, envOf, resolveAllowedHosts } from "@/lib/allowed-hosts";
import { toCreateCheckRequest } from "@/lib/check-request";
import { newCheckFromTemplateSearch } from "@/lib/new-check-search";
import { splitReservedLabels, templateInputs, withTemplateSecrets } from "@/lib/check-templates";
import {
  configSecretPath,
  parseTemplateLinkValue,
  templateDocumentCheck,
  templateOrigin,
} from "@/lib/template-share";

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
        <h2 className="flex items-center gap-2 text-base font-semibold leading-none tracking-tight">
          <LayoutTemplate className="h-4 w-4" />
          {t("templates.fromATemplate")}
        </h2>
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

/** The new-check page in template mode: `/checks/new?template=acme/x`, or a
 * template URL (spec 2026-12-17-32). A template of an organization the user
 * belongs to is read there; any other is resolved by the server, reviewed,
 * and copied. */
export function CheckFromTemplate({ org, templateRef }: { org: string; templateRef: string }) {
  const { t } = useTranslation("checks");
  const { organizations } = useAuth();
  const value = parseTemplateLinkValue(templateRef);

  if (!value) {
    return (
      <Alert variant="destructive" data-testid="check-from-template-invalid">
        <LayoutTemplate />
        <AlertDescription>{t("templates.share.notATemplateLink")}</AlertDescription>
      </Alert>
    );
  }

  if (value.kind === "ref" && organizations.some((membership) => membership.slug === value.org)) {
    return <CheckFromMemberTemplate org={org} templateRef={templateRef} />;
  }

  return <CheckFromResolvedTemplate org={org} source={templateRef} />;
}

/** A template of an organization the user belongs to (spec 2026-12-17-30). */
function CheckFromMemberTemplate({ org, templateRef }: { org: string; templateRef: string }) {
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
          <h2 className="flex items-center gap-2 text-base font-semibold leading-none tracking-tight">
            <LayoutTemplate className="h-4 w-4" />
            {t("templates.creatingFrom", { ref: templateRef })}
          </h2>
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

/** The new-check page's "From a URL" entry (spec 2026-12-17-32): the address
 * of a template document, or the document itself pasted. */
export function TemplateFromURLCard({ org, onPasted }: { org: string; onPasted: (document: string) => void }) {
  const { t } = useTranslation("checks");
  const navigate = useNavigate();
  const [address, setAddress] = useState("");
  const [pasted, setPasted] = useState("");
  const value = parseTemplateLinkValue(address.trim());

  return (
    <Card data-testid="check-template-from-url">
      <CardHeader>
        <h2 className="flex items-center gap-2 text-base font-semibold leading-none tracking-tight">
          <Link2 className="h-4 w-4" />
          {t("templates.share.fromURL")}
        </h2>
        <CardDescription>{t("templates.share.fromURLHint")}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <form
          className="flex flex-col gap-2 sm:flex-row"
          data-testid="check-template-url-form"
          onSubmit={(event) => {
            event.preventDefault();
            if (!value) return;
            void navigate({
              to: "/orgs/$org/checks/new",
              params: { org },
              search: newCheckFromTemplateSearch(address.trim()),
            });
          }}
        >
          <Input
            type="url"
            placeholder="https://solidping.io/api/v1/orgs/acme/check-templates/keycloak-login"
            value={address}
            onChange={(event) => setAddress(event.target.value)}
            aria-label={t("templates.share.fromURL")}
            data-testid="check-template-url-input"
          />
          <Button type="submit" disabled={!value} data-testid="check-template-url-submit">
            {t("templates.share.open")}
          </Button>
        </form>
        <div className="space-y-2">
          <Label htmlFor="check-template-paste">{t("templates.share.pasteLabel")}</Label>
          <Textarea
            id="check-template-paste"
            rows={4}
            className="font-mono text-xs"
            value={pasted}
            onChange={(event) => setPasted(event.target.value)}
            data-testid="check-template-paste"
          />
          <Button
            variant="outline"
            disabled={pasted.trim() === ""}
            onClick={() => onPasted(pasted)}
            data-testid="check-template-paste-submit"
          >
            {t("templates.share.open")}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

/**
 * A template resolved by the server: another organization's template shared
 * by link, a URL, or a pasted document. The review step comes first: where
 * it comes from, that it is copied once, and for a JavaScript check the
 * script itself. Nothing is created before the form is saved.
 */
export function CheckFromResolvedTemplate({
  org,
  source,
  document,
  onCancel,
}: {
  org: string;
  source?: string;
  document?: string;
  onCancel?: () => void;
}) {
  const { t } = useTranslation("checks");
  const navigate = useNavigate();
  const body = useMemo(
    () => (document !== undefined ? { document } : source ? { source } : undefined),
    [document, source],
  );
  const { data: resolved, isLoading, error } = useResolvedTemplate(org, body);
  const { data: checkGroups } = useCheckGroups(org);
  const { data: regionsData } = useRegions(org);
  const createFromTemplate = useCreateCheckFromTemplate(org);
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const [acknowledged, setAcknowledged] = useState(false);
  // The env the reader is typing in the form below: the allowed hosts are
  // shown resolved against it (spec 2026-12-17-33).
  const [typedConfig, setTypedConfig] = useState<Record<string, unknown> | undefined>(undefined);
  const onConfigChange = useCallback((config: Record<string, unknown>) => setTypedConfig(config), []);

  if (isLoading) {
    return <Skeleton className="h-96 rounded-lg" />;
  }

  const check = templateDocumentCheck(resolved?.document);
  if (error || !resolved || !check) {
    return (
      <Alert variant="destructive" data-testid="check-from-template-not-found">
        <LayoutTemplate />
        <AlertDescription>
          {error instanceof Error && error.message
            ? t("templates.share.cannotRead", { error: error.message })
            : t("templates.templateNotFound", { ref: source ?? "" })}
        </AlertDescription>
      </Alert>
    );
  }

  const expectedSecrets = (resolved.template.expectedSecrets ?? []).map(configSecretPath);
  const inputs = templateInputs(check.type, check.config);
  const isURL = !!source && source.includes("://");
  const origin = document !== undefined ? t("templates.share.pastedDocument") : templateOrigin(resolved.template.ref || source);
  const script = check.type === "js" && typeof check.config.script === "string" ? check.config.script : undefined;
  const allowedHosts = script !== undefined ? allowedHostsOf(check.config) : [];
  const resolvedHosts = resolveAllowedHosts(allowedHosts, envOf(typedConfig ?? check.config));
  // A script that declares the hosts it may contact cannot send the secrets
  // elsewhere: the checkbox is for one that does not.
  const needsAck = script !== undefined && expectedSecrets.length > 0 && allowedHosts.length === 0;
  const initialData: Partial<Check> = {
    type: check.type as Check["type"],
    name: check.name,
    period: check.period,
    description: check.description,
    config: check.config,
  };

  return (
    <div className="space-y-6">
      <Card data-testid="check-from-template-review">
        <CardHeader>
          <h2 className="flex items-center gap-2 text-base font-semibold leading-none tracking-tight">
            <LayoutTemplate className="h-4 w-4" />
            {t("templates.share.reviewTitle", { name: resolved.template.name || check.name || origin })}
          </h2>
          <CardDescription data-testid="check-from-template-origin">
            {t("templates.share.comesFrom", { origin })}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <p className="text-sm" data-testid="check-from-template-copied-once">
            {t("templates.share.copiedOnce")}
          </p>
          {resolved.template.description && (
            <p className="text-sm text-muted-foreground">{resolved.template.description}</p>
          )}
          {script !== undefined && (
            <div className="space-y-1">
              <Label>{t("templates.share.script")}</Label>
              <pre
                className="max-h-96 overflow-auto rounded-md border bg-muted p-3 text-xs"
                data-testid="check-from-template-script"
              >
                {script}
              </pre>
            </div>
          )}
          {allowedHosts.length > 0 && (
            <Alert data-testid="check-from-template-allowed-hosts">
              <ShieldCheck />
              <AlertDescription className="space-y-1">
                <span className="block">
                  {resolvedHosts.hosts.length > 0
                    ? t("templates.share.allowedHostsOnly", { hosts: resolvedHosts.hosts.join(", ") })
                    : t("templates.share.allowedHostsNone")}
                </span>
                {resolvedHosts.unresolved.length > 0 && (
                  <span className="block text-muted-foreground" data-testid="check-from-template-allowed-hosts-unresolved">
                    {t("templates.share.allowedHostsFill", { entries: resolvedHosts.unresolved.join(", ") })}
                  </span>
                )}
              </AlertDescription>
            </Alert>
          )}
          {needsAck && (
            <Alert variant="destructive" data-testid="check-from-template-secrets-warning">
              <ShieldAlert />
              <AlertDescription className="space-y-2">
                <span className="block">{t("templates.share.secretsWarning", { names: expectedSecrets.join(", ") })}</span>
                <span className="block" data-testid="check-from-template-no-allowed-hosts">
                  {t("templates.share.noAllowedHosts")}
                </span>
                <label className="flex items-center gap-2" htmlFor="check-from-template-ack">
                  <Checkbox
                    id="check-from-template-ack"
                    checked={acknowledged}
                    onCheckedChange={(checked) => setAcknowledged(checked === true)}
                    data-testid="check-from-template-ack"
                  />
                  <span>{t("templates.share.secretsAck")}</span>
                </label>
              </AlertDescription>
            </Alert>
          )}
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
        onConfigChange={onConfigChange}
        onCancel={onCancel ?? (() => navigate({ to: "/orgs/$org/checks", params: { org } }))}
        onSubmit={async (data) => {
          if (needsAck && !acknowledged) {
            throw new Error(t("templates.share.secretsAckRequired"));
          }
          const missing = expectedSecrets.filter((path) => !secrets[path]);
          if (missing.length > 0) {
            throw new Error(t("templates.secretRequired", { names: missing.join(", ") }));
          }
          const request = toCreateCheckRequest(data);
          const fromDocument = isURL || document !== undefined;
          const check = await createFromTemplate.mutateAsync({
            ...request,
            config: withTemplateSecrets(request.config, secrets),
            template: isURL ? source! : document !== undefined ? "" : source!,
            ...(fromDocument ? { document: resolved.document, hash: resolved.template.hash } : {}),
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
