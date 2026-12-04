import { createFileRoute } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { AlertCircle, Loader2 } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { TimeAgoOrDash } from "@/components/ui/time-ago";
import { CopyableCode } from "@/components/shared/copyable-code";
import { useSystemUsage } from "@/api/hooks";

export const Route = createFileRoute("/orgs/$org/server/usage")({
  component: UsagePage,
});

const DOCS_URL = "https://solidping.io/docs/configuration/usage-ping";
const SOURCE_URL = "https://github.com/fclairamb/install-pings";
const KNOWN_REASONS = ["opt_out", "run_mode", "dev_build"];

function UsagePage() {
  const { t } = useTranslation("server");
  const { data, isLoading, error } = useSystemUsage();

  if (isLoading) {
    return (
      <div className="flex justify-center py-8">
        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
      </div>
    );
  }

  if (error || !data) {
    return (
      <Alert variant="destructive">
        <AlertCircle className="h-4 w-4" />
        <AlertDescription>{t("usage.loadError")}</AlertDescription>
      </Alert>
    );
  }

  const reasonKey = KNOWN_REASONS.includes(data.disabledReason)
    ? data.disabledReason
    : "unknown";
  const payload = JSON.stringify(data.payload, null, 2);

  return (
    <div className="min-w-0 space-y-6" data-testid="usage-page">
      <p className="text-muted-foreground">{t("usage.description")}</p>

      <Card>
        <CardHeader>
          <CardTitle>{t("usage.why.title")}</CardTitle>
        </CardHeader>
        <CardContent>
          <p className="text-sm">{t("usage.why.body")}</p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t("usage.how.title")}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3 text-sm">
          <p>
            {t("usage.how.schedule")}{" "}
            <code className="break-all font-mono" data-testid="usage-endpoint">
              {data.endpoint}
            </code>
          </p>
          <p>{t("usage.how.content")}</p>
          <p>{t("usage.how.privacy")}</p>
          <p className="flex flex-wrap gap-x-4 gap-y-1">
            <a
              className="text-primary underline underline-offset-2"
              href={DOCS_URL}
              target="_blank"
              rel="noreferrer"
              data-testid="usage-docs-link"
            >
              {t("usage.how.docs")}
            </a>
            <a
              className="text-primary underline underline-offset-2"
              href={SOURCE_URL}
              target="_blank"
              rel="noreferrer"
              data-testid="usage-source-link"
            >
              {t("usage.how.source")}
            </a>
          </p>
          <p>{t("usage.how.optOut")}</p>
          <CopyableCode
            code={`${data.optOutEnvVar}=true`}
            data-testid="usage-optout-code"
          />
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t("usage.sent.title")}</CardTitle>
          <CardDescription>
            {data.enabled
              ? t("usage.sent.headingEnabled")
              : t("usage.sent.headingDisabled")}
          </CardDescription>
        </CardHeader>
        <CardContent className="min-w-0 space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <Badge
              variant={data.enabled ? "success" : "secondary"}
              data-testid="usage-status-badge"
            >
              {data.enabled ? t("usage.sent.enabled") : t("usage.sent.disabled")}
            </Badge>
            {!data.enabled && (
              <span
                className="text-sm text-muted-foreground"
                data-testid="usage-disabled-reason"
                data-reason={data.disabledReason}
              >
                {t(`usage.sent.reasons.${reasonKey}`)}
              </span>
            )}
          </div>
          <dl className="grid gap-2 text-sm sm:grid-cols-[auto_minmax(0,1fr)] sm:gap-x-6">
            <dt className="text-muted-foreground">{t("usage.sent.nextPing")}</dt>
            <dd data-testid="usage-next-ping">
              <TimeAgoOrDash
                date={data.nextPingAt}
                emptyLabel={t("usage.sent.never")}
              />
            </dd>
            <dt className="text-muted-foreground">{t("usage.sent.lastSent")}</dt>
            <dd data-testid="usage-last-sent">
              <TimeAgoOrDash
                date={data.lastSentAt}
                emptyLabel={t("usage.sent.never")}
              />
            </dd>
            <dt className="text-muted-foreground">{t("usage.sent.lastStatus")}</dt>
            <dd data-testid="usage-last-status">{data.lastStatus || "—"}</dd>
          </dl>
          <CopyableCode
            code={payload}
            data-testid="usage-payload"
            copyTestId="usage-payload-copy"
          />
        </CardContent>
      </Card>
    </div>
  );
}
