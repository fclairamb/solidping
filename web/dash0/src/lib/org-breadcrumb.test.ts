import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import {
  ORG_DETAIL_ROUTES,
  ORG_SECTION_LABELS,
  orgSectionPath,
  resolveOrgBreadcrumb,
} from "./org-breadcrumb";

// Read as text: importing the generated tree would load every page of the app.
const routeTree = readFileSync(
  path.join(path.dirname(fileURLToPath(import.meta.url)), "../routeTree.gen.ts"),
  "utf8",
);
const byId = /export interface FileRoutesById \{([^}]*)\}/.exec(routeTree)?.[1] ?? "";
const orgRouteIds = [...byId.matchAll(/'([^']+)'/g)]
  .map((match) => match[1])
  .filter((id) => orgSectionPath(id));

describe("organization breadcrumb", () => {
  it("finds the organization routes in the route tree", () => {
    expect(orgRouteIds).toContain("/orgs/$org/organization/audit");
    expect(orgRouteIds).toContain("/orgs/$org/organization_/access-review");
  });

  it.each(orgRouteIds)("%s has its crumbs", (routeId) => {
    const sectionPath = orgSectionPath(routeId) ?? "";
    expect(resolveOrgBreadcrumb([routeId])).toEqual({
      section: sectionPath.split("/")[0],
      detail: sectionPath.includes("/") ? sectionPath : null,
    });
  });

  it("lists no route that no longer exists", () => {
    const paths = orgRouteIds.map(orgSectionPath);
    for (const route of [...Object.keys(ORG_SECTION_LABELS), ...ORG_DETAIL_ROUTES]) {
      expect(paths).toContain(route);
    }
  });

  it("has no section on the section root, and nothing outside it", () => {
    expect(resolveOrgBreadcrumb(["/orgs/$org", "/orgs/$org/organization"])).toEqual({
      section: null,
      detail: null,
    });
    expect(resolveOrgBreadcrumb(["/orgs/$org", "/orgs/$org/checks/"])).toBeNull();
    expect(resolveOrgBreadcrumb(["/orgs/$org/account/organizations/new"])).toBeNull();
  });
});
