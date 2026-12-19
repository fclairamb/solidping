import { useState } from "react";
import { useSubmitShortcut } from "@/hooks/use-hotkey";
import { useTranslation } from "react-i18next";
import { createFileRoute, useNavigate, Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { ArrowLeft, Loader2, Save, Trash2 } from "lucide-react";
import { toast } from "sonner";
import {
  useIntegration,
  useUpdateIntegration,
  useDeleteIntegration,
  useIntegrationNotifications,
  useEmailSuppressions,
  useDeleteEmailSuppression,
  type IncidentNotification,
} from "@/api/hooks";
import { integrationIconComponent } from "@/components/integrations/integration-icon";
import { EventTypeBadge } from "@/components/dashboard/event-display";
import { PageHeader } from "@/components/shared/page-header";
import {
  IntegrationForm,
  type IntegrationFormState,
} from "@/components/integrations/integration-form";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { notificationStatusVariant } from "@/lib/notifications";
import { ApiError } from "@/api/client";
import { useAuth } from "@/contexts/AuthContext";
import {
  IntegrationsAdminOnlyNote,
  isPermissionDenied,
} from "@/components/integrations/admin-only-note";
import { integrationDeleteErrorMessage } from "@/components/integrations/delete-error";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { AuditStreamStatusCard } from "@/components/integrations/audit-stream-status-card";
import { auditStreamRequest, canStreamAudit } from "@/lib/audit-stream";

export const Route = createFileRoute(
  "/orgs/$org/integrations/$integrationUid",
)({
  component: IntegrationDetailPage,
});

/** Recent notifications delivered through a specific integration. */
function RecentNotificationsSection({
  org,
  integrationUid,
}: {
  org: string;
  integrationUid: string;
}) {
  const navigate = useNavigate();
  const { t } = useTranslation("integrations");
  const { t: tEvents } = useTranslation("events");
  const { data: rows, isLoading, error } = useIntegrationNotifications(
    org,
    integrationUid,
    10,
  );

  return (
    <Card data-testid="recent-notifications-card">
      <CardHeader>
        <CardTitle className="text-base">{t("recentNotifications.title")}</CardTitle>
      </CardHeader>
      <CardContent>
        {isLoading && (
          <div className="space-y-2">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        )}
        {!isLoading && error && (
          <p className="text-sm text-destructive py-4 text-center">
            {t("recentNotifications.loadFailed")}
          </p>
        )}
        {!isLoading && !error && (!rows || rows.length === 0) && (
          <p className="text-sm text-muted-foreground py-4 text-center">
            {t("recentNotifications.empty")}
          </p>
        )}
        {!isLoading && !error && rows && rows.length > 0 && (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("recentNotifications.columns.status")}</TableHead>
                <TableHead>{t("recentNotifications.columns.channel")}</TableHead>
                <TableHead>{t("recentNotifications.columns.event")}</TableHead>
                <TableHead>{t("recentNotifications.columns.target")}</TableHead>
                <TableHead>{t("recentNotifications.columns.created")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row: IncidentNotification) => (
                <TableRow
                  key={row.uid}
                  className="cursor-pointer hover:bg-muted/50"
                  onClick={() =>
                    navigate({
                      to: "/orgs/$org/notifications/$notificationUid",
                      params: { org, notificationUid: row.uid },
                      search: { from: `integration:${integrationUid}` },
                    })
                  }
                >
                  <TableCell>
                    <Badge
                      variant={notificationStatusVariant(row.status)}
                      className="text-xs capitalize"
                    >
                      {row.status}
                    </Badge>
                  </TableCell>
                  <TableCell className="text-sm capitalize">
                    {row.channelType}
                  </TableCell>
                  <TableCell
                    data-testid="recent-notification-event"
                    data-event-type={row.eventType}
                  >
                    <EventTypeBadge eventType={row.eventType} t={tEvents} />
                  </TableCell>
                  <TableCell className="text-sm">
                    {row.user ? (
                      row.user.name || row.user.uid
                    ) : row.connection ? (
                      row.connection.name
                    ) : (
                      <span className="text-muted-foreground">—</span>
                    )}
                  </TableCell>
                  <TableCell
                    className="text-sm whitespace-nowrap text-muted-foreground"
                    title={row.createdAt}
                  >
                    {new Date(row.createdAt).toLocaleString()}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

/** Per-recipient email unsubscribe list for the org (spec 2026-07-05-10,
 * D4). Org-scoped, not integration-scoped — a suppression has no
 * integration_uid, only organization_uid + email + optional check_uid — so
 * this shows every suppression in the org, not just ones tied to this
 * integration's own recipients. Shown only on email-type integrations,
 * since that's the natural place a user configuring email alerts would
 * look for "who's opted out."
 *
 * Org admin only (spec 2026-11-17-07): the rows are recipients' addresses
 * and re-subscribing overrides their own opt-out. The page renders this
 * section for admins only; a 403 (e.g. after a role change) shows the usual
 * permission notice instead of an error. */
function SuppressionsSection({ org }: { org: string }) {
  const { t } = useTranslation("integrations");
  const { data: rows, isLoading, error: queryError } = useEmailSuppressions(org);
  const denied = queryError instanceof ApiError && queryError.status === 403;
  const error = denied ? null : queryError;
  const deleteSuppression = useDeleteEmailSuppression(org);

  const handleResubscribe = async (uid: string, email: string) => {
    try {
      await deleteSuppression.mutateAsync(uid);
      toast.success(t("suppressions.resubscribed", { email }));
    } catch {
      toast.error(t("suppressions.resubscribeFailed"));
    }
  };

  return (
    <Card data-testid="suppressions-card">
      <CardHeader>
        <CardTitle className="text-base">{t("suppressions.title")}</CardTitle>
      </CardHeader>
      <CardContent>
        {isLoading && (
          <div className="space-y-2">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        )}
        {denied && (
          <Alert data-testid="suppressions-permission-denied">
            <AlertDescription>
              <span className="font-medium">
                {t("permissionDenied", { ns: "common" })}
              </span>{" "}
              {t("suppressions.adminOnly")}
            </AlertDescription>
          </Alert>
        )}
        {!isLoading && error && (
          <p className="text-sm text-destructive py-4 text-center">
            {t("suppressions.loadFailed")}
          </p>
        )}
        {!isLoading && !error && !denied && (!rows || rows.length === 0) && (
          <p className="text-sm text-muted-foreground py-4 text-center" data-testid="suppressions-empty">
            {t("suppressions.empty")}
          </p>
        )}
        {!isLoading && !error && !denied && rows && rows.length > 0 && (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("suppressions.columns.email")}</TableHead>
                  <TableHead>{t("suppressions.columns.scope")}</TableHead>
                  <TableHead>{t("suppressions.columns.unsubscribed")}</TableHead>
                  <TableHead className="w-10" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row) => (
                  <TableRow key={row.uid} data-testid="suppression-row">
                    <TableCell className="font-medium break-all" data-testid="suppression-email">
                      {row.email}
                    </TableCell>
                    <TableCell className="text-sm" data-testid="suppression-scope">
                      {row.checkUid ? (
                        row.checkName || row.checkUid
                      ) : (
                        <span className="text-muted-foreground">
                          {t("suppressions.allChecks")}
                        </span>
                      )}
                    </TableCell>
                    <TableCell
                      className="text-sm whitespace-nowrap text-muted-foreground"
                      title={row.createdAt}
                    >
                      {new Date(row.createdAt).toLocaleDateString()}
                    </TableCell>
                    <TableCell>
                      <Button
                        variant="ghost"
                        size="icon"
                        className="text-destructive hover:text-destructive"
                        aria-label={t("suppressions.resubscribeAria", { email: row.email })}
                        data-testid={`suppression-resubscribe-${row.uid}`}
                        disabled={deleteSuppression.isPending}
                        onClick={() => handleResubscribe(row.uid, row.email)}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>
    </Card>
  );
}

function IntegrationDetailPage() {
  useSubmitShortcut();
  const { t } = useTranslation("integrations");
  const { org, integrationUid } = Route.useParams();
  const navigate = useNavigate();
  const { user } = useAuth();
  // Every integration write is admin-only (GHSA-jccr-gw48-wq9m): a member
  // reads the integration and can send a test, nothing more.
  const canManage = Boolean(user?.isAdmin);

  const { data: integration, isLoading } = useIntegration(org, integrationUid);
  const update = useUpdateIntegration(org, integrationUid);
  const remove = useDeleteIntegration(org);

  const [form, setForm] = useState<IntegrationFormState | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);

  if (isLoading || !integration) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
      </div>
    );
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canManage || !form || form.isValid === false) return;
    try {
      await update.mutateAsync({
        name: form.name,
        enabled: form.enabled,
        isDefault: form.isDefault,
        settings: form.settings,
        auditStream: auditStreamRequest(form.auditStream, integration.auditStream),
      });
      toast.success(t("saved", "Integration updated"));
    } catch (err) {
      toast.error(
        isPermissionDenied(err)
          ? t("permissionDenied", { ns: "common" })
          : t("saveFailed", "Failed to update integration"),
      );
    }
  };

  const handleDelete = async () => {
    try {
      await remove.mutateAsync(integrationUid);
      toast.success(t("deleted", "Integration deleted"));
      navigate({ to: "/orgs/$org/integrations", params: { org } });
    } catch (err) {
      toast.error(integrationDeleteErrorMessage(err, t));
    }
  };

  // Unsaved-changes flag. `form` is null only on the first render before
  // IntegrationForm's mount effect fires onChange — treat null as not dirty so
  // Save stays disabled and Send test stays enabled on a freshly-loaded
  // integration. settings is compared with JSON.stringify: edits mutate it as
  // `{ ...settings, [key]: value }`, preserving key order, so the serialized
  // comparison is stable for this form.
  const isDirty =
    form != null &&
    (form.name !== integration.name ||
      form.enabled !== integration.enabled ||
      form.isDefault !== integration.isDefault ||
      JSON.stringify(form.settings) !==
        JSON.stringify(integration.settings ?? {}) ||
      auditStreamRequest(form.auditStream, integration.auditStream) !==
        undefined);

  const saveLabel = t("save", "Save changes");
  const deleteLabel = t("delete", "Delete integration");
  const backLabel = t("backToList", "Back to integrations");

  return (
    <div className="space-y-6 max-w-2xl">
      <PageHeader
        icon={integrationIconComponent(integration.type)}
        title={integration.name}
        // A provider logo keeps its own colors on the neutral tile, never
        // on the brand gradient.
        tone="neutral"
        docsHref="https://docs.solidping.io/configuration/notifications"
        actions={
          <>
            <Button asChild variant="ghost" size="icon" aria-label={backLabel}>
              <Link to="/orgs/$org/integrations" params={{ org }}>
                <ArrowLeft />
              </Link>
            </Button>
            {canManage && (
              <Button
                variant="destructive"
                onClick={() => setDeleteOpen(true)}
                aria-label={deleteLabel}
                data-testid="integration-delete"
              >
                <Trash2 />
                <span className="hidden sm:inline">{deleteLabel}</span>
              </Button>
            )}
          </>
        }
      />

      {integration.lastDeliveryError && (
        <Alert variant="destructive" data-testid="integration-last-error">
          <AlertTitle>
            {integration.lastDeliveryError.source === "audit_stream"
              ? t("lastError.titleAuditStream")
              : t("lastError.title", "The last notification could not be delivered")}
          </AlertTitle>
          <AlertDescription>
            {new Date(integration.lastDeliveryError.at).toLocaleString()} (
            {integration.lastDeliveryError.eventType}
            {integration.lastDeliveryError.httpStatusCode
              ? t("lastError.status", ", HTTP status {{code}}", {
                  code: integration.lastDeliveryError.httpStatusCode,
                })
              : ""}
            ): {integration.lastDeliveryError.error}
          </AlertDescription>
        </Alert>
      )}

      {integration.disabledReason && (
        <Badge variant="outline" className="w-fit" data-testid="integration-disabled-badge">
          {t("disabledOnServer", "Disabled on this server")}
        </Badge>
      )}

      {!canManage && (
        <IntegrationsAdminOnlyNote testId="integration-admin-only-note" />
      )}

      <div className="rounded-md border bg-card p-4">
        <p className="mb-4 text-sm text-muted-foreground">
          {t(
            "editSubtitle",
            "Secret values are stored encrypted; updating them replaces the stored value.",
          )}
        </p>
        <form onSubmit={handleSubmit} className="space-y-4">
          <IntegrationForm
            type={integration.type}
            initial={integration}
            onChange={setForm}
            org={org}
            channelUid={integrationUid}
            canTest={!isDirty && !integration.disabledReason}
            canManage={canManage}
          />
          {canManage && (
          <div className="flex justify-end">
            <Button
              type="submit"
              data-submit-shortcut
              disabled={
                update.isPending ||
                !form?.name ||
                !isDirty ||
                form?.isValid === false
              }
              aria-label={saveLabel}
              data-testid="integration-save"
            >
              {update.isPending ? (
                <Loader2 className="animate-spin" />
              ) : (
                <Save />
              )}
              <span className="hidden sm:inline">
                {update.isPending ? t("saving", "Saving…") : saveLabel}
              </span>
            </Button>
          </div>
          )}
        </form>
      </div>

      {canStreamAudit(integration.type) && (integration.auditStream || canManage) && (
        <AuditStreamStatusCard
          org={org}
          integration={integration}
          canManage={canManage}
        />
      )}

      <RecentNotificationsSection org={org} integrationUid={integrationUid} />

      {integration.type === "email" && user?.isAdmin && (
        <SuppressionsSection org={org} />
      )}

      <AlertDialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("deleteConfirm.title", "Delete this integration?")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                "deleteConfirm.body",
                "Bound checks lose this notification target. The action cannot be undone.",
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("cancel", "Cancel")}</AlertDialogCancel>
            <AlertDialogAction
              onClick={handleDelete}
              variant="destructive"
            >
              {deleteLabel}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
