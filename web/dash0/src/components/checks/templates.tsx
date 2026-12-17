import { Link } from "@tanstack/react-router";
import { Copy, LayoutTemplate, Plus } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import type { Check } from "@/api/hooks";
import { parseTemplateRef } from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useAuth } from "@/contexts/AuthContext";
import { newCheckFromTemplateSearch } from "@/lib/new-check-search";

// Check templates in the dashboard (spec 2026-12-17-30).

/** The address of a template: `<org>/<slug>`. */
export function templateAddress(org: string, check: Check): string {
  return `${org}/${check.slug || check.uid}`;
}

/** The "Template" badge of a template row, shown at every width. */
export function TemplateBadge({ className }: { className?: string }) {
  const { t } = useTranslation("checks");

  return (
    <Badge variant="secondary" className={`text-xs ${className ?? ""}`} data-testid="check-template-badge">
      <LayoutTemplate className="mr-1 h-3 w-3" />
      {t("templates.badge")}
    </Badge>
  );
}

/** The checks list's link to its templates, or back to the checks. */
export function ChecksTemplatesLink({ active, onToggle }: { active: boolean; onToggle: () => void }) {
  const { t } = useTranslation("checks");

  if (active) {
    return (
      <Alert data-testid="checks-templates-notice">
        <LayoutTemplate />
        <AlertDescription className="flex flex-wrap items-center gap-2">
          <span>{t("templates.listNotice")}</span>
          <Button variant="link" className="h-auto p-0" onClick={onToggle} data-testid="checks-templates-show-checks">
            {t("templates.showChecks")}
          </Button>
        </AlertDescription>
      </Alert>
    );
  }

  return (
    <div className="flex justify-end">
      <Button variant="link" className="h-auto p-0 text-sm" onClick={onToggle} data-testid="checks-templates-link">
        <LayoutTemplate className="mr-1 h-4 w-4" />
        {t("templates.listLink")}
      </Button>
    </div>
  );
}

/** The template page's panel: what a template is, its address, and the
 * action that creates a check from it. */
export function CheckTemplatePanel({ org, check }: { org: string; check: Check }) {
  const { t } = useTranslation("checks");
  const address = templateAddress(org, check);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(address);
      toast.success(t("templates.copied"));
    } catch {
      toast.error(t("templates.copyFailed"));
    }
  };

  return (
    <Card data-testid="check-template-panel">
      <CardContent className="flex flex-col gap-4 pt-6 md:flex-row md:items-center md:justify-between">
        <div className="min-w-0 space-y-2">
          <p className="text-sm text-muted-foreground">{t("templates.neverRuns")}</p>
          <div className="flex min-w-0 items-center gap-2">
            <span className="text-sm text-muted-foreground">{t("templates.address")}</span>
            <code className="min-w-0 truncate rounded bg-muted px-2 py-0.5 text-sm" data-testid="check-template-address">
              {address}
            </code>
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 shrink-0"
              aria-label={t("templates.copyAddress")}
              onClick={() => void copy()}
              data-testid="check-template-copy-address"
            >
              <Copy className="h-4 w-4" />
            </Button>
          </div>
          {check.template?.expectedSecrets && check.template.expectedSecrets.length > 0 && (
            <p className="text-sm text-muted-foreground" data-testid="check-template-expected-secrets">
              {t("templates.expectedSecrets", { secrets: check.template.expectedSecrets.join(", ") })}
            </p>
          )}
        </div>
        <Button asChild className="shrink-0" data-testid="check-template-create-from">
          <Link
            to="/orgs/$org/checks/new"
            params={{ org }}
            search={newCheckFromTemplateSearch(address)}
            data-testid="check-template-create-from-link"
          >
            <Plus className="mr-2 h-4 w-4" />
            {t("templates.createFrom")}
          </Link>
        </Button>
      </CardContent>
    </Card>
  );
}

/** "From template acme/keycloak-login" on a check made from a template, a
 * link when the reader belongs to the template's organization. */
export function CheckTemplateSourceNote({ check }: { check: Check }) {
  const { t } = useTranslation("checks");
  const { organizations } = useAuth();
  const source = check.templateSource;
  if (!source) return null;

  const parsed = parseTemplateRef(source.ref);
  const readable = !!parsed && organizations.some((membership) => membership.slug === parsed.org);
  const text = t(source.kind === "linked" ? "templates.fromTemplateLinked" : "templates.fromTemplate", {
    ref: source.ref,
  });

  return (
    <p className="text-sm text-muted-foreground" data-testid="check-template-source">
      <LayoutTemplate className="mr-1 inline h-4 w-4 align-text-bottom" />
      {readable && parsed ? (
        <Link
          to="/orgs/$org/checks/$checkUid"
          params={{ org: parsed.org, checkUid: parsed.slug }}
          className="hover:underline"
          data-testid="check-template-source-link"
        >
          {text}
        </Link>
      ) : (
        text
      )}
    </p>
  );
}
