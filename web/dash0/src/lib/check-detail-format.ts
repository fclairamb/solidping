// Formatting helpers shared by the sections of the check detail page
// (`routes/orgs/$org/checks.$checkUid.index.tsx` and `components/checks/detail/`).

/** A duration as its two largest units: "2d 3h", "4m 5s", "12s". */
export function formatDuration(ms: number): string {
  const seconds = Math.floor(ms / 1000);
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);

  if (days > 0) return `${days}d ${hours % 24}h`;
  if (hours > 0) return `${hours}h ${minutes % 60}m`;
  if (minutes > 0) return `${minutes}m ${seconds % 60}s`;
  return `${seconds}s`;
}

/** A timestamp as a time alone when it is today, else as a date and time. */
export function formatResultTime(iso: string, now: Date = new Date()): string {
  const d = new Date(iso);
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  return sameDay ? d.toLocaleTimeString() : d.toLocaleString();
}

/** Parse an HH:MM:SS period string to milliseconds; undefined when invalid or zero. */
export function parsePeriodMs(period?: string): number | undefined {
  if (!period) return undefined;
  const parts = period.split(":").map(Number);
  if (parts.length !== 3 || parts.some(isNaN)) return undefined;
  const [h, m, s] = parts;
  const ms = (h * 3600 + m * 60 + s) * 1000;
  return ms > 0 ? ms : undefined;
}
