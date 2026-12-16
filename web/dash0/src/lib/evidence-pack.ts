// Period helpers of the compliance evidence pack page (spec 2026-12-13-12).
// Ranges are plain calendar dates (YYYY-MM-DD): `from` is included and `to` is
// excluded, and the server reads them in the browser's time zone.

export type EvidencePackPreset = "lastMonth" | "lastQuarter" | "lastYear" | "custom";

export interface EvidencePackRange {
  from: string;
  to: string;
}

// The longest period one pack may cover, in days (366, like the audit export).
export const MAX_PACK_DAYS = 366;

const pad = (value: number) => String(value).padStart(2, "0");

// Date(y, m, d) normalizes month overflow and underflow, so "month -1" is
// December of the previous year.
function isoDate(year: number, month: number, day: number): string {
  const date = new Date(year, month, day);
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** The calendar period a preset names, relative to `now`. "custom" gives last quarter. */
export function presetRange(preset: EvidencePackPreset, now: Date): EvidencePackRange {
  const year = now.getFullYear();
  const month = now.getMonth();

  switch (preset) {
    case "lastMonth":
      return { from: isoDate(year, month - 1, 1), to: isoDate(year, month, 1) };
    case "lastYear":
      return { from: isoDate(year - 1, 0, 1), to: isoDate(year, 0, 1) };
    default: {
      const quarterStart = Math.floor(month / 3) * 3;
      return { from: isoDate(year, quarterStart - 3, 1), to: isoDate(year, quarterStart, 1) };
    }
  }
}

function dayNumber(date: string): number {
  const [year, month, day] = date.split("-").map(Number);
  return Math.round(Date.UTC(year, month - 1, day) / 86_400_000);
}

/** A custom range is given with an included last day: the server wants it excluded. */
export function customRange(from: string, lastDay: string): EvidencePackRange {
  if (!from || !lastDay) return { from, to: "" };
  const [year, month, day] = lastDay.split("-").map(Number);
  return { from, to: isoDate(year, month - 1, day + 1) };
}

/** Both dates set, `from` before `to`, at most MAX_PACK_DAYS apart. */
export function isValidRange(range: EvidencePackRange): boolean {
  if (!range.from || !range.to) return false;
  const days = dayNumber(range.to) - dayNumber(range.from);
  return days > 0 && days <= MAX_PACK_DAYS;
}

/** The files of the pack, in order, with the translation key of their description. */
export const PACK_FILES: { name: string; key: string }[] = [
  { name: "README.html", key: "readme" },
  { name: "availability.html", key: "availability" },
  { name: "incidents.csv", key: "incidentsCsv" },
  { name: "incidents.html", key: "incidentsHtml" },
  { name: "postmortems/", key: "postmortems" },
  { name: "audit-log.csv", key: "auditLog" },
  { name: "changes.csv", key: "changes" },
  { name: "inventory.csv", key: "inventory" },
  { name: "access-review.csv", key: "accessReview" },
  { name: "coverage.csv", key: "coverage" },
  { name: "manifest.json", key: "manifest" },
];
