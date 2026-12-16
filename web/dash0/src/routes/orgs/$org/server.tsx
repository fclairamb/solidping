import { createFileRoute, Outlet, useNavigate } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useAuth } from "@/contexts/AuthContext";
import { TabNav } from "@/components/shared/tab-nav";

export const Route = createFileRoute("/orgs/$org/server")({
  component: ServerLayout,
});

function ServerLayout() {
  const { t } = useTranslation("server");
  const { org } = Route.useParams();
  const { user, isLoading } = useAuth();
  const navigate = useNavigate();

  // Grouped so the phone picker can show 18 sections under headings; the tab
  // row follows the same order.
  const general = t("tabGroups.general");
  const security = t("tabGroups.security");
  const integrations = t("tabGroups.integrations");
  const runtime = t("tabGroups.runtime");
  const business = t("tabGroups.business");
  const tabs = [
    { label: t("tabs.web"), path: "/orgs/$org/server/web", group: general },
    { label: t("tabs.mail"), path: "/orgs/$org/server/mail", group: general },
    {
      label: t("tabs.emailInbox"),
      path: "/orgs/$org/server/email-inbox",
      group: general,
    },
    {
      label: t("tabs.notifications", "Notifications"),
      path: "/orgs/$org/server/notifications",
      group: general,
    },
    {
      label: t("tabs.authentication"),
      path: "/orgs/$org/server/auth",
      group: security,
    },
    {
      label: t("tabs.hashing"),
      path: "/orgs/$org/server/hashing",
      group: security,
    },
    {
      label: t("tabs.users"),
      path: "/orgs/$org/server/users",
      group: security,
    },
    {
      label: t("tabs.slack"),
      path: "/orgs/$org/server/slack",
      group: integrations,
    },
    {
      label: t("tabs.discord", "Discord"),
      path: "/orgs/$org/server/discord",
      group: integrations,
    },
    {
      label: t("tabs.performance"),
      path: "/orgs/$org/server/performance",
      group: runtime,
    },
    {
      label: t("tabs.capacity"),
      path: "/orgs/$org/server/capacity",
      group: runtime,
    },
    {
      label: t("tabs.regions"),
      path: "/orgs/$org/server/regions",
      group: runtime,
    },
    {
      label: t("tabs.agents"),
      path: "/orgs/$org/server/agents",
      group: runtime,
    },
    {
      label: t("tabs.aggregation"),
      path: "/orgs/$org/server/aggregation",
      group: runtime,
    },
    {
      label: t("tabs.auditStreams"),
      path: "/orgs/$org/server/audit-streams",
      group: runtime,
    },
    {
      label: t("tabs.activation", "Activation"),
      path: "/orgs/$org/server/activation",
      group: business,
    },
    {
      label: t("tabs.analytics"),
      path: "/orgs/$org/server/analytics",
      group: business,
    },
    {
      label: t("tabs.usage", "Usage"),
      path: "/orgs/$org/server/usage",
      group: business,
    },
    {
      label: t("tabs.entitlements"),
      path: "/orgs/$org/server/entitlements",
      group: business,
    },
  ];

  if (isLoading) {
    return null;
  }

  if (!user?.isSuperAdmin) {
    navigate({ to: "/orgs/$org", params: { org }, replace: true });
    return null;
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">
          {t("title")}
        </h1>
        <p className="text-muted-foreground">{t("subtitle")}</p>
      </div>
      <TabNav tabs={tabs} org={org} />
      <Outlet />
    </div>
  );
}
