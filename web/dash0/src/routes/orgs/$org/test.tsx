import { createFileRoute, Outlet } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { useRunMode } from "@/api/public-config";
import { TabNav } from "@/components/shared/tab-nav";

export const Route = createFileRoute("/orgs/$org/test")({
  component: TestToolsLayout,
});

function TestToolsLayout() {
  const { t } = useTranslation("nav");
  // Layout-level title: the test.* subpages render inside this h1.
  useDocumentTitle(t("test.layoutTitle"));
  const { org } = Route.useParams();
  const isTestMode = useRunMode() === "test";

  const tabs = [
    { label: t("test.tabs.templates"), path: "/orgs/$org/test/templates" },
    { label: t("test.tabs.emails"), path: "/orgs/$org/test/emails" },
    { label: t("test.tabs.bulk"), path: "/orgs/$org/test/bulk" },
    { label: t("test.tabs.generate"), path: "/orgs/$org/test/generate" },
    { label: t("test.tabs.reset"), path: "/orgs/$org/test/reset" },
  ];

  if (!isTestMode) {
    return (
      <div className="p-6">
        <p className="text-muted-foreground">{t("test.notAvailable")}</p>
      </div>
    );
  }

  return (
    <div className="p-6 space-y-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">{t("test.layoutTitle")}</h1>
        <p className="text-muted-foreground">{t("test.layoutSubtitle")}</p>
      </div>
      <TabNav tabs={tabs} org={org} />
      <Outlet />
    </div>
  );
}
