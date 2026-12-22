import { useTranslation } from "react-i18next";
import { createFileRoute } from "@tanstack/react-router";
import { Loader2 } from "lucide-react";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { regionDisplayLabel } from "@/lib/region-label";
import { useSystemWorkers, useRegions, useVersion, type SystemWorker } from "@/api/hooks";
import { AgentSystemCell } from "@/components/shared/agent-system";
import { AgentVersionCell } from "@/components/shared/agent-version";

export const Route = createFileRoute("/orgs/$org/server/workers")({
  component: WorkersPage,
});

const KIND_LABEL: Record<SystemWorker["kind"], string> = {
  builtin: "server:workers.kindBuiltin",
  "system-agent": "server:workers.kindSystemAgent",
  "org-agent": "server:workers.kindOrgAgent",
};

function WorkersPage() {
  const { t } = useTranslation(["server"]);
  const { org } = Route.useParams();
  const { data: workers, isLoading } = useSystemWorkers();
  // Region defs are org-scoped, but the display label falls back to the raw
  // slug for anything unmatched (e.g. a shared system-agent cloud region),
  // so borrowing the current org's catalog for labeling is fine here.
  const { data: regionsData } = useRegions(org);
  const { data: versionData } = useVersion();

  return (
    <Card data-testid="workers-card">
      <CardHeader>
        <CardTitle>{t("server:workers.title")}</CardTitle>
        <CardDescription>{t("server:workers.description")}</CardDescription>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <div className="flex items-center justify-center py-12">
            <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
          </div>
        ) : !workers || workers.length === 0 ? (
          <p className="text-sm text-muted-foreground" data-testid="no-workers">
            {t("server:workers.empty")}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("server:workers.kind")}</TableHead>
                  <TableHead>{t("server:workers.org")}</TableHead>
                  <TableHead>{t("server:workers.name")}</TableHead>
                  <TableHead>{t("server:workers.region")}</TableHead>
                  <TableHead>{t("server:workers.version")}</TableHead>
<TableHead>{t("common:agentSystem.column")}</TableHead>
                  <TableHead>{t("server:workers.lastSeen")}</TableHead>
                  <TableHead>{t("server:workers.status")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {workers.map((worker) => (
                  <TableRow key={worker.uid} data-testid={`worker-row-${worker.uid}`}>
                    <TableCell>
                      <Badge
                        variant={worker.kind === "org-agent" ? "outline" : "secondary"}
                        data-testid={`worker-kind-${worker.uid}`}
                      >
                        {t(KIND_LABEL[worker.kind])}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-sm text-muted-foreground">
                      {worker.org ?? t("server:workers.noOrg")}
                    </TableCell>
                    <TableCell className="font-medium">{worker.name}</TableCell>
                    <TableCell>
                      <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
                        {regionDisplayLabel(regionsData?.regions, worker.region)}
                      </code>
                    </TableCell>
                    <TableCell>
                      <AgentVersionCell
                        agentVersion={worker.version}
                        serverVersion={versionData?.version}
                        pinned={worker.versionPinned}
                        selfUpdated={worker.selfUpdated}
                        imageVersion={worker.imageVersion}
                        runtime={worker.runtime}
                        supported={worker.versionSupported !== false}
                        outdated={worker.outdated}
                        minVersion={worker.minVersion}
                        data-testid={`worker-version-${worker.uid}`}
                      />
                    </TableCell>
                    <TableCell>
                      <AgentSystemCell
                        system={worker.system}
                        data-testid={`worker-system-${worker.uid}`}
                      />
                    </TableCell>
                    <TableCell className="text-sm text-muted-foreground">
                      {worker.lastSeenAt
                        ? new Date(worker.lastSeenAt).toLocaleString()
                        : t("server:workers.never")}
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={worker.online ? "default" : "warning"}
                        data-testid={`worker-status-${worker.uid}`}
                      >
                        {worker.online ? t("server:workers.online") : t("server:workers.offline")}
                      </Badge>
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
