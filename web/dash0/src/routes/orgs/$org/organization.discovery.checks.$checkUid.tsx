import { useCallback, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { createFileRoute, Link } from "@tanstack/react-router";
import { ArrowLeft, ExternalLink, Radar } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { CheckTypeBadge } from "@/components/shared/check-type-identity";
import {
  useCheck,
  useDiscoverySources,
  useListDiscoveredChecks,
  type DiscoveredCheckState,
} from "@/api/hooks";
import { DiscoveredChecksPanel } from "@/components/discovery/discovered-checks-panel";
import { DiscoveryStateTabs } from "@/components/discovery/discovered-groups";
import {
  LastListing,
  ListingStateBadge,
  useRegionLabel,
} from "@/components/discovery/from-checks-card";
import { useDiscoverNow } from "@/components/discovery/use-discover-now";
import { ListingSchedule } from "@/components/discovery/listing-schedule";
import { DISCOVERED_STATES, sumCounts } from "@/lib/discovery-from-checks";

// The suggestions of a check (spec 2026-12-19-04): what a check with
// discovery on found, by state, built on the grouped table of a scan. Under
// organization/, so the admin guard of that section applies.
export const Route = createFileRoute("/orgs/$org/organization/discovery/checks/$checkUid")({
  component: CheckSuggestionsPage,
});

function CheckSuggestionsPage() {
  const { t } = useTranslation("discovery");
  const { org, checkUid } = Route.useParams();
  const regionLabel = useRegionLabel();
  const [tab, setTab] = useState<DiscoveredCheckState>("new");

  const { data: check } = useCheck(org, checkUid);
  const { data: sources, refetch: refetchSources } = useDiscoverySources(org, { checkUid });
  const source = sources?.[0];
  const counts = sumCounts(source?.regions ?? []);

  const {
    data: rows,
    isLoading,
    refetch: refetchRows,
  } = useListDiscoveredChecks(org, { sourceCheckUid: checkUid, state: tab });

  const refresh = useCallback(() => {
    void refetchRows();
    void refetchSources();
  }, [refetchRows, refetchSources]);
  const pollSources = useCallback(() => void refetchSources(), [refetchSources]);

  const { discoverNow, isPending, waiting } = useDiscoverNow(
    org,
    checkUid,
    source?.regions,
    pollSources,
    refresh,
  );

  const name = check?.name || source?.check.name || check?.slug || checkUid;
  useDocumentTitle(t("suggestions.title", { name }));
  const type = check?.type ?? source?.check.type;

  return (
    <div className="space-y-4" data-testid="discovery-check-suggestions">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Radar className="h-5 w-5 shrink-0 text-muted-foreground" />
            <h1
              className="min-w-0 truncate text-xl font-semibold tracking-tight sm:text-2xl"
              data-testid="discovery-source-title"
            >
              {t("suggestions.title", { name })}
            </h1>
            {type && <CheckTypeBadge type={type} />}
          </div>
          {check && (
            <ListingSchedule
              config={check.config}
              className="text-sm text-muted-foreground"
              data-testid="discovery-source-schedule"
            />
          )}
          {source ? (
            <ul className="space-y-1 text-sm" data-testid="discovery-source-regions">
              {source.regions.map((region) => (
                <li
                  key={region.region}
                  className="flex flex-wrap items-center gap-x-2 gap-y-1"
                  data-testid="discovery-source-region-line"
                  data-region={region.region}
                >
                  <span className="text-muted-foreground">
                    {t("runsFrom", { region: regionLabel(region.region) })}
                  </span>
                  <span aria-hidden="true">·</span>
                  <LastListing region={region} />
                  <ListingStateBadge region={region} />
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-sm text-muted-foreground" data-testid="discovery-source-off">
              {t("suggestions.off")}
            </p>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild variant="ghost" size="icon" aria-label={t("back")} data-testid="discovery-suggestions-back-button">
            <Link
              to="/orgs/$org/organization/discovery"
              params={{ org }}
              data-testid="discovery-suggestions-back"
            >
              <ArrowLeft className="h-4 w-4" />
            </Link>
          </Button>
          <Button asChild variant="outline" data-testid="discovery-open-check-button">
            <Link
              to="/orgs/$org/checks/$checkUid"
              params={{ org, checkUid }}
              data-testid="discovery-open-check"
            >
              <ExternalLink className="mr-1 h-4 w-4" />
              {t("suggestions.openCheck")}
            </Link>
          </Button>
          {source && (
            <Button
              onClick={discoverNow}
              disabled={isPending || waiting}
              data-testid="discovery-discover-now"
            >
              <Radar className={`mr-1 h-4 w-4 ${waiting ? "animate-pulse" : ""}`} />
              {waiting ? t("discoverNow.listing") : t("discoverNow.button")}
            </Button>
          )}
        </div>
      </div>

      <DiscoveredChecksPanel
        key={tab}
        org={org}
        rows={rows ?? []}
        isLoading={isLoading}
        onChanged={refresh}
        emptyTitle={t(`suggestions.empty.${tab}`)}
        emptyDescription={t("suggestions.emptyDescription")}
        heading={
          <DiscoveryStateTabs
            states={DISCOVERED_STATES}
            counts={counts}
            value={tab}
            onValueChange={setTab}
          />
        }
      />

      {tab === "gone" && (rows?.length ?? 0) > 0 && (
        <Card>
          <CardContent className="pt-6 text-sm text-muted-foreground" data-testid="discovery-gone-note">
            {t("suggestions.goneNote")}
          </CardContent>
        </Card>
      )}
    </div>
  );
}
