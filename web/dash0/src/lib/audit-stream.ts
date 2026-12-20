import type { AuditStream, AuditStreamRequest, ConnectionType } from "@/api/hooks";

// Audit streaming (spec 2026-12-16-03). The category lists mirror
// models.DefaultAuditStreamCategories and models.OptInAuditStreamCategories
// (server/internal/db/models/event_category.go); audit-stream.test.ts fails
// when they drift from that file.

/** Security and configuration families: a new stream carries them. */
export const DEFAULT_AUDIT_STREAM_CATEGORIES = [
  "auth",
  "member",
  "integration",
  "escalation_policy",
  "oncall_schedule",
  "status_page",
  "maintenance_window",
  "team",
  "knowledge",
  "config",
  "org",
  "agent",
  "private_region",
] as const;

/** Operational families, carried only when the admin selects them. */
export const OPT_IN_AUDIT_STREAM_CATEGORIES = [
  "check",
  "incident",
  "statuspage",
  "status_update",
  "region",
  "discovery",
] as const;

/** Integration types that can stream audit events (models.CanStreamAudit). */
const AUDIT_STREAM_TYPES: ReadonlySet<ConnectionType> = new Set<ConnectionType>([
  "webhook",
  "otlp-logs",
  "syslog",
]);

/** Types that exist only to stream the audit trail: never a notification channel. */
const AUDIT_DESTINATION_TYPES: ReadonlySet<ConnectionType> = new Set<ConnectionType>([
  "otlp-logs",
  "syslog",
]);

export function canStreamAudit(type: ConnectionType): boolean {
  return AUDIT_STREAM_TYPES.has(type);
}

/**
 * Whether the type is an audit log destination: it streams and cannot notify,
 * so its stream is on from creation and it is listed in its own group.
 */
export function isAuditDestination(type: ConnectionType): boolean {
  return AUDIT_DESTINATION_TYPES.has(type);
}

/** Form state of the "Audit events" panel. */
export interface AuditStreamFormValue {
  enabled: boolean;
  categories: string[];
}

/** The form value an integration starts with (off, nothing selected). */
export function auditStreamFormValue(stream?: AuditStream): AuditStreamFormValue {
  return {
    enabled: stream?.enabled ?? false,
    categories: stream?.categories ? [...stream.categories] : [],
  };
}

/** Turning the stream on: an empty selection becomes the default set. */
export function enableAuditStream(value: AuditStreamFormValue): AuditStreamFormValue {
  return {
    enabled: true,
    categories:
      value.categories.length > 0
        ? value.categories
        : [...DEFAULT_AUDIT_STREAM_CATEGORIES],
  };
}

/** Whether the value can be saved: an enabled stream needs a category. */
export function isAuditStreamValid(value: AuditStreamFormValue): boolean {
  return !value.enabled || value.categories.length > 0;
}

function sameSet(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  const set = new Set(a);
  return b.every((x) => set.has(x));
}

/**
 * The auditStream block to send, or undefined when nothing changed. On a
 * create `saved` is undefined, and a stream that stays off is not sent.
 */
export function auditStreamRequest(
  value: AuditStreamFormValue | undefined,
  saved: AuditStream | undefined,
): AuditStreamRequest | undefined {
  if (!value) return undefined;
  const savedEnabled = saved?.enabled ?? false;
  if (!value.enabled) {
    return savedEnabled ? { enabled: false, categories: value.categories } : undefined;
  }
  if (savedEnabled && sameSet(value.categories, saved?.categories ?? [])) {
    return undefined;
  }
  return { enabled: true, categories: [...value.categories] };
}

/** "1000+" at the API cap, the number otherwise. */
export function formatPendingCount(count: number): string {
  return count >= 1000 ? "1000+" : String(count);
}
