import { useEffect, useState } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import type { IncidentDetail } from "@/api/hooks";
import { formatDuration, formatResultTime } from "@/lib/check-detail-format";
import {
  incidentKindTextClass,
  incidentRowClass,
  incidentStateLabel,
} from "@/lib/incident-kind";
import { cn } from "@/lib/utils";
import { Badge } from "@/components/ui/badge";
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
import { IncidentKindChip } from "@/components/shared/incident-kind-chip";

// Rows shown in the "Recent Incidents" card; the underlying query fetches more
// (chart bands and the stat total need the full list).
const RECENT_INCIDENTS_LIMIT = 10;

function IncidentDuration({ incident }: { incident: IncidentDetail }) {
  const { t } = useTranslation("checks");
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (incident.state === "active" && !incident.resolvedAt) {
      const interval = setInterval(() => setNow(Date.now()), 1000);
      return () => clearInterval(interval);
    }
  }, [incident.state, incident.resolvedAt]);

  if (incident.startedAt && incident.resolvedAt) {
    return formatDuration(
      new Date(incident.resolvedAt).getTime() -
        new Date(incident.startedAt).getTime(),
    );
  }
  if (incident.startedAt) {
    return (
      formatDuration(now - new Date(incident.startedAt).getTime()) +
      " " +
      t("detail.ongoing")
    );
  }
  return "-";
}

/**
 * The "Recent incidents" card of the check detail page: the latest incidents
 * of the check, newest first, with a link to the full list. Renders nothing
 * when the check has no incident.
 */
export function CheckRecentIncidentsCard({
  org,
  checkUid,
  incidents,
}: {
  org: string;
  /** The check's resolved uid (the incidents list filters by uid only). */
  checkUid: string | undefined;
  incidents: IncidentDetail[] | undefined;
}) {
  const { t } = useTranslation(["checks", "common"]);
  const navigate = useNavigate();

  if (!incidents || incidents.length === 0) return null;

  return (
    <Card data-testid="recent-incidents-card">
      <CardHeader>
        <h2 className="font-semibold leading-none tracking-tight">{t("checks:detail.recentIncidents")}</h2>
        <CardDescription>
          {t("checks:detail.recentIncidentsDescription")}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("checks:detail.incidents.id")}</TableHead>
              <TableHead>{t("checks:detail.incidents.started")}</TableHead>
              <TableHead>{t("checks:detail.incidents.state")}</TableHead>
              <TableHead>{t("checks:detail.incidents.duration")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {[...incidents]
              .sort(
                (a, b) =>
                  new Date(b.startedAt ?? 0).getTime() -
                  new Date(a.startedAt ?? 0).getTime(),
              )
              .slice(0, RECENT_INCIDENTS_LIMIT)
              .map((incident) => (
                <TableRow
                  key={incident.uid}
                  className={cn(
                    "transition-colors",
                    incidentRowClass(incident.state, incident.kind),
                    incident.uid && "cursor-pointer",
                  )}
                  data-testid={`incident-row-${incident.uid}`}
                  onClick={() => {
                    if (!incident.uid) return;
                    navigate({
                      to: "/orgs/$org/incidents/$incidentUid",
                      params: { org, incidentUid: incident.uid },
                    });
                  }}
                >
                  <TableCell className="text-sm">
                    {incident.number && incident.uid ? (
                      <Link
                        to="/orgs/$org/incidents/$incidentUid"
                        params={{ org, incidentUid: incident.uid }}
                        onClick={(e) => e.stopPropagation()}
                        className="font-mono text-xs text-muted-foreground font-semibold px-1.5 py-0.5 rounded bg-muted shrink-0 hover:text-foreground transition-colors"
                        data-testid="incident-number"
                      >
                        #{incident.number}
                      </Link>
                    ) : (
                      "-"
                    )}
                  </TableCell>
                  <TableCell className="text-sm">
                    {incident.startedAt
                      ? formatResultTime(incident.startedAt)
                      : "-"}
                  </TableCell>
                  <TableCell>
                    <div className="flex flex-wrap items-center gap-1">
                      <IncidentKindChip
                        kind={incident.kind}
                        state={incident.state}
                      />
                      <Badge
                        variant={
                          incident.state === "active"
                            ? "outline"
                            : "secondary"
                        }
                        className={cn(
                          incident.state === "active" &&
                            incidentKindTextClass(incident.kind),
                        )}
                        data-testid="incident-state"
                      >
                        {incidentStateLabel(t, incident.state)}
                      </Badge>
                      {incident.source === "declared" && (
                        <Badge
                          variant="outline"
                          className="text-xs"
                          data-testid="incident-declared-badge"
                        >
                          {t("incidents:detail.declared")}
                        </Badge>
                      )}
                      {incident.pagingSuppressed && (
                        <Badge variant="outline" className="text-xs">
                          {t("incidents:rollup.rolledUpBadge")}
                        </Badge>
                      )}
                    </div>
                  </TableCell>
                  <TableCell className="text-sm">
                    <IncidentDuration incident={incident} />
                  </TableCell>
                </TableRow>
              ))}
          </TableBody>
        </Table>
        {incidents.length > RECENT_INCIDENTS_LIMIT && checkUid && (
          <div className="mt-3 text-sm">
            <Link
              to="/orgs/$org/incidents"
              params={{ org }}
              search={{
                checkUid,
                state: "all",
                showSuppressed: undefined,
              }}
              className="text-primary hover:underline"
              data-testid="recent-incidents-view-all"
            >
              {t("checks:detail.incidents.viewAll")}
            </Link>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
