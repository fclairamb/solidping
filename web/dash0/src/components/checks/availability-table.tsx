import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useCheckAvailability } from "@/api/hooks";
import type { CheckAvailabilityPeriod } from "@/api/hooks";
import { mapAvailabilityRow, selectAvailabilityRows } from "@/lib/availability-rows";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Skeleton } from "@/components/ui/skeleton";

interface AvailabilityTableProps {
  org: string;
  checkUid: string;
  refetchInterval?: number;
}

// The period tokens we ask the server for, in display order (shortest window
// first), with their label key. The server measures each window; the client
// does no availability math.
const PERIOD_ROWS: {
  token: string;
  labelKey: "last1h" | "last24h" | "last7" | "last30" | "last90" | "last365";
  shortLabel: string;
}[] = [
  { token: "1h", labelKey: "last1h", shortLabel: "1h" },
  { token: "24h", labelKey: "last24h", shortLabel: "24h" },
  { token: "7d", labelKey: "last7", shortLabel: "7d" },
  { token: "30d", labelKey: "last30", shortLabel: "30d" },
  { token: "90d", labelKey: "last90", shortLabel: "90d" },
  { token: "365d", labelKey: "last365", shortLabel: "1y" },
];

const PERIODS_PARAM = PERIOD_ROWS.map((p) => p.token).join(",");

export function AvailabilityTable({
  org,
  checkUid,
  refetchInterval,
}: AvailabilityTableProps) {
  const { t } = useTranslation("checks");

  const tableRefetchInterval = Math.max(refetchInterval ?? 60_000, 60_000);

  const { data, isLoading } = useCheckAvailability(org, checkUid, PERIODS_PARAM, {
    refetchInterval: tableRefetchInterval,
  });

  // Index the server's periods by token so each display row reads straight from
  // the matching measurement (no recomputation client-side).
  const byToken = useMemo(() => {
    const map = new Map<string, CheckAvailabilityPeriod>();
    for (const p of data?.data ?? []) map.set(p.period, p);
    return map;
  }, [data]);

  if (isLoading) {
    return (
      <Card>
        <CardHeader>
          {/* CardTitle renders an h3, which skips from the page h1; use an
              h2 with the same classes for card titles on this page. */}
          <h2 className="font-semibold leading-none tracking-tight">
            {t("detail.availability.title")}
          </h2>
        </CardHeader>
        <CardContent>
          <Skeleton className="h-48 w-full" />
        </CardContent>
      </Card>
    );
  }

  return (
    <Card data-testid="availability-card">
      <CardHeader>
        <h2 className="font-semibold leading-none tracking-tight">
          {t("detail.availability.title")}
        </h2>
      </CardHeader>
      <CardContent>
        <Table
          scrollContainerProps={{
            // The table is wider than a 390px phone: make the scroll region
            // keyboard-operable (WCAG 2.1 SC 2.1.1 / axe scrollable-region-
            // focusable) and expose it as a named landmark.
            tabIndex: 0,
            role: "region",
            "aria-label": t("detail.availability.title"),
            className:
              "rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background",
          }}
        >
          <TableHeader>
            <TableRow>
              <TableHead data-testid="availability-head-time-period">
                {t("detail.availability.timePeriod")}
              </TableHead>
              <TableHead>{t("detail.availability.availability")}</TableHead>
              <TableHead data-testid="availability-head-downtime">
                {t("detail.availability.downtime")}
              </TableHead>
              {/* Outages only: availability is computed from outages, so the
                  count next to it must not mix in degraded incidents. */}
              <TableHead data-testid="availability-head-outages">
                {t("detail.availability.outages")}
              </TableHead>
              <TableHead>{t("detail.availability.longestOutage")}</TableHead>
              <TableHead>{t("detail.availability.avgOutage")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {selectAvailabilityRows(
              PERIOD_ROWS.map((row) => byToken.get(row.token)),
            ).map(({ index, collapsed }) => {
              const row = PERIOD_ROWS[index];
              const view = mapAvailabilityRow(byToken.get(row.token));
              // A collapsed row stands for the whole monitored history (all the
              // longer windows measure the same span), so it gets its own label
              // and the short form shows the actual days of data, not "1y".
              const label = collapsed
                ? t("detail.availability.sinceCreation")
                : t(`detail.availability.${row.labelKey}`);
              const shortLabel = collapsed
                ? view.monitoredHours != null
                  ? `${view.monitoredHours}h`
                  : `${view.monitoredDays ?? 1}d`
                : row.shortLabel;

              return (
                <TableRow key={row.token} data-testid={`availability-row-${row.token}`}>
                  <TableCell className="font-medium">
                    <span className="sm:hidden">{shortLabel}</span>
                    <span
                      className="hidden sm:inline"
                      data-testid="availability-row-label"
                    >
                      {label}
                    </span>
                    {collapsed &&
                      (view.monitoredDays != null || view.monitoredHours != null) && (
                        <span
                          className="block text-xs text-muted-foreground"
                          data-testid="availability-monitored"
                        >
                          {view.monitoredHours != null
                            ? t("detail.availability.monitoredHours", {
                                hours: view.monitoredHours,
                              })
                            : t("detail.availability.monitored", {
                                days: view.monitoredDays,
                              })}
                        </span>
                      )}
                  </TableCell>
                  <TableCell data-testid="availability-value">
                    {view.availabilityText}
                    {view.unmeasuredText && (
                      <span
                        className="block text-xs text-amber-600 dark:text-amber-400"
                        data-testid="availability-unmeasured"
                      >
                        {t("detail.availability.unmeasured", {
                          duration: view.unmeasuredText,
                        })}
                      </span>
                    )}
                  </TableCell>
                  <TableCell data-testid="availability-downtime">
                    {view.downtimeText}
                  </TableCell>
                  <TableCell>{view.incidentCount}</TableCell>
                  <TableCell data-testid="availability-longest">
                    {view.longestText ?? t("detail.availability.none")}
                  </TableCell>
                  <TableCell data-testid="availability-average">
                    {view.averageText ?? t("detail.availability.none")}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}
