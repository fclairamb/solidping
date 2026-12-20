import { useTranslation } from "react-i18next";
import { createFileRoute, Link } from "@tanstack/react-router";
import { ChevronDown, History, Network, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { PageHeader } from "@/components/shared/page-header";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  CheckTypeIcon,
  translatedCheckTypeLabel,
} from "@/components/shared/check-type-identity";
import { FromChecksCard } from "@/components/discovery/from-checks-card";
import { DiscoveredChecksPanel } from "@/components/discovery/discovered-checks-panel";
import { useListDiscoveredChecks } from "@/api/hooks";
import { LISTING_CHECK_TYPES } from "@/lib/discovery-from-checks";
import { NEW_CHECK_SEARCH_DEFAULTS } from "@/lib/new-check-search";

// The Discovery page (spec 2026-12-19-05): the checks that list ("From
// checks") and the rows of the scans of earlier versions, which stay
// promotable and dismissable. A new listing is a check: "New listing check"
// opens the check form on a type that lists.
export const Route = createFileRoute("/orgs/$org/organization/discovery/")({
  component: DiscoveryIndexPage,
});

function NewListingCheckMenu({ org }: { org: string }) {
  const { t } = useTranslation("discovery");
  const { t: checksT } = useTranslation("checks");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button data-testid="discovery-new-listing-check" aria-label={t("newListingCheck")}>
          <Plus className="h-4 w-4 sm:mr-2" />
          <span className="hidden sm:inline">{t("newListingCheck")}</span>
          <ChevronDown className="ml-1 h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {LISTING_CHECK_TYPES.map((type) => (
          <DropdownMenuItem key={type} asChild>
            <Link
              to="/orgs/$org/checks/new"
              params={{ org }}
              search={{ ...NEW_CHECK_SEARCH_DEFAULTS, checkType: type }}
              data-testid={`discovery-new-listing-check-${type}`}
            >
              <CheckTypeIcon type={type} className="mr-2 h-4 w-4" />
              {translatedCheckTypeLabel(checksT, type)}
            </Link>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function PastScans({ org }: { org: string }) {
  const { t } = useTranslation("discovery");
  const { data: rows, isLoading, refetch } = useListDiscoveredChecks(org, { fromScans: true });
  // Nothing to show once every row of the old scans is promoted or dismissed.
  if (isLoading || !rows || rows.length === 0) return null;
  return (
    <section className="space-y-2" data-testid="discovery-past-scans">
      <h2 className="flex items-center gap-2 text-lg font-semibold">
        <History className="h-5 w-5" />
        {t("pastScans.title")}
      </h2>
      <p className="text-sm text-muted-foreground">{t("pastScans.description")}</p>
      <DiscoveredChecksPanel
        org={org}
        rows={rows}
        isLoading={isLoading}
        onChanged={() => void refetch()}
        emptyTitle={t("noChecks")}
        emptyDescription={t("noChecksDescription")}
      />
    </section>
  );
}

function DiscoveryIndexPage() {
  const { t } = useTranslation("discovery");
  const { org } = Route.useParams();

  return (
    <div className="space-y-4">
      <PageHeader
        icon={Network}
        title={t("title")}
        description={t("subtitle")}
        docsHref="https://docs.solidping.io/features/discovery"
        className="flex-wrap"
        actions={<NewListingCheckMenu org={org} />}
      />

      <FromChecksCard org={org} />

      <PastScans org={org} />
    </div>
  );
}
