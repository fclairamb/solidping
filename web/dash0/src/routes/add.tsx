import { useState } from "react";
import { createFileRoute, Link, Navigate } from "@tanstack/react-router";
import { ExternalLink, LayoutTemplate } from "lucide-react";
import { useTranslation } from "react-i18next";

import { useSharedTemplate } from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Logo } from "@/components/ui/logo";
import { Skeleton } from "@/components/ui/skeleton";
import { useAuth } from "@/contexts/AuthContext";
import {
  normalizeInstanceAddress,
  ownInstanceTarget,
  parseTemplateLinkValue,
  rememberedInstance,
  rememberInstance,
  sharedTemplateDocumentURL,
  type TemplateLinkValue,
} from "@/lib/template-share";

/**
 * The share link of a check template (spec 2026-12-17-32), org-less like
 * /monitor. `?template=<org>/<slug>` (a template of this instance) offers
 * "Add to this instance" or "Add to my own SolidPing"; `?template=<https URL>`
 * (a template somewhere else) goes straight to the add flow. Nothing here
 * creates a check.
 */
export const Route = createFileRoute("/add")({
  validateSearch: (search: Record<string, unknown>): { template?: string } => ({
    template: typeof search.template === "string" ? search.template : undefined,
  }),
  component: AddTemplatePage,
});

function AddTemplatePage() {
  const { t } = useTranslation("checks");
  const { template } = Route.useSearch();
  const value = parseTemplateLinkValue(template);

  if (value?.kind === "url") {
    // A template of another instance: login, the organization, then the
    // review form, through the /monitor flow.
    return <Navigate to="/monitor" search={{ template: value.url } as never} replace />;
  }

  return (
    <div className="min-h-screen bg-background bg-page-glow p-4 sm:p-8 flex flex-col items-center">
      <div className="w-full max-w-2xl space-y-6">
        <div className="flex items-center justify-center gap-3">
          <Logo size={40} />
          <span className="text-xl font-semibold tracking-tight">SolidPing</span>
        </div>
        {value ? (
          <SharedTemplateCard value={value} />
        ) : (
          <Alert variant="destructive" data-testid="add-template-invalid">
            <LayoutTemplate />
            <AlertDescription>{t("templates.share.notATemplateLink")}</AlertDescription>
          </Alert>
        )}
      </div>
    </div>
  );
}

function SharedTemplateCard({ value }: { value: Extract<TemplateLinkValue, { kind: "ref" }> }) {
  const { t } = useTranslation("checks");
  const { user } = useAuth();
  const { data, isLoading, error } = useSharedTemplate(value);
  const ref = `${value.org}/${value.slug}`;

  if (isLoading) {
    return <Skeleton className="h-64 rounded-lg" />;
  }

  const check = data?.checks?.[0];
  if (error || !data || !check) {
    return (
      <Alert variant="destructive" data-testid="add-template-not-found">
        <LayoutTemplate />
        <AlertDescription>{t("templates.share.notShared", { ref })}</AlertDescription>
      </Alert>
    );
  }

  const name = data.template?.name || check.name || ref;
  const description = data.template?.description || check.description;

  return (
    <Card data-testid="add-template-card">
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2 text-lg" data-testid="add-template-name">
          <LayoutTemplate className="h-5 w-5" />
          {name}
          <Badge variant="secondary" data-testid="add-template-type">
            {check.type}
          </Badge>
        </CardTitle>
        {description && (
          <CardDescription data-testid="add-template-description">{description}</CardDescription>
        )}
        <code className="text-xs text-muted-foreground">{ref}</code>
      </CardHeader>
      <CardContent className="grid gap-4 md:grid-cols-2">
        <div className="space-y-3 rounded-md border p-4" data-testid="add-template-this-instance">
          <h2 className="font-medium">{t("templates.share.addHere")}</h2>
          <p className="text-sm text-muted-foreground">{t("templates.share.addHereHint")}</p>
          {user?.isDemo ? (
            <p className="text-sm text-muted-foreground" data-testid="add-template-demo">
              {t("templates.share.demoCannotAdd")}
            </p>
          ) : (
            <Button asChild className="w-full" data-testid="add-template-here">
              <Link to="/monitor" search={{ template: ref } as never} data-testid="add-template-here-link">
                {t("templates.share.addHereButton")}
              </Link>
            </Button>
          )}
        </div>
        <OwnInstanceForm org={value.org} slug={value.slug} />
      </CardContent>
    </Card>
  );
}

/** "Add to my own SolidPing": the Home Assistant model. The link everyone
 * shares points here; the reader's own instance fetches the document. */
function OwnInstanceForm({ org, slug }: { org: string; slug: string }) {
  const { t } = useTranslation("checks");
  const [address, setAddress] = useState(rememberedInstance);
  const normalized = normalizeInstanceAddress(address);
  const target = normalized
    ? ownInstanceTarget(normalized.base, sharedTemplateDocumentURL(window.location.origin, org, slug))
    : undefined;

  return (
    <form
      className="space-y-3 rounded-md border p-4"
      data-testid="add-template-own-instance"
      onSubmit={(event) => {
        event.preventDefault();
        if (!target) return;
        rememberInstance(address.trim());
        window.location.assign(target);
      }}
    >
      <h2 className="font-medium">{t("templates.share.addElsewhere")}</h2>
      <div className="space-y-1">
        <Label htmlFor="add-template-instance">{t("templates.share.instanceAddress")}</Label>
        <Input
          id="add-template-instance"
          type="url"
          placeholder="https://solidping.example.com"
          value={address}
          onChange={(event) => setAddress(event.target.value)}
          data-testid="add-template-instance-input"
        />
        {address.trim() !== "" && !normalized && (
          <p className="text-xs text-destructive" data-testid="add-template-instance-error">
            {t("templates.share.instanceAddressInvalid")}
          </p>
        )}
        {normalized && (
          <p className="text-xs text-muted-foreground" data-testid="add-template-instance-host">
            {t("templates.share.aboutToOpen", { host: normalized.host })}
          </p>
        )}
      </div>
      <Button type="submit" variant="outline" className="w-full" disabled={!target} data-testid="add-template-continue">
        <ExternalLink className="mr-2 h-4 w-4" />
        {t("templates.share.continue")}
      </Button>
    </form>
  );
}
