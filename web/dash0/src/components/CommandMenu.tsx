import { useCallback, useEffect, useRef, useState } from "react";
import { useNavigate, useParams } from "@tanstack/react-router";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Command } from "cmdk";
import {
  LayoutDashboard,
  ListChecks,
  AlertTriangle,
  ArrowUpRight,
  Bell,
  BellRing,
  Bot,
  Calendar,
  CalendarClock,
  FileChartColumn,
  Globe,
  Activity,
  User2,
  KeyRound,
  Mail,
  MessageSquare,
  Settings,
  Users,
  Search,
  Server,
  PlusCircle,
  Building2,
  CircleUser,
  Target,
  Network,
  Wrench,
  Rocket,
} from "lucide-react";
import {
  useChecks,
  useStatusPages,
  useEscalationPolicies,
  useSlos,
  useOnboardingProgress,
} from "@/api/hooks";
import { completedStepCount, knownOnboardingSteps } from "@/lib/onboarding-checklist";
import { useIsViewer, useSetupGuideActions } from "@/lib/setup-guide";
import { useAuth } from "@/contexts/AuthContext";
import { ApiError } from "@/api/client";

type GroupKey = "actions" | "pages" | "account" | "organization";

interface PageEntry {
  titleKey: string;
  descriptionKey?: string;
  path: string;
  icon: typeof LayoutDashboard;
  group: GroupKey;
  testId?: string;
  /** Only listed for a super admin (the sidebar's user menu gates it the same way). */
  superAdminOnly?: boolean;
  /** Extra words the search matches, not displayed. */
  keywords?: string;
  /** Reopens the getting-started guide instead of navigating to `path`. */
  setupGuide?: boolean;
}

const pages: PageEntry[] = [
  {
    titleKey: "command.newCheck",
    descriptionKey: "command.newCheckDescription",
    path: "/orgs/$org/checks/new",
    icon: PlusCircle,
    group: "actions",
    testId: "command-menu-new-check",
  },
  {
    // Spec 2026-12-16-11: searching for the guide is an explicit ask, so it
    // is offered even once the guide was hidden or completed.
    titleKey: "dashboard:onboarding.title",
    path: "/orgs/$org#getting-started",
    icon: Rocket,
    group: "actions",
    testId: "command-menu-getting-started",
    keywords: "setup guide checklist onboarding",
    setupGuide: true,
  },
  { titleKey: "dashboard", path: "/orgs/$org", icon: LayoutDashboard, group: "pages" },
  { titleKey: "checks", path: "/orgs/$org/checks", icon: ListChecks, group: "pages" },
  { titleKey: "incidents", path: "/orgs/$org/incidents", icon: AlertTriangle, group: "pages" },
  { titleKey: "onCall", path: "/orgs/$org/on-call", icon: CalendarClock, group: "pages" },
  { titleKey: "escalationPolicies", path: "/orgs/$org/escalation-policies", icon: ArrowUpRight, group: "pages" },
  { titleKey: "events", path: "/orgs/$org/events", icon: Calendar, group: "pages" },
  { titleKey: "integrations", path: "/orgs/$org/integrations", icon: Bell, group: "pages" },
  { titleKey: "statusPages", path: "/orgs/$org/status-pages", icon: Globe, group: "pages" },
  { titleKey: "statusUpdates", path: "/orgs/$org/status-updates", icon: MessageSquare, group: "pages" },
  { titleKey: "maintenanceWindows", path: "/orgs/$org/maintenance-windows", icon: Wrench, group: "pages" },
  { titleKey: "slos", path: "/orgs/$org/slos", icon: Target, group: "pages" },
  { titleKey: "dependencyTree", path: "/orgs/$org/dependency-tree", icon: Network, group: "pages" },
  { titleKey: "myAlerts", path: "/orgs/$org/me/notifications", icon: BellRing, group: "pages" },
  {
    titleKey: "account",
    path: "/orgs/$org/account",
    icon: CircleUser,
    group: "account",
    testId: "command-menu-account",
  },
  { titleKey: "profile", path: "/orgs/$org/account/profile", icon: User2, group: "account" },
  { titleKey: "tokens", path: "/orgs/$org/account/tokens", icon: KeyRound, group: "account" },
  {
    titleKey: "ai",
    descriptionKey: "command.aiDescription",
    path: "/orgs/$org/account/mcp",
    icon: Bot,
    group: "account",
    testId: "command-menu-ai",
  },
  {
    titleKey: "common:server",
    path: "/orgs/$org/server",
    icon: Server,
    group: "account",
    testId: "command-menu-server",
    superAdminOnly: true,
  },
  {
    titleKey: "organization",
    path: "/orgs/$org/organization",
    icon: Building2,
    group: "organization",
    testId: "command-menu-organization",
  },
  { titleKey: "members", path: "/orgs/$org/organization/members", icon: Users, group: "organization" },
  { titleKey: "invitations", path: "/orgs/$org/organization/invitations", icon: Mail, group: "organization" },
  {
    titleKey: "reportSchedules",
    path: "/orgs/$org/organization/report-schedules",
    icon: FileChartColumn,
    group: "organization",
    testId: "command-menu-report-schedules",
  },
  {
    titleKey: "command.organizationSettings",
    path: "/orgs/$org/organization/settings",
    icon: Settings,
    group: "organization",
    testId: "command-menu-organization-settings",
  },
];

/** Default testid of a page entry: command-menu-page-<path below the org>. */
function pageTestId(path: string): string {
  const slug = path.replace(/^\/orgs\/\$org\/?/, "").replace(/\//g, "-");
  return `command-menu-page-${slug || "dashboard"}`;
}

const groupOrder: GroupKey[] = ["actions", "pages", "account", "organization"];

const groupLabelKey: Record<GroupKey, string> = {
  actions: "command.groupActions",
  pages: "command.groupPages",
  account: "command.groupAccount",
  organization: "command.groupOrganization",
};

// Shared styling for the result groups rendered outside the static `pages`
// list (Checks, Status pages, Escalation policies, SLOs) — kept as constants
// since each entity group repeats the same group-heading and item markup.
const groupHeadingClassName =
  "[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-xs [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-muted-foreground";
const commandItemClassName =
  "flex cursor-pointer items-center gap-2 rounded-md px-2 py-2 text-sm aria-selected:bg-accent aria-selected:text-accent-foreground";

/** Case-insensitive substring match against any of the given fields. */
function matchesSearch(term: string, ...fields: (string | undefined)[]): boolean {
  const needle = term.toLowerCase();
  return fields.some((f) => !!f && f.toLowerCase().includes(needle));
}

export interface CommandMenuProps {
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}

export function CommandMenu({ open: controlledOpen, onOpenChange }: CommandMenuProps = {}) {
  const { t } = useTranslation(["nav", "account"]);
  const { user, organizations, switchOrg } = useAuth();
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
  const isControlled = controlledOpen !== undefined;
  const open = isControlled ? controlledOpen : uncontrolledOpen;
  const openRef = useRef(open);
  openRef.current = open;
  const onOpenChangeRef = useRef(onOpenChange);
  onOpenChangeRef.current = onOpenChange;
  const isControlledRef = useRef(isControlled);
  isControlledRef.current = isControlled;
  const setOpen = useCallback((v: boolean | ((prev: boolean) => boolean)) => {
    const next = typeof v === "function" ? v(openRef.current) : v;
    if (!isControlledRef.current) setUncontrolledOpen(next);
    onOpenChangeRef.current?.(next);
  }, []);
  const [search, setSearch] = useState("");
  const [debouncedSearch, setDebouncedSearch] = useState("");
  // Focus restoration: cmdk's Dialog wrapper does not forward Radix's
  // onCloseAutoFocus and there is no Radix DialogTrigger to restore to, so
  // the element focused when the palette opened (the ⌘K button) is captured
  // here and focus returns to it when the palette closes — Escape, item
  // selection or outside click alike.
  const previouslyFocusedRef = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (open) {
      previouslyFocusedRef.current = document.activeElement as HTMLElement | null;
    } else if (previouslyFocusedRef.current) {
      previouslyFocusedRef.current.focus();
      previouslyFocusedRef.current = null;
    }
  }, [open]);
  const navigate = useNavigate();
  const params = useParams({ strict: false });
  const org = (params as { org?: string }).org || "";
  const { data: checks } = useChecks(org, {
    q: debouncedSearch || undefined,
    limit: 10,
  });

  // Status pages, escalation policies and SLOs have no server-side `q`
  // support, so we fetch the (small, per-org-capped) full list and filter
  // client-side. Gate these queries on the palette being open AND the
  // search text being non-empty so opening ⌘K alone never fans out three
  // extra requests.
  //
  // staleTime: 0 forces a fresh fetch every time, rather than trusting
  // whatever another consumer of the same query key (e.g. the dashboard's
  // getting-started checklist, which also calls useStatusPages) happened to
  // cache under the app's default 60s staleTime. Without it, a status page
  // created moments ago — via the API, another tab, or the create flow
  // itself — could stay invisible to search for up to a minute even though
  // it already exists server-side.
  const entitySearchEnabled = open && debouncedSearch.length > 0;
  const { data: statusPages } = useStatusPages(org, {
    enabled: entitySearchEnabled,
    staleTime: 0,
  });
  const { data: escalationPolicies } = useEscalationPolicies(org, {
    enabled: entitySearchEnabled,
    staleTime: 0,
  });
  const { data: slos } = useSlos(org, { enabled: entitySearchEnabled, staleTime: 0 });

  // The getting-started entry is offered once the org has a check, to anyone
  // who can act on the guide (viewers cannot do any of its steps).
  const viewer = useIsViewer();
  const guideProgress = useOnboardingProgress(org, { enabled: open && !viewer });
  const guideSteps = knownOnboardingSteps(guideProgress.data?.steps);
  const guideOffered =
    !viewer && guideSteps.some((step) => step.id === "check" && step.done);
  const { reopen: reopenSetupGuide } = useSetupGuideActions(org);

  useEffect(() => {
    const timer = setTimeout(() => setDebouncedSearch(search), 300);
    return () => clearTimeout(timer);
  }, [search]);

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === "k" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        e.stopPropagation();
        setOpen((prev) => !prev);
      }
    }
    // Use capture phase to win against any other listener on the same key
    // (Radix focus traps, sidebar shortcut handler, etc.) and stop propagation
    // so Cmd+K toggles in a single round-trip even if HMR/StrictMode leaks
    // a stale handler.
    document.addEventListener("keydown", onKeyDown, true);
    return () => document.removeEventListener("keydown", onKeyDown, true);
  }, [setOpen]);

  function openSetupGuide() {
    setOpen(false);
    reopenSetupGuide("command", {
      done: completedStepCount(guideSteps),
      total: guideSteps.length,
    });
  }

  function goTo(path: string) {
    setOpen(false);
    navigate({ to: path, params: { org } });
  }

  // Mirrors AppSidebar's handleSwitchOrg (AppSidebar.tsx:163): switch first,
  // then navigate to the dashboard under the new slug. Always lands on the
  // dashboard rather than the current path — the same path under another org
  // frequently 404s, since entities are org-scoped.
  async function handleSwitchOrg(slug: string) {
    setOpen(false);
    try {
      await switchOrg(slug);
      navigate({ to: "/orgs/$org", params: { org: slug } });
    } catch (err) {
      toast.error(
        err instanceof ApiError ? err.message : t("account:organizations.switchFailed")
      );
    }
  }

  const enrichedPages = pages
    .filter((p) => !p.superAdminOnly || !!user?.isSuperAdmin)
    .filter((p) => !p.setupGuide || guideOffered)
    .map((p) => ({
    ...p,
    title: t(p.titleKey),
    description: p.descriptionKey ? t(p.descriptionKey) : undefined,
  }));
  const filteredPages = enrichedPages.filter((p) => {
    if (!search) return true;
    const haystack = `${p.title} ${p.description ?? ""} ${p.keywords ?? ""}`.toLowerCase();
    return haystack.includes(search.toLowerCase());
  });

  const groupedPages = filteredPages.reduce<Record<GroupKey, typeof enrichedPages>>(
    (groups, page) => {
      (groups[page.group] ??= []).push(page);
      return groups;
    },
    {} as Record<GroupKey, typeof enrichedPages>
  );

  const orderedGroupedPages = groupOrder
    .filter((g) => groupedPages[g] && groupedPages[g].length > 0)
    .map((g) => [g, groupedPages[g]] as const);

  const ENTITY_GROUP_LIMIT = 5;
  const filteredStatusPages = debouncedSearch
    ? (statusPages ?? [])
        .filter((p) => matchesSearch(debouncedSearch, p.name, p.slug))
        .slice(0, ENTITY_GROUP_LIMIT)
    : [];
  const filteredEscalationPolicies = debouncedSearch
    ? (escalationPolicies ?? [])
        .filter((p) => matchesSearch(debouncedSearch, p.name))
        .slice(0, ENTITY_GROUP_LIMIT)
    : [];
  const filteredSlos = debouncedSearch
    ? (slos ?? [])
        .filter((s) => matchesSearch(debouncedSearch, s.name, s.slug))
        .slice(0, ENTITY_GROUP_LIMIT)
    : [];

  // Other organizations the user belongs to (excludes the one currently in
  // the URL, mirroring AppSidebar.tsx:145). Sourced from AuthContext, not a
  // fetch, so filtering uses the live `search` value (like the static pages
  // above) rather than the debounced one used for entity queries.
  const otherOrgs = organizations.filter((o) => o.slug !== org);
  const filteredOrgs = search
    ? otherOrgs.filter((o) => matchesSearch(search, o.name, o.slug))
    : otherOrgs;

  // Only mount the dialog when open. Keeps a single source of truth for
  // visibility and prevents stale instances from accumulating across HMR
  // reloads in dev (which manifested as needing multiple Escapes to close).
  if (!open) return null;

  return (
    <Command.Dialog
      open={open}
      onOpenChange={(v) => {
        setOpen(v);
        if (!v) setSearch("");
      }}
      shouldFilter={false}
      label={t("command.searchPlaceholder")}
      overlayClassName="fixed inset-0 z-50 bg-black/50"
      contentClassName="fixed left-1/2 top-[20%] z-50 w-full max-w-lg -translate-x-1/2 overflow-hidden rounded-lg border bg-popover shadow-lg"
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          // Force-close on Escape ourselves rather than relying solely on
          // Radix's internal onEscapeKeyDown — keeps a single source of truth
          // for `open` even if a stale dialog instance is mounted.
          e.preventDefault();
          e.stopPropagation();
          setOpen(false);
          return;
        }
        if (e.key === "Enter") {
          // cmdk no-ops on Enter when no item is selected, leaving the dialog
          // open with no feedback. Close it instead.
          const hasSelection = e.currentTarget.querySelector(
            '[cmdk-item][aria-selected="true"]',
          );
          if (!hasSelection) setOpen(false);
        }
      }}
    >
      <Command.Input
        data-testid="command-menu-input"
        placeholder={t("command.searchPlaceholder")}
        value={search}
        onValueChange={setSearch}
        className="w-full border-b bg-transparent px-4 py-3 text-sm outline-none placeholder:text-muted-foreground"
      />
      <Command.List className="max-h-72 overflow-y-auto p-2">
        <Command.Empty className="px-4 py-6 text-center text-sm text-muted-foreground">
          {t("command.noResults")}
        </Command.Empty>

        {orderedGroupedPages.map(([group, items]) => (
          <Command.Group
            key={group}
            heading={t(groupLabelKey[group])}
            data-testid={`command-menu-group-${group}`}
            className={groupHeadingClassName}
          >
            {items.map((page) => (
              <Command.Item
                key={page.path}
                value={`${page.title} ${page.description ?? ""} ${page.keywords ?? ""} ${group}`}
                onSelect={() => (page.setupGuide ? openSetupGuide() : goTo(page.path))}
                data-testid={page.testId ?? pageTestId(page.path)}
                className={commandItemClassName}
              >
                <page.icon className="h-4 w-4 text-muted-foreground" />
                <span>{page.title}</span>
                {page.description && (
                  <span className="text-xs text-muted-foreground">
                    {page.description}
                  </span>
                )}
              </Command.Item>
            ))}
          </Command.Group>
        ))}

        {filteredOrgs.length > 0 && (
          <Command.Group heading={t("command.groupSwitchOrg")} className={groupHeadingClassName} data-testid="command-menu-group-switch-org">
            {filteredOrgs.map((o) => (
              <Command.Item
                key={o.slug}
                value={`${o.name || o.slug} ${o.slug} switchOrg`}
                onSelect={() => handleSwitchOrg(o.slug)}
                data-testid={`command-menu-switch-org-${o.slug}`}
                className={commandItemClassName}
              >
                <Building2 className="h-4 w-4 text-muted-foreground" />
                <span>{o.name || o.slug}</span>
                {o.name && (
                  <span className="text-xs text-muted-foreground">{o.slug}</span>
                )}
              </Command.Item>
            ))}
          </Command.Group>
        )}

        {checks && checks.length > 0 && (
          <Command.Group heading={t("command.groupChecks")} className={groupHeadingClassName} data-testid="command-menu-group-checks">
            {checks.map((check) => (
              <Command.Item
                key={check.uid}
                value={`${check.name || ""} ${check.slug || ""}`}
                onSelect={() => goTo(`/orgs/$org/checks/${check.uid}`)}
                data-testid={`command-menu-check-${check.uid}`}
                className={commandItemClassName}
              >
                <Activity className="h-4 w-4 text-muted-foreground" />
                <span>{check.name || check.slug || check.uid}</span>
                {check.name && check.slug && (
                  <span className="text-xs text-muted-foreground">
                    {check.slug}
                  </span>
                )}
              </Command.Item>
            ))}
          </Command.Group>
        )}

        {filteredStatusPages.length > 0 && (
          <Command.Group heading={t("command.groupStatusPages")} className={groupHeadingClassName} data-testid="command-menu-group-status-pages">
            {filteredStatusPages.map((page) => (
              <Command.Item
                key={page.uid}
                value={`${page.name} ${page.slug} statusPage`}
                onSelect={() => goTo(`/orgs/$org/status-pages/${page.uid}`)}
                data-testid={`command-menu-status-page-${page.uid}`}
                className={commandItemClassName}
              >
                <Globe className="h-4 w-4 text-muted-foreground" />
                <span>{page.name || page.slug}</span>
                {page.name && page.slug && (
                  <span className="text-xs text-muted-foreground">{page.slug}</span>
                )}
              </Command.Item>
            ))}
          </Command.Group>
        )}

        {filteredEscalationPolicies.length > 0 && (
          <Command.Group
            heading={t("command.groupEscalationPolicies")}
            className={groupHeadingClassName}
            data-testid="command-menu-group-escalation-policies"
          >
            {filteredEscalationPolicies.map((policy) => (
              <Command.Item
                key={policy.uid}
                value={`${policy.name} escalationPolicy`}
                onSelect={() => goTo(`/orgs/$org/escalation-policies/${policy.uid}`)}
                data-testid={`command-menu-escalation-policy-${policy.uid}`}
                className={commandItemClassName}
              >
                <ArrowUpRight className="h-4 w-4 text-muted-foreground" />
                <span>{policy.name}</span>
              </Command.Item>
            ))}
          </Command.Group>
        )}

        {filteredSlos.length > 0 && (
          <Command.Group heading={t("command.groupSlos")} className={groupHeadingClassName} data-testid="command-menu-group-slos">
            {filteredSlos.map((slo) => (
              <Command.Item
                key={slo.uid}
                value={`${slo.name} ${slo.slug} slo`}
                onSelect={() => goTo(`/orgs/$org/slos/${slo.uid}`)}
                data-testid={`command-menu-slo-${slo.uid}`}
                className={commandItemClassName}
              >
                <Target className="h-4 w-4 text-muted-foreground" />
                <span>{slo.name || slo.slug}</span>
                {slo.name && slo.slug && (
                  <span className="text-xs text-muted-foreground">{slo.slug}</span>
                )}
              </Command.Item>
            ))}
          </Command.Group>
        )}
      </Command.List>
    </Command.Dialog>
  );
}

export interface CommandMenuTriggerProps {
  onOpen: () => void;
}

export function CommandMenuTrigger({ onOpen }: CommandMenuTriggerProps) {
  const { t } = useTranslation("nav");
  // The ⌘K hint is the button's only visible text, so the accessible name
  // starts with it (speech-input users can say what they see) followed by the
  // palette's translated description.
  const hint = "⌘K";
  return (
    <button
      type="button"
      data-testid="command-menu-trigger"
      onClick={onOpen}
      aria-label={`${hint} — ${t("command.searchPlaceholder")}`}
      className="inline-flex items-center gap-2 rounded-md border border-input bg-control px-2 sm:px-3 h-9 text-sm font-medium ring-offset-background transition-colors hover:bg-accent hover:text-accent-foreground"
    >
      <Search className="h-4 w-4" />
      <span className="hidden md:inline text-muted-foreground text-xs">{hint}</span>
    </button>
  );
}
