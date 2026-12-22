// The "From checks" list of the Discovery page (spec 2026-12-19-04): one line
// per check with discovery on and region, with its last listing and the
// counts of what it found. A line opens the suggestions of that check. Under
// the sm breakpoint a line becomes a card: the column headers go away and
// each count carries its own label.
import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { Radar } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { TimeAgo } from "@/components/ui/time-ago";
import { CheckTypeBadge } from "@/components/shared/check-type-identity";
import {
  useDiscoverySources,
  type DiscoverySourceInfo,
  type DiscoverySourceRegion,
} from "@/api/hooks";
import { listingHealth } from "@/lib/discovery-from-checks";

/** ListingStateBadge says why a region of a source is not listing, or is partial. */
export function ListingStateBadge({ region }: { region: DiscoverySourceRegion }) {
  const { t } = useTranslation("discovery");
  const health = listingHealth(region);
  if (health === "notListing") {
    return (
      <Badge variant="destructive" data-testid="discovery-listing-error" data-error={region.error}>
        {t("sources.notListing", {
          reason: t(`sources.errors.${region.error}`, { defaultValue: region.error }),
        })}
      </Badge>
    );
  }
  if (health === "limited") {
    return (
      <Badge
        variant="secondary"
        className="whitespace-normal"
        data-testid="discovery-listing-warning"
        data-error={region.error}
      >
        {t(`sources.warnings.${region.error}`)}
      </Badge>
    );
  }
  if (health === "incomplete") {
    return (
      <Badge variant="secondary" data-testid="discovery-listing-incomplete">
        {t("sources.incomplete")}
      </Badge>
    );
  }
  return null;
}

/** LastListing is the relative time of the last listing that succeeded, with what it held. */
export function LastListing({ region }: { region: DiscoverySourceRegion }) {
  const { t } = useTranslation("discovery");
  if (!region.lastSucceededAt) {
    return (
      <span className="text-muted-foreground" data-testid="discovery-last-listing">
        {t("sources.neverListed")}
      </span>
    );
  }
  return (
    <span className="inline-flex flex-wrap items-center gap-1" data-testid="discovery-last-listing">
      <TimeAgo date={region.lastSucceededAt} />
      {region.itemCount !== undefined && (
        <span className="text-muted-foreground" data-testid="discovery-item-count">
          {t("sources.itemCount", { count: region.itemCount })}
        </span>
      )}
    </span>
  );
}

/** regionLabel names where a listing runs: a region slug, or the server. */
export function useRegionLabel() {
  const { t } = useTranslation("discovery");
  return (region: string) => region || t("sources.server");
}

function SourceLine({
  org,
  source,
  region,
}: {
  org: string;
  source: DiscoverySourceInfo;
  region: DiscoverySourceRegion;
}) {
  const { t } = useTranslation("discovery");
  const regionLabel = useRegionLabel();
  const name = source.check.name || source.check.slug || source.check.uid;
  const count = (state: "new" | "promoted" | "gone") => region.counts?.[state] ?? 0;

  return (
    <Link
      to="/orgs/$org/organization/discovery/checks/$checkUid"
      params={{ org, checkUid: source.check.uid }}
      className="grid grid-cols-3 gap-x-3 gap-y-1.5 rounded-md border p-3 text-sm hover:bg-muted/50 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,2fr)_4rem_4rem_4rem] sm:items-center sm:rounded-none sm:border-0 sm:border-b sm:p-2"
      data-testid="discovery-source-line"
      data-check-uid={source.check.uid}
      data-region={region.region}
    >
      <div className="col-span-3 flex min-w-0 flex-wrap items-center gap-2 sm:col-span-1">
        <span className="min-w-0 truncate font-medium" data-testid="discovery-source-name">
          {name}
        </span>
        <CheckTypeBadge type={source.check.type} />
        <ListingStateBadge region={region} />
      </div>
      <div className="col-span-3 min-w-0 truncate text-muted-foreground sm:col-span-1" data-testid="discovery-source-region">
        {regionLabel(region.region)}
      </div>
      <div className="col-span-3 min-w-0 sm:col-span-1">
        <LastListing region={region} />
      </div>
      {(["new", "promoted", "gone"] as const).map((state) => (
        <div key={state} className="tabular-nums" data-testid={`discovery-source-count-${state}`}>
          <span className="mr-1 text-xs text-muted-foreground sm:hidden">{t(`tabs.${state}`)}</span>
          <span data-testid={`discovery-source-count-${state}-value`}>{count(state)}</span>
        </div>
      ))}
    </Link>
  );
}

export function FromChecksCard({ org }: { org: string }) {
  const { t } = useTranslation("discovery");
  const { data: sources, isLoading } = useDiscoverySources(org, { refetchInterval: 15_000 });
  const lines = (sources ?? []).flatMap((source) =>
    source.regions.map((region) => ({ source, region })),
  );

  return (
    <Card data-testid="discovery-from-checks">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Radar className="h-5 w-5" />
          {t("sources.title")}
        </CardTitle>
        {!isLoading && lines.length === 0 && (
          <CardDescription data-testid="discovery-from-checks-empty">
            {t("sources.empty")}{" "}
            <a
              href="https://docs.solidping.io/features/discovery#from-a-check"
              target="_blank"
              rel="noopener"
              className="text-primary hover:underline"
              data-testid="discovery-from-checks-docs"
            >
              {t("sources.emptyDocs")}
            </a>
          </CardDescription>
        )}
      </CardHeader>
      {(isLoading || lines.length > 0) && (
        <CardContent>
          {isLoading ? (
            <div className="space-y-2">
              {[1, 2].map((i) => (
                <Skeleton key={i} className="h-10 w-full" />
              ))}
            </div>
          ) : (
            <div className="space-y-2 sm:space-y-0" data-testid="discovery-source-lines">
              <div className="hidden border-b p-2 text-xs font-medium text-muted-foreground sm:grid sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,2fr)_4rem_4rem_4rem] sm:gap-x-3">
                <span>{t("sources.columns.check")}</span>
                <span>{t("sources.columns.runsFrom")}</span>
                <span>{t("sources.columns.lastListing")}</span>
                <span>{t("tabs.new")}</span>
                <span>{t("tabs.promoted")}</span>
                <span>{t("tabs.gone")}</span>
              </div>
              {lines.map(({ source, region }) => (
                <SourceLine
                  key={`${source.check.uid}:${region.region}`}
                  org={org}
                  source={source}
                  region={region}
                />
              ))}
            </div>
          )}
        </CardContent>
      )}
    </Card>
  );
}
