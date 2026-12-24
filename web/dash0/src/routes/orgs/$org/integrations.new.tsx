import { useDisabledIntegrationTypes } from "@/api/public-config";
import { allowedIntegrationTypes } from "@/lib/integration-policy";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { createFileRoute, useNavigate, Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";
import {
  useCreateIntegration,
  startSlackInstall,
  canNotify,
  canSource,
  type ConnectionType,
} from "@/api/hooks";
import { ApiError } from "@/api/client";
import {
  IntegrationIcon,
  integrationLabel,
} from "@/components/integrations/integration-icon";
import {
  IntegrationForm,
  type IntegrationFormState,
} from "@/components/integrations/integration-form";
import { FreeboxForm } from "@/components/integrations/freebox-form";
import {
  IntegrationsAdminOnlyNote,
  isPermissionDenied,
} from "@/components/integrations/admin-only-note";
import { useAuth } from "@/contexts/AuthContext";
import { auditStreamRequest, isAuditDestination } from "@/lib/audit-stream";

interface NewIntegrationSearch {
  type?: ConnectionType;
  // Pre-fills the target URL of the chosen type (carried over from the
  // generic-webhook hint).
  url?: string;
}

export const Route = createFileRoute("/orgs/$org/integrations/new")({
  validateSearch: (search: Record<string, unknown>): NewIntegrationSearch => ({
    type: ALL_TYPES.find((c) => c === search.type),
    url: typeof search.url === "string" ? search.url : undefined,
  }),
  component: NewIntegrationPage,
});

const ALL_TYPES: ConnectionType[] = [
  "slack",
  "slack-webhook",
  "discord",
  "webhook",
  "email",
  "googlechat",
  "mattermost",
  "msteams",
  "msteams-bot",
  "telegram-bot",
  "ntfy",
  "gotify",
  "waha",
  "mqtt",
  "matrix",
  "zulip",
  "pagerduty",
  "a2a",
  "pushover",
  "twilio",
  "smsfactor",
  "freebox",
  "webpush",
  "kubernetes",
  "otlp-logs",
  "syslog",
];

function NewIntegrationPage() {
  const { t } = useTranslation("integrations");
  useDocumentTitle(t("newTitle", "Add an integration"));
  const { org } = Route.useParams();
  const search = Route.useSearch();
  const navigate = useNavigate();
  const create = useCreateIntegration(org);

  // The URL is the source of truth for the selected type, so reload, shared
  // links and the browser Back button all behave.
  // A type the operator forbids (integrations.* policy) falls back to the picker.
  const disabledTypes = useDisabledIntegrationTypes();
  const type =
    search.type && !disabledTypes.includes(search.type) ? search.type : null;
  const setType = (next: ConnectionType | null) => {
    void navigate({
      to: "/orgs/$org/integrations/new",
      params: { org },
      search: next ? { type: next } : {},
    });
  };
  const [form, setForm] = useState<IntegrationFormState | null>(null);
  const { user } = useAuth();

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!type || !form || form.isValid === false) return;

    try {
      const created = await create.mutateAsync({
        type,
        name: form.name,
        enabled: form.enabled,
        isDefault: form.isDefault,
        settings: form.settings,
        auditStream: auditStreamRequest(form.auditStream, undefined),
      });
      toast.success(t("created", "Integration created"));
      navigate({
        to: "/orgs/$org/integrations/$integrationUid",
        params: { org, integrationUid: created.uid },
      });
    } catch (err) {
      const base = t("createFailed", "Failed to create integration");
      // A rejected setting (e.g. a Slack webhook URL on the wrong host) is the
      // operator's to fix, so show the server's reason rather than a bare failure.
      if (isPermissionDenied(err)) {
        toast.error(t("permissionDenied", { ns: "common" }));
        return;
      }
      const reason =
        err instanceof ApiError && err.code === "VALIDATION_ERROR"
          ? err.detail || err.message
          : "";
      toast.error(reason ? `${base}: ${reason}` : base);
    }
  };

  // Creating an integration is admin-only (GHSA-jccr-gw48-wq9m). A member who
  // lands here (a shortcut on the check form, a shared link) gets the notice
  // rather than a form whose submit can only answer 403.
  if (!user?.isAdmin) {
    return (
      <div className="space-y-4 max-w-2xl">
        <IntegrationsAdminOnlyNote testId="integrations-new-admin-only" />
        <Button asChild variant="outline" size="sm" data-testid="integrations-new-back">
          <Link
            to="/orgs/$org/integrations"
            params={{ org }}
            data-testid="integrations-new-back-link"
          >
            {t("backToList", "Back to integrations")}
          </Link>
        </Button>
      </div>
    );
  }

  if (!type) {
    // Group the picker by capability so operators understand the distinction
    // between a notification sink ("channel") and a data source. Mirrors the
    // backend capability registry via the frontend CAPABILITIES map.
    const pickable = allowedIntegrationTypes(ALL_TYPES, disabledTypes);
    const notifyTypes = pickable.filter((c) => canNotify(c));
    const sourceTypes = pickable.filter((c) => canSource(c));
    const auditTypes = pickable.filter((c) => isAuditDestination(c));

    const renderGroup = (groupTypes: ConnectionType[], testid: string) => (
      <div
        className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3"
        data-testid={testid}
      >
        {groupTypes.map((c) => (
          <button
            key={c}
            type="button"
            onClick={() => setType(c)}
            className="flex items-center gap-3 rounded border p-4 text-left hover:bg-accent"
            data-testid={`pick-${c}`}
          >
            <IntegrationIcon type={c} className="h-6 w-6 text-muted-foreground" />
            <div>
              <div className="font-medium">{integrationLabel(c)}</div>
              <div className="text-xs text-muted-foreground">
                {t(`hint.${c}`, "")}
              </div>
            </div>
          </button>
        ))}
      </div>
    );

    return (
      <div className="space-y-6">
        <div className="flex items-start justify-between gap-4">
          <div>
            <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">
              {t("newTitle", "Add an integration")}
            </h1>
            <p className="text-sm text-muted-foreground">
              {t("newSubtitle", "Pick the integration type to configure.")}
            </p>
          </div>
          <Button asChild variant="ghost" size="sm">
            <Link to="/orgs/$org/integrations" params={{ org }}>
              {t("cancel", "Cancel")}
            </Link>
          </Button>
        </div>
        {notifyTypes.length > 0 && (
          <div className="space-y-3">
            <h2 className="text-sm font-semibold text-muted-foreground">
              {t("groupNotify", "Notification channels")}
            </h2>
            {renderGroup(notifyTypes, "group-notify")}
          </div>
        )}
        {sourceTypes.length > 0 && (
          <div className="space-y-3">
            <h2 className="text-sm font-semibold text-muted-foreground">
              {t("groupSource", "Data sources")}
            </h2>
            {renderGroup(sourceTypes, "group-source")}
          </div>
        )}
        {auditTypes.length > 0 && (
          <div className="space-y-3">
            <div>
              <h2 className="text-sm font-semibold text-muted-foreground">
                {t("groupAudit")}
              </h2>
              <p className="text-xs text-muted-foreground" data-testid="group-audit-help">
                {t("groupAuditHelp")}
              </p>
            </div>
            {renderGroup(auditTypes, "group-audit")}
          </div>
        )}
      </div>
    );
  }

  // Freebox uses a dedicated form because pairing is a two-step
  // handshake (LCD approval) rather than a regular create — we don't
  // know the app_token until the Freebox grants it.
  if (type === "freebox") {
    return (
      <Card className="max-w-xl">
        <CardHeader>
          <div className="flex items-center justify-between gap-4">
            <CardTitle className="flex items-center gap-2">
              <IntegrationIcon type={type} className="h-5 w-5" />
              {integrationLabel(type)}
            </CardTitle>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setType(null)}
              data-testid="integration-cancel"
            >
              {t("cancel", "Cancel")}
            </Button>
          </div>
          <CardDescription>
            {t(
              "freebox.description",
              "Monitor your Freebox line quality and network status",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <FreeboxForm org={org} onCancel={() => setType(null)} />
        </CardContent>
      </Card>
    );
  }

  // Slack is install-only: a manually-created integration has no bot token and
  // is permanently broken. Instead of a create form, render an "install the
  // Slack app" CTA that does a full-page redirect to the OAuth install flow.
  if (type === "slack") {
    return (
      <Card className="max-w-xl">
        <CardHeader>
          <div className="flex items-center justify-between gap-4">
            <CardTitle className="flex items-center gap-2">
              <IntegrationIcon type={type} className="h-5 w-5" />
              {integrationLabel(type)}
            </CardTitle>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setType(null)}
              data-testid="integration-cancel"
            >
              {t("cancel", "Cancel")}
            </Button>
          </div>
          <CardDescription>
            {t(
              "form.slackNotConnectedBody",
              "This channel has no linked Slack workspace. Install the SolidPing Slack app to connect one.",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-wrap gap-2">
          <p
            className="w-full text-sm text-muted-foreground"
            data-testid="slack-webhook-alternative"
          >
            {t(
              "form.slackWebhookAlternative",
              'Cannot install the Slack app? Use "Slack (webhook)" instead: paste an incoming webhook URL, no workspace admin needed.',
            )}
          </p>
          <Button
            type="button"
            onClick={() => {
              void startSlackInstall(org).catch(() => {
                toast.error(
                  t("form.slackInstallFailed", "Failed to start Slack install"),
                );
              });
            }}
            data-testid="slack-install"
          >
            {t("form.slackConnectButton", "Install Slack app")}
          </Button>
          <Button type="button" variant="outline" onClick={() => setType(null)}>
            {t("changeType", "Change type")}
          </Button>
        </CardContent>
      </Card>
    );
  }

  return (
    <Card className="max-w-xl">
      <CardHeader>
        <div className="flex items-center justify-between gap-4">
          <CardTitle className="flex items-center gap-2">
            <IntegrationIcon type={type} className="h-5 w-5" />
            {integrationLabel(type)}
          </CardTitle>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setType(null)}
            data-testid="integration-cancel"
          >
            {t("cancel", "Cancel")}
          </Button>
        </div>
        <CardDescription>
          {t("newFormSubtitle", "Configure the integration and save.")}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={handleSubmit} className="space-y-5">
          <IntegrationForm
            type={type}
            initialName={integrationLabel(type)}
            initialSettings={prefilledSettings(type, search.url)}
            onChange={setForm}
            canManage
          />
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => setType(null)}
              disabled={create.isPending}
            >
              {t("changeType", "Change type")}
            </Button>
            <Button
              type="submit"
              disabled={
                create.isPending || !form?.name || form?.isValid === false
              }
            >
              {create.isPending ? (
                <>
                  <Loader2 className="h-4 w-4 mr-1 animate-spin" />
                  {t("creating", "Creating…")}
                </>
              ) : (
                t("create", "Create integration")
              )}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

// Settings key holding the target URL for the types a generic webhook URL can
// be redirected to.
function prefilledSettings(
  type: ConnectionType,
  url: string | undefined,
): Record<string, unknown> | undefined {
  if (!url) return undefined;
  switch (type) {
    case "discord":
    case "slack-webhook":
    case "msteams":
      return { webhook_url: url };
    default:
      return undefined;
  }
}
