import { useCallback } from "react";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { OrgDashboardPage } from "@/components/dashboard/dashboard-page";
import {
  validateChecksFiltersSearch,
  type ChecksFiltersSearch,
} from "@/components/checks/use-checks-filters";

export const Route = createFileRoute("/orgs/$org/")({
  component: DashboardRoute,
  // The filter bar's params, the same as the checks page's (spec
  // 2026-12-18-12): a filtered dashboard URL can be shared and survives a
  // reload. Nothing is saved in the user preferences, so a plain link (the
  // sidebar's) opens the dashboard unfiltered.
  validateSearch: (search: Record<string, unknown>): ChecksFiltersSearch => validateChecksFiltersSearch(search),
});

function DashboardRoute() {
  const { org } = Route.useParams();
  const search = Route.useSearch();
  const navigate = useNavigate({ from: Route.fullPath });
  const onFiltersChange = useCallback(
    (patch: ChecksFiltersSearch) => {
      void navigate({ search: (prev) => ({ ...prev, ...patch }), replace: true });
    },
    [navigate],
  );
  return <OrgDashboardPage org={org} filtersSearch={search} onFiltersChange={onFiltersChange} />;
}
