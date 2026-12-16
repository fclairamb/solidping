import { Rocket } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { useSetupGuide, useSetupGuideActions } from "@/lib/setup-guide";

/**
 * "Getting started 2/5" in the sidebar footer (spec 2026-12-16-11): the
 * getting-started guide stays one click away from every page, minimized or
 * not, until it is complete or hidden for good.
 */
export function SetupGuideLink({ org }: { org: string }) {
  const { t } = useTranslation("dashboard");
  const guide = useSetupGuide(org);
  const { reopen } = useSetupGuideActions(org);
  const { setOpenMobile } = useSidebar();

  if (!guide.surfaces.sidebarEntry) return null;

  const { done, total } = guide;
  const label = t("onboarding.title");
  const accessibleName = t("onboarding.sidebarLabel", {
    title: label,
    progress: t("onboarding.progress", { done, total }),
  });

  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        size="sm"
        tooltip={accessibleName}
        aria-label={accessibleName}
        data-testid="sidebar-setup-guide"
        onClick={() => {
          setOpenMobile(false);
          reopen("sidebar", { done, total });
        }}
      >
        <Rocket />
        <span>{label}</span>
      </SidebarMenuButton>
      <SidebarMenuBadge data-testid="sidebar-setup-guide-progress">
        {done}/{total}
      </SidebarMenuBadge>
    </SidebarMenuItem>
  );
}
