import { useState } from "react";
import { useTranslation } from "react-i18next";
import { createFileRoute, Link } from "@tanstack/react-router";
import { ArrowLeft, RefreshCw, StopCircle } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Progress } from "@/components/ui/progress";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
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
import {
  useDiscoveryScan,
  useListDiscoveredChecks,
  useCancelScan,
} from "@/api/hooks";
import { DiscoveredChecksPanel } from "@/components/discovery/discovered-checks-panel";
import { DiscoveryStateTabs } from "@/components/discovery/discovered-groups";

// The tabs of a scan: what it suggests (new and promoted), and what an admin
// dismissed, which Restore brings back (spec 2026-12-19-04).
const SCAN_TABS = ["suggested", "dismissed"] as const;
type ScanTab = (typeof SCAN_TABS)[number];

export const Route = createFileRoute("/orgs/$org/organization/discovery/$jobUid/")({
  component: ScanDetailPage,
});

function statusBadgeVariant(status: string): "default" | "secondary" | "destructive" | "outline" {
  switch (status) {
    case "success": return "default";
    case "running": return "secondary";
    case "failed": return "destructive";
    default: return "outline";
  }
}

function ScanDetailPage() {
  const { t } = useTranslation("discovery");
  const { org, jobUid } = Route.useParams();
  const { data: scanData, isLoading: scanLoading, refetch: refetchScan } = useDiscoveryScan(org, jobUid);
  const scan = scanData?.scan;
  const progress = scanData?.progress;

  const displayStatus = progress?.derivedStatus ?? scan?.status ?? "pending";
  const isRefreshing = displayStatus === "pending" || displayStatus === "running";

  const { data: checks, isLoading: checksLoading, refetch: refetchChecks } =
    useListDiscoveredChecks(org, { jobUid }, isRefreshing);
  const { data: dismissedChecks, refetch: refetchDismissed } =
    useListDiscoveredChecks(org, { jobUid, state: "dismissed" });
  const cancelScan = useCancelScan(org);

  const [tab, setTab] = useState<ScanTab>("suggested");
  const [confirmStop, setConfirmStop] = useState(false);

  const isLoading = scanLoading || checksLoading;
  const canStop = isRefreshing && scan?.type === "network_discovery_plan";
  const refetchRows = () => {
    void refetchChecks();
    void refetchDismissed();
  };

  const handleStop = () => {
    cancelScan.mutate(jobUid, {
      onSuccess: () => {
        toast.success(t("scanStopped"));
        setConfirmStop(false);
        void refetchScan();
      },
      onError: () => toast.error(t("stopScanFailed")),
    });
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex items-center gap-3">
          <div>
            <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">{t("scanDetails")}</h1>
            {scan && (
              <div className="flex items-center gap-2 mt-1">
                <Badge variant={statusBadgeVariant(displayStatus)}>
                  {t(`scanStatus.${displayStatus}`, displayStatus)}
                </Badge>
                <span
                  className="text-xs text-muted-foreground font-mono"
                  data-testid="discovery-scan-uid"
                >
                  {scan.uid}
                </span>
              </div>
            )}
            {progress?.region && (
              <p
                className="mt-1 text-xs text-muted-foreground"
                data-testid="discovery-scan-region"
              >
                {t("runsFrom", { region: progress.region })}
              </p>
            )}
          </div>
        </div>
        <div className="flex items-center gap-2">
          <Button asChild variant="ghost" size="icon" aria-label={t("back")}>
            <Link to="/orgs/$org/organization/discovery" params={{ org }}>
              <ArrowLeft className="h-4 w-4" />
            </Link>
          </Button>
          {canStop && (
            <Button
              variant="destructive"
              size="sm"
              onClick={() => setConfirmStop(true)}
              disabled={cancelScan.isPending}
            >
              <StopCircle className="h-4 w-4 mr-1" />
              {t("stopScan")}
            </Button>
          )}
          <Button
            variant="outline"
            onClick={() => { void refetchScan(); refetchRows(); }}
            disabled={isLoading}
            aria-label={t("refresh")}
          >
            <RefreshCw className={`h-4 w-4 sm:mr-2 ${isRefreshing ? "animate-spin" : ""}`} />
            <span
              className="hidden sm:inline"
              data-testid="discovery-refresh-label"
            >
              {t("refresh")}
            </span>
          </Button>
        </div>
      </div>

      {progress && progress.totalChunks > 0 && (
        <Card>
          <CardHeader className="pb-2">
            <div className="flex items-center justify-between gap-2">
              <CardTitle className="text-sm">{t("progress")}</CardTitle>
              <span
                className="text-xs text-muted-foreground"
                data-testid="discovery-chunks-progress"
              >
                {t("chunksProgress", {
                  completed: progress.completedChunks + progress.failedChunks,
                  total: progress.totalChunks,
                })}
              </span>
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <Progress
              value={progress.completedChunks + progress.failedChunks}
              max={progress.totalChunks}
            />
            <p className="text-xs text-muted-foreground">
              {t("groupsFound", { count: progress.groupCount })} ·{" "}
              {t("checksFound", { count: progress.checkCount })}
            </p>
            {progress.failedChunks > 0 && (
              <p
                className="text-xs text-destructive"
                data-testid="discovery-failed-chunks"
              >
                {t("failedChunks", { count: progress.failedChunks })}
                {progress.lastErrorCode
                  ? ` · ${t(`chunkError.${progress.lastErrorCode}`, {
                      defaultValue: progress.lastErrorCode,
                    })}`
                  : ""}
              </p>
            )}
          </CardContent>
        </Card>
      )}

      {progress?.region && (
        <p className="text-xs text-muted-foreground" data-testid="discovery-promote-region-note">
          {t("promoteRegionNote", { region: progress.region })}
        </p>
      )}

      <DiscoveredChecksPanel
        key={tab}
        org={org}
        jobUid={jobUid}
        rows={(tab === "dismissed" ? dismissedChecks : checks) ?? []}
        isLoading={isLoading}
        onChanged={refetchRows}
        emptyTitle={t("suggestedChecks")}
        emptyDescription={tab === "dismissed" ? t("noDismissed") : t("noChecksDescription")}
        heading={
          <div className="space-y-2">
            <h2 className="text-lg font-semibold">{t("suggestedChecks")}</h2>
            <DiscoveryStateTabs
              states={SCAN_TABS}
              counts={{ suggested: checks?.length ?? 0, dismissed: dismissedChecks?.length ?? 0 }}
              value={tab}
              onValueChange={setTab}
            />
          </div>
        }
      />

      <AlertDialog open={confirmStop} onOpenChange={setConfirmStop}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("stopScan")}?</AlertDialogTitle>
            <AlertDialogDescription>{t("stopScanConfirm")}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={handleStop}>{t("stopScan")}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
