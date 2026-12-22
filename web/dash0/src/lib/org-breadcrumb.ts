/**
 * Which crumbs a route of the Organization section gets, from its route id.
 *
 * Kept out of the `$org` layout so org-breadcrumb.test.ts can compare these
 * tables with the generated route tree, and organization.test.tsx with the
 * tabs the section renders: a new tab or page without an entry fails there.
 */

const ORG_SECTION_ROOT = "/orgs/$org/organization";

/** First path segment under /organization -> `nav` i18n key (the tab's own). */
export const ORG_SECTION_LABELS = {
  members: "members",
  invitations: "invitations",
  requests: "requests",
  teams: "teams",
  knowledge: "knowledge",
  usage: "usage",
  "private-locations": "privateLocations",
  discovery: "discovery",
  "report-schedules": "reportSchedules",
  parameters: "parameters",
  audit: "audit",
  "access-review": "accessReview",
  compliance: "compliance",
  // Not a tab: the old URL of the MCP page, which redirects.
  ai: "ai",
  settings: "settings",
} as const;

export type OrgSection = keyof typeof ORG_SECTION_LABELS;

/** Pages below a section's own page: they get a third crumb. */
export const ORG_DETAIL_ROUTES = [
  "members/$memberUid/paging",
  "teams/new",
  "teams/$team",
  "private-locations/register",
  "private-locations/reseal",
  "private-locations/agents/$uid",
  "private-locations/regions/$slug",
  "discovery/checks/$checkUid",
  "report-schedules/new",
  "report-schedules/$uid",
] as const;

export type OrgDetailRoute = (typeof ORG_DETAIL_ROUTES)[number];

/**
 * The path of a route id under /organization ("" for the section itself), or
 * null outside the section. The `_` of an un-nested route
 * (`organization_/access-review`, `members_/$memberUid/paging`) only opts out
 * of the parent's layout, so it is dropped: the page still belongs there.
 */
export function orgSectionPath(routeId: string): string | null {
  const path = routeId.replace(/_\//g, "/").replace(/\/$/, "");
  if (path === ORG_SECTION_ROOT) return "";
  return path.startsWith(`${ORG_SECTION_ROOT}/`) ? path.slice(ORG_SECTION_ROOT.length + 1) : null;
}

export interface OrgBreadcrumb {
  section: OrgSection | null;
  detail: OrgDetailRoute | null;
}

/** The crumbs of the matched routes, or null outside the Organization section. */
export function resolveOrgBreadcrumb(routeIds: Iterable<string>): OrgBreadcrumb | null {
  const paths = [...routeIds].map(orgSectionPath).filter((path) => path !== null);
  if (paths.length === 0) return null;

  const segments = new Set(paths.map((path) => path.split("/")[0]));
  const sections = Object.keys(ORG_SECTION_LABELS) as OrgSection[];

  return {
    section: sections.find((section) => segments.has(section)) ?? null,
    detail: ORG_DETAIL_ROUTES.find((route) => paths.includes(route)) ?? null,
  };
}
