// Discovery on the check page (spec 2026-12-19-04):
// - a source check (discovery on): what its listings found, the checks that
//   depend on it, and "Discover now" for an admin;
// - a promoted check (the `discovery` object of spec 2026-12-19-03): where it
//   comes from and whether discovery keeps it in step;
// - the "Gone from source" banner, rendered by the check header so its
//   actions reuse the header's pause and delete confirmations.
import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { Pause, Radar, SearchX, Trash2 } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { TimeAgo, TimeAgoOrDash } from "@/components/ui/time-ago";
import { CheckStatusBadge } from "@/components/checks/sample";
import {
  LastListing,
  ListingStateBadge,
  useRegionLabel,
} from "@/components/discovery/from-checks-card";
import { useDiscoverNow } from "@/components/discovery/use-discover-now";
import {
  useCheck,
  useChecksByUids,
  useDiscoverySources,
  useListDiscoveredChecks,
  type Check,
} from "@/api/hooks";
import { useAuth } from "@/contexts/AuthContext";
import { discoverySettingsFrom, sumCounts } from "@/lib/discovery-from-checks";
import { ListingSchedule } from "@/components/discovery/listing-schedule";

/** The fields of a promoted check discovery owns, as words. */
function useFieldLabel() {
  const { t } = useTranslation("discovery");
  return (field: string) => t(`promotedCard.fields.${field}`, { defaultValue: field });
}

/** checkLabel names a check by its name, slug or uid. */
function checkLabel(check: Pick<Check, "name" | "slug" | "uid"> | undefined, fallback: string): string {
  return check?.name || check?.slug || fallback;
}

/** SourceDiscoveryCard is the Discovery card of a check with discovery on (admins). */
export function SourceDiscoveryCard({ org, check }: { org: string; check: Check }) {
  const { t } = useTranslation("discovery");
  const { user } = useAuth();
  const isAdmin = Boolean(user?.isAdmin);
  const on = discoverySettingsFrom(check.config).enabled;
  const regionLabel = useRegionLabel();

  const { data: sources, refetch: refetchSources } = useDiscoverySources(org, {
    checkUid: check.uid,
    enabled: on && isAdmin,
  });
  const { data: dependents, refetch: refetchDependents } = useListDiscoveredChecks(
    org,
    { sourceCheckUid: check.uid, state: "promoted,gone" },
    false,
    on && isAdmin,
  );
  const refresh = useCallback(() => {
    void refetchSources();
    void refetchDependents();
  }, [refetchSources, refetchDependents]);
  const pollSources = useCallback(() => void refetchSources(), [refetchSources]);
  const source = sources?.[0];
  const { discoverNow, isPending, waiting } = useDiscoverNow(
    org,
    check.uid,
    source?.regions,
    pollSources,
    refresh,
  );

  const promoted = (on && isAdmin ? dependents : undefined) ?? [];
  const promotedUids = promoted
    .map((row) => row.promotedToCheckUid)
    .filter((uid): uid is string => !!uid);
  const promotedChecks = useChecksByUids(org, promotedUids);

  if (!on || !isAdmin) return null;

  const counts = sumCounts(source?.regions ?? []);
  const listed = (source?.regions ?? []).reduce((sum, r) => sum + (r.itemCount ?? 0), 0);

  return (
    <Card data-testid="check-discovery-source-card">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <h2 className="flex items-center gap-2 font-semibold leading-none tracking-tight">
          <Radar className="h-5 w-5" />
          {t("sourceCard.title")}
        </h2>
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild variant="outline" size="sm" data-testid="check-discovery-suggestions-button">
            <Link
              to="/orgs/$org/organization/discovery/checks/$checkUid"
              params={{ org, checkUid: check.uid }}
              data-testid="check-discovery-suggestions-link"
            >
              {t("sourceCard.suggestions")}
            </Link>
          </Button>
          <Button
            size="sm"
            onClick={discoverNow}
            disabled={isPending || waiting}
            data-testid="check-discovery-discover-now"
          >
            <Radar className={`mr-1 h-4 w-4 ${waiting ? "animate-pulse" : ""}`} />
            {waiting ? t("discoverNow.listing") : t("discoverNow.button")}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <ListingSchedule
          config={check.config}
          className="block text-sm text-muted-foreground"
          data-testid="check-discovery-schedule-label"
        />
        <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
          {(
            [
              ["listed", listed],
              ["new", counts.new],
              ["promoted", counts.promoted],
              ["gone", counts.gone],
            ] as const
          ).map(([key, value]) => (
            <div key={key} data-testid={`check-discovery-count-${key}`}>
              <dt className="text-xs text-muted-foreground">{t(`sourceCard.counts.${key}`)}</dt>
              <dd className="text-lg font-semibold tabular-nums" data-testid={`check-discovery-count-${key}-value`}>
                {value}
              </dd>
            </div>
          ))}
        </dl>
        <ul className="space-y-1 text-sm">
          {(source?.regions ?? []).map((region) => (
            <li
              key={region.region}
              className="flex flex-wrap items-center gap-x-2 gap-y-1"
              data-testid="check-discovery-region"
            >
              <span className="text-muted-foreground">
                {t("sourceCard.lastListing", { region: regionLabel(region.region) })}
              </span>
              <LastListing region={region} />
              <ListingStateBadge region={region} />
            </li>
          ))}
        </ul>

        <div className="space-y-2">
          <h3 className="text-sm font-medium">{t("sourceCard.dependents")}</h3>
          {promoted.length === 0 ? (
            <p className="text-sm text-muted-foreground" data-testid="check-discovery-no-dependents">
              {t("sourceCard.noDependents")}
            </p>
          ) : (
            <ul className="divide-y rounded-md border text-sm">
              {promoted.map((row) => {
                const uid = row.promotedToCheckUid ?? "";
                const dependent = promotedChecks[promotedUids.indexOf(uid)]?.data;
                return (
                  <li
                    key={row.uid}
                    className="flex flex-wrap items-center justify-between gap-2 p-2"
                    data-testid="check-discovery-dependent"
                    data-check-uid={uid}
                  >
                    <Link
                      to="/orgs/$org/checks/$checkUid"
                      params={{ org, checkUid: uid }}
                      className="min-w-0 truncate font-medium hover:underline"
                      data-testid="check-discovery-dependent-link"
                    >
                      {checkLabel(dependent, row.name)}
                    </Link>
                    <div className="flex flex-wrap items-center gap-2">
                      {row.goneAt && (
                        <Badge variant="destructive" data-testid="check-discovery-dependent-gone">
                          {t("sourceCard.goneSince")} <TimeAgo date={row.goneAt} />
                        </Badge>
                      )}
                      {dependent && <CheckStatusBadge check={dependent} />}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

/** PromotedDiscoveryCard is the Discovery card of a check promoted from a source. */
export function PromotedDiscoveryCard({ org, check }: { org: string; check: Check }) {
  const { t } = useTranslation("discovery");
  const fieldLabel = useFieldLabel();
  const discovery = check.discovery;
  const { data: sourceCheck } = useCheck(org, discovery?.sourceCheckUid ?? "");
  if (!discovery) return null;

  const edited = discovery.handEdited ?? [];
  const reconcileError = discovery.reconcileError;

  return (
    <Card data-testid="check-discovery-promoted-card">
      <CardHeader>
        <h2 className="flex items-center gap-2 font-semibold leading-none tracking-tight">
          <Radar className="h-5 w-5" />
          {t("promotedCard.title")}
        </h2>
      </CardHeader>
      <CardContent>
        <dl className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-xs text-muted-foreground">{t("promotedCard.foundBy")}</dt>
            <dd>
              <Link
                to="/orgs/$org/checks/$checkUid"
                params={{ org, checkUid: discovery.sourceCheckUid }}
                className="font-medium text-primary hover:underline"
                data-testid="check-discovery-found-by"
              >
                {checkLabel(sourceCheck, discovery.sourceCheckUid)}
              </Link>
            </dd>
          </div>
          {discovery.relation && (
            <div>
              <dt className="text-xs text-muted-foreground">{t("relation.label")}</dt>
              <dd data-testid="check-discovery-relation" data-relation={discovery.relation}>
                {t(`relation.${discovery.relation}`)}
              </dd>
            </div>
          )}
          <div>
            <dt className="text-xs text-muted-foreground">{t("promotedCard.lastSeen")}</dt>
            <dd data-testid="check-discovery-last-seen">
              <TimeAgoOrDash date={discovery.lastSeenAt} />
            </dd>
          </div>
          <div>
            <dt className="text-xs text-muted-foreground">{t("promotedCard.inStep")}</dt>
            <dd data-testid="check-discovery-in-step" data-hand-edited={edited.join(",")}>
              {edited.length === 0
                ? t("promotedCard.keptInStep")
                : t("promotedCard.notUpdated", { fields: edited.map(fieldLabel).join(", ") })}
            </dd>
          </div>
        </dl>
        {reconcileError && (
          <Alert variant="warning" className="mt-3" data-testid="check-discovery-reconcile-error">
            <AlertDescription>
              {reconcileError === "managed"
                ? t("promotedCard.managed")
                : t("promotedCard.reconcileError", { message: reconcileError })}
            </AlertDescription>
          </Alert>
        )}
      </CardContent>
    </Card>
  );
}

/**
 * GoneFromSourceAlert is the banner of a check its source no longer lists.
 * Pause and Delete reuse the confirmations of the check header.
 */
export function GoneFromSourceAlert({
  org,
  check,
  canEdit,
  busy,
  onPause,
  onDelete,
}: {
  org: string;
  check: Check;
  canEdit: boolean;
  busy?: boolean;
  onPause: () => void;
  onDelete: () => void;
}) {
  const { t } = useTranslation("discovery");
  const discovery = check.discovery;
  const { data: sourceCheck } = useCheck(org, discovery?.goneAt ? discovery.sourceCheckUid : "");
  if (!discovery?.goneAt) return null;
  const goneAfter = discoverySettingsFrom(sourceCheck?.config).goneAfter;

  return (
    <Alert variant="warning" data-testid="check-gone-from-source">
      <SearchX />
      <AlertTitle>{t("gone.title")}</AlertTitle>
      <AlertDescription className="space-y-2">
        <p>
          {t("gone.descriptionPrefix")}{" "}
          <Link
            to="/orgs/$org/checks/$checkUid"
            params={{ org, checkUid: discovery.sourceCheckUid }}
            className="font-medium text-primary hover:underline"
            data-testid="check-gone-source-link"
          >
            {checkLabel(sourceCheck, discovery.sourceCheckUid)}
          </Link>{" "}
          {t("gone.description", { count: goneAfter })}{" "}
          <span data-testid="check-gone-since">
            (<TimeAgo date={discovery.missingSince ?? discovery.goneAt} />)
          </span>
        </p>
        <p data-testid="check-gone-effect">{check.enabled ? t("gone.keepsRunning") : t("gone.paused")}</p>
        {canEdit && (
          <div className="flex flex-wrap gap-2 pt-1">
            {check.enabled && (
              <Button size="sm" variant="outline" onClick={onPause} disabled={busy} data-testid="check-gone-pause">
                <Pause className="mr-2 h-4 w-4" />
                {t("gone.pause")}
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={onDelete} data-testid="check-gone-delete">
              <Trash2 className="mr-2 h-4 w-4" />
              {t("gone.delete")}
            </Button>
          </div>
        )}
      </AlertDescription>
    </Alert>
  );
}

/** GoneFromSourceBadge marks a row of the checks list gone from its source. */
export function GoneFromSourceBadge({ className }: { className?: string }) {
  const { t } = useTranslation("discovery");
  return (
    <Badge variant="destructive" className={className} data-testid="check-gone-badge">
      {t("gone.badge")}
    </Badge>
  );
}

/**
 * ChecksGoneFromSourceFilter narrows the checks list to the checks their
 * source no longer lists (`?goneFromSource=true`), and says so when on.
 */
export function ChecksGoneFromSourceFilter({
  active,
  onToggle,
}: {
  active: boolean;
  onToggle: () => void;
}) {
  const { t } = useTranslation("discovery");
  if (active) {
    return (
      <Alert className="w-full" data-testid="checks-gone-notice">
        <SearchX />
        <AlertDescription className="flex flex-wrap items-center gap-2">
          <span>{t("gone.listNotice")}</span>
          <Button variant="link" className="h-auto p-0" onClick={onToggle} data-testid="checks-gone-show-all">
            {t("gone.showAll")}
          </Button>
        </AlertDescription>
      </Alert>
    );
  }
  return (
    <Button variant="link" className="h-auto p-0 text-sm" onClick={onToggle} data-testid="checks-gone-filter">
      <SearchX className="mr-1 h-4 w-4" />
      {t("gone.filter")}
    </Button>
  );
}
