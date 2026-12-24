import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { useQuery } from "@tanstack/react-query";
import { Copy, Download, LayoutTemplate, Plus, RefreshCw, Share2, Unlink } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import type { Check, TemplateLinkState, TemplateVisibility } from "@/api/hooks";
import {
  downloadTemplateDocument,
  parseTemplateRef,
  resolveTemplate,
  useDetachTemplateLink,
  useSetTemplateVisibility,
  useTemplateLinkedChecks,
} from "@/api/hooks";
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
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { useAuth } from "@/contexts/AuthContext";
import { DASH_BASE } from "@/lib/base-path";
import { newCheckFromTemplateSearch } from "@/lib/new-check-search";
import { templateShareLink, templateShareSnippets, templateSourceAddress } from "@/lib/template-share";
import { copyText } from "@/lib/clipboard";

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
      await copyText(address);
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
      {!linked && <CheckTheTemplate org={org} source={source.ref} hash={source.hash} />}
    </div>
  );
}

type FreshnessState = "unchanged" | "changed" | "unreachable";

/** "Check the template" on a copy (spec 2026-12-17-32): reads the source
 * again and compares hashes. No poll, no resync. */
function CheckTheTemplate({ org, source, hash }: { org: string; source: string; hash?: string }) {
  const { t } = useTranslation("checks");
  const address = templateSourceAddress(source);
  const [state, setState] = useState<FreshnessState>();
  const [pending, setPending] = useState(false);
  if (!address || !hash) return null;

  const run = async () => {
    setPending(true);
    try {
      const resolved = await resolveTemplate(org, { source: address });
      setState(resolved.template.hash === hash ? "unchanged" : "changed");
    } catch {
      setState("unreachable");
    } finally {
      setPending(false);
    }
  };

  return (
    <span className="flex flex-wrap items-center gap-2">
      <Button
        variant="ghost"
        size="sm"
        className="h-7 px-2"
        disabled={pending}
        onClick={() => void run()}
        data-testid="check-template-freshness"
      >
        <RefreshCw className="mr-1 h-3.5 w-3.5" />
        {t("templates.share.checkTemplate")}
      </Button>
      {state && (
        <span data-testid="check-template-freshness-result" data-state={state}>
          {t(`templates.share.freshness.${state}`)}
        </span>
      )}
      {state === "changed" && (
        <Link
          to="/orgs/$org/checks/new"
          params={{ org }}
          search={newCheckFromTemplateSearch(address)}
          className="underline"
          data-testid="check-template-add-again"
        >
          {t("templates.share.addAgain")}
        </Link>
      )}
    </span>
  );
}

const VISIBILITIES: TemplateVisibility[] = ["private", "link", "listed"];

/**
 * The template page's sharing (spec 2026-12-17-32): who can read it, exactly
 * what becomes readable before it is shared, the share link and its README
 * snippets, and the download of the template as a file.
 */
export function TemplateSharePanel({ org, check }: { org: string; check: Check }) {
  const { t } = useTranslation("checks");
  const { user } = useAuth();
  const current = (check.template?.visibility ?? "private") as TemplateVisibility;
  const [choice, setChoice] = useState<TemplateVisibility>(current);
  const setVisibility = useSetTemplateVisibility(org);
  const shared = current === "link" || current === "listed";
  const sharing = choice !== "private" && choice !== current;
  const preview = useQuery({
    queryKey: ["templateDocument", org, check.uid, check.updatedAt],
    queryFn: () => downloadTemplateDocument(org, check.uid),
    enabled: sharing,
  });
  const ref = templateAddress(org, check);
  const link = templateShareLink(window.location.origin, DASH_BASE, ref);
  const snippets = templateShareSnippets(link);
  const canAdmin = !!user?.isAdmin && !user.isDemo;

  const copy = async (text: string) => {
    try {
      await copyText(text);
      toast.success(t("templates.share.copiedText"));
    } catch {
      toast.error(t("templates.copyFailed"));
    }
  };

  const download = async () => {
    try {
      const document = await downloadTemplateDocument(org, check.uid);
      const url = URL.createObjectURL(new Blob([document], { type: "application/json" }));
      const anchor = window.document.createElement("a");
      anchor.href = url;
      anchor.download = `${check.slug || check.uid}.template.json`;
      anchor.click();
      URL.revokeObjectURL(url);
    } catch {
      toast.error(t("templates.share.downloadFailed"));
    }
  };

  const save = async () => {
    try {
      await setVisibility.mutateAsync({ checkUid: check.uid, visibility: choice });
      toast.success(t("templates.share.saved"));
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t("templates.share.saveFailed"));
    }
  };

  return (
    <Card data-testid="check-template-share">
      <CardHeader className="flex flex-row items-center justify-between gap-2 space-y-0">
        <h2 className="flex items-center gap-2 text-base font-semibold leading-none tracking-tight">
          <Share2 className="h-4 w-4" />
          {t("templates.share.title")}
        </h2>
        <Button variant="outline" size="sm" onClick={() => void download()} data-testid="check-template-download">
          <Download className="mr-2 h-4 w-4" />
          {t("templates.share.download")}
        </Button>
      </CardHeader>
      <CardContent className="space-y-4">
        {canAdmin ? (
          <div className="space-y-2" role="radiogroup" aria-label={t("templates.share.visibility")}>
            {VISIBILITIES.filter((value) => value !== "listed" || user?.isSuperAdmin || current === "listed").map(
              (value) => (
                <label key={value} className="flex items-start gap-2 text-sm" htmlFor={`template-visibility-${value}`}>
                  <input
                    id={`template-visibility-${value}`}
                    type="radio"
                    name="template-visibility"
                    className="mt-1"
                    checked={choice === value}
                    onChange={() => setChoice(value)}
                    data-testid={`check-template-visibility-${value}`}
                  />
                  <span>
                    <span className="font-medium">{t(`templates.share.visibilities.${value}`)}</span>
                    <span className="block text-xs text-muted-foreground">
                      {t(`templates.share.visibilityHints.${value}`)}
                    </span>
                  </span>
                </label>
              ),
            )}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground" data-testid="check-template-visibility">
            {t(`templates.share.visibilities.${current}`)}
          </p>
        )}
        {canAdmin && sharing && (
          <div className="space-y-2" data-testid="check-template-share-preview">
            <p className="text-sm font-medium">{t("templates.share.previewTitle")}</p>
            <pre className="max-h-80 overflow-auto rounded-md border bg-muted p-3 text-xs">
              {preview.data ?? (preview.isError ? t("templates.share.previewFailed") : "…")}
            </pre>
          </div>
        )}
        {canAdmin && choice !== current && (
          <Button
            onClick={() => void save()}
            disabled={setVisibility.isPending || (sharing && !preview.data)}
            data-testid="check-template-visibility-save"
          >
            {sharing ? t("templates.share.makeReadable") : t("templates.share.makePrivate")}
          </Button>
        )}
        {shared && (
          <div className="space-y-3" data-testid="check-template-share-link-block">
            <ShareLine label={t("templates.share.link")} value={link} testId="check-template-share-link" copy={copy} />
            <ShareLine label={t("templates.share.markdown")} value={snippets.markdown} testId="check-template-share-markdown" copy={copy} />
            <ShareLine label={t("templates.share.html")} value={snippets.html} testId="check-template-share-html" copy={copy} />
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function ShareLine({
  label,
  value,
  testId,
  copy,
}: {
  label: string;
  value: string;
  testId: string;
  copy: (text: string) => Promise<void>;
}) {
  const { t } = useTranslation("checks");

  return (
    <div className="space-y-1">
      <span className="text-xs text-muted-foreground">{label}</span>
      <div className="flex min-w-0 items-center gap-2">
        <code className="min-w-0 flex-1 truncate rounded bg-muted px-2 py-1 text-xs" data-testid={testId}>
          {value}
        </code>
        <Button
          variant="ghost"
          size="icon"
          className="h-8 w-8 shrink-0"
          aria-label={t("templates.share.copy")}
          onClick={() => void copy(value)}
          data-testid={`${testId}-copy`}
        >
          <Copy className="h-4 w-4" />
        </Button>
      </div>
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
          <h2 className="text-base font-semibold leading-none tracking-tight">{t("templates.linkedTitle")}</h2>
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
