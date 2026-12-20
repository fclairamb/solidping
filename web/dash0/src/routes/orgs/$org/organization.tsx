import { useEffect } from "react";
import { createFileRoute, Outlet, useMatchRoute, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { Building } from "lucide-react";
import { useAuth } from "@/contexts/AuthContext";
import { TabNav } from "@/components/shared/tab-nav";
import { PageHeader } from "@/components/shared/page-header";
import { CreateInvitationDialog } from "@/components/shared/create-invitation-dialog";
import { useOrgMembershipRequests } from "@/api/hooks";
import { isOrgDeleted } from "@/api/client";

export const Route = createFileRoute("/orgs/$org/organization")({
  component: OrganizationLayout,
});

function OrganizationLayout() {
  const { t } = useTranslation(["org", "nav"]);
  const { org } = Route.useParams();
  const { user, isLoading } = useAuth();
  const navigate = useNavigate();
  const matchRoute = useMatchRoute();
  // The invite button sits in the header, above the tabs, on the two tabs
  // that list people.
  const showInvite =
    !!matchRoute({ to: "/orgs/$org/organization/members" }) ||
    !!matchRoute({ to: "/orgs/$org/organization/invitations" });
  const { data: pendingData } = useOrgMembershipRequests(org, {
    status: "pending",
    enabled: !!user?.isAdmin,
  });
  const pendingCount = pendingData?.data.length ?? 0;
  const redirectNonAdmin = !isLoading && !isOrgDeleted(org) && !user?.isAdmin;

  // Non-admins are bounced to the org dashboard. The navigation must run in an
  // effect, never during render: navigating while rendering updates the router
  // state on every render and React aborts with "Maximum update depth
  // exceeded" (error #185).
  useEffect(() => {
    if (redirectNonAdmin) {
      navigate({ to: "/orgs/$org", params: { org }, replace: true });
    }
  }, [redirectNonAdmin, navigate, org]);

  const tabs = [
    { label: t("nav:members"), path: "/orgs/$org/organization/members" },
    { label: t("nav:invitations"), path: "/orgs/$org/organization/invitations" },
    {
      label: t("nav:requests", "Requests"),
      path: "/orgs/$org/organization/requests",
      badge: pendingCount,
    },
    { label: t("nav:teams", "Teams"), path: "/orgs/$org/organization/teams" },
    { label: t("nav:knowledge", "Knowledge"), path: "/orgs/$org/organization/knowledge" },
    { label: t("nav:usage", "Usage"), path: "/orgs/$org/organization/usage" },
    {
      label: t("nav:privateLocations"),
      path: "/orgs/$org/organization/private-locations",
    },
    {
      label: t("nav:discovery", "Discovery"),
      path: "/orgs/$org/organization/discovery",
    },
    {
      label: t("nav:reportSchedules", "Uptime reports"),
      path: "/orgs/$org/organization/report-schedules",
    },
    {
      label: t("nav:parameters", "Variables"),
      path: "/orgs/$org/organization/parameters",
    },
    { label: t("nav:audit", "Audit"), path: "/orgs/$org/organization/audit" },
    {
      label: t("nav:accessReview", "Access review"),
      path: "/orgs/$org/organization/access-review",
    },
    {
      label: t("nav:compliance", "Compliance"),
      path: "/orgs/$org/organization/compliance",
    },
    { label: t("nav:settings"), path: "/orgs/$org/organization/settings" },
  ];

  if (isLoading) {
    return null;
  }
  // An owner who just deleted THIS org from the settings tab below is already
  // navigating away — to the surviving org's dashboard, or to /no-org — on a
  // replacement session that carries no admin role here. The guard below would
  // fire on that render and `replace: true` its way onto /orgs/<dead slug>,
  // beating the deliberate navigation and stranding the user on a 404ing org
  // (issue #206). Render nothing for the frame or two until the navigation
  // commits and this layout unmounts.
  if (isOrgDeleted(org)) {
    return null;
  }
  if (!user?.isAdmin) {
    return null;
  }

  return (
    <div className="space-y-6">
      <PageHeader
        icon={Building}
        title={t("org:layout.title")}
        description={t("org:layout.subtitle")}
        actions={showInvite ? <CreateInvitationDialog org={org} /> : undefined}
      />
      <TabNav tabs={tabs} org={org} />
      <Outlet />
    </div>
  );
}
