import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { ExternalLink, Trash2 } from "lucide-react";
import { toast } from "sonner";
import {
  useAddIncidentTargets,
  useRemoveIncidentTarget,
  type IncidentDetail,
} from "@/api/hooks";
import { ApiError } from "@/api/client";
import { Button } from "@/components/ui/button";
import { TargetPickers } from "@/components/incidents/target-pickers";

/**
 * "Covers": the checks and check groups of a declared incident. While the
 * incident is open and the role can write, each target has a remove button
 * and two pickers add more (spec 2026-12-07-02).
 */
export function IncidentCovers({
  org,
  incident,
  canWrite,
}: {
  org: string;
  incident: IncidentDetail;
  canWrite: boolean;
}) {
  const { t } = useTranslation("incidents");
  const add = useAddIncidentTargets(org);
  const remove = useRemoveIncidentTarget(org);
  const targets = incident.targets ?? [];
  const editable = canWrite && incident.state === "active" && !!incident.uid;
  const failure = (e: unknown) =>
    toast.error(e instanceof ApiError ? e.detail || e.message : t("targets.failed"));

  const doAdd = async (body: { checks?: string[]; checkGroups?: string[] }) => {
    try {
      await add.mutateAsync({ uid: incident.uid!, ...body });
    } catch (e) {
      failure(e);
    }
  };

  const doRemove = async (targetUid: string) => {
    try {
      await remove.mutateAsync({ uid: incident.uid!, targetUid });
    } catch (e) {
      failure(e);
    }
  };

  return (
    <div data-testid="incident-covers">
      <div className="text-sm font-medium text-muted-foreground">
        {t("targets.covers")}
      </div>
      {targets.length === 0 ? (
        <div className="text-sm" data-testid="incident-covers-empty">
          {t("targets.none")}
        </div>
      ) : (
        <ul className="space-y-1">
          {targets.map((target) => (
            <li
              key={target.uid}
              className="flex items-center justify-between gap-2"
              data-testid="incident-target"
              data-target-slug={target.checkSlug || target.checkGroupSlug}
            >
              {target.checkUid ? (
                <Link
                  to="/orgs/$org/checks/$checkUid"
                  params={{ org, checkUid: target.checkUid }}
                  search={{ graphPeriod: undefined, graphFull: undefined, region: undefined }}
                  data-testid="incident-target-link"
                  className="inline-flex min-w-0 items-center gap-1 text-primary hover:underline"
                >
                  <span className="truncate">
                    {target.checkName || target.checkSlug || target.checkUid}
                  </span>
                  <ExternalLink className="h-3 w-3 shrink-0" />
                </Link>
              ) : (
                <Link
                  to="/orgs/$org/check-groups/$uid/edit"
                  params={{ org, uid: target.checkGroupUid ?? "" }}
                  data-testid="incident-target-link"
                  className="inline-flex min-w-0 items-center gap-1 text-primary hover:underline"
                >
                  <span className="truncate">
                    {target.checkGroupName || target.checkGroupSlug || target.checkGroupUid}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    ({t("targets.group")})
                  </span>
                </Link>
              )}
              {editable && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="shrink-0 text-destructive"
                  aria-label={t("targets.remove")}
                  disabled={remove.isPending}
                  onClick={() => doRemove(target.uid)}
                  data-testid="incident-target-remove"
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {editable && (
        <div className="mt-3 space-y-1" data-testid="incident-target-add">
          <TargetPickers
            org={org}
            excludeCheckUids={new Set(targets.flatMap((x) => (x.checkUid ? [x.checkUid] : [])))}
            excludeGroupUids={
              new Set(targets.flatMap((x) => (x.checkGroupUid ? [x.checkGroupUid] : [])))
            }
            disabled={add.isPending}
            onAddCheck={(uid) => doAdd({ checks: [uid] })}
            onAddGroup={(uid) => doAdd({ checkGroups: [uid] })}
            testIdPrefix="incident-target-add"
          />
        </div>
      )}
    </div>
  );
}
