import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2, RotateCw, Send, SkipForward } from "lucide-react";
import { toast } from "sonner";

import {
  type AuditStreamStatus,
  useRetryAuditStream,
  useSkipAuditStream,
  useTestAuditStream,
  type Integration,
  type IntegrationTestResult,
} from "@/api/hooks";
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { formatPendingCount } from "@/lib/audit-stream";
import { formatRelativeTime } from "@/lib/time-ago";

type DisplayState = "active" | "failing" | "paused" | "stopping" | "off";

const STATE_VARIANT: Record<
  DisplayState,
  "success" | "destructive" | "warning" | "secondary"
> = {
  active: "success",
  failing: "destructive",
  paused: "warning",
  stopping: "warning",
  off: "secondary",
};

/** A relative time with the absolute one as its title. */
function When({ date, testId }: { date: string; testId?: string }) {
  const { t } = useTranslation("common");
  const d = new Date(date);
  return (
    <span title={d.toLocaleString()} data-testid={testId}>
      {formatRelativeTime(d, t)}
    </span>
  );
}

function Row({
  label,
  children,
  testId,
}: {
  label: string;
  children: React.ReactNode;
  testId?: string;
}) {
  return (
    <div
      className="flex flex-col gap-0.5 sm:flex-row sm:gap-3"
      data-testid={testId}
    >
      <dt className="shrink-0 text-muted-foreground sm:w-44">{label}</dt>
      <dd className="min-w-0 break-words">{children}</dd>
    </div>
  );
}

/** The state badge of a stream status ("off" without one). */
export function AuditStreamStateBadge({
  status,
}: {
  status?: AuditStreamStatus;
}) {
  const { t } = useTranslation("integrations");
  const state: DisplayState = status?.state ?? "off";
  return (
    <Badge
      variant={STATE_VARIANT[state]}
      data-testid="audit-stream-state"
      data-state={state}
    >
      {t(`auditStream.status.states.${state}`)}
    </Badge>
  );
}

// AuditStreamStatusDetails is the read-only part of the status card: the
// backlog, and the last failure when failing. The server-wide streams of the
// server section show it too (spec 2026-12-16-07 §4).
export function AuditStreamStatusDetails({
  status,
}: {
  status: AuditStreamStatus;
}) {
  const { t } = useTranslation("integrations");
  const { t: tEvents } = useTranslation("events");
  const failing = status.state === "failing";
  const pending = status.pendingCount;

  const eventLabel = (type?: string) =>
    type ? tEvents(`types.${type}`, { defaultValue: type }) : "—";

  return (
    <>
      <dl className="space-y-2">
        <Row
          label={t("auditStream.status.lastEvent")}
          testId="audit-stream-last-event"
        >
          {status.lastEventAt ? (
            <When date={status.lastEventAt} />
          ) : (
            t("auditStream.status.never")
          )}
        </Row>
        <Row
          label={t("auditStream.status.waiting")}
          testId="audit-stream-pending"
        >
          <span data-testid="audit-stream-pending-count">
            {formatPendingCount(pending ?? 0)}
          </span>
          {status.oldestPendingAt && (pending ?? 0) > 0 && (
            <span className="text-muted-foreground">
              {" "}
              {t("auditStream.status.oldest")}{" "}
              <When date={status.oldestPendingAt} />
            </span>
          )}
        </Row>
      </dl>

      {failing && status.lastError && (
        <div
          className="space-y-2 rounded-md border border-status-error/25 bg-status-error/10 p-3"
          data-testid="audit-stream-error"
        >
          <p
            className="break-words font-medium"
            data-testid="audit-stream-error-message"
          >
            {status.lastError.error}
          </p>
          <dl className="space-y-1">
            {status.lastError.httpStatusCode ? (
              <Row label={t("auditStream.status.httpStatus")}>
                {status.lastError.httpStatusCode}
              </Row>
            ) : null}
            <Row label={t("auditStream.status.stoppedOn")}>
              {eventLabel(status.lastError.eventType)}
            </Row>
            {status.failingSince && (
              <Row label={t("auditStream.status.failingSince")}>
                <When date={status.failingSince} />
              </Row>
            )}
            <Row label={t("auditStream.status.attempts")}>
              {status.consecutiveFailures}
            </Row>
            <Row label={t("auditStream.status.nextAttempt")}>
              <When date={status.nextAttemptAt} />
            </Row>
          </dl>
        </div>
      )}
    </>
  );
}

export interface AuditStreamStatusCardProps {
  org: string;
  integration: Integration;
  /** Org admin or owner: the actions are theirs only. */
  canManage: boolean;
}

// AuditStreamStatusCard is the "Audit event delivery" card of the integration
// page (spec 2026-12-16-03 §4): the stream state, the backlog, the last
// failure, and the admin actions (test, retry, skip).
export function AuditStreamStatusCard({
  org,
  integration,
  canManage,
}: AuditStreamStatusCardProps) {
  const { t } = useTranslation("integrations");
  const stream = integration.auditStream;
  const status = stream?.status;
  const test = useTestAuditStream(org, integration.uid);
  const retry = useRetryAuditStream(org, integration.uid);
  const skip = useSkipAuditStream(org, integration.uid);
  const [testResult, setTestResult] = useState<IntegrationTestResult | null>(
    null,
  );
  const [skipOpen, setSkipOpen] = useState(false);

  const state: DisplayState = status?.state ?? "off";
  const failing = state === "failing";
  const pending = status?.pendingCount;

  const handleTest = () =>
    test.mutate(undefined, {
      onSuccess: setTestResult,
      onError: (err) =>
        setTestResult({
          success: false,
          statusCode: 0,
          durationMs: 0,
          error: err instanceof Error ? err.message : String(err),
        }),
    });

  const handleRetry = () =>
    retry.mutate(undefined, {
      onSuccess: () => toast.success(t("auditStream.status.retryQueued")),
      onError: () => toast.error(t("auditStream.status.actionFailed")),
    });

  const handleSkip = () =>
    skip.mutate(undefined, {
      onSuccess: () => toast.success(t("auditStream.status.skipped")),
      onError: () => toast.error(t("auditStream.status.actionFailed")),
    });

  return (
    <Card data-testid="audit-stream-status">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <CardTitle className="text-base">
          {t("auditStream.status.title")}
        </CardTitle>
        <AuditStreamStateBadge status={status} />
      </CardHeader>
      <CardContent className="space-y-4 text-sm">
        {state === "paused" && (
          <div className="space-y-1" data-testid="audit-stream-paused">
            <p>
              {status?.pausedReason === "type_disabled_on_server"
                ? t("auditStream.status.pausedTypeDisabled")
                : t("auditStream.status.pausedIntegrationDisabled")}
            </p>
            <p className="text-muted-foreground">
              {t("auditStream.status.pausedResume")}
            </p>
          </div>
        )}
        {state === "stopping" && (
          <p className="text-muted-foreground">
            {t("auditStream.status.stoppingHelp")}
          </p>
        )}
        {state === "off" && (
          <p className="text-muted-foreground">
            {t("auditStream.status.offHelp")}
          </p>
        )}

        {status && <AuditStreamStatusDetails status={status} />}

        {canManage && (
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={test.isPending}
              onClick={handleTest}
              data-testid="audit-stream-test"
            >
              {test.isPending ? (
                <Loader2 className="mr-1 h-4 w-4 animate-spin" />
              ) : (
                <Send className="mr-1 h-4 w-4" />
              )}
              {t("auditStream.status.test")}
            </Button>
            {failing && (
              <>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={retry.isPending}
                  onClick={handleRetry}
                  data-testid="audit-stream-retry"
                >
                  <RotateCw className="mr-1 h-4 w-4" />
                  {t("auditStream.status.retry")}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="text-destructive"
                  disabled={skip.isPending}
                  onClick={() => setSkipOpen(true)}
                  data-testid="audit-stream-skip"
                >
                  <SkipForward className="mr-1 h-4 w-4" />
                  {t("auditStream.status.skip")}
                </Button>
              </>
            )}
          </div>
        )}

        {testResult && (
          <Badge
            variant={testResult.success ? "success" : "destructive"}
            className="max-w-full whitespace-normal break-words"
            data-testid="audit-stream-test-result"
          >
            {testResult.success
              ? testResult.statusCode
                ? `${testResult.statusCode} OK · ${testResult.durationMs} ms`
                : `${t("form.testDelivered")} · ${testResult.durationMs} ms`
              : `${testResult.statusCode || "—"} · ${testResult.durationMs} ms${
                  testResult.error ? ` — ${testResult.error}` : ""
                }`}
          </Badge>
        )}
      </CardContent>

      <AlertDialog open={skipOpen} onOpenChange={setSkipOpen}>
        <AlertDialogContent data-testid="audit-stream-skip-dialog">
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("auditStream.status.skipTitle")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t("auditStream.status.skipBody", {
                count: pending ?? 0,
                countLabel: formatPendingCount(pending ?? 0),
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={handleSkip}
              data-testid="audit-stream-skip-confirm"
            >
              {t("auditStream.status.skip")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  );
}
