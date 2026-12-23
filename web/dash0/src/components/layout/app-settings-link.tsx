import { Smartphone } from "lucide-react";
import { useTranslation } from "react-i18next";
import { SidebarMenuButton, SidebarMenuItem, useSidebar } from "@/components/ui/sidebar";
import { isInNativeApp, openNativeAppSettings, useNativeAppSettingsNew } from "@/lib/native-app";
import { cn } from "@/lib/utils";

/** The settings of the native app, in the sidebar footer when the dashboard runs inside it. */
export function AppSettingsLink() {
  const isNew = useNativeAppSettingsNew();
  const { setOpenMobile } = useSidebar();

  if (!isInNativeApp()) return null;

  return (
    <AppSettingsLinkItem
      isNew={isNew}
      onClick={() => {
        setOpenMobile(false);
        openNativeAppSettings();
      }}
    />
  );
}

/** The entry's presentation, for the design reference. */
export function AppSettingsLinkItem({ isNew, onClick }: { isNew: boolean; onClick?: () => void }) {
  const { t } = useTranslation("nav");
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        tooltip={t("appSettings")}
        data-testid="app-settings-link"
        className={cn(isNew && "bg-sidebar-primary/15 text-sidebar-primary")}
        onClick={onClick}
      >
        <Smartphone />
        <span>{t("appSettings")}</span>
        {isNew && <NewDot className="ml-auto" />}
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

/** On the sidebar toggle: on a phone the entry itself is behind it. */
export function AppSettingsHint() {
  return useNativeAppSettingsNew() ? (
    <NewDot className="pointer-events-none absolute right-0 top-0" />
  ) : null;
}

function NewDot({ className }: { className?: string }) {
  return (
    <span
      aria-hidden
      data-testid="app-settings-new"
      className={cn("size-2 rounded-full bg-sidebar-primary motion-safe:animate-pulse", className)}
    />
  );
}
