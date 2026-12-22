// The Discovery section of the check form (spec 2026-12-19-04): whether the
// check also lists what its target holds, how often, and after how many
// listings a thing missing is gone. "When" (spec 2026-12-19-05) makes it list
// only when an admin asks: the period and "Gone after" are then hidden. Shown for a type with `supportsDiscovery`
// (server-declared, like the tunnel selector). Only an admin changes it: a
// caller below admin sees it read-only, and the form sends the stored value
// back unchanged so the save passes the server's gate. A type with
// `supportsAutoCreate` (docker) can also create the checks (spec 2026-12-22-01).
import { useTranslation } from "react-i18next";
import { AlertTriangle, Radar } from "lucide-react";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { SegmentedControl } from "@/components/ui/segmented-control";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { RegionDefinition } from "@/api/hooks";
import {
  DISCOVERY_AUTO_CREATE_MODES,
  DISCOVERY_PERIODS,
  MAX_GONE_AFTER,
  MIN_GONE_AFTER,
  clampGoneAfter,
  createsChecks,
  discoveryRegionStatus,
  goneAfterMinutes,
  isDockerSocket,
  type DiscoveryAutoCreate,
  type DiscoveryFormSettings,
  type DiscoverySchedule,
} from "@/lib/discovery-from-checks";
import { formatDuration } from "@/lib/maintenance-window-schedule";

export interface DiscoverySectionProps {
  checkType: string;
  value: DiscoveryFormSettings;
  onChange: (next: DiscoveryFormSettings) => void;
  /** False below the admin role: the section is read-only. */
  canEdit: boolean;
  /** The regions the check runs in, when pinned. */
  selectedRegions: string[];
  /** True when the server places the check (no pinned regions). */
  autoPlacement: boolean;
  availableRegions?: RegionDefinition[];
  /** The listings of the type can create checks. */
  supportsAutoCreate?: boolean;
  /** The Docker endpoint of the check, which may tell the address of its ports. */
  host?: string;
  /** What the server says about the settings. */
  error?: string;
}

export function DiscoverySection({
  checkType,
  value,
  onChange,
  canEdit,
  selectedRegions,
  autoPlacement,
  availableRegions,
  supportsAutoCreate = false,
  host,
  error,
}: DiscoverySectionProps) {
  const { t } = useTranslation(["discovery"]);
  // The compact duration units ("30m", "6h") of the maintenance windows.
  const { t: durationT } = useTranslation("maintenanceWindows");

  const minutes = goneAfterMinutes(value.period, value.goneAfter);
  const regions = discoveryRegionStatus(autoPlacement ? [] : selectedRegions, availableRegions);
  const periodKnown = DISCOVERY_PERIODS.some((p) => p.value === value.period);
  const manual = value.schedule === "manual";
  const automatic = supportsAutoCreate && createsChecks(value);
  const hintKey = checkType !== "docker" ? "hintGeneric" : automatic ? "hintDockerAuto" : "hintDocker";

  return (
    <div className="space-y-3 rounded-md border p-4" data-testid="check-discovery-section">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Radar className="h-4 w-4 text-muted-foreground" />
          <Label htmlFor="check-discovery-toggle" className="font-medium">
            {t("discovery:form.toggle")}
          </Label>
          <Badge variant="outline" data-testid="check-discovery-admins-only">
            {t("discovery:form.adminsOnly")}
          </Badge>
        </div>
        <Switch
          id="check-discovery-toggle"
          checked={value.enabled}
          disabled={!canEdit}
          onCheckedChange={(checked) => onChange({ ...value, enabled: checked })}
          data-testid="check-discovery-toggle"
        />
      </div>
      <p className="text-xs text-muted-foreground" data-testid="check-discovery-hint">
        {t(`discovery:form.${hintKey}`)}
      </p>
      {!canEdit && (
        <p className="text-xs text-muted-foreground" data-testid="check-discovery-read-only">
          {t("discovery:form.readOnly")}
        </p>
      )}

      {value.enabled && (
        <>
          <div className="space-y-1.5">
            <Label>{t("discovery:form.when")}</Label>
            <div>
              <SegmentedControl<DiscoverySchedule>
                value={value.schedule}
                onValueChange={(schedule) => {
                  if (canEdit) onChange({ ...value, schedule });
                }}
                aria-label={t("discovery:form.when")}
                data-testid="check-discovery-schedule"
                options={[
                  {
                    value: "periodic",
                    label: t("discovery:form.schedulePeriodic"),
                    testId: "check-discovery-schedule-periodic",
                  },
                  {
                    value: "manual",
                    label: t("discovery:form.scheduleManual"),
                    testId: "check-discovery-schedule-manual",
                  },
                ]}
              />
            </div>
          </div>
          {manual ? (
            <p className="text-xs text-muted-foreground" data-testid="check-discovery-manual-hint">
              {t("discovery:form.manualHint")}
            </p>
          ) : (
            <>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="check-discovery-period">{t("discovery:form.period")}</Label>
                  <Select
                    value={value.period}
                    disabled={!canEdit}
                    onValueChange={(period) => onChange({ ...value, period })}
                  >
                    <SelectTrigger id="check-discovery-period" data-testid="check-discovery-period">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {DISCOVERY_PERIODS.map((p) => (
                        <SelectItem
                          key={p.value}
                          value={p.value}
                          data-testid={`check-discovery-period-${p.value}`}
                        >
                          {t(`discovery:form.periods.${p.value}`)}
                        </SelectItem>
                      ))}
                      {!periodKnown && (
                        <SelectItem value={value.period} data-testid="check-discovery-period-custom">
                          {value.period}
                        </SelectItem>
                      )}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="check-discovery-gone-after">{t("discovery:form.goneAfter")}</Label>
                  <div className="flex items-center gap-2">
                    <Input
                      id="check-discovery-gone-after"
                      type="number"
                      min={MIN_GONE_AFTER}
                      max={MAX_GONE_AFTER}
                      className="w-20"
                      value={value.goneAfter}
                      disabled={!canEdit}
                      onChange={(e) =>
                        onChange({ ...value, goneAfter: clampGoneAfter(Number(e.target.value)) })
                      }
                      data-testid="check-discovery-gone-after"
                    />
                    <span className="text-sm text-muted-foreground">
                      {t("discovery:form.goneAfterSuffix", { count: value.goneAfter })}
                    </span>
                  </div>
                </div>
              </div>
              {minutes !== null && (
                <p className="text-xs text-muted-foreground" data-testid="check-discovery-gone-hint">
                  {t("discovery:form.goneHint", {
                    count: value.goneAfter,
                    duration: formatDuration(minutes * 60_000, durationT),
                  })}
                </p>
              )}
              {supportsAutoCreate && (
                <div className="space-y-1.5">
                  <Label htmlFor="check-discovery-auto-create">{t("discovery:form.autoCreate")}</Label>
                  <Select
                    value={value.autoCreate ?? "off"}
                    disabled={!canEdit}
                    onValueChange={(mode) =>
                      onChange({ ...value, autoCreate: mode as DiscoveryAutoCreate })
                    }
                  >
                    <SelectTrigger
                      id="check-discovery-auto-create"
                      className="w-full sm:w-80"
                      data-testid="check-discovery-auto-create"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {DISCOVERY_AUTO_CREATE_MODES.map((mode) => (
                        <SelectItem
                          key={mode}
                          value={mode}
                          data-testid={`check-discovery-auto-create-${mode}`}
                        >
                          {t(`discovery:form.autoCreateOptions.${mode}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {automatic && (
                    <p
                      className="break-words text-xs text-muted-foreground"
                      data-testid="check-discovery-auto-create-note"
                    >
                      {value.autoCreate === "all"
                        ? t("discovery:form.allNote")
                        : t("discovery:form.labeledNote")}
                    </p>
                  )}
                </div>
              )}
              {automatic && (
                <div className="space-y-1.5">
                  <Label htmlFor="check-discovery-address">{t("discovery:form.address")}</Label>
                  <Input
                    id="check-discovery-address"
                    className="w-full sm:w-80"
                    placeholder="docker.example.com"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                    value={value.address ?? ""}
                    disabled={!canEdit}
                    onChange={(e) => onChange({ ...value, address: e.target.value })}
                    data-testid="check-discovery-address"
                  />
                  <p className="text-xs text-muted-foreground" data-testid="check-discovery-address-hint">
                    {t("discovery:form.addressHint")}{" "}
                    {isDockerSocket(host) && (
                      <span data-testid="check-discovery-address-missing">
                        {t("discovery:form.addressMissing")}
                      </span>
                    )}
                  </p>
                </div>
              )}
            </>
          )}
          {error && (
            <p className="text-xs text-destructive" data-testid="check-discovery-error">
              {error}
            </p>
          )}
          <p className="text-xs text-muted-foreground" data-testid="check-discovery-where">
            {regions.privateRegions.length > 0
              ? t("discovery:form.whereRegions", { regions: regions.privateRegions.join(", ") })
              : t("discovery:form.whereServer")}
          </p>
          {regions.incapable.length > 0 && (
            <Alert variant="warning" data-testid="check-discovery-no-agent">
              <AlertTriangle />
              <AlertDescription>
                {t("discovery:form.noCapableAgent", { regions: regions.incapable.join(", ") })}
              </AlertDescription>
            </Alert>
          )}
        </>
      )}
    </div>
  );
}
