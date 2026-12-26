import type { SealedSecrets } from "@/lib/sealing";
import { ONBOARDING_STALE_MS } from "@/lib/onboarding-checklist";
import { isInNativeApp } from "@/lib/native-app";
import { useMemo } from "react";
import {
  keepPreviousData,
  useQueries,
  useQuery,
  useInfiniteQuery,
  useMutation,
  useQueryClient,
  type QueryClient,
  type UseQueryResult,
} from "@tanstack/react-query";
import {
  AIGenerationFailedError,
  ApiError,
  NetworkError,
  apiFetch,
  apiFetchResponse,
  getToken,
  type AIGenerationFailed,
} from "./client";

/**
 * Opt-in knobs shared by the plain list hooks. A caller that renders a list
 * page wants the defaults; a caller that only needs the list to *derive* a
 * boolean (the getting-started checklist) wants to switch the request off
 * entirely and to hold the answer for a long time.
 */
export interface ListQueryOptions {
  enabled?: boolean;
  staleTime?: number;
}
import type { SignupAttribution } from "@/lib/attribution";
import {
  applyDelta,
  planDelta,
  type HeldWindow,
  type LoadedWindow,
} from "@/lib/result-delta";
import { mergeResultTiers } from "@/lib/result-tiers";
import { isStalePublication } from "@/lib/stale-publications";
import type { LocalizedText, Translations } from "@/lib/localized-text";
import i18n from "@/i18n";
import {
  chartFetchParamsForWindow,
  chartRollupTier,
  chartWindowBounds,
  chartWindowEnd,
  rawSeamStart,
  type ChartTierFetch,
  type TimeRange,
  type ZoomWindow,
} from "@/lib/chart-window";
import {
  stretchWhileLive,
  useLiveSubscription,
  useScopeLive,
} from "@/contexts/LiveEventsContext";

// Types
export interface CheckGroup {
  uid: string;
  name: string;
  slug: string;
  description?: string;
  sortOrder: number;
  /** Parent group; absent for a top-level group. Groups nest up to 3 levels. */
  parentUid?: string | null;
  /** Checks directly in this group, sub-groups excluded. */
  checkCount: number;
  /**
   * Derived, read-time rollup of the enabled checks of the group and its
   * sub-groups (see
   * openapi.yaml CheckGroup schema for the exact precedence rule). Never
   * stored — recomputed on every read, so it's always current regardless of
   * which page of members has loaded client-side.
   */
  status: string;
  /** Count of enabled member checks per wire status, zero counts omitted. */
  memberStatusCounts?: Record<string, number>;
  /** Group-level escalation policy member checks inherit; null = none. */
  escalationPolicyUid?: string | null;
  /**
   * Whether the caller may edit the group: always for the user role and
   * above, and for a viewer whose team has the edit right on it or a parent.
   */
  canEdit?: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface CreateCheckGroupRequest {
  name: string;
  slug?: string;
  description?: string;
  sortOrder?: number;
  escalationPolicyUid?: string;
  /** Creates the group under another group (UID or slug). */
  parentUid?: string;
}

export interface UpdateCheckGroupRequest {
  name?: string;
  slug?: string;
  description?: string;
  sortOrder?: number;
  /** A UID sets it, "" clears it, omit leaves unchanged. */
  escalationPolicyUid?: string;
  /** A UID moves the group under it, "" to the top level, omit leaves it. */
  parentUid?: string;
}

/** One region's freshness for a check (spec 2026-09-25-02). */
export interface RegionFreshness {
  /** Region slug; "" for results that carry no region. */
  region: string;
  /** Newest real result from this region; null when none within raw retention. */
  lastResultAt: string | null;
  /** True when lastResultAt is older than the check's stale threshold, or missing. */
  stale: boolean;
  /**
   * The region's newest reading (spec 2026-09-25-10). Kept for checks with
   * two or more regions only.
   */
  status?: "up" | "warning" | "down" | "timeout" | "error";
  /** When the region last crossed between failing and passing. */
  statusSince?: string;
}

/**
 * Multi-region quorum (spec 2026-09-25-10): how many of a check's regions
 * must be failing, for the confirmation period, before it is down. The
 * default is all regions for 1-2 regions and a majority for 3+.
 */
export type FailQuorum = "default" | "all" | "majority" | number;

/**
 * Present (detail, with=region_freshness) while some, but fewer than the
 * quorum, of the check's current regions are failing: the check is `warning`
 * and no incident opens.
 */
export interface RegionalIssue {
  failingRegions: string[];
  failQuorum: number;
  regionCount: number;
}

/**
 * Placement intent (spec 2026-09-25-06): `pinned` runs exactly from `regions`
 * and never moves; `auto` lets the scheduler place the check on `regionCount`
 * healthy regions and move it off a region that goes dark.
 */
export type CheckPlacement = "pinned" | "auto";

/** States of a first-boot sample check (spec 2026-12-16-21). */
export type SampleState = "pending" | "ok" | "unavailable";

export interface Check {
  uid: string;
  /**
   * Where a promoted check comes from (spec 2026-12-19-03): always on the
   * detail answer, on a list with `with=discovery`. Absent on a check no
   * discovered row points to.
   */
  discovery?: CheckDiscovery;
  /**
   * Whether the caller may edit the check (team rights, spec 2026-12-08-03).
   * Absent on responses that do not depend on the caller: treat as true.
   */
  canEdit?: boolean;
  name?: string;
  slug?: string;
  description?: string;
  checkGroupUid?: string;
  /**
   * Escalation policy assigned directly to this check. When null/absent the
   * check inherits its group's policy, then the org default, then none.
   */
  /** Per-check path-trace policy: `inherit` (the org default), `on` or `off`.
   * Always present on read; a check that never set it reads `inherit`. */
  tracerouteOnFailure?: string;
  /** Incident reminder interval in seconds (spec 2026-10-12-16): null inherits
   * the org default, 0 is off, otherwise 900..86400. Always present on read. */
  reminderIntervalSeconds?: number | null;
  escalationPolicyUid?: string | null;
  type?:
    | "http"
    | "tcp"
    | "icmp"
    | "dns"
    | "ssl"
    | "heartbeat"
    | "email"
    | "private-location"
    | "domain"
    | "smtp"
    | "udp"
    | "ssh"
    | "pop3"
    | "imap"
    | "websocket"
    | "postgresql"
    | "mysql"
    | "redis"
    | "mongodb"
    | "ftp"
    | "sftp"
    | "js"
    | "mssql"
    | "oracle"
    | "clickhouse"
    | "grpc"
    | "kafka"
    | "mqtt"
    | "mqtt-listen"
    | "a2s"
    | "minecraft"
    | "rabbitmq"
    | "snmp"
    | "docker"
    | "systemd"
    | "host"
    | "browser"
    | "freebox_line"
    | "dnsbl"
    | "sip"
    | "ntp"
    | "rdp"
    | "vnc"
    | "socks5"
    | "prometheus"
    | "crawl"
    | "health"
    | "vendor-status"
    | "sleep";
  config?: Record<string, unknown>;
  /**
   * Derived, read-time-only host this check probes: config's `host` when
   * present, else the hostname parsed from `url`, else `target`; absent/null
   * when none apply (e.g. heartbeat/email). Never stored — renaming a host in
   * a check's config changes this on the next read. Drives the checks index's
   * "Group by: Host" view (spec 2026-08-01-04).
   */
  targetHost?: string | null;
  configPrivateKeys?: string[];
  /**
   * Config keys whose value is sent in clear but is a credential (the
   * heartbeat/email `token`, the SMTP send-probe `delivery_to`). Any generic
   * renderer of `config` must show them through SecretText, out of the
   * session replay (spec 2026-11-16-02).
   */
  redactedConfigKeys?: string[];
  /**
   * Detail responses only. True when this check targets a private location and
   * its sealed credentials no longer match that location's active agent set
   * (an agent enrolled or was revoked since the credentials were saved), so
   * agents cannot decrypt them. Fix: re-save the check's credentials.
   * Undefined when the check targets no private location.
   */
  needsReseal?: boolean;
  /** Who encrypted the check's secrets (spec 2026-11-08-01): "browser" when
   * sealed in the browser for the agents' keys, "server" otherwise; absent
   * when the check has no secret. */
  secretsEncryption?: "browser" | "server";
  /**
   * Detail responses only, recomputed on every read: why the check does not
   * run in some of its regions right now. Today REGION_NO_PLUGIN, a plugin
   * check in a region whose live workers did not load the plugin (spec
   * 2026-10-17-05 §17). Undefined when there is none.
   */
  regionWarnings?: { name: string; message: string; code?: string }[];
  /**
   * Where the check runs. For a pinned check, the user's explicit list; for an
   * automatically placed one, the CURRENT placement, chosen by the scheduler
   * and rewritten when one of its regions goes dark (spec 2026-09-25-06).
   */
  regions?: string[];
  /** Placement intent (spec 2026-09-25-06). Absent on older servers = pinned. */
  placement?: CheckPlacement;
  /** Automatic placement only: how many regions run the check. */
  regionCount?: number;
  /** Automatic placement only: candidate cloud regions; absent = any. */
  regionPool?: string[];
  /**
   * Optional inter-region scheduling offset override ("spread"), as
   * "HH:MM:SS". Present only when a non-default value is set — absent means
   * the check uses the automatic default (period / region count). See spec
   * 2026-07-20-05 (backend) and 2026-07-21-01 (this UI control).
   */
  regionSpread?: string;
  labels?: Record<string, string>;
  enabled?: boolean;
  internal?: boolean;
  /**
   * True for a check the server seeded at first boot so the dashboard is not
   * empty; absent for an ordinary check (spec 2026-12-16-21).
   */
  sample?: boolean;
  /**
   * A sample's state: `pending` until its first success, `ok` once it worked,
   * `unavailable` when it never worked here and was paused. Absent when
   * `sample` is.
   */
  sampleState?: SampleState;
  /** Set on a check template (spec 2026-12-17-30): it never runs. */
  template?: CheckTemplateInfo;
  /** Set on a check made from a template. */
  templateSource?: CheckTemplateSource;
  period?: string;
  /**
   * Degraded detection (spec 2026-09-22-03): one rule primitive, "M of the last
   * N countable probes match", over failures and over slow successes. A 0 for
   * an M turns that rule off; `slowThresholdMs` 0 turns the slow rule off.
   */
  degradedFailures?: number;
  degradedFailuresWindow?: number;
  degradedSlow?: number;
  degradedSlowWindow?: number;
  slowThresholdMs?: number;
  /**
   * Whether degraded detection runs on this check. When false it is not
   * evaluated at all. Checks that predate the feature are off, new checks
   * are on. Turning it off resolves the check's open degraded incident.
   */
  degradedEnabled?: boolean;
  /**
   * Invert the result (issue #1732): a succeeding probe is reported
   * down and a failing one up — for things that must stay off, like a closed
   * port. The stored status, incidents and availability all follow the flip.
   */
  inverted?: boolean;
  createdAt?: string;
  /**
   * The uid of whoever created this check, absent when nobody did — the
   * catalogue the server seeds, and everything created before the column
   * existed (spec 2026-09-06-02). Compared with the current user's uid to
   * decide whether a demo visitor may be offered edit/delete on a row.
   */
  createdBy?: string | null;
  updatedAt?: string;
  status?:
    | "up"
    | "down"
    | "validating"
    | "warning"
    | "stale"
    | "created"
    | "degraded"
    | "unknown";
  /** When the check entered its current status (spec 2026-09-25-02). */
  statusChangedAt?: string;
  /** When the check was last disabled; absent while it is enabled. */
  disabledAt?: string;
  /**
   * Newest REAL result across every region — never an abandoned or lifecycle
   * row. What "last checked" and "No data since" read.
   */
  lastResultAt?: string;
  /** max(3 × period, 5 min), in seconds: silence longer than this is "No data". */
  staleThresholdSeconds?: number;
  /**
   * Per-region newest real result (only with `with=region_freshness`): how a
   * silent region shows up while another keeps the check fresh.
   */
  regionFreshness?: RegionFreshness[];
  /** Multi-region quorum setting; absent on passive checks. */
  failQuorum?: FailQuorum;
  /** What failQuorum resolves to for the check's current regions. */
  effectiveFailQuorum?: number;
  /** The regional issue, when there is one (detail, with=region_freshness). */
  regionalIssue?: RegionalIssue;
  lastResult?: {
    uid?: string;
    status?: "up" | "down" | "error" | "timeout" | "created" | "abandoned";
    timestamp?: string;
    durationMs?: number;
    metrics?: Record<string, unknown>;
    output?: Record<string, unknown>;
  };
  lastStatusChange?: {
    status?: string;
    time?: string;
  };
  reopenCooldownMultiplier?: number | null;
  flappingWindowSeconds?: number;
  flapBackoffFactor?: number;
  maxRecoveryMultiplier?: number;
  /**
   * Live adaptive-recovery (flapping) state — the effective, lazy-reset-aware
   * counterpart of the raw flapping config above. Absent when the feature is
   * off for this check, or nothing has accumulated (no outage yet, or the
   * rolling window has since lapsed). See spec 2026-08-24-05.
   */
  flapState?: {
    /** Outages counted inside the current rolling window. 1 = 2nd outage
     * within the window, the first that actually counts as a flap. */
    flapCount: number;
    lastOutageAt?: string;
    /** Stability currently required before an open incident auto-resolves. */
    effectiveRecoveryPeriodSeconds: number;
  } | null;
  confirmationPeriodSeconds?: number;
  recoveryPeriodSeconds?: number;
  /**
   * Read-only scheduling telemetry (max across the check's per-region
   * scheduler jobs). Detail responses only — never present on lists — and
   * omitted until the check's first run produces a cost signal.
   */
  scheduling?: {
    /** Smoothed execution cost in milliseconds (EWMA). */
    costEwmaMs: number;
    /** Smoothed start lateness in milliseconds (EWMA, telemetry). */
    delayEwmaMs: number;
    /** round(100 × cost / period): share of a runner slot this check occupies. */
    dutyCyclePct: number;
  };
}

export interface RegionDefinition {
  slug: string;
  emoji: string;
  name: string;
  /** Org-private region served by the customer's own deported agents. */
  private?: boolean;
  /** What the region's LIVE workers report they can do — today only `ipv6`,
   * three-state ("yes" / "no" / "unknown"). Omitted entirely by older servers;
   * an absent map means "unknown", never "no" (spec 2026-08-15-11). */
  capabilities?: Record<string, string>;
  /** Cloud regions only (spec 2026-09-25-03): `offline` while the server's
   * region sweep holds the region dark — jobs assigned, no live worker. Absent
   * on private regions and on older servers; absent means running. */
  status?: "online" | "offline";
  /** When an offline region's last worker was seen. */
  offlineSince?: string;
}

export interface CreateCheckRequest {
  /** Secrets sealed in the browser (spec 2026-11-08-01). */
  sealedSecrets?: SealedSecrets;
  /** Per-check path-trace policy: `inherit`, `on` or `off` (spec
   * 2026-08-21-10). `inherit` is what puts a check back under the org default;
   * omitting the field leaves it unchanged. */
  tracerouteOnFailure?: string;
  /** Incident reminder interval (spec 2026-10-12-16): null puts the check on
   * the org default, 0 is off, otherwise 900..86400 s; omit leaves it. */
  reminderIntervalSeconds?: number | null;
  /** Multi-region quorum (spec 2026-09-25-10); "default" resets it, omit leaves it unchanged. */
  failQuorum?: FailQuorum;
  name?: string;
  slug?: string;
  description?: string;
  checkGroupUid?: string;
  /** Escalation policy to assign; omit/empty inherits (group → org default → none). */
  escalationPolicyUid?: string;
  type?:
    | "http"
    | "tcp"
    | "icmp"
    | "dns"
    | "ssl"
    | "heartbeat"
    | "email"
    | "private-location"
    | "domain"
    | "smtp"
    | "udp"
    | "ssh"
    | "pop3"
    | "imap"
    | "websocket"
    | "postgresql"
    | "mysql"
    | "redis"
    | "mongodb"
    | "ftp"
    | "sftp"
    | "js"
    | "mssql"
    | "oracle"
    | "clickhouse"
    | "grpc"
    | "kafka"
    | "mqtt"
    | "mqtt-listen"
    | "a2s"
    | "minecraft"
    | "rabbitmq"
    | "snmp"
    | "docker"
    | "systemd"
    | "host"
    | "browser"
    | "freebox_line"
    | "dnsbl"
    | "sip"
    | "ntp"
    | "rdp"
    | "vnc"
    | "socks5"
    | "prometheus"
    | "crawl"
    | "health"
    | "vendor-status"
    | "sleep";
  config: Record<string, unknown>;
  /** An explicit list pins the check. Omit to let it be placed automatically. */
  regions?: string[];
  /** Placement intent; omitted = inferred (regions given → pinned, else auto). */
  placement?: CheckPlacement;
  regionCount?: number;
  regionPool?: string[];
  /** Omit to use the automatic default (period / region count). */
  regionSpread?: string;
  labels?: Record<string, string>;
  enabled?: boolean;
  /* No `internal`: it is read-only server-side (spec 2026-08-27-01). A create
   * carrying it is refused with a VALIDATION_ERROR naming the field, so a
   * writable type here would only let a future edit compile its way into a
   * 422. It stays on `Check` (the response) and on the list filter. */
  period?: string;
  /**
   * Incident-tracking, flapping and degraded-detection settings. The server has
   * accepted all of these on create for as long as they have existed; they were
   * missing HERE, which is why the create form silently dropped them (the same
   * hand-picked-field bug lib/check-request.ts exists to end).
   */
  confirmationPeriodSeconds?: number;
  recoveryPeriodSeconds?: number;
  reopenCooldownMultiplier?: number | null;
  flappingWindowSeconds?: number | null;
  flapBackoffFactor?: number | null;
  maxRecoveryMultiplier?: number | null;
  degradedFailures?: number;
  degradedFailuresWindow?: number;
  degradedSlow?: number;
  degradedSlowWindow?: number;
  slowThresholdMs?: number;
  degradedEnabled?: boolean;
  /** Invert the result: succeeding reports down, failing reports up. */
  inverted?: boolean;
}

export interface UpdateCheckRequest {
  /** Replaces every stored secret with a browser-sealed blob. */
  sealedSecrets?: SealedSecrets;
  /** With `enabled: false`, also close the check's open incidents (spec
   * 2026-10-23-01). */
  resolveOpenIncidents?: boolean;
  /** Per-check path-trace policy: `inherit`, `on` or `off` (spec
   * 2026-08-21-10). `inherit` is what puts a check back under the org default;
   * omitting the field leaves it unchanged. */
  tracerouteOnFailure?: string;
  /** Incident reminder interval (spec 2026-10-12-16): null puts the check on
   * the org default, 0 is off, otherwise 900..86400 s; omit leaves it. */
  reminderIntervalSeconds?: number | null;
  /** Multi-region quorum (spec 2026-09-25-10); "default" resets it, omit leaves it unchanged. */
  failQuorum?: FailQuorum;
  name?: string;
  slug?: string;
  description?: string;
  checkGroupUid?: string | null;
  /** A UID assigns it, "" clears it (inherit), omit leaves unchanged. */
  escalationPolicyUid?: string;
  config?: Record<string, unknown>;
  /** A non-empty list pins the check; [] puts it back on the default placement. */
  regions?: string[];
  /** `auto` keeps the current count and still-healthy regions; `pinned` freezes them. */
  placement?: CheckPlacement;
  regionCount?: number;
  regionPool?: string[];
  /** A duration string sets it, "" clears it back to automatic, omit leaves unchanged. */
  regionSpread?: string;
  labels?: Record<string, string>;
  enabled?: boolean;
  /** `false` turns a first-boot sample into a regular check; `true` is refused. */
  sample?: boolean;
  /* No `internal` — read-only, same as on create (spec 2026-08-27-01). */
  period?: string;
  reopenCooldownMultiplier?: number | null;
  flappingWindowSeconds?: number | null;
  flapBackoffFactor?: number | null;
  maxRecoveryMultiplier?: number | null;
  confirmationPeriodSeconds?: number;
  recoveryPeriodSeconds?: number;
  /** Degraded detection (spec 2026-09-22-03). 0 for an M turns that rule off. */
  degradedFailures?: number;
  degradedFailuresWindow?: number;
  degradedSlow?: number;
  degradedSlowWindow?: number;
  slowThresholdMs?: number;
  /** Setting this to true also retires the dry-run stamp server-side. */
  degradedEnabled?: boolean;
  /** Invert the result: succeeding reports down, failing reports up. Always
   * sent — a boolean has no "unset" spelling. */
  inverted?: boolean;
}

export interface OrgResult {
  uid?: string;
  checkUid?: string;
  checkName?: string;
  checkSlug?: string;
  status?: "up" | "down" | "unknown" | "created" | "running";
  durationMs?: number;
  durationMinMs?: number;
  durationMaxMs?: number;
  durationAvgMs?: number;
  durationP95Ms?: number;
  durationP50Ms?: number;
  availabilityPct?: number;
  totalChecks?: number;
  successfulChecks?: number;
  periodStart?: string;
  periodEnd?: string;
  periodType?: string;
  region?: string;
  metrics?: Record<string, unknown>;
  output?: Record<string, unknown>;
  /** Raw rows only, with=failureReason: one-line cause of a failed result. */
  failureReason?: string;
  /** Rollup rows only: detail of this bucket was archived (true) or compacted
   * with archiving off (false). Absent when unknown. */
  archived?: boolean;
}

export interface ResultFallbackInfo {
  requestedUid: string;
  requestedAt: string;
  reason: "rolled_up_to_hour" | "rolled_up_to_day" | "rolled_up_to_month";
}

export interface OrgResultDetail extends OrgResult {
  fallback?: ResultFallbackInfo;
  /** Next-older result in the same check + periodType series; absent at the oldest boundary. */
  previousUid?: string;
  /** Next-newer result in the same series; absent at the newest boundary. */
  nextUid?: string;
}

/** Snapshot of one failing result captured on incident.details, either as
 * `first_result` (incident open) or `last_failure` (most recent relapse).
 * Copied at write time — retention may since have deleted the raw result. */
export interface IncidentResultSnapshot {
  resultUid?: string;
  status?: string;
  region?: string;
  duration?: number;
  periodStart?: string;
  output?: Record<string, unknown>;
}

/** What the probe received from a failing HTTP target at this incident's
 * current onset. Present only for checks with `capture_failure_response`
 * enabled that failed AFTER a response existed (a timeout / DNS / TLS failure
 * never produces one). Operator-facing evidence — it is never serialized onto
 * a status page or a subscriber payload. */
export interface IncidentFailureResponse {
  url?: string;
  statusLine?: string;
  statusCode?: number;
  /** Response headers; sensitive values are already `[redacted]` server-side.
   * Request headers are never captured. */
  headers?: Record<string, string>;
  /** Absent when `binary` is true — a non-text body is reduced to metadata. */
  body?: string;
  /** True when `body` holds only the leading bytes; compare with contentLength. */
  truncated?: boolean;
  contentLength?: number;
  contentType?: string;
  bodyBytes?: number;
  bodySha256?: string;
  /** True when the body was not text-like or not valid UTF-8. */
  binary?: boolean;
  capturedAt?: string;
  remoteAddr?: string;
  region?: string;
}

/** One evidence blob attached to an incident (spec 2026-08-21-01).
 *
 * Operator-only: `downloadUrl` is a short-lived SIGNED url and is re-signed on
 * every incident fetch, so it must never be cached or shared onward. */
export interface IncidentAttachment {
  uid: string;
  /** Attachment kind, e.g. `screenshot`. */
  kind?: string;
  name?: string;
  mimeType?: string;
  size?: number;
  /** Relative signed URL: `/pub/files/<uid>?exp=…&sig=…`. */
  downloadUrl: string;
  createdAt?: string;
  /** When the probe took the capture — a moment AFTER failure detection. */
  capturedAt?: string;
  region?: string;
  checkUid?: string;
  trigger?: "incident-open" | "incident-reopen" | "agent-upload";
}

/** One hop in an MTR-style path capture (spec 2026-08-21-10).
 *
 * `address` empty means nothing answered at this TTL — UNLESS the capture's
 * `hopAddressesVisible` is false, in which case the probe mode could not have
 * heard a router even if one had answered. The two look identical here and
 * mean completely different things, so never render a blank address without
 * consulting that flag. */
export interface TracerouteHop {
  ttl: number;
  address?: string;
  /** Every distinct router seen at this TTL, when a load-balanced path
   * answered from more than one. Absent for the ordinary single-router case. */
  addresses?: string[];
  /** Reverse-DNS name of `address`, when one resolved inside the budget. */
  hostname?: string;
  sent: number;
  received: number;
  /** 0-100, two decimals. */
  lossPct: number;
  rttMinMs?: number;
  rttAvgMs?: number;
  rttMaxMs?: number;
  /** The target itself answered here. */
  final?: boolean;
  /** A router answered destination-unreachable rather than TTL-exceeded. */
  unreachable?: boolean;
}

/** The JSON body of a `traceroute` incident attachment.
 *
 * Fetched from the attachment's own signed `downloadUrl` rather than inlined
 * into the incident payload: it is a few kilobytes that only matter on the one
 * page that renders it. */
export interface TracerouteCapture {
  version: number;
  /** `icmp` (privileged raw), `icmp-udp` (unprivileged datagram) or `tcp`. */
  mode: "icmp" | "icmp-udp" | "tcp";
  /** False for `tcp`, which cannot observe intermediate hop addresses at all. */
  hopAddressesVisible: boolean;
  host?: string;
  address: string;
  family: string;
  port?: number;
  region?: string;
  trigger?: string;
  rounds: number;
  maxHops: number;
  /** When the sweep STARTED — always after the failing result was reported. */
  startedAt: string;
  durationMs: number;
  /** The target answered, so the path is whole. */
  complete: boolean;
  /** The budget ran out before the sweep finished. Still evidence. */
  truncated?: boolean;
  hops: TracerouteHop[];
}

/** Fetches a traceroute attachment's JSON from its signed relative URL.
 *
 * The URL is same-origin and self-authenticating (exp+sig), so this is a plain
 * fetch rather than an `apiFetch` — there is no bearer token to attach, and
 * attaching one would be pointless. It is re-signed on every incident fetch, so
 * the query key includes it and a refetched incident naturally refetches this. */
export function useTracerouteCapture(url: string | undefined) {
  return useQuery({
    queryKey: ["traceroute-capture", url],
    queryFn: async (): Promise<TracerouteCapture> => {
      const response = await fetch(url as string);
      if (!response.ok) {
        throw new Error(`traceroute capture: HTTP ${response.status}`);
      }
      return (await response.json()) as TracerouteCapture;
    },
    enabled: !!url,
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
}

export interface IncidentDetails {
  /** Human-readable cause, same key the Slack notifier reads. */
  failure_reason?: string;
  /** The result that opened the incident. */
  first_result?: IncidentResultSnapshot;
  /** The result from the most recent reopen, if the incident has relapsed. */
  last_failure?: IncidentResultSnapshot;
  /** Opt-in capture of the failing response at the current onset. */
  failureResponse?: IncidentFailureResponse;
}

/** Display identity of whoever performed an incident action. */
export interface IncidentActor {
  /** Human label. Never empty — the API falls back to a neutral word. */
  name: string;
  /** Channel the action came from ("web", "slack", "discord", …). */
  via?: string;
  /** SolidPing user, when the actor maps to one. */
  userUid?: string;
}

export interface IncidentDetail {
  /** Evidence blobs. Populated by the DETAIL endpoint only. */
  attachments?: IncidentAttachment[];
  uid?: string;
  /** Short per-org reference, rendered as `#42`. Assigned at creation, never reused. */
  number?: number;
  /** Absent on a declared incident that names no check. */
  checkUid?: string;
  checkName?: string;
  checkSlug?: string;
  /** "check" (opened by the check pipeline) or "declared" (by a human). */
  source?: "check" | "declared";
  /** Declared incidents only. */
  severity?: "critical" | "major" | "minor";
  /** Declared incidents only: what the incident covers. */
  targets?: IncidentTarget[];
  /** Markdown post-mortem. Returned by the detail endpoint only. */
  postmortem?: string;
  postmortemUpdatedAt?: string;
  postmortemUpdatedBy?: string;
  check?: {
    slug?: string;
    type?: string;
    config?: Record<string, unknown>;
  };
  /**
   * What the incident is ABOUT (spec 2026-09-22-03): "check" = an outage,
   * "slo_burn" = an error-budget burn alert, "degraded" = a check that fails
   * intermittently or answers far slower than usual, and which may well be up
   * right now. Older API builds omit it; treat absent as "check".
   */
  kind?: "check" | "slo_burn" | "degraded";
  state?: "active" | "resolved";
  title?: string;
  /** Recipe of a generated title, rendered in the reader's language. */
  titleI18n?: LocalizedText;
  description?: string;
  startedAt?: string;
  acknowledgedAt?: string;
  /**
   * UID of the SolidPing user credited with the acknowledgment — NULL for
   * every Slack / Discord / phone ack, whose actor has no platform account.
   * Render `acknowledgedByActor` instead.
   */
  acknowledgedBy?: string;
  /**
   * Resolved, display-ready identity of the acker. Returned by the DETAIL
   * endpoint and by `POST .../ack` only; the list endpoint omits it.
   */
  acknowledgedByActor?: IncidentActor;
  snoozedUntil?: string;
  snoozedBy?: string;
  snoozeReason?: string;
  escalatedAt?: string;
  resolvedAt?: string;
  resolvedBy?: string;
  resolutionType?:
    | "auto"
    | "manual"
    | "expired"
    | "escalated"
    | "disabled"
    | "check_deleted"
    | "check_disabled";
  failureCount?: number;
  relapseCount?: number;
  /**
   * The check's flap count at the moment this incident opened or last
   * reopened — a point-in-time snapshot, not a live value. 0/absent means it
   * opened at the base level, not escalated by adaptive-recovery flapping.
   * See spec 2026-08-24-05.
   */
  flapLevel?: number;
  lastReopenedAt?: string;
  causedByIncidentUid?: string;
  pagingSuppressed?: boolean;
  details?: IncidentDetails;
}

export interface Event {
  uid?: string;
  eventType?: string;
  actorType?: "system" | "user" | "api_token" | "service";
  actorUid?: string;
  /** Resolved by the API for the returned page; absent for system events. */
  actorName?: string;
  actorEmail?: string;
  /**
   * Request provenance (spec 2026-08-21-09). The API returns these to org
   * admins/owners ONLY, and never at all when `audit.capture_ip` is off — so
   * absent means "not visible to you or not recorded", never "0.0.0.0".
   */
  sourceIp?: string;
  userAgent?: string;
  /**
   * auth.login_failed: the name of the org member whose account was tried.
   * Admin/owner only; absent when the typed email matches no member.
   * member.*: the name of the member the event is about, for every reader.
   */
  targetUserName?: string;
  checkUid?: string;
  incidentUid?: string;
  payload?: Record<string, unknown>;
  createdAt?: string;
}

interface CursorPagination {
  cursor?: string;
  size?: number;
  total?: number;
}

interface ChecksListResponse {
  data?: Check[];
  pagination?: {
    total?: number;
    cursor?: string;
    limit?: number;
  };
}

function buildChecksUrl(
  org: string,
  options?: {
    labels?: string;
    with?: string;
    q?: string;
    type?: string;
    checkGroupUid?: string;
    internal?: string;
    /** "true": only the first-boot samples; "false": none of them. */
    sample?: string;
    /** "true": only the check templates (spec 2026-12-17-30). */
    template?: string;
    /** "true": only the checks their discovery source no longer lists. */
    goneFromSource?: string;
    status?: string;
    limit?: number;
    cursor?: string;
    /** Opt-in ordering. "group" = group sortOrder asc, ungrouped last, then
     * created_at DESC within a bucket. Omitted = default created_at DESC. */
    sort?: string;
  },
): string {
  const params = new URLSearchParams();
  if (options?.labels) params.set("labels", options.labels);
  if (options?.with) params.set("with", options.with);
  if (options?.q) params.set("q", options.q);
  if (options?.type) params.set("type", options.type);
  if (options?.checkGroupUid)
    params.set("checkGroupUid", options.checkGroupUid);
  if (options?.internal) params.set("internal", options.internal);
  if (options?.sample) params.set("sample", options.sample);
  if (options?.template) params.set("template", options.template);
  if (options?.goneFromSource) params.set("goneFromSource", options.goneFromSource);
  if (options?.status) params.set("status", options.status);
  if (options?.limit) params.set("limit", options.limit.toString());
  if (options?.cursor) params.set("cursor", options.cursor);
  if (options?.sort) params.set("sort", options.sort);
  const query = params.toString();
  return `/api/v1/orgs/${org}/checks${query ? `?${query}` : ""}`;
}

// Checks hooks
export function useChecks(
  org: string,
  options?: {
    labels?: string;
    with?: string;
    q?: string;
    /** Comma-separated check types, e.g. "ssh" or "http,tcp". */
    type?: string;
    checkGroupUid?: string;
    /** "true": only the first-boot samples; "false": none of them. */
    sample?: string;
    /** "true": only the check templates. */
    template?: string;
    limit?: number;
  },
  queryOptions?: { enabled?: boolean },
) {
  return useQuery({
    queryKey: ["checks", org, options],
    queryFn: async () => {
      const path = buildChecksUrl(org, options);
      const response = await apiFetch<ChecksListResponse>(path);
      return response.data || [];
    },
    enabled: !!org && (queryOptions?.enabled ?? true),
  });
}

/**
 * The org's first-boot sample checks (spec 2026-12-16-22), at most 15 of
 * them, so one page holds them all. Pass `enabled` from the `samples` stat so
 * an org without samples never makes the request.
 */
export function useSampleChecks(org: string, enabled: boolean) {
  return useChecks(org, { with: "last_result", sample: "true", limit: 100 }, { enabled });
}

/**
 * Org-wide aggregate check counters from GET /orgs/:org/checks/stats.
 *
 * Every field is computed server-side with a single SQL aggregation, so —
 * unlike counting a page of `useChecks` — it stays correct past the list
 * endpoint's 100-row page clamp (GitHub issue #172). Scope is non-deleted,
 * non-internal checks, i.e. exactly what the checks list shows by default.
 *
 * `total`, `byStatus`, `down` and `hardDown` span enabled AND disabled checks;
 * `enabled`/`disabled` partition the same set.
 */
export interface CheckStats {
  total: number;
  enabled: number;
  disabled: number;
  /** Every known status key is always present (0 when empty). */
  byStatus: Record<string, number>;
  /** status in (down, error, timeout) — the "currently down" KPI. */
  down: number;
  /** status in (down, error) — down excluding timeouts. */
  hardDown: number;
  /**
   * 100 * successful / total over the trailing 24h window, combining `hour`
   * rollup rows and `raw` result rows server-side. `null` when the window
   * has no countable data (an empty or brand-new org) — render that as "no
   * data", never as a fabricated 100.
   */
  availability24h: number | null;
  /** Same as availability24h over the trailing 7 days. */
  availability7d: number | null;
  /** Same as availability24h over the trailing 30 days. */
  availability30d: number | null;
  /** Creation time of the oldest enabled check; null when there is none. */
  oldestEnabledCheckCreatedAt: string | null;
  /** Checks seeded as samples at first boot, whatever their state. */
  samples: number;
}

/** The `counts` part of {@link CheckStats}: everything but availability. */
export type CheckStatsCounts = Omit<
  CheckStats,
  "availability24h" | "availability7d" | "availability30d"
>;

/** The `availability` part of {@link CheckStats}. */
export type CheckStatsAvailability = Pick<
  CheckStats,
  "availability24h" | "availability7d" | "availability30d"
>;

/** A part of GET /orgs/:org/checks/stats, selected with `?with=`. */
export type CheckStatsPart = "counts" | "availability";

/**
 * The checks-list filters GET /orgs/:org/checks/stats takes (spec
 * 2026-12-18-12): the same params, with the same meaning, as GET /checks, so
 * a filtered total equals the filtered list's `pagination.total`.
 */
export interface CheckStatsFilter {
  q?: string;
  status?: string;
  type?: string;
  checkGroupUid?: string;
  labels?: string;
}

/** The filter's set params only; undefined when none is set. */
function activeCheckStatsFilter(filter?: CheckStatsFilter): CheckStatsFilter | undefined {
  if (!filter) return undefined;
  const out: CheckStatsFilter = {};
  for (const key of ["q", "status", "type", "checkGroupUid", "labels"] as const) {
    if (filter[key]) out[key] = filter[key];
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

/** URL of one part of the org's check stats, narrowed by an optional filter. */
export function checkStatsUrl(org: string, part: CheckStatsPart, filter?: CheckStatsFilter): string {
  const params = new URLSearchParams({ with: part });
  for (const [key, value] of Object.entries(activeCheckStatsFilter(filter) ?? {})) {
    params.set(key, value);
  }
  return `/api/v1/orgs/${org}/checks/stats?${params.toString()}`;
}

/**
 * Query key of one part of the check stats. The unfiltered key is unchanged
 * (["check-stats", org, part]); a filter appends its set params, so the
 * ["check-stats", org] prefix the check mutations invalidate covers both.
 */
function checkStatsKey(org: string, part: CheckStatsPart, filter?: CheckStatsFilter) {
  const active = activeCheckStatsFilter(filter);
  return active ? ["check-stats", org, part, active] : ["check-stats", org, part];
}

/** One failed run of a check in GET /checks/recent-failures. */
export interface RecentFailureRun {
  uid: string;
  periodStart: string;
  status: "down" | "timeout" | "error";
  failureReason?: string;
  region?: string;
  durationMs?: number;
}

/** One check with a failed run lately. */
export interface RecentFailureCheck {
  checkUid: string;
  checkName: string;
  checkSlug: string;
  checkType: string;
  checkStatus: NonNullable<Check["status"]>;
  checkEnabled: boolean;
  failureCount: number;
  /** Most recent incident of the check open in the window, null for a blip. */
  incident: { uid: string; number: number; state: "active" | "resolved" } | null;
  /** The last 5 failed runs, newest first. */
  failures: RecentFailureRun[];
}

export interface RecentFailuresResponse {
  data: RecentFailureCheck[];
  /** Checks with a failed run, before the limit. */
  total: number;
  window: { periodStartAfter: string; hours: number };
}

/**
 * Fetches the checks with a failed run lately, one row per check (spec
 * 2026-12-24-01), narrowed by the same filters as the check stats.
 */
export function useRecentFailures(
  org: string,
  options?: { refetchInterval?: number; enabled?: boolean; filter?: CheckStatsFilter },
) {
  const active = activeCheckStatsFilter(options?.filter);
  return useQuery({
    queryKey: ["recent-failures", org, active ?? {}],
    queryFn: async () => {
      const params = new URLSearchParams(Object.entries(active ?? {}));
      const query = params.toString();
      return apiFetch<RecentFailuresResponse>(
        `/api/v1/orgs/${org}/checks/recent-failures${query ? `?${query}` : ""}`,
      );
    },
    enabled: (options?.enabled ?? true) && !!org,
    refetchInterval: options?.refetchInterval,
    placeholderData: keepPreviousData,
  });
}

/**
 * Fetches the org's aggregate check counters (`?with=counts`): one cheap
 * GROUP BY server-side, cached there for ~1 minute, so polling it faster than
 * that is wasted work — callers should pass a refetchInterval no shorter than
 * the other dashboard queries use. The availability percentages are a
 * separate, slower request: {@link useCheckStatsAvailability}
 * (fclairamb/solidping-business#140).
 *
 * With a `filter`, the counters describe the checks GET /checks returns for
 * it (computed on every request server-side), and the previous figures stay
 * on screen while a new filter loads.
 */
export function useCheckStatsCounts(
  org: string,
  options?: { refetchInterval?: number; enabled?: boolean; filter?: CheckStatsFilter },
) {
  const filtered = !!activeCheckStatsFilter(options?.filter);
  return useQuery({
    queryKey: checkStatsKey(org, "counts", options?.filter),
    queryFn: async () =>
      apiFetch<CheckStatsCounts>(checkStatsUrl(org, "counts", options?.filter)),
    enabled: (options?.enabled ?? true) && !!org,
    refetchInterval: options?.refetchInterval,
    placeholderData: filtered ? keepPreviousData : undefined,
  });
}

/**
 * Fetches the org's 24h / 7d / 30d availability (`?with=availability`). It
 * folds 30 days of results and can take seconds on a cold server cache (kept
 * 5 minutes), so the dashboard renders it on its own, after the counters.
 * A `filter` restricts it to the matching checks (spec 2026-12-18-12).
 */
export function useCheckStatsAvailability(
  org: string,
  options?: { refetchInterval?: number; enabled?: boolean; filter?: CheckStatsFilter },
) {
  const filtered = !!activeCheckStatsFilter(options?.filter);
  return useQuery({
    queryKey: checkStatsKey(org, "availability", options?.filter),
    queryFn: async () =>
      apiFetch<CheckStatsAvailability>(checkStatsUrl(org, "availability", options?.filter)),
    enabled: (options?.enabled ?? true) && !!org,
    refetchInterval: options?.refetchInterval,
    placeholderData: filtered ? keepPreviousData : undefined,
  });
}

export function useInfiniteChecks(
  org: string,
  options?: {
    labels?: string;
    with?: string;
    q?: string;
    /** Comma-separated check types, e.g. "ssh" or "http,tcp". */
    type?: string;
    checkGroupUid?: string;
    internal?: string;
    /** "true": only the first-boot samples; "false": none of them. */
    sample?: string;
    /** "true": only the check templates. */
    template?: string;
    /** "true": only the checks their discovery source no longer lists. */
    goneFromSource?: string;
    status?: string;
    limit?: number;
    /** Opt-in ordering: "group" loads in the page's display order,
     * "attention" in the dashboard's (failing checks first). */
    sort?: string;
  },
  /**
   * Query behavior that must NOT take part in the cache key (a poll interval
   * describes how often to refresh a cache entry, not which entry it is).
   * Kept as a second parameter so it can never accidentally fork the key.
   */
  queryOptions?: { refetchInterval?: number; enabled?: boolean },
) {
  return useInfiniteQuery({
    queryKey: ["checks", "infinite", org, options],
    queryFn: async ({ pageParam }: { pageParam?: string }) => {
      const path = buildChecksUrl(org, {
        ...options,
        cursor: pageParam,
      });
      return apiFetch<ChecksListResponse>(path);
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => lastPage.pagination?.cursor,
    enabled: !!org && (queryOptions?.enabled ?? true),
    refetchInterval: queryOptions?.refetchInterval,
  });
}

export function useCheck(
  org: string,
  uid: string,
  options?: {
    refetchInterval?: number;
    /**
     * Pass "always" when the consumer seeds local state from the response
     * once (e.g. an edit form): combined with `isFetchedAfterMount`, it
     * guarantees the seed comes from fresh data, not a stale cache entry.
     */
    refetchOnMount?: boolean | "always";
  },
) {
  return useQuery({
    // One canonical cache entry per check, keyed by org+uid only — every
    // consumer (breadcrumb, detail page, edit form, badge picker) shares it,
    // so a live invalidation produces exactly one HTTP request. The `with`
    // embed is always requested so the superset payload (name + lastResult +
    // lastStatusChange + regionFreshness) satisfies every consumer; extra
    // embeds are ignored by those that only need `name`. region_freshness is
    // one grouped query over the check's raw rows (spec 2026-09-25-02): it is
    // what names a silent region on the detail page.
    queryKey: ["check", org, uid],
    queryFn: async () =>
      apiFetch<Check>(
        `/api/v1/orgs/${org}/checks/${uid}?with=last_result,last_status_change,region_freshness`,
      ),
    enabled: !!org && !!uid,
    refetchInterval: options?.refetchInterval,
    refetchOnMount: options?.refetchOnMount,
  });
}

/**
 * Fetches several individual checks in parallel via `useQueries`, one query
 * per uid, using the SAME `["check", org, uid]` key and fetch function as
 * `useCheck` — so a check already resolved elsewhere (list, detail page,
 * `useCheck` itself) is a cache hit rather than a duplicate request, and vice
 * versa. Built for `CheckMultiPicker`, which needs to resolve chip labels for
 * selected uids that fall outside the current search page's result set.
 *
 * Returns one `UseQueryResult<Check>` per input uid, same order as `uids`.
 */
export function useChecksByUids(org: string, uids: string[]) {
  return useQueries({
    queries: uids.map((uid) => ({
      queryKey: ["check", org, uid],
      queryFn: async () =>
        apiFetch<Check>(
          `/api/v1/orgs/${org}/checks/${uid}?with=last_result,last_status_change`,
        ),
      enabled: !!org && !!uid,
    })),
  });
}

export function useCreateCheck(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateCheckRequest) =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      // A new check changes the org's total — the empty-org dashboard hero
      // gate reads this query, so it must not wait out its own poll/TTL
      // window to notice (spec 2026-09-01-01).
      queryClient.invalidateQueries({ queryKey: ["check-stats", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useUpdateCheck(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateCheckRequest) =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      queryClient.invalidateQueries({ queryKey: ["check", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["incidents", org] });
      // checkGroupUid may have moved: keep the rail's Ungrouped counter (issue
      // 1617) in step with the list instead of waiting for its 30s refetch.
      queryClient.invalidateQueries({ queryKey: ["check-stats", org] });
    },
  });
}

/** One check's pending schedule change, as the scheduling page batches them. */
export interface CheckScheduleChange {
  uid: string;
  /** Human name, so a partial failure can name what did not save. */
  name: string;
  /** "HH:MM:SS"; omitted when only `enabled` changed. */
  period?: string;
  /** Omitted when only the period changed. */
  enabled?: boolean;
}

export interface CheckScheduleResult {
  applied: number;
  /** One entry per check whose PATCH failed. Empty on full success. */
  failures: { uid: string; name: string; message: string }[];
}

/**
 * Applies a batch of period/enabled changes, one PATCH per check.
 *
 * Sequential and fault-tolerant on purpose. There is no bulk endpoint, and the
 * honest failure mode for "20 checks, 3 rejected" is to report which 3 — not
 * to abort at the first error leaving the org half-rebalanced with no idea
 * where it stopped. Callers refetch afterwards, so the surviving rows re-read
 * their real server state either way.
 */
export function useApplyCheckSchedule(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (
      changes: CheckScheduleChange[],
    ): Promise<CheckScheduleResult> => {
      const failures: CheckScheduleResult["failures"] = [];
      let applied = 0;

      for (const change of changes) {
        const body: UpdateCheckRequest = {};
        if (change.period !== undefined) body.period = change.period;
        if (change.enabled !== undefined) body.enabled = change.enabled;

        try {
          await apiFetch<Check>(`/api/v1/orgs/${org}/checks/${change.uid}`, {
            method: "PATCH",
            body: JSON.stringify(body),
          });
          applied += 1;
        } catch (err) {
          failures.push({
            uid: change.uid,
            name: change.name,
            message: err instanceof Error ? err.message : String(err),
          });
        }
      }

      return { applied, failures };
    },
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      queryClient.invalidateQueries({ queryKey: ["entitlements", org] });
    },
  });
}

export interface LabelSuggestion {
  value: string;
  count: number;
}

/** Checks-list facets that scope the label counts to the current selection. */
export interface LabelSelection {
  labels?: string;
  status?: string;
  type?: string;
  checkGroupUid?: string;
  internal?: string;
  /** Free-text search of the checks list (sent as `checkQuery`). */
  checkQuery?: string;
}

export function useLabelSuggestions(
  org: string,
  opts: {
    key?: string;
    q?: string;
    limit?: number;
    enabled?: boolean;
    selection?: LabelSelection;
  },
) {
  const params = new URLSearchParams();
  const sel = opts.selection ?? {};
  for (const [name, val] of Object.entries(sel)) {
    if (val) params.set(name, val);
  }
  if (opts.key) params.set("key", opts.key);
  if (opts.q) params.set("q", opts.q);
  if (opts.limit) params.set("limit", String(opts.limit));
  const query = params.toString();

  return useQuery({
    queryKey: ["labels", org, opts.key ?? "", opts.q ?? "", opts.limit ?? 50, query],
    queryFn: async () => {
      const path = `/api/v1/orgs/${org}/labels${query ? `?${query}` : ""}`;
      const response = await apiFetch<{ data: LabelSuggestion[] }>(path);
      return response.data ?? [];
    },
    enabled: (opts.enabled ?? true) && !!org,
    staleTime: 30_000,
  });
}

export function useCloneCheck(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (sourceUid: string) =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks/${sourceUid}/clone`, {
        method: "POST",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
    },
  });
}

/** The projection of the `solidping-template` label on a template. */
export interface CheckTemplateInfo {
  visibility: string;
  /** Secrets a check made from it has to provide: `password`, `secrets.PASSWORD`. */
  expectedSecrets?: string[];
}

/** Where a check made from a template comes from. */
export interface CheckTemplateSource {
  kind: "linked" | "source";
  /** `<org>/<slug>`. */
  ref: string;
  hash?: string;
  /** On a linked check read alone (spec 2026-12-17-31). */
  state?: TemplateLinkState;
}

/** A linked check against its template (spec 2026-12-17-31). */
export type TemplateLinkState = "upToDate" | "behind" | "orphan";

export interface LinkedCheck {
  uid: string;
  slug: string;
  name: string;
  /** The slug of the check's organization. */
  organization: string;
  state: TemplateLinkState;
}

export interface LinkedChecksResponse {
  template: string;
  hash: string;
  data: LinkedCheck[];
  /** Linked checks in organizations the caller is not a member of. */
  hiddenCount: number;
}

export type TemplatePropagationAction =
  | "update"
  | "none"
  | "needsReview"
  | "skipped"
  | "updated"
  | "failed";

export interface TemplateChange {
  path: string;
  from: string;
  to: string;
}

export interface TemplateConflict {
  path: string;
  ours: string;
  theirs: string;
}

export interface TemplatePropagationEntry {
  uid: string;
  slug: string;
  name: string;
  organization: string;
  state: TemplateLinkState;
  action: TemplatePropagationAction;
  reason?: "noAccess" | "notSelected" | "baseNotFound";
  changes: TemplateChange[];
  conflicts: TemplateConflict[];
  error?: string;
}

export interface TemplatePropagationResult {
  template: string;
  hash: string;
  dryRun: boolean;
  checks: TemplatePropagationEntry[];
  hiddenCount: number;
  updated: number;
  failed: number;
}

/** GET /checks/:checkUid/template/linked: the checks following a template. */
export function useTemplateLinkedChecks(org: string, checkUid: string, enabled = true) {
  return useQuery({
    queryKey: ["templateLinked", org, checkUid],
    queryFn: () => apiFetch<LinkedChecksResponse>(`/api/v1/orgs/${org}/checks/${checkUid}/template/linked`),
    enabled: enabled && !!org && !!checkUid,
  });
}

/** POST /checks/:checkUid/template/propagate?dryRun=true: the plan. */
export function useTemplatePropagationPlan(org: string, checkUid: string) {
  return useQuery({
    queryKey: ["templatePlan", org, checkUid],
    queryFn: () =>
      apiFetch<TemplatePropagationResult>(
        `/api/v1/orgs/${org}/checks/${checkUid}/template/propagate?dryRun=true`,
        { method: "POST", body: JSON.stringify({}) },
      ),
    enabled: !!org && !!checkUid,
    refetchOnWindowFocus: false,
  });
}

/** POST /checks/:checkUid/template/propagate: updates the listed checks. */
export function usePropagateTemplate(org: string, checkUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (checkUids: string[]) =>
      apiFetch<TemplatePropagationResult>(`/api/v1/orgs/${org}/checks/${checkUid}/template/propagate`, {
        method: "POST",
        body: JSON.stringify({ checkUids }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["templateLinked"] });
      queryClient.invalidateQueries({ queryKey: ["check"] });
      queryClient.invalidateQueries({ queryKey: ["checks"] });
    },
  });
}

/** DELETE /checks/:checkUid/template-link: the check becomes a copy. */
export function useDetachTemplateLink(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (checkUid: string) =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks/${checkUid}/template-link`, { method: "DELETE" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["check", org] });
      queryClient.invalidateQueries({ queryKey: ["templateLinked"] });
    },
  });
}

export interface SaveAsTemplateRequest {
  name?: string;
  slug?: string;
  description?: string;
}

/** POST /checks/:checkUid/template (spec 2026-12-17-30). */
export function useSaveAsTemplate(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ checkUid, body }: { checkUid: string; body: SaveAsTemplateRequest }) =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks/${checkUid}/template`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      queryClient.invalidateQueries({ queryKey: ["checkTemplates"] });
    },
  });
}

/** POST /checks/from-template: the create body plus the template address. */
export function useCreateCheckFromTemplate(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (
      body: Record<string, unknown> & { template: string; linked?: boolean; document?: unknown; hash?: string },
    ) =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks/from-template`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
    },
  });
}

/** A template's visibility (spec 2026-12-17-32). */
export type TemplateVisibility = "private" | "link" | "listed";

/** The `template` object of a template document, and of a resolve. */
export interface TemplateDocumentMeta {
  ref?: string;
  hash: string;
  name?: string;
  description?: string;
  type?: string;
  /** Paths in the check: `config.secrets.PASSWORD`. */
  expectedSecrets?: string[];
  updatedAt?: string;
}

/** A template document: an export document holding one check. */
export interface TemplateDocument {
  version: number;
  organization?: string;
  defaults?: { period?: string; [key: string]: unknown };
  checks: {
    name?: string;
    slug?: string;
    description?: string;
    type: string;
    period?: string;
    config?: Record<string, unknown>;
  }[];
  template?: TemplateDocumentMeta;
}

/** A template read for review: nothing is created. */
export interface ResolvedTemplate {
  document: TemplateDocument;
  template: TemplateDocumentMeta;
}

/** The body of a resolve: a template address, or a pasted document. */
export type ResolveTemplateBody = { source: string } | { document: unknown };

/** POST /check-templates/resolve (spec 2026-12-17-32). */
export function resolveTemplate(org: string, body: ResolveTemplateBody): Promise<ResolvedTemplate> {
  return apiFetch<ResolvedTemplate>(`/api/v1/orgs/${org}/check-templates/resolve`, {
    method: "POST",
    body: JSON.stringify(body),
  });
}

/** A template resolved for review, from its address or a pasted document. */
export function useResolvedTemplate(org: string, body: ResolveTemplateBody | undefined) {
  return useQuery({
    queryKey: ["resolvedTemplate", org, body],
    queryFn: () => resolveTemplate(org, body!),
    enabled: !!body,
    retry: false,
    staleTime: Infinity,
  });
}

/** The public read of a template of this instance shared by link. */
export function useSharedTemplate(ref: { org: string; slug: string } | undefined) {
  return useQuery({
    queryKey: ["sharedTemplate", ref?.org, ref?.slug],
    queryFn: () =>
      apiFetch<TemplateDocument>(`/api/v1/orgs/${ref!.org}/check-templates/${ref!.slug}`, {
        skipAuth: true,
        suppress401Redirect: true,
      }),
    enabled: !!ref,
    retry: false,
  });
}

/** The document a template is downloaded as, whatever its visibility. */
export async function downloadTemplateDocument(org: string, checkUid: string): Promise<string> {
  const response = await apiFetchResponse(`/api/v1/orgs/${org}/checks/${checkUid}/template/document`);
  return response.text();
}

/** PUT /checks/:checkUid/template/visibility (spec 2026-12-17-32). */
export function useSetTemplateVisibility(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ checkUid, visibility }: { checkUid: string; visibility: TemplateVisibility }) =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks/${checkUid}/template/visibility`, {
        method: "PUT",
        body: JSON.stringify({ visibility }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["check", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

/** Splits a template address `<org>/<slug>`; undefined when malformed. */
export function parseTemplateRef(ref: string | undefined): { org: string; slug: string } | undefined {
  if (!ref) return undefined;
  const parts = ref.split("/");
  if (parts.length !== 2 || !parts[0] || !parts[1]) return undefined;
  return { org: parts[0], slug: parts[1] };
}

/** The template at `<org>/<slug>`, read in its own organization. */
export function useCheckTemplate(ref: string | undefined) {
  const parsed = parseTemplateRef(ref);

  return useQuery({
    queryKey: ["checkTemplate", ref],
    queryFn: () => apiFetch<Check>(`/api/v1/orgs/${parsed!.org}/checks/${parsed!.slug}`),
    enabled: !!parsed,
    retry: false,
  });
}

/** The templates of the given organizations, each with its organization. */
export function useCheckTemplates(orgSlugs: string[]) {
  return useQuery({
    queryKey: ["checkTemplates", orgSlugs],
    queryFn: async () => {
      const lists = await Promise.all(
        orgSlugs.map(async (slug) => {
          try {
            const response = await apiFetch<ChecksListResponse>(
              buildChecksUrl(slug, { template: "true", limit: 100 }),
            );
            return (response.data ?? []).map((check) => ({ org: slug, check }));
          } catch {
            return [];
          }
        }),
      );
      return lists.flat();
    },
    enabled: orgSlugs.length > 0,
  });
}

/** Filters of the checks list that scope a bulk action. */
export interface BulkCheckFilters {
  q?: string;
  type?: string;
  status?: string;
  labels?: string;
  internal?: string;
  sample?: string;
}

/** Every check matching the list's filters, all pages walked (spec
 * 2026-11-05-01). Only fetched while a bulk dialog is open. */
export function useChecksMatching(org: string, filters: BulkCheckFilters, enabled: boolean) {
  return useQuery({
    queryKey: ["checksMatching", org, filters],
    queryFn: async () => {
      const checks: Check[] = [];
      let cursor: string | undefined;
      do {
        const page = await apiFetch<ChecksListResponse>(
          buildChecksUrl(org, { ...filters, limit: 100, cursor }),
        );
        checks.push(...(page.data ?? []));
        cursor = page.pagination?.cursor;
      } while (cursor);
      return checks;
    },
    enabled: !!org && enabled,
    staleTime: 0,
  });
}

/** The fields of a check PATCH a bulk update accepts (spec 2026-11-05-01). */
export interface BulkCheckChanges {
  enabled?: boolean;
  resolveOpenIncidents?: boolean;
  period?: string;
  /** The group to move the checks into; "" takes them out of their group. */
  checkGroupUid?: string;
  placement?: CheckPlacement;
  regions?: string[];
  regionCount?: number;
  regionPool?: string[];
  confirmationPeriodSeconds?: number;
  recoveryPeriodSeconds?: number;
}

/** Response of PATCH /checks: the checks updated (or that would be) and the
 * ones left alone, with why. */
export interface BulkUpdateChecksResponse {
  dryRun: boolean;
  data: { uid: string; slug?: string; name?: string }[];
  skipped: { uid: string; slug?: string; reason: string; message?: string }[];
  warnings?: { name: string; message: string; code?: string }[];
}

function bulkUpdateChecks(
  org: string,
  body: { checkUids: string[]; changes: BulkCheckChanges; dryRun?: boolean },
) {
  return apiFetch<BulkUpdateChecksResponse>(`/api/v1/orgs/${org}/checks`, {
    method: "PATCH",
    body: JSON.stringify(body),
  });
}

/** The most identifiers one `checkUid` list filter accepts (server cap). */
const MAX_CHECK_UID_FILTER = 100;

/** The active incidents of the given checks, every page walked. Declared
 * incidents are left out: disabling a check never resolves them. */
export function useOpenIncidentsOfChecks(org: string, checkUids: string[], enabled: boolean) {
  return useQuery({
    queryKey: ["incidents", org, "openOfChecks", checkUids],
    queryFn: async () => {
      const incidents: IncidentDetail[] = [];
      for (let i = 0; i < checkUids.length; i += MAX_CHECK_UID_FILTER) {
        const checkUid = checkUids.slice(i, i + MAX_CHECK_UID_FILTER).join(",");
        let cursor: string | undefined;
        do {
          const params = new URLSearchParams({ state: "active", checkUid, limit: "100" });
          if (cursor) params.set("cursor", cursor);
          const page = await apiFetch<{ data?: IncidentDetail[]; pagination?: CursorPagination }>(
            `/api/v1/orgs/${org}/incidents?${params.toString()}`,
          );
          incidents.push(...(page.data ?? []));
          cursor = page.pagination?.cursor;
        } while (cursor);
      }
      return incidents.filter((incident) => incident.source !== "declared");
    },
    enabled: !!org && enabled && checkUids.length > 0,
    staleTime: 0,
  });
}

/** Dry-runs a bulk update: which of the given checks the changes would apply to. */
export function useBulkUpdateChecksPreview(
  org: string,
  checkUids: string[],
  changes: BulkCheckChanges | null,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ["bulkUpdateChecksPreview", org, checkUids, changes],
    queryFn: () => bulkUpdateChecks(org, { checkUids, changes: changes ?? {}, dryRun: true }),
    enabled: !!org && enabled && checkUids.length > 0 && changes !== null,
    staleTime: 0,
  });
}

/** Applies one set of changes, shaped like a check PATCH, to several checks. */
export function useBulkUpdateChecks(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (body: { checkUids: string[]; changes: BulkCheckChanges }) => bulkUpdateChecks(org, body),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      queryClient.invalidateQueries({ queryKey: ["check", org] });
      queryClient.invalidateQueries({ queryKey: ["checksMatching", org] });
      queryClient.invalidateQueries({ queryKey: ["bulkUpdateChecksPreview", org] });
      // Disabling can resolve the checks' open incidents (issue 1750).
      queryClient.invalidateQueries({ queryKey: ["incidents", org] });
      // A bulk move to group "none" changes the rail's Ungrouped counter
      // (issue 1617).
      queryClient.invalidateQueries({ queryKey: ["check-stats", org] });
      // ... and any move changes the groups' check counts, which the list shows
      // (a group just created for the move would stay at 0).
      queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
    },
  });
}

/**
 * Turns samples into regular checks (spec 2026-12-16-22): the bulk PATCH with
 * `sample: false`, which only clears the marker. Nothing else changes, so a
 * paused sample stays disabled.
 */
export function useKeepSampleChecks(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (checkUids: string[]) =>
      apiFetch<BulkUpdateChecksResponse>(`/api/v1/orgs/${org}/checks`, {
        method: "PATCH",
        body: JSON.stringify({ checkUids, changes: { sample: false } }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      queryClient.invalidateQueries({ queryKey: ["check", org] });
      queryClient.invalidateQueries({ queryKey: ["check-stats", org] });
    },
  });
}

/** Response of DELETE /checks (spec 2026-11-21-03). */
export interface DeleteSelectedChecksResponse {
  dryRun: boolean;
  deleted: string[];
  skipped: { checkUid: string; code: string; detail?: string }[];
}

function deleteSelectedChecks(org: string, body: { checkUids: string[]; dryRun?: boolean }) {
  return apiFetch<DeleteSelectedChecksResponse>(`/api/v1/orgs/${org}/checks`, {
    method: "DELETE",
    body: JSON.stringify(body),
  });
}

/** Dry-runs a bulk delete: which of the given checks would go, and why the rest stay. */
export function useDeleteSelectedChecksPreview(org: string, checkUids: string[], enabled: boolean) {
  return useQuery({
    queryKey: ["bulkDeleteChecksPreview", org, checkUids],
    queryFn: () => deleteSelectedChecks(org, { checkUids, dryRun: true }),
    enabled: !!org && enabled && checkUids.length > 0,
    staleTime: 0,
  });
}

/** Deletes several checks at once. */
export function useDeleteSelectedChecks(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (body: { checkUids: string[] }) => deleteSelectedChecks(org, body),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      queryClient.invalidateQueries({ queryKey: ["check", org] });
      queryClient.invalidateQueries({ queryKey: ["checksMatching", org] });
      queryClient.invalidateQueries({ queryKey: ["bulkDeleteChecksPreview", org] });
      queryClient.invalidateQueries({ queryKey: ["check-stats", org] });
    },
  });
}

/** One capture in a check's screenshot listing (spec 2026-09-25-34): an
 * incident's screenshot or a check-scoped one. Operator-only evidence. */
export interface CheckScreenshot {
  uid: string;
  mimeType: string;
  size: number;
  /** Relative signed URL: `/pub/files/<uid>?exp=…&sig=…`, valid 1 h. */
  downloadUrl: string;
  /** When the probe took the capture (for a private agent's upload: when the
   * server stored it). */
  capturedAt: string;
  region?: string;
  trigger?:
    | "incident-open"
    | "incident-reopen"
    | "check-failure"
    | "capture-now"
    | "agent-upload";
  /** The incident the capture belongs to; absent for a check-scoped capture. */
  incidentUid?: string;
}

/** The check's latest FAILED "Capture now" request (spec 2026-09-27-01): a run
 * carried the request and came back without a screenshot. Matched to a pending
 * request by `requestedAt`. */
export interface CheckCaptureOutcome {
  requestedAt: string;
  failed: boolean;
  error?: string;
}

/** GET …/screenshots: the captures, plus the latest failed "Capture now". */
export interface CheckScreenshotListing {
  screenshots: CheckScreenshot[];
  captureOutcome?: CheckCaptureOutcome;
}

/** Response of POST …/screenshots/capture ("Capture now"). */
export interface CheckScreenshotCaptureResponse {
  region?: string;
  requestedAt: string;
}

/** How many captures the check card shows (the latest plus the strip). */
export const CHECK_SCREENSHOTS_LIMIT = 5;

/** The signed download URLs expire after an hour; refetching well inside
 * that keeps a long-open check page from rendering dead images. */
const CHECK_SCREENSHOTS_REFRESH_MS = 20 * 60 * 1000;

export function useCheckScreenshots(
  org: string,
  checkUid: string,
  options: { enabled?: boolean; pollMs?: number } = {},
) {
  return useQuery({
    queryKey: ["check-screenshots", org, checkUid],
    queryFn: async (): Promise<CheckScreenshotListing> => {
      const r = await apiFetch<{ data: CheckScreenshot[]; captureOutcome?: CheckCaptureOutcome }>(
        `/api/v1/orgs/${org}/checks/${checkUid}/screenshots?limit=${CHECK_SCREENSHOTS_LIMIT}`,
      );
      return { screenshots: r.data, captureOutcome: r.captureOutcome };
    },
    enabled: (options.enabled ?? true) && !!org && !!checkUid,
    refetchInterval: options.pollMs ?? CHECK_SCREENSHOTS_REFRESH_MS,
  });
}

/** The run in progress of a multi-step check (spec 2026-10-03-03). */
export interface CheckRun {
  running: boolean;
  runUid?: string;
  startedAt?: string;
  steps?: number;
  progress?: Record<string, unknown>;
}

/** One stored crawl report (`checks/<uid>/crawl-report`). */
export interface CrawlReport {
  uid: string;
  name: string;
  mimeType: string;
  size: number;
  /** Relative signed URL: `/pub/files/<uid>?exp=…&sig=…`, valid 1 h. */
  downloadUrl: string;
  createdAt: string;
  capturedAt?: string;
}

/** Poll faster while a crawl is running so its progress line moves. */
const CHECK_RUN_ACTIVE_POLL_MS = 5_000;
const CHECK_RUN_IDLE_POLL_MS = 60_000;

export function useCheckRun(org: string, checkUid: string, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ["check-run", org, checkUid],
    queryFn: () => apiFetch<CheckRun>(`/api/v1/orgs/${org}/checks/${checkUid}/run`),
    enabled: (options.enabled ?? true) && !!org && !!checkUid,
    refetchInterval: (query) =>
      query.state.data?.running ? CHECK_RUN_ACTIVE_POLL_MS : CHECK_RUN_IDLE_POLL_MS,
  });
}

export function useCancelCheckRun(org: string, checkUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<void>(`/api/v1/orgs/${org}/checks/${checkUid}/run`, { method: "DELETE" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["check-run", org, checkUid] });
    },
  });
}

export function useCrawlReports(org: string, checkUid: string, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ["crawl-reports", org, checkUid],
    queryFn: async () =>
      (await apiFetch<{ data: CrawlReport[] }>(`/api/v1/orgs/${org}/checks/${checkUid}/crawl-reports`)).data,
    enabled: (options.enabled ?? true) && !!org && !!checkUid,
    refetchInterval: CHECK_RUN_IDLE_POLL_MS,
  });
}

export function useCaptureCheckScreenshot(org: string, checkUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<CheckScreenshotCaptureResponse>(
        `/api/v1/orgs/${org}/checks/${checkUid}/screenshots/capture`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["check-screenshots", org, checkUid] });
    },
  });
}

/** Regenerates a heartbeat check's ping token (heartbeat checks only — the
 *  backend 400s otherwise). Invalidates every previously issued ping URL
 *  immediately, unlike webhook signing-secret rotation which keeps a grace
 *  window: heartbeat pings are frequent and the operator is expected to
 *  update the sender right away. Returns the updated check. */
export function useRotateHeartbeatToken(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<Check>(`/api/v1/orgs/${org}/checks/${uid}/rotate-token`, {
        method: "POST",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["check", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
    },
  });
}

/** Outcome of a check history reset (issue #1211). With dryRun nothing was
 *  deleted: the counts are what a reset would delete now. */
export interface ResetCheckHistoryResponse {
  checkUid: string;
  before: string;
  /** The date the history is reset before: the end of the aggregated bucket
   *  `before` falls in (a bucket cannot be split), else `before`. */
  effectiveBefore: string;
  deletedResults: number;
  deletedIncidents: number;
  deletedPublications: number;
  dryRun: boolean;
}

function resetCheckHistoryUrl(org: string, uid: string, before: string, dryRun: boolean) {
  const params = new URLSearchParams({ before });
  if (dryRun) params.set("dryRun", "true");
  return `/api/v1/orgs/${org}/checks/${uid}/results?${params.toString()}`;
}

/** Previews a history reset: the effective date and what would go. Org admins
 *  only. `before` is an RFC 3339 date, empty disables the query. */
export function useResetCheckHistoryPreview(org: string, uid: string, before: string, enabled: boolean) {
  return useQuery({
    queryKey: ["check-history-reset-preview", org, uid, before],
    queryFn: () =>
      apiFetch<ResetCheckHistoryResponse>(resetCheckHistoryUrl(org, uid, before, true), {
        method: "DELETE",
      }),
    enabled: enabled && before !== "",
    staleTime: 0,
    gcTime: 0,
  });
}

/** Deletes the history of a check before a date: results, archives, resolved
 *  incidents and their status page publications. The current status stays. */
export function useResetCheckHistory(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (before: string) =>
      apiFetch<ResetCheckHistoryResponse>(resetCheckHistoryUrl(org, uid, before, false), {
        method: "DELETE",
      }),
    // Results, availability, incidents, SLOs, status pages and events all read
    // what just went: refetch everything rather than chase every key.
    onSuccess: () => queryClient.invalidateQueries(),
  });
}

/** Check version history (spec 2026-10-03-06). */
export type CheckVersionStatus = "applied" | "proposed" | "rejected";

export interface CheckVersionSnapshot {
  name?: string;
  slug?: string;
  description?: string;
  type?: string;
  config?: Record<string, unknown>;
  checkGroupUid?: string;
  regions?: string[];
  placement?: string;
  regionCount?: number;
  regionPool?: string[];
  failQuorum?: string;
  enabled?: boolean;
  period?: string;
  labels?: Record<string, string>;
}

export interface CheckVersion {
  version: number;
  status: CheckVersionStatus;
  origin: string;
  actorUserUid?: string;
  actorName?: string;
  reason?: string;
  baseVersion?: number;
  decidedByUserUid?: string;
  decidedAt?: string;
  createdAt: string;
  snapshot?: CheckVersionSnapshot;
}

export interface CheckVersionChange {
  field: string;
  from: string;
  to: string;
}

export interface CheckVersionDiff {
  version: number;
  against: number | null;
  changes: CheckVersionChange[];
}

export function useCheckVersions(org: string, uid: string) {
  return useQuery({
    queryKey: ["check-versions", org, uid],
    queryFn: async () =>
      apiFetch<{ data: CheckVersion[] }>(
        `/api/v1/orgs/${org}/checks/${uid}/versions`,
      ),
    enabled: !!org && !!uid,
  });
}

export function useCheckVersionDiff(
  org: string,
  uid: string,
  version: number | undefined,
) {
  return useQuery({
    queryKey: ["check-version-diff", org, uid, version],
    queryFn: async () =>
      apiFetch<CheckVersionDiff>(
        `/api/v1/orgs/${org}/checks/${uid}/versions/${version}/diff`,
      ),
    enabled: !!org && !!uid && !!version,
  });
}

/** AI-authored js checks (spec 2026-10-03-07). */
export type AIRepairMode = "off" | "propose" | "auto";

export interface AIUsage {
  inputTokens: number;
  outputTokens: number;
}

export interface AIScriptRun {
  status: string;
  durationMs?: number;
  output?: Record<string, unknown>;
  metrics?: Record<string, unknown>;
}

export interface AIContractResponse {
  contract: string[];
  model: string;
  usage?: AIUsage;
}

export interface AIGenerateRequest {
  prompt: string;
  contract: string[];
  env?: Record<string, string>;
  secrets?: Record<string, string>;
  repair?: AIRepairMode;
  /** Regenerates a saved check: the server fills its stored secrets. */
  checkUid?: string;
}

export interface AIGenerateResponse {
  script: string;
  config: Record<string, unknown>;
  secretNames: string[];
  lastRun: AIScriptRun;
  model: string;
  turns: number;
  usage?: AIUsage;
}

export type { AIGenerationFailed } from "./client";

/** One step of a streamed generation. */
export interface AIProgressEvent {
  type: "turn" | "message" | "tool" | "toolResult";
  turn?: number;
  maxTurns?: number;
  text?: string;
  tool?: "run_script" | "fetch_page" | "browser_snapshot" | string;
  url?: string;
  final?: boolean;
  status?: string;
  detail?: string;
  error?: string;
  durationMs?: number;
}

type AIStreamLine =
  | AIProgressEvent
  | { type: "ping" }
  | { type: "result"; result: AIGenerateResponse }
  | { type: "error"; httpStatus: number; response: { title?: string; code?: string; detail?: string } };

function aiStreamError(status: number, body: { title?: string; code?: string; detail?: string }): ApiError {
  if (body.code === "AI_GENERATION_FAILED") {
    return new AIGenerationFailedError(body as AIGenerationFailed);
  }
  return new ApiError(body.title || i18n.t("apiErrors.generic", { ns: "common" }), body.code || "UNKNOWN_ERROR", body.detail, status);
}

/** POST /checks/ai/generate with its progress streamed as NDJSON. */
async function streamAIGenerate(
  org: string,
  req: AIGenerateRequest,
  onProgress?: (event: AIProgressEvent) => void,
): Promise<AIGenerateResponse> {
  const response = await apiFetchResponse(`/api/v1/orgs/${org}/checks/ai/generate`, {
    method: "POST",
    headers: { Accept: "application/x-ndjson" },
    body: JSON.stringify(req),
  });

  if (!response.body || !response.headers.get("Content-Type")?.includes("ndjson")) {
    return (await response.json()) as AIGenerateResponse;
  }

  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let buffer = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (value) buffer += value;
    let newline = buffer.indexOf("\n");
    while (newline >= 0) {
      const raw = buffer.slice(0, newline).trim();
      buffer = buffer.slice(newline + 1);
      newline = buffer.indexOf("\n");
      if (!raw) continue;
      const line = JSON.parse(raw) as AIStreamLine;
      if (line.type === "result") return line.result;
      if (line.type === "error") throw aiStreamError(line.httpStatus, line.response);
      if (line.type !== "ping") onProgress?.(line);
    }
    if (done) break;
  }
  throw new NetworkError("The generation stream ended before its result");
}

/** The `ai` block of an AI-authored js check's config. */
export interface AICheckBlock {
  prompt?: string;
  contract?: string[];
  model?: string;
  generated_at?: string;
  repair?: AIRepairMode;
}

export function useAIContract(org: string) {
  return useMutation({
    mutationFn: (prompt: string) =>
      apiFetch<AIContractResponse>(`/api/v1/orgs/${org}/checks/ai/contract`, {
        method: "POST",
        body: JSON.stringify({ prompt }),
      }),
  });
}

export function useAIGenerate(org: string) {
  return useMutation({
    mutationFn: ({
      onProgress,
      ...req
    }: AIGenerateRequest & { onProgress?: (event: AIProgressEvent) => void }) =>
      streamAIGenerate(org, req, onProgress),
  });
}

/** The part of a js check's config a test run needs. */
export interface TestRunConfig {
  script: string;
  env?: Record<string, string>;
  /** Only the secrets the operator typed: stored ones never come back. */
  secrets?: Record<string, string>;
  /** Holds the run to these hosts, as the saved check (spec 2026-12-17-33). */
  allowedHosts?: string[];
}

export interface TestRunResponse {
  status: string;
  durationMs: number;
  message?: string;
  output?: Record<string, unknown>;
  steps: unknown[];
  screenshot?: { format: string; data: string };
}

/** Runs an unsaved js check once (spec 2026-11-17-04): nothing is stored. */
export function useTestRunCheck(org: string) {
  return useMutation({
    mutationFn: (config: TestRunConfig) =>
      apiFetch<TestRunResponse>(`/api/v1/orgs/${org}/checks/test-run`, {
        method: "POST",
        body: JSON.stringify({ type: "js", config }),
      }),
  });
}

/**
 * Proposes the `allowedHosts` of a js script (spec 2026-12-17-33): the hosts
 * it contacts, an env value's host as `env:KEY`. Nothing runs.
 */
export function useSuggestAllowedHosts(org: string) {
  return useMutation({
    mutationFn: (body: { script: string; env?: Record<string, string> }) =>
      apiFetch<{ allowedHosts: string[] }>(`/api/v1/orgs/${org}/checks/js/allowed-hosts`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
  });
}

/** Restore, approve or reject one version of a check. */
export function useCheckVersionAction(
  org: string,
  uid: string,
  action: "restore" | "approve" | "reject",
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (version: number) =>
      apiFetch<unknown>(
        `/api/v1/orgs/${org}/checks/${uid}/versions/${version}/${action}`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["check-versions", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["check-version-diff", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["check", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
    },
  });
}

export function useDeleteCheck(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/checks/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", "infinite", org] });
      // Symmetric with useCreateCheck: deleting the org's last check must
      // flip the dashboard back to the empty-org hero without waiting out
      // the stats query's own poll/TTL window (spec 2026-09-01-01).
      queryClient.invalidateQueries({ queryKey: ["check-stats", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

// Check Export/Import types
export interface ExportDocument {
  version: number;
  exportedAt: string;
  organization: string;
  checks: ExportCheck[];
}

export interface ExportCheck {
  name: string;
  slug: string;
  description?: string;
  type: string;
  config: Record<string, unknown>;
  regions?: string[];
  labels?: Record<string, string>;
  enabled: boolean;
  period?: string;
  group?: string;
  confirmationPeriodSeconds?: number;
  escalationThreshold?: number;
  recoveryPeriodSeconds?: number;
  reopenCooldownMultiplier?: number | null;
  flappingWindowSeconds?: number | null;
  flapBackoffFactor?: number | null;
  maxRecoveryMultiplier?: number | null;
}

export interface ImportResult {
  created: number;
  updated: number;
  skipped: number;
  errors: { index: number; slug: string; error: string }[];
}

/** Third-party import sources the convert endpoint accepts. */
export const CONVERT_SOURCES = [
  "gatus",
  "betterstack",
  "uptime-kuma",
  "uptimerobot",
  "pingdom",
  "chrome-recorder",
  "uptime-com",
] as const;
export type ConvertSource = (typeof CONVERT_SOURCES)[number];

/** One source item (or field) that could not be mapped faithfully. */
export interface ConversionWarning {
  item?: string;
  field?: string;
  message: string;
}

/** Response of POST /checks/import/convert: the apply shape + conversion info. */
export interface ConvertResult {
  source: string;
  converted: number;
  manifest: string;
  dryRun: boolean;
  created: number;
  updated: number;
  unmanaged: number;
  plan: { slug: string; action: string; reason?: string }[];
  errors: { index: number; slug: string; error: string }[];
  warnings: ConversionWarning[];
}

/**
 * Picks the Content-Type for an export document the user pasted or uploaded.
 * The server sniffs the first non-space byte too, but sending an accurate
 * header keeps a JSON body from being handed to the YAML branch (and vice
 * versa) — `application/json` forces the JSON parser server-side.
 */
function documentContentType(body: string): string {
  const trimmed = body.trimStart();
  return trimmed.startsWith("{") || trimmed.startsWith("[")
    ? "application/json"
    : "application/yaml";
}

// Check Export/Import hooks

/**
 * Converts a third-party monitoring configuration and applies it. The body is
 * the raw source payload (Gatus YAML / Uptime Kuma backup JSON) or, for Better
 * Stack, `{"token": "..."}` — the token is sent once and never stored client-
 * or server-side.
 */
export function useConvertChecks(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (params: {
      source: ConvertSource;
      body: string;
      dryRun?: boolean;
    }) =>
      apiFetch<ConvertResult>(
        `/api/v1/orgs/${org}/checks/import/convert?source=${encodeURIComponent(params.source)}${
          params.dryRun ? "&dryRun=true" : ""
        }`,
        {
          method: "POST",
          body: params.body,
        },
      ),
    onSuccess: (_, params) => {
      if (!params.dryRun) {
        queryClient.invalidateQueries({ queryKey: ["checks", org] });
        queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
      }
    },
  });
}

/**
 * Imports a native SolidPing export document. The body is sent as raw text so
 * the server-side parser decides the format: /checks/import accepts JSON *and*
 * YAML, and parsing client-side would silently narrow that to JSON only.
 */
export function useImportChecks(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (params: { body: string; dryRun?: boolean }) =>
      apiFetch<ImportResult>(
        `/api/v1/orgs/${org}/checks/import${params.dryRun ? "?dryRun=true" : ""}`,
        {
          method: "POST",
          body: params.body,
          headers: { "Content-Type": documentContentType(params.body) },
        },
      ),
    onSuccess: (_, params) => {
      if (!params.dryRun) {
        queryClient.invalidateQueries({ queryKey: ["checks", org] });
        queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
      }
    },
  });
}

// Check Group hooks
export function useCheckGroups(org: string) {
  return useQuery({
    queryKey: ["checkGroups", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: CheckGroup[] }>(
        `/api/v1/orgs/${org}/check-groups`,
      );
      return response.data || [];
    },
    enabled: !!org,
  });
}

export function useCheckGroup(
  org: string,
  uid: string,
  options?: {
    /**
     * Pass "always" when the consumer seeds local state from the response
     * once (e.g. the edit form): combined with `isFetchedAfterMount`, it
     * guarantees the seed comes from fresh data, not a stale cache entry.
     */
    refetchOnMount?: boolean | "always";
  },
) {
  return useQuery({
    queryKey: ["checkGroups", org, uid],
    queryFn: () =>
      apiFetch<CheckGroup>(`/api/v1/orgs/${org}/check-groups/${uid}`),
    enabled: !!org && !!uid,
    refetchOnMount: options?.refetchOnMount,
  });
}

export function useCreateCheckGroup(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateCheckGroupRequest) =>
      apiFetch<CheckGroup>(`/api/v1/orgs/${org}/check-groups`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
    },
  });
}

/** The slug a group created with this name and no slug would get right now. */
export interface CheckGroupSlugSuggestion {
  slug: string;
  /** The slug derived from the name, before any numeric suffix. */
  base: string;
  /** True when `base` is already used, so `slug` carries a -2, -3, ... suffix. */
  taken: boolean;
}

/**
 * Previews the slug the server will generate for a new group, so the New Group
 * dialogs can show it (with its suffix when taken) before the user clicks
 * Create. Lives under the ["checkGroups", org] key, so creating a group
 * refreshes it.
 */
export function useCheckGroupSlugSuggestion(org: string, name: string) {
  return useQuery({
    queryKey: ["checkGroups", org, "slugSuggestion", name],
    queryFn: () =>
      apiFetch<CheckGroupSlugSuggestion>(
        `/api/v1/orgs/${org}/check-groups/slug-suggestion`,
        { method: "POST", body: JSON.stringify({ name }) },
      ),
    enabled: !!org && name.trim() !== "",
  });
}

export function useUpdateCheckGroup(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateCheckGroupRequest) =>
      apiFetch<CheckGroup>(`/api/v1/orgs/${org}/check-groups/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
    },
  });
}

export function useDeleteCheckGroup(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/check-groups/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
      // Deleting a group re-homes its direct checks to ungrouped, so the
      // check-stats aggregates (the group rail's Ungrouped badge, issue
      // 1617) would otherwise lag up to their refetch interval.
      queryClient.invalidateQueries({ queryKey: ["check-stats", org] });
    },
  });
}

// Check Dependency types
export type DependencyKind = "hard" | "soft";
export interface CheckRef {
  uid: string;
  slug: string;
  name: string;
}
export interface DependencyEdge {
  uid: string;
  parentCheck: CheckRef;
  childCheck: CheckRef;
  kind: DependencyKind;
  description?: string;
}
// Soft configuration lint over a check's hard `dependsOn` edges
// (spec 2026-08-31-06). Advisory only — the API never rejects a write for it.
export type DependencyWarningCode = "CONFIRMATION_MARGIN_TOO_SHORT";
export interface DependencyWarning {
  code: DependencyWarningCode;
  dependencyUid: string;
  parentCheck: CheckRef;
  childConfirmationSeconds: number;
  recommendedConfirmationSeconds: number;
  /** English fallback from the API; the UI renders off `code` instead. */
  message: string;
}
export interface PerCheckDependencies {
  dependsOn: DependencyEdge[];
  dependedOnBy: DependencyEdge[];
  /** Always present on responses from a current server; optional so an older
   * one (or a cached payload) does not break the page. */
  warnings?: DependencyWarning[];
}
export interface GraphNode {
  uid: string;
  slug: string;
  name: string;
  /** Health fields from the graph endpoint (spec
   * specs/done/2026/12/2026-12-06-01-dependency-tree.md §"Additive JSON contract").
   * Optional so an older server (or a cached payload) does not break the
   * page — the canvas treats a missing status as "unknown". */
  status?: string;
  statusChangedAt?: string;
  type?: string;
  checkGroupUid?: string;
  enabled?: boolean;
  openIncident?: boolean;
  incidentRolledUp?: boolean;
}
export interface GraphEdge {
  uid: string;
  parentCheckUid: string;
  childCheckUid: string;
  kind: DependencyKind;
}
export interface GraphResponse {
  nodes: GraphNode[];
  edges: GraphEdge[];
}

// Check Dependency hooks
export function useCheckDependencies(
  org: string,
  checkUid: string | undefined,
) {
  return useQuery({
    queryKey: ["dependencies", org, checkUid],
    queryFn: async () => {
      const r = await apiFetch<{ data: PerCheckDependencies }>(
        `/api/v1/orgs/${org}/checks/${checkUid}/dependencies`,
      );
      return r.data;
    },
    enabled: !!org && !!checkUid,
  });
}

export function useCreateCheckDependency(org: string, checkUid: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: {
      parentCheckUid: string;
      kind: DependencyKind;
      description?: string;
    }) =>
      apiFetch<DependencyEdge>(
        `/api/v1/orgs/${org}/checks/${checkUid}/dependencies`,
        { method: "POST", body: JSON.stringify(body) },
      ),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["dependencies", org] });
      qc.invalidateQueries({ queryKey: ["dependencyGraph", org] });
    },
  });
}

export function useUpdateCheckDependency(org: string, checkUid: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (vars: {
      uid: string;
      kind?: DependencyKind;
      description?: string;
    }) =>
      apiFetch<DependencyEdge>(
        `/api/v1/orgs/${org}/checks/${checkUid}/dependencies/${vars.uid}`,
        {
          method: "PATCH",
          body: JSON.stringify({
            kind: vars.kind,
            description: vars.description,
          }),
        },
      ),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["dependencies", org] });
      qc.invalidateQueries({ queryKey: ["dependencyGraph", org] });
    },
  });
}

export function useDeleteCheckDependency(org: string, checkUid: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/checks/${checkUid}/dependencies/${uid}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["dependencies", org] });
      qc.invalidateQueries({ queryKey: ["dependencyGraph", org] });
    },
  });
}

export function useDependencyGraph(
  org: string,
  opts?: { enabled?: boolean; includeIsolated?: boolean },
) {
  return useQuery({
    // The includeIsolated variant is a different payload (edge-less checks
    // unioned in), so it gets its own cache entry; the legacy key stays for
    // the existing per-check call sites, which pass no options.
    queryKey: opts?.includeIsolated
      ? ["dependencyGraph", org, { includeIsolated: true }]
      : ["dependencyGraph", org],
    queryFn: async () => {
      const r = await apiFetch<{ data: GraphResponse }>(
        `/api/v1/orgs/${org}/dependencies${
          opts?.includeIsolated ? "?includeIsolated=true" : ""
        }`,
      );
      return r.data;
    },
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: 30_000,
  });
}

/**
 * fetchDependencyGraphMermaid returns the org dependency graph as Mermaid
 * flowchart code. The server renders it (?format=mermaid), the same text the
 * `sp checks deps graph --format mermaid` CLI prints.
 */
export async function fetchDependencyGraphMermaid(
  org: string,
  opts?: { includeIsolated?: boolean },
): Promise<string> {
  const params = new URLSearchParams({ format: "mermaid" });
  if (opts?.includeIsolated) params.set("includeIsolated", "true");
  const response = await apiFetchResponse(`/api/v1/orgs/${org}/dependencies?${params}`);
  return response.text();
}

// Results hooks
export function useResults(
  org: string,
  options?: {
    checkUid?: string;
    periodType?: string;
    periodStartAfter?: string;
    periodEndBefore?: string;
    region?: string;
    /** Comma-separated result statuses; "down" also matches timeout and error. */
    status?: string;
    with?: string;
    cursor?: string;
    size?: number;
    refetchInterval?: number;
    enabled?: boolean;
  },
) {
  const { refetchInterval, enabled = true, ...queryOptions } = options || {};
  return useQuery({
    queryKey: ["results", org, queryOptions],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options?.checkUid) params.set("checkUid", options.checkUid);
      if (options?.periodType) params.set("periodType", options.periodType);
      if (options?.periodStartAfter)
        params.set("periodStartAfter", options.periodStartAfter);
      if (options?.periodEndBefore)
        params.set("periodEndBefore", options.periodEndBefore);
      if (options?.region) params.set("region", options.region);
      if (options?.status) params.set("status", options.status);
      if (options?.with) params.set("with", options.with);
      if (options?.cursor) params.set("cursor", options.cursor);
      if (options?.size) params.set("limit", options.size.toString());
      const query = params.toString();
      const path = `/api/v1/orgs/${org}/results${query ? `?${query}` : ""}`;
      // Results pagination is cursor-only — no `total` (the results table is
      // the largest in the system; see wiki/api-specification/results-incidents.md).
      const response = await apiFetch<{
        data?: OrgResult[];
        pagination?: { cursor?: string; size?: number };
      }>(path);
      return {
        data: response.data || [],
        cursor: response.pagination?.cursor,
      };
    },
    enabled: !!org && enabled,
    refetchInterval,
  });
}

/**
 * Every raw result of a window, page after page, up to `maxResults` (spec
 * 2026-11-29-01): the archived individual rows feed the chart, which needs all
 * of them, and the results table. One query, one cache entry.
 */
export function useArchivedWindowResults(
  org: string,
  options: {
    checkUid: string;
    periodStartAfter?: string;
    periodEndBefore?: string;
    with?: string;
    pageSize: number;
    maxResults: number;
    enabled?: boolean;
  },
) {
  const { enabled = true, ...queryOptions } = options;
  return useQuery({
    queryKey: ["results-all", org, queryOptions],
    queryFn: async () => {
      const rows: OrgResult[] = [];
      let cursor: string | undefined;
      do {
        const params = new URLSearchParams();
        params.set("checkUid", options.checkUid);
        params.set("periodType", "raw");
        if (options.periodStartAfter)
          params.set("periodStartAfter", options.periodStartAfter);
        if (options.periodEndBefore)
          params.set("periodEndBefore", options.periodEndBefore);
        if (options.with) params.set("with", options.with);
        if (cursor) params.set("cursor", cursor);
        params.set("limit", options.pageSize.toString());
        const response = await apiFetch<{
          data?: OrgResult[];
          pagination?: { cursor?: string };
        }>(`/api/v1/orgs/${org}/results?${params.toString()}`);
        rows.push(...(response.data ?? []));
        cursor = response.pagination?.cursor;
        if (!response.data?.length) break;
      } while (cursor && rows.length < options.maxResults);

      return rows.slice(0, options.maxResults);
    },
    enabled: !!org && enabled,
  });
}

export function useResult(
  org: string,
  checkUid: string,
  resultUid: string,
  options?: { region?: string },
) {
  const region = options?.region;
  return useQuery<OrgResultDetail>({
    queryKey: ["result", org, checkUid, resultUid, region],
    queryFn: () => {
      const params = new URLSearchParams();
      if (region) params.set("region", region);
      const query = params.toString();
      return apiFetch<OrgResultDetail>(
        `/api/v1/orgs/${org}/checks/${checkUid}/results/${resultUid}${query ? `?${query}` : ""}`,
      );
    },
    enabled: !!org && !!checkUid && !!resultUid,
    staleTime: Infinity,
  });
}

/** Confirmed-outage (wall-clock) stats for one period. */
export interface CheckAvailabilityIncidents {
  count: number;
  longestSeconds?: number;
  averageSeconds?: number;
  totalDowntimeSeconds?: number;
}

/**
 * One period of server-measured availability. `availabilityPct` is `null` (and
 * `hasData` false) when the window has no countable probes — no data is not
 * 100%. `downtimeSeconds` is probe-time downtime; the `incidents` block is
 * confirmed-outage wall-clock time.
 */
export interface CheckAvailabilityPeriod {
  period: string;
  windowStart: string;
  windowEnd: string;
  monitoredSeconds: number;
  partial: boolean;
  hasData: boolean;
  totalChecks: number;
  successfulChecks: number;
  availabilityPct: number | null;
  /**
   * Share of the monitored time some region measured, in [0, 1], with no
   * region multiplier (specs 2026-09-25-02, 2026-11-08-05). null when nothing
   * was expected; absent on older servers.
   */
  coverage?: number | null;
  /** The part of monitoredSeconds nobody measured — neither up nor down. */
  unmeasuredSeconds?: number;
  /** Probe-time downtime over MEASURED time only. */
  downtimeSeconds: number;
  incidents: CheckAvailabilityIncidents;
}

export interface CheckAvailabilityResponse {
  data: CheckAvailabilityPeriod[];
}

/**
 * Fetches real per-period availability for one check from the server endpoint.
 * `periods` is a comma-separated token list (e.g. "today,7d,30d,365d"); the
 * server measures each window (probe-ratio availability + downtime + incident
 * block) so the client does no availability math.
 */
export function useCheckAvailability(
  org: string,
  checkUid: string,
  periods: string,
  options?: { tz?: string; refetchInterval?: number },
) {
  return useQuery<CheckAvailabilityResponse>({
    queryKey: ["checkAvailability", org, checkUid, periods, options?.tz],
    queryFn: () => {
      const params = new URLSearchParams({ periods });
      if (options?.tz) params.set("tz", options.tz);
      return apiFetch<CheckAvailabilityResponse>(
        `/api/v1/orgs/${org}/checks/${checkUid}/availability?${params.toString()}`,
      );
    },
    enabled: !!org && !!checkUid && !!periods,
    refetchInterval: options?.refetchInterval,
  });
}

/**
 * One cell of the chart availability strip. `availabilityPct` is `null` (and
 * `hasData` false) when the cell has no countable probes — no data is a distinct
 * third state, never a manufactured 100%. `status` is the SERVER's
 * classification (uptimebar.Classify), shared with the public status page, so
 * those two surfaces cannot paint identical numbers differently. The badge SVG
 * keeps its own four-tier scale on purpose — see `uptimebar.Classify`.
 */
export interface AvailabilityBucket {
  periodStart: string;
  periodEnd: string;
  hasData: boolean;
  availabilityPct: number | null;
  totalChecks: number;
  successfulChecks: number;
  status: "up" | "degraded" | "down" | "noData" | "maintenance";
  /** Mean response time of the cell's probes; absent when none carried one. */
  avgDurationMs?: number;
  /** Probes of the cell that ran during an active maintenance window, and how
   * many of them failed. Set only while the org excludes maintenance
   * (`availabilityExcludeMaintenance`, spec 2026-12-09-01); `totalChecks` /
   * `successfulChecks` / `availabilityPct` then already leave them out. */
  maintenanceChecks?: number;
  maintenanceFailures?: number;
}

export interface CheckAvailabilityBucketsResponse {
  data: AvailabilityBucket[];
  /** The EXACT [from, to) fold — not the sum of the cells, which are aligned
   * outward to bucket boundaries and can span more time than was requested. */
  window: AvailabilityBucket;
  bucketSeconds: number;
  windowStart: string;
  windowEnd: string;
  region?: string;
}

export interface AvailabilityBucketsQuery {
  /** RFC3339 window start. */
  from: string;
  /** RFC3339 window end. */
  to: string;
  /** Cell width in seconds; must be a whole multiple of 3600 (see
   * `@/lib/availability-strip`). Omitted lets the server choose. */
  bucketSeconds?: number;
  /** Single probe region, or undefined to sum across every region. */
  region?: string;
}

/**
 * Fetches bucketed availability for one check over an arbitrary window — the
 * data behind the chart's availability strip.
 *
 * Deliberately server-side: deriving cells from the chart's already-fetched rows
 * would duplicate the counting rules (lifecycle markers and abandoned attempts
 * out of both numerator and denominator, warning counts as up) and drift from
 * the availability table sitting right below the chart.
 */
export function useCheckAvailabilityBuckets(
  org: string,
  checkUid: string,
  query: AvailabilityBucketsQuery,
  options?: { refetchInterval?: number; enabled?: boolean },
) {
  return useQuery<CheckAvailabilityBucketsResponse>({
    queryKey: [
      "checkAvailabilityBuckets",
      org,
      checkUid,
      query.from,
      query.to,
      query.bucketSeconds ?? null,
      query.region ?? null,
    ],
    queryFn: () => {
      const params = new URLSearchParams({ from: query.from, to: query.to });
      if (query.bucketSeconds)
        params.set("bucket", `${Math.round(query.bucketSeconds / 3600)}h`);
      if (query.region) params.set("region", query.region);
      return apiFetch<CheckAvailabilityBucketsResponse>(
        `/api/v1/orgs/${org}/checks/${checkUid}/availability/buckets?${params.toString()}`,
      );
    },
    enabled:
      (options?.enabled ?? true) &&
      !!org &&
      !!checkUid &&
      !!query.from &&
      !!query.to,
    refetchInterval: options?.refetchInterval,
  });
}

export interface OrgAvailabilityBucketsResponse {
  data: Record<
    string,
    { buckets: AvailabilityBucket[]; latestDurationMs?: number }
  >;
  bucketSeconds: number;
  windowStart: string;
  windowEnd: string;
}

/** The window of the dashboard strips: what every per-page request shares. */
export interface OrgAvailabilityBucketsWindow {
  from: string;
  to: string;
  bucketSeconds: number;
}

/**
 * Query key of one strips request: the org, the window, and the UIDs of one
 * page of checks. Keyed per page so loading page 3 leaves the cache entries
 * (and the polling) of pages 1 and 2 untouched.
 */
export function orgAvailabilityBucketsKey(
  org: string,
  checkUids: string[],
  query: OrgAvailabilityBucketsWindow,
) {
  return [
    "orgAvailabilityBuckets",
    org,
    checkUids.join(","),
    query.from,
    query.to,
    query.bucketSeconds,
  ] as const;
}

/**
 * Merges the per-page strips requests into one view. Module-level, so its
 * identity is stable and react-query only recomputes it when a page changes.
 */
function combineOrgAvailabilityBuckets(
  results: Array<UseQueryResult<OrgAvailabilityBucketsResponse>>,
) {
  return {
    data: Object.assign(
      {},
      ...results.map((r) => r.data?.data ?? {}),
    ) as OrgAvailabilityBucketsResponse["data"],
    isRefetching: results.some((r) => r.isRefetching),
    dataUpdatedAt: Math.max(0, ...results.map((r) => r.dataUpdatedAt || 0)),
    refetch: () => {
      for (const r of results) void r.refetch();
    },
  };
}

/**
 * Bucketed availability of the dashboard strips, one request per page of
 * checks (spec 2026-12-18-10): GET /availability/buckets takes at most 100
 * check UIDs, and the dashboard list loads 50 checks a page. Server-side
 * because the trailing day lives in raw rows that the hour-tier results query
 * never returns. The returned `data` merges every page.
 */
export function useOrgAvailabilityBucketsPages(
  org: string,
  uidPages: string[][],
  query: OrgAvailabilityBucketsWindow,
  options?: { refetchInterval?: number; enabled?: boolean },
) {
  return useQueries({
    queries: uidPages.map((checkUids) => ({
      queryKey: orgAvailabilityBucketsKey(org, checkUids, query),
      queryFn: () => {
        const params = new URLSearchParams({
          from: query.from,
          to: query.to,
          bucket: String(query.bucketSeconds),
          checks: checkUids.join(","),
        });
        return apiFetch<OrgAvailabilityBucketsResponse>(
          `/api/v1/orgs/${org}/availability/buckets?${params.toString()}`,
        );
      },
      enabled:
        (options?.enabled ?? true) && !!org && checkUids.length > 0 && !!query.from,
      refetchInterval: options?.refetchInterval,
    })),
    combine: combineOrgAvailabilityBuckets,
  });
}

/** The per-query slice of `useAllResults`/`useResultTiers` options — everything
 * that lands in the react-query key and on the wire. `refetchInterval` is
 * deliberately NOT part of it: it is a client-side scheduling concern, and
 * folding it into the key would split the cache between two callers that
 * request the same data at different cadences. */
export interface ResultsQueryOptions {
  checkUid?: string;
  periodType?: string;
  periodStartAfter?: string;
  periodEndBefore?: string;
  with?: string;
  size?: number;
}

/** Follows result cursors until exhausted, returning every row in the window.
 * Shared by `useAllResults` and by each tier of `useResultTiers` so both walk
 * pages identically. */
async function fetchAllResultPages(
  org: string,
  options: ResultsQueryOptions,
): Promise<OrgResult[]> {
  const allData: OrgResult[] = [];
  let cursor: string | undefined;
  const pageSize = options.size ?? 100;

  do {
    const params = new URLSearchParams();
    if (options.checkUid) params.set("checkUid", options.checkUid);
    if (options.periodType) params.set("periodType", options.periodType);
    if (options.periodStartAfter)
      params.set("periodStartAfter", options.periodStartAfter);
    if (options.periodEndBefore)
      params.set("periodEndBefore", options.periodEndBefore);
    if (options.with) params.set("with", options.with);
    if (cursor) params.set("cursor", cursor);
    params.set("limit", pageSize.toString());
    const query = params.toString();
    const path = `/api/v1/orgs/${org}/results${query ? `?${query}` : ""}`;
    const response = await apiFetch<{
      data?: OrgResult[];
      pagination?: CursorPagination;
    }>(path);
    if (response.data) allData.push(...response.data);
    cursor = response.pagination?.cursor;
  } while (cursor);

  return allData;
}

/** Refreshes one tier's window: only the rows newer than those already held for
 * it, or for the same window a minute earlier (see `lib/result-delta.ts`), and
 * the whole window when nothing usable is held. */
async function fetchResultTier(
  queryClient: QueryClient,
  org: string,
  tier: ResultsQueryOptions,
): Promise<LoadedWindow<OrgResult>> {
  const now = Date.now();
  const held: HeldWindow<OrgResult>[] = [];
  for (const query of queryClient
    .getQueryCache()
    .findAll({ queryKey: ["allResults", org] })) {
    const window = query.queryKey[2] as ResultsQueryOptions | undefined;
    const loaded = query.state.data as LoadedWindow<OrgResult> | undefined;
    if (
      loaded &&
      window &&
      window.checkUid === tier.checkUid &&
      window.periodType === tier.periodType &&
      window.with === tier.with
    ) {
      held.push({ ...loaded, window, updatedAt: query.state.dataUpdatedAt });
    }
  }

  const plan = planDelta(held, tier, now);
  if (plan) {
    const delta = await fetchAllResultPages(org, {
      ...tier,
      periodStartAfter: plan.from,
    });
    const refreshed = applyDelta(plan, delta);
    if (refreshed) return refreshed;
  }

  return { data: await fetchAllResultPages(org, tier), loadedAt: now };
}

/**
 * Fetches all result pages by following cursors until exhausted, as ONE query.
 *
 * @deprecated Retained deliberately, with no in-repo callers. Every caller moved
 * to `useResultTiers` when spec 2026-08-22-04 split the chart fetch at the
 * raw/rollup boundary; a single query naming both sides matches neither partial
 * index on `results` and sequentially scans the largest table in the system. Use
 * this only for a genuinely single-tier window (or none at all) — if you are
 * about to pass `periodType: "raw,hour"`, you want `useResultTiers` instead.
 */
export function useAllResults(
  org: string,
  options?: ResultsQueryOptions & { refetchInterval?: number },
) {
  const { refetchInterval, ...queryOptions } = options || {};
  return useQuery({
    queryKey: ["allResults", org, queryOptions],
    queryFn: async () => ({
      data: await fetchAllResultPages(org, queryOptions),
    }),
    enabled: !!org,
    refetchInterval,
  });
}

/**
 * Runs one `useAllResults`-shaped paginated walk per aggregation tier, **in
 * parallel**, and merges the pages back into the single descending sequence a
 * combined query would have returned.
 *
 * The tiers exist because the two indexes on `results` are partial and split on
 * `period_type = 'raw'`: a query asking for `raw` and a rollup tier at once is
 * satisfied by neither and can only be answered by a sequential scan of the
 * largest table in the system (spec 2026-08-22-04). Callers build the tier list
 * with `chartFetchParams`.
 *
 * Each tier gets the SAME `["allResults", org, {...}]` key shape `useAllResults`
 * uses, so a second caller passing the same tier list (the check-detail route,
 * which derives its region set and duration stats from the chart's window)
 * remains a react-query cache hit rather than a second round of HTTP requests.
 */
export function useResultTiers(
  org: string,
  tiers: ResultsQueryOptions[],
  options?: { refetchInterval?: number; enabled?: boolean },
) {
  const queryClient = useQueryClient();
  const queries = useQueries({
    queries: tiers.map((tier) => ({
      queryKey: ["allResults", org, tier],
      queryFn: () => fetchResultTier(queryClient, org, tier),
      // `enabled` lets a caller hold a pass back until the data its window
      // depends on exists — see useChartWindowResults, where firing the raw
      // pass before the rollup pass resolves would request the full window,
      // which is the whole cost this indirection removes.
      enabled: !!org && (options?.enabled ?? true),
      refetchInterval: options?.refetchInterval,
    })),
  });

  // A single string dependency, not a spread array: the tier count changes when
  // the user switches range (a month view has a rollup tier, an hour view does
  // not) and a variable-length deps array is a hook-rules violation.
  //
  // The signature must name EVERY input that changes which rows belong in the
  // merge — org and checkUid included. Navigating from one check to another
  // while this component stays mounted swaps the query keys but, until either
  // tier resolves, leaves `dataUpdatedAt` at 0 on both; with an identical window
  // a signature built from the window alone would be unchanged and the memo
  // would hand back the PREVIOUS check's rows. The chart hides that behind its
  // own isLoading, but the check-detail route feeds this straight into
  // observedRegions with no such guard, so the region chips would briefly show
  // the wrong check's regions.
  const signature = [
    org,
    ...tiers.map(
      (t) =>
        `${t.checkUid ?? ""}#${t.periodType}@${t.periodStartAfter}~${
          t.periodEndBefore ?? ""
        }+${t.with ?? ""}:${t.size ?? ""}`,
    ),
    ...queries.map((q) => q.dataUpdatedAt),
  ].join("|");

  const data = useMemo(
    () => ({ data: mergeResultTiers(queries.map((q) => q.data?.data)) }),
    // Re-merge whenever a tier resolves or the tier plan itself changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [signature],
  );

  return {
    data,
    isLoading: queries.some((q) => q.isLoading),
    isFetching: queries.some((q) => q.isFetching),
    error: queries.find((q) => q.error)?.error ?? null,
    /** True while this pass has not settled — broader than `isLoading`,
     * which in react-query v5 is `isPending && isFetching` and so reads
     * `false` for a query that is disabled (held back by `enabled`) or has
     * not started fetching yet, even though it plainly has not resolved.
     * `[].some(...)` is also vacuously `false`, so a tier list that has not
     * been populated yet must not be mistaken for "settled" either — the
     * `tiers.length > 0 && queries.length === 0` guard exists for that,
     * even though with `useQueries` mapping 1:1 over `tiers` it can never
     * actually diverge from `queries.some(...)` today. */
    isPending:
      queries.some((q) => q.isPending) ||
      (tiers.length > 0 && queries.length === 0),
  };
}

/** How often pass 1 re-runs. A closed rollup bucket never changes, so the only
 * reason to refetch is that a NEW bucket closed — which happens at the finest
 * rollup width, one hour. Re-downloading a month of settled buckets every 60 s
 * (what the single-pass chart did) is pure waste, and it is where most of the
 * steady-state cost of an open dashboard went. */
const ROLLUP_REFETCH_MS = 60 * 60_000;

/**
 * The chart's window, fetched as TWO passes instead of one blocked render
 * (spec 2026-08-22-07).
 *
 * Pass 1 asks for the rollup tier over the whole window and resolves in one
 * round-trip; the chart is interactive from that alone. Pass 2 then asks for
 * raw over only the SEAM — the span between the newest bucket pass 1 returned
 * and now — and merges into the same series. On a 30-day view of a 1-minute
 * check that turns ~4 320 raw points across five sequential round-trips into
 * ~180 in one, without losing the chart's right-hand edge (the open bucket the
 * aggregator has not rolled up yet).
 *
 * The data dependency is what makes this two passes rather than two parallel
 * fetches, and it is also what makes it correct when the aggregator lags: the
 * seam is derived from pass 1's rows, so it widens on its own exactly when
 * rollups fall behind (see rawSeamStart).
 *
 * Both the chart and the check-detail route call this with the same arguments,
 * so they share one set of react-query keys and the route stays a cache hit
 * rather than a second round of HTTP requests.
 *
 * `isLoading` is pass 1 ONLY — the skeleton belongs to the first render, not to
 * the raw merge. A pass-2 failure surfaces as `rawError` and leaves the pass-1
 * data on screen.
 */
export function useChartWindowResults(
  org: string,
  checkUid: string,
  window: {
    timeRange: TimeRange;
    periodMs?: number;
    zoom?: ZoomWindow;
    /** Anchor for an unzoomed window start; lets a caller slide it on a tick. */
    now?: number;
  },
  options?: { rawRefetchInterval?: number; withMetrics?: boolean },
) {
  const { timeRange, periodMs, zoom, now } = window;
  // Metrics are a blob field the default chart plan never requests (spec
  // 2026-08-22-04 §3). Only the Timing view asks for them, with its own keys.
  const withMetrics = options?.withMetrics ?? false;
  const withFields = (tier: ChartTierFetch): ChartTierFetch =>
    withMetrics ? { ...tier, with: `${tier.with},metrics` } : tier;
  const zoomFrom = zoom?.from;
  const zoomTo = zoom?.to;

  // Resolve the window ONCE for both passes. An unzoomed start is
  // startOfMinute(now), and pass 2's plan is rebuilt when pass 1 settles — so
  // re-deriving it per pass would let a minute tick land the two tiers on
  // windows that disagree, and split the raw key between this hook's two call
  // sites (the chart and the check-detail route) into two HTTP requests where
  // there should be one cache hit.
  const bounds = useMemo(
    () => chartWindowBounds(timeRange, zoom, now),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- zoom is derived from zoomFrom/zoomTo
    [timeRange, zoomFrom, zoomTo, now],
  );
  // Same dependencies as `bounds`, so both are anchored at the same moment.
  const windowEnd = useMemo(
    () => chartWindowEnd(zoom, now),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- same dependencies as `bounds`, see above
    [timeRange, zoomFrom, zoomTo, now],
  );

  // Pass 1 — rollups over the whole window. Empty for a range where raw IS the
  // tier (hour, or a day view of a check slower than 5 min): there is nothing
  // to narrow raw against, so it stays the full window.
  const rollupTier = chartRollupTier(timeRange, periodMs, zoom);
  const hasRollupTier = rollupTier !== "";
  const rollupTiers = useMemo(
    () =>
      hasRollupTier
        ? [
            {
              checkUid,
              ...withFields(chartFetchParamsForWindow(bounds, rollupTier)[0]),
            },
          ]
        : [],
    // eslint-disable-next-line react-hooks/exhaustive-deps -- withFields is derived from withMetrics
    [hasRollupTier, rollupTier, bounds, checkUid, withMetrics],
  );
  const rollup = useResultTiers(org, rollupTiers, {
    refetchInterval: ROLLUP_REFETCH_MS,
  });

  const rollupRows = rollup.data.data;
  // A past window whose hourly rollups are all archived is read raw from the
  // archive (spec 2026-11-28-02): the rollup fallback of chartRollupTier no
  // longer applies, so the raw plan below spans the window.
  const rollupArchived =
    hasRollupTier &&
    rollupRows.length > 0 &&
    rollupRows.every((row) => row.archived === true);
  const rawPlanTier = rollupArchived
    ? chartRollupTier(timeRange, periodMs, zoom, undefined, true)
    : rollupTier;
  const seamStart = useMemo(
    () =>
      rawPlanTier === "" ? undefined : rawSeamStart(rollupRows, windowEnd),
    [rollupRows, rawPlanTier, windowEnd],
  );

  // Pass 2 — raw over the seam. Held back until pass 1 has settled, because a
  // raw query issued before the seam is known would span the full window; once
  // pass 1 has settled with NO rows (a check younger than one rollup bucket)
  // raw covers the window, up to the 30 days rawSeamStart allows.
  const rawTiers = useMemo(() => {
    const plan = chartFetchParamsForWindow(bounds, rawPlanTier, seamStart);

    return [{ checkUid, ...withFields(plan[plan.length - 1]) }];
    // eslint-disable-next-line react-hooks/exhaustive-deps -- withFields is derived from withMetrics
  }, [checkUid, bounds, rawPlanTier, seamStart, withMetrics]);
  const raw = useResultTiers(org, rawTiers, {
    refetchInterval: options?.rawRefetchInterval,
    enabled: !hasRollupTier || !rollup.isLoading,
  });

  const rollupData = rollup.data.data;
  const rawData = raw.data.data;
  const rawFromArchive = rollupArchived && rawPlanTier === "";
  const data = useMemo(
    () => ({
      // Once the archive's raw rows are in, they replace the hourly rollups
      // they were compacted into: both would draw the same period twice.
      data:
        rawFromArchive && rawData.length > 0
          ? rawData
          : mergeResultTiers<OrgResult>([rollupData, rawData]),
    }),
    [rollupData, rawData, rawFromArchive],
  );

  return {
    data,
    /** The rollup rows of pass 1, with their `archived` flag and `totalChecks`. */
    rollupRows,
    // Pass 1 only. When raw IS the tier there is no pass 1, so raw's own
    // loading state is the first render's.
    isLoading: hasRollupTier ? rollup.isLoading : raw.isLoading,
    isFetching: rollup.isFetching || raw.isFetching,
    error: rollup.error,
    /** Pass 2's failure. Deliberately separate: the chart must stay usable on
     * pass-1 data and surface this without discarding what is drawn. */
    rawError: raw.error,
    /** True while the seam has not arrived yet — the progressive-render phase. */
    rawPending: raw.isLoading,
    /**
     * True when no rows have merged yet AND at least one pass has not
     * settled. Distinct from `isLoading` (pass 1 only) and `rawPending`
     * (pass 2's own `isLoading`, which reads `false` while pass 2 is
     * disabled/held back behind pass 1): a caller that renders a terminal
     * "no data" state off `chartData.length === 0` must gate it on THIS
     * flag instead, or it flashes that message during the window between
     * pass 1 settling empty and pass 2 (now enabled) actually resolving —
     * see spec 2026-08-25-03. Once both passes have genuinely settled with
     * nothing, this is `false` and the empty state is honest.
     */
    isEmptyPending:
      data.data.length === 0 && (rollup.isPending || raw.isPending),
  };
}

// Incidents hooks
export function useIncidents(
  org: string,
  options?: {
    // "acked" / "snoozed" are derived states the backend translates to
    // active + filter; the frontend just passes the literal through.
    state?: "active" | "resolved" | "acked" | "snoozed";
    // Comma-separated incident kinds ("check", "degraded", "slo_burn").
    // Part of the query key, so switching it refetches.
    kind?: string;
    checkUid?: string;
    since?: string;
    until?: string;
    cursor?: string;
    size?: number;
    with?: string;
    hideSuppressed?: boolean;
    causedByIncidentUid?: string;
    refetchInterval?: number;
    // Lets a caller gate the query on data that isn't ready yet — e.g. the
    // check detail page must wait for useCheck to resolve check.uid (the
    // route param may be a slug) before firing the incidents query, so the
    // wire request always carries a UID and never a slug (issue #127).
    // Defaults to true so existing callers are unaffected.
    enabled?: boolean;
  },
) {
  const { refetchInterval, enabled, ...queryOptions } = options || {};
  return useQuery({
    queryKey: ["incidents", org, queryOptions],
    refetchInterval,
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options?.state) params.set("state", options.state);
      if (options?.kind) params.set("kind", options.kind);
      if (options?.checkUid) params.set("checkUid", options.checkUid);
      if (options?.since) params.set("since", options.since);
      if (options?.until) params.set("until", options.until);
      if (options?.cursor) params.set("cursor", options.cursor);
      if (options?.size) params.set("limit", options.size.toString());
      if (options?.with) params.set("with", options.with);
      if (options?.hideSuppressed) params.set("hideSuppressed", "true");
      if (options?.causedByIncidentUid)
        params.set("causedByIncidentUid", options.causedByIncidentUid);
      const query = params.toString();
      const path = `/api/v1/orgs/${org}/incidents${query ? `?${query}` : ""}`;
      const response = await apiFetch<{
        data?: IncidentDetail[];
        pagination?: CursorPagination;
      }>(path);
      return {
        data: response.data || [],
        cursor: response.pagination?.cursor,
        total: response.pagination?.total,
      };
    },
    enabled: (enabled ?? true) && !!org,
  });
}

export type InsightsPeriod = "7d" | "30d" | "90d";

export interface InsightsDuration {
  medianSeconds: number | null;
  p90Seconds: number | null;
  sampleCount: number;
}

export interface InsightsResolution {
  count: number;
  medianSeconds: number | null;
  p90Seconds: number | null;
}

export interface IncidentInsights {
  period: InsightsPeriod;
  truncated: boolean;
  summary: {
    incidentCount: number;
    pagedCount: number;
    acknowledgedCount: number;
    ackRate: number;
    timeToAcknowledge: InsightsDuration;
    timeToResolve: InsightsDuration;
    byResolution: {
      auto: InsightsResolution;
      manual: InsightsResolution;
      other: InsightsResolution;
    };
  };
  checks: {
    checkUid: string;
    checkName: string;
    checkSlug: string;
    incidentCount: number;
    downtimeSeconds: number;
    relapseCount: number;
    lastIncidentAt: string | null;
  }[];
}

export function useIncidentInsights(org: string, period: InsightsPeriod) {
  return useQuery({
    queryKey: ["incident-insights", org, period],
    queryFn: () =>
      apiFetch<IncidentInsights>(
        `/api/v1/orgs/${org}/incidents/insights?period=${period}`,
      ),
    enabled: !!org,
  });
}

export function useIncident(org: string, uid: string) {
  return useQuery({
    queryKey: ["incident", org, uid],
    queryFn: () =>
      apiFetch<IncidentDetail>(`/api/v1/orgs/${org}/incidents/${uid}`),
    enabled: !!org && !!uid,
  });
}

interface IncidentMutationVars {
  uid: string;
  body?: Record<string, unknown>;
}

function useIncidentAction<TVars extends IncidentMutationVars>(
  org: string,
  path: (uid: string) => string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (vars: TVars) =>
      apiFetch<IncidentDetail>(path(vars.uid), {
        method: "POST",
        body: vars.body ? JSON.stringify(vars.body) : undefined,
        headers: vars.body ? { "Content-Type": "application/json" } : undefined,
      }),
    onSuccess: (_, vars) => {
      queryClient.invalidateQueries({ queryKey: ["incidents", org] });
      queryClient.invalidateQueries({ queryKey: ["incident", org, vars.uid] });
      // A publication's `stale` flag and state follow its incident.
      queryClient.invalidateQueries({
        queryKey: ["incidentPublicationsForIncident", org, vars.uid],
      });
      queryClient.invalidateQueries({ queryKey: ["incidentPublications", org] });
    },
  });
}

export function useAcknowledgeIncident(org: string) {
  return useIncidentAction<{ uid: string; body?: { note?: string } }>(
    org,
    (uid) => `/api/v1/orgs/${org}/incidents/${uid}/ack`,
  );
}

export function useUnacknowledgeIncident(org: string) {
  return useIncidentAction<{ uid: string }>(
    org,
    (uid) => `/api/v1/orgs/${org}/incidents/${uid}/unack`,
  );
}

export function useSnoozeIncident(org: string) {
  return useIncidentAction<{
    uid: string;
    body: { duration?: string; until?: string; reason?: string };
  }>(org, (uid) => `/api/v1/orgs/${org}/incidents/${uid}/snooze`);
}

export function useUnsnoozeIncident(org: string) {
  return useIncidentAction<{ uid: string }>(
    org,
    (uid) => `/api/v1/orgs/${org}/incidents/${uid}/unsnooze`,
  );
}

export function useResolveIncident(org: string) {
  return useIncidentAction<{ uid: string; body?: { note?: string } }>(
    org,
    (uid) => `/api/v1/orgs/${org}/incidents/${uid}/resolve`,
  );
}

export interface DeclareIncidentInput {
  title: string;
  severity?: "critical" | "major" | "minor";
  description?: string;
  /** Checks the incident covers (UIDs or slugs). */
  checks?: string[];
  /** Check groups the incident covers (UIDs or slugs). */
  checkGroups?: string[];
}

/** One check or check group a declared incident covers (spec 2026-12-07-01). */
export interface IncidentTarget {
  /** Addresses the target for removal. */
  uid: string;
  checkUid?: string;
  checkSlug?: string;
  checkName?: string;
  checkGroupUid?: string;
  checkGroupSlug?: string;
  checkGroupName?: string;
}

/** useDeclareIncident opens an incident by hand (POST /incidents). */
export function useDeclareIncident(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: DeclareIncidentInput) =>
      apiFetch<IncidentDetail>(`/api/v1/orgs/${org}/incidents`, {
        method: "POST",
        body: JSON.stringify(body),
        headers: { "Content-Type": "application/json" },
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["incidents", org] });
    },
  });
}

function invalidateIncident(
  queryClient: ReturnType<typeof useQueryClient>,
  org: string,
  uid: string,
) {
  queryClient.invalidateQueries({ queryKey: ["incidents", org] });
  queryClient.invalidateQueries({ queryKey: ["incident", org, uid] });
  queryClient.invalidateQueries({ queryKey: ["events", org] });
}

/** useAddIncidentTargets adds checks and groups to an open declared incident. */
export function useAddIncidentTargets(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (vars: { uid: string; checks?: string[]; checkGroups?: string[] }) =>
      apiFetch<IncidentDetail>(`/api/v1/orgs/${org}/incidents/${vars.uid}/targets`, {
        method: "POST",
        body: JSON.stringify({ checks: vars.checks, checkGroups: vars.checkGroups }),
        headers: { "Content-Type": "application/json" },
      }),
    onSuccess: (_, vars) => invalidateIncident(queryClient, org, vars.uid),
  });
}

/** useRemoveIncidentTarget removes one target of an open declared incident. */
export function useRemoveIncidentTarget(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (vars: { uid: string; targetUid: string }) =>
      apiFetch<IncidentDetail>(
        `/api/v1/orgs/${org}/incidents/${vars.uid}/targets/${vars.targetUid}`,
        { method: "DELETE" },
      ),
    onSuccess: (_, vars) => invalidateIncident(queryClient, org, vars.uid),
  });
}

// useSavePostmortem replaces an incident's markdown post-mortem
// (spec 2026-11-29-04).
export function useSavePostmortem(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (vars: { uid: string; postmortem: string }) =>
      apiFetch<IncidentDetail>(`/api/v1/orgs/${org}/incidents/${vars.uid}/postmortem`, {
        method: "PUT",
        body: JSON.stringify({ postmortem: vars.postmortem }),
        headers: { "Content-Type": "application/json" },
      }),
    onSuccess: (_, vars) => {
      queryClient.invalidateQueries({ queryKey: ["incident", org, vars.uid] });
      queryClient.invalidateQueries({ queryKey: ["events", org] });
    },
  });
}

// useDraftPostmortem drafts a resolved incident's post-mortem from its
// timeline; an existing one is returned untouched.
export function useDraftPostmortem(org: string) {
  return useIncidentAction<{ uid: string }>(
    org,
    (uid) => `/api/v1/orgs/${org}/incidents/${uid}/postmortem/draft`,
  );
}

// useAddComment appends a free-text comment to an incident's timeline. The new
// comment surfaces through the events query, so we invalidate it on success;
// the live events subscription covers Slack- and remote-authored comments too.
export function useAddComment(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (vars: { uid: string; text: string }) =>
      apiFetch<Event>(`/api/v1/orgs/${org}/incidents/${vars.uid}/comments`, {
        method: "POST",
        body: JSON.stringify({ text: vars.text }),
        headers: { "Content-Type": "application/json" },
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["events", org] });
    },
  });
}

// Events hooks
export function useEvents(
  org: string,
  options?: {
    checkUid?: string;
    incidentUid?: string;
    eventType?: string;
    cursor?: string;
    size?: number;
    refetchInterval?: number;
    /** False holds the query (e.g. until its filter is known). */
    enabled?: boolean;
  },
) {
  const { refetchInterval, enabled = true, ...queryOptions } = options || {};
  return useQuery({
    queryKey: ["events", org, queryOptions],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options?.checkUid) params.set("checkUid", options.checkUid);
      if (options?.incidentUid) params.set("incidentUid", options.incidentUid);
      if (options?.eventType) params.set("eventType", options.eventType);
      if (options?.cursor) params.set("cursor", options.cursor);
      if (options?.size) params.set("limit", options.size.toString());
      const query = params.toString();
      const path = `/api/v1/orgs/${org}/events${query ? `?${query}` : ""}`;
      const response = await apiFetch<{
        data?: Event[];
        pagination?: CursorPagination;
      }>(path);
      return {
        data: response.data || [],
        cursor: response.pagination?.cursor,
        total: response.pagination?.total,
      };
    },
    enabled: !!org && enabled,
    refetchInterval,
  });
}

/**
 * useAuditEvents is the org Audit page's reader.
 *
 * Distinct from useEvents rather than another pile of optional arguments on
 * it: this one drives a page whose whole job is filtering, so its inputs are
 * required-shaped (family, actor, time window, cursor) and its query key is
 * built from all of them. Sharing useEvents would mean every dashboard feed
 * re-fetching whenever the audit page's filters moved.
 */
export function useAuditEvents(
  org: string,
  options: {
    family?: string;
    actorUserUid?: string;
    targetType?: string;
    /**
     * Free-text target match: an exact object UID, or a case-insensitive
     * substring of the target name captured on the event. Sent as `target`,
     * which is the API's free-text parameter — `targetUid` is the separate,
     * exact-match one.
     */
    target?: string;
    /**
     * Client address. The API honours this for org admins/owners only and
     * silently ignores it otherwise, so a non-admin cannot use it as an
     * oracle for a column they are not allowed to read.
     */
    sourceIp?: string;
    /**
     * Window size in hours, not an absolute timestamp: the caller must not
     * compute `Date.now()` during render (it is impure, and it would also make
     * the query key drift on every re-render). The instant is resolved here,
     * when the request is actually made.
     */
    sinceHours?: number;
    cursor?: string;
    size?: number;
  },
) {
  return useQuery({
    queryKey: ["audit-events", org, options],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options.family) params.set("type", options.family);
      if (options.actorUserUid)
        params.set("actorUserUid", options.actorUserUid);
      if (options.targetType) params.set("targetType", options.targetType);
      if (options.target) params.set("target", options.target);
      if (options.sourceIp) params.set("sourceIp", options.sourceIp);
      if (options.sinceHours) {
        params.set(
          "since",
          new Date(Date.now() - options.sinceHours * 3600_000).toISOString(),
        );
      }
      if (options.cursor) params.set("cursor", options.cursor);
      params.set("limit", String(options.size ?? 50));
      const path = `/api/v1/orgs/${org}/events?${params.toString()}`;
      const response = await apiFetch<{
        data?: Event[];
        pagination?: CursorPagination;
      }>(path);
      return {
        data: response.data || [],
        cursor: response.pagination?.cursor,
      };
    },
    enabled: !!org,
  });
}

// Incident Notification types and hooks

export interface IncidentNotificationUser {
  uid: string;
  name: string;
}

export interface IncidentNotificationConnection {
  uid: string;
  name: string;
  type: string;
}

export interface IncidentNotificationIncident {
  uid: string;
  title: string;
  state: "active" | "resolved";
  startedAt: string;
}

/** Structured per-attempt delivery artifacts captured by the channel sender
 * (webhook today; other channels fill what they can). Every field is optional;
 * the whole object is absent for pre-feature rows and channels that produce no
 * artifacts. Secrets (signing secret, auth headers, URL credentials) are never
 * present — they are stripped server-side before persistence. */
export interface NotificationDeliveryDetails {
  httpStatusCode?: number;
  requestUrl?: string;
  requestBody?: string;
  responseBody?: string;
  durationMs?: number;
  responseHeaders?: Record<string, string>;
}

export interface IncidentNotification {
  uid: string;
  incidentUid: string;
  eventType: string;
  source: string;
  stepUid?: string;
  repeatIndex?: number;
  channelType: string;
  status: "pending" | "sent" | "failed" | "cancelled" | "skipped";
  skipReason?: string;
  error?: string;
  messageId?: string;
  createdAt: string;
  sentAt?: string;
  failedAt?: string;
  cancelledAt?: string;
  jobUid?: string;
  deliveryDetails?: NotificationDeliveryDetails;
  user: IncidentNotificationUser | null;
  connection: IncidentNotificationConnection | null;
  incident?: IncidentNotificationIncident;
}

export function useIncidentNotifications(
  org: string,
  incidentUid: string,
  options?: {
    status?: string;
    limit?: number;
  },
) {
  return useQuery({
    queryKey: ["incidentNotifications", org, incidentUid, options],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options?.status) params.set("status", options.status);
      if (options?.limit) params.set("limit", options.limit.toString());
      const query = params.toString();
      const path = `/api/v1/orgs/${org}/incidents/${incidentUid}/notifications${query ? `?${query}` : ""}`;
      const response = await apiFetch<{ data?: IncidentNotification[] }>(path);
      return response.data || [];
    },
    enabled: !!org && !!incidentUid,
  });
}

export function useIncidentNotification(
  org: string,
  incidentUid: string,
  notifUid: string,
) {
  return useQuery<IncidentNotification>({
    queryKey: ["incidentNotification", org, incidentUid, notifUid],
    queryFn: () =>
      apiFetch<IncidentNotification>(
        `/api/v1/orgs/${org}/incidents/${incidentUid}/notifications/${notifUid}`,
      ),
    enabled: !!org && !!incidentUid && !!notifUid,
    staleTime: Infinity,
  });
}

/** Fetch a single notification by UID, scoped to the org (no incidentUid required).
 * Query key: ["orgNotification", org, notifUid] — the breadcrumb reads from
 * this key to avoid an extra fetch when the page has already loaded. */
export function useOrgNotification(org: string, notifUid: string) {
  return useQuery<IncidentNotification>({
    queryKey: ["orgNotification", org, notifUid],
    queryFn: () =>
      apiFetch<IncidentNotification>(
        `/api/v1/orgs/${org}/notifications/${notifUid}`,
      ),
    enabled: !!org && !!notifUid,
    staleTime: Infinity,
  });
}

/** List the last `limit` notifications delivered through an integration.
 * Calls GET /api/v1/orgs/:org/notifications?connectionUid=&limit= */
export function useIntegrationNotifications(
  org: string,
  integrationUid: string,
  limit = 10,
) {
  return useQuery({
    queryKey: ["integrationNotifications", org, integrationUid, limit],
    queryFn: async () => {
      const params = new URLSearchParams({
        connectionUid: integrationUid,
        limit: String(limit),
      });
      const response = await apiFetch<{ data?: IncidentNotification[] }>(
        `/api/v1/orgs/${org}/notifications?${params.toString()}`,
      );
      return response.data || [];
    },
    enabled: !!org && !!integrationUid,
  });
}

// Email suppressions (spec 2026-07-05-10, D4) — per-recipient unsubscribe
// list for an org's alert emails. Creation is always recipient-initiated
// (the public /unsubscribe page), so there is no create hook — only
// list + delete (re-subscribe).
export interface EmailSuppression {
  uid: string;
  email: string;
  checkUid?: string; // absent = org-wide (suppresses every check)
  checkName?: string;
  source: "link" | "header" | "dashboard";
  createdAt: string;
}

/** List current email suppressions for an org.
 * Calls GET /api/v1/orgs/:org/email-suppressions */
export function useEmailSuppressions(org: string) {
  return useQuery({
    queryKey: ["emailSuppressions", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: EmailSuppression[] }>(
        `/api/v1/orgs/${org}/email-suppressions`,
      );
      return response.data || [];
    },
    enabled: !!org,
  });
}

/** Delete (re-subscribe) an email suppression.
 * Calls DELETE /api/v1/orgs/:org/email-suppressions/:uid */
export function useDeleteEmailSuppression(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/email-suppressions/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["emailSuppressions", org] });
    },
  });
}

export function useMyNotifications(
  org: string,
  options?: {
    status?: string;
    limit?: number;
    before?: string;
  },
) {
  return useQuery({
    queryKey: ["myNotifications", org, options],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options?.status) params.set("status", options.status);
      if (options?.limit) params.set("limit", options.limit.toString());
      if (options?.before) params.set("before", options.before);
      const query = params.toString();
      const path = `/api/v1/orgs/${org}/me/notifications${query ? `?${query}` : ""}`;
      const response = await apiFetch<{ data?: IncidentNotification[] }>(path);
      return response.data || [];
    },
    enabled: !!org,
  });
}

// Token types
export interface TokenInfo {
  uid: string;
  name?: string;
  type: string;
  orgSlug?: string;
  createdAt: string;
  lastUsedAt?: string;
  lastActiveAt?: string;
  expiresAt?: string;
  // Scopes of a PAT ("mcp", "mcp:read", "evidence:read"); absent on a
  // full-access token.
  scopes?: string[];
  // The following are populated for `refresh`-type rows (sessions) only —
  // always undefined/false for PATs.
  isCurrent?: boolean;
  createdWith?: TokenCreatedWith;
}

export interface TokenCreatedWith {
  method?: string;
  userAgent?: string;
  remoteAddr?: string;
}

// SessionInfo is TokenInfo narrowed to what the sessions page actually
// renders — same wire shape (the backend returns TokenInfo for every token
// type), but this alias documents the fields sessions specifically rely on.
export type SessionInfo = TokenInfo;

export interface CreateTokenRequest {
  name: string;
  expiresAt?: string;
  // Empty: full access (the owner's role). ["evidence:read"]: a read-only
  // evidence token, admins and owners only (spec 2026-12-16-33).
  scopes?: string[];
}

// The scope of a read-only evidence token (spec 2026-12-16-33).
export const EVIDENCE_SCOPE = "evidence:read";

// One evidence token of the organization, metadata only.
export interface EvidenceToken {
  uid: string;
  name: string;
  ownerUid: string;
  ownerEmail: string;
  createdAt: string;
  lastUsedAt?: string | null;
  expiresAt?: string | null;
}

// The organization's evidence tokens, every member's (admin only).
export function useEvidenceTokens(org: string, enabled = true) {
  return useQuery({
    queryKey: ["evidence-tokens", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: EvidenceToken[] }>(
        `/api/v1/orgs/${org}/evidence/tokens`,
      );
      return response.data || [];
    },
    enabled: !!org && enabled,
  });
}

export interface CreateTokenResponse {
  uid: string;
  token: string;
  name: string;
  expiresAt?: string;
  createdAt: string;
}

// Token hooks
// PAT-only — sessions (type=refresh) must never be fetched through this
// hook; use useSessions below instead.
export function useTokens(org: string) {
  return useQuery({
    queryKey: ["tokens", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: TokenInfo[] }>(
        `/api/v1/orgs/${org}/tokens?type=pat`,
      );
      return response.data || [];
    },
    enabled: !!org,
  });
}

export function useCreateToken(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateTokenRequest) =>
      apiFetch<CreateTokenResponse>(`/api/v1/orgs/${org}/tokens`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["tokens", org] });
      queryClient.invalidateQueries({ queryKey: ["evidence-tokens", org] });
    },
  });
}

// Device authorization (RFC 8628) — the consent side of `sp auth login`.
// The CLI talks to /api/v1/auth/device and /auth/device/token directly; the
// dashboard only ever sees the two consent endpoints below.
export interface DeviceConsentInfo {
  clientName: string;
  userCode: string;
  status: "pending" | "approved" | "denied";
  expiresAt: string;
  /** When the request was opened (spec 2026-10-27-01). */
  requestedAt: string;
  /** IP that opened the request; absent for older requests. */
  requesterIp?: string;
  /** Short summary of the requesting client's User-Agent. */
  requesterUserAgent?: string;
  /** IP of the approving browser, for the "different network" hint. */
  approverIp?: string;
  /**
   * A first-party app (the browser extension) receives the result on its
   * redirect URI (spec 2026-12-18-01): no code comparison, no confirmation.
   */
  redirectMode?: boolean;
  redirectVerified?: boolean;
  extensionId?: string;
}

export interface DeviceConsentRequest {
  userCode: string;
  /** Slug of the org the approved token is scoped to. */
  org?: string;
  approve: boolean;
  /** Lifetime of the token, 0 for no expiration. */
  expiresInDays?: number;
}

/** Looks up a pending device-authorization request by its short user code. */
export function useDeviceConsent(userCode: string) {
  return useQuery({
    queryKey: ["device-consent", userCode],
    queryFn: () =>
      apiFetch<DeviceConsentInfo>(
        `/api/v1/auth/device/consent?userCode=${encodeURIComponent(userCode)}`,
      ),
    enabled: !!userCode,
    retry: false,
  });
}

/** Approves or denies a pending device-authorization request. */
export function useRespondToDeviceConsent() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: DeviceConsentRequest) =>
      apiFetch<{ approved: boolean; redirectTo?: string }>("/api/v1/auth/device/consent", {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      // An approval mints a PAT, so the tokens list is stale.
      queryClient.invalidateQueries({ queryKey: ["tokens"] });
      queryClient.invalidateQueries({ queryKey: ["device-consent"] });
    },
  });
}

export function useRevokeToken() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/auth/tokens/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["tokens"] });
      queryClient.invalidateQueries({ queryKey: ["evidence-tokens"] });
    },
  });
}

// Session hooks — sessions are `user_tokens` rows with type=refresh, listed
// through the same endpoint as PATs (filtered by `?type=`) but surfaced as a
// distinct page/nav entry (see account.sessions.tsx). Mirrors useTokens.
export function useSessions(org: string) {
  return useQuery({
    queryKey: ["sessions", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: SessionInfo[] }>(
        `/api/v1/orgs/${org}/tokens?type=refresh`,
      );
      return response.data || [];
    },
    enabled: !!org,
  });
}

export function useRevokeSession(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/auth/tokens/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["sessions", org] });
    },
  });
}

export interface SignOutOtherSessionsResponse {
  success: boolean;
  tokensDeleted: number;
}

export function useSignOutOtherSessions(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<SignOutOtherSessionsResponse>(`/api/v1/auth/logout`, {
        method: "POST",
        body: JSON.stringify({ signOutOthers: true }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["sessions", org] });
    },
  });
}

// Status Page types

// StatusPagePeriod is the configured history window. 24h renders 24 hourly
// buckets; 7d/30d/90d render N daily buckets. Mirrors the badge uptime-bar
// vocabulary.
export type StatusPagePeriod = "24h" | "7d" | "30d" | "90d";

// DnsRecord is one DNS record a customer must create to activate a custom
// domain. Since v0.8.0 the API returns exactly one: the routing CNAME (the TXT
// ownership challenge was removed).
export interface DnsRecord {
  type: string;
  name: string;
  value: string;
}

export type CustomDomainStatus = "unverified" | "verified";

// CustomDomainCertStatus is the in-server-ACME certificate state for a verified
// custom domain. Absent when in-server TLS is disabled (TLS handled by an
// external proxy) or the domain is not verified yet.
export type CustomDomainCertStatus = "none" | "issued" | "error";

// CustomDomainState is the domain's lifecycle state (spec 2026-08-23-03).
// `grace` is the one customDomainStatus cannot express: the page is STILL being
// served, but its periodic DNS re-checks are failing and it will go dark if
// nothing is done. `demoted` means it already has.
export type CustomDomainState =
  | "none"
  | "pending"
  | "active"
  | "grace"
  | "demoted";

// AvailabilitySettings customizes a status page's green/amber/red
// availability thresholds. A nil/omitted field means "use the platform
// default" (99.9 / 99.0) — see AvailabilityThresholds for the resolved
// values.
export interface AvailabilitySettings {
  thresholdUp?: number;
  thresholdDegraded?: number;
  /** Leave planned maintenance out of the page's availability. Omitted means
   * true (spec 2026-12-08-06). */
  excludeMaintenance?: boolean;
}

// StatusPageSettings mirrors the API's storage shape: an omitted section
// means "using the defaults".
export interface StatusPageSettings {
  availability?: AvailabilitySettings;
  theme?: StatusPageTheme;
  subscriptions?: StatusPageSubscriptionsSettings;
  recentUpdates?: StatusPageRecentUpdatesSettings;
  pastIncidents?: StatusPagePastIncidentsSettings;
}

/** `hidden` removes the visitor subscription widget from the public page. */
export interface StatusPageSubscriptionsSettings {
  hidden?: boolean;
}

/** `hidden` removes the Recent updates timeline (and Show older updates). */
export interface StatusPageRecentUpdatesSettings {
  hidden?: boolean;
}

/** `hidden` removes the collapsed Show past incidents history section. */
export interface StatusPagePastIncidentsSettings {
  hidden?: boolean;
}

/**
 * One mode's color overrides of `settings.theme` (spec 2026-11-29-01). Every
 * value is `#rrggbb`; an unset token keeps the built-in color.
 */
export interface StatusPageThemeTokens {
  brand?: string;
  primary?: string;
  background?: string;
  foreground?: string;
  card?: string;
  cardForeground?: string;
  border?: string;
  statusOk?: string;
  statusWarning?: string;
  statusPartial?: string;
  statusError?: string;
}

/** Structured brand theme of a status page; `radius` is 0 to 24 px. */
export interface StatusPageTheme {
  radius?: number;
  light?: StatusPageThemeTokens;
  dark?: StatusPageThemeTokens;
}

// AvailabilityThresholds carries the RESOLVED effective thresholds (never
// undefined) so the UI never needs to know the platform defaults itself.
export interface AvailabilityThresholds {
  thresholdUp: number;
  thresholdDegraded: number;
}

/**
 * Status page visibility. `public` is world-readable, `private` is fully
 * hidden (the public endpoints 404), and `password` is shared-with-a-secret:
 * the public endpoints answer 401 until the visitor unlocks the page.
 */
export type StatusPageVisibility = "public" | "private" | "password";

export interface StatusPage {
  uid: string;
  name: string;
  slug: string;
  description?: string;
  visibility: StatusPageVisibility;
  isDefault: boolean;
  enabled: boolean;
  showAvailability: boolean;
  showResponseTime: boolean;
  historyDays: number;
  historyPeriod: StatusPagePeriod;
  /** How often the public page refreshes, in seconds; 0 = off. */
  refreshIntervalSeconds: number;
  /**
   * The page's default language (a locale code). Absent means unset: the public
   * page follows the visitor's browser language (server-written messages use
   * English).
   */
  language?: string;
  /**
   * Incident auto-publication settings (spec 2026-08-19-08).
   *
   * `autoPublish` is FALSE on every page that existed before this feature
   * shipped — the migration deliberately did not opt anyone in retroactively —
   * and TRUE on pages created since.
   */
  autoPublish: boolean;
  /** 0 publishes immediately; an incident shorter than this never publishes. */
  autoPublishDelaySeconds: number;
  autoResolve: "always" | "if_untouched" | "never";
  /** Days ahead the public page lists upcoming maintenance (0 hides the block). */
  maintenanceUpcomingDays?: number;
  /** Days back the public page lists past maintenance (0 hides the block). */
  maintenancePastDays?: number;
  // Operator-authored stylesheet applied to the PUBLIC status page (status0).
  // Never applied to dash0's own chrome — only inside the appearance preview
  // iframe, which loads the real status0 renderer.
  customCss?: string;
  /**
   * Public paths of the page's uploaded brand assets (spec 2026-08-21-07), or
   * absent when the slot is empty. Read-only here: they are set by the
   * dedicated upload endpoints, never by PATCH.
   */
  logoUrl?: string;
  faviconUrl?: string;
  /**
   * The page's white-label OPT-IN, as stored — not the resolved decision. On
   * the admin payload this is the raw column so the toggle round-trips
   * honestly even while the org is not entitled; `whiteLabelAllowed` says
   * whether it currently has any effect.
   */
  hideBranding?: boolean;
  /** Whether the org holds the `whiteLabel` entitlement. Admin payload only. */
  whiteLabelAllowed?: boolean;
  /** True when the page is password-protected. The hash is never returned. */
  hasPassword?: boolean;
  /**
   * Whether a kiosk (TV mode) token is minted for this page (spec
   * 2026-08-29-08). Admin payloads only — the public views strip it, and the
   * token itself is only ever returned by the POST that mints it.
   */
  hasKioskToken?: boolean;
  // Custom-domain fields are only present on the authenticated org endpoints.
  customDomain?: string;
  customDomainStatus?: CustomDomainStatus;
  customDomainCertStatus?: CustomDomainCertStatus;
  customDomainRecords?: DnsRecord[];
  customDomainState?: CustomDomainState;
  /** When the domain entered `grace`. Only set while degrading. */
  customDomainDegradedSince?: string;
  /**
   * One-line diagnostic from the last DNS re-check: the mode used, the target
   * expected, what DNS actually returned. Admin-only.
   */
  customDomainLastCheck?: string;
  // Settings mirrors the storage shape (an unset section means "using the
  // default"); AvailabilityThresholds is always the resolved, non-nil pair.
  settings?: StatusPageSettings;
  availabilityThresholds: AvailabilityThresholds;
  sections?: StatusPageSection[];
  createdAt?: string;
}

/**
 * A section's dynamic-membership rule (spec 2026-08-29-11). Exactly one of the
 * three shapes: `{ all: true }`, `{ labels: { k: v, ... } }` (AND, exact match
 * on all listed values), or `{ checkGroupUid: "..." }`. Absent means the
 * section is hand-curated, which is the default and what every existing
 * section keeps — a selector is never applied implicitly.
 */
export interface StatusPageSectionSelector {
  all?: boolean;
  labels?: Record<string, string>;
  checkGroupUid?: string;
}

export interface StatusPageSectionSettings {
  /** 1..3; the public page lays the section's rows out in this many columns. */
  columns?: number;
  /** Start closed on the public page (a non-operational section always opens). */
  collapsedByDefault?: boolean;
}

export interface StatusPageSection {
  uid: string;
  name: string;
  slug: string;
  position: number;
  /** Display settings; present on admin and public payloads. */
  settings?: StatusPageSectionSettings;
  /**
   * Returned on AUTHENTICATED responses only — the public page payload omits
   * it, because a selector spells out the org's internal label taxonomy.
   */
  selector?: StatusPageSectionSelector;
  /** How many checks the selector matches in total. Authenticated only. */
  selectorMatchTotal?: number;
  /**
   * True when the match count exceeds the per-section cap and the section is
   * showing a stable alphabetical prefix. Authenticated only.
   */
  selectorTruncated?: boolean;
  /** The dynamic group selector points to a deleted group. Authenticated only. */
  selectorGroupMissing?: boolean;
  /**
   * How many of the selector's matched checks are already displayed by
   * resource rows OUTSIDE this section — an earlier selector section or a
   * manual placement (spec 2026-08-31-01). Authenticated only. Absent/0 means
   * nothing is claimed elsewhere.
   */
  selectorClaimedElsewhere?: number;
  /**
   * Name of the section holding the most of `selectorClaimedElsewhere`'s
   * checks, for the "already shown in '{{section}}'" copy. Authenticated
   * only; absent when `selectorClaimedElsewhere` is 0/absent.
   */
  selectorClaimedSectionName?: string;
  resources?: StatusPageResource[];
  createdAt?: string;
}

/**
 * Membership rule of an aggregate component (issue #1273): exactly one of
 * `labels` (every non-internal check carrying all of them) or `checkUids`
 * (picked by hand). Authenticated payloads only.
 */
export interface ResourceSelector {
  labels?: Record<string, string>;
  checkUids?: string[];
}

export interface StatusPageResource {
  uid: string;
  /**
   * Exactly one of checkUid / checkGroupUid / selector is set. A group or an
   * aggregate resource renders as ONE public component (rolled-up status,
   * weighted-average availability across its members, maintenance from a
   * window on the group or a member) and never exposes its members publicly.
   */
  checkUid?: string;
  checkGroupUid?: string;
  /** Set on an aggregate resource. Authenticated only. */
  selector?: ResourceSelector;
  /** Checks an aggregate currently rolls up. Authenticated only. */
  memberCount?: number;
  /** Checks matching the selector before the 200 cap. Authenticated only. */
  selectorMatchTotal?: number;
  /** More than 200 checks match; the first 200 by name are members. */
  selectorTruncated?: boolean;
  /** Hand-picked checks that were deleted (kept in the list, not members). */
  selectorMissingCheckUids?: string[];
  publicName?: string;
  explanation?: string;
  /**
   * Per-resource auto-publish override (spec 2026-08-19-08). Three-state:
   * absent means "inherit the page", which is NOT the same as false.
   */
  autoPublish?: boolean;
  /**
   * True when the row was materialized by the section's selector and is owned
   * by it (spec 2026-08-29-11): it cannot be deleted or re-targeted here —
   * change the selector, or add the check manually, which always wins.
   */
  managedBySelector?: boolean;
  position: number;
  /** The impact an open status page incident declares on it. */
  impact?: ComponentImpact;
  check?: {
    name?: string;
    /** Check type for a check resource; empty for a group resource. */
    type: string;
    status: string;
  };
  createdAt?: string;
}

export interface CreateStatusPageRequest {
  name: string;
  slug: string;
  description?: string;
  visibility?: StatusPageVisibility;
  /** Write-only. Required when visibility is "password"; never read back. */
  password?: string;
  hideBranding?: boolean;
  isDefault?: boolean;
  showAvailability?: boolean;
  showResponseTime?: boolean;
  historyDays?: number;
  historyPeriod?: StatusPagePeriod;
  refreshIntervalSeconds?: number;
  /** Default language; omitted means the visitor's browser language. */
  language?: string;
  autoPublish?: boolean;
  autoPublishDelaySeconds?: number;
  autoResolve?: "always" | "if_untouched" | "never";
  customCss?: string;
  customDomain?: string;
  /**
   * Optional checks to seed the page with. Every new page always gets a
   * default "Services" section; each UID here becomes one resource in that
   * section, in request order. Every UID must resolve to a check in this
   * org, or the whole request is rejected — nothing is created, including
   * the page itself.
   */
  checkUids?: string[];
  settings?: {
    subscriptions?: StatusPageSubscriptionsSettings;
    recentUpdates?: StatusPageRecentUpdatesSettings;
    pastIncidents?: StatusPagePastIncidentsSettings;
  };
}

export interface UpdateStatusPageRequest {
  name?: string;
  slug?: string;
  description?: string;
  visibility?: StatusPageVisibility;
  /**
   * Write-only. A non-empty string sets the unlock password (and invalidates
   * every outstanding unlock cookie); an empty string clears it; omit to leave
   * it untouched. Never read back.
   */
  password?: string;
  hideBranding?: boolean;
  isDefault?: boolean;
  enabled?: boolean;
  showAvailability?: boolean;
  showResponseTime?: boolean;
  historyDays?: number;
  historyPeriod?: StatusPagePeriod;
  refreshIntervalSeconds?: number;
  autoPublish?: boolean;
  autoPublishDelaySeconds?: number;
  autoResolve?: "always" | "if_untouched" | "never";
  maintenanceUpcomingDays?: number;
  maintenancePastDays?: number;
  // null clears the default language; omit to leave it unchanged.
  language?: string | null;
  // An empty string clears the custom stylesheet; omit to leave it unchanged.
  customCss?: string;
  // null clears the custom domain; a non-empty string sets it; omit to leave
  // it unchanged.
  customDomain?: string | null;
  // No deep merge: omit to leave settings untouched; when present, each
  // section provided (e.g. availability) replaces that section wholly, and
  // an explicit `{ availability: null }` resets it to defaults.
  // `theme: null` resets the theme.
  settings?: {
    availability?: AvailabilitySettings | null;
    theme?: StatusPageTheme | null;
    subscriptions?: StatusPageSubscriptionsSettings | null;
    recentUpdates?: StatusPageRecentUpdatesSettings | null;
    pastIncidents?: StatusPagePastIncidentsSettings | null;
  } | null;
}

export interface CreateSectionRequest {
  name: string;
  slug: string;
  position?: number;
  /** Optional membership rule. Omit for a normal hand-curated section. */
  selector?: StatusPageSectionSelector;
  settings?: StatusPageSectionSettings;
}

export interface UpdateSectionRequest {
  name?: string;
  slug?: string;
  position?: number;
  /** Omit, or omit a key in it, to leave it unchanged. */
  settings?: StatusPageSectionSettings;
  /**
   * Three-state, matching the API: omit the key to leave the rule alone, send
   * an object to replace it, or send `null` to clear it (which also removes
   * the components the selector owned).
   */
  selector?: StatusPageSectionSelector | null;
}

/**
 * Exactly one of checkUid / checkGroupUid / selector must be set; zero or
 * several is a VALIDATION_ERROR. An aggregate (selector) needs a publicName.
 */
export interface CreateResourceRequest {
  checkUid?: string;
  checkGroupUid?: string;
  selector?: ResourceSelector;
  publicName?: string;
  explanation?: string;
  position?: number;
}

/**
 * Supplying checkUid, checkGroupUid or selector switches the resource's target
 * kind (or replaces an aggregate's rule); supplying several is a validation
 * error, supplying none leaves it untouched.
 */
export interface UpdateResourceRequest {
  checkUid?: string;
  checkGroupUid?: string;
  selector?: ResourceSelector;
  publicName?: string;
  explanation?: string;
  position?: number;
}

// Getting-started guide progress (spec 2026-12-16-10). The server derives
// every step from the resources that exist; the mutations that can flip a
// step invalidate ["onboarding-progress", org].
export interface OnboardingProgressStep {
  /** An open list: a client ignores an id it does not know. */
  id: string;
  done: boolean;
}

export interface OnboardingProgress {
  steps: OnboardingProgressStep[];
  doneCount: number;
  totalCount: number;
}

export function useOnboardingProgress(org: string, opts?: { enabled?: boolean }) {
  return useQuery({
    queryKey: ["onboarding-progress", org],
    queryFn: () =>
      apiFetch<OnboardingProgress>(`/api/v1/orgs/${org}/onboarding`),
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: ONBOARDING_STALE_MS,
    // Spec 2026-12-16-11: a step done outside this tab (a channel created
    // through the API, from a terminal or another tab) publishes no live
    // event, so the guide refetches when the user comes back to the tab,
    // fresh or not. One small request per return to the tab; the stale time
    // still spares page-to-page navigation.
    refetchOnWindowFocus: "always",
  });
}

// Status Page hooks
export function useStatusPages(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["statusPages", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: StatusPage[] }>(
        `/api/v1/orgs/${org}/status-pages`,
      );
      return response.data || [];
    },
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

export function useStatusPage(
  org: string,
  uid: string,
  options?: { with?: string },
) {
  return useQuery({
    queryKey: ["statusPage", org, uid, { with: options?.with }],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options?.with) params.set("with", options.with);
      const query = params.toString();
      const path = `/api/v1/orgs/${org}/status-pages/${uid}${query ? `?${query}` : ""}`;
      return apiFetch<StatusPage>(path);
    },
    enabled: !!org && !!uid,
  });
}

export function useCreateStatusPage(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateStatusPageRequest) =>
      apiFetch<StatusPage>(`/api/v1/orgs/${org}/status-pages`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useUpdateStatusPage(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateStatusPageRequest) =>
      apiFetch<StatusPage>(`/api/v1/orgs/${org}/status-pages/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
      queryClient.invalidateQueries({ queryKey: ["statusPage", org, uid] });
    },
  });
}

/**
 * The one and only time a kiosk token is readable (spec 2026-08-29-08). Only
 * its sha256 is stored, so an operator who loses it regenerates rather than
 * recovers — the same contract as an API token.
 */
export interface KioskTokenResponse {
  token: string;
  hasKioskToken: boolean;
}

/**
 * Mints or REGENERATES the page's kiosk token. Regenerating replaces the
 * stored hash, so the screen still using the old URL stops working the moment
 * this resolves — which is why the UI asks before calling it on a page that
 * already has one.
 */
export function useGenerateKioskToken(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<KioskTokenResponse>(
        `/api/v1/orgs/${org}/status-pages/${uid}/kiosk-token`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPage", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
    },
  });
}

/** Revokes the page's kiosk token. Idempotent server-side. */
export function useRevokeKioskToken(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<void>(`/api/v1/orgs/${org}/status-pages/${uid}/kiosk-token`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPage", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
    },
  });
}

/**
 * Response of the status-page asset endpoints — just enough of the page for
 * the caller to update what it already holds without a refetch.
 */
export interface StatusPageAssetResponse {
  uid: string;
  slug: string;
  name: string;
  logoUrl: string | null;
  faviconUrl: string | null;
}

/** The asset slots a status page has. One logo, one favicon — never a list. */
export type StatusPageAssetKind = "logo" | "favicon";

// useUploadStatusPageAsset posts the image as multipart/form-data. The
// Content-Type header is deliberately left unset so the browser adds the
// multipart boundary (same reason as useUploadOrgLogo).
export function useUploadStatusPageAsset(
  org: string,
  uid: string,
  kind: StatusPageAssetKind,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (file: File) => {
      const body = new FormData();
      body.append(kind, file);
      return apiFetch<StatusPageAssetResponse>(
        `/api/v1/orgs/${org}/status-pages/${uid}/${kind}`,
        { method: "POST", body },
      );
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPage", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
    },
  });
}

export function useClearStatusPageAsset(
  org: string,
  uid: string,
  kind: StatusPageAssetKind,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<StatusPageAssetResponse>(
        `/api/v1/orgs/${org}/status-pages/${uid}/${kind}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPage", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
    },
  });
}

export function useDeleteStatusPage(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/status-pages/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

// useVerifyStatusPageDomain runs the synchronous DNS verification for a status
// page's custom domain and returns the updated page.
export function useVerifyStatusPageDomain(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<StatusPage>(
        `/api/v1/orgs/${org}/status-pages/${uid}/custom-domain/verify`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusPages", org] });
      queryClient.invalidateQueries({ queryKey: ["statusPage", org, uid] });
    },
  });
}

// Status page subscriber hooks (read-only admin list + remove).
/** Where a status-page subscription delivers. */
export type StatusPageSubscriberChannel = "email" | "webhook" | "slack";

export interface StatusPageSubscriber {
  uid: string;
  /** Empty for a webhook/Slack subscription. */
  email: string;
  channel: StatusPageSubscriberChannel;
  /**
   * MASKED delivery URL. The API never returns the real one — an
   * incoming-webhook URL is a credential — so this is only ever enough to
   * recognise which endpoint a row is.
   */
  endpoint?: string;
  scope: string;
  incidentUid?: string;
  confirmed: boolean;
  /** Consecutive delivery failures; reset by a success. */
  failureCount?: number;
  /** True once the circuit breaker disabled the subscription. */
  disabled?: boolean;
  createdAt: string;
}

export interface CreateEndpointSubscriberRequest {
  channel: Exclude<StatusPageSubscriberChannel, "email">;
  url: string;
  /**
   * Optional. When omitted the server generates one and returns it in the
   * create response — see CreateEndpointSubscriberResponse. Either way it is
   * never readable again afterwards.
   */
  signingSecret?: string;
}

/**
 * Create-only response. `signingSecret` is returned EXACTLY ONCE, here: the
 * receiver needs it to verify the HMAC on every delivery, and it is never
 * stored in a readable column nor echoed by the list endpoint.
 */
export interface CreateEndpointSubscriberResponse extends StatusPageSubscriber {
  signingSecret: string;
}

/**
 * Registers a webhook or Slack delivery for a status page.
 *
 * Operator-side by design: the public subscribe endpoint is email-only,
 * because a visitor pasting an incoming-webhook URL has no verification story.
 */
export function useCreateEndpointSubscriber(
  org: string,
  statusPageUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateEndpointSubscriberRequest) =>
      apiFetch<{ data: CreateEndpointSubscriberResponse }>(
        // `/subscribers/endpoints`, not `/subscribers`: the latter is the
        // PUBLIC email-only subscribe route, and the two cannot share a
        // pattern on the router (see app/server.go).
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/subscribers/endpoints`,
        { method: "POST", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageSubscribers", org, statusPageUid],
      });
    },
  });
}

// The list is org-admin only on the server (it carries third parties' email
// addresses), so callers pass `enabled: false` below admin instead of firing a
// request that can only be refused.
export function useStatusPageSubscribers(
  org: string,
  statusPageUid: string,
  options: { enabled?: boolean } = {},
) {
  return useQuery({
    queryKey: ["statusPageSubscribers", org, statusPageUid],
    queryFn: async () => {
      const response = await apiFetch<{
        data?: StatusPageSubscriber[];
        meta?: { count: number };
      }>(`/api/v1/orgs/${org}/status-pages/${statusPageUid}/subscribers`);
      return {
        subscribers: response.data ?? [],
        count: response.meta?.count ?? response.data?.length ?? 0,
      };
    },
    enabled: !!org && !!statusPageUid && (options.enabled ?? true),
  });
}

export function useDeleteStatusPageSubscriber(
  org: string,
  statusPageUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/subscribers/${uid}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageSubscribers", org, statusPageUid],
      });
    },
  });
}

// Section hooks
export function useStatusPageSections(org: string, statusPageUid: string) {
  return useQuery({
    queryKey: ["statusPageSections", org, statusPageUid],
    queryFn: async () => {
      const response = await apiFetch<{ data?: StatusPageSection[] }>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections`,
      );
      return response.data || [];
    },
    enabled: !!org && !!statusPageUid,
  });
}

export function useCreateSection(org: string, statusPageUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateSectionRequest) =>
      apiFetch<StatusPageSection>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections`,
        { method: "POST", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageSections", org, statusPageUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

export function useUpdateSection(
  org: string,
  statusPageUid: string,
  sectionUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateSectionRequest) =>
      apiFetch<StatusPageSection>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}`,
        { method: "PATCH", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageSections", org, statusPageUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

export function useDeleteSection(org: string, statusPageUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (sectionUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageSections", org, statusPageUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

// Resource hooks
export function useStatusPageResources(
  org: string,
  statusPageUid: string,
  sectionUid: string,
) {
  return useQuery({
    queryKey: ["statusPageResources", org, statusPageUid, sectionUid],
    queryFn: async () => {
      const response = await apiFetch<{ data?: StatusPageResource[] }>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}/resources`,
      );
      return response.data || [];
    },
    enabled: !!org && !!statusPageUid && !!sectionUid,
  });
}

export function useCreateResource(
  org: string,
  statusPageUid: string,
  sectionUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateResourceRequest) =>
      apiFetch<StatusPageResource>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}/resources`,
        { method: "POST", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageResources", org, statusPageUid, sectionUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

export interface BulkCreateResourcesResult {
  created: StatusPageResource[];
  skipped: string[];
}

/** Adds several checks to a section in one atomic request. */
export function useBulkCreateResources(
  org: string,
  statusPageUid: string,
  sectionUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (checkUids: string[]) =>
      apiFetch<BulkCreateResourcesResult>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}/resources/bulk`,
        { method: "POST", body: JSON.stringify({ checkUids }) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageResources", org, statusPageUid, sectionUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

// Reorder all resources in a section in one round-trip. The dashboard's
// drag-and-drop UI sends the new ordered list of UIDs; the backend renumbers
// `position` to match.
//
// Optimistically updates the cached `useStatusPage` payload so the React
// tree already reflects the new order by the time dnd-kit runs the drop
// animation — without it the dragged item visually snaps back to its
// original slot before the server roundtrip lands.
export function useReorderSections(org: string, statusPageUid: string) {
  const queryClient = useQueryClient();
  const pageWithSectionsKey = [
    "statusPage",
    org,
    statusPageUid,
    { with: "sections" },
  ];

  return useMutation({
    mutationFn: (uids: string[]) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/reorder`,
        { method: "POST", body: JSON.stringify({ uids }) },
      ),
    onMutate: async (uids) => {
      await queryClient.cancelQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
      const snapshot =
        queryClient.getQueryData<StatusPage>(pageWithSectionsKey);
      if (snapshot?.sections) {
        const byUid = new Map(snapshot.sections.map((s) => [s.uid, s]));
        const reordered = uids
          .map((uid) => byUid.get(uid))
          .filter((s): s is StatusPageSection => Boolean(s));
        queryClient.setQueryData<StatusPage>(pageWithSectionsKey, {
          ...snapshot,
          sections: reordered,
        });
      }
      return { snapshot };
    },
    onError: (_err, _uids, context) => {
      if (context?.snapshot) {
        queryClient.setQueryData(pageWithSectionsKey, context.snapshot);
      }
    },
    onSettled: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

export function useReorderResources(
  org: string,
  statusPageUid: string,
  sectionUid: string,
) {
  const queryClient = useQueryClient();
  const pageWithSectionsKey = [
    "statusPage",
    org,
    statusPageUid,
    { with: "sections" },
  ];

  return useMutation({
    mutationFn: (uids: string[]) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}/resources/reorder`,
        { method: "POST", body: JSON.stringify({ uids }) },
      ),
    onMutate: async (uids) => {
      await queryClient.cancelQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
      const snapshot =
        queryClient.getQueryData<StatusPage>(pageWithSectionsKey);
      if (snapshot) {
        queryClient.setQueryData<StatusPage>(pageWithSectionsKey, {
          ...snapshot,
          sections: snapshot.sections?.map((s) => {
            if (s.uid !== sectionUid || !s.resources) return s;
            const byUid = new Map(s.resources.map((r) => [r.uid, r]));
            const reordered = uids
              .map((uid) => byUid.get(uid))
              .filter((r): r is StatusPageResource => Boolean(r));
            return { ...s, resources: reordered };
          }),
        });
      }
      return { snapshot };
    },
    onError: (_err, _uids, context) => {
      if (context?.snapshot) {
        queryClient.setQueryData(pageWithSectionsKey, context.snapshot);
      }
    },
    onSettled: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageResources", org, statusPageUid, sectionUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

export function useUpdateResource(
  org: string,
  statusPageUid: string,
  sectionUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      resourceUid,
      request,
    }: {
      resourceUid: string;
      request: UpdateResourceRequest;
    }) =>
      apiFetch<StatusPageResource>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}/resources/${resourceUid}`,
        { method: "PATCH", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageResources", org, statusPageUid, sectionUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

export function useDeleteResource(
  org: string,
  statusPageUid: string,
  sectionUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (resourceUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/sections/${sectionUid}/resources/${resourceUid}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["statusPageResources", org, statusPageUid, sectionUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["statusPage", org, statusPageUid],
      });
    },
  });
}

// Auth providers hook
export interface AuthProvider {
  name: string;
  type: string;
}

interface ProvidersResponse {
  data?: AuthProvider[];
  registrationEnabled?: boolean;
  passkeysEnabled?: boolean;
  // False while local password login is switched off (spec 2026-11-21-02).
  localLogin?: boolean;
}

/**
 * The public auth-capability probe: which third-party providers are
 * configured, whether password self-registration is open, and whether
 * passkeys are usable.
 *
 * All three come from one `/api/v1/auth/providers` response
 * (server/internal/handlers/auth/providers_available.go). The login page used
 * to fetch the same endpoint a second time via `getAuthProviders()` purely
 * because this hook dropped `passkeysEnabled` on the floor — spec
 * 2026-09-09-02 surfaced the field instead of the duplicate request.
 */
export function useProviders() {
  return useQuery({
    queryKey: ["providers"],
    queryFn: async () => {
      const response = await apiFetch<ProvidersResponse>(
        "/api/v1/auth/providers",
        { skipAuth: true },
      );
      return {
        providers: response.data || [],
        registrationEnabled: response.registrationEnabled || false,
        passkeysEnabled: response.passkeysEnabled || false,
        // Absent (an older server) means the password form is offered.
        localLogin: response.localLogin ?? true,
      };
    },
    staleTime: Infinity,
  });
}

// Registration hooks
export function useRegister() {
  return useMutation({
    mutationFn: (data: {
      name?: string;
      email: string;
      password: string;
      // Campaign context from the landing URL; see lib/attribution.ts.
      attribution?: SignupAttribution;
      // The browser's language and timezone, the preferences the account
      // starts with (spec 2026-10-21-01): its first emails, the confirmation
      // included, are written in them.
      locale?: string;
      timezone?: string;
    }) =>
      apiFetch<{ message: string }>("/api/v1/auth/register", {
        method: "POST",
        body: JSON.stringify(data),
        skipAuth: true,
      }),
  });
}

// Sends the confirmation email of a pending sign-up again. The answer never
// tells whether anything was sent (spec 2026-12-25-02).
export function useResendConfirmation() {
  return useMutation({
    mutationFn: (data: { email: string }) =>
      apiFetch<{ message: string }>("/api/v1/auth/resend-confirmation", {
        method: "POST",
        body: JSON.stringify(data),
        skipAuth: true,
      }),
  });
}

export function useConfirmRegistration() {
  return useMutation({
    mutationFn: (data: { token: string }) =>
      // Login-shaped response — the backend mints a full session (refresh
      // token + expiry included) just like password/OAuth login, so both
      // fields must be captured here and passed to setSession, not dropped
      // (2026-07-08 funnel audit). accessToken is optional in the type
      // (not just in practice): applyConfirmRegistrationHandoff treats its
      // absence as a failure path rather than assuming the string always
      // shows up (spec 2026-08-29-06).
      apiFetch<{
        accessToken?: string;
        refreshToken?: string;
        expiresIn?: number;
        user: {
          email: string;
          name?: string;
          avatarUrl?: string;
          role: string;
        };
        organization?: { uid: string; slug: string; name?: string };
      }>("/api/v1/auth/confirm-registration", {
        method: "POST",
        body: JSON.stringify(data),
        skipAuth: true,
      }),
  });
}

export function useRequestPasswordReset() {
  return useMutation({
    mutationFn: (data: { email: string }) =>
      apiFetch<{ message: string }>("/api/v1/auth/request-password-reset", {
        method: "POST",
        body: JSON.stringify(data),
        skipAuth: true,
      }),
  });
}

export function useResetPassword() {
  return useMutation({
    mutationFn: (data: { token: string; password: string }) =>
      apiFetch<{ message: string }>("/api/v1/auth/reset-password", {
        method: "POST",
        body: JSON.stringify(data),
        skipAuth: true,
      }),
  });
}

// Profile update hook
export function useUpdateProfile() {
  return useMutation({
    mutationFn: (data: { name: string }) =>
      apiFetch<{
        user: {
          uid: string;
          email: string;
          name?: string;
          avatarUrl?: string;
          role: string;
        };
        organization: { uid: string; slug: string; name?: string };
        organizations: { slug: string; name?: string; role: string }[];
      }>("/api/v1/auth/me", {
        method: "PATCH",
        body: JSON.stringify(data),
      }),
  });
}

// Sign-in username change (issue #1751). "" removes it. The server answers 409
// when the name is taken, 400 when it is malformed or reserved, and 429 after
// too many attempts.
export function useChangeUsername() {
  return useMutation({
    mutationFn: (data: { username: string }) =>
      apiFetch<{ user: { uid: string; username?: string } }>("/api/v1/auth/me", {
        method: "PATCH",
        body: JSON.stringify(data),
      }),
  });
}

// Sign-in email change (spec 2026-09-30-08). The server asks for the current
// password, answers 409 when the address is taken and 403
// INVALID_CURRENT_PASSWORD when the password is wrong.
export function useChangeEmail() {
  return useMutation({
    mutationFn: (data: { email: string; currentPassword: string }) =>
      apiFetch<{ user: { uid: string; email: string } }>("/api/v1/auth/me", {
        method: "PATCH",
        body: JSON.stringify(data),
      }),
  });
}

// Organization creation hook. The response carries a fresh session
// (accessToken/refreshToken/expiresIn/tokenType) scoped to the new org —
// the caller must adopt it (see api/client.ts setSession) before navigating
// into the org, or every org-scoped call 403s.
export function useCreateOrg() {
  return useMutation({
    // `slug` is optional: omit it and the server derives one from the name
    // (POST /api/v1/orgs, spec 2026-09-05-01). `slugBase` is a hint consulted
    // only when `slug` is omitted — normalized and suffixed on collision like
    // the name-derived fallback, but never answering 422/409 for it (spec
    // 2026-09-07-01, server/internal/handlers/auth/service.go
    // CreateOrgRequest.SlugBase).
    mutationFn: (data: { name: string; slug?: string; slugBase?: string }) =>
      apiFetch<{
        uid: string;
        slug: string;
        name: string;
        accessToken: string;
        refreshToken: string;
        expiresIn: number;
        tokenType: string;
      }>("/api/v1/orgs", {
        method: "POST",
        body: JSON.stringify(data),
      }),
  });
}

// Invitation hooks
export interface Invitation {
  uid: string;
  email: string;
  role: string;
  createdAt: string;
  expiresAt: string;
}

export function useInvitations(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["invitations", org],
    queryFn: () =>
      apiFetch<{ data: Invitation[] }>(`/api/v1/orgs/${org}/invitations`),
    enabled: opts?.enabled ?? true,
    staleTime: opts?.staleTime,
  });
}

export interface CreateInvitationResponse {
  token: string;
  inviteUrl: string;
  // Whether the invitation email was queued for delivery — not proof it
  // reached an inbox, since delivery is async. False when email sending is
  // disabled on this instance, or when enqueueing the job failed; the
  // dashboard must then treat inviteUrl as the only channel.
  emailSent: boolean;
}

export function useCreateInvitation(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: { email: string; role: string }) =>
      apiFetch<CreateInvitationResponse>(`/api/v1/orgs/${org}/invitations`, {
        method: "POST",
        body: JSON.stringify(data),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["invitations", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useRevokeInvitation(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/invitations/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["invitations", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

// Membership-request hooks
export type MembershipRequestStatus =
  | "pending"
  | "approved"
  | "rejected"
  | "canceled";

export interface MembershipRequestSummary {
  uid: string;
  organization: { uid: string; slug: string; name: string };
  status: MembershipRequestStatus;
  message?: string;
  decisionReason?: string;
  createdAt: string;
  decidedAt?: string;
}

export interface MembershipRequestAdminView {
  uid: string;
  user: { uid: string; email: string; name?: string; avatarUrl?: string };
  status: MembershipRequestStatus;
  message?: string;
  decisionReason?: string;
  createdAt: string;
  decidedAt?: string;
}

export function useCreateMembershipRequest() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: { orgSlug: string; message?: string }) =>
      apiFetch<MembershipRequestSummary>("/api/v1/auth/membership-requests", {
        method: "POST",
        body: JSON.stringify(data),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["membership-requests", "me"],
      });
      queryClient.invalidateQueries({ queryKey: ["auth", "me"] });
    },
  });
}

export function useMyMembershipRequests() {
  return useQuery({
    queryKey: ["membership-requests", "me"],
    queryFn: () =>
      apiFetch<{ data: MembershipRequestSummary[] }>(
        "/api/v1/auth/membership-requests",
      ),
  });
}

export function useCancelMembershipRequest() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/auth/membership-requests/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["membership-requests", "me"],
      });
      queryClient.invalidateQueries({ queryKey: ["auth", "me"] });
    },
  });
}

export function useOrgMembershipRequests(
  org: string,
  opts?: { status?: MembershipRequestStatus; enabled?: boolean },
) {
  const status = opts?.status;
  const qs = status ? `?status=${status}` : "";
  return useQuery({
    queryKey: ["membership-requests", "org", org, status ?? "all"],
    queryFn: () =>
      apiFetch<{ data: MembershipRequestAdminView[] }>(
        `/api/v1/orgs/${org}/membership-requests${qs}`,
      ),
    enabled: opts?.enabled !== false,
  });
}

export function useApproveMembershipRequest(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ uid, role }: { uid: string; role?: string }) =>
      apiFetch<void>(`/api/v1/orgs/${org}/membership-requests/${uid}/approve`, {
        method: "POST",
        body: JSON.stringify(role ? { role } : {}),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["membership-requests", "org", org],
      });
      queryClient.invalidateQueries({ queryKey: ["members", org] });
    },
  });
}

export function useRejectMembershipRequest(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ uid, reason }: { uid: string; reason?: string }) =>
      apiFetch<void>(`/api/v1/orgs/${org}/membership-requests/${uid}/reject`, {
        method: "POST",
        body: JSON.stringify(reason ? { reason } : {}),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["membership-requests", "org", org],
      });
    },
  });
}

// Member hooks
// Ordered most- to least-privileged: owner > admin > user > viewer.
export type MemberRole = "owner" | "admin" | "user" | "viewer";

export interface MemberResponse {
  uid: string;
  userUid: string;
  email: string;
  name?: string;
  avatarUrl?: string;
  role: MemberRole;
  joinedAt?: string;
  createdAt: string;
  // lastSessionActivityAt / lastTokenActivityAt are two DELIBERATELY separate
  // signals — dashboard presence vs. a credential (PAT/OAuth grant) being
  // used — never pre-merged by the API. See src/lib/last-seen.ts for the
  // derivation into one headline value + channel for display.
  lastSessionActivityAt?: string;
  lastTokenActivityAt?: string;
}

export function useMembers(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["members", org],
    queryFn: () =>
      apiFetch<{ data: MemberResponse[] }>(`/api/v1/orgs/${org}/members`),
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

// --- Access review (spec 2026-12-13-11) ---

export interface AccessReviewUserRef {
  uid: string;
  email: string;
}

export interface AccessReviewCredentials {
  active: number;
  lastUsedAt: string | null;
}

export interface AccessReviewRow {
  userUid: string;
  email: string;
  name: string;
  role: MemberRole;
  roleSource: string | null;
  signInMethods: string[];
  twoFactor: { enabled: boolean; totp: boolean; passkeys: number };
  joinedAt: string;
  userCreatedAt: string;
  lastSignInAt: string | null;
  lastActiveAt: string | null;
  tokens: AccessReviewCredentials;
  oauthGrants: AccessReviewCredentials;
  invitedBy: AccessReviewUserRef | null;
}

export interface AccessReviewLast {
  completedAt: string;
  completedBy: AccessReviewUserRef | null;
}

export interface AccessReviewResponse {
  data: AccessReviewRow[];
  lastReview: AccessReviewLast | null;
  generatedAt: string;
}

export function useAccessReview(org: string) {
  return useQuery({
    queryKey: ["access-review", org],
    queryFn: () =>
      apiFetch<AccessReviewResponse>(`/api/v1/orgs/${org}/access-review`),
    enabled: Boolean(org),
    // A non-admin gets a 403: show Permission Denied, never retry.
    retry: false,
  });
}

export function useCompleteAccessReview(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (note: string) =>
      apiFetch<{ lastReview: AccessReviewLast }>(
        `/api/v1/orgs/${org}/access-review/complete`,
        { method: "POST", body: JSON.stringify(note ? { note } : {}) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["access-review", org] });
    },
  });
}

/**
 * Downloads the access review as CSV. Authenticated, so it is fetched with the
 * session token and handed to the browser as a blob, named by the server.
 */
export async function downloadAccessReviewCSV(org: string): Promise<void> {
  const token = getToken();
  const response = await fetch(`/api/v1/orgs/${org}/access-review?format=csv`, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });

  if (!response.ok) {
    throw new Error(i18n.t("accessReview.exportFailed", { ns: "org" }));
  }

  const disposition = response.headers.get("Content-Disposition") ?? "";
  const filename =
    /filename="([^"]+)"/.exec(disposition)?.[1] ?? `access-review-${org}.csv`;
  const url = URL.createObjectURL(await response.blob());

  try {
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    URL.revokeObjectURL(url);
  }
}

/**
 * Downloads the evidence pack of a period (spec 2026-12-13-12). Authenticated
 * with the session token, so it is fetched and handed to the browser as a blob
 * named by the server; `from` and `to` are plain dates read in `timezone`.
 */
export async function downloadEvidencePack(
  org: string,
  range: { from: string; to: string },
  timezone: string,
): Promise<void> {
  const query = new URLSearchParams({ from: range.from, to: range.to, timezone });
  await downloadFile(
    `/api/v1/orgs/${org}/evidence-pack?${query.toString()}`,
    `solidping-evidence-${org}.zip`,
  );
}

// Fetches an authenticated file and hands it to the browser as a download.
// A failure throws the API's message, or the generic "download failed".
async function downloadFile(url: string, fallbackName: string): Promise<void> {
  const token = getToken();
  const response = await fetch(url, {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });

  if (!response.ok) {
    let message = i18n.t("compliance.downloadFailed", { ns: "org" });
    try {
      const body = (await response.json()) as { title?: string; detail?: string };
      message = body.detail || body.title || message;
    } catch {
      // The failure had no JSON body: keep the generic message.
    }
    throw new Error(message);
  }

  const disposition = response.headers.get("Content-Disposition") ?? "";
  const filename = /filename="([^"]+)"/.exec(disposition)?.[1] ?? fallbackName;
  const objectUrl = URL.createObjectURL(await response.blob());

  try {
    const anchor = document.createElement("a");
    anchor.href = objectUrl;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}

// ---------------------------------------------------------------------------
// Monitoring coverage report (spec 2026-12-16-30, screen: 2026-12-16-31).
// The routing, policy and member sections are a snapshot of now; the disabled
// checks cover the period.

export type CoverageRouting = "paged" | "channel_only" | "none";

export type CoverageReason = "no_policy" | "policy_reaches_nobody" | "policy_reaches_no_person";

export type CoverageGapKind =
  | "no_steps"
  | "empty_step"
  | "user_gone"
  | "schedule_gone"
  | "schedule_empty"
  | "schedule_not_started"
  | "integration_off"
  | "severity_skips_people";

export interface CoverageSummary {
  checks: number;
  checksPaged: number;
  checksChannelOnly: number;
  checksUnrouted: number;
  policies: number;
  policiesWithGaps: number;
  policiesReachingNobody: number;
  members: number;
  membersUnreached: number;
  checksDisabledInPeriod: number;
  disabledSecondsTotal: number;
}

export interface CoverageCheckRouting {
  checkUid: string;
  name: string;
  type: string;
  routing: CoverageRouting;
  policyUid?: string;
  policyName?: string;
  policySource: string;
  channels: string[];
  reason?: CoverageReason;
}

export interface CoverageGap {
  /** 1-based; 0 for a gap of the whole policy. */
  step: number;
  kind: CoverageGapKind;
  detail: string;
}

export interface CoveragePolicy {
  policyUid: string;
  name: string;
  reachesPerson: boolean;
  reachesAnyone: boolean;
  gaps: CoverageGap[];
  usedBy: { checks: number; groups: number; orgDefault: boolean };
  unused: boolean;
}

export interface CoverageMember extends MemberCoverage {
  coveredBy: string;
  unreached: boolean;
  hasUnusedMethods: boolean;
}

export interface CoverageDisabledInterval {
  from: string;
  to: string | null;
  disabledBy: string;
  enabledBy: string;
  startedBeforePeriod?: boolean;
}

export interface CoverageDisabledCheck {
  checkUid: string;
  name: string;
  disabledSeconds: number;
  currentlyDisabled: boolean;
  historyTruncated: boolean;
  /** The oldest kept version when historyTruncated. */
  historyStartsAt?: string;
  notes?: string;
  intervals: CoverageDisabledInterval[];
}

export interface MonitoringCoverageReport {
  period: { from: string; to: string };
  generatedAt: string;
  summary: CoverageSummary;
  checks: CoverageCheckRouting[];
  policies: CoveragePolicy[];
  members: CoverageMember[];
  disabledChecks: CoverageDisabledCheck[];
}

function coverageQuery(range: { from: string; to: string }, timezone: string, format?: string) {
  const query = new URLSearchParams({ from: range.from, to: range.to, timezone });
  if (format) query.set("format", format);
  return query.toString();
}

export function useMonitoringCoverage(
  org: string,
  range: { from: string; to: string },
  timezone: string,
  enabled = true,
) {
  return useQuery({
    queryKey: ["monitoring-coverage", org, range.from, range.to, timezone],
    queryFn: () =>
      apiFetch<MonitoringCoverageReport>(
        `/api/v1/orgs/${org}/monitoring-coverage?${coverageQuery(range, timezone)}`,
      ),
    enabled: enabled && Boolean(org),
    retry: false,
  });
}

/** Downloads the report as the coverage.csv of the evidence pack. */
export async function downloadMonitoringCoverageCsv(
  org: string,
  range: { from: string; to: string },
  timezone: string,
): Promise<void> {
  await downloadFile(
    `/api/v1/orgs/${org}/monitoring-coverage?${coverageQuery(range, timezone, "csv")}`,
    `solidping-coverage-${org}.csv`,
  );
}

export function useUpdateMember(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ uid, role }: { uid: string; role: MemberRole }) =>
      apiFetch<MemberResponse>(`/api/v1/orgs/${org}/members/${uid}`, {
        method: "PATCH",
        body: JSON.stringify({ role }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["members", org] });
    },
  });
}

export function useRemoveMember(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/members/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["members", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

// DeleteOrgResponse is the login-shaped session DELETE /orgs/:org answers with:
// the org the caller's token named is gone, so the server mints a replacement
// scoped to a surviving org — or an org-less one (no `organization`, no
// `refreshToken`) when the caller belongs to nothing any more.
export interface DeleteOrgResponse {
  accessToken?: string;
  refreshToken?: string;
  expiresIn?: number;
  user?: {
    uid: string;
    email: string;
    name?: string;
    avatarUrl?: string;
    role: string;
  };
  organization?: { uid: string; slug: string; name?: string };
  organizations?: {
    slug: string;
    name?: string;
    logoUrl?: string;
    role: string;
  }[];
  loginAction?: string;
}

// useDeleteOrg deletes the whole organization. Owner-only, enforced server-side
// by the RequireOrgOwner middleware — an admin gets a 403 even if the UI slipped
// and showed them the button. The body repeats the slug as confirmation.
//
// Deliberately NO cache invalidation here. `queryClient.clear()` used to run in
// onSuccess, i.e. while the app was still mounted on the deleted org's routes:
// every cleared query immediately refetched against a slug that now 404s, and
// those failures raced the navigation into "session expired". The caller adopts
// the returned session, navigates away, and only then evicts the dead org's
// queries (see organization.settings.tsx).
export function useDeleteOrg(org: string) {
  return useMutation({
    mutationFn: (slug: string) =>
      apiFetch<DeleteOrgResponse>(`/api/v1/orgs/${org}`, {
        method: "DELETE",
        body: JSON.stringify({ slug }),
      }),
  });
}

// --- Organization profile (name / slug / logo) -----------------------------
// Owner-only, enforced server-side by RequireOrgOwner (spec 2026-08-08-12).

export interface UpdateOrgProfileRequest {
  name?: string;
  slug?: string;
  // An absolute http(s) URL sets the logo; null clears it; omit to leave it
  // untouched (the server distinguishes "absent" from "null").
  logoUrl?: string | null;
}

export interface OrgProfileResponse {
  uid: string;
  slug: string;
  name: string;
  logoUrl: string | null;
  // Set only when the slug changed. The old slug keeps redirecting to the new
  // one until another organization claims it.
  previousSlug?: string;
  // A rename re-mints the session for the new slug — the caller must adopt it
  // (AuthContext.adoptRenamedOrgSession) before navigating.
  accessToken?: string;
  refreshToken?: string;
  expiresIn?: number;
  tokenType?: string;
}

export function useUpdateOrgProfile(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: UpdateOrgProfileRequest) =>
      apiFetch<OrgProfileResponse>(`/api/v1/orgs/${org}`, {
        method: "PATCH",
        body: JSON.stringify(data),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["org-settings", org] });
    },
  });
}

// useUploadOrgLogo posts the image as multipart/form-data. The Content-Type
// header is deliberately left unset so the browser adds the multipart boundary.
export function useUploadOrgLogo(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (file: File) => {
      const body = new FormData();
      body.append("logo", file);
      return apiFetch<OrgProfileResponse>(`/api/v1/orgs/${org}/logo`, {
        method: "POST",
        body,
      });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["org-settings", org] });
    },
  });
}

export function useClearOrgLogo(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<OrgProfileResponse>(`/api/v1/orgs/${org}/logo`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["org-settings", org] });
    },
  });
}

export interface InviteInfo {
  orgName: string;
  orgSlug: string;
  email: string;
  role: string;
}

export function useInviteInfo(token: string) {
  return useQuery({
    queryKey: ["invite-info", token],
    queryFn: () =>
      apiFetch<InviteInfo>(`/api/v1/auth/invite/${token}`, {
        skipAuth: true,
      }),
    enabled: !!token,
  });
}

export interface AcceptInviteResponse {
  accessToken: string;
  user: {
    uid: string;
    email: string;
    name?: string;
    avatarUrl?: string;
    role: string;
  };
  organization: { uid: string; slug: string; name?: string };
  organizations?: Array<{ slug: string; name?: string; role: string }>;
}

export function useAcceptInvite() {
  return useMutation({
    // Signed in, the bearer must go out: an invitation for an existing account
    // is accepted only by that account (spec 2026-10-16-06), and the normal
    // 401 refresh applies. Signed out (the create-account form) stays
    // anonymous.
    // locale/timezone seed the preferences of an account the acceptance
    // creates (spec 2026-10-21-01); an existing account keeps its own.
    mutationFn: (data: {
      token: string;
      name?: string;
      password?: string;
      locale?: string;
      timezone?: string;
    }) =>
      apiFetch<AcceptInviteResponse>("/api/v1/auth/accept-invite", {
        method: "POST",
        body: JSON.stringify(data),
        skipAuth: !getToken(),
      }),
  });
}

// Org settings hooks
export interface OrgSettings {
  registrationEmailPattern: string;
  // Org-level auth.session_max_duration override, in seconds. Absent/null
  // when the org has no override and inherits the system-wide default (see
  // server OrgSettingsResponse — spec 2026-07-08-01 B.4).
  sessionMaxDurationSeconds?: number | null;
  // Org-wide default escalation policy for checks that resolve to no policy of
  // their own (check → group → org default → none). null/absent = unset.
  defaultEscalationPolicyUid?: string | null;
  // How many live checks currently resolve to no policy of their own — the
  // blast radius of setting/changing the org default. Always present.
  inheritingCheckCount?: number;
  // Org-level default for path-trace-on-failure (spec 2026-08-21-10). Applies
  // to every check whose own `tracerouteOnFailure` is `inherit`. Always
  // present, and true for an org that never set it.
  tracerouteOnFailure?: boolean;
  // Whether the dash0 availability surfaces leave planned-maintenance probes
  // out (spec 2026-12-09-01). Always present, true for an org that never set it.
  availabilityExcludeMaintenance?: boolean;
  // Origins allowed to frame this org's public status pages (spec
  // 2026-09-25-28), rendered into the page's CSP frame-ancestors. Always
  // present; empty means only the SolidPing origin itself may frame them.
  statusPageAllowedEmbedOrigins?: string[];
  // Org default incident reminder interval in seconds (spec 2026-10-12-16),
  // for every check whose own value is null. Always present; 0 (off) when
  // the org never set it.
  reminderIntervalSeconds?: number;
  // `optional` or `required` browser sealing of check secrets (spec
  // 2026-11-08-01). Always present.
  browserSealingMode?: "optional" | "required";
  // Org-wide two-factor requirement (spec 2026-12-13-10). Always present;
  // true when the server switch enforces it.
  requireTwoFactor?: boolean;
  // The server switch (auth.require_two_factor) enforces it: the toggle is locked.
  requireTwoFactorEnforcedByServer?: boolean;
  // Members with no second factor: blocked, or blocked once it is turned on.
  membersWithoutTwoFactor?: number;
  // Audit log retention (spec 2026-12-16-32): the effective number of days
  // (0 = kept for ever), whether the org raised it, the server window and the
  // highest value an owner may set.
  auditRetentionDays?: number;
  auditRetentionSource?: "organization" | "server";
  auditRetentionDefaultDays?: number;
  auditRetentionMaxDays?: number;
}

export function useOrgSettings(org: string, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ["org-settings", org],
    queryFn: () => apiFetch<OrgSettings>(`/api/v1/orgs/${org}/settings`),
    // Admin-only endpoint: callers outside the settings page pass
    // `enabled: isAdmin` so members never fire a request that answers 403.
    enabled: options.enabled ?? true,
  });
}

/**
 * Whether the org named by the URL exists, for a session that is not a member
 * of it (solidping-business#150). The org-scoped routes answer 404
 * ORGANIZATION_NOT_FOUND for a slug that resolves to nothing, whoever asks,
 * and 403 for an existing org the session can't use, so one cheap list call
 * settles it. Any answer but that 404 counts as "exists": a failed probe must
 * not tell anyone their org is gone.
 */
export function useOrgExists(org: string, enabled: boolean) {
  return useQuery({
    queryKey: ["org-exists", org],
    queryFn: async () => {
      try {
        await apiFetch(`/api/v1/orgs/${org}/checks?limit=1`);
        return true;
      } catch (error) {
        return !(
          error instanceof ApiError &&
          error.status === 404 &&
          error.code === "ORGANIZATION_NOT_FOUND"
        );
      }
    },
    enabled,
    retry: false,
  });
}

export interface UpdateOrgSettingsRequest {
  registrationEmailPattern?: string;
  // A value <= 0 clears the override (org reverts to inheriting the
  // system-wide value); omit the field entirely to leave it untouched.
  sessionMaxDurationSeconds?: number;
  // A UID sets the org default escalation policy; "" clears it; omit to leave
  // it untouched.
  defaultEscalationPolicyUid?: string;
  // Org-level default for path-trace-on-failure; omit to leave it untouched.
  tracerouteOnFailure?: boolean;
  // Availability excludes planned maintenance; omit to leave it untouched.
  availabilityExcludeMaintenance?: boolean;
  // Replaces the status-page embed allowlist; [] clears it; omit to leave it
  // untouched. Each entry must be a scheme+host origin.
  statusPageAllowedEmbedOrigins?: string[];
  // Org default reminder interval: 0 is off, otherwise 900..86400 seconds;
  // omit to leave it untouched.
  reminderIntervalSeconds?: number;
  browserSealingMode?: "optional" | "required";
  // Turns the org-wide two-factor requirement on or off; 409 when the caller
  // has no second factor (on) or the server enforces it (off).
  requireTwoFactor?: boolean;
  // Owners only: 0 goes back to the server window, otherwise above the window
  // and at most the maximum.
  auditRetentionDays?: number;
}

export function useUpdateOrgSettings(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: UpdateOrgSettingsRequest) =>
      apiFetch<OrgSettings>(`/api/v1/orgs/${org}/settings`, {
        method: "PATCH",
        body: JSON.stringify(data),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["org-settings", org] });
    },
  });
}

/**
 * Whether stored secrets are in plaintext because no master key is set. Only
 * /auth/me knows, and only for a super admin: everyone else gets false without
 * a request.
 */
export function useCredentialsEncryptionDisabled(enabled: boolean) {
  return useQuery({
    queryKey: ["auth-me", "credentials-encryption"],
    queryFn: () =>
      apiFetch<{ credentialsEncryptionDisabled?: boolean }>("/api/v1/auth/me"),
    select: (data) => Boolean(data.credentialsEncryptionDisabled),
    enabled,
    staleTime: 15 * 60 * 1000,
  });
}

// Server hooks
export function useHealth() {
  return useQuery({
    queryKey: ["health"],
    queryFn: () => apiFetch<{ status?: string }>("/api/mgmt/health"),
    refetchInterval: 30000,
  });
}

export function useVersion() {
  return useQuery({
    queryKey: ["version"],
    queryFn: () =>
      apiFetch<{
        version?: string;
        commit?: string;
        gitTime?: string;
      }>("/api/mgmt/version"),
    // Poll for server redeploys (spec 2026-08-28-01: dash0 has no way to
    // tell the user their loaded app is older than the running server).
    // "always" ignores staleness so a laptop waking from sleep refetches on
    // focus/visibilitychange immediately instead of waiting out the rest of
    // the interval.
    refetchInterval: 15 * 60 * 1000,
    refetchOnWindowFocus: "always",
  });
}

/** One row of the dev-only email template catalog (GET /api/mgmt/email-preview). */
export interface EmailTemplateSummary {
  template: string;
  subject: string;
  hasText: boolean;
  previewUrl: string;
  error?: string;
}

/**
 * Lists the previewable email templates. The endpoint only exists when the
 * server runs with SP_RUNMODE=test — outside it the query 404s and the page
 * shows its "not available" state rather than an error toast.
 */
// locale is the preview language (en when omitted); the subjects come back in
// it.
export function useEmailPreviewIndex(locale: string = "en") {
  return useQuery({
    queryKey: ["email-preview-index", locale],
    queryFn: () =>
      apiFetch<{ data: EmailTemplateSummary[] }>(
        locale === "en"
          ? "/api/mgmt/email-preview"
          : `/api/mgmt/email-preview?locale=${encodeURIComponent(locale)}`,
      ),
    staleTime: 30000,
    retry: false,
  });
}

// Bulk test checks hooks
export interface BulkCreateChecksParams {
  org: string;
  type: string;
  slug: string;
  url?: string;
  name?: string;
  period?: string;
  count: number;
}

export interface BulkCreateChecksResponse {
  created: number;
  failed: number;
  errors?: string[];
  firstSlug?: string;
  lastSlug?: string;
}

export interface BulkDeleteChecksResponse {
  deleted: number;
}

export function useBulkCreateChecks() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      org,
      type,
      slug,
      url,
      name,
      period,
      count,
    }: BulkCreateChecksParams) => {
      const params = new URLSearchParams({
        type,
        slug,
        count: String(count),
        org,
      });
      if (url) params.set("url", url);
      if (name) params.set("name", name);
      if (period) params.set("period", period);
      return apiFetch<BulkCreateChecksResponse>(
        `/api/v1/test/checks/bulk?${params}`,
        { method: "POST" },
      );
    },
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({ queryKey: ["checks", variables.org] });
    },
  });
}

export function useBulkDeleteChecks() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      org,
      slug,
      count,
    }: {
      org: string;
      slug: string;
      count: number;
    }) => {
      const params = new URLSearchParams({
        slug,
        count: String(count),
        org,
      });
      return apiFetch<BulkDeleteChecksResponse>(
        `/api/v1/test/checks/bulk?${params}`,
        { method: "DELETE" },
      );
    },
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({ queryKey: ["checks", variables.org] });
    },
  });
}

// Generate data hook
export interface GenerateDataParams {
  org: string;
  name: string;
  checkPeriodSec: number;
  startDate: string;
  failureRate: number;
  failureBurstSec: number;
  avgDurationMs: number;
}

export interface GenerateDataResponse {
  checkUid: string;
  checkSlug: string;
  resultsCount: number;
}

export function useGenerateData() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (params: GenerateDataParams) =>
      apiFetch<GenerateDataResponse>("/api/v1/test/generate-data", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(params),
      }),
    onSuccess: (_, variables) => {
      queryClient.invalidateQueries({ queryKey: ["checks", variables.org] });
    },
  });
}

// Reset hooks
export interface ResetChecksResponse {
  deleted: number;
  failed: number;
}

export function useDeleteAllChecks() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (org: string) =>
      apiFetch<ResetChecksResponse>(`/api/v1/test/checks/all?org=${org}`, {
        method: "DELETE",
      }),
    onSuccess: (_, org) => {
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

// System parameters hooks
export interface SystemParameter {
  key: string;
  value: unknown;
  secret: boolean;
  updatedAt: string;
}

interface SystemParametersResponse {
  data: SystemParameter[];
  // Keys whose effective value is forced by an SP_* environment variable, so
  // a DB edit made here would appear not to take effect. Names only, no values.
  envOverrides?: string[];
}

async function fetchSystemParameters(): Promise<SystemParametersResponse> {
  const response = await apiFetch<SystemParametersResponse>(
    "/api/v1/system/parameters",
  );
  return {
    data: response.data || [],
    envOverrides: response.envOverrides || [],
  };
}

export interface DiscordSetupInfo {
  baseUrl: string;
  baseUrlIsDefault: boolean;
  loginRedirectUri: string;
  installRedirectUri: string;
  interactionsUrl: string;
}

/** Discord developer-portal values, computed server-side from the base URL. */
export function useDiscordSetup() {
  return useQuery({
    queryKey: ["discord-setup"],
    queryFn: () => apiFetch<DiscordSetupInfo>("/api/v1/system/discord-setup"),
  });
}

export interface SystemUsageResponse {
  enabled: boolean;
  disabledReason: string;
  endpoint: string;
  optOutEnvVar: string;
  nextPingAt?: string;
  lastSentAt?: string;
  lastStatus: string;
  payload: Record<string, unknown> | null;
}

/** GET /api/v1/system/usage: the exact usage-ping payload and its schedule. */
export function useSystemUsage() {
  return useQuery({
    queryKey: ["system-usage"],
    queryFn: () => apiFetch<SystemUsageResponse>("/api/v1/system/usage"),
  });
}

export function useSystemParameters() {
  return useQuery({
    queryKey: ["system-parameters"],
    queryFn: fetchSystemParameters,
    select: (response: SystemParametersResponse) => response.data,
  });
}

/**
 * Parameter keys currently overridden by an environment variable. Shares the
 * `system-parameters` query cache, so this costs no extra request.
 */
export function useSystemParameterEnvOverrides() {
  return useQuery({
    queryKey: ["system-parameters"],
    queryFn: fetchSystemParameters,
    select: (response: SystemParametersResponse) => response.envOverrides ?? [],
  });
}

// Per-worker check-lane load report (super-admin): job counts, summed
// cost/delay EWMAs, and summed duty cycle per lane, computed server-side.
export interface LaneLoadStats {
  jobs: number;
  costEwmaSumMs: number;
  delayEwmaSumMs: number;
  dutySumPct: number;
}

export interface WorkerLaneLoad {
  workerUid: string;
  name: string;
  region?: string;
  lastActiveAt?: string;
  fast: LaneLoadStats;
  slow: LaneLoadStats;
}

export function useSchedulingLaneLoad() {
  return useQuery({
    queryKey: ["system-scheduling-lane-load"],
    queryFn: async () => {
      const response = await apiFetch<{ data: WorkerLaneLoad[] }>(
        "/api/v1/system/scheduling/lane-load",
      );
      return response.data || [];
    },
    refetchInterval: 30000,
  });
}

// Worker capacity (super-admin): the daily scheduling review's per-region
// sizing, run now as a dry run, and the verdicts of the last daily review.
export type CapacityVerdict = "add" | "remove" | "ok" | "unknown";

export type CapacityAdviceCode =
  | "no_worker"
  | "pool_unreported"
  | "raise_pool"
  | "add_worker"
  | "remove_worker"
  | "lower_pool"
  | "ok";

export interface RegionCapacity {
  /** Unique key of the row: a private region carries its organization. */
  key?: string;
  region: string;
  /** Slug of a private region's organization (absent for a shared region). */
  organization?: string;
  workers: number;
  capacity: number;
  fastLaneReserved: number;
  avgBusy: number;
  peakBusy: number;
  /** Busiest second of the slow-lane checks alone (absent from older servers). */
  slowPeakBusy?: number;
  delayP95Ms: number;
  verdict: CapacityVerdict;
  recommendedCapacity: number;
  advice: string;
  adviceCode?: CapacityAdviceCode;
  poolPerWorker?: number;
  capacityWithoutLargest?: number;
  neededWithoutLargest?: number;
  busiestSeconds?: { second: number; load: number }[];
  minutePeaks?: number[];
}

export interface SchedulingLoadStats {
  mean: number;
  peak: number;
  peakRatio: number;
  excess: number;
  crowdedSeconds: number;
}

export interface SchedulingReview {
  at: string;
  checks: number;
  movableChecks: number;
  dryRun: boolean;
  spread: {
    moves: { checkUid: string; from: number; to: number; delta: number }[] | null;
    before: Record<string, SchedulingLoadStats>;
    after: Record<string, SchedulingLoadStats>;
    dropped: boolean;
  };
  sizing: RegionCapacity[] | null;
}

export interface LastSchedulingReview {
  at: string;
  regions: {
    region: string;
    organization?: string;
    verdict: CapacityVerdict;
    adviceCode?: CapacityAdviceCode;
    advice: string;
  }[];
}

export function useSchedulingReview() {
  return useQuery({
    queryKey: ["mgmt-scheduling-review"],
    queryFn: async () => {
      const response = await apiFetch<{ data: SchedulingReview }>(
        "/api/mgmt/scheduling/review",
      );
      return response.data;
    },
    refetchInterval: 60000,
  });
}

export function useLastSchedulingReview(enabled: boolean) {
  return useQuery({
    queryKey: ["mgmt-scheduling-review-last"],
    queryFn: async () => {
      const response = await apiFetch<{ data: LastSchedulingReview | null }>(
        "/api/mgmt/scheduling/review/last",
      );
      return response.data;
    },
    enabled,
    staleTime: 15 * 60 * 1000,
  });
}

export function useSetSystemParameter() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      key,
      value,
      secret,
    }: {
      key: string;
      value: unknown;
      secret?: boolean;
    }) =>
      apiFetch<SystemParameter>(`/api/v1/system/parameters/${key}`, {
        method: "PUT",
        body: JSON.stringify({ value, secret }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["system-parameters"] });
      // auth.* parameters are applied live (spec 2026-11-25-02): refresh the
      // sign-in providers the login page and the auth settings page show.
      queryClient.invalidateQueries({ queryKey: ["providers"] });
    },
  });
}

// Slack Socket Mode status hook
export interface SlackSocketStatus {
  enabled: boolean;
  connected: boolean;
  lastConnectedAt?: string;
  lastError?: string;
  teamCount?: number;
}

export function useSlackSocketStatus() {
  return useQuery({
    queryKey: ["slack-socket-status"],
    queryFn: async () =>
      apiFetch<SlackSocketStatus>("/api/v1/integrations/slack/socket/status"),
    refetchInterval: 5000,
    refetchIntervalInBackground: false,
  });
}

// Discord Gateway status hook. The Gateway is what carries everything a human
// types at the bot (thread replies, mention commands); the HTTP interactions
// endpoint only carries buttons and slash commands.
export interface DiscordGatewayStatus {
  enabled: boolean;
  connected: boolean;
  lastConnectedAt?: string;
  lastError?: string;
  guildCount?: number;
  botUserId?: string;
}

export function useDiscordGatewayStatus() {
  return useQuery({
    queryKey: ["discord-gateway-status"],
    queryFn: async () =>
      apiFetch<DiscordGatewayStatus>(
        "/api/v1/integrations/discord/gateway/status",
      ),
    refetchInterval: 5000,
    refetchIntervalInBackground: false,
  });
}

// Operator notifications (Server -> Notifications). The instance-level
// subscription of super admins to platform events, delivered through each
// recipient's own notification routes.
export interface OperatorNotificationRecipient {
  userUid: string;
  email: string;
  name?: string;
  /** False only for a stale subscription: someone who lost super_admin. */
  superAdmin: boolean;
  /** Events this user is currently subscribed to. */
  events: string[];
  /** Distinct contact types the user can be reached on. Empty = nothing would be delivered. */
  routes: string[];
}

export interface OperatorNotificationsConfig {
  enabled: boolean;
  events: string[];
  recipients: OperatorNotificationRecipient[];
}

export interface OperatorNoticeTestResult {
  delivered: number;
  failed: number;
  skipped: number;
  routes: number;
}

export function useOperatorNotifications() {
  return useQuery({
    queryKey: ["operator-notifications"],
    queryFn: async () =>
      apiFetch<OperatorNotificationsConfig>(
        "/api/v1/system/operator-notifications",
      ),
  });
}

export function useSaveOperatorNotifications() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: {
      enabled: boolean;
      recipients: { userUid: string; events: string[] }[];
    }) =>
      apiFetch<OperatorNotificationsConfig>(
        "/api/v1/system/operator-notifications",
        { method: "PUT", body: JSON.stringify(body) },
      ),
    onSuccess: (data) => {
      queryClient.setQueryData(["operator-notifications"], data);
    },
  });
}

export function useSendOperatorNoticeTest() {
  return useMutation({
    mutationFn: () =>
      apiFetch<OperatorNoticeTestResult>(
        "/api/v1/system/operator-notifications/test",
        { method: "POST" },
      ),
  });
}

export function useTestEmail() {
  return useMutation({
    mutationFn: (recipient: string) =>
      apiFetch<{ sent: boolean; message: string }>(
        "/api/v1/system/test-email",
        {
          method: "POST",
          body: JSON.stringify({ recipient }),
        },
      ),
  });
}

// Region hooks
export function useRegions(org: string) {
  return useQuery({
    queryKey: ["regions", org],
    queryFn: async () => {
      const response = await apiFetch<{
        data?: RegionDefinition[];
        defaultRegions?: string[];
      }>(`/api/v1/orgs/${org}/regions`);
      return {
        regions: response.data || [],
        defaultRegions: response.defaultRegions || [],
      };
    },
    enabled: !!org,
  });
}

// Region management (spec 2026-12-14-01).

/** An org's default regions: its own list (empty when it inherits) and the
 * list it inherits (the system default regions, else every cloud region). */
export interface OrgDefaultRegions {
  regions: string[];
  inherited: string[];
}

export function useOrgDefaultRegions(org: string, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ["org-default-regions", org],
    queryFn: () => apiFetch<OrgDefaultRegions>(`/api/v1/orgs/${org}/regions/defaults`),
    // Admin-only endpoint.
    enabled: !!org && (options.enabled ?? true),
  });
}

export function useSetOrgDefaultRegions(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (regions: string[]) =>
      apiFetch<OrgDefaultRegions>(`/api/v1/orgs/${org}/regions/defaults`, {
        method: "PUT",
        body: JSON.stringify({ regions }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["org-default-regions", org] });
      queryClient.invalidateQueries({ queryKey: ["regions", org] });
    },
  });
}

/** The cloud region list and the system default regions (super admin). */
export interface SystemRegionConfig {
  regions: { slug: string; emoji: string; name: string }[];
  defaultRegions: string[];
  /** SP_REGIONS is set: the server rewrites the list from it at every boot. */
  managedByEnv?: boolean;
}

export function useSystemRegionConfig() {
  return useQuery({
    queryKey: ["system-regions"],
    queryFn: () => apiFetch<SystemRegionConfig>("/api/v1/system/regions"),
  });
}

export function useSetSystemRegionConfig() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (config: Omit<SystemRegionConfig, "managedByEnv">) =>
      apiFetch<SystemRegionConfig>("/api/v1/system/regions", {
        method: "PUT",
        body: JSON.stringify(config),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["system-regions"] });
      queryClient.invalidateQueries({ queryKey: ["system-region-health"] });
      queryClient.invalidateQueries({ queryKey: ["regions"] });
      queryClient.invalidateQueries({ queryKey: ["org-default-regions"] });
    },
  });
}

/** One row of GET /system/regions/health. */
export interface RegionHealthRow {
  slug: string;
  /** Owning org of a private (`@`) region; absent for a cloud region. */
  organization?: string;
  declared: boolean;
  liveWorkers: number;
  awakeWorkers: number;
  lastWorkerSeenAt: string | null;
  checksReferencing: number;
  jobs: number;
  jobsOverdue: number;
  oldestOverdueAt: string | null;
  /** Something depends on the region and nothing live serves it. */
  ghost: boolean;
}

export function useSystemRegionHealth() {
  return useQuery({
    queryKey: ["system-region-health"],
    queryFn: () =>
      apiFetch<{ regions: RegionHealthRow[]; ghostCount: number; generatedAt: string }>(
        "/api/v1/system/regions/health",
      ),
    refetchInterval: 60_000,
  });
}

export interface SampleConfig {
  name: string;
  slug: string;
  periodSeconds: number;
  config: Record<string, unknown>;
}

export interface CheckTypeInfo {
  type: string;
  description: string;
  labels: string[];
  enabled: boolean;
  disabledReason?: string;
  minPeriodSeconds?: number;
  maxPeriodSeconds?: number;
  defaultPeriodSeconds?: number;
  /**
   * True when the type can be run through an SSH check's tunnel — i.e. its
   * config may carry `tunnelCheckUid`. Server-declared capability metadata, so
   * the form gates its tunnel selector on this rather than on a hard-coded
   * type list that would drift as more checkers gain tunnel support.
   */
  supportsTunnel?: boolean;
  /**
   * True when the type honors the shared `ipVersion` config key
   * (auto/ipv4/ipv6). Server-declared capability metadata, for the same reason
   * as supportsTunnel: the form gates its selector on this rather than on a
   * hard-coded type list.
   */
  supportsIpVersion?: boolean;
  /**
   * True when the type's config accepts a local Unix socket target in place of
   * a host and port (spec 2026-11-24-01). Server-declared, like supportsTunnel.
   */
  supportsLocalSocket?: boolean;
  /**
   * True when this server's own workers accept a Unix socket target for the
   * type (an operator allowlist is set, and the deployment is not SaaS). A
   * check pinned to private locations only may use one either way.
   */
  localSocketOnServer?: boolean;
  /**
   * Top-level config keys this type stores encrypted. Their values never come
   * back on a read, so the check form uses this to know which keys it must NOT
   * carry over when it preserves the config keys its own form does not model
   * (spec 2026-09-11-01).
   */
  secretFields?: string[];
  /**
   * Config keys that decide where the type's secrets go (url, host, port,
   * database, tunnel). Browser-sealed secrets are bound to their digest
   * (spec 2026-11-11-01): changing one needs the secrets typed again.
   */
  targetFields?: string[];
  /** Set on a type loaded from a server plugin (spec 2026-10-17-05). */
  plugin?: { name: string; version: string };
  /**
   * True when the type lists what its target holds (spec 2026-12-19-02): a
   * check of the type may carry the `discovery` config key.
   */
  supportsDiscovery?: boolean;
  /** Default of `discovery.goneAfter` for the type. */
  defaultGoneAfter?: number;
  /** The listings of the type can create checks: `discovery.autoCreate` (spec 2026-12-22-01). */
  supportsAutoCreate?: boolean;
}

/** A check type's config JSON Schema (GET /api/v1/orgs/:org/check-types/:type/schema). */
export type CheckConfigSchema = Record<string, unknown>;

/**
 * Reads the schema through the org route, which also serves the plugin types
 * the org's private-location agents reported (spec 2026-10-17-05 §18).
 */
export function useCheckConfigSchema(org: string, checkType: string, enabled = true) {
  return useQuery({
    queryKey: ["check-types", org, "schema", checkType],
    queryFn: () =>
      apiFetch<CheckConfigSchema>(
        `/api/v1/orgs/${encodeURIComponent(org)}/check-types/${encodeURIComponent(checkType)}/schema`,
      ),
    staleTime: 5 * 60 * 1000,
    enabled: enabled && !!org && !!checkType,
  });
}

export function useCheckTypes(org: string) {
  return useQuery({
    queryKey: ["check-types", org],
    queryFn: async () => {
      const response = await apiFetch<{ data: CheckTypeInfo[] }>(
        `/api/v1/orgs/${org}/check-types`,
      );
      return response.data || [];
    },
    staleTime: 5 * 60 * 1000, // 5 min cache — types rarely change
    enabled: !!org,
  });
}

export function useSampleConfigs(checkType: string) {
  return useQuery({
    queryKey: ["check-types", "samples", checkType],
    queryFn: async () => {
      const response = await apiFetch<{
        data: Array<{ checkType: string; samples: SampleConfig[] }>;
      }>(`/api/v1/check-types/samples?type=${encodeURIComponent(checkType)}`);
      return response.data?.[0]?.samples || [];
    },
    staleTime: 10 * 60 * 1000,
    enabled: false, // manually triggered via refetch
  });
}

// ============================================================================
// On-call schedules
// ============================================================================

export type OnCallRotationType = "daily" | "weekly";

export interface OnCallUserRef {
  uid: string;
  name: string;
  email: string;
}

export interface OnCallSchedule {
  uid: string;
  name: string;
  description?: string;
  timezone: string;
  rotationType: OnCallRotationType;
  handoffTime: string;
  handoffWeekday?: number;
  startAt: string;
  icalEnabled: boolean;
  createdAt: string;
  updatedAt: string;
  userUids?: string[];
  currentlyOnCall?: OnCallUserRef;
}

export interface OnCallPreviewSlot {
  userUid: string;
  from: string;
  to: string;
}

export interface OnCallOverride {
  uid: string;
  scheduleUid: string;
  userUid: string;
  startAt: string;
  endAt: string;
  reason?: string;
  createdByUid?: string;
  createdAt: string;
}

export interface CreateOnCallScheduleRequest {
  name: string;
  description?: string;
  timezone: string;
  rotationType: OnCallRotationType;
  handoffTime: string;
  handoffWeekday?: number;
  startAt: string;
  userUids: string[];
}

export interface UpdateOnCallScheduleRequest {
  name?: string;
  description?: string;
  timezone?: string;
  rotationType?: OnCallRotationType;
  handoffTime?: string;
  handoffWeekday?: number;
  startAt?: string;
  userUids?: string[];
}

export interface CreateOnCallOverrideRequest {
  userUid: string;
  startAt: string;
  endAt: string;
  reason?: string;
}

export function useOnCallSchedules(org: string) {
  return useQuery({
    queryKey: ["onCallSchedules", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: OnCallSchedule[] }>(
        `/api/v1/orgs/${org}/on-call-schedules`,
      );
      return response.data || [];
    },
    enabled: !!org,
  });
}

export function useOnCallSchedule(org: string, uid: string) {
  return useQuery({
    queryKey: ["onCallSchedules", org, uid],
    queryFn: () =>
      apiFetch<OnCallSchedule>(`/api/v1/orgs/${org}/on-call-schedules/${uid}`),
    enabled: !!org && !!uid,
  });
}

export function useOnCallSchedulePreview(org: string, uid: string, days = 14) {
  return useQuery({
    queryKey: ["onCallSchedules", org, uid, "preview", days],
    queryFn: async () => {
      const response = await apiFetch<{ data?: OnCallPreviewSlot[] }>(
        `/api/v1/orgs/${org}/on-call-schedules/${uid}/preview?days=${days}`,
      );
      return response.data || [];
    },
    enabled: !!org && !!uid,
  });
}

export function useOnCallScheduleOverrides(org: string, uid: string) {
  return useQuery({
    queryKey: ["onCallSchedules", org, uid, "overrides"],
    queryFn: async () => {
      const response = await apiFetch<{ data?: OnCallOverride[] }>(
        `/api/v1/orgs/${org}/on-call-schedules/${uid}/overrides`,
      );
      return response.data || [];
    },
    enabled: !!org && !!uid,
  });
}

export function useCreateOnCallSchedule(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: CreateOnCallScheduleRequest) =>
      apiFetch<OnCallSchedule>(`/api/v1/orgs/${org}/on-call-schedules`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["onCallSchedules", org] });
    },
  });
}

export function useUpdateOnCallSchedule(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: UpdateOnCallScheduleRequest) =>
      apiFetch<OnCallSchedule>(`/api/v1/orgs/${org}/on-call-schedules/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["onCallSchedules", org] });
    },
  });
}

export function useDeleteOnCallSchedule(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/on-call-schedules/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["onCallSchedules", org] });
    },
  });
}

export function useCreateOnCallOverride(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: CreateOnCallOverrideRequest) =>
      apiFetch<OnCallOverride>(
        `/api/v1/orgs/${org}/on-call-schedules/${uid}/overrides`,
        { method: "POST", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["onCallSchedules", org, uid, "overrides"],
      });
      queryClient.invalidateQueries({
        queryKey: ["onCallSchedules", org, uid, "preview"],
      });
    },
  });
}

export function useDeleteOnCallOverride(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (overrideUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/on-call-schedules/${uid}/overrides/${overrideUid}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["onCallSchedules", org, uid, "overrides"],
      });
      queryClient.invalidateQueries({
        queryKey: ["onCallSchedules", org, uid, "preview"],
      });
    },
  });
}

export interface OnCallICalFeedResponse {
  secret: string;
  url: string;
}

export function useEnableOnCallICalFeed(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<OnCallICalFeedResponse>(
        `/api/v1/orgs/${org}/on-call-schedules/${uid}/ical-feed/enable`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["onCallSchedules", org, uid],
      });
    },
  });
}

export function useDisableOnCallICalFeed(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/on-call-schedules/${uid}/ical-feed/disable`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["onCallSchedules", org, uid],
      });
    },
  });
}

export function useRotateOnCallICalFeed(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<OnCallICalFeedResponse>(
        `/api/v1/orgs/${org}/on-call-schedules/${uid}/ical-feed/rotate`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["onCallSchedules", org, uid],
      });
    },
  });
}

// Escalation policies — orchestration that fires steps in order with
// delays, with cancellation on ack/snooze/resolve. Distinct from
// check_connections (per-check broadcast).
export type EscalationTargetType =
  | "user"
  | "schedule"
  | "connection"
  | "all_admins";

export interface EscalationPolicyTarget {
  uid?: string;
  type: EscalationTargetType;
  targetUid?: string;
  position?: number;
}

export interface EscalationPolicyStep {
  uid?: string;
  position: number;
  delaySeconds: number;
  // severityUid points at the per-org Severity row that gates which
  // channel-types fire when this step pages. null/undefined means
  // "no severity filter — fall through to the target's own channel".
  severityUid?: string | null;
  targets: EscalationPolicyTarget[];
}

// Severity is the per-org channel-set primitive (spec 2026-05-08-03).
// `channels` is a list of channel-type strings (e.g. "email", "slack",
// "sms", "voice", "critical_push").
export interface Severity {
  uid: string;
  slug: string;
  name: string;
  description?: string;
  channels: string[];
  isDefault: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface CreateSeverityRequest {
  slug: string;
  name: string;
  description?: string;
  channels: string[];
  isDefault?: boolean;
}

export interface UpdateSeverityRequest {
  slug?: string;
  name?: string;
  description?: string;
  channels?: string[];
  isDefault?: boolean;
}

export function useSeverities(org: string) {
  return useQuery({
    queryKey: ["severities", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: Severity[] }>(
        `/api/v1/orgs/${org}/severities`,
      );
      return response.data || [];
    },
    enabled: !!org,
  });
}

export function useSeverity(org: string, identifier: string) {
  return useQuery({
    queryKey: ["severity", org, identifier],
    queryFn: () =>
      apiFetch<Severity>(`/api/v1/orgs/${org}/severities/${identifier}`),
    enabled: !!org && !!identifier,
  });
}

export function useCreateSeverity(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: CreateSeverityRequest) =>
      apiFetch<Severity>(`/api/v1/orgs/${org}/severities`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["severities", org] });
    },
  });
}

export function useUpdateSeverity(org: string, identifier: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: UpdateSeverityRequest) =>
      apiFetch<Severity>(`/api/v1/orgs/${org}/severities/${identifier}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["severities", org] });
      queryClient.invalidateQueries({
        queryKey: ["severity", org, identifier],
      });
    },
  });
}

export function useDeleteSeverity(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (identifier: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/severities/${identifier}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["severities", org] });
    },
  });
}

export interface EscalationPolicy {
  uid: string;
  name: string;
  description?: string;
  repeatMax: number;
  repeatAfterSeconds?: number | null;
  steps?: EscalationPolicyStep[];
  /** Number of steps; 0 = "silent" (pages nobody). Present on the list response. */
  stepCount?: number;
  /** Checks referencing this policy — list response only (delete-guard). */
  usageCheckCount?: number;
  /** Groups referencing this policy — list response only (delete-guard). */
  usageGroupCount?: number;
  createdAt?: string;
  updatedAt?: string;
}

export interface CreateEscalationPolicyRequest {
  name: string;
  description?: string;
  repeatMax: number;
  repeatAfterSeconds?: number | null;
  steps: EscalationPolicyStep[];
}

export interface UpdateEscalationPolicyRequest {
  name?: string;
  description?: string;
  repeatMax?: number;
  repeatAfterSeconds?: number | null;
  steps?: EscalationPolicyStep[];
}

export function useEscalationPolicies(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["escalationPolicies", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: EscalationPolicy[] }>(
        `/api/v1/orgs/${org}/escalation-policies`,
      );
      return response.data || [];
    },
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

export function useEscalationPolicy(org: string, uid: string) {
  return useQuery({
    queryKey: ["escalationPolicies", org, uid],
    queryFn: () =>
      apiFetch<EscalationPolicy>(
        `/api/v1/orgs/${org}/escalation-policies/${uid}`,
      ),
    enabled: !!org && !!uid,
  });
}

export function useCreateEscalationPolicy(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: CreateEscalationPolicyRequest) =>
      apiFetch<EscalationPolicy>(`/api/v1/orgs/${org}/escalation-policies`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: (created) => {
      // Seed the list cache synchronously so a caller that immediately
      // selects the newly created policy (e.g. the check form's "No
      // escalation (silent)" shortcut) can resolve it from the very next
      // render, instead of waiting on the invalidate-triggered refetch below.
      queryClient.setQueryData<EscalationPolicy[]>(
        ["escalationPolicies", org],
        (old) => (old ? [...old, created] : old),
      );
      queryClient.invalidateQueries({ queryKey: ["escalationPolicies", org] });
    },
  });
}

export function useUpdateEscalationPolicy(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: UpdateEscalationPolicyRequest) =>
      apiFetch<EscalationPolicy>(
        `/api/v1/orgs/${org}/escalation-policies/${uid}`,
        { method: "PATCH", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["escalationPolicies", org],
      });
    },
  });
}

export function useDeleteEscalationPolicy(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/escalation-policies/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["escalationPolicies", org] });
    },
  });
}

// Notification channels (integration_connections). The settings shape
// is per-type and intentionally narrow — we hand-write the per-type
// types rather than a single anything-goes blob.
export type ConnectionType =
  | "slack"
  | "slack-webhook"
  | "discord"
  | "webhook"
  | "email"
  | "googlechat"
  | "mattermost"
  | "msteams"
  | "msteams-bot"
  | "telegram-bot"
  | "ntfy"
  | "gotify"
  | "waha"
  | "mqtt"
  | "matrix"
  | "zulip"
  | "pagerduty"
  | "pushover"
  | "freebox"
  | "webpush"
  | "kubernetes"
  | "twilio"
  | "smsfactor"
  | "a2a"
  | "otlp-logs"
  | "syslog";

// Capabilities mirror the backend capability registry
// (server/internal/db/models/integration.go `CapabilitiesFor`). The two flags
// are independent: a type may be both a notification sink and a data source.
//   - canNotify: can receive outbound notifications (acts as a "channel")
//   - canSource: provides data that checks read from
export interface IntegrationCapabilities {
  canNotify: boolean;
  canSource: boolean;
}

const NOTIFY: IntegrationCapabilities = { canNotify: true, canSource: false };
const SOURCE: IntegrationCapabilities = { canNotify: false, canSource: true };
/** An audit log destination: it only streams the audit trail (lib/audit-stream.ts). */
const AUDIT_ONLY: IntegrationCapabilities = { canNotify: false, canSource: false };

export const CAPABILITIES: Record<ConnectionType, IntegrationCapabilities> = {
  slack: NOTIFY,
  "slack-webhook": NOTIFY,
  discord: NOTIFY,
  webhook: NOTIFY,
  email: NOTIFY,
  googlechat: NOTIFY,
  mattermost: NOTIFY,
  msteams: NOTIFY,
  "msteams-bot": NOTIFY,
  "telegram-bot": NOTIFY,
  ntfy: NOTIFY,
  gotify: NOTIFY,
  waha: NOTIFY,
  mqtt: NOTIFY,
  matrix: NOTIFY,
  zulip: NOTIFY,
  pagerduty: NOTIFY,
  pushover: NOTIFY,
  freebox: SOURCE,
  webpush: NOTIFY,
  kubernetes: SOURCE,
  twilio: NOTIFY,
  smsfactor: NOTIFY,
  a2a: NOTIFY,
  "otlp-logs": AUDIT_ONLY,
  syslog: AUDIT_ONLY,
};

/** Whether an integration type can receive notifications (act as a channel). */
export function canNotify(type: ConnectionType): boolean {
  return CAPABILITIES[type]?.canNotify ?? true;
}

/** Whether an integration type provides data that checks read from. */
export function canSource(type: ConnectionType): boolean {
  return CAPABILITIES[type]?.canSource ?? false;
}

export interface Integration {
  uid: string;
  type: ConnectionType;
  name: string;
  enabled: boolean;
  isDefault: boolean;
  settings?: Record<string, unknown>;
  settingsPrivateKeys?: string[];
  lastDeliveryError?: {
    at: string;
    eventType: string;
    error: string;
    httpStatusCode?: number;
    /** What failed: an incident notification or the audit stream. */
    source?: "notification" | "audit_stream";
  };
  /** Names of the sealed webhook headers (values are never returned). */
  secretHeaderNames?: string[];
  /** Audit event delivery of this integration, when a stream row exists. */
  auditStream?: AuditStream;
  /** "server" when the operator's integration policy forbids this type: it does not send. */
  disabledReason?: string;
  /**
   * True when credential settings (webhook URLs, header values, signing
   * secrets) were masked because the caller is not an org admin: they are
   * shown as read-only text.
   */
  masked?: boolean;
  createdAt: string;
  updatedAt: string;
}

export type AuditStreamState = "active" | "failing" | "paused" | "stopping";

/** Delivery state of an audit stream (spec 2026-12-16-02 §10). */
export interface AuditStreamStatus {
  state: AuditStreamState;
  /** integration_disabled or type_disabled_on_server when paused. */
  pausedReason?: "integration_disabled" | "type_disabled_on_server";
  /** disabled, integration_disabled or integration_deleted when stopping. */
  stopReason?: string;
  lastSuccessAt?: string;
  lastEventAt?: string;
  consecutiveFailures: number;
  failingSince?: string;
  nextAttemptAt: string;
  lastError?: {
    at: string;
    eventUid?: string;
    eventType?: string;
    error: string;
    httpStatusCode?: number;
  };
  /** Events waiting, capped at 1000 (detail endpoint only). */
  pendingCount?: number;
  oldestPendingAt?: string;
}

export interface AuditStream {
  enabled: boolean;
  categories: string[];
  status?: AuditStreamStatus;
}

/** The auditStream block of a create or a PATCH. */
export interface AuditStreamRequest {
  enabled: boolean;
  categories: string[];
}

export interface CreateIntegrationRequest {
  type: ConnectionType;
  name: string;
  enabled?: boolean;
  isDefault?: boolean;
  settings?: Record<string, unknown>;
  auditStream?: AuditStreamRequest;
}

export interface UpdateIntegrationRequest {
  name?: string;
  enabled?: boolean;
  isDefault?: boolean;
  settings?: Record<string, unknown>;
  auditStream?: AuditStreamRequest;
}

export function useIntegrations(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["integrations", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: Integration[] }>(
        `/api/v1/orgs/${org}/integrations`,
      );
      return response.data || [];
    },
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

export function useIntegration(org: string, uid: string) {
  return useQuery({
    queryKey: ["integration", org, uid],
    queryFn: () =>
      apiFetch<Integration>(`/api/v1/orgs/${org}/integrations/${uid}`),
    enabled: !!org && !!uid,
  });
}

export function useCreateIntegration(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: CreateIntegrationRequest) =>
      apiFetch<Integration>(`/api/v1/orgs/${org}/integrations`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["integrations", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useUpdateIntegration(org: string, uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: UpdateIntegrationRequest) =>
      apiFetch<Integration>(`/api/v1/orgs/${org}/integrations/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["integrations", org] });
      queryClient.invalidateQueries({ queryKey: ["integration", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useDeleteIntegration(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/integrations/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["integrations", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

// Per-integration signing-secret rotation (webhook-only) and the
// test-notification delivery (available for every notifiable integration).

export type TelegramErrorCode =
  | "TELEGRAM_CHAT_IS_BOT"
  | "TELEGRAM_CHAT_NOT_FOUND"
  | "TELEGRAM_BOT_BLOCKED"
  | "TELEGRAM_UNAUTHORIZED"
  | "TELEGRAM_RATE_LIMITED"
  | "TELEGRAM_UNREACHABLE";

/** Result of a POST /integrations/:uid/test sample delivery. statusCode is the
 *  HTTP status for HTTP-based integrations (webhooks); 0 otherwise. */
export interface IntegrationTestResult {
  success: boolean;
  statusCode: number;
  durationMs: number;
  error?: string;
  /** Optional human-readable success note (e.g. the Kubernetes server version). */
  detail?: string;
  /** INTEGRATION_MISCONFIGURED when nothing was sent because a required
   *  setting is missing: a configuration error, not a delivery failure. The
   *  TELEGRAM_* values name why a telegram-bot delivery was refused. */
  code?: "INTEGRATION_MISCONFIGURED" | TelegramErrorCode;
  /** Human name of the missing setting (e.g. "API token"). */
  missingSetting?: string;
}

export function useRotateWebhookSecret(org: string, integrationUid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<Integration>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/rotate-secret`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["integration", org, integrationUid],
      });
      queryClient.invalidateQueries({ queryKey: ["integrations", org] });
    },
  });
}

/** Sends a sample notification through any notifiable integration to verify it
 *  delivers. Returns the outcome; the backend always responds 200, so inspect
 *  `success`. */
export function useTestIntegration(org: string) {
  return useMutation({
    mutationFn: (integrationUid: string) =>
      apiFetch<IntegrationTestResult>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/test`,
        { method: "POST" },
      ),
  });
}

/** Sends one synthetic audit event through the integration's sink. Works
 *  whether or not the stream is enabled; inspect `success`. */
export function useTestAuditStream(org: string, integrationUid: string) {
  return useMutation({
    mutationFn: () =>
      apiFetch<IntegrationTestResult>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/audit-stream/test`,
        { method: "POST" },
      ),
  });
}

function useAuditStreamAction(
  org: string,
  integrationUid: string,
  action: "retry" | "skip",
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/audit-stream/${action}`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["integration", org, integrationUid],
      });
      queryClient.invalidateQueries({ queryKey: ["integrations", org] });
    },
  });
}

/** Asks the engine to try the failing stream again at the next sweep. */
export function useRetryAuditStream(org: string, integrationUid: string) {
  return useAuditStreamAction(org, integrationUid, "retry");
}

/** Moves the stream cursor to now: the waiting events are not delivered. */
export function useSkipAuditStream(org: string, integrationUid: string) {
  return useAuditStreamAction(org, integrationUid, "skip");
}

/** A server-wide audit stream (spec 2026-12-16-07 §4), set up by the environment. */
export interface SystemAuditStream {
  sink: "otlp" | "syslog";
  categories: string[];
  status: AuditStreamStatus;
}

/** The server-wide audit streams, for the server section (super admin). */
export function useSystemAuditStreams() {
  return useQuery({
    queryKey: ["system", "audit-streams"],
    queryFn: () =>
      apiFetch<{ data: SystemAuditStream[] }>("/api/v1/system/audit-streams").then(
        (res) => res.data ?? [],
      ),
    refetchInterval: 30_000,
  });
}

/** Asks the engine to try a failing server-wide stream again at the next sweep. */
export function useRetrySystemAuditStream() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (sink: string) =>
      apiFetch<void>(`/api/v1/system/audit-streams/${sink}/retry`, { method: "POST" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["system", "audit-streams"] });
    },
  });
}

// AI agent (A2A): resolve the Agent Card for possibly unsaved settings, so
// the form can show the agent name, skills and protocol version before
// saving. integrationUid lets the server fill in stored secrets the form
// does not echo back.
export interface A2AAgentInfo {
  name: string;
  description?: string;
  protocolVersion: string;
  interfaceUrl: string;
  skills: { id: string; name: string; description?: string }[];
}

export interface A2ACardResult {
  success: boolean;
  agent?: A2AAgentInfo;
  error?: string;
}

export function useResolveA2ACard(org: string) {
  return useMutation({
    mutationFn: (body: { settings: Record<string, unknown>; integrationUid?: string }) =>
      apiFetch<A2ACardResult>(`/api/v1/orgs/${org}/integrations/a2a/resolve-card`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
  });
}

export interface TelegramChat {
  /** Value for the chat_id setting. */
  id: string;
  type: "private" | "group" | "supergroup" | "channel";
  title: string;
}

export interface TelegramChatsResult {
  success: boolean;
  botUsername?: string;
  chats?: TelegramChat[];
  code?: TelegramErrorCode | "TELEGRAM_WEBHOOK_ACTIVE";
  error?: string;
}

/** Lists the chats a Telegram bot recently heard from (admin only). */
export function useFindTelegramChats(org: string) {
  return useMutation({
    mutationFn: (body: { settings: Record<string, unknown>; integrationUid?: string }) =>
      apiFetch<TelegramChatsResult>(
        `/api/v1/orgs/${org}/integrations/telegram-bot/find-chats`,
        { method: "POST", body: JSON.stringify(body) },
      ),
  });
}

// Freebox pairing helpers. The Freebox API requires a one-time
// LCD-approval step, so the pairing flow is split across two endpoints
// rather than mapped onto the generic CRUD: POST asks the Freebox for
// an app_token (which we encrypt and store immediately), GET polls the
// LCD-approval status every ~2 s until it terminates.

export interface StartFreeboxPairingRequest {
  name?: string;
  baseUrl?: string;
}

export interface FreeboxPairingResponse {
  connectionUid: string;
  trackId: number;
  status: string;
}

export interface FreeboxPairingStatusResponse {
  status: string;
}

export function useStartFreeboxPairing(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (request: StartFreeboxPairingRequest) =>
      apiFetch<FreeboxPairingResponse>(
        `/api/v1/orgs/${org}/integrations/freebox/pair`,
        {
          method: "POST",
          body: JSON.stringify(request),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["integrations", org] });
    },
  });
}

// useFreeboxPairingStatus polls the status endpoint while `enabled`
// is true. The dashboard switches `enabled` off once the status
// becomes terminal (granted/denied/timeout).
export function useFreeboxPairingStatus(
  org: string,
  connectionUid: string | undefined,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ["freeboxPairingStatus", org, connectionUid],
    queryFn: () =>
      apiFetch<FreeboxPairingStatusResponse>(
        `/api/v1/orgs/${org}/integrations/freebox/pair/${connectionUid}/status`,
      ),
    enabled: enabled && !!org && !!connectionUid,
    refetchInterval: 2000,
  });
}

// CheckConnection is what GET /checks/$check/channels returns — a
// flattened view of the bound channel (uid is the underlying channel
// UID), not the join row. The TS-side name keeps "Connection" until
// the join-table rename in the follow-up DB-rename spec.
export interface CheckConnection {
  uid: string;
  type: ConnectionType;
  name: string;
  enabled: boolean;
  isDefault: boolean;
}

export function useCheckConnections(org: string, checkUid: string | undefined) {
  return useQuery({
    queryKey: ["checkConnections", org, checkUid],
    queryFn: async () => {
      const response = await apiFetch<{ data?: CheckConnection[] }>(
        `/api/v1/orgs/${org}/checks/${checkUid}/channels`,
      );
      return response.data || [];
    },
    enabled: !!org && !!checkUid,
  });
}

export function useSetCheckConnections(org: string, checkUid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (connectionUids: string[]) =>
      apiFetch<{ data?: CheckConnection[] }>(
        `/api/v1/orgs/${org}/checks/${checkUid}/channels`,
        {
          method: "PUT",
          body: JSON.stringify({ connectionUids }),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["checkConnections", org, checkUid],
      });
    },
  });
}

// Slack destination picker types and hook

export interface SlackChannel {
  id: string;
  name: string;
  isPrivate: boolean;
  isMember: boolean;
}

export interface SlackUser {
  id: string;
  name: string;
  realName: string;
}

export interface SlackDestinationsResponse {
  channels: SlackChannel[];
  users: SlackUser[];
}

export function useSlackDestinations(
  org: string,
  channelUid: string,
  enabled = true,
) {
  return useQuery({
    queryKey: ["slack-destinations", org, channelUid],
    queryFn: () =>
      apiFetch<SlackDestinationsResponse>(
        `/api/v1/orgs/${org}/channels/${channelUid}/slack/destinations`,
      ),
    enabled: enabled && Boolean(org && channelUid),
    staleTime: 60_000,
  });
}

// Discord destination picker types and hook

export interface DiscordChannel {
  id: string;
  name: string;
  type: number;
}

/**
 * An org member who can be picked as a DM destination.
 *
 * Never the guild member list: that needs the privileged GUILD_MEMBERS intent
 * and would not say which SolidPing account a guild member is. These are the org
 * members whose Discord identity the SENDER can already resolve.
 */
export interface DiscordDestinationUser {
  id: string;
  name: string;
  userUid: string;
}

export interface DiscordDestinationsResponse {
  channels: DiscordChannel[];
  users: DiscordDestinationUser[];
  guildId: string;
  guildName: string;
  connected: boolean;
}

/** The DM channel POST /channels/:uid/discord/dm opened. */
export interface DiscordDMResponse {
  channelId: string;
  userId: string;
  name: string;
}

/**
 * Opens (or reuses) the DM channel for one org member, AT PICK TIME.
 *
 * Deliberately not deferred to send time: Discord refuses a DM to a member who
 * has DMs from server members off or who is not in the server (error 50007), and
 * discovering that during the first real incident is how a check ends up routed
 * to nobody. The returned `channelId` is what the integration stores as its
 * destination.
 */
export function useOpenDiscordDM(org: string, channelUid: string) {
  return useMutation({
    mutationFn: (userId: string) =>
      apiFetch<DiscordDMResponse>(
        `/api/v1/orgs/${org}/channels/${channelUid}/discord/dm`,
        { method: "POST", body: JSON.stringify({ userId }) },
      ),
  });
}

export function useDiscordDestinations(
  org: string,
  channelUid: string,
  enabled = true,
) {
  return useQuery({
    queryKey: ["discord-destinations", org, channelUid],
    queryFn: () =>
      apiFetch<DiscordDestinationsResponse>(
        `/api/v1/orgs/${org}/channels/${channelUid}/discord/destinations`,
      ),
    enabled: enabled && Boolean(org && channelUid),
    staleTime: 60_000,
  });
}

// Per-member paging coverage (spec 2026-08-12-03, phase 2).
//
// Admin-only, and type-level only: the API deliberately returns channel types
// and verified/enabled flags, never a phone number or chat id.

export interface MemberChannelCoverage {
  type: string;
  verified: boolean;
  enabled: boolean;
}

export interface MemberCoverage {
  userUid: string;
  email: string;
  name?: string;
  role: string;
  channels: MemberChannelCoverage[];
  /** Nothing but email can reach this member — escalation's silent fallback. */
  emailFallbackOnly: boolean;
}

export interface MemberCoverageListResponse {
  data: MemberCoverage[];
}

export function useMemberCoverage(org: string, enabled = true) {
  return useQuery({
    queryKey: ["member-coverage", org],
    queryFn: () =>
      apiFetch<MemberCoverageListResponse>(
        `/api/v1/orgs/${org}/members/coverage`,
      ),
    enabled: enabled && Boolean(org),
    staleTime: 30_000,
    // A non-admin gets a 403 here; the members page simply renders no coverage
    // column rather than retrying a call it is not allowed to make.
    retry: false,
  });
}

/**
 * Adds an UNVERIFIED phone/WhatsApp contact for another member. The server
 * refuses to create it verified — the member still has to complete the code
 * round-trip before anything pages that number.
 */
export function useAddMemberContact(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (vars: {
      memberUid: string;
      type: "phone" | "whatsapp";
      value: string;
      label?: string;
    }) =>
      apiFetch<{ uid: string; verified: boolean }>(
        `/api/v1/orgs/${org}/members/${vars.memberUid}/contacts`,
        {
          method: "POST",
          body: JSON.stringify({
            type: vars.type,
            value: vars.value,
            label: vars.label,
          }),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["member-coverage", org] });
    },
  });
}

/** Emails a member asking them to finish setting up their paging contacts. */
export function useSendPagingNudge(org: string) {
  return useMutation({
    mutationFn: (memberUid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/members/${memberUid}/paging-nudge`, {
        method: "POST",
      }),
  });
}

// Per-integration member identity mapping (spec 2026-08-12-03).
//
// "Who is this org member on this Slack workspace" — used to mention the
// on-call person in channel alerts. Never used for paging, which is why the
// admin surface only ever shows workspace ids and names, no contact values.

export type IntegrationIdentityStatus = "matched" | "notFound" | "ambiguous";

export interface IntegrationIdentity {
  userUid: string;
  email: string;
  name?: string;
  status: IntegrationIdentityStatus;
  externalId?: string;
  displayName?: string;
  /** `auto` = email auto-match, `manual` = an admin picked it. */
  source?: "auto" | "manual";
}

export interface IntegrationIdentityListResponse {
  data: IntegrationIdentity[];
}

export interface IntegrationIdentitySyncResponse extends IntegrationIdentityListResponse {
  matchedCount: number;
  notFoundCount: number;
  ambiguousCount: number;
}

export function useIntegrationIdentities(
  org: string,
  integrationUid: string,
  enabled = true,
) {
  return useQuery({
    queryKey: ["integration-identities", org, integrationUid],
    queryFn: () =>
      apiFetch<IntegrationIdentityListResponse>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/identities`,
      ),
    enabled: enabled && Boolean(org && integrationUid),
    staleTime: 30_000,
  });
}

export function useSyncIntegrationIdentities(
  org: string,
  integrationUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<IntegrationIdentitySyncResponse>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/identities/sync`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["integration-identities", org, integrationUid],
      });
    },
  });
}

export function useSetIntegrationIdentity(org: string, integrationUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (vars: {
      userUid: string;
      externalId: string;
      displayName?: string;
    }) =>
      apiFetch<IntegrationIdentity>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/identities/${vars.userUid}`,
        {
          method: "PUT",
          body: JSON.stringify({
            externalId: vars.externalId,
            displayName: vars.displayName,
          }),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["integration-identities", org, integrationUid],
      });
    },
  });
}

export function useDeleteIntegrationIdentity(
  org: string,
  integrationUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (userUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/integrations/${integrationUid}/identities/${userUid}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["integration-identities", org, integrationUid],
      });
    },
  });
}

// Microsoft Teams bot (msteams-bot) setup types and hooks.
//
// Unlike Slack there is no live channel list to fetch: a Teams bot cannot
// enumerate the channels of a team it was never added to, so the destinations
// are the conversation references the backend captured at install time.

export interface MSTeamsDestination {
  id: string;
  name: string;
  /** Owning Teams team id — channels are per-team in Teams. */
  team_id?: string;
  team_name?: string;
  service_url?: string;
  type?: string;
}

export interface MSTeamsDestinationsResponse {
  destinations: MSTeamsDestination[];
  tenantId: string;
  connected: boolean;
  uninstalled: boolean;
}

export function useMSTeamsBotDestinations(
  org: string,
  channelUid: string,
  enabled = true,
) {
  return useQuery({
    queryKey: ["msteams-destinations", org, channelUid],
    queryFn: () =>
      apiFetch<MSTeamsDestinationsResponse>(
        `/api/v1/orgs/${org}/channels/${channelUid}/msteams/destinations`,
      ),
    enabled: enabled && Boolean(org && channelUid),
    staleTime: 30_000,
  });
}

export interface MSTeamsBotStatus {
  enabled: boolean;
  configured: boolean;
  appId?: string;
  /** The URL Microsoft must be able to reach over public HTTPS. */
  messagingEndpoint: string;
  installedTenants: number;
  singleTenant?: string;
}

export function useMSTeamsBotStatus(org: string, enabled = true) {
  return useQuery({
    queryKey: ["msteams-status", org],
    queryFn: () =>
      apiFetch<MSTeamsBotStatus>(
        `/api/v1/orgs/${org}/integrations/msteams/status`,
      ),
    enabled: enabled && Boolean(org),
    staleTime: 60_000,
  });
}

export interface MSTeamsPendingLink {
  connectionUid: string;
  code: string;
  expiresInSeconds: number;
}

/**
 * Mints a one-time code that links a Microsoft 365 tenant to this org.
 *
 * The tenant id is never sent by the client: it is written server-side, only
 * from a signature-verified Bot Framework activity that quotes this code
 * back. That round-trip is what proves the org asking for the link and the
 * tenant being linked are the same actor — Bot Framework has no OAuth
 * redirect to carry that context the way Slack's install flow does.
 */
export function useStartMSTeamsLink(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (connectionUid?: string) =>
      apiFetch<MSTeamsPendingLink>(
        `/api/v1/orgs/${org}/integrations/msteams/link-code`,
        {
          method: "POST",
          body: JSON.stringify(connectionUid ? { connectionUid } : {}),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["integrations", org] });
    },
  });
}

/**
 * Downloads the generated, instance-filled Teams app package.
 *
 * The endpoint is authenticated (it names the instance's Entra app id), so
 * this cannot be a plain anchor href — fetch it with the session token and
 * hand the browser a blob URL instead.
 */
export async function downloadMSTeamsManifest(org: string): Promise<void> {
  const token = getToken();
  const response = await fetch(
    `/api/v1/orgs/${org}/integrations/msteams/manifest.zip`,
    { headers: token ? { Authorization: `Bearer ${token}` } : {} },
  );

  if (!response.ok) {
    throw new Error(i18n.t("teamsPackageDownloadFailed", { ns: "integrations" }));
  }

  const blob = await response.blob();
  const url = URL.createObjectURL(blob);

  try {
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = "solidping-teams-app.zip";
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    URL.revokeObjectURL(url);
  }
}

interface SlackInstallURLResponse {
  url: string;
}

/**
 * Mints an org-scoped Slack OAuth install URL via the authenticated
 * install-url endpoint and navigates the browser there. Used by both Slack
 * "Install app" CTAs (new-integration tile and the unconnected-channel edit
 * page) instead of the legacy unauthenticated
 * `/api/v1/integrations/slack/install?org=...&channelUid=...` link — the org
 * now comes from the authenticated session, not a forgeable query param.
 */
export async function startSlackInstall(
  org: string,
  channelUid?: string,
): Promise<void> {
  const { url } = await apiFetch<SlackInstallURLResponse>(
    `/api/v1/orgs/${org}/integrations/slack/install-url`,
    {
      method: "POST",
      body: JSON.stringify(channelUid ? { channelUid } : {}),
    },
  );
  window.location.href = url;
}

interface DiscordInstallURLResponse {
  url: string;
}

/**
 * Mints an org-scoped Discord bot install URL and navigates the browser there.
 *
 * Unlike Slack there is deliberately no unauthenticated install entry point:
 * an anonymous Discord install would have to trust a caller-supplied org, which
 * is exactly the hole the Slack org-scoped endpoint was introduced to close.
 */
export async function startDiscordInstall(
  org: string,
  channelUid?: string,
): Promise<void> {
  const { url } = await apiFetch<DiscordInstallURLResponse>(
    `/api/v1/orgs/${org}/integrations/discord/install-url`,
    {
      method: "POST",
      body: JSON.stringify(channelUid ? { channelUid } : {}),
    },
  );
  window.location.href = url;
}

// --- Status Update types and hooks ---

export interface StatusUpdate {
  uid: string;
  statusPageUid: string;
  sectionUid?: string;
  checkUid?: string;
  incidentUid?: string;
  /**
   * Set when the post is threaded under an incident publication on the page;
   * absent when it stands alone (maintenance, info). Read-only.
   */
  incidentPublicationUid?: string;
  title: string;
  bodyMarkdown: string;
  /** Recipes of a machine-written update, rendered in the reader's language. */
  titleI18n?: LocalizedText;
  bodyI18n?: LocalizedText;
  /** Hand-written title and body in other languages, keyed by language code. */
  translations?: Translations;
  linkUrl?: string;
  kind:
    | "investigating"
    | "identified"
    | "monitoring"
    | "resolved"
    | "maintenance"
    | "info";
  publishedAt: string;
  authorUid: string;
  createdAt: string;
  updatedAt: string;
}

export interface CreateStatusUpdateRequest {
  statusPageUid: string;
  sectionUid?: string;
  checkUid?: string;
  incidentUid?: string;
  title: string;
  bodyMarkdown: string;
  linkUrl?: string;
  kind: string;
  publishedAt?: string;
  translations?: Translations;
}

export interface UpdateStatusUpdateRequest {
  // Presence-aware nullable fields: omit the key to leave the column
  // untouched, send `null` to clear it, or a non-empty value to set it. A
  // plain optional string can't express "clear" — see
  // server/internal/handlers/statusupdates/service.go.
  sectionUid?: string | null;
  checkUid?: string | null;
  incidentUid?: string | null;
  linkUrl?: string | null;
  title?: string;
  bodyMarkdown?: string;
  kind?: string;
  publishedAt?: string;
  /** Replaces the whole map; `{}` or null clears it; omit to leave it. */
  translations?: Translations | null;
}

export function useStatusUpdates(
  org: string,
  params: {
    statusPage?: string;
    section?: string;
    check?: string;
    incident?: string;
    limit?: number;
    offset?: number;
  } = {},
) {
  return useQuery({
    queryKey: ["statusUpdates", org, params],
    queryFn: async () => {
      const query = new URLSearchParams();
      if (params.statusPage) query.set("statusPage", params.statusPage);
      if (params.section) query.set("section", params.section);
      if (params.check) query.set("check", params.check);
      if (params.incident) query.set("incident", params.incident);
      if (params.limit) query.set("limit", params.limit.toString());
      if (params.offset) query.set("offset", params.offset.toString());
      const qs = query.toString();
      const response = await apiFetch<{ data?: StatusUpdate[] }>(
        `/api/v1/orgs/${org}/status-updates${qs ? `?${qs}` : ""}`,
      );
      return response.data || [];
    },
    enabled: !!org,
  });
}

export function useStatusUpdate(org: string, uid: string) {
  return useQuery({
    queryKey: ["statusUpdate", org, uid],
    queryFn: async () =>
      apiFetch<StatusUpdate>(`/api/v1/orgs/${org}/status-updates/${uid}`),
    enabled: !!org && !!uid,
  });
}

export function useCreateStatusUpdate(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateStatusUpdateRequest) =>
      apiFetch<StatusUpdate>(`/api/v1/orgs/${org}/status-updates`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusUpdates", org] });
    },
  });
}

export function useUpdateStatusUpdate(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateStatusUpdateRequest) =>
      apiFetch<StatusUpdate>(`/api/v1/orgs/${org}/status-updates/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["statusUpdates", org] });
      // The edit page reads through the singular key, which the app-wide
      // 1-minute staleTime would otherwise leave stale after a save.
      queryClient.invalidateQueries({ queryKey: ["statusUpdate", org, uid] });
    },
  });
}

export function useDeleteStatusUpdate(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/status-updates/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: (_data, uid) => {
      queryClient.invalidateQueries({ queryKey: ["statusUpdates", org] });
      queryClient.removeQueries({ queryKey: ["statusUpdate", org, uid] });
    },
  });
}

// ── Discovery ─────────────────────────────────────────────────────────────────

export type DiscoverySource = "lan" | "freebox" | "container" | "kubernetes" | "pterodactyl";

// DiscoveredCheck is one suggested check produced by a scan. Rows are grouped for
// display by groupKey; the stored unit is the check.
export interface DiscoveredCheck {
  uid: string;
  organizationUid: string;
  jobUid: string;
  source: DiscoverySource;
  /** Private region (@slug) of the scan that found the row; absent for the server. */
  region?: string;
  groupKey: string;
  groupLabel: string;
  name: string;
  slug: string;
  type: string;
  config: Record<string, unknown>;
  metadata?: Record<string, unknown>;
  promotedToCheckUid?: string;
  discoveredAt: string;
  /** new, promoted, gone or dismissed (spec 2026-12-19-02). */
  state?: DiscoveredCheckState;
  /** The check that listed the thing; absent on a row found by a scan. */
  sourceCheckUid?: string;
  /** What promotion applies towards the source: through, depends or autonomous. */
  relation?: DiscoveryRelation;
  lastSeenAt?: string;
  missingSince?: string;
  missedListings?: number;
  goneAt?: string;
  dismissedAt?: string;
  /** Why discovery could not update, or create, the check of the row. */
  reconcileError?: string;
  /** True when a listing created the check of the row (spec 2026-12-22-01). */
  automatic?: boolean;
}

export type DiscoveredCheckState = "new" | "promoted" | "gone" | "dismissed";
export type DiscoveryRelation = "through" | "depends" | "autonomous";

/** Where a promoted check comes from and how it stands with its source. */
export interface CheckDiscovery {
  sourceCheckUid: string;
  sourceRegion: string;
  relation: DiscoveryRelation | "";
  lastSeenAt: string | null;
  missingSince: string | null;
  /** Set once the thing missed discovery.goneAfter listings in a row. */
  goneAt: string | null;
  /** Why discovery could not update the check ("managed" under config-as-code). */
  reconcileError: string | null;
  /** The fields discovery owns that a person changed: it leaves them alone. */
  handEdited: string[];
}

/** The listing state of a source check in one region. */
export interface DiscoverySourceRegion {
  region: string;
  lastStartedAt?: string;
  lastSucceededAt?: string;
  /**
   * no_capable_worker, list_failed, payload_rejected, inventory_full,
   * not_supported; for a LAN listing quota_exceeded, discovery_disabled,
   * discovery_not_allowed, egress_refused; FREEBOX_NOT_GRANTED.
   */
  error?: string;
  itemCount?: number;
  /** False when the last listing was partial. */
  complete?: boolean;
  /** Rows by state: new, promoted, gone, dismissed. */
  counts: Partial<Record<DiscoveredCheckState, number>>;
}

/** A check with discovery on, and its listing state per region. */
export interface DiscoverySourceInfo {
  check: {
    uid: string;
    slug: string;
    name: string;
    type: string;
    /** periodic, or manual: lists only on "Discover now" (spec 2026-12-19-05). */
    schedule?: "periodic" | "manual";
  };
  regions: DiscoverySourceRegion[];
}

/** What "Discover now" did in a region. */
export interface DiscoveryRunOutcome {
  region: string;
  started: boolean;
  /** listing_active, no_capable_worker, not_due or discovery_off. */
  reason?: string;
}

// PromoteChecksRequest promotes one or more discovered checks into real checks.
// A group's UIDs promote the whole group; overrides adjust name/period.
export interface PromoteChecksRequest {
  uids: string[];
  overrides?: {
    name?: string;
    period?: string;
  };
  /** Per row uid: promote a "depends" row as "autonomous" (spec 2026-12-19-02). */
  relations?: Record<string, "autonomous">;
}

// useListDiscoveredChecks returns the suggested checks for a scan (or org). The
// frontend groups them by groupKey. While a fan-out scan is active, pass
// pollWhileActive to stream rows in as chunks land.
export function useListDiscoveredChecks(
  org: string,
  opts?: {
    jobUid?: string;
    group?: string;
    promoted?: boolean;
    source?: string;
    /** The rows a check found (admin only). */
    sourceCheckUid?: string;
    /** Only the rows of past scans, found by no check (spec 2026-12-19-05). */
    fromScans?: boolean;
    /** Comma-separated states; omitted = new, promoted and gone. */
    state?: string;
  },
  pollWhileActive = false,
  enabled = true,
) {
  const params = new URLSearchParams();
  if (opts?.jobUid) params.set("jobUid", opts.jobUid);
  if (opts?.sourceCheckUid) params.set("sourceCheckUid", opts.sourceCheckUid);
  if (opts?.fromScans) params.set("fromScans", "true");
  if (opts?.state) params.set("state", opts.state);
  if (opts?.group) params.set("group", opts.group);
  if (opts?.promoted !== undefined)
    params.set("promoted", String(opts.promoted));
  if (opts?.source) params.set("source", opts.source);
  const qs = params.toString();

  return useQuery({
    queryKey: ["discoveryChecks", org, opts],
    queryFn: () =>
      apiFetch<{ data: DiscoveredCheck[] }>(
        `/api/v1/orgs/${org}/discovery/checks${qs ? `?${qs}` : ""}`,
      ),
    select: (res) => res?.data ?? [],
    refetchInterval: pollWhileActive ? 3000 : false,
    enabled: !!org && enabled,
  });
}

// usePromoteChecks promotes the selected discovered-check UIDs into real checks.
export function usePromoteChecks(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (req: PromoteChecksRequest) =>
      apiFetch<{ data: Check[] }>(
        `/api/v1/orgs/${org}/discovery/checks/promote`,
        {
          method: "POST",
          body: JSON.stringify(req),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["discoveryChecks", org] });
      queryClient.invalidateQueries({ queryKey: ["discoverySources", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

// useDismissCheck dismisses a single discovered check (soft delete).
export function useDismissCheck(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/discovery/checks/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["discoveryChecks", org] });
    },
  });
}

// useDismissGroup dismisses every discovered check in a group for a scan.
export function useDismissGroup(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ jobUid, group }: { jobUid?: string; group: string }) => {
      const params = new URLSearchParams();
      if (jobUid) params.set("jobUid", jobUid);
      params.set("group", group);
      return apiFetch<void>(
        `/api/v1/orgs/${org}/discovery/checks?${params.toString()}`,
        { method: "DELETE" },
      );
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["discoveryChecks", org] });
    },
  });
}

// useDismissChecks dismisses several discovered checks one by one: the rows
// of a group on the suggestions of a check, which the group dismissal of a
// scan does not scope to a source.
export function useDismissChecks(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (uids: string[]) => {
      for (const uid of uids) {
        await apiFetch<void>(`/api/v1/orgs/${org}/discovery/checks/${uid}`, {
          method: "DELETE",
        });
      }
    },
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: ["discoveryChecks", org] });
      queryClient.invalidateQueries({ queryKey: ["discoverySources", org] });
    },
  });
}

// useRestoreDiscoveredCheck clears the dismissal of a discovered check.
export function useRestoreDiscoveredCheck(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<{ data: DiscoveredCheck }>(
        `/api/v1/orgs/${org}/discovery/checks/${uid}/restore`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["discoveryChecks", org] });
      queryClient.invalidateQueries({ queryKey: ["discoverySources", org] });
    },
  });
}

// useDiscoverySources lists the checks with discovery on and their listing
// state per region (admin only); one check when checkUid is set.
export function useDiscoverySources(
  org: string,
  opts?: { checkUid?: string; enabled?: boolean; refetchInterval?: number | false },
) {
  const qs = opts?.checkUid ? `?checkUid=${encodeURIComponent(opts.checkUid)}` : "";
  return useQuery({
    queryKey: ["discoverySources", org, opts?.checkUid ?? null],
    queryFn: () =>
      apiFetch<{ data: DiscoverySourceInfo[] }>(
        `/api/v1/orgs/${org}/discovery/sources${qs}`,
      ),
    select: (res) => res?.data ?? [],
    enabled: !!org && (opts?.enabled ?? true),
    refetchInterval: opts?.refetchInterval,
  });
}

// useRunDiscovery starts a listing of a check now ("Discover now"), in every
// region it runs in. 202 with the outcome per region, 409 when discovery is off.
export function useRunDiscovery(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (checkUid: string) =>
      apiFetch<{ data: DiscoveryRunOutcome[] }>(
        `/api/v1/orgs/${org}/checks/${checkUid}/discovery/run`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["discoverySources", org] });
    },
  });
}

// Notification routes & contacts

export interface NotificationContact {
  uid: string;
  type: string;
  value: string;
  label: string;
  verifiedAt?: string;
  deliveryFailedAt?: string;
  deliveryFailureCode?: string;
}

export interface NotificationRoute {
  uid: string;
  enabled: boolean;
  position: number;
  contact: NotificationContact;
  createdAt: string;
}

export interface SlackSuggestion {
  slackUserId: string;
  workspaceName: string;
  channelUid: string;
}

/**
 * How the member appears in the org's Slack CHANNEL alerts — a different
 * question from "can SolidPing DM me", which the routes answer.
 *
 * Read-only: the server resolves it with exactly the precedence the sender
 * uses (admin mapping, then a Slack DM contact in the same workspace, then a
 * Slack sign-in on the same team), so the line can never promise a ping the
 * sender would not deliver.
 */
export interface SlackMentionIdentity {
  linked: boolean;
  externalId?: string;
  workspace?: string;
}

/** The Discord twin of SlackSuggestion: a Discord sign-in is already on file. */
export interface DiscordSuggestion {
  discordUserId: string;
}

/**
 * How the member appears in the org's Discord CHANNEL alerts.
 *
 * The twin of SlackMentionIdentity with one structural difference: there is no
 * `workspace`. A Discord user id is GLOBAL rather than per-guild, so there is no
 * workspace qualification to report — and, as a consequence, a mention only
 * PINGS a member who is actually in that guild. For anyone else Discord renders
 * `<@id>` as inert text: the right person is named, nobody is notified.
 */
export interface DiscordMentionIdentity {
  linked: boolean;
  externalId?: string;
  guild?: string;
}

export interface NotificationRoutesResponse {
  data: NotificationRoute[];
  slackSuggestion?: SlackSuggestion;
  slackMention?: SlackMentionIdentity;
  discordSuggestion?: DiscordSuggestion;
  discordMention?: DiscordMentionIdentity;
  /** Whether an escalation policy ever pages the caller in this org. */
  paging?: {
    coveredBy: "org_default" | "some_checks" | "none";
    policyCount: number;
  };
}

export function useNotificationRoutes(org: string) {
  return useQuery({
    queryKey: ["notificationRoutes", org],
    queryFn: () =>
      apiFetch<NotificationRoutesResponse>(
        `/api/v1/orgs/${org}/users/me/notification-routes`,
      ),
  });
}

export function useCreateNotificationContact(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: { type: string; value: string; label?: string }) =>
      apiFetch<NotificationRoute>(
        `/api/v1/orgs/${org}/users/me/notification-contacts`,
        {
          method: "POST",
          body: JSON.stringify(body),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["notificationRoutes", org] });
    },
  });
}

export function useDeleteNotificationContact(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (contactUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/users/me/notification-contacts/${contactUid}`,
        {
          method: "DELETE",
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["notificationRoutes", org] });
    },
  });
}

/** Issues (and sends) a verification code for a phone notification contact. */
export function useVerifyContact(org: string) {
  return useMutation({
    mutationFn: (contactUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/users/me/notification-contacts/${contactUid}/verify`,
        { method: "POST" },
      ),
  });
}

/** The connect link returned by POST /users/me/telegram/link. */
export interface TelegramLinkResponse {
  url: string;
  expiresAt: string;
}

/**
 * Mints a single-use Telegram connect link (TTL 15 minutes).
 *
 * Nothing is created by this call: the contact only appears once the user
 * presses Start in Telegram and the resulting `/start <token>` reaches the
 * instance webhook. Callers therefore poll the routes list afterwards rather
 * than reading a contact out of this response.
 */
export function useCreateTelegramLink(org: string) {
  return useMutation({
    mutationFn: (vars?: {
      /**
       * Required when Sign in with Telegram is on and the account has a
       * password (spec 2026-11-13-03). Ignored otherwise.
       */
      currentPassword?: string;
    }) =>
      apiFetch<TelegramLinkResponse>(
        `/api/v1/orgs/${org}/users/me/telegram/link`,
        {
          method: "POST",
          body: JSON.stringify({ currentPassword: vars?.currentPassword }),
          // A wrong password answers 401 INVALID_CURRENT_PASSWORD: about the
          // body, not the session, so it must not sign the member out.
          suppress401Handling: true,
        },
      ),
  });
}

/**
 * Creates the `discord` contact from the Discord sign-in already on the member's
 * account — the one-click path.
 *
 * There is deliberately no "type your Discord id" mutation to pair with this: a
 * Discord user id is public, so the backend rejects `type: "discord"` on the
 * generic create endpoint outright. The two accepted sources are this one and
 * the OAuth link round trip below.
 */
export function useConnectDiscord(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<NotificationRoute>(
        `/api/v1/orgs/${org}/users/me/discord/connect`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["notificationRoutes", org] });
    },
  });
}

/** The authorization URL returned by POST /users/me/discord/link-start. */
export interface DiscordLinkResponse {
  url: string;
  expiresAt: string;
}

/**
 * Mints a single-use Discord link round trip (TTL 15 minutes) for a member with
 * no Discord sign-in, and returns the Discord authorization URL.
 *
 * Nothing is created by this call. Discord sends the member back to
 * `/auth/discord/callback`, which writes the `user_providers` row and returns
 * them here with `?discord_linked=1`; the page then calls `useConnectDiscord`.
 * That split is deliberate — the callback is a PUBLIC route, so the less it is
 * allowed to write the better.
 *
 * A linked Discord identity signs in, so the call needs a re-authentication:
 * the current password, or a recent sign-in for a passwordless account.
 */
export function useCreateDiscordLink(org: string) {
  return useMutation({
    mutationFn: ({
      redirectUri,
      currentPassword,
    }: {
      redirectUri: string;
      /** Required when the account has a password (spec 2026-11-01-03). */
      currentPassword?: string;
    }) =>
      apiFetch<DiscordLinkResponse>(
        `/api/v1/orgs/${org}/users/me/discord/link-start`,
        {
          method: "POST",
          body: JSON.stringify({ redirectUri, currentPassword }),
          // A wrong password answers 401 INVALID_CURRENT_PASSWORD: about the
          // body, not the session, so it must not sign the member out.
          suppress401Handling: true,
        },
      ),
  });
}

/** Confirms a phone notification contact with the emailed/texted code. */
export function useConfirmVerifyContact(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ contactUid, code }: { contactUid: string; code: string }) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/users/me/notification-contacts/${contactUid}/verify/confirm`,
        { method: "POST", body: JSON.stringify({ code }) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["notificationRoutes", org] });
    },
  });
}

export function usePatchNotificationRoute(org: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      routeUid,
      patch,
    }: {
      routeUid: string;
      patch: { enabled?: boolean };
    }) =>
      apiFetch<NotificationRoute>(
        `/api/v1/orgs/${org}/users/me/notification-routes/${routeUid}`,
        {
          method: "PATCH",
          body: JSON.stringify(patch),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["notificationRoutes", org] });
    },
  });
}

export function useTestNotificationRoute(org: string) {
  return useMutation({
    mutationFn: (routeUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/users/me/notification-routes/${routeUid}/test`,
        {
          method: "POST",
        },
      ),
  });
}

// Entitlements hooks
export interface EntitlementsLimits {
  maxChecks?: number | null;
  maxChecksPerMinute?: number | null;
  maxUsers?: number | null;
  /** Cap on active deported (private-location) agents. null = unlimited. */
  maxDeportedAgents?: number | null;
  /** Cap on status pages served on a customer-owned domain. null = unlimited. */
  maxCustomDomains?: number | null;
  /** Cap on outbound SMS per UTC month. null = unlimited. */
  maxSmsPerMonth?: number | null;
  /** Cap on outbound voice calls per UTC month. null = unlimited. */
  maxCallsPerMonth?: number | null;
  /** Cap on outbound WhatsApp template messages per UTC month. null = unlimited. */
  maxWhatsappPerMonth?: number | null;
  /** Cap on service-level objectives. null = unlimited. */
  maxSlos?: number | null;
  /**
   * The one non-numeric entitlement: whether the org may drop the "powered by
   * SolidPing" badge from its status pages. Unlike the caps above, null here
   * does NOT mean unlimited — it means the server sent no value, which the UI
   * renders as "not included".
   */
  whiteLabel?: boolean | null;
}

/**
 * The instance-spend SMS guards and how many of this organization's sends they
 * have refused since the server started.
 *
 * These two guard the INSTANCE's bill, so they apply only to sends made on the
 * server's own SMS credentials — an organization sending through its own
 * Twilio integration is billed by Twilio directly and is never gated by them.
 *
 * Absent entirely when the deployment configures no instance-spend guard.
 */
export interface EntitlementsSMSGuard {
  /** Instance-wide hourly cap; 0 when disabled. */
  globalRunawayPerHour: number;
  /** Allowed E.164 country calling codes; absent/empty means all countries. */
  allowedCountries?: string[];
  globalRunawayBreaches: number;
  countryBlockedBreaches: number;
  lastBreachAt?: string;
}

export interface EntitlementsUsage {
  checks: number;
  checksPerMinute: number;
  ssoUsers: number;
  /** Count of active deported (private-location) agents. */
  agents: number;
  /** Count of live status pages with a custom domain set. */
  customDomains: number;
  /**
   * Outbound WhatsApp template messages sent in the current UTC month. A
   * persistent counter, not a live count — sent messages cannot be un-sent.
   */
  whatsappThisMonth: number;
  /**
   * SMS / voice calls sent on the instance's credentials in the current UTC
   * month (bring-your-own Twilio sends are not counted).
   */
  smsThisMonth: number;
  callsThisMonth: number;
  /** Count of live service-level objectives. */
  slos: number;
  /**
   * Instance-spend guard state. A breach must never fail silently — what it
   * drops is an alert — so it surfaces here as well as in the server logs.
   */
  smsGuard?: EntitlementsSMSGuard;
}

/**
 * The org's scheduled check-execution rate against its `maxChecksPerMinute`
 * cap, plus what the rate gate actually threw away today.
 *
 * Unlike `usage`, this is NOT behind `?with=usage`: the over-limit banner it
 * drives also renders on the checks list, which has no business paying for the
 * full usage roll-up just to learn it is being throttled.
 */
export interface EntitlementsChecksPerMinute {
  /**
   * Scheduled executions per minute: sum over enabled, non-deleted,
   * non-internal, **non-passive** checks of `max(1, regions) × 60s / period`.
   * Heartbeat and email checks are excluded — they return before the rate gate
   * and can never be the reason an org is throttled, which is why this can be
   * lower than `usage.checksPerMinute`.
   */
  demand: number;
  /** Resolved `maxChecksPerMinute`. null/undefined = unlimited. */
  limit?: number | null;
  /**
   * Executions the per-org rate gate deferred today (UTC), across both the
   * in-process worker path and the agent dispatch path. A persistent counter:
   * an org that has just dropped back under its cap still lost executions
   * earlier today, and must be told so.
   */
  skippedToday: number;
}

export interface EntitlementsResponse {
  limits: EntitlementsLimits;
  usage?: EntitlementsUsage;
  /** Always present unless the server could not compute it. */
  checksPerMinute?: EntitlementsChecksPerMinute;
  source: string;
  stale: boolean;
  upgradeUrl?: string;
  /** "Ask for more" link (often a mailto:), from `entitlements.contact_url_template`. */
  contactUrl?: string;
  /** Plan identity supplied by the billing service (display-only). */
  displayName?: string | null;
  displayEmoji?: string | null;
}

export function useEntitlements(org: string, opts?: { withUsage?: boolean }) {
  return useQuery({
    queryKey: ["entitlements", org, opts?.withUsage ?? false],
    queryFn: () =>
      apiFetch<EntitlementsResponse>(
        `/api/v1/orgs/${org}/entitlements${opts?.withUsage ? "?with=usage" : ""}`,
      ),
    // The app stores restrict links to a payment outside the app.
    select: (data) => (isInNativeApp() ? { ...data, upgradeUrl: undefined } : data),
    enabled: !!org,
    staleTime: 60 * 1000,
  });
}

// ----- Superadmin entitlements editor (spec 2026-08-26-06) -----

/** One entitlement change, as the audit log records it. */
export interface EntitlementAudit {
  uid: string;
  organizationUid: string;
  /**
   * `admin`, `billing-service`, `default` … plus two markers the editor cares
   * about: `billing-service:suppressed` (a billing push that an admin override
   * discarded) and `admin:released` (the override was handed back to billing).
   */
  source: string;
  actor: string;
  beforeSnapshot?: Record<string, unknown> | null;
  afterSnapshot?: Record<string, unknown>;
  reason?: string | null;
  createdAt: string;
}

/** The stored org_entitlements row; absent when the org has never had one. */
export interface AdminEntitlementsStored {
  source: string;
  limits: EntitlementsLimits;
  displayName?: string | null;
  displayEmoji?: string | null;
  externalRef?: string | null;
  expiresAt?: string | null;
  lastSyncedAt?: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface AdminEntitlementsRow {
  organizationUid: string;
  slug: string;
  name: string;
  limits: EntitlementsLimits;
  source: string;
  stale: boolean;
  displayName?: string | null;
  displayEmoji?: string | null;
  lastSyncedAt?: string | null;
  checksPerMinute?: EntitlementsChecksPerMinute;
  /** Scheduled demand exceeds the resolved cap. Unlimited is never over. */
  overCheckRate: boolean;
  /** When the current admin override was written; absent unless one holds. */
  adminOverrideSince?: string | null;
}

export interface AdminEntitlementsListResponse {
  data: AdminEntitlementsRow[];
  total: number;
}

export interface AdminEntitlementsDetail extends AdminEntitlementsRow {
  stored?: AdminEntitlementsStored | null;
  /** What this deployment resolves to with no row — where a release lands. */
  defaults: EntitlementsLimits;
  /**
   * The org's change history, newest first. Optional and nullable on purpose:
   * an org that has never been edited has no trail, and a server that sends
   * `null` for that must not be able to blank the page.
   */
  audits?: EntitlementAudit[] | null;
}

export function useAdminEntitlementsList(params: {
  q?: string;
  limit?: number;
  enabled?: boolean;
}) {
  const search = new URLSearchParams();
  if (params.q) search.set("q", params.q);
  if (params.limit) search.set("limit", String(params.limit));

  const suffix = search.toString() ? `?${search.toString()}` : "";

  return useQuery({
    queryKey: ["adminEntitlements", params.q ?? "", params.limit ?? 0],
    queryFn: () =>
      apiFetch<AdminEntitlementsListResponse>(
        `/api/v1/system/entitlements${suffix}`,
      ),
    enabled: params.enabled !== false,
  });
}

export function useAdminEntitlementsDetail(orgSlug: string, enabled = true) {
  return useQuery({
    queryKey: ["adminEntitlements", "detail", orgSlug],
    queryFn: () =>
      apiFetch<AdminEntitlementsDetail>(
        `/api/v1/system/entitlements/${orgSlug}`,
      ),
    enabled: enabled && !!orgSlug,
  });
}

/** One organization a directory user belongs to. */
export interface AdminOrgMembership {
  uid: string;
  slug: string;
  name: string;
  /** "owner" | "admin" | "user" | "viewer" */
  role: string;
  joinedAt?: string | null;
}

/**
 * A deliberate allow-list projection of the user record — it never carries
 * passwordHash, totpSecret or totpRecoveryCodes.
 */
export interface AdminUserRow {
  uid: string;
  email: string;
  /** Optional sign-in name; absent when unset. */
  username?: string;
  name: string;
  avatarUrl: string;
  superAdmin: boolean;
  demo: boolean;
  emailVerified: boolean;
  totpEnabled: boolean;
  mustChangePassword: boolean;
  /** passwordHash != nil — false means the account is SSO/OAuth-only. */
  hasPassword: boolean;
  lastActiveAt?: string | null;
  createdAt: string;
  orgs: AdminOrgMembership[];
}

export interface AdminUsersListResponse {
  data: AdminUserRow[];
  total: number;
}

export function useAdminUsersList(params: {
  q?: string;
  limit?: number;
  offset?: number;
  enabled?: boolean;
}) {
  const search = new URLSearchParams();
  if (params.q) search.set("q", params.q);
  if (params.limit) search.set("limit", String(params.limit));
  if (params.offset) search.set("offset", String(params.offset));

  const suffix = search.toString() ? `?${search.toString()}` : "";

  return useQuery({
    queryKey: [
      "adminUsers",
      params.q ?? "",
      params.limit ?? 0,
      params.offset ?? 0,
    ],
    queryFn: () =>
      apiFetch<AdminUsersListResponse>(`/api/v1/system/users${suffix}`),
    enabled: params.enabled !== false,
  });
}

/** POST /api/v1/system/users/:uid/impersonate (spec 2026-09-29-03). */
export interface ImpersonateResponse {
  accessToken: string;
  expiresIn: number;
  tokenType?: string;
  user: { uid: string; email: string; role: string };
  organization: { uid: string; slug: string; name?: string };
}

/**
 * Starts a super-admin impersonation. It only fetches the token: storing it
 * for this tab and reloading the dashboard is the caller's job (see
 * lib/impersonation.ts), because the whole app has to be rebuilt as the target.
 */
export function useImpersonateUser() {
  return useMutation({
    mutationFn: ({ uid, orgSlug }: { uid: string; orgSlug?: string }) =>
      apiFetch<ImpersonateResponse>(
        `/api/v1/system/users/${encodeURIComponent(uid)}/impersonate`,
        {
          method: "POST",
          body: JSON.stringify(orgSlug ? { orgSlug } : {}),
        },
      ),
  });
}

/** GET /api/v1/system/users/:uid (spec 2026-09-30-08). */
export function useAdminUser(uid: string) {
  return useQuery({
    queryKey: ["adminUser", uid],
    queryFn: () =>
      apiFetch<AdminUserRow>(`/api/v1/system/users/${encodeURIComponent(uid)}`),
  });
}

/** PATCH /api/v1/system/users/:uid (spec 2026-09-30-08). */
export interface AdminUpdateUserResponse {
  uid: string;
  email: string;
  name: string;
  emailVerified: boolean;
}

export function useAdminUpdateUser(uid: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: { email?: string }) =>
      apiFetch<AdminUpdateUserResponse>(
        `/api/v1/system/users/${encodeURIComponent(uid)}`,
        { method: "PATCH", body: JSON.stringify(data) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["adminUser", uid] });
      queryClient.invalidateQueries({ queryKey: ["adminUsers"] });
    },
  });
}

/** What the superadmin PUT / DELETE answer with. */
export interface AdminEntitlementsWriteResponse {
  limits: EntitlementsLimits;
  source: string;
  stale: boolean;
  displayName?: string | null;
  displayEmoji?: string | null;
  /** False only if the precedence rule discarded the write. */
  applied: boolean;
  /**
   * A stored row was actually removed. False when releasing an organization
   * that had no override — a no-op, not an error.
   */
  released?: boolean;
}

export interface SetAdminEntitlementsRequest {
  limits: EntitlementsLimits;
  displayName?: string | null;
  displayEmoji?: string | null;
  /** Stored on the audit row; sent as a header, not a body field. */
  reason?: string;
}

export function useSetAdminEntitlements(orgSlug: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ reason, ...body }: SetAdminEntitlementsRequest) =>
      apiFetch<AdminEntitlementsWriteResponse>(
        `/api/v1/system/entitlements/${orgSlug}`,
        {
          method: "PUT",
          body: JSON.stringify(body),
          headers: reason ? { "X-Entitlements-Reason": reason } : undefined,
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["adminEntitlements"] });
      queryClient.invalidateQueries({ queryKey: ["entitlements", orgSlug] });
    },
  });
}

export function useReleaseAdminEntitlements(orgSlug: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (reason?: string) =>
      apiFetch<AdminEntitlementsWriteResponse>(
        `/api/v1/system/entitlements/${orgSlug}`,
        {
          method: "DELETE",
          headers: reason ? { "X-Entitlements-Reason": reason } : undefined,
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["adminEntitlements"] });
      queryClient.invalidateQueries({ queryKey: ["entitlements", orgSlug] });
    },
  });
}

// ----- Web Push -----

interface VapidPublicKeyData {
  publicKey: string;
}

interface VapidPublicKeyResponse {
  data: VapidPublicKeyData;
}

export function useVapidPublicKey(org: string) {
  return useQuery({
    queryKey: ["vapidPublicKey", org],
    queryFn: () =>
      apiFetch<VapidPublicKeyResponse>(
        `/api/v1/orgs/${org}/webpush/vapid-public-key`,
      ).then((r) => r.data),
    enabled: !!org,
    staleTime: Infinity, // key is stable; refetch only on mount
  });
}

// ---------------------------------------------------------------------------
// Admin Jobs observability (spec 2026-06-15-05)
// Read-only views over the background-jobs queue and the check schedule.
// All hooks accept `allOrgs` to switch between the org-scoped endpoints and
// the super-admin /system endpoints, and adapt their poll rate to activity.
// ---------------------------------------------------------------------------

// Poll fast while the instance is busy so the page visibly tracks activity;
// poll slowly (not off) when idle so new activity still surfaces.
const JOBS_ACTIVE_INTERVAL_MS = 2500;
const JOBS_IDLE_INTERVAL_MS = 15000;

export interface BackgroundJob {
  uid: string;
  organizationUid: string | null;
  type: string;
  config: Record<string, unknown> | null;
  output: Record<string, unknown> | null;
  status: "pending" | "running" | "success" | "retried" | "failed";
  retryCount: number;
  scheduledAt: string;
  previousJobUid: string | null;
  createdAt: string;
  updatedAt: string;
}

export type CheckJobState = "idle" | "inFlight" | "stalled" | "crashLooping";

export interface CheckScheduleJob {
  uid: string;
  organizationUid: string;
  checkUid: string;
  checkName: string | null;
  region: string | null;
  type: string;
  config: Record<string, unknown> | null;
  encryptedKeys: string[];
  encrypted: boolean;
  periodSeconds: number;
  scheduledAt: string | null;
  leaseWorkerUid: string | null;
  leaseExpiresAt: string | null;
  leaseStarts: number;
  updatedAt: string;
  state: CheckJobState;
}

export interface JobsStats {
  jobs: {
    pending: number;
    running: number;
    failed24h: number;
  };
  checks: {
    total: number;
    dueNow: number;
    inFlight: number;
    stalled: number;
    crashLooping: number;
  };
}

// jobsStatsAreActive reports whether the instance is busy enough to warrant a
// fast poll. Feeds the adaptive refetchInterval across all jobs hooks.
function jobsStatsAreActive(stats?: JobsStats): boolean {
  if (!stats) return false;
  return (
    stats.jobs.pending +
      stats.jobs.running +
      stats.checks.inFlight +
      stats.checks.dueNow >
    0
  );
}

// jobsAdaptiveInterval picks the poll cadence. While the live hint stream is
// connected, `jobs` hints drive freshness and the interval stretches to the
// lazy safety net — the 2.5s active poll only runs when not live.
function jobsAdaptiveInterval(active: boolean, isLive = false): number {
  return stretchWhileLive(
    active ? JOBS_ACTIVE_INTERVAL_MS : JOBS_IDLE_INTERVAL_MS,
    isLive,
  );
}

interface JobsScope {
  allOrgs?: boolean;
}

// useJobsStats fetches the activity overview and drives adaptive refresh.
export function useJobsStats(org: string, opts?: JobsScope) {
  const allOrgs = opts?.allOrgs ?? false;
  useLiveSubscription({ entity: "jobs" });
  const isLive = useScopeLive({ entity: "jobs" });
  return useQuery({
    queryKey: ["jobsStats", org, { allOrgs }],
    queryFn: () =>
      apiFetch<{ data: JobsStats }>(
        allOrgs
          ? `/api/v1/system/jobs/stats`
          : `/api/v1/orgs/${org}/jobs/stats`,
      ).then((r) => r.data),
    enabled: !!org,
    refetchInterval: (query) =>
      jobsAdaptiveInterval(
        jobsStatsAreActive(query.state.data as JobsStats | undefined),
        isLive,
      ),
    refetchIntervalInBackground: false,
  });
}

interface BackgroundJobsOptions extends JobsScope {
  status?: string;
  type?: string;
  limit?: number;
  offset?: number;
  active?: boolean;
}

// useBackgroundJobs lists background jobs (admin/super-admin).
export function useBackgroundJobs(org: string, opts?: BackgroundJobsOptions) {
  const allOrgs = opts?.allOrgs ?? false;
  useLiveSubscription({ entity: "jobs" });
  const isLive = useScopeLive({ entity: "jobs" });
  return useQuery({
    queryKey: ["backgroundJobs", org, opts],
    queryFn: () => {
      const params = new URLSearchParams();
      if (opts?.status) params.set("status", opts.status);
      if (opts?.type) params.set("type", opts.type);
      if (opts?.limit) params.set("limit", String(opts.limit));
      if (opts?.offset) params.set("offset", String(opts.offset));
      const qs = params.toString();
      const base = allOrgs
        ? `/api/v1/system/jobs`
        : `/api/v1/orgs/${org}/admin/jobs`;
      return apiFetch<{ data: BackgroundJob[] }>(
        `${base}${qs ? `?${qs}` : ""}`,
      ).then((r) => r.data ?? []);
    },
    enabled: !!org,
    refetchInterval: () => jobsAdaptiveInterval(opts?.active ?? false, isLive),
    refetchIntervalInBackground: false,
  });
}

interface CheckScheduleOptions extends JobsScope {
  limit?: number;
  offset?: number;
  active?: boolean;
}

// useCheckSchedule lists check-schedule rows (admin/super-admin).
export function useCheckSchedule(org: string, opts?: CheckScheduleOptions) {
  const allOrgs = opts?.allOrgs ?? false;
  useLiveSubscription({ entity: "jobs" });
  const isLive = useScopeLive({ entity: "jobs" });
  return useQuery({
    queryKey: ["checkSchedule", org, opts],
    queryFn: () => {
      const params = new URLSearchParams();
      if (opts?.limit) params.set("limit", String(opts.limit));
      if (opts?.offset) params.set("offset", String(opts.offset));
      const qs = params.toString();
      const base = allOrgs
        ? `/api/v1/system/check-jobs`
        : `/api/v1/orgs/${org}/check-jobs`;
      return apiFetch<{ data: CheckScheduleJob[] }>(
        `${base}${qs ? `?${qs}` : ""}`,
      ).then((r) => r.data ?? []);
    },
    enabled: !!org,
    refetchInterval: () => jobsAdaptiveInterval(opts?.active ?? false, isLive),
    refetchIntervalInBackground: false,
  });
}

// useBackgroundJob fetches a single background job's detail.
export function useBackgroundJob(org: string, uid: string, opts?: JobsScope) {
  const allOrgs = opts?.allOrgs ?? false;
  return useQuery({
    queryKey: ["backgroundJob", org, uid, { allOrgs }],
    queryFn: () =>
      apiFetch<{ data: BackgroundJob }>(
        allOrgs
          ? `/api/v1/system/jobs/${uid}`
          : `/api/v1/orgs/${org}/admin/jobs/${uid}`,
      ).then((r) => r.data),
    enabled: !!org && !!uid,
  });
}

// useBackgroundJobChain fetches the ordered retry chain a job belongs to.
export function useBackgroundJobChain(
  org: string,
  uid: string,
  opts?: JobsScope,
) {
  const allOrgs = opts?.allOrgs ?? false;
  return useQuery({
    queryKey: ["backgroundJobChain", org, uid, { allOrgs }],
    queryFn: () =>
      apiFetch<{ data: BackgroundJob[] }>(
        allOrgs
          ? `/api/v1/system/jobs/${uid}/chain`
          : `/api/v1/orgs/${org}/admin/jobs/${uid}/chain`,
      ).then((r) => r.data ?? []),
    enabled: !!org && !!uid,
  });
}

// useCheckJob fetches a single check-schedule row's detail.
export function useCheckJob(org: string, uid: string, opts?: JobsScope) {
  const allOrgs = opts?.allOrgs ?? false;
  return useQuery({
    queryKey: ["checkJob", org, uid, { allOrgs }],
    queryFn: () =>
      apiFetch<{ data: CheckScheduleJob }>(
        allOrgs
          ? `/api/v1/system/check-jobs/${uid}`
          : `/api/v1/orgs/${org}/check-jobs/${uid}`,
      ).then((r) => r.data),
    enabled: !!org && !!uid,
  });
}

// Maintenance windows ---------------------------------------------------------
// Backend: server/internal/handlers/maintenancewindows. The window response
// carries no server-computed status or check counts — the UI derives status
// client-side (see lib/maintenance-window-status.ts) and counts from the
// /checks association endpoint.

// One concrete activation of a (possibly recurring) maintenance window.
// Mirrors models.Occurrence on the backend.
export interface MaintenanceOccurrence {
  startAt: string;
  endAt: string;
}

export interface MaintenanceWindow {
  uid: string;
  title: string;
  description?: string;
  startAt: string;
  endAt: string;
  recurrence: "none" | "daily" | "weekly" | "monthly";
  recurrenceEnd?: string;
  createdBy?: string;
  createdAt: string;
  updatedAt: string;
  /** Status pages the window is published on; empty = internal. */
  statusPageUids?: string[];
  /** Mail the subscribers of those pages once, when the window is published. */
  notifySubscribers?: boolean;
  subscribersNotifiedAt?: string;
  // Server-computed lifecycle at response time. Optional so the client keeps
  // working against older servers; views fall back to computeMaintenanceStatus.
  status?: "active" | "upcoming" | "past";
  // Server-computed upcoming activations (active one first). Optional; views
  // fall back to the client nextOccurrences port.
  nextOccurrences?: MaintenanceOccurrence[];
}

export interface MaintenanceWindowCheck {
  uid: string;
  checkUid?: string;
  checkGroupUid?: string;
}

export interface CreateMaintenanceWindowRequest {
  title: string;
  description?: string;
  startAt: string;
  endAt: string;
  recurrence: string;
  recurrenceEnd?: string | null;
  statusPageUids?: string[];
  notifySubscribers?: boolean;
}

export type UpdateMaintenanceWindowRequest =
  Partial<CreateMaintenanceWindowRequest>;

export interface SetMaintenanceWindowChecksRequest {
  checkUids: string[];
  checkGroupUids: string[];
}

export function useMaintenanceWindows(
  org: string,
  params?: { status?: string; limit?: number },
) {
  return useQuery({
    queryKey: ["maintenanceWindows", org, params ?? {}],
    queryFn: async () => {
      const search = new URLSearchParams();
      if (params?.status) search.set("status", params.status);
      if (params?.limit) search.set("limit", String(params.limit));
      const query = search.toString();
      const response = await apiFetch<{ data?: MaintenanceWindow[] }>(
        `/api/v1/orgs/${org}/maintenance-windows${query ? `?${query}` : ""}`,
      );
      return response.data ?? [];
    },
    enabled: !!org,
  });
}

export function useMaintenanceWindow(org: string, uid: string) {
  return useQuery({
    queryKey: ["maintenanceWindow", org, uid],
    queryFn: () =>
      apiFetch<MaintenanceWindow>(
        `/api/v1/orgs/${org}/maintenance-windows/${uid}`,
      ),
    enabled: !!org && !!uid,
  });
}

export function useMaintenanceWindowChecks(org: string, uid: string) {
  return useQuery({
    queryKey: ["maintenanceWindowChecks", org, uid],
    queryFn: async () => {
      const response = await apiFetch<{ data?: MaintenanceWindowCheck[] }>(
        `/api/v1/orgs/${org}/maintenance-windows/${uid}/checks`,
      );
      return response.data ?? [];
    },
    enabled: !!org && !!uid,
  });
}

export function useCreateMaintenanceWindow(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateMaintenanceWindowRequest) =>
      apiFetch<MaintenanceWindow>(`/api/v1/orgs/${org}/maintenance-windows`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["maintenanceWindows", org] });
    },
  });
}

export function useUpdateMaintenanceWindow(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateMaintenanceWindowRequest) =>
      apiFetch<MaintenanceWindow>(
        `/api/v1/orgs/${org}/maintenance-windows/${uid}`,
        {
          method: "PATCH",
          body: JSON.stringify(request),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["maintenanceWindows", org] });
      queryClient.invalidateQueries({
        queryKey: ["maintenanceWindow", org, uid],
      });
    },
  });
}

export function useDeleteMaintenanceWindow(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/maintenance-windows/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["maintenanceWindows", org] });
    },
  });
}

export function useSetMaintenanceWindowChecks(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: SetMaintenanceWindowChecksRequest) =>
      apiFetch<void>(`/api/v1/orgs/${org}/maintenance-windows/${uid}/checks`, {
        method: "PUT",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["maintenanceWindowChecks", org, uid],
      });
    },
  });
}

// ---------------------------------------------------------------------------
// Private locations (org-private regions) & deported agents (spec 2026-07-16-02)
// ---------------------------------------------------------------------------

export interface PrivateRegion {
  /** `perAgent` or `shared` (one region key), spec 2026-11-08-01 §2. */
  keyMode?: "perAgent" | "shared";
  regionKey?: { recipient: string; fingerprint: string; createdAt: string };
  /** Active agents advertising the current region key. */
  agentsWithRegionKey?: number;
  /** Sealed checks of the region not sealed to the current region key. */
  checksNeedingReseal?: number;
  /** The shared region key is a classic (X25519) key (issue #1177 part C). */
  regionKeyClassic?: boolean;
  /** Kind new blobs are sealed to: `x25519` (classic) or `mlkem768x25519`. */
  sealingKind?: "x25519" | "mlkem768x25519";
  /** Open switch window of a classic per-agent region: switch at the latest at switchAt. */
  switchWindowStartedAt?: string;
  switchAt?: string;
  slug: string;
  name: string;
  emoji: string;
  /** Stored region string, org-relative, e.g. `@dc1`. */
  region: string;
  agentCount: number;
  /** Active agents seen within the liveness window (spec 2026-09-25-05). */
  onlineAgentCount?: number;
  /** Overall state, from the same liveness rule as the location's liveness
   * monitor: every active agent online, some, none, or no agent enrolled. */
  state?: PrivateLocationState;
  /** The check watching this location's agents, when it has one. */
  livenessMonitor?: PrivateLocationMonitor;
  /** The org turned the monitor off (deleted, which is remembered, or
   * disabled). The page offers a one-click re-enable. */
  livenessMonitorOff?: boolean;
  /** Egress families this location's LIVE agents report — today only `ipv6`,
   * three-state ("yes" / "no" / "unknown"). See spec 2026-08-15-11. */
  capabilities?: Record<string, string>;
}

export type PrivateLocationState = "online" | "degraded" | "offline" | "empty";

export interface PrivateLocationMonitor {
  uid: string;
  slug: string;
  enabled: boolean;
  /** The check's status wire name (up, down, warning, created, …). */
  status: string;
}

/** What an agent says it is, in the first message of each connection. */
export interface AgentDescription {
  /** Hardware model. Absent on the usual agent. */
  device?: string;
  /** `solidping`, or another program with its own versions. */
  software: string;
  checkTypes: string[];
  /** What it can do on top of its checks. */
  capabilities: string[];
}

export interface AgentInfo {
  uid: string;
  name: string;
  /** Only populated on the fleet-wide view (system workers view) — "org" or "system". */
  kind?: "org" | "system";
  /** Owning org slug, only populated on the fleet-wide view. Absent/null for
   * system agents, which have no owning organization. */
  org?: string | null;
  region: string;
  fingerprint: string;
  /** Fingerprint of the agent's X25519 sealing key (spec 2026-11-08-01). */
  recipientFingerprint?: string;
  /** Fingerprint of the sealing key the agent replaced by a rotation, while
   * sealed secrets still list it (issue #1177 part B). */
  previousRecipientFingerprint?: string;
  /** The agent reports the rotate-key capability (a writable keys file): an
   * admin can ask it to rotate its sealing key. */
  canRotateKey?: boolean;
  /** Shared region keys the agent reports holding, by fingerprint. */
  regionKeyFingerprints?: string[];
  /** Classic key only and a read-only identity: the operator runs
   * `solidping agent keys rotate` (issue #1177 part C). */
  sealingKeyUpdateNeeded?: boolean;
  /** No hybrid key when its region switched: no new sealed checks. */
  sealingOutOfSync?: boolean;
  /** Hybrid key waiting for its region's switch, at the latest at sealingSwitchAt. */
  nextRecipientFingerprint?: string;
  sealingSwitchAt?: string;
  /** What the agent says it is. Null: an agent that predates it, the usual
   * SolidPing agent. */
  description?: AgentDescription | null;
  status: "active" | "revoked";
  lastSeenAt?: string;
  enrolledAt: string;
  revokedAt?: string;
  /** Self-reported build version (spec 2026-08-19-07), resolved from the
   * agent's worker row. `null`/absent means "never reported" — an agent
   * predating this feature, or one that has not sent a claim frame yet —
   * and must be rendered as unknown, never as drifted. */
  version?: string | null;
  /** The agent runs with SP_AGENT_IGNORE_VERSION_DRIFT=true (spec
   * 2026-11-22-04): never asked to upgrade, its drift is deliberate. */
  versionPinned?: boolean;
  /** `false` when the version is below the server's minimum supported agent
   * version (spec 2026-11-26-04). Absent/true otherwise. */
  versionSupported?: boolean;
  /** Below the server's minimum agent version, or never reported (issue
   * #1177): shown as "Outdated". `minVersion` is that minimum. */
  outdated?: boolean;
  minVersion?: string;
  /** Where the agent runs (spec 2026-12-01-05); `null` when never reported. */
  runtime?: "kubernetes" | "docker" | "podman" | "binary" | null;
  /** The agent runs a binary it downloaded on an upgrade request
   * (SP_AGENT_SELF_UPDATE); `imageVersion` is its image's, still the old one. */
  selfUpdated?: boolean;
  imageVersion?: string | null;
  /** Host the agent reports it runs on (spec 2026-12-09-01); `null` when never reported. */
  system?: {
    os?: string;
    arch?: string;
    kernel?: string;
    osName?: string;
    cpus?: number;
    /** The app that launched the binary (spec 2026-12-09-02); absent for a bare binary. */
    wrapper?: { name: string; version?: string };
  } | null;
  /** Asked to upgrade by the server, came back on its old version. */
  upgradeIgnored?: boolean;
  /** Active and seen within the liveness window — the same rule the
   * location's liveness monitor uses, computed server-side (spec
   * 2026-09-25-05). */
  online?: boolean;
  /** Idle window the agent set (set-parameter, spec 2026-12-10-02): the
   * longest silence it wants on its connection. Null when none. */
  maxIdleSeconds?: number | null;
  /** How long the agent may stay silent before it counts as offline:
   * max(5 min, 5 x maxIdleSeconds). */
  offlineAfterSeconds?: number;
}

export interface EnrollmentToken {
  uid: string;
  region: string;
  /** "pending" while waiting for an agent; "used" once consumed — used tokens
   * stay listed for a viewing window so the register wizard can report which
   * agent enrolled with them (they can never enroll another agent). */
  status: "pending" | "used";
  expiresAt: string;
  createdAt: string;
  usedAt?: string;
  usedByAgentUid?: string;
}

export interface MintedEnrollmentToken {
  uid: string;
  /** The one-shot spe_ secret — shown exactly once, never retrievable again.
   * Empty when a device code was approved. */
  token: string;
  region: string;
  expiresAt: string;
}

export function usePrivateRegions(org: string) {
  return useQuery({
    queryKey: ["private-regions", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: PrivateRegion[] }>(
        `/api/v1/orgs/${org}/private-regions`,
      );
      return response.data || [];
    },
    enabled: !!org,
    // Same cadence as the agent list: each location's online/offline state
    // is live (spec 2026-09-25-05).
    refetchInterval: 30_000,
  });
}

export function useCreatePrivateRegion(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: { slug: string; name?: string; emoji?: string }) =>
      apiFetch<PrivateRegion>(`/api/v1/orgs/${org}/private-regions`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["private-regions", org] });
      queryClient.invalidateQueries({ queryKey: ["regions", org] });
      // The location's liveness monitor was created with it.
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

/** One-click re-enable of a private location's liveness monitor (spec
 * 2026-09-25-05): clears the opt-out and re-enables or recreates the check. */
export function useEnableLivenessMonitor(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (slug: string) =>
      apiFetch<PrivateLocationMonitor>(
        `/api/v1/orgs/${org}/private-regions/${slug}/liveness-monitor`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["private-regions", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

export function useDeletePrivateRegion(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (slug: string) =>
      apiFetch<{ status: string }>(
        `/api/v1/orgs/${org}/private-regions/${slug}`,
        {
          method: "DELETE",
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["private-regions", org] });
      queryClient.invalidateQueries({ queryKey: ["regions", org] });
      // Its liveness monitor was deleted with it.
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

export function useAgents(
  org: string,
  options?: { refetchInterval?: number; enabled?: boolean },
) {
  return useQuery({
    queryKey: ["agents", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: AgentInfo[] }>(
        `/api/v1/orgs/${org}/agents`,
      );
      return response.data || [];
    },
    enabled: (options?.enabled ?? true) && !!org,
    refetchInterval: options?.refetchInterval ?? 30_000,
  });
}

export interface SystemWorker {
  uid: string;
  /** builtin: in-process worker of a server node; otherwise an agent's worker. */
  kind: "builtin" | "system-agent" | "org-agent";
  /** Owning org slug, org agents only. */
  org?: string | null;
  name: string;
  slug: string;
  region: string;
  /** null: never reported. */
  version: string | null;
  versionPinned: boolean;
  imageVersion?: string | null;
  versionSupported: boolean;
  outdated: boolean;
  minVersion: string;
  lastSeenAt?: string | null;
  online: boolean;
  /** Set on agent rows only. */
  agentUid?: string;
  runtime?: AgentInfo["runtime"];
  selfUpdated?: boolean;
  system?: AgentInfo["system"];
}

/** Every live worker (superadmin only): the built-in workers of each server
 * node, the system agents and the org agents, with their versions. */
export function useSystemWorkers(options?: {
  refetchInterval?: number;
  enabled?: boolean;
}) {
  return useQuery({
    queryKey: ["system-workers"],
    queryFn: async () => {
      const response = await apiFetch<{ data?: SystemWorker[] }>(
        `/api/v1/system/workers`,
      );
      return response.data || [];
    },
    enabled: options?.enabled ?? true,
    refetchInterval: options?.refetchInterval ?? 30_000,
  });
}

export function useRevokeAgent(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<{ status: string }>(`/api/v1/orgs/${org}/agents/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["agents", org] });
      queryClient.invalidateQueries({ queryKey: ["private-regions", org] });
    },
  });
}

/** Asks a connected agent to rotate its sealing key (issue #1177 part B).
 * The server answers 202; the agent rotates in the background. */
export function useRotateAgentSealingKey(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<{ status: string }>(
        `/api/v1/orgs/${org}/agents/${uid}/rotate-sealing-key`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["agents", org] });
    },
  });
}

export function useUpdateAgent(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ uid, name }: { uid: string; name: string }) =>
      apiFetch<AgentInfo>(`/api/v1/orgs/${org}/agents/${uid}`, {
        method: "PATCH",
        body: JSON.stringify({ name }),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["agents", org] });
    },
  });
}

/** Changes a private location's name and/or emoji. The slug cannot change. */
export function useUpdatePrivateRegion(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ slug, ...body }: { slug: string; name?: string; emoji?: string }) =>
      apiFetch<PrivateRegion>(`/api/v1/orgs/${org}/private-regions/${slug}`, {
        method: "PATCH",
        body: JSON.stringify(body),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["private-regions", org] });
      queryClient.invalidateQueries({ queryKey: ["regions", org] });
      // The location's liveness monitor is renamed with it.
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

export function useEnrollmentTokens(
  org: string,
  options?: { refetchInterval?: number; enabled?: boolean },
) {
  return useQuery({
    queryKey: ["agent-enrollment-tokens", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: EnrollmentToken[] }>(
        `/api/v1/orgs/${org}/agent-enrollment-tokens`,
      );
      return response.data || [];
    },
    enabled: (options?.enabled ?? true) && !!org,
    refetchInterval: options?.refetchInterval,
  });
}

export function useMintEnrollmentToken(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: { regionSlug: string; expiresIn?: string; deviceCode?: string }) =>
      apiFetch<MintedEnrollmentToken>(
        `/api/v1/orgs/${org}/agent-enrollment-tokens`,
        {
          method: "POST",
          body: JSON.stringify(request),
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["agent-enrollment-tokens", org],
      });
    },
  });
}

export function useDeleteEnrollmentToken(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<{ status: string }>(
        `/api/v1/orgs/${org}/agent-enrollment-tokens/${uid}`,
        {
          method: "DELETE",
        },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["agent-enrollment-tokens", org],
      });
    },
  });
}

// ---------------------------------------------------------------------------
// Incident publications — the status-page publication overlay (spec
// 2026-08-19-08).
//
// A publication is the CUSTOMER-FACING incident: it has a public title, a
// public state and an append-only narrative. It is deliberately not the
// internal `Incident`, which carries ack/snooze metadata, an auto-generated
// title built from the check slug, and probe diagnostics that must never reach
// a customer.
// ---------------------------------------------------------------------------

export type PublicationState =
  | "investigating"
  | "identified"
  | "monitoring"
  | "resolved";

export type PublicationSeverity = "minor" | "major" | "critical";

/**
 * Impact level a status page incident declares on a component (spec
 * 2026-12-03-03). While the incident is open it replaces the component's live
 * status on the public page; uptime never changes. `operational` removes it.
 */
export type ComponentImpact =
  | "operational"
  | "degraded_performance"
  | "partial_outage"
  | "major_outage";

/** One affected component of a publication, with its current impact. */
export interface PublicationComponent {
  resourceUid: string;
  name: string;
  impact: ComponentImpact;
  since: string;
  /** The user who set it; absent for the automation and for an API token. */
  setBy?: string;
  setByUid?: string;
  /** Who set it; absent only when the auto-publish automation did. */
  setByKind?: "user" | "api_token";
}

/** One impact change an update made. */
export interface ComponentChange {
  resourceUid: string;
  name: string;
  from: ComponentImpact;
  to: ComponentImpact;
}

/** Sets one component's impact; `operational` removes it. */
export interface ComponentImpactRequest {
  resourceUid: string;
  impact: ComponentImpact;
}

export interface PublicationUpdate {
  uid: string;
  kind: string;
  title: string;
  bodyMarkdown: string;
  /** Recipes of a machine-written update, rendered in the reader's language. */
  titleI18n?: LocalizedText;
  bodyI18n?: LocalizedText;
  translations?: Translations;
  publishedAt: string;
  /** Absent for updates generated by the auto-publish pipeline. */
  authorUid?: string;
  /** The component impact changes this update made. */
  componentChanges?: ComponentChange[];
}

export interface IncidentPublication {
  uid: string;
  statusPageUid: string;
  incidentUid?: string;
  title: string;
  /** Recipe of a templated title; absent once a person retitled it. */
  titleI18n?: LocalizedText;
  /** Hand-written title in other languages, keyed by language code. */
  translations?: Translations;
  state: PublicationState;
  severity?: PublicationSeverity;
  autoCreated: boolean;
  /** True once a person edited the publication or posted an update on it. */
  humanTouched: boolean;
  publishedAt: string;
  resolvedAt?: string;
  createdAt: string;
  updatedAt: string;
  updates?: PublicationUpdate[];
  affectedResources?: string[];
  /** Affected components and their current impact, worst first. */
  components?: PublicationComponent[];
  /**
   * True when the entry is still open on the public page while the internal
   * incident it tracks has already resolved — the state that leaves a status
   * page (and a TV board) claiming trouble with every check up.
   */
  stale?: boolean;
}

export function useIncidentPublications(
  org: string,
  statusPageUid: string,
  options?: { activeOnly?: boolean; staleOnly?: boolean; refetchInterval?: number },
) {
  return useQuery({
    queryKey: [
      "incidentPublications",
      org,
      statusPageUid,
      options?.activeOnly,
      options?.staleOnly,
    ],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (options?.activeOnly) params.set("active", "true");
      if (options?.staleOnly) params.set("stale", "true");
      const query = params.toString();
      const response = await apiFetch<{ data?: IncidentPublication[] }>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/incidents${query ? `?${query}` : ""}`,
      );
      return response.data || [];
    },
    enabled: !!org && !!statusPageUid,
    refetchInterval: options?.refetchInterval,
  });
}

/** One open publication whose incident has recovered, with the page it sits on. */
export interface StalePublication {
  page: StatusPage;
  publication: IncidentPublication;
}

/**
 * Every publication in the org that is open on a public page while the
 * incident behind it has resolved.
 *
 * One request per status page rather than a new org-wide endpoint: an org has
 * a handful of pages, the response is the `active=true&stale=true` slice (near
 * always empty), and the alternative would be a second listing surface to keep
 * in step with the first. Disabled entirely while the org has no status page,
 * so the ordinary checks list costs nothing extra.
 */
export function useStalePublications(org: string): StalePublication[] {
  const { data: pages } = useStatusPages(org, { staleTime: 60_000 });

  const results = useQueries({
    queries: (pages ?? []).map((page) => ({
      queryKey: ["incidentPublications", org, page.uid, true, true],
      queryFn: async () => {
        const response = await apiFetch<{ data?: IncidentPublication[] }>(
          `/api/v1/orgs/${org}/status-pages/${page.uid}/incidents?active=true&stale=true`,
        );
        return response.data || [];
      },
      enabled: !!org,
      staleTime: 30_000,
    })),
  });

  const out: StalePublication[] = [];

  (pages ?? []).forEach((page, index) => {
    for (const publication of results[index]?.data ?? []) {
      // The `?stale=true` filter is applied again here. A backend that does not
      // know the parameter answers the unfiltered listing, and the banner would
      // then accuse the org of neglect for every publication open during a real
      // outage — a warning that cries wolf is worse than none.
      if (isStalePublication(publication)) {
        out.push({ page, publication });
      }
    }
  });

  return out;
}

/** One entry still open on a public page, with the page it sits on. */
export type OpenPublication = StalePublication;

/**
 * Every publication open on a public page of the org, stale or not. One
 * request per status page, for the reason given on useStalePublications.
 */
export function useOpenPublications(
  org: string,
  options?: { refetchInterval?: number },
): OpenPublication[] {
  const { data: pages } = useStatusPages(org, { staleTime: 60_000 });

  const results = useQueries({
    queries: (pages ?? []).map((page) => ({
      queryKey: ["incidentPublications", org, page.uid, true, "open"],
      queryFn: async () => {
        const response = await apiFetch<{ data?: IncidentPublication[] }>(
          `/api/v1/orgs/${org}/status-pages/${page.uid}/incidents?active=true&limit=200`,
        );
        return response.data || [];
      },
      enabled: !!org,
      refetchInterval: options?.refetchInterval,
    })),
  });

  return (pages ?? []).flatMap((page, index) =>
    (results[index]?.data ?? []).map((publication) => ({ page, publication })),
  );
}

export function useIncidentPublication(
  org: string,
  statusPageUid: string,
  uid: string,
) {
  return useQuery({
    queryKey: ["incidentPublication", org, statusPageUid, uid],
    queryFn: () =>
      apiFetch<IncidentPublication>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/incidents/${uid}`,
      ),
    enabled: !!org && !!statusPageUid && !!uid,
  });
}

export interface CreateIncidentPublicationRequest {
  title: string;
  state?: PublicationState;
  severity?: PublicationSeverity;
  incidentUid?: string;
  bodyMarkdown?: string;
  translations?: Translations;
  components?: ComponentImpactRequest[];
}

export function useCreateIncidentPublication(
  org: string,
  statusPageUid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateIncidentPublicationRequest) =>
      apiFetch<IncidentPublication>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/incidents`,
        { method: "POST", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["incidentPublications", org, statusPageUid],
      });
    },
  });
}

export interface UpdateIncidentPublicationRequest {
  title?: string;
  state?: PublicationState;
  /** An empty string clears the severity badge. */
  severity?: PublicationSeverity | "";
  /** Replaces the whole map; `{}` or null clears it; omit to leave it. */
  translations?: Translations | null;
  /** Changes the listed components' impacts; unlisted ones keep theirs. */
  components?: ComponentImpactRequest[];
}

export function useUpdateIncidentPublication(
  org: string,
  statusPageUid: string,
  uid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateIncidentPublicationRequest) =>
      apiFetch<IncidentPublication>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/incidents/${uid}`,
        { method: "PATCH", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["incidentPublications", org, statusPageUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["incidentPublication", org, statusPageUid, uid],
      });
    },
  });
}

/**
 * Resolves publications by hand, whatever their page — the incident page's
 * "Also resolve the publication" option. A plain state change: no update text.
 */
export function useResolveIncidentPublication(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      statusPageUid,
      uid,
    }: {
      statusPageUid: string;
      uid: string;
    }) =>
      apiFetch<PublicationUpdate>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/incidents/${uid}/updates`,
        // No body: the server posts its standard message in the page's language.
        { method: "POST", body: JSON.stringify({ kind: "resolved" }) },
      ),
    onSuccess: (_update, { statusPageUid, uid }) => {
      queryClient.invalidateQueries({
        queryKey: ["incidentPublication", org, statusPageUid, uid],
      });
      queryClient.invalidateQueries({ queryKey: ["incidentPublications", org] });
      queryClient.invalidateQueries({
        queryKey: ["incidentPublicationsForIncident", org],
      });
    },
  });
}

export interface AppendPublicationUpdateRequest {
  kind: string;
  title?: string;
  /** May be empty when the update changes components. */
  bodyMarkdown: string;
  /** Impact changes made with this update, in the same transaction. */
  components?: ComponentImpactRequest[];
}

/**
 * Appends one narrative entry. Updates are append-only by design — there is no
 * edit or delete endpoint, because a posted update is a promise, not a draft.
 */
export function useAppendPublicationUpdate(
  org: string,
  statusPageUid: string,
  uid: string,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: AppendPublicationUpdateRequest) =>
      apiFetch<PublicationUpdate>(
        `/api/v1/orgs/${org}/status-pages/${statusPageUid}/incidents/${uid}/updates`,
        { method: "POST", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["incidentPublication", org, statusPageUid, uid],
      });
      queryClient.invalidateQueries({
        queryKey: ["incidentPublications", org, statusPageUid],
      });
      queryClient.invalidateQueries({
        queryKey: ["incidentPublicationsForIncident", org],
      });
    },
  });
}

/** Publications of one internal incident, across every status page. */
export function useIncidentPublicationsForIncident(
  org: string,
  incidentUid: string,
) {
  return useQuery({
    queryKey: ["incidentPublicationsForIncident", org, incidentUid],
    queryFn: async () => {
      const response = await apiFetch<{ data?: IncidentPublication[] }>(
        `/api/v1/orgs/${org}/incidents/${incidentUid}/publications`,
      );
      return response.data || [];
    },
    enabled: !!org && !!incidentUid,
  });
}

export function usePublishIncident(org: string, incidentUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: {
      statusPageUid: string;
      title?: string;
      severity?: PublicationSeverity;
    }) =>
      apiFetch<IncidentPublication>(
        `/api/v1/orgs/${org}/incidents/${incidentUid}/publications`,
        { method: "POST", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["incidentPublicationsForIncident", org, incidentUid],
      });
    },
  });
}

export function useUnpublishIncident(org: string, incidentUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (publicationUid: string) =>
      apiFetch<void>(
        `/api/v1/orgs/${org}/incidents/${incidentUid}/publications/${publicationUid}`,
        { method: "DELETE" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["incidentPublicationsForIncident", org, incidentUid],
      });
    },
  });
}

// ---------------------------------------------------------------------------
// SLOs (spec 2026-08-20-01)
// ---------------------------------------------------------------------------

export type SloState = "healthy" | "at_risk" | "breached" | "unknown";

export interface Slo {
  uid: string;
  name: string;
  slug: string;
  /** Exactly one of checkUid / checkGroupUid is set. */
  checkUid?: string;
  checkGroupUid?: string;
  checkName?: string;
  checkGroupName?: string;
  targetPct: number;
  timezone: string;
  excludeMaintenance: boolean;
  enabled: boolean;
  /**
   * True while at least one burn-rate alert policy on this objective has an
   * open incident. Derived server-side from the incident rows, so it cannot go
   * stale when somebody resolves the incident by hand.
   */
  burning?: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface SloWindow {
  start: string;
  end: string;
  label: string;
}

export interface SloStatusRow {
  window: SloWindow;
  /**
   * null when the window carries no countable probe. NEVER render null as
   * 100% — no data is not "everything was fine", it is "we were not watching".
   */
  attainmentPct: number | null;
  hasData: boolean;
  targetPct: number;
  totalChecks: number;
  successfulChecks: number;
  monitoredSeconds: number;
  elapsedSeconds: number;
  budgetTotalSeconds: number;
  budgetConsumedSeconds: number;
  budgetRemainingSeconds: number;
  excludedMaintenanceSeconds: number;
  /**
   * Share of the elapsed window some region measured, in [0, 1] (specs
   * 2026-09-25-02, 2026-11-08-05). A low value means the attainment describes only part of
   * the window — the rest was never measured. null/absent when unknown.
   */
  dataCoverage?: number | null;
  burnRate: number | null;
  projectedExhaustionAt: string | null;
  state: SloState;
  partial: boolean;
}

export interface SloIncidents {
  count: number;
  longestSeconds?: number;
  averageSeconds?: number;
  totalDowntimeSeconds?: number;
}

export interface SloStatus {
  slo: Slo;
  current: SloStatusRow;
  incidents: SloIncidents;
}

export interface CreateSloRequest {
  name: string;
  slug?: string;
  checkUid?: string | null;
  checkGroupUid?: string | null;
  targetPct?: number;
  timezone?: string;
  excludeMaintenance?: boolean;
  enabled?: boolean;
}

export type UpdateSloRequest = Partial<CreateSloRequest>;

export function useSlos(
  org: string,
  params?: { checkUid?: string; enabled?: boolean; staleTime?: number },
) {
  return useQuery({
    queryKey: ["slos", org, { checkUid: params?.checkUid }],
    queryFn: async () => {
      const search = new URLSearchParams();
      if (params?.checkUid) search.set("checkUid", params.checkUid);
      const query = search.toString();
      const response = await apiFetch<{ data?: Slo[] }>(
        `/api/v1/orgs/${org}/slos${query ? `?${query}` : ""}`,
      );
      return response.data ?? [];
    },
    enabled: (params?.enabled ?? true) && !!org,
    staleTime: params?.staleTime,
  });
}

export function useSlo(org: string, uid: string) {
  return useQuery({
    queryKey: ["slo", org, uid],
    queryFn: () => apiFetch<Slo>(`/api/v1/orgs/${org}/slos/${uid}`),
    enabled: !!org && !!uid,
  });
}

export function useSloStatus(org: string, uid: string) {
  return useQuery({
    queryKey: ["sloStatus", org, uid],
    queryFn: () =>
      apiFetch<SloStatus>(`/api/v1/orgs/${org}/slos/${uid}/status`),
    enabled: !!org && !!uid,
  });
}

export function useSloHistory(org: string, uid: string, months = 12) {
  return useQuery({
    queryKey: ["sloHistory", org, uid, months],
    queryFn: async () => {
      const response = await apiFetch<{ data?: SloStatusRow[] }>(
        `/api/v1/orgs/${org}/slos/${uid}/history?months=${months}`,
      );
      return response.data ?? [];
    },
    enabled: !!org && !!uid,
  });
}

export interface SloBurndownPoint {
  at: string;
  /** Negative once the budget is overspent — never clamped. */
  budgetRemainingSeconds: number;
  /** The pace that spends the budget exactly over the window, no faster. */
  idealRemainingSeconds: number;
  attainmentPct: number | null;
  hasData: boolean;
}

export interface SloBurndown {
  window: SloWindow;
  targetPct: number;
  budgetTotalSeconds: number;
  data: SloBurndownPoint[];
}

export function useSloBurndown(org: string, uid: string) {
  return useQuery({
    queryKey: ["sloBurndown", org, uid],
    queryFn: () =>
      apiFetch<SloBurndown>(`/api/v1/orgs/${org}/slos/${uid}/burndown`),
    enabled: !!org && !!uid,
  });
}

export function useCreateSlo(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateSloRequest) =>
      apiFetch<Slo>(`/api/v1/orgs/${org}/slos`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["slos", org] });
    },
  });
}

export function useUpdateSlo(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateSloRequest) =>
      apiFetch<Slo>(`/api/v1/orgs/${org}/slos/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["slos", org] });
      queryClient.invalidateQueries({ queryKey: ["slo", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["sloStatus", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["sloBurndown", org, uid] });
    },
  });
}

export function useDeleteSlo(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/slos/${uid}`, { method: "DELETE" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["slos", org] });
    },
  });
}

// ---------------------------------------------------------------------------
// SLO burn-rate alert policies (spec 2026-08-21-08)
// ---------------------------------------------------------------------------

export type SloAlertPolicyKind = "fast" | "slow";
export type SloAlertSeverity = "critical" | "warning";

export interface SloAlertPolicy {
  uid: string;
  sloUid: string;
  /** Built-in identity. Not writable. */
  kind: SloAlertPolicyKind;
  enabled: boolean;
  longWindowSeconds: number;
  shortWindowSeconds: number;
  /** Burn-rate multiple both windows must exceed for the policy to fire. */
  threshold: number;
  severity: SloAlertSeverity;
  /** Per-window probe floor. Below it a window is inconclusive. */
  minSamples: number;
  lastEvaluatedAt: string | null;
  /**
   * Recomputed per request. `null` means the window carried no countable probe
   * — it is NEVER 0, which would read as "healthy".
   */
  longBurnRate: number | null;
  shortBurnRate: number | null;
  longSamples: number;
  shortSamples: number;
  longConclusive: boolean;
  shortConclusive: boolean;
  overThresholdNow: boolean;
  firing: boolean;
  incidentUid: string | null;
  incidentNumber: number | null;
  firingSince: string | null;
  /** Hysteresis anchor: both windows below threshold since this instant. */
  resolvingSince: string | null;
}

export type UpdateSloAlertPolicyRequest = Partial<
  Pick<
    SloAlertPolicy,
    | "enabled"
    | "longWindowSeconds"
    | "shortWindowSeconds"
    | "threshold"
    | "severity"
    | "minSamples"
  >
>;

export function useSloAlertPolicies(org: string, uid: string) {
  return useQuery({
    queryKey: ["sloAlertPolicies", org, uid],
    queryFn: async () => {
      const response = await apiFetch<{ data?: SloAlertPolicy[] }>(
        `/api/v1/orgs/${org}/slos/${uid}/alert-policies`,
      );
      return response.data ?? [];
    },
    enabled: !!org && !!uid,
  });
}

export function useUpdateSloAlertPolicy(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({
      policyUid,
      request,
    }: {
      policyUid: string;
      request: UpdateSloAlertPolicyRequest;
    }) =>
      apiFetch<SloAlertPolicy>(
        `/api/v1/orgs/${org}/slos/${uid}/alert-policies/${policyUid}`,
        { method: "PATCH", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: ["sloAlertPolicies", org, uid],
      });
      // The burning badge is derived from the same incidents, so the list and
      // the detail header have to re-read too.
      queryClient.invalidateQueries({ queryKey: ["slos", org] });
      queryClient.invalidateQueries({ queryKey: ["slo", org, uid] });
    },
  });
}

// ---------------------------------------------------------------------------
// Report schedules (spec 2026-08-20-01)
// ---------------------------------------------------------------------------

export type ReportFrequency = "weekly" | "monthly";

export interface ReportSchedule {
  uid: string;
  name: string;
  frequency: ReportFrequency;
  timezone: string;
  /** PII: only ever shown to the organization's own admins. */
  recipients: string[];
  checkUids: string[];
  checkGroupUids: string[];
  includeSlos: boolean;
  enabled: boolean;
  lastPeriodStart?: string;
  lastRunAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface CreateReportScheduleRequest {
  name: string;
  frequency: ReportFrequency;
  timezone?: string;
  recipients: string[];
  checkUids?: string[];
  checkGroupUids?: string[];
  includeSlos?: boolean;
  enabled?: boolean;
}

export type UpdateReportScheduleRequest = Partial<CreateReportScheduleRequest>;

export function useReportSchedules(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["reportSchedules", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: ReportSchedule[] }>(
        `/api/v1/orgs/${org}/report-schedules`,
      );
      return response.data ?? [];
    },
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

export function useReportSchedule(org: string, uid: string) {
  return useQuery({
    queryKey: ["reportSchedule", org, uid],
    queryFn: () =>
      apiFetch<ReportSchedule>(`/api/v1/orgs/${org}/report-schedules/${uid}`),
    enabled: !!org && !!uid,
  });
}

export function useCreateReportSchedule(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: CreateReportScheduleRequest) =>
      apiFetch<ReportSchedule>(`/api/v1/orgs/${org}/report-schedules`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["reportSchedules", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useUpdateReportSchedule(org: string, uid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: UpdateReportScheduleRequest) =>
      apiFetch<ReportSchedule>(`/api/v1/orgs/${org}/report-schedules/${uid}`, {
        method: "PATCH",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["reportSchedules", org] });
      queryClient.invalidateQueries({ queryKey: ["reportSchedule", org, uid] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useDeleteReportSchedule(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/report-schedules/${uid}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["reportSchedules", org] });
      queryClient.invalidateQueries({ queryKey: ["onboarding-progress", org] });
    },
  });
}

export function useTestReportSchedule(org: string) {
  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<{ jobUid: string }>(`/api/v1/orgs/${org}/report-schedules/${uid}/test`, {
        method: "POST",
        body: JSON.stringify({}),
      }),
  });
}

// ---------------------------------------------------------------------------
// Per-user UI state (spec 2026-08-28-17)
//
// Small preferences that belong to the *user*, not the org, stored server-side
// so they follow the user across devices instead of living in one browser's
// localStorage. The API allowlists the key shape (v1: `onboarding.<org>`) and
// caps the value size, so this is deliberately not a general key-value store.
// ---------------------------------------------------------------------------

/**
 * Value stored under `onboarding.<org>` (spec 2026-12-16-11). No entry: the
 * guide is expanded on the dashboard and listed in the sidebar.
 */
export interface OnboardingUiState {
  /** The card's "X": the card is gone, the sidebar entry stays. */
  minimizedAt?: string;
  /** Hidden for good: by hand, or by the guide once every step is done. */
  dismissedAt?: string;
}

/** Query key for one ui-state entry, shared by the read and the mutations. */
export function uiStateQueryKey(key: string) {
  return ["uiState", key] as const;
}

/**
 * Reads a ui-state entry. A missing entry is `null`, not an error: the server
 * answers 404 for "nothing stored", which is the ordinary case.
 */
export function useUiState<T = Record<string, unknown>>(
  key: string,
  opts?: ListQueryOptions,
) {
  return useQuery({
    queryKey: uiStateQueryKey(key),
    queryFn: async (): Promise<T | null> => {
      try {
        const response = await apiFetch<{ value: T }>(
          `/api/v1/me/ui-state/${encodeURIComponent(key)}`,
        );
        return response.value ?? null;
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return null;
        throw err;
      }
    },
    enabled: (opts?.enabled ?? true) && !!key,
    staleTime: opts?.staleTime,
  });
}

export function useSetUiState<T = Record<string, unknown>>(key: string) {
  const queryClient = useQueryClient();
  return useMutation({
    // A PUT replaces the whole entry, so two writes to one key must reach the
    // server in the order they were made. Without a scope they run in
    // parallel, and the GitHub star prompt's "shown" write could land after
    // the "dismissed" one that followed it and erase the outcome: the prompt
    // then came back on the user's other devices. Same-scope mutations run
    // one at a time, in call order.
    scope: { id: `ui-state:${key}` },
    mutationFn: (value: T) =>
      apiFetch<{ value: T }>(`/api/v1/me/ui-state/${encodeURIComponent(key)}`, {
        method: "PUT",
        body: JSON.stringify(value),
      }),
    onSuccess: (response) => {
      // Write through rather than invalidate: the card that just dismissed
      // itself must not flicker back while a refetch is in flight.
      queryClient.setQueryData(uiStateQueryKey(key), response.value);
    },
  });
}

export function useDeleteUiState(key: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiFetch<void>(`/api/v1/me/ui-state/${encodeURIComponent(key)}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.setQueryData(uiStateQueryKey(key), null);
    },
  });
}

/** User-global ui-state key of the one-time GitHub star prompt. */
export const GITHUB_STAR_UI_STATE_KEY = "github-star";

/** User-global ui-state key of the sidebar "Star on GitHub" link. */
export const GITHUB_STAR_LINK_UI_STATE_KEY = "github-star.link";

/** Per-user map `group -> expanded` of the sidebar navigation groups. */
export const SIDEBAR_GROUPS_UI_STATE_KEY = "sidebar.groups";

/** The ui-state key holding a user's getting-started checklist dismissal. */
export function onboardingUiStateKey(org: string) {
  return `onboarding.${org}`;
}

// ─── Organization parameters (spec 2026-09-11-03) ──────────────────────────
//
// The values a config-as-code manifest references as `${param:KEY}`. A secret
// parameter is WRITE-ONLY: the API omits `value` entirely — not blanks it — so
// there is nothing here to "reveal", and the UI must not pretend otherwise.

export interface OrgParameter {
  key: string;
  /** Absent when `secret` is true. There is no endpoint that returns it. */
  value?: string;
  secret: boolean;
  updatedAt: string;
}

export interface SetOrgParameterRequest {
  value: string;
  secret?: boolean;
}

export function useOrgParameters(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["orgParameters", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: OrgParameter[] }>(
        `/api/v1/orgs/${org}/parameters`,
      );
      return response.data ?? [];
    },
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

export function useSetOrgParameter(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ key, ...request }: SetOrgParameterRequest & { key: string }) =>
      apiFetch<OrgParameter>(
        `/api/v1/orgs/${org}/parameters/${encodeURIComponent(key)}`,
        { method: "PUT", body: JSON.stringify(request) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["orgParameters", org] });
    },
  });
}

export function useDeleteOrgParameter(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (key: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/parameters/${encodeURIComponent(key)}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["orgParameters", org] });
    },
  });
}

/** Response of POST …/run-now ("Run now"): one entry per region. */
export interface RunCheckNowResponse {
  requestedAt: string;
  regions: { region: string; status: "queued" }[];
}

/** Runs the check once, now, in every region (spec 2026-10-04-01). The
 *  results arrive through the normal path: match them with
 *  `periodStart >= requestedAt`. */
export function useRunCheckNow(org: string, checkUid: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: () =>
      apiFetch<RunCheckNowResponse>(
        `/api/v1/orgs/${org}/checks/${checkUid}/run-now`,
        { method: "POST" },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["check-run", org, checkUid] });
    },
  });
}

/** Sets or rotates a private region's shared key: only the public recipient
 * is sent (spec 2026-11-08-01 §2). */
export function useSetRegionKey(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ slug, recipient, force }: { slug: string; recipient: string; force?: boolean }) =>
      apiFetch<{ recipient: string; fingerprint: string }>(
        `/api/v1/orgs/${org}/private-regions/${slug}/region-key`,
        { method: "PUT", body: JSON.stringify(force ? { recipient, force } : { recipient }) },
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["private-regions", org] });
    },
  });
}

/** Puts a private region back on a key per agent. */
export function useDeleteRegionKey(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (slug: string) =>
      apiFetch<{ status: string }>(`/api/v1/orgs/${org}/private-regions/${slug}/region-key`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["private-regions", org] });
    },
  });
}

/** A check a `required` org still has to fix (spec 2026-11-08-01 §1). */
export interface NonCompliantCheck {
  uid: string;
  slug: string;
  name: string;
  regions: string[];
  reason: "sharedRegion" | "serverEncrypted";
}

/** A check flagged `needsReseal` (spec 2026-11-08-01 §7, the Re-seal page). */
export interface ResealCheck {
  uid: string;
  slug: string;
  name: string;
  regions: string[];
  /**
   * `recipients`: sealed for another set of agents. `unbound`: sealed before
   * the target binding (spec 2026-11-11-01), to be typed again.
   * `unconfirmed`: re-sealed by one agent, not confirmed by a second one
   * (spec 2026-11-11-02).
   */
  reason?: "recipients" | "unbound" | "unconfirmed";
}

export function useResealChecks(org: string) {
  return useQuery({
    queryKey: ["sealing-reseal", org],
    queryFn: async () =>
      (await apiFetch<{ data?: ResealCheck[] }>(`/api/v1/orgs/${org}/sealing/reseal-checks`)).data ?? [],
  });
}

/** One check's peer re-wrap (spec 2026-11-10-03). */
export interface RewrapOutcome {
  checkUid: string;
  checkName?: string;
  taskUid?: string;
  agentUid?: string;
  agentName?: string;
  /** pending | claimed | done | failed | cancelled, or refused when none started. */
  status: "pending" | "claimed" | "done" | "failed" | "cancelled" | "refused";
  errorCode?: string;
}

/** Whether a re-wrap reached its end. */
export function isRewrapSettled(outcome: RewrapOutcome): boolean {
  return outcome.status !== "pending" && outcome.status !== "claimed";
}

/**
 * Sends a peer re-wrap: an online agent that can open the sealed secrets
 * re-seals them for the current agents (or region key). Without a body, every
 * flagged check of the org; with `region`, those of one private region.
 */
export function useStartRewrap(org: string) {
  return useMutation({
    mutationFn: async (body: { region?: string; checkUids?: string[] }) =>
      (
        await apiFetch<{ data?: RewrapOutcome[] }>(`/api/v1/orgs/${org}/sealing/rewrap`, {
          method: "POST",
          body: JSON.stringify(body),
        })
      ).data ?? [],
  });
}

/** Polls the re-wraps of the given checks until each one settled. */
export function useRewrapStatus(org: string, checkUids: string[]) {
  return useQuery({
    queryKey: ["sealing-rewrap", org, checkUids],
    queryFn: async () =>
      (
        await apiFetch<{ data?: RewrapOutcome[] }>(
          `/api/v1/orgs/${org}/sealing/rewrap?checkUid=${encodeURIComponent(checkUids.join(","))}`,
        )
      ).data ?? [],
    enabled: checkUids.length > 0,
    refetchInterval: (query) => {
      const data = query.state.data;
      return data && data.length >= checkUids.length && data.every(isRewrapSettled) ? false : 2000;
    },
  });
}

export function useNonCompliantChecks(org: string, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ["sealing-noncompliant", org],
    queryFn: async () =>
      (await apiFetch<{ data?: NonCompliantCheck[] }>(`/api/v1/orgs/${org}/sealing/noncompliant-checks`))
        .data ?? [],
    enabled: options.enabled ?? true,
  });
}

/** A private org event feed (spec 2026-11-24-12). The secret is never part
 *  of it: it only comes back from create and rotate. */
export interface EventFeed {
  uid: string;
  name: string;
  eventTypes: string[];
  createdByUserUid?: string;
  createdAt: string;
  rotatedAt?: string;
  lastUsedAt?: string;
}

export interface EventFeedList {
  data: EventFeed[];
  maxFeeds: number;
  scopeChoices: string[];
  defaultScope: string[];
}

/** Create/rotate response: the feed plus its secret and URL, shown once. */
export interface EventFeedSecret extends EventFeed {
  secret: string;
  path: string;
  url: string;
}

export function useEventFeeds(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["eventFeeds", org],
    queryFn: () => apiFetch<EventFeedList>(`/api/v1/orgs/${org}/event-feeds`),
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

export function useCreateEventFeed(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (request: { name: string; eventTypes: string[] }) =>
      apiFetch<EventFeedSecret>(`/api/v1/orgs/${org}/event-feeds`, {
        method: "POST",
        body: JSON.stringify(request),
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["eventFeeds", org] });
    },
  });
}

export function useRotateEventFeed(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<EventFeedSecret>(`/api/v1/orgs/${org}/event-feeds/${uid}/rotate`, {
        method: "POST",
      }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["eventFeeds", org] });
    },
  });
}

export function useRevokeEventFeed(org: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: (uid: string) =>
      apiFetch<void>(`/api/v1/orgs/${org}/event-feeds/${uid}`, { method: "DELETE" }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["eventFeeds", org] });
    },
  });
}

// ---- Teams (spec 2026-12-08-03) ----

export type TeamAccess = "view" | "edit";

export interface TeamMember {
  userUid: string;
  email: string;
  name?: string;
  createdAt: string;
}

export interface TeamLink {
  uid: string;
  entityType: "check_group";
  entityUid: string;
  entityName?: string;
  entitySlug?: string;
  access: TeamAccess;
  createdAt: string;
  updatedAt: string;
}

export interface Team {
  uid: string;
  slug: string;
  name: string;
  description?: string;
  members: TeamMember[];
  links: TeamLink[];
  createdAt: string;
  updatedAt: string;
}

export interface CheckGroupTeam {
  teamUid: string;
  teamSlug: string;
  teamName: string;
  access: TeamAccess;
  /** The parent group the right comes from; absent for a direct link. */
  inheritedFrom?: { uid: string; slug: string; name: string };
}

export function useTeams(org: string, opts?: ListQueryOptions) {
  return useQuery({
    queryKey: ["teams", org],
    queryFn: async () => {
      const response = await apiFetch<{ data?: Team[] }>(`/api/v1/orgs/${org}/teams`);
      return response.data ?? [];
    },
    enabled: (opts?.enabled ?? true) && !!org,
    staleTime: opts?.staleTime,
  });
}

export function useTeam(org: string, team: string) {
  return useQuery({
    queryKey: ["teams", org, team],
    queryFn: () => apiFetch<Team>(`/api/v1/orgs/${org}/teams/${encodeURIComponent(team)}`),
    enabled: !!org && !!team,
  });
}

export function useCheckGroupTeams(org: string, groupUid: string) {
  return useQuery({
    queryKey: ["checkGroupTeams", org, groupUid],
    queryFn: async () => {
      const response = await apiFetch<{ data?: CheckGroupTeam[] }>(
        `/api/v1/orgs/${org}/check-groups/${groupUid}/teams`,
      );
      return response.data ?? [];
    },
    enabled: !!org && !!groupUid,
  });
}

/** Every team mutation answers the team; they all refresh the same caches. */
function useTeamMutation<TVars>(
  org: string,
  request: (vars: TVars) => Promise<Team | void>,
) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: request,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["teams", org] });
      queryClient.invalidateQueries({ queryKey: ["checkGroupTeams", org] });
      // A team right changes canEdit on checks and groups.
      queryClient.invalidateQueries({ queryKey: ["checkGroups", org] });
      queryClient.invalidateQueries({ queryKey: ["checks", org] });
    },
  });
}

export function useCreateTeam(org: string) {
  return useTeamMutation(org, (request: { name: string; slug?: string; description?: string }) =>
    apiFetch<Team>(`/api/v1/orgs/${org}/teams`, {
      method: "POST",
      body: JSON.stringify(request),
    }),
  );
}

export function useUpdateTeam(org: string, team: string) {
  return useTeamMutation(org, (request: { name?: string; slug?: string; description?: string }) =>
    apiFetch<Team>(`/api/v1/orgs/${org}/teams/${encodeURIComponent(team)}`, {
      method: "PATCH",
      body: JSON.stringify(request),
    }),
  );
}

export function useDeleteTeam(org: string) {
  return useTeamMutation(org, (team: string) =>
    apiFetch<void>(`/api/v1/orgs/${org}/teams/${encodeURIComponent(team)}`, {
      method: "DELETE",
    }),
  );
}

export function useAddTeamMember(org: string, team: string) {
  return useTeamMutation(org, (userUid: string) =>
    apiFetch<Team>(`/api/v1/orgs/${org}/teams/${encodeURIComponent(team)}/members/${userUid}`, {
      method: "PUT",
    }),
  );
}

export function useRemoveTeamMember(org: string, team: string) {
  return useTeamMutation(org, (userUid: string) =>
    apiFetch<void>(`/api/v1/orgs/${org}/teams/${encodeURIComponent(team)}/members/${userUid}`, {
      method: "DELETE",
    }),
  );
}

export function useSetTeamLink(org: string, team: string) {
  return useTeamMutation(org, (request: { entityUid: string; access: TeamAccess }) =>
    apiFetch<Team>(`/api/v1/orgs/${org}/teams/${encodeURIComponent(team)}/links`, {
      method: "PUT",
      body: JSON.stringify({ entityType: "check_group", ...request }),
    }),
  );
}

export function useRemoveTeamLink(org: string, team: string) {
  return useTeamMutation(org, (entityUid: string) =>
    apiFetch<void>(
      `/api/v1/orgs/${org}/teams/${encodeURIComponent(team)}/links/check_group/${entityUid}`,
      { method: "DELETE" },
    ),
  );
}
