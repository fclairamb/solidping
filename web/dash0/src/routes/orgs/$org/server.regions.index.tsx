import { useTranslation } from "react-i18next";
import { createFileRoute, Link } from "@tanstack/react-router";
import { AlertTriangle, Loader2, Pencil } from "lucide-react";

import { useSystemRegionConfig, useSystemRegionHealth } from "@/api/hooks";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { TimeAgo } from "@/components/ui/time-ago";
import { regionName } from "@/lib/region-label";
import { regionAdminRows, type RegionAdminStatus } from "@/lib/region-admin";

export const Route = createFileRoute("/orgs/$org/server/regions/")({
  component: RegionsPage,
});

const STATUS_VARIANT: Record<RegionAdminStatus, "default" | "warning" | "destructive" | "outline"> = {
  online: "default",
  asleep: "warning",
  offline: "destructive",
  idle: "outline",
};

/**
 * Server → Regions (spec 2026-12-14-01): every cloud region, what serves it
 * (workers and system agents), what depends on it, and the system default
 * regions. Editing the list goes to its own route.
 */
function RegionsPage() {
  const { t } = useTranslation("server");
  const { org } = Route.useParams();
  const { data: config, isLoading } = useSystemRegionConfig();
  const { data: health } = useSystemRegionHealth();

  const rows = regionAdminRows(config, health?.regions);
  const defaults = config?.defaultRegions ?? [];

  return (
    <Card data-testid="server-regions-card">
      <CardHeader className="flex flex-row items-start justify-between gap-4 space-y-0">
        <div className="space-y-1.5">
          <CardTitle>{t("regions.title")}</CardTitle>
          <CardDescription>{t("regions.description")}</CardDescription>
        </div>
        <Button asChild size="sm" variant="outline" data-testid="server-regions-edit">
          <Link to="/orgs/$org/server/regions/edit" params={{ org }} data-testid="server-regions-edit-link">
            <Pencil className="mr-2 h-4 w-4" />
            {t("regions.edit.button")}
          </Link>
        </Button>
      </CardHeader>
      <CardContent className="space-y-4">
        {config?.managedByEnv && (
          <Alert variant="warning" data-testid="server-regions-env">
            <AlertTriangle />
            <AlertTitle>{t("regions.managedByEnvTitle")}</AlertTitle>
            <AlertDescription>{t("regions.managedByEnv")}</AlertDescription>
          </Alert>
        )}

        <p className="text-sm text-muted-foreground" data-testid="server-regions-defaults">
          {defaults.length > 0
            ? t("regions.defaults", {
                regions: defaults
                  .map((slug) => {
                    const def = config?.regions.find((r) => r.slug === slug);
                    return def ? `${def.emoji} ${regionName(def)}`.trim() : slug;
                  })
                  .join(", "),
              })
            : t("regions.defaultsAll")}
        </p>

        {isLoading ? (
          <div className="flex items-center justify-center py-12">
            <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("regions.region")}</TableHead>
                  <TableHead>{t("regions.status")}</TableHead>
                  <TableHead>{t("regions.workers")}</TableHead>
                  <TableHead>{t("regions.lastSeen")}</TableHead>
                  <TableHead className="text-right">{t("regions.checks")}</TableHead>
                  <TableHead className="text-right">{t("regions.jobs")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row) => (
                  <TableRow key={row.slug} data-testid={`server-region-row-${row.slug}`}>
                    <TableCell>
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">
                          {row.emoji} {regionName(row)}
                        </span>
                        <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{row.slug}</code>
                        {row.isDefault && (
                          <Badge variant="secondary" data-testid={`server-region-default-${row.slug}`}>
                            {t("regions.defaultBadge")}
                          </Badge>
                        )}
                        {!row.declared && (
                          <Badge variant="outline" data-testid={`server-region-undeclared-${row.slug}`}>
                            {t("regions.undeclared")}
                          </Badge>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={STATUS_VARIANT[row.status]}
                        data-testid={`server-region-status-${row.slug}`}
                        data-status={row.status}
                      >
                        {t(`regions.statuses.${row.status}`)}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-sm">
                      {t("regions.workersCount", { live: row.liveWorkers, awake: row.awakeWorkers })}
                    </TableCell>
                    <TableCell className="text-sm text-muted-foreground">
                      {row.lastWorkerSeenAt ? <TimeAgo date={row.lastWorkerSeenAt} /> : t("regions.never")}
                    </TableCell>
                    <TableCell className="text-right text-sm">{row.checks}</TableCell>
                    <TableCell className="text-right text-sm">
                      {row.jobsOverdue > 0
                        ? t("regions.jobsOverdue", { jobs: row.jobs, overdue: row.jobsOverdue })
                        : row.jobs}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}

        <p className="text-xs text-muted-foreground">
          {t("regions.agentsHint")}{" "}
          <Link
            to="/orgs/$org/server/workers"
            params={{ org }}
            className="underline underline-offset-2"
            data-testid="server-regions-agents-link"
          >
            {t("tabs.workers")}
          </Link>
        </p>
      </CardContent>
    </Card>
  );
}
