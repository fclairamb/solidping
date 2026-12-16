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
  const guide = useSetupGuide(org);
  const { reopen } = useSetupGuideActions(org);
  const { setOpenMobile } = useSidebar();

  if (!guide.surfaces.sidebarEntry) return null;

  const { done, total } = guide;
  return (
    <SetupGuideLinkItem
      done={done}
      total={total}
      onClick={() => {
        setOpenMobile(false);
        reopen("sidebar", { done, total });
      }}
    />
  );
}

export interface SetupGuideLinkItemProps {
  done: number;
  total: number;
  onClick?: () => void;
}

/**
 * The entry's presentation, free of data fetching so the design reference can
 * render it. Collapsed to icons, the badge is hidden and the tooltip carries
 * the progress.
 */
export function SetupGuideLinkItem({ done, total, onClick }: SetupGuideLinkItemProps) {
  const { t } = useTranslation("dashboard");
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
        onClick={onClick}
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
