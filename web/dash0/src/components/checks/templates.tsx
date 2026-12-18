import { Link } from "@tanstack/react-router";
import { Copy, LayoutTemplate, Plus, RefreshCw, Unlink } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import type { Check, TemplateLinkState } from "@/api/hooks";
import { parseTemplateRef, useDetachTemplateLink, useTemplateLinkedChecks } from "@/api/hooks";
import { Alert, AlertDescription } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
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
            data-testid="check-template-create-from"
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
 * link when the reader belongs to the template's organization. A linked
 * check also shows its state and can be detached (spec 2026-12-17-31). */
export function CheckTemplateSourceNote({ org, check }: { org: string; check: Check }) {
  const { t } = useTranslation("checks");
  const { organizations } = useAuth();
  const source = check.templateSource;
  if (!source) return null;

  const parsed = parseTemplateRef(source.ref);
  const readable = !!parsed && organizations.some((membership) => membership.slug === parsed.org);
  const linked = source.kind === "linked";
  const text = t(linked ? "templates.fromTemplateLinked" : "templates.fromTemplate", { ref: source.ref });

  return (
    <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground" data-testid="check-template-source">
      <LayoutTemplate className="h-4 w-4" />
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
        <span>{text}</span>
      )}
      {linked && source.state && <TemplateLinkStateBadge state={source.state} />}
      {linked && check.canEdit !== false && <DetachTemplateButton org={org} check={check} templateRef={source.ref} />}
    </div>
  );
}

/** The state of a linked check: up to date, behind, template deleted. */
export function TemplateLinkStateBadge({ state }: { state: TemplateLinkState }) {
  const { t } = useTranslation("checks");
  const variant = state === "upToDate" ? "success" : state === "behind" ? "outline" : "destructive";

  return (
    <Badge variant={variant} className="text-xs" data-testid={`template-link-state-${state}`}>
      {t(`templates.state.${state}`)}
    </Badge>
  );
}

/** "Detach", with a confirmation that says the check stops following the
 * template. */
function DetachTemplateButton({ org, check, templateRef }: { org: string; check: Check; templateRef: string }) {
  const { t } = useTranslation(["checks", "common"]);
  const detach = useDetachTemplateLink(org);

  const confirm = async () => {
    try {
      await detach.mutateAsync(check.uid);
      toast.success(t("templates.detached"));
    } catch {
      toast.error(t("templates.detachFailed"));
    }
  };

  return (
    <AlertDialog>
      <AlertDialogTrigger asChild>
        <Button variant="link" size="sm" className="h-auto p-0" data-testid="check-template-detach">
          <Unlink className="mr-1 h-3 w-3" />
          {t("templates.detach")}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent data-testid="check-template-detach-dialog">
        <AlertDialogHeader>
          <AlertDialogTitle>{t("templates.detachTitle")}</AlertDialogTitle>
          <AlertDialogDescription>{t("templates.detachDescription", { ref: templateRef })}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel data-testid="check-template-detach-cancel">{t("common:cancel")}</AlertDialogCancel>
          <AlertDialogAction
            onClick={() => void confirm()}
            disabled={detach.isPending}
            data-testid="check-template-detach-confirm"
          >
            {t("templates.detachConfirm")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/** The template page's "Linked checks" section: the count per state, the
 * list, and the way to update them (spec 2026-12-17-31). */
export function TemplateLinkedChecks({ org, check }: { org: string; check: Check }) {
  const { t } = useTranslation("checks");
  const { data, isLoading } = useTemplateLinkedChecks(org, check.uid);

  if (isLoading || !data) return null;

  const behind = data.data.filter((item) => item.state === "behind").length;
  const total = data.data.length + data.hiddenCount;

  return (
    <Card data-testid="template-linked-checks">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <div className="space-y-1">
          <CardTitle className="text-base">{t("templates.linkedTitle")}</CardTitle>
          <p className="text-sm text-muted-foreground" data-testid="template-linked-summary">
            {t("templates.linkedSummary", { count: total, behind })}
          </p>
        </div>
        {total > 0 && check.canEdit !== false && (
          <Button asChild variant={behind > 0 ? "default" : "outline"} data-testid="template-update-linked">
            <Link to="/orgs/$org/checks/$checkUid/update-linked" params={{ org, checkUid: check.uid }} data-testid="template-update-linked">
              <RefreshCw className="mr-2 h-4 w-4" />
              {t("templates.updateLinked")}
            </Link>
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-2">
        {total === 0 && (
          <p className="text-sm text-muted-foreground" data-testid="template-linked-empty">
            {t("templates.linkedNone")}
          </p>
        )}
        {data.data.length > 0 && (
          <ul className="divide-y rounded-md border" data-testid="template-linked-list">
            {data.data.map((item) => (
              <li
                key={item.uid}
                className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
                data-testid={`template-linked-item-${item.slug}`}
              >
                <span className="min-w-0 truncate">
                  <Link
                    to="/orgs/$org/checks/$checkUid"
                    params={{ org: item.organization, checkUid: item.uid }}
                    className="hover:underline"
                    data-testid="template-linked-item-link"
                  >
                    {item.name || item.slug}
                  </Link>
                  {item.organization !== org && (
                    <span className="ml-2 text-muted-foreground" data-testid="template-linked-item-org">
                      {item.organization}
                    </span>
                  )}
                </span>
                <TemplateLinkStateBadge state={item.state} />
              </li>
            ))}
          </ul>
        )}
        {data.hiddenCount > 0 && (
          <p className="text-sm text-muted-foreground" data-testid="template-linked-hidden">
            {t("templates.linkedHidden", { hidden: data.hiddenCount })}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
