import { createFileRoute } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { RotateCw } from "lucide-react";
import { toast } from "sonner";

import {
  type SystemAuditStream,
  useRetrySystemAuditStream,
  useSystemAuditStreams,
} from "@/api/hooks";
import {
  AuditStreamStateBadge,
  AuditStreamStatusDetails,
} from "@/components/integrations/audit-stream-status-card";
import { QueryErrorView } from "@/components/shared/error-views";
import { DocsLink } from "@/components/shared/docs-link";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";

export const Route = createFileRoute("/orgs/$org/server/audit-streams")({
  component: SystemAuditStreamsPage,
});

const DOCS_HREF = "https://docs.solidping.io/features/audit-log#for-the-whole-server-self-hosted";

// SystemAuditStreamsPage is the read-only "Audit streams" tab of the server
// section (spec 2026-12-16-07 §4): the server-wide streams the environment
// configures, each with its delivery status and, when failing, a retry.
function SystemAuditStreamsPage() {
  const { t } = useTranslation("server");
  const { org } = Route.useParams();
  const { data: streams, isLoading, error, refetch } = useSystemAuditStreams();

  if (isLoading) {
    return (
      <Skeleton
        className="h-40 w-full"
        data-testid="system-audit-streams-loading"
      />
    );
  }

  if (error) {
    return <QueryErrorView error={error} org={org} onRetry={() => refetch()} />;
  }

  return (
    <div className="space-y-4" data-testid="system-audit-streams">
      <div className="flex items-start justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          {t("auditStreams.description")}
        </p>
        <DocsLink href={DOCS_HREF} />
      </div>
      {!streams || streams.length === 0 ? (
        <Card data-testid="system-audit-streams-empty">
          <CardContent className="space-y-1 pt-6 text-sm">
            <p>{t("auditStreams.emptyTitle")}</p>
            <p className="text-muted-foreground">
              {t("auditStreams.emptyHelp")}{" "}
              <a
                href={DOCS_HREF}
                target="_blank"
                rel="noreferrer"
                className="underline"
                data-testid="system-audit-streams-docs-link"
              >
                {t("auditStreams.docsLink")}
              </a>
            </p>
          </CardContent>
        </Card>
      ) : (
        streams.map((stream) => (
          <SystemAuditStreamCard key={stream.sink} stream={stream} />
        ))
      )}
    </div>
  );
}

function SystemAuditStreamCard({ stream }: { stream: SystemAuditStream }) {
  const { t } = useTranslation("server");
  const { t: tEvents } = useTranslation("events");
  const retry = useRetrySystemAuditStream();
  const failing = stream.status.state === "failing";

  const handleRetry = () =>
    retry.mutate(stream.sink, {
      onSuccess: () => toast.success(t("auditStreams.retryQueued")),
      onError: () => toast.error(t("auditStreams.actionFailed")),
    });

  return (
    <Card data-testid={`system-audit-stream-${stream.sink}`}>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <div className="space-y-1">
          <CardTitle className="text-base" data-testid="system-audit-stream-title">
            {t(`auditStreams.sinks.${stream.sink}`)}
          </CardTitle>
          <CardDescription data-testid="system-audit-stream-categories">
            {stream.categories
              .map((category) =>
                tEvents(`audit.families.${category}`, {
                  defaultValue: category,
                }),
              )
              .join(", ")}
          </CardDescription>
        </div>
        <AuditStreamStateBadge status={stream.status} />
      </CardHeader>
      <CardContent className="space-y-4 text-sm">
        <AuditStreamStatusDetails status={stream.status} />
        {failing && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={retry.isPending}
            onClick={handleRetry}
            data-testid="system-audit-stream-retry"
          >
            <RotateCw className="mr-1 h-4 w-4" />
            {t("auditStreams.retry")}
          </Button>
        )}
      </CardContent>
    </Card>
  );
}
