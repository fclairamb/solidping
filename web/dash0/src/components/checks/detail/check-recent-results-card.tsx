import { useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import type { OrgResult, RegionDefinition } from "@/api/hooks";
import { ARCHIVE_MAX_RESULTS, type ArchiveHint } from "@/lib/chart-window";
import { formatResultTime } from "@/lib/check-detail-format";
import { regionDisplayLabel } from "@/lib/region-label";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Badge, badgeVariants } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
} from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { StatusBadge } from "@/components/shared/status-badge";
import { isEvaluationOutput } from "@/components/checks/evaluation-card";

/**
 * The "Recent results" card of the check detail page: the failures-only and
 * region filters, the archived-detail hints, and the results table.
 */
export function CheckRecentResultsCard({
  org,
  checkUid,
  tableRows,
  isPassiveCheck,
  resultStatus,
  onToggleFailuresOnly,
  observedRegions,
  effectiveRegion,
  regions,
  onRegionChange,
  archiveHint,
  showArchived,
  archivedProbeEmpty,
  onShowArchived,
}: {
  org: string;
  checkUid: string;
  tableRows: OrgResult[] | undefined;
  /** Passive checks badge the scheduler's evaluation rows. */
  isPassiveCheck: boolean;
  resultStatus: "down" | undefined;
  onToggleFailuresOnly: () => void;
  observedRegions: string[];
  effectiveRegion: string | undefined;
  regions: RegionDefinition[] | undefined;
  onRegionChange: (region: string | undefined) => void;
  archiveHint: ArchiveHint | null;
  showArchived: boolean;
  archivedProbeEmpty: boolean;
  onShowArchived: () => void;
}) {
  const { t } = useTranslation(["checks", "common"]);
  const navigate = useNavigate();
  const setRegion = onRegionChange;
  const toggleFailuresOnly = onToggleFailuresOnly;

  return (
    <Card>
      <CardHeader className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between space-y-0">
        <div>
          <h2 className="font-semibold leading-none tracking-tight">{t("checks:detail.recentResults")}</h2>
          <CardDescription>
            {t("checks:detail.recentResultsDescription")}
          </CardDescription>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant={resultStatus === "down" ? "destructive" : "outline"}
            size="sm"
            onClick={toggleFailuresOnly}
            className="px-2 text-xs"
            aria-pressed={resultStatus === "down"}
            data-testid="results-failures-filter"
          >
            {t("checks:detail.results.filterFailures")}
          </Button>
          {observedRegions.length > 1 && (
            <div
              className="flex flex-wrap items-center gap-1"
              data-testid="results-region-filter"
            >
              <Button
                data-testid="results-region-chip-all"
                variant={effectiveRegion === undefined ? "default" : "outline"}
                size="sm"
                onClick={() => setRegion(undefined)}
                className="px-2 text-xs"
              >
                {t("checks:detail.results.filterAll")}
              </Button>
              {observedRegions.map((slug) => (
                <Button
                  key={slug}
                  variant={effectiveRegion === slug ? "default" : "outline"}
                  size="sm"
                  onClick={() => setRegion(slug)}
                  className="px-2 text-xs"
                  data-testid={`results-region-chip-${slug}`}
                >
                  {regionDisplayLabel(regions, slug)}
                </Button>
              ))}
            </div>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {archiveHint?.kind === "available" && !showArchived && (
          <Button
            variant="outline"
            size="sm"
            onClick={onShowArchived}
            data-testid="show-archived-results"
          >
            {t("checks:detail.archivedShow", { total: archiveHint.total })}
          </Button>
        )}
        {archiveHint?.kind === "tooMany" && (
          <p
            className="text-sm text-muted-foreground"
            data-testid="archived-results-too-many"
          >
            {t("checks:detail.archivedTooMany", {
              total: archiveHint.total,
              limit: ARCHIVE_MAX_RESULTS,
            })}
          </p>
        )}
        {(archiveHint?.kind === "none" || archivedProbeEmpty) && (
          <p
            className="text-sm text-muted-foreground"
            data-testid="archived-results-none"
          >
            {t("checks:detail.archivedNone")}
          </p>
        )}
        {tableRows && tableRows.length > 0 ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("checks:detail.results.time")}</TableHead>
                <TableHead>{t("checks:detail.results.status")}</TableHead>
                <TableHead>{t("checks:detail.results.duration")}</TableHead>
                <TableHead>{t("checks:detail.results.region")}</TableHead>
                <TableHead className="hidden sm:table-cell">
                  {t("checks:detail.results.failureReason")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {tableRows.map((result) => {
                // `output` is only requested for passive checks, so this is
                // always false elsewhere — no other type can be badged by
                // accident (spec 2026-09-02-04).
                const isEvaluationRow =
                  isPassiveCheck && isEvaluationOutput(result.output);

                return (
                  <TableRow
                    key={result.uid}
                    className={
                      result.uid ? "cursor-pointer hover:bg-muted/50" : ""
                    }
                    data-testid={`result-row-${result.uid}`}
                    onClick={() => {
                      if (!result.uid) return;
                      navigate({
                        to: "/orgs/$org/checks/$checkUid/results/$resultUid",
                        params: { org, checkUid, resultUid: result.uid },
                        search: { region: effectiveRegion },
                      });
                    }}
                  >
                    <TableCell
                      className={cn(
                        "text-sm",
                        isEvaluationRow && "text-muted-foreground",
                      )}
                    >
                      {result.periodStart
                        ? formatResultTime(result.periodStart)
                        : "-"}
                    </TableCell>
                    <TableCell>
                      {/* Wraps rather than truncates on a narrow screen: the
                          badge sits under the status badge instead of forcing
                          a horizontal scroll. */}
                      <div className="flex flex-wrap items-center gap-1">
                        <StatusBadge status={result.status} />
                        {isEvaluationRow && (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <Badge
                                variant="outline"
                                className="text-muted-foreground"
                                data-testid={`result-evaluation-badge-${result.uid}`}
                              >
                                {t("checks:detail.results.evaluationBadge")}
                              </Badge>
                            </TooltipTrigger>
                            <TooltipContent>
                              {t("checks:detail.results.evaluationTooltip")}
                            </TooltipContent>
                          </Tooltip>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="text-sm">
                      {result.durationMs !== undefined
                        ? `${Math.round(result.durationMs)}ms`
                        : "-"}
                    </TableCell>
                    <TableCell
                      className="text-sm"
                      data-testid="result-region-cell"
                    >
                      {result.region
                        ? (() => {
                            const slug = result.region;
                            return (
                              // A real <button> styled with badgeVariants (not
                              // <Badge>, which renders a plain <div> with no
                              // asChild/Slot support) — keeps the Badge look
                              // while being a genuine interactive element, with
                              // a hover/focus affordance signaling it's clickable.
                              <button
                                type="button"
                                className={cn(
                                  badgeVariants({ variant: "outline" }),
                                  "cursor-pointer transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                                )}
                                data-testid={`result-region-badge-${result.uid}`}
                                data-region={slug}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  setRegion(slug);
                                }}
                              >
                                {regionDisplayLabel(
                                  regions,
                                  slug,
                                )}
                              </button>
                            );
                          })()
                        : "-"}
                    </TableCell>
                    <TableCell
                      className="hidden sm:table-cell"
                      data-testid={`result-failure-reason-${result.uid}`}
                    >
                      {result.failureReason ? (
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <span
                              tabIndex={0}
                              onClick={(e) => e.stopPropagation()}
                              className="block max-w-[280px] truncate text-sm text-muted-foreground"
                            >
                              {result.failureReason}
                            </span>
                          </TooltipTrigger>
                          <TooltipContent className="max-w-[360px] whitespace-normal break-words">
                            {result.failureReason}
                          </TooltipContent>
                        </Tooltip>
                      ) : (
                        <span className="text-sm text-muted-foreground">–</span>
                      )}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        ) : (
          <p
            className="text-center py-6 text-muted-foreground"
            data-testid="results-empty"
          >
            {resultStatus === "down"
              ? t("checks:detail.results.noFailures")
              : t("checks:detail.noResultsAvailable")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
