import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { useKeepSampleChecks, useSampleChecks } from "@/api/hooks";
import { DeleteBulkDialog } from "@/components/checks/delete-bulk";
import { SamplesNotice, isPausedSample, liveSampleCount } from "@/components/checks/sample";
import { useAuth } from "@/contexts/AuthContext";

/**
 * The checks list's samples notice with its two actions (spec
 * 2026-12-16-22): "Remove the samples" opens the bulk delete on every sample
 * without the typed count, "Keep them" clears the marker on all of them.
 * Renders nothing while the org has no samples.
 */
export function ChecksSamplesSection({
  org,
  samplesCount,
  filterActive,
  onToggleFilter,
}: {
  org: string;
  /** The `samples` stat of the org. */
  samplesCount: number;
  filterActive: boolean;
  onToggleFilter: () => void;
}) {
  const { t } = useTranslation("checks");
  const { user } = useAuth();
  const [removeOpen, setRemoveOpen] = useState(false);
  const samples = useSampleChecks(org, samplesCount > 0);
  const keep = useKeepSampleChecks(org);

  // Same people as the bulk delete: a viewer, or a demo visitor (who may only
  // delete their own checks), does not get the buttons.
  const canManage = !!user && !user.roles?.includes("viewer") && !user.isDemo;
  const sampleChecks = samples.data ?? [];
  const sampleUids = sampleChecks.map((check) => check.uid);
  const paused = sampleChecks.filter(isPausedSample).length;

  const handleKeep = () => {
    keep.mutate(sampleUids, {
      onSuccess: () => {
        toast.success(t("samples.notice.kept"), {
          description: paused > 0 ? t("samples.notice.keptDisabled", { count: paused }) : undefined,
        });
      },
      onError: () => toast.error(t("samples.notice.keepFailed")),
    });
  };

  const count = liveSampleCount(samplesCount, samples.data);
  if (count <= 0) return null;

  return (
    <>
      <SamplesNotice
        count={count}
        paused={paused}
        filterActive={filterActive}
        canManage={canManage}
        busy={keep.isPending || samples.isLoading || sampleUids.length === 0}
        onToggleFilter={onToggleFilter}
        onRemove={() => setRemoveOpen(true)}
        onKeep={handleKeep}
      />
      <DeleteBulkDialog
        org={org}
        checkUids={sampleUids}
        open={removeOpen}
        onOpenChange={setRemoveOpen}
        onDeleted={() => {}}
        skipTypedConfirmation
      />
    </>
  );
}
