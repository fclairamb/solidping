// The grouped table of suggested checks, shared by the page of a scan and the
// suggestions of a check (spec 2026-12-19-04, C1): one card per thing (a
// host, a container), one row per suggested check, with a checkbox, the name,
// the type, and on the rows a check found, the relation to its source.
import { useTranslation } from "react-i18next";
import { AlertTriangle, RotateCcw, Trash2 } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Checkbox } from "@/components/ui/checkbox";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { CheckTypeBadge } from "@/components/shared/check-type-identity";
import type { DiscoveredCheck, DiscoveryRelation } from "@/api/hooks";
import { labelErrors, rowState } from "@/lib/discovery-from-checks";

// configHint summarizes a discovered check's config into a short string
// (url / host:port / host / container) for display.
export function configHint(check: DiscoveredCheck): string {
  const cfg = check.config ?? {};
  if (typeof cfg.url === "string") return cfg.url;
  if (cfg.host !== undefined && cfg.port !== undefined) {
    return `${String(cfg.host)}:${String(cfg.port)}`;
  }
  if (cfg.host !== undefined) return String(cfg.host);
  if (typeof cfg.containerName === "string") return cfg.containerName;
  return "";
}

// CheckGroup is the render-time grouping of discovered checks by groupKey.
export interface CheckGroup {
  key: string;
  label: string;
  source: string;
  region?: string;
  metadata?: Record<string, unknown>;
  checks: DiscoveredCheck[];
}

// groupChecks groups a flat discovered-check list by groupKey, preserving order.
export function groupChecks(checks: DiscoveredCheck[]): CheckGroup[] {
  const byKey = new Map<string, CheckGroup>();
  for (const c of checks) {
    let g = byKey.get(c.groupKey);
    if (!g) {
      g = {
        key: c.groupKey,
        label: c.groupLabel || c.groupKey,
        source: c.source,
        region: c.region,
        metadata: c.metadata,
        checks: [],
      };
      byKey.set(c.groupKey, g);
    }
    g.checks.push(c);
  }
  return Array.from(byKey.values());
}

/** isSelectable: only a new suggestion can be promoted. */
export function isSelectable(check: DiscoveredCheck): boolean {
  return rowState(check) === "new";
}

// healthBadgeVariant maps a container health word to a badge variant.
function healthBadgeVariant(
  health: string,
): "default" | "secondary" | "destructive" | "outline" {
  switch (health) {
    case "healthy":
      return "default";
    case "unhealthy":
      return "destructive";
    default:
      return "outline";
  }
}

// replicaBadgeVariant maps a ready/desired ratio to a badge variant: all ready
// → default (green), some ready → secondary, none ready → destructive.
function replicaBadgeVariant(
  ready: number,
  desired: number,
): "default" | "secondary" | "destructive" | "outline" {
  if (desired === 0) return "outline";
  if (ready >= desired) return "default";
  if (ready === 0) return "destructive";
  return "secondary";
}

// KubernetesBadges renders the k8s-specific group hints: a kind badge, a
// ready/desired replica badge, and one badge per externally-reachable endpoint.
function KubernetesBadges({ metadata }: { metadata: Record<string, unknown> }) {
  const { t } = useTranslation("discovery");

  const kind = typeof metadata.kind === "string" ? metadata.kind : "";
  const desired =
    typeof metadata.desiredReplicas === "number" ? metadata.desiredReplicas : 0;
  const ready =
    typeof metadata.readyReplicas === "number" ? metadata.readyReplicas : 0;
  const endpoints = Array.isArray(metadata.endpoints)
    ? (metadata.endpoints as Record<string, unknown>[])
    : [];

  return (
    <div className="flex flex-wrap items-center gap-1">
      {kind && <Badge variant="secondary">{kind}</Badge>}
      <Badge variant={replicaBadgeVariant(ready, desired)}>
        {t("replicaCount", { ready, desired })}
      </Badge>
      {endpoints.map((ep, i) => {
        const addr = typeof ep.address === "string" ? ep.address : "";
        const port = typeof ep.port === "number" ? ep.port : undefined;
        const label = addr
          ? port !== undefined
            ? `${addr}:${port}`
            : addr
          : typeof ep.source === "string"
            ? ep.source
            : "";
        if (!label) return null;
        return (
          <Badge key={i} variant="outline" className="font-mono text-xs">
            {label}
          </Badge>
        );
      })}
    </div>
  );
}

// MetadataBadges renders a group's metadata hints as small badges. It handles
// the LAN/Freebox shape (open ports, ICMP), the container shape (image, state,
// health status), and the kubernetes shape (kind, replicas, endpoints).
function MetadataBadges({ metadata }: { metadata?: Record<string, unknown> }) {
  const { t } = useTranslation("discovery");
  if (!metadata) return null;

  // Kubernetes metadata: kind + replicas + endpoints (distinct keys).
  if (metadata.kind !== undefined || metadata.desiredReplicas !== undefined) {
    return <KubernetesBadges metadata={metadata} />;
  }

  // Container metadata: image / state / health.
  const image = typeof metadata.image === "string" ? metadata.image : "";
  const state = typeof metadata.state === "string" ? metadata.state : "";
  const health =
    typeof metadata.healthStatus === "string" ? metadata.healthStatus : "";

  if (image || state || health) {
    return (
      <div className="flex flex-wrap items-center gap-1">
        {image && (
          <Badge variant="outline" className="font-mono text-xs">
            {image}
          </Badge>
        )}
        {state && <Badge variant="secondary">{state}</Badge>}
        {health && <Badge variant={healthBadgeVariant(health)}>{health}</Badge>}
      </div>
    );
  }

  // LAN / Freebox metadata: open ports + ICMP.
  const ports = Array.isArray(metadata.openPorts)
    ? (metadata.openPorts as number[])
    : [];
  const icmp = metadata.icmpReachable === true;

  return (
    <div className="flex flex-wrap items-center gap-1">
      {icmp && <Badge variant="outline">{t("icmpReachable")}</Badge>}
      {ports.length > 0 && (
        <Badge variant="outline" className="font-mono text-xs">
          {ports.join(", ")}
        </Badge>
      )}
    </div>
  );
}

// RelationControl shows the relation of a row a check found to its source. A
// new "depends" row offers to promote it as autonomous instead.
function RelationControl({
  check,
  value,
  onChange,
}: {
  check: DiscoveredCheck;
  value?: DiscoveryRelation;
  onChange?: (relation: DiscoveryRelation) => void;
}) {
  const { t } = useTranslation("discovery");
  if (!check.relation) return null;
  const relation = value ?? check.relation;

  if (check.relation === "depends" && isSelectable(check) && onChange) {
    return (
      <Select value={relation} onValueChange={(v) => onChange(v as DiscoveryRelation)}>
        <SelectTrigger
          className="h-8 w-full text-xs sm:w-48"
          aria-label={t("relation.label")}
          data-testid="discovery-relation-select"
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="depends" data-testid="discovery-relation-depends">
            {t("relation.depends")}
          </SelectItem>
          <SelectItem value="autonomous" data-testid="discovery-relation-autonomous">
            {t("relation.autonomous")}
          </SelectItem>
        </SelectContent>
      </Select>
    );
  }

  return (
    <Badge variant="outline" data-testid="discovery-relation-badge" data-relation={relation}>
      {t(`relation.${relation}`)}
    </Badge>
  );
}

export interface GroupCardProps {
  group: CheckGroup;
  selected: Record<string, boolean>;
  onToggleCheck: (uid: string) => void;
  onToggleGroup: (group: CheckGroup, checked: boolean) => void;
  /** Omitted: no group dismissal (the Dismissed tab). */
  onDismissGroup?: (group: CheckGroup) => void;
  onDismissCheck: (check: DiscoveredCheck) => void;
  /** Restores a dismissed row; shown on dismissed rows only. */
  onRestoreCheck?: (check: DiscoveredCheck) => void;
  /** The relation chosen per row uid, for the rows a check found. */
  relations?: Record<string, DiscoveryRelation>;
  onRelationChange?: (uid: string, relation: DiscoveryRelation) => void;
}

export function GroupCard({
  group,
  selected,
  onToggleCheck,
  onToggleGroup,
  onDismissGroup,
  onDismissCheck,
  onRestoreCheck,
  relations,
  onRelationChange,
}: GroupCardProps) {
  const { t } = useTranslation("discovery");
  // "Select all" only governs promotable rows: promoted, gone or dismissed
  // checks can never be (re-)selected, so counting them would leave the
  // header checkbox stuck unchecked.
  const promotable = group.checks.filter(isSelectable);
  const ignoredLabels = labelErrors(group.checks);
  const allSelected =
    promotable.length > 0 && promotable.every((c) => selected[c.uid]);

  return (
    <Card data-testid="discovery-group" data-group-label={group.label}>
      <CardHeader className="pb-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Checkbox
              checked={allSelected}
              disabled={promotable.length === 0}
              onCheckedChange={(v) => onToggleGroup(group, !!v)}
              aria-label={t("selectAllInGroup")}
              data-testid="discovery-group-select"
            />
            <CardTitle className="min-w-0 break-all font-mono text-base">{group.label}</CardTitle>
            <Badge variant="outline">{t(`sourceLabel.${group.source}`, group.source)}</Badge>
            {group.region && (
              <Badge variant="outline" data-testid="discovery-region-badge">
                {group.region}
              </Badge>
            )}
            <MetadataBadges metadata={group.metadata} />
          </div>
          {onDismissGroup && promotable.length > 0 && (
            <Button
              variant="ghost"
              size="icon"
              className="text-destructive"
              title={t("dismissGroup")}
              aria-label={t("dismissGroup")}
              onClick={() => onDismissGroup(group)}
              data-testid="discovery-group-dismiss"
            >
              <Trash2 className="h-4 w-4" />
            </Button>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-2">
        {ignoredLabels.length > 0 && (
          <Alert variant="warning" data-testid="discovery-label-errors">
            <AlertTriangle />
            <AlertTitle>{t("suggestions.labelErrorsTitle")}</AlertTitle>
            <AlertDescription>
              <ul className="space-y-1">
                {ignoredLabels.map(({ label, code }) => (
                  <li
                    key={`${label ?? ""} ${code}`}
                    className="break-words"
                    data-testid="discovery-label-error"
                    data-code={code}
                  >
                    {label && (
                      <>
                        <code className="break-all">{label}</code>:{" "}
                      </>
                    )}
                    {t(`suggestions.labelErrors.${code}`, { defaultValue: code })}
                  </li>
                ))}
              </ul>
            </AlertDescription>
          </Alert>
        )}
        {group.checks.map((check) => {
          const state = rowState(check);
          return (
            <div
              key={check.uid}
              className="flex flex-col gap-2 rounded-md border p-2 sm:flex-row sm:items-center sm:justify-between sm:gap-3"
              data-testid="discovery-check-row"
              data-check-type={check.type}
              data-check-name={check.name}
              data-state={state}
            >
              <label className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                <Checkbox
                  checked={!!selected[check.uid]}
                  onCheckedChange={() => onToggleCheck(check.uid)}
                  aria-label={check.name}
                  disabled={!isSelectable(check)}
                  data-testid="discovery-check-select"
                />
                <span className="min-w-0 break-all font-medium">{check.name}</span>
                <CheckTypeBadge type={check.type} />
                {configHint(check) && (
                  <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">
                    {configHint(check)}
                  </span>
                )}
                {state === "new" && check.reconcileError && (
                  <span
                    className="w-full break-words text-xs text-destructive"
                    data-testid="discovery-creation-error"
                  >
                    {t("suggestions.creationError", { message: check.reconcileError })}
                  </span>
                )}
              </label>
              <div className="flex flex-wrap items-center gap-1">
                <RelationControl
                  check={check}
                  value={relations?.[check.uid]}
                  onChange={onRelationChange ? (r) => onRelationChange(check.uid, r) : undefined}
                />
                {check.automatic && (
                  <Badge variant="outline" data-testid="discovery-check-automatic">
                    {t("suggestions.automatic")}
                  </Badge>
                )}
                {state === "promoted" && (
                  <Badge variant="secondary" data-testid="discovery-check-promoted">
                    {t("promoted")}
                  </Badge>
                )}
                {state === "gone" && (
                  <Badge variant="destructive" data-testid="discovery-check-gone">
                    {t("state.gone")}
                  </Badge>
                )}
                {state === "dismissed" && onRestoreCheck && (
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => onRestoreCheck(check)}
                    data-testid="discovery-check-restore"
                  >
                    <RotateCcw className="mr-1 h-4 w-4" />
                    {t("restore")}
                  </Button>
                )}
                {state === "new" && (
                  <Button
                    variant="ghost"
                    size="icon"
                    className="text-destructive"
                    title={t("dismiss")}
                    aria-label={t("dismiss")}
                    onClick={() => onDismissCheck(check)}
                    data-testid="discovery-check-dismiss"
                  >
                    <Trash2 className="h-4 w-4" />
                  </Button>
                )}
              </div>
            </div>
          );
        })}
      </CardContent>
    </Card>
  );
}

/**
 * DiscoveryStateTabs are the tabs of a list of suggestions, one per state,
 * each with its count. They wrap on a phone rather than scroll.
 */
export function DiscoveryStateTabs<S extends string>({
  states,
  counts,
  value,
  onValueChange,
}: {
  states: readonly S[];
  counts: Partial<Record<S, number>>;
  value: S;
  onValueChange: (state: S) => void;
}) {
  const { t } = useTranslation("discovery");
  return (
    <Tabs value={value} onValueChange={(v) => onValueChange(v as S)}>
      <TabsList className="h-auto flex-wrap">
        {states.map((state) => (
          <TabsTrigger key={state} value={state} data-testid={`discovery-tab-${state}`}>
            {t(`tabs.${String(state)}`)}
            <span className="ml-1.5 tabular-nums text-muted-foreground" data-testid={`discovery-tab-${state}-count`}>
              {counts[state] ?? 0}
            </span>
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}
