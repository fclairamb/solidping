import { apiFetchResponse } from "@/api/client";

export type AuditExportFormat = "csv" | "ndjson";

export interface AuditExportFilters {
  family?: string;
  actorUserUid?: string;
  targetType?: string;
  target?: string;
  sourceIp?: string;
  /** Window size in hours; undefined means "all time", capped at 366 days. */
  sinceHours?: number;
}

const MAX_EXPORT_HOURS = 366 * 24;

/** Builds the export query from the Audit page filters. `now` is a parameter so
 *  the window is deterministic in tests. */
export function buildAuditExportQuery(
  format: AuditExportFormat,
  filters: AuditExportFilters,
  now: Date = new Date(),
): string {
  const params = new URLSearchParams();
  params.set("format", format);
  if (filters.family) params.set("type", filters.family);
  if (filters.actorUserUid) params.set("actorUserUid", filters.actorUserUid);
  if (filters.targetType) params.set("targetType", filters.targetType);
  if (filters.target) params.set("target", filters.target);
  if (filters.sourceIp) params.set("sourceIp", filters.sourceIp);

  const hours = Math.min(filters.sinceHours ?? MAX_EXPORT_HOURS, MAX_EXPORT_HOURS);
  params.set("since", new Date(now.getTime() - hours * 3600_000).toISOString());
  params.set("until", now.toISOString());

  return params.toString();
}

/** Downloads the export through the API client (a bare link would not carry the
 *  bearer token): fetch, blob, object URL, click. */
export async function downloadAuditExport(
  org: string,
  format: AuditExportFormat,
  filters: AuditExportFilters,
): Promise<void> {
  const response = await apiFetchResponse(
    `/api/v1/orgs/${org}/events/export?${buildAuditExportQuery(format, filters)}`,
  );
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `audit-log-${org}.${format}`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}
