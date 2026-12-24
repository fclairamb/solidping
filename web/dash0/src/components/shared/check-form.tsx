import { useState, useMemo, useRef, useEffect, useLayoutEffect, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useAuth } from "@/contexts/AuthContext";
import { filterCheckTypesForDemo, isDemoReadOnlyError } from "@/lib/demo";
import { DemoReadOnlyNote } from "@/components/shared/demo-read-only-note";
import { useTranslation } from "react-i18next";
import { useDocumentTitle } from "@/lib/use-document-title";
import { translateIntervalLabel } from "./interval-label";
import { AlertTriangle, ArrowLeft, Loader2, ChevronsUpDown, Check, FolderPlus, Search, Shuffle, Sparkles, WifiOff } from "lucide-react";
import {
  useCheckValidationResult,
  getFieldError,
  findFinding,
  VALIDATION_CODES,
  localizeFieldError,
  PLACEMENT_RULES,
} from "@/hooks/use-check-validation";
import { cn, slugify } from "@/lib/utils";
import { resolveCheckRefLabel } from "@/lib/dependency-graph";
import { splitReservedLabels } from "@/lib/check-templates";
import {
  Ipv6CapabilityBadge,
  ipv6Capability,
  type Ipv6Capability,
} from "@/components/shared/ipv6-capability";
import {
  BrowserCapabilityIcon,
  browserCapability,
} from "@/components/shared/browser-capability";
import { isRegionOffline, offlineRegionNames } from "@/lib/region-outage";
import { isPassiveCheckType } from "@/lib/check-scheduling";
import { useUnsavedChanges } from "@/hooks/use-unsaved-changes";
import { LeaveConfirmDialog } from "@/components/shared/leave-confirm-dialog";
import { snapshotsEqual } from "@/lib/form-snapshot";
import { lastPlacementSeed, pruneLastPlacement, type LastPlacement } from "@/lib/last-placement";
import {
  FAIL_QUORUM_MAX,
  FAIL_QUORUM_MIN,
  failQuorumMode as parseFailQuorumMode,
  failQuorumValue,
  resolveFailQuorum,
  type FailQuorumMode,
} from "@/lib/fail-quorum";
import { describePeriod, formatDuration } from "@/lib/period-estimate";
import {
  calculateReopenCooldownSeconds,
  describeReopenCooldown,
} from "@/lib/reopen-cooldown";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
} from "@/components/ui/card";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Checkbox } from "@/components/ui/checkbox";
import { Switch } from "@/components/ui/switch";
import { CollapsibleSection } from "@/components/ui/collapsible-section";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { LabelInput } from "@/components/shared/label-input";
import { CheckGroupSelectItems } from "@/components/shared/check-group-select-items";
import { NewCheckGroupDialog } from "@/components/shared/new-check-group-dialog";
import { DocsLink } from "@/components/shared/docs-link";
import { docsHrefForType } from "@/components/shared/check-type-docs-anchors";
import { CheckTypeIcon } from "@/components/shared/check-type-identity";
import { Link } from "@tanstack/react-router";
import { useAIChecksEnabled } from "@/api/public-config";
import { ApiError } from "@/api/client";
import {
  SEALING_RECIPIENTS_CHANGED,
  canSealInBrowser,
  fetchRecipients,
  hasConfigValue,
  isBrowserSealingEligible,
  sealSecrets,
  targetChanged,
  splitSecrets,
  type SealedSecrets,
  withoutSecretKeys,
} from "@/lib/sealing";
import {
  SecretEncryptionPanel,
  type BrowserSealingBlocker,
  type SecretEncryptionMode,
} from "@/components/checks/secret-encryption";
import type {
  Check as CheckModel,
  CheckGroup,
  CheckPlacement,
  FailQuorum,
  RegionDefinition,
  SampleConfig,
} from "@/api/hooks";
import { regionDisplayLabel, regionName } from "@/lib/region-label";
import {
  useChecks,
  useCheckTypes,
  useSampleConfigs,
  useIntegrations,
  useCheckConnections,
  useCheckDependencies,
  useOrgSettings,
  canNotify,
} from "@/api/hooks";
import {
  REMINDER_INHERIT,
  reminderDurationLabel,
  reminderOptions,
  reminderRequestValue,
  reminderSelectValue,
} from "@/lib/reminder-interval";
import { Badge } from "@/components/ui/badge";
import { NotifyViaSection } from "@/components/checks/form/sections/notifications";
import { EscalationSelect } from "@/components/checks/form/sections/escalation";
import {
  DependsOnFormSection,
  type DependencyParentDraft,
} from "@/components/checks/form/sections/dependencies";
import type { DependencyDraft } from "@/lib/dependency-diff";
import { moduleFor, authFieldsRegistry, advancedFieldsRegistry } from "@/components/checks/form/types";
import { isFieldTouched, touchIdentifiers } from "@/hooks/touched-fields";
import { useHotkey } from "@/hooks/use-hotkey";
import { portForTypeSwitch } from "@/components/checks/form/types/ports";
import { withCreateDefaults } from "@/components/checks/form/types/create-defaults";
import { CheckFormFieldsProvider } from "@/components/checks/form/types/context";
import { TunnelSelect } from "@/components/checks/form/tunnel-select";
import { DiscoverySection } from "@/components/checks/form/discovery-section";
import {
  DISCOVERY_CONFIG_KEY,
  discoveryConfigValue,
  discoverySettingsFrom,
  DISCOVERY_ON_BY_DEFAULT,
} from "@/lib/discovery-from-checks";
import { TUNNEL_CHECK_TYPES } from "@/components/checks/tunnel";
import { pinnedToPrivateOnly } from "@/components/checks/form/local-socket";
import {
  IPVersionSelect,
  IP_VERSION_AUTO,
} from "@/components/checks/form/ip-version-select";
import {
  getConfigField,
  durationStringToSeconds,
  assembleSubmittedConfig,
  passthroughConfigFor,
} from "@/components/checks/form/types/common";
import type {
  CheckType,
  PassthroughSource,
} from "@/components/checks/form/types/common";

// Fallback defaults when API data isn't available
const defaultPeriodSeconds: Record<string, number> = {
  domain: 86400,
  ssl: 21600,
  dns: 300,
};
const globalDefaultPeriodSeconds = 60;
// Server-enforced global floor (spec 2026-07-01-04): heavy types carry their
// own minPeriodSeconds via the check-types API (browser 60s, js 30s).
const globalMinPeriodSeconds = 10;
// Mirrors defaultCooldownMultiplier in
// server/internal/handlers/incidents/service.go — used when the Reopen
// Cooldown Multiplier field is left blank, both for the computed hint and
// the flappingSummary line below.
const defaultReopenCooldownMultiplier = 5;

// `systemCreated` types exist only because the server made them (the
// private-location liveness monitor, spec 2026-09-25-05): the edit form shows
// their label, the new-check picker never offers them.
export const checkTypes: {
  value: CheckType;
  label: string;
  description: string;
  synthetic?: boolean;
  systemCreated?: boolean;
}[] = [
  { value: "http", label: "HTTP", description: "Monitor HTTP/HTTPS endpoints" },
  { value: "tcp", label: "TCP", description: "Check TCP port connectivity" },
  { value: "icmp", label: "ICMP", description: "Ping hosts using ICMP" },
  { value: "dns", label: "DNS", description: "Verify DNS resolution" },
  { value: "ssl", label: "TLS", description: "Check TLS certificate validity" },
  { value: "heartbeat", label: "Heartbeat", description: "Monitor via incoming pings" },
  { value: "email", label: "Email", description: "Receive status updates via incoming email" },
  { value: "domain", label: "Domain", description: "Monitor domain name expiration" },
  { value: "smtp", label: "SMTP", description: "Check SMTP server availability" },
  { value: "udp", label: "UDP", description: "Check UDP port reachability" },
  { value: "ssh", label: "SSH", description: "Check SSH server availability" },
  { value: "socks5", label: "SOCKS5", description: "Check SOCKS5 proxy availability (and use it as a tunnel)" },
  { value: "pop3", label: "POP3", description: "Check POP3 server availability" },
  { value: "imap", label: "IMAP", description: "Check IMAP server availability" },
  { value: "websocket", label: "WebSocket", description: "Check WebSocket connectivity" },
  { value: "postgresql", label: "PostgreSQL", description: "Check PostgreSQL database health" },
  { value: "mysql", label: "MySQL", description: "Check MySQL/MariaDB database health" },
  { value: "redis", label: "Redis", description: "Check Redis server health" },
  { value: "mongodb", label: "MongoDB", description: "Check MongoDB database health" },
  { value: "ftp", label: "FTP", description: "Check FTP server availability" },
  { value: "sftp", label: "SFTP", description: "Check SFTP server availability" },
  { value: "js", label: "JavaScript", description: "Run custom JavaScript monitoring scripts" },
  { value: "mssql", label: "MSSQL", description: "Check Microsoft SQL Server health" },
  { value: "oracle", label: "Oracle", description: "Check Oracle Database health" },
  { value: "clickhouse", label: "ClickHouse", description: "Check ClickHouse database health" },
  { value: "grpc", label: "gRPC", description: "Check gRPC service health" },
  { value: "kafka", label: "Kafka", description: "Check Kafka cluster health" },
  { value: "mqtt", label: "MQTT", description: "Check MQTT broker connectivity" },
  { value: "mqtt-listen", label: "MQTT listening", description: "Alert when an MQTT topic stays silent" },
  { value: "a2s", label: "A2S Game Server", description: "Monitor Source engine game servers via A2S" },
  { value: "minecraft", label: "Minecraft", description: "Monitor Minecraft servers (Java + Bedrock)" },
  {
    value: "pterodactyl",
    label: "Pterodactyl",
    description: "Monitor a Pterodactyl panel and the state of its game servers",
  },
  { value: "rabbitmq", label: "RabbitMQ", description: "Check RabbitMQ server health" },
  { value: "snmp", label: "SNMP", description: "Monitor devices via SNMP" },
  { value: "prometheus", label: "Prometheus", description: "Alert on Prometheus metric thresholds" },
  { value: "docker", label: "Docker", description: "Monitor Docker container health" },
  { value: "host", label: "Host resources", description: "Check the disk, memory and CPU usage of the host" },
  { value: "systemd", label: "systemd unit", description: "Check the state of a systemd unit" },
  { value: "browser", label: "Browser", description: "Monitor pages with headless Chrome" },
  { value: "freebox_line", label: "Freebox Line", description: "Monitor xDSL/FTTH line quality via Freebox OS" },
  { value: "dnsbl", label: "DNSBL", description: "Check if an IP/domain is on DNS blocklists" },
  { value: "sip", label: "SIP", description: "Check SIP server reachability and registration" },
  { value: "ntp", label: "NTP", description: "Monitor NTP time servers" },
  { value: "rdp", label: "RDP", description: "Monitor RDP (Remote Desktop) servers" },
  { value: "vnc", label: "VNC", description: "Monitor VNC (RFB) servers" },
  { value: "crawl", label: "Crawl", description: "Crawl a website for broken links, mixed content and sitemap errors" },
  { value: "health", label: "Health", description: "Read an application's health endpoint and report per component" },
  { value: "vendor-status", label: "Vendor status page", description: "Alert when a vendor's status page (GitHub, Cloudflare, OpenAI...) reports an outage" },
  { value: "private-location", label: "Private location", description: "Alert when a private location's agents go offline", systemCreated: true },
  { value: "sleep", label: "Sleep", description: "Sleep for a fixed duration (synthetic/testing, no network I/O)", synthetic: true },
];

export type PeriodUnit = "minutes" | "hours" | "days" | "weeks";

const periodUnits: { value: PeriodUnit; label: string }[] = [
  { value: "minutes", label: "Minutes" },
  { value: "hours", label: "Hours" },
  { value: "days", label: "Days" },
  { value: "weeks", label: "Weeks" },
];

export function parsePeriod(period: string): { value: number; unit: PeriodUnit } {
  const [h, m, s] = period.split(":").map(Number);
  const totalSeconds = h * 3600 + m * 60 + s;
  if (totalSeconds % (7 * 86400) === 0) return { value: totalSeconds / (7 * 86400), unit: "weeks" };
  if (totalSeconds % 86400 === 0) return { value: totalSeconds / 86400, unit: "days" };
  if (totalSeconds % 3600 === 0) return { value: totalSeconds / 3600, unit: "hours" };
  return { value: Math.max(1, Math.round(totalSeconds / 60)), unit: "minutes" };
}

export function formatPeriod(value: number, unit: PeriodUnit): string {
  const multipliers = { minutes: 60, hours: 3600, days: 86400, weeks: 604800 };
  const totalSeconds = value * multipliers[unit];
  const h = Math.floor(totalSeconds / 3600);
  const m = Math.floor((totalSeconds % 3600) / 60);
  const s = totalSeconds % 60;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

/**
 * The degraded-detection fields as the form holds them: strings, because "" has
 * to stay distinguishable from a typed 0.
 */
export interface DegradedFormFields {
  degradedFailures: string;
  degradedFailuresWindow: string;
  degradedSlow: string;
  degradedSlowWindow: string;
  slowThresholdMs: string;
  degradedEnabled: boolean;
}

/** The PATCH/POST fragment buildDegradedPayload produces. */
export interface DegradedPayload {
  degradedFailures?: number;
  degradedFailuresWindow?: number;
  degradedSlow?: number;
  degradedSlowWindow?: number;
  slowThresholdMs?: number;
  degradedEnabled: boolean;
}

/**
 * buildDegradedPayload turns those strings into the request fragment.
 *
 * The contract it exists to pin (spec 2026-09-22-03, and the `default:`-tag trap
 * behind it): a typed **0 must reach the server** — it is the documented way to
 * turn a rule off — while a **blank field must be omitted**, so the server's own
 * code default stands and editing a check's name never silently rewrites its
 * rules. `degradedEnabled` is always sent: a boolean has no "unset" spelling.
 */
export function buildDegradedPayload(fields: DegradedFormFields): DegradedPayload {
  const numeric = (raw: string): number | undefined => {
    if (raw.trim() === "") return undefined;
    const parsed = parseInt(raw, 10);
    return Number.isNaN(parsed) ? undefined : parsed;
  };

  const out: DegradedPayload = { degradedEnabled: fields.degradedEnabled };

  const failures = numeric(fields.degradedFailures);
  if (failures !== undefined) out.degradedFailures = failures;

  const failuresWindow = numeric(fields.degradedFailuresWindow);
  if (failuresWindow !== undefined) out.degradedFailuresWindow = failuresWindow;

  const slow = numeric(fields.degradedSlow);
  if (slow !== undefined) out.degradedSlow = slow;

  const slowWindow = numeric(fields.degradedSlowWindow);
  if (slowWindow !== undefined) out.degradedSlowWindow = slowWindow;

  const threshold = numeric(fields.slowThresholdMs);
  if (threshold !== undefined) out.slowThresholdMs = threshold;

  return out;
}

/**
 * degradedFieldsCustomized drives the section's "customized" badge and whether
 * it opens by default: any numeric override, or an enabled flag that differs
 * from what this check currently stores.
 */
export function degradedFieldsCustomized(
  fields: DegradedFormFields,
  storedEnabled: boolean,
): boolean {
  const overridden = [
    fields.degradedFailures,
    fields.degradedFailuresWindow,
    fields.degradedSlow,
    fields.degradedSlowWindow,
    fields.slowThresholdMs,
  ].some((value) => value.trim() !== "");

  return overridden || fields.degradedEnabled !== storedEnabled;
}

export function secondsToHMS(seconds: number): string {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export function hmsToSeconds(hms: string): number {
  const [h, m, s] = hms.split(":").map(Number);
  return h * 3600 + m * 60 + s;
}

// The optional multi-region "Region Spread" override (spec 2026-07-20-05
// backend / 2026-07-21-01 this UI) needs finer granularity than the
// whole-minute period picker — the automatic default can be a handful of
// seconds — so it gets its own number+unit pair down to seconds.
type RegionSpreadUnit = "seconds" | "minutes" | "hours";

const regionSpreadUnits: { value: RegionSpreadUnit; label: string }[] = [
  { value: "seconds", label: "Seconds" },
  { value: "minutes", label: "Minutes" },
  { value: "hours", label: "Hours" },
];

const regionSpreadUnitSeconds: Record<RegionSpreadUnit, number> = {
  seconds: 1,
  minutes: 60,
  hours: 3600,
};

// parseRegionSpread seeds the number+unit input from a stored "HH:MM:SS"
// regionSpread: picks the largest whole unit that divides the value evenly
// (falling back to seconds), so an existing value round-trips without a
// surprising unit jump (e.g. 90s stays "90 seconds", not "1.5 minutes").
function parseRegionSpread(hms: string): { value: string; unit: RegionSpreadUnit } {
  const totalSeconds = hmsToSeconds(hms);
  if (totalSeconds > 0 && totalSeconds % 3600 === 0) {
    return { value: String(totalSeconds / 3600), unit: "hours" };
  }
  if (totalSeconds > 0 && totalSeconds % 60 === 0) {
    return { value: String(totalSeconds / 60), unit: "minutes" };
  }
  return { value: String(totalSeconds), unit: "seconds" };
}

export function buildIntervalOptions(minSeconds: number, maxSeconds: number): { value: string; label: string }[] {
  const allOptions = [
    { seconds: 5, value: "00:00:05", label: "5 seconds" },
    { seconds: 10, value: "00:00:10", label: "10 seconds" },
    { seconds: 30, value: "00:00:30", label: "30 seconds" },
    { seconds: 60, value: "00:01:00", label: "1 minute" },
    { seconds: 300, value: "00:05:00", label: "5 minutes" },
    { seconds: 600, value: "00:10:00", label: "10 minutes" },
    { seconds: 1800, value: "00:30:00", label: "30 minutes" },
    { seconds: 3600, value: "01:00:00", label: "1 hour" },
    { seconds: 21600, value: "06:00:00", label: "6 hours" },
    { seconds: 43200, value: "12:00:00", label: "12 hours" },
    { seconds: 86400, value: "24:00:00", label: "24 hours" },
    { seconds: 604800, value: "168:00:00", label: "1 week" },
    { seconds: 1209600, value: "336:00:00", label: "2 weeks" },
    { seconds: 2592000, value: "720:00:00", label: "30 days" },
  ];

  return allOptions
    .filter((opt) => opt.seconds >= minSeconds && (maxSeconds === 0 || opt.seconds <= maxSeconds))
    .map(({ value, label }) => ({ value, label }));
}

/**
 * Canonical "HH:MM:SS" form of a stored period, or "" when there is none.
 *
 * The select matches its options by string, so the value seeded from the API
 * and the option describing it have to be spelled identically — otherwise a
 * period that IS on the ladder still renders blank.
 */
export function canonicalPeriodHMS(period: string | undefined): string {
  if (!period) return "";
  const seconds = hmsToSeconds(period);
  // NaN when the string is not "HH:MM:SS" at all (an API shape we do not
  // expect, but "NaN:NaN:NaN" in the dropdown would be worse than nothing).
  if (!Number.isFinite(seconds) || seconds <= 0) return "";
  return secondsToHMS(seconds);
}

/**
 * The interval ladder with the check's SAVED period prepended when that period
 * is not one of the steps.
 *
 * A check can hold any period the API accepts — an import, an API caller, a
 * period whose type constraints have since changed. Without this the select
 * renders empty for such a check: the user never sees the real configured
 * period, and the first save silently rewrites it to whatever they pick to get
 * out of the empty state. The entry is added regardless of the type's min/max
 * bounds, because a value OUTSIDE them is exactly the case that must stay
 * visible; picking another option is then an explicit, deliberate change.
 *
 * Anchored on the saved period, never on the live selection — anchoring on the
 * draft would delete the custom entry the moment the user tried another
 * option, stranding them with no way back.
 */
export function withCustomIntervalOption(
  options: { value: string; label: string }[],
  savedPeriod: string | undefined,
  labelFor: (hms: string) => string,
): { value: string; label: string }[] {
  const canonical = canonicalPeriodHMS(savedPeriod);
  if (!canonical) return options;
  if (options.some((opt) => opt.value === canonical)) return options;
  return [{ value: canonical, label: labelFor(canonical) }, ...options];
}

export interface CheckFormData {
  type?: CheckType;
  enabled?: boolean;
  name?: string;
  slug?: string;
  /** Free-text description; "" clears it on edit. */
  description?: string;
  checkGroupUid?: string;
  period?: string;
  config?: Record<string, unknown>;
  regions?: string[];
  /** Placement intent (spec 2026-09-25-06): `auto` sends regionCount and no
   * regions; `pinned` sends the explicit regions. */
  placement?: CheckPlacement;
  regionCount?: number;
  /** "" clears an existing override back to automatic; omit to leave unchanged. */
  regionSpread?: string;
  /** `inherit` | `on` | `off` — the per-check path-trace policy. */
  tracerouteOnFailure?: string;
  /** Incident reminder interval (spec 2026-10-12-16): null inherits the org
   * default, 0 is off, otherwise 900..86400 seconds. */
  reminderIntervalSeconds?: number | null;
  /** Multi-region quorum (spec 2026-09-25-10). Sent only while the field is
   * shown (2+ regions); "default" puts an edited check back on the default. */
  failQuorum?: FailQuorum;
  reopenCooldownMultiplier?: number | null;
  flappingWindowSeconds?: number | null;
  flapBackoffFactor?: number | null;
  maxRecoveryMultiplier?: number | null;
  confirmationPeriodSeconds?: number;
  recoveryPeriodSeconds?: number;
  /**
   * Degraded detection (spec 2026-09-22-03). A numeric field is omitted when the
   * form left it blank, but a typed 0 IS sent — it is how a rule is turned off.
   * See buildDegradedPayload.
   */
  degradedFailures?: number;
  degradedFailuresWindow?: number;
  degradedSlow?: number;
  degradedSlowWindow?: number;
  slowThresholdMs?: number;
  degradedEnabled?: boolean;
  /** Invert the result (succeeding reports down, failing reports up). Always
   * sent — a boolean has no "unset" spelling. */
  inverted?: boolean;
  labels?: Record<string, string>;
  connectionUids?: string[];
  /** Staged "depends on" edges, with the kind + description for each. */
  dependsOn?: DependencyDraft[];
  /** The same list as it stood when the form loaded, so a caller can diff. */
  initialDependsOn?: DependencyDraft[];
  /** "" = inherit (group → org default → none); a UID assigns that policy. */
  escalationPolicyUid?: string;
  /** Secrets sealed in the browser for the agents (spec 2026-11-08-01). */
  sealedSecrets?: SealedSecrets;
}

interface CheckFormProps {
  org: string;
  mode: "create" | "edit";
  initialData?: CheckModel;
  checkGroups?: CheckGroup[];
  availableRegions?: RegionDefinition[];
  defaultRegions?: string[];
  onSubmit: (data: CheckFormData) => Promise<void>;
  isPending: boolean;
  onCancel: () => void;
  onTypeChange?: (type: CheckType) => void;
  /** Create mode from a template (spec 2026-12-17-30): the type comes from
   * the template and cannot be changed. */
  lockType?: boolean;
  /** `?section=<name>` deep-link: expand + scroll that collapsible on mount. */
  initialSection?: string;
  /**
   * Suggested slow-rule threshold in ms — about 2x the check's observed p95
   * (spec 2026-09-22-03). Shown beside the field with a one-click "use this";
   * never applied automatically, because auto-baselining a latency threshold is
   * an explicit non-goal and the operator is the one who commits to the number.
   * Undefined when there is not enough history to suggest anything.
   */
  slowThresholdSuggestionMs?: number;
  /** `?replace=1` (the Re-seal page): open the sealed secret inputs on load. */
  replaceSecrets?: boolean;
  /** Rendered between the page header and the form: the new-check page's
   * "From a template" / "From a URL" entry row (#1616). */
  belowHeader?: ReactNode;
  /**
   * Create mode: the placement of the last check created in this org (from
   * localStorage, solidping-business#113). The form starts from it unless the
   * regions were prefilled.
   */
  lastPlacement?: LastPlacement | null;
  /** Told the active type's config on every change (the review of a shared
   * template resolves its allowed hosts against the env being typed). */
  onConfigChange?: (config: Record<string, unknown>) => void;
}

export function CheckForm({
  org,
  mode,
  initialData,
  checkGroups,
  availableRegions,
  defaultRegions,
  onSubmit,
  isPending,
  onCancel,
  onTypeChange,
  lockType,
  initialSection,
  slowThresholdSuggestionMs,
  replaceSecrets,
  belowHeader,
  lastPlacement,
  onConfigChange,
}: CheckFormProps) {
  const { t } = useTranslation("checks");
  // The h1 of the form is the page heading; the tab title follows it.
  useDocumentTitle(mode === "edit" ? t("form.editCheck") : t("form.newCheck"));
  // Fetch enabled check types from API; fall back to hardcoded list if unavailable
  const { data: apiCheckTypes } = useCheckTypes(org);
  const { user } = useAuth();
  // The picker renders (and searches) each type's label and description in the
  // UI language, from checks:types.<type> / types.<type>Description. The
  // English literals in `checkTypes` stay the source of truth for those keys
  // (check-type-identity.test.ts pins them to en/checks.json) and the fallback.
  const localizedCheckTypes = useMemo(
    () =>
      checkTypes.map((ct) => ({
        ...ct,
        label: t(`types.${ct.value}`, { defaultValue: ct.label }),
        description: t(`types.${ct.value}Description`, { defaultValue: ct.description }),
      })),
    [t],
  );
  const availableCheckTypes = useMemo(() => {
    const creatable = localizedCheckTypes.filter((ct) => !ct.systemCreated);
    const base =
      !apiCheckTypes || apiCheckTypes.length === 0
        ? creatable
        : // Build list from API data, matching against local entries for labels
          [
            ...creatable.filter((ct) =>
              new Set(apiCheckTypes.filter((t) => t.enabled).map((t) => t.type)).has(ct.value),
            ),
            // Plugin types (spec 2026-10-17-05) have no local entry: the
            // server's name and description are all there is.
            ...apiCheckTypes
              .filter((t) => t.enabled && t.plugin)
              .map((t) => ({ value: t.type, label: t.type, description: t.description, synthetic: false })),
          ];

    // A demo session may only create side-effect-free, credential-free probes
    // (spec 2026-09-06-02). The server refuses the rest with a VALIDATION_ERROR
    // naming the field; hiding them here just means the visitor never picks a
    // type only to be told no. Politeness, not safety.
    return filterCheckTypesForDemo(
      user?.isDemo,
      base.map((ct) => ({ ...ct, type: ct.value })),
    );
  }, [apiCheckTypes, user?.isDemo, localizedCheckTypes]);

  // Build a lookup map for API check type info (for period constraints & samples)
  const checkTypeInfoMap = useMemo(() => {
    const map = new Map<string, (typeof apiCheckTypes extends (infer T)[] | undefined ? T : never)>();
    if (apiCheckTypes) {
      for (const ct of apiCheckTypes) {
        map.set(ct.type, ct);
      }
    }
    return map;
  }, [apiCheckTypes]);

  const initialType = (initialData?.type as CheckType) || "http";


  // Get period constraints for a given type
  function getPeriodConstraints(t: string, config?: unknown) {
    const info = checkTypeInfoMap.get(t);
    const minSec = Math.max(
      info?.minPeriodSeconds || 0,
      configMinPeriodHint(t, config) || 0,
      globalMinPeriodSeconds,
    );
    const maxSec = info?.maxPeriodSeconds || 0;
    const defSec = info?.defaultPeriodSeconds || defaultPeriodSeconds[t] || globalDefaultPeriodSeconds;
    return { minSec, maxSec, defSec: Math.max(defSec, minSec) };
  }

  // configMinPeriodHint mirrors checkerdef.MinPeriodHint server-side: config
  // CONTENT can raise the type's own floor (rdp with credentials = 15m). The
  // heuristic is deliberately the same regex the server compiles, kept here so
  // the period picker shows a legal default before the first save.
  function configMinPeriodHint(t: string, config: unknown): number {
    if (t !== "rdp" && t !== "js") return 0;
    const script = config && typeof config === "object" && "script" in config
      ? String((config as { script?: unknown }).script ?? "")
      : "";
    if (t === "js") {
      return /\brdp\s*\.\s*connect\s*\(/.test(script) ? 15 * 60 : 0;
    }

    // rdp: the form state is typed per module; read the credential fields.
    const rdp = config as { username?: unknown; password?: unknown } | null;
    if (rdp?.username && rdp?.password) return 15 * 60;

    return 0;
  }

  function getDefaultPeriodHMS(t: string, config?: unknown): string {
    const { defSec } = getPeriodConstraints(t, config);
    return secondsToHMS(defSec);
  }

  const slugRegex = /^[a-z][a-z0-9-]{2,99}$/;
  const uuidRegex = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

  function validateSlug(value: string): string | null {
    if (!value) return null; // empty is OK (auto-generated)
    if (uuidRegex.test(value)) return t("form.slugMustNotBeUuid");
    if (!slugRegex.test(value)) {
      if (value.length < 3) return t("form.slugMinLength");
      if (value.length > 100) return t("form.slugMaxLength");
      if (!/^[a-z]/.test(value)) return t("form.slugMustStartLowercase");
      return t("form.slugInvalidChars");
    }
    return null;
  }

  const [type, setType] = useState<CheckType>(initialType);

  // The region picker needs a choice to offer, and a check that can run from a
  // region at all. A passive check (heartbeat / email) cannot: it makes no
  // outbound request and is evaluated by SolidPing itself, on the jobs node,
  // never inside a region (spec 2026-09-25-04). The server drops any region
  // list sent for one, so the picker is hidden rather than left to lie.
  const showRegions = (availableRegions?.length ?? 0) > 1 && !isPassiveCheckType(type);

  // Whether the selected type can tunnel is server-declared capability metadata
  // — never a hard-coded list here, so a checker gaining tunnel support needs
  // no frontend change.
  const supportsTunnel = checkTypeInfoMap.get(type)?.supportsTunnel === true;

  // Same story for the address family: server-declared capability metadata, so
  // a checker gaining `ipVersion` support needs no frontend change.
  const supportsIpVersion =
    checkTypeInfoMap.get(type)?.supportsIpVersion === true;

  // Discovery from a check (spec 2026-12-19-04): server-declared too. Only
  // an admin changes the setting; anyone else saves the stored value as is.
  const supportsDiscovery = checkTypeInfoMap.get(type)?.supportsDiscovery === true;
  const supportsAutoCreate = checkTypeInfoMap.get(type)?.supportsAutoCreate === true;
  const canEditDiscovery = Boolean(user?.isAdmin);

  // The org's ssh and socks5 checks are the tunnel candidates, filtered
  // server-side. A check cannot tunnel through itself.
  const { data: tunnelChecks } = useChecks(org, {
    type: TUNNEL_CHECK_TYPES,
    limit: 100,
  });
  const tunnelCandidates = (tunnelChecks ?? []).filter(
    (candidate) => candidate.uid !== initialData?.uid,
  );
  const [enabled, setEnabled] = useState(initialData?.enabled ?? true);
  const [name, setName] = useState(initialData?.name || "");
  const [slug, setSlug] = useState(initialData?.slug || "");
  const [description, setDescription] = useState(initialData?.description || "");
  const slugError = validateSlug(slug);
// A clone's slug is generated (`<source>-copy`, `-copy-<n>`). While it still is,
// renaming the check offers — never forces — the slug derived from the new name.
const derivedSlug = slugify(name);
const showSlugFromNameOffer =
  mode === "edit" &&
  name !== (initialData?.name || "") &&
  /-copy(-\d+)?$/.test(initialData?.slug || "") &&
  slug === (initialData?.slug || "") &&
  derivedSlug !== "" &&
  validateSlug(derivedSlug) === null &&
  derivedSlug !== slug;
  const [checkGroupUid, setCheckGroupUid] = useState(initialData?.checkGroupUid || "");
  // Inline "create a group" dialog, opened from the group field itself.
  const [showNewGroup, setShowNewGroup] = useState(false);
  // A group created from that dialog is held here as well as invalidated in the
  // query cache: the list this form renders arrives as a PROP from the route,
  // so waiting for the parent's refetch would leave the freshly created (and
  // freshly selected) group with no matching option — and a Radix Select with
  // an unmatched value renders its placeholder, i.e. "No group".
  const [inlineGroups, setInlineGroups] = useState<CheckGroup[]>([]);
  // Escalation policy assignment: "" = inherit (group → org default → none),
  // a UID = that policy. PATCH semantics: send the UID to set, "" to clear.
  const [escalationPolicyUid, setEscalationPolicyUid] = useState(
    initialData?.escalationPolicyUid ?? "",
  );
  // The reserved template labels are the server's (spec 2026-12-17-30): not
  // editable, sent back unchanged so a PATCH keeps them.
  const [reservedLabels] = useState(() => splitReservedLabels(initialData?.labels).reserved);
  const [labels, setLabels] = useState<Record<string, string>>(
    () => splitReservedLabels(initialData?.labels).editable,
  );
  const [labelsDirty, setLabelsDirty] = useState(false);

  const { data: connections } = useIntegrations(org);
  const { data: existingBindings } = useCheckConnections(
    org,
    mode === "edit" ? initialData?.uid : undefined,
  );
  const [connectionUids, setConnectionUids] = useState<string[] | null>(null);

  // Seed once per fetch: in create mode preselect defaults; in edit mode use the
  // current bindings.
  useEffect(() => {
    if (connectionUids !== null) return;
    if (mode === "create") {
      if (!connections) return;
      // A demo session cannot attach notification channels: PUT .../channels is
      // not on the demo allowlist (spec 2026-09-06-02 §2). Preselecting the
      // org's default channel made the create page PUT it immediately after a
      // successful create, the PUT was refused, and the submit aborted before
      // navigating — leaving the visitor on the form with the check silently
      // already created. Seeded catalogue checks get their sink channel from
      // the seeder; a visitor's own check does not need one.
      if (user?.isDemo) {
        setConnectionUids([]);
        return;
      }
      // Only notify-capable integrations can be a default notification target.
      setConnectionUids(
        connections
          .filter((c) => c.isDefault && c.enabled && canNotify(c.type))
          .map((c) => c.uid),
      );
      return;
    }
    if (existingBindings) {
      setConnectionUids(existingBindings.map((c) => c.uid));
    }
  }, [mode, connections, existingBindings, connectionUids, user?.isDemo]);

  function toggleConnection(uid: string) {
    setConnectionUids((prev) => {
      const cur = prev ?? [];
      return cur.includes(uid) ? cur.filter((u) => u !== uid) : [...cur, uid];
    });
  }

  const { data: existingDeps } = useCheckDependencies(
    org,
    mode === "edit" ? initialData?.uid : undefined,
  );
  const [dependsOnParents, setDependsOnParents] = useState<
    DependencyParentDraft[] | null
  >(null);
  const initialDependsOn = useMemo<DependencyDraft[]>(
    () =>
      (existingDeps?.dependsOn ?? []).map((e) => ({
        parentCheckUid: e.parentCheck.uid,
        kind: e.kind,
        description: e.description ?? "",
      })),
    [existingDeps],
  );

  // Seed the staged edges from the API *including* each edge's kind and
  // description. Dropping them here is what used to make the edit page a
  // weaker editor than the (now read-only) detail card: the form could not
  // show a hard edge from a soft one, so saving re-created everything as hard.
  useEffect(() => {
    if (dependsOnParents !== null) return;
    if (mode === "create") {
      setDependsOnParents([]);
      return;
    }
    if (existingDeps) {
      setDependsOnParents(
        existingDeps.dependsOn.map((e) => ({
          uid: e.parentCheck.uid,
          label: resolveCheckRefLabel(e.parentCheck),
          kind: e.kind,
          description: e.description ?? "",
        })),
      );
    }
  }, [mode, existingDeps, dependsOnParents]);

  function addParent(parent: DependencyParentDraft) {
    setDependsOnParents((prev) => {
      const cur = prev ?? [];
      if (cur.some((p) => p.uid === parent.uid)) return cur;
      return [...cur, parent];
    });
  }
  function removeParent(uid: string) {
    setDependsOnParents((prev) => (prev ?? []).filter((p) => p.uid !== uid));
  }
  function updateParent(
    uid: string,
    patch: Partial<Pick<DependencyParentDraft, "kind" | "description">>,
  ) {
    setDependsOnParents((prev) =>
      (prev ?? []).map((p) => (p.uid === uid ? { ...p, ...patch } : p)),
    );
  }
  const [period, setPeriod] = useState(
    canonicalPeriodHMS(initialData?.period) ||
      getDefaultPeriodHMS(
        initialType,
        moduleFor(initialType).fromConfig(initialData?.config ?? {}),
      ),
  );
  const initialPeriod = parsePeriod(initialData?.period || "00:05:00");
  const [periodValue, setPeriodValue] = useState(initialPeriod.value);
  const [periodUnit, setPeriodUnit] = useState<PeriodUnit>(initialPeriod.unit);
  // Optional per-check timeout — stored as a Go duration string in config
  // ("10s"); the input edits whole seconds. Empty = unset (checker default).
  const [timeoutSeconds, setTimeoutSeconds] = useState(
    durationStringToSeconds(getConfigField(initialData?.config, "timeout")),
  );

  // Optional SSH tunnel — the well-known `tunnelCheckUid` config key. Shared and
  // protocol-agnostic like `timeout` above, so it lives here rather than in a
  // type module; empty = direct connection.
  const [tunnelCheckUid, setTunnelCheckUid] = useState(
    getConfigField(initialData?.config, "tunnelCheckUid"),
  );

  // Discovery settings — the well-known `discovery` config key (spec
  // 2026-12-19-04), edited by the form's Discovery section.
  const [discoverySettings, setDiscoverySettings] = useState(() => {
    const settings = discoverySettingsFrom(
      initialData?.config,
      apiCheckTypes?.find((ct) => ct.type === initialType)?.defaultGoneAfter,
    );
    // A new lan-scan check exists for its listing (spec 2026-12-19-05).
    return mode === "create" && DISCOVERY_ON_BY_DEFAULT.has(initialType)
      ? { ...settings, enabled: true }
      : settings;
  });

  // Optional address family — the well-known `ipVersion` config key. Shared and
  // protocol-agnostic like `timeout` and `tunnelCheckUid`; empty/"auto" = no
  // constraint (whichever family the target resolves to first).
  const [ipVersion, setIpVersion] = useState(
    getConfigField(initialData?.config, "ipVersion") || IP_VERSION_AUTO,
  );

  // The active check type's config state — one object seeded via the type
  // module's `fromConfig` (spec §3), replacing the ~96 flat per-type useState
  // hooks. Re-seeded on type change so shared fields (host, url, …) carry over.
  // A NEW check starts with the type's real default port (443, 22, …); a stored
  // check's port is never overwritten.
  const [configState, setConfigState] = useState<unknown>(() => {
    const seeded = moduleFor(initialType).fromConfig(
      initialData?.config ?? {},
    );
    return mode === "create" ? withCreateDefaults(initialType, seeded) : seeded;
  });

  // Source of the unmodeled-key passthrough (spec 2026-09-11-01): the config
  // this form was seeded from, so keys no type module models — an HTTP check's
  // request `body`, `body_expect`, … — survive a save instead of being dropped
  // by the server's replace-semantics PATCH merge.
  //
  // It carries its own `type` and is only honoured while that still matches the
  // selected one, so switching type can never smuggle an http-only key into a
  // tcp payload. In create mode it starts empty, which makes the whole thing a
  // no-op; applying a sample re-points it at the sample's config.
  const [passthroughSource, setPassthroughSource] = useState<PassthroughSource>(
    () => ({ type: initialType, config: initialData?.config ?? {} }),
  );

  // A new check whose regions were not prefilled starts from the placement of
  // the last check created here, when the browser remembers one.
  const [placementSeed] = useState(() => lastPlacementSeed(mode, initialData?.regions, lastPlacement));
  const [selectedRegions, setSelectedRegions] = useState<string[]>(
    placementSeed?.placement === "pinned"
      ? placementSeed.regions
      : (initialData?.regions ?? defaultRegions ?? []),
  );
  // Placement (spec 2026-09-25-06). A new check is placed automatically unless
  // the caller pre-selected regions (a `?region=` prefill) or the org's own
  // default regions name a private location — the server applies the very same
  // default. An existing check keeps what it has; an older server that sends no
  // placement is pinned.
  const orgDefaultIsPrivate = (defaultRegions ?? []).some((slug) => slug.startsWith("@"));
  const [placement, setPlacement] = useState<CheckPlacement>(() => {
    if (initialData?.placement) return initialData.placement;
    if (mode === "edit") return "pinned";
    if (placementSeed) return placementSeed.placement;

    return (initialData?.regions?.length ?? 0) > 0 || orgDefaultIsPrivate ? "pinned" : "auto";
  });
  const [regionCount, setRegionCount] = useState<number | undefined>(
    initialData?.regionCount ?? placementSeed?.regionCount,
  );
  // A remembered pinned set may name a region the org no longer offers: once
  // the regions load, drop those (falling back to automatic when none is
  // left), before the user touches the picker. Adjusted during render, once.
  const [placementSeedPruned, setPlacementSeedPruned] = useState(false);
  if (!placementSeedPruned && placementSeed?.placement === "pinned" && availableRegions) {
    setPlacementSeedPruned(true);
    const pruned = pruneLastPlacement(placementSeed, availableRegions.map((region) => region.slug));
    if (pruned.placement !== "pinned" || pruned.regions.length !== placementSeed.regions.length) {
      setPlacement(pruned.placement);
      setSelectedRegions(pruned.placement === "pinned" ? pruned.regions : (defaultRegions ?? []));
    }
  }
  // Region Spread: "" = unset (keep automatic default). Seeded from the
  // stored override, if any — absent means the check uses the automatic
  // period/region-count default.
  const initialRegionSpread = initialData?.regionSpread
    ? parseRegionSpread(initialData.regionSpread)
    : null;
  const [regionSpreadValue, setRegionSpreadValue] = useState(initialRegionSpread?.value ?? "");
  const [regionSpreadUnit, setRegionSpreadUnit] = useState<RegionSpreadUnit>(
    initialRegionSpread?.unit ?? "seconds",
  );
  const [tracerouteOnFailure, setTracerouteOnFailure] = useState(
    initialData?.tracerouteOnFailure ?? "inherit",
  );
  // Incident reminders (spec 2026-10-12-16): "inherit" or the seconds as a
  // string. The org default is read for the "Org default (1 h)" label; the
  // settings endpoint is admin-only, so members see the label without it.
  const [reminderInterval, setReminderInterval] = useState(() =>
    reminderSelectValue(initialData?.reminderIntervalSeconds),
  );
  // Multi-region quorum (spec 2026-09-25-10): seeded from the stored value,
  // "default" for a new check, so nobody has to think about it.
  const [failQuorumModeValue, setFailQuorumModeValue] = useState<FailQuorumMode>(
    () => parseFailQuorumMode(initialData?.failQuorum).mode,
  );
  const [failQuorumCount, setFailQuorumCount] = useState(
    () => parseFailQuorumMode(initialData?.failQuorum).count,
  );
  const [reopenCooldownMultiplier, setReopenCooldownMultiplier] = useState(initialData?.reopenCooldownMultiplier?.toString() ?? "");
  const [flappingWindowSeconds, setFlappingWindowSeconds] = useState(initialData?.flappingWindowSeconds?.toString() ?? "");
  const [flapBackoffFactor, setFlapBackoffFactor] = useState(initialData?.flapBackoffFactor?.toString() ?? "");
  const [maxRecoveryMultiplier, setMaxRecoveryMultiplier] = useState(initialData?.maxRecoveryMultiplier?.toString() ?? "");
  const [confirmationPeriodSeconds, setConfirmationPeriodSeconds] = useState(
    initialData?.confirmationPeriodSeconds?.toString() ?? "",
  );
  const [recoveryPeriodSeconds, setRecoveryPeriodSeconds] = useState(
    initialData?.recoveryPeriodSeconds?.toString() ?? "",
  );
  // Degraded detection (spec 2026-09-22-03). Held as strings like every other
  // numeric field here, so "" means "leave it alone" and a typed 0 — which is
  // the documented way to turn a rule OFF — survives to the payload.
  const [degradedFailures, setDegradedFailures] = useState(
    initialData?.degradedFailures?.toString() ?? "",
  );
  const [degradedFailuresWindow, setDegradedFailuresWindow] = useState(
    initialData?.degradedFailuresWindow?.toString() ?? "",
  );
  const [degradedSlow, setDegradedSlow] = useState(
    initialData?.degradedSlow?.toString() ?? "",
  );
  const [degradedSlowWindow, setDegradedSlowWindow] = useState(
    initialData?.degradedSlowWindow?.toString() ?? "",
  );
  const [slowThresholdMs, setSlowThresholdMs] = useState(
    initialData?.slowThresholdMs?.toString() ?? "",
  );
  // The one boolean of the set. Defaults ON for a new check and OFF for a check
  // that predates the feature, which is exactly what the server stores — the
  // rollout rule, reflected here rather than re-decided.
  const [degradedEnabled, setDegradedEnabled] = useState(
    initialData?.degradedEnabled ?? mode === "create",
  );
  // Result inversion: off unless the check carries it. Unlike degradedEnabled
  // there is no rollout default — a boolean, always sent.
  const [inverted, setInverted] = useState(initialData?.inverted ?? false);

  // ── Unsaved-changes guard ─────────────────────────────────────────────────
  // The dirty check compares a snapshot of every persisted field against the
  // state the form was seeded with. The baseline is captured once the two
  // asynchronously seeded selections (notification channel bindings and staged
  // dependencies) have landed, so an edit form never starts dirty. Covered
  // fields: type, enabled, name, slug, description, checkGroupUid,
  // escalationPolicyUid, period (normalized to seconds, from the passive
  // value+unit or the raw HMS string), the full per-type config state (from
  // which the submit payload's `config` is built), timeoutSeconds,
  // tunnelCheckUid, discovery settings, ipVersion, placement / regionCount /
  // selectedRegions, regionSpread (value + unit), tracerouteOnFailure,
  // reminderInterval, failQuorum (mode + count), flapping tuning
  // (reopenCooldownMultiplier, flappingWindowSeconds, flapBackoffFactor,
  // maxRecoveryMultiplier), incident confirmation/recovery periods, degraded
  // detection fields (enabled, failures, failuresWindow, slow, slowWindow,
  // slowThresholdMs), inverted, the editable labels, the selected
  // notification channels (order-insensitive) and the staged dependency edges
  // (uid/kind/description, order-insensitive). Ephemeral UI state — errors,
  // submitAttempts, touchedFields, open sections, type search, sample picker,
  // secret mode UI — is excluded.
  const buildFormSnapshot = (): Record<string, unknown> => ({
    type,
    enabled,
    name,
    slug,
    description,
    checkGroupUid,
    escalationPolicyUid,
    periodSeconds: hmsToSeconds(
      isPassiveCheckType(type) ? formatPeriod(periodValue, periodUnit) : period,
    ),
    config: configState,
    timeoutSeconds,
    tunnelCheckUid,
    discovery: discoverySettings,
    ipVersion,
    regions: {
      placement,
      regionCount,
      selected: [...selectedRegions].sort(),
    },
    regionSpread: { value: regionSpreadValue, unit: regionSpreadUnit },
    tracerouteOnFailure,
    reminderInterval,
    failQuorum: { mode: failQuorumModeValue, count: failQuorumCount },
    flapping: {
      reopenCooldownMultiplier,
      flappingWindowSeconds,
      flapBackoffFactor,
      maxRecoveryMultiplier,
    },
    incident: {
      confirmationPeriodSeconds,
      recoveryPeriodSeconds,
    },
    degraded: {
      degradedEnabled,
      degradedFailures,
      degradedFailuresWindow,
      degradedSlow,
      degradedSlowWindow,
      slowThresholdMs,
    },
    inverted,
    labels,
    connections: [...(connectionUids ?? [])].sort(),
    dependencies: (dependsOnParents ?? [])
      .map((p) => ({ uid: p.uid, kind: p.kind, description: p.description }))
      .sort((a, b) => (a.uid < b.uid ? -1 : a.uid > b.uid ? 1 : 0)),
  });
  // The baseline is the seeded state, computed once both asynchronously seeded
  // selections (notification channel bindings and staged dependencies) have
  // landed, so an edit form never starts dirty. The memo re-runs when either
  // of those flags flips false→true, i.e. exactly once after seeding.
  const bindingsLoaded = connectionUids !== null;
  const depsLoaded = dependsOnParents !== null;
  // eslint-disable-next-line react-hooks/exhaustive-deps -- deliberately keyed on the seeding flags only; see comment above
  const baselineSnapshot = useMemo(() => buildFormSnapshot(), [bindingsLoaded, depsLoaded]);
  const snapshotDirty = !snapshotsEqual(
    buildFormSnapshot(),
    baselineSnapshot,
  );
  // Flipped around the submit call so the guard stays silent for the
  // post-save navigation (which happens before this component re-renders);
  // reset on failure so the guard comes back for further edits.
  const [savedBypass, setSavedBypass] = useState(false);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);
  const dirty = snapshotDirty && !savedBypass;
  const { blocker } = useUnsavedChanges(dirty);
  const [error, setError] = useState<string | null>(null);
  // Bumped on every submit attempt; collapsible sections that own a live
  // validation error read it via expandSignal to force-expand + scroll.
  const [submitAttempts, setSubmitAttempts] = useState(0);
  // Identifiers (id / name / data-testid) of the form controls the user focused
  // or edited, for the touched-or-submitted error gating.
  const [touchedFields, setTouchedFields] = useState<readonly string[]>([]);
  const markTouched = (e: React.SyntheticEvent) => {
    const ids = touchIdentifiers(e.target);
    if (ids.length === 0) return;
    setTouchedFields((prev) =>
      ids.every((id) => prev.includes(id)) ? prev : [...prev, ...ids],
    );
  };
  // Whether the user changed anything yet (typed, toggled, picked). A blur
  // alone does not count, unlike touchedFields. While it is false, Escape on
  // the create form leaves it (solidping-business#114): there is nothing to lose.
  const [hasEdits, setHasEdits] = useState(false);
  const markEdited = (e: React.SyntheticEvent) => {
    if (hasEdits) return;
    if (e.type === "click") {
      const target = e.target instanceof Element ? e.target : null;
      if (
        !target?.closest(
          '[role="switch"],[role="checkbox"],[role="radio"],[role="option"],[role="menuitemradio"],input[type="checkbox"],input[type="radio"]',
        )
      ) {
        return;
      }
    }
    setHasEdits(true);
  };
  useHotkey("Escape", () => onCancel(), {
    enabled: mode === "create" && !hasEdits,
  });

  // Check type combobox state
  const [typeSearchOpen, setTypeSearchOpen] = useState(false);
  const [typeSearch, setTypeSearch] = useState("");
  const searchInputRef = useRef<HTMLInputElement>(null);

  // Focus search input when popover opens
  useEffect(() => {
    if (typeSearchOpen) {
      setTimeout(() => searchInputRef.current?.focus(), 0);
    }
  }, [typeSearchOpen]);

  const filteredCheckTypes = useMemo(() => {
    if (!typeSearch) return availableCheckTypes;
    const q = typeSearch.toLowerCase();
    return availableCheckTypes.filter(
      (ct) => ct.label.toLowerCase().includes(q) || ct.description.toLowerCase().includes(q) || ct.value.includes(q)
    );
  }, [availableCheckTypes, typeSearch]);

  // Lazy-loaded samples for the currently selected type
  const { data: fetchedSamples, refetch: fetchSamples, isFetching: isFetchingSamples } = useSampleConfigs(type);
  const [samplePickerOpen, setSamplePickerOpen] = useState(false);

  // Close sample picker when type changes; the query key includes type, so the
  // next open will refetch automatically.
  useEffect(() => {
    setSamplePickerOpen(false);
  }, [type]);

  // `?section=<name>` deep-link: scroll the requested collapsible into view on
  // mount (it is also expanded via defaultOpen below). Deferred a tick so the
  // section is laid out first.
  useEffect(() => {
    if (!initialSection) return;
    const id = window.setTimeout(() => {
      document
        .getElementById(initialSection)
        ?.scrollIntoView({ behavior: "smooth", block: "start" });
    }, 100);
    return () => window.clearTimeout(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Interval options filtered by type constraints
  const intervalOptions = useMemo(() => {
    const { minSec, maxSec } = getPeriodConstraints(type, configState);
    return withCustomIntervalOption(
      buildIntervalOptions(minSec, maxSec).map((opt) => ({
        ...opt,
        label: translateIntervalLabel(opt.label, t),
      })),
      initialData?.period,
      (hms) =>
        t("form.customPeriod", {
          period: formatDuration(hmsToSeconds(hms)),
          defaultValue: `${formatDuration(hmsToSeconds(hms))} (custom)`,
        }),
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [type, configState, checkTypeInfoMap, initialData?.period, t]);

  // The config-derived period floor is LIVE: filling in rdp credentials turns
  // the check into an authenticated logon mid-form, so the selection must rise
  // to the legal floor as soon as the config changes. Only ever raises — a
  // longer period the operator already picked is left alone, and an edit whose
  // stored period is already legal is untouched. This runs inside the config
  // module's onChange (an event handler), not a passive effect, so it can't
  // trigger the cascading-render pattern effects are meant to avoid.
  function handleConfigChange(next: unknown) {
    setConfigState(next);
    const { minSec } = getPeriodConstraints(type, next);
    setPeriod((prev) => {
      const currentSec = hmsToSeconds(prev);
      return currentSec > 0 && currentSec < minSec ? secondsToHMS(minSec) : prev;
    });
  }

  // Live polling interval (seconds) used by the Confirmation / Recovery estimate
  // lines. Active checks have a real cadence (the selected HMS interval); passive
  // checks (heartbeat / email) have no real probe cadence, so we pass 0 and the
  // estimate shows the duration only — never a probe count.
  const estimateIntervalSeconds = isPassiveCheckType(type) ? 0 : hmsToSeconds(period);

  // Effective per-region period for the regions hint: since each selected
  // region runs the check at the FULL period (spec 2026-07-20-05), spell that
  // out so users understand multi-region multiplies coverage, not divides it.
  const regionPeriodSeconds = hmsToSeconds(isPassiveCheckType(type) ? formatPeriod(periodValue, periodUnit) : period);

  // Regions automatic placement may choose from: cloud regions only (a
  // private location is pinned-only), minus those that report no headless
  // Chrome for a browser check. A client-side mirror of the server's rule, only
  // used to size the region-count picker — the server has the last word, and
  // says so with a PLACEMENT_REGION_COUNT_REDUCED warning.
  const eligibleAutoRegions = useMemo(
    () =>
      (availableRegions ?? []).filter(
        (region) =>
          !region.private &&
          !(type === "browser" && browserCapability(region.capabilities) === "no") &&
          !(type === "icmp" && region.capabilities?.icmp === "no"),
      ),
    [availableRegions, type],
  );
  const maxAutoRegionCount = Math.max(1, eligibleAutoRegions.length);
  const autoRegionCount = Math.min(regionCount ?? 2, maxAutoRegionCount);
  const isAutoPlacement = placement === "auto";
  // How many regions will run the check: the automatic N, or the picked ones.
  const activeRegionCount = isAutoPlacement ? autoRegionCount : selectedRegions.length;

  // Region Spread is only meaningful once 2+ regions are actually selected
  // (a single region has nothing to stagger against) — mirrors the existing
  // regions-hint visibility gate below.
  const hasMultiRegionSpread = showRegions && activeRegionCount > 1;

  // The quorum only means something with 2+ regions (spec 2026-09-25-10), and
  // is shown on the same condition as the spread. The resolved value mirrors
  // the server's rule for the regions currently picked.
  const showFailQuorum = hasMultiRegionSpread;
  const failQuorumPayload = failQuorumValue(failQuorumModeValue, failQuorumCount);
  const failQuorumCountError = showFailQuorum && failQuorumModeValue === "count" && failQuorumPayload === undefined;
  const resolvedFailQuorum = resolveFailQuorum(failQuorumPayload ?? "default", activeRegionCount);

  const selectedOfflineRegions = useMemo(
    () =>
      isAutoPlacement
        ? []
        : (availableRegions ?? []).filter(
            (region) => selectedRegions.includes(region.slug) && isRegionOffline(region),
          ),
    [availableRegions, selectedRegions, isAutoPlacement],
  );
  const hasRegionSpreadInput = regionSpreadValue.trim() !== "";
  const regionSpreadSeconds = hasRegionSpreadInput
    ? Math.round(Number(regionSpreadValue) * regionSpreadUnitSeconds[regionSpreadUnit])
    : null;
  const autoRegionSpreadSeconds =
    activeRegionCount > 0 ? Math.floor(regionPeriodSeconds / activeRegionCount) : 0;
  // Client-side mirror of the backend bound 0 <= regionSpread < period
  // (service.go's validateRegionSpread) — catches the common mistakes before
  // a round trip; the backend VALIDATION_ERROR is still authoritative and
  // surfaces via the top-level error Alert if this client check is ever wrong
  // (e.g. the period changed elsewhere) or stale.
  const regionSpreadError =
    hasMultiRegionSpread &&
    hasRegionSpreadInput &&
    (regionSpreadSeconds === null ||
      isNaN(regionSpreadSeconds) ||
      regionSpreadSeconds < 0 ||
      regionSpreadSeconds >= regionPeriodSeconds)
      ? t("form.regionSpreadRangeError", {
          period: formatDuration(regionPeriodSeconds),
          defaultValue: `Region spread must be at least 0 and less than the check period (${formatDuration(regionPeriodSeconds)}).`,
        })
      : null;

  // Advertised per-region IPv6 egress (spec 2026-08-15-11). Purely a hint:
  // when the check is pinned to `ipv6` we surface which regions currently say
  // they can do it and float those to the top, but every region stays listed,
  // selectable and submittable — the run-time probe is the authority, and an
  // "unknown" region may well be capable.
  const pinnedIpv6 = supportsIpVersion && ipVersion === "ipv6";
  const orderedRegions = useMemo(() => {
    const list = availableRegions ?? [];

    if (!pinnedIpv6) {
      return list;
    }

    // "yes" first, then "unknown", then "no" — never removing anything. Stable
    // within each bucket so the picker keeps the server's ordering otherwise.
    const rank: Record<Ipv6Capability, number> = { yes: 0, unknown: 1, no: 2 };

    return [...list].sort(
      (a, b) => rank[ipv6Capability(a.capabilities)] - rank[ipv6Capability(b.capabilities)]
    );
  }, [availableRegions, pinnedIpv6]);

  const activeModule = moduleFor(type);
  const ActiveFields = activeModule.Fields;
  const authSection = authFieldsRegistry[type];
  const AuthFields = authSection?.Fields;
  const advancedSection = advancedFieldsRegistry[type];
  const AdvancedTypeFields = advancedSection?.Fields;
  const advancedTypeSummary = advancedSection?.summary(configState);

  // Serialize the active type's config ONCE (spec §3): the same object feeds the
  // live preview/validation AND the submitted payload, so they cannot drift. The
  // shared, protocol-agnostic per-check timeout is layered on afterwards.
  const serialized = useMemo(
    () => activeModule.toConfig(configState),
    [activeModule, configState],
  );
  useEffect(() => {
    onConfigChange?.(serialized.config);
  }, [serialized, onConfigChange]);
  // Server-declared secret config keys for the active type. Their values never
  // come back on a read, so they must never be carried over by the passthrough
  // — that would re-send a credential the operator did not touch and defeat the
  // secret editors' dirty-flag contract.
  const activeSecretFields = checkTypeInfoMap.get(type)?.secretFields;
  const currentConfig = useMemo(() => {
    const shared: Record<string, unknown> = {};
    if (!isPassiveCheckType(type) && timeoutSeconds !== "") {
      const tv = parseInt(timeoutSeconds, 10);
      if (!isNaN(tv)) shared.timeout = `${tv}s`;
    }
    // Only tunnel-capable types carry the key; switching to a type that cannot
    // tunnel drops it rather than submitting a config the server would reject.
    if (supportsTunnel && tunnelCheckUid !== "") {
      shared.tunnelCheckUid = tunnelCheckUid;
    }
    // Only pinned families are written: `auto` is the default, and a tunneled
    // check may not carry the key at all (the server rejects the pair), so a
    // stale selection never leaks into the submitted config.
    if (
      supportsIpVersion &&
      ipVersion !== "" &&
      ipVersion !== IP_VERSION_AUTO &&
      !(supportsTunnel && tunnelCheckUid !== "")
    ) {
      shared.ipVersion = ipVersion;
    }
    // An admin writes the Discovery section; anyone else sends the stored
    // value back unchanged, so the save passes the server's admin gate.
    if (supportsDiscovery) {
      const stored = initialData?.config?.[DISCOVERY_CONFIG_KEY];
      const next = canEditDiscovery ? discoveryConfigValue(discoverySettings, supportsAutoCreate) : stored;
      if (next !== undefined && next !== null) shared[DISCOVERY_CONFIG_KEY] = next;
    }
    return assembleSubmittedConfig({
      initialConfig: passthroughConfigFor(passthroughSource, type),
      ownedKeys: activeModule.ownedKeys,
      secretFields: activeSecretFields,
      moduleConfig: serialized.config,
      sharedConfig: shared,
    });
  }, [
    serialized,
    type,
    timeoutSeconds,
    supportsTunnel,
    tunnelCheckUid,
    supportsIpVersion,
    ipVersion,
    supportsDiscovery,
    supportsAutoCreate,
    canEditDiscovery,
    discoverySettings,
    initialData?.config,
    activeModule,
    activeSecretFields,
    passthroughSource,
  ]);

  // The debounced validation call never carries the typed secrets: in browser
  // mode they must not leave the browser except sealed (spec 2026-11-08-01),
  // and validating their values server-side adds nothing.
  const validationConfig = useMemo(
    () => withoutSecretKeys(type, currentConfig, activeSecretFields ?? []),
    [type, currentConfig, activeSecretFields],
  );
  const { errors: serverFieldErrors, warnings: fieldWarnings } = useCheckValidationResult(
    org,
    {
      type,
      config: validationConfig,
      // A passive check has no regions (spec 2026-09-25-04), and an
      // automatically placed one lets the server choose them (2026-09-25-06).
      regions: isPassiveCheckType(type) || (showRegions && isAutoPlacement) ? [] : selectedRegions,
      ...(showRegions
        ? { placement, ...(isAutoPlacement ? { regionCount: autoRegionCount } : {}) }
        : {}),
      slug,
      // Passive checks have no probe cadence, so their "expected interval" is
      // not a schedule and must not be projected against the rate cap. A
      // listening check still sends it: the server compares it with the period
      // of its broker check (LISTEN_PERIOD_TIGHT), and exempts it from the cap.
      period:
        type === "mqtt-listen"
          ? formatPeriod(periodValue, periodUnit)
          : isPassiveCheckType(type)
            ? undefined
            : period,
      enabled,
      // On edit, the check must not collide with its own slug, and the rate
      // projection must replace its stored row rather than add a second one.
      excludeCheckUid: mode === "edit" ? initialData?.uid : undefined,
    },
    300,
  );

  // A field's error shows only once that field was touched (edited or blurred)
  // or a submit was attempted, so an untouched required field is not red on open.
  const fieldErrors = useMemo(
    () =>
      submitAttempts > 0
        ? serverFieldErrors
        : serverFieldErrors.filter(
            (fe) =>
              isFieldTouched(touchedFields, fe.name) ||
              // A region change can be rejected on the tunnel field (the SSH
              // tunnel must cover every region), so editing a region reveals it.
              (fe.name === "tunnelCheckUid" &&
                touchedFields.includes("regionsedited")),
          ),
    [serverFieldErrors, touchedFields, submitAttempts],
  );

  // Server-side slug findings, split by code: a collision is a distinct
  // problem from a malformed slug, and only the client already covers format.
  const slugTakenError = findFinding(fieldErrors, VALIDATION_CODES.slugTaken);
  // Advisory (spec 2026-08-26-05): this schedule would put the org over its
  // per-minute execution cap. Never blocks the save — an over-limit org has to
  // be able to edit its way back under the cap.
  const rateWarning = findFinding(
    fieldWarnings,
    VALIDATION_CODES.orgRateOverLimit,
  );
  // Advisory (spec 2026-12-13-07): a listening check whose period is too close
  // to the period of its broker check, which is when messages are recorded.
  const listenPeriodWarning = findFinding(
    fieldWarnings,
    VALIDATION_CODES.listenPeriodTight,
  );

  // Advisory: a browser check that no worker can run. The API message names
  // the regions; the UI adds the fix and a link to it.
  const browserWarning = findFinding(
    fieldWarnings,
    VALIDATION_CODES.regionNoBrowser,
  );
  // Advisory: an icmp check that no worker can ping from (issue #1467). Same
  // treatment as the browser one: the fix and a link to it.
  const icmpWarning = findFinding(fieldWarnings, VALIDATION_CODES.regionNoICMP);
  const regionsWarning = fieldWarnings.find(
    (w) =>
      w.name === "regions" &&
      w.code !== VALIDATION_CODES.regionNoBrowser &&
      w.code !== VALIDATION_CODES.regionNoICMP,
  )?.message;

  const toggleRegion = (slug: string) => {
    // The checkbox has no id/name, so the form-level blur/input handler cannot
    // see it: record the touch here (see the tunnelCheckUid gating above).
    setTouchedFields((prev) =>
      prev.includes("regionsedited") ? prev : [...prev, "regionsedited"],
    );
    setHasEdits(true);
    setSelectedRegions((prev) =>
      prev.includes(slug) ? prev.filter((r) => r !== slug) : [...prev, slug]
    );
  };

  // Apply a sample config: seed the active type's module state plus the shared
  // name/slug/period/timeout.
  function applySample(sample: SampleConfig) {
    setName(sample.name);
    setSlug(sample.slug);
    setPeriod(secondsToHMS(sample.periodSeconds));
    const typeModule = moduleFor(type);
    setConfigState((typeModule.fromSample ?? typeModule.fromConfig)(sample.config));
    setPassthroughSource({ type, config: sample.config });
    setTimeoutSeconds(durationStringToSeconds(getConfigField(sample.config, "timeout")));
    setTunnelCheckUid(getConfigField(sample.config, "tunnelCheckUid"));
    setIpVersion(getConfigField(sample.config, "ipVersion") || IP_VERSION_AUTO);
  }

  // Browser-sealed secrets (spec 2026-11-08-01). Browser encryption needs
  // every region to be private (pinned) and a secure context; it is
  // pre-selected for a new check, an existing one keeps its mode.
  const hasSecretFields = (activeSecretFields?.length ?? 0) > 0 && !isPassiveCheckType(type);
  const sealingRegions = useMemo(
    () => (showRegions && isAutoPlacement ? [] : [...selectedRegions].sort()),
    [showRegions, isAutoPlacement, selectedRegions],
  );
  const sealingBlocker: BrowserSealingBlocker = !canSealInBrowser()
    ? "insecureContext"
    : !isBrowserSealingEligible(sealingRegions)
      ? "sharedRegion"
      : null;
  const storedSealed = initialData?.secretsEncryption === "browser";
  const initialSecretMode: SecretEncryptionMode =
    initialData?.secretsEncryption === "server" ? "server" : "browser";
  const [secretModeChoice, setSecretModeChoice] = useState<SecretEncryptionMode>(initialSecretMode);
  const [secretModeSwitched, setSecretModeSwitched] = useState(false);
  const { data: sealingInfo } = useQuery({
    queryKey: ["sealing-recipients", org, sealingBlocker ? "" : sealingRegions.join(",")],
    queryFn: () => fetchRecipients(org, sealingBlocker ? [] : sealingRegions),
    enabled: hasSecretFields && !!org,
  });
  const sealingRequired = sealingInfo?.mode === "required";
  // The mode in effect: browser when chosen (or required) and possible.
  const secretMode: SecretEncryptionMode =
    (secretModeChoice === "browser" || sealingRequired) && !sealingBlocker ? "browser" : "server";
  // A shared region picked while browser mode was in effect: say it once
  // (state derived from the previous render, no effect).
  // The secret inputs are emptied then: what was typed for the agents must
  // not silently go to the server instead.
  const [previousBlocker, setPreviousBlocker] = useState(sealingBlocker);
  if (previousBlocker !== sealingBlocker) {
    setPreviousBlocker(sealingBlocker);
    const switched =
      previousBlocker === null && sealingBlocker === "sharedRegion" && secretModeChoice === "browser";
    setSecretModeSwitched(switched);
    if (switched && hasSecretFields) {
      const { publicConfig } = splitSecrets(type, currentConfig, activeSecretFields ?? []);
      setConfigState(activeModule.fromConfig(publicConfig));
    }
  }
  // A stored browser blob is replaced whole: its secret inputs stay closed
  // until "Replace" opens them all at once (or the mode changes).
  const [secretsReplacing, setSecretsReplacing] = useState(!!replaceSecrets);
  // Sealed secrets are bound to the check's target (spec 2026-11-11-01): a new
  // URL, host, port or tunnel opens the secret inputs, to be typed again (the
  // server refuses the write otherwise, the agents refuse the old blob).
  const activeTargetFields = checkTypeInfoMap.get(type)?.targetFields;
  const sealedTargetChanged =
    mode === "edit" &&
    storedSealed &&
    hasSecretFields &&
    !!activeTargetFields &&
    targetChanged(activeTargetFields, initialData?.config ?? {}, currentConfig);
  if (sealedTargetChanged && !secretsReplacing) setSecretsReplacing(true);
  const typedSecretKeys = useMemo(
    () =>
      hasSecretFields ? Object.keys(splitSecrets(type, currentConfig, activeSecretFields ?? []).secrets) : [],
    [hasSecretFields, type, currentConfig, activeSecretFields],
  );
  // Why the secret inputs are closed, or null when they are open. A
  // `required` org with a shared region (or an insecure page) cannot seal.
  const secretLock: string | null = !hasSecretFields
    ? null
    : sealingRequired && sealingBlocker
      ? sealingBlocker === "insecureContext"
        ? t("checks:sealing.blocker.insecureContext")
        : t("checks:sealing.requiredPrivateRegions")
      : secretMode === "browser" && storedSealed && !secretsReplacing
        ? t("checks:sealing.replaceToEdit")
        : null;
  // In a `required` org, once a secret is typed the shared regions are off.
  const sharedRegionsLocked = sealingRequired && typedSecretKeys.length > 0;
  // The secret inputs live in each type module: close them from here, by
  // their DOM markers, rather than threading a prop through every module.
  // handleSubmit drops anything typed while closed all the same.
  const formRootRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const root = formRootRef.current;
    if (!root) return;
    const inputs = root.querySelectorAll<HTMLInputElement | HTMLTextAreaElement | HTMLButtonElement>(
      'input[type="password"], [data-secret-input]',
    );
    for (const input of inputs) {
      if (secretLock && !input.disabled) {
        input.disabled = true;
        input.title = secretLock;
        input.dataset.secretLocked = "true";
      } else if (!secretLock && input.dataset.secretLocked) {
        input.disabled = false;
        input.removeAttribute("title");
        delete input.dataset.secretLocked;
      }
    }
  });

  // After a failed submit, move keyboard/AT focus to the first invalid field
  // (the same one the submit Alert names). The effect only runs on a submit
  // attempt — never on initial render or while the form is pristine — and no-
  // ops when nothing is invalid (a successful submit clears the errors).
  //
  // Collapsed sections unmount their children (Radix Presence), so an invalid
  // control inside one does not exist in the DOM until that section's
  // expandSignal opens it. Rather than probing the DOM for hidden controls,
  // each section that can own a validation error bumps its expandSignal on
  // submitAttempts, and this effect waits briefly for the expanded control to
  // mount before focusing the first one in document order.
  useEffect(() => {
    if (submitAttempts === 0) return;
    let raf = 0;
    let cancelled = false;
    const deadline = performance.now() + 500;
    const tick = () => {
      if (cancelled) return;
      const root = formRootRef.current;
      const first = root?.querySelector<HTMLElement>('[aria-invalid="true"]');
      if (first) {
        first.focus();
        return;
      }
      if (performance.now() < deadline) {
        raf = requestAnimationFrame(tick);
      }
    };
    raf = requestAnimationFrame(tick);
    return () => {
      cancelled = true;
      cancelAnimationFrame(raf);
    };
  }, [submitAttempts]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitAttempts((n) => n + 1);

    // Reuse `currentConfig` (the same object the live preview and validation use)
    // as the submitted payload, so preview and payload can never drift apart.
    // Secret sections decide for themselves whether to serialize their keys
    // (see the dirty flags in the http module): an omitted key preserves the
    // stored value, an explicit empty one clears it. Forcing `secretHeaders:{}`
    // here used to wipe them on every edit, since GET never returns them.
    const config: Record<string, unknown> = { ...currentConfig };

    // Required-field validation is the module's `toConfig` output. A field whose
    // value is stored server-side (listed in configPrivateKeys) is already
    // satisfied — drop its "required" error (e.g. a SIP register password kept
    // encrypted on edit).
    const blockingErrors = serialized.errors.filter(
      (fe) => !initialData?.configPrivateKeys?.includes(fe.name),
    );
    if (blockingErrors.length > 0) {
      setError(blockingErrors[0].message);
      return;
    }

    // Optional per-check timeout — written as a "Ns" duration string when
    // set; an empty field omits the key entirely so clearing it on edit
    // removes it from config (the server caps at 30s and stays
    // authoritative).
    if (!isPassiveCheckType(type) && timeoutSeconds !== "") {
      const timeoutValue = parseInt(timeoutSeconds, 10);
      if (isNaN(timeoutValue) || timeoutValue < 1 || timeoutValue > 30) {
        setError(t("form.timeoutRangeError"));
        return;
      }
      config.timeout = `${timeoutValue}s`;
    }

    if (failQuorumCountError) {
      setError(t("form.failQuorumCountError"));
      return;
    }

    // Validate slug format
    if (slugError) {
      setError(slugError);
      return;
    }

    // Validate period against constraints
    const periodSec = hmsToSeconds(isPassiveCheckType(type) ? formatPeriod(periodValue, periodUnit) : period);
    const { minSec, maxSec } = getPeriodConstraints(type);
    if (periodSec < minSec) {
      setError(t("form.minIntervalError", { type, value: secondsToHMS(minSec) }));
      return;
    }
    if (maxSec > 0 && periodSec > maxSec) {
      setError(t("form.maxIntervalError", { type, value: secondsToHMS(maxSec) }));
      return;
    }

    // Region spread: block on the same client-side mirror shown inline under
    // the field, so an out-of-range value never reaches the server.
    if (regionSpreadError) {
      setError(regionSpreadError);
      return;
    }

    // Browser mode: the secrets leave the form only as an age file sealed
    // for the regions' recipients. Never sent in plaintext.
    let secretsToSeal: Record<string, unknown> | null = null;
    let submittedConfig = config;
    if (hasSecretFields && !(isPassiveCheckType(type) && mode === "edit")) {
      const { publicConfig, secrets } = splitSecrets(type, config, activeSecretFields ?? []);
      // Closed inputs send nothing: the stored secrets stay as they are.
      const typed = secretLock ? [] : Object.keys(secrets);
      if (secretLock) submittedConfig = withoutSecretKeys(type, config, activeSecretFields ?? []);
      const stored = initialData?.configPrivateKeys ?? [];
      if (sealingRequired && sealingBlocker && typed.length > 0) {
        setError(
          sealingBlocker === "insecureContext"
            ? t("checks:sealing.blocker.insecureContext")
            : t("checks:sealing.requiredPrivateRegions"),
        );
        return;
      }
      const modeChanged =
        mode === "edit" && stored.length > 0 && (storedSealed ? "browser" : "server") !== secretMode;
      if (modeChanged && typed.length === 0) {
        setError(t("checks:sealing.retypeToSwitch"));
        return;
      }
      // A new target needs the secrets typed again (spec 2026-11-11-01),
      // unless they are being cleared (including a map cleared with `{}`).
      const clearing = stored.some((k) => k in config && !hasConfigValue(config[k]));
      if (sealedTargetChanged && secretMode === "browser" && typed.length === 0 && !clearing) {
        setError(t("checks:sealing.targetChanged"));
        return;
      }
      if (secretMode === "browser" && typed.length > 0) {
        const cleared = Object.keys(publicConfig).filter(
          (k) => !hasConfigValue(publicConfig[k]),
        );
        const missing = storedSealed
          ? stored.filter((k) => !typed.includes(k) && !cleared.includes(k))
          : [];
        if (missing.length > 0) {
          setError(t("checks:sealing.replaceAll", { keys: missing.join(", ") }));
          return;
        }
        secretsToSeal = secrets;
        submittedConfig = publicConfig;
      }
    }

    const sealFresh = async (): Promise<SealedSecrets | null> => {
      if (!secretsToSeal) return null;
      const { recipients } = await fetchRecipients(org, sealingRegions);
      if (recipients.length === 0) {
        throw new ApiError(
          t("checks:sealing.noRecipient", { regions: sealingRegions.join(", ") }),
          "NO_RECIPIENT",
        );
      }
      return sealSecrets(
        recipients,
        secretsToSeal,
        activeTargetFields
          ? { type, targetFields: activeTargetFields, config: submittedConfig }
          : undefined,
      );
    };

    try {
      let sealed = await sealFresh();
      const submitWith = (sealedSecrets: SealedSecrets | null) => {
      setSavedBypass(true);
      return onSubmit({
        ...(sealedSecrets ? { sealedSecrets } : {}),
        type: mode === "create" ? type : undefined,
        enabled,
        name: mode === "edit" ? name : (name || undefined),
        slug: mode === "edit" ? slug : (slug || undefined),
        description: mode === "edit" ? description : (description || undefined),
        checkGroupUid: checkGroupUid || (mode === "edit" ? "" : undefined),
        // Inherit ("" state) sends "" on edit (clears any prior assignment) and
        // nothing on create (the check inherits by default).
        escalationPolicyUid:
          escalationPolicyUid || (mode === "edit" ? "" : undefined),
        period: isPassiveCheckType(type) ? formatPeriod(periodValue, periodUnit) : period,
        // Passive edits omit config: heartbeat has no editable key and a
        // private location's region is read-only. Email is an exception, its
        // sender-authentication options live in config, and so is a listening
        // check (broker check, topic, assertions). The server keeps the stored
        // token when a PATCH leaves it out.
        ...(isPassiveCheckType(type) && type !== "email" && type !== "mqtt-listen" && mode === "edit"
          ? {}
          : { config: submittedConfig }),
        // Automatic placement sends the count and lets the server choose the
        // regions; pinned sends the explicit list (spec 2026-09-25-06). When
        // the picker is hidden (fewer than two eligible regions), a NEW check
        // still asks for automatic placement explicitly: omitting the field
        // here used to rely on the server's own create-time default, which is
        // only auto when the org's own default regions aren't private — on a
        // single-region install that happened to line up, but silently, and
        // left the check one write path away from staying pinned forever
        // instead of reassignable the moment a second region joins (A3's "N =
        // the number available" case). maxAutoRegionCount is already exactly
        // that count (1 on a true single-region install).
        // BUT this only holds when the form's own `placement` state (set at
        // init from `orgDefaultIsPrivate`, see above) actually landed on
        // "auto" — if the org's default regions are private (e.g. a lone
        // `@office` agent), `placement` is "pinned" and there is no cloud
        // region to auto-place into, so sending "auto" here would 400 with
        // errNoEligibleRegion. Also require availableRegions to have loaded:
        // while it's still undefined, maxAutoRegionCount falls back to 1
        // (Math.max(1, 0)), which would force-create as auto/N=1 instead of
        // letting the server apply its own default. In both of those cases,
        // omit the field and let the server decide, exactly like edit mode
        // already does. Editing an already-hidden picker still omits the
        // field: PATCH semantics are "unchanged", same as every other hidden
        // field in this form.
        ...(showRegions
          ? isAutoPlacement
            ? { placement: "auto" as const, regionCount: autoRegionCount }
            : { placement: "pinned" as const, regions: selectedRegions }
          : mode === "create" && !isPassiveCheckType(type) && isAutoPlacement && availableRegions !== undefined
            ? { placement: "auto" as const, regionCount: maxAutoRegionCount }
            : {}),
        // Mirrors the checkGroupUid/escalationPolicyUid PATCH idiom: a
        // duration string sets the override, "" clears it back to automatic
        // on edit, and the key is omitted (untouched) whenever the field
        // isn't visible (< 2 regions) or create mode leaves it unset — never
        // send `0` for "unset" (0 is a valid explicit spread).
        ...(hasMultiRegionSpread
          ? {
              regionSpread: hasRegionSpreadInput
                ? secondsToHMS(regionSpreadSeconds ?? 0)
                : (mode === "edit" ? "" : undefined),
            }
          : {}),
        // Always sent, including "inherit": it is the only way to put a check
        // that carries an explicit on/off back under the org default, and an
        // omitted field means "leave unchanged" on PATCH.
        tracerouteOnFailure,
        // Same idiom: always sent, null being "inherit the org default".
        reminderIntervalSeconds: reminderRequestValue(reminderInterval),
        // Only while the field is shown (2+ regions). "default" is sent on
        // edit too: it is how a check taken off the default goes back.
        ...(showFailQuorum && failQuorumPayload !== undefined ? { failQuorum: failQuorumPayload } : {}),
        reopenCooldownMultiplier: reopenCooldownMultiplier !== "" ? parseInt(reopenCooldownMultiplier, 10) : null,
        ...(flappingWindowSeconds !== "" ? { flappingWindowSeconds: parseInt(flappingWindowSeconds, 10) } : {}),
        ...(flapBackoffFactor !== "" ? { flapBackoffFactor: parseInt(flapBackoffFactor, 10) } : {}),
        ...(maxRecoveryMultiplier !== "" ? { maxRecoveryMultiplier: parseInt(maxRecoveryMultiplier, 10) } : {}),
        ...(confirmationPeriodSeconds !== ""
          ? { confirmationPeriodSeconds: parseInt(confirmationPeriodSeconds, 10) }
          : {}),
        ...(recoveryPeriodSeconds !== ""
          ? { recoveryPeriodSeconds: parseInt(recoveryPeriodSeconds, 10) }
          : {}),
        // Degraded detection — see buildDegradedPayload for the 0-vs-blank
        // contract it enforces.
        ...buildDegradedPayload(degradedFields),
        // Result inversion is always sent: a boolean has no "unset" spelling.
        inverted,
        ...(mode === "create" || labelsDirty ? { labels: { ...labels, ...reservedLabels } } : {}),
        ...(connectionUids !== null ? { connectionUids } : {}),
        ...(dependsOnParents !== null
          ? {
              dependsOn: dependsOnParents.map((p) => ({
                parentCheckUid: p.uid,
                kind: p.kind,
                description: p.description,
              })),
              initialDependsOn,
            }
          : {}),
      });
    };
      try {
        await submitWith(sealed);
      } catch (err) {
        // The agent set changed between the seal and the save: seal again
        // from the values still in the form and retry once.
        if (!(sealed && err instanceof ApiError && err.code === SEALING_RECIPIENTS_CHANGED)) throw err;
        sealed = await sealFresh();
        await submitWith(sealed);
      }
    } catch (err) {
      setSavedBypass(false);
      // One surface, one variant (spec 2026-09-07-02 §B.2): a refused demo
      // write already gets the deduplicated toast from api/client.ts. Setting
      // `error` here would render a second, redundant copy in the destructive
      // Alert above — mirrors how checks.new.tsx swallows the same code for
      // its secondary (channel/dependency) writes.
      if (isDemoReadOnlyError(err)) {
        return;
      }
      if (err instanceof ApiError && err.code === "VALIDATION_ERROR" && err.fields?.length) {
        const localized = err.fields.map(localizeFieldError);
        // A placement finding is a single long sentence about the regions
        // config as a whole: prefixing "regions:" and wrapping it in the
        // invalidFields sentence reads badly. Show the localized message
        // alone; every other shape keeps the field-name wrapper.
        const isSolePlacementRule =
          err.fields.length === 1 &&
          err.fields[0].rule !== undefined &&
          PLACEMENT_RULES.has(err.fields[0].rule);
        if (isSolePlacementRule) {
          setError(localized[0].message);
        } else {
          // The title is the server's English ("Configuration validation
          // failed"): name the refused fields in the UI language instead.
          setError(
            t("form.invalidFields", {
              fields: localized
                .map((field) => `${field.name}: ${field.message}`)
                .join("; "),
            }),
          );
        }
      } else if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError(
          mode === "create" ? t("form.failedToCreate") : t("form.failedToUpdate")
        );
      }
    } finally {
      // After a successful save the route has already navigated (the guard
      // stayed silent for it); only reset when the operator is still here.
      if (mountedRef.current) setSavedBypass(false);
    }
  };

  const isEdit = mode === "edit";
  const aiChecksEnabled = useAIChecksEnabled();
  const title = isEdit ? t("form.editCheck") : t("form.newCheck");
  const subtitle = isEdit ? t("form.editCheckSubtitle") : t("form.newCheckSubtitle");
  const submitLabel = isEdit ? t("form.saveChanges") : t("form.createCheck");
  const pendingLabel = isEdit ? t("form.savingEllipsis") : t("form.creating");

  const selectedTypeLabel = localizedCheckTypes.find((ct) => ct.value === type)?.label || type;

  // ── Progressive-disclosure section summaries + open-on-content ──
  const authSummary = authSection
    ? authSection.summary(configState, initialData?.configPrivateKeys)
    : { text: "", customized: false };

  const availableGroups = useMemo(() => {
    const merged = [...(checkGroups ?? [])];
    for (const group of inlineGroups) {
      if (!merged.some((g) => g.uid === group.uid)) merged.push(group);
    }

    return merged;
  }, [checkGroups, inlineGroups]);

  const labelCount = Object.keys(labels).length;
  const groupName = checkGroupUid
    ? availableGroups.find((g) => g.uid === checkGroupUid)?.name
    : undefined;
  const orgCustomized = labelCount > 0 || !!checkGroupUid;
  const orgSummaryParts: string[] = [];
  if (slug) orgSummaryParts.push(t("form.summarySlug", { slug }));
  if (labelCount > 0)
    orgSummaryParts.push(t("form.summaryLabelCount", { count: labelCount }));
  if (groupName) orgSummaryParts.push(t("form.summaryGroup", { name: groupName }));
  const orgSummary = orgSummaryParts.join(" · ") || t("form.summarySlugAutoGenerated");

  const depCount = dependsOnParents?.length ?? 0;
  const hardDepCount = (dependsOnParents ?? []).filter(
    (p) => p.kind === "hard",
  ).length;
  const softDepCount = depCount - hardDepCount;
  const depsSummary =
    depCount > 0
      ? [
          hardDepCount > 0 ? t("form.summaryHardDeps", { count: hardDepCount }) : null,
          softDepCount > 0 ? t("form.summarySoftDeps", { count: softDepCount }) : null,
        ]
          .filter(Boolean)
          .join(", ")
      : t("form.summaryNone");

  const { data: orgSettings } = useOrgSettings(org, { enabled: Boolean(user?.isAdmin) });
  const orgReminderLabel =
    orgSettings?.reminderIntervalSeconds === undefined
      ? null
      : (reminderDurationLabel(orgSettings.reminderIntervalSeconds) ?? t("form.reminderIntervalOff"));

  const incidentCustomized =
    confirmationPeriodSeconds.trim() !== "" ||
    recoveryPeriodSeconds.trim() !== "" ||
    reminderInterval !== REMINDER_INHERIT ||
    (showFailQuorum && failQuorumModeValue !== "default");
  const incidentSummary = t("form.summaryIncident", {
    confirm: confirmationPeriodSeconds.trim() || "120",
    recover: recoveryPeriodSeconds.trim() || "120",
  }) + (incidentCustomized ? "" : t("form.summaryDefaultsSuffix"));

  // Degraded detection's own summary. It leads with the slow rule's state
  // because that is the half nothing else in the product reports, and an unarmed
  // threshold is the difference between the feature working and being inert.
  const degradedFields: DegradedFormFields = {
    degradedFailures,
    degradedFailuresWindow,
    degradedSlow,
    degradedSlowWindow,
    slowThresholdMs,
    degradedEnabled,
  };

  const degradedCustomized = degradedFieldsCustomized(
    degradedFields,
    initialData?.degradedEnabled ?? mode === "create",
  );

  const degradedNumber = (raw: string, fallback: number) =>
    raw.trim() !== "" ? parseInt(raw, 10) || 0 : fallback;
  const degradedFailuresValue = degradedNumber(degradedFailures, 5);
  const degradedFailuresWindowValue = degradedNumber(degradedFailuresWindow, 60);
  const degradedSlowValue = degradedNumber(degradedSlow, 3);
  const degradedSlowWindowValue = degradedNumber(degradedSlowWindow, 6);
  const slowThresholdValue = degradedNumber(slowThresholdMs, 0);

  const degradedSummary = !degradedEnabled
    ? t("form.degraded.summaryOff")
    : t("form.degraded.summaryOn", {
        failures: degradedFailuresValue,
        failuresWindow: degradedFailuresWindowValue,
        slow:
          slowThresholdValue > 0
            ? t("form.degraded.summarySlowArmed", {
                slow: degradedSlowValue,
                slowWindow: degradedSlowWindowValue,
                threshold: slowThresholdValue,
              })
            : t("form.degraded.summarySlowOff"),
      });

  // Result inversion's summary: it leads with the flip's state, since the
  // section has a single switch. "On" when active, otherwise off.
  const invertedCustomized = inverted !== false;
  const invertedSummary = inverted
    ? t("form.invertedOn")
    : t("form.invertedOff");

  const flappingCustomized = [
    reopenCooldownMultiplier,
    flappingWindowSeconds,
    flapBackoffFactor,
    maxRecoveryMultiplier,
  ].some((v) => v.trim() !== "");
  const flappingWindowLabel =
    flappingWindowSeconds.trim() !== "" &&
    (parseInt(flappingWindowSeconds, 10) || 0) > 0
      ? formatDuration(parseInt(flappingWindowSeconds, 10))
      : "6h";
  // The actual window, not the bare multiplier: a summary reading
  // "cooldown ×60" told the user nothing about the 30-min clamp it silently
  // hits on a 1-min check (spec 2026-08-24-05).
  const reopenCooldownMultiplierValue =
    reopenCooldownMultiplier.trim() !== ""
      ? parseInt(reopenCooldownMultiplier, 10) || 0
      : defaultReopenCooldownMultiplier;
  const reopenCooldownResult = calculateReopenCooldownSeconds(
    reopenCooldownMultiplierValue,
    regionPeriodSeconds,
  );
  const flappingSummary = t("form.summaryFlapping", {
    window: flappingWindowLabel,
    cooldown:
      reopenCooldownResult.seconds > 0
        ? formatDuration(reopenCooldownResult.seconds)
        : t("form.summaryCooldownOff"),
  }) + (flappingCustomized ? "" : t("form.summaryDefaultsSuffix"));

  const timeoutError = getFieldError(fieldErrors, "timeout");
  const advancedCustomized =
    timeoutSeconds.trim() !== "" ||
    (supportsTunnel && tunnelCheckUid !== "") ||
    (supportsIpVersion && ipVersion !== IP_VERSION_AUTO && ipVersion !== "") ||
    !!advancedTypeSummary?.customized;
  const advancedSummary = [
    timeoutSeconds.trim() !== "" ? t("form.summaryTimeout", { seconds: timeoutSeconds }) : "",
    advancedTypeSummary?.customized ? advancedTypeSummary.text : "",
  ]
    .filter(Boolean)
    .join(" · ") || t("form.advancedDefaultSummary");
  // The group field used to be hidden while an organization had no groups
  // (`showGroup`), which meant a new user never met the feature: no groups, no
  // field, no way to learn groups exist (spec 2026-09-16-13). It now always
  // renders, and says what a group is when there are none yet.
  const hasNoGroups = availableGroups.length === 0;

  // A section opens on load when it holds non-default values OR is the target of
  // a `?section=<id>` deep-link (which the mount effect above also scrolls to).
  const sectionOpen = (id: string, hasValues: boolean) =>
    hasValues || initialSection === id;

  return (
    <CheckFormFieldsProvider
      value={{
        type,
        org,
        checkUid: isEdit ? initialData?.uid : undefined,
        connections,
        configPrivateKeys: initialData?.configPrivateKeys,
        browserSealed: storedSealed,
        name,
        setName,
        tunneled: supportsTunnel && tunnelCheckUid !== "",
        lastResultOutput: initialData?.lastResult?.output as Record<string, unknown> | undefined,
        checkTypeInfo: checkTypeInfoMap.get(type),
        privateRegionsOnly: pinnedToPrivateOnly(placement, selectedRegions),
      }}
    >
      <div className="space-y-6 max-w-2xl" ref={formRootRef}>
        <LeaveConfirmDialog blocker={blocker} />
        <div className="flex items-center gap-4">
          <Button variant="ghost" size="icon" onClick={onCancel} aria-label={t("common:back")}>
            <ArrowLeft className="h-4 w-4" />
          </Button>
          <div className="min-w-0 flex-1">
            <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">{title}</h1>
            <p className="text-muted-foreground">{subtitle}</p>
            {/* A sample stops being one when its target changes (spec 2026-12-16-22). */}
            {isEdit && initialData?.sample && (
              <p className="mt-1 text-sm text-muted-foreground" data-testid="check-form-sample-hint">
                {t("checks:samples.editHint")}
              </p>
            )}
          </div>
          <DocsLink href={docsHrefForType(type)} className="ml-auto" />
        </div>

        {belowHeader}

        {/* "Describe it" (spec 2026-10-03-07): only when the server has an AI provider. */}
        {!isEdit && aiChecksEnabled && (
          <Alert data-testid="check-form-describe-banner">
            <Sparkles />
            <AlertDescription className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
              <span>{t("ai.newCheckBanner")}</span>
              <Button asChild variant="outline" size="sm" className="shrink-0">
                <Link to="/orgs/$org/checks/describe" params={{ org }} data-testid="check-form-describe-link">
                  {t("ai.describeButton")}
                </Link>
              </Button>
            </AlertDescription>
          </Alert>
        )}

        <form
          onSubmit={handleSubmit}
          onBlur={markTouched}
          onInput={(e) => {
            markTouched(e);
            markEdited(e);
          }}
          onChange={markEdited}
          onClick={markEdited}
          className="space-y-4"
        >
          {error && (
            <Alert variant="destructive" data-testid="check-form-error">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}

          {/* 1. Identity & target — always visible */}
          <Card>
            <CardHeader className="flex flex-row items-start justify-between gap-4 space-y-0">
              <div className="space-y-1.5">
                <h2 className="font-semibold leading-none tracking-tight">
                  {t("form.identityTitle")}
                </h2>
                <CardDescription>{t("form.identityDescription")}</CardDescription>
              </div>
              <label
                htmlFor="check-enabled"
                className="flex shrink-0 items-center gap-2 pt-1 text-sm font-medium"
              >
                <span className="text-muted-foreground">{t("form.enabled")}</span>
                <Switch
                  id="check-enabled"
                  checked={enabled}
                  onCheckedChange={setEnabled}
                  data-testid="check-enabled-switch"
                />
              </label>
            </CardHeader>
            <CardContent className="space-y-4">
              {/* Check Type - searchable combobox + template button */}
              <div className="space-y-2">
                <Label htmlFor="type">{t("form.type")}</Label>
                {isEdit || lockType ? (
                  <Input id="type" value={selectedTypeLabel} disabled data-testid="check-type-select" />
                ) : (
                  <div className="flex gap-2">
                    <Popover open={typeSearchOpen} onOpenChange={setTypeSearchOpen}>
                      <PopoverTrigger asChild>
                        <Button variant="outline" role="combobox" aria-expanded={typeSearchOpen}
                          id="type"
                          className="flex-1 justify-between font-normal" data-testid="check-type-select">
                          <span>{selectedTypeLabel}</span>
                          <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
                        </Button>
                      </PopoverTrigger>
                      <PopoverContent className="p-0 max-h-72">
                        <div className="flex items-center border-b px-3 py-2">
                          <Search className="mr-2 h-4 w-4 shrink-0 opacity-50" />
                          <input
                            ref={searchInputRef}
                            placeholder={t("form.searchCheckTypes")}
                            value={typeSearch}
                            onChange={(e) => setTypeSearch(e.target.value)}
                            className="flex h-8 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
                          />
                        </div>
                        <div className="max-h-56 overflow-y-auto p-1">
                          {filteredCheckTypes.length === 0 ? (
                            <div className="px-3 py-2 text-sm text-muted-foreground">{t("form.noCheckTypesFound")}</div>
                          ) : (
                            filteredCheckTypes.map((ct) => (
                              <button
                                key={ct.value}
                                type="button"
                                role="option"
                                aria-selected={type === ct.value}
                                className={cn(
                                  "flex w-full items-start gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-accent cursor-pointer",
                                  type === ct.value && "bg-accent"
                                )}
                                onClick={() => {
                                  const newType = ct.value;
                                  // Re-seed the active module's state, carrying
                                  // over shared fields (host, url, …) from the
                                  // previously-serialized config.
                                  const nextConfigState = portForTypeSwitch(
                                    type,
                                    newType,
                                    withCreateDefaults(
                                      newType,
                                      moduleFor(newType).fromConfig(
                                        currentConfig,
                                      ),
                                    ),
                                  );
                                  setConfigState(nextConfigState);
                                  // Drop the passthrough: the keys the PREVIOUS
                                  // type did not model mean nothing to the new
                                  // one, and the new checker would reject them.
                                  setPassthroughSource({ type: newType, config: {} });
                                  setType(newType);
                                  // The period default is config-DEPENDENT for
                                  // types whose config content raises the floor
                                  // (rdp with credentials = 15m): reseed first,
                                  // then ask the module for its hint.
                                  setPeriod(getDefaultPeriodHMS(newType, nextConfigState));
                                  if (mode === "create" && DISCOVERY_ON_BY_DEFAULT.has(newType)) {
                                    setDiscoverySettings((prev) => ({ ...prev, enabled: true }));
                                  }
                                  onTypeChange?.(newType);
                                  setTypeSearchOpen(false);
                                  setTypeSearch("");
                                }}
                              >
                                <Check className={cn("mt-0.5 h-4 w-4 shrink-0", type === ct.value ? "opacity-100" : "opacity-0")} />
                                <CheckTypeIcon type={ct.value} className="mt-0.5" />
                                <div>
                                  <div className="font-medium flex items-center gap-1.5">
                                    {ct.label}
                                    {ct.synthetic && (
                                      <Badge variant="secondary" className="text-[10px] px-1 py-0 font-normal">{t("form.syntheticBadge")}</Badge>
                                    )}
                                  </div>
                                  <div className="text-xs text-muted-foreground">{ct.description}</div>
                                </div>
                              </button>
                            ))
                          )}
                        </div>
                      </PopoverContent>
                    </Popover>
                    <Popover
                      open={samplePickerOpen}
                      onOpenChange={(open) => {
                        setSamplePickerOpen(open);
                        if (open) {
                          void fetchSamples();
                        }
                      }}
                    >
                      <PopoverTrigger asChild>
                        <Button
                          type="button"
                          variant="secondary"
                          data-testid="check-load-template-button"
                          disabled={!type}
                        >
                          {t("loadSample", "Load sample…")}
                        </Button>
                      </PopoverTrigger>
                      <PopoverContent className="w-[320px] p-1" align="end">
                        {isFetchingSamples ? (
                          <div className="flex items-center justify-center py-4">
                            <Loader2 className="h-4 w-4 animate-spin" />
                          </div>
                        ) : !fetchedSamples || fetchedSamples.length === 0 ? (
                          <div className="px-3 py-2 text-sm text-muted-foreground">
                            {t("noSamples", "No samples for this type")}
                          </div>
                        ) : (
                          <div className="grid max-h-[280px] gap-0.5 overflow-y-auto">
                            {fetchedSamples.map((sample) => (
                              <button
                                key={sample.slug}
                                type="button"
                                className="rounded-md px-3 py-2 text-left text-sm transition-colors hover:bg-accent"
                                data-testid={`check-sample-${sample.slug}`}
                                onClick={() => {
                                  applySample(sample);
                                  setSamplePickerOpen(false);
                                }}
                              >
                                {sample.name}
                              </button>
                            ))}
                          </div>
                        )}
                      </PopoverContent>
                    </Popover>
                  </div>
                )}
              </div>

              {/* Protocol-specific config (URL/host/port/…) */}
              <ActiveFields
                state={configState}
                onChange={handleConfigChange}
                errors={fieldErrors}
              />

              {/* Discovery from a check (spec 2026-12-19-04), after the
                  target fields it lists from. */}
              {supportsDiscovery && (
                <DiscoverySection
                  checkType={type}
                  value={discoverySettings}
                  onChange={setDiscoverySettings}
                  canEdit={canEditDiscovery}
                  selectedRegions={selectedRegions}
                  autoPlacement={isAutoPlacement}
                  availableRegions={availableRegions}
                  supportsAutoCreate={supportsAutoCreate}
                  host={typeof serialized.config.host === "string" ? serialized.config.host : undefined}
                  error={getFieldError(fieldErrors, "discovery")}
                />
              )}

              {/* A linked check's config and interval come from its template
                  (spec 2026-12-17-31): an edit is kept on the next update
                  only where the template did not change the same field. */}
              {isEdit && initialData?.templateSource?.kind === "linked" && (
                <p className="text-xs text-muted-foreground" data-testid="check-form-template-owned-note">
                  {t("templates.ownedFieldsNote", { ref: initialData.templateSource.ref })}
                </p>
              )}

              <div className="space-y-2">
                <Label htmlFor="name">{mode === "create" ? t("form.nameOptional") : t("form.name")}</Label>
                <Input id="name" type="text" placeholder={t("form.namePlaceholder")} value={name} onChange={(e) => setName(e.target.value)} data-testid="check-name-input" />
                {mode === "create" && (<p className="text-xs text-muted-foreground">{t("form.nameAutoGeneratedHint")}</p>)}
                {showSlugFromNameOffer && (
                  <Button
                    type="button"
                    variant="link"
                    size="sm"
                    className="h-auto p-0 text-xs"
                    onClick={() => setSlug(derivedSlug)}
                    data-testid="check-slug-from-name-offer"
                  >
                    {t("form.updateSlugToDerived", { slug: derivedSlug })}
                  </Button>
                )}
              </div>

              <div className="space-y-2">
                <Label htmlFor="description">{t("form.descriptionOptional")}</Label>
                <Textarea
                  id="description"
                  rows={3}
                  placeholder={t("form.checkDescriptionPlaceholder")}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  data-testid="check-description-input"
                />
              </div>
            </CardContent>
          </Card>

          {/* 2. Scheduling — always visible */}
          <Card>
            <CardHeader>
              <h2 className="text-base font-semibold leading-none tracking-tight">
                {t("form.scheduling")}
              </h2>
              <CardDescription>{t("form.schedulingDescription")}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="space-y-2">
                <Label htmlFor="period">
                  {isPassiveCheckType(type) && type !== "private-location"
                    ? t("form.expectedInterval")
                    : t("form.checkInterval")}
                </Label>
                {isPassiveCheckType(type) ? (
                  <div className="flex gap-2">
                    <Input id="period" type="number" min={1} value={periodValue}
                      onChange={(e) => setPeriodValue(parseInt(e.target.value, 10) || 1)}
                      className="w-24" data-testid="check-period-input" />
                    <Select value={periodUnit} onValueChange={(v) => setPeriodUnit(v as PeriodUnit)}>
                      <SelectTrigger data-testid="check-period-unit-select" aria-label={t("scheduling.periodUnitLabel")} className="flex-1"><SelectValue /></SelectTrigger>
                      <SelectContent>
                        {periodUnits.map((u) => (<SelectItem key={u.value} value={u.value}>{t(`form.unit${u.label}`)}</SelectItem>))}
                      </SelectContent>
                    </Select>
                  </div>
                ) : (
                  <Select value={period} onValueChange={setPeriod}>
                    <SelectTrigger id="period" data-testid="check-period-select"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      {intervalOptions.map((opt) => (
                        <SelectItem key={opt.value} value={opt.value} data-testid={`check-period-option-${opt.value}`}>{opt.label}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
                {/* Advisory only (spec 2026-08-26-05): this schedule would put
                    the organization over its per-minute execution cap, so some
                    executions would be skipped. Never blocks submit — an
                    over-limit org has to be able to edit its way back under the
                    cap, and blocking would take that away. */}
                {rateWarning && (
                  <Alert
                    variant="warning"
                    className="mt-2"
                    data-testid="check-rate-limit-warning"
                  >
                    <AlertTriangle />
                    <AlertDescription className="space-y-2">
                      <span>{rateWarning.message}</span>
                      <Button asChild variant="outline" size="sm">
                        <Link
                          to="/orgs/$org/checks/scheduling"
                          params={{ org }}
                          data-testid="check-rate-limit-warning-link"
                        >
                          {t("form.reviewScheduling", {
                            defaultValue: "Review check scheduling",
                          })}
                        </Link>
                      </Button>
                    </AlertDescription>
                  </Alert>
                )}
                {listenPeriodWarning && (
                  <Alert
                    variant="warning"
                    className="mt-2"
                    data-testid="check-listen-period-warning"
                  >
                    <AlertTriangle />
                    <AlertDescription>{listenPeriodWarning.message}</AlertDescription>
                  </Alert>
                )}
                {type === "heartbeat" && (
                  <p className="text-xs text-muted-foreground">{t("form.heartbeatIntervalHint")}</p>
                )}
                {type === "mqtt-listen" && (
                  <p className="text-xs text-muted-foreground">{t("form.mqttListenIntervalHint")}</p>
                )}
                {type === "email" && (
                  <p className="text-xs text-muted-foreground">{t("form.emailIntervalHint")}</p>
                )}
                {type === "private-location" && (
                  <p className="text-xs text-muted-foreground">{t("form.privateLocationIntervalHint")}</p>
                )}
              </div>

              {/* Outside the regions picker: a single-region install hides the
                  picker, and that is exactly where Chrome is most often missing. */}
            {browserWarning && (
              <Alert
                variant="warning"
                className="mt-2"
                data-testid="check-browser-warning"
              >
                <AlertTriangle />
                <AlertDescription className="space-y-2">
                  <span className="block">
                    {t("form.browserWarning", {
                      defaultValue:
                        "Browser checks need headless Chrome. Use the -chrome image or start the compose browser profile.",
                    })}
                  </span>
                  <span className="block text-xs">{browserWarning.message}</span>
                  <a
                    href="https://docs.solidping.io/features/check-types#browser"
                    target="_blank"
                    rel="noreferrer"
                    className="underline"
                    data-testid="check-browser-warning-link"
                  >
                    {t("form.browserWarningLink", {
                      defaultValue: "How to enable browser checks",
                    })}
                  </a>
                </AlertDescription>
              </Alert>
            )}
            {icmpWarning && (
              <Alert
                variant="warning"
                className="mt-2"
                data-testid="check-icmp-warning"
              >
                <AlertTriangle />
                <AlertDescription className="space-y-2">
                  <span className="block">
                    {t("form.icmpWarning", {
                      defaultValue:
                        "ICMP checks need the `icmp` capability: the workers of these regions cannot open an ICMP socket. Set net.ipv4.ping_group_range=\"0 2147483647\" in the container. NET_RAW alone does not help, as the image runs as a non-root user.",
                    })}
                  </span>
                  <span className="block text-xs">{icmpWarning.message}</span>
                  <a
                    href="https://docs.solidping.io/features/check-types#icmp"
                    target="_blank"
                    rel="noreferrer"
                    className="underline"
                    data-testid="check-icmp-warning-link"
                  >
                    {t("form.icmpWarningLink", {
                      defaultValue: "How to enable ICMP checks",
                    })}
                  </a>
                </AlertDescription>
              </Alert>
            )}
              {showRegions && (
                <div className="space-y-2" data-testid="check-regions-picker" data-placement={placement}>
                  <Label>{t("form.regions")}</Label>
                  {isAutoPlacement ? (
                    <AutoPlacementSummary
                      count={autoRegionCount}
                      maxCount={maxAutoRegionCount}
                      onCountChange={setRegionCount}
                      onChoose={() => {
                        // Seed the pinned picker with where the check runs (edit)
                        // or the org's defaults (create), unless something is
                        // already picked. The region list can arrive after the
                        // first render, so the initial state may still be empty.
                        if (selectedRegions.length === 0) {
                          setSelectedRegions(
                            (initialData?.regions?.length ? initialData.regions : defaultRegions) ?? [],
                          );
                        }
                        setPlacement("pinned");
                      }}
                      currentRegions={
                        mode === "edit" && initialData?.placement === "auto"
                          ? (initialData.regions ?? []).map((slug) => regionDisplayLabel(availableRegions, slug))
                          : []
                      }
                      reducedWarning={getFieldError(fieldWarnings, "regionCount")}
                    />
                  ) : (
                    <>
                      <div className="grid grid-cols-2 gap-2">
                        {orderedRegions.map((region) => {
                          const ipv6 = ipv6Capability(region.capabilities);
                          const browser = browserCapability(region.capabilities);
                          const icmp = region.capabilities?.icmp ?? "unknown";
                          // De-emphasise only when the check is pinned to ipv6 and
                          // the region does not advertise it. Never disabled, never
                          // hidden — the advertised value is a hint, not a gate.
                          const deemphasised = pinnedIpv6 && ipv6 !== "yes";
                          // A crawl runs on a private location's agents as a
                          // worker task (spec 2026-10-22-03). Agents that
                          // report no crawl capability are too old to run
                          // it: the region is disabled with an upgrade hint.
                          // "unknown" (no live agent yet) stays selectable.
                          const crawlUnsupported =
                            type === "crawl" && !!region.private && region.capabilities?.crawl === "no";
                          // Customer-run agents drift from the server's version:
                          // one that predates this check type would fail its jobs.
                          // Only a definite "no" speaks up; saving stays allowed.
                          const typeUnsupported =
                            !!region.private &&
                            region.capabilities?.[`check-type-${type.replace(/_/g, "-")}`] === "no";
                          const selected = selectedRegions.includes(region.slug);
                          // A `required` org with a secret typed: a shared
                          // region would make the check unsealable.
                          const sealingLocked = sharedRegionsLocked && !selected && !region.slug.startsWith("@");
                          const regionDisabled = (crawlUnsupported || sealingLocked) && !selected;

                          return (
                            <label
                              key={region.slug}
                              className={cn(
                                "flex flex-wrap items-center gap-2 rounded-md border p-2 cursor-pointer hover:bg-muted/50",
                                (deemphasised || crawlUnsupported || sealingLocked) && "opacity-60",
                                regionDisabled && "cursor-not-allowed"
                              )}
                              title={sealingLocked ? t("checks:sealing.sharedRegionDisabled") : undefined}
                              data-testid={`region-option-${region.slug}`}
                              data-ipv6={ipv6}
                              data-browser={browser}
                              data-icmp={icmp}
                              data-crawl={region.capabilities?.crawl ?? "unknown"}
                            >
                              <Checkbox
                                checked={selected}
                                disabled={regionDisabled}
                                onCheckedChange={() => toggleRegion(region.slug)}
                                data-testid={`region-checkbox-${region.slug}`}
                              />
                              <span className="text-sm" data-testid={`region-name-${region.slug}`}>
                                {region.emoji} {regionName(region)}
                              </span>
                              {/* The badges explain the region; a click on one must not
                                  reach the <label> and toggle the region. */}
                              <span
                                className="ml-auto flex items-center gap-1"
                                onClick={(event) => event.preventDefault()}
                                data-testid={`region-badges-${region.slug}`}
                              >
                                {region.private && (
                                  <Badge variant="secondary" className="text-[10px]" title={t("form.privateRegionTitle")}>
                                    {t("form.privateRegionBadge")}
                                  </Badge>
                                )}
                                {isRegionOffline(region) && (
                                  <Badge
                                    variant="destructive"
                                    className="text-[10px]"
                                    data-testid={`region-offline-${region.slug}`}
                                  >
                                    {t("regionOutage.offlineBadge")}
                                  </Badge>
                                )}
                                {/* Spec 2026-10-28-06: only a definite "no" speaks up,
                                    and only for an ICMP check. Never disables. */}
                                {type === "icmp" && icmp === "no" && (
                                  <Badge
                                    variant="outline"
                                    className="text-[10px]"
                                    title={t("form.icmpNoPingTitle")}
                                    data-testid={`region-icmp-no-${region.slug}`}
                                  >
                                    {t("form.icmpNoPingBadge")}
                                  </Badge>
                                )}
                                {/* Icon-only so it stays quiet next to the IPv6
                                    text badge — a second text badge would crowd
                                    the picker. Always meaningful for a browser
                                    check; for other types it only speaks up when
                                    it has a definite yes/no, staying silent on
                                    "unknown". */}
                                <BrowserCapabilityIcon
                                  capability={browser}
                                  hideUnknown={type !== "browser"}
                                  data-testid={`region-browser-${region.slug}`}
                                />
                                {/* "yes" is always marked; "no" is always shown so
                                    its absence can never be misread. "unknown" gets
                                    a neutral badge only while ipv6 is pinned, where
                                    the distinction actually matters. */}
                                <Ipv6CapabilityBadge
                                  capability={ipv6}
                                  hideUnknown={!pinnedIpv6}
                                  className="text-[10px]"
                                  data-testid={`region-ipv6-${region.slug}`}
                                />
                              </span>
                              {typeUnsupported && (
                                <span
                                  className="w-full text-xs text-muted-foreground"
                                  data-testid={`region-check-type-unsupported-${region.slug}`}
                                >
                                  {t("form.checkTypeAgentUpgradeHint", { type })}
                                </span>
                              )}
                              {crawlUnsupported && (
                                <span
                                  className="w-full text-xs text-muted-foreground"
                                  data-testid={`region-crawl-unsupported-${region.slug}`}
                                >
                                  {t("form.crawlAgentUpgradeHint")}
                                </span>
                              )}
                            </label>
                          );
                        })}
                      </div>
                      <p className="text-xs text-muted-foreground">{t("form.selectRegionsHint")}</p>
                      {eligibleAutoRegions.length > 0 && (
                        <p className="text-xs text-muted-foreground">
                          {t("form.placement.pinnedHint")}{" "}
                          <Button
                            type="button"
                            variant="link"
                            size="sm"
                            className="h-auto p-0 text-xs"
                            onClick={() => setPlacement("auto")}
                            data-testid="check-placement-use-auto"
                          >
                            {t("form.placement.useAuto")}
                          </Button>
                        </p>
                      )}
                    </>
                  )}
                  {/* Warn before someone pins a check to a region the
                      server holds as offline (spec 2026-09-25-03). Advisory:
                      the region may be back by the time the check is saved. */}
                  {selectedOfflineRegions.length > 0 && (
                    <Alert variant="warning" className="mt-2" data-testid="check-regions-offline-warning">
                      <WifiOff />
                      <AlertDescription>
                        {t("regionOutage.formWarning", {
                          regions: offlineRegionNames(selectedOfflineRegions),
                        })}
                      </AlertDescription>
                    </Alert>
                  )}
                  {/* Advisory only (spec 2026-08-19-03): a browser check whose
                      selected regions report no headless Chrome. Never blocks
                      submit — the advertised value lags by a heartbeat, and
                      "unknown" never warns at all. */}
                  {regionsWarning && (
                    <Alert
                      variant="warning"
                      className="mt-2"
                      data-testid="check-regions-warning"
                    >
                      <AlertTriangle />
                      <AlertDescription>{regionsWarning}</AlertDescription>
                    </Alert>
                  )}
                  {pinnedIpv6 && (
                    <p className="text-xs text-muted-foreground" data-testid="regions-ipv6-hint">
                      {t("form.regionsIpv6Hint", {
                        defaultValue:
                          "This check is pinned to IPv6. Regions whose live workers report IPv6 egress are listed first — the others stay selectable, and a region marked “IPv6 unknown” has simply not reported yet.",
                      })}
                    </p>
                  )}
                  {activeRegionCount > 1 && regionPeriodSeconds > 0 && (
                    <p className="text-xs text-muted-foreground" data-testid="regions-period-hint">
                      {hasRegionSpreadInput && !regionSpreadError
                        ? t("form.regionsHintSpread", {
                            period: formatDuration(regionPeriodSeconds),
                            spread: formatDuration(regionSpreadSeconds ?? 0),
                            defaultValue:
                              "Each selected region runs the check every {{period}}, staggered {{spread}} apart.",
                          })
                        : t("form.regionsHint", {
                            period: formatDuration(regionPeriodSeconds),
                            defaultValue: "Each selected region runs the check every {{period}}.",
                          })}
                    </p>
                  )}

                  {/* Advanced/secondary override — only relevant once there is
                      more than one region to stagger. Default path (nothing
                      typed) stays zero-config: the backend already spreads
                      regions evenly across the period. */}
                  {hasMultiRegionSpread && (
                    <div className="space-y-1.5 rounded-md border border-dashed p-3">
                      <Label htmlFor="regionSpread" className="text-sm">
                        {t("form.regionSpread", { defaultValue: "Region Spread" })}
                      </Label>
                      <div className="flex flex-wrap gap-2">
                        <Input
                          id="regionSpread"
                          type="number"
                          min={0}
                          step={1}
                          placeholder={String(autoRegionSpreadSeconds)}
                          value={regionSpreadValue}
                          onChange={(e) => setRegionSpreadValue(e.target.value)}
                          className={cn("w-24", regionSpreadError && "border-destructive")}
                          aria-invalid={regionSpreadError ? true : undefined}
                          aria-describedby={
                            regionSpreadError ? "region-spread-error" : "region-spread-help"
                          }
                          data-testid="check-region-spread-input"
                        />
                        <Select
                          value={regionSpreadUnit}
                          onValueChange={(v) => setRegionSpreadUnit(v as RegionSpreadUnit)}
                        >
                          <SelectTrigger
                            data-testid="check-region-spread-unit-select"
                            aria-label={t("form.regionSpreadUnit")}
                            className="min-w-[8rem] flex-1"
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {regionSpreadUnits.map((u) => (
                              <SelectItem key={u.value} value={u.value}>{t(`form.unit${u.label}`)}</SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      {regionSpreadError ? (
                        <p id="region-spread-error" className="text-xs text-destructive" data-testid="region-spread-error">
                          {regionSpreadError}
                        </p>
                      ) : (
                        <p id="region-spread-help" className="text-xs text-muted-foreground" data-testid="region-spread-help">
                          {hasRegionSpreadInput
                            ? t("form.regionSpreadHelp", {
                                defaultValue:
                                  "Overrides how far apart regions are staggered. Leave empty to keep automatic spreading.",
                              })
                            : t("form.regionSpreadAutomatic", {
                                spread: formatDuration(autoRegionSpreadSeconds),
                                count: activeRegionCount,
                                defaultValue: "Automatic: {{spread}} (period / {{count}} regions)",
                              })}
                        </p>
                      )}
                    </div>
                  )}
                  {/* A region change can be rejected because of an SSH tunnel
                      dependency (the tunnel's SSH check must cover every private
                      region this check runs in). The server reports it on the
                      tunnel field; surface it here too so a region edit that
                      triggered it shows the reason next to the regions. */}
                  {supportsTunnel &&
                    tunnelCheckUid !== "" &&
                    getFieldError(fieldErrors, "tunnelCheckUid") && (
                      <p
                        id="region-tunnel-error"
                        className="text-xs text-destructive"
                        data-testid="region-tunnel-error"
                      >
                        {getFieldError(fieldErrors, "tunnelCheckUid")}
                      </p>
                    )}
                </div>
              )}
            </CardContent>
          </Card>

          {/* 3. Notifications — always visible */}
          <Card>
            <CardHeader>
              <h2 className="text-base font-semibold leading-none tracking-tight">
                {t("form.notifications")}
              </h2>
              <CardDescription>{t("form.notificationsDescription")}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              {/* A demo session cannot bind notification channels: PUT
                  .../channels is outside the demo allowlist by design (spec
                  2026-09-06-02 §2 — binding a visitor's check to the org's
                  real sinks is the spam vector the allowlist exists to close).
                  Offering the picker anyway only produced a refusal toast, and
                  on the EDIT page it took the whole save down with it. Same
                  politeness principle as lib/demo.ts: don't show a control
                  whose only outcome is "no". The escalation select below stays
                  — every branch of it feeds the PATCH body, which IS
                  allowlisted, EXCEPT its "No escalation (silent)" shortcut,
                  which POSTs a zero-step policy when the org owns none. That
                  one branch is withheld via canCreatePolicy; see
                  canOfferSilentEscalationShortcut in lib/demo.ts. */}
              {user?.isDemo ? (
                <DemoReadOnlyNote testId="check-notifications-demo-note" />
              ) : (
                <NotifyViaSection
                  org={org}
                  connections={connections}
                  selected={connectionUids ?? []}
                  onToggle={toggleConnection}
                />
              )}
              <EscalationSelect
                org={org}
                value={escalationPolicyUid}
                onChange={setEscalationPolicyUid}
                checkGroupUid={checkGroupUid}
                checkGroups={checkGroups}
                canCreatePolicy={!user?.isDemo}
              />
            </CardContent>
          </Card>

          {/* 4. Collapsible sections — collapsed unless customized */}
          {authSection && AuthFields && (
            <CollapsibleSection
              id="authentication"
              data-testid="section-authentication-trigger"
              title={t("form.authenticationAndSecrets")}
              summary={authSummary.text}
              customized={authSummary.customized}
              defaultOpen={sectionOpen("authentication", authSummary.customized)}
            >
              {hasSecretFields && (
                <SecretEncryptionPanel
                  mode={secretMode}
                  onModeChange={(next) => {
                    setSecretModeChoice(next);
                    setSecretModeSwitched(false);
                    // Changing mode opens every secret input, to be typed again.
                    if (next !== secretMode) setSecretsReplacing(true);
                  }}
                  required={sealingRequired}
                  blocker={sealingBlocker}
                  recipients={sealingInfo?.recipients ?? []}
                  regions={sealingRegions}
                  storedSealed={storedSealed}
                  switchedNotice={secretModeSwitched}
                  replacing={secretsReplacing}
                  onReplace={() => setSecretsReplacing(true)}
                />
              )}
              {secretLock && (
                <p className="text-xs text-muted-foreground" data-testid="secret-inputs-locked">
                  {secretLock}
                </p>
              )}
              {sealedTargetChanged && (
                <p className="text-xs text-amber-600 dark:text-amber-400" data-testid="sealed-target-changed">
                  {t("checks:sealing.targetChanged")}
                </p>
              )}
              <AuthFields
                state={configState}
                onChange={handleConfigChange}
                errors={fieldErrors}
              />
            </CollapsibleSection>
          )}

          <CollapsibleSection
            id="organization"
            data-testid="section-organization-trigger"
            title={t("form.organization")}
            summary={orgSummary}
            customized={orgCustomized}
            defaultOpen={sectionOpen("organization", orgCustomized)}
            expandSignal={slugError || slugTakenError ? submitAttempts : 0}
          >

              <div className="space-y-2">
                <Label htmlFor="slug">{mode === "create" ? t("form.slugOptional") : t("form.slug")}</Label>
                <Input id="slug" type="text" placeholder="my-check" value={slug} onChange={(e) => setSlug(e.target.value)} data-testid="check-slug-input" className={slugError || slugTakenError ? "border-destructive" : ""} aria-invalid={slugError || slugTakenError ? true : undefined} aria-describedby={slugError ? "check-slug-error" : slugTakenError ? "check-slug-taken-error" : "check-slug-hint"} />
                {slugError ? (
                  <p id="check-slug-error" className="text-xs text-destructive">{slugError}</p>
                ) : slugTakenError ? (
                  // Live collision (spec 2026-08-26-05). Advisory by nature —
                  // the slug can be claimed between this answer and the save,
                  // which is why creation still answers 409 — but seeing it
                  // while typing beats seeing it after a failed submit.
                  <p
                    id="check-slug-taken-error"
                    className="text-xs text-destructive"
                    data-testid="check-slug-taken-error"
                  >
                    {slugTakenError.message}
                  </p>
                ) : (
                  <p id="check-slug-hint" className="text-xs text-muted-foreground">{t("form.slugHint")}</p>
                )}
              </div>

              <div className="space-y-2">
                <Label>{t("form.labels")}</Label>
                <LabelInput
                  org={org}
                  value={labels}
                  onChange={(next) => {
                    setLabels(next);
                    setLabelsDirty(true);
                  }}
                />
                <p className="text-xs text-muted-foreground">{t("form.labelsHint")}</p>
                {Object.keys(reservedLabels).length > 0 && (
                  <div className="flex flex-wrap gap-1" data-testid="check-reserved-labels">
                    {Object.entries(reservedLabels).map(([key, value]) => (
                      <Badge key={key} variant="secondary" className="max-w-full truncate font-mono text-xs" title={t("templates.reservedLabel")}>
                        {key}: {value}
                      </Badge>
                    ))}
                  </div>
                )}
              </div>

              <div className="space-y-2" data-testid="check-group-field" data-group-uid={checkGroupUid}>
                <Label htmlFor="group">{t("form.groupOptional")}</Label>
                <div className="flex items-center gap-2">
                  <Select value={checkGroupUid || "none"} onValueChange={(v) => {
                      // Radix answers "" when the controlled value names an item
                      // it has not registered yet — which is exactly the frame
                      // after a group is created inline and selected in the same
                      // commit. Every real item here carries a non-empty value
                      // ("none" clears), so "" is only ever that reset signal and
                      // must not be written back over the fresh selection.
                      if (v === "") return;
                      setCheckGroupUid(v === "none" ? "" : v);
                    }}>
                    <SelectTrigger id="group" className="flex-1" data-testid="check-group-select"><SelectValue placeholder={t("form.noGroup")} /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="none">{t("form.noGroup")}</SelectItem>
                      <CheckGroupSelectItems groups={availableGroups} testIdPrefix="check-group-option-" />
                    </SelectContent>
                  </Select>
                  {/* Creating a group is a write the demo allowlist refuses, so
                      a demo session gets the field without the dead button. */}
                  {!user?.isDemo && (
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => setShowNewGroup(true)}
                      data-testid="check-form-new-group-button"
                    >
                      <FolderPlus className="h-4 w-4 sm:mr-2" />
                      <span className="hidden sm:inline">{t("newGroup")}</span>
                    </Button>
                  )}
                </div>
                {hasNoGroups && (
                  <p
                    className="text-xs text-muted-foreground"
                    data-testid="check-group-empty-hint"
                  >
                    {t("form.groupEmptyHint")}
                  </p>
                )}
              </div>

              <NewCheckGroupDialog
                org={org}
                open={showNewGroup}
                onOpenChange={setShowNewGroup}
                onCreated={(group) => {
                  setInlineGroups((prev) => [...prev, group]);
                  setCheckGroupUid(group.uid);
                }}
              />
          </CollapsibleSection>

          <CollapsibleSection
            id="dependencies"
            data-testid="section-dependencies-trigger"
            title={t("form.dependencies")}
            summary={depsSummary}
            customized={depCount > 0}
            defaultOpen={sectionOpen("dependencies", depCount > 0)}
          >
            {/* Dependency edges are POST/PATCH/DELETE .../dependencies —
                also outside the demo allowlist, so the picker could only ever
                end in a refusal. (Allowlisting edges BETWEEN two visitor-owned
                checks would be a reasonable ownership-bounded extension later;
                it is not needed to fix the save.) */}
            {user?.isDemo ? (
              <DemoReadOnlyNote testId="check-dependencies-demo-note" />
            ) : (
              <DependsOnFormSection
                org={org}
                checkUid={mode === "edit" ? initialData?.uid : undefined}
                parents={dependsOnParents ?? []}
                onAdd={addParent}
                onRemove={removeParent}
                onChange={updateParent}
              />
            )}
          </CollapsibleSection>

          <CollapsibleSection
            id="incident-tracking"
            data-testid="section-incident-tracking-trigger"
            title={t("form.incidentTracking")}
            summary={incidentSummary}
            customized={incidentCustomized}
            defaultOpen={sectionOpen("incident-tracking", incidentCustomized)}
            expandSignal={failQuorumCountError ? submitAttempts : 0}
          >
            <div className="flex justify-end -mb-2">
              <DocsLink
                href="https://docs.solidping.io/features/incidents#thresholds"
                testId="incident-tracking-docs-link"
              />
            </div>
            <div className="grid grid-cols-2 gap-4">
              <div className="space-y-1">
                <Label htmlFor="confirmationPeriodSeconds" className="text-sm">{t("form.confirmationPeriod")}</Label>
                <Input id="confirmationPeriodSeconds" data-testid="confirmation-period-input" type="number" min={0} max={2592000} placeholder={t("form.defaultPlaceholder", { value: 120 })} value={confirmationPeriodSeconds} onChange={(e) => setConfirmationPeriodSeconds(e.target.value)} />
                <p className="text-xs text-muted-foreground">{t("form.confirmationPeriodHelp")}</p>
                {confirmationPeriodSeconds.trim() !== "" && (
                  <p className="text-xs text-muted-foreground break-words" data-testid="confirmation-period-estimate">
                    {describePeriod(
                      parseInt(confirmationPeriodSeconds, 10) || 0,
                      estimateIntervalSeconds,
                      "confirmation",
                      t,
                    )}
                  </p>
                )}
              </div>
              <div className="space-y-1">
                <Label htmlFor="recoveryPeriodSeconds" className="text-sm">{t("form.recoveryPeriod")}</Label>
                <Input id="recoveryPeriodSeconds" data-testid="recovery-period-input" type="number" min={0} max={2592000} placeholder={t("form.defaultPlaceholder", { value: 120 })} value={recoveryPeriodSeconds} onChange={(e) => setRecoveryPeriodSeconds(e.target.value)} />
                <p className="text-xs text-muted-foreground">{t("form.recoveryPeriodHelp")}</p>
                {recoveryPeriodSeconds.trim() !== "" && (
                  <p className="text-xs text-muted-foreground break-words" data-testid="recovery-period-estimate">
                    {describePeriod(
                      parseInt(recoveryPeriodSeconds, 10) || 0,
                      estimateIntervalSeconds,
                      "recovery",
                      t,
                    )}
                  </p>
                )}
              </div>
            </div>
            {showFailQuorum && (
              <div className="mt-4 space-y-1" data-testid="check-fail-quorum-section">
                <Label htmlFor="check-fail-quorum" className="text-sm">
                  {t("form.failQuorum")}
                </Label>
                <div className="flex flex-col gap-2 sm:flex-row">
                  <Select
                    value={failQuorumModeValue}
                    onValueChange={(value) => setFailQuorumModeValue(value as FailQuorumMode)}
                  >
                    <SelectTrigger
                      id="check-fail-quorum"
                      className="sm:w-80"
                      data-testid="check-fail-quorum-select"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="default">{t("form.failQuorumDefault")}</SelectItem>
                      <SelectItem value="all">{t("form.failQuorumAll")}</SelectItem>
                      <SelectItem value="majority">{t("form.failQuorumMajority")}</SelectItem>
                      <SelectItem value="count">{t("form.failQuorumCount")}</SelectItem>
                    </SelectContent>
                  </Select>
                  {failQuorumModeValue === "count" && (
                    <Input
                      type="number"
                      min={FAIL_QUORUM_MIN}
                      max={FAIL_QUORUM_MAX}
                      step={1}
                      className="sm:w-28"
                      aria-label={t("form.failQuorumCountLabel")}
                      aria-invalid={failQuorumCountError ? true : undefined}
                      aria-describedby={
                        failQuorumCountError
                          ? "check-fail-quorum-error"
                          : "check-fail-quorum-resolved"
                      }
                      data-testid="check-fail-quorum-count"
                      value={failQuorumCount}
                      onChange={(e) => setFailQuorumCount(e.target.value)}
                    />
                  )}
                </div>
                {failQuorumCountError ? (
                  <p id="check-fail-quorum-error" className="text-xs text-destructive" data-testid="check-fail-quorum-error">
                    {t("form.failQuorumCountError")}
                  </p>
                ) : (
                  <p id="check-fail-quorum-resolved" className="text-xs text-muted-foreground" data-testid="check-fail-quorum-resolved">
                    {resolvedFailQuorum >= activeRegionCount
                      ? t("form.failQuorumResolvedAll", { count: activeRegionCount })
                      : t("form.failQuorumResolved", { quorum: resolvedFailQuorum, count: activeRegionCount })}
                  </p>
                )}
                <p className="text-xs text-muted-foreground">{t("form.failQuorumHelp")}</p>
              </div>
            )}
            <div className="mt-4 space-y-1" data-testid="check-reminder-section">
              <Label htmlFor="check-reminder-interval" className="text-sm">
                {t("form.reminderInterval")}
              </Label>
              <Select
                value={reminderInterval}
                onValueChange={(value) => {
                  // Same Radix "" reset signal as the group select above.
                  if (value === "") return;
                  setReminderInterval(value);
                }}
              >
                <SelectTrigger
                  id="check-reminder-interval"
                  className="sm:w-80"
                  data-testid="reminder-interval-select"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={REMINDER_INHERIT} data-testid="reminder-interval-option-inherit">
                    {orgReminderLabel
                      ? t("form.reminderIntervalInheritValue", { value: orgReminderLabel })
                      : t("form.reminderIntervalInherit")}
                  </SelectItem>
                  {reminderOptions(reminderRequestValue(reminderInterval)).map((seconds) => (
                    <SelectItem
                      key={seconds}
                      value={String(seconds)}
                      data-testid={`reminder-interval-option-${seconds}`}
                    >
                      {reminderDurationLabel(seconds) ?? t("form.reminderIntervalOff")}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">{t("form.reminderIntervalHelp")}</p>
            </div>
          </CollapsibleSection>

          {/* Degraded detection (spec 2026-09-22-03). A section of its own rather
              than more fields under "incident tracking": this is a SECOND,
              statistical detector beside the confirmation period, not a tuning
              knob on it — it fires on checks that never confirm an outage at
              all. */}
          <CollapsibleSection
            id="degraded"
            data-testid="section-degraded-trigger"
            title={t("form.degraded.title")}
            summary={degradedSummary}
            customized={degradedCustomized}
            defaultOpen={sectionOpen("degraded", degradedCustomized)}
          >
            <div className="flex items-start justify-between gap-3">
              <p className="text-xs text-muted-foreground">
                {t("form.degraded.help")}
              </p>
              <DocsLink
                href="https://docs.solidping.io/features/incidents#degraded"
                className="shrink-0"
                testId="degraded-docs-link"
              />
            </div>
            <label
              htmlFor="degradedEnabled"
              className="flex items-center justify-between gap-4 py-1 text-sm font-medium"
            >
              <span>
                {t("form.degraded.enabled")}
                <span className="block text-xs font-normal text-muted-foreground">
                  {t("form.degraded.enabledHelp")}
                </span>
              </span>
              <Switch
                id="degradedEnabled"
                checked={degradedEnabled}
                onCheckedChange={setDegradedEnabled}
                data-testid="degraded-enabled-switch"
              />
            </label>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="degradedFailures" className="text-sm">
                  {t("form.degraded.failures")}
                </Label>
                <Input
                  id="degradedFailures"
                  data-testid="degraded-failures-input"
                  type="number"
                  min={0}
                  max={1000}
                  placeholder={t("form.defaultPlaceholder", { value: 5 })}
                  value={degradedFailures}
                  onChange={(e) => setDegradedFailures(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">
                  {t("form.degraded.failuresHelp")}
                </p>
              </div>
              <div className="space-y-1">
                <Label htmlFor="degradedFailuresWindow" className="text-sm">
                  {t("form.degraded.failuresWindow")}
                </Label>
                <Input
                  id="degradedFailuresWindow"
                  data-testid="degraded-failures-window-input"
                  type="number"
                  min={0}
                  max={1000}
                  placeholder={t("form.defaultPlaceholder", { value: 60 })}
                  value={degradedFailuresWindow}
                  onChange={(e) => setDegradedFailuresWindow(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">
                  {t("form.degraded.failuresWindowHelp")}
                </p>
              </div>
              <div className="space-y-1">
                <Label htmlFor="degradedSlow" className="text-sm">
                  {t("form.degraded.slow")}
                </Label>
                <Input
                  id="degradedSlow"
                  data-testid="degraded-slow-input"
                  type="number"
                  min={0}
                  max={1000}
                  placeholder={t("form.defaultPlaceholder", { value: 3 })}
                  value={degradedSlow}
                  onChange={(e) => setDegradedSlow(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">
                  {t("form.degraded.slowHelp")}
                </p>
              </div>
              <div className="space-y-1">
                <Label htmlFor="degradedSlowWindow" className="text-sm">
                  {t("form.degraded.slowWindow")}
                </Label>
                <Input
                  id="degradedSlowWindow"
                  data-testid="degraded-slow-window-input"
                  type="number"
                  min={0}
                  max={1000}
                  placeholder={t("form.defaultPlaceholder", { value: 6 })}
                  value={degradedSlowWindow}
                  onChange={(e) => setDegradedSlowWindow(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">
                  {t("form.degraded.slowWindowHelp")}
                </p>
              </div>
              <div className="space-y-1 sm:col-span-2">
                <Label htmlFor="slowThresholdMs" className="text-sm">
                  {t("form.degraded.slowThreshold")}
                </Label>
                <Input
                  id="slowThresholdMs"
                  data-testid="slow-threshold-input"
                  type="number"
                  min={0}
                  placeholder={t("form.defaultPlaceholder", { value: 0 })}
                  value={slowThresholdMs}
                  onChange={(e) => setSlowThresholdMs(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">
                  {t("form.degraded.slowThresholdHelp")}
                </p>
                {/* The suggestion, never an auto-fill: auto-baselining a latency
                    threshold is an explicit non-goal, so the operator commits to
                    the number by clicking. */}
                {slowThresholdSuggestionMs != null && (
                  <div
                    className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground"
                    data-testid="slow-threshold-suggestion"
                  >
                    <span>
                      {t("form.degraded.slowThresholdSuggestion", {
                        value: slowThresholdSuggestionMs,
                      })}
                    </span>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        setSlowThresholdMs(String(slowThresholdSuggestionMs))
                      }
                      data-testid="slow-threshold-suggestion-apply"
                    >
                      {t("form.degraded.slowThresholdSuggestionApply")}
                    </Button>
                  </div>
                )}
                {slowThresholdValue <= 0 && (
                  <p
                    className="text-xs text-muted-foreground"
                    data-testid="slow-threshold-off-notice"
                  >
                    {t("form.degraded.slowThresholdOff")}
                  </p>
                )}
              </div>
            </div>
          </CollapsibleSection>

          {/* Result inversion (issue #1732): one switch, all check types. It
              flips the meaning of the verdict — a succeeding probe reports
              down and a failing one up — so the section stays minimal. */}
          <CollapsibleSection
            id="inverted"
            data-testid="section-inverted-trigger"
            title={t("form.invertedSummary")}
            summary={invertedSummary}
            customized={invertedCustomized}
            defaultOpen={sectionOpen("inverted", invertedCustomized)}
          >
            <div className="flex items-start justify-between gap-3">
              <p className="text-xs text-muted-foreground">
                {t("form.invertedHelp")}
              </p>
              <DocsLink
                href="https://docs.solidping.io/features/check-types#inverted-result"
                className="shrink-0"
                testId="inverted-docs-link"
              />
            </div>
            <label
              htmlFor="inverted"
              className="flex items-center justify-between gap-4 py-1 text-sm font-medium"
            >
              <span>{t("form.inverted")}</span>
              <Switch
                id="inverted"
                checked={inverted}
                onCheckedChange={setInverted}
                data-testid="inverted-switch"
              />
            </label>
          </CollapsibleSection>

          <CollapsibleSection
            id="flapping"
            data-testid="section-flapping-trigger"
            title={t("form.flapping")}
            summary={flappingSummary}
            customized={flappingCustomized}
            defaultOpen={sectionOpen("flapping", flappingCustomized)}
          >
            <p className="text-xs text-muted-foreground">{t("form.flappingHelp")}</p>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="reopenCooldownMultiplier" className="text-sm">{t("form.reopenCooldown")}</Label>
                <Input id="reopenCooldownMultiplier" data-testid="reopen-cooldown-input" type="number" min={0} placeholder={t("form.defaultPlaceholder", { value: 5 })} value={reopenCooldownMultiplier} onChange={(e) => setReopenCooldownMultiplier(e.target.value)} />
                <p className="text-xs text-muted-foreground">{t("form.reopenCooldownHelp")}</p>
                <p className="text-xs text-muted-foreground break-words" data-testid="reopen-cooldown-estimate">
                  {describeReopenCooldown(reopenCooldownMultiplierValue, regionPeriodSeconds, t)}
                </p>
              </div>
              <div className="space-y-1">
                <Label htmlFor="flappingWindowSeconds" className="text-sm">{t("form.flappingWindow")}</Label>
                <Input id="flappingWindowSeconds" data-testid="flapping-window-input" type="number" min={0} placeholder={t("form.defaultPlaceholder", { value: 21600 })} value={flappingWindowSeconds} onChange={(e) => setFlappingWindowSeconds(e.target.value)} />
                <p className="text-xs text-muted-foreground">{t("form.flappingWindowHelp")}</p>
                {flappingWindowSeconds.trim() !== "" && (parseInt(flappingWindowSeconds, 10) || 0) > 0 && (
                  <p className="text-xs text-muted-foreground break-words" data-testid="flapping-window-estimate">
                    {t("form.periodEstimate", { duration: formatDuration(parseInt(flappingWindowSeconds, 10) || 0) })}
                  </p>
                )}
              </div>
              <div className="space-y-1">
                <Label htmlFor="flapBackoffFactor" className="text-sm">{t("form.flapBackoffFactor")}</Label>
                <Input id="flapBackoffFactor" data-testid="flap-backoff-input" type="number" min={1} placeholder={t("form.defaultPlaceholder", { value: 2 })} value={flapBackoffFactor} onChange={(e) => setFlapBackoffFactor(e.target.value)} />
                <p className="text-xs text-muted-foreground">{t("form.flapBackoffFactorHelp")}</p>
              </div>
              <div className="space-y-1">
                <Label htmlFor="maxRecoveryMultiplier" className="text-sm">{t("form.maxRecoveryMultiplier")}</Label>
                <Input id="maxRecoveryMultiplier" data-testid="max-recovery-multiplier-input" type="number" min={1} placeholder={t("form.defaultPlaceholder", { value: 8 })} value={maxRecoveryMultiplier} onChange={(e) => setMaxRecoveryMultiplier(e.target.value)} />
                <p className="text-xs text-muted-foreground">{t("form.maxRecoveryMultiplierHelp")}</p>
              </div>
            </div>
          </CollapsibleSection>

          {!isPassiveCheckType(type) && (
            <CollapsibleSection
              id="advanced"
              data-testid="section-advanced-trigger"
              title={t("form.advanced")}
              summary={advancedSummary}
              customized={advancedCustomized}
              defaultOpen={sectionOpen("advanced", advancedCustomized || !!timeoutError)}
              expandSignal={
                timeoutError ||
                getFieldError(fieldErrors, "tunnelCheckUid") ||
                getFieldError(fieldErrors, "ipVersion") ||
                // Fields rendered by the type's AdvancedTypeFields component.
                getFieldError(fieldErrors, "expectedFinalUrl") ||
                getFieldError(fieldErrors, "unix_socket") ||
                getFieldError(fieldErrors, "maxAge") ||
                getFieldError(fieldErrors, "maxPages") ||
                getFieldError(fieldErrors, "maxRunDuration")
                  ? submitAttempts
                  : 0
              }
            >
              <div className="space-y-2">
                <Label htmlFor="check-timeout">{t("form.timeout")}</Label>
                <Input
                  id="check-timeout"
                  type="number"
                  min={1}
                  max={30}
                  step={1}
                  placeholder={t("form.defaultPlaceholderSeconds", { value: 15 })}
                  value={timeoutSeconds}
                  onChange={(e) => setTimeoutSeconds(e.target.value)}
                  className={cn(getFieldError(fieldErrors, "timeout") && "border-destructive")}
                  aria-invalid={timeoutError ? true : undefined}
                  aria-describedby={
                    timeoutError ? "check-timeout-error" : "check-timeout-hint"
                  }
                  data-testid="check-timeout-input"
                />
                {getFieldError(fieldErrors, "timeout") ? (
                  <p id="check-timeout-error" className="text-xs text-destructive">{getFieldError(fieldErrors, "timeout")}</p>
                ) : (
                  <p id="check-timeout-hint" className="text-xs text-muted-foreground" data-testid="check-timeout-hint">
                    {t("form.timeoutHint")}
                  </p>
                )}
              </div>
              {supportsTunnel && (
                <div className="mt-4" data-testid="check-tunnel-section">
                  <TunnelSelect
                    org={org}
                    tunnelChecks={tunnelCandidates}
                    selectedRegions={selectedRegions}
                    value={tunnelCheckUid}
                    onChange={setTunnelCheckUid}
                    error={getFieldError(fieldErrors, "tunnelCheckUid")}
                    errorId="check-tunnel-error"
                  />
                  {getFieldError(fieldErrors, "tunnelCheckUid") && (
                    <p id="check-tunnel-error" className="text-xs text-destructive">
                      {getFieldError(fieldErrors, "tunnelCheckUid")}
                    </p>
                  )}
                </div>
              )}
              {supportsIpVersion && (
                <div className="mt-4" data-testid="check-ip-version-section">
                  <IPVersionSelect
                    value={ipVersion}
                    onChange={setIpVersion}
                    tunneled={supportsTunnel && tunnelCheckUid !== ""}
                    error={getFieldError(fieldErrors, "ipVersion")}
                    errorId="check-ip-version-error"
                  />
                  {getFieldError(fieldErrors, "ipVersion") && (
                    <p id="check-ip-version-error" className="text-xs text-destructive">
                      {getFieldError(fieldErrors, "ipVersion")}
                    </p>
                  )}
                  {/* Advisory only (spec 2026-08-15-11): the selected regions
                      currently report no IPv6 egress. It never blocks submit —
                      the advertised value lags, and the run-time probe is the
                      authority. */}
                  {getFieldError(fieldWarnings, "ipVersion") && (
                    <Alert
                      variant="warning"
                      className="mt-2"
                      data-testid="check-ip-version-warning"
                    >
                      <AlertTriangle />
                      <AlertDescription>
                        {getFieldError(fieldWarnings, "ipVersion")}
                      </AlertDescription>
                    </Alert>
                  )}
                </div>
              )}
              <div className="mt-4 space-y-2" data-testid="check-traceroute-section">
                <Label htmlFor="check-traceroute">
                  {t("form.tracerouteOnFailure")}
                </Label>
                <Select
                  value={tracerouteOnFailure}
                  onValueChange={setTracerouteOnFailure}
                >
                  <SelectTrigger
                    id="check-traceroute"
                    data-testid="check-traceroute-select"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="inherit">
                      {t("form.tracerouteInherit")}
                    </SelectItem>
                    <SelectItem value="on">{t("form.tracerouteOn")}</SelectItem>
                    <SelectItem value="off">
                      {t("form.tracerouteOff")}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <p className="text-xs text-muted-foreground">
                  {t("form.tracerouteOnFailureHelp")}
                </p>
              </div>
              {AdvancedTypeFields && (
                <div className="mt-4">
                  <AdvancedTypeFields
                    state={configState}
                    onChange={handleConfigChange}
                    errors={fieldErrors}
                  />
                </div>
              )}
            </CollapsibleSection>
          )}

          {/* Sticky footer — save without scrolling past the tuning knobs */}
          <div className="sticky bottom-(--safe-bottom) z-10 flex justify-end gap-2 rounded-lg border bg-background/95 px-4 py-3 shadow-sm backdrop-blur supports-[backdrop-filter]:bg-background/80">
            <Button type="button" variant="outline" onClick={onCancel} data-testid="check-cancel-button">{t("form.cancel")}</Button>
            <Button type="submit" disabled={isPending} data-testid="check-submit-button" data-submit-shortcut>
              {isPending ? (<><Loader2 className="mr-2 h-4 w-4 animate-spin" />{pendingLabel}</>) : submitLabel}
            </Button>
          </div>
        </form>
      </div>
    </CheckFormFieldsProvider>
  );
}

/**
 * The automatic-placement half of the region picker (spec 2026-09-25-06):
 * "Regions: Automatic (2 regions) · Choose regions", the region count, and on
 * an existing automatic check the regions it currently runs from.
 */
export function AutoPlacementSummary({
  count,
  maxCount,
  onCountChange,
  onChoose,
  currentRegions,
  reducedWarning,
}: {
  count: number;
  maxCount: number;
  onCountChange: (count: number) => void;
  onChoose: () => void;
  currentRegions: string[];
  reducedWarning?: string;
}) {
  const { t } = useTranslation("checks");

  return (
    <div className="space-y-2 rounded-md border p-3" data-testid="check-placement-auto">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <Shuffle className="h-4 w-4 text-muted-foreground" aria-hidden="true" />
        <span className="font-medium" data-testid="check-placement-auto-summary">
          {t("form.placement.autoSummary", { count })}
        </span>
        <span className="text-muted-foreground" aria-hidden="true">·</span>
        <Button
          type="button"
          variant="link"
          size="sm"
          className="h-auto p-0"
          onClick={onChoose}
          data-testid="check-placement-choose"
        >
          {t("form.placement.chooseRegions")}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t("form.placement.autoHint")}</p>
      {maxCount > 1 && (
        <div className="flex flex-wrap items-center gap-2">
          <Label htmlFor="regionCount" className="text-sm font-normal">
            {t("form.placement.regionCount")}
          </Label>
          <Select value={String(count)} onValueChange={(value) => onCountChange(Number(value))}>
            <SelectTrigger id="regionCount" className="w-20" data-testid="check-placement-region-count">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {Array.from({ length: maxCount }, (_, i) => i + 1).map((n) => (
                <SelectItem key={n} value={String(n)}>
                  {n}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      {currentRegions.length > 0 && (
        <p className="text-xs text-muted-foreground" data-testid="check-placement-current">
          {t("form.placement.current", { regions: currentRegions.join(", ") })}
        </p>
      )}
      {reducedWarning && (
        <Alert variant="warning" data-testid="check-placement-reduced-warning">
          <AlertTriangle />
          <AlertDescription>{reducedWarning}</AlertDescription>
        </Alert>
      )}
    </div>
  );
}
