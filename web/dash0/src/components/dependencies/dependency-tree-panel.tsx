import { useTranslation } from "react-i18next";
import { Link } from "@tanstack/react-router";
import { Crosshair, ExternalLink, Pencil, Siren } from "lucide-react";
import type { GraphNode } from "@/api/hooks";
import { StatusBadge } from "@/components/shared/status-badge";
import { CheckTypeBadge } from "@/components/shared/check-type-identity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { TimeAgo } from "@/components/ui/time-ago";

// Detail panel for the dependency tree page (spec
// specs/done/2026/12/2026-12-06-01-dependency-tree.md §"Detail panel"). Read-only:
// every action is a link or a URL-state callback; nothing here mutates data.
// Editing dependencies stays on the check edit route.
//
// Presentational, like the canvas and fallback table: the page owns `sel` and
// `focus` URL state and hands them down as props/callbacks. The page picks
// the side (bottom sheet on phones, right sheet from md up — spec §"Mobile").

export interface DependencyTreePanelProps {
  /** The selected node, resolved by the page from the `sel` search param.
   * The sheet only renders when this is set. */
  node: GraphNode | undefined;
  org: string;
  /** Check group uid → display name; the uid is shown until it resolves. */
  groupNames?: ReadonlyMap<string, string>;
  open: boolean;
  /** Bottom on phones (spec §"Mobile"), right from md up. */
  side: "right" | "bottom";
  /** Whether this node is the current `focus` — the focus action becomes
   * "clear focus" so the button never silently no-ops. */
  focusActive: boolean;
  /** Closing the sheet clears the `sel` search param. */
  onOpenChange: (open: boolean) => void;
  onFocus: (uid: string) => void;
  onClearFocus: () => void;
}

export function DependencyTreePanel({
  node,
  org,
  groupNames,
  open,
  side,
  focusActive,
  onOpenChange,
  onFocus,
  onClearFocus,
}: DependencyTreePanelProps) {
  const { t } = useTranslation("dependencyTree");

  if (!node) return null;

  // §"Health semantics": the rollup distinction is the point of the feature —
  // say it in words, not just through the canvas ring styles.
  const incidentLine = node.openIncident
    ? node.incidentRolledUp
      ? t("incident.rolledUp")
      : t("incident.rootCause")
    : undefined;

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side={side}
        className="flex flex-col gap-0 overflow-y-auto sm:max-w-sm"
        data-testid="dependency-tree-panel"
      >
        <SheetHeader className="space-y-3 text-left">
          <SheetTitle asChild>
            <Link
              to="/orgs/$org/checks/$checkUid"
              params={{ org, checkUid: node.uid }}
              className="text-base font-semibold hover:underline"
              data-testid="dependency-tree-panel-name"
            >
              {node.name}
            </Link>
          </SheetTitle>
          <div className="flex flex-wrap items-center gap-2">
            <StatusBadge status={node.status} />
            {node.type && <CheckTypeBadge type={node.type} />}
            {/* An "Enabled" badge on every node is noise — only the
                exceptional state gets one. `enabled` is not omitempty on the
                server, so `false` is explicit; `undefined` means an older
                payload, and says nothing. */}
            {node.enabled === false && (
              <Badge variant="outline">{t("panel.disabled")}</Badge>
            )}
          </div>
          {incidentLine && (
            <SheetDescription className="text-sm">
              {incidentLine}
            </SheetDescription>
          )}
        </SheetHeader>

        <Separator className="my-4" />

        <dl className="space-y-3 text-sm">
          <div className="flex items-center justify-between gap-4">
            <dt className="text-muted-foreground">{t("panel.checkType")}</dt>
            <dd>
              <CheckTypeBadge type={node.type} />
            </dd>
          </div>
          <div className="flex items-center justify-between gap-4">
            <dt className="text-muted-foreground">{t("panel.group")}</dt>
            <dd>
              {node.checkGroupUid ? (
                // The check group's page is its edit route — the only group
                // route that exists (routes/orgs/$org/check-groups.$uid.edit.tsx).
                <Link
                  to="/orgs/$org/check-groups/$uid/edit"
                  params={{ org, uid: node.checkGroupUid }}
                  className="hover:underline"
                  data-testid="dependency-tree-panel-group-link"
                >
                  {groupNames?.get(node.checkGroupUid) ?? node.checkGroupUid}
                </Link>
              ) : (
                <span className="text-muted-foreground">—</span>
              )}
            </dd>
          </div>
          <div className="flex items-center justify-between gap-4">
            <dt className="text-muted-foreground">
              {t("panel.lastStatusChange")}
            </dt>
            <dd>
              {node.statusChangedAt ? (
                <TimeAgo date={node.statusChangedAt} />
              ) : (
                <span className="text-muted-foreground">—</span>
              )}
            </dd>
          </div>
        </dl>

        <Separator className="my-4" />

        <div className="flex flex-col gap-2 pb-2">
          <Button
            asChild
            className="w-full"
            variant="outline"
            data-testid="dependency-tree-panel-open-check"
          >
            <Link
              to="/orgs/$org/checks/$checkUid"
              params={{ org, checkUid: node.uid }}
              data-testid="dependency-tree-panel-open-check-link"
            >
              <ExternalLink className="mr-2 h-4 w-4" />
              {t("panel.openCheck")}
            </Link>
          </Button>
          <Button
            asChild
            className="w-full"
            variant="outline"
            data-testid="dependency-tree-panel-edit-dependencies"
          >
            <Link
              to="/orgs/$org/checks/$checkUid/edit"
              params={{ org, checkUid: node.uid }}
              search={{ section: "dependencies" }}
              data-testid="dependency-tree-panel-edit-dependencies-link"
            >
              <Pencil className="mr-2 h-4 w-4" />
              {t("panel.editDependencies")}
            </Link>
          </Button>
          <Button
            asChild
            className="w-full"
            variant="outline"
            data-testid="dependency-tree-panel-open-incidents"
          >
            <Link
              to="/orgs/$org/incidents"
              params={{ org }}
              // Suppressed incidents included: a paging-suppressed incident is what
              // draws the dashed ring, so hiding them could show an empty list.
              search={{ checkUid: node.uid, state: "all", showSuppressed: true }}
              data-testid="dependency-tree-panel-open-incidents-link"
            >
              <Siren className="mr-2 h-4 w-4" />
              {t("panel.openIncidents")}
            </Link>
          </Button>
          <Button
            type="button"
            className="w-full"
            variant="ghost"
            onClick={() => (focusActive ? onClearFocus() : onFocus(node.uid))}
            data-testid="dependency-tree-panel-focus"
          >
            <Crosshair className="mr-2 h-4 w-4" />
            {focusActive ? t("actions.clearFocus") : t("panel.focus")}
          </Button>
        </div>
      </SheetContent>
    </Sheet>
  );
}
