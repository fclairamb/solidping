import { Link, useLocation, useNavigate, useParams } from "@tanstack/react-router";
import {
  ArrowUpRight,
  Bell,
  BellRing,
  Bug,
  LayoutDashboard,
  ListChecks,
  AlertTriangle,
  Calendar,
  CalendarClock,
  Globe,
  LogOut,
  Palette,
  ChevronUp,
  ChevronRight,
  User2,
  Building,
  Server,
  Target,
  MessageSquare,
  Workflow,
  Network,
  Wrench,
} from "lucide-react";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { SIDEBAR_GROUPS_UI_STATE_KEY, useSetUiState, useUiState } from "@/api/hooks";
import { useAuth, useOrganizationIdentity } from "@/contexts/AuthContext";
import { useRunMode } from "@/api/public-config";
import { useTranslation } from "react-i18next";
import { LanguageSwitcher } from "@/components/shared/language-switcher";
import { Logo } from "@/components/ui/logo";
import { ThemeToggle } from "@/components/ui/theme-toggle";
import { LiveStatusDot } from "@/components/layout/live-status-dot";
import { GitHubStarLink } from "@/components/layout/github-star-link";
import { useNativeAppMenu } from "@/lib/native-app";
import { AppSettingsLink } from "@/components/layout/app-settings-link";
import { SetupGuideLink } from "@/components/layout/setup-guide-link";
import { ServerVersionIndicator } from "@/components/layout/server-version-indicator";

// The sidebar is grouped into labelled sections (spec 2026-09-16-07): a flat
// list of 14 entries gave a first-time user nothing to orient by. This stays a
// DATA structure — the next reshuffle must be a data edit, not a JSX edit.
//
// `gate` narrows who sees a group or an item; a group whose items are all
// gated out renders nothing at all, label included.
type NavGate = "isAdmin" | "isSuperAdmin";

interface NavItem {
  titleKey: string;
  path:
    | "/orgs/$org"
    | "/orgs/$org/checks"
    | "/orgs/$org/dependency-tree"
    | "/orgs/$org/incidents"
    | "/orgs/$org/events"
    | "/orgs/$org/slos"
    | "/orgs/$org/integrations"
    | "/orgs/$org/on-call"
    | "/orgs/$org/escalation-policies"
    | "/orgs/$org/me/notifications"
    | "/orgs/$org/status-pages"
    | "/orgs/$org/status-updates"
    | "/orgs/$org/maintenance-windows"
    | "/orgs/$org/organization"
    | "/orgs/$org/jobs";
  icon: typeof LayoutDashboard;
  gate?: NavGate;
  /** Extra search params the link must carry (Jobs defaults to its jobs tab). */
  search?: Record<string, string>;
}

interface NavGroup {
  labelKey: string;
  gate?: NavGate;
  /** Starts collapsed until the user toggles it (spec 2026-12-17-02). */
  defaultCollapsed?: boolean;
  items: NavItem[];
}

const navGroups: NavGroup[] = [
  {
    labelKey: "groups.monitoring",
    items: [
      { titleKey: "dashboard", path: "/orgs/$org", icon: LayoutDashboard },
      { titleKey: "checks", path: "/orgs/$org/checks", icon: ListChecks },
      { titleKey: "incidents", path: "/orgs/$org/incidents", icon: AlertTriangle },
      { titleKey: "events", path: "/orgs/$org/events", icon: Calendar },
      { titleKey: "slos", path: "/orgs/$org/slos", icon: Target },
      { titleKey: "dependencyTree", path: "/orgs/$org/dependency-tree", icon: Network },
    ],
  },
  {
    labelKey: "groups.alerting",
    defaultCollapsed: true,
    items: [
      { titleKey: "integrations", path: "/orgs/$org/integrations", icon: Bell },
      { titleKey: "onCall", path: "/orgs/$org/on-call", icon: CalendarClock },
      {
        titleKey: "escalationPolicies",
        path: "/orgs/$org/escalation-policies",
        icon: ArrowUpRight,
      },
      { titleKey: "myAlerts", path: "/orgs/$org/me/notifications", icon: BellRing },
    ],
  },
  {
    labelKey: "groups.publicStatus",
    items: [
      { titleKey: "statusPages", path: "/orgs/$org/status-pages", icon: Globe },
      { titleKey: "statusUpdates", path: "/orgs/$org/status-updates", icon: MessageSquare },
      { titleKey: "maintenanceWindows", path: "/orgs/$org/maintenance-windows", icon: Wrench },
    ],
  },
  {
    labelKey: "groups.administration",
    defaultCollapsed: true,
    items: [
      // Organization had exactly one entry point before this spec — an item in
      // the avatar dropdown, which stays. Two doors to an admin-only page is
      // not clutter; one hidden door was the bug.
      {
        titleKey: "organization",
        path: "/orgs/$org/organization",
        icon: Building,
        gate: "isAdmin",
      },
      // Jobs is super-admin-only in the UI. The BACKEND gates are deliberately
      // unchanged — see the route guard in routes/orgs/$org/jobs.tsx.
      {
        titleKey: "jobs",
        path: "/orgs/$org/jobs",
        icon: Workflow,
        gate: "isSuperAdmin",
        search: { tab: "jobs" },
      },
    ],
  },
];

const testNavItems = [
  {
    titleKey: "testTools",
    path: "/orgs/$org/test" as const,
    icon: Bug,
  },
  {
    titleKey: "designReference",
    path: "/orgs/$org/design-reference" as const,
    icon: Palette,
  },
];


/** Short group name ("publicStatus") used in the saved state map. */
const groupName = (group: NavGroup) => group.labelKey.replace(/^groups\./, "");

/** Whether `pathname` is on the page of `itemPath` (the dashboard only exactly). */
function isOnItem(pathname: string, itemPath: string, org: string) {
  if (itemPath === `/orgs/${org}`) return pathname === itemPath;
  return pathname === itemPath || pathname.startsWith(`${itemPath}/`);
}

export function AppSidebar() {
  useNativeAppMenu();
  const { t } = useTranslation();
  const { t: tNav } = useTranslation("nav");
  const { user, logout, organizations, switchOrg } = useAuth();
  const location = useLocation();
  const navigate = useNavigate();
  const params = useParams({ strict: false });
  const org = (params as { org?: string }).org || "test";
  const isTestMode = useRunMode() === "test";

  const passes = (gate?: NavGate) => {
    if (!gate) return true;
    return gate === "isSuperAdmin" ? !!user?.isSuperAdmin : !!user?.isAdmin;
  };

  // Saved expanded/collapsed state; until the user toggles a group (or while
  // it loads) the group's default applies, so there is no all-open flicker.
  const groupsState = useUiState<Record<string, boolean>>(SIDEBAR_GROUPS_UI_STATE_KEY);
  const setGroupsState = useSetUiState<Record<string, boolean>>(SIDEBAR_GROUPS_UI_STATE_KEY);
  const savedGroups = groupsState.data ?? {};

  const currentOrg = useOrganizationIdentity(org);
  const currentOrgName = currentOrg?.name;

  const handleLogout = async () => {
    await logout();
    navigate({ to: "/orgs/$org/login", params: { org }, search: { session_expired: false, returnTo: undefined } });
  };

  const handleSwitchOrg = async (orgSlug: string) => {
    await switchOrg(orgSlug);
    navigate({ to: "/orgs/$org", params: { org: orgSlug } });
  };


  return (
    <Sidebar data-testid="app-sidebar">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size="lg" asChild>
              <Link to="/orgs/$org" params={{ org }}>
                <div className="flex aspect-square size-8 items-center justify-center overflow-hidden rounded">
                  {/* The org's own logo replaces the SolidPing mark when set;
                      the product mark is the fallback (spec 2026-08-08-12). */}
                  {currentOrg?.logoUrl ? (
                    <img
                      src={currentOrg.logoUrl}
                      alt=""
                      className="h-8 w-8 object-contain"
                      data-testid="sidebar-org-logo"
                    />
                  ) : (
                    <Logo size={32} />
                  )}
                </div>
                {/* The crimson mark sits straight on the navy (spec
                    2026-09-24-02): no white tile behind it. */}
                <div className="flex flex-col gap-0.5 leading-none">
                  <span className="font-bold tracking-[-0.01em]">SolidPing</span>
                  <span className="text-xs text-sidebar-muted-foreground" data-testid="sidebar-org-name">
                    {currentOrgName || org}
                  </span>
                </div>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        {navGroups.map((group) => {
          const items = group.items.filter((item) => passes(item.gate));
          if (!passes(group.gate) || items.length === 0) {
            return null;
          }
          const name = groupName(group);
          const testId = name.replace(/([A-Z])/g, "-$1").toLowerCase();
          const hasActive = items.some((item) =>
            isOnItem(location.pathname, item.path.replace("$org", org), org),
          );
          // Never hide the current page: its group is open whatever was saved.
          const open = hasActive || (savedGroups[name] ?? !group.defaultCollapsed);
          return (
            <Collapsible
              asChild
              key={group.labelKey}
              open={open}
              onOpenChange={() =>
                setGroupsState.mutate({ ...savedGroups, [name]: !open })
              }
            >
              <SidebarGroup>
                {/* SidebarGroupLabel already collapses itself away on the icon
                    rail; the per-item `tooltip` below is what labels items there. */}
                <SidebarGroupLabel
                  data-testid={`sidebar-group-${testId}`}
                >
                  <CollapsibleTrigger
                    aria-label={tNav(open ? "groupCollapse" : "groupExpand", {
                      group: tNav(group.labelKey),
                    })}
                    data-testid={`sidebar-group-${testId}-toggle`}
                    className="flex h-full w-full cursor-pointer items-center justify-between focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-sidebar-ring focus-visible:rounded-sm"
                  >
                    {tNav(group.labelKey)}
                    <ChevronRight
                      className={`size-4 transition-transform ${open ? "rotate-90" : ""}`}
                    />
                  </CollapsibleTrigger>
                </SidebarGroupLabel>
                {/* forceMount + CSS so the icon rail keeps every icon visible. */}
                <CollapsibleContent
                  forceMount
                  className="data-[state=closed]:hidden group-data-[collapsible=icon]:!block"
                >
                  {/* A labelled nav landmark per group: screen-reader users can
                      jump straight to a section (e.g. "Monitoring") instead of
                      walking every link in the sidebar. */}
                  <SidebarGroupContent>
                    <nav aria-label={tNav(group.labelKey)}>
                      <SidebarMenu>
                      {items.map((item) => {
                        const itemPath = item.path.replace("$org", org);
                        const title = tNav(item.titleKey);
                        return (
                          <SidebarMenuItem key={item.titleKey}>
                            <SidebarMenuButton
                              asChild
                              isActive={location.pathname === itemPath}
                              tooltip={title}
                            >
                              <Link
                                to={item.path}
                                params={{ org }}
                                search={item.search}
                                activeOptions={{ exact: true }}
                              >
                                <item.icon />
                                <span>{title}</span>
                              </Link>
                            </SidebarMenuButton>
                          </SidebarMenuItem>
                        );
                      })}
                    </SidebarMenu>
                    </nav>
                  </SidebarGroupContent>
                </CollapsibleContent>
              </SidebarGroup>
            </Collapsible>
          );
        })}
        {isTestMode && (
          <SidebarGroup>
            <SidebarGroupContent>
              <SidebarMenu>
                {testNavItems.map((item) => {
                  const itemPath = item.path.replace("$org", org);
                  const title = tNav(item.titleKey);
                  return (
                    <SidebarMenuItem key={item.titleKey}>
                      <SidebarMenuButton
                        asChild
                        isActive={location.pathname === itemPath}
                        tooltip={title}
                      >
                        <Link to={item.path} params={{ org }} activeOptions={{ exact: true }}>
                          <item.icon />
                          <span>{title}</span>
                        </Link>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  );
                })}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        )}
      </SidebarContent>

      <SidebarFooter className="pb-[calc(0.5rem+var(--safe-bottom))]">
        <SidebarMenu>
          <SetupGuideLink org={org} />
          <AppSettingsLink />
          <SidebarMenuItem>
            <div className="flex items-center justify-around gap-1 px-2 py-1">
              <LanguageSwitcher />
              <ThemeToggle />
              <LiveStatusDot />
              <ServerVersionIndicator />
            </div>
          </SidebarMenuItem>
          <GitHubStarLink />
          <SidebarMenuItem>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <SidebarMenuButton
                  size="lg"
                  data-testid="user-menu-button"
                  className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
                >
                  {user?.avatarUrl ? (
                    <img
                      src={user.avatarUrl}
                      alt=""
                      className="size-8 rounded-lg object-cover"
                    />
                  ) : (
                    // A 10% white chip, not bg-muted: inside the always-dark
                    // sidebar --muted resolves to its dark value, ~1:1 on the navy.
                    <div
                      className="flex aspect-square size-8 items-center justify-center rounded-lg bg-white/10"
                      data-testid="user-avatar-fallback"
                    >
                      <User2 className="size-4" />
                    </div>
                  )}
                  <div className="grid flex-1 text-left text-sm leading-tight">
                    <span className="truncate font-semibold">
                      {user?.name || user?.email || t("user")}
                    </span>
                    <span className="truncate text-xs text-sidebar-muted-foreground">
                      {user?.name ? user.email : (user?.isAdmin ? t("administrator") : t("user"))}
                    </span>
                  </div>
                  <ChevronUp className="ml-auto size-4" />
                </SidebarMenuButton>
              </DropdownMenuTrigger>
              <DropdownMenuContent
                className="w-[--radix-dropdown-menu-trigger-width] min-w-56 rounded-lg"
                side="top"
                align="end"
                sideOffset={4}
              >
                <DropdownMenuItem asChild>
                  <Link to="/orgs/$org/account" params={{ org }}>
                    <User2 className="mr-2 h-4 w-4" />
                    {t("account")}
                  </Link>
                </DropdownMenuItem>
                {user?.isAdmin && (
                  <DropdownMenuItem asChild>
                    <Link to="/orgs/$org/organization" params={{ org }}>
                      <Building className="mr-2 h-4 w-4" />
                      {t("organization")}
                    </Link>
                  </DropdownMenuItem>
                )}
                {user?.isSuperAdmin && (
                  <DropdownMenuItem asChild data-testid="server-settings-link">
                    <Link to="/orgs/$org/server" params={{ org }}>
                      <Server className="mr-2 h-4 w-4" />
                      {t("server")}
                    </Link>
                  </DropdownMenuItem>
                )}
                {organizations.length > 1 && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuLabel
                      className="text-xs text-muted-foreground"
                      data-testid="switch-organization-label"
                    >
                      {t("switchOrganization")}
                    </DropdownMenuLabel>
                    {organizations
                      .filter((o) => o.slug !== org)
                      .map((o) => (
                        <DropdownMenuItem
                          key={o.slug}
                          onClick={() => handleSwitchOrg(o.slug)}
                          data-testid={`switch-org-${o.slug}`}
                        >
                          {o.logoUrl ? (
                            <img
                              src={o.logoUrl}
                              alt=""
                              className="mr-2 h-4 w-4 object-contain"
                            />
                          ) : (
                            <Building className="mr-2 h-4 w-4" />
                          )}
                          {o.name || o.slug}
                        </DropdownMenuItem>
                      ))}
                  </>
                )}
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={handleLogout} data-testid="logout-button">
                  <LogOut className="mr-2 h-4 w-4" />
                  {t("logOut")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
    </Sidebar>
  );
}
