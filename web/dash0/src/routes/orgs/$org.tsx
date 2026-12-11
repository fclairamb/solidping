import { useState, useEffect, useRef } from "react";
import {
  createFileRoute,
  Link,
  Outlet,
  redirect,
  useLocation,
  useMatches,
  useNavigate,
} from "@tanstack/react-router";
import {
  AlertTriangle,
  ArrowUpRight,
  BadgeCheck,
  Bell,
  BellRing,
  Loader2,
  Bug,
  Building,
  Calendar,
  CalendarClock,
  ChevronRight,
  Globe,
  LayoutDashboard,
  ListChecks,
  Megaphone,
  Palette,
  Server,
  Target,
  User2,
  Workflow,
  Wrench,
} from "lucide-react";
import {
  SidebarProvider,
  SidebarInset,
  SidebarTrigger,
} from "@/components/ui/sidebar";
import { AppSidebar } from "@/components/layout/AppSidebar";
import { CredentialsEncryptionBanner } from "@/components/shared/credentials-encryption-banner";
import { CapacityBanner } from "@/components/shared/capacity-banner";
import { DemoBanner } from "@/components/shared/demo-banner";
import { ImpersonationBanner } from "@/components/shared/impersonation-banner";
import { CommandMenu, CommandMenuTrigger } from "@/components/CommandMenu";
import { ShortcutsHelp } from "@/components/shortcuts-help";
import { Separator } from "@/components/ui/separator";
import { useAuth, isSwitchOrgInFlight } from "@/contexts/AuthContext";
import {
  useBackgroundJob,
  useCheck,
  useCheckGroup,
  useCheckJob,
  useIntegration,
  useEscalationPolicy,
  useIncident,
  useMaintenanceWindow,
  useOnCallSchedule,
  useOrgNotification,
  useReportSchedule,
  useResult,
  useSlo,
  useStatusPage,
  useStatusUpdate,
  useOrgExists,
} from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { FeedbackDialog } from "@/components/feedback/FeedbackDialog";
import { useFeedback } from "@/components/feedback/useFeedback";
import { LiveEventsProvider } from "@/contexts/LiveEventsContext";
import { canRenderBareOutlet, isOrgPublicRoute } from "@/lib/org-public-routes";
import { demoFlagFromLocation } from "@/lib/demo";
import { readCachedDemoOrgSlug, useBugReportEnabled } from "@/api/public-config";
import { pickAccessibleOrg, pickFallbackOrg } from "@/lib/accessible-org";
import { requestOrgAccess } from "@/lib/request-org-access";
import { needsOrgSwitch as needsOrgSwitchFor } from "@/lib/org-switch";
import { toast } from "sonner";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";

/**
 * Tells a non-member why they were moved from `requested` to `shown`, and
 * offers to ask the admins of `requested` for access (solidping-business#150).
 *
 * Only shown once the org is known to exist: a missing org gets the
 * "doesn't exist" toast instead (see the missing-org effect in OrgLayout).
 */
function showAccessRedirectToast(requested: string, shown: string, t: TFunction<"org">) {
  const id = `access-redirect-${requested}`;
  toast.warning(t("accessRedirect.toast", { requested, shown }), {
    id,
    // Long enough to read the message and reach the button.
    duration: 15000,
    action: (
      <Button
        size="sm"
        variant="outline"
        className="ml-auto shrink-0"
        data-testid="request-org-access-button"
        onClick={() => {
          toast.dismiss(id);
          void requestOrgAccess(requested).then((outcome) => {
            const message = t(`accessRedirect.request.${outcome}`, { org: requested });
            if (outcome === "sent") toast.success(message);
            else if (outcome === "pending" || outcome === "alreadyMember") toast.info(message);
            else toast.error(message);
          });
        }}
      >
        {t("accessRedirect.requestAccess")}
      </Button>
    ),
  });
}

/** Parses the `?from=` search param used by the notification detail route. */
function parseNotificationFrom(
  from: string | undefined,
): { type: "incident" | "integration"; uid: string } | null {
  if (!from) return null;
  const colonIdx = from.indexOf(":");
  if (colonIdx === -1) return null;
  const type = from.slice(0, colonIdx);
  const uid = from.slice(colonIdx + 1);
  if (!uid) return null;
  if (type === "incident" || type === "integration") {
    return { type, uid };
  }
  return null;
}

/**
 * The org slug a router pathname names, or null when it names none.
 *
 * Used only to tell whether the router's location and this route's committed
 * `$org` param are describing the same URL — see routerSnapshotIsTorn in
 * OrgLayout. Not interpolated into any route matching, and deliberately
 * tolerant of a trailing sub-path.
 */
function orgFromPathname(pathname: string): string | null {
  return /\/orgs\/([^/?#]+)/.exec(pathname)?.[1] ?? null;
}

export const Route = createFileRoute("/orgs/$org")({
  beforeLoad: ({ context, params, location }) => {
    // Don't redirect if we're on a public page (login, register).
    if (isOrgPublicRoute(location.pathname)) {
      return { org: params.org, isLoginPage: true };
    }
    // `?demo=true` anywhere under /orgs/<slug> is a deep link into the shared
    // live demo (spec 2026-09-07-02). It is answered here, ahead of the
    // authentication check, for two reasons:
    //
    //  - unauthenticated, the generic bounce below folds the WHOLE URL into
    //    `returnTo`, burying `demo` where the login page's own search params
    //    never see it;
    //  - authenticated, there is no bounce at all, so a visitor already
    //    holding a session would simply land in the URL's org — which for a
    //    demo session is an org they are not a member of.
    //
    // No `returnTo` is carried: the destination of a demo entry is always the
    // demo org's root, and a returnTo pointing at another org is refused by
    // resolveDestination anyway.
    if (demoFlagFromLocation(location.search, location.searchStr)) {
      throw redirect({
        to: "/orgs/$org/login",
        // Aim at the demo org itself when the public-config document is
        // already in the query cache (spec 2026-09-12-01 §A): the demo is now
        // signed into ONLY from the demo org's own login page, so any other
        // slug here costs a second hop. Read synchronously and fall straight
        // back to the URL's org — a beforeLoad that awaited the network would
        // stall every demo deep link behind a request.
        params: {
          org: readCachedDemoOrgSlug(context.queryClient) || params.org,
        },
        search: { session_expired: false, returnTo: undefined, demo: true },
        replace: true,
      });
    }
    // Skip redirect while auth is still loading (e.g. validating token on page refresh).
    // OrgLayout handles the redirect once auth resolves.
    if (!context.auth?.isLoading && !context.auth?.isAuthenticated) {
      const basepath = import.meta.env.VITE_BASE_URL || "";
      const returnTo = basepath + location.pathname + (location.searchStr || "");
      throw redirect({
        to: "/orgs/$org/login",
        params: { org: params.org },
        search: { session_expired: false, returnTo },
      });
    }
    // Store org in context for child routes
    return { org: params.org, isLoginPage: false };
  },
  component: OrgLayout,
});

const linkClass = "text-sm text-muted-foreground hover:text-foreground transition-colors inline-flex items-center gap-1";
const activeClass = "text-sm font-medium inline-flex items-center gap-1";
const iconClass = "h-3.5 w-3.5";

// Route-id -> nav i18n key for every tab (and URL-only route) under
// /orgs/$org/organization. A flat table instead of a ternary chain so a new
// tab can't silently regress the breadcrumb again (see spec
// 2026-08-21-03-organization-breadcrumb-missing-tabs.md).
const ORG_SECTION_LABELS: Record<string, string> = {
  "/orgs/$org/organization/members": "members",
  "/orgs/$org/organization/invitations": "invitations",
  "/orgs/$org/organization/requests": "requests",
  "/orgs/$org/organization/usage": "usage",
  "/orgs/$org/organization/private-locations": "privateLocations",
  "/orgs/$org/organization/discovery": "discovery",
  "/orgs/$org/organization/report-schedules": "reportSchedules",
  "/orgs/$org/organization/ai": "ai",
  "/orgs/$org/organization/settings": "settings",
};

function BreadcrumbSeparator() {
  return <ChevronRight className="h-3.5 w-3.5 text-muted-foreground" />;
}

function Breadcrumbs({ org }: { org: string }) {
  const { t } = useTranslation("nav");
  const matches = useMatches();
  const routeIds = new Set(matches.map((m) => m.routeId));
  const params = Object.assign({}, ...matches.map((m) => m.params)) as Record<string, string>;

  // Determine the active section
  const isDashboard = routeIds.has("/orgs/$org/");
  const isChecks = matches.some((m) => m.routeId.startsWith("/orgs/$org/checks"));
  const isCheckGroups = matches.some((m) => m.routeId.startsWith("/orgs/$org/check-groups"));
  const isIncidents = matches.some((m) => m.routeId.startsWith("/orgs/$org/incidents"));
  const isEvents = routeIds.has("/orgs/$org/events");
  const isStatusPages = matches.some((m) => m.routeId.startsWith("/orgs/$org/status-pages"));
  const isStatusUpdates = matches.some((m) => m.routeId.startsWith("/orgs/$org/status-updates"));
  const isChannels = matches.some((m) => m.routeId.startsWith("/orgs/$org/integrations"));
  const isOnCall = matches.some((m) => m.routeId.startsWith("/orgs/$org/on-call"));
  const isEscalation = matches.some((m) => m.routeId.startsWith("/orgs/$org/escalation-policies"));
  const isDesignReference = matches.some((m) => m.routeId.startsWith("/orgs/$org/design-reference"));
  const isJobs = matches.some((m) => m.routeId.startsWith("/orgs/$org/jobs"));
  const isCheckJobDetail = routeIds.has("/orgs/$org/jobs/check/$checkJobUid");
  const isBackgroundJobDetail = routeIds.has("/orgs/$org/jobs/$jobUid");
  const isMaintenance = matches.some((m) =>
    m.routeId.startsWith("/orgs/$org/maintenance-windows"),
  );
  const isMwNew = routeIds.has("/orgs/$org/maintenance-windows/new");
  const isMwDetail = routeIds.has(
    "/orgs/$org/maintenance-windows/$maintenanceWindowUid/",
  );
  const isMwEdit = routeIds.has(
    "/orgs/$org/maintenance-windows/$maintenanceWindowUid/edit",
  );
  const isSlos = matches.some((m) => m.routeId.startsWith("/orgs/$org/slos"));
  const isSlosNew = routeIds.has("/orgs/$org/slos/new");
  const isSlosDetail = routeIds.has("/orgs/$org/slos/$uid/");
  const isSlosEdit = routeIds.has("/orgs/$org/slos/$uid/edit");
  // Organization section — the report-schedules detail/edit page is the same
  // route (no separate /edit), and the layout routes for private-locations
  // and report-schedules resolve their section label via startsWith below.
  const isReportScheduleDetail = routeIds.has(
    "/orgs/$org/organization/report-schedules/$uid",
  );
  const isNotifications = routeIds.has("/orgs/$org/me/notifications");
  const isNotificationDetail = routeIds.has("/orgs/$org/notifications/$notificationUid");

  // Checks section
  const { data: check } = useCheck(org, params.checkUid ?? "");
  // Check-groups section — the route param is `uid`, shared with on-call and
  // escalation-policies, so gate on the section flag like those do.
  const { data: checkGroup } = useCheckGroup(
    org,
    isCheckGroups ? (params.uid ?? "") : "",
  );
  const { data: result } = useResult(
    org,
    params.checkUid ?? "",
    params.resultUid ?? "",
  );
  // Incidents section
  const { data: incident } = useIncident(org, params.incidentUid ?? "");
  // Status pages section
  const { data: statusPage } = useStatusPage(org, params.statusPageUid ?? "");
  // Channels / on-call / escalation-policies sections — short-circuit on
  // empty/wrong-section param so each hook only fetches when its branch is
  // active. on-call and escalation share the param name `uid`, so dispatch
  // by section flag here too.
  const { data: connection } = useIntegration(
    org,
    isChannels ? (params.integrationUid ?? "") : "",
  );
  const { data: onCallSchedule } = useOnCallSchedule(
    org,
    isOnCall ? (params.uid ?? "") : "",
  );
  const { data: escalationPolicy } = useEscalationPolicy(
    org,
    isEscalation ? (params.uid ?? "") : "",
  );
  // Status updates section
  const { data: statusUpdate } = useStatusUpdate(
    org,
    isStatusUpdates ? (params.updateUid ?? "") : "",
  );
  // Jobs section — resolve the active match's `allOrgs` scope so the `Jobs`
  // link round-trips it, then fetch the leaf label only on a detail route.
  const jobsMatch = isJobs
    ? matches.find((m) => m.routeId.startsWith("/orgs/$org/jobs"))
    : undefined;
  const jobsAllOrgs = Boolean(
    (jobsMatch?.search as { allOrgs?: boolean } | undefined)?.allOrgs,
  );
  const { data: checkJob } = useCheckJob(
    org,
    isCheckJobDetail ? (params.checkJobUid ?? "") : "",
    { allOrgs: jobsAllOrgs },
  );
  const { data: backgroundJob } = useBackgroundJob(
    org,
    isBackgroundJobDetail ? (params.jobUid ?? "") : "",
    { allOrgs: jobsAllOrgs },
  );
  // Maintenance windows section — fetch the leaf label only on detail/edit.
  const { data: mw } = useMaintenanceWindow(
    org,
    isMwDetail || isMwEdit ? (params.maintenanceWindowUid ?? "") : "",
  );
  // SLOs section — the route param is `uid`, shared with on-call and
  // escalation-policies, so gate on the section flag like those do; fetch
  // the leaf label only on detail/edit.
  const { data: slo } = useSlo(
    org,
    isSlosDetail || isSlosEdit ? (params.uid ?? "") : "",
  );
  // Organization / report-schedules section — the route param is `uid`,
  // shared with on-call, escalation-policies and SLOs, so gate on the
  // section flag like those do; fetch the leaf label only on detail.
  const { data: reportSchedule } = useReportSchedule(
    org,
    isReportScheduleDetail ? (params.uid ?? "") : "",
  );

  // Notification detail breadcrumb — subscribe to the same query the page uses
  const notifDetailMatch = isNotificationDetail
    ? matches.find((m) => m.routeId === "/orgs/$org/notifications/$notificationUid")
    : undefined;
  const notifFromParam = notifDetailMatch
    ? (notifDetailMatch.search as { from?: string } | undefined)?.from
    : undefined;
  const notifFrom = isNotificationDetail ? parseNotificationFrom(notifFromParam) : null;
  const { data: cachedNotif } = useOrgNotification(
    org,
    isNotificationDetail ? (params.notificationUid ?? "") : "",
  );
  // Fetch the source incident so the link shows the check name (e.g. "Test
  // API"), matching the incident page's own breadcrumb, rather than the
  // incident title ("… is down").
  const { data: notifIncident } = useIncident(
    org,
    notifFrom?.type === "incident" ? notifFrom.uid : "",
  );

  if (isNotificationDetail) {
    const notifLabel = t("notification");
    if (notifFrom?.type === "incident") {
      const incidentLabel =
        notifIncident?.checkName ||
        cachedNotif?.incident?.title ||
        (notifFrom.uid.length >= 8 ? notifFrom.uid.slice(0, 8) : notifFrom.uid);
      return (
        <>
          <Link
            to="/orgs/$org/incidents"
            params={{ org }}
            search={{ state: "all" as const, showSuppressed: undefined, checkUid: undefined }}
            className={linkClass}
          >
            <AlertTriangle className={iconClass} />
            {t("incidents")}
          </Link>
          <BreadcrumbSeparator />
          <Link
            to="/orgs/$org/incidents/$incidentUid"
            params={{ org, incidentUid: notifFrom.uid }}
            className={linkClass}
          >
            {incidentLabel}
          </Link>
          <BreadcrumbSeparator />
          <span className={activeClass} aria-current="page">{notifLabel}</span>
        </>
      );
    }

    if (notifFrom?.type === "integration") {
      const integrationLabel =
        cachedNotif?.connection?.name ||
        (notifFrom.uid.length >= 8 ? notifFrom.uid.slice(0, 8) : notifFrom.uid);
      return (
        <>
          <Link to="/orgs/$org/integrations" params={{ org }} className={linkClass}>
            <Bell className={iconClass} />
            {t("integrations")}
          </Link>
          <BreadcrumbSeparator />
          <Link
            to="/orgs/$org/integrations/$integrationUid"
            params={{ org, integrationUid: notifFrom.uid }}
            className={linkClass}
          >
            {integrationLabel}
          </Link>
          <BreadcrumbSeparator />
          <span className={activeClass} aria-current="page">{notifLabel}</span>
        </>
      );
    }

    // No ?from — show Integrations > Notification as default context
    return (
      <>
        <Link to="/orgs/$org/integrations" params={{ org }} className={linkClass}>
          <Bell className={iconClass} />
          {t("integrations")}
        </Link>
        <BreadcrumbSeparator />
        <span className={activeClass} aria-current="page">{notifLabel}</span>
      </>
    );
  }

  if (isDashboard) {
    return (
      <span className={activeClass} aria-current="page">
        <LayoutDashboard className={iconClass} />
        {t("dashboard")}
      </span>
    );
  }

  if (isChecks) {
    const checkUid = params.checkUid;
    const resultUid = params.resultUid;
    const isCheckEdit = routeIds.has("/orgs/$org/checks/$checkUid/edit");
    const isCheckResult = routeIds.has(
      "/orgs/$org/checks/$checkUid/results/$resultUid",
    );
    // The badge builder is a child of the check it belongs to (spec
    // 2026-09-16-08), so it reads as "Checks › <check> › Badges" instead of
    // the old org-level crumb.
    const isCheckBadges = routeIds.has("/orgs/$org/checks/$checkUid/badges");
    // Version history (spec 2026-10-03-06): "Checks › <check> › History".
    const isCheckHistory = routeIds.has("/orgs/$org/checks/$checkUid/history");
    const isNewCheck = routeIds.has("/orgs/$org/checks/new");
    // Scheduling is a sibling page of the list (no checkUid), so it needs its
    // own leaf crumb — without it the page rendered a bare, non-clickable
    // "Checks" crumb indistinguishable from the list page.
    const isScheduling = routeIds.has("/orgs/$org/checks/scheduling");
    const checkName = check?.name || check?.slug || checkUid?.slice(0, 8);
    const resultLabel = result?.periodStart
      ? new Date(result.periodStart).toLocaleString()
      : (resultUid?.slice(0, 8) ?? "");

    return (
      <>
        {checkUid || isNewCheck || isScheduling ? (
          <Link to="/orgs/$org/checks" params={{ org }} className={linkClass}><ListChecks className={iconClass} />{t("checks")}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><ListChecks className={iconClass} />{t("checks")}</span>
        )}
        {isNewCheck && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {isScheduling && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("scheduling")}</span>
          </>
        )}
        {checkUid && (
          <>
            <BreadcrumbSeparator />
            {isCheckEdit || isCheckResult || isCheckBadges || isCheckHistory ? (
              <Link to="/orgs/$org/checks/$checkUid" params={{ org, checkUid }} search={{ graphPeriod: undefined, graphFull: undefined, region: undefined }} className={linkClass}>
                {checkName}
              </Link>
            ) : (
              <span className={activeClass} aria-current="page">{checkName}</span>
            )}
          </>
        )}
        {isCheckEdit && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("edit")}</span>
          </>
        )}
        {isCheckBadges && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page" data-testid="badge-breadcrumb">
              <BadgeCheck className={iconClass} />
              {t("badges")}
            </span>
          </>
        )}
        {isCheckHistory && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page" data-testid="history-breadcrumb">
              {t("history")}
            </span>
          </>
        )}
        {isCheckResult && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{resultLabel}</span>
          </>
        )}
      </>
    );
  }

  if (isCheckGroups) {
    // Check groups live inside the checks page; edit is their only route.
    const groupLabel = checkGroup?.name || params.uid?.slice(0, 8);
    return (
      <>
        <Link to="/orgs/$org/checks" params={{ org }} className={linkClass}>
          <ListChecks className={iconClass} />
          {t("checks")}
        </Link>
        <BreadcrumbSeparator />
        <span className={activeClass} aria-current="page">{groupLabel}</span>
        <BreadcrumbSeparator />
        <span className={activeClass} aria-current="page">{t("edit")}</span>
      </>
    );
  }

  if (isIncidents) {
    const incidentUid = params.incidentUid;
    const incidentLabel = incident?.checkName || incidentUid?.slice(0, 8);

    return (
      <>
        {incidentUid ? (
          <Link to="/orgs/$org/incidents" params={{ org }} search={{ state: "all" as const, showSuppressed: undefined, checkUid: undefined }} className={linkClass}><AlertTriangle className={iconClass} />{t("incidents")}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><AlertTriangle className={iconClass} />{t("incidents")}</span>
        )}
        {incidentUid && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{incidentLabel}</span>
          </>
        )}
      </>
    );
  }

  if (isEvents) {
    return <span className={activeClass} aria-current="page"><Calendar className={iconClass} />{t("events")}</span>;
  }

  // Account section
  const isAccount = matches.some((m) => m.routeId.startsWith("/orgs/$org/account"));
  if (isAccount) {
    const isProfile = routeIds.has("/orgs/$org/account/profile");
    const isTokens = routeIds.has("/orgs/$org/account/tokens");
    const isSessions = routeIds.has("/orgs/$org/account/sessions");
    const isSecurity = routeIds.has("/orgs/$org/account/security");
    const isAi = routeIds.has("/orgs/$org/account/mcp");
    const subLabel = isProfile
      ? t("profile")
      : isTokens
        ? t("tokens")
        : isSessions
          ? t("sessions")
          : isSecurity
            ? t("security")
            : isAi
              ? t("ai")
              : null;
    return (
      <>
        {subLabel ? (
          <Link to="/orgs/$org/account/profile" params={{ org }} className={linkClass}><User2 className={iconClass} />{t("account", { ns: "common" })}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><User2 className={iconClass} />{t("account", { ns: "common" })}</span>
        )}
        {subLabel && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{subLabel}</span>
          </>
        )}
      </>
    );
  }

  // Organization section
  const isOrganization = matches.some((m) => m.routeId.startsWith("/orgs/$org/organization"));
  if (isOrganization) {
    let sectionKey: string | null = null;
    for (const [routeId, key] of Object.entries(ORG_SECTION_LABELS)) {
      if (matches.some((m) => m.routeId.startsWith(routeId))) {
        sectionKey = key;
        break;
      }
    }
    const subLabel = sectionKey ? t(sectionKey) : null;

    // Deep leaves — sections with a `.new` / `.$uid` / `.register` child that
    // need a third crumb naming the record, the same shape the SLOs branch
    // uses below.
    const isPrivateLocationsRegister = routeIds.has(
      "/orgs/$org/organization/private-locations/register",
    );
    const isReportScheduleNew = routeIds.has(
      "/orgs/$org/organization/report-schedules/new",
    );
    const isDiscoveryNew = routeIds.has("/orgs/$org/organization/discovery/new");
    // Discovery's scan-detail leaf carries its job uid in `jobUid`, not `uid`
    // — gated on sectionKey so it never fires while some other organization
    // sub-route happens to be rendered with a `jobUid` in scope.
    const discoveryJobUid = sectionKey === "discovery" ? params.jobUid : undefined;
    const hasDeepLeaf =
      isPrivateLocationsRegister ||
      isReportScheduleNew ||
      isReportScheduleDetail ||
      isDiscoveryNew ||
      !!discoveryJobUid;
    const reportScheduleTitle = reportSchedule?.name || params.uid?.slice(0, 8);
    const sectionPath =
      sectionKey === "privateLocations"
        ? "/orgs/$org/organization/private-locations"
        : sectionKey === "reportSchedules"
          ? "/orgs/$org/organization/report-schedules"
          : sectionKey === "discovery"
            ? "/orgs/$org/organization/discovery"
            : null;

    return (
      <>
        {subLabel ? (
          <Link to="/orgs/$org/organization/members" params={{ org }} className={linkClass}><Building className={iconClass} />{t("organization", { ns: "common" })}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><Building className={iconClass} />{t("organization", { ns: "common" })}</span>
        )}
        {subLabel && (
          <>
            <BreadcrumbSeparator />
            {hasDeepLeaf && sectionPath ? (
              <Link to={sectionPath} params={{ org }} className={linkClass}>{subLabel}</Link>
            ) : (
              <span className={activeClass} aria-current="page">{subLabel}</span>
            )}
          </>
        )}
        {isPrivateLocationsRegister && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("register")}</span>
          </>
        )}
        {isReportScheduleNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {isReportScheduleDetail && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{reportScheduleTitle}</span>
          </>
        )}
        {isDiscoveryNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {discoveryJobUid && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{discoveryJobUid.slice(0, 8)}</span>
          </>
        )}
      </>
    );
  }

  // Server section
  const isServer = matches.some((m) => m.routeId.startsWith("/orgs/$org/server"));
  if (isServer) {
    const isWeb = routeIds.has("/orgs/$org/server/web");
    const isMail = routeIds.has("/orgs/$org/server/mail");
    const isAuth = routeIds.has("/orgs/$org/server/auth");
    const isPerformance = routeIds.has("/orgs/$org/server/performance");
    const subLabel = isWeb ? t("web") : isMail ? t("mail") : isAuth ? t("authentication") : isPerformance ? t("performance") : null;
    return (
      <>
        {subLabel ? (
          <Link to="/orgs/$org/server/web" params={{ org }} className={linkClass}><Server className={iconClass} />{t("server", { ns: "common" })}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><Server className={iconClass} />{t("server", { ns: "common" })}</span>
        )}
        {subLabel && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{subLabel}</span>
          </>
        )}
      </>
    );
  }

  if (isStatusPages) {
    const statusPageUid = params.statusPageUid;
    const isNew = routeIds.has("/orgs/$org/status-pages/new");
    const pageName = statusPage?.name || statusPageUid?.slice(0, 8);

    return (
      <>
        {statusPageUid || isNew ? (
          <Link to="/orgs/$org/status-pages" params={{ org }} className={linkClass}><Globe className={iconClass} />{t("statusPages")}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><Globe className={iconClass} />{t("statusPages")}</span>
        )}
        {isNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {statusPageUid && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{pageName}</span>
          </>
        )}
      </>
    );
  }

  if (isStatusUpdates) {
    const updateUid = params.updateUid;
    const isNew = routeIds.has("/orgs/$org/status-updates/new");
    const isEdit = routeIds.has("/orgs/$org/status-updates/$updateUid/edit");
    const label = statusUpdate?.title ?? updateUid?.slice(0, 8);

    return (
      <>
        {updateUid || isNew ? (
          <Link to="/orgs/$org/status-updates" params={{ org }} className={linkClass}>
            <Megaphone className={iconClass} />{t("statusUpdates")}
          </Link>
        ) : (
          <span className={activeClass} aria-current="page">
            <Megaphone className={iconClass} />{t("statusUpdates")}
          </span>
        )}
        {isNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {updateUid && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{label}</span>
          </>
        )}
        {isEdit && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("edit")}</span>
          </>
        )}
      </>
    );
  }

  const isTest = matches.some((m) => m.routeId.startsWith("/orgs/$org/test"));
  if (isTest) {
    return (
      <span className={activeClass} aria-current="page">
        <Bug className={iconClass} />
        {t("testTools")}
      </span>
    );
  }

  if (isChannels) {
    const integrationUid = params.integrationUid;
    const isNew = routeIds.has("/orgs/$org/integrations/new");
    const integrationName = connection?.name || integrationUid?.slice(0, 8);

    return (
      <>
        {integrationUid || isNew ? (
          <Link to="/orgs/$org/integrations" params={{ org }} className={linkClass}><Bell className={iconClass} />{t("integrations")}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><Bell className={iconClass} />{t("integrations")}</span>
        )}
        {isNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {integrationUid && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{integrationName}</span>
          </>
        )}
      </>
    );
  }

  if (isOnCall) {
    const uid = params.uid;
    const isNew = routeIds.has("/orgs/$org/on-call/new");
    const scheduleName = onCallSchedule?.name || uid;

    return (
      <>
        {uid || isNew ? (
          <Link to="/orgs/$org/on-call" params={{ org }} className={linkClass}><CalendarClock className={iconClass} />{t("onCall")}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><CalendarClock className={iconClass} />{t("onCall")}</span>
        )}
        {isNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {uid && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{scheduleName}</span>
          </>
        )}
      </>
    );
  }

  if (isEscalation) {
    const uid = params.uid;
    const isNew = routeIds.has("/orgs/$org/escalation-policies/new");
    const policyName = escalationPolicy?.name || uid;

    return (
      <>
        {uid || isNew ? (
          <Link to="/orgs/$org/escalation-policies" params={{ org }} className={linkClass}><ArrowUpRight className={iconClass} />{t("escalationPolicies")}</Link>
        ) : (
          <span className={activeClass} aria-current="page"><ArrowUpRight className={iconClass} />{t("escalationPolicies")}</span>
        )}
        {isNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {uid && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{policyName}</span>
          </>
        )}
      </>
    );
  }

  if (isDesignReference) {
    return (
      <span className={activeClass} aria-current="page">
        <Palette className={iconClass} />
        {t("designReference")}
      </span>
    );
  }

  if (isJobs) {
    const isDetail = isCheckJobDetail || isBackgroundJobDetail;
    const leaf = isCheckJobDetail
      ? checkJob?.checkName || params.checkJobUid?.slice(0, 8)
      : isBackgroundJobDetail
        ? backgroundJob?.type || params.jobUid?.slice(0, 8)
        : null;

    return (
      <>
        {isDetail ? (
          <Link
            to="/orgs/$org/jobs"
            params={{ org }}
            search={jobsAllOrgs ? { tab: "jobs", allOrgs: true } : { tab: "jobs" }}
            className={linkClass}
          >
            <Workflow className={iconClass} />
            {t("jobs")}
          </Link>
        ) : (
          <span className={activeClass} aria-current="page">
            <Workflow className={iconClass} />
            {t("jobs")}
          </span>
        )}
        {isDetail && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{leaf}</span>
          </>
        )}
      </>
    );
  }

  if (isMaintenance) {
    const isDetailOrEdit = isMwDetail || isMwEdit;
    const title = mw?.title || params.maintenanceWindowUid?.slice(0, 8);
    return (
      <>
        {isMwNew || isDetailOrEdit ? (
          <Link
            to="/orgs/$org/maintenance-windows"
            params={{ org }}
            className={linkClass}
          >
            <Wrench className={iconClass} />
            {t("maintenanceWindows")}
          </Link>
        ) : (
          <span className={activeClass} aria-current="page">
            <Wrench className={iconClass} />
            {t("maintenanceWindows")}
          </span>
        )}
        {isMwNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {isDetailOrEdit && (
          <>
            <BreadcrumbSeparator />
            {isMwEdit ? (
              <Link
                to="/orgs/$org/maintenance-windows/$maintenanceWindowUid"
                params={{
                  org,
                  maintenanceWindowUid: params.maintenanceWindowUid!,
                }}
                className={linkClass}
              >
                {title}
              </Link>
            ) : (
              <span className={activeClass} aria-current="page">{title}</span>
            )}
          </>
        )}
        {isMwEdit && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("edit")}</span>
          </>
        )}
      </>
    );
  }

  if (isSlos) {
    const isDetailOrEdit = isSlosDetail || isSlosEdit;
    const title = slo?.name || params.uid?.slice(0, 8);
    return (
      <>
        {isSlosNew || isDetailOrEdit ? (
          <Link to="/orgs/$org/slos" params={{ org }} className={linkClass}>
            <Target className={iconClass} />
            {t("slos")}
          </Link>
        ) : (
          <span className={activeClass} aria-current="page">
            <Target className={iconClass} />
            {t("slos")}
          </span>
        )}
        {isSlosNew && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("new")}</span>
          </>
        )}
        {isDetailOrEdit && (
          <>
            <BreadcrumbSeparator />
            {isSlosEdit ? (
              <Link
                to="/orgs/$org/slos/$uid"
                params={{ org, uid: params.uid! }}
                className={linkClass}
              >
                {title}
              </Link>
            ) : (
              <span className={activeClass} aria-current="page">{title}</span>
            )}
          </>
        )}
        {isSlosEdit && (
          <>
            <BreadcrumbSeparator />
            <span className={activeClass} aria-current="page">{t("edit")}</span>
          </>
        )}
      </>
    );
  }

  if (isNotifications) {
    return (
      <span className={activeClass} aria-current="page">
        <BellRing className={iconClass} />
        {t("myAlerts")}
      </span>
    );
  }

  return null;
}

function OrgLayout() {
  const { org } = Route.useParams();
  const location = useLocation();
  const navigate = useNavigate();
  const auth = useAuth();
  const { t } = useTranslation("org");
  // Anchored to the org-level login/register routes — see isOrgPublicRoute for
  // why a bare `.endsWith("/register")` is wrong, and why the org param must
  // not be interpolated into the pattern here.
  const isLoginPage = isOrgPublicRoute(location.pathname);
  // The leaf of the COMMITTED matches: what <Outlet/> renders right now,
  // which can lag behind `location` during a navigation.
  const committedLeafPathname = useMatches({
    select: (matches) => matches[matches.length - 1]?.pathname,
  });
  // Whether the router is mid-flight between two DIFFERENT orgs, i.e. whether
  // `location` and `org` above are describing the same URL at all
  // (spec 2026-09-12-01 §B).
  //
  // They are two different stores: `router.state.location` flips to the
  // PENDING destination the moment a navigation starts, while
  // `Route.useParams()` keeps the COMMITTED params until the new matches land.
  // Navigating `/orgs/test/login` → `/orgs/demo` therefore commits a render
  // describing two URLs at once — `{ pathname: "/orgs/demo", org: "test" }`,
  // reproduced under Playwright for this spec — and that was enough for the
  // non-member fallback below to fire and warn "You don't have access to test
  // — showing demo instead." about a navigation the app itself was making.
  // Entering the live demo did it every single time.
  //
  // Deliberately NOT fixed by moving `isLoginPage` onto the match store: it
  // also decides what this layout RENDERS, and both cross-org guards double as
  // the gate that keeps children from mounting (and firing org-scoped queries)
  // against an org the session cannot use. Holding that gate open on the
  // pathname's schedule, as it has always been, is what keeps a cross-org exit
  // free of 403s. What the tear must suppress is only the ACTION — the toast
  // and the corrective navigation — for a destination the router is already on
  // its way to.
  const pendingOrg = orgFromPathname(location.pathname);
  const routerSnapshotIsTorn = pendingOrg !== null && pendingOrg !== org;
  const [commandMenuOpen, setCommandMenuOpen] = useState(false);
  const bugReportEnabled = useBugReportEnabled();
  // Off on the public pages: they render no dialog here, and /login runs its
  // own reporter (solidping-business#33) that must not share the shortcut.
  const feedback = useFeedback({ enabled: bugReportEnabled && !isLoginPage, org });

  // Auto switch-org on cross-org navigation. Org access is enforced by
  // token-scope equality on every surface (REST + live WS): a token minted for
  // org A is denied on org B even for a genuine member (spec 2026-07-15-01). So
  // when a non-super-admin member lands on an org that differs from the token's
  // org, re-mint the session for the URL's org BEFORE any org-scoped request or
  // WS dial fires — otherwise the whole page 403s and the live socket 4403s.
  // Super-admins cross orgs on their claims alone and never need a switch;
  // non-members fall through to the normal 403 ("Permission Denied") handling.
  // orgSwitchFailed holds the slug a switch attempt failed for (so we stop
  // gating and let normal 403 handling take over); switchingForOrgRef dedupes
  // the in-flight switch so the effect fires switchOrg at most once per target.
  const [orgSwitchFailed, setOrgSwitchFailed] = useState<string | null>(null);
  const switchingForOrgRef = useRef<string | null>(null);
  //
  // An org-less session (auth.org === null) counts as "another org" here: a
  // federated login refused elsewhere must still reach the orgs it belongs to
  // (spec 2026-09-25-15). See lib/org-switch.ts.
  const needsOrgSwitch = needsOrgSwitchFor(
    org,
    {
      isAuthenticated: auth.isAuthenticated,
      isLoading: auth.isLoading,
      org: auth.org,
      organizations: auth.organizations,
      isSuperAdmin: auth.user?.isSuperAdmin === true,
    },
    isLoginPage,
  );

  useEffect(() => {
    if (!needsOrgSwitch) {
      switchingForOrgRef.current = null;
      return;
    }
    // `org` is the org the router is LEAVING, not the one it is heading to —
    // re-minting the session for it now would be undone a moment later, and
    // could revert the destination org's own switch. The gate above still
    // holds the children back; this just defers the decision by a render.
    if (routerSnapshotIsTorn) return;
    // Already switching for, or already gave up on, this exact org.
    if (switchingForOrgRef.current === org || orgSwitchFailed === org) return;
    // A switcher UI (AppSidebar, CommandMenu, the organizations page) is
    // already mid-`switchOrg()` — its own state update can transiently make
    // this guard see a mismatch against the URL it hasn't navigated away
    // from yet. Firing here would race with (and can revert) that in-flight
    // switch; see isSwitchOrgInFlight's doc comment in AuthContext.tsx. Skip
    // — the caller's own navigate() will bring the URL in line once it
    // finishes, at which point needsOrgSwitch naturally re-evaluates false.
    if (isSwitchOrgInFlight()) return;
    switchingForOrgRef.current = org;
    // On success, auth.org updates and needsOrgSwitch flips false, clearing the
    // gate below. On failure (transient/race), record it so we fall through to
    // normal request handling rather than pinning a loader forever.
    auth.switchOrg(org).catch(() => setOrgSwitchFailed(org));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [needsOrgSwitch, org, orgSwitchFailed, routerSnapshotIsTorn]);

  // The complementary case (spec 2026-09-08-01 §C): the URL names an org this
  // session is NOT a member of. Until now those "fell through to the normal
  // 403 handling" — every child query answered 403, QueryErrorView rendered
  // "Permission Denied", and its "Return to dashboard" button linked back to
  // the very same org. A dead end, reachable from a bookmark to an org you
  // were removed from, a link a colleague pasted from THEIR org, or a slug in
  // an old email — even though the client already holds the list of orgs the
  // user can use.
  //
  // Redirect to the ORG ROOT of the picked org, never the current sub-path:
  // check / status-page / incident uids do not carry across organizations, so
  // a preserved sub-path would just 404 one hop later.
  //
  // Super admins are untouched (pickAccessibleOrg step 1), and so is a member
  // who merely lacks a ROLE for one page — that still gets Permission Denied
  // from QueryErrorView. This removes only the non-member dead end.
  const accessibleOrg = pickAccessibleOrg(org, {
    org: auth.org,
    organizations: auth.organizations,
    isSuperAdmin: auth.user?.isSuperAdmin === true,
  });
  const redirectingForOrgRef = useRef<string | null>(null);

  // solidping-business#150: before moving anyone off an org they are not a
  // member of, find out whether it exists. The org-scoped routes answer 404
  // ORGANIZATION_NOT_FOUND for a slug that resolves to nothing, to members and
  // non-members alike, and 403 for an existing org the session can't use. A
  // missing org is reported as such and left (the effect further down); an
  // existing one keeps the usual redirect for a non-member, with a Request
  // access button, and is simply shown to a super admin. Members are never
  // probed: a membership exists by definition.
  const isSuperAdmin = auth.user?.isSuperAdmin === true;
  const isNonMemberOfUrlOrg =
    auth.isAuthenticated &&
    !auth.isLoading &&
    !isLoginPage &&
    !auth.organizations.some((o) => o.slug === org);
  // Not while the app is already leaving this org: probing it would only
  // collect a 403 on the way out (the redirect effects below skip it too).
  const needsOrgExistenceProbe = isNonMemberOfUrlOrg && !routerSnapshotIsTorn;
  const orgExists = useOrgExists(org, needsOrgExistenceProbe);
  const orgIsMissing = needsOrgExistenceProbe && orgExists.data === false;
  // Nothing org-scoped may mount until the org is known to exist.
  const probingOrgExistence = isNonMemberOfUrlOrg && orgExists.data === undefined;

  const needsAccessibleOrgRedirect =
    auth.isAuthenticated &&
    // Never on a session that is still resolving: an authenticated render can
    // still carry an EMPTY organizations list while applyLoginResponse's
    // /auth/me fallback is in flight, and pickAccessibleOrg reads that as "no
    // organization at all". AuthContext holds isLoading up across that fetch
    // precisely so this gate covers it — the login page's twin branch gates on
    // the same flag.
    !auth.isLoading &&
    !isLoginPage &&
    // A missing org is the missing-org effect's job; wait for the probe.
    orgExists.data === true &&
    accessibleOrg !== org;

  useEffect(() => {
    if (!needsAccessibleOrgRedirect) {
      redirectingForOrgRef.current = null;
      return;
    }
    // The app is ALREADY navigating out of this org — `org` is the one being
    // left, and `accessibleOrg` is very often the one being entered. Toasting
    // here tells a visitor they were refused something they never asked for;
    // the demo's front door did it on every entry. The render gate below still
    // holds, so nothing mounts against the stale org meanwhile, and when the
    // matches land this re-evaluates against a snapshot that agrees with
    // itself.
    if (routerSnapshotIsTorn) return;
    // At most one redirect per URL org — the same loop guard the switch effect
    // above uses, and what makes a helper that disagreed with itself a bounded
    // bug rather than an infinite ping-pong.
    if (redirectingForOrgRef.current === org) return;
    // A switcher UI is mid-`switchOrg()`: auth.org transiently disagrees with
    // a URL its caller has not navigated away from yet. See
    // isSwitchOrgInFlight's doc comment in AuthContext.tsx.
    if (isSwitchOrgInFlight()) return;
    redirectingForOrgRef.current = org;

    if (accessibleOrg === null) {
      navigate({ to: "/no-org", replace: true });
      return;
    }
    showAccessRedirectToast(org, accessibleOrg, t);
    navigate({
      to: "/orgs/$org",
      params: { org: accessibleOrg },
      replace: true,
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [needsAccessibleOrgRedirect, org, accessibleOrg, routerSnapshotIsTorn]);

  // The URL names an org that does not exist (solidping-business#150): say so
  // and go to an org the session can use, super admin or not. Before, a non-
  // member was told they lacked access "or it doesn't exist", and a super
  // admin stayed on the slug with every page rendering empty.
  const missingOrgFallback = pickFallbackOrg({
    org: auth.org,
    organizations: auth.organizations,
    isSuperAdmin,
  });
  const missingOrgRedirectRef = useRef<string | null>(null);

  useEffect(() => {
    if (!orgIsMissing) {
      missingOrgRedirectRef.current = null;
      return;
    }
    // Same guards as the non-member redirect above.
    if (routerSnapshotIsTorn) return;
    if (missingOrgRedirectRef.current === org) return;
    if (isSwitchOrgInFlight()) return;
    missingOrgRedirectRef.current = org;

    if (missingOrgFallback === null) {
      toast.warning(t("accessRedirect.notFound", { requested: org }));
      navigate({ to: "/no-org", replace: true });
      return;
    }
    toast.warning(
      t("accessRedirect.notFoundShowing", { requested: org, shown: missingOrgFallback }),
    );
    navigate({
      to: "/orgs/$org",
      params: { org: missingOrgFallback },
      replace: true,
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [orgIsMissing, org, missingOrgFallback, routerSnapshotIsTorn]);

  // Login page should render without sidebar. The location may already be
  // the pending /login while the outlet still renders the page being left:
  // that page must not render bare (see canRenderBareOutlet).
  if (isLoginPage) {
    if (!canRenderBareOutlet(location.pathname, committedLeafPathname)) {
      return (
        <div className="flex items-center justify-center h-screen">
          <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
        </div>
      );
    }
    return <Outlet />;
  }

  // Redirect to login once auth finishes loading and user is not authenticated.
  // This covers the case where beforeLoad allowed through while auth was still loading.
  if (auth.isLoading || !auth.isAuthenticated) {
    if (!auth.isLoading) {
      const basepath = import.meta.env.VITE_BASE_URL || "";
      const returnTo = basepath + location.pathname + (location.searchStr || "");
      navigate({
        to: "/orgs/$org/login",
        params: { org },
        search: { session_expired: false, returnTo },
        replace: true,
      });
    }
    return <div className="flex items-center justify-center h-screen"><Loader2 className="h-8 w-8 animate-spin text-muted-foreground" /></div>;
  }

  // Block child rendering (and the LiveEventsProvider's WS dial) until the
  // session token is scoped to the URL's org. Skip the gate if the switch
  // failed — better to render and let per-request 403s surface than to hang.
  if (needsOrgSwitch && orgSwitchFailed !== org) {
    return (
      <div className="flex items-center justify-center h-screen">
        <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
      </div>
    );
  }

  // Same gate for the non-member redirect (spec 2026-09-08-01 §C). Without it
  // the children mount and fire their org-scoped queries during the render
  // that precedes the redirect effect — child effects run before the parent's
  // — so the user would collect a burst of 403s (and a 4403 WS close) on the
  // way OUT of an org they were never allowed into. No escape hatch is needed
  // here: unlike a switch, this decision is local and cannot fail.
  if (needsAccessibleOrgRedirect || probingOrgExistence || orgIsMissing) {
    return (
      <div className="flex items-center justify-center h-screen">
        <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
      </div>
    );
  }

  return (
    <LiveEventsProvider org={org}>
    <SidebarProvider defaultOpen={true}>
      <AppSidebar />
      <CommandMenu open={commandMenuOpen} onOpenChange={setCommandMenuOpen} />
      <ShortcutsHelp />
      <SidebarInset className="md:ml-0">
        {/* h-12 (48px), not h-16: this bar holds a sidebar toggle, a breadcrumb
            and two icon buttons, and every page repeats the breadcrumb leaf as
            its own <h1> immediately below — 64px of chrome bought nothing but
            lost content height. Translucent with a blur so content scrolling
            under it stays legible behind the breadcrumbs. */}
        <header className="relative flex h-12 shrink-0 items-center gap-2 border-b bg-background/60 px-4 backdrop-blur">
          <SidebarTrigger className="-ml-1" data-testid="sidebar-trigger" />
          <Separator orientation="vertical" className="mr-2 h-4" />
          <div className="contents" data-testid="breadcrumbs">
            <Breadcrumbs org={org} />
          </div>
          <div className="ml-auto flex items-center gap-1">
            {bugReportEnabled && (
              <FeedbackButton onClick={() => void feedback.open()} isCapturing={feedback.isCapturing} />
            )}
            <CommandMenuTrigger onOpen={() => setCommandMenuOpen(true)} />
          </div>
        </header>
        {bugReportEnabled && (
          <FeedbackDialog
            open={feedback.isOpen}
            onOpenChange={(next) => (next ? null : feedback.close())}
            screenshot={feedback.screenshot}
            isCapturing={feedback.isCapturing}
            onSubmit={feedback.submit}
          />
        )}
        {/* A 16px gutter on a phone, more air from sm up, and a max width so
            lines and tables stay readable on a very wide monitor.

            overflow-x-clip, not overflow-auto: the window is what scrolls
            (this box grows with its content), and any non-visible overflow
            other than `clip` makes this box a scroll container that never
            scrolls, which silently disables every `position: sticky` inside
            it (the check form's and the status page form's sticky action
            rows, spec 2026-11-27-01). Wide content still never widens the
            page; tables scroll in their own wrapper. */}
        <div className="relative flex-1 overflow-x-clip px-4 py-4 sm:px-6 sm:py-6">
          <div className="mx-auto w-full max-w-[1400px]">
            {/* Above the content on EVERY page of the org, not just the
                dashboard: a visitor who deep-links into a check detail must
                learn the sandbox rules there too. */}
            <DemoBanner org={org} />
            {/* Super-admin impersonation (spec 2026-09-29-03): on every org
                page, never dismissible. */}
            <ImpersonationBanner />
            {/* Super admins only: no master key, secrets in plaintext. */}
            <CredentialsEncryptionBanner />
            {/* Super admins only: a region has too few or too many workers. */}
            <CapacityBanner org={org} />
            <Outlet />
          </div>
        </div>
      </SidebarInset>
    </SidebarProvider>
    </LiveEventsProvider>
  );
}
